package app

import (
	"errors"
	"fmt"
	"strings"
	"unicode"

	"golang.org/x/crypto/bcrypt"
)

const (
	// AccessPasswordMinRunes 远程访问密码最小长度（字符数 / rune）。
	AccessPasswordMinRunes = 12
	// AccessPasswordMaxBytes bcrypt 仅处理前 72 字节，超过直接拒绝以免尾部静默截断。
	AccessPasswordMaxBytes = 72
	// AccessPasswordBcryptCost 远程访问密码 bcrypt cost。
	AccessPasswordBcryptCost = 12
)

var weakPasswordBases = map[string]struct{}{
	"minedeck":      {},
	"minecraft":     {},
	"password":      {},
	"passw0rd":      {},
	"admin":         {},
	"administrator": {},
	"root":          {},
	"server":        {},
	"qwerty":        {},
	"asdfgh":        {},
	"zxcvbn":        {},
	"letmein":       {},
	"welcome":       {},
	"changeme":      {},
	"default":       {},
	"iloveyou":      {},
	"dragon":        {},
	"monkey":        {},
	"master":        {},
	"shadow":        {},
	"sunshine":      {},
}

var sequencePatterns = []string{
	"01234567890",
	"09876543210",
	"abcdefghijklmnopqrstuvwxyz",
	"zyxwvutsrqponmlkjihgfedcba",
	"qwertyuiop",
	"poiuytrewq",
	"asdfghjkl",
	"lkjhgfdsa",
	"zxcvbnm",
	"mnbvcxz",
	"1qaz2wsx3edc",
	"qazwsxedc",
	"1q2w3e4r",
}

// ValidateAccessPassword 校验远程访问密码强度（至少 12 字符、最长 72 字节、禁控制字符、字符类别、防重复与常见弱口令）。
func ValidateAccessPassword(pw string) error {
	if pw == "" {
		return errors.New("密码不能为空")
	}
	for _, r := range pw {
		if unicode.IsControl(r) {
			return errors.New("访问密码不能包含控制字符或换行")
		}
	}
	runes := []rune(pw)
	if len(runes) < AccessPasswordMinRunes {
		return fmt.Errorf("访问密码至少需要 %d 个字符", AccessPasswordMinRunes)
	}
	if len(pw) > AccessPasswordMaxBytes {
		return fmt.Errorf("访问密码不能超过 %d 字节（避免 bcrypt 静默截断）", AccessPasswordMaxBytes)
	}

	var hasUpper, hasLower, hasDigit, hasSymbol bool
	uniq := make(map[rune]struct{}, len(runes))
	for _, r := range runes {
		uniq[r] = struct{}{}
		switch {
		case unicode.IsUpper(r):
			hasUpper = true
		case unicode.IsLower(r):
			hasLower = true
		case unicode.IsDigit(r):
			hasDigit = true
		default:
			hasSymbol = true
		}
	}

	if len(uniq) <= 2 || hasRepeatingCycle(runes, 4) {
		return errors.New("访问密码过于简单，不能仅由单一或周期重复字符组成")
	}

	classes := 0
	for _, ok := range []bool{hasUpper, hasLower, hasDigit, hasSymbol} {
		if ok {
			classes++
		}
	}
	if len(runes) < 16 && classes < 2 {
		return errors.New("12–15 位访问密码至少需包含大写字母、小写字母、数字或符号中的两类")
	}

	if hasSequentialDigits(runes, 6) || isWeakPasswordContent(pw) {
		return errors.New("访问密码包含常见弱口令、连续数字或键盘序列，请更换更强的口令")
	}
	return nil
}

// HashAccessPassword 校验强度并用 bcrypt (cost 12) 生成哈希。
func HashAccessPassword(pw string) (string, error) {
	if err := ValidateAccessPassword(pw); err != nil {
		return "", err
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(pw), AccessPasswordBcryptCost)
	if err != nil {
		return "", err
	}
	return string(hash), nil
}

func hasRepeatingCycle(runes []rune, maxPeriod int) bool {
	n := len(runes)
	for p := 1; p <= maxPeriod && p*3 <= n; p++ {
		match := true
		for i := p; i < n; i++ {
			if runes[i] != runes[i%p] {
				match = false
				break
			}
		}
		if match {
			return true
		}
	}
	return false
}

func hasSequentialDigits(runes []rune, minLen int) bool {
	ascRun, descRun := 1, 1
	for i := 1; i < len(runes); i++ {
		prev, cur := runes[i-1], runes[i]
		if prev >= '0' && prev <= '9' && cur >= '0' && cur <= '9' {
			if (cur-prev+10)%10 == 1 {
				ascRun++
			} else {
				ascRun = 1
			}
			if (prev-cur+10)%10 == 1 {
				descRun++
			} else {
				descRun = 1
			}
			if ascRun >= minLen || descRun >= minLen {
				return true
			}
		} else {
			ascRun, descRun = 1, 1
		}
	}
	return false
}

func isDigitsOrEmpty(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func isWeakPasswordContent(pw string) bool {
	low := strings.ToLower(pw)
	for _, seq := range sequencePatterns {
		for i := 0; i+6 <= len(seq); i++ {
			if strings.Contains(low, seq[i:i+6]) {
				return true
			}
		}
	}

	// 去掉数字与常见分隔符号后若仅余单个常见弱词（如 minedeck2026!、admin_123456），直接拦截
	var lettersOnly strings.Builder
	for _, r := range low {
		if r >= 'a' && r <= 'z' {
			lettersOnly.WriteRune(r)
		}
	}
	base := lettersOnly.String()
	if _, bad := weakPasswordBases[base]; bad {
		return true
	}
	compact := strings.Map(func(r rune) rune {
		if r == '-' || r == '_' || r == ' ' || r == '.' {
			return -1
		}
		return unicode.ToLower(r)
	}, pw)
	for weak := range weakPasswordBases {
		if rest, ok := strings.CutPrefix(compact, weak); ok && isDigitsOrEmpty(rest) {
			return true
		}
	}
	if _, bad := weakPasswordBases[strings.TrimSpace(low)]; bad {
		return true
	}
	return false
}
