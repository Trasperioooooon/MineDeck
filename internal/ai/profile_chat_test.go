package ai

import (
	"fmt"
	"net/http"
	"testing"
)

func TestProfileChatAfterSwitch(t *testing.T) {
	f := newFake(t, func(_ int, r recorded, w http.ResponseWriter) {
		if r.Header.Get("Authorization") != "Bearer "+commitOldKey {
			t.Error("聊天使用了切换后的密钥")
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: "+`{"choices":[{"index":0,"delta":{"content":"好"}}]}`+"\n\n")
		fmt.Fprint(w, "data: "+`{"choices":[{"index":0,"delta":{},"finish_reason":"stop"}],"usage":{"prompt_tokens":120,"completion_tokens":30}}`+"\n\ndata: [DONE]\n\n")
	})
	s := NewService(Options{Dir: t.TempDir(), Keys: &memKeys{m: map[string]string{}}, HTTP: f.srv.Client()})
	id := addCustom(t, s, f.srv.URL, commitOldKey, true)
	if err := s.SetPrices([]CustomPrice{{Model: "m", Currency: "CNY", Input: 1, Output: 2}}); err != nil {
		t.Fatal(err)
	}
	cl, err := s.Client(true)
	if err != nil {
		t.Fatal(err)
	}
	conv, err := cl.NewConversation("测试", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := conv.AddUser("开始"); err != nil {
		t.Fatal(err)
	}
	addCustom(t, s, "https://another.example", commitNewKey, true)
	if _, err := s.SaveProfile(ProfilePatch{ID: s.Current().ID, Model: strp("other")}); err != nil {
		t.Fatal(err)
	}
	res, err := cl.Chat(t.Context(), conv, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.RemoveProfile(id, nil); err != nil {
		t.Fatal(err)
	}
	if c := s.Record(FeatAssistant, res); c == nil || c.Currency != "CNY" || !near(c.Amount, 180e-6) {
		t.Fatalf("切换后未按原模型计费：%+v", c)
	}
}
