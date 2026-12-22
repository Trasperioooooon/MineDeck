package ai

import (
	"bytes"
	"strings"
)

// 中转可能在成功响应里回显鉴权头。正文和思考按增量交给界面，
// 如果一段的结尾恰好是 Key 的开头，等下一段到来再决定是否可以发出。
func maskReplyEvents(key string, emit func(Event)) (func(Event), func()) {
	if key == "" {
		return emit, func() {}
	}
	var text, reasoning string
	push := func(e Event) {
		var tail *string
		switch e.Type {
		case EvText:
			tail = &text
		case EvReasoning:
			tail = &reasoning
		default:
			emit(e)
			return
		}
		s := strings.ReplaceAll(*tail+e.Text, key, "***")
		*tail = ""
		for i := max(0, len(s)-len(key)+1); i < len(s); i++ {
			if strings.HasPrefix(key, s[i:]) {
				*tail, s = s[i:], s[:i]
				break
			}
		}
		if s != "" {
			e.Text = s
			emit(e)
		}
	}
	flush := func() {
		if reasoning != "" {
			emit(Event{Type: EvReasoning, Text: reasoning})
		}
		if text != "" {
			emit(Event{Type: EvText, Text: text})
		}
	}
	return push, flush
}

// 返回的汇总结果和后续会话历史也不能保留服务商回显的 Key。
func (r *Result) maskReplyKey(key string) {
	if key == "" {
		return
	}
	r.Model = strings.ReplaceAll(r.Model, key, "***")
	// 只替换完整的字符串值。短 Key 可能出现在 JSON 字段名或数字中。
	for _, field := range []*string{&r.Text, &r.Reasoning} {
		if strings.Contains(*field, key) {
			old := *field
			*field = strings.ReplaceAll(old, key, "***")
			r.msg = bytes.ReplaceAll(r.msg, mustJSON(old), mustJSON(*field))
		}
	}
}
