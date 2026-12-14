package java

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"minedeck/internal/app"
	"minedeck/internal/diskguard"
	"minedeck/internal/dl"
	"minedeck/internal/dl/dltest"
)

type tarFixtureEntry struct {
	name     string
	body     string
	typ      byte
	mode     int64
	linkname string
}

func makeTarGzBytes(t *testing.T, compress bool, entries ...tarFixtureEntry) ([]byte, string) {
	t.Helper()
	var buf bytes.Buffer
	level := gzip.BestSpeed
	if !compress {
		level = gzip.NoCompression
	}
	gw, err := gzip.NewWriterLevel(&buf, level)
	if err != nil {
		t.Fatal(err)
	}
	tw := tar.NewWriter(gw)
	for _, e := range entries {
		typ := e.typ
		if typ == 0 {
			typ = tar.TypeReg
		}
		mode := e.mode
		if mode == 0 {
			if typ == tar.TypeDir {
				mode = 0o755
			} else {
				mode = 0o644
			}
		}
		hdr := &tar.Header{
			Name:     e.name,
			Mode:     mode,
			Size:     int64(len(e.body)),
			Typeflag: typ,
			Linkname: e.linkname,
		}
		if strings.ContainsAny(e.name+e.linkname, "\x01\x02\x03\x04\x05\x06\x07\x08\x09\x0a\x0b\x0c\x0d\x0e\x0f\x1f\x7f") {
			hdr.Format = tar.FormatUSTAR
		}
		if typ != tar.TypeReg && typ != tar.TypeRegA {
			hdr.Size = 0
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if (typ == tar.TypeReg || typ == tar.TypeRegA) && len(e.body) > 0 {
			if _, err := tw.Write([]byte(e.body)); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gw.Close(); err != nil {
		t.Fatal(err)
	}
	raw := buf.Bytes()
	sum := sha256.Sum256(raw)
	return raw, hex.EncodeToString(sum[:])
}

func writeTempTarGz(t *testing.T, data []byte) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "jre.tar.gz")
	if err := os.WriteFile(p, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func makeLinuxJRETargz(t *testing.T, marker string) ([]byte, string) {
	t.Helper()
	return makeTarGzBytes(t, true,
		tarFixtureEntry{name: "./", typ: tar.TypeDir},
		tarFixtureEntry{name: "./jdk-21.0.5+11-jre/", typ: tar.TypeDir},
		tarFixtureEntry{name: "./jdk-21.0.5+11-jre/bin/java", body: "elf-" + marker, mode: 0o644},
		tarFixtureEntry{name: "./jdk-21.0.5+11-jre/lib/jspawnhelper", body: "helper-" + marker, mode: 0o644},
		tarFixtureEntry{name: "./jdk-21.0.5+11-jre/lib/modules", body: strings.Repeat(marker, 1024), mode: 0o644},
		tarFixtureEntry{name: "./jdk-21.0.5+11-jre/release", body: "JAVA_VERSION=\"21.0.5\"\n", mode: 0o644},
		tarFixtureEntry{name: "./jdk-21.0.5+11-jre/bin/jexec", body: "jexec", mode: 0o755},
	)
}

func TestExtractTarGzTopStripPermissionsAndHardlink(t *testing.T) {
	raw, _ := makeTarGzBytes(t, true,
		tarFixtureEntry{name: "./", typ: tar.TypeDir},
		tarFixtureEntry{name: "./jdk-21/", typ: tar.TypeDir},
		tarFixtureEntry{name: "./jdk-21/bin/java", body: "java-bin", mode: 0o644},
		tarFixtureEntry{name: "./jdk-21/bin/java-hard", typ: tar.TypeLink, linkname: "./jdk-21/bin/java"},
		tarFixtureEntry{name: "./jdk-21/lib/jspawnhelper", body: "helper", mode: 0o644},
		tarFixtureEntry{name: "./jdk-21/bin/tool", body: "tool", mode: 0o755},
		tarFixtureEntry{name: "./jdk-21/release", body: "rel", mode: 0o644},
	)
	dest := filepath.Join(t.TempDir(), "java-21")
	if err := extractTarGz(writeTempTarGz(t, raw), dest); err != nil {
		t.Fatalf("合法 tar.gz 应成功解压：%v", err)
	}
	for _, rel := range []string{"bin/java", "bin/java-hard", "lib/jspawnhelper", "bin/tool", "release"} {
		p := filepath.Join(dest, filepath.FromSlash(rel))
		if _, err := os.Stat(p); err != nil {
			t.Fatalf("缺少解压文件 %s：%v", rel, err)
		}
	}
	if b, err := os.ReadFile(filepath.Join(dest, "bin", "java-hard")); err != nil || string(b) != "java-bin" {
		t.Fatalf("内部硬链接内容不对：%v %q", err, b)
	}
	if runtime.GOOS != "windows" {
		for _, execRel := range []string{"bin/java", "lib/jspawnhelper", "bin/tool"} {
			st, err := os.Stat(filepath.Join(dest, filepath.FromSlash(execRel)))
			if err != nil {
				t.Fatal(err)
			}
			if st.Mode().Perm()&0o111 != 0o111 {
				t.Errorf("%s 应具备可执行权限，实际 %o", execRel, st.Mode().Perm())
			}
		}
		st, err := os.Stat(filepath.Join(dest, "release"))
		if err != nil {
			t.Fatal(err)
		}
		if st.Mode().Perm()&0o111 != 0 {
			t.Errorf("release 不应带可执行权限，实际 %o", st.Mode().Perm())
		}
	}

	// 非统一顶层目录时不剥离
	raw2, _ := makeTarGzBytes(t, true,
		tarFixtureEntry{name: "bin/java", body: "j"},
		tarFixtureEntry{name: "lib/modules", body: "m"},
	)
	dest2 := filepath.Join(t.TempDir(), "java-flat")
	if err := extractTarGz(writeTempTarGz(t, raw2), dest2); err != nil {
		t.Fatalf("非统一顶层目录解压失败：%v", err)
	}
	if b, err := os.ReadFile(filepath.Join(dest2, "bin", "java")); err != nil || string(b) != "j" {
		t.Fatalf("非统一顶层目录路径不对：%v %q", err, b)
	}
}

func TestExtractTarGzInternalSymlink(t *testing.T) {
	raw, _ := makeTarGzBytes(t, true,
		tarFixtureEntry{name: "jdk/legal/java.base/LICENSE", body: "GPL"},
		tarFixtureEntry{name: "jdk/legal/java.compiler/LICENSE", typ: tar.TypeSymlink, linkname: "../java.base/LICENSE"},
	)
	dest := filepath.Join(t.TempDir(), "java-sym")
	err := extractTarGz(writeTempTarGz(t, raw), dest)
	if err != nil {
		if os.Getenv("CI") == "" && runtime.GOOS == "windows" && errors.Is(err, syscall.Errno(1314)) {
			t.Skip("当前 Windows 环境无建符号链接权限：" + err.Error())
		}
		t.Fatalf("内部合法符号链接应成功：%v", err)
	}
	linkPath := filepath.Join(dest, "legal", "java.compiler", "LICENSE")
	st, err := os.Lstat(linkPath)
	if err != nil || st.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("应生成真实符号链接：%v %v", st, err)
	}
	if b, err := os.ReadFile(linkPath); err != nil || string(b) != "GPL" {
		t.Fatalf("符号链接指向读取失败：%v %q", err, b)
	}
}

func TestExtractTarGzRejectsMaliciousEntriesWithoutTouchingDest(t *testing.T) {
	cases := []struct {
		name    string
		entries []tarFixtureEntry
	}{
		{"空归档_0条目", nil},
		{"仅含点目录", []tarFixtureEntry{{name: "./", typ: tar.TypeDir}}},
		{"点dot穿越", []tarFixtureEntry{{name: "../escape", body: "x"}}},
		{"中段dotdot穿越", []tarFixtureEntry{{name: "jdk/a/../../escape", body: "x"}}},
		{"绝对路径", []tarFixtureEntry{{name: "/etc/passwd", body: "x"}}},
		{"反斜杠路径", []tarFixtureEntry{{name: `jdk\bin\java`, body: "x"}}},
		{"驱动器前缀", []tarFixtureEntry{{name: "Z:/evil", body: "x"}}},
		{"控制字符", []tarFixtureEntry{{name: "jdk/bad\x01name", body: "x"}}},
		{"设备节点_Char", []tarFixtureEntry{{name: "jdk/dev", typ: tar.TypeChar}}},
		{"设备节点_Block", []tarFixtureEntry{{name: "jdk/blk", typ: tar.TypeBlock}}},
		{"管道_Fifo", []tarFixtureEntry{{name: "jdk/fifo", typ: tar.TypeFifo}}},
		{"软链绝对路径", []tarFixtureEntry{{name: "jdk/bin/java", body: "ok"}, {name: "jdk/link", typ: tar.TypeSymlink, linkname: "/etc/passwd"}}},
		{"软链越界", []tarFixtureEntry{{name: "jdk/bin/java", body: "ok"}, {name: "jdk/bin/link", typ: tar.TypeSymlink, linkname: "../../outside"}}},
		{"软链反斜杠", []tarFixtureEntry{{name: "jdk/bin/java", body: "ok"}, {name: "jdk/bin/link", typ: tar.TypeSymlink, linkname: `..\lib`}}},
		{"软链空目标", []tarFixtureEntry{{name: "jdk/bin/java", body: "ok"}, {name: "jdk/bin/link", typ: tar.TypeSymlink, linkname: ""}}},
		{"硬链越界", []tarFixtureEntry{{name: "jdk/bin/java", body: "ok"}, {name: "jdk/bin/link", typ: tar.TypeLink, linkname: "../outside"}}},
		{"硬链跨出top", []tarFixtureEntry{{name: "jdk/bin/java", body: "ok"}, {name: "jdk/bin/link", typ: tar.TypeLink, linkname: "other/secret"}}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			raw, _ := makeTarGzBytes(t, true, tc.entries...)
			dest := filepath.Join(t.TempDir(), "java-21")
			keep := filepath.Join(dest, "keep.txt")
			touch(t, keep)
			if err := extractTarGz(writeTempTarGz(t, raw), dest); err == nil {
				t.Fatalf("%s 应被拒绝", tc.name)
			}
			if b, err := os.ReadFile(keep); err != nil || string(b) != "x" {
				t.Fatalf("%s 预检拒绝前不应碰原有 dest 目录：%v %q", tc.name, err, b)
			}
		})
	}

	for _, bad := range []string{"jdk/bad\x00name", "jdk/bad\nname", "jdk/bad\x7fname"} {
		if _, err := sanitizeTarPath(bad); err == nil {
			t.Errorf("sanitizeTarPath(%q) 应拒绝控制字符", bad)
		}
		if err := sanitizeTarSymlinkTarget(bad); err == nil {
			t.Errorf("sanitizeTarSymlinkTarget(%q) 应拒绝控制字符", bad)
		}
	}
}

func TestExtractTarGzBlocksTwoStageSymlinkAndHardlinkToSymlink(t *testing.T) {
	// 1. 先建普通文件再把父路径作为软链覆盖（软链目录后建会和真实目录冲突回滚）
	t.Run("目录与同名软链冲突回滚", func(t *testing.T) {
		raw, _ := makeTarGzBytes(t, true,
			tarFixtureEntry{name: "jdk/realdir/f", body: "x"},
			tarFixtureEntry{name: "jdk/sub", typ: tar.TypeSymlink, linkname: "realdir"},
			tarFixtureEntry{name: "jdk/sub/pwn", body: "y"},
		)
		dest := filepath.Join(t.TempDir(), "java-21")
		if err := extractTarGz(writeTempTarGz(t, raw), dest); err == nil {
			t.Fatal("同名目录与软链冲突应失败并回滚")
		}
		if _, err := os.Stat(dest); !os.IsNotExist(err) {
			t.Fatalf("失败后 dest 应已清理：%v", err)
		}
	})

	// 2. 二段式软链穿透：sub -> realdir 后，再借 sub/nested 建软链（父目录检测为软链必须拒绝并回滚）
	t.Run("二段式软链父目录穿透拦截", func(t *testing.T) {
		raw, _ := makeTarGzBytes(t, true,
			tarFixtureEntry{name: "jdk/realdir/f", body: "x"},
			tarFixtureEntry{name: "jdk/sub", typ: tar.TypeSymlink, linkname: "realdir"},
			tarFixtureEntry{name: "jdk/sub/nested", typ: tar.TypeSymlink, linkname: "../realdir/f"},
		)
		dest := filepath.Join(t.TempDir(), "java-21")
		err := extractTarGz(writeTempTarGz(t, raw), dest)
		if err == nil {
			t.Fatal("二段式经软链目录建链接应被拦截")
		}
		if os.Getenv("CI") == "" && runtime.GOOS == "windows" && errors.Is(err, syscall.Errno(1314)) {
			t.Skip("当前 Windows 环境无建符号链接权限：" + err.Error())
		}
		if !strings.Contains(err.Error(), "符号链接") {
			t.Fatalf("应报经过非普通目录（符号链接）：%v", err)
		}
		if _, statErr := os.Stat(dest); !os.IsNotExist(statErr) {
			t.Fatalf("失败后 dest 应已清理：%v", statErr)
		}
	})

	// 3. 硬链指向软链：必须拒绝并回滚
	t.Run("硬链指向软链拒绝", func(t *testing.T) {
		raw, _ := makeTarGzBytes(t, true,
			tarFixtureEntry{name: "jdk/bin/java", body: "x"},
			tarFixtureEntry{name: "jdk/bin/sym", typ: tar.TypeSymlink, linkname: "java"},
			tarFixtureEntry{name: "jdk/bin/hard", typ: tar.TypeLink, linkname: "jdk/bin/sym"},
		)
		dest := filepath.Join(t.TempDir(), "java-21")
		if err := extractTarGz(writeTempTarGz(t, raw), dest); err == nil {
			t.Fatal("硬链指向软链（或Windows无权限建软链）均应失败回滚")
		}
		if _, err := os.Stat(dest); !os.IsNotExist(err) {
			t.Fatalf("失败后 dest 应已清理：%v", err)
		}
	})
}

func TestExtractTarGzLimitsCRCAndDiskRollback(t *testing.T) {
	t.Run("条数与体积上限", func(t *testing.T) {
		raw, _ := makeTarGzBytes(t, true,
			tarFixtureEntry{name: "jdk/a", body: strings.Repeat("x", 100)},
			tarFixtureEntry{name: "jdk/b", body: strings.Repeat("y", 100)},
		)
		p := writeTempTarGz(t, raw)

		oldEntries := tarMaxEntries
		tarMaxEntries = 1
		if err := extractTarGz(p, filepath.Join(t.TempDir(), "d1")); err == nil {
			t.Fatal("超过条目数上限应拒绝")
		}
		tarMaxEntries = oldEntries

		oldTotal := tarMaxTotalBytes
		tarMaxTotalBytes = 150
		if err := extractTarGz(p, filepath.Join(t.TempDir(), "d2")); err == nil {
			t.Fatal("超过总字节上限应拒绝")
		}
		tarMaxTotalBytes = oldTotal

		oldFile := tarMaxFileBytes
		tarMaxFileBytes = 50
		if err := extractTarGz(p, filepath.Join(t.TempDir(), "d3")); err == nil {
			t.Fatal("超过单文件上限应拒绝")
		}
		tarMaxFileBytes = oldFile
	})

	t.Run("CRC损坏与截断回滚", func(t *testing.T) {
		body := strings.Repeat("损坏测试内容0123456789", 64)
		raw, _ := makeTarGzBytes(t, false,
			tarFixtureEntry{name: "jdk/bin/java", body: "java-first"},
			tarFixtureEntry{name: "jdk/lib/modules", body: body},
		)
		idx := bytes.Index(raw, []byte(body))
		if idx < 0 {
			t.Fatal("未找到未压缩数据段")
		}
		corrupted := append([]byte(nil), raw...)
		corrupted[idx+len(body)/2] ^= 0xff
		dest := filepath.Join(t.TempDir(), "java-21")
		if err := extractTarGz(writeTempTarGz(t, corrupted), dest); err == nil {
			t.Fatal("CRC 损坏应报错")
		}
		if _, err := os.Stat(dest); !os.IsNotExist(err) {
			t.Fatalf("CRC 失败后不应残留目录：%v", err)
		}

		// 截断包同样不留目录
		dest2 := filepath.Join(t.TempDir(), "java-21-trunc")
		if err := extractTarGz(writeTempTarGz(t, raw[:len(raw)-16]), dest2); err == nil {
			t.Fatal("截断 tar.gz 应报错")
		}
		if _, err := os.Stat(dest2); !os.IsNotExist(err) {
			t.Fatalf("截断失败后不应残留目录：%v", err)
		}
	})

	t.Run("盘满回滚与取消回滚", func(t *testing.T) {
		raw, _ := makeTarGzBytes(t, true,
			tarFixtureEntry{name: "jdk/bin/java", body: strings.Repeat("j", 4096)},
			tarFixtureEntry{name: "jdk/lib/modules", body: strings.Repeat("m", 4096)},
		)
		p := writeTempTarGz(t, raw)
		dest := filepath.Join(t.TempDir(), "java-21")
		touch(t, filepath.Join(dest, "old.txt"))

		calls := 0
		extractDiskFree = func(string) (int64, error) {
			calls++
			if calls <= 3 {
				return 10 << 30, nil
			}
			return 1 << 20, nil
		}
		t.Cleanup(func() { extractDiskFree = nil })

		var space *diskguard.NoSpace
		if err := extractTarGz(p, dest); !errors.As(err, &space) {
			t.Fatalf("盘满应报 NoSpace：%v", err)
		}
		if _, err := os.Stat(dest); !os.IsNotExist(err) {
			t.Fatalf("盘满回滚后不应残留半截 bin/java：%v", err)
		}

		// 排队等待时取消不动原有目录
		extractDiskFree = func(string) (int64, error) { return 10 << 30, nil }
		touch(t, filepath.Join(dest, "keep.txt"))
		busy, err := diskguard.Acquire(context.Background(), dest, diskguard.Options{Query: extractDiskFree})
		if err != nil {
			t.Fatal(err)
		}
		defer busy.Close()

		var logs []string
		waiting := make(chan struct{}, 1)
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan error, 1)
		go func() {
			done <- extractTarGzCtx(ctx, p, dest, func(f string, a ...any) {
				logs = append(logs, fmt.Sprintf(f, a...))
				select {
				case waiting <- struct{}{}:
				default:
				}
			})
		}()
		select {
		case <-waiting:
		case err := <-done:
			t.Fatalf("排队中不应提前返回：%v", err)
		case <-time.After(10 * time.Second):
			t.Fatal("等待超时")
		}
		cancel()
		if err := <-done; !errors.Is(err, context.Canceled) {
			t.Fatalf("取消应返回 context.Canceled：%v", err)
		}
		if _, err := os.Stat(filepath.Join(dest, "keep.txt")); err != nil {
			t.Fatalf("排队被取消时原有文件不应动：%v", err)
		}
		if len(logs) == 0 || !strings.Contains(logs[0], "等它做完再解压 Java") {
			t.Fatalf("等待日志不对：%v", logs)
		}
	})
}

