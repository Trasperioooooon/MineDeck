package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSilentProbeReport(t *testing.T) {
	r := report{Started: time.Now()}
	r.add("只录甲", false, metrics{"目标 dBFS": decibels(0)}, nil)
	r.finish(nil)
	dir := t.TempDir()
	if err := r.save(dir); err != nil {
		t.Fatal(err)
	}
	files, err := os.ReadDir(dir)
	if err != nil || len(files) != 2 {
		t.Fatalf("报告数量 %d，%v", len(files), err)
	}
	for _, file := range files {
		data, err := os.ReadFile(filepath.Join(dir, file.Name()))
		if err != nil || !strings.Contains(string(data), permissionHint) {
			t.Fatalf("静音报告缺少授权提示，%v", err)
		}
		switch filepath.Ext(file.Name()) {
		case ".json":
			var got report
			if err := json.Unmarshal(data, &got); err != nil || got.Passed || len(got.Checks) != 1 || got.Checks[0].Pass {
				t.Fatalf("报告判定错误，%v", err)
			}
		case ".txt":
			if !strings.Contains(string(data), "未通过") {
				t.Fatal("文本报告缺少逐项判定")
			}
		default:
			t.Fatal("验证只能写 JSON 和文本")
		}
	}
}
