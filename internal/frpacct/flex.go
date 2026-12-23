package frpacct

import (
	"bytes"
	"encoding/json"
	"math"
	"strconv"
	"strings"
)

// 平台返回的数，文档里有的写成数字、有的写成字符串（OpenFrp 的 local_port 两份文档就一份是 "25565"、一份是 25565），
// 下面几个类型两种都认，null、认不出来的、NaN 和无穷大（"NaN"、"Infinity" 这类）按零值。

type flexInt int64

func (v *flexInt) UnmarshalJSON(b []byte) error {
	*v = 0
	s := strings.TrimSpace(strings.Trim(string(bytes.TrimSpace(b)), `"`))
	if s == "" || s == "null" {
		return nil
	}
	if i, err := strconv.ParseInt(s, 10, 64); err == nil {
		*v = flexInt(i)
	} else if f, ok := finite(s); ok && f >= math.MinInt64 && f < math.MaxInt64 {
		*v = flexInt(f)
	}
	return nil
}

// finite s 解成一个有限的数（NaN、无穷大不算）。
func finite(s string) (float64, bool) {
	f, err := strconv.ParseFloat(s, 64)
	return f, err == nil && !math.IsNaN(f) && !math.IsInf(f, 0)
}

type flexFloat float64

func (v *flexFloat) UnmarshalJSON(b []byte) error {
	*v = 0
	s := strings.TrimSpace(strings.Trim(string(bytes.TrimSpace(b)), `"`))
	if f, ok := finite(s); ok {
		*v = flexFloat(f)
	}
	return nil
}

// flexBool true / false、1 / 0、"true" / "false" 都认。
type flexBool bool

func (v *flexBool) UnmarshalJSON(b []byte) error {
	s := strings.ToLower(strings.TrimSpace(strings.Trim(string(bytes.TrimSpace(b)), `"`)))
	switch s {
	case "true", "1":
		*v = true
	default:
		if f, ok := finite(s); ok {
			*v = f != 0
		} else {
			*v = false
		}
	}
	return nil
}

// flexString 字符串，或者被写成了数字的字符串（樱花隧道的 remote 是端口或域名）。
type flexString string

func (v *flexString) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	var s string
	if json.Unmarshal(b, &s) == nil {
		*v = flexString(s)
		return nil
	}
	if string(b) == "null" {
		*v = ""
		return nil
	}
	*v = flexString(b)
	return nil
}
