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
	"runtime"
	"strings"
	"unicode/utf8"

	"minedeck/internal/ai"
	"minedeck/internal/ops"
)

const (
	fileReadOp       = "file.read"
	fileReadToolName = "file_read"

	fileReadSecretText   = "这个文件可能存放密钥、凭据或密码，出于安全原因 MineDeck 始终不允许读取（不受「总是允许」设置影响）。不要再尝试读取它。"
	fileReadBlockedText  = "用户已在「设置 → AI」中将「读取本机其他文件」设为不允许，未读取该文件。不要反复尝试读取 MineDeck 文件夹以外的文件；如需查看，请让用户把该文件作为附件发给你。"
	fileReadRejectedText = "用户拒绝了本次读取请求，没有读取该文件。不要反复请求读取同一个文件；如需其中的信息，请改用文字引导用户自行查看或作为附件发送。"
	fileReadCanceledText = "用户没有处理这张读取文件确认卡片，直接发了新消息，本次读取已取消。"
)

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
}

var secretFilePrefixes = []string{
	".env.",
	"secrets.json.",
	"launcher_accounts",
	"launcher_msa_credentials",
	"client_secret",
	"service-account",
	"id_rsa.",
	"id_ed25519.",
	"id_ecdsa.",
	"id_dsa.",
}

