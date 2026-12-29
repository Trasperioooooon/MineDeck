package catalog

import (
	"archive/zip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	"minedeck/internal/app"
	"minedeck/internal/frpacct"
	"minedeck/internal/inst"
	"minedeck/internal/linkmode"
	"minedeck/internal/mcdr"
	"minedeck/internal/mcsrc"
	"minedeck/internal/modpack"
	"minedeck/internal/msg"
	"minedeck/internal/ops"
	"minedeck/internal/serverprops"
	"minedeck/internal/transfer"
	"minedeck/internal/tunnel"
	"minedeck/internal/zipguard"
)

const accessPasswordBcryptCost = 12

// SetForceLinuxPlatformForTest 在跨包集成测试中临时开启或关闭 Linux 无界面平台模拟，返回恢复函数。
func SetForceLinuxPlatformForTest(force bool) func() {
	return app.SetLinuxHeadlessForTest(force)
}

func isLinuxHeadless() bool {
	return app.IsLinuxHeadless()
}

func localOrRemoteAdminErr(action string, verb string) error {
	if isLinuxHeadless() {
		return ops.Errorf(403, "%s仅支持在本机或由远程管理员%s", action, verb)
	}
	return ops.Errorf(403, "%s仅支持在本机%s", action, verb)
}

func localOrRemoteAdminModifyErr(action string) error {
	return localOrRemoteAdminErr(action, "修改")
}

func verifyRemoteAdminCurrentPassword(caller ops.Caller, curPw *string, missingMsg, unauthMsg string) error {
	if !caller.RemoteAdmin || caller.VerifyCurrentPassword == nil {
		return ops.Errorf(403, "%s", unauthMsg)
	}
	if curPw == nil || *curPw == "" {
		return ops.Errorf(403, "%s", missingMsg)
	}
	if err := caller.VerifyCurrentPassword(*curPw); err != nil {
		if ops.CodeOf(err) != 500 {
			return err
		}
		return ops.Wrap(403, err)
	}
	return nil
}

func headlessUnsupportedErr(feature string) error {
	return ops.Errorf(400, "%s", unsupportedOnLinuxMsgFor("linux", "", feature))
}

// unsupportedOnLinuxMsg 给 LocalMsg 用：在 Linux 无界面版上压根做不了的「仅本机」操作（选文件夹、打开文件夹这类，本机调时回
// headlessUnsupportedErr），从别的设备调时也这么说，不再指去经 SSH 转发打开的管理页（那里一样做不了）。别的系统照旧用 winMsg。
func unsupportedOnLinuxMsg(winMsg, feature string) string {
	return unsupportedOnLinuxMsgFor(runtime.GOOS, winMsg, feature)
}

func unsupportedOnLinuxMsgFor(goos, winMsg, feature string) string {
	if goos == "linux" {
		return "Linux 无界面服务端模式不支持「" + feature + "」"
	}
	return winMsg
}

func worldOwner(cl ops.Caller) string {
	if sid := strings.TrimSpace(cl.SessionID); sid != "" {
		return "sess|" + sid
	}
	return string(cl.Source) + "|" + cl.Actor
}

var nonLocalBlockedServicePorts = map[int]bool{
	22: true, 80: true, 443: true,
	2375: true, 2376: true, // Docker API
	2379: true, 2380: true, // etcd
	3306: true,             // MySQL / MariaDB
	5432: true,             // PostgreSQL
	5984: true,             // CouchDB
	6379: true,             // Redis
	6443: true,             // Kubernetes API
	8500: true,             // Consul
	9200: true, 9300: true, // Elasticsearch
	10250: true, // Kubelet
	11211: true, // Memcached
	27017: true, // MongoDB
}

func hasLoopbackTCPListener(port int) bool {
	if port < 1 || port > 65535 {
		return false
	}
	portStr := strconv.Itoa(port)
	if conn, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", portStr), 60*time.Millisecond); err == nil {
		_ = conn.Close()
		return true
	}
	if conn, err := net.DialTimeout("tcp", net.JoinHostPort("::1", portStr), 30*time.Millisecond); err == nil {
		_ = conn.Close()
		return true
	}
	return false
}