func TestLinuxTUNAAndAdoptiumArm64AndAmd64(t *testing.T) {
	for _, tc := range []struct {
		arch        string
		adoptArch   string
		archiveName string
		major       int
	}{
		{"amd64", "x64", "OpenJDK21U-jre_x64_linux_hotspot_21.0.13.1_2.tar.gz", 21},
		{"arm64", "aarch64", "OpenJDK21U-jre_aarch64_linux_hotspot_21.0.13.1_2.tar.gz", 21},
	} {
		t.Run("TUNA_"+tc.arch, func(t *testing.T) {
			useJavaPlatform(t, "linux", tc.arch)
			runtimesIn(t)
			oldCache, oldBase := app.CacheDir, app.Base
			app.CacheDir = filepath.Join(t.TempDir(), "cache")
			app.Base = t.TempDir()
			oldMin := javaMinZipSize
			javaMinZipSize = 64
			t.Cleanup(func() {
				_, _ = app.UpdateConfig(func(c *app.Config) error { c.Source = "auto"; return nil })
				app.CacheDir, app.Base, javaMinZipSize = oldCache, oldBase, oldMin
			})

			raw, sha := makeLinuxJRETargz(t, tc.arch)
			dirPath := fmt.Sprintf("/%d/jre/%s/linux/", tc.major, tc.adoptArch)

			var gotTUNAQuery, gotAdoptQuery string
			tunaSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case dirPath:
					gotTUNAQuery = r.URL.Path
					_, _ = w.Write([]byte(`<a href="` + tc.archiveName + `">pkg</a>`))
				case dirPath + tc.archiveName:
					_, _ = w.Write(raw)
				default:
					http.NotFound(w, r)
				}
			}))
			defer tunaSrv.Close()

			adoptSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if strings.HasPrefix(r.URL.Path, "/latest/") {
					gotAdoptQuery = r.URL.RawQuery
					_ = json.NewEncoder(w).Encode([]map[string]any{{
						"binary": map[string]any{
							"package": map[string]any{
								"name":     tc.archiveName,
								"checksum": sha,
								"link":     tunaSrv.URL + dirPath + tc.archiveName,
							},
						},
					}})
					return
				}
				_ = json.NewEncoder(w).Encode([]any{})
			}))
			defer adoptSrv.Close()

			oldTUNA, oldAdopt := tunaAdoptiumBase, adoptiumAPIBase
			tunaAdoptiumBase, adoptiumAPIBase = tunaSrv.URL, adoptSrv.URL
			t.Cleanup(func() { tunaAdoptiumBase, adoptiumAPIBase = oldTUNA, oldAdopt })

			exe, err := Ensure(context.Background(), tc.major, func(string, ...any) {}, nil)
			if err != nil {
				t.Fatalf("Linux %s Ensure 失败：%v", tc.arch, err)
			}
			if gotTUNAQuery != dirPath {
				t.Fatalf("TUNA 路径 = %q, want %q", gotTUNAQuery, dirPath)
			}
			if !strings.Contains(gotAdoptQuery, "os=linux") || !strings.Contains(gotAdoptQuery, "architecture="+tc.adoptArch) {
				t.Fatalf("Adoptium 查询参数不对：%q", gotAdoptQuery)
			}
			if filepath.Base(exe) != "java" {
				t.Fatalf("Linux Exe 应为 java，实际：%s", exe)
			}
			if b, err := os.ReadFile(exe); err != nil || string(b) != "elf-"+tc.arch {
				t.Fatalf("解压出的 bin/java 内容不对：%v %q", err, b)
			}
			if runtime.GOOS != "windows" {
				st, err := os.Stat(exe)
				if err != nil || st.Mode().Perm()&0o111 == 0 {
					t.Fatalf("Linux 解压出的 bin/java 应有执行权限：%v", err)
				}
			}

			// OfficialOnly 直接走 Adoptium 官方源并验证解包 .tar.gz
			_ = os.RemoveAll(app.CacheDir)
			_ = os.RemoveAll(app.RuntimesDir)
			_, _ = app.UpdateConfig(func(c *app.Config) error { c.Source = "official"; return nil })
			gotTUNAQuery = ""
			exe2, err := Ensure(context.Background(), tc.major, func(string, ...any) {}, nil)
			if err != nil {
				t.Fatalf("Linux %s OfficialOnly Ensure 失败：%v", tc.arch, err)
			}
			if gotTUNAQuery != "" {
				t.Fatalf("OfficialOnly 不应访问清华镜像，却访问了 %q", gotTUNAQuery)
			}
			if b, err := os.ReadFile(exe2); err != nil || string(b) != "elf-"+tc.arch {
				t.Fatalf("OfficialOnly 解压出的 bin/java 内容不对：%v %q", err, b)
			}

			// Adoptium 无对应资产时报错应准确反映平台名（Linux x86_64 / Linux ARM64），不报 Windows 64 位
			emptyAdoptSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_ = json.NewEncoder(w).Encode([]any{})
			}))
			adoptiumAPIBase = emptyAdoptSrv.URL
			err = fromAdoptiumTo(context.Background(), tc.major, t.TempDir(), func(string, ...any) {}, nil)
			emptyAdoptSrv.Close()
			wantLabel := "Linux x86_64"
			if tc.arch == "arm64" {
				wantLabel = "Linux ARM64"
			}
			if err == nil || !strings.Contains(err.Error(), wantLabel) || strings.Contains(err.Error(), "Windows 64 位") {
				t.Fatalf("Adoptium 找不到包时的平台描述不对：%v (want %s)", err, wantLabel)
			}
		})
	}
}

