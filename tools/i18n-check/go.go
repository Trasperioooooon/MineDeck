package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// 只解析导入 msg 的产品代码。按调用点检查，包括当前平台不编译的文件。
func checkGo(root string, files []string) []string {
	table := map[string][]string{}
	for _, file := range files {
		if err := readCSV(file, func(row []string, line int) error {
			if line > 1 {
				table[row[colKey]] = row
			}
			return nil
		}); err != nil {
			return []string{err.Error()}
		}
	}
	var problems []string
	used := map[string]bool{}
	fset := token.NewFileSet()
	err := filepath.WalkDir(filepath.Join(root, "internal"), func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		f, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		for _, imp := range f.Imports {
			if imp.Path.Value != `"minedeck/internal/msg"` {
				continue
			}
			name := "msg"
			if imp.Name != nil {
				name = imp.Name.Name
			}
			file, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
			if err != nil {
				return err
			}
			ast.Inspect(file, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				sel, ok := call.Fun.(*ast.SelectorExpr)
				if !ok || !identIs(sel.X, name) {
					return true
				}
				switch sel.Sel.Name {
				case "With", "Errorf", "New", "Sprintf":
					key, problem := goCall(sel.Sel.Name, call.Args, table)
					used[key] = true
					if problem != "" {
						problems = append(problems, fmt.Sprintf("%s %s %s", fset.Position(call.Pos()), key, problem))
					}
				}
				return true
			})
		}
		return nil
	})
	if err != nil {
		problems = append(problems, err.Error())
	}
	if os.Getenv("MINEDECK_I18N_REPORT") == "1" {
		pending := 0
		err := readCSV(filepath.Join(root, inventoryPath), func(row []string, line int) error {
			if len(row) > 3 && strings.HasSuffix(row[3], ".go") {
				key := row[0]
				if !used[key] {
					pending++
				}
				if current := table[key]; current != nil && current[colSource] != row[1] {
					fmt.Printf("%s 原文变化 %q → %q\n", key, row[1], current[colSource])
				}
			}
			return nil
		})
		if err != nil {
			problems = append(problems, err.Error())
		}
		fmt.Printf("Go 已使用 %d 个键，首期清单中未直接调用 %d 个键\n", len(used), pending)
	}
	return problems
}

func identIs(e ast.Expr, name string) bool {
	id, ok := e.(*ast.Ident)
	return ok && id.Name == name
}

func goLiteral(e ast.Expr) string {
	if lit, ok := e.(*ast.BasicLit); ok && lit.Kind == token.STRING {
		s, _ := strconv.Unquote(lit.Value)
		return s
	}
	return ""
}

func goCall(fn string, a []ast.Expr, table map[string][]string) (string, string) {
	if fn == "With" {
		a = a[1:]
	}
	if len(a) < 2 {
		return "", "缺少编号或参数"
	}
	key := goLiteral(a[0])
	row := table[key]
	if key == "" || row == nil {
		return key, "缺少字面量编号或未收录"
	}
	if fn != "With" && (len(a) < 3 || goLiteral(a[2]) != row[colSource]) {
		return key, "中文原文与表中不一致或不是字面量"
	}
	got := map[string]bool{}
	if !identIs(a[1], "nil") {
		args, ok := a[1].(*ast.CompositeLit)
		if !ok {
			return key, "请在调用处写明参数名"
		}
		for _, e := range args.Elts {
			kv, ok := e.(*ast.KeyValueExpr)
			if !ok || goLiteral(kv.Key) == "" {
				return key, "参数名须用字符串字面量"
			}
			got[goLiteral(kv.Key)] = true
		}
	}
	want, err := parameters(row[colParams])
	names := slices.Sorted(maps.Keys(got))
	if err != nil || !slices.Equal(want, names) {
		return key, fmt.Sprintf("参数为 %v，应为 %v", names, want)
	}
	return key, ""
}