var secretFileExts = map[string]bool{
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
		if v := os.Getenv(envName); v != "" && isSubPath(s.redact.Home, v) {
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

func normPathForCmp(p string) string {
	c := filepath.Clean(p)
	if runtime.GOOS == "windows" {
		c = strings.ToLower(c)
	}
	return c
}

func isSubPath(base, target string) bool {
	if base == "" || target == "" {
		return false
	}
	b := normPathForCmp(base)
	t := normPathForCmp(target)
	if t == b {
		return true
	}
	sep := string(filepath.Separator)
	if !strings.HasSuffix(b, sep) {
		b += sep
	}
	return strings.HasPrefix(t, b)
}

func resolveEvalBase(base string) string {
	if base == "" {
		return ""
	}
	if real, err := filepath.EvalSymlinks(base); err == nil {
		return filepath.Clean(real)
	}
	return filepath.Clean(base)
}

// isSecretFile 判定目标路径是否属于始终拒绝读取的密钥、凭据、密码库或浏览器配置。
func isSecretFile(p, base string) bool {
	if p == "" {
		return false
	}
	clean := filepath.Clean(p)
	norm := strings.ToLower(strings.ReplaceAll(clean, `\`, "/"))
	segs := strings.Split(norm, "/")
	if len(segs) == 0 {
		return false
	}

	// 1. MineDeck 自身存放密钥与敏感配置的文件
	if base != "" && isSubPath(base, clean) {
		nb := normPathForCmp(base)
		nc := normPathForCmp(clean)
		rel := strings.TrimPrefix(strings.TrimPrefix(nc, nb), string(filepath.Separator))
		relNorm := strings.ToLower(strings.ReplaceAll(rel, `\`, "/"))
		switch {
		case relNorm == "data/secrets.json", strings.HasPrefix(relNorm, "data/secrets.json."):
			return true
		case relNorm == "data/config.json", strings.HasPrefix(relNorm, "data/config.json."):
			return true
		case relNorm == "data/tunnels.json", strings.HasPrefix(relNorm, "data/tunnels.json."):
			return true
		case relNorm == "data/accounts.json":
			return true
		case relNorm == "data/mcp", strings.HasPrefix(relNorm, "data/mcp/"):
			return true
		}
	}

	// 2. 敏感目录段（如 .ssh / .gnupg / .aws / 密码管理器）
	for _, seg := range segs[:len(segs)-1] {
		if secretDirSegs[seg] {
			return true
		}
	}

	// 3. 浏览器用户数据、系统凭据库与常见密钥路径
	wrapped := "/" + norm + "/"
	for _, part := range secretPathParts {
		if strings.Contains(wrapped, part) {
			return true
		}
	}

	// 4. 文件名与扩展名
	fileName := segs[len(segs)-1]
	if secretFileNames[fileName] {
		return true
	}
	for _, pre := range secretFilePrefixes {
		if strings.HasPrefix(fileName, pre) {
			return true
		}
	}
	if secretFileExts[strings.ToLower(filepath.Ext(fileName))] {
		return true
	}
	return false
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

func (s *Service) readAndFormatHostFile(realPath string) (string, error) {
	f, err := os.Open(realPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", errors.New("找不到这个文件")
		}
		if errors.Is(err, os.ErrPermission) {
			return "", errors.New("没有权限读取这个文件")
		}
		return "", errors.New("无法打开这个文件")
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		return "", errors.New("无法读取文件信息")
	}
	if info.IsDir() || !info.Mode().IsRegular() {
		return "", errors.New("只能读取普通文本文件")
	}
	if info.Size() > MaxTextBytes {
		return "", fmt.Errorf("文件超过 5 MB 上限（%s），无法直接读取", formatBytesShort(info.Size()))
	}

	low := strings.ToLower(realPath)
	var raw []byte
	var keepTail bool
	if strings.HasSuffix(low, ".log.gz") {
		gz, err := gzip.NewReader(io.LimitReader(f, MaxTextBytes+1))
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
		raw, err = io.ReadAll(io.LimitReader(f, MaxTextBytes+1))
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

	runes := []rune(text)
	total := len(runes)
	body := text
	if total > MaxFileRunes {
		if keepTail {
			body = fmt.Sprintf("…（前略，共 %d 字，已取末尾 %d 字）\n%s", total, MaxFileRunes, string(runes[total-MaxFileRunes:]))
		} else {
			body = fmt.Sprintf("%s\n…（后略，共 %d 字，已取开头 %d 字）", string(runes[:MaxFileRunes]), total, MaxFileRunes)
		}
	}

	redactedPath := s.redact.Text(realPath)
	redactedBody := s.redact.Text(body)
	return fmt.Sprintf("【本机文件：%s】\n%s\n%s\n%s", redactedPath, dataBegin, redactedBody, dataEnd), nil
}

// runFileRead 处理 AI 调用的 file_read 工具（仅本机助手会话）。
func (s *Service) runFileRead(sess *Session, w *Wait, ti *ToolItem, tc ai.ToolCall) {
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

	base := ""
	if s.redact != nil {
		base = s.redact.Base
	}
	realBase := resolveEvalBase(base)

	// 1. 词法级敏感文件拦截（在 os.Stat 之前，不探测也不暴露文件是否存在）
	if isSecretFile(cleanPath, base) || (realBase != "" && isSecretFile(cleanPath, realBase)) {
		s.finishFileReadRow(sess, w, ti, tc.ID, "secret", cleanPath, 0, reason, fileReadSecretText, true)
		return
	}

	// 2. 元数据检查与符号链接解析
	info, err := os.Stat(cleanPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			s.finishFileReadError(sess, w, ti, tc.ID, "找不到这个文件")
		} else if errors.Is(err, os.ErrPermission) {
			s.finishFileReadError(sess, w, ti, tc.ID, "没有权限访问这个文件")
		} else {
			s.finishFileReadError(sess, w, ti, tc.ID, "无法访问这个文件")
		}
		return
	}
	if info.IsDir() {
		s.finishFileReadError(sess, w, ti, tc.ID, "这是一个文件夹，只能读取单个文本文件")
		return
	}
	if !info.Mode().IsRegular() {
		s.finishFileReadError(sess, w, ti, tc.ID, "只能读取普通文本文件")
		return
	}
	realPath, err := filepath.EvalSymlinks(cleanPath)
	if err != nil {
		s.finishFileReadError(sess, w, ti, tc.ID, "无法解析该文件的真实路径")
		return
	}
	realPath = filepath.Clean(realPath)

	// 3. 解析符号链接 / Junction 后再次核对敏感文件黑名单
	if isSecretFile(realPath, base) || (realBase != "" && isSecretFile(realPath, realBase)) {
		s.finishFileReadRow(sess, w, ti, tc.ID, "secret", cleanPath, 0, reason, fileReadSecretText, true)
		return
	}

	if info.Size() > MaxTextBytes {
		s.finishFileReadError(sess, w, ti, tc.ID, fmt.Sprintf("文件超过 5 MB 上限（%s），无法直接读取", formatBytesShort(info.Size())))
		return
	}
	if isKnownBinaryPath(realPath) || isKnownBinaryPath(cleanPath) {
		s.finishFileReadError(sess, w, ti, tc.ID, "不支持读取二进制、压缩包或可执行文件，仅支持文本文件与 .log.gz")
		return
	}

	// 4. MineDeck 目录内普通文本文件直接读取，无需询问
	if realBase != "" && isSubPath(realBase, realPath) {
		content, err := s.readAndFormatHostFile(realPath)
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

	// 5. MineDeck 目录以外的文件：按「读取本机其他文件」三档策略处理
	switch s.ai.ReadFiles() {
	case ai.ReadFilesNever:
		s.finishFileReadRow(sess, w, ti, tc.ID, "blocked", cleanPath, info.Size(), reason, fileReadBlockedText, true)
		return

	case ai.ReadFilesAlways:
		content, err := s.readAndFormatHostFile(realPath)
		if err != nil {
			s.finishFileReadError(sess, w, ti, tc.ID, err.Error())
			return
		}
		s.finishFileReadRow(sess, w, ti, tc.ID, "auto", cleanPath, info.Size(), reason, content, false)
		return

	default: // ai.ReadFilesAsk
		rid := newID("rd_")
		label := shortReadLabel(cleanPath)
		sess.mu.Lock()
		if w.Reads == nil {
			w.Reads = map[string]*PendingRead{}
		}
		w.Reads[rid] = &PendingRead{
			ID:       rid,
			CallID:   tc.ID,
			Path:     cleanPath,
			RealPath: realPath,
			Label:    label,
			Size:     info.Size(),
			Why:      reason,
		}
		ti.Status = "pending"
		ti.Proposal = &ProposalView{
			ID:    rid,
			Kind:  "read",
			Op:    fileReadOp,
			Title: "读取本机文件",
			Level: "R",
			Path:  cleanPath,
			Label: label,
			Size:  info.Size(),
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

// DecideFileRead 处理用户对本机文件读取确认卡片的决定（once / always / reject，仅本机）。
func (s *Service) DecideFileRead(who ops.Caller, sessID, readID, decision string) (*View, error) {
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
	pathCopy := pr.Path
	callID := pr.CallID
	sess.mu.Unlock()

	if decision == "always" {
		if err := s.ai.SetReadFiles(ai.ReadFilesAlways); err != nil {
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
		// 批准时再次核对真实路径与黑名单（防 TOCTOU）
		base := ""
		if s.redact != nil {
			base = s.redact.Base
		}
		realBase := resolveEvalBase(base)
		realNow, rerr := filepath.EvalSymlinks(pathCopy)
		switch {
		case isSecretFile(pathCopy, base) || (realBase != "" && isSecretFile(pathCopy, realBase)):
			status, content, errText, isErr = "secret", fileReadSecretText, fileReadSecretText, true
		case rerr != nil:
			msg := "读取失败：找不到这个文件或路径已失效"
			status, content, errText, isErr = "error", msg, msg, true
		case isSecretFile(filepath.Clean(realNow), base) || (realBase != "" && isSecretFile(filepath.Clean(realNow), realBase)):
			status, content, errText, isErr = "secret", fileReadSecretText, fileReadSecretText, true
		default:
			body, readErr := s.readAndFormatHostFile(filepath.Clean(realNow))
			if readErr != nil {
				msg := s.redact.Text("读取失败：" + readErr.Error())
				status, content, errText, isErr = "error", msg, msg, true
			} else {
				status = decision // "once" | "always"
				content = body
			}
		}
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
	sess.Updated = s.now()
	_ = s.saveLocked(sess)
	busy := sess.busy
	v := s.viewLocked(sess)
	sess.mu.Unlock()

	if it != nil {
		s.publishItem(sess, it)
	}
	if all && !busy {
		s.resume(sess)
	}
	return v, nil
}