func instanceMatchesPort(c *cat, i *inst.Instance, port int, allowVoice bool) bool {
	if i == nil || port < 1024 {
		return false
	}
	if mcsrc.KindOf(i.Core) == mcsrc.KindProxy {
		cp := i.ConnectPort()
		if cp == 0 {
			cp = 25565
		}
		return cp >= 1024 && cp == port
	}
	if cp := i.ConnectPort(); cp >= 1024 && cp == port {
		return true
	}
	if gp := i.Port(); gp >= 1024 && gp == port {
		return true
	}
	if raw, err := readFileCappedGuard(i.PropsPath(), guardCfgLimit); err == nil {
		jp := serverprops.JavaProps(raw)
		if strings.EqualFold(strings.TrimSpace(jp["enable-query"]), "true") {
			if qp, ok := parseGuardPortValue(jp["query.port"]); ok && qp >= 1024 && qp == port {
				return true
			}
		}
		if strings.EqualFold(strings.TrimSpace(jp["enable-rcon"]), "true") {
			if rp, ok := parseGuardPortValue(jp["rcon.port"]); ok && rp >= 1024 && rp == port {
				return true
			}
		}
	}
	if c != nil && c.Music != nil {
		if ms, err := c.Music.Status(i.Name); err == nil && ms != nil {
			if ms.Voice.Found || allowVoice {
				vp := ms.Voice.Port
				if vp == 0 {
					vp = 24454
				}
				if vp >= 1024 && vp == port {
					return true
				}
			}
		}
	} else if allowVoice && port == 24454 {
		return true
	}
	return false
}

func isPortOwnedByRunningInstance(c *cat, port int) bool {
	if c == nil || c.Mgr == nil {
		return false
	}
	for _, i := range c.Mgr.List() {
		if i.Status() == "stopped" {
			continue
		}
		if known, owned := i.RunningOwnsPort(port); known {
			if owned {
				return true
			}
			continue
		}
		if instanceMatchesPort(c, i, port, false) {
			return true
		}
	}
	return false
}

func checkInstancePortNonLocal(c *cat, caller ops.Caller, port int) error {
	if caller.Local || port == 0 || !isLinuxHeadless() {
		return nil
	}
	if port < 1024 || port > 65535 {
		return ops.Wrap(403, msg.Errorf("create.server.range", msg.Args{"port": msg.ID(port)}, "非本机请求禁止将服务器端口设为 %d（只允许 1024 到 65535）", port))
	}
	if c != nil && c.Port > 0 && port == c.Port {
		return ops.Wrap(403, msg.Errorf("create.server.webPort", msg.Args{"port": msg.ID(port)}, "端口 %d 是 MineDeck 自己的网页端口，不能设为服务器端口", port))
	}
	if lp := app.LocalAdminPort(); lp > 0 && port == lp {
		return ops.Wrap(403, msg.Errorf("create.server.localPort", msg.Args{"port": msg.ID(port)}, "端口 %d 是 MineDeck 自己的本机管理端口，不能设为服务器端口", port))
	}
	if nonLocalBlockedServicePorts[port] {
		return ops.Wrap(403, msg.Errorf("create.server.reserved", msg.Args{"port": msg.ID(port)}, "端口 %d 属于主机常见敏感服务端口，远程管理禁止使用该端口", port))
	}
	if hasLoopbackTCPListener(port) && !isPortOwnedByRunningInstance(c, port) {
		return ops.Wrap(403, msg.Errorf("create.server.inUse", nil, "该端口当前已被主机上的其他服务占用，远程管理禁止绑定已有外部服务端口"))
	}
	return nil
}

func (c *cat) nonLocalPortChecker(purpose string) func(int) error {
	return func(port int) error {
		return c.checkNonLocalAllowedTunnelPort(port, purpose)
	}
}

