package catalog

import (
	"archive/zip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"minedeck/internal/app"
	"minedeck/internal/frpacct"
	"minedeck/internal/inst"
	"minedeck/internal/linkmode"
	"minedeck/internal/mcsrc"
	"minedeck/internal/modpack"
	"minedeck/internal/ops"
	"minedeck/internal/transfer"
	"minedeck/internal/tunnel"
	"minedeck/internal/zipguard"
)

const accessPasswordBcryptCost = 12

var testForceLinuxPlatform bool

func isLinuxHeadless() bool {
	return runtime.GOOS == "linux" || testForceLinuxPlatform
}

func headlessUnsupportedErr(feature string) error {
	return ops.Errorf(400, "Linux 无界面服务端模式不支持「%s」", feature)
}

func worldOwner(cl ops.Caller) string {
	if sid := strings.TrimSpace(cl.SessionID); sid != "" {
		return "sess|" + sid
	}
	return string(cl.Source) + "|" + cl.Actor
}

func checkInstancePortNonLocal(c *cat, caller ops.Caller, port int) error {
	if caller.Local || port == 0 {
		return nil
	}
	if port < 1024 || port > 65535 {
		return ops.Errorf(403, "非本机请求禁止将实例端口设为 %d（只允许 1024 到 65535）", port)
	}
	if c != nil && c.Port > 0 && port == c.Port {
		return ops.Errorf(403, "端口 %d 是 MineDeck 自己的网页端口，不能设为实例端口", port)
	}
	if lp := app.LocalAdminPort(); lp > 0 && port == lp {
		return ops.Errorf(403, "端口 %d 是 MineDeck 自己的本机管理端口，不能设为实例端口", port)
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
	if c == nil || c.Mgr == nil {
		return fmt.Errorf("实例管理尚未就绪，无法校验隧道目标端口 %d", port)
	}
	isVoice := strings.EqualFold(strings.TrimSpace(purpose), tunnel.PurposeVoice)
	for _, i := range c.Mgr.List() {
		if mcsrc.KindOf(i.Core) == mcsrc.KindProxy {
			cp := i.ConnectPort()
			if cp == 0 {
				cp = 25565
			}
			if cp >= 1024 && cp == port {
				return nil
			}
			continue
		}
		if cp := i.ConnectPort(); cp >= 1024 && cp == port {
			return nil
		}
		if gp := i.Port(); gp >= 1024 && gp == port {
			return nil
		}
		if props, err := inst.LoadProps(i.PropsPath()); err == nil {
			if eq, ok := props.Get("enable-query"); ok && strings.EqualFold(strings.TrimSpace(eq), "true") {
				if qv, ok := props.Get("query.port"); ok {
					if qp, perr := strconv.Atoi(strings.TrimSpace(qv)); perr == nil && qp >= 1024 && qp == port {
						return nil
					}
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
						return nil
					}
				}
			}
		} else if isVoice && port == 24454 {
			return nil
		}
	}
	return fmt.Errorf("非本机请求的隧道本地端口 %d 未匹配任何已登记实例的游戏端口或附属端口", port)
}

func checkNonLocalTunnelTarget(c *cat, caller ops.Caller, provider, proxyID, localIP string, localPort int, purpose string, checkProxy bool) error {
	if caller.Local {
		return nil
	}
	if err := tunnel.CheckNonLocalIP(localIP); err != nil {
		return ops.Errorf(403, "%s", err.Error())
	}
	p := strings.ToLower(strings.TrimSpace(provider))
	if checkProxy && (p == frpacct.OpenFrp || p == frpacct.NatFrp || strings.TrimSpace(proxyID) != "") {
		return ops.Errorf(403, "非本机请求禁止在此直接绑定平台隧道 proxyId，请改用账户新建或导入接口以核验本地端口")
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
	if caller.Local || len(raw) == 0 {
		return nil
	}
	jprops := inst.JavaProps(raw)
	pprops := inst.ParseProps(raw)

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

func readFileCappedGuard(path string, limit int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, limit))
}

func readZipFileCappedGuard(f *zip.File, limit int64) ([]byte, error) {
	if f.UncompressedSize64 > uint64(limit) {
		return nil, fmt.Errorf("配置文件超过大小上限")
	}
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	return io.ReadAll(io.LimitReader(rc, limit))
}

