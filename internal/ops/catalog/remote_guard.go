package catalog

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"minedeck/internal/app"
	"minedeck/internal/frpacct"
	"minedeck/internal/inst"
	"minedeck/internal/linkmode"
	"minedeck/internal/ops"
	"minedeck/internal/tunnel"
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
