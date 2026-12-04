package tunnel

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"minedeck/internal/dl"
	"minedeck/internal/procutil"
)

// 已经记下的版本和接口上的 latest_full 不一样：换成新的，版本记录跟着改，不留下 .bak。
func TestOpenfrpStaleClientIsReplaced(t *testing.T) {
	f := newFrpcFake(t)
	oldBody := string(fakeFrpcExe()) + "旧版"
	newBody := string(fakeFrpcExe()) + "新版"
	f.set(func(f *frpcFake) {
		f.files["/client/OF_t1/"+openfrpFrpcZip] = openfrpZip(t, oldBody)
	})
	got, err := (openfrpProvider{}).EnsureFrpc(procutil.NewConsole())
	if err != nil || readFile(t, got) != oldBody {
		t.Fatalf("第一次应下到旧版：%s %v", got, err)
	}
	if ver, ok := readOpenfrpStamp(got); !ok || ver != "OF_t1" {
		t.Fatalf("应记下刚下的版本：%q %v", ver, ok)
	}
	f.set(func(f *frpcFake) {
		f.full = "OF_t2"
		f.files["/client/OF_t2/"+openfrpFrpcZip] = openfrpZip(t, newBody)
	})
	con := procutil.NewConsole()
	got, err = (openfrpProvider{}).EnsureFrpc(con)
	if err != nil || readFile(t, got) != newBody {
		t.Fatalf("应换成新版本：%s %v", got, err)
	}
	if ver, ok := readOpenfrpStamp(got); !ok || ver != "OF_t2" {
		t.Fatalf("版本记录应换成新的：%q %v", ver, ok)
	}
	if _, err := os.Stat(filepath.Join(frpcDir("openfrp"), "frpc_windows_amd64.exe.bak")); !os.IsNotExist(err) {
		t.Fatalf("换完不该留下 .bak：%v", err)
	}
	lines := strings.Join(con.Lines(), "\n")
	if !strings.Contains(lines, "不是当前版本 OF_t2") || !strings.Contains(lines, "正在更换") {
		t.Fatalf("控制台要说在更换：%s", lines)
	}
}

// 文件里读不出 OF_ 版本（测试用的小假 exe，正式的 OpenFrp frpc 有好几 MB）：不运行它，也不去下载盖掉。
func TestOpenfrpUnreadableVersionIsKept(t *testing.T) {
	f := newFrpcFake(t)
	f.set(func(f *frpcFake) {
		f.files["/client/OF_t1/"+openfrpFrpcZip] = openfrpZip(t, string(fakeFrpcExe())+"不该下")
	})
	exe := filepath.Join(frpcDir("openfrp"), "frpc_windows_amd64.exe")
	writeFile(t, exe, fakeFrpcExe())
	con := procutil.NewConsole()
	got, err := (openfrpProvider{}).EnsureFrpc(con)
	if err != nil || got != exe || readFile(t, got) != string(fakeFrpcExe()) {
		t.Fatalf("读不出版本应留下原来的：%s %v", got, err)
	}
	if n, q := f.hitCount(".zip"), f.hitCount("commonQuery"); n != 0 || q != 0 {
		t.Fatalf("不该去核对或下载：zip %d 次，查版本 %d 次", n, q)
	}
	if !strings.Contains(strings.Join(con.Lines(), "\n"), "读不出已有 OpenFrp frpc 的版本") {
		t.Fatalf("控制台：%v", con.Lines())
	}
}

// 客户端自己报的是旧版本：即使文件很小，也按报出来的版本换成接口上的当前版，人手放的 frpc.exe 不再被优先用到。
func TestOpenfrpProbedOldVersionIsReplaced(t *testing.T) {
	f := newFrpcFake(t)
	body := string(fakeFrpcExe()) + "新下的"
	f.set(func(f *frpcFake) {
		f.files["/client/OF_t1/"+openfrpFrpcZip] = openfrpZip(t, body)
	})
	exe := filepath.Join(frpcDir("openfrp"), "frpc.exe")
	writeFile(t, exe, append(fakeFrpcExe(), "人手放的旧的"...))
	old := openfrpReadVersion
	t.Cleanup(func() { openfrpReadVersion = old })
	openfrpReadVersion = func(string) (string, error) { return "OF_0.72.0_239492a4_261128", nil }
	got, err := (openfrpProvider{}).EnsureFrpc(procutil.NewConsole())
	if err != nil || readFile(t, got) != body {
		t.Fatalf("报出旧版本应换掉：%s %v", got, err)
	}
	if _, err := os.Stat(exe); !os.IsNotExist(err) {
		t.Fatal("旧的 frpc.exe 应被换掉，免得下次还优先用它")
	}
	if _, err := os.Stat(exe + ".bak"); !os.IsNotExist(err) {
		t.Fatal("不该留下 .bak")
	}
}