// checkServerDirPortsNonLocal 核验待接管目录里的 server.properties 及代理端配置文件（velocity.toml / config.yml）
// 解析出的监听端口，防止非本机调用经 port: 0 或代理核心偷渡特权端口或 MineDeck 自身端口。
func checkServerDirPortsNonLocal(c *cat, caller ops.Caller, dir string, checkServerPort bool) error {
	if caller.Local {
		return nil
	}
	const maxCfg = 1 << 20
	if b, err := readFileCappedGuard(filepath.Join(dir, "velocity.toml"), maxCfg); err == nil {
		for _, p := range parseVelocityBindPorts(b) {
			if err := checkInstancePortNonLocal(c, caller, p); err != nil {
				return err
			}
		}
	}
	if b, err := readFileCappedGuard(filepath.Join(dir, "config.yml"), maxCfg); err == nil {
		for _, p := range parseWaterfallHostPorts(b) {
			if err := checkInstancePortNonLocal(c, caller, p); err != nil {
				return err
			}
		}
	}
	if b, err := readFileCappedGuard(filepath.Join(dir, "server.properties"), maxCfg); err == nil {
		if err := checkServerPropsBytesNonLocal(c, caller, b, checkServerPort, false); err != nil {
			return err
		}
	}
	return nil
}

