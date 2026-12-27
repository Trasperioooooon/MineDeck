package tunnel

import (
	"bytes"
	"debug/elf"
	"errors"
	"io"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"minedeck/internal/dl"
	"minedeck/internal/dl/dltest"
	"minedeck/internal/procutil"
)

// 这一组测自定义 frps 用的 frp 官方包从哪几个地址下：自家下载镜像、gh-proxy.com、GitHub 直连，前一个不行就换下一个。

// frpCandidates 三个候选地址，写法同 frpcFake.hits（主机名加路径），按应有的先后。
func frpCandidates(file string) []string {
	gh := "github.com/fatedier/frp/releases/download/v" + frpVersion + "/" + file
	return []string{"dl.minedeck.cn/frp/v" + frpVersion + "/" + file, "gh-proxy.com/https://" + gh, gh}
}

// pathOf 候选地址去掉主机名，就是 frpcFake.files 的键。
func pathOf(candidate string) string { return candidate[strings.Index(candidate, "/"):] }

func (f *frpcFake) hitList() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.hits)
}

// 三个地址都有这个包时只从自家镜像下，不去连 GitHub 和加速站。Windows 和 Linux 的包名、扩展名不同，各走一遍。
func TestCustomFrpcOwnMirrorFirst(t *testing.T) {
	t.Run("windows_amd64", func(t *testing.T) {
		pkg := frpZip(t, frpEntry{"frp/frpc.exe", string(fakeFrpcExe())}, frpEntry{"frp/pad", frpPad})
		checkOwnMirrorFirst(t, "frp_"+frpVersion+"_windows_amd64.zip", pkg)
	})
	t.Run("linux_arm64", func(t *testing.T) {
		useFrpcPlatform(t, "linux", "arm64")
		pkg := tarGz(t, tarEntry{name: "frp/frpc", body: string(fakeELFArch(4096, uint16(elf.EM_AARCH64)))}, tarEntry{name: "frp/frps", body: incompressible(1 << 20)})
		checkOwnMirrorFirst(t, "frp_"+frpVersion+"_linux_arm64.tar.gz", pkg)
	})
}

func checkOwnMirrorFirst(t *testing.T, file string, pkg []byte) {
	t.Helper()
	f := newFrpcFake(t)
	useFrpSHA256(t, sha256Hex(pkg))
	want := frpCandidates(file)
	f.set(func(f *frpcFake) {
		for _, c := range want {
			f.files[pathOf(c)] = pkg
		}
	})
	if _, err := (customProvider{}).EnsureFrpc(procutil.NewConsole()); err != nil {
		t.Fatal(err)
	}
	if got := f.hitList(); !slices.Equal(got, want[:1]) {
		t.Fatalf("应只从自家镜像下：%q", got)
	}
}

func TestFrpcReservesTimeForFallback(t *testing.T) {
	f := newFrpcFake(t)
	pkg := frpZip(t, frpEntry{"frp/frpc.exe", string(fakeFrpcExe())}, frpEntry{"frp/pad", frpPad})
	useFrpSHA256(t, sha256Hex(pkg))
	want := frpCandidates("frp_" + frpVersion + "_windows_amd64.zip")
	f.set(func(f *frpcFake) { f.files[pathOf(want[2])] = pkg })
	next := dl.Client.Transport
	var deadlines []time.Time
	dl.Client = &http.Client{Transport: openfrpRoundTripFunc(func(r *http.Request) (*http.Response, error) {
		// 测速请求可并发发出，只统计串行的整包下载。
		if !strings.HasPrefix(r.Header.Get("Range"), "bytes=0-") {
			at, _ := r.Context().Deadline()
			deadlines = append(deadlines, at)
		}
		return next.RoundTrip(r)
	})}
	if _, err := (customProvider{}).EnsureFrpc(procutil.NewConsole()); err != nil {
		t.Fatal(err)
	}
	if len(deadlines) != 3 || deadlines[0].IsZero() || !deadlines[0].Before(deadlines[1]) || !deadlines[1].Before(deadlines[2]) {
		t.Fatalf("三个地址应依次获得更晚的截止时间：%v", deadlines)
	}
}

