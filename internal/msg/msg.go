// Package msg 为界面保留消息编号和参数。调用方仍用原来的中文和错误链，
// 只有网页响应和需要恢复的任务记录会显式写出 Message。
package msg

import (
	"errors"
	"fmt"
)

// Args 仅包含原文已显示的值。字符串不再解释，数字是数量。
type Args map[string]any

// Message 的 Text 是中文原文，网页、日志、命令行和 AI 都用这一份。
type Message struct {
	ID   string `json:"id"`
	Args Args   `json:"args,omitempty"`
	Text string `json:"-"`
}

func (m *Message) String() string { return m.Text }

type Bytes struct {
	Bytes int64 `json:"bytes"`
}

// ID 用于端口、版本、进程号等不按数量格式化的值。
func ID(v any) string { return fmt.Sprint(v) }

func New(id string, args Args, text string) *Message {
	return &Message{ID: id, Args: args, Text: text}
}

func Sprintf(id string, args Args, format string, a ...any) *Message {
	return New(id, args, fmt.Sprintf(format, a...))
}

type annotated struct {
	error
	message *Message
}

func (e *annotated) ErrorMessage() *Message { return e.message }
func (e *annotated) Unwrap() error          { return e.error }

// With 给已有错误附加消息，保留原错误供 errors.Is 和 errors.As 使用。
func With(err error, id string, args Args) error {
	if err == nil {
		return nil
	}
	return &annotated{err, New(id, args, err.Error())}
}

// Reword 在操作层只去掉内部状态前缀时沿用同一条界面消息。
func Reword(text string, m *Message) error {
	if m == nil {
		return errors.New(text)
	}
	return &formatted{message: New(m.ID, m.Args, text), text: text}
}

type formatted struct {
	message *Message
	text    string
}

func (e *formatted) Error() string          { return e.text }
func (e *formatted) ErrorMessage() *Message { return e.message }

type single struct {
	*formatted
	cause error
}

func (e *single) Unwrap() error { return e.cause }

type multiple struct {
	*formatted
	causes []error
}

func (e *multiple) Unwrap() []error { return e.causes }

// Errorf 交给 fmt 处理 %w，包括多次和带位置的引用。直接返回同一层的原因，
// 使 errors.Unwrap 与替换前相同。
func Errorf(id string, args Args, format string, a ...any) error {
	err := fmt.Errorf(format, a...)
	return formattedError(err, New(id, args, err.Error()))
}

// Wrapf 同一句原文需要分别保留单个或多个 %w 时，用同一条消息和各自的错误格式串。
func Wrapf(m *Message, format string, a ...any) error {
	return formattedError(fmt.Errorf(format, a...), m)
}

func formattedError(err error, m *Message) error {
	e := &formatted{m, err.Error()}
	switch w := err.(type) {
	case interface{ Unwrap() error }:
		return &single{e, w.Unwrap()}
	case interface{ Unwrap() []error }:
		return &multiple{e, w.Unwrap()}
	}
	return e
}

// FromError 只穿过原文不变的包装（例如状态码）。外层可能已经脱敏、
// 截断或替换了底层错误，不能把隐藏的参数重新送到网页。
func FromError(err error) *Message {
	for err != nil {
		if e, ok := err.(interface{ ErrorMessage() *Message }); ok {
			return e.ErrorMessage()
		}
		next := errors.Unwrap(err)
		if next == nil || next.Error() != err.Error() {
			break
		}
		err = next
	}
	return nil
}

// Cause 只用于原本就以 %s、%v 或 %w 完整显示的错误。
func Cause(err error) any {
	if m := FromError(err); m != nil {
		return m
	}
	return fmt.Sprint(err)
}

// Hint 只取实际提供这条提示的错误，避免误用更深层的另一条提示。
func Hint(err error, text string) *Message {
	var h interface{ Hint() string }
	if text != "" && errors.As(err, &h) {
		if provider, ok := h.(interface{ HintMessage() *Message }); ok {
			if m := provider.HintMessage(); m != nil && m.Text == text {
				return m
			}
		}
	}
	return nil
}

// List 让词包决定列表分隔符。单项保留原值，二分组合避免长列表嵌套过深。
func List[T any](items []T, pair func(first, rest any) *Message) any {
	switch len(items) {
	case 0:
		return ""
	case 1:
		return items[0]
	}
	mid := len(items) / 2
	return pair(List(items[:mid], pair), List(items[mid:], pair))
}