func TestLinuxArm64MojangRefusedExplicitlyAndUnsupportedArch(t *testing.T) {
	t.Run("linux_arm64_拒绝Mojang不回退x64", func(t *testing.T) {
		dltest.FastRetry(t)
		useJavaPlatform(t, "linux", "arm64")
		sourcesIn(t, "auto")
		dials := offlineNet(t)

		var mu sync.Mutex
		var logs []string
		logf := func(f string, a ...any) {
			mu.Lock()
			logs = append(logs, fmt.Sprintf(f, a...))
			mu.Unlock()
		}

		if err := fromMojangTo(context.Background(), 21, Dir(21), logf, nil); err == nil || !strings.Contains(err.Error(), "Linux ARM64") {
			t.Fatalf("linux/arm64 应明确报错不支持 Mojang：%v", err)
		}
		if n := dials.count("launchermeta.mojang.com"); n != 0 {
			t.Fatalf("linux/arm64 不应去请求 Mojang all.json，实际拨号 %d 次", n)
		}

		// Ensure 全失败时日志也不应误导说「切换 Mojang 官方运行时」
		oldTUNA, oldAdopt, oldWait := tunaAdoptiumBase, adoptiumAPIBase, adoptiumIndexWait
		tunaAdoptiumBase, adoptiumAPIBase, adoptiumIndexWait = "https://tuna.example/Adoptium", "https://api.adoptium.example/v3/assets", 100*time.Millisecond
		t.Cleanup(func() { tunaAdoptiumBase, adoptiumAPIBase, adoptiumIndexWait = oldTUNA, oldAdopt, oldWait })

		_, err := Ensure(context.Background(), 21, logf, nil)
		if err == nil || !strings.Contains(err.Error(), "Linux ARM64") {
			t.Fatalf("Ensure 失败信息应包含 Mojang 不支持 Linux ARM64：%v", err)
		}
		allLogs := strings.Join(logs, "\n")
		if strings.Contains(allLogs, "改用 Mojang") || strings.Contains(allLogs, "切换 Mojang") {
			t.Fatalf("linux/arm64 无 Mojang 源，日志不应误导切换 Mojang：\n%s", allLogs)
		}
	})

	t.Run("不支持的架构直接拒绝不请求错误包", func(t *testing.T) {
		useJavaPlatform(t, "linux", "386")
		if err := fromTUNATo(context.Background(), 21, t.TempDir(), func(string, ...any) {}, nil); err == nil {
			t.Fatal("linux/386 TUNA 应拒绝")
		}
		if err := fromAdoptiumTo(context.Background(), 21, t.TempDir(), func(string, ...any) {}, nil); err == nil {
			t.Fatal("linux/386 Adoptium 应拒绝")
		}
		if err := fromMojangTo(context.Background(), 21, t.TempDir(), func(string, ...any) {}, nil); err == nil {
			t.Fatal("linux/386 Mojang 应拒绝")
		}
	})
}

