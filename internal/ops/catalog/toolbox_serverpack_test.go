package catalog

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"minedeck/internal/app"
	"minedeck/internal/inst"
	"minedeck/internal/modpack"
	"minedeck/internal/ops"
	"minedeck/internal/serverpack"
	"minedeck/internal/serverprops"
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
		fileBody := zipOf(map[string][]byte{
			"游戏/.minecraft/versions/科技/科技.json":             []byte(`{"id":"科技","clientVersion":"1.20.1","libraries":[{"name":"net.minecraftforge:forge:1.20.1-47.4.29"}]}`),
			"游戏/.minecraft/versions/科技/mods/test.jar":       jar,
			"游戏/.minecraft/versions/科技/saves/Map/level.dat": []byte("map"),
		})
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
		ctx := context.Background()
		build, err := tb.BuildServerPack(toolbox.SPPlanReq{Session: start.Session, Options: &serverpack.Options{PromoteWorld: true, World: "Map"}})
		if err != nil {
			t.Fatal(err)
		}
		if sn := wait(build.TaskID); sn.Err != "" {
			t.Fatal(sn.Err)
		}
		res, err := reg.Do(ctx, local, "toolbox.serverpack.import", ops.ArgsOf(map[string]any{"session": start.Session}))
		if err != nil {
			t.Fatal(err)
		}
		scan := res.(map[string]any)
		if scan["hasServerProps"] != true || scan["levelNameOnly"] != true {
			t.Fatalf("仅指定存档时应允许修改导入设置：%v", scan)
		}
		before, err := filepath.Glob(filepath.Join(filepath.Dir(file), "*.zip"))
		if err != nil || len(before) == 0 {
			t.Fatalf("应有暂存包：%v %v", before, err)
		}
		_, err = reg.Do(ctx, local, "instance.import.create", ops.ArgsOf(map[string]any{
			"uploadId": scan["uploadId"], "name": "test", "eula": false, "onlineMode": false, "allowFlight": true,
		}))
		if err == nil || !strings.Contains(err.Error(), "EULA") {
			t.Fatalf("应在启动建服任务前拒绝：%v", err)
		}
		if after, err := filepath.Glob(filepath.Join(filepath.Dir(file), "*.zip")); err != nil || !slices.Equal(before, after) {
			t.Errorf("请求被拒绝后应保留原暂存、清理导入副本，提交前 %d 个文件，提交后 %d 个：%v", len(before), len(after), err)
		}
	})
}

func TestImportWorldPropsCleanPaths(t *testing.T) {
	for _, duplicate := range []bool{false, true} {
		t.Run(fmt.Sprintf("duplicate=%t", duplicate), func(t *testing.T) {
			var buf bytes.Buffer
			zw := zip.NewWriter(&buf)
			add := func(name string, body []byte) {
				t.Helper()
				w, err := zw.Create(name)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := w.Write(body); err != nil {
					t.Fatal(err)
				}
			}
			add("variables.txt", serverpack.RenderVariables("forge", "1.20.1", "47.4.29", ""))
			add(serverpack.ReadmeName, []byte("说明"))
			add("mods/a.jar", []byte("jar"))
			add("Map/level.dat", []byte("map"))
			add("a/../eula.txt", []byte("eula=true\n"))
			add("././server-icon.png", makeStage3PNG(t, 64, 64))
			if duplicate {
				add("server.properties", []byte("level-name=Map\n"))
				add("a/../server.properties", []byte("server-port=25570\nmotd=Hello\n"))
			} else {
				add("a/../server.properties", []byte("level-name=Map\n"))
			}
			if err := zw.Close(); err != nil {
				t.Fatal(err)
			}
			src := filepath.Join(t.TempDir(), "pack.zip")
			if err := os.WriteFile(src, buf.Bytes(), 0o644); err != nil {
				t.Fatal(err)
			}
			pack, err := modpack.Parse(src)
			if err != nil {
				t.Fatal(err)
			}
			extra := modpack.InspectScan(pack)
			if !extra.HasServerProps || !extra.EULA || extra.Icon == "" || !slices.Contains(extra.Files, "server.properties") ||
				duplicate && (extra.Port != 25570 || extra.MOTD != "Hello") {
				t.Errorf("扫描未采用解压后的路径：%+v", extra)
			}
			if editable, err := importWorldProps(t.Context(), pack, nil); err != nil || editable == duplicate {
				t.Errorf("扫描时的可编辑状态错误：%v %v", editable, err)
			}
			if copied, err := importWorldProps(t.Context(), pack, &inst.CreateReq{AllowFlight: true}); err != nil || copied == duplicate || (pack.ZipPath == src) != duplicate {
				t.Fatalf("导入副本错误：%v %v", copied, err)
			}
			if duplicate {
				return
			}
			count := 0
			_, err = modpack.ExtractServer(pack, nil, func(rel string, r io.Reader) error {
				if rel == "server.properties" {
					count++
					b, err := io.ReadAll(r)
					if err != nil || serverprops.JavaProps(b)["allow-flight"] != "true" {
						t.Errorf("替换后的配置错误：%q %v", b, err)
					}
				}
				return nil
			})
			if err != nil || count != 1 {
				t.Fatalf("解压后的配置文件数量错误：%d %v", count, err)
			}
		})
	}
}

