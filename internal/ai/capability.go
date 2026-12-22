package ai

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// ToolCapability 只记录工具调用能力，不保存测试请求、回复或报错。
type ToolCapability string

const (
	ToolsUnknown ToolCapability = ""       // 未测过，或没有调用测试工具
	ToolsMulti   ToolCapability = "multi"  // 调用后交还结果，第二轮也成功
	ToolsSingle  ToolCapability = "single" // 能调用，但交还结果后第二轮失败
	ToolsNone    ToolCapability = "none"   // 服务商明确不支持工具
)

func (c ToolCapability) known() bool { return c == ToolsMulti || c == ToolsSingle || c == ToolsNone }

func (c Current) scope() string {
	b, _ := json.Marshal([]string{c.Preset, c.BaseURL, string(c.Protocol), c.Model})
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// NoteUnsupported 正式会话收到明确拒绝时，也让之后创建的会话使用建议模式。
func (s *Service) NoteUnsupported(target Current) error {
	return s.saveCapability(target, ToolsNone, false, nil, nil)
}

// 切换使用中项不影响原配置的结论。换过 Key 或改过又改回也必须拒绝旧请求。
func (s *Service) matchLocked(target Current) int {
	i := s.file.index(target.ID)
	if i < 0 || target.Preset == "" {
		return -1
	}
	p := s.file.Profiles[i]
	if p.toolRevision != target.revision || p.target().scope() != target.scope() {
		return -1
	}
	return i
}

// saveCapability 存下 target 这份配置的结论；配置已经换过的不存。
// tested 表示结论来自「测试连接」带着工具测通的那次（capability 是 ToolsUnknown 时才看它）。
func (s *Service) saveCapability(target Current, capability ToolCapability, tested bool, eager, fallback *bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.matchLocked(target)
	if i < 0 {
		return nil
	}
	f := s.file
	f.Profiles = slices.Clone(f.Profiles)
	next := &f.Profiles[i]
	if capability.known() {
		next.ToolCapability, next.ToolScope = capability, target.scope()
	} else if tested && next.ToolCapability == ToolsNone {
		// 这次带着工具测通了、只是模型没去调用：说不准能不能用，但「不支持」肯定不对了。
		// 不清掉的话，聊天时偶然被拒过一次的，点「测试连接」也恢复不了，新会话一直只能给建议
		next.ToolCapability, next.ToolScope = ToolsUnknown, ""
	} else if eager == nil {
		return nil
	}
	if eager != nil {
		next.Eager, next.Fallback = eager, fallback
	}
	if err := s.save(f); err != nil {
		return fmt.Errorf("保存模型能力失败：%w", err)
	}
	s.installLocked(f)
	return nil
}

const toolTerms = `(?:tools|tool calling|tool calls|tool use|function calling)`

var unsupportedTools = regexp.MustCompile(
	`\b(?:does not support|do not support|doesnt support|cannot use|unsupported(?: parameter)?|unknown (?:parameter|field)|unrecognized (?:request )?(?:argument|parameter)(?: supplied)?)[ :]+(?:the )?` + toolTerms + `\b` +
		`|\b` + toolTerms + `\s+(?:(?:is|are)\s+)?(?:not supported|unsupported|not available|disabled)\b` +
		`|no endpoints found that support tool use|不支持(?:使用)?(?:工具|函数调用)|工具(?:调用)?(?:不受支持|不可用)`)

// ToolsUnsupported 只认明确拒绝工具的说法。参数格式、思考回传、工具结果顺序等错误也常提到 tool，不据此降档。
func ToolsUnsupported(err error) bool {
	var e *APIError
	if !errors.As(err, &e) || (e.Status != 400 && e.Status != 404 && e.Status != 422 && e.Status != 501) {
		return false
	}
	msg := e.lowerText()
	if reasoningField.MatchString(msg) || containsAny(msg, contextWords) || containsAny(msg, []string{"eager_input_streaming", "tools[", "tools.0", "tool_choice", "parallel_tool_calls"}) {
		return false
	}
	return unsupportedTools.MatchString(strings.NewReplacer("'", "", `"`, "", "`", "", "_", " ").Replace(msg))
}
