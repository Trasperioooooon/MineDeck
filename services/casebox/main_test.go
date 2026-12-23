package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"minedeck/internal/casewire"
)

// text 照 internal/cases 的 compose 拼一份报告。
func text(print, title, env, cause, fix, change, log string) string {
	b := "### 故障\n\n```text\n特征：" + print + "\n规则：x（" + title + "）\n说明\n```\n\n"
	for _, s := range [][2]string{{"原因", cause}, {"解决办法", fix}} {
		if s[1] != "" {
			b += "### " + s[0] + "\n\n" + s[1] + "\n\n"
		}
	}
	for _, s := range [][2]string{{"改动内容", change}, {"环境", env}, {"关键日志", log}, {"模组清单", "create 0.5.1\njei 15.3.0.4（已禁用）"}} {
		if s[1] != "" {
			b += "### " + s[0] + "\n\n```text\n" + s[1] + "\n```\n\n"
		}
	}
	return b + casewire.Mark + "\n"
}

const forgeEnv = "核心：forge 47.4.0（Minecraft 1.20.1）\nJava：17\n内存：最大 6144 MB（本机 32768 MB）\nMineDeck：3.5.0"

func tok(n int) string { return fmt.Sprintf("%032x", n) }

type rig struct {
	t *testing.T
	s *store
	h http.Handler
}

