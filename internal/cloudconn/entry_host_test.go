package cloudconn

import (
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"minedeck/internal/cloudssh/sshtest"
)

// entryBody 打开一次性入口，返回那一页的正文（只读正文，不往日志里写入口地址）。
func entryBody(t *testing.T, url string) string {
	t.Helper()
	req, _ := http.NewRequest("GET", url, nil)
	req.Header.Set("Sec-Fetch-Site", "same-site")
	res, err := (&http.Client{Timeout: 3 * time.Second}).Do(req)
	if err != nil {
		t.Fatal("入口请求失败")
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	if res.StatusCode != 200 {
		t.Fatalf("入口返回 %d", res.StatusCode)
	}
	return string(b)
}

// 两种连法开中转口时都把本机保存的主机名交给入口，远端界面拿去在联机页显示公网地址。
// 测试里两种远端都在 127.0.0.1 上，所以只能看到 addr=127.0.0.1；带不带、编码对不对由 cloudrelay 的用例管。
func TestEntryCarriesServerHost(t *testing.T) {
	t.Run("url", func(t *testing.T) {
		r := newRemote(t, false)
		m, _ := setup(t)
		id := add(t, "甲", r.URL)
		connect(t, m, id, testPassword, nil, Connected)
		if body := entryBody(t, entry(t, m, id)); !strings.Contains(body, `/?embed=cloud\u0026addr=127.0.0.1"`) {
			t.Fatalf("入口没有带上访问地址的主机名：%s", body)
		}
	})
	t.Run("ssh", func(t *testing.T) {
		r := newSSHRemote(t, false)
		peer := r.serveSSH(t, sshtest.Options{Exec: func() sshtest.ExecResult { return sshtest.ExecResult{Stdout: r.line} }})
		m, _ := trustedSSH(t, peer)
		id := addSSH(t, sshSettings(peer))
		sshConnect(t, m, id, sshPasswordInput(), Connected)
		if body := entryBody(t, entry(t, m, id)); !strings.Contains(body, `/?embed=cloud\u0026addr=127.0.0.1"`) {
			t.Fatalf("入口没有带上 SSH 主机：%s", body)
		}
	})
}
