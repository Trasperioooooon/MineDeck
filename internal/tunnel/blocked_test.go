package tunnel

import (
	"archive/zip"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"minedeck/internal/dl"
	"minedeck/internal/procutil"
)

// 被杀毒软件拦下（225、226）和 frpc 不见了，各自认得出来，说明里带着 frpc 的文件夹和下载缓存的文件夹（下载时在那里一样会被拦）；别的错误不认。
func TestFrpcBlockedHint(t *testing.T) {
	tempBase(t)
	dir := `C:\MineDeck\runtimes\frpc\openfrp`
	exe := filepath.Join(dir, "frpc_windows_amd64.exe")
	cases := []struct {
		name string
		err  error
		head string // 空串：不该认出来
	}{
		{"启动时被拦下", fmt.Errorf("frpc 启动失败: %w", &os.PathError{Op: "fork/exec", Path: exe, Err: errVirusInfected}), "frpc 被杀毒软件拦截"},
		{"拦下并删除", &os.PathError{Op: "open", Path: exe, Err: errVirusDeleted}, "frpc 被杀毒软件拦截"},
		{"下载时压缩包被拦下", fmt.Errorf("下载 OpenFrp frpc 失败: %w", fmt.Errorf("多次尝试后仍下载失败: %w",
			&os.LinkError{Op: "rename", Old: "openfrp-frpc.zip.part", New: "openfrp-frpc.zip", Err: errVirusInfected})), "frpc 被杀毒软件拦截"},
		{"解压后不见了", fmt.Errorf("解压出来的 frpc.exe：%w", errFrpcGone), "frpc 文件已消失，可能已被杀毒软件删除"},
		{"下载后临时文件消失", frpcFetchFailed("下载", dl.ErrPartGone, "手动放入"), blockedHeadGone},
		{"单纯的文件不存在不算", &os.PathError{Op: "open", Path: exe, Err: fs.ErrNotExist}, ""},
		{"别的错误不算", errors.New("dial tcp: i/o timeout"), ""},
	}
	// Windows 的说法（哪个系统上跑都按 windows 查一遍）
	for _, c := range cases {
		hint, ok := frpcBlockedHintFor("windows", c.err, dir)
		if c.head == "" {
			if ok {
				t.Fatalf("%s：不该认出来，得到 %q", c.name, hint)
			}
			continue
		}
		if !ok || !strings.HasPrefix(hint, c.head) || !strings.Contains(hint, "加入 Windows 安全中心排除项后重新启动隧道") ||
			!strings.HasSuffix(hint, "frpc 位于："+dir+"，下载缓存位于："+frpcCacheDir()) {
			t.Fatalf("%s：%q", c.name, hint)
		}
	}
	// Linux 和 Mac：不见了的那种不提杀毒软件和 Windows 安全中心，说重新启动会重新下载；列表照旧认得出（frpcBlocked）。认不出的照旧认不出
	for _, goos := range []string{"linux", "darwin"} {
		for _, c := range cases {
			hint, ok := frpcBlockedHintFor(goos, c.err, dir)
			switch {
			case c.head == "":
				if ok {
					t.Fatalf("%s %s：不该认出来，得到 %q", goos, c.name, hint)
				}
			case errors.Is(c.err, errFrpcGone):
				want := "frpc 文件已消失（可能被其他程序删除），重新启动隧道会重新下载；frpc 位于：" + dir
				if !ok || hint != want || !isFrpcBlockedMsg("启动失败："+hint) {
					t.Fatalf("%s %s：%q（列表认得出：%v）", goos, c.name, hint, isFrpcBlockedMsg(hint))
				}
			}
		}
	}
}

