package dl

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

func TestSharedDeadlineContinuesAfterTimeout(t *testing.T) {
	var tried atomic.Int32
	first := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tried.Add(1)
		<-r.Context().Done()
	}))
	defer first.Close()
	second := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tried.Add(1)
		_, _ = w.Write([]byte("done"))
	}))
	defer second.Close()

	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	dest := filepath.Join(t.TempDir(), "pkg")
	err := Fetch(ctx, Request{URLs: []string{first.URL, second.URL}, Dest: dest, MinSize: 4, ShareDeadline: true}, nil)
	if b, readErr := os.ReadFile(dest); err != nil || readErr != nil || string(b) != "done" || tried.Load() != 2 {
		t.Fatalf("首个候选超时后应由备用线路完成：%v %v %q %d", err, readErr, b, tried.Load())
	}
}

// 多源都没下成：errors.Is 只认最后一个地址（ErrVerify 的老语义不变），AnyFailure 逐个看每个地址。
// 例子是下载 frpc 时第一个源写盘被杀毒软件拦下（Windows 225 号错误），后面的源只是 404。
func TestAnyFailure(t *testing.T) {
	virus := syscall.Errno(225)
	isVirus := func(e error) bool { return errors.Is(e, virus) }
	err := fmt.Errorf("下载 OpenFrp frpc 失败: %w", newFetchFail([]urlFail{
		{url: "https://a.example/x.zip", err: &os.LinkError{Op: "rename", Old: "x.zip.part", New: "x.zip", Err: virus}},
		{url: "https://b.example/x.zip", err: errors.New("HTTP 404")},
	}, nil))
	if errors.Is(err, virus) {
		t.Fatal("errors.Is 只该认最后一个地址")
	}
	if !AnyFailure(err, isVirus) {
		t.Fatal("AnyFailure 应认出第一个地址的错误")
	}
	if AnyFailure(err, func(e error) bool { return errors.Is(e, ErrVerify) }) {
		t.Fatal("没有哈希校验失败，不该认出来")
	}
	if !AnyFailure(fmt.Errorf("启动失败: %w", virus), isVirus) || AnyFailure(errors.New("boom"), isVirus) {
		t.Fatal("不是多源汇总的错误时，看它自己的包装链")
	}
}

// 同一个源前一轮的失败被后一轮盖掉了（摘要里只留最后一次），AnyFailure 仍要认得出前一轮：
// 真实情形是前一轮写盘被杀毒软件拦下、后一轮超时，这里用先 404 后 419 代替。
func TestAnyFailureSeesEarlierRounds(t *testing.T) {
	old := retryWait
	retryWait = func(int) time.Duration { return time.Millisecond }
	defer func() { retryWait = old }()
	var hits int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		if hits == 1 {
			http.Error(w, "no", http.StatusNotFound)
			return
		}
		w.WriteHeader(419)
	}))
	defer srv.Close()
	err := Fetch(context.Background(), Request{
		URLs:    []string{srv.URL + "/frpc_windows_amd64.zip"},
		Dest:    filepath.Join(t.TempDir(), "frpc.zip"),
		MinSize: 1 << 20,
	}, nil)
	if err == nil {
		t.Fatal("应该失败")
	}
	if strings.Contains(err.Error(), "HTTP 404") {
		t.Fatalf("摘要只留最后一次：%s", err)
	}
	if !AnyFailure(err, func(e error) bool { return e.Error() == "HTTP 404" }) {
		t.Fatal("AnyFailure 应认出第一轮的 404")
	}
}