func TestLinuxAmd64MojangManifestFilesLinksAndSecurity(t *testing.T) {
	useJavaPlatform(t, "linux", "amd64")
	runtimesIn(t)

	javaBody := []byte("#!/bin/sh\necho java\n")
	helperBody := []byte("helper")
	licenseBody := []byte("license-text")
	sha1Hex := func(b []byte) string {
		s := sha1.Sum(b)
		return hex.EncodeToString(s[:])
	}

	var srvURL string
	var manifestFiles map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/all.json":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"linux": map[string]any{
					"java-runtime-delta": []map[string]any{{
						"manifest": map[string]any{"url": srvURL + "/manifest.json"},
						"version":  map[string]any{"name": "21.0.3"},
					}},
				},
			})
		case "/manifest.json":
			_ = json.NewEncoder(w).Encode(map[string]any{"files": manifestFiles})
		case "/files/java":
			_, _ = w.Write(javaBody)
		case "/files/jspawnhelper":
			_, _ = w.Write(helperBody)
		case "/files/LICENSE":
			_, _ = w.Write(licenseBody)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	srvURL = srv.URL

	oldAll := mojangRuntimeAll
	mojangRuntimeAll = srv.URL + "/all.json"
	t.Cleanup(func() { mojangRuntimeAll = oldAll })

	oldDL := dl.Client
	dl.Client = srv.Client()
	t.Cleanup(func() { dl.Client = oldDL })

	// 1. 越界 link / 非法路径在落盘前必须拒绝
	for _, bad := range []struct {
		name  string
		files map[string]any
	}{
		{
			name: "link_outside_dest",
			files: map[string]any{
				"legal/java.compiler/LICENSE": map[string]any{"type": "link", "target": "../../../outside"},
			},
		},
		{
			name: "link_abs",
			files: map[string]any{
				"legal/java.compiler/LICENSE": map[string]any{"type": "link", "target": "/etc/passwd"},
			},
		},
		{
			name: "rel_traversal",
			files: map[string]any{
				"../evil": map[string]any{"type": "directory"},
			},
		},
	} {
		t.Run(bad.name, func(t *testing.T) {
			manifestFiles = bad.files
			dest := filepath.Join(t.TempDir(), "java-21")
			if err := fromMojangTo(context.Background(), 21, dest, func(string, ...any) {}, nil); err == nil {
				t.Fatalf("%s 应拒绝", bad.name)
			}
			if _, err := os.Stat(dest); !os.IsNotExist(err) {
				t.Fatalf("%s 校验失败前不应创建 dest：%v", bad.name, err)
			}
		})
	}

	// 2. 正常目录、可执行文件（executable / bin / jspawnhelper）下载落盘
	manifestFiles = map[string]any{
		"legal":            map[string]any{"type": "directory"},
		"legal/java.base":  map[string]any{"type": "directory"},
		"bin/java":         map[string]any{"type": "file", "executable": true, "downloads": map[string]any{"raw": map[string]any{"url": srv.URL + "/files/java", "sha1": sha1Hex(javaBody), "size": len(javaBody)}}},
		"lib/jspawnhelper": map[string]any{"type": "file", "executable": false, "downloads": map[string]any{"raw": map[string]any{"url": srv.URL + "/files/jspawnhelper", "sha1": sha1Hex(helperBody), "size": len(helperBody)}}},
		"legal/java.base/LICENSE": map[string]any{
			"type":      "file",
			"downloads": map[string]any{"raw": map[string]any{"url": srv.URL + "/files/LICENSE", "sha1": sha1Hex(licenseBody), "size": len(licenseBody)}},
		},
	}
	dest := filepath.Join(t.TempDir(), "java-21")
	if err := fromMojangTo(context.Background(), 21, dest, func(string, ...any) {}, nil); err != nil {
		t.Fatalf("linux/amd64 Mojang 目录与文件下载失败：%v", err)
	}
	if b, err := os.ReadFile(filepath.Join(dest, "bin", "java")); err != nil || string(b) != string(javaBody) {
		t.Fatalf("bin/java 内容不对：%v", err)
	}
	if runtime.GOOS != "windows" {
		for _, execRel := range []string{"bin/java", "lib/jspawnhelper"} {
			st, err := os.Stat(filepath.Join(dest, filepath.FromSlash(execRel)))
			if err != nil || st.Mode().Perm()&0o111 != 0o111 {
				t.Fatalf("%s 应设可执行权限：%v", execRel, err)
			}
		}
	}

	// 3. 含合法内部 link 的 Mojang 清单
	manifestFiles["legal/java.compiler/LICENSE"] = map[string]any{
		"type":   "link",
		"target": "../java.base/LICENSE",
	}
	destLink := filepath.Join(t.TempDir(), "java-21-link")
	err := fromMojangTo(context.Background(), 21, destLink, func(string, ...any) {}, nil)
	if err != nil {
		if os.Getenv("CI") == "" && runtime.GOOS == "windows" && errors.Is(err, syscall.Errno(1314)) {
			t.Skip("当前 Windows 环境无建符号链接权限：" + err.Error())
		}
		t.Fatalf("合法 Mojang link 落盘失败：%v", err)
	}
	lp := filepath.Join(destLink, "legal", "java.compiler", "LICENSE")
	if st, err := os.Lstat(lp); err != nil || st.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("应建出符号链接：%v %v", st, err)
	}
}