// frpc 的包、樱花的 exe 刚下到下载缓存里，放进 frpc 文件夹时却不见了：杀毒软件在下载完关文件时把它隔离了，
// 报的是「文件不存在」，不是 225、226。三家都经 extractFlat（OpenFrp、自建 frps）或 placeFile（樱花）放进去，
// 这一步算 frpc 不见了，卡片上给中文说明（Carbon 复审 7-3）；别的解压失败照旧。
func TestFrpcCacheGoneAfterDownload(t *testing.T) {
	tempBase(t)
	gone := func(what string, err error) {
		t.Helper()
		hint, ok := frpcBlockedHint(err, frpcDir("openfrp"))
		if !errors.Is(err, errFrpcGone) || !errors.Is(err, fs.ErrNotExist) || !ok || !strings.HasPrefix(hint, "frpc 文件已消失") {
			t.Fatalf("%s：应算 frpc 不见了（原文留着）：%v → %q", what, err, hint)
		}
	}
	_, err := natfrpInstall(procutil.NewConsole(), filepath.Join(frpcCacheDir(), "natfrp-0.51.0-sakura-12", "frpc_windows_amd64.exe"),
		frpcDir("natfrp"), "frpc_windows_amd64.exe", nil)
	gone("樱花的 exe", err)
	for _, pkg := range []string{"openfrp-OF_0.61.1_250101-frpc_windows_amd64.zip", "frp_0.61.1_linux_amd64.tar.gz"} {
		_, err := extractFlat(filepath.Join(frpcCacheDir(), pkg), frpcDir("openfrp"))
		gone(pkg, err)
	}
	// 下成了网页（不是压缩包）：照旧报解不开，不算不见了
	page := filepath.Join(t.TempDir(), "frpc.zip")
	if err := os.WriteFile(page, []byte("<html>404</html>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := extractFlat(page, frpcDir("openfrp")); err == nil || errors.Is(err, errFrpcGone) {
		t.Fatalf("解不开的包不算不见了：%v", err)
	}
}

// 启动隧道时 frpc 被拦下或转眼不见了：返回的错误和卡片上都是中文说明，系统给的原文记在日志里；别的启动错误照旧。
func TestStartShowsAntivirusHint(t *testing.T) {
	if runtime.GOOS != "windows" && runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		t.Skip("当前平台暂不支持密钥加密存储")
	}
	tempBase(t)
	old := startFrpc
	t.Cleanup(func() { startFrpc = old })
	dir := frpcDir("natfrp")
	place := func() {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "frpc.exe"), fakeFrpcExe(), 0o755); err != nil { // 不会真的运行；结构得完整，不然会被当成坏文件
			t.Fatal(err)
		}
	}
	m := NewManager()
	tt, err := m.Add(Tunnel{Provider: "natfrp", Name: "游戏", Credential: "k", ProxyID: "10"})
	if err != nil {
		t.Fatal(err)
	}
	// 不见了的那种：Linux 和 Mac 上不提杀毒软件，说明里也不带下载缓存（见 frpcBlockedHintFor）
	goneHead, goneCache := "启动失败：frpc 文件已消失，可能已被", true
	if runtime.GOOS == "linux" || runtime.GOOS == "darwin" {
		goneHead, goneCache = "启动失败："+blockedHeadGoneLinux+"，重新启动隧道会重新下载", false
	}
	cases := []struct {
		name  string
		start func(cmd *exec.Cmd) error
		want  string // 卡片上失败原因的开头
		raw   bool   // 日志里有没有「系统报错原文」
	}{
		{"被拦下", func(cmd *exec.Cmd) error {
			// 设上 cmd.Err 再走 Start：Start 失败时会收掉已经建好的管道，不靠 GC
			cmd.Err = &os.PathError{Op: "fork/exec", Path: cmd.Path, Err: errVirusInfected}
			return cmd.Start()
		}, "启动失败：frpc 被杀毒软件拦截", true},
		// 真删掉再启动，拿系统真实的「找不到文件」：EnsureFrpc 刚找到它，算被删了
		{"转眼被删", func(cmd *exec.Cmd) error { _ = os.Remove(cmd.Path); return cmd.Start() }, goneHead, true},
		{"别的错误照旧", func(cmd *exec.Cmd) error { cmd.Err = errors.New("boom"); return cmd.Start() }, "启动失败：frpc 启动失败: boom", false},
	}
	for _, c := range cases {
		place()
		startFrpc = c.start
		before := len(m.Console(tt.ID).Lines())
		err := m.Start(tt.ID)
		st := m.List()[0]
		le := st.LastError
		// 卡片上最多 300 个字（clipLastErr）：测试的临时文件夹路径长，说明末尾的下载缓存会被截掉，全文在日志里（下面查）
		if err == nil || !strings.HasPrefix(le, c.want) || le != clipLastErr("启动失败："+err.Error()) {
			t.Fatalf("%s：返回 %v，卡片上 %q", c.name, err, le)
		}
		if st.FrpcBlocked != c.raw { // 认出是被拦下的，列表里带上 frpcBlocked（联机页据此给「加入排除项」的入口）
			t.Fatalf("%s：frpcBlocked 是 %v，应为 %v", c.name, st.FrpcBlocked, c.raw)
		}
		linuxGone := !goneCache && c.name == "转眼被删" // Linux 上不见了的那种：frpc 的文件夹在说明末尾，后面没有下载缓存
		if c.raw && !strings.Contains(le, "frpc 位于："+dir+"，") && !(linuxGone && strings.HasSuffix(le, "frpc 位于："+dir)) {
			t.Fatalf("%s：说明里没有 frpc 的文件夹：%q", c.name, le)
		}
		lines := strings.Join(m.Console(tt.ID).Lines()[before:], "\n")
		if got := strings.Contains(lines, "[MineDeck] 系统报错原文：frpc 启动失败: "); got != c.raw {
			t.Fatalf("%s：日志里的原文（应有：%v）：\n%s", c.name, c.raw, lines)
		}
		if c.raw && !linuxGone && !strings.Contains(lines, "下载缓存位于："+frpcCacheDir()+"\n") {
			t.Fatalf("%s：日志里应是说明全文（带下载缓存的文件夹）：\n%s", c.name, lines)
		}
		t.Logf("%s：%s", c.name, lines)
	}
}