func newRig(t *testing.T) *rig {
	s, err := openStore(filepath.Join(t.TempDir(), "x.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.db.Close() })
	return &rig{t, s, (&server{s: s}).routes()}
}

func (r *rig) http(method, path, token string, body any) (int, string) {
	r.t.Helper()
	raw, _ := json.Marshal(body)
	q := httptest.NewRequest(method, path, bytes.NewReader(raw))
	if token != "" {
		q.Header.Set(casewire.TokenHeader, token)
	}
	w := httptest.NewRecorder()
	r.h.ServeHTTP(w, q)
	return w.Code, w.Body.String()
}

func (r *rig) send(n int, body string) {
	r.t.Helper()
	if c, s := r.http("POST", "/api/cases", "", casewire.Submission{Schema: casewire.Schema, Token: tok(n), Text: body}); c != 200 {
		r.t.Fatal(c, s)
	}
}

func (r *rig) find(f filter, words ...string) string {
	r.t.Helper()
	hits, err := r.s.search(context.Background(), words, f)
	if err != nil {
		r.t.Fatal(err)
	}
	var ids []string
	for _, h := range hits {
		for n := range 100 {
			if h.ID == casewire.ID(tok(n)) {
				ids = append(ids, fmt.Sprint(n))
			}
		}
	}
	return strings.Join(ids, " ")
}

func TestParse(t *testing.T) {
	p := parse(text("missing-deps:create,flywheel", "缺少前置模组", forgeEnv, `缺 \*flywheel\*，@`+"\u200b"+`x`, "装上", "新增 flywheel 0.6.11\njei 从 15.2.0.27 换成 15.3.0.4\n移除 optifine 1.0（a.jar）\nJava 从 17 换成 21\n新增 JVM 参数 -Xss1M\n修改文件 config/a.toml", "### 故障\nboom"))
	if p.Kind != "fault" || p.Print != "missing-deps:create,flywheel" || p.Title != "缺少前置模组" || p.Core != "forge" || p.Build != "47.4.0" || p.MC != "1.20.1" || p.Java != 17 || p.App != "3.5.0" || p.Cause != "缺 *flywheel*，@x" || !strings.Contains(p.Log, "boom") {
		t.Errorf("%+v", p)
	}
	if got := fmt.Sprint(p.Mods); got != "[{create  involved} {flywheel  involved} {flywheel 0.6.11 added} {jei 15.3.0.4 changed} {optifine 1.0 removed} {create 0.5.1 installed} {jei 15.3.0.4 installed}]" {
		t.Error(got)
	}
	if p := parse(text("crash:NullPointerException in com.a.B.c", "服务器异常退出", "", "", "", "", "")); len(p.Mods) != 2 || p.Core != "" {
		t.Errorf("%+v", p)
	}
	// 不止一种故障：以最后一种为准，前面几种提到的模组仍搜得到
	two := "### 故障\n\n```text\n特征：missing-deps:flywheel\n规则：missing-deps（缺少前置模组）\n启动过程中退出，出现 1 次\n\n特征：mixin:MixinApplyError\n规则：mixin（Mixin 冲突）\n```\n"
	if p := parse(two); p.Print != "mixin:MixinApplyError" || p.Title != "Mixin 冲突" || fmt.Sprint(p.Mods) != "[{flywheel  involved}]" {
		t.Errorf("%+v", p)
	}
	bug := "### 问题\n\n换过 Java 以后仍用旧的\n第二行\n\n### 复现步骤\n\n换一次\n\n### 环境\n\n```text\nMineDeck：3.5.0\n```\n\n" + casewire.Mark + "\n"
	if p := parse(bug); p.Kind != "app" || p.Title != "换过 Java 以后仍用旧的" || p.App != "3.5.0" || categoryOf(p.Kind, p.Print) != "app" {
		t.Errorf("%+v", p)
	}
	if err := (&casewire.Submission{Schema: casewire.Schema, Token: tok(1), Text: bug}).Check(); err != nil {
		t.Error(err)
	}
	if p := parse("### 故障\n\n```text\n特征：" + strings.Repeat("长", 5000) + "\n```\n"); len([]rune(p.Print)) != 300 {
		t.Error("特征太长要截短")
	}
	for v, want := range map[string]int{"1.20.1": 1020001, "1.21": 1021000, "26.1": 26001000, "26.1-rc-1": 26001000, "24w14a": 0, "": 0} {
		if got := mcKey(v); got != want {
			t.Errorf("%s：%d", v, got)
		}
	}
	for print, want := range map[string]string{"missing-deps:a": "deps", "mixin": "conflict", "crash:X in a.b": "crash", "crash in a.b": "crash", "新规则:x": "other", "": "other"} {
		if got := categoryOf("fault", print); got != want {
			t.Errorf("%s：%s", print, got)
		}
	}
}

func TestSearch(t *testing.T) {
	r := newRig(t)
	r.send(1, text("missing-deps:create,flywheel", "缺少前置模组", forgeEnv, "机械动力需要飞轮", "安装 Flywheel 0.6.11", "新增 flywheel 0.6.11", "Missing dependency"))
	r.send(2, text("mixin:sodium", "Mixin 冲突", "核心：fabric 0.16.9（Minecraft 1.21.4）\nJava：21", "", "删掉 sodium", "移除 sodium 0.6.5", "MixinApplyError at com.example.RenderHook"))
	r.send(3, text("out-of-memory", "内存不够", "核心：paper（Minecraft 1.21.1）\nJava：21", "", "", "最大内存从 4096 MB 改成 6144 MB", "java.lang.OutOfMemoryError"))
	for _, x := range []struct {
		f     filter
		words []string
		want  string
	}{
		{filter{}, []string{"flywheel"}, "1"},
		{filter{}, []string{"机械动力"}, "1"},
		{filter{}, []string{"飞轮"}, "1"}, // 两个字的
		{filter{}, []string{"RenderHook"}, "2"},
		{filter{}, []string{"rH"}, "2"}, // 只在日志里的短词
		{filter{}, []string{"内存不够"}, "3"},
		{filter{}, []string{"flywheel", "sodium"}, ""},
		{filter{}, []string{`a"b OR *`}, ""},
		{filter{}, []string{"100%"}, ""},
		{filter{Category: "conflict"}, nil, "2"},
		{filter{Core: "Forge"}, nil, "1"},
		{filter{Mod: "sodium"}, nil, "2"},
		{filter{Mod: "jei"}, nil, ""}, // 只是装着的不算
		{filter{MCMin: "1.21", MCMax: "1.21.3"}, nil, "3"},
		{filter{Status: "new", Print: "mixin:sodium"}, []string{"删掉"}, "2"},
	} {
		if got := r.find(x.f, x.words...); got != x.want {
			t.Errorf("%+v %v：%q，应为 %q", x.f, x.words, got, x.want)
		}
	}
	// 标题、模组里的排在日志前面
	r.send(4, text("crash", "服务器异常退出", forgeEnv, "", "", "", "loading flywheel"))
	if got := r.find(filter{}, "flywheel"); got != "1 4" {
		t.Error(got)
	}
}

// 整理：归类以后，已有的和以后来的同特征报告都算进去；没发布的不公开，公开的那一份没有原文。
func TestEntries(t *testing.T) {
	r, ctx := newRig(t), context.Background()
	r.send(1, text("missing-deps:flywheel", "缺少前置模组", forgeEnv, "", "装上飞轮", "", "secret-log"))
	r.send(2, text("missing-deps:flywheel", "缺少前置模组", forgeEnv, "", "装 Flywheel", "", ""))
	r.send(3, text("mixin", "Mixin 冲突", "", "", "", "", ""))
	g, err := r.s.groups(ctx, filter{Status: "new"})
	if err != nil || len(g) != 2 || g[0].Count != 2 || len(g[0].Fixes) != 2 || len(g[0].IDs) != 2 || g[0].Cores != "forge" {
		t.Fatalf("%v %+v", err, g)
	}
	e := entry{Slug: "create-flywheel", Category: "deps", Title: "机械动力缺少 Flywheel", Fix: "安装 Flywheel", Cores: []string{"Forge"}, MCMin: "1.20.1", Mods: []string{"Create"}, Prints: []string{"missing-deps:flywheel"}}
	for _, bad := range []func(*entry){func(e *entry) { e.Slug = "../x" }, func(e *entry) { e.Category = "x" }, func(e *entry) { e.Fix = " " }, func(e *entry) { e.MCMin = "很旧" }} {
		x := e
		bad(&x)
		if r.s.putEntry(ctx, x) == nil {
			t.Errorf("不该收：%+v", x)
		}
	}
	if err := r.s.putEntry(ctx, e); err != nil {
		t.Fatal(err)
	}
	r.send(4, text("missing-deps:flywheel", "缺少前置模组", forgeEnv, "", "", "", ""))
	if got := r.find(filter{Status: "merged"}); len(strings.Fields(got)) != 3 {
		t.Fatalf("同特征的都该归进去：%s", got)
	}
	if k, _ := r.s.export(ctx); len(k.Entries) != 0 {
		t.Fatal("草稿不公开")
	}
	if err := r.s.setEntry(ctx, e.Slug, "published"); err != nil {
		t.Fatal(err)
	}
	c, body := r.http("GET", "/api/kb", "", nil)
	if c != 200 || !strings.Contains(body, "create-flywheel") || !strings.Contains(body, `"reports": 3`) || strings.Contains(body, "secret-log") || strings.Contains(body, "r_") {
		t.Fatal(c, body)
	}
	for _, w := range []string{"Flywheel", "机械动力", "安装"} {
		if l, err := r.s.listEntries(ctx, []string{w}, "", ""); err != nil || len(l) != 1 {
			t.Errorf("搜 %s：%v %d", w, err, len(l))
		}
	}
	// 特征改归别的条目；更新文字以后按新的搜
	if err := r.s.putEntry(ctx, entry{Slug: "other", Category: "deps", Title: "另一条", Fix: "换个办法", Prints: e.Prints}); err != nil {
		t.Fatal(err)
	}
	if l, _ := r.s.listEntries(ctx, nil, "", ""); len(l) != 2 || l[0].Reports != 0 || l[1].Reports != 3 {
		t.Fatalf("%+v", l)
	}
	// 标过不处理的不算进来；转成了 issue 的，条目不再要这种特征时也不退回「没整理」
	if err := errors.Join(r.s.setReport(ctx, casewire.ID(tok(1)), "ignored", ""), r.s.setReport(ctx, casewire.ID(tok(2)), "merged", "https://example.com/1")); err != nil {
		t.Fatal(err)
	}
	if err := r.s.putEntry(ctx, entry{Slug: "other", Category: "deps", Title: "另一条", Fix: "换个办法"}); err != nil {
		t.Fatal(err)
	}
	if a, b, c := r.find(filter{Status: "ignored"}), r.find(filter{Status: "merged"}), r.find(filter{Status: "new"}); a != "1" || b != "2" || c != "4 3" && c != "3 4" {
		t.Fatalf("不处理 %q，已整理 %q，没整理 %q", a, b, c)
	}
	e.Title = "改了名字"
	if err := r.s.putEntry(ctx, e); err != nil {
		t.Fatal(err)
	}
	if a := r.find(filter{Status: "ignored"}); a != "1" {
		t.Fatalf("重新归类不该动不处理的：%q", a)
	}
	if l, _ := r.s.listEntries(ctx, []string{"机械动力"}, "", ""); len(l) != 0 {
		t.Error("旧标题不该还搜得到")
	}
}

func TestSubmitLimitsAndWithdraw(t *testing.T) {
	r, ctx := newRig(t), context.Background()
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.Local)
	r.s.now, r.s.maxDaily, r.s.maxTotal = func() time.Time { return now }, 2, 3
	body := text("mixin", "x", "", "", "", "", "日志内容")
	r.send(1, body)
	r.send(1, strings.Replace(body, "日志内容", "改过的内容", 1)) // 没收到回应再发一次：还是一份
	if got := r.find(filter{}, "改过的内容"); got != "1" || r.find(filter{}, "日志内容") != "" {
		t.Fatal(got)
	}
	r.send(2, body)
	post := func(n int) int {
		c, _ := r.http("POST", "/api/cases", "", casewire.Submission{Schema: casewire.Schema, Token: tok(n), Text: body})
		return c
	}
	if c := post(3); c != 503 {
		t.Fatalf("今天的名额用完了：%d", c)
	}
	now = now.AddDate(0, 0, 1)
	if post(3) != 200 || post(4) != 503 {
		t.Fatal("第二天能收，总数满了不收")
	}
	if c, _ := r.http("DELETE", "/api/cases", tok(9), nil); c != 200 || r.find(filter{}) != "3 2 1" && r.find(filter{}) != "3 1 2" {
		t.Fatal("没有的那份也算成功，别人的不动", c, r.find(filter{}))
	}
	for range 2 {
		if c, _ := r.http("DELETE", "/api/cases", tok(1), nil); c != 200 || r.find(filter{}, "改过的内容") != "" {
			t.Fatal(c)
		}
	}
	if c, _ := r.http("DELETE", "/api/cases", "../../x", nil); c != 400 {
		t.Fatal(c)
	}
	// 处理过的过了期限清掉，没处理的留着
	if err := r.s.setReport(ctx, casewire.ID(tok(2)), "ignored", ""); err != nil {
		t.Fatal(err)
	}
	now = now.AddDate(1, 0, 1)
	if n, err := r.s.prune(ctx, 365); err != nil || n != 1 || r.find(filter{}) != "3" {
		t.Fatal(n, err, r.find(filter{}))
	}
}

func TestRejects(t *testing.T) {
	r := newRig(t)
	good := casewire.Submission{Schema: casewire.Schema, Token: tok(1), Text: text("mixin", "x", "", "", "", "", "")}
	for name, fn := range map[string]func(*casewire.Submission){
		"格式":   func(s *casewire.Submission) { s.Schema = "x" },
		"凭证":   func(s *casewire.Submission) { s.Token = "../x" },
		"不是报告": func(s *casewire.Submission) { s.Text = "随便写的" },
		"太长": func(s *casewire.Submission) {
			s.Text = "### 故障\n" + strings.Repeat("x", casewire.MaxText) + casewire.Mark
		},
	} {
		s := good
		fn(&s)
		if c, _ := r.http("POST", "/api/cases", "", s); c != 400 {
			t.Errorf("%s：%d", name, c)
		}
	}
	if c, _ := r.http("POST", "/api/cases", "", map[string]string{"text": strings.Repeat("x", casewire.MaxBody)}); c != 413 {
		t.Errorf("整个请求太大：%d", c)
	}
	if c, _ := r.http("GET", "/api/cases", "", nil); c != http.StatusMethodNotAllowed {
		t.Errorf("没有查看的接口：%d", c)
	}
}

// 命令行：整理时用的几条走一遍，数据库重开还在。
func TestCommands(t *testing.T) {
	db := filepath.Join(t.TempDir(), "a.db")
	do := func(in string, args ...string) string {
		t.Helper()
		var out bytes.Buffer
		if err := run(append([]string{args[0], "-db", db}, args[1:]...), strings.NewReader(in), &out); err != nil {
			t.Fatalf("%v：%v", args, err)
		}
		return out.String()
	}
	s, err := openStore(db)
	if err != nil {
		t.Fatal(err)
	}
	r := &rig{t, s, (&server{s: s}).routes()}
	r.send(1, text("mixin:a", "Mixin 冲突", forgeEnv, "", "删掉 a", "", ""))
	s.db.Close()
	if out := do("", "groups", "-status", "new"); !strings.Contains(out, "mixin:a") {
		t.Error(out)
	}
	if out := do("", "show", casewire.ID(tok(1))); !strings.HasPrefix(out, "### 故障") {
		t.Error(out)
	}
	do(`{"slug":"a","category":"conflict","title":"t","fix":"f","prints":["mixin:a"]}`, "put")
	do("", "publish", "a")
	if out := do("", "export"); !strings.Contains(out, `"slug": "a"`) {
		t.Error(out)
	}
	if out := do("", "stats"); !strings.Contains(out, `"merged": 1`) || !strings.Contains(out, `"published": 1`) {
		t.Error(out)
	}
	do("", "issue", casewire.ID(tok(1)), "https://github.com/a/b/issues/1")
	do("", "backup", filepath.Join(t.TempDir(), "b.db"))
	for _, bad := range [][]string{{"show", "r_none"}, {"publish", "none"}, {"xx"}, {"show"}} {
		if err := run(append([]string{bad[0], "-db", db}, bad[1:]...), strings.NewReader(""), &bytes.Buffer{}); err == nil {
			t.Errorf("应报错：%v", bad)
		}
	}
	if err := run([]string{"put", "-db", db}, strings.NewReader(`{"slug":"b","titel":"x"}`), &bytes.Buffer{}); err == nil {
		t.Error("键名写错应报错")
	}
	if err := serve(nil, "0.0.0.0:1", 1); err == nil {
		t.Error("不许监听回环以外的地址")
	}
}
