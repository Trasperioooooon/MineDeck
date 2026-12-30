package secret

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"minedeck/internal/errhint"
	"minedeck/internal/errhint/hintcheck"
)

func TestUnreadableHintReasonMessage(t *testing.T) {
	want := map[string][2]string{
		"windows": {"network.failure.savedAccount", "可能换了电脑或系统账户"},
		"darwin":  {"network.failure.savedKeychain", "可能换了电脑或钥匙串中的主密钥已丢失或变更"},
	}
	w, ok := want[runtime.GOOS]
	if !ok {
		w = [2]string{"network.failure.savedKeyFile", "可能换了机器或主密钥文件已丢失"}
	}
	if m := UnreadableHintReasonMessage(); m.ID != w[0] || m.Text != w[1] || UnreadableHintReason() != w[1] {
		t.Fatalf("%s %q", m.ID, m.Text)
	}
}

func TestKeyFileProblemByPlatform(t *testing.T) {
	old := KeyDir()
	dir := t.TempDir()
	SetKeyDir(dir)
	t.Cleanup(func() { SetKeyDir(old) })
	if err := os.Mkdir(filepath.Join(dir, KeyFileName), 0o700); err != nil {
		t.Fatal(err)
	}
	if problem := KeyFileProblem(); (problem != "") != (runtime.GOOS == "linux") {
		t.Fatalf("%s 上检查主密钥文件的结果不符：%q", runtime.GOOS, problem)
	}
	switch runtime.GOOS {
	case "windows":
		if ErrUnreadable.Error() != "保存的密钥读不出来。可能换了电脑或 Windows 用户。请重新填写。" {
			t.Fatal("Windows 的密钥报错不应变化")
		}
	case "darwin":
		if !strings.Contains(ErrUnreadable.Error(), "钥匙串") || strings.Contains(ErrUnreadable.Error(), "secret.key") || strings.Contains(ErrUnreadable.Error(), "Windows 用户") {
			t.Fatalf("macOS 应提示系统钥匙串中的主密钥可能丢失或不匹配：%q", ErrUnreadable.Error())
		}
	default:
		if !strings.Contains(ErrUnreadable.Error(), "secret.key") || strings.Contains(ErrUnreadable.Error(), "Windows 用户") {
			t.Fatal("非 Windows 应提示主密钥文件可能丢失或被替换")
		}
	}
	// 密文格式错误或来自其他系统，不应被同时存在的文件问题盖掉。
	for _, s := range []string{"dpapi:@@", "keyfile:@@", "keychain:@@"} {
		_, err := Unseal(s)
		for _, e := range []error{err, CheckReadable(s)} {
			if !errors.Is(e, ErrUnreadable) || errors.Is(e, ErrKeyUnusable) {
				t.Fatalf("密文错误分类不对：%v", e)
			}
		}
	}
}

