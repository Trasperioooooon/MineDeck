// Package casewire 故障报告的提交协议：MineDeck（internal/cases）和官网上的接收程序（services/casebox）共用的格式。
//
// 凭证由提交的一方生成、发送之前先存好，编号由凭证算出来：没收到回应时重发一次不会变成两份，
// 之后凭同一个凭证撤回。接收的一方只存凭证的摘要。
package casewire

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"regexp"
	"strings"
	"unicode/utf8"
)

const (
	Schema = "minedeck.case/v1"
	// Mark 报告最后一行，认格式用。
	Mark = "<!-- " + Schema + " -->"
	// TokenHeader 撤回（DELETE）时放凭证的请求头。
	TokenHeader = "X-Case-Token"

	MaxText = 64 << 10 // 报告全文最多几个字节
	MaxBody = MaxText*2 + 4<<10
)

// Submission 提交的内容。分类要用的核心、版本、模组都由接收的一方从全文里取：发出去的只有用户看到的那一份，
// 他去掉了的段不会从别的字段漏出去。
type Submission struct {
	Schema string `json:"schema"`
	Token  string `json:"token"`
	Text   string `json:"text"` // 报告全文，用户看到的就是它
}

var tokenRe = regexp.MustCompile(`^[0-9a-f]{32}$`)

// ValidToken 凭证的格式对不对。
func ValidToken(t string) bool { return tokenRe.MatchString(t) }

// Digest 凭证的摘要。
func Digest(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// ID 由凭证算出的编号。
func ID(token string) string { return "r_" + Digest(token)[:16] }

// Check 内容合不合格式。「故障」开头的是服务器的故障，「问题」开头的是 MineDeck 自己的问题。
func (s *Submission) Check() error {
	switch {
	case s.Schema != Schema:
		return errors.New("不认识的格式")
	case !ValidToken(s.Token):
		return errors.New("凭证格式不对")
	case len(s.Text) > MaxText:
		return errors.New("内容太长")
	case !utf8.ValidString(s.Text):
		return errors.New("不是 UTF-8 文本")
	case !strings.HasPrefix(s.Text, "### 故障\n") && !strings.HasPrefix(s.Text, "### 问题\n") || !strings.HasSuffix(strings.TrimSpace(s.Text), Mark):
		return errors.New("不是 MineDeck 整理的报告")
	}
	return nil
}
