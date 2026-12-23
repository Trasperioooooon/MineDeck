package news

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

type obj = map[string]any

func mod(id string, more ...obj) obj {
	it := obj{"id": id, "kind": "mod", "title": strings.ToUpper(id), "summary": "说明", "updated": "2026-12-23", "modrinth": "gvQqBUqZ", "body": "正文"}
	for _, m := range more {
		for k, v := range m {
			if v == nil {
				delete(it, k)
			} else {
				it[k] = v
			}
		}
	}
	return it
}

func feedOf(items ...any) []byte {
	b, _ := json.Marshal(obj{"schema": 1, "updated": "2026-12-23", "items": items})
	return b
}

func ids(items []Item) []string {
	out := []string{}
	for _, it := range items {
		out = append(out, it.ID)
	}
	return out
}

func TestParseKeepsKnownFields(t *testing.T) {
	items, err := Parse(feedOf(
		obj{"id": "topic-a", "kind": "topic", "title": "专题", "summary": "一组", "updated": "2026-12-20", "fit": "Fabric",
			"members": []string{"m2", "没有这一条", "guide", "m1", "m2"}, "body": "正文", "url": "https://x.test/", "以后加的字段": 1},
		mod("m1"), mod("m2", obj{"kind": "modplugin", "links": []obj{{"label": "文档", "url": "https://docs.test/a?b=1"}}}),
		obj{"id": "ext", "kind": "plugin", "title": "Vault", "summary": "接口", "updated": "2026-12-23", "url": "https://dev.test/vault",
			"loaders": []string{"paper", "不认识", "spigot", "paper"}, "body": "正文"},
		obj{"id": "guide", "kind": "guide", "title": "教程", "summary": "说明", "updated": "2026-12-23", "url": "https://docs.test/", "lang": "en", "body": "正文"},
	), "3.5.0")
	if err != nil {
		t.Fatal(err)
	}
	if got := ids(items); !slices.Equal(got, []string{"topic-a", "m1", "m2", "ext", "guide"}) {
		t.Fatalf("条目：%v", got)
	}
	if !slices.Equal(items[0].Members, []string{"m2", "m1"}) {
		t.Errorf("专题的成员只留这一份里有的、有 Modrinth 项目的，去掉重复：%v", items[0].Members)
	}
	if items[0].URL != "" {
		t.Error("专题不该带着别的类别的字段")
	}
	if !slices.Equal(items[3].Loaders, []string{"paper", "spigot"}) {
		t.Errorf("加载器：%v", items[3].Loaders)
	}
	if want := []Link{{"文档", "https://docs.test/a?b=1"}}; !reflect.DeepEqual(items[2].Links, want) {
		t.Errorf("外链：%v", items[2].Links)
	}
	b, _ := json.Marshal(items)
	if strings.Contains(string(b), "null") {
		t.Errorf("JSON 里不该有 null：%s", b)
	}
}

