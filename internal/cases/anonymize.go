package cases

import (
	"net/netip"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"minedeck/internal/diag"
	"minedeck/internal/inst"
	"minedeck/internal/mclog"
)

// 公开级匿名化。发给 AI 的脱敏（assistant.Redactor）只够给用户自己选的模型看：玩家名、公网地址、域名都留着。
// 要公开的内容在它前面再加一层，分两步：先按行挑（PickLog 只收报错和认出问题的那几行，玩家的聊天、进出服整行不要），
// 再在留下的文字里换掉已知的名字和认得出形状的地址（Public.Text）。Text 可以重复处理，占位符不会再被换。

// 占位符。
const (
	PhPlayer = "<玩家>"
	PhServer = "<服务器名>"
	PhWorld  = "<存档名>"
	PhDir    = "<服务器文件夹>"
	PhPath   = "<路径>"
	PhIP     = "<IP 地址>"
	PhHost   = "<网址>"
	PhMail   = "<邮箱>"
	PhUUID   = "<UUID>"
	PhUser   = "<用户名>"
)

// Known 这台服务器已知的、不该公开的名字，原样出现就换掉。
type Known struct {
	Players []string // 玩家名：usercache、白名单、管理员、封禁名单，和控制台里进过服的
	Servers []string // 服务器名、文件夹名、MOTD
	Worlds  []string // 存档名
	Hosts   []string // 隧道的公网地址、server-ip
	Dirs    []string // 服务器文件夹的绝对路径
	Users   []string // 系统用户名，登录云服务器的用户名
	Keep    []string // 模组编号。和它重名的不换：换了就看不出是哪个模组
}

// Add 并进另一份名单。
func (k *Known) Add(o Known) {
	k.Players, k.Servers, k.Worlds = append(k.Players, o.Players...), append(k.Servers, o.Servers...), append(k.Worlds, o.Worlds...)
	k.Dirs, k.Hosts, k.Keep = append(k.Dirs, o.Dirs...), append(k.Hosts, o.Hosts...), append(k.Keep, o.Keep...)
	k.Users = append(k.Users, o.Users...)
}

// Public 一台服务器的匿名化。
type Public struct {
	base  func(string) string
	keep  map[string]bool
	dirs  []string
	words []word
}

type word struct{ from, low, to string }

// common 太普通的名字不当成个人信息：默认存档名叫 world，换掉它会把日志换坏。
var common = map[string]bool{"minecraft": true, "server": true, "world": true, "java": true, "forge": true, "neoforge": true, "fabric": true, "paper": true,
	"purpur": true, "velocity": true, "world_nether": true, "world_the_end": true, "main": true, "mods": true, "mod": true, "plugins": true, "config": true, "libraries": true, "logs": true, "com": true, "net": true, "org": true,
	"info": true, "warn": true, "error": true, "true": true, "false": true, "null": true, "player": true, "players": true,
	"user": true, "root": true, "console": true, "thread": true, "exception": true, "a minecraft server": true, "服务器": true, "我的服务器": true}

// plainServer 只写了核心、版本的服务器名，不当成个人信息：换掉它会把核心的文件名换坏。
var plainServer = regexp.MustCompile(`^(?:minecraft|mc|vanilla|neoforge|forge|fabric|quilt|paper|purpur|leaves|folia|spigot|mohist|banner|velocity|waterfall)?[-_ ]?[\d.]*$`)

