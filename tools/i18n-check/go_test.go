package main

import (
	"go/ast"
	"go/parser"
	"testing"
)

func TestGoLiteralMessages(t *testing.T) {
	table := map[string][]string{"a.key": {"a.key", "端口 %d", "port"}}
	for _, tc := range []struct {
		expr  string
		valid bool
	}{
		{`msg.Errorf("a.key",msg.Args{"port":msg.ID(n)},"端口 %d",n)`, true},
		{`msg.With(err,"a.key",msg.Args{"port":s})`, true},
		{`msg.New("missing",nil,"未知")`, false},
		{`msg.New("a.key",nil,"端口 %d")`, false},
		{`msg.New("a.key",msg.Args{"port":n},"端口")`, false},
		{`msg.New(key,msg.Args{"port":n},"端口 %d")`, false},
	} {
		expr, err := parser.ParseExpr(tc.expr)
		if err != nil {
			t.Fatal(err)
		}
		call := expr.(*ast.CallExpr)
		_, problem := goCall(call.Fun.(*ast.SelectorExpr).Sel.Name, call.Args, table)
		if (problem == "") != tc.valid {
			t.Fatal(tc.expr, problem)
		}
	}
}

func TestNormalizeGoSource(t *testing.T) {
	if normalizeGo("端口 %d：%w，%.2f") != normalizeGo("端口 {port}：{error}，{size}") || normalizeGo("端口 %d") == normalizeGo("端口%d") {
		t.Fatal("只归一化参数位置，空格也要比较")
	}
}