// 单条不合格的丢掉，旁边的照常。
func TestParseDropsBadItems(t *testing.T) {
	long := func(n int) string { return strings.Repeat("长", n) }
	link := func(u string) obj { return obj{"links": []obj{{"label": "文档", "url": u}}} }
	bad := map[string]any{
		"不是对象":          "字",
		"null":          nil,
		"编号有大写":         mod("Bad"),
		"编号像路径":         mod("../bad"),
		"编号太长":          mod(strings.Repeat("a", 65)),
		"类别不认识":         mod("bad", obj{"kind": "skin"}),
		"标题是数字":         mod("bad", obj{"title": 1}),
		"标题空白":          mod("bad", obj{"title": "  "}),
		"标题太长":          mod("bad", obj{"title": long(maxTitle + 1)}),
		"标题里有换行":        mod("bad", obj{"title": "a\nb"}),
		"标题里有改变方向的字符":   mod("bad", obj{"title": "moc.live\u202e"}),
		"说明太长":          mod("bad", obj{"summary": long(maxSummary + 1)}),
		"没有正文":          mod("bad", obj{"body": " \n"}),
		"正文里有控制字符":      mod("bad", obj{"body": "a\x01b"}),
		"日期不存在":         mod("bad", obj{"updated": "2026-02-30"}),
		"项目 ID 写成 slug": mod("bad", obj{"modrinth": "lithium-mod"}),
		"项目 ID 带斜杠":     mod("bad", obj{"modrinth": "../aaaaa"}),
		"模组既没有项目 ID 也没有地址": mod("bad", obj{"modrinth": nil}),
		"外链是 http":  mod("bad", link("http://docs.test/")),
		"外链是脚本":     mod("bad", link("javascript:alert(1)")),
		"外链是 data":  mod("bad", link("data:text/html,x")),
		"外链带账号":     mod("bad", link("https://modrinth.com@evil.test/")),
		"外链有引号":     mod("bad", link(`https://docs.test/"onclick="x`)),
		"外链有反斜杠":    mod("bad", link(`https://docs.test\@evil.test/`)),
		"外链有空格":     mod("bad", link("https://docs.test/a b")),
		"外链有中文":     mod("bad", link("https://docs.test/中文")),
		"外链没有主机名":   mod("bad", link("https:///a")),
		"外链是相对地址":   mod("bad", link("/data/x")),
		"外链太长":      mod("bad", link("https://docs.test/"+strings.Repeat("a", maxURL))),
		"外链太多":      mod("bad", obj{"links": slices.Repeat([]obj{{"label": "文档", "url": "https://docs.test/"}}, maxLinks+1)}),
		"外链写成了字":    mod("bad", obj{"links": "https://docs.test/"}),
		"教程没有语言":    mod("bad", obj{"kind": "guide", "url": "https://docs.test/"}),
		"教程没有地址":    mod("bad", obj{"kind": "guide", "lang": "zh"}),
		"专题没有成员":    mod("bad", obj{"kind": "topic", "fit": "Fabric"}),
		"专题的成员都不在":  mod("bad", obj{"kind": "topic", "fit": "Fabric", "members": []string{"没有"}}),
		"专题的成员太多":   mod("bad", obj{"kind": "topic", "fit": "Fabric", "members": slices.Repeat([]string{"ok"}, maxMembers+1)}),
		"专题没写适用于什么": mod("bad", obj{"kind": "topic", "members": []string{"ok"}}),
		"编号重复":      mod("ok", obj{"title": "第二条"}),
		"要更新的程序":    mod("bad", obj{"minVersion": "3.6.0"}),
	}
	for name, it := range bad {
		t.Run(name, func(t *testing.T) {
			items, err := Parse(feedOf(mod("ok"), it, mod("ok2")), "3.5.0")
			if err != nil {
				t.Fatalf("不该整份不要：%v", err)
			}
			if got := ids(items); !slices.Equal(got, []string{"ok", "ok2"}) || items[0].Title != "OK" {
				t.Errorf("应只留合格的两条：%v", got)
			}
		})
	}
}

// 外链认不认：和界面、构建脚本共用一份样例，那边在 internal/web/testdata/news-sites.test.mjs 里跑。
func TestLinkSamples(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("testdata", "links.json"))
	if err != nil {
		t.Fatal(err)
	}
	var v struct{ OK, Bad []string }
	if err := json.Unmarshal(b, &v); err != nil || len(v.OK) < 5 || len(v.Bad) < 20 {
		t.Fatalf("样例没读全：%d、%d 条，%v", len(v.OK), len(v.Bad), err)
	}
	for _, u := range v.OK {
		if !webURL(u) {
			t.Errorf("应认：%q", u)
		}
	}
	for _, u := range v.Bad {
		if webURL(u) {
			t.Errorf("不该认：%q", u)
		}
	}
}

