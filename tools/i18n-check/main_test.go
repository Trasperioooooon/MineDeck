package main

import (
	"encoding/csv"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeTable(t *testing.T, name string, rows ...[]string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name+".csv")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	w := csv.NewWriter(f)
	if err := w.WriteAll(rows); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

func fixture(key string) []string {
	return []string{key, "端口 ${port} 由 ${name} 使用", "arg1={name}, port", "{port} {name}", "{name} {port}", "{name} {port}", "„{name}“ {port}", "« {name} » : {port}", "用途，第一行\n第二行", "", draftStatus}
}

func TestScope(t *testing.T) {
	src := writeTable(t, "src", []string{"语义键"}, []string{"a.first"}, []string{"b.second"})
	a := writeTable(t, "a", header, fixture("a.first"))
	b := writeTable(t, "b", header, fixture("b.second"))
	c := writeTable(t, "c", header, fixture("c.unknown"))
	d := writeTable(t, "d", header, fixture("unknown"))
	for _, tc := range []struct {
		prefix string
		files  []string
		want   string
	}{
		{"", []string{a, b}, ""},
		{"a", []string{a}, ""},
		{"b,a", []string{b, a}, ""},
		{"a", []string{b, a}, "不在本次清单内"},
		{"no", []string{a}, "没有前缀"},
		{"", []string{a}, "缺少 1 个键 b.second"},
		{"", []string{a, b, c}, ""},
		{"a", []string{a, c}, "c.unknown 不在本次清单内"},
		{"", []string{a, b, d}, "unknown 语义键格式无效"},
		{"", []string{a, b, a}, "重复"},
		{"", nil, "没有找到文案"},
	} {
		_, _, issues := check(src, tc.prefix, tc.files)
		if (len(issues) == 0) != (tc.want == "") || !strings.Contains(strings.Join(issues, "\n"), tc.want) {
			t.Errorf("范围 %q 和文件 %v，期望 %q，得到 %v", tc.prefix, tc.files, tc.want, issues)
		}
	}
}

// 仓库里的译文表随时应当完整有效：改了表、漏跑检查时由 CI 发现。
func TestRepositoryTables(t *testing.T) {
	root := filepath.Join("..", "..")
	files, err := filepath.Glob(filepath.Join(root, tableDir, "*.csv"))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, issues := check(filepath.Join(root, inventoryPath), "", files); len(issues) > 0 {
		t.Fatal(strings.Join(issues, "\n"))
	}
}

func TestExtraKeys(t *testing.T) {
	src := writeTable(t, "src", []string{"语义键"}, []string{"a.first"})
	table := writeTable(t, "table", header, fixture("a.first"), fixture("a.added"))
	if count, extra, issues := check(src, "", []string{table}); count != 1 || extra != 1 || len(issues) > 0 {
		t.Fatalf("清单内 %d 条，新增 %d 条，问题 %v", count, extra, issues)
	}
}

func TestInvalidTable(t *testing.T) {
	src := writeTable(t, "src", []string{"语义键"}, []string{"a"})
	for _, bad := range []string{"", "key\n", strings.Join(header, ",") + "\nwrong,columns\n", string([]byte{255})} {
		p := filepath.Join(t.TempDir(), "bad.csv")
		if err := os.WriteFile(p, []byte(bad), 0600); err != nil {
			t.Fatal(err)
		}
		if _, _, issues := check(src, "", []string{p}); len(issues) == 0 {
			t.Fatalf("无效 CSV 未检出：%q", bad)
		}
	}
}

func TestPlaceholdersAndTypography(t *testing.T) {
	for _, tc := range []struct {
		col     int
		replace string
	}{
		{colSource, " "},
		{2, "arg1"}, {2, "arg1={name}, arg1={port}"}, {2, "name,name"}, {2, "无"},
		{3, "{name}"}, {3, "{name} {port} {extra}"}, {3, "{name}} {port}"}, {3, "${name} {port}"}, {3, ""}, {3, "{name} {port} 服"},
		{4, "{name} {port} 设置"}, {5, "{name} {port} 門"},
		{6, "“{name}” {port}"}, {6, "„{name} {port}"}, {6, "{name} {port} 服"},
		{7, "«{name}» {port}"}, {7, "{name} {port} 服"}, {7, "{name} : {port}"}, {7, "{name} {port}!"}, {7, "{name} {port}。"}, {7, "\"{name}\" {port}"},
		{8, " "}, {10, "已审核"},
	} {
		row := fixture("a.port")
		row[tc.col] = tc.replace
		if got := checkRow(row); len(got) == 0 {
			t.Errorf("漏检第 %d 列 %q", tc.col, tc.replace)
		}
	}
	for _, lang := range []string{"de", "fr"} {
		if err := checkLanguage("", lang, "{host}:{port} 09:00 https://example.invalid/"); err != nil {
			t.Error(err)
		}
	}
	if err := checkLanguage("", "fr", "« {name} » : {port} ; 1 ? 2 !"); err != nil {
		t.Error(err)
	}
	if err := checkLanguage("", "ja", "国体当時入力設定書込"); err != nil {
		t.Error(err)
	}
}

func TestPluralForms(t *testing.T) {
	const oneOther = `{"one":"{n}","other":"{n}"}`
	const fr = `{"one":"{n}","many":"{n}","other":"{n}"}`
	const other = `{"other":"{n}"}`
	row := []string{"progress.log.omitted", "……省略 ${n} 行……", "n", oneOther, other, other, oneOther, fr, "日志省略行", "", draftStatus}
	if got := checkRow(row); len(got) > 0 {
		t.Fatal(got)
	}
	for _, tc := range []struct {
		col     int
		replace string
	}{
		{3, other}, {3, `{"one":"{n}","one":"{n}","other":"{n}"}`}, {3, `{"one":"{n}","other":"{m}"}`},
		{3, oneOther + " {}"}, {3, `{"one":1,"other":"{n}"}`}, {4, oneOther}, {5, "{n}"}, {6, other}, {7, oneOther},
		{7, `{"one":"{n}","other":"{n}","many":"{n}!"}`},
	} {
		broken := append([]string(nil), row...)
		broken[tc.col] = tc.replace
		if got := checkRow(broken); len(got) == 0 {
			t.Errorf("漏检第 %d 列 %q", tc.col, tc.replace)
		}
	}
	for i := range languages {
		row[colLangs+i] = "{n}"
	}
	if len(checkRow(row)) == 0 {
		t.Fatal("五列同时缺少复数也应失败")
	}
}

func TestFilenameCharacters(t *testing.T) {
	for _, lang := range []string{"de", "fr"} {
		if err := checkLanguage("create.path.forbidden", lang, forbiddenChars); err != nil {
			t.Fatal(err)
		}
		for _, invalid := range []string{strings.ReplaceAll(forbiddenChars, "?", ""), forbiddenChars + " \""} {
			if err := checkLanguage("create.path.forbidden", lang, invalid); err == nil {
				t.Fatalf("漏检字符或引号 %q", invalid)
			}
		}
		if err := checkLanguage("other", lang, forbiddenChars); err == nil {
			t.Fatal("只有文件名禁用字符的提示可以使用完整列表")
		}
	}
}

func TestJVMOptionPunctuation(t *testing.T) {
	const key = "diagnostic.memory.removeLimit"
	const option = "-XX:MaxMetaspaceSize"
	for _, lang := range []string{"en", "ja", "ko", "de", "fr"} {
		if err := checkLanguage(key, lang, option); err != nil {
			t.Errorf("%s 的原始 JVM 参数被拒绝：%v", lang, err)
		}
		for _, invalid := range []string{"", option + " " + option, option + "Extra", "-" + option, "-XX :MaxMetaspaceSize", "-XX:MetaspaceSize"} {
			if err := checkLanguage(key, lang, invalid); err == nil {
				t.Errorf("%s 未检出缺失、重复或误改的 JVM 参数 %q", lang, invalid)
			}
		}
	}
	if err := checkLanguage(key, "fr", "« "+option+" » : {name}"); err != nil {
		t.Fatal(err)
	}
	for _, invalid := range []string{option + ": {name}", "{name}: " + option, option + "!", "«" + option + "»"} {
		if err := checkLanguage(key, "fr", invalid); err == nil {
			t.Errorf("未检查参数前后的法文标点 %q", invalid)
		}
	}
}
