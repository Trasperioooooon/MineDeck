package assistant

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"minedeck/internal/ai"
	"minedeck/internal/app"
	"minedeck/internal/inst"
	"minedeck/internal/ops"
)

const (
	fileReadOp       = "file.read"
	fileReadToolName = "file_read"

	fileReadSecretText   = "这个文件可能存放密钥、凭据或密码，出于安全原因 MineDeck 始终不允许读取（不受「总是允许」设置影响）。不要再尝试读取它。"
	fileReadBlockedText  = "用户已在「设置 → AI（可选）→ 用量与权限」中将「读取本机其他文件」设为不允许，未读取该文件。不要反复尝试读取 MineDeck 文件夹以外的文件；如需查看，请让用户把该文件作为附件发给你。"
	fileReadRejectedText = "用户拒绝了本次读取请求，没有读取该文件。不要反复请求读取同一个文件；如需其中的信息，请改用文字引导用户自行查看或作为附件发送。"
	fileReadCanceledText = "用户没有处理这张读取文件确认卡片，直接发了新消息，本次读取已取消。"
)

func fileReadPlatformAllowed() bool {
	return !app.IsLinuxHeadless()
}

var fileReadSchema = json.RawMessage(`{"type":"object","properties":{"path":{"type":"string","description":"要读取的本机文本文件完整路径（可使用 <程序目录>、<用户目录>、<用户名> 或 %USERPROFILE% / %APPDATA% / %LOCALAPPDATA% 开头）"},"reason":{"type":"string","description":"说明为什么要读取这个文件（一句话，面向用户，显示在确认卡片上）"}},"required":["path","reason"],"additionalProperties":false}`)

func fileReadTool() ai.Tool {
	return ai.Tool{
		Name: fileReadToolName,
		Description: "读取本机上的文本文件（如游戏客户端日志、启动器日志或配置；只读，单个文件上限 5 MB，最多返回 2 万字，返回前自动脱敏）。" +
			"MineDeck 程序目录内的普通文本文件直接读取；程序目录以外的文件按用户的「读取本机其他文件」设置决定是否先生成确认卡片（存放密钥与密码的文件始终拦截）。" +
			"仅支持文本文件与 .log.gz 归档日志，不要用来读取二进制文件。",
		Schema: fileReadSchema,
	}
}

type fileReadArgs struct {
	Path   string `json:"path"`
	Reason string `json:"reason"`
}

// binaryFileExts 已知的二进制 / 可执行 / 压缩包后缀（.log.gz 在此之前单独放行）。
var binaryFileExts = map[string]bool{
	".exe": true, ".dll": true, ".so": true, ".dylib": true, ".msi": true,
	".jar": true, ".class": true, ".zip": true, ".rar": true, ".7z": true,
	".tar": true, ".gz": true, ".xz": true, ".bz2": true, ".iso": true, ".dmg": true,
	".png": true, ".jpg": true, ".jpeg": true, ".webp": true, ".gif": true, ".bmp": true, ".ico": true,
	".mp3": true, ".mp4": true, ".wav": true, ".ogg": true, ".flac": true, ".avi": true, ".mkv": true,
	".pdf": true, ".doc": true, ".docx": true, ".xls": true, ".xlsx": true, ".ppt": true, ".pptx": true,
	".db": true, ".sqlite": true, ".sqlite3": true, ".dat": true, ".mca": true, ".nbt": true, ".bin": true,
	".woff": true, ".woff2": true, ".ttf": true, ".otf": true,
}

var secretDirSegs = map[string]bool{
	".ssh":            true,
	".gnupg":          true,
	".aws":            true,
	".azure":          true,
	".kube":           true,
	".docker":         true,
	".gcloud":         true,
	".password-store": true,
	"1password":       true,
	"bitwarden":       true,
	"keepass":         true,
	"keepassxc":       true,
	"lastpass":        true,
	"dashlane":        true,
	"enpass":          true,
	"protonpass":      true,
	"electrum":        true,
	"metamask":        true,
	"exodus":          true,
}

var secretPathParts = []string{
	"/google/chrome/user data/",
	"/microsoft/edge/user data/",
	"/brave-browser/user data/",
	"/vivaldi/user data/",
	"/opera software/",
	"/mozilla/firefox/profiles/",
	"/chromium/user data/",
	"/360se/",
	"/qqbrowser/",
	"/appdata/roaming/gnupg/",
	"/appdata/roaming/microsoft/credentials/",
	"/appdata/local/microsoft/credentials/",
	"/appdata/roaming/microsoft/protect/",
	"/appdata/local/microsoft/vault/",
	"/appdata/roaming/microsoft/crypto/",
	"/appdata/roaming/gh/",
	"/.config/gh/",
	"/.config/gcloud/",
	"/.config/rclone/",
	"/windows/system32/config/",
}

