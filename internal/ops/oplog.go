package ops

import (
	"bufio"
	"bytes"
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

// forwardingSecretKey 行内转发密钥的键和分隔符。值另外量，双引号里的 \" 不能当成结束。
// 键名可以带引号（TOML 的 "forwarding-secret" = …、YAML 的 'forwarding-secret': …），引号也要认（2026-12-17 Codex 复审）。
var forwardingSecretKey = regexp.MustCompile(`(?i)forwarding[-_]secret["']?\s*[:=]\s*`)

// Record 操作记录的一行（设计文档 §3.4）。
type Record struct {
	T          string          `json:"t"` // RFC 3339，本地时区
	Op         string          `json:"op"`
	Src        Source          `json:"src"`
	Actor      string          `json:"actor,omitempty"`
	Session    string          `json:"session,omitempty"`
	Event      string          `json:"event,omitempty"` // 提案的节点：propose（AI 提出）、reject（人拒绝）、void（作废）；执行的那条没有
	Inst       string          `json:"inst,omitempty"`  // 参数里的实例名（args 里不再重复）
	Args       json.RawMessage `json:"args,omitempty"`  // 脱敏后的参数：Key、密码、凭据一律写成 ***
	Proposal   string          `json:"proposal,omitempty"`
	ApprovedBy string          `json:"approvedBy,omitempty"` // 确认（或拒绝）提案的人
	Reason     string          `json:"reason,omitempty"`     // 拒绝的理由
	OK         bool            `json:"ok"`
	Err        string          `json:"err,omitempty"`
	MS         int64           `json:"ms"`
	Level      string          `json:"level,omitempty"` // 本次实际等级；旧记录或未登记的事件没有此项
}

// Log 操作记录：<目录>/2026-11.jsonl，一行一条，按月一个文件；保留最近 12 个月，总共不超过 20 MB
// （超出时从最早的月份删起，当月的文件不删）。
type Log struct {
	MaxMonths int
	MaxBytes  int64
	Skip      func() bool // 返回 true 时跳过写盘（如首次运行同意协议前保持零落盘）

	dir    string
	mu     sync.Mutex
	last   string // 上次写的文件名：换文件时顺手清理旧文件
	writes int    // 写了多少条：程序长时间开着时，每 100 条也清理一次
}

func NewLog(dir string) *Log {
	return &Log{dir: dir, MaxMonths: 12, MaxBytes: 20 << 20}
}

var monthFile = regexp.MustCompile(`^\d{4}-\d{2}\.jsonl$`)

// Write 追加一条记录。写不进去只记进程日志，不影响操作本身。
func (l *Log) Write(rec Record) {
	if l.Skip != nil && l.Skip() {
		return
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(rec); err != nil {
		return
	}
	t, err := time.Parse(time.RFC3339, rec.T)
	if err != nil {
		t = time.Now()
	}
	name := t.Format("2006-01") + ".jsonl" // 记录写进它自己那个月的文件
	l.mu.Lock()
	defer l.mu.Unlock()
	if err := os.MkdirAll(l.dir, 0o755); err != nil {
		log.Println("写操作记录失败:", err)
		return
	}
	f, err := os.OpenFile(filepath.Join(l.dir, name), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		log.Println("写操作记录失败:", err)
		return
	}
	_, err = f.Write(buf.Bytes())
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		log.Println("写操作记录失败:", err)
	}
	l.writes++
	if name != l.last || l.writes%100 == 0 {
		l.last = name
		l.pruneLocked(name)
	}
}

// files 记录文件名，从旧到新。
func (l *Log) files() []string {
	ents, _ := os.ReadDir(l.dir)
	var out []string
	for _, e := range ents {
		if !e.IsDir() && monthFile.MatchString(e.Name()) {
			out = append(out, e.Name())
		}
	}
	slices.Sort(out)
	return out
}

// pruneLocked 超过 12 个月、或者总共超过 20 MB 时，从最早的月份删起；current（当月）不删。
func (l *Log) pruneLocked(current string) {
	names := l.files()
	sizes := map[string]int64{}
	var total int64
	for _, n := range names {
		if st, err := os.Stat(filepath.Join(l.dir, n)); err == nil {
			sizes[n] = st.Size()
			total += st.Size()
		}
	}
	for len(names) > 0 && names[0] != current && (len(names) > l.MaxMonths || total > l.MaxBytes) {
		if err := os.Remove(filepath.Join(l.dir, names[0])); err != nil {
			log.Println("清理旧操作记录失败:", err)
			return
		}
		total -= sizes[names[0]]
		names = names[1:]
	}
}

// Query 查询条件。
type Query struct {
	Inst  string // 只看这个实例
	Src   Source // 只看这个来源
	Op    string // 只看这个操作（前缀匹配，如 "instance.players."）
	Limit int    // 最多几条，默认 100，最多 1000
}

// Query 按条件查记录，新的在前。
func (l *Log) Query(q Query) ([]Record, error) {
	if q.Limit <= 0 {
		q.Limit = 100
	}
	q.Limit = min(q.Limit, 1000)
	l.mu.Lock()
	names := l.files()
	l.mu.Unlock()
	out := []Record{}
	for i := len(names) - 1; i >= 0 && len(out) < q.Limit; i-- {
		f, err := os.Open(filepath.Join(l.dir, names[i]))
		if err != nil {
			continue
		}
		var recs []Record
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 0, 64*1024), 4<<20)
		for sc.Scan() {
			var r Record
			if json.Unmarshal(sc.Bytes(), &r) != nil {
				continue // 写到一半断电留下的半行
			}
			if (q.Inst == "" || r.Inst == q.Inst) && (q.Src == "" || r.Src == q.Src) && (q.Op == "" || strings.HasPrefix(r.Op, q.Op)) {
				recs = append(recs, r)
			}
		}
		f.Close()
		for j := len(recs) - 1; j >= 0 && len(out) < q.Limit; j-- {
			out = append(out, recs[j])
		}
	}
	return out, nil
}

