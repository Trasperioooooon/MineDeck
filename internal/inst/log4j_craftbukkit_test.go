package inst

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"minedeck/internal/launch"
	"minedeck/internal/mcsrc"
	"minedeck/internal/tasks"
)

// 这一组测 CraftBukkit 系用的那两份 MineDeck 自带的日志配置（A02，见 log4j_craftbukkit.go）。

// 自带的两份就是 Mojang 的官方配置，只多了说明、一个 TerminalConsole 队列和它的引用（112-116 那份另加 packages）：
// 把这几处去掉以后，SHA-1 和官方的一字不差（官方的 SHA-1 是 Mojang 下载地址里的那一串，见 log4jXMLSHA1）。
// 防护的写法也看一眼：17-111 靠丢掉带 ${ 的消息，112-116 每一处输出都是 %msg{nolookups}。
func TestCraftBukkitLog4jIsOfficialPlusQueue(t *testing.T) {
	comment := regexp.MustCompile(`(?s)<!--.*?-->\n`)
	queue := regexp.MustCompile(`        <Queue name="TerminalConsole">\n[^\n]*\n        </Queue>\n`)
	for cb, official := range map[string]string{log4jXML17CB: log4jXML17, log4jXMLCB: log4jXML} {
		body := craftBukkitLog4jBody[cb]
		if strings.Contains(body, "\r") {
			t.Fatalf("%s：换行要是 LF，和官方的一样", cb)
		}
		if !queue.MatchString(body) || !strings.Contains(body, `<AppenderRef ref="TerminalConsole"/>`) ||
			!strings.Contains(body, `<Configuration status="WARN" packages="com.mojang.util">`) {
			t.Fatalf("%s：要带 TerminalConsole 队列和它的引用、packages：\n%s", cb, body)
		}
		s := comment.ReplaceAllString(body, "")
		s = queue.ReplaceAllString(s, "")
		s = strings.Replace(s, "            <AppenderRef ref=\"TerminalConsole\"/>\n", "", 1)
		if cb == log4jXMLCB {
			s = strings.Replace(s, ` packages="com.mojang.util"`, "", 1)
		}
		sum := sha1.Sum([]byte(s))
		if got := hex.EncodeToString(sum[:]); got != log4jXMLSHA1[official] {
			t.Fatalf("%s 去掉多加的几处以后应和官方的 %s 一字不差：SHA-1 %s，官方 %s\n%s", cb, official, got, log4jXMLSHA1[official], s)
		}
		if got, ok := log4jKnownSHA1(cb); !ok || got != craftBukkitLog4jSHA1[cb] {
			t.Fatalf("%s：认得出它的 SHA-1：%q %v", cb, got, ok)
		}
	}
	if !strings.Contains(craftBukkitLog4jBody[log4jXML17CB], `<RegexFilter regex="(?s).*\$\{[^}]*\}.*" onMatch="DENY" onMismatch="NEUTRAL"/>`) {
		t.Fatal("17-111 那份要按正则丢掉带 ${ 的消息（2.0-beta9 不认 nolookups）")
	}
	if n, m := strings.Count(craftBukkitLog4jBody[log4jXMLCB], "%msg{nolookups}"), strings.Count(craftBukkitLog4jBody[log4jXMLCB], "%msg"); n != 4 || m != n {
		t.Fatalf("112-116 那份四处输出都要是 %%msg{nolookups}：%d / %d", n, m)
	}
}