// 前一次失败以后，重试途中整体超时或被取消：报错还是 ctx 的错误（说法和 errors.Is 都不变），AnyFailure 仍认得出前一次的失败。
// 超时和取消走的是同一条路。用取消、而且等第二次请求到了才取消，免得慢机器上第一次请求还没回来就到点了（Codex 复审提醒）。
func TestAnyFailureAfterCancel(t *testing.T) {
	old := retryWait
	retryWait = func(int) time.Duration { return time.Millisecond }
	defer func() { retryWait = old }()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if hits.Add(1) == 1 {
			http.Error(w, "no", http.StatusNotFound)
			return
		}
		cancel()             // 第二次请求到了：整体取消
		<-r.Context().Done() // 等客户端断开
	}))
	defer srv.Close()
	err := Fetch(ctx, Request{
		URLs:    []string{srv.URL + "/frpc_windows_amd64.zip"},
		Dest:    filepath.Join(t.TempDir(), "frpc.zip"),
		MinSize: 1 << 20,
	}, nil)
	if !errors.Is(err, context.Canceled) || err.Error() != context.Canceled.Error() {
		t.Fatalf("应该还是取消的错误：%v", err)
	}
	if !AnyFailure(err, func(e error) bool { return e.Error() == "HTTP 404" }) {
		t.Fatal("AnyFailure 应认出超时之前那次 404")
	}
}

// 第一个地址没下成时调 OnRetry（只给主机名和原因），换第二个地址下成；成功的那次不调。
func TestFetchOnRetry(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/bad" {
			http.Error(w, "坏了", http.StatusBadGateway)
			return
		}
		_, _ = w.Write([]byte(strings.Repeat("x", 2048)))
	}))
	defer srv.Close()
	host := strings.TrimPrefix(srv.URL, "http://")
	var calls []string
	dest := filepath.Join(t.TempDir(), "a.jar")
	err := Fetch(context.Background(), Request{
		URLs: []string{srv.URL + "/bad", srv.URL + "/good"}, Dest: dest, MinSize: 1024,
		OnRetry: func(h string, err error) { calls = append(calls, h+" "+err.Error()) },
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(calls) != 1 || calls[0] != host+" HTTP 502" {
		t.Fatalf("OnRetry：%q", calls)
	}
	if b, err := os.ReadFile(dest); err != nil || len(b) != 2048 {
		t.Fatalf("下载的文件：%d %v", len(b), err)
	}
}

// 每个地址每一轮都没下成：后面还要试的那几次调 OnRetry，最后一个地址的最后一轮不调（不会再试了），失败原因由返回的错误给出。
func TestFetchOnRetryNotOnLastAttempt(t *testing.T) {
	old := retryWait
	retryWait = func(int) time.Duration { return time.Millisecond }
	defer func() { retryWait = old }()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "坏了", http.StatusBadGateway)
	}))
	defer srv.Close()
	calls := 0
	err := Fetch(context.Background(), Request{
		URLs: []string{srv.URL + "/a", srv.URL + "/b"}, Dest: filepath.Join(t.TempDir(), "a.jar"), MinSize: 1024,
		OnRetry: func(string, error) { calls++ },
	}, nil)
	if err == nil || !strings.Contains(err.Error(), "多次尝试后仍下载失败") {
		t.Fatalf("应该失败：%v", err)
	}
	host := strings.TrimPrefix(srv.URL, "http://")
	if strings.Count(err.Error(), host) != 1 || strings.Count(err.Error(), "HTTP 502") != 1 {
		t.Fatalf("同一主机同一种失败只应出现一次：%s", err)
	}
	if calls != 3*2-1 {
		t.Fatalf("OnRetry 调了 %d 次，应为 5 次（3 轮 × 2 个地址，最后一次不调）", calls)
	}
}

