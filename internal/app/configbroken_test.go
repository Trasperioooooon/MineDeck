package app

import (
	"bytes"
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// pinBrokenConfigTime 另存的文件名里的时间钉在 2026-12-05 15:30:12，日志收进 buf。都在测试结束时还原。
func pinBrokenConfigTime(t *testing.T) *bytes.Buffer {
	t.Helper()
	oldNow, oldOut := brokenConfigNow, log.Writer()
	brokenConfigNow = func() time.Time { return time.Date(2026, 12, 5, 15, 30, 12, 0, time.Local) }
	var buf bytes.Buffer
	log.SetOutput(&buf)
	t.Cleanup(func() { brokenConfigNow = oldNow; log.SetOutput(oldOut) })
	return &buf
}

// brokenCopies 程序目录里 config.json.broken-… 的文件名 → 内容。
func brokenCopies(t *testing.T) map[string]string {
	t.Helper()
	ents, err := os.ReadDir(Base)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, e := range ents {
		if strings.HasPrefix(e.Name(), "config.json.broken-") {
			b, err := os.ReadFile(filepath.Join(Base, e.Name()))
			if err != nil {
				t.Fatal(err)
			}
			out[e.Name()] = string(b)
		}
	}
	return out
}

func writeConfigFile(t *testing.T, b []byte) {
	t.Helper()
	if err := os.WriteFile(ConfigFile(), b, 0o644); err != nil {
		t.Fatal(err)
	}
}

// 有内容的一份设置：另存的放在 D\MC、备份留 30 份、走镜像。
func sampleConfig(t *testing.T) []byte {
	t.Helper()
	b, err := json.MarshalIndent(map[string]any{"source": "mirror", "serversDir": filepath.Join(Base, "D", "MC"), "backupKeep": 30}, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// config.json 读不出来（待修清单 A114）：照默认设置跑，但先把原文件原样另存一份、日志里说一句；
// 之后保存设置整份重写 config.json 时，另存的那份不动。
func TestBrokenConfigKeptBeforeOverwrite(t *testing.T) {
	cases := []struct {
		name string
		body func(good []byte) []byte
	}{
		// 手改多了个逗号
		{"JSON 写坏了", func(good []byte) []byte { return append(bytes.TrimSuffix(good, []byte("\n}")), []byte(",\n}")...) }},
		// 能解析，但不像 MineDeck 的设置（以前也是整份不认）
		{"没有 source 这一项", func([]byte) []byte { return []byte(`{"serversDir": "D:\\MC", "backupKeep": 30}`) }},
		{"整个是 null", func([]byte) []byte { return []byte("null") }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			tempBase(t)
			logs := pinBrokenConfigTime(t)
			broken := c.body(sampleConfig(t))
			writeConfigFile(t, broken)
			restart()

			if got := GetConfig(); got.Source != "auto" || got.ServersDir != "" || got.BackupKeep != 0 {
				t.Fatalf("读不出来时应照默认设置跑：%+v", got)
			}
			const name = "config.json.broken-20261205-153012"
			if got := brokenCopies(t); len(got) != 1 || got[name] != string(broken) {
				t.Fatalf("应原样另存为 %s，实际 %q", name, got)
			}
			if !strings.Contains(logs.String(), name) {
				t.Errorf("日志里应说另存到了哪：%q", logs.String())
			}

			// 保存一次设置：config.json 按默认设置重写，另存的那份不动
			if _, err := UpdateConfig(func(c *Config) error { c.TrayHinted = true; return nil }); err != nil {
				t.Fatal(err)
			}
			if b, _ := os.ReadFile(ConfigFile()); bytes.Equal(b, broken) {
				t.Fatal("保存设置以后 config.json 应已重写")
			}
			if got := brokenCopies(t); len(got) != 1 || got[name] != string(broken) {
				t.Fatalf("保存设置以后另存的那份应原样留着：%q", got)
			}
		})
	}
}

// 没保存过设置就关掉、下次启动 config.json 还是坏的：内容一样的不再另存一份；内容变了（又手改了一次）另存新的，
// 同一秒里名字加 -2，不盖掉前一份。
func TestBrokenConfigCopiesNotPiledUp(t *testing.T) {
	tempBase(t)
	pinBrokenConfigTime(t)
	first := []byte(`{"source": "auto",}`)
	writeConfigFile(t, first)
	restart()
	restart()
	if got := brokenCopies(t); len(got) != 1 {
		t.Fatalf("内容一样的只应另存一份：%q", got)
	}
	second := []byte(`{"source": "auto", "serversDir": }`)
	writeConfigFile(t, second)
	restart()
	got := brokenCopies(t)
	if len(got) != 2 || got["config.json.broken-20261205-153012"] != string(first) || got["config.json.broken-20261205-153012-2"] != string(second) {
		t.Fatalf("内容变了应另存新的一份、不盖掉前一份：%q", got)
	}
}

// 记事本另存的 config.json 可能带 BOM：照常读出来，不算读不出来，也不另存。
func TestConfigWithBOMLoads(t *testing.T) {
	tempBase(t)
	logs := pinBrokenConfigTime(t)
	good := sampleConfig(t)
	writeConfigFile(t, append(append([]byte{}, utf8BOM...), good...))
	restart()
	if got := GetConfig(); got.Source != "mirror" || got.ServersDir != filepath.Join(Base, "D", "MC") || got.BackupKeep != 30 {
		t.Fatalf("带 BOM 的 config.json 应照常读出来：%+v", got)
	}
	if got := brokenCopies(t); len(got) != 0 {
		t.Errorf("读得出来就不该另存：%q", got)
	}
	if logs.Len() != 0 {
		t.Errorf("读得出来就不该记日志：%q", logs.String())
	}
}

// config.json 只有空白（保存到一半断了电之类）：里面没有能丢的设置，照默认设置跑，不另存一份空文件，日志里说一句。
func TestBlankConfigNotKept(t *testing.T) {
	for _, body := range []string{"", " \r\n\t", "\xef\xbb\xbf\n"} {
		tempBase(t)
		logs := pinBrokenConfigTime(t)
		writeConfigFile(t, []byte(body))
		restart()
		if got := GetConfig(); got.Source != "auto" {
			t.Fatalf("%q：应照默认设置跑：%+v", body, got)
		}
		if got := brokenCopies(t); len(got) != 0 {
			t.Errorf("%q：空的不该另存：%q", body, got)
		}
		if !strings.Contains(logs.String(), "config.json 是空的") {
			t.Errorf("%q：日志里应说一句：%q", body, logs.String())
		}
	}
}

// 新装（没有 config.json）：照默认设置跑，不另存、不记日志。
func TestNoConfigFileIsQuiet(t *testing.T) {
	tempBase(t)
	logs := pinBrokenConfigTime(t)
	restart()
	if got := GetConfig(); got.Source != "auto" {
		t.Fatalf("没有 config.json 时应照默认设置跑：%+v", got)
	}
	if got := brokenCopies(t); len(got) != 0 || logs.Len() != 0 {
		t.Errorf("没有 config.json 时不该另存、不该记日志：%q %q", got, logs.String())
	}
}
