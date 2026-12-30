package inst

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"minedeck/internal/atomicfile"
	"minedeck/internal/serverprops"
)

// server.properties 的保存：先写好临时文件，再一步改名盖掉原文件。任何时刻原位上都有一份完整的文件。
// 以前是先删原文件再改名，中间断电就没有配置文件了（2026-11-14 Codex 合并复审第 4 条）。
func TestPropsSaveNeverLeavesFileMissing(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "server.properties")
	if err := os.WriteFile(path, []byte("level-name=mymap\ndifficulty=easy\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	p, err := serverprops.LoadProps(path)
	if err != nil {
		t.Fatal(err)
	}
	p.Set("difficulty", "hard")

	// 新文件写好、还没换上去的那一刻：原文件还在，内容还是旧的
	var seen string
	atomicfile.Hook = func(string) {
		b, err := os.ReadFile(path)
		if err != nil {
			seen = "<没有了：" + err.Error() + ">"
			return
		}
		seen = string(b)
	}
	t.Cleanup(func() { atomicfile.Hook = nil })
	if err := p.Save(path); err != nil {
		t.Fatal(err)
	}
	atomicfile.Hook = nil
	if seen != "level-name=mymap\ndifficulty=easy\n" {
		t.Errorf("换上新文件之前，原位上应当还是完整的旧文件：%q", seen)
	}
	if b, _ := os.ReadFile(path); string(b) != "level-name=mymap\ndifficulty=hard\n" {
		t.Errorf("保存以后的内容：%q", b)
	}
	if left := tmpFiles(t, dir); len(left) != 0 {
		t.Errorf("保存以后不该留下临时文件：%v", left)
	}

	// 原文件是只读的：照样换得掉（以前靠先删，删的时候系统会去掉只读）
	if err := os.Chmod(path, 0o444); err != nil {
		t.Fatal(err)
	}
	p.Set("difficulty", "normal")
	if err := p.Save(path); err != nil {
		t.Fatalf("只读的原文件应当换得掉：%v", err)
	}
	if b, _ := os.ReadFile(path); !strings.Contains(string(b), "difficulty=normal") {
		t.Errorf("只读的原文件换完以后：%q", b)
	}
	// 文件夹里只该有这一个文件：以前扩展改名的名字后面没留空字符，新文件会被改名成「server.properties」加乱码留在这里（2026-11-16）
	if ents, _ := os.ReadDir(dir); len(ents) != 1 || ents[0].Name() != "server.properties" {
		names := []string{}
		for _, e := range ents {
			names = append(names, e.Name())
		}
		t.Errorf("只读的原文件换完以后文件夹里应只有 server.properties：%q", names)
	}

	// 原文件正被别的程序独占着：保存失败，原文件原样留着，不留临时文件
	unlock := lockExclusive(t, path)
	p.Set("difficulty", "peaceful")
	serr := p.Save(path)
	ferr := serverprops.ForceProp(path, "difficulty", "peaceful")
	unlock()
	if serr == nil || ferr == nil {
		t.Errorf("原文件被独占时保存应当报错：Save=%v ForceProp=%v", serr, ferr)
	}
	if b, _ := os.ReadFile(path); !strings.Contains(string(b), "difficulty=normal") || !strings.Contains(string(b), "level-name=mymap") {
		t.Errorf("保存失败以后原文件应当原样留着：%q", b)
	}
	if left := tmpFiles(t, dir); len(left) != 0 {
		t.Errorf("保存失败以后不该留下临时文件：%v", left)
	}
}

// tmpFiles dir 里名字以 .tmp 结尾的文件。
func tmpFiles(t *testing.T, dir string) []string {
	t.Helper()
	ents, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range ents {
		if strings.HasSuffix(e.Name(), ".tmp") {
			out = append(out, e.Name())
		}
	}
	return out
}

// 很多个请求同时各改一项：读、改、写是排着队做的，谁的改动都不会被别人盖掉。
func TestUpdatePropsKeepsEveryonesChange(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "server.properties")
	if err := os.WriteFile(path, []byte("level-name=mymap\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	const n = 40
	var wg sync.WaitGroup
	errs := make(chan error, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			key := fmt.Sprintf("key-%02d", i)
			if i%2 == 0 {
				errs <- UpdateProps(path, func(p *serverprops.Props) error { p.Set(key, "v"); return nil })
			} else {
				errs <- serverprops.ForceProp(path, key, "v") // 换地图改设置走的是它，和上面排同一个队
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("保存：%v", err)
		}
	}
	got := serverprops.JavaPropsOf(path)
	var missing []string
	for i := 0; i < n; i++ {
		if key := fmt.Sprintf("key-%02d", i); got[key] != "v" {
			missing = append(missing, key)
		}
	}
	if len(missing) > 0 || got["level-name"] != "mymap" {
		t.Errorf("有 %d 项改动被别人盖掉了：%v（level-name=%q）", len(missing), missing, got["level-name"])
	}
	// 回调报错就不存
	before, _ := os.ReadFile(path)
	if err := UpdateProps(path, func(p *serverprops.Props) error { p.Set("x", "y"); return os.ErrInvalid }); err == nil {
		t.Error("回调报错应当原样返回")
	}
	if after, _ := os.ReadFile(path); string(after) != string(before) {
		t.Error("回调报错时不该存")
	}
	if left := tmpFiles(t, dir); len(left) != 0 {
		t.Errorf("不该留下临时文件：%v", left)
	}
}

// 在第一次读完时暂停，另一次通过同文件的相对路径调用，必须排到完整读改写之后。
func TestUpdatePropsSerializesAliasesBeforeReading(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "server.properties")
	if err := os.WriteFile(path, []byte("level-name=world\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// 别名是同一个文件的相对写法。先把当前目录换到临时目录里再用相对名：
	// 上一版是从测试的当前目录算一条相对路径过去，临时目录和代码不在同一个盘时根本算不出来
	// （作者的电脑和 CI 都是这样），测试直接失败
	t.Chdir(dir)
	alias := "server.properties"
	loaded, proceed := make(chan struct{}), make(chan struct{})
	var once sync.Once
	resume := func() { once.Do(func() { close(proceed) }) }
	t.Cleanup(resume)
	a := make(chan error, 1)
	go func() {
		a <- UpdateProps(path, func(p *serverprops.Props) error { p.Set("first", "a"); close(loaded); <-proceed; return nil })
	}()
	select {
	case <-loaded:
	case <-time.After(5 * time.Second):
		t.Fatal("没有读到原文件")
	}
	b, started := make(chan error, 1), make(chan struct{})
	go func() { close(started); b <- serverprops.ForceProp(alias, "second", "b") }()
	<-started
	select {
	case err := <-b:
		t.Fatalf("另一路不应在第一次写回前结束: %v", err)
	case <-time.After(100 * time.Millisecond):
	}
	resume()
	if err := <-a; err != nil {
		t.Fatal(err)
	}
	if err := <-b; err != nil {
		t.Fatal(err)
	}
	p, err := serverprops.LoadProps(path)
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range map[string]string{"first": "a", "second": "b", "level-name": "world"} {
		if got, _ := p.Get(k); got != v {
			t.Errorf("%s=%q，应为%q", k, got, v)
		}
	}
}

func TestConfigKeyWaitCanCancelAndReclaimsLock(t *testing.T) {
	const key = "config|cancel-test"
	release := LockKey(key)
	ctx, cancel := context.WithCancel(context.Background())
	entered := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		close(entered)
		unlock, err := LockKeyContext(ctx, key)
		if unlock != nil {
			unlock()
		}
		done <- err
	}()
	<-entered
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("取消未停止锁等待")
	}
	release()
	release()
	fileLocks.Lock()
	_, exists := fileLocks.byKey[key]
	fileLocks.Unlock()
	if exists {
		t.Fatal("无人使用的锁未回收")
	}
	next := LockKey(key)
	next()
}

// UpdatePropsSavedContext 的 saved：存盘成功以后才调用，这时新内容已经在盘上、文件的锁还没有放开。
// fn 报错或者存盘失败时不调用：跟着这次保存走的记录（见 ops/catalog 的 rememberProps）不能把没存成的也记上。
func TestUpdatePropsSavedRunsAfterSaveInsideLock(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "server.properties")
	if err := os.WriteFile(path, []byte("motd=old\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	set := func(p *serverprops.Props) error { p.Set("motd", "new"); return nil }

	calls := 0
	err := UpdatePropsSavedContext(ctx, path, set, func() {
		calls++
		if b, _ := os.ReadFile(path); string(b) != "motd=new\n" {
			t.Errorf("调用 saved 时新内容应已在盘上：%q", b)
		}
		short, cancel := context.WithTimeout(ctx, 100*time.Millisecond)
		defer cancel()
		if release, err := atomicfile.LockPathContext(short, path); err == nil {
			release()
			t.Error("调用 saved 时文件的锁应当还占着")
		}
	})
	if err != nil || calls != 1 {
		t.Fatalf("存成了应调用一次 saved：%v，调用 %d 次", err, calls)
	}

	refuse := errors.New("不改")
	if err := UpdatePropsSavedContext(ctx, path, func(*serverprops.Props) error { return refuse }, func() { calls++ }); !errors.Is(err, refuse) || calls != 1 {
		t.Errorf("fn 报错时不存、也不调用 saved：%v，调用 %d 次", err, calls)
	}

	// 存不进去：文件夹不存在
	missing := filepath.Join(t.TempDir(), "no-such-folder", "server.properties")
	if err := UpdatePropsSavedContext(ctx, missing, set, func() { calls++ }); err == nil || calls != 1 {
		t.Errorf("存盘失败时不调用 saved：%v，调用 %d 次", err, calls)
	}
}