// 整份不要的几种：超过上限、格式版本不认识、不是 JSON、一条能显示的都没有。
func TestParseRejectsFeed(t *testing.T) {
	many := make([]any, maxItems+1)
	for i := range many {
		many[i] = mod(fmt.Sprintf("m%d", i))
	}
	for name, b := range map[string][]byte{
		"网页":       []byte("<!DOCTYPE html><title>登录</title>"),
		"空的":       nil,
		"后面还有东西":   append(feedOf(mod("ok")), "{}"...),
		"别的格式版本":   []byte(`{"schema":2,"items":[]}`),
		"没有条目":     feedOf(),
		"条目都不合格":   feedOf(mod("Bad")),
		"条目太多":     feedOf(many...),
		"单条正文太长":   feedOf(mod("ok"), mod("long", obj{"body": strings.Repeat("长", maxBody+1)})),
		"太长又有字段不对": feedOf(mod("ok"), mod("long", obj{"body": strings.Repeat("长", maxBody+1), "links": "不是数组"})),
		"不对的字段在前面": []byte(`{"schema":1,"items":[{"id":"ok","kind":"mod","title":"好的","summary":"说明","updated":"2026-12-23","modrinth":"gvQqBUqZ","body":"正文"},{"links":{"a":[1]},"title":7,"body":"` + strings.Repeat("长", maxBody+1) + `"}]}`),
		"键的大小写不同":  []byte(`{"schema":1,"items":[{"id":"ok","kind":"mod","title":"好的","summary":"说明","updated":"2026-12-23","modrinth":"gvQqBUqZ","body":"短的","Body":"` + strings.Repeat("长", maxBody+1) + `"}]}`),
		"整份太大":     append(feedOf(mod("ok")), strings.Repeat(" ", maxFeed)...),
		"items是对象": []byte(`{"schema":1,"items":{}}`),
	} {
		if items, err := Parse(b, "3.5.0"); err == nil {
			t.Errorf("%s：应整份不要，却给了 %v", name, ids(items))
		}
	}
	if _, err := Parse(feedOf(many[:maxItems]...), "3.5.0"); err != nil {
		t.Errorf("正好到条数上限应照常：%v", err)
	}
	if _, err := Parse(feedOf(mod("ok", obj{"body": strings.Repeat("长", maxBody)})), "3.5.0"); err != nil {
		t.Errorf("正文正好到上限应照常：%v", err)
	}
}

// 内容的构建脚本：跑它自己的用例，再核对 items/ 和一起提交的 feed.json 对得上。GitHub 上那一份是官网连不上时直接用的，
// 不经过官网构建，忘了重新生成只有这里拦得住。没有 node 就跳过。
func TestFeedBuilder(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("没有 node，跳过资讯构建脚本的测试")
	}
	dir := filepath.Join("..", "..", "website", "news")
	// 这些文件是 node 读的。在这里也看一眼，go test 才知道它们变了，不拿上一次的结果充数
	if err := filepath.WalkDir(dir, func(p string, _ fs.DirEntry, err error) error {
		if err == nil {
			_, err = os.Stat(p)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		if out, err := exec.CommandContext(ctx, node, args...).CombinedOutput(); err != nil {
			t.Fatalf("node %s：%v\n%s", strings.Join(args, " "), err, out)
		}
	}
	run(filepath.Join(dir, "build-feed.test.mjs"))
	run(filepath.Join(dir, "build-feed.mjs"), "--check")
}

// 仓库里随官网发布的那一份，程序一条都不丢：官网脚本和这里对格式的理解要一致。
func TestPublishedFeed(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "website", "news", "feed.json"))
	if err != nil {
		t.Fatal(err)
	}
	var raw struct {
		Items []struct {
			ID      string   `json:"id"`
			Members []string `json:"members"`
		} `json:"items"`
	}
	if err := json.Unmarshal(b, &raw); err != nil {
		t.Fatal(err)
	}
	items, err := Parse(b, "999.0.0")
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != len(raw.Items) {
		t.Fatalf("写了 %d 条，程序只认 %d 条：%v", len(raw.Items), len(items), ids(items))
	}
	for i, it := range items {
		if it.ID != raw.Items[i].ID || len(it.Members) != len(raw.Items[i].Members) {
			t.Errorf("第 %d 条对不上：%s / %s", i, it.ID, raw.Items[i].ID)
		}
	}
}
