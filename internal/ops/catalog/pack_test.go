package catalog

import (
	"strings"
	"testing"

	"minedeck/internal/ops"
)

func TestDiagnosticPackRead(t *testing.T) {
	reg, mgr, dir := newModCatalog(t)
	i, err := mgr.Get("整合包")
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{
		"上次启动的旧日志", "[MineDeck] 启动: " + dir,
		"[09:30:03] [main/ERROR] [ne.ne.fm.lo.ModSorter/LOADING]: Missing or unsupported mandatory dependencies:",
		"\tMod ID: 'geckolib', Requested by: 'create', Expected range: '[4.4,)', Actual version: '[MISSING]'",
		"[MineDeck] 服务器进程已退出（exit status 1）",
	} {
		i.Console.Append(line)
	}
	for _, caller := range []ops.Caller{bot, {Source: ops.SrcMCP, Local: true}} {
		out, err := reg.Do(t.Context(), caller, "instance.diag.pack", ops.Args(`{"inst":"整合包"}`))
		if err != nil {
			t.Fatal(err)
		}
		text := out.(string)
		for _, want := range []string{"neoforge", "Java：17", "端口：25570", "规则编号：missing-deps", "严重程度：error",
			"修复建议：", "证据：", "geckolib", "create 6.0.4", "控制台", "<程序目录>"} {
			if !strings.Contains(text, want) {
				t.Errorf("%s 收集的资料中缺少 %s", caller.Source, want)
			}
		}
		if strings.Contains(text, dir) || strings.Contains(text, "上次启动的旧日志") || strings.Contains(text, "修复建议：未提供") {
			t.Fatal("操作返回前就应脱敏、提取本次启动信息和实际建议")
		}
	}
}