// 自家镜像不行的几种样子：没有这个包、连不上、内容对不上官方 SHA-256、下到一半断开。都接着换下一个地址，
// 下回来的是对的那一份；加速站也给不出对的，最后直连 GitHub。
func TestCustomFrpcFallsBackWhenMirrorFails(t *testing.T) {
	const file = "frp_" + frpVersion + "_windows_amd64.zip"
	good := string(fakeFrpcExe())
	pkg := frpZip(t, frpEntry{"frp/frpc.exe", good}, frpEntry{"frp/pad", frpPad})
	// 大小和真包一样：拦下它的只能是 SHA-256，不是「文件过小」那一条
	evil := breakEntry(t, pkg, frpPad)
	respond := func(r *http.Request, status int, size int64, body io.Reader) *http.Response {
		return &http.Response{StatusCode: status, ProtoMajor: 1, ProtoMinor: 1, Header: http.Header{}, Request: r,
			ContentLength: size, Body: io.NopCloser(body)}
	}
	for _, tc := range []struct {
		name   string
		mirror func(r *http.Request) (*http.Response, error)
	}{
		{"没有这个包", func(r *http.Request) (*http.Response, error) {
			return respond(r, http.StatusNotFound, 0, http.NoBody), nil
		}},
		{"连不上", func(*http.Request) (*http.Response, error) {
			return nil, errors.New("连接被断开")
		}},
		{"内容对不上", func(r *http.Request) (*http.Response, error) {
			return respond(r, http.StatusOK, int64(len(evil)), bytes.NewReader(evil)), nil
		}},
		{"下到一半断开", func(r *http.Request) (*http.Response, error) {
			half := io.MultiReader(bytes.NewReader(pkg[:len(pkg)/2]), errReader{io.ErrUnexpectedEOF})
			return respond(r, http.StatusOK, int64(len(pkg)), half), nil
		}},
	} {
		for proxyOK, wantTried := range map[bool]int{true: 2, false: 3} {
			name := tc.name + "，加速站有"
			if !proxyOK {
				name = tc.name + "，加速站给的也不对"
			}
			t.Run(name, func(t *testing.T) {
				f := newFrpcFake(t)
				useFrpSHA256(t, sha256Hex(pkg))
				want := frpCandidates(file)
				f.set(func(f *frpcFake) {
					f.files[pathOf(want[1])], f.files[pathOf(want[2])] = pkg, pkg
					if !proxyOK {
						f.files[pathOf(want[1])] = evil
					}
				})
				var tried []string
				next := dl.Client.Transport // newFrpcFake 换上的，用例结束时由它改回去
				dl.Client = &http.Client{Transport: openfrpRoundTripFunc(func(r *http.Request) (*http.Response, error) {
					tried = append(tried, r.URL.Host+r.URL.Path)
					if r.URL.Host == "dl.minedeck.cn" {
						return tc.mirror(r)
					}
					return next.RoundTrip(r)
				})}
				exe, err := (customProvider{}).EnsureFrpc(procutil.NewConsole())
				if err != nil || readFile(t, exe) != good {
					t.Fatalf("应换到下一个地址下好：%s %v", exe, err)
				}
				if !slices.Equal(tried, want[:wantTried]) {
					t.Fatalf("试的先后不对：\n有 %q\n应为 %q", tried, want[:wantTried])
				}
			})
		}
	}
}

type errReader struct{ err error }

func (r errReader) Read([]byte) (int, error) { return 0, r.err }

// 三个地址都没下成：报错还是那一句，写明下次会再试和手动放的办法（确切的包名和文件夹），再列出三个地址各自的原因。
func TestCustomFrpcAllCandidatesFail(t *testing.T) {
	dltest.FastRetry(t)
	f := newFrpcFake(t)
	const file = "frp_" + frpVersion + "_windows_amd64.zip"
	_, err := (customProvider{}).EnsureFrpc(procutil.NewConsole())
	if err == nil {
		t.Fatal("三个地址都没有这个包，应报错")
	}
	dir := frpcDir("custom")
	msg := err.Error()
	if want := "下载 frp 官方的 frpc 没成（下次启动隧道会自动再试；一直不成的话，可以自己从 frp 的 GitHub 发布页下载 " + file +
		"，把里面的 frpc.exe 放入 " + dir + " 文件夹）"; !strings.HasPrefix(msg, want) {
		t.Errorf("应带手动放的办法：%s", msg)
	}
	at := -1
	for _, host := range []string{"dl.minedeck.cn: HTTP 404", "gh-proxy.com: HTTP 404", "github.com: HTTP 404"} {
		i := strings.Index(msg, host)
		if i <= at {
			t.Errorf("应按先后列出三个地址的原因，缺 %q：%s", host, msg)
		}
		at = i
	}
	round := frpCandidates(file)
	if got, want := f.hitList(), slices.Concat(round, round, round); !slices.Equal(got, want) {
		t.Errorf("应试三轮，每一轮都按先后：\n有 %q\n应为 %q", got, want)
	}
	if left, _ := filepath.Glob(filepath.Join(dir, "*")); len(left) != 0 {
		t.Errorf("没下成不该留下文件：%v", left)
	}
}
