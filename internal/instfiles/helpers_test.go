package instfiles

import (
	"archive/zip"
	"bytes"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"minedeck/internal/ops"
)

// 这一组用例（文件名不带 _windows 的）在各平台都能跑；目录联接、短文件名、大小写这些 Windows 上的东西放在 *_windows_test.go。

// knownBug 产品代码里已知的问题：用例照实写期望，平时跳过（t.Skip("BUG: …")），分支上的测试保持是绿的；
// 设环境变量 MINEDECK_RUN_BUGS=1 时照常跑，改完产品代码用它核对，核对过再删掉调用它的那一行。
func knownBug(t *testing.T, what string) {
	t.Helper()
	if os.Getenv("MINEDECK_RUN_BUGS") != "1" {
		t.Skip("BUG: " + what)
	}
}

// newServerDir 在临时目录里建一个服务器文件夹，按 files 放好文件：键是斜杠分隔的相对路径，以 / 结尾的建空文件夹。
func newServerDir(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "srv")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	put(t, dir, files)
	return dir
}

// put 在 dir 下按 files 放文件（规则同 newServerDir）。
func put(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for rel, body := range files {
		p := filepath.Join(dir, filepath.FromSlash(strings.TrimSuffix(rel, "/")))
		if strings.HasSuffix(rel, "/") {
			if err := os.MkdirAll(p, 0o755); err != nil {
				t.Fatal(err)
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// openSpace 开一个 Space，开不了就判失败。每一步都新开一个：规矩按开的那一刻盘上的样子判。
func openSpace(t *testing.T, dir string, running, lan bool) *Space {
	t.Helper()
	s, err := Open(dir, running, lan)
	if err != nil {
		t.Fatalf("开不了服务器文件夹：%v", err)
	}
	return s
}

// resolve 解析一个路径，解析不了就判失败。
func resolve(t *testing.T, s *Space, rel string) *Target {
	t.Helper()
	tg, err := s.Resolve(rel)
	if err != nil {
		t.Fatalf("解析 %q 失败：%v", rel, err)
	}
	return tg
}

// wantErr err 不是 nil、状态码是 code、话里有 sub。
func wantErr(t *testing.T, what string, err error, code int, sub string) {
	t.Helper()
	if err == nil {
		t.Fatalf("%s：应当被拒（%d，「%s」），实际成功了", what, code, sub)
	}
	if got := ops.CodeOf(err); got != code || !strings.Contains(err.Error(), sub) {
		t.Fatalf("%s：应当是 %d「%s」，实际 %d「%v」", what, code, sub, got, err)
	}
}

// exists p 在不在（不跟链接）。
func exists(p string) bool {
	_, err := os.Lstat(p)
	return err == nil
}

// readText 读一个文件的全部内容。
func readText(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// tree dir 里全部条目的相对路径（斜杠、排好序），不跟链接往里走。
func tree(t *testing.T, dir string) []string {
	t.Helper()
	var out []string
	_ = filepath.WalkDir(dir, func(p string, _ fs.DirEntry, err error) error {
		if err == nil && p != dir {
			rel, _ := filepath.Rel(dir, p)
			out = append(out, filepath.ToSlash(rel))
		}
		return nil
	})
	sort.Strings(out)
	return out
}

// stageLeft 文件管理的临时文件夹里还剩什么（临时文件夹本身不在时是空的）。
func stageLeft(t *testing.T, dir string) []string {
	t.Helper()
	return tree(t, filepath.Join(dir, filepath.FromSlash(StageDir)))
}

// steadyClock 把「最近删除」的批次时间换成每次加一秒的时钟，测试结束时换回去。
func steadyClock(t *testing.T) {
	t.Helper()
	var mu sync.Mutex
	now := time.Date(2026, 12, 16, 9, 0, 0, 0, time.Local)
	old := trashNow
	trashNow = func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		now = now.Add(time.Second)
		return now
	}
	t.Cleanup(func() { trashNow = old })
}

// setLimit 把一个上限临时调成 v，测试结束时换回去。
func setLimit[T int | int64](t *testing.T, p *T, v T) {
	t.Helper()
	old := *p
	*p = v
	t.Cleanup(func() { *p = old })
}

// partsOf 把几段（名字、内容）做成 Upload 要的 next：一段一段给，给完回 io.EOF。
func partsOf(kv ...string) func() (*Part, error) {
	k := 0
	return func() (*Part, error) {
		if k+1 >= len(kv) {
			return nil, io.EOF
		}
		p := &Part{Name: kv[k], Body: strings.NewReader(kv[k+1])}
		k += 2
		return p, nil
	}
}

// refusedNames 放不进来的那几项的名字，排好序。
func refusedNames(rs []Refused) []string {
	out := make([]string, 0, len(rs))
	for _, r := range rs {
		out = append(out, r.Name)
	}
	sort.Strings(out)
	return out
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// zipEntriesOf 一个 zip 里各条目的名字和内容（目录条目内容为空）。
func zipEntriesOf(t *testing.T, b []byte) map[string]string {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		t.Fatalf("读不了打出来的 zip：%v", err)
	}
	out := map[string]string{}
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, _ := io.ReadAll(rc)
		rc.Close()
		out[f.Name] = string(data)
	}
	return out
}
