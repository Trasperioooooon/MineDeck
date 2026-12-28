package hintcheck

import (
	"strings"
	"testing"
)

func TestSafeSummary(t *testing.T) {
	for _, s := range []string{
		"  服务器正在运行  ", "找不到 Java", "解压失败（a.zip）：文件被占用", "读取 forbidden.jar 失败",
		"命令中不能有“\\”", "缺少模组或插件", strings.Repeat("字", 59) + "🎮",
	} {
		if !SafeSummary(s) {
			t.Errorf("应当允许摘要：%q", s)
		}
	}
	for _, s := range []string{
		"", "未知错误", "导入失败", "上传失败", "添加失败", " 登录失败 ", "error", "错误\n详情", strings.Repeat("字", 61),
		"无法启动：fork/exec java", "读取出错：/存档/文件", "写入失败：logs/debug.log", "出错：a\\b",
		"服务不可用：HTTP 500", "失败：0x8000", "保存: 文件被占用", "读取失败：EOF", "失败：FORBIDDEN",
		"失败：Bad Gateway", "失败：bad response", "错误：exit status 1", "故障：i/o", "出错：https://example.invalid",
	} {
		if SafeSummary(s) {
			t.Errorf("不应进入摘要：%q", s)
		}
	}
	if CheckUIHint("缺少 server.jar") == nil {
		t.Fatal("显式修复提示仍应遵守更严格的文案检查")
	}
}
