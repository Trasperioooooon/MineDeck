package web

import (
	"bytes"
	"mime/multipart"
	"net/http"
	"os"
	"testing"
	"time"

	"minedeck/internal/worldimport"
)

func TestWorldUploadSessionCleanup(t *testing.T) {
	for _, end := range []string{"重新登录", "退出登录", "清空会话"} {
		t.Run(end, func(t *testing.T) {
			e := newFullEnv(t)
			upload := func(remote bool) {
				t.Helper()
				var body bytes.Buffer
				mw := multipart.NewWriter(&body)
				part, err := mw.CreateFormFile("file", "map.zip")
				if err != nil {
					t.Fatal(err)
				}
				if _, err = part.Write(mdpackBytes(false)); err != nil {
					t.Fatal(err)
				}
				if err = mw.Close(); err != nil {
					t.Fatal(err)
				}
				e.call(t, "POST", "/api/world/upload", body.String(), 200, func(r *http.Request) {
					r.Header.Set("Content-Type", mw.FormDataContentType())
					if remote {
						fromLAN(r)
					}
				})
			}
			count := func(want int) {
				t.Helper()
				files, err := os.ReadDir(worldimport.UploadDir())
				if err != nil || len(files) != want {
					t.Fatalf("应剩 %d 个上传文件，实际 %d，%v", want, len(files), err)
				}
			}
			upload(false)
			upload(true)
			upload(true)
			count(3)
			switch end {
			case "重新登录":
				sessions.mu.Lock()
				for _, rec := range sessions.byID {
					rec.ExpiresAt = time.Now().Add(-time.Hour)
				}
				sessions.mu.Unlock()
				e.call(t, "POST", "/api/login", `{"password":"`+lanPass+`"}`, 200, fromLAN, noToken)
			case "退出登录":
				e.call(t, "POST", "/api/logout", "", 200, fromLAN)
			case "清空会话":
				sessions.ClearAll("", "", "")
			}
			count(1)
		})
	}
}

func TestWorldUploadFinishedAfterLogout(t *testing.T) {
	e := newFullEnv(t)
	list := sessions.List()
	if len(list) != 1 || e.lanCookie == nil {
		t.Fatal("需要一个已登录会话")
	}
	id := list[0].ID
	other, _ := sessions.Create("", "", false)
	cleaned := 0
	sessions.watchWorldUploads(other.ID, func() { cleaned++ })
	e.call(t, "POST", "/api/logout", "", 200, fromLAN)
	sessions.watchWorldUploads(id, func() { cleaned++ })
	if cleaned != 1 {
		t.Fatalf("应只清理上传结束前已经退出的会话，实际清理 %d 次", cleaned)
	}
	sessions.Revoke(other.ID, "", "", "", "")
	if cleaned != 2 {
		t.Fatal("另一会话退出时没有释放上传")
	}
}