func TestHTTPStatusHints(t *testing.T) {
	tests := []struct {
		status int
		want   string
	}{
		{status: 567, want: "被源站 CDN 的机器人防护拦截"},
		{status: 403, want: "源站拒绝访问：可能是机器人防护、链接失效或没有权限"},
		{status: 520, want: "源站故障或超时"},
		{status: 521, want: "源站故障或超时"},
		{status: 522, want: "源站故障或超时"},
		{status: 523, want: "源站故障或超时"},
		{status: 524, want: "源站故障或超时"},
		{status: 404, want: "该源没有这个文件"},
		{status: 502},
		{status: 419},
	}
	for _, tt := range tests {
		t.Run(fmt.Sprintf("HTTP_%d", tt.status), func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tt.status)
			}))
			defer srv.Close()
			err := fetchOne(context.Background(), srv.URL, Request{Dest: filepath.Join(t.TempDir(), "file")}, Client, nil, nil)
			var statusErr *httpStatusError
			if !errors.As(err, &statusErr) || statusErr.status != tt.status {
				t.Fatalf("应保留状态码 %d：%v", tt.status, err)
			}
			wantStatus := fmt.Sprintf("HTTP %d", tt.status)
			if err.Error() != wantStatus {
				t.Fatalf("原始错误文案变了：%q", err)
			}
			if got := httpStatusHint(tt.status); got != tt.want {
				t.Fatalf("归类：得到 %q，想要 %q", got, tt.want)
			}
			wantReason := wantStatus
			if tt.want != "" {
				wantReason += "（" + tt.want + "）"
			}
			summary := newFetchFail([]urlFail{{url: srv.URL, err: err}}, nil).Error()
			if !strings.Contains(summary, strings.TrimPrefix(srv.URL, "http://")+": "+wantReason) {
				t.Fatalf("汇总归类：得到 %q，想要包含 %q", summary, wantReason)
			}
		})
	}
}

// 每个源的最后一次失败都留在最终错误里（主机名 + 状态），三轮重试不把同一条重复三遍。
// 同一源先 404 再 419 时，摘要里只留最后的 419。
func TestFetchReportsEachSource(t *testing.T) {
	old := retryWait
	retryWait = func(int) time.Duration { return time.Millisecond }
	defer func() { retryWait = old }()
	a := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "no", http.StatusNotFound)
	}))
	defer a.Close()
	var bHits int
	b := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		bHits++
		if bHits == 1 {
			http.Error(w, "no", http.StatusNotFound)
			return
		}
		w.WriteHeader(419)
	}))
	defer b.Close()
	err := Fetch(context.Background(), Request{
		URLs:    []string{a.URL + "/frpc_windows_amd64.zip", b.URL + "/frpc_windows_amd64.zip"},
		Dest:    filepath.Join(t.TempDir(), "frpc.zip"),
		MinSize: 1 << 20,
	}, nil)
	if err == nil {
		t.Fatal("应该失败")
	}
	msg := err.Error()
	hostA := strings.TrimPrefix(a.URL, "http://")
	hostB := strings.TrimPrefix(b.URL, "http://")
	wantA := hostA + ": HTTP 404（该源没有这个文件）"
	wantB := hostB + ": HTTP 419"
	if !strings.Contains(msg, "多次尝试后仍下载失败（"+wantA+"；"+wantB+"）") {
		t.Fatalf("应列出两个源的最后一次失败：%s", msg)
	}
	if strings.Count(msg, hostA) != 1 || strings.Count(msg, hostB) != 1 || strings.Contains(msg, hostB+": HTTP 404") {
		t.Fatalf("每个源只留最后一次：%s", msg)
	}
}

// HTTPStatus 认的是调用方排在最后的那个地址的状态码（AI 伙伴模组靠 404 / 410 决定回退到别的版本）；没回状态码的是 0。
func TestHTTPStatusOfLastSource(t *testing.T) {
	old := retryWait
	retryWait = func(int) time.Duration { return time.Millisecond }
	defer func() { retryWait = old }()
	status := func(code int) *httptest.Server {
		return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(code) }))
	}
	gone, busy := status(http.StatusNotFound), status(http.StatusServiceUnavailable)
	defer gone.Close()
	defer busy.Close()
	dead := httptest.NewServer(http.NotFoundHandler())
	dead.Close()
	for _, c := range []struct {
		urls []string
		want int
	}{
		{[]string{gone.URL + "/a"}, http.StatusNotFound},
		{[]string{busy.URL + "/a", gone.URL + "/a"}, http.StatusNotFound},
		{[]string{gone.URL + "/a", busy.URL + "/a"}, http.StatusServiceUnavailable},
		{[]string{gone.URL + "/a", dead.URL + "/a"}, 0},
	} {
		err := Fetch(context.Background(), Request{URLs: c.urls, Dest: filepath.Join(t.TempDir(), "a.jar")}, nil)
		if got := HTTPStatus(err); err == nil || got != c.want {
			t.Errorf("%d 个地址：HTTPStatus = %d，应为 %d（%v）", len(c.urls), got, c.want, err)
		}
	}
	if HTTPStatus(nil) != 0 || HTTPStatus(context.Canceled) != 0 {
		t.Error("不是状态码的错误应为 0")
	}
}

