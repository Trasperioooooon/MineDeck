package web

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"minedeck/internal/diskguard"
	"minedeck/internal/inst"
	"minedeck/internal/worldimport"
	wt "minedeck/internal/worldimport/worldtest"
)

func uploadWorld(t *testing.T, e *fullEnv, data []byte, remote bool) []byte {
	t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	part, err := mw.CreateFormFile("file", "map.zip")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = part.Write(data); err != nil {
		t.Fatal(err)
	}
	if err = mw.Close(); err != nil {
		t.Fatal(err)
	}
	return e.call(t, "POST", "/api/world/upload", body.String(), 200, func(r *http.Request) {
		r.Header.Set("Content-Type", mw.FormDataContentType())
		if remote {
			fromLAN(r)
		}
	}).Body.Bytes()
}

func TestWorldUploadSessionCleanup(t *testing.T) {
	for _, end := range []string{"重新登录", "退出登录", "清空会话"} {
		t.Run(end, func(t *testing.T) {
			e := newFullEnv(t)
			upload := func(remote bool) {
				uploadWorld(t, e, mdpackBytes(false), remote)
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

// 其他设备退出登录时，也清掉已经自然过期、自己还没再发请求的设备所留的地图。
func TestExpiredWorldUploadsOnOtherLogout(t *testing.T) {
	e := newFullEnv(t)
	rec, _ := sessions.Create("", "", false)
	cleaned := 0
	sessions.watchWorldUploads(rec.ID, func() { cleaned++ })
	sessions.mu.Lock()
	sessions.byID[rec.ID].ExpiresAt = time.Now().Add(-time.Hour)
	sessions.mu.Unlock()
	e.call(t, "POST", "/api/logout", "", 200, fromLAN)
	if cleaned != 1 {
		t.Fatalf("已过期会话的地图应释放一次，实际 %d", cleaned)
	}
}

// 用磁盘写入名额暂停复制。退出登录只释放向导，导入任务仍然需要读取上传包。
func TestWorldImportKeepsUploadThroughLogout(t *testing.T) {
	e := newFullEnv(t)
	// 26.1 本身就是新布局的版本边界，离线用例无需访问版本清单。
	const name = "测试地图"
	i, err := e.mgr.FinalizeCreate(inst.Settings{Name: name, Core: "vanilla", MC: "26.1", LaunchTarget: "jar:server.jar", JavaMajor: 25, JavaPath: "java"}, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	src := filepath.Join(dir, "input")
	if err := wt.Modern(src, wt.WorldOpts{Level: wt.LevelOpts{VersionName: "26.1", DataVersion: 4800}, Overworld: true, Tag: "new"}); err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(dir, "map.zip")
	if err := wt.ZipTree(archive, src, "map/", wt.ZipOpts{}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(archive)
	if err != nil {
		t.Fatal(err)
	}
	result := uploadWorld(t, e, data, true)
	var scan struct {
		Data worldimport.Scan `json:"data"`
	}
	if err := json.Unmarshal(result, &scan); err != nil || len(scan.Data.Candidates) != 1 {
		t.Fatalf("检测地图：%v %+v", err, scan.Data.Issues)
	}
	b, _ := json.Marshal(worldimport.PlanReq{ScanID: scan.Data.ID, Candidate: scan.Data.Candidates[0].ID, Inst: name})
	w := e.call(t, "POST", "/api/world/plan", string(b), 200, fromLAN)
	var plan struct {
		Data worldimport.Plan `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &plan); err != nil || plan.Data.Blocked {
		t.Fatalf("地图计划：%v %+v", err, plan.Data.Issues)
	}
	lease, err := diskguard.Acquire(t.Context(), i.Dir, diskguard.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer lease.Close()
	b, _ = json.Marshal(worldimport.ExecReq{PlanID: plan.Data.ID, Confirm: "replace", Acknowledge: true})
	w = e.call(t, "POST", "/api/world/import", string(b), 200, fromLAN)
	var run struct {
		Data struct {
			TaskID string `json:"taskId"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &run); err != nil {
		t.Fatal(err)
	}
	task := e.mgr.Tasks.Get(run.Data.TaskID)
	if task == nil {
		t.Fatal("没有创建任务")
	}
	e.call(t, "POST", "/api/logout", "", 200, fromLAN)
	files, err := os.ReadDir(worldimport.UploadDir())
	if err != nil || len(files) != 1 {
		t.Errorf("任务未结束时应保留上传地图：%v %v", files, err)
	}
	_ = lease.Close()
	select {
	case <-task.Done():
	case <-time.After(30 * time.Second):
		t.Fatal("导入超时")
	}
	if snap := task.Snapshot(); snap.Err != "" {
		t.Fatalf("导入失败：%s", snap.Err)
	}
	region := filepath.Join("dimensions", "minecraft", "overworld", "region", "r.0.0.mca")
	want, err := os.ReadFile(filepath.Join(src, region))
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(i.Dir, "world", region))
	if err != nil || !bytes.Equal(got, want) {
		t.Errorf("未正确导入区块：%v", err)
	}
	if files, err := os.ReadDir(worldimport.UploadDir()); err != nil || len(files) != 0 {
		t.Errorf("任务结束后应清除地图包：%v %v", files, err)
	}
}
