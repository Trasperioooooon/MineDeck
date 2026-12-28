package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"regexp"
	"strconv"
	"strings"
)

var format = regexp.MustCompile(`%%|%[-+# 0]*(?:\[\d+\])?(?:\*|\d+)?(?:\.(?:\[\d+\])?(?:\*|\d+)?)?(?:\[\d+\])?[vTtbcdoOxXUeEfFgGspqw@]`)

func parameters(s string) string {
	var a []string
	for _, p := range format.FindAllString(s, -1) {
		if p != "%%" {
			a = append(a, p)
		}
	}
	return strings.Join(a, ", ")
}

func scanGo(path string, src []byte) ([]literal, error) {
	set := token.NewFileSet()
	tree, err := parser.ParseFile(set, path, src, parser.SkipObjectResolution)
	if err != nil {
		return nil, err
	}
	var out []literal
	var stack []ast.Node
	ast.Inspect(tree, func(n ast.Node) bool {
		if n == nil {
			stack = stack[:len(stack)-1]
			return true
		}
		if b, ok := n.(*ast.BasicLit); ok && (b.Kind == token.STRING || b.Kind == token.CHAR) {
			s, err := strconv.Unquote(b.Value)
			if err == nil && hasHan(s) {
				pos := set.PositionFor(n.Pos(), false)
				l := literal{path: path, line: pos.Line, offset: pos.Offset, kind: "Go", value: s, params: parameters(s)}
				if b.Kind == token.CHAR {
					l.kind = "Go rune"
				}
				contextGo(&l, n, stack)
				if len(l.calls) > 0 && one(l.calls[0], "regexp.Compile", "regexp.MustCompile", "regexp.MatchString") {
					l.kind = "Go regexp"
					l.params = ""
				}
				out = append(out, l)
			}
		}
		stack = append(stack, n)
		return true
	})
	return out, nil
}

func ident(x ast.Expr) string {
	switch v := x.(type) {
	case *ast.Ident:
		return v.Name
	case *ast.SelectorExpr:
		return ident(v.X) + "." + v.Sel.Name
	case *ast.CallExpr:
		return ident(v.Fun) + "()"
	case *ast.ArrayType:
		return "[]" + ident(v.Elt)
	}
	return ""
}

func contextGo(l *literal, child ast.Node, parents []ast.Node) {
	// 不把闭包中的报错归入外层注册调用，也不把比较结果周围的消息当作条件。
	direct := true
	for i := len(parents) - 1; i >= 0; i-- {
		n := parents[i]
		switch x := n.(type) {
		case *ast.FuncDecl:
			l.function = x.Name.Name
		case *ast.FuncLit:
			for _, a := range parents[:i] {
				if f, ok := a.(*ast.FuncDecl); ok {
					l.function = f.Name.Name
				}
			}
			return
		case *ast.KeyValueExpr:
			if x.Key == child {
				l.field = "map key"
			} else if l.field == "" {
				l.field = ident(x.Key)
			}
		case *ast.CompositeLit:
			if l.element == 0 && direct {
				for j, el := range x.Elts {
					if el == child {
						l.element = j + 1
						break
					}
				}
			}
			if l.enclosing == "" {
				l.enclosing = ident(x.Type)
			}
		case *ast.ValueSpec:
			if len(x.Names) > 0 {
				l.variable = x.Names[0].Name
			}
		case *ast.AssignStmt:
			if len(x.Lhs) > 0 {
				l.variable = ident(x.Lhs[0])
			}
		case *ast.BinaryExpr:
			if direct && one(x.Op.String(), "==", "!=", "<", ">", "<=", ">=") {
				l.compare = x.Op.String()
			}
			if x.Op == token.ADD {
				child = n
				continue
			}
		case *ast.CaseClause:
			if direct {
				for _, a := range x.List {
					if a == child {
						l.compare = "case"
					}
				}
			}
		case *ast.IndexExpr:
			if direct && x.Index == child {
				l.compare = "索引 " + ident(x.X)
			}
		case *ast.ParenExpr:
			child = n
			continue
		case *ast.CallExpr:
			name := ident(x.Fun)
			l.calls = append(l.calls, name)
			if name == "[]byte" || name == "[]rune" || name == "string" {
				child = n
				continue
			}
			if direct && len(x.Args) > 1 && x.Args[1] == child && strings.HasPrefix(name, "strings.") {
				l.before = "第二参数"
			}
		}
		child = n
		direct = false
	}
}