func (c *cat) checkNonLocalAllowedTunnelPort(port int, purpose string) error {
	if port < 1024 || port > 65535 {
		return fmt.Errorf("非本机请求禁止映射系统特权或无效本地端口 %d（只允许 1024 到 65535）", port)
	}
	if c != nil && c.Port > 0 && port == c.Port {
		return fmt.Errorf("本地端口 %d 是 MineDeck 自己的网页端口，不能映射到公网", port)
	}
	if lp := app.LocalAdminPort(); lp > 0 && port == lp {
		return fmt.Errorf("本地端口 %d 是 MineDeck 自己的本机管理端口，不能映射到公网", port)
	}
	if nonLocalBlockedServicePorts[port] {
		return fmt.Errorf("本地端口 %d 属于主机常见敏感服务端口，远程管理禁止映射到公网", port)
	}
	if c == nil || c.Mgr == nil {
		return fmt.Errorf("服务器管理尚未就绪，无法校验隧道目标端口 %d", port)
	}
	isVoice := strings.EqualFold(strings.TrimSpace(purpose), tunnel.PurposeVoice)
	matched := false
	for _, i := range c.Mgr.List() {
		if mcsrc.KindOf(i.Core) == mcsrc.KindProxy {
			cp := i.ConnectPort()
			if cp == 0 {
				cp = 25565
			}
			if cp >= 1024 && cp == port {
				matched = true
				break
			}
			continue
		}
		if cp := i.ConnectPort(); cp >= 1024 && cp == port {
			matched = true
			break
		}
		if gp := i.Port(); gp >= 1024 && gp == port {
			matched = true
			break
		}
		if raw, err := readFileCappedGuard(i.PropsPath(), guardCfgLimit); err == nil {
			jp := serverprops.JavaProps(raw)
			if strings.EqualFold(strings.TrimSpace(jp["enable-query"]), "true") {
				if qp, ok := parseGuardPortValue(jp["query.port"]); ok && qp >= 1024 && qp == port {
					matched = true
					break
				}
			}
		}
		if c.Music != nil {
			if ms, err := c.Music.Status(i.Name); err == nil && ms != nil {
				if ms.Voice.Found || isVoice {
					vp := ms.Voice.Port
					if vp == 0 {
						vp = 24454
					}
					if vp >= 1024 && vp == port {
						matched = true
						break
					}
				}
			}
		} else if isVoice && port == 24454 {
			matched = true
			break
		}
	}
	if !matched {
		return fmt.Errorf("非本机请求的隧道本地端口 %d 未匹配任何已登记服务器的游戏端口或附属端口", port)
	}
	if hasLoopbackTCPListener(port) && !isPortOwnedByRunningInstance(c, port) {
		return fmt.Errorf("该端口当前已被主机上的其他服务占用，远程管理禁止绑定已有外部服务端口")
	}
	return nil
}

func checkNonLocalTunnelTarget(c *cat, caller ops.Caller, provider, proxyID, localIP string, localPort int, purpose string, checkProxy bool) error {
	if caller.Local {
		return nil
	}
	if err := tunnel.CheckNonLocalIP(localIP); err != nil {
		return ops.Errorf(403, "%s", err.Error())
	}
	if !isLinuxHeadless() {
		return nil
	}
	p := strings.ToLower(strings.TrimSpace(provider))
	if checkProxy && (p == frpacct.OpenFrp || p == frpacct.NatFrp || strings.TrimSpace(proxyID) != "") {
		return ops.Errorf(403, "非本机请求禁止在此直接绑定平台隧道编号，请改用穿透账户创建或导入隧道以核验本地端口")
	}
	if err := c.checkNonLocalAllowedTunnelPort(localPort, purpose); err != nil {
		return ops.Errorf(403, "%s", err.Error())
	}
	return nil
}

var (
	reGuardVelocityBind  = regexp.MustCompile(`(?m)^[ \t]*bind[ \t]*=[ \t]*["']([^"'\r\n]*)["']`)
	reGuardWaterfallHost = regexp.MustCompile(`(?m)^[ \t]*-?[ \t]*host:[ \t]*["']?([^"'\s#]+)`)
	reGuardWaterfallQry  = regexp.MustCompile(`(?m)^[ \t]*-?[ \t]*query_port:[ \t]*["']?(\d+)`)
)

func parseGuardPortValue(raw string) (int, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0, false
	}
	if n, err := strconv.Atoi(s); err == nil {
		return n, true
	}
	var n int
	if _, err := fmt.Sscanf(s, "%d", &n); err == nil {
		return n, true
	}
	return 0, false
}

func parseGuardAddrPort(addr string) (int, bool) {
	s := strings.TrimSpace(addr)
	k := strings.LastIndex(s, ":")
	if k < 0 {
		return 0, false
	}
	return parseGuardPortValue(s[k+1:])
}