func TestStoreCorruptJSONAndUnreadableHints(t *testing.T) {
	oldDir := KeyDir()
	SetKeyDir("")
	t.Cleanup(func() { SetKeyDir(oldDir) })

	dir := t.TempDir()
	path := filepath.Join(dir, "secrets.json")

	// 1. 坏 JSON：读时报错带「密钥存储文件坏了」提示，但 Set 会自动重建并写回。
	if err := os.WriteFile(path, []byte("{not valid json"), 0o600); err != nil {
		t.Fatal(err)
	}
	st := NewStore(path)
	_, err := st.Get("cf.key")
	if err == nil {
		t.Fatal("坏 JSON 应报错")
	}
	hint := errhint.FromError(err)
	if !strings.Contains(hint, "密钥存储文件坏了") {
		t.Fatalf("坏 JSON 提示不符：%q", hint)
	}
	if strings.Contains(hint, "换了电脑") {
		t.Fatalf("坏 JSON 不应误报换了电脑：%q", hint)
	}
	if herr := hintcheck.CheckUIHint(hint); herr != nil {
		t.Fatal(herr)
	}

	if runtime.GOOS == "windows" || runtime.GOOS == "linux" || runtime.GOOS == "darwin" {
		if err := st.Set("cf.key", "recovered-secret"); err != nil {
			t.Fatalf("Set 遇到坏 JSON 应能自动重建：%v", err)
		}
		if got, err := st.Get("cf.key"); err != nil || got != "recovered-secret" {
			t.Fatalf("重建后读回不一致：got=%q err=%v", got, err)
		}
	}

	// 2. DPAPI 密文解不开：Get 返回 ErrUnreadable，附带换电脑或账户提示。
	if err := os.WriteFile(path, []byte(`{"cf.key":"dpapi:not-valid-base64!!!"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err = st.Get("cf.key")
	if err == nil {
		t.Fatal("解不开的密文应报错")
	}
	hint = errhint.FromError(err)
	if !strings.Contains(hint, UnreadableHintReason()) || (runtime.GOOS == "windows" && !strings.Contains(hint, "可能换了电脑或系统账户")) {
		t.Fatalf("解不开的提示不符：%q", hint)
	}
	if herr := hintcheck.CheckUIHint(hint); herr != nil {
		t.Fatal(herr)
	}
}

// secrets.json 用编辑器存过可能带 BOM：照常读，再存一项时别的项都还在。
// 以前当成坏文件，一存就从空的重建，别的密钥全没了。
func TestStoreKeepsOtherItemsWhenFileHasBOM(t *testing.T) {
	if prefix == "" {
		t.Skip("这个系统上没有密钥存储")
	}
	oldDir := KeyDir()
	dir := t.TempDir()
	SetKeyDir(dir)
	t.Cleanup(func() { SetKeyDir(oldDir) })
	path := filepath.Join(dir, "secrets.json")
	st := NewStore(path)
	for _, n := range []string{"ai.key", "mcp.token"} {
		if err := st.Set(n, "old "+n); err != nil {
			t.Fatal(err)
		}
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, append([]byte("\xef\xbb\xbf"), b...), 0o600); err != nil {
		t.Fatal(err)
	}
	if set, unreadable := st.State("mcp.token"); !set || unreadable {
		t.Fatalf("带 BOM 时应照常读: set=%v unreadable=%v", set, unreadable)
	}
	if err := st.Set("ai.key", "new ai.key"); err != nil {
		t.Fatal(err)
	}
	for n, want := range map[string]string{"ai.key": "new ai.key", "mcp.token": "old mcp.token"} {
		if got, err := st.Get(n); err != nil || got != want {
			t.Fatalf("%s 读回来不对: got=%q err=%v", n, got, err)
		}
	}
}

func TestCrossPlatformSealedNeverReturnedAsPlaintext(t *testing.T) {
	oldDir := KeyDir()
	dir := t.TempDir()
	SetKeyDir(dir)
	t.Cleanup(func() { SetKeyDir(oldDir) })

	if !IsSealed("dpapi:AAAA") {
		t.Fatal("IsSealed 必须识别 dpapi: 前缀")
	}
	if !IsSealed("keyfile:AAAA") {
		t.Fatal("IsSealed 必须识别 keyfile: 前缀")
	}
	if !IsSealed("keychain:AAAA") {
		t.Fatal("IsSealed 必须识别 keychain: 前缀")
	}
	if IsSealed("plain-api-key") {
		t.Fatal("纯明文不应被识别为已加密")
	}

	st := NewStore(filepath.Join(dir, "secrets.json"))
	cases := []struct {
		name  string
		value string
	}{
		{"dpapi", "dpapi:AAAA"},
		{"keyfile", "keyfile:AAAA"},
		{"keychain", "keychain:AAAA"},
	}

	checkRejects := func(stage string) {
		for _, tc := range cases {
			got, err := Unseal(tc.value)
			if !errors.Is(err, ErrUnreadable) || got != "" {
				t.Fatalf("%s: Unseal(%s) got=%q err=%v, want ErrUnreadable", stage, tc.name, got, err)
			}
			if Readable(tc.value) {
				t.Fatalf("%s: Readable(%s) 必须为 false", stage, tc.name)
			}
			if err := os.WriteFile(filepath.Join(dir, "secrets.json"), []byte(`{"k":"`+tc.value+`"}`), 0o600); err != nil {
				t.Fatal(err)
			}
			got, err = st.Get("k")
			if !errors.Is(err, ErrUnreadable) || got != "" {
				t.Fatalf("%s: Store.Get(%s) got=%q err=%v, want ErrUnreadable", stage, tc.name, got, err)
			}
			set, unreadable := st.State("k")
			if set || !unreadable {
				t.Fatalf("%s: Store.State(%s) got set=%v unreadable=%v, want false/true", stage, tc.name, set, unreadable)
			}
		}
	}

	checkRejects("before-keyfile")
	if _, err := os.Stat(filepath.Join(dir, KeyFileName)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("仅做 Unseal/Readable 检查不应自动创建 %s: %v", KeyFileName, err)
	}

	if runtime.GOOS == "windows" || runtime.GOOS == "linux" || runtime.GOOS == "darwin" {
		if _, err := Seal("seed-live-key"); err != nil {
			t.Fatalf("Seal failed: %v", err)
		}
		checkRejects("with-live-key")
	}
}