// NewPublic base 是通用脱敏（密钥、令牌、计算机名）。
func NewPublic(base func(string) string, k Known) *Public {
	if base == nil {
		base = func(s string) string { return s }
	}
	p := &Public{base: base}
	for _, d := range k.Dirs {
		if d = strings.TrimRight(d, `\/`); len(d) > 3 {
			p.dirs = append(p.dirs, d, strings.ReplaceAll(d, `\`, "/"), strings.ReplaceAll(d, `\`, `\\`))
		}
	}
	keep := map[string]bool{}
	p.keep = keep
	for _, x := range k.Keep {
		keep[strings.ToLower(x)] = true
	}
	seen := map[string]bool{}
	add := func(to string, names ...string) {
		for _, n := range names {
			n = strings.TrimSpace(mclog.Clean(n))
			low := strings.ToLower(n)
			// 太短的换了误伤太多：英文至少 3 个字母，中文至少 2 个字
			if common[low] || keep[low] || (to == PhServer || to == PhWorld) && plainServer.MatchString(low) || utf8.RuneCountInString(n) < 2 || (len(n) == utf8.RuneCountInString(n) && len(n) < 3) {
				continue
			}
			if !seen[low] {
				seen[low] = true
				p.words = append(p.words, word{n, low, to})
			}
		}
	}
	for _, h := range k.Hosts {
		if _, err := netip.ParseAddr(h); err != nil { // 写成 IP 的由 maskIPs 管，它认得回环地址
			add(PhHost, h)
		}
	}
	add(PhServer, k.Servers...)
	for _, w := range k.Worlds {
		add(PhWorld, w, w+"_nether", w+"_the_end") // Paper 把下界、末地另放两个文件夹
	}
	add(PhPlayer, k.Players...)
	add(PhUser, k.Users...)
	// 长的先换：名字是另一个名字的一部分时，先换短的会留下半截
	slices.SortStableFunc(p.dirs, func(a, b string) int { return len(b) - len(a) })
	slices.SortStableFunc(p.words, func(a, b word) int { return len(b.from) - len(a.from) })
	return p
}

var (
	// 绝对路径只留最后的文件名。中间的文件夹名可以带空格，最后一段不行（分不清路径到哪里为止）
	winPathRe  = regexp.MustCompile(`\b[A-Za-z]:[\\/]+(?:[^\\/:*?"<>|\r\n]+[\\/]+)*([^\\/:*?"<>|\r\n\s,;()\[\]']*)`)
	uncPathRe  = regexp.MustCompile(`\\\\[\w.\-]+\\(?:[^\\/:*?"<>|\r\n]+\\)*([^\\/:*?"<>|\r\n\s,;()\[\]']*)`)
	unixPathRe = regexp.MustCompile(`(^|[\s"'=(\[:,])/([^/:*?"<>|\r\n\s]+)/((?:[^/:*?"<>|\r\n]+/)*)([^/:*?"<>|\r\n\s,;()\[\]']*)`)
	urlRe      = regexp.MustCompile(`(?i)\b(?:https?|wss?|ftp|jdbc:[a-z]+|mysql|mongodb|redis)://[^\s"'<>\])]+`)
	mailRe     = regexp.MustCompile(`(?i)\b[a-z0-9._%+\-]+@[a-z0-9\-]+(?:\.[a-z0-9\-]+)*\.[a-z]{2,}\b`)
	uuidRe     = regexp.MustCompile(`(?i)\b[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}\b|\b[0-9a-f]{32}\b`)
	// 客户端的启动参数：整合包作者把客户端日志一起带来时会有
	argRe = regexp.MustCompile(`(?i)(--(?:username|uuid|accessToken|xuid|clientId|userProperties)[,\s]+)[^\s,\]]+`)
	ip4Re = regexp.MustCompile(`\b(?:\d{1,3}\.){3}\d{1,3}\b`)
	ip6Re = regexp.MustCompile(`(?i)[0-9a-f]{0,4}(?::[0-9a-f]{0,4}){2,7}`)
	// 连不上的域名，多半是用户自己的数据库、邮件服务器
	unknownHostRe = regexp.MustCompile(`(UnknownHostException: (?:Failed to resolve ')?|UnresolvedAddressException: |Failed to resolve ')[^\s:,;"']+`)
	hostRe        = regexp.MustCompile(`(?i)\b(?:[a-z0-9](?:[a-z0-9\-]{0,61}[a-z0-9])?\.)+([a-z]{2,10})\b(:\d{1,5}\b)?`)
	// 说的是版本的行：四段的数字是版本号，不是地址
	versionLineRe = regexp.MustCompile(`(?i)version|requir|range|depend|版本|需要|要求|不兼容|mod id`)
	// 日志里写着玩家名的几种写法，名字在第一组
	nameRes = []*regexp.Regexp{
		regexp.MustCompile(`UUID of player ([^\s<>\[\]]{1,16}) is `),
		regexp.MustCompile(`([^\s<>\[\]:]{1,16}) (?:joined|left) the game$`),
		regexp.MustCompile(`Username '([^']{1,16})' tried to join`),
		regexp.MustCompile(`\]: ([^\s<>\[\]:]{1,16}) moved (?:too quickly|wrongly)`),
		regexp.MustCompile(`([^\s<>\[\]():]{1,16}) ?[\[(]/[0-9a-fA-F.:%\[\]]+:\d+[\])]`), // Steve[/1.2.3.4:5678]、Steve (/1.2.3.4:5678)
		regexp.MustCompile(`GameProfile.*?\bname=([^\s,\]]{1,16})`),
		regexp.MustCompile(`^(?:\[[^\]]*\]:? ?)*([^\s<>\[\]:]{1,16}) issued server command: `),
		regexp.MustCompile(`(?:ServerPlayer|ServerPlayerEntity|EntityPlayerMP|class_3222|EntityPlayer|CraftPlayer)(?:\[|\{name=)'?([^\s'\],}/]{1,16})`),
		regexp.MustCompile(`--username[,\s]+([^\s,\]]{1,16})`),
		regexp.MustCompile(`\[connected player\] ([^\s<>\[\]]{1,16}) `),
		regexp.MustCompile(`\[server connection\] ([^\s<>\[\]]{1,16}) -> `),
	}
)

// tlds 认作域名的后缀。Java 的包名倒过来写（com.example.foo），结尾极少正好是这些。
var tlds = map[string]bool{}

// openHosts 公开的下载站和官方接口，留着对排错有用。
var openHosts = []string{"mojang.com", "minecraft.net", "minecraftservices.com", "minecraftforge.net", "neoforged.net", "fabricmc.net", "quiltmc.org", "papermc.io",
	"purpurmc.org", "spigotmc.org", "bukkit.org", "modrinth.com", "curseforge.com", "forgecdn.net", "github.com", "githubusercontent.com", "maven.org", "apache.org",
	"microsoft.com", "aka.ms", "oracle.com", "adoptium.net", "java.com", "sqlite.org", "bstats.org"}

func init() {
	for _, t := range strings.Fields("lan local internal home com net org edu gov network cn top xyz cc io me fun club vip site online store shop tech pro info icu ltd group work link live life world games game host cloud space website asia hk tw jp us uk de fr ru eu nl ca au in co tv gg app dev moe ink ren wang mobi biz pw tk ml ga cf gq su sbs lol") {
		tlds[t] = true
	}
}

// pkgRoots Java 包名常见的开头。
var pkgRoots = map[string]bool{"java": true, "javax": true, "jdk": true, "sun": true, "com": true, "net": true, "org": true, "io": true, "me": true, "dev": true, "cn": true, "de": true,
	"fr": true, "ru": true, "eu": true, "uk": true, "us": true, "tv": true, "gg": true, "info": true, "xyz": true, "cc": true, "co": true, "it": true, "nl": true, "ca": true, "jp": true,
	"tw": true, "hk": true, "top": true, "moe": true, "fun": true, "club": true, "su": true, "team": true, "mezz": true, "cpw": true, "mods": true}

// sourceExts 「文件名:行号」的后缀，不是域名。
var sourceExts = map[string]bool{"java": true, "kt": true, "scala": true, "groovy": true, "js": true, "ts": true, "zs": true, "json": true, "toml": true, "yml": true,
	"yaml": true, "properties": true, "cfg": true, "conf": true, "txt": true, "log": true, "xml": true, "jar": true, "class": true, "lang": true, "nbt": true, "dat": true}

// resourceRe 数据包里的文件。服务器正好装在 /data/minecraft 时，靠后缀分开。
var resourceRe = regexp.MustCompile(`\.(?:json|nbt|mcfunction)$`)

// jarRoots 模组包里常见的最外层文件夹。
var jarRoots = map[string]bool{"assets": true, "META-INF": true, "net": true, "com": true, "org": true, "mixins": true}

// wordTLDs 也是普通单词的后缀：只有两段又没带端口时不当成域名。
var wordTLDs = map[string]bool{"world": true, "live": true, "life": true, "link": true, "host": true, "space": true, "group": true, "work": true, "info": true,
	"game": true, "in": true, "co": true, "me": true, "io": true, "cloud": true, "store": true, "app": true, "online": true, "pro": true, "local": true, "home": true, "internal": true}

func openHost(h string) bool {
	h = strings.ToLower(h)
	return slices.ContainsFunc(openHosts, func(o string) bool { return h == o || strings.HasSuffix(h, "."+o) })
}

// Text 处理一段要公开的文字。
func (p *Public) Text(s string) string {
	if s == "" {
		return s
	}
	for _, d := range p.dirs {
		s = replaceFold(s, d, PhDir, false)
	}
	s = urlRe.ReplaceAllStringFunc(s, func(u string) string {
		host := u[strings.Index(u, "://")+3:]
		if i := strings.IndexAny(host, "/?#:"); i >= 0 {
			host = host[:i]
		}
		if !openHost(host) {
			return PhHost
		}
		if i := strings.IndexAny(u, "?#"); i >= 0 {
			return u[:i]
		}
		return u
	})
	s = winPathRe.ReplaceAllString(s, PhPath+`\${1}`)
	s = uncPathRe.ReplaceAllString(s, PhPath+`\${1}`)
	s = unixPathRe.ReplaceAllStringFunc(s, func(m string) string {
		g := unixPathRe.FindStringSubmatch(m)
		next, _, _ := strings.Cut(g[3], "/")
		if jarRoots[g[2]] || g[2] == "data" && (next == "minecraft" || p.keep[strings.ToLower(next)]) && resourceRe.MatchString(g[4]) {
			return m // 模组包里面的资源：/assets/create/…、/data/create/recipes/…
		}
		return g[1] + PhPath + "/" + g[4]
	})
	s = argRe.ReplaceAllString(s, "${1}***")
	s = mailRe.ReplaceAllStringFunc(s, func(m string) string {
		host := strings.ToLower(m[strings.LastIndexByte(m, '@')+1:])
		first, _, _ := strings.Cut(host, ".")
		// 栈帧里的「create@0.5.1.jar」、对象的「Foo@com.example.Bar」：结尾不是域名，开头是版本号或包名
		if !tlds[host[strings.LastIndexByte(host, '.')+1:]] && (pkgRoots[first] || first[0] >= '0' && first[0] <= '9') {
			return m
		}
		return PhMail
	})
	s = uuidRe.ReplaceAllString(s, PhUUID)
	s = unknownHostRe.ReplaceAllStringFunc(s, func(m string) string {
		if strings.HasSuffix(m, ": Failed") { // 「UnknownHostException: Failed to …」后面不是引号的
			return m
		}
		return unknownHostRe.ReplaceAllString(m, "${1}"+PhHost)
	})
	s = p.names(s)
	s = maskIPs(s)
	s = maskHosts(s)
	return p.base(s)
}

// Names 只换掉已知的名字，用在模组清单、改动内容这些程序自己拼出来的文字上：里面不会有地址，
// 「jei 15.3.0.4」却长得和地址一样。
func (p *Public) Names(s string) string {
	for _, d := range p.dirs {
		s = replaceFold(s, d, PhDir, false)
	}
	return p.base(uuidRe.ReplaceAllString(p.names(s), PhUUID))
}

func (p *Public) names(s string) string {
	low := strings.ToLower(s)
	for _, w := range p.words {
		if strings.Contains(low, w.low) { // 名单可能有上千人，先筛一遍
			s = replaceFold(s, w.from, w.to, true)
			low = strings.ToLower(s)
		}
	}
	return s
}

// Lines 逐行处理。
func (p *Public) Lines(in []string) []string {
	out := make([]string, 0, len(in))
	for _, l := range in {
		out = append(out, p.Text(l))
	}
	return out
}

func maskIPs(s string) string {
	s = replaceIndex(ip4Re, s, func(a, b int) string {
		ip, err := netip.ParseAddr(s[a:b])
		if err != nil || ip.IsLoopback() || ip.As4()[0] == 0 { // 0 开头的不是能连的地址，多半是 0.5.1.6 这种版本号
			return s[a:b]
		}
		if a > 0 && s[a-1] == '@' && b < len(s) && s[b] == '/' { // 栈帧里的 TRANSFORMER/jei@15.3.0.4/…
			return s[a:b]
		}
		if a > 0 && (s[a-1] == '-' || s[a-1] == '.' || s[a-1] == '+' || s[a-1] == '_') || b < len(s) && s[b] == '.' && b+1 < len(s) && s[b+1] >= '0' && s[b+1] <= '9' {
			return s[a:b] // jei-1.20.1-forge-15.3.0.4.jar
		}
		start := strings.LastIndexByte(s[:a], '\n') + 1
		end := len(s)
		if i := strings.IndexByte(s[b:], '\n'); i >= 0 {
			end = b + i
		}
		// 紧跟着端口、前面是斜杠的一定是地址，别的看这一行说的是不是版本
		addr := a > 0 && s[a-1] == '/' || b < len(s) && s[b] == ':'
		if !addr && versionLineRe.MatchString(s[start:end]) {
			return s[a:b]
		}
		return PhIP
	})
	if strings.Count(s, ":") < 2 {
		return s
	}
	return ip6Re.ReplaceAllStringFunc(s, func(c string) string {
		ip, err := netip.ParseAddr(c)
		// 只认真的会用到的几段：「Foo::be」这种也凑得成合法的写法
		if err != nil || !(ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.As16()[0]&0xe0 == 0x20) {
			return c
		}
		return PhIP
	})
}

func maskHosts(s string) string {
	return replaceIndex(hostRe, s, func(a, b int) string {
		m := s[a:b]
		host, port := m, false
		if i := strings.IndexByte(m, ':'); i >= 0 {
			host, port = m[:i], true
		}
		labels := strings.Split(strings.ToLower(host), ".")
		first, last := labels[0], labels[len(labels)-1]
		if openHost(host) || port && sourceExts[last] {
			return m
		}
		if port { // 带端口的一定是地址，后缀不必认得
			return PhHost
		}
		switch {
		case !tlds[last]:
			return m
		case len(labels) == 2 && (last == "com" || last == "net" || last == "org" || last == "cn") && first != "java" && !(tlds[first] && last == "net"): // live.com、me.com
			return PhHost
		case pkgRoots[first]: // 包名：com.example.net、java.io
			return m
		case a > 0 && strings.IndexByte("./$", s[a-1]) >= 0, b < len(s) && strings.IndexByte("($", s[b]) >= 0, b+1 < len(s) && s[b] == '.' && wordByte(s[b+1]): // 类名、方法名的一截
			return m
		case len(labels) == 2 && wordTLDs[last]: // 「general.world」多半是配置项的名字
			return m
		}
		return PhHost
	})
}

// replaceIndex 同 ReplaceAllStringFunc，回调拿到的是位置，能看前后的字。
func replaceIndex(re *regexp.Regexp, s string, fn func(a, b int) string) string {
	var b strings.Builder
	last := 0
	for _, m := range re.FindAllStringIndex(s, -1) {
		b.WriteString(s[last:m[0]])
		b.WriteString(fn(m[0], m[1]))
		last = m[1]
	}
	b.WriteString(s[last:])
	return b.String()
}

func wordByte(c byte) bool {
	return c == '_' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

// replaceFold 不分大小写地替换。whole 为真时，两头是字母数字的名字要求前后断开：玩家叫 Tom 时不动 Tomcat。
// 已经是占位符的部分不动。
func replaceFold(s, old, to string, whole bool) string {
	lower, lo := strings.ToLower(s), strings.ToLower(old)
	if len(lower) != len(s) || len(lo) != len(old) { // 大小写转换改了长度（少见的字符）：只做原样匹配
		lower, lo = s, old
	}
	var b strings.Builder
	i := 0
	for {
		j := strings.Index(lower[i:], lo)
		if j < 0 {
			b.WriteString(s[i:])
			return b.String()
		}
		a, e := i+j, i+j+len(lo)
		cut := whole && (a > 0 && wordByte(lo[0]) && wordByte(s[a-1]) || e < len(s) && wordByte(lo[len(lo)-1]) && wordByte(s[e]))
		if cut || inPlaceholder(s, a, e) {
			b.WriteString(s[i:e])
		} else {
			b.WriteString(s[i:a])
			b.WriteString(to)
		}
		i = e
	}
}

// inPlaceholder 这一段是不是落在 <…> 占位符里（用户把服务器起名叫「玩家」时，不能把占位符换坏）。
func inPlaceholder(s string, a, e int) bool {
	l := strings.LastIndexByte(s[:a], '<')
	if l < 0 {
		return false
	}
	r := strings.IndexByte(s[e:], '>')
	if r < 0 {
		return false
	}
	switch s[l : e+r+1] {
	case PhPlayer, PhServer, PhWorld, PhDir, PhPath, PhIP, PhHost, PhMail, PhUUID, PhUser, "<计算机名>", "<局域网IP>", "<程序目录>", "<用户目录>":
		return true
	}
	return false
}

// PlayersIn 控制台里出现过的玩家名。名单文件里没有的（刚进来过、名单被清了）靠它认。
func PlayersIn(lines []string) []string {
	seen := map[string]bool{}
	var out []string
	add := func(n string) {
		if n != "" && !seen[n] {
			seen[n] = true
			out = append(out, n)
		}
	}
	for _, raw := range lines {
		l := parseLine(raw)
		if l.Kind == mclog.Join || l.Kind == mclog.Leave || l.Kind == mclog.Chat {
			add(l.Player)
			continue
		}
		body := l.Text
		if l.Body != "" {
			body = l.Body
		}
		for _, re := range nameRes {
			if m := re.FindStringSubmatch(body); m != nil {
				add(m[1])
			}
		}
	}
	return out
}

// personalRe 整行都在说某个玩家、或者带着玩家打的命令的行，不收。
var personalRe = regexp.MustCompile(`issued server command:|Command exception: /|UUID of player |Username '|logged in with entity id|lost connection|GameProfile|\[connected player\]|\[server connection\]|has (?:dis)?connected|<-> |\[Not Secure\]|(?:joined|left) the game|moved (?:too quickly|wrongly)|: <[^\s<>]{1,16}> |^<[^\s<>]{1,16}> `)

var (
	// 看门狗把线程的堆栈一行一行当成 ERROR 打出来
	dumpRe = regexp.MustCompile(`^\s*(?:at )?(?:[\w.\-+@]+/{1,2})*[\w.$]+\.[\w$<>]+\([^()]*\)|^\s*(?:Current Thread: |PID: \d+ \||Stack:$)`)
	// 不带时间的行，只认打头就是异常或堆栈的：中间出现「XxxException: 」的可能是认不出格式的聊天
	traceRe = regexp.MustCompile(`^\s*(?:at |\.\.\. \d|Caused by: |Suppressed: |Exception in thread |(?:[\w$]+\.)+[\w$]*(?:Exception|Error|Throwable)\b)`)
	// 看门狗在主线程后面还会把所有后台线程打一遍，几百上千行，和卡死无关
	allDumpRe = regexp.MustCompile(`Entire Thread Dump:`)
	// 几种 mclog 不认的时间写法，换成它认得的：Forge 的「[02Nov2026 12:00:00.100]」、Waterfall 的「20:15:00 [INFO] 」
	datedRe  = regexp.MustCompile(`^\[\d{2}[A-Za-z]{3}\.?\d{4} (\d{2}:\d{2}:\d{2})[.,]\d+\]`)
	bungeeRe = regexp.MustCompile(`^(\d{2}:\d{2}:\d{2}) \[([A-Z]+)\] `)
	// Java 申请不到内存、自己退出时直接打的几行，什么时候都可能出现
	nativeRe = regexp.MustCompile(`^# (?:There is insufficient memory for the Java Runtime|Native memory allocation \(\w+\) failed)`)
)

const (
	maxLogLines  = 160
	maxLogBytes  = 12000
	maxLineBytes = 600
	maxFrames    = 25 // 一段异常最多留几行 at
	maxWarns     = 12
	maxBlocks    = 4 // 启动完成以后的异常只留最后几段
)

// parseLine 认一行日志；几种少见的时间写法先换成认得的，Text 里仍是原来的样子。
func parseLine(raw string) mclog.Line {
	text := mclog.Clean(strings.TrimRight(raw, "\r\n"))
	norm := datedRe.ReplaceAllString(text, "[$1]")
	norm = bungeeRe.ReplaceAllString(norm, "[$1 $2]: ")
	l := mclog.ParseWith(norm, mclog.ChatOptions{LooseNames: true, AnyThread: true})
	l.Text = text
	return l
}

// block 日志里的一条：带时间的那一行，加上它下面不带时间的几行（异常、堆栈、逐项说明）。
type block struct {
	lines []string
	keep  bool // 一定留：认出问题的证据、退出的那一行
	warn  bool
	late  bool // 启动完成以后的
	exc   bool // 里面有异常或堆栈
	wrap  bool // Paper 把 printStackTrace 一行一行打成 WARN：每行都带时间，要接成一段
}

// PickLog 从一次启动的控制台里挑出能公开的行。按「要什么」挑，不按「不要什么」挑：
//   - 本地规则认出问题的那几行（evidence）和退出的那一行总是要；
//   - 启动完成以前没有玩家，要 ERROR、异常和最后几条警告；
//   - 启动完成以后只要带异常的那几段：单独一行的警告和报错多半和退出无关，却常常写着玩家名。
//
// INFO 一律不要，哪怕里面有异常的字样：聊天插件会改掉聊天的格式，认不全。返回的仍是原文，要再过 Public.Lines。
func PickLog(lines, evidence []string) []string {
	return pickLog(lines, evidence, nil)
}

func pickLog(lines, evidence []string, events mclog.Events) []string {
	ev := map[string]bool{}
	for _, e := range evidence {
		ev[strings.TrimSpace(e)] = true
	}
	var out []block
	var cur *block // 正在往里加后续行的那一条；nil 是这一条不要
	ready, allDump := false, false
	for i, raw := range lines {
		l := parseLine(raw)
		event := events.At(i, l.Text)
		text := strings.TrimRight(l.Text, " \t\r")
		switch {
		case text == "":
			continue
		case l.Kind == mclog.MineDeck || event != mclog.NoEvent:
			cur = nil
			if event == mclog.ProcessExit { // 启动命令、命令回显不收：带着路径和人打的字
				out = append(out, block{lines: []string{text}, keep: true})
			}
			continue
		case l.Kind != mclog.Other: // 有玩家了：不管认没认出启动完成那一行，后面都按启动完成以后算
			cur, ready = nil, true
			continue
		}
		head := l.Format != mclog.FormatNone
		if inst.ServerReady(raw) || personalRe.MatchString(text) {
			ready = true
		}
		if allDump = allDumpRe.MatchString(text) || allDump && head && diag.LineLevel(text) == "error"; allDump {
			cur = nil
			continue
		}
		info := head && (l.Level == "INFO" || l.Level == "DEBUG" || l.Level == "TRACE")
		// 玩家在聊天里说到「OutOfMemoryError」也会被规则认出来：启动完成以后，INFO 和认不出格式、又不像堆栈的行不当证据
		native := !head && nativeRe.MatchString(text)
		chat := ready && (info || !head && !native && !traceRe.MatchString(text) && text[0] != '\t')
		isEv := ev[strings.TrimSpace(text)] && !personalRe.MatchString(text) && !chat
		lv := diag.LineLevel(text)
		if !head { // 接在上一条后面
			if lv == "error" && !traceRe.MatchString(text) {
				lv = ""
			}
			detail := lv == "error" || isEv || cur != nil && !cur.late && !cur.warn && text[0] == '\t' // 用空格缩进的多半是 YAML 报错引用的配置原文
			if !detail || personalRe.MatchString(text) {
				continue
			}
			if native {
				cur = nil // 和上一条无关
			}
			if cur == nil {
				if !isEv && lv != "error" {
					continue
				}
				out = append(out, block{late: ready})
				cur = &out[len(out)-1]
			}
			cur.lines, cur.keep, cur.exc = append(cur.lines, text), cur.keep || isEv, cur.exc || lv == "error"
			continue
		}
		if !isEv && info {
			cur = nil
			continue
		}
		frame := dumpRe.MatchString(l.Body)
		if frame && cur != nil && cur.wrap {
			cur.lines = append(cur.lines, text)
			continue
		}
		exc := frame || diag.LineLevel(l.Body) == "error" || l.Level == "FATAL"
		b := block{warn: lv == "warn" || l.Level == "WARNING", late: ready, keep: isEv, exc: exc, wrap: exc}
		if !personalRe.MatchString(text) {
			b.lines = []string{text}
		}
		out = append(out, b)
		cur = &out[len(out)-1]
	}

	// 从后往前数，警告和启动完成以后的异常只留最后几段
	warns, late := 0, 0
	drop := make([]bool, len(out))
	for i := len(out) - 1; i >= 0; i-- {
		b := &out[i]
		switch {
		case b.keep:
		case len(b.lines) == 0:
			drop[i] = true
		case b.late:
			if b.exc {
				late++
			}
			drop[i] = !b.exc || late > maxBlocks
		case b.warn && !b.exc:
			if warns++; warns > maxWarns {
				drop[i] = true
			}
		}
	}
	var res []string
	for i, b := range out {
		if !drop[i] {
			res = append(res, trimFrames(b.lines)...)
		}
	}
	return squeeze(res, maxLogLines, maxLogBytes)
}

// PickCrash 崩溃报告节选里能公开的行。
func PickCrash(text string) []string {
	var out []string
	for _, l := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		if l = strings.TrimRight(l, " \t"); l != "" && !personalRe.MatchString(l) && !strings.HasPrefix(strings.TrimSpace(l), "JVM Flags:") { // 参数在「环境」里，那里只收 -X 开头的
			out = append(out, l)
		}
	}
	return squeeze(trimFrames(out), maxLogLines, maxLogBytes)
}

func isFrame(l string) bool {
	if p := parseLine(l); p.Format != mclog.FormatNone {
		return dumpRe.MatchString(p.Body)
	}
	t := strings.TrimLeft(l, " \t")
	return len(t) < len(l) && (strings.HasPrefix(t, "at ") || strings.HasPrefix(t, "... "))
}

// trimFrames 一段堆栈最多留 maxFrames 行，连着重复的行只留一行，太长的行截短。
func trimFrames(lines []string) []string {
	var out []string
	frames, hidden := 0, 0
	flush := func() {
		if hidden > 0 {
			out = append(out, "\t……（省略 "+itoa(hidden)+" 行）")
		}
		frames, hidden = 0, 0
	}
	for _, l := range lines {
		if isFrame(l) {
			if frames++; frames > maxFrames {
				hidden++
				continue
			}
		} else {
			flush()
		}
		if l = clip(l, maxLineBytes); len(out) == 0 || out[len(out)-1] != l {
			out = append(out, l)
		}
	}
	flush()
	return out
}

// squeeze 行数或字节超出上限时去掉中间的。
func squeeze(lines []string, n, size int) []string {
	fits := func(head, tail int) bool {
		t := 0
		for _, l := range lines[:head] {
			t += len(l) + 1
		}
		for _, l := range lines[len(lines)-tail:] {
			t += len(l) + 1
		}
		return t <= size
	}
	if len(lines) <= n && fits(len(lines), 0) {
		return lines
	}
	k := min(n, len(lines)-1) / 2
	for k > 1 && !fits(k, k) {
		k--
	}
	out := slices.Clone(lines[:k])
	out = append(out, "……（省略 "+itoa(len(lines)-2*k)+" 行）")
	return append(out, lines[len(lines)-k:]...)
}
