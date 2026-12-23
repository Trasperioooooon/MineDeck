package cases

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"minedeck/internal/casewire"
)

func ptr(s string) *string { return &s }

func newBugBench(t *testing.T) *bench {
	b := newBench(t, t.TempDir())
	b.s.o.Common = func() (Env, Known) {
		return Env{App: "3.5.0", OS: "Windows 11"}, Known{Players: []string{"Alex_9"}, Servers: []string{"另一台服"}}
	}
	return b
}

// AI 写的草稿：隐去全部服务器的名字，同一问题改原来那条，攒多了不收；不混进故障记录。
func TestDraftBug(t *testing.T) {
	b := newBugBench(t)
	if err := b.s.DraftBug("周末生存服", "", "s1", BugEdit{Problem: ptr("换 Java 不生效，Alex_9 在另一台服也碰到")}); err != nil {
		t.Fatal(err)
	}
	if err := b.s.DraftBug("", "Cursor", "", BugEdit{Problem: ptr("  换 Java 不生效，Alex_9 在另一台服也碰到 "), Steps: ptr("1.2.3.4 上试过")}); err != nil {
		t.Fatal(err)
	}
	l := b.s.Feedback()
	if len(l) != 1 || l[0].By != "Cursor" || strings.Contains(l[0].Title, "另一台服") {
		t.Fatalf("%+v", l)
	}
	b.none("反馈不是故障")
	if b.s.NeedNote("周末生存服") != "" {
		t.Error("反馈不该引出写原因的提醒")
	}
	if err := b.s.Note("周末生存服", "", ptr("x"), nil); err != ErrNoCase {
		t.Errorf("故障的原因不该写进反馈：%v", err)
	}
	for i := range maxDrafts - 1 {
		if err := b.s.DraftBug("", "", "", BugEdit{Problem: ptr(fmt.Sprint("问题 ", i))}); err != nil {
			t.Fatal(err)
		}
	}
	if err := b.s.DraftBug("", "", "", BugEdit{Problem: ptr("再来一条")}); err != ErrDrafts {
		t.Errorf("攒多了：%v", err)
	}
	if err := b.s.DraftBug("", "", "", BugEdit{Problem: ptr(" \n ")}); err != ErrEmpty {
		t.Errorf("空的：%v", err)
	}
	b.s.Forget("周末生存服")
	if n := len(newBench(t, b.dir).s.Feedback()); n != maxDrafts { // 说到的那台服务器删了，反馈也留着
		t.Errorf("重开以后还在：%d", n)
	}
}

// 人填的：空着的不列、不能提交、不会越攒越多；提交出去的格式接收那头认得。
func TestSaveBug(t *testing.T) {
	var got casewire.Submission
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&got)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()
	b := newBugBench(t)
	b.s.o.Endpoint = srv.URL
	id, err := b.s.SaveBug("", BugEdit{})
	if err != nil {
		t.Fatal(err)
	}
	if again, _ := b.s.SaveBug("", BugEdit{}); again != id || len(b.s.Feedback()) != 0 {
		t.Fatal("空着的接着用，也不列出来")
	}
	r, err := b.s.Report(id, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := b.s.Submit(t.Context(), id, nil, r.Digest); err != ErrEmpty {
		t.Fatalf("空着不能提交：%v", err)
	}
	if _, err := b.s.SaveBug(id, BugEdit{Problem: ptr("*按钮* 点了没反应\n" + strings.Repeat("长", 300)), Steps: ptr("Alex_9 点一下")}); err != nil {
		t.Fatal(err)
	}
	r, _ = b.s.Report(id, []string{"problem"})
	if len(r.Sections) != 4 || r.Sections[0].Max != maxProblem || len([]rune(r.Sections[0].Text)) != maxProblem || !strings.HasPrefix(r.Text, "### 问题\n") || strings.Contains(r.Text, "Alex_9") ||
		!strings.Contains(r.Text, "MineDeck：3.5.0") || strings.Contains(r.Text, "核心：") {
		t.Fatalf("%+v", r)
	}
	if err := b.s.Submit(t.Context(), id, nil, r.Digest); err != nil || got.Check() != nil || got.Text != r.Text {
		t.Fatalf("%v %v", err, got.Check())
	}
	if _, err := b.s.SaveBug(id, BugEdit{Problem: ptr("改")}); err != ErrNoCase {
		t.Errorf("提交过的不能再改：%v", err)
	}
	if l := b.s.Feedback(); len(l) != 1 || !l[0].Submitted {
		t.Errorf("%+v", l)
	}
	if err := b.s.Withdraw(t.Context(), id); err != nil || b.s.Feedback()[0].Submitted {
		t.Error(err)
	}
	// 只写了步骤、把问题删空了：都还列得出来，不能找不回
	if _, err := b.s.SaveBug(id, BugEdit{Problem: ptr("")}); err != nil || b.s.Feedback()[0].Title != "未填写问题" {
		t.Errorf("%v %+v", err, b.s.Feedback())
	}
	if other, _ := b.s.SaveBug("", BugEdit{}); other == id || len(b.s.Feedback()) != 1 {
		t.Error("写了一半的不能当成空的接着用")
	}
	// 没等到回应的，全删空了也要列着，不然撤不回
	srv.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(504) })
	id, _ = b.s.SaveBug("", BugEdit{Problem: ptr("x")})
	r, _ = b.s.Report(id, nil)
	if err := b.s.Submit(t.Context(), id, nil, r.Digest); err == nil {
		t.Fatal("应报没等到回应")
	}
	if _, err := b.s.SaveBug(id, BugEdit{Problem: ptr("")}); err != nil {
		t.Fatal(err)
	}
	if other, _ := b.s.SaveBug("", BugEdit{}); other == id || len(b.s.Feedback()) != 2 {
		t.Errorf("%+v", b.s.Feedback())
	}
}