// 哪台服务器套哪一份：修过的不套；CraftBukkit 系套自带的；1.12 以前、paperclip 还没生成过服务端的也套自带的；别的照旧官方那份。
func TestLog4jWantXML(t *testing.T) {
	for _, c := range []struct {
		name   string
		mojang string
		jar    log4jJarView
		want   string
	}{
		{"用不着配置的版本", "", log4jJarView{quiet: true}, ""},
		{"修过的", log4jXML, log4jJarView{fixed: true, quiet: true}, ""},
		{"Spigot 1.12 ~ 1.16.5", log4jXML, log4jJarView{quiet: true}, log4jXMLCB},
		{"Spigot、老 Paper 1.7 ~ 1.11.2", log4jXML17, log4jJarView{quiet: true}, log4jXML17CB},
		{"paperclip 还没生成过服务端，1.12 以前", log4jXML17, log4jJarView{clipPending: true}, log4jXML17CB},
		{"paperclip 还没生成过服务端，1.12 起", log4jXML, log4jJarView{clipPending: true}, log4jXML},
		{"原版、带 TerminalConsoleAppender 的、看不出来的", log4jXML, log4jJarView{}, log4jXML},
		{"原版 1.8.9", log4jXML17, log4jJarView{}, log4jXML17},
	} {
		if got := log4jWantXML(c.mojang, c.jar); got != c.want {
			t.Errorf("%s：%q，应为 %q", c.name, got, c.want)
		}
	}
}

// 自带的那份是 MineDeck 自己的文件：不在就写，原样的不动，被改过的整份换回原样（不像官方的那样「同名不同内容不覆盖」）。
func TestWriteCraftBukkitLog4jXML(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, log4jXMLCB)
	if err := writeCraftBukkitLog4jXML(dir, log4jXMLCB); err != nil || mustRead(t, p) != craftBukkitLog4jBody[log4jXMLCB] {
		t.Fatalf("不在就写：%v", err)
	}
	old := time.Now().Add(-time.Hour).Truncate(time.Second)
	if err := os.Chtimes(p, old, old); err != nil {
		t.Fatal(err)
	}
	if err := writeCraftBukkitLog4jXML(dir, log4jXMLCB); err != nil {
		t.Fatal(err)
	}
	if st, err := os.Stat(p); err != nil || !st.ModTime().Equal(old) {
		t.Fatalf("原样的不该重写：%v", err)
	}
	if err := os.WriteFile(p, []byte("<Configuration>改过的</Configuration>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if exists, same := log4jXMLOnDisk(dir, log4jXMLCB); !exists || same {
		t.Fatal("改过的应认成不是原样")
	}
	if err := writeCraftBukkitLog4jXML(dir, log4jXMLCB); err != nil || mustRead(t, p) != craftBukkitLog4jBody[log4jXMLCB] {
		t.Fatalf("改过的换回原样：%v %q", err, mustRead(t, p))
	}
	if err := writeCraftBukkitLog4jXML(dir, log4jXML); err == nil {
		t.Fatal("官方那份不归这里写")
	}
}

// 自带的那两份和官方的一样算 MineDeck 自己的文件：别人给的包里带了不采用（交接包、整合包覆盖目录），
// 交接包导入时不当成「服主自己加的参数」，接管来的服务器移出列表时说这是 MineDeck 写的。
func TestCraftBukkitLog4jIsMineDecks(t *testing.T) {
	for _, name := range []string{log4jXMLCB, log4jXML17CB} {
		if !IsControlFile(name) || !IsControlFile(strings.ToUpper(name)) {
			t.Errorf("%s 应算控制文件", name)
		}
		if !IsLog4jFlag(log4jConfigKey + name) {
			t.Errorf("%s 的引用应算 MineDeck 加的", name)
		}
	}
	if IsLog4jFlag(log4jConfigKey + "my-log4j2.xml") {
		t.Error("自己的日志配置不算 MineDeck 加的")
	}
	dir := t.TempDir()
	if err := writeCraftBukkitLog4jXML(dir, log4jXML17CB); err != nil {
		t.Fatal(err)
	}
	i := &Instance{Settings: Settings{Name: "接管来的", Adopted: true, LaunchTarget: "jar:server.jar"}, Dir: dir}
	if files := i.MineDeckFiles(); !slices.Contains(files, log4jXML17CB) || slices.Contains(files, log4jXMLCB) {
		t.Fatalf("在的才列：%q", files)
	}
}

