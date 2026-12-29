// i18n-check 对照首期清单检查五语文案。按批验收时显式指定范围，默认要求全量。
package main

import (
	"bytes"
	"encoding/csv"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"
)

const (
	inventoryPath = "docs/多语言/首期清单.csv"
	tableDir      = "i18n"
	draftStatus   = "初稿，待母语审校"
)

var header = []string{"语义键", "原文", "参数", "en", "ja", "ko", "de", "fr", "用途", "疑问", "状态"}

// 各列在 header 里的位置。语言列连续排列。
const (
	colKey = iota
	colSource
	colParams
	colLangs
	colUsage  = colLangs + 5
	colStatus = colUsage + 2
)

var languages = header[colLangs:colUsage]

func main() {
	inventory := flag.String("inventory", inventoryPath, "首期清单 CSV")
	prefix := flag.String("prefix", "", "只检查指定的一级键前缀，以英文逗号分隔")
	flag.Parse()
	files := flag.Args()
	if len(files) == 0 {
		files, _ = filepath.Glob(filepath.Join(tableDir, "*.csv"))
	}
	count, extra, problems := check(*inventory, *prefix, files)
	if *inventory == inventoryPath && *prefix == "" && len(flag.Args()) == 0 && len(problems) == 0 {
		report, issues := checkJS(".")
		for _, line := range report {
			fmt.Println(line)
		}
		problems = append(problems, issues...)
	}
	for _, p := range problems {
		fmt.Fprintln(os.Stderr, p)
	}
	if len(problems) > 0 {
		fmt.Fprintf(os.Stderr, "共 %d 个问题，检查范围 %d 条\n", len(problems), count)
		os.Exit(1)
	}
	fmt.Printf("通过，%d 个文件，%d 条文案，%d 种语言", len(files), count, len(languages))
	if extra > 0 {
		fmt.Printf("，另有清单以外新增的 %d 条", extra)
	}
	fmt.Println()
}

// 交给 CSV 解析器处理引号和跨行单元格，报错用记录起始行。
func readCSV(path string, visit func(row []string, line int) error) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if !utf8.Valid(data) {
		return fmt.Errorf("%s 不是有效的 UTF-8", path)
	}
	r := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(data, []byte("\uFEFF"))))
	for {
		row, err := r.Read()
		if err == io.EOF {
			if r.FieldsPerRecord == 0 {
				return fmt.Errorf("%s 缺少表头", path)
			}
			return nil
		}
		if err != nil {
			return fmt.Errorf("%s %w", path, err)
		}
		line, _ := r.FieldPos(0)
		if err := visit(row, line); err != nil {
			return fmt.Errorf("%s:%d %w", path, line, err)
		}
	}
}

func inventoryKeys(path, prefix string) (map[string]bool, error) {
	selected := map[string]bool{}
	if prefix != "" {
		for _, part := range strings.Split(prefix, ",") {
			selected[strings.TrimSpace(part)] = false
		}
	}
	keys := map[string]bool{}
	first := true
	err := readCSV(path, func(row []string, line int) error {
		if first {
			first = false
			if row[0] != "语义键" {
				return fmt.Errorf("清单第一列应为语义键")
			}
			return nil
		}
		key := row[0]
		if key == "" || strings.TrimSpace(key) != key {
			return fmt.Errorf("语义键为空或带首尾空格")
		}
		if len(selected) > 0 {
			part, _, _ := strings.Cut(key, ".")
			if _, ok := selected[part]; !ok {
				return nil
			}
			selected[part] = true
		}
		if keys[key] {
			return fmt.Errorf("清单重复键 %s", key)
		}
		keys[key] = true
		return nil
	})
	if err != nil {
		return nil, err
	}
	for part, seen := range selected {
		if !seen {
			return nil, fmt.Errorf("清单中没有前缀 %q", part)
		}
	}
	if len(keys) == 0 {
		return nil, fmt.Errorf("清单没有待检查的键")
	}
	return keys, nil
}

// check 返回清单内的条数和清单以外新增的条数。清单只记录首期开工时的文字，接入中会增加新键。
// 键名写错时，原来的键会报缺少，因此全量检查允许清单以外的键。指定前缀时范围以外的键仍算错。
func check(inventory, prefix string, files []string) (count, extra int, problems []string) {
	keys, err := inventoryKeys(inventory, prefix)
	if err != nil {
		return 0, 0, []string{err.Error()}
	}
	if len(files) == 0 {
		return len(keys), 0, []string{"没有找到文案 CSV"}
	}
	seen := map[string]string{}
	for _, path := range files {
		first := true
		err := readCSV(path, func(row []string, line int) error {
			if first {
				first = false
				if !slices.Equal(header, row) {
					return fmt.Errorf("文案表头应为 %s", strings.Join(header, ","))
				}
				return nil
			}
			key := row[colKey]
			at := fmt.Sprintf("%s:%d %s", path, line, key)
			if !keys[key] {
				if prefix != "" {
					problems = append(problems, at+" 不在本次清单内")
				} else if !paramName.MatchString(key) || !strings.Contains(key, ".") {
					problems = append(problems, at+" 语义键格式无效")
				} else {
					extra++
				}
			}
			if prev, ok := seen[key]; ok {
				problems = append(problems, at+" 重复，首次出现于 "+prev)
			} else {
				seen[key] = at
			}
			for _, problem := range checkRow(row) {
				problems = append(problems, at+" "+problem)
			}
			return nil
		})
		if err != nil {
			problems = append(problems, err.Error())
		}
	}
	var missing []string
	for key := range keys {
		if _, ok := seen[key]; !ok {
			missing = append(missing, key)
		}
	}
	slices.Sort(missing)
	if len(missing) > 0 {
		problems = append(problems, fmt.Sprintf("缺少 %d 个键 %s", len(missing), strings.Join(missing, "、")))
	}
	if len(problems) == 0 && prefix == "" && strings.HasSuffix(filepath.ToSlash(inventory), inventoryPath) {
		root := filepath.Dir(filepath.Dir(filepath.Dir(inventory)))
		problems = append(problems, checkGo(root, files)...)
	}
	return len(keys), extra, problems
}