// splitArgs 从规范化后的参数里取出实例名（inst），其余部分脱敏后作为记录的 args。
func splitArgs(a Args) (inst string, rest json.RawMessage) {
	var obj map[string]any
	dec := json.NewDecoder(bytes.NewReader(a))
	dec.UseNumber()
	if len(a) == 0 || dec.Decode(&obj) != nil || obj == nil {
		return "", nil
	}
	if s, ok := obj["inst"].(string); ok {
		inst = s
		delete(obj, "inst")
	}
	if len(obj) == 0 {
		return inst, nil
	}
	return inst, json.RawMessage(encode(redactArgs(obj)))
}

// CleanConfigRel 配置路径的规范形，和 instance.config.write 认路径用的是同一套：
// 反斜杠换成斜杠，去掉 . 和 ..，去掉末尾斜杠。空、绝对路径、盘符、跳出上级的返回空串和 false。
// ./forwarding.secret、plugins/../forwarding.secret、forwarding.secret/ 都收成 forwarding.secret。
func CleanConfigRel(p string) (string, bool) {
	p = strings.TrimSpace(strings.ReplaceAll(p, `\`, "/"))
	if p == "" || strings.Contains(p, ":") || strings.HasPrefix(p, "/") || filepath.IsAbs(filepath.FromSlash(p)) {
		return "", false
	}
	clean := filepath.ToSlash(filepath.Clean(filepath.FromSlash(p)))
	if clean == ".." || strings.HasPrefix(clean, "../") {
		return "", false
	}
	return clean, true
}

// ProxyConfigKind 代理端根目录主配置的种类。
type ProxyConfigKind int

const (
	ProxyConfigOther  ProxyConfigKind = iota
	ProxyConfigInline                 // 带行内转发密钥字段的主配置（velocity.toml、config.yml）
	ProxyConfigSecret                 // 整份都是转发密钥的文件（forwarding.secret）
)

// InlineSecret 这类配置是否包含行内转发密钥（如 velocity.toml / config.yml 中的 forwarding-secret）。
func (k ProxyConfigKind) InlineSecret() bool { return k == ProxyConfigInline }

// ProxyMainFileSpec 代理端根目录允许读写的主配置表项（文件名 → 种类 → 归属核心）。
// catalog/files.go 与 ops/oplog.go 各处统一查这张表，避免三个文件名散落多处。
type ProxyMainFileSpec struct {
	Name string
	Kind ProxyConfigKind
	Core string // 对应 mcsrc.Core（"velocity"、"waterfall"）
}

// ProxyMainFiles 代理端根目录主配置总表。整份密钥排在最前，按文件身份识别时优先命中更严格的类别。
var ProxyMainFiles = []ProxyMainFileSpec{
	{Name: "forwarding.secret", Kind: ProxyConfigSecret, Core: "velocity"},
	{Name: "velocity.toml", Kind: ProxyConfigInline, Core: "velocity"},
	{Name: "config.yml", Kind: ProxyConfigInline, Core: "waterfall"},
}

// LookupProxyMainFile 按相对路径查找代理端主配置表项（仅认根目录下的精确文件名）。
func LookupProxyMainFile(clean string) (ProxyMainFileSpec, bool) {
	for _, spec := range ProxyMainFiles {
		if spec.Name == clean {
			return spec, true
		}
	}
	return ProxyMainFileSpec{}, false
}

// RedactForwardingSecretText 把文本里 forwarding-secret / forwarding_secret 的值换成 "***"。其余行不动。
// 双引号里的反斜杠转义照字面认：\" 不是结束引号，"a\"b" 不能遮完还留下后半段原文。
func RedactForwardingSecretText(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	i := 0
	for i < len(s) {
		loc := forwardingSecretKey.FindStringIndex(s[i:])
		if loc == nil {
			b.WriteString(s[i:])
			break
		}
		keyEnd := i + loc[1]
		b.WriteString(s[i:keyEnd])
		valEnd := forwardingSecretValueEnd(s, keyEnd)
		b.WriteString(`"***"`)
		if valEnd <= keyEnd {
			break
		}
		i = valEnd
	}
	return b.String()
}

// RestoreUnchangedForwardingSecrets 远程把主配置存回去时用。
// 远程读到的 forwarding-secret 已是 "***"；这一项要是没改过，就换回 old 里对应的原始片段（含跨行三引号值），磁盘上的原文留着，"***" 本身不写进文件。
// 值已经改成别的内容的，按 next 保留。old 里没有的多余 "***" 行留在结果里，交给原来的占位符检查拒绝。
func RestoreUnchangedForwardingSecrets(old, next string) string {
	originals := forwardingSecretLines(old)
	if len(originals) == 0 || next == "" {
		return next
	}
	var b strings.Builder
	b.Grow(len(next))
	i, n := 0, 0
	for i < len(next) && n < len(originals) {
		sp, ok := nextForwardingSecretSpan(next, i)
		if !ok {
			break
		}
		if isForwardingSecretPlaceholderValue(next[sp.keyEnd:sp.valEnd]) {
			b.WriteString(next[i:sp.lineStart])
			b.WriteString(originals[n])
		} else {
			b.WriteString(next[i:sp.lineEnd])
		}
		n++
		if sp.lineEnd < len(next) {
			b.WriteByte('\n')
			i = sp.lineEnd + 1
		} else {
			i = len(next)
		}
	}
	b.WriteString(next[i:])
	return b.String()
}

type forwardingSecretSpan struct {
	lineStart int
	keyEnd    int
	valEnd    int
	lineEnd   int
}

// nextForwardingSecretSpan 从 s[from:] 起找下一个 forwarding-secret 条目所在的行范围：
// lineStart 为该键所在行的行首，valEnd 为值结尾（跨行三引号会跨到闭合 """ 之后），
// lineEnd 为 valEnd 所在行的行尾（不含 '\n'；若到文件尾则为 len(s)）。
// 调用方保证 from 位于行首（0 或某个 '\n' 之后）。
func nextForwardingSecretSpan(s string, from int) (forwardingSecretSpan, bool) {
	loc := forwardingSecretKey.FindStringIndex(s[from:])
	if loc == nil {
		return forwardingSecretSpan{}, false
	}
	keyStart := from + loc[0]
	keyEnd := from + loc[1]
	lineStart := from
	if nl := strings.LastIndexByte(s[from:keyStart], '\n'); nl >= 0 {
		lineStart = from + nl + 1
	}
	valEnd := forwardingSecretValueEnd(s, keyEnd)
	lineEnd := len(s)
	if nl := strings.IndexByte(s[valEnd:], '\n'); nl >= 0 {
		lineEnd = valEnd + nl
	}
	return forwardingSecretSpan{
		lineStart: lineStart,
		keyEnd:    keyEnd,
		valEnd:    valEnd,
		lineEnd:   lineEnd,
	}, true
}

func forwardingSecretLines(s string) []string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	var out []string
	for i := 0; i < len(s); {
		sp, ok := nextForwardingSecretSpan(s, i)
		if !ok {
			break
		}
		out = append(out, strings.TrimRight(s[sp.lineStart:sp.lineEnd], "\r"))
		if sp.lineEnd < len(s) {
			i = sp.lineEnd + 1
		} else {
			break
		}
	}
	return out
}

func isForwardingSecretPlaceholderValue(val string) bool {
	switch val {
	case "***", `"***"`, `'***'`:
		return true
	default:
		return false
	}
}

// forwardingSecretValueEnd 从值的第一个字节量到值的结尾（不含）。双引号认 \" 和 \\；三引号直到结束的 """。
// 单引号仍在下一个 ' 处结束，和原来的正则一样。
func forwardingSecretValueEnd(s string, i int) int {
	if i >= len(s) {
		return i
	}
	switch s[i] {
	case '"':
		return endDoubleQuoted(s, i)
	case '\'':
		return endSingleQuoted(s, i)
	default:
		j := i
		for j < len(s) && !asciiSpace(s[j]) {
			j++
		}
		return j
	}
}

func asciiSpace(b byte) bool {
	return b == ' ' || b == '\t' || b == '\n' || b == '\f' || b == '\r'
}

func endDoubleQuoted(s string, i int) int {
	if strings.HasPrefix(s[i:], `"""`) {
		j := i + 3
		for j < len(s) {
			if s[j] == '\\' && j+1 < len(s) {
				j += 2
				continue
			}
			if strings.HasPrefix(s[j:], `"""`) {
				return j + 3
			}
			j++
		}
		return len(s)
	}
	j := i + 1
	for j < len(s) {
		if s[j] == '\\' && j+1 < len(s) {
			j += 2
			continue
		}
		if s[j] == '"' {
			return j + 1
		}
		if s[j] == '\n' || s[j] == '\r' {
			return j
		}
		j++
	}
	return j
}

// endSingleQuoted 单引号的值：TOML 的 '''…''' 一直到结束的三个单引号（结尾多出的一两个单引号也算内容）；
// 空串 ''；YAML 单引号里两个单引号是一个字面的单引号，不是结束。以前遇到第二个单引号就算结束，
// '''abc''' 只遮掉开头两个引号、正文留在外面（2026-12-17 Codex 第二轮复审）。单引号的值照旧可以跨行。
func endSingleQuoted(s string, i int) int {
	if strings.HasPrefix(s[i:], "'''") {
		k := strings.Index(s[i+3:], "'''")
		if k < 0 {
			return len(s)
		}
		j := i + 3 + k + 3
		for n := 0; n < 2 && j < len(s) && s[j] == '\''; n++ {
			j++
		}
		return j
	}
	if i+1 < len(s) && s[i+1] == '\'' {
		return i + 2 // 空串
	}
	j := i + 1
	for j < len(s) {
		if s[j] == '\'' {
			if j+1 < len(s) && s[j+1] == '\'' {
				j += 2
				continue
			}
			return j + 1
		}
		j++
	}
	return j
}

// ProxyMainLogPath 规范路径是不是写操作记录时不能留正文的代理端主配置或密钥文件：
// 根目录的三份主配置（查 ProxyMainFiles），以及不论在哪一层、名字像整份密钥的文件（secretFileName）。
// 后一种 instance.config.write 写不进去（扩展名不在白名单里），但写失败的调用也会记一条，调用方给的正文不能留在记录里。
// 配套模组的配置（InModTokenDir）里有令牌，正文同样不留。
func ProxyMainLogPath(clean string) bool {
	if _, ok := LookupProxyMainFile(strings.ToLower(clean)); ok {
		return true
	}
	return secretFileName(clean) || InModTokenDir(clean)
}

// ModTokenDir MineDeck 的配套模组（音乐桥接、AI 伙伴）放配置的文件夹，相对服务器文件夹：里面有 MineDeck 连模组用的令牌。
const ModTokenDir = "config/minedeck"

// InModTokenDir 规范路径 clean（见 CleanConfigRel）是不是 ModTokenDir 或者在它里面，不分大小写。
func InModTokenDir(clean string) bool {
	low := strings.ToLower(clean)
	return low == ModTokenDir || strings.HasPrefix(low, ModTokenDir+"/")
}

// secretFileName 文件名是不是整份都是转发密钥或令牌：forwarding.secret、forwarding-secret、forwarding_secret，或以 .secret 结尾。
// 只给操作记录去正文用，不决定能不能读写。
func secretFileName(clean string) bool {
	if clean == "" {
		return false
	}
	base := strings.ToLower(filepath.Base(clean))
	switch base {
	case "forwarding.secret", "forwarding-secret", "forwarding_secret":
		return true
	}
	return strings.HasSuffix(base, ".secret")
}

// redactArgs 操作参数的最外层：和 redact 一样，只是最外层的 key 一律遮住，不当键值对的键名留着。
// 没有哪个操作的参数本身就是一组 {"key","value"}（server.properties 的键值对都放在 pairs 数组里），最外层的 key
// 是 AI 设置的 API Key 这类真密钥；以前多传一个 value，它就被当成键名原样记下了（2026-11-14 Codex 复审时指出，main 原有）。
func redactArgs(obj map[string]any) map[string]any {
	out := redact(obj).(map[string]any)
	if v, ok := obj["key"]; ok {
		out["key"] = mask(v)
	}
	// 操作记录去正文的两处分工：
	//   - catalog.prepareProxyConfigLog（Op.PrepareLog）：处理实际执行的写操作，结合实例按路径与文件身份（inode）识别链接别名，并保留行数变化 lines；
	//   - 此处 redactArgs：面向不经过 PrepareLog 的记录路径（如提案 propose / 拒绝 reject / 作废 void，以及直接调用 Record），按规范路径兜底去掉 content / edits。
	// 路径清不干净的（跳出上级、绝对路径、盘符）认不出是哪份文件，改配置的写入也一定会被拒：正文一律不留。
	rawPath, hasPath := obj["path"].(string)
	if cleanPath, pathOK := CleanConfigRel(rawPath); (hasPath && !pathOK) || (pathOK && ProxyMainLogPath(cleanPath)) {
		delete(out, "content")
		delete(out, "edits")
	}
	return out
}

// secretName 键名像不像密钥：Key、密码、令牌、凭据、Authorization 请求头，以及可能带令牌的 Webhook 地址。
func secretName(k string) bool {
	k = strings.ToLower(k)
	for _, w := range []string{"password", "passwd", "secret", "token", "credential", "authorization", "webhook"} {
		if strings.Contains(k, w) {
			return true
		}
	}
	return strings.HasSuffix(k, "key") // key、cfApiKey、aiKey……
}

// Redact 把密钥类的值写成 ***（空值保留，看得出是「清除」）。v 是 JSON 解出来的值（map、切片、字符串……）。
// 操作记录用它；交给 AI 的工具结果也用它（再加上 assistant 包的文本脱敏）。
func Redact(v any) any { return redact(v) }

// SecretName 键名像不像密钥（Key、密码、令牌、凭据、Authorization、Webhook 地址）。
func SecretName(k string) bool { return secretName(k) }

// redact 把密钥类的值写成 ***（空值保留，看得出是「清除」）。两条规则各管各的：
//   - {"key": 名称, "value": 值} 这样的键值对，value 按名称判断，比如 server.properties 的 rcon.password；key 本身是名称，原样留着；
//   - 其余字段（键值对里 key、value 以外的也算）按自己的字段名判断。
//
// 以前一认出是键值对，就不再按字段名查同一层的别的字段：{"key":"motd","value":"x","token":"…"} 里的 token 原样进了记录
// （2026-11-14 复审 PR #13 时发现）。
func redact(v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(x))
		name, isPair := x["key"].(string)
		_, hasValue := x["value"]
		isPair = isPair && hasValue
		for k, val := range x {
			switch {
			case isPair && k == "key":
				out[k] = val
			case isPair && k == "value":
				if secretName(name) {
					out[k] = mask(val)
				} else {
					out[k] = redact(val)
				}
			case secretName(k):
				out[k] = mask(val)
			default:
				out[k] = redact(val)
			}
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, it := range x {
			out[i] = redact(it)
		}
		return out
	}
	return v
}

func mask(v any) any {
	if v == nil || v == "" {
		return v
	}
	if _, ok := v.(bool); ok { // 真假藏不了密钥：clearCredential 这类开关原样记，看得出是不是要清除
		return v
	}
	return "***"
}