func TestImportConvertedWorldProps(t *testing.T) {
	for _, tc := range []struct {
		name, original string
		online, flight bool
	}{
		{"离线并允许飞行", "", false, true},
		{"正版并禁止飞行", "", true, false},
		{"沿用作者设置", "online-mode=true\nallow-flight=false\n", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			original := tc.original + "level-name=Map\n"
			src := makeStage3Zip(t, t.TempDir(), map[string][]byte{
				"variables.txt":       serverpack.RenderVariables("forge", "1.20.1", "47.4.29", ""),
				serverpack.ReadmeName: []byte("说明"),
				"Map/level.dat":       []byte("map"),
				"server.properties":   []byte(original),
			})
			pack, err := modpack.Parse(src)
			if err != nil {
				t.Fatal(err)
			}
			wantEditable := tc.original == ""
			ctx := context.Background()
			if editable, err := importWorldProps(ctx, pack, nil); err != nil || editable != wantEditable || pack.ZipPath != src {
				t.Fatalf("扫描时的设置判断错误：%v %v", editable, err)
			}
			req := &inst.CreateReq{OnlineMode: tc.online, AllowFlight: tc.flight}
			wantMOTD := "MineDeck 服务器"
			if !tc.online {
				req.MOTD, req.Difficulty, req.Gamemode = "Welcome\n欢迎", "hard", "creative"
				wantMOTD = req.MOTD
			}
			if copied, err := importWorldProps(ctx, pack, req); err != nil || copied != wantEditable || (pack.ZipPath != src) != wantEditable {
				t.Fatalf("导入副本错误：%v %v", copied, err)
			}
			files := map[string]string{}
			_, err = modpack.ExtractServer(pack, nil, func(rel string, r io.Reader) error {
				b, err := io.ReadAll(r)
				files[rel] = string(b)
				return err
			})
			if err != nil || files["Map/level.dat"] != "map" {
				t.Fatalf("未保留存档：%v %v", files, err)
			}
			if !wantEditable {
				if files["server.properties"] != original {
					t.Fatal("不应覆盖作者设置")
				}
				return
			}
			if !strings.HasPrefix(files["server.properties"], inst.ImportWorldPropsMarker+"\n") {
				t.Fatal("导入副本未记录设置来源")
			}
			props := serverprops.JavaProps([]byte(files["server.properties"]))
			if props["motd"] != wantMOTD || props["difficulty"] != req.Difficulty || props["gamemode"] != req.Gamemode {
				t.Fatalf("简介、难度或游戏模式错误：%v", props)
			}
			for _, k := range []string{"difficulty", "gamemode"} {
				if _, ok := props[k]; tc.online && ok {
					t.Errorf("未指定时不应写入 %s", k)
				}
			}
			if props["level-name"] != "Map" || props["online-mode"] != fmt.Sprint(tc.online) || props["allow-flight"] != fmt.Sprint(tc.flight) ||
				!tc.online && props["enforce-secure-profile"] != "false" {
				t.Fatalf("导入设置未生效：%v", props)
			}
			if again, err := modpack.Parse(src); err != nil {
				t.Fatal(err)
			} else if editable, err := importWorldProps(ctx, again, nil); err != nil || !editable {
				t.Fatalf("原暂存包被修改：%v", err)
			}
		})
	}
}