func parseVelocityBindPorts(raw []byte) []int {
	var out []int
	for _, m := range reGuardVelocityBind.FindAllSubmatch(raw, -1) {
		if n, ok := parseGuardAddrPort(string(m[1])); ok && n != 0 {
			out = append(out, n)
		}
	}
	return out
}

func parseWaterfallHostPorts(raw []byte) []int {
	s := string(raw)
	if k := strings.Index(s, "listeners:"); k >= 0 {
		s = s[k:]
	}
	var out []int
	for _, m := range reGuardWaterfallHost.FindAllStringSubmatch(s, -1) {
		if n, ok := parseGuardAddrPort(m[1]); ok && n != 0 {
			out = append(out, n)
		}
	}
	for _, m := range reGuardWaterfallQry.FindAllStringSubmatch(s, -1) {
		if n, ok := parseGuardPortValue(m[1]); ok && n != 0 {
			out = append(out, n)
		}
	}
	return out
}

func checkServerPropsBytesNonLocal(c *cat, caller ops.Caller, raw []byte, checkServerPort bool, checkDuplicateServerPort bool) error {
	if caller.Local || !isLinuxHeadless() || len(raw) == 0 {
		return nil
	}
	jprops := serverprops.JavaProps(raw)
	pprops := serverprops.ParseProps(raw)

	var serverPorts []int
	if v, ok := jprops["server-port"]; ok {
		if n, ok := parseGuardPortValue(v); ok && n != 0 {
			serverPorts = append(serverPorts, n)
		}
	}
	var linePorts []int
	for _, kv := range pprops.Pairs() {
		if kv.Key == "server-port" {
			if n, ok := parseGuardPortValue(kv.Value); ok && n != 0 {
				linePorts = append(linePorts, n)
			}
		}
	}
	if checkServerPort {
		for _, p := range append(serverPorts, linePorts...) {
			if err := checkInstancePortNonLocal(c, caller, p); err != nil {
				return err
			}
		}
	} else if checkDuplicateServerPort && len(linePorts) > 1 {
		// props.Set 仅改写首条 server-port，若有重复条目须拦截其余非法端口，防止末条覆盖生效
		for _, p := range append(serverPorts, linePorts[1:]...) {
			if err := checkInstancePortNonLocal(c, caller, p); err != nil {
				return err
			}
		}
	}
	if strings.EqualFold(strings.TrimSpace(jprops["enable-query"]), "true") {
		if v, ok := jprops["query.port"]; ok {
			if n, ok := parseGuardPortValue(v); ok && n != 0 {
				if err := checkInstancePortNonLocal(c, caller, n); err != nil {
					return err
				}
			}
		}
	}
	if strings.EqualFold(strings.TrimSpace(jprops["enable-rcon"]), "true") {
		if v, ok := jprops["rcon.port"]; ok {
			if n, ok := parseGuardPortValue(v); ok && n != 0 {
				if err := checkInstancePortNonLocal(c, caller, n); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// guardCfgLimit 端口核验读一份配置文件的上限。
const guardCfgLimit = 1 << 20

// errGuardCfgTooLarge 配置文件超过 guardCfgLimit。
var errGuardCfgTooLarge = errors.New("配置文件超过大小上限")

// readFileCappedGuard 读出整份文件，超过 limit 时返回 errGuardCfgTooLarge。
// 多读一个字节来判断超没超：只读前 limit 个字节的话，写在后面的内容就没有人看。
func readFileCappedGuard(path string, limit int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return readAllCappedGuard(f, limit)
}

func readZipFileCappedGuard(f *zip.File, limit int64) ([]byte, error) {
	if f.UncompressedSize64 > uint64(limit) {
		return nil, errGuardCfgTooLarge
	}
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	return readAllCappedGuard(rc, limit)
}

func readAllCappedGuard(r io.Reader, limit int64) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > limit {
		return nil, errGuardCfgTooLarge
	}
	return b, nil
}

// guardCfgUnreadable 端口核验读不出配置文件时的拒绝，action 是「导入」「接管」。
// 读不出来不能按通过处理：这份文件照样会落盘、被服务端读取，跳过就等于放行了里面的端口。
func guardCfgUnreadable(name, action string, err error) error {
	if errors.Is(err, errGuardCfgTooLarge) {
		return ops.Errorf(403, "%s 超过 1 MiB，无法核对其中的端口，非本机请求不能%s", name, action)
	}
	return ops.Errorf(403, "%s 读取失败，无法核对其中的端口，非本机请求不能%s", name, action)
}

// isPortConfigName 是不是端口核验要看的配置文件名（小写）。
func isPortConfigName(name string) bool {
	return name == "velocity.toml" || name == "config.yml" || name == "server.properties"
}

// checkPortConfigNonLocal 核验一份配置文件里的监听端口，name 是 isPortConfigName 认得的名字。
// 后两个参数只对 server.properties 有意义，含义同 checkServerPropsBytesNonLocal。
func checkPortConfigNonLocal(c *cat, caller ops.Caller, name string, b []byte, checkServerPort, checkDuplicateServerPort bool) error {
	switch name {
	case "velocity.toml":
		for _, p := range parseVelocityBindPorts(b) {
			if err := checkInstancePortNonLocal(c, caller, p); err != nil {
				return err
			}
		}
	case "config.yml":
		for _, p := range parseWaterfallHostPorts(b) {
			if err := checkInstancePortNonLocal(c, caller, p); err != nil {
				return err
			}
		}
	case "server.properties":
		return checkServerPropsBytesNonLocal(c, caller, b, checkServerPort, checkDuplicateServerPort)
	}
	return nil
}

// checkServerDirPortsNonLocal 核验待接管目录里的 server.properties 及代理端配置文件（velocity.toml / config.yml）
// 解析出的监听端口，防止非本机调用经 port: 0 或代理核心偷渡特权端口或 MineDeck 自身端口。
func checkServerDirPortsNonLocal(c *cat, caller ops.Caller, dir string, checkServerPort bool) error {
	if caller.Local || !isLinuxHeadless() {
		return nil
	}
	for _, name := range []string{"velocity.toml", "config.yml", "server.properties"} {
		b, err := readFileCappedGuard(filepath.Join(dir, name), guardCfgLimit)
		if errors.Is(err, fs.ErrNotExist) {
			continue // 没有这份配置是常态：普通服务器没有代理端的两份
		}
		if err != nil {
			return guardCfgUnreadable(name, "接管", err)
		}
		if err := checkPortConfigNonLocal(c, caller, name, b, checkServerPort, false); err != nil {
			return err
		}
	}
	return nil
}

// checkTransferPackPortsNonLocal 核验交接包（.mdpack）内解析出的端口（含 port: 0 沿用包内端口及代理端配置）。
func checkTransferPackPortsNonLocal(c *cat, caller ops.Caller, zipPath string, sum *transfer.Summary, reqPort int) error {
	if caller.Local || !isLinuxHeadless() {
		return nil
	}
	if err := checkInstancePortNonLocal(c, caller, reqPort); err != nil {
		return err
	}
	isProxy := sum != nil && (strings.EqualFold(sum.Kind, string(mcsrc.KindProxy)) || mcsrc.KindOf(mcsrc.Core(sum.Core)) == mcsrc.KindProxy)
	if (reqPort == 0 || isProxy) && sum != nil && sum.Port != 0 {
		if err := checkInstancePortNonLocal(c, caller, sum.Port); err != nil {
			return err
		}
	}
	zr, err := zipguard.Open(zipPath, zipguard.Default)
	if err != nil {
		return ops.Errorf(403, "交接包读取失败，无法核对其中的端口，非本机请求不能导入")
	}
	defer zr.Close()
	for _, f := range zr.File {
		name, ok := strings.CutPrefix(strings.ToLower(strings.TrimPrefix(strings.ReplaceAll(f.Name, `\`, "/"), "./")), "instance/")
		if !ok || !isPortConfigName(name) {
			continue
		}
		b, rerr := readZipFileCappedGuard(f, guardCfgLimit)
		if rerr != nil {
			return guardCfgUnreadable(name, "导入", rerr)
		}
		if err := checkPortConfigNonLocal(c, caller, name, b, reqPort == 0 || isProxy, false); err != nil {
			return err
		}
	}
	return nil
}

// checkModpackPortsNonLocal 核验整合包或现成服务端压缩包中的端口配置（含代理端 velocity.toml / config.yml、
// 覆盖目录 server.properties 以及 port: 0 或重复 server-port 偷渡场景）。
func checkModpackPortsNonLocal(c *cat, caller ops.Caller, pack *modpack.Pack, reqPort int) error {
	if caller.Local || !isLinuxHeadless() {
		return nil
	}
	if err := checkInstancePortNonLocal(c, caller, reqPort); err != nil {
		return err
	}
	if pack == nil || pack.ZipPath == "" {
		return nil
	}
	zr, err := zipguard.Open(pack.ZipPath, zipguard.Default)
	if err != nil {
		return ops.Errorf(403, "压缩包读取失败，无法核对其中的端口，非本机请求不能导入")
	}
	defer zr.Close()

	fromOverride := pack.Format != modpack.FormatServer
	roots := pack.OverrideDirs
	if !fromOverride {
		roots = []string{pack.Root}
	}
	isProxy := mcsrc.KindOf(pack.Core) == mcsrc.KindProxy
	// 覆盖目录的 server.properties 不会再被 applyServerProps 改写；FormatServer 传 port: 0 或含重复项时同样必须拦截
	checkAll := fromOverride || reqPort == 0 || isProxy
	for _, root := range roots {
		for _, f := range zr.File {
			rel, err := modpack.EntryRel(f, root)
			if err != nil {
				return err
			}
			name := strings.ToLower(rel)
			if !isPortConfigName(name) {
				continue
			}
			b, rerr := readZipFileCappedGuard(f, guardCfgLimit)
			if rerr != nil {
				return guardCfgUnreadable(name, "导入", rerr)
			}
			if err := checkPortConfigNonLocal(c, caller, name, b, checkAll, !fromOverride); err != nil {
				return err
			}
		}
	}
	return nil
}

// mcdrGameDirUnderImports imports/<root>/<sub> 只在 <root> 是 MCDR 根目录、working_directory 正好指向它下面这一层的 <sub> 时才收。
// 接管时选中 MCDR 根目录会被拦下（mcdr.AdoptBlock），叫人改选里面的游戏文件夹（默认 server）；Linux 远程只能填 imports 下的路径，
// 没有这一条就走不通。<root> 本身是链接的不收；<sub> 和它里面的链接照下面的全套真实路径检查拦。
func mcdrGameDirUnderImports(importsRoot, root, sub string) bool {
	// 前后带空白的名字不收：读 MCDR 配置的那一步（mcdr 包的 cleanAbs）会去掉空白，读到的就可能是另一个文件夹的配置
	if root != strings.TrimSpace(root) || sub != strings.TrimSpace(sub) {
		return false
	}
	rootDir := filepath.Join(importsRoot, root)
	st, err := os.Lstat(rootDir)
	if err != nil || linkmode.IsLink(st.Mode()) || !st.IsDir() {
		return false
	}
	wd, ok := mcdr.RootWorkingSubdir(rootDir)
	return ok && wd == sub
}

func validateRemoteAdoptDir(rawDir string) (string, error) {
	trimmed := strings.TrimSpace(rawDir)
	if trimmed == "" {
		return "", ops.Errorf(403, "只允许扫描和接管 imports 文件夹下的一级子文件夹")
	}
	importsRoot := filepath.Clean(filepath.Join(app.Base, "imports"))
	var cleanDir string
	if filepath.IsAbs(trimmed) {
		cleanDir = filepath.Clean(trimmed)
	} else {
		// 非绝对路径仅接受精确写法 imports/<一级子文件夹>（禁前导斜杠、盘符相对路径、./、..、. 与多级子目录），
		// 外加 imports/<MCDR 根目录>/<它的游戏文件夹> 这一种两层写法，见 mcdrGameDirUnderImports
		norm := strings.ReplaceAll(trimmed, "\\", "/")
		if strings.HasPrefix(norm, "/") || filepath.VolumeName(trimmed) != "" {
			return "", ops.Errorf(403, "只允许扫描和接管 imports 文件夹下的一级子文件夹")
		}
		norm = strings.TrimSuffix(norm, "/")
		parts := strings.Split(norm, "/")
		if (len(parts) != 2 && len(parts) != 3) || parts[0] != "imports" {
			return "", ops.Errorf(403, "只允许扫描和接管 imports 文件夹下的一级子文件夹")
		}
		for _, seg := range parts[1:] {
			if seg == "" || seg == "." || seg == ".." {
				return "", ops.Errorf(403, "只允许扫描和接管 imports 文件夹下的一级子文件夹")
			}
		}
		cleanDir = filepath.Clean(filepath.Join(append([]string{importsRoot}, parts[1:]...)...))
	}
	rel, err := filepath.Rel(importsRoot, cleanDir)
	if err != nil || rel == "" || rel == "." || rel == ".." || strings.HasPrefix(rel, "..") {
		return "", ops.Errorf(403, "只允许扫描和接管 imports 文件夹下的一级子文件夹")
	}
	segs := strings.Split(rel, string(filepath.Separator))
	for _, seg := range segs {
		if seg == "" || seg == "." || seg == ".." || strings.ContainsAny(seg, `/\`) {
			return "", ops.Errorf(403, "只允许扫描和接管 imports 文件夹下的一级子文件夹")
		}
	}
	if len(segs) > 2 {
		return "", ops.Errorf(403, "只允许扫描和接管 imports 文件夹下的一级子文件夹")
	}
	if len(segs) == 2 && !mcdrGameDirUnderImports(importsRoot, segs[0], segs[1]) {
		return "", ops.Errorf(403, "只允许扫描和接管 imports 文件夹下的一级子文件夹；第二层只收 MCDR 根目录里 working_directory 指的那个游戏文件夹（没写时是 server）")
	}
	if lst, lerr := os.Lstat(cleanDir); lerr != nil {
		if errors.Is(lerr, fs.ErrPermission) {
			return "", ops.Errorf(403, "读取导入文件夹权限不足，请在服务器执行：sudo chown -R minedeck:minedeck %s", cleanDir)
		}
		if os.IsNotExist(lerr) {
			return "", ops.Errorf(404, "导入文件夹不存在：%s", rel)
		}
		return "", ops.Wrap(400, lerr)
	} else if linkmode.IsLink(lst.Mode()) {
		return "", ops.Errorf(403, "不允许接管符号链接文件夹")
	} else if !lst.IsDir() {
		return "", ops.Errorf(400, "接管目标必须是文件夹")
	}

	realImports, err := inst.RealPathStrict(importsRoot)
	if err != nil {
		if errors.Is(err, fs.ErrPermission) {
			return "", ops.Errorf(403, "读取导入根文件夹权限不足，请在服务器执行：sudo chown -R minedeck:minedeck %s", importsRoot)
		}
		return "", ops.Errorf(403, "只允许扫描和接管 imports 文件夹下的一级子文件夹")
	}
	realDir, err := inst.RealPathStrict(cleanDir)
	if err != nil {
		if errors.Is(err, fs.ErrPermission) {
			return "", ops.Errorf(403, "读取导入文件夹权限不足，请在服务器执行：sudo chown -R minedeck:minedeck %s", cleanDir)
		}
		return "", ops.Errorf(403, "接管文件夹校验失败：%v", err)
	}
	if !inst.InsideReal(realImports, realDir) || inst.SameReal(realImports, realDir) {
		return "", ops.Errorf(403, "接管文件夹实际落点不在 imports 文件夹内")
	}

	err = filepath.WalkDir(cleanDir, func(path string, d fs.DirEntry, werr error) error {
		if werr != nil {
			if errors.Is(werr, fs.ErrPermission) {
				return ops.Errorf(403, "读取导入文件夹内文件权限不足，请在服务器执行：sudo chown -R minedeck:minedeck %s", cleanDir)
			}
			return werr
		}
		isLink := d.Type()&fs.ModeSymlink != 0
		if !isLink {
			if info, lerr := os.Lstat(path); lerr == nil && linkmode.IsLink(info.Mode()) {
				isLink = true
			}
		}
		if isLink {
			target, rerr := inst.RealPathStrict(path)
			if rerr != nil || !inst.InsideReal(realDir, target) {
				return ops.Errorf(403, "导入文件夹内包含指向外部位置的符号链接，已拒绝")
			}
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	return cleanDir, nil
}

func stripJSONFields(raw json.RawMessage, keys ...string) json.RawMessage {
	var m map[string]any
	if json.Unmarshal(raw, &m) != nil || m == nil {
		return raw
	}
	for _, k := range keys {
		delete(m, k)
	}
	b, err := json.Marshal(m)
	if err != nil {
		return raw
	}
	return b
}