// 哈希对不上时，汇总后的错误仍能被 errors.Is 认出，调用方好把文件标成待用户处置。
// 多个地址时认的是最后一个地址最后一次的错误，和汇总之前一样。
func TestFetchFailureUnwrapsVerify(t *testing.T) {
	old := retryWait
	retryWait = func(int) time.Duration { return time.Millisecond }
	defer func() { retryWait = old }()
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "no", http.StatusNotFound)
	}))
	defer bad.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(strings.Repeat("x", 2048)))
	}))
	defer srv.Close()
	for _, urls := range [][]string{
		{srv.URL + "/a"},
		{bad.URL + "/a", srv.URL + "/a"},
	} {
		err := Fetch(context.Background(), Request{
			URLs:    urls,
			Dest:    filepath.Join(t.TempDir(), "a.jar"),
			MinSize: 1024,
			SHA256:  strings.Repeat("ab", 32),
		}, nil)
		if !errors.Is(err, ErrVerify) {
			t.Fatalf("%d 个地址：应仍能认出校验失败：%v", len(urls), err)
		}
		if !strings.Contains(err.Error(), "SHA-256") {
			t.Fatalf("摘要里应有校验失败：%v", err)
		}
	}
}

// 连不上的源：摘要里只有主机名和底层原因，不带完整地址和查询串。
func TestFetchFailureHidesURL(t *testing.T) {
	old := retryWait
	retryWait = func(int) time.Duration { return time.Millisecond }
	defer func() { retryWait = old }()
	err := Fetch(context.Background(), Request{
		URLs:    []string{"http://127.0.0.1:0/client/frpc_windows_amd64.zip?sig=secret"},
		Dest:    filepath.Join(t.TempDir(), "frpc.zip"),
		MinSize: 1 << 20,
	}, nil)
	if err == nil {
		t.Fatal("应该失败")
	}
	msg := err.Error()
	if !strings.Contains(msg, "（127.0.0.1:0: ") || strings.Contains(msg, "sig=secret") || strings.Contains(msg, "frpc_windows_amd64.zip") {
		t.Fatalf("摘要应只有主机名和原因：%s", msg)
	}
}