// 整合包导入收尾（restoreLog4jXML）：引用着自带的那份的，文件不在、被改过都换回原样；没引用的不写。
func TestRestoreLog4jXMLCraftBukkit(t *testing.T) {
	fetched := stubLog4jFetch(t, nil)
	i := &Instance{Settings: Settings{Name: "t", MC: "1.12.2", ExtraJVM: []string{log4jNoLookups, log4jConfigCB}}, Dir: t.TempDir()}
	tk, _ := tasks.NewManager().New("导入", []string{"导入"})
	restoreLog4jXML(context.Background(), tk, i)
	if got := mustRead(t, filepath.Join(i.Dir, log4jXMLCB)); got != craftBukkitLog4jBody[log4jXMLCB] || len(*fetched) != 0 {
		t.Fatalf("不在的要写上、不下载：%q %q", got, *fetched)
	}
	if err := os.WriteFile(filepath.Join(i.Dir, log4jXMLCB), []byte("<Configuration>包里带来的</Configuration>"), 0o644); err != nil {
		t.Fatal(err)
	}
	restoreLog4jXML(context.Background(), tk, i)
	if got := mustRead(t, filepath.Join(i.Dir, log4jXMLCB)); got != craftBukkitLog4jBody[log4jXMLCB] {
		t.Fatalf("被换掉的要换回原样：%q", got)
	}
	if _, err := os.Stat(filepath.Join(i.Dir, log4jXML17CB)); !os.IsNotExist(err) {
		t.Fatalf("没引用的不写：%v", err)
	}
}

// 接管一台 Spigot 中途失败：写进去的自带配置跟着撤掉，原来就有一份的（比如以前被 MineDeck 管过）恢复成原来的内容。
func TestAdoptRollsBackCraftBukkitLog4j(t *testing.T) {
	for _, pre := range []string{"", "<Configuration>原来的</Configuration>"} {
		t.Run("原来有一份="+map[bool]string{true: "是", false: "否"}[pre != ""], func(t *testing.T) {
			fetched := stubLog4jFetch(t, nil)
			m, user := adoptEnv(t)
			dir := filepath.Join(user, "spigot")
			writeJar(t, filepath.Join(dir, "spigot-1.12.2.jar"), map[string]string{"META-INF/MANIFEST.MF": craftMain, "org/apache/logging/log4j/core/LoggerContext.class": "x",
				log4jCorePom: log4jPom("2.8.1")})
			scriptName := launch.ScriptName(runtime.GOOS)
			scriptBody := "@echo off\r\njava -jar spigot-1.12.2.jar\r\n"
			if scriptName == "run.sh" {
				scriptBody = "#!/usr/bin/env sh\njava -jar spigot-1.12.2.jar\n"
			}
			files := map[string]string{"eula.txt": "eula=true\n", "server.properties": "server-port=25590\n", scriptName: scriptBody}
			if pre != "" {
				files[log4jXMLCB] = pre
			}
			writeTree(t, dir, files)
			makeUnreplaceable(t, filepath.Join(dir, scriptName))
			log, err := adopt(t, m, AdoptReq{Dir: dir, Name: "Spigot", Core: mcsrc.CorePaper, MC: "1.12.2", LaunchTarget: "jar:spigot-1.12.2.jar", JavaMajor: 8, JavaPath: fakeJava(t)})
			if err == nil {
				t.Fatalf("%s 换不掉时应失败\n%s", scriptName, log)
			}
			if !strings.Contains(log, log4jXMLCB) || len(*fetched) != 0 {
				t.Fatalf("应在写过自带的那份之后才失败、不下载：%v\n%s", err, log)
			}
			got, rerr := os.ReadFile(filepath.Join(dir, log4jXMLCB))
			switch {
			case pre == "" && !os.IsNotExist(rerr):
				t.Fatalf("失败以后不该留下 %s：%v", log4jXMLCB, rerr)
			case pre != "" && string(got) != pre:
				t.Fatalf("原来的那份要恢复：%q", got)
			}
		})
	}
}
