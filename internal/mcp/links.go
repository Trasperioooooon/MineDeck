package mcp

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/url"
	"runtime"
	"strings"
	"unicode/utf16"

	"minedeck/internal/ops"
)

// 界面上每一家客户端那颗键做什么。
const (
	KindLink    = "link"    // 打开那个程序、由它自己添加
	KindCommand = "command" // 复制一条命令，在终端里运行一次
	KindConfig  = "config"  // 复制配置，自己粘贴
)

// Links 交给系统打开别家程序的安装链接，由宿主提供（Windows 和 Mac）。没有时一律退回复制配置。
type Links struct {
	Ready func(scheme string) bool // 系统里有没有程序认领这个协议：没装的不给「添加」，免得点了没反应
	Open  func(link string) error
}

// linkSchemes 各家安装链接的协议。宿主只肯打开这几种（见 cmd/minedeck 的 openAppLink），两边要一起改。
var linkSchemes = map[string]string{"cherry": "cherrystudio", "cursor": "cursor", "vscode": "vscode", "trae": "trae-cn"}

// LinkSchemes 宿主据此核对要打开的链接。
func LinkSchemes() []string {
	out := make([]string, 0, len(linkSchemes))
	for _, s := range linkSchemes {
		out = append(out, s)
	}
	return out
}

func (s *Service) linkReady(id string) bool {
	scheme, ok := linkSchemes[id]
	return ok && s.exe != "" && s.links.Open != nil && s.links.Ready != nil && s.links.Ready(scheme)
}

// OpenLink 打开一家客户端的安装链接。链接里只有程序路径和启动参数，走本机的 stdio 桥：
// 令牌不进链接（链接会经过系统，还可能留在对方的记录里），换端口、重置令牌以后也不用重新添加。
func (s *Service) OpenLink(id string) error {
	if !s.Enabled() {
		return ops.Errorf(400, "先打开 MCP 接口")
	}
	if !s.linkReady(id) {
		return ops.Errorf(400, "没有找到这个 AI 工具，请先安装，或复制配置后手动添加")
	}
	args, _ := s.stdioArgs(runtime.GOOS)
	if err := s.links.Open(installLink(id, s.exe, args)); err != nil {
		return ops.Wrap(500, err)
	}
	return nil
}

// installLink 各家的格式不一样：Cursor 和 Trae 是整个服务的 JSON 做 base64，VS Code 是 JSON 直接转义，
// Cherry Studio 是带 mcpServers 外壳的 JSON 做 base64。前三种见各家文档，Cherry Studio 的只在它的源码里有。
func installLink(id, exe string, args []string) string {
	entry := map[string]any{"command": exe, "args": args}
	b64 := func(v any) string { return escapeComponent(base64.StdEncoding.EncodeToString(asciiJSON(v))) }
	switch id {
	case "cursor":
		return "cursor://anysphere.cursor-deeplink/mcp/install?name=minedeck&config=" + b64(entry)
	case "vscode":
		entry["name"] = "minedeck"
		return "vscode:mcp/install?" + escapeComponent(string(asciiJSON(entry)))
	case "trae":
		return "trae-cn://trae.ai-ide/mcp-import?type=stdio&name=minedeck&config=" + b64(entry)
	case "cherry":
		entry["type"] = "stdio"
		return "cherrystudio://mcp/install?servers=" + b64(map[string]any{"mcpServers": map[string]any{"minedeck": entry}})
	}
	return ""
}

// asciiJSON 中文写成 \uXXXX：对方若用 atob 解 base64，得到的是逐字节的文本，直接带中文会变成乱码。
func asciiJSON(v any) []byte {
	b, _ := json.Marshal(v)
	var out []byte
	for _, r := range string(b) {
		switch {
		case r < 0x80:
			out = append(out, byte(r))
		case r > 0xFFFF:
			hi, lo := utf16.EncodeRune(r)
			out = fmt.Appendf(out, `\u%04x\u%04x`, hi, lo)
		default:
			out = fmt.Appendf(out, `\u%04x`, r)
		}
	}
	return out
}

// escapeComponent 同浏览器的 encodeURIComponent：QueryEscape 会把空格写成「+」，对方按路径规则解码就读错了。
func escapeComponent(s string) string {
	return strings.ReplaceAll(url.QueryEscape(s), "+", "%20")
}

// cliCommands 命令行工具的添加命令，后面接程序和参数。Claude Code 默认只加到当前文件夹，--scope user 才是到处能用。
var cliCommands = map[string]string{
	"claude-code": "claude mcp add --scope user minedeck",
	"codex":       "codex mcp add minedeck",
}

// cliSnippet 能写成一条命令的给命令，写不成的保留 sn 里的配置，由用户自己粘贴。
func cliSnippet(goos, exe string, args []string, sn Snippet) Snippet {
	sn.Transport, sn.Kind = "stdio", KindConfig
	if cmd, ok := addCommand(goos, sn.ID, exe, args); ok {
		sn.Kind, sn.Text = KindCommand, cmd
		sn.Where = sn.Name + "：在终端中运行一次。"
	}
	return sn
}

// windowsShellSpecial 放在双引号里仍会被 PowerShell 或 cmd 改写的字符：变量和转义（$ 反引号 % ^）、
// 转给 .cmd 包装脚本时丢了引号就成了分隔符的 &，还有 PowerShell 当成引号的弯引号。
const windowsShellSpecial = "$`%^&“”„"

// addCommand -- 之后的都交给 MineDeck。Windows 上不知道用户贴进 PowerShell 还是 cmd，两边的转义写法不通用，
// 所以路径里有上面那些字符时不给命令，免得贴进去写错路径，或者运行了别的东西。
func addCommand(goos, id, exe string, args []string) (string, bool) {
	words := append([]string{exe}, args...)
	for i, w := range words {
		switch {
		case goos != "windows":
			if strings.HasPrefix(w, "-") {
				continue
			}
			words[i] = "'" + strings.ReplaceAll(w, "'", `'\''`) + "'"
		case strings.ContainsAny(w, windowsShellSpecial):
			return "", false
		case !strings.HasPrefix(w, "-"):
			words[i] = `"` + w + `"`
		}
	}
	return cliCommands[id] + " -- " + strings.Join(words, " "), true
}

// codexTOML JSON 的字符串写法在 TOML 里同样有效。
func codexTOML(exe string, args []string) string {
	return "[mcp_servers.minedeck]\ncommand = " + pretty(exe) + "\nargs = " + string(asciiJSON(args))
}
