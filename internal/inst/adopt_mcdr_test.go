package inst

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"minedeck/internal/app"
	"minedeck/internal/launch"
	"minedeck/internal/modpack"
)

// wantRunScript 启动脚本的名字，期望独立写死（不调 launch.ScriptName 算：它的平台判断写反了也查得出来）：
// Linux 和 Mac 上是 run.sh，别的系统是 run.bat。
func wantRunScript() string {
	if runtime.GOOS == "linux" || runtime.GOOS == "darwin" {
		return "run.sh"
	}
	return "run.bat"
}

// 启动脚本和接管时另存的旧脚本按系统取名，两个系统的名字写死。
func TestRunScriptNameByOS(t *testing.T) {
	if launch.ScriptName("windows") != "run.bat" || launch.ScriptName("linux") != "run.sh" {
		t.Errorf("启动脚本：windows=%q linux=%q", launch.ScriptName("windows"), launch.ScriptName("linux"))
	}
	if runScriptBackupForOS("windows") != "run.before-minedeck.bat" || runScriptBackupForOS("linux") != "run.before-minedeck.sh" {
		t.Errorf("另存的旧脚本：windows=%q linux=%q", runScriptBackupForOS("windows"), runScriptBackupForOS("linux"))
	}
}

func TestScanAdoptMCDR(t *testing.T) {
	m, home := adoptEnv(t)
	paper := "zip:" + manifestOf("io.papermc.paperclip.Main") + "|META-INF/versions.list=abc\t1.21.1\t1.21.1/paper-1.21.1.jar\n"
	cfg := "working_directory: server\nstart_command: java -jar paper.jar nogui\nhandler: bukkit_handler\nplugin_directories:\n- plugins\n"
	root := filepath.Join(home, "mcdr")
	writeTree(t, root, map[string]string{
		"config.yml":                   cfg,
		"permission.yml":               "default_level: user\nowner:\n- SecretOwner\n",
		"plugins/backup.mcdr":          "x",
		"paper-leftover.jar":           paper,
		"server/paper.jar":             paper,
		"server/server.properties":     "server-port=25565\n",
		"server/plugins/worldedit.jar": "bukkit",
	})
	if _, err := m.ScanAdopt(root); err == nil || !strings.Contains(err.Error(), "「server」") || !strings.Contains(err.Error(), "不会安装或启动 MCDR") {
		t.Fatalf("选中 MCDR 根应改选下一级，而不是接管根上的 jar: %v", err)
	}
	sc, err := m.ScanAdopt(filepath.Join(root, "server"))
	if err != nil {
		t.Fatal(err)
	}
	if sc.Core != "paper" || sc.MC != "1.21.1" || sc.MCDR == nil || sc.MCDR.Where != "parent" || sc.MCDR.Plugins != 1 || !sc.MCDR.HasPermission {
		t.Fatalf("core=%s mc=%s mcdr=%+v", sc.Core, sc.MC, sc.MCDR)
	}
	notes := strings.Join(sc.Notes, "\n")
	for _, want := range []string{
		"不会启动 MCDR",
		"只看 permission.yml 的默认权限档",
		"只复制这个游戏文件夹",
		"会改写游戏文件夹里的 " + wantRunScript() + "（原有的另存）",
		"user_jvm_args.txt",
		"再用 MCDR 启动时，端口已被占用会拦下",
	} {
		if !strings.Contains(notes, want) {
			t.Fatalf("parent notes 缺少 %q：%s", want, notes)
		}
	}
	for _, forbid := range []string{"SecretOwner", "不读取"} {
		if strings.Contains(notes, forbid) {
			t.Fatalf("parent notes 不应包含 %q：%s", forbid, notes)
		}
	}

	// 多行块标量 start_command: |- 下选中 MCDR 根同样必须拦下接管。
	blockRoot := filepath.Join(home, "mcdr-block")
	writeTree(t, blockRoot, map[string]string{
		"config.yml":         "working_directory: server\nstart_command: |-\n  \"..\\Java Runtime\\bin\\java.exe\"\n  -jar paper.jar nogui\nhandler: bukkit_handler\nplugin_directories:\n- plugins\n",
		"paper-leftover.jar": paper,
		"server/paper.jar":   paper,
	})
	if _, err := m.ScanAdopt(blockRoot); err == nil || !strings.Contains(err.Error(), "「server」") {
		t.Fatalf("块标量 start_command 的 MCDR 根应拦下接管: %v", err)
	}

	// 未写 working_directory 时按 MCDR 默认值 server 处理：选根拦截，选 server 认出 parent。
	defaultRoot := filepath.Join(home, "mcdr-default")
	writeTree(t, defaultRoot, map[string]string{
		"config.yml":         "start_command: java -jar paper.jar nogui\nhandler: bukkit_handler\nplugin_directories:\n- plugins\n",
		"paper-leftover.jar": paper,
		"server/paper.jar":   paper,
	})
	if _, err := m.ScanAdopt(defaultRoot); err == nil || !strings.Contains(err.Error(), "「server」") {
		t.Fatalf("未写 working_directory 的 MCDR 根应按默认指向 server 拦下接管: %v", err)
	}
	scDefault, err := m.ScanAdopt(filepath.Join(defaultRoot, "server"))
	if err != nil {
		t.Fatal(err)
	}
	if scDefault.MCDR == nil || scDefault.MCDR.Where != "parent" || scDefault.MCDR.WorkingDirectory != "server" {
		t.Fatalf("父目录未写 working_directory 时 server 应认出 parent: %+v", scDefault.MCDR)
	}

	self := filepath.Join(home, "self")
	writeTree(t, self, map[string]string{
		"config.yml":       "working_directory: .\nstart_command: java -jar paper.jar\nhandler: bukkit_handler\nplugin_directories:\n- plugins\n",
		"plugins/hello.py": "print(1)\n",
		"paper.jar":        paper,
	})
	sc, err = m.ScanAdopt(self)
	if err != nil {
		t.Fatal(err)
	}
	if sc.MCDR == nil || sc.MCDR.Where != "self" || sc.MCDR.Plugins != 1 {
		t.Fatalf("自身工作目录: %+v", sc.MCDR)
	}
	selfNotes := strings.Join(sc.Notes, "\n")
	if strings.Contains(selfNotes, "只复制这个游戏文件夹") {
		t.Fatal("工作目录就在当前文件夹时，不该提示复制会漏掉上一级")
	}
	if !strings.Contains(selfNotes, "再用 MCDR 启动时，端口已被占用会拦下") || !strings.Contains(selfNotes, "会改写游戏文件夹里的 "+wantRunScript()+"（原有的另存）") {
		t.Fatalf("自身工作目录原位置接管备注应说明脚本改写与端口占用: %s", selfNotes)
	}

	plain := filepath.Join(home, "plain")
	writeTree(t, plain, map[string]string{
		"config.yml": "listeners:\n- host: 0.0.0.0:25577\n",
		"paper.jar":  paper,
	})
	sc, err = m.ScanAdopt(plain)
	if err != nil {
		t.Fatal(err)
	}
	if sc.MCDR != nil || sc.Core != "paper" {
		t.Fatalf("普通 config.yml 不该认成 MCDR: core=%s mcdr=%+v", sc.Core, sc.MCDR)
	}
}

