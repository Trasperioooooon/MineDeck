package inst

import (
	"path/filepath"
	"strings"
	"testing"
)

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
	if !strings.Contains(notes, "不会启动 MCDR") || !strings.Contains(notes, "只复制这个游戏文件夹") || strings.Contains(notes, "SecretOwner") {
		t.Fatalf("notes: %s", notes)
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
	if strings.Contains(strings.Join(sc.Notes, "\n"), "只复制这个游戏文件夹") {
		t.Fatal("工作目录就在当前文件夹时，不该提示复制会漏掉上一级")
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
