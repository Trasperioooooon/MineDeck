package app

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// CloudServer 一台「云服务器」：Windows 版窗口里要直接管理的、装了 Linux 无界面版 MineDeck 的机器。
type CloudServer struct {
	ID     string `json:"id"`     // 8 位小写十六进制，加进来时用 crypto/rand 生成，之后不变；以后 secrets.json 里这台的凭据用它做键名
	Name   string `json:"name"`   // 显示名
	Method string `json:"method"` // "url"（网址加访问密码）或 "ssh"（SSH 通道）

	// 网址连法
	URL             string `json:"url,omitempty"`             // 规范化后的 scheme://host[:port]
	CertFingerprint string `json:"certFingerprint,omitempty"` // 记下的证书 SHA-256 指纹；由以后的连接流程写，增改接口不收这个键

	// SSH 连法
	SSHHost    string `json:"sshHost,omitempty"`
	SSHPort    int    `json:"sshPort,omitempty"`
	SSHUser    string `json:"sshUser,omitempty"`
	SSHAuth    string `json:"sshAuth,omitempty"`    // "key" 或 "password"
	SSHKeyPath string `json:"sshKeyPath,omitempty"` // 本机私钥文件的路径
	SSHHostKey string `json:"sshHostKey,omitempty"` // 记下的主机密钥指纹；由以后的连接流程写，增改接口不收这个键

	// 共用
	RememberPassword bool   `json:"rememberPassword"`     // 记住访问密码（或 SSH 密码）
	PublicAddr       string `json:"publicAddr,omitempty"` // 联机页给朋友看的公网地址的手动覆盖，空 = 用连接地址的主机名
}

// CloudServerInput 添加、修改云服务器共用的输入：只含用户能填的键（id 和记下的指纹都不在这儿）。
// RememberPassword 是指针：不传时新加的按 true、修改时保持原值。
type CloudServerInput struct {
	Name             string `json:"name"`
	Method           string `json:"method"`
	URL              string `json:"url"`
	SSHHost          string `json:"sshHost"`
	SSHPort          int    `json:"sshPort"`
	SSHUser          string `json:"sshUser"`
	SSHAuth          string `json:"sshAuth"`
	SSHKeyPath       string `json:"sshKeyPath"`
	RememberPassword *bool  `json:"rememberPassword"`
	PublicAddr       string `json:"publicAddr"`
}

// 云服务器的两种连法（CloudServer.Method）。
const (
	CloudMethodURL = "url"
	CloudMethodSSH = "ssh"
)

// MaxCloudServers 最多登记的云服务器台数。
const MaxCloudServers = 32

// ErrCloudServerNotFound 按 id 找不到那台云服务器（修改、删除时），操作层据此回 404。
var ErrCloudServerNotFound = errors.New("未找到该云服务器")

// ListCloudServers 返回云服务器列表的副本：调用方改返回值改不到内存里的配置。
func ListCloudServers() []CloudServer {
	return append([]CloudServer{}, GetConfig().CloudServers...)
}

// AddCloudServer 校验并添加一台云服务器，返回存好的那一条（带新生成的 id）。
// RememberPassword 没传时按 true 存。
func AddCloudServer(in CloudServerInput) (CloudServer, error) {
	var out CloudServer
	_, err := UpdateConfig(func(c *Config) error {
		v, err := validCloudServer(c, in, "")
		if err != nil {
			return err
		}
		if len(c.CloudServers) >= MaxCloudServers {
			return fmt.Errorf("最多只能添加 %d 台云服务器", MaxCloudServers)
		}
		id, err := newCloudServerID(c.CloudServers)
		if err != nil {
			return err
		}
		v.ID = id
		if in.RememberPassword == nil {
			v.RememberPassword = true
		}
		// 另起一个切片再接：GetConfig 给出去的副本和 cfg 共用同一块底层数组，原地 append 会写到别人手里那块数组的空位上
		c.CloudServers = append(append([]CloudServer{}, c.CloudServers...), v)
		out = v
		return nil
	})
	return out, err
}

