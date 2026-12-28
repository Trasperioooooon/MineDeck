package main

import (
	"slices"
	"strings"
	"testing"
)

func mustScan(t *testing.T, path, src string, want ...string) []literal {
	t.Helper()
	got, err := scan(path, []byte(src))
	if err != nil {
		t.Fatal(err)
	}
	values := make([]string, len(got))
	for i, item := range got {
		values[i] = item.value
		if i > 0 && item.offset <= got[i-1].offset {
			t.Fatalf("顺序不符 %#v", got)
		}
		if item.line != 1+strings.Count(src[:item.offset], "\n") {
			t.Fatalf("行号不符 %#v", item)
		}
	}
	if !slices.Equal(values, want) {
		t.Fatalf("得到 %q，预期 %q", values, want)
	}
	return got
}

func TestJSStringsAndRegex(t *testing.T) {
	src := `// "注释"
 const ratio = 6 / 2 / 3, text = '引\'号 // 正文'; /* "忽略" */
 const u="\u4e2d\u{6587}", escaped="\\u6c49";
 const r=/[中/]文\/本/gi; x.replace(/旧/g, "新");
 function test(){return /\u4E2D/.test(x)}`
	got := mustScan(t, "x.js", src, "引'号 // 正文", "中文", `/[中/]文\/本/gi`, "/旧/g", "新", `/\u4E2D/`)
	if got[1].line != 3 || got[2].kind != "JS regexp" || got[3].kind != "JS regexp" || got[5].kind != "JS regexp" {
		t.Fatal(got)
	}
}

func TestNestedTemplate(t *testing.T) {
	src := "let t = `前${f({k:'内'}, /[}]/)}中${`嵌套${n}`}后\\${原样}`;"
	got := mustScan(t, "x.js", src, "前", "内", "中", "嵌套", "后${原样}")
	for _, i := range []int{0, 2, 4} {
		if got[i].params != "${f({k:'内'}, /[}]/)}, ${`嵌套${n}`}" || got[i].whole != src[8:len(src)-1] {
			t.Errorf("%+v", got[i])
		}
	}
	if got[3].params != "${n}" || got[1].params != "" {
		t.Error(got)
	}
	mustScan(t, "x.js", "`无占位\\`符`; `a${1 /* 略 */}\n新行`", "无占位`符", "\n新行")
}

func TestEmbeddedLanguages(t *testing.T) {
	mustScan(t, "index.html", `<!-- 中文 --><i title="说&gt;明">字&#25991;</i><script>/* '注释' */const s='脚本'</script><style>i{content:"样式"}</style>`, "说>明", "字文", "脚本", "样式")
	css := mustScan(t, "x.css", `/* "注释" */[aria-label="条件"]::after{content:"显示"}`, "条件", "显示")
	expectClass(t, css, check, ui)
	got := mustScan(t, "x.m", `NSLog(@"内部 %@"); /* @"略" */ label=@"退出";`, "内部 %@", "退出")
	if got[0].params != "%@" {
		t.Error(got)
	}
	expectClass(t, got, logText, host)
}

func TestGoLiterals(t *testing.T) {
	src := "package p\n// \"略\"\nconst x = `原文\\n`\nvar q = \"\\u6c49\\n%[2]s %% %.2f %w\"\nvar c='字'"
	got := mustScan(t, "x.go", src, `原文\n`, "汉\n%[2]s %% %.2f %w", "字")
	if got[1].params != "%[2]s, %.2f, %w" || got[2].kind != "Go rune" {
		t.Fatal(got)
	}
}

func TestMalformedSource(t *testing.T) {
	for _, s := range []string{"/* 略", "'没有引号", "`中${a", "`中${f('文')"} {
		if _, err := scan("a.js", []byte(s)); err == nil {
			t.Fatalf("未报告错误 %s", s)
		}
	}
}

func TestRegexAfterConditional(t *testing.T) {
	got := mustScan(t, "x.js", `if (ready()) /[中/]/.test(s); f(x)/2 + "中文".length;`, "/[中/]/", "中文")
	if got[0].kind != "JS regexp" {
		t.Fatal(got)
	}
}