// 地址里的账号、查询串，以及重定向里夹带的账号，都不能出现在失败摘要里，也不会跟着重定向发出去。
func TestFetchFailureHidesCredentials(t *testing.T) {
	old := retryWait
	retryWait = func(int) time.Duration { return time.Millisecond }
	defer func() { retryWait = old }()
	var retryErrs []string
	err := Fetch(context.Background(), Request{
		URLs:    []string{"http://user:s3cret@127.0.0.1:0/jre.zip?arch=x64&token=tok"},
		Dest:    filepath.Join(t.TempDir(), "jre.zip"),
		MinSize: 1,
		OnRetry: func(host string, rerr error) {
			retryErrs = append(retryErrs, host+"|"+rerr.Error())
		},
	}, nil)
	if err == nil {
		t.Fatal("应该失败")
	}
	msg := err.Error()
	for _, leak := range []string{"s3cret", "token=tok", "user:"} {
		if strings.Contains(msg, leak) {
			t.Fatalf("摘要泄了凭据 %q：%s", leak, msg)
		}
		for _, re := range retryErrs {
			if strings.Contains(re, leak) {
				t.Fatalf("OnRetry 泄了凭据 %q：%s", leak, re)
			}
		}
	}
	if !strings.Contains(msg, "127.0.0.1:0") {
		t.Fatalf("应保留主机名：%s", msg)
	}

	// FetchBytes / FetchBytesHTTPS 失败与解析报错同样不能泄露账号密码或查询串
	for _, raw := range []string{
		"http://user:s3cret@127.0.0.1:0/api?token=tok",
		"http://user:s3cret@127.0.0.1:badport/api?token=tok",
	} {
		_, berr := FetchBytes(context.Background(), []string{raw})
		if berr == nil {
			t.Fatalf("FetchBytes(%q) 应失败", raw)
		}
		for _, leak := range []string{"s3cret", "token=tok", "user:"} {
			if strings.Contains(berr.Error(), leak) {
				t.Fatalf("FetchBytes 泄了凭据 %q：%v", leak, berr)
			}
		}
	}

	hit := false
	next := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hit = true
		http.Error(w, "no", http.StatusForbidden)
	}))
	defer next.Close()
	redir := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://user:s3cret@"+next.Listener.Addr().String()+"/x?token=tok", http.StatusFound)
	}))
	defer redir.Close()
	err = Fetch(context.Background(), Request{
		URLs:    []string{redir.URL + "/start"},
		Dest:    filepath.Join(t.TempDir(), "b.bin"),
		MinSize: 1,
		Client:  Client,
	}, nil)
	if err == nil {
		t.Fatal("带账号的重定向应失败")
	}
	if hit {
		t.Fatal("不应跟随带账号的重定向")
	}
	msg = err.Error()
	if strings.Contains(msg, "s3cret") || strings.Contains(msg, "token=tok") {
		t.Fatalf("重定向失败泄了凭据：%s", msg)
	}

	// 跳转地址解析不了时，net/http 会把 Location 原文写进报错，也要去掉
	badLoc := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Location", "https://user:s3cret@example.invalid/%zz?sig=abc")
		w.WriteHeader(http.StatusFound)
	}))
	defer badLoc.Close()
	_, berr := FetchBytes(context.Background(), []string{badLoc.URL + "/start"})
	if berr == nil {
		t.Fatal("跳转地址无效应失败")
	}
	for _, leak := range []string{"s3cret", "sig=abc", "user:"} {
		if strings.Contains(berr.Error(), leak) {
			t.Fatalf("跳转地址解析失败的报错泄了 %q：%v", leak, berr)
		}
	}
	if !strings.Contains(berr.Error(), "跳转地址无效") {
		t.Fatalf("应说明跳转地址无效：%v", berr)
	}
}

// 连接类错误去掉地址。本机写文件出错时报错是「操作 路径: 原因」，原因在最后，要原样保留，不能截掉。
func TestCompactReason(t *testing.T) {
	ue := &url.Error{Op: "Get", URL: "https://staticassets.naids.com/client/OF_x/frpc_windows_amd64.zip?sig=abc", Err: errors.New("dial tcp: i/o timeout")}
	if got := compactReason(ue); got != "dial tcp: i/o timeout" {
		t.Fatalf("应去掉 URL：%q", got)
	}
	part := `C:\Users\张三\Desktop\MineDeck\cache\frpc\openfrp-frpc.zip.part`
	for _, e := range []error{
		&os.LinkError{Op: "rename", Old: part, New: strings.TrimSuffix(part, ".part"), Err: errors.New("The process cannot access the file because it is being used by another process.")},
		&os.PathError{Op: "write", Path: part, Err: errors.New("There is not enough space on the disk.")},
	} {
		if got := compactReason(e); got != e.Error() {
			t.Fatalf("本机文件报错应原样保留：\n得到 %q\n原文 %q", got, e.Error())
		}
	}
	if got := compactReason(errors.New("a\n  b\tc")); got != "a b c" {
		t.Fatalf("换行和连续空白应压成一个空格：%q", got)
	}
}

// User-Agent 格式照旧，只按系统换最后的系统名：Windows 上一个字不变（OpenFrp 的条款要求带应用的 User-Agent）。
func TestUserAgentByOS(t *testing.T) {
	for goos, want := range map[string]string{
		"windows": "MineDeck/1.0 (Minecraft server setup tool; Windows)",
		"linux":   "MineDeck/1.0 (Minecraft server setup tool; Linux)",
		"darwin":  "MineDeck/1.0 (Minecraft server setup tool; macOS)",
	} {
		if got := userAgentFor(goos); got != want {
			t.Errorf("%s：%q，应为 %q", goos, got, want)
		}
	}
	if !strings.HasPrefix(UA, "MineDeck/1.0 (Minecraft server setup tool; ") {
		t.Errorf("UA：%q", UA)
	}
}
