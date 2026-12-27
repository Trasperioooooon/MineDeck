// 离线统计本次方案的含汉字字面量。只读源码，不求值，不输出原文。
package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"
)

type bucket struct {
	files, values map[string]bool
	n, han        int
}

var totals = map[string]*bucket{}

func count(key, file, s string) {
	b := totals[key]
	if b == nil {
		b = &bucket{files: map[string]bool{}, values: map[string]bool{}}
		totals[key] = b
	}
	b.n++
	b.files[file] = true
	b.values[s] = true
	for _, r := range s {
		if unicode.Is(unicode.Han, r) {
			b.han++
		}
	}
}
func name(n ast.Expr) string {
	switch v := n.(type) {
	case *ast.Ident:
		return v.Name
	case *ast.SelectorExpr:
		return name(v.X) + "." + v.Sel.Name
	}
	return ""
}
func group(file string, path []ast.Node) string {
	if strings.HasPrefix(file, "internal/diag/") {
		return "diag"
	}
	if strings.HasPrefix(file, "internal/errhint/") {
		return "error"
	}
	for i := len(path) - 1; i >= 0; i-- {
		switch v := path[i].(type) {
		case *ast.CallExpr:
			f := name(v.Fun)
			switch f {
			case "fmt.Errorf", "errors.New", "ops.Errorf", "errhint.Wrap", "writeErr", "http.Error":
				return "error"
			case "t.Logf", "task.Logf", "t.appendLog", "task.appendLog":
				return "taskLog"
			case "ops.String", "ops.Integer", "ops.Number", "ops.Array", "ops.Boolean":
				return "toolParam"
			}
			if f == "logf" {
				return "logCallback"
			}
		case *ast.KeyValueExpr:
			if strings.HasPrefix(file, "internal/ops/catalog/") {
				switch name(v.Key) {
				case "Desc":
					return "toolDesc"
				case "Title":
					return "title"
				}
			}
		case *ast.FuncDecl:
			if v.Name.Name == "Error" || v.Name.Name == "Hint" {
				return "error"
			}
		}
	}
	if strings.HasPrefix(file, "internal/tasks/") {
		return "taskOther"
	}
	return "other"
}
func visit(file string, entry fs.DirEntry, err error) error {
	if err != nil {
		return err
	}
	if entry.IsDir() || !strings.HasSuffix(file, ".go") || strings.HasSuffix(file, "_test.go") {
		return nil
	}
	root, err := parser.ParseFile(token.NewFileSet(), file, nil, parser.SkipObjectResolution)
	if err != nil {
		return err
	}
	file = filepath.ToSlash(file)
	var path []ast.Node
	ast.Inspect(root, func(n ast.Node) bool {
		if n == nil {
			path = path[:len(path)-1]
			return false
		}
		if v, ok := n.(*ast.BasicLit); ok && v.Kind == token.STRING {
			s, err := strconv.Unquote(v.Value)
			if err != nil {
				panic(err)
			}
			if strings.ContainsFunc(s, func(r rune) bool { return unicode.Is(unicode.Han, r) }) {
				count("all", file, s)
				count(group(file, path), file, s)
			}
		}
		path = append(path, n)
		return true
	})
	return nil
}
func main() {
	for _, d := range []string{"cmd/minedeck", "internal"} {
		if err := filepath.WalkDir(d, visit); err != nil {
			panic(err)
		}
	}
	fmt.Println("group files literals unique han")
	for k, b := range totals {
		fmt.Println(k, len(b.files), b.n, len(b.values), b.han)
	}
}
