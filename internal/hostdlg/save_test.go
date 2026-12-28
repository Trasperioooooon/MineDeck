package hostdlg

import (
	"errors"
	"sync"
	"testing"
)

func TestHasWindowAndSaveFile(t *testing.T) {
	origOwner := owner.Load()
	origNative := nativeSaver
	origFallback := fallbackSaver
	t.Cleanup(func() {
		owner.Store(origOwner)
		nativeSaver = origNative
		fallbackSaver = origFallback
	})

	SetOwner(0)
	if HasWindow() {
		t.Fatal("owner 为 0 时 HasWindow 应为 false")
	}
	SetOwner(0x1234)
	if !HasWindow() {
		t.Fatal("设置 owner 后 HasWindow 应为 true")
	}

	// 1. 原生对话框成功返回
	var gotOwner uintptr
	var gotTitle, gotDefault string
	nativeSaver = func(h uintptr, title, def string) (string, error) {
		gotOwner, gotTitle, gotDefault = h, title, def
		return `C:\out\srv-backup.zip`, nil
	}
	fallbackSaver = func(string, string) (string, error) {
		t.Fatal("原生成功时不应走 fallback")
		return "", nil
	}
	p, err := SaveFile("备份另存为", "srv-20261130.zip", nil)
	if err != nil || p != `C:\out\srv-backup.zip` {
		t.Fatalf("SaveFile = (%q, %v)", p, err)
	}
	if gotOwner != 0x1234 || gotTitle != "备份另存为" || gotDefault != "srv-20261130.zip" {
		t.Fatalf("参数传递不对: owner=%#x title=%q def=%q", gotOwner, gotTitle, gotDefault)
	}

	// 2. 用户取消
	nativeSaver = func(uintptr, string, string) (string, error) { return "", nil }
	if p, err := SaveFile("备份另存为", "a.zip", nil); err != nil || p != "" {
		t.Fatalf("取消应返回空路径且无错误，实际 (%q, %v)", p, err)
	}

	// 3. 原生失败回退 fallback
	nativeSaver = func(uintptr, string, string) (string, error) { return "", errors.New("com failed") }
	fallbackSaver = func(title, def string) (string, error) { return `C:\fallback\` + def, nil }
	if p, err := SaveFile("备份另存为", "b.zip", nil); err != nil || p != `C:\fallback\b.zip` {
		t.Fatalf("回退失败: (%q, %v)", p, err)
	}

	fallbackSaver = func(string, string) (string, error) { return "", errors.New("failed") }
	if _, err := SaveFile("另存为", "a.zip", nil); !errors.Is(err, ErrUnavailable) || err.Error() != "没能打开「另存为」窗口，请再试一次" {
		t.Errorf("保存对话框不可用时的类型或提示不符：%v", err)
	}

	// 4. 并发互斥返回 ErrBusy
	block := make(chan struct{})
	started := make(chan struct{})
	nativeSaver = func(uintptr, string, string) (string, error) {
		close(started)
		<-block
		return "", nil
	}
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		_, _ = SaveFile("1", "1.zip", nil)
	}()
	<-started
	if _, err := SaveFile("2", "2.zip", nil); !errors.Is(err, ErrBusy) || err.Error() != "「另存为」窗口已经开着了，先在那个窗口里选好，或者把它关掉" {
		t.Errorf("保存对话框正忙时的类型或提示不符：%v", err)
	}
	close(block)
	wg.Wait()
}
