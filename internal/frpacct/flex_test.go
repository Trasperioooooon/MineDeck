package frpacct

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"slices"
	"testing"

	"golang.org/x/crypto/nacl/box"
)

// 宽松解码：数字写成字符串、字符串写成数字、null、缺字段、认不出来的、NaN 和无穷大。
func TestFlexTypes(t *testing.T) {
	type doc struct {
		I flexInt    `json:"i"`
		F flexFloat  `json:"f"`
		B flexBool   `json:"b"`
		S flexString `json:"s"`
	}
	for _, c := range []struct {
		in   string
		want doc
	}{
		{`{}`, doc{}}, // 缺字段
		{`{"i":null,"f":null,"b":null,"s":null}`, doc{}},
		{`{"i":7,"f":1.5,"b":true,"s":"abc"}`, doc{7, 1.5, true, "abc"}},
		{`{"i":"8","f":"2.5","b":"true","s":40001}`, doc{8, 2.5, true, "40001"}},
		{`{"i":"9.9","f":3,"b":1,"s":"  x  "}`, doc{9, 3, true, "  x  "}},
		{`{"i":3.7,"f":"0","b":"0","s":true}`, doc{3, 0, false, "true"}},
		{`{"i":"abc","f":"abc","b":"yes","s":""}`, doc{}},
		{`{"i":"NaN","f":"NaN","b":"NaN"}`, doc{}},
		{`{"i":"Infinity","f":"-Infinity","b":"Inf"}`, doc{}},
		{`{"i":1e30,"f":"+Inf","b":"1"}`, doc{0, 0, true, ""}},
		{`{"i":" 12 ","f":" 4.5 ","b":" TRUE "}`, doc{12, 4.5, true, ""}},
	} {
		var got doc
		if err := json.Unmarshal([]byte(c.in), &got); err != nil || got != c.want {
			t.Errorf("%s → %+v %v（应为 %+v）", c.in, got, err, c.want)
		}
		if _, err := json.Marshal(got); err != nil {
			t.Errorf("%s 解出来的编不回 JSON：%v", c.in, err)
		}
	}
}

// 节点允许的远程端口范围（OpenFrp 的 allowPort）。
func TestParsePortRange(t *testing.T) {
	for in, want := range map[string][]int{
		"(50000,60000)": {50000, 60000}, "[1, 2]": {1, 2}, "1-2": {1, 2}, "1~2": {1, 2}, "10，20": {10, 20}, " ( 5 , 5 ) ": {5, 5},
		"": nil, "null": nil, "(0,5)": nil, "(5,70000)": nil, "(6,5)": nil, "abc": nil, "(1,2,3)": nil, "123456": nil,
	} {
		if got := parsePortRange(in); !slices.Equal(got, want) {
			t.Errorf("%q → %v（应为 %v）", in, got, want)
		}
	}
}

// 授权结果解不开的几种：密文不是 base64、服务器公钥不对、密文太短、密钥对不上、解出来的放不进请求头。
func TestOpenAuthDataFailures(t *testing.T) {
	cpub, cpriv, _ := box.GenerateKey(rand.Reader)
	spub, spriv, _ := box.GenerateKey(rand.Reader)
	_, other, _ := box.GenerateKey(rand.Reader)
	seal := func(plain string, priv *[32]byte) string {
		var nonce [24]byte
		_, _ = rand.Read(nonce[:])
		return base64.StdEncoding.EncodeToString(box.Seal(nonce[:], []byte(plain), &nonce, cpub, priv))
	}
	spk := base64.URLEncoding.EncodeToString(spub[:])
	if got, err := openAuthData(seal("OPENFRP-fake-authorization-ok", spriv), spk, cpriv); err != nil || got != "OPENFRP-fake-authorization-ok" {
		t.Fatalf("正常的：%q %v", got, err)
	}
	for name, c := range map[string][2]string{
		"密文不是 base64":    {"不是base64!!", spk},
		"服务器公钥不对":        {seal("x-fake-auth", spriv), base64.URLEncoding.EncodeToString([]byte("short"))},
		"服务器公钥不是 base64": {seal("x-fake-auth", spriv), "%%%"},
		"密文太短":           {base64.StdEncoding.EncodeToString(make([]byte, 30)), spk},
		"密钥对不上":          {seal("x-fake-auth", other), spk},
		"解出来的带换行":        {seal("fake\nauth", spriv), spk},
		"解出来的是空的":        {seal("   ", spriv), spk},
	} {
		if got, err := openAuthData(c[0], c[1], cpriv); err == nil {
			t.Errorf("%s：应当解不开，得到 %q", name, got)
		}
	}
}
