package main

import (
	"bytes"
	"encoding/csv"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCorrections(t *testing.T) {
	const header = "文件,行号,原文,用途分类,理由\n"
	at := func(line int, value string) entry {
		return entry{literal: literal{path: "x.js", line: line, value: value}, category: pending}
	}
	apply := func(rows []entry, records string) int {
		t.Helper()
		stale, err := correct(rows, strings.NewReader(header+records))
		if err != nil {
			t.Fatal(err)
		}
		return len(stale)
	}

	rows := []entry{at(3, "原文")}
	if apply(rows, "x.js,3,原文,界面文字,标题\n") != 0 || rows[0].category != ui || !strings.Contains(rows[0].reason, "标题") {
		t.Fatal(rows)
	}
	// 前面加了几行，同一文件里只有这一处，仍然认得
	if rows = []entry{at(9, "原文")}; apply(rows, "x.js,3,原文,界面文字,标题\n") != 0 || rows[0].category != ui {
		t.Fatal("行号变化后应按原文找到", rows)
	}
	// 两处相同原文都有更正，一处行号吻合，另一处移动过
	rows = []entry{at(3, "原文"), at(9, "原文")}
	if apply(rows, "x.js,7,原文,任务日志,步骤\nx.js,3,原文,界面文字,标题\n") != 0 || rows[0].category != ui || rows[1].category != task {
		t.Fatal("应先认行号吻合的一处", rows)
	}
	// 几处一起移动，按先后配对
	rows = []entry{at(9, "原文"), at(5, "原文")}
	if apply(rows, "x.js,7,原文,任务日志,步骤\nx.js,3,原文,界面文字,标题\n") != 0 || rows[0].category != task || rows[1].category != ui {
		t.Fatal("应按先后配对", rows)
	}
	// 只更正其中一处，前面加了一行
	rows = []entry{at(4, "原文"), at(90, "原文")}
	if apply(rows, "x.js,3,原文,界面文字,标题\n") != 0 || rows[0].category != ui || rows[1].category != pending {
		t.Fatal("应采用明显较近的一处", rows)
	}
	// 找不到，或者分不清是哪一处的，保持原分类并报告
	for name, rows := range map[string][]entry{
		"原文已改":  {at(3, "旧文")},
		"几处相同":  {at(5, "原文"), at(9, "原文")},
		"同一行重复": {at(3, "原文"), at(3, "原文")},
	} {
		if apply(rows, "x.js,3,原文,界面文字,标题\n") != 1 || rows[0].category != pending {
			t.Error(name, rows)
		}
	}
	for _, bad := range []string{"x.js,3,原文,未知,标题", "x.js,3,原文,界面文字,", "x.js,三,原文,界面文字,标题", "x.js,3,原文,界面文字,标题\nx.js,3,原文,任务日志,步骤"} {
		if _, err := correct([]entry{at(3, "原文")}, strings.NewReader(header+bad)); err == nil {
			t.Error(bad)
		}
	}
}

func TestScopeAndCSV(t *testing.T) {
	rows := []entry{{literal: literal{path: "a.js", line: 7, whole: "前${n}后", value: "前", kind: "JS template"}, category: ui, phase: 2}}
	if err := markFirst(rows, strings.NewReader("语义键,原文,参数,文件,行号,宽度,注意,来源\na,前${n}后,n,a.js,7,w,n,JS template\n")); err != nil {
		t.Fatal(err)
	}
	if rows[0].phase != 1 {
		t.Fatal(rows)
	}
	rows[0].value = "多行\n带,逗号"
	var b bytes.Buffer
	if err := export(&b, rows); err != nil {
		t.Fatal(err)
	}
	data, err := csv.NewReader(&b).ReadAll()
	if err != nil || len(data) != 2 || data[1][3] != rows[0].value || data[1][9] != "是" {
		t.Fatal(err, data)
	}
}

func TestPaths(t *testing.T) {
	for path, want := range map[string]bool{"internal/a/a_test.go": false, "internal/a/a.go": true, "internal/web/ui/index.html": true, "internal/web/ui/styles/part.css": true, "internal/web/ui/js/sub.js": true, "internal/a/skip.js": false, "internal/machost/window.m": true, "internal/other/window.m": false, "cmd/minedeck/a.go": true} {
		if included(path) != want {
			t.Fatal(path)
		}
	}
	d := t.TempDir()
	root := filepath.Join(d, "repo")
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	if outside(root, filepath.Join(root, "out.csv")) == nil || outside(root, "") == nil {
		t.Fatal("缺少路径检查")
	}
	if err := outside(root, filepath.Join(d, "out.csv")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(root, filepath.Join(d, "link")); err == nil && outside(root, filepath.Join(d, "link", "out.csv")) == nil {
		t.Fatal("未识别仓库链接")
	}
}
