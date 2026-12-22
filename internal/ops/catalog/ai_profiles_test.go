package catalog

import (
	"errors"
	"net/http"
	"strings"
	"testing"

	"minedeck/internal/ai"
)

func profileOfflineHTTP() *http.Client {
	return &http.Client{Transport: secRoundTripFunc(func(*http.Request) (*http.Response, error) {
		return nil, errors.New("测试里不许联网")
	})}
}

type selectiveKeys struct {
	r3MemKeys
	broken string
}

func (k *selectiveKeys) Get(name string) (string, error) {
	if name == k.broken {
		return "", errors.New("无法解密")
	}
	return k.r3MemKeys.Get(name)
}

func TestProfileRedaction(t *testing.T) {
	newCatalog(t)
	keys := &selectiveKeys{}
	svc := ai.NewService(ai.Options{Dir: t.TempDir(), Keys: keys, HTTP: profileOfflineHTTP()})
	redactor := NewRedactor("test-local-token", svc)
	preset, base, model := "custom", "https://example.invalid", "m"
	secrets := []string{"first-private-value", "second-private-value", "first-private-value-longer"}
	for i, key := range secrets {
		v, err := svc.SaveProfile(ai.ProfilePatch{Preset: &preset, BaseURL: &base, Model: &model, Key: &key, Activate: i == 0})
		if err != nil {
			t.Fatal(err)
		}
		if i == 1 {
			keys.broken = "ai.key." + v.Profiles[i].ID
		}
	}
	if got := redactor.Text(strings.Join(secrets, " ")); got != "*** "+secrets[1]+" ***" {
		t.Fatal("一项解不开时仍应遮蔽其他项")
	}
	keys.broken = ""
	if got := redactor.Text(strings.Join(secrets, " ")); got != "*** *** ***" {
		t.Fatal("没有遮蔽每家服务商的 Key")
	}
	changed := "changed-private-value"
	if _, err := svc.SaveProfile(ai.ProfilePatch{ID: svc.View().Profiles[2].ID, Key: &changed}); err != nil {
		t.Fatal(err)
	}
	if redactor.Text(changed) != "***" {
		t.Fatal("脱敏器未读取最新密钥")
	}
	// 自建中转常把 Key 填成 1、test 这类短词：按 Key 遮的话，日志里每个 1 都会变成 ***
	short := "1"
	if _, err := svc.SaveProfile(ai.ProfilePatch{ID: svc.View().Profiles[2].ID, Key: &short}); err != nil {
		t.Fatal(err)
	}
	if s := "[12:01:11] 1 player online"; redactor.Text(s) != s {
		t.Fatalf("短 Key 不该把正文遮坏：%s", redactor.Text(s))
	}
}
