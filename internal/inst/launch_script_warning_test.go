package inst

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"minedeck/internal/launch"
)

func TestRunScriptWarningDoesNotSuggestEmptySave(t *testing.T) {
	msg := runBatNote(errors.New("locked"))
	if !strings.Contains(msg, launch.ScriptName(runtime.GOOS)) || !strings.Contains(msg, "MineDeck") || !strings.Contains(msg, "locked") || strings.Contains(msg, "保存一次") {
		t.Fatalf("应说明暂时通过 MineDeck 启动：%s", msg)
	}
}

func TestSettingsSavedWithScriptWarning(t *testing.T) {
	m, dir := tempInstance(t)
	script := launch.ScriptName(runtime.GOOS)
	if err := os.Mkdir(filepath.Join(dir, script), 0700); err != nil {
		t.Fatal(err)
	}
	args := []string{"-Ddemo=true"}
	res, err := m.UpdateSettingsWithResult("s", 2560, 1024, "utf-8", &args)
	if err != nil || res.XmxMB != 2560 || !strings.Contains(res.Note, script) || res.ScriptWarning != res.Note {
		t.Errorf("设置已保存时应只报告启动脚本警告：%+v %v", res, err)
	}
	var saved Settings
	if err := json.Unmarshal([]byte(mustRead(t, filepath.Join(dir, "instance.json"))), &saved); err != nil {
		t.Fatal(err)
	}
	if saved.XmxMB != 2560 || saved.ConsoleEncoding != "utf-8" || !slices.Contains(saved.ExtraJVM, args[0]) {
		t.Fatalf("设置未写入：%+v", saved.ExtraJVM)
	}
	if !consoleHas(m.insts["s"], script) {
		t.Error("控制台未记录脚本错误")
	}
	if err := os.Mkdir(filepath.Join(dir, "instance.json.tmp"), 0700); err != nil {
		t.Fatal(err)
	}
	if result, err := m.UpdateSettingsWithResult("s", 4096, 1024, "auto", nil); err == nil || result.Note != "" || result.ScriptWarning != "" || ScriptWarning(err) != "" {
		t.Errorf("设置写入失败不能作为脚本警告处理：%+v %v", result, err)
	}
	if got, _, _ := m.insts["s"].MemSnapshot(); got != 2560 {
		t.Errorf("保存失败后未回滚内存：%d", got)
	}
}

func TestSettingsSeparateScriptWarningFromArgsNote(t *testing.T) {
	m, dir := tempInstance(t)
	i := m.insts["s"]
	i.MC, i.Core, i.LaunchTarget = "1.16.5", "vanilla", "jar:server.jar"
	writeTree(t, dir, map[string]string{log4jXML: "<Configuration>custom</Configuration>"})
	script := launch.ScriptName(runtime.GOOS)
	if err := os.Mkdir(filepath.Join(dir, script), 0700); err != nil {
		t.Fatal(err)
	}
	args := []string{"-XX:+UseG1GC"}
	prev, err := m.PreviewSettings(i.Name, 4096, 0, "", &args)
	if err != nil || prev.Note == "" || prev.ScriptWarning != "" {
		t.Fatalf("预览时应只有参数说明：%+v %v", prev, err)
	}
	saved, err := m.UpdateSettingsWithResult(i.Name, 4096, 0, "", &args)
	if err != nil || !strings.Contains(saved.ScriptWarning, script) || saved.Note != prev.Note+"\n"+saved.ScriptWarning {
		t.Fatalf("应单列脚本警告并保留原说明：%+v %v", saved, err)
	}
}