// UpdateCloudServer 按 id 修改一台云服务器，返回改完的那一条。找不到回 ErrCloudServerNotFound。
// RememberPassword 没传时保持原值。改了网址的主机名或端口清掉记下的证书指纹，改了 SSH 的主机或端口清掉记下的主机密钥，
// 换了连法两种都清；别的键（名称、用户名、记住密码、公网地址这些）变了不清。
func UpdateCloudServer(id string, in CloudServerInput) (CloudServer, error) {
	var out CloudServer
	_, err := UpdateConfig(func(c *Config) error {
		idx := -1
		for i, s := range c.CloudServers {
			if s.ID == id {
				idx = i
				break
			}
		}
		if idx < 0 {
			return ErrCloudServerNotFound
		}
		old := c.CloudServers[idx]
		v, err := validCloudServer(c, in, id)
		if err != nil {
			return err
		}
		v.ID = old.ID
		if in.RememberPassword == nil {
			v.RememberPassword = old.RememberPassword
		}
		// 指纹只在连法没变、而且连的还是同一台机器（主机名和端口都没变）时留着；换了连法两种都不留（v 里本来就是空）。
		// 证书指纹只对 https 有意义：前后有一边不是 https 就不留，免得 https 改成同端口的 http 以后还带着指纹，
		// 让以后的连接流程当成降级拒掉（技术验证定的：带了指纹不许退回 HTTP）
		if old.Method == v.Method {
			if v.Method == CloudMethodURL {
				oldHost, oldPort, oldOK := cloudURLHostPort(old.URL)
				newHost, newPort, newOK := cloudURLHostPort(v.URL)
				bothHTTPS := strings.HasPrefix(old.URL, "https://") && strings.HasPrefix(v.URL, "https://")
				if bothHTTPS && oldOK && newOK && oldHost == newHost && oldPort == newPort {
					v.CertFingerprint = old.CertFingerprint
				}
			} else {
				v.SSHHostKey = old.SSHHostKey
				if old.SSHHost != v.SSHHost || old.SSHPort != v.SSHPort {
					v.SSHHostKey = ""
				}
			}
		}
		next := append([]CloudServer{}, c.CloudServers...)
		next[idx] = v
		c.CloudServers = next
		out = v
		return nil
	})
	return out, err
}

// DeleteCloudServer 按 id 删除列表里的那一项，找不到回 ErrCloudServerNotFound。
// 只删列表里这一项：这台的凭据（以后存在 secrets.json 里）的清理另做。
func DeleteCloudServer(id string) error {
	_, err := UpdateConfig(func(c *Config) error {
		idx := -1
		for i, s := range c.CloudServers {
			if s.ID == id {
				idx = i
				break
			}
		}
		if idx < 0 {
			return ErrCloudServerNotFound
		}
		// 另起一个切片，不在原来的上面挪：理由同 AddCloudServer
		next := append([]CloudServer{}, c.CloudServers[:idx]...)
		c.CloudServers = append(next, c.CloudServers[idx+1:]...)
		return nil
	})
	return err
}

// validCloudServer 校验输入、算出要存的那一条（不含 id 和记下的指纹，调用方补）。
// selfID 是修改时自己的 id（重名不跟自己比），新加时传空串。错误都是带中文说明的，操作层照 400 回。
func validCloudServer(c *Config, in CloudServerInput, selfID string) (CloudServer, error) {
	var v CloudServer
	name := strings.TrimSpace(in.Name)
	if n := utf8.RuneCountInString(name); n < 1 || n > 40 {
		return v, errors.New("名称长度须为 1～40 个字符（不含首尾空白）")
	}
	for _, s := range c.CloudServers {
		if s.ID != selfID && strings.EqualFold(s.Name, name) {
			return v, fmt.Errorf("已存在名为「%s」的云服务器，请更换名称", s.Name)
		}
	}
	v.Name = name
	switch in.Method {
	case CloudMethodURL:
		u, err := normCloudURL(in.URL)
		if err != nil {
			return v, err
		}
		v.Method, v.URL = CloudMethodURL, u
		// SSH 那几个键一律清空存：v 里本来就是零值
	case CloudMethodSSH:
		host, port, user, auth, keyPath, err := validCloudSSH(in)
		if err != nil {
			return v, err
		}
		v.Method, v.SSHHost, v.SSHPort = CloudMethodSSH, host, port
		v.SSHUser, v.SSHAuth, v.SSHKeyPath = user, auth, keyPath
		// url、certFingerprint 清空存：v 里本来就是零值
	default:
		return v, errors.New("连接方式仅支持 url（网址与访问密码）或 ssh（SSH 通道）")
	}
	if in.RememberPassword != nil {
		v.RememberPassword = *in.RememberPassword
	}
	pa, err := normPublicAddr(in.PublicAddr)
	if err != nil {
		return v, err
	}
	v.PublicAddr = pa
	return v, nil
}

