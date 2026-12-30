package main

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestJSAndPacks(t *testing.T) {
	report, issues := checkJS(filepath.Join("..", ".."))
	t.Log(strings.Join(report, "\n"))
	if len(issues) > 0 {
		t.Fatal(strings.Join(issues, "\n"))
	}
}

func TestLiteralCalls(t *testing.T) {
	rows := map[string][]string{"a.b": {"a.b", "值 {n}", "n"}}
	for _, src := range []string{`"a.b", "值 {n}", { n: Math.max(0, count) })`, `'a.b', '值 {n}', { n })`} {
		if _, err := checkCall(src, rows); err != nil {
			t.Fatal(err)
		}
	}
	for _, src := range []string{`"missing", "值 {n}", { n })`, `"a.b", "值 {n}", { k })`, `"a.b", "别的 {n}", { n })`,
		`"a.b", "值 {n}")`, `"a.b", "值 {n}" + x, { n })`, `"a." + k, "值 {n}", { n })`, "'a.b', `值 {n}`, { n })"} {
		if _, err := checkCall(src, rows); err == nil {
			t.Fatalf("漏报 %s", src)
		}
	}
	for src, hidden := range map[string]bool{
		`import { tr as t } from "./dom.js"`: true, `tr?.("a.b", "值")`: true, `trNodes.call(null, "a.b")`: true, `msgText as m`: true,
		`const tr = h("tr")`: false, `tr.append(cell)`: false, `tr("a.b", "值")`: false, `str?.(x)`: false,
	} {
		if hiddenCall.MatchString(src) != hidden {
			t.Errorf("%s 应为 %v", src, hidden)
		}
	}
	if normalized("`第 ${i + 1} 步`") != normalized("第 {step} 步") {
		t.Fatal("参数位置未归一")
	}
}
