package procutil

import (
	"regexp"
	"strconv"
	"strings"
)

// ExpandedPrefix 标记控制台 SSE 流中由「... N more」展开补全的堆栈帧，前端可据此弱化显示。
const ExpandedPrefix = "\x01"

var (
	moreLineRe    = regexp.MustCompile(`^(\s*)\.\.\. (\d+) more(?:\s*)$`)
	frameIndentRe = regexp.MustCompile(`^(\t+| {2,})(at .+)$`)
	causedByRe    = regexp.MustCompile(`^(\t*)Caused by: `)
	suppressedRe  = regexp.MustCompile(`^(\t*)Suppressed: `)
)

const maxExpandMore = 2000

type stackLevel struct {
	parent []string
	cur    []string
}

// StackExpander 按行流式展开 Java 堆栈中的「... N more」省略行。
// 支持多层 Caused by 与缩进的 Suppressed 堆栈；找不到对应上层帧或数量不合法时原样保留。
type StackExpander struct {
	levels []stackLevel
	tagged bool
}

// NewStackExpander 创建流式堆栈展开器。tagged 为 true 时，展开出的帧前加 ExpandedPrefix（\x01）。
func NewStackExpander(tagged bool) *StackExpander {
	return &StackExpander{tagged: tagged}
}

func (e *StackExpander) ensureDepth(d int) {
	for len(e.levels) <= d {
		e.levels = append(e.levels, stackLevel{})
	}
}

func (e *StackExpander) Push(line string) []string {
	if m := causedByRe.FindStringSubmatch(line); m != nil {
		d := len(m[1])
		e.ensureDepth(d)
		prev := e.levels[d].cur
		e.levels = e.levels[:d+1]
		e.levels[d] = stackLevel{parent: append([]string(nil), prev...)}
		return []string{line}
	}
	if m := suppressedRe.FindStringSubmatch(line); m != nil {
		d := len(m[1])
		var parent []string
		if d > 0 && d-1 < len(e.levels) {
			parent = append([]string(nil), e.levels[d-1].cur...)
		} else if len(e.levels) > 0 {
			parent = append([]string(nil), e.levels[len(e.levels)-1].cur...)
		}
		e.ensureDepth(d)
		e.levels = e.levels[:d+1]
		e.levels[d] = stackLevel{parent: parent}
		return []string{line}
	}
	if m := moreLineRe.FindStringSubmatch(line); m != nil {
		indent := m[1]
		n, err := strconv.Atoi(m[2])
		if err == nil && n > 0 && n <= maxExpandMore && len(e.levels) > 0 {
			d := len(e.levels) - 1
			if tabs := countLeadingTabs(indent); tabs > 0 && tabs-1 < len(e.levels) {
				d = tabs - 1
			}
			lv := &e.levels[d]
			if len(lv.parent) >= n {
				omitted := lv.parent[len(lv.parent)-n:]
				out := make([]string, 0, n)
				for _, frame := range omitted {
					lv.cur = append(lv.cur, frame)
					if e.tagged {
						out = append(out, ExpandedPrefix+indent+frame)
					} else {
						out = append(out, indent+frame)
					}
				}
				return out
			}
		}
		return []string{line}
	}
	if m := frameIndentRe.FindStringSubmatch(line); m != nil {
		if len(e.levels) == 0 {
			e.levels = []stackLevel{{}}
		}
		d := len(e.levels) - 1
		if tabs := countLeadingTabs(m[1]); tabs > 0 && tabs-1 < len(e.levels) {
			d = tabs - 1
		}
		e.levels[d].cur = append(e.levels[d].cur, m[2])
		return []string{line}
	}

	// 普通非缩进行：若当前层已经收集过堆栈帧，说明上一个异常块已结束，重置以便记录下一个根异常。
	// 若当前层尚未收集到帧（例如异常消息本身跨了多行），保留 parent 供紧随其后的堆栈使用。
	if !strings.HasPrefix(line, "\t") {
		if len(e.levels) == 0 || len(e.levels[len(e.levels)-1].cur) > 0 {
			e.levels = []stackLevel{{}}
		}
	}
	return []string{line}
}

func countLeadingTabs(s string) int {
	n := 0
	for n < len(s) && s[n] == '\t' {
		n++
	}
	return n
}

// ExpandMorePlain 展开整段日志中的「... N more」省略行，返回不含特殊前缀的纯文本行切片。
func ExpandMorePlain(lines []string) []string {
	exp := NewStackExpander(false)
	out := make([]string, 0, len(lines))
	for _, l := range lines {
		out = append(out, exp.Push(l)...)
	}
	return out
}