func TestExtractTarGzBlocksSymlinkHopBounceCycleAndDuplicateEntries(t *testing.T) {
	cases := []struct {
		name     string
		destName string
		entries  []tarFixtureEntry
	}{
		{
			name: "多跳软链放大逃逸",
			entries: []tarFixtureEntry{
				{name: "jdk/d1/d2/s1", typ: tar.TypeSymlink, linkname: ".."},
				{name: "jdk/escape", typ: tar.TypeSymlink, linkname: "d1/d2/s1/../../outside_secret"},
			},
		},
		{
			name: "悬空多跳软链逃逸",
			entries: []tarFixtureEntry{
				{name: "jdk/d1/d2/s1", typ: tar.TypeSymlink, linkname: ".."},
				{name: "jdk/escape", typ: tar.TypeSymlink, linkname: "d1/d2/s1/../../nonexistent/x"},
			},
		},
		{
			name:     "父目录借名折返重命名逃逸",
			destName: ".java-21-redownload",
			entries: []tarFixtureEntry{
				{name: "jdk/bin/java", body: "ok"},
				{name: "jdk/bin/bounce", typ: tar.TypeSymlink, linkname: "../../.java-21-redownload/target_outside"},
			},
		},
		{
			name: "指向根目录软链",
			entries: []tarFixtureEntry{
				{name: "jdk/bin/java", body: "ok"},
				{name: "jdk/bin/root", typ: tar.TypeSymlink, linkname: ".."},
			},
		},
		{
			name: "点路径指向根目录软链",
			entries: []tarFixtureEntry{
				{name: "jdk/bin/java", body: "ok"},
				{name: "jdk/dot", typ: tar.TypeSymlink, linkname: "."},
			},
		},
		{
			name: "互相循环软链",
			entries: []tarFixtureEntry{
				{name: "jdk/a", typ: tar.TypeSymlink, linkname: "b"},
				{name: "jdk/b", typ: tar.TypeSymlink, linkname: "a"},
			},
		},
		{
			name: "自循环软链",
			entries: []tarFixtureEntry{
				{name: "jdk/a", typ: tar.TypeSymlink, linkname: "a"},
			},
		},
		{
			name: "间接目录循环软链",
			entries: []tarFixtureEntry{
				{name: "jdk/d/s", typ: tar.TypeSymlink, linkname: ".."},
				{name: "jdk/d/loop", typ: tar.TypeSymlink, linkname: "s/d/loop"},
			},
		},
		{
			name: "先软链后普通文件同名乱序覆盖",
			entries: []tarFixtureEntry{
				{name: "jdk/bin/dummy", body: "WRONG_DUMMY", mode: 0o644},
				{name: "jdk/bin/java", typ: tar.TypeSymlink, linkname: "dummy"},
				{name: "jdk/bin/java", body: "REAL_JAVA_BIN", mode: 0o755},
			},
		},
		{
			name: "先普通文件后软链同名覆盖",
			entries: []tarFixtureEntry{
				{name: "jdk/bin/dummy", body: "WRONG_DUMMY", mode: 0o644},
				{name: "jdk/bin/java", body: "REAL_JAVA_BIN", mode: 0o755},
				{name: "jdk/bin/java", typ: tar.TypeSymlink, linkname: "dummy"},
			},
		},
		{
			name: "重复普通文件条目",
			entries: []tarFixtureEntry{
				{name: "jdk/bin/java", body: "first", mode: 0o755},
				{name: "jdk/bin/java", body: "second", mode: 0o644},
			},
		},
		{
			name: "目录与软链同名冲突",
			entries: []tarFixtureEntry{
				{name: "jdk/real/f", body: "ok"},
				{name: "jdk/sub", typ: tar.TypeDir},
				{name: "jdk/sub", typ: tar.TypeSymlink, linkname: "real"},
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			raw, _ := makeTarGzBytes(t, true, tc.entries...)
			destName := tc.destName
			if destName == "" {
				destName = "java-21"
			}
			dest := filepath.Join(t.TempDir(), destName)
			keep := filepath.Join(dest, "keep.txt")
			touch(t, keep)
			if err := extractTarGz(writeTempTarGz(t, raw), dest); err == nil {
				t.Fatalf("%s 应被拦截", tc.name)
			}
			if b, err := os.ReadFile(keep); err != nil || string(b) != "x" {
				t.Fatalf("%s 预检拒绝前不应碰原有 dest 目录：%v %q", tc.name, err, b)
			}
		})
	}

	// 重复目录头应幂等放行
	t.Run("重复目录头幂等放行", func(t *testing.T) {
		raw, _ := makeTarGzBytes(t, true,
			tarFixtureEntry{name: "jdk/", typ: tar.TypeDir},
			tarFixtureEntry{name: "jdk/bin/", typ: tar.TypeDir},
			tarFixtureEntry{name: "jdk/bin", typ: tar.TypeDir},
			tarFixtureEntry{name: "jdk/bin/java", body: "ok", mode: 0o755},
		)
		dest := filepath.Join(t.TempDir(), "java-dupdir")
		if err := extractTarGz(writeTempTarGz(t, raw), dest); err != nil {
			t.Fatalf("重复普通目录头不应误杀：%v", err)
		}
		if b, err := os.ReadFile(filepath.Join(dest, "bin", "java")); err != nil || string(b) != "ok" {
			t.Fatalf("解压结果不对：%v %q", err, b)
		}
	})

	// 仍在 dest 内的合法多跳软链应放行
	t.Run("合法内部多跳软链放行", func(t *testing.T) {
		raw, _ := makeTarGzBytes(t, true,
			tarFixtureEntry{name: "jdk/d1/ok.txt", body: "SAFE"},
			tarFixtureEntry{name: "jdk/d1/d2/s1", typ: tar.TypeSymlink, linkname: ".."},
			tarFixtureEntry{name: "jdk/good", typ: tar.TypeSymlink, linkname: "d1/d2/s1/ok.txt"},
		)
		dest := filepath.Join(t.TempDir(), "java-multihop-ok")
		err := extractTarGz(writeTempTarGz(t, raw), dest)
		if err != nil {
			if os.Getenv("CI") == "" && runtime.GOOS == "windows" && errors.Is(err, syscall.Errno(1314)) {
				t.Skip("当前 Windows 环境无建符号链接权限：" + err.Error())
			}
			t.Fatalf("合法内部多跳软链应放行：%v", err)
		}
		if b, err := os.ReadFile(filepath.Join(dest, "good")); err != nil || string(b) != "SAFE" {
			t.Fatalf("多跳软链读取失败：%v %q", err, b)
		}
	})
}