var secretFileNames = map[string]bool{
	"secret.key":                             true,
	"secrets.json":                           true,
	"secrets.yaml":                           true,
	"secrets.yml":                            true,
	"secrets.toml":                           true,
	"secrets.ini":                            true,
	"secrets.env":                            true,
	".env":                                   true,
	".npmrc":                                 true,
	".pypirc":                                true,
	".netrc":                                 true,
	".git-credentials":                       true,
	".pgpass":                                true,
	".my.cnf":                                true,
	".htpasswd":                              true,
	"htpasswd":                               true,
	"id_rsa":                                 true,
	"id_ed25519":                             true,
	"id_ecdsa":                               true,
	"id_dsa":                                 true,
	"authorized_keys":                        true,
	"known_hosts":                            true,
	"credentials":                            true,
	"credentials.json":                       true,
	"token.json":                             true,
	"tokens.json":                            true,
	"accounts.json":                          true,
	"launcher_accounts.json":                 true,
	"launcher_accounts_microsoft_store.json": true,
	"launcher_msa_credentials.bin":           true,
	"login data":                             true,
	"cookies":                                true,
	"web data":                               true,
	"local state":                            true,
	"key4.db":                                true,
	"logins.json":                            true,
	"cookies.sqlite":                         true,
	"cert9.db":                               true,
	"wand.dat":                               true,
	"ntds.dit":                               true,
	"shadow":                                 true,
	// MineDeck 远程认证与加密密钥敏感文件
	"local.token":      true,
	"sessions.json":    true,
	"auth-audit.jsonl": true,
	"local.sock":       true,
	// FTP / SFTP 客户端：FileZilla 的站点管理器和最近连接（密码是 base64，脱敏的规则认不出这种 XML 写法），
	// WinSCP 存在程序旁边的设置（密码只做了简单混淆）
	"sitemanager.xml":   true,
	"recentservers.xml": true,
	"winscp.ini":        true,
}

var secretFilePrefixes = []string{
	".env.",
	"secret.key.",
	".secret.key-",
	"secrets.json.",
	"launcher_accounts",
	"launcher_msa_credentials",
	"client_secret",
	"service-account",
	"id_rsa.",
	"id_ed25519.",
	"id_ecdsa.",
	"id_dsa.",
	// Velocity 的转发密钥：整份就是那串密钥，子服靠它认代理端。服务器默认放在程序目录的 servers/ 下面，
	// 程序目录里的文件不问就读，所以必须在名单上。以它开头的也算（自己留的 .bak、改配置时留的「forwarding.secret~时间」）
	"forwarding.secret",
}

var secretFileExts = map[string]bool{
	".secret":   true, // 同上；velocity.toml 的 forwarding-secret-file 可以改成别的名字，常见的还是 .secret 结尾
	".kdbx":     true,
	".kdb":      true,
	".key":      true,
	".pem":      true,
	".p12":      true,
	".pfx":      true,
	".jks":      true,
	".keystore": true,
	".ppk":      true,
	".ovpn":     true,
	".wallet":   true,
	".1pif":     true,
	".opvault":  true,
	".psafe3":   true,
	".rdp":      true,
}

func isUNCOrDevicePath(p string) bool {
	if strings.HasPrefix(p, `\\`) || strings.HasPrefix(p, "//") || strings.HasPrefix(p, `\?`) {
		return true
	}
	return false
}

func hasADSColon(p string) bool {
	start := 0
	if len(p) >= 2 && ((p[0] >= 'A' && p[0] <= 'Z') || (p[0] >= 'a' && p[0] <= 'z')) && p[1] == ':' {
		start = 2
	}
	return strings.ContainsRune(p[start:], ':')
}

func (s *Service) resolveHomeDir() string {
	if s.redact != nil && s.redact.Home != "" {
		return s.redact.Home
	}
	h, _ := os.UserHomeDir()
	return h
}

func (s *Service) resolveAppData(sub string) string {
	home := s.resolveHomeDir()
	envName := "APPDATA"
	if sub == "Local" {
		envName = "LOCALAPPDATA"
	}
	if s.redact == nil || s.redact.Home == "" {
		if v := os.Getenv(envName); v != "" {
			return v
		}
	} else {
		if v := os.Getenv(envName); v != "" && withinFold(s.redact.Home, v) {
			return v
		}
	}
	if home == "" {
		return ""
	}
	return filepath.Join(home, "AppData", sub)
}