// normCloudURL 校验并规范化网址连法的地址：只收 http、https；必须有主机名；不带用户名密码、查询、片段；
// 路径只允许空或 /。存成小写的 scheme 和主机名、去掉末尾的 /、去掉和 scheme 默认值一样的端口，
// 例如 https://Example.COM:443/ 存成 https://example.com，http://1.2.3.4:27333 原样。
func normCloudURL(raw string) (string, error) {
	u := strings.TrimSpace(raw)
	if u == "" {
		return "", errors.New("使用网址连接时须填写地址（minedeck setup 完成后输出的访问地址）")
	}
	p, err := url.Parse(u)
	if err != nil {
		return "", fmt.Errorf("地址格式无效：%v", err)
	}
	scheme := strings.ToLower(p.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", errors.New("地址仅支持 http:// 或 https:// 协议")
	}
	if p.Opaque != "" || p.Hostname() == "" {
		return "", errors.New("地址须包含主机名，示例：https://主机名:端口")
	}
	if p.User != nil {
		return "", errors.New("地址中不可包含用户名或密码")
	}
	if p.RawQuery != "" || p.ForceQuery || p.Fragment != "" || strings.Contains(u, "#") {
		return "", errors.New("地址中不可包含查询参数（?）或片段（#）")
	}
	if p.Path != "" && p.Path != "/" {
		return "", errors.New("地址中不可包含路径，仅填写协议、主机名及可选端口")
	}
	rawHost := strings.ToLower(p.Hostname())
	var host string
	if strings.HasPrefix(p.Host, "[") {
		if ip := net.ParseIP(rawHost); ip == nil || !strings.Contains(rawHost, ":") {
			return "", errors.New("地址中的主机名格式无效，示例：https://主机名:端口")
		}
		host = "[" + rawHost + "]"
	} else {
		if !isValidCloudHost(rawHost) || strings.Contains(rawHost, ":") {
			return "", errors.New("地址中的主机名格式无效，示例：https://主机名:端口")
		}
		host = rawHost
	}
	if strings.HasSuffix(p.Host, ":") {
		return "", errors.New("地址中的端口须为 1～65535")
	}
	if port := p.Port(); port != "" {
		n, ok := parseCloudPort(port)
		if !ok {
			return "", errors.New("地址中的端口须为 1～65535")
		}
		if !((scheme == "http" && n == 80) || (scheme == "https" && n == 443)) { // 和 scheme 默认值一样的端口去掉
			host += ":" + strconv.Itoa(n)
		}
	}
	return scheme + "://" + host, nil
}

// cloudURLHostPort 取存着的网址的规范化主机名和数值端口（缺省按协议补 80 / 443），
// 修改时分别比较主机和端口，避免默认端口变化或 IPv6 与端口拼接冲突导致误留旧证书指纹。
func cloudURLHostPort(normURL string) (host string, port int, ok bool) {
	p, err := url.Parse(normURL)
	if err != nil {
		return "", 0, false
	}
	host = strings.ToLower(p.Hostname())
	if host == "" {
		return "", 0, false
	}
	if rawPort := p.Port(); rawPort != "" {
		n, valid := parseCloudPort(rawPort)
		if !valid {
			return "", 0, false
		}
		return host, n, true
	}
	switch strings.ToLower(p.Scheme) {
	case "http":
		return host, 80, true
	case "https":
		return host, 443, true
	default:
		return "", 0, false
	}
}

// validCloudSSH 校验 SSH 连法的几个键，返回规范化后的值（端口没填（0）按 22 存）。
// 私钥路径只校验写法（必须是绝对路径），不读文件、不查存不存在。
func validCloudSSH(in CloudServerInput) (host string, port int, user, auth, keyPath string, err error) {
	host = strings.TrimSpace(in.SSHHost)
	if host == "" {
		return "", 0, "", "", "", errors.New("使用 SSH 连接时须填写主机")
	}
	if hasSpace(host) || strings.ContainsAny(host, "@/[]") {
		return "", 0, "", "", "", errors.New("SSH 主机不可包含空白字符、@、/ 或方括号（IPv6 地址请直接填写，勿加方括号）")
	}
	if net.ParseIP(host) == nil && strings.Contains(host, ":") {
		return "", 0, "", "", "", errors.New("SSH 主机不可包含端口，请在端口栏单独填写")
	}
	port = in.SSHPort
	if port == 0 {
		port = 22
	} else if port < 1 || port > 65535 {
		return "", 0, "", "", "", errors.New("SSH 端口须为 1～65535")
	}
	user = strings.TrimSpace(in.SSHUser)
	if user == "" {
		return "", 0, "", "", "", errors.New("使用 SSH 连接时须填写用户名")
	}
	if hasSpace(user) || strings.ContainsAny(user, "@:") {
		return "", 0, "", "", "", errors.New("SSH 用户名不可包含空白字符、@ 或 :")
	}
	auth = strings.TrimSpace(in.SSHAuth)
	if auth != "key" && auth != "password" {
		return "", 0, "", "", "", errors.New("SSH 认证方式仅支持 key（密钥）或 password（密码）")
	}
	keyPath = strings.TrimSpace(in.SSHKeyPath)
	if auth == "key" {
		if keyPath == "" {
			return "", 0, "", "", "", errors.New("使用密钥登录时须填写本机私钥文件路径")
		}
		if !filepath.IsAbs(keyPath) {
			return "", 0, "", "", "", errors.New("私钥文件路径须为绝对路径")
		}
	}
	return host, port, user, auth, keyPath, nil
}

