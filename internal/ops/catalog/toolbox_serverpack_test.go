package catalog

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"minedeck/internal/app"
	"minedeck/internal/inst"
	"minedeck/internal/modpack"
	"minedeck/internal/ops"
	"minedeck/internal/tasks"
	"minedeck/internal/toolbox"
	"minedeck/internal/tunnel"
)

// 整合包转服务端包和「导入整合包」在操作层接上：分析、生成以后直接导入，走的是真的 instance.import.scan——
// 认成只写明加载器、导入时安装的服务端包；副本落在导入的上传文件夹里，会话里的产物不动。局域网调不到；没同意 EULA 的验证在操作层就拒绝。
func TestToolboxServerPackImportViaScan(t *testing.T) {
	oldBase, oldCache := app.Base, app.CacheDir
	tmp := t.TempDir()
	app.Base, app.CacheDir = tmp, filepath.Join(tmp, "cache")
	t.Cleanup(func() { app.Base, app.CacheDir = oldBase, oldCache })
	mgr, err := inst.NewManager()
	if err != nil {
		t.Fatal(err)
	}
	tm := tasks.NewManager()
	tb := toolbox.New(toolbox.Options{Mgr: mgr, CacheDir: filepath.Join(app.CacheDir, "toolbox"), DataDir: filepath.Join(tmp, "data", "toolbox"), Tasks: tm})
	zipOf := func(files map[string][]byte) []byte {
		var buf bytes.Buffer
		zw := zip.NewWriter(&buf)
		for n, b := range files {
			w, _ := zw.Create(n)
			w.Write(b)
		}
		zw.Close()
		return buf.Bytes()
	}
	jar := zipOf(map[string][]byte{"META-INF/mods.toml": []byte("modLoader=\"javafml\"\n[[mods]]\nmodId=\"srv\"\nversion=\"1\"\n"), "data/srv/recipes/a.json": []byte("{}")})
	sum := sha1.Sum(jar)
	tb.SetServerPackHooksForTest(func(_ context.Context, f modpack.File, dest string) error {
		os.MkdirAll(filepath.Dir(dest), 0o755)
		return os.WriteFile(dest, jar, 0o644)
	}, func(string) (int64, error) { return 100 << 30, nil })
	reg := New(Env{Mgr: mgr, Tun: tunnel.NewManager(), Toolbox: tb})
	local := ops.Caller{Source: ops.SrcUI, Actor: "test", Local: true}
	remote := ops.Caller{Source: ops.SrcLAN, Actor: "remote", Local: false}

	up := tb.ServerPackUploadDir()
	if up != toolbox.DefaultServerPackUploadDir() {
		t.Fatalf("网页层收上传的文件夹应和按默认位置建的工具箱一致：%q %q", up, toolbox.DefaultServerPackUploadDir())
	}
	os.MkdirAll(up, 0o755)
	pack := filepath.Join(up, "p.mrpack")
	index := fmt.Sprintf(`{"formatVersion":1,"name":"衔接测试","versionId":"1","dependencies":{"minecraft":"1.20.1","forge":"47.4.29"},
"files":[{"path":"mods/srv.jar","hashes":{"sha1":"%s"},"downloads":["https://cdn.modrinth.com/data/a/srv.jar"]}]}`, hex.EncodeToString(sum[:]))
	os.WriteFile(pack, zipOf(map[string][]byte{"modrinth.index.json": []byte(index)}), 0o644)

	wait := func(id string) tasks.Snapshot {
		for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
			if sn := tm.Get(id).Snapshot(); sn.Ended {
				return sn
			}
		}
		t.Fatalf("任务 %s 没结束", id)
		return tasks.Snapshot{}
	}
	if _, err := reg.Do(context.Background(), remote, "toolbox.serverpack.analyze", ops.ArgsOf(map[string]any{"source": "file", "path": pack})); ops.CodeOf(err) != 403 {
		t.Fatalf("局域网读本机路径应 403：%v", err)
	}
	res, err := reg.Do(context.Background(), local, "toolbox.serverpack.analyze", ops.ArgsOf(map[string]any{"source": "upload", "file": pack, "fileName": "p.mrpack"}))
	if err != nil {
		t.Fatal(err)
	}
	start := res.(toolbox.SPStart)
	if sn := wait(start.TaskID); sn.Err != "" {
		t.Fatalf("分析：%+v", sn)
	}
	if _, err := reg.Do(context.Background(), local, "toolbox.serverpack.verify", ops.ArgsOf(map[string]any{"session": start.Session, "eula": false})); ops.CodeOf(err) != 400 {
		t.Fatalf("没同意 EULA 的验证应在操作层拒绝：%v", err)
	}
	res, err = reg.Do(context.Background(), local, "toolbox.serverpack.build", ops.ArgsOf(map[string]any{"session": start.Session}))
	if err != nil {
		t.Fatal(err)
	}
	if sn := wait(res.(toolbox.SPStart).TaskID); sn.Err != "" {
		t.Fatalf("生成：%+v", sn)
	}
	if _, err := reg.Do(context.Background(), remote, "toolbox.serverpack.import", ops.ArgsOf(map[string]any{"session": start.Session})); ops.CodeOf(err) != 403 {
		t.Fatalf("局域网直接导入应 403：%v", err)
	}
	scanAny, err := reg.Do(context.Background(), local, "toolbox.serverpack.import", ops.ArgsOf(map[string]any{"session": start.Session}))
	if err != nil {
		t.Fatalf("直接导入：%v", err)
	}
	scan := scanAny.(map[string]any)
	if scan["format"] != modpack.FormatServer || scan["installCore"] != true || fmt.Sprint(scan["core"]) != "forge" || scan["mc"] != "1.20.1" || scan["loader"] != "47.4.29" {
		t.Fatalf("导入应认成照写明的加载器安装的服务端包：%v", scan)
	}
	ents, _ := os.ReadDir(filepath.Join(app.CacheDir, "import"))
	if len(ents) != 1 {
		t.Errorf("副本应落在导入的上传文件夹里：%d 个", len(ents))
	}
	if p, _, _, err := tb.ServerPackDownload(start.Session); err != nil {
		t.Errorf("会话里的产物不该动：%v", err)
	} else if _, err := os.Stat(p); err != nil {
		t.Errorf("会话里的产物不该动：%v", err)
	}

	t.Run("客户端只上传一次", func(t *testing.T) {
		file := filepath.Join(app.CacheDir, "import", "pcl.zip")
		fileBody := zipOf(map[string][]byte{"游戏/.minecraft/versions/科技/科技.json": []byte(`{"id":"科技","clientVersion":"1.20.1","libraries":[{"name":"net.minecraftforge:forge:1.20.1-47.4.29"}]}`), "游戏/.minecraft/versions/科技/mods/test.jar": jar})
		if err := os.WriteFile(file, fileBody, 0644); err != nil {
			t.Fatal(err)
		}
		reply, err := reg.Do(context.Background(), local, "instance.import.scan", ops.ArgsOf(map[string]any{"file": file, "fileName": "科技.zip"}))
		if err != nil {
			t.Fatal(err)
		}
		result := reply.(map[string]any)
		start, ok := result["conversion"].(toolbox.SPStart)
		if result["action"] != "convert" || !ok || start.TaskID == "" {
			t.Fatalf("未移交转换：%+v", reply)
		}
		if sn := wait(start.TaskID); sn.Err != "" {
			t.Fatal(sn.Err)
		}
		if _, err := os.Stat(file); !os.IsNotExist(err) {
			t.Fatal("暂存应转入转换会话")
		}
		v, err := tb.GetServerPack(start.Session)
		if err != nil || v.Info.Format != "client" || len(v.Mods) != 1 || v.Info.MC != "1.20.1" {
			t.Fatalf("%v %+v", err, v)
		}
	})
}