func TestMojangManifestSymlinkGraphDuplicatesAndCleanup(t *testing.T) {
	useJavaPlatform(t, "linux", "amd64")
	runtimesIn(t)

	javaBody := []byte("#!/bin/sh\necho java\n")
	sha1Hex := func(b []byte) string {
		s := sha1.Sum(b)
		return hex.EncodeToString(s[:])
	}

	var srvURL string
	var manifestFiles map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/all.json":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"linux": map[string]any{
					"java-runtime-delta": []map[string]any{{
						"manifest": map[string]any{"url": srvURL + "/manifest.json"},
						"version":  map[string]any{"name": "21.0.3"},
					}},
				},
			})
		case "/manifest.json":
			_ = json.NewEncoder(w).Encode(map[string]any{"files": manifestFiles})
		case "/files/java":
			_, _ = w.Write(javaBody)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	srvURL = srv.URL

	oldAll := mojangRuntimeAll
	mojangRuntimeAll = srv.URL + "/all.json"
	t.Cleanup(func() { mojangRuntimeAll = oldAll })

	oldDL := dl.Client
	dl.Client = srv.Client()
	t.Cleanup(func() { dl.Client = oldDL })

	fileEntry := func(urlPath string) map[string]any {
		return map[string]any{
			"type":       "file",
			"executable": true,
			"downloads": map[string]any{
				"raw": map[string]any{
					"url":  srv.URL + urlPath,
					"sha1": sha1Hex(javaBody),
					"size": len(javaBody),
				},
			},
		}
	}

	// 1. 多跳逃逸、父目录折返、循环软链、斜杠别名重复键与软链父目录冲突均须在触碰 dest 前拦截
	for _, tc := range []struct {
		name     string
		destName string
		files    map[string]any
	}{
		{
			name: "多跳软链逃逸",
			files: map[string]any{
				"d1/d2/s1": map[string]any{"type": "link", "target": ".."},
				"escape":   map[string]any{"type": "link", "target": "d1/d2/s1/../../outside_secret"},
			},
		},
		{
			name: "悬空多跳软链逃逸",
			files: map[string]any{
				"d1/d2/s1": map[string]any{"type": "link", "target": ".."},
				"escape":   map[string]any{"type": "link", "target": "d1/d2/s1/../../nonexistent/x"},
			},
		},
		{
			name:     "父目录借名折返逃逸",
			destName: ".java-21-redownload",
			files: map[string]any{
				"bin/bounce": map[string]any{"type": "link", "target": "../../.java-21-redownload/target_outside"},
			},
		},
		{
			name: "循环软链",
			files: map[string]any{
				"a": map[string]any{"type": "link", "target": "b"},
				"b": map[string]any{"type": "link", "target": "a"},
			},
		},
		{
			name: "斜杠别名重复文件键",
			files: map[string]any{
				"bin/java":  fileEntry("/files/java"),
				"bin/java/": fileEntry("/files/java"),
			},
		},
		{
			name: "斜杠别名文件与软链冲突",
			files: map[string]any{
				"bin/java":  fileEntry("/files/java"),
				"bin/java/": map[string]any{"type": "link", "target": "../other"},
			},
		},
		{
			name: "软链父目录与子文件冲突",
			files: map[string]any{
				"sub":     map[string]any{"type": "link", "target": "real"},
				"sub/pwn": fileEntry("/files/java"),
			},
		},
		{
			name: "清单路径含控制字符",
			files: map[string]any{
				"bin/bad\nname": fileEntry("/files/java"),
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			manifestFiles = tc.files
			destName := tc.destName
			if destName == "" {
				destName = "java-21"
			}
			dest := filepath.Join(t.TempDir(), destName)
			if err := fromMojangTo(context.Background(), 21, dest, func(string, ...any) {}, nil); err == nil {
				t.Fatalf("%s 应被拦截", tc.name)
			}
			if _, err := os.Stat(dest); !os.IsNotExist(err) {
				t.Fatalf("%s 预检拒绝前不应创建 dest：%v", tc.name, err)
			}
		})
	}

	// 2. 落盘前先清空旧残留文件与旧软链，不让新软链借旧残留跳出
	t.Run("落盘前清理残留旧目录", func(t *testing.T) {
		dest := filepath.Join(t.TempDir(), "java-21-clean")
		stale := filepath.Join(dest, "stale.txt")
		touch(t, stale)
		if err := os.MkdirAll(filepath.Join(dest, "d1", "d2"), 0o755); err != nil {
			t.Fatal(err)
		}
		// 若本机允许建软链，再额外埋一条旧软链验证会被清除
		_ = os.Symlink("..", filepath.Join(dest, "d1", "d2", "s1"))

		manifestFiles = map[string]any{
			"bin/java": fileEntry("/files/java"),
		}
		if err := fromMojangTo(context.Background(), 21, dest, func(string, ...any) {}, nil); err != nil {
			t.Fatalf("正常清单应成功：%v", err)
		}
		if _, err := os.Lstat(stale); !os.IsNotExist(err) {
			t.Fatalf("残留旧文件应已清理：%v", err)
		}
		if _, err := os.Lstat(filepath.Join(dest, "d1", "d2", "s1")); !os.IsNotExist(err) {
			t.Fatalf("残留旧软链应已清理：%v", err)
		}
		if b, err := os.ReadFile(filepath.Join(dest, "bin", "java")); err != nil || string(b) != string(javaBody) {
			t.Fatalf("新下载的 bin/java 不对：%v %q", err, b)
		}
	})

	// 3. 中途下载失败应回滚清理半截产物
	t.Run("中途下载失败回滚半截目录", func(t *testing.T) {
		dltest.FastRetry(t)
		dest := filepath.Join(t.TempDir(), "java-21-partial")
		manifestFiles = map[string]any{
			"bin/java":   fileEntry("/files/java"),
			"lib/broken": fileEntry("/files/not-found"),
		}
		if err := fromMojangTo(context.Background(), 21, dest, func(string, ...any) {}, nil); err == nil {
			t.Fatal("缺少文件时应返回错误")
		}
		if _, err := os.Stat(dest); !os.IsNotExist(err) {
			t.Fatalf("中途失败后不应残留半截 dest 目录：%v", err)
		}
	})
}

func TestVerifyExtractedSymlinksOnDiskDetectsTamperedEscape(t *testing.T) {
	parent := t.TempDir()
	dest := filepath.Join(parent, "java-21")
	if err := os.MkdirAll(filepath.Join(dest, "d1", "d2"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(parent, "outside_secret"), []byte("SECRET"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("..", filepath.Join(dest, "d1", "d2", "s1")); err != nil {
		if os.Getenv("CI") == "" && runtime.GOOS == "windows" && errors.Is(err, syscall.Errno(1314)) {
			t.Skip("当前 Windows 环境无建符号链接权限：" + err.Error())
		}
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.FromSlash("d1/d2/s1/../../outside_secret"), filepath.Join(dest, "escape")); err != nil {
		t.Fatal(err)
	}
	if err := verifyExtractedSymlinksOnDisk("测试软链", dest); err == nil {
		t.Fatal("磁盘侧兜底校验应识别多跳逃逸软链")
	}
}