// 解压完找 frpc：包里有 frpc 却找不到，算不见了；包里本来就没有，照旧报没找到；找到了直接用。
// 这一轮已经判坏、没删的（skip）不算找到：不然解压出来的那份不见了时会挑中它，盖掉「不见了」的说明（A56）。
func TestFrpcAfterExtract(t *testing.T) {
	dir := t.TempDir()
	notFound := errors.New("解压后未找到可执行文件")
	if _, err := frpcAfterExtract(dir, []string{"LICENSE", "frpc_windows_amd64.exe"}, nil, notFound); !errors.Is(err, errFrpcGone) {
		t.Fatalf("包里有 frpc 却找不到：%v", err)
	}
	if _, err := frpcAfterExtract(dir, []string{"LICENSE", "frps.exe"}, nil, notFound); err != notFound {
		t.Fatalf("包里本来就没有：%v", err)
	}
	bad := filepath.Join(dir, "frpc_old.exe")
	if err := os.WriteFile(bad, []byte("判坏了的"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got, err := frpcAfterExtract(dir, []string{"LICENSE", "frpc_windows_amd64.exe"}, []string{bad}, notFound); got != "" || !errors.Is(err, errFrpcGone) {
		t.Fatalf("判坏了的不该被挑中：%q %v", got, err)
	}
	exe := filepath.Join(dir, "frpc.exe")
	if err := os.WriteFile(exe, []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got, err := frpcAfterExtract(dir, []string{"frpc.exe"}, []string{bad}, notFound); err != nil || got != exe {
		t.Fatalf("找到了：%q %v", got, err)
	}
}

// 解压抹平目录层级，返回解压出来的文件名（目录项不算）。
func TestExtractZipFlatNames(t *testing.T) {
	zp := filepath.Join(t.TempDir(), "frp.zip")
	f, err := os.Create(zp)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	for _, n := range []string{"frp_0.61.1_windows_amd64/", "frp_0.61.1_windows_amd64/frpc.exe", "frp_0.61.1_windows_amd64/LICENSE"} {
		w, err := zw.Create(n)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasSuffix(n, "/") {
			_, _ = w.Write([]byte("x"))
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	f.Close()
	dest := t.TempDir()
	names, err := extractZipFlat(zp, dest)
	if err != nil || strings.Join(names, ",") != "frpc.exe,LICENSE" {
		t.Fatalf("解压出来的：%q %v", names, err)
	}
	for _, n := range names {
		if _, err := os.Stat(filepath.Join(dest, n)); err != nil {
			t.Fatal(err)
		}
	}
}

// 卡片上的失败原因认不认得出是 frpc 被拦下：frpcBlockedHint 给的两种（直接的、带「启动失败：」的、截短了的）认，别的不认。
func TestIsFrpcBlockedMsg(t *testing.T) {
	dir := `C:\MineDeck\runtimes\frpc\openfrp`
	virus, _ := frpcBlockedHint(errVirusInfected, dir)
	gone, _ := frpcBlockedHint(errFrpcGone, dir)
	for _, msg := range []string{virus, gone, "启动失败：" + virus, clipLastErr("启动失败：" + gone + strings.Repeat("长", 400))} {
		if !isFrpcBlockedMsg(msg) {
			t.Errorf("应认出来：%q", msg)
		}
	}
	for _, msg := range []string{"", "frpc 意外退出（退出码 1），检查凭据和隧道 ID，或者点「日志」看 frpc 的输出", "启动失败：frpc 启动失败: boom", "frpc 报错：proxy name [x] is already in use"} {
		if isFrpcBlockedMsg(msg) {
			t.Errorf("不该认出来：%q", msg)
		}
	}
	// 跑着被掐掉、exe 也没了：noteExitLocked 记的就是 frpcGoneHint，同样认得出
	m := &Manager{lastErr: map[string]string{}}
	if line := m.noteExitLocked("t", &runState{}, frpcGoneHint(filepath.Join(t.TempDir(), "frpc.exe")), "frpc 意外退出（退出码 1）"); !isFrpcBlockedMsg(m.lastErr["t"]) {
		t.Errorf("跑着被掐掉：卡片上 %q（日志 %q）", m.lastErr["t"], line)
	}
}

// frpc 意外退出时 exe 也没了：说明是「不见了」和它的文件夹；exe 还在就不多说。
func TestFrpcGoneHint(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "frpc.exe")
	// Windows 上路径后面还跟着下载缓存那一句，Linux 上那句话到路径就结束了（frpcBlockedHintFor），只核对路径在
	if h := frpcGoneHint(exe); !strings.HasPrefix(h, "frpc 文件已消失") || !strings.Contains(h, "frpc 位于："+dir) {
		t.Fatalf("exe 没了：%q", h)
	}
	if err := os.WriteFile(exe, []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	if h := frpcGoneHint(exe); h != "" {
		t.Fatalf("exe 还在：%q", h)
	}
}