// checkTransferPackPortsNonLocal 核验交接包（.mdpack）内解析出的端口（含 port: 0 沿用包内端口及代理端配置）。
func checkTransferPackPortsNonLocal(c *cat, caller ops.Caller, zipPath string, sum *transfer.Summary, reqPort int) error {
	if caller.Local {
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
		return nil
	}
	defer zr.Close()
	const maxCfg = 1 << 20
	for _, f := range zr.File {
		name := strings.ToLower(strings.TrimPrefix(strings.ReplaceAll(f.Name, `\`, "/"), "./"))
		switch name {
		case "instance/velocity.toml":
			if b, rerr := readZipFileCappedGuard(f, maxCfg); rerr == nil {
				for _, p := range parseVelocityBindPorts(b) {
					if err := checkInstancePortNonLocal(c, caller, p); err != nil {
						return err
					}
				}
			}
		case "instance/config.yml":
			if b, rerr := readZipFileCappedGuard(f, maxCfg); rerr == nil {
				for _, p := range parseWaterfallHostPorts(b) {
					if err := checkInstancePortNonLocal(c, caller, p); err != nil {
						return err
					}
				}
			}
		case "instance/server.properties":
			if b, rerr := readZipFileCappedGuard(f, maxCfg); rerr == nil {
				if err := checkServerPropsBytesNonLocal(c, caller, b, reqPort == 0 || isProxy, false); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// checkModpackPortsNonLocal 核验整合包或现成服务端压缩包中的端口配置（含代理端 velocity.toml / config.yml、
// 覆盖目录 server.properties 以及 port: 0 或重复 server-port 偷渡场景）。
func checkModpackPortsNonLocal(c *cat, caller ops.Caller, pack *modpack.Pack, reqPort int) error {
	if caller.Local {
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
		return nil
	}
	defer zr.Close()

	var serverPrefix string
	hasServerRoot := pack.Format == modpack.FormatServer
	if hasServerRoot && pack.Root != "" {
		serverPrefix = strings.ToLower(strings.Trim(strings.ReplaceAll(pack.Root, `\`, "/"), "/")) + "/"
	}
	var ovPrefixes []string
	for _, ov := range pack.OverrideDirs {
		ov = strings.Trim(strings.ReplaceAll(ov, `\`, "/"), "/")
		if ov != "" {
			ovPrefixes = append(ovPrefixes, strings.ToLower(ov)+"/")
		}
	}
	isProxy := mcsrc.KindOf(pack.Core) == mcsrc.KindProxy
	const maxCfg = 1 << 20
	for _, f := range zr.File {
		name := strings.ToLower(strings.TrimPrefix(strings.ReplaceAll(f.Name, `\`, "/"), "./"))
		if name == "" || strings.HasSuffix(name, "/") {
			continue
		}
		rel := ""
		fromOverride := false
		if hasServerRoot {
			if serverPrefix == "" {
				rel = name
			} else if strings.HasPrefix(name, serverPrefix) {
				rel = strings.TrimPrefix(name, serverPrefix)
			}
		}
		if rel == "" {
			for _, pref := range ovPrefixes {
				if strings.HasPrefix(name, pref) {
					rel = strings.TrimPrefix(name, pref)
					fromOverride = true
					break
				}
			}
		}
		switch rel {
		case "velocity.toml":
			if b, rerr := readZipFileCappedGuard(f, maxCfg); rerr == nil {
				for _, p := range parseVelocityBindPorts(b) {
					if err := checkInstancePortNonLocal(c, caller, p); err != nil {
						return err
					}
				}
			}
		case "config.yml":
			if b, rerr := readZipFileCappedGuard(f, maxCfg); rerr == nil {
				for _, p := range parseWaterfallHostPorts(b) {
					if err := checkInstancePortNonLocal(c, caller, p); err != nil {
						return err
					}
				}
			}
		case "server.properties":
			if b, rerr := readZipFileCappedGuard(f, maxCfg); rerr == nil {
				// 覆盖目录的 server.properties 不会再被 applyServerProps 改写；FormatServer 传 port: 0 或含重复项时同样必须拦截
				checkAll := fromOverride || reqPort == 0 || isProxy
				if err := checkServerPropsBytesNonLocal(c, caller, b, checkAll, !fromOverride); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func validateRemoteAdoptDir(rawDir string) (string, error) {
	trimmed := strings.TrimSpace(rawDir)
	if trimmed == "" {
		return "", ops.Errorf(403, "远程管理员只允许扫描和接管 imports/ 目录下的一级子目录")
	}
	cleanDir := filepath.Clean(trimmed)
	if !filepath.IsAbs(cleanDir) {
		return "", ops.Errorf(403, "远程管理员只允许扫描和接管 imports/ 目录下的一级子目录")
	}
	importsRoot := filepath.Clean(filepath.Join(app.Base, "imports"))
	rel, err := filepath.Rel(importsRoot, cleanDir)
	if err != nil || rel == "" || rel == "." || rel == ".." || strings.HasPrefix(rel, "..") || strings.ContainsAny(rel, `/\`) {
		return "", ops.Errorf(403, "远程管理员只允许扫描和接管 imports/ 目录下的一级子目录")
	}
	if lst, lerr := os.Lstat(cleanDir); lerr != nil {
		if errors.Is(lerr, fs.ErrPermission) {
			return "", ops.Errorf(403, "读取导入目录权限不足，请在服务器执行：sudo chown -R minedeck:minedeck %s", cleanDir)
		}
		if os.IsNotExist(lerr) {
			return "", ops.Errorf(404, "导入目录不存在：%s", rel)
		}
		return "", ops.Wrap(400, lerr)
	} else if linkmode.IsLink(lst.Mode()) {
		return "", ops.Errorf(403, "不允许接管符号链接目录")
	} else if !lst.IsDir() {
		return "", ops.Errorf(400, "接管目标必须是文件夹")
	}

	realImports, err := inst.RealPathStrict(importsRoot)
	if err != nil {
		if errors.Is(err, fs.ErrPermission) {
			return "", ops.Errorf(403, "读取导入根目录权限不足，请在服务器执行：sudo chown -R minedeck:minedeck %s", importsRoot)
		}
		return "", ops.Errorf(403, "远程管理员只允许扫描和接管 imports/ 目录下的一级子目录")
	}
	realDir, err := inst.RealPathStrict(cleanDir)
	if err != nil {
		if errors.Is(err, fs.ErrPermission) {
			return "", ops.Errorf(403, "读取导入目录权限不足，请在服务器执行：sudo chown -R minedeck:minedeck %s", cleanDir)
		}
		return "", ops.Errorf(403, "接管目录校验失败：%v", err)
	}
	if !inst.InsideReal(realImports, realDir) || inst.SameReal(realImports, realDir) {
		return "", ops.Errorf(403, "接管目录实际落点不在 imports/ 目录内")
	}

	err = filepath.WalkDir(cleanDir, func(path string, d fs.DirEntry, werr error) error {
		if werr != nil {
			if errors.Is(werr, fs.ErrPermission) {
				return ops.Errorf(403, "读取导入目录文件权限不足，请在服务器执行：sudo chown -R minedeck:minedeck %s", cleanDir)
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
				return ops.Errorf(403, "导入目录内包含指向外部位置的符号链接，已拒绝")
			}
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	return cleanDir, nil
}

func validateAccessPassword(pw string) error {
	if utf8.RuneCountInString(pw) < 12 {
		return ops.Errorf(400, "访问密码至少需要 12 个字符")
	}
	if len(pw) > 72 {
		return ops.Errorf(400, "访问密码不能超过 72 字节（避免 bcrypt 静默截断）")
	}
	var hasUpper, hasLower, hasDigit, hasSpecial bool
	runes := []rune(pw)
	distinct := make(map[rune]bool, len(runes))
	for _, r := range runes {
		if unicode.IsControl(r) {
			return ops.Errorf(400, "访问密码不能包含控制字符或换行")
		}
		distinct[r] = true
		switch {
		case unicode.IsUpper(r):
			hasUpper = true
		case unicode.IsLower(r):
			hasLower = true
		case unicode.IsDigit(r):
			hasDigit = true
		default:
			hasSpecial = true
		}
	}
	if len(runes) < 16 {
		classes := 0
		for _, ok := range []bool{hasUpper, hasLower, hasDigit, hasSpecial} {
			if ok {
				classes++
			}
		}
		if classes < 2 {
			return ops.Errorf(400, "12–15 位访问密码须至少包含大写字母、小写字母、数字、特殊符号中的两类")
		}
	}
	if len(distinct) <= 2 || isSimpleRepeat(runes, 1) || isSimpleRepeat(runes, 2) {
		return ops.Errorf(400, "访问密码不能是单一字符或简单双字符重复")
	}
	if hasSequentialDigits(runes, 6) {
		return ops.Errorf(400, "访问密码不能包含连续递增或递减数字串")
	}
	low := strings.ToLower(pw)
	for _, walk := range []string{"qwertyuiop", "poiuytrewq", "asdfghjkl", "lkjhgfdsa", "zxcvbnm", "mnbvcxz", "1qaz2wsx", "qazwsxedc", "1q2w3e4r"} {
		if containsSubstrMinLen(low, walk, 6) {
			return ops.Errorf(400, "访问密码过于常见（包含连续键盘顺手串）")
		}
	}
	compact := strings.Map(func(r rune) rune {
		if r == '-' || r == '_' || r == ' ' || r == '.' {
			return -1
		}
		return unicode.ToLower(r)
	}, pw)
	for _, weak := range []string{"minedeck", "minecraft", "password", "passw0rd", "admin", "qwerty", "letmein", "welcome"} {
		if rest, ok := strings.CutPrefix(compact, weak); ok && isDigitsOrEmpty(rest) {
			return ops.Errorf(400, "访问密码过于常见，请勿使用常见词加简单数字组合")
		}
	}
	return nil
}

func isSimpleRepeat(runes []rune, period int) bool {
	if len(runes) <= period {
		return false
	}
	for i := period; i < len(runes); i++ {
		if runes[i] != runes[i%period] {
			return false
		}
	}
	return true
}

func hasSequentialDigits(runes []rune, minLen int) bool {
	ascRun, descRun := 1, 1
	for i := 1; i < len(runes); i++ {
		prev, cur := runes[i-1], runes[i]
		if prev >= '0' && prev <= '9' && cur >= '0' && cur <= '9' {
			if (cur-prev+10)%10 == 1 {
				ascRun++
			} else {
				ascRun = 1
			}
			if (prev-cur+10)%10 == 1 {
				descRun++
			} else {
				descRun = 1
			}
			if ascRun >= minLen || descRun >= minLen {
				return true
			}
		} else {
			ascRun, descRun = 1, 1
		}
	}
	return false
}

func containsSubstrMinLen(haystack, seq string, minLen int) bool {
	for i := 0; i+minLen <= len(seq); i++ {
		if strings.Contains(haystack, seq[i:i+minLen]) {
			return true
		}
	}
	return false
}

func isDigitsOrEmpty(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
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
