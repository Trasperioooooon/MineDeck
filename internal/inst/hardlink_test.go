package inst

import (
	"archive/zip"
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"minedeck/internal/atomicfile"
	"minedeck/internal/diskguard"
	"minedeck/internal/serverprops"
	"minedeck/internal/tasks"
)

func TestInPlaceWriteRejectsHardlinkAndAtomicWriteBreaksIt(t *testing.T) {
	base := t.TempDir()
	outside := filepath.Join(base, "outside-secret.txt")
	const origOutside = `[{"name":"KeepOutside","uuid":"0000"}]`
	if err := os.WriteFile(outside, []byte(origOutside), 0o644); err != nil {
		t.Fatal(err)
	}

	srvDir := filepath.Join(base, "servers", "s1")
	if err := os.MkdirAll(srvDir, 0o755); err != nil {
		t.Fatal(err)
	}

	// 1. 原地写（writePlayerRaw / PlayerAction / writeFileNoHardlink）遇到硬链接时必须拒绝，且外面文件原封不动。
	whitelistPath := filepath.Join(srvDir, "whitelist.json")
	if err := os.Link(outside, whitelistPath); err != nil {
		t.Fatalf("建硬链接失败（请在允许建硬链接的环境运行）：%v", err)
	}
	m := newTestManagerWithInstance(t, "s1", srvDir)
	err := m.PlayerAction("s1", "whitelist-add", "Attacker")
	if err == nil || !errors.Is(err, ErrHardlinkEscape) {
		t.Fatalf("原地写硬链接文件应被 ErrHardlinkEscape 拒绝，实际 %v", err)
	}
	if b, rerr := os.ReadFile(outside); rerr != nil || string(b) != origOutside {
		t.Fatalf("外部文件被修改或丢失：%q %v", b, rerr)
	}

	// 2. 曾在 macOS 观察到同一个硬链接第一次解出外部的名字，紧接着再查又是内部的名字。
	// 分开验证跨目录时不改动外部文件，以及所有名字都在目录内时仍由硬链接检查明确拒绝。
	var zbuf bytes.Buffer
	zw := zip.NewWriter(&zbuf)
	fw, _ := zw.Create("world/level.dat")
	_, _ = fw.Write([]byte("new-world-data"))
	_ = zw.Close()
	zr, _ := zip.NewReader(bytes.NewReader(zbuf.Bytes()), int64(zbuf.Len()))
	t.Run("链接到还原目录外", func(t *testing.T) {
		checkRestoreHardlink(t, zr, filepath.Join(base, "restore-target"), outside, origOutside, true)
	})
	t.Run("硬链接的两个名字都在还原目录内", func(t *testing.T) {
		root := t.TempDir()
		inside := filepath.Join(root, "other.dat")
		if err := os.WriteFile(inside, []byte(origOutside), 0o644); err != nil {
			t.Fatal(err)
		}
		checkRestoreHardlink(t, zr, root, inside, origOutside, false)
	})

	// 3. 经替换写（UpdateProps → serverprops.Props.Save → atomicfile.Write）：放行、外面原样、里面独立成链接数 1 的新文件。
	propsPath := filepath.Join(srvDir, "server.properties")
	propsOut := filepath.Join(base, "outside-props.properties")
	if err := os.WriteFile(propsOut, []byte("server-port=25565\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(propsOut, propsPath); err != nil {
		t.Fatal(err)
	}
	if err := UpdateProps(propsPath, func(p *serverprops.Props) error {
		p.Set("server-port", "25599")
		return nil
	}); err != nil {
		t.Fatalf("原子替换硬链接上的 server.properties 失败：%v", err)
	}
	if b, rerr := os.ReadFile(propsOut); rerr != nil || string(b) != "server-port=25565\n" {
		t.Fatalf("外部属性文件不应被改动：%q %v", b, rerr)
	}
	f, err := os.Open(propsPath)
	if err != nil {
		t.Fatal(err)
	}
	n, herr := atomicfile.HardlinkCount(f)
	_ = f.Close()
	if herr != nil || n != 1 {
		t.Fatalf("替换后服务器里的文件应变成独立文件（链接数=1），got n=%d err=%v", n, herr)
	}
}

func checkRestoreHardlink(t *testing.T, zr *zip.Reader, root, original, want string, outside bool) {
	t.Helper()
	linked := filepath.Join(root, "world", "level.dat")
	if err := os.MkdirAll(filepath.Dir(linked), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(original, linked); err != nil {
		t.Fatal(err)
	}
	before, err := os.Stat(original)
	if err != nil {
		t.Fatal(err)
	}
	lease, err := diskguard.Acquire(t.Context(), root, diskguard.Options{AllowUnknown: true})
	if err != nil {
		t.Fatal(err)
	}
	defer lease.Close()
	err = unzipReaderTo(zr, root, lease)
	// 只有 macOS 的外部别名可能让落点检查先行拒绝。内部别名必须命中 ErrHardlinkEscape。
	const rejectedPath = "服务器文件夹里的「world/level.dat」指到了服务器文件夹外面，或者查不清实际在哪里，没有还原"
	if outside && runtime.GOOS == "darwin" && err != nil && err.Error() == rejectedPath {
		// 还原已被落点检查拒绝，再单独核对同一个目标的原地写入保护。
		var f *os.File
		f, err = openInPlaceNoHardlink(linked, 0o644)
		if f != nil {
			_ = f.Close()
			t.Error("硬链接不应得到可写文件句柄")
		}
	}
	if !errors.Is(err, ErrHardlinkEscape) {
		logHardlinkTarget(t, root, linked)
		t.Errorf("还原未按预期拒绝目标硬链接：%v", err)
	}
	for _, path := range []string{original, linked} {
		st, err := os.Stat(path)
		if err != nil || !os.SameFile(before, st) {
			t.Fatalf("还原拒绝后文件被替换或丢失：%s，%v", path, err)
		}
		if data, err := os.ReadFile(path); err != nil || string(data) != want {
			t.Fatalf("还原拒绝后内容发生变化：%s，%q，%v", path, data, err)
		}
	}
}

// logHardlinkTarget 在失败后记录现场。重新查询的路径可能和第一次得到的名字不同。
func logHardlinkTarget(t *testing.T, dir, file string) {
	t.Helper()
	root, err := RealPathStrict(dir)
	t.Logf("RealPathStrict(文件夹 %s) = %q，%v", dir, root, err)
	real, err := RealPathStrict(file)
	t.Logf("RealPathStrict(文件 %s) = %q，%v；InsideReal = %v", file, real, err, InsideReal(root, real))
	if f, err := os.Open(file); err == nil {
		defer f.Close()
		if n, err := atomicfile.HardlinkCount(f); err == nil {
			t.Logf("硬链接数 %d", n)
		}
	}
}

func newTestManagerWithInstance(t *testing.T, name, dir string) *Manager {
	t.Helper()
	m := &Manager{insts: map[string]*Instance{}, creating: map[string]bool{}, Tasks: tasks.NewManager()}
	inst := &Instance{
		Settings: Settings{Name: name, Core: "vanilla", MC: "1.20.4", XmxMB: 1024},
		Dir:      dir,
		Console:  newConsole(),
	}
	m.insts[name] = inst
	return m
}

// 接管已有服务器时补写 eula.txt（A11）：文件夹是现成的，eula.txt 要是服务器文件夹外某个文件的硬链接，不写、外面那份不动。
func TestAdoptEULARejectsHardlink(t *testing.T) {
	base := t.TempDir()
	dir := filepath.Join(base, "server")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(base, "outside-eula.txt")
	const keep = "eula=false\n"
	if err := os.WriteFile(outside, []byte(keep), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(outside, filepath.Join(dir, "eula.txt")); err != nil {
		t.Fatalf("建硬链接失败（要在允许建硬链接的盘上跑）：%v", err)
	}
	task, _ := tasks.NewManager().New("接管", adoptSteps)
	if err := ensureAdoptedEULA(task, dir, true); !errors.Is(err, ErrHardlinkEscape) {
		t.Fatalf("eula.txt 是硬链接时应拒绝写入，实际 %v", err)
	}
	if b, err := os.ReadFile(outside); err != nil || string(b) != keep {
		t.Fatalf("服务器文件夹外的文件被改了：%q %v", b, err)
	}
}

// 存 instance.json 先写 instance.json.tmp（A11）：上次留下的 .tmp 要是服务器文件夹外某个文件的硬链接，不写、外面那份不动。
func TestSaveInstanceLeftoverTmpHardlinkRejected(t *testing.T) {
	base := t.TempDir()
	dir := filepath.Join(base, "server")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(base, "outside.json")
	const keep = `{"keep":"outside"}`
	if err := os.WriteFile(outside, []byte(keep), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(outside, filepath.Join(dir, "instance.json.tmp")); err != nil {
		t.Fatalf("建硬链接失败（要在允许建硬链接的盘上跑）：%v", err)
	}
	m := newTestManagerWithInstance(t, "s1", dir)
	if err := m.saveInstance(m.insts["s1"]); !errors.Is(err, ErrHardlinkEscape) {
		t.Fatalf("instance.json.tmp 是硬链接时应拒绝写入，实际 %v", err)
	}
	if b, err := os.ReadFile(outside); err != nil || string(b) != keep {
		t.Fatalf("服务器文件夹外的文件被改了：%q %v", b, err)
	}
}
