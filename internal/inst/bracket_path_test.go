package inst

import (
	"context"
	"path/filepath"
	"testing"

	"minedeck/internal/mcsrc"
)

// 服务器文件夹的名字带英文方括号（复核 R3b-1）：整合包服务端常叫「[1.20.1]机械动力」。以前按通配符找文件时整条路径都进了模式，
// 文件夹名里成对的方括号被当成字符集（匹配不上），不成对的是坏模式（报错又被丢掉），里面明明有的文件一个也找不到。
// 模式只用在服务器文件夹里面那一段，两种名字都要找得到。
var bracketDirs = []string{"[1.20.1]机械动力", "[Modpack"}

// 接管扫描认 1.17 起的 Forge / NeoForge 参数文件。
func TestScanArgsTargetsBracketDir(t *testing.T) {
	for _, name := range bracketDirs {
		dir := filepath.Join(t.TempDir(), name)
		writeTree(t, dir, map[string]string{
			"libraries/net/minecraftforge/forge/1.20.1-47.3.0/win_args.txt": "--fml.mcVersion 1.20.1 --fml.forgeVersion 47.3.0\n",
			"libraries/net/neoforged/neoforge/21.1.77/win_args.txt":         "--fml.mcVersion 1.21.1 --fml.neoForgeVersion 21.1.77\n",
		})
		got := map[string]adoptCand{}
		for _, c := range scanArgsTargets(dir) {
			got[c.Core] = c
		}
		if c := got[string(mcsrc.CoreForge)]; c.Target != "args:libraries/net/minecraftforge/forge/1.20.1-47.3.0/win_args.txt" || c.MC != "1.20.1" || c.Build != "47.3.0" {
			t.Errorf("%s：Forge 的参数文件没认出来：%+v", name, c)
		}
		if c := got[string(mcsrc.CoreNeoForge)]; c.Target != "args:libraries/net/neoforged/neoforge/21.1.77/win_args.txt" || c.MC != "1.21.1" || c.Build != "21.1.77" {
			t.Errorf("%s：NeoForge 的参数文件没认出来：%+v", name, c)
		}
	}
}

// 安装器装好以后定位启动方式（新建、换构建、重新安装核心都走这里）：参数文件和老 Forge 根目录的 forge-*.jar。
func TestLocateLaunchTargetBracketDir(t *testing.T) {
	for _, name := range bracketDirs {
		modern := filepath.Join(t.TempDir(), name)
		writeTree(t, modern, map[string]string{"libraries/net/neoforged/neoforge/21.1.77/win_args.txt": "-p x.jar\n"})
		if got, err := locateLaunchTarget(modern, mcsrc.CoreNeoForge, context.Background(), "1.21.1", "21.1.77"); err != nil || got != "args:libraries/net/neoforged/neoforge/21.1.77/win_args.txt" {
			t.Errorf("%s：NeoForge 应认出参数文件：%q %v", name, got, err)
		}
		legacy := filepath.Join(t.TempDir(), name)
		writeTree(t, legacy, map[string]string{"forge-1.12.2-14.23.5.2860-installer.jar": "installer", "forge-1.12.2-14.23.5.2860.jar": "forge"})
		if got, err := locateLaunchTarget(legacy, mcsrc.CoreForge, context.Background(), "1.12.2", "14.23.5.2860"); err != nil || got != "jar:forge-1.12.2-14.23.5.2860.jar" {
			t.Errorf("%s：老 Forge 应认出根目录的启动 jar：%q %v", name, got, err)
		}
		// 两个版本并排时按构建号挑，也不受文件夹名里方括号的影响（构建号不进通配模式）
		writeTree(t, modern, map[string]string{"libraries/net/neoforged/neoforge/21.1.90/win_args.txt": "-p y.jar\n"})
		if got, err := locateLaunchTarget(modern, mcsrc.CoreNeoForge, context.Background(), "1.21.1", "21.1.90"); err != nil || got != "args:libraries/net/neoforged/neoforge/21.1.90/win_args.txt" {
			t.Errorf("%s：两个版本并排时应按构建号认出新装的那个：%q %v", name, got, err)
		}
	}
}
