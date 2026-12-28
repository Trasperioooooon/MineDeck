// i18n-inventory 按位置列出 MineDeck 程序界面的含汉字字面量。
package main

import (
	"cmp"
	"encoding/csv"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode"
)

type literal struct {
	path, kind, value, params string
	line, offset              int
	element                   int // 无字段名的复合字面量按位置识别，序号从 1 开始。
	// 词法或语法信息与分类规则分开。调用链从内向外排列。
	function, field, variable, compare, before, after, whole, enclosing string
	calls                                                               []string
}

type entry struct {
	literal
	category, reason string
	phase            int
}

func hasHan(s string) bool {
	return strings.IndexFunc(s, func(r rune) bool { return unicode.Is(unicode.Han, r) }) >= 0
}

func scan(path string, src []byte) ([]literal, error) {
	if strings.HasSuffix(path, ".go") {
		return scanGo(path, src)
	}
	l := lexer{path: path, src: string(src)}
	switch filepath.Ext(path) {
	case ".js":
		l.code(0, false)
	case ".html":
		l.html()
	case ".css":
		l.simple(0, len(src), "CSS")
	default:
		l.simple(0, len(src), "Objective-C")
	}
	sort.SliceStable(l.out, func(i, j int) bool { return l.out[i].offset < l.out[j].offset })
	return l.out, l.err
}

func included(p string) bool {
	ext := filepath.Ext(p)
	switch ext {
	case ".go":
		return !strings.HasSuffix(p, "_test.go")
	case ".js", ".css":
		return strings.HasPrefix(p, "internal/web/ui/")
	case ".html":
		return p == "internal/web/ui/index.html"
	case ".m", ".mm", ".h":
		return strings.HasPrefix(p, "internal/machost/")
	}
	return false
}