// 对得上版本、但核对接口失败：留下已有的，不把它挪走。
func TestOpenfrpVersionAPIFailureKeepsClient(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "nope", http.StatusInternalServerError)
	}))
	t.Cleanup(srv.Close)
	target, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	oldDL := dl.Client
	dl.Client = &http.Client{Transport: openfrpRoundTripFunc(func(r *http.Request) (*http.Response, error) {
		clone := r.Clone(r.Context())
		clone.URL.Scheme, clone.URL.Host = target.Scheme, target.Host
		return http.DefaultTransport.RoundTrip(clone)
	})}
	t.Cleanup(func() { dl.Client = oldDL })
	frpcTempDirs(t)
	exe := filepath.Join(frpcDir("openfrp"), "frpc_windows_amd64.exe")
	kept := append(fakeFrpcExe(), "留着"...)
	writeFile(t, exe, kept)
	old := openfrpReadVersion
	t.Cleanup(func() { openfrpReadVersion = old })
	openfrpReadVersion = func(string) (string, error) { return "OF_0.72.0_239492a4_261128", nil }
	con := procutil.NewConsole()
	got, err := (openfrpProvider{}).EnsureFrpc(con)
	if err != nil || got != exe || readFile(t, got) != string(kept) {
		t.Fatalf("对不上版本接口时应留下原来的：%s %v", got, err)
	}
	if !strings.Contains(strings.Join(con.Lines(), "\n"), "没能向 OpenFrp 核对客户端版本") {
		t.Fatalf("控制台：%v", con.Lines())
	}
}

// 版本记录只对得上当时那个文件。覆盖过以后不能沿用旧记录。
func TestOpenfrpStampIgnoresReplacedFile(t *testing.T) {
	exe := filepath.Join(t.TempDir(), "frpc.exe")
	writeFile(t, exe, fakeFrpcExe())
	if err := writeOpenfrpStamp(exe, "OF_t1"); err != nil {
		t.Fatal(err)
	}
	if ver, ok := readOpenfrpStamp(exe); !ok || ver != "OF_t1" {
		t.Fatalf("刚记下的应读得回来：%q %v", ver, ok)
	}
	writeFile(t, exe, append(fakeFrpcExe(), "改过"...))
	if _, ok := readOpenfrpStamp(exe); ok {
		t.Fatal("文件变了不应沿用旧记录")
	}
}

func TestOpenfrpVersionFromOutput(t *testing.T) {
	got := openfrpVersionFromOutput([]byte("OF_0.72.1_e260f95c_261204\n"))
	if got != "OF_0.72.1_e260f95c_261204" {
		t.Fatalf("整行就是版本：%q", got)
	}
	got = openfrpVersionFromOutput([]byte("发行版本: OF_0.72.0_239492a4_261128\n"))
	if got != "OF_0.72.0_239492a4_261128" {
		t.Fatalf("行内的版本：%q", got)
	}
	if openfrpVersionFromOutput([]byte("没有版本\n")) != "" {
		t.Fatal("没有 OF_ 不应认出版本")
	}
}

// 旧客户端被 OpenFrp 拒绝下发配置时，退出说明不能写成凭据或隧道 ID 填错。
func TestOpenfrpUnsupportedExitNote(t *testing.T) {
	m := &Manager{}
	tun := &Tunnel{ID: "tun1", Provider: "openfrp"}
	rs := &runState{}
	for _, line := range []string{
		"发现新版本: OF_0.72.1_e260f95c_261204",
		"您当前使用的版本不受支持, 请尽快更新您的客户端",
		"未能获取到任何可用配置, 程序退出",
	} {
		m.handleLineMasked(tun, rs, line, func(s string) string { return s })
	}
	note := openfrpExitReason(rs)
	if !strings.Contains(note, "版本不受支持") || !strings.Contains(note, "不是凭据或隧道 ID 填错") {
		t.Fatalf("应说明是版本被拒：%q", note)
	}
	onlyMissing := &runState{openfrpNoConfig: true}
	if note := openfrpExitReason(onlyMissing); !strings.Contains(note, "核对隧道 ID") || strings.Contains(note, "版本不受支持") {
		t.Fatalf("只有没配置、没有版本警告时：%q", note)
	}
	if openfrpExitReason(&runState{openfrpOutdated: true}) != "" {
		t.Fatal("只发现新版本、配置还在时不应改退出说明")
	}
	other := &runState{}
	m.handleLineMasked(&Tunnel{ID: "tun2", Provider: "natfrp"}, other, "未能获取到任何可用配置, 程序退出", func(s string) string { return s })
	if other.openfrpNoConfig || openfrpExitReason(other) != "" {
		t.Fatal("这句只对 OpenFrp 生效")
	}
}