// TestImportServerArchiveBlocksMCDRRoot 现成服务端压缩包如果把整个 MCDR 根目录打进去了（且根上碰巧留着 jar），
// detectImportedServer 不得吞掉 mcdr.AdoptBlock 并回退到根上残留 jar；应直接拦下并清理半成品目录。
// 同时 working_directory: . 的单目录 MCDR 压缩包仍正常导入（不误伤）。
func TestImportServerArchiveBlocksMCDRRoot(t *testing.T) {
	m, _ := importEnv(t)
	paper := paperJarBytes(t)

	rootZip := zipOf(t, map[string]string{
		"config.yml":                "working_directory: server\nstart_command: java -jar paper.jar nogui\nhandler: bukkit_handler\nplugin_directories:\n- plugins\n",
		"plugins/backup.mcdr":       "x",
		"paper-leftover-1.20.1.jar": paper,
		"server/paper-1.20.1.jar":   paper,
		"server/server.properties":  "server-port=25565\n",
	})
	pack, err := modpack.Parse(rootZip)
	if err != nil {
		t.Fatal(err)
	}
	id, err := m.importServerAsync(pack, CreateReq{Name: "误打MCDR根", XmxMB: 2048, Port: 25581, EULA: true})
	if err != nil {
		t.Fatal(err)
	}
	s := waitTask(t, m, id)
	if s.Err == "" || !strings.Contains(s.Err, "MCDReforged") || !strings.Contains(s.Err, "「server」") {
		t.Fatalf("导入 MCDR 根目录压缩包应被拦下并提示改选 server: %+v", s)
	}
	if _, err := m.Get("误打MCDR根"); err == nil {
		t.Fatal("被拦截的 MCDR 根目录压缩包不应登记为实例")
	}
	if ents, err := os.ReadDir(app.ServersDir); err == nil && len(ents) != 0 {
		t.Fatalf("被拦截后半成品目录应已清理: %v", ents)
	}
	// 任务先报失败，导入的 goroutine 随后才在 defer 里放开「创建中」占位。下面那个名字去掉汉字后和上面一样是 MCDR，
	// 落在同一个文件夹上；不等占位放开就发第二个导入，偶尔会报「另一个服务器正在创建同名文件夹」（CI 上碰到过）。
	waitCreatingReleased(t, m)

	// working_directory: . 的压缩包（游戏目录就在最外层）不受拦阻，照常导入。
	selfZip := zipOf(t, map[string]string{
		"config.yml":        "working_directory: .\nstart_command: java -jar paper-1.20.1.jar nogui\nhandler: bukkit_handler\nplugin_directories:\n- plugins\n",
		"plugins/hello.py":  "print(1)\n",
		"paper-1.20.1.jar":  paper,
		"server.properties": "server-port=25565\n",
		"eula.txt":          "eula=true\n",
	})
	packSelf, err := modpack.Parse(selfZip)
	if err != nil {
		t.Fatal(err)
	}
	idSelf, err := m.importServerAsync(packSelf, CreateReq{Name: "单目录MCDR服", XmxMB: 2048, Port: 25582, EULA: true})
	if err != nil {
		t.Fatal(err)
	}
	sSelf := waitTask(t, m, idSelf)
	if sSelf.Err != "" {
		t.Fatalf("working_directory: . 的服务端压缩包不应被误拦: %+v", sSelf)
	}
	if _, err := m.Get("单目录MCDR服"); err != nil {
		t.Fatalf("working_directory: . 应正常登记: %v", err)
	}
}

// waitCreatingReleased 等前一个创建或导入任务的 goroutine 放开全部「创建中」占位（任务结束以后才在 defer 里放）。
func waitCreatingReleased(t *testing.T, m *Manager) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		m.mu.Lock()
		n := len(m.creating)
		m.mu.Unlock()
		if n == 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("前一个任务结束 10 秒了，创建中的占位还没放开：%d 项", n)
		}
		time.Sleep(5 * time.Millisecond)
	}
}