// normPublicAddr 校验联机页公网地址的手动覆盖：可空；不空时只收主机名或 IP（可带 :端口，IPv6 带端口写成 [IPv6]:端口），
// 不能带 scheme、路径和空白。存修剪首尾空白后的原样。
func normPublicAddr(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", nil
	}
	if hasSpace(s) || strings.ContainsAny(s, "/\\@") {
		return "", errors.New("公网地址仅填写主机名或 IP（可带 :端口），不可包含协议、路径或空白字符")
	}
	if net.ParseIP(s) != nil {
		return s, nil
	}
	if strings.Contains(s, ":") {
		host, port, err := net.SplitHostPort(s)
		if err != nil {
			return "", errors.New("公网地址格式无效，示例：主机名、IP、主机名:端口 或 [IPv6]:端口")
		}
		if strings.HasPrefix(s, "[") {
			if ip := net.ParseIP(host); ip == nil || !strings.Contains(host, ":") {
				return "", errors.New("公网地址格式无效，方括号内仅可填写 IPv6 地址")
			}
		} else if !isValidCloudHost(host) || strings.Contains(host, ":") {
			return "", errors.New("公网地址的主机名或 IP 格式无效")
		}
		if _, ok := parseCloudPort(port); !ok {
			return "", errors.New("公网地址中的端口须为 1～65535")
		}
		return s, nil
	}
	if !isValidCloudHost(s) {
		return "", errors.New("公网地址仅填写主机名或 IP（可带 :端口），不可包含协议、路径、查询参数或无效字符")
	}
	return s, nil
}

// isValidCloudHost 判断 s 是否为合法 IP 字面量或主机名（不含端口和方括号）。
func isValidCloudHost(s string) bool {
	if s == "" {
		return false
	}
	if net.ParseIP(s) != nil {
		return true
	}
	return isValidCloudHostname(s)
}

// isValidCloudHostname 校验非 IP 主机名：总长 1–253，每段 1–63 且只含 ASCII 字母、数字、连字符和下划线，
// 不能以连字符开头或结尾，末段不能全为数字（拦住 999.999.999.999 这类无效 IPv4）。
func isValidCloudHostname(s string) bool {
	if s == "" || len(s) > 253 {
		return false
	}
	labels := strings.Split(s, ".")
	for _, label := range labels {
		if len(label) == 0 || len(label) > 63 {
			return false
		}
		if label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for i := 0; i < len(label); i++ {
			c := label[i]
			if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_') {
				return false
			}
		}
	}
	last := labels[len(labels)-1]
	for i := 0; i < len(last); i++ {
		if last[i] < '0' || last[i] > '9' {
			return true
		}
	}
	return false
}

// parseCloudPort 校验纯数字端口号（1 到 65535），不收正负号等写法。
func parseCloudPort(s string) (int, bool) {
	if s == "" {
		return 0, false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return 0, false
		}
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < 1 || n > 65535 {
		return 0, false
	}
	return n, true
}

// newCloudServerID 生成 8 位小写十六进制的 id（crypto/rand），不与已有的重。
func newCloudServerID(existing []CloudServer) (string, error) {
	for {
		var b [4]byte
		if _, err := rand.Read(b[:]); err != nil {
			return "", fmt.Errorf("生成云服务器编号失败：%v", err)
		}
		id := hex.EncodeToString(b[:])
		dup := false
		for _, s := range existing {
			if s.ID == id {
				dup = true
				break
			}
		}
		if !dup {
			return id, nil
		}
	}
}

// hasSpace s 里有没有空白字符。
func hasSpace(s string) bool {
	return strings.IndexFunc(s, unicode.IsSpace) >= 0
}