// expandUserPath 把 AI 传入的脱敏占位符或常见用户路径前缀还原成真实本机绝对路径，并拒绝 UNC/设备路径与相对路径。
func (s *Service) expandUserPath(raw string) (string, error) {
	p := strings.TrimSpace(raw)
	if len(p) >= 2 && ((p[0] == '"' && p[len(p)-1] == '"') || (p[0] == '\'' && p[len(p)-1] == '\'')) {
		p = strings.TrimSpace(p[1 : len(p)-1])
	}
	if p == "" {
		return "", errors.New("缺少文件路径 path")
	}
	if strings.ContainsRune(p, 0) {
		return "", errors.New("文件路径包含非法字符")
	}
	if isUNCOrDevicePath(p) {
		return "", errors.New("不支持读取网络共享路径或设备路径")
	}

	home := s.resolveHomeDir()
	if s.redact != nil && s.redact.Base != "" {
		p = strings.ReplaceAll(p, phBase, s.redact.Base)
	}
	if home != "" {
		p = strings.ReplaceAll(p, phHome, home)
	}
	if s.redact != nil && s.redact.User != "" {
		p = strings.ReplaceAll(p, phUser, s.redact.User)
	}

	if home != "" {
		if p == "~" {
			p = home
		} else if strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`) {
			p = filepath.Join(home, p[2:])
		}
		p = replaceFold(p, "%USERPROFILE%", home)
	}
	if ad := s.resolveAppData("Roaming"); ad != "" {
		p = replaceFold(p, "%APPDATA%", ad)
	}
	if lad := s.resolveAppData("Local"); lad != "" {
		p = replaceFold(p, "%LOCALAPPDATA%", lad)
	}

	for _, ph := range []string{phBase, phHome, phUser, phComputer, phIP} {
		if strings.Contains(p, ph) {
			return "", errors.New("路径里仍有无法还原的占位符，请使用完整路径或 <程序目录> / <用户目录>")
		}
	}
	if isUNCOrDevicePath(p) {
		return "", errors.New("不支持读取网络共享路径或设备路径")
	}
	if hasADSColon(p) {
		return "", errors.New("不支持读取带备用数据流的路径")
	}

	cleaned := filepath.Clean(filepath.FromSlash(p))
	if !filepath.IsAbs(cleaned) {
		return "", errors.New("必须提供完整绝对路径")
	}
	if isUNCOrDevicePath(cleaned) {
		return "", errors.New("不支持读取网络共享路径或设备路径")
	}
	return cleaned, nil
}

// withinFold 按写法判断 p 是不是 base 本身或者在它里面（不碰磁盘、不分大小写）。只用来挡（宁可多挡）和认环境变量，
// 不用来放行：放行看的是打开以后问出来的真实位置（见 insideBase）。
func withinFold(base, p string) bool {
	if base == "" || p == "" {
		return false
	}
	b := strings.ToLower(filepath.Clean(base))
	t := strings.ToLower(filepath.Clean(p))
	if t == b {
		return true
	}
	if !strings.HasSuffix(b, string(filepath.Separator)) {
		b += string(filepath.Separator)
	}
	return strings.HasPrefix(t, b)
}

// protectedMatch p 是不是 prot 本身、它的备份（原名后面接点的，如「tunnels.json.bak-…」），或者在 prot 这个文件夹里。不分大小写。
func protectedMatch(prot, p string) bool {
	if prot == "" || p == "" {
		return false
	}
	return withinFold(prot, p) || strings.HasPrefix(strings.ToLower(filepath.Clean(p)), strings.ToLower(filepath.Clean(prot))+".")
}

// winTrimmed 照 Windows 打开文件时的规矩，把每一级末尾的点和空格去掉以后的写法（打开「secrets.json 」「.ssh.\config」
// 打开的是「secrets.json」「.ssh\config」）。只拿来查名单，宁可多拦，不拿来打开。
func winTrimmed(p string) string {
	p = filepath.Clean(p)
	vol := filepath.VolumeName(p)
	parts := strings.Split(p[len(vol):], string(filepath.Separator))
	for i, s := range parts {
		if s == "" {
			continue
		}
		if t := strings.TrimRight(s, ". "); t != "" {
			parts[i] = t
		} else {
			parts[i] = "." // 只有点和空格的一级（「. 」「...」）打开时等于没有：交给下面的 Clean 去掉，别让它遮住前一级的文件名
		}
	}
	return filepath.Clean(vol + strings.Join(parts, string(filepath.Separator)))
}

// realForms prot 解开以后的写法，两种都要：它自己解开（它本身是链接时只有这样对得上），和它所在的文件夹解开以后接上名字
// （它在、却打不开的时候只有这样查得清）。都查不清时为空。
func realForms(prot string) []string {
	prot = filepath.Clean(prot)
	var out []string
	if rp, err := inst.RealPathStrict(prot); err == nil {
		out = append(out, rp)
	}
	if dir, err := inst.RealPathStrict(filepath.Dir(prot)); err == nil {
		out = append(out, filepath.Join(dir, filepath.Base(prot)))
	}
	return out
}

// isSecretName 按名字认存放密钥、凭据、密码库和浏览器资料的文件：敏感的文件夹、路径片段、文件名和后缀。
func isSecretName(p string) bool {
	if p == "" {
		return false
	}
	norm := strings.ToLower(strings.ReplaceAll(filepath.Clean(p), `\`, "/"))
	segs := strings.Split(norm, "/")

	// 敏感目录段（如 .ssh / .gnupg / .aws / 密码管理器）
	for i, seg := range segs[:len(segs)-1] {
		if secretDirSegs[seg] {
			return true
		}
		// 改配置时留的备份里有旧的转发密钥和主配置全文。整个文件夹不给读文件工具读。
		if seg == ".minedeck" && i+1 < len(segs)-1 && segs[i+1] == "config-backups" {
			return true
		}
	}

	// 浏览器用户数据、系统凭据库与常见密钥路径
	wrapped := "/" + norm + "/"
	for _, part := range secretPathParts {
		if strings.Contains(wrapped, part) {
			return true
		}
	}

	// 文件名与扩展名
	fileName := segs[len(segs)-1]
	if secretFileNames[fileName] {
		return true
	}
	for _, pre := range secretFilePrefixes {
		if strings.HasPrefix(fileName, pre) {
			return true
		}
	}
	return secretFileExts[filepath.Ext(fileName)]
}

// inModTokenDir p 是不是在 config/minedeck 里面：那里是 MineDeck 连配套模组用的令牌（ops.ModTokenDir），整个文件夹不给 AI 读，
// 和 instance.config.read 一样。脱敏靠不住：令牌是用户自己填的纯数字、用空格当分隔符、折成两行时都遮不掉。
// base 是程序目录（和 p 同一种写法）：p 在它里面时只看里面那一段，程序正好装在叫 config\minedeck 的文件夹里也不会全被挡住。
func inModTokenDir(base, p string) bool {
	low := strings.ToLower(filepath.Clean(p))
	if withinFold(base, p) {
		low = strings.TrimPrefix(low, strings.ToLower(filepath.Clean(base)))
	}
	return strings.Contains("/"+strings.ReplaceAll(low, `\`, "/"), "/"+ops.ModTokenDir+"/")
}

// isSecretPath 打开之前按 AI 给的写法查一次（不探测文件在不在）：MineDeck 自己的敏感文件，加上按名字认的那些。
// 每一级末尾带点或空格的写法也照去掉以后的样子查，免得拿它试出密钥文件在不在。
func (s *Service) isSecretPath(p string) bool {
	base := ""
	if s.redact != nil {
		base = s.redact.Base
	}
	for _, q := range []string{p, winTrimmed(p)} {
		if isSecretName(q) || inModTokenDir(base, q) {
			return true
		}
		for _, prot := range s.protected {
			if protectedMatch(prot, q) {
				return true
			}
		}
	}
	return false
}

// isSecretReal 打开以后按问出来的真实位置再查一次：8.3 短名、目录联接这些写法只有这一次认得出。
// MineDeck 自己的那几个文件也各自解开以后再比（程序目录在目录联接下面时，写法和真实位置对不上）。
func (s *Service) isSecretReal(real string) bool {
	base := ""
	if s.redact != nil && s.redact.Base != "" {
		if rb, err := inst.RealPathStrict(s.redact.Base); err == nil {
			base = rb
		}
	}
	if isSecretName(real) || inModTokenDir(base, real) {
		return true
	}
	for _, prot := range s.protected {
		for _, rp := range realForms(prot) {
			if protectedMatch(rp, real) {
				return true
			}
		}
	}
	return false
}

// insideBase 真实位置在不在 MineDeck 程序目录里。这一条是放行用的，逐字比较（inst.InsideReal），查不清就算不在。
func (s *Service) insideBase(real string) bool {
	if s.redact == nil || s.redact.Base == "" {
		return false
	}
	root, err := inst.RealPathStrict(s.redact.Base)
	return err == nil && inst.InsideReal(root, real)
}

func isKnownBinaryPath(p string) bool {
	low := strings.ToLower(filepath.Base(p))
	if strings.HasSuffix(low, ".log.gz") {
		return false
	}
	return binaryFileExts[strings.ToLower(filepath.Ext(low))]
}

func shortReadLabel(p string) string {
	clean := filepath.Clean(p)
	base := filepath.Base(clean)
	parent := filepath.Base(filepath.Dir(clean))
	lowBase := strings.ToLower(base)
	if parent != "" && parent != "." && parent != string(filepath.Separator) {
		if strings.HasPrefix(parent, ".") || lowBase == "config" || lowBase == "credentials" || lowBase == "settings.json" {
			return parent + string(filepath.Separator) + base
		}
	}
	return base
}

// errSecretFile 要读的是存放密钥、凭据或密码的文件：不论哪一档都不读。
var errSecretFile = errors.New("secret file")

// hostFile 查过、打开着的本机文件。
type hostFile struct {
	*os.File
	real   string // 打开以后问出来的真实位置（设备路径，只拿来比较和认后缀，不显示、不交给 AI）
	size   int64
	inside bool // 实际落在 MineDeck 程序目录里
}

// openHostFile 打开 AI 要读的文件，读之前的检查全在这里，按这个顺序：
//  1. 按写法查名单（打开之前，不探测文件在不在）；
//  2. 必须是普通文件（先 Stat：挡掉文件夹和 CON、COM1 这类设备名，不去打开它们）；
//  3. 打开，按打开以后的句柄问系统它实际在哪（inst.OpenReal），按真实位置再查一次名单；
//  4. 大小和二进制后缀（按真实的文件名认）。
//
// 拦下时返回 errSecretFile，别的问题返回给 AI 看的一句话。之后从返回的文件读：查过的就是读的那一个，中间有人把上一级
// 换成指到别处的目录联接也骗不过去。挂卡片等用户批准时不留着文件，批准以后按路径重新走一遍。
func (s *Service) openHostFile(path string) (*hostFile, error) {
	if s.isSecretPath(path) {
		return nil, errSecretFile
	}
	info, err := os.Stat(path)
	if err != nil {
		return nil, accessErr(err)
	}
	if info.IsDir() {
		return nil, errors.New("这是一个文件夹，只能读取单个文本文件")
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("只能读取普通文本文件")
	}
	f, real, err := inst.OpenReal(path)
	if errors.Is(err, inst.ErrRealPath) {
		return nil, errors.New("查不清这个文件实际在哪里，没有读取")
	}
	if err != nil {
		return nil, accessErr(err)
	}
	fail := func(e error) (*hostFile, error) {
		f.Close()
		return nil, e
	}
	if s.isSecretReal(real) {
		return fail(errSecretFile)
	}
	if info, err = f.Stat(); err != nil {
		return fail(errors.New("无法读取文件信息"))
	}
	if !info.Mode().IsRegular() {
		return fail(errors.New("只能读取普通文本文件"))
	}
	if info.Size() > MaxTextBytes {
		return fail(fmt.Errorf("文件超过 5 MB 上限（%s），无法直接读取", formatBytesShort(info.Size())))
	}
	if isKnownBinaryPath(real) {
		return fail(errors.New("不支持读取二进制、压缩包或可执行文件，仅支持文本文件与 .log.gz"))
	}
	return &hostFile{File: f, real: real, size: info.Size(), inside: s.insideBase(real)}, nil
}

// accessErr 打不开、查不到时给 AI 看的一句话（不带路径）。
func accessErr(err error) error {
	switch {
	case errors.Is(err, os.ErrNotExist):
		return errors.New("找不到这个文件")
	case errors.Is(err, os.ErrPermission):
		return errors.New("没有权限访问这个文件")
	}
	return errors.New("无法访问这个文件")
}

// formatHostFile 从打开着的文件读出内容，整理成交给 AI 的样子：.log.gz 先解压（按真实的文件名认），解码、截到 2 万字
// （.log、.txt、.log.gz 留末尾，别的留开头）、脱敏，外面加数据边界。display 是开头那一行写的路径（AI 请求的写法，脱敏后）。
func (s *Service) formatHostFile(hf *hostFile, display string) (string, error) {
	low := strings.ToLower(hf.real)
	var raw []byte
	var err error
	var keepTail bool
	if strings.HasSuffix(low, ".log.gz") {
		gz, err := gzip.NewReader(io.LimitReader(hf, MaxTextBytes+1))
		if err != nil {
			return "", errors.New("无法解压这个 .log.gz 文件（文件已损坏或不是 gzip 格式）")
		}
		defer gz.Close()
		raw, err = io.ReadAll(io.LimitReader(gz, MaxTextBytes+1))
		if err != nil {
			return "", errors.New("解压 .log.gz 失败（文件已损坏）")
		}
		if len(raw) > MaxTextBytes {
			return "", errors.New("这个 .log.gz 解压后超过 5 MB 上限，无法直接读取")
		}
		keepTail = true
	} else {
		raw, err = io.ReadAll(io.LimitReader(hf, MaxTextBytes+1))
		if err != nil {
			return "", errors.New("读取文件内容失败")
		}
		if len(raw) > MaxTextBytes {
			return "", errors.New("文件超过 5 MB 上限，无法直接读取")
		}
		keepTail = tailExts[strings.ToLower(filepath.Ext(low))]
	}

	sample := raw
	if len(sample) > 8192 {
		sample = sample[:8192]
	}
	if bytes.IndexByte(sample, 0) >= 0 {
		return "", errors.New("文件看起来是二进制内容，无法当文本读取")
	}

	text := decodeTextBytes(raw)
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")

	// 先脱敏再截（见 clipRedacted）。整个结果不超过单个工具结果的 64 KB：正文的字节上限按开头那一行（路径脱敏以后的实际长度）、
	// 两道边界标记现算，再留 256 字节给截断说明（最长不到 100 字节）
	head := fmt.Sprintf("【本机文件：%s】\n%s\n", s.redact.Text(display), dataBegin)
	tail := "\n" + dataEnd
	clipped, total, kept, cut, _ := clipRedacted(s.redact, text, keepTail, max(maxResult-len(head)-len(tail)-256, 1))
	body := clipped
	if cut {
		if keepTail {
			body = fmt.Sprintf("…（前略，共 %d 字，已取末尾 %d 字）\n%s", total, kept, clipped)
		} else {
			body = fmt.Sprintf("%s\n…（后略，共 %d 字，已取开头 %d 字）", clipped, total, kept)
		}
	}
	return head + body + tail, nil
}

// runFileRead 处理 AI 调用的 file_read 工具（仅本机助手会话）。
func (s *Service) runFileRead(sess *Session, w *Wait, ti *ToolItem, tc ai.ToolCall) {
	if !fileReadPlatformAllowed() {
		s.finishFileReadError(sess, w, ti, tc.ID, "Linux 服务端模式下已关闭读取主机其它文件的 file_read 工具")
		return
	}
	var args fileReadArgs
	if err := json.Unmarshal(tc.Args, &args); err != nil {
		s.finishFileReadError(sess, w, ti, tc.ID, "参数格式不对，请提供 path 和 reason")
		return
	}
	reason := strings.TrimSpace(args.Reason)
	if reason == "" {
		reason = "查看文件内容以协助排查问题"
	}
	if utf8.RuneCountInString(reason) > 300 {
		reason = string([]rune(reason)[:300]) + "…"
	}

	cleanPath, err := s.expandUserPath(args.Path)
	if err != nil {
		s.finishFileReadError(sess, w, ti, tc.ID, err.Error())
		return
	}

	hf, err := s.openHostFile(cleanPath)
	switch {
	case errors.Is(err, errSecretFile):
		s.finishFileReadRow(sess, w, ti, tc.ID, "secret", cleanPath, 0, reason, fileReadSecretText, true)
		return
	case err != nil:
		s.finishFileReadError(sess, w, ti, tc.ID, err.Error())
		return
	}
	defer hf.Close()

	// MineDeck 程序目录里（按真实位置算）的普通文本文件直接读，不问
	if hf.inside {
		content, err := s.formatHostFile(hf, cleanPath)
		if err != nil {
			s.finishFileReadError(sess, w, ti, tc.ID, err.Error())
			return
		}
		sess.mu.Lock()
		ti.Status = "done"
		ti.Sent = content
		w.Results[tc.ID] = ai.ToolResult{ID: tc.ID, Content: content}
		sess.mu.Unlock()
		return
	}

	// 程序目录以外的文件：按「读取本机其他文件」三档处理
	switch s.ai.ReadFiles() {
	case ai.ReadFilesNever:
		s.finishFileReadRow(sess, w, ti, tc.ID, "blocked", cleanPath, hf.size, reason, fileReadBlockedText, true)

	case ai.ReadFilesAlways:
		t0 := time.Now()
		content, err := s.formatHostFile(hf, cleanPath)
		s.recordHostRead(sess.caller(), cleanPath, hostReadBySetting, err, time.Since(t0))
		if err != nil {
			s.finishFileReadError(sess, w, ti, tc.ID, err.Error())
			return
		}
		s.finishFileReadRow(sess, w, ti, tc.ID, "auto", cleanPath, hf.size, reason, content, false)

	default: // ai.ReadFilesAsk：挂一张不过期的卡片，批准以后按路径重新打开、重新查一遍再读
		rid := newID("rd_")
		label := shortReadLabel(cleanPath)
		sess.mu.Lock()
		if w.Reads == nil {
			w.Reads = map[string]*PendingRead{}
		}
		w.Reads[rid] = &PendingRead{ID: rid, CallID: tc.ID, Path: cleanPath, Real: hf.real, Label: label, Size: hf.size, Why: reason}
		ti.Status = "pending"
		ti.Proposal = &ProposalView{
			ID:    rid,
			Kind:  "read",
			Op:    fileReadOp,
			Title: "读取本机文件",
			Level: "R",
			Path:  cleanPath,
			Label: label,
			Size:  hf.size,
			Why:   reason,
		}
		sess.mu.Unlock()
	}
}

func (s *Service) finishFileReadError(sess *Session, w *Wait, ti *ToolItem, callID, msg string) {
	msg = s.redact.Text(msg)
	sess.mu.Lock()
	ti.Status = "error"
	ti.Error = msg
	ti.Sent = msg
	w.Results[callID] = ai.ToolResult{ID: callID, IsError: true, Content: msg}
	sess.mu.Unlock()
}

func (s *Service) finishFileReadRow(sess *Session, w *Wait, ti *ToolItem, callID, status, displayPath string, size int64, why, content string, isErr bool) {
	rid := newID("rd_")
	label := shortReadLabel(displayPath)
	sess.mu.Lock()
	ti.Status = status
	ti.Sent = content
	if isErr {
		ti.Error = content
	}
	ti.Proposal = &ProposalView{
		ID:      rid,
		Kind:    "read",
		Op:      fileReadOp,
		Title:   "读取本机文件",
		Level:   "R",
		Path:    displayPath,
		Label:   label,
		Size:    size,
		Why:     why,
		Outcome: status,
	}
	w.Results[callID] = ai.ToolResult{ID: callID, IsError: isErr, Content: content}
	sess.mu.Unlock()
}

// setReadOutcome 更新界面条目上的文件读取结果（调用方持有 sess.mu）。
func setReadOutcome(sess *Session, readID, status, sent, errText string) *Item {
	for _, it := range sess.Items {
		for _, t := range it.Tools {
			if t.Proposal != nil && t.Proposal.ID == readID {
				t.Status = status
				t.Sent = sent
				t.Error = errText
				t.Proposal.Outcome = status
				t.Proposal.Error = errText
				return it
			}
		}
	}
	return nil
}

// hostReadBySetting 操作记录里 allow 的值：「设置 → AI → 用量与权限」里「读取本机其他文件」设成了总是允许，AI 直接读的。
const hostReadBySetting = "setting"

// recordHostRead AI 读 MineDeck 文件夹以外的文件，记一条操作记录（作者 12-01 定）：只记脱敏后的路径、怎么放行的、成没成，
// 不记文件内容。allow 是 setting（设置里总是允许、AI 直接读的，记在 AI 的会话名下），或者卡片上人点的 once / always（记在
// 点的人名下，带上会话）。操作层本来只记写操作；这一条是因为读的是用户自己的私人文件，事后要查得到 AI 读过什么。
// 程序目录里的文件不记；请求时就被名单拦下的、设成不允许的、用户拒绝的都没读，也不记。批准以后重新查一遍才被拦下、
// 或者落点变了没读的，记成失败。
func (s *Service) recordHostRead(c ops.Caller, path, allow string, err error, d time.Duration) {
	s.reg.Record(c, fileReadOp, ops.ArgsOf(map[string]string{"path": s.redact.Text(path), "allow": allow}), err, d)
}

// readFilesSetOp 「设置 → AI → 用量与权限」里改「读取本机其他文件」那一项的操作（internal/ops/catalog/settings_ops.go）。卡片上点
// 「总是允许读取」改的是同一项设置，不经操作层，照这个名字补一条操作记录，事后查得到是谁、在哪个会话里打开的。
const readFilesSetOp = "ai.readfiles.set"

// readApproved 用户批准以后读：按路径重新打开、重新查一遍（同 openHostFile），落点还得是挂卡片时的那一个（wantReal，
// 空的是老版本存下的卡片，不比）——挂卡片到现在这段时间里路径被改指到别处，哪怕不在名单上也不读。两个落点都是按句柄问出来、
// 大小写照磁盘上的，用 inst.SameReal 比：逐字比较，卡片隔了一次重启、卷换了编号也认得出是同一个文件。
// 读到了状态记成这次的决定（once / always）。
func (s *Service) readApproved(path, wantReal, decision string) (status, content, errText string, isErr bool) {
	hf, err := s.openHostFile(path)
	if errors.Is(err, errSecretFile) {
		return "secret", fileReadSecretText, fileReadSecretText, true
	}
	if err == nil {
		defer hf.Close()
		if wantReal != "" && !inst.SameReal(hf.real, wantReal) {
			err = errors.New("确认卡片挂出来以后，这个路径已经指到别的文件了，没有读取；需要的话请重新请求读取")
		} else {
			var body string
			if body, err = s.formatHostFile(hf, path); err == nil {
				return decision, body, "", false
			}
		}
	}
	msg := s.redact.Text("读取失败：" + err.Error())
	return "error", msg, msg, true
}

// DecideFileRead 处理用户对本机文件读取确认卡片的决定（once / always / reject，仅本机）。
func (s *Service) DecideFileRead(who ops.Caller, sessID, readID, decision string) (*View, error) {
	if !fileReadPlatformAllowed() {
		return nil, ops.Errorf(403, "Linux 服务端模式下已关闭读取主机其它文件")
	}
	if !who.Source.Human() || !who.Local {
		return nil, ops.Errorf(403, "读取本机文件的确认只能在主机上操作")
	}
	switch decision {
	case "once", "always", "reject":
	default:
		return nil, ops.Errorf(400, "未知的决定：%s", decision)
	}
	sess, err := s.get(who, sessID)
	if err != nil {
		return nil, err
	}
	if !sess.Origin.Local {
		return nil, ops.Errorf(403, "局域网会话不能读取本机文件")
	}

	sess.mu.Lock()
	w := sess.Wait
	if w == nil || w.Reads == nil {
		sess.mu.Unlock()
		return nil, ops.Errorf(404, "这张读取确认卡片不存在或已处理")
	}
	pr, ok := w.Reads[readID]
	if !ok {
		sess.mu.Unlock()
		return nil, ops.Errorf(404, "这张读取确认卡片不存在或已处理")
	}
	if _, done := w.Results[pr.CallID]; done || pr.deciding {
		sess.mu.Unlock()
		return nil, ops.Errorf(409, "这张读取确认卡片已经处理过了")
	}
	pr.deciding = true
	pathCopy, realCopy := pr.Path, pr.Real
	callID := pr.CallID
	sess.mu.Unlock()

	if decision == "always" {
		t0 := time.Now()
		err := s.ai.SetReadFiles(ai.ReadFilesAlways)
		c := who
		c.Session = sess.ID
		s.reg.Record(c, readFilesSetOp, ops.ArgsOf(map[string]string{"mode": string(ai.ReadFilesAlways)}), err, time.Since(t0))
		if err != nil {
			sess.mu.Lock()
			pr.deciding = false
			sess.mu.Unlock()
			return nil, ops.Wrap(500, err)
		}
	}

	var status, content, errText string
	var isErr bool
	if decision == "reject" {
		status = "rejected"
		content = fileReadRejectedText
		isErr = true
	} else {
		t0 := time.Now()
		status, content, errText, isErr = s.readApproved(pathCopy, realCopy, decision)
		var readErr error
		if isErr {
			readErr = errors.New(errText)
		}
		c := who
		c.Session = sess.ID
		s.recordHostRead(c, pathCopy, decision, readErr, time.Since(t0))
	}

	sess.mu.Lock()
	pr.deciding = false
	if sess.Wait != w {
		v := s.viewLocked(sess)
		sess.mu.Unlock()
		return v, nil
	}
	w.Results[callID] = ai.ToolResult{ID: callID, IsError: isErr, Content: content}
	it := setReadOutcome(sess, readID, status, content, errText)
	all := len(w.Results) == len(w.Calls)
	w.resumePending = all && sess.busy
	sess.Updated = s.now()
	_ = s.saveLocked(sess)
	busy := sess.busy
	v := s.viewLocked(sess)
	sess.mu.Unlock()

	if it != nil {
		s.publishItem(sess, it)
	}
	if !all {
		s.publishState(sess)
	} else if !busy {
		s.resume(sess)
	}
	return v, nil
}