func inventory() ([]entry, error) {
	var out []entry
	for _, root := range []string{"internal", "cmd/minedeck"} {
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			p := filepath.ToSlash(path)
			if !d.Type().IsRegular() || !included(p) {
				return nil
			}
			src, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			rows, err := scan(p, src)
			if err != nil {
				return fmt.Errorf("%s: %w", p, err)
			}
			for _, l := range rows {
				cat, why := classify(l)
				out = append(out, entry{l, cat, strings.Join(strings.Fields(why), " "), phaseOf(l, cat)})
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

type key struct {
	path  string
	line  int
	value string
}

// place 给出每个位置在 rows 里对应的记录，找不到或分不清的为 nil。先认行号吻合的，其余在同一文件里按原文查找，
// 没找到的条目和没认领的位置一样多时按先后配对；数目不同时，只在最近的一处明显近于其他各处时采用。
// 源码增删几行后不必逐条改行号。
func place(rows []entry, text func(entry) string, want []key) [][]int {
	exact := map[key][]int{}
	lines := map[key][]key{} // 行号置零的键 → 该原文在文件里出现的各个位置
	for i, e := range rows {
		k := key{e.path, e.line, text(e)}
		if exact[k] == nil {
			same := key{path: k.path, value: k.value}
			lines[same] = append(lines[same], k)
		}
		exact[k] = append(exact[k], i)
	}
	out := make([][]int, len(want))
	claimed := map[key]bool{}
	for i, k := range want {
		if out[i] = exact[k]; out[i] != nil {
			claimed[k] = true
		}
	}
	rest := map[key][]int{}
	for i, k := range want {
		if out[i] == nil {
			same := key{path: k.path, value: k.value}
			rest[same] = append(rest[same], i)
		}
	}
	for same, missing := range rest {
		left := slices.DeleteFunc(lines[same], func(k key) bool { return claimed[k] })
		if len(left) != len(missing) {
			for _, i := range missing {
				far := func(k key) int { return max(k.line-same.line, same.line-k.line) }
				same.line = want[i].line
				slices.SortFunc(left, func(a, b key) int { return cmp.Compare(far(a), far(b)) })
				if len(left) > 1 && far(left[0])*4 <= far(left[1]) {
					out[i], left = exact[left[0]], left[1:]
				}
			}
			continue
		}
		byLine := func(a, b key) int { return cmp.Compare(a.line, b.line) }
		slices.SortFunc(left, byLine)
		slices.SortFunc(missing, func(a, b int) int { return byLine(want[a], want[b]) })
		for n, i := range missing {
			out[i] = exact[left[n]]
		}
	}
	return out
}

// correct 应用人工更正，返回已经对不上源码的条目。它们不妨碍导出，由维护者核对后更新或删除。
func correct(rows []entry, r io.Reader) (stale []string, err error) {
	records, err := csv.NewReader(r).ReadAll()
	if err != nil {
		return nil, err
	}
	if len(records) == 0 || len(records[0]) != 5 || strings.Join(records[0], ",") != "文件,行号,原文,用途分类,理由" {
		return nil, errors.New("更正文件表头错误")
	}
	records = records[1:]
	want := make([]key, len(records))
	seen := map[key]bool{}
	for i, rec := range records {
		n, err := strconv.Atoi(rec[1])
		_, ok := translation[rec[3]]
		if err != nil || !ok || strings.TrimSpace(rec[4]) == "" {
			return nil, fmt.Errorf("第 %d 项更正的行号、分类或理由无效", i+1)
		}
		want[i] = key{rec[0], n, rec[2]}
		if seen[want[i]] {
			return nil, fmt.Errorf("更正重复 %s:%d %q", rec[0], n, rec[2])
		}
		seen[want[i]] = true
	}
	for i, at := range place(rows, func(e entry) string { return e.value }, want) {
		if len(at) != 1 {
			stale = append(stale, fmt.Sprintf("更正失效 %s:%d %q，原文不存在或位置有歧义", want[i].path, want[i].line, want[i].value))
			continue
		}
		e := &rows[at[0]]
		e.category = records[i][3]
		e.reason = "人工更正：" + records[i][4]
		e.phase = phaseOf(e.literal, e.category)
	}
	return stale, nil
}

func (e entry) record() []string {
	feature := strings.TrimSuffix(strings.TrimPrefix(strings.TrimPrefix(e.path, "internal/web/ui/js/"), "internal/"), filepath.Ext(e.path))
	if e.function != "" {
		feature += "." + e.function
	}
	return []string{e.path, strconv.Itoa(e.line), e.kind, e.value, e.params, e.category, e.reason, feature, strconv.Itoa(e.phase), translation[e.category], e.whole, strconv.Itoa(e.offset)}
}

func export(w io.Writer, rows []entry) error {
	c := csv.NewWriter(w)
	if err := c.Write([]string{"文件", "行号", "来源类型", "原文", "占位参数", "用途分类", "理由", "页面或功能", "阶段", "需要翻译", "完整模板", "字节偏移"}); err != nil {
		return err
	}
	for _, e := range rows {
		if err := c.Write(e.record()); err != nil {
			return err
		}
	}
	c.Flush()
	return c.Error()
}

func summary(rows []entry) {
	counts := map[string]int{}
	stages := [6]int{}
	for _, e := range rows {
		counts[e.category]++
		stages[e.phase]++
	}
	var names []string
	for c := range counts {
		names = append(names, c)
	}
	sort.Strings(names)
	for _, c := range names {
		fmt.Printf("%s\t%d\n", c, counts[c])
	}
	fmt.Printf("阶段 1–5 %v，合计 %d\n", stages[1:], len(rows))
}

func outside(root, out string) error {
	if out == "" {
		return errors.New("请用 -out 指定仓库外的新 CSV 文件")
	}
	abs, err := filepath.Abs(out)
	if err != nil {
		return err
	}
	dir, err := filepath.EvalSymlinks(filepath.Dir(abs))
	if err != nil {
		return err
	}
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		return err
	}
	rel, err := filepath.Rel(root, dir)
	if err != nil {
		return err
	}
	if rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return errors.New("-out 应位于仓库外")
	}
	return nil
}

func run(path string) error {
	root, err := os.Getwd()
	if err != nil {
		return err
	}
	if err := outside(root, path); err != nil {
		return err
	}
	f, err := os.Open("tools/i18n-inventory/corrections.csv")
	if err != nil {
		return err
	}
	defer f.Close()
	rows, err := inventory()
	if err != nil {
		return err
	}
	stale, err := correct(rows, f)
	if err != nil {
		return err
	}
	for _, line := range stale {
		fmt.Fprintln(os.Stderr, line)
	}
	scope, err := os.Open("docs/多语言/首期清单.csv")
	if err != nil {
		return err
	}
	defer scope.Close()
	if err = markFirst(rows, scope); err != nil {
		return err
	}
	out, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	if err = export(out, rows); err != nil {
		out.Close()
		return err
	}
	if err = out.Close(); err != nil {
		return err
	}
	summary(rows)
	return nil
}

func main() {
	path := flag.String("out", "", "仓库外的新 CSV 文件")
	flag.Parse()
	if err := run(*path); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// 首期是跨模块路径，范围按核对过的清单确定，查找方式同人工更正。
// 对不上源码的不妨碍列出新源码，逐条报告后由维护者核对。
func markFirst(rows []entry, r io.Reader) error {
	records, err := csv.NewReader(r).ReadAll()
	if err != nil {
		return err
	}
	if len(records) == 0 || len(records[0]) != 8 || records[0][0] != "语义键" {
		return errors.New("首期清单表头错误")
	}
	var want []key
	seen := map[key]bool{}
	for _, row := range records[1:] {
		if row[7] == "补充" {
			continue
		}
		n, err := strconv.Atoi(row[4])
		if err != nil {
			return err
		}
		if k := (key{row[3], n, row[1]}); !seen[k] { // 同一处文字可能兼作按钮、悬停和读屏名
			seen[k] = true
			want = append(want, k)
		}
	}
	text := func(e entry) string {
		if e.whole != "" {
			return e.whole
		}
		return e.value
	}
	for i, at := range place(rows, text, want) {
		if at == nil {
			fmt.Fprintf(os.Stderr, "首期清单失效 %s:%d %q，原文不存在或位置有歧义\n", want[i].path, want[i].line, want[i].value)
		}
		for _, i := range at {
			rows[i].phase = 1
		}
	}
	return nil
}
