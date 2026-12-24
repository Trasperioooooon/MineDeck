package web

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"minedeck/internal/app"
)

// 交接包（.mdpack）三个端点的 HTTP 合同：上传落在缓存目录并回摘要、导入拿任务号、
// 导出在远程请求时忽略主机目录参数。导入任务本身要联网（瘦身的包要重新下载核心），
// 测试环境不许联网，任务会失败——这里只验证 HTTP 层把参数交给操作层时不出错。

// mdpackBytes 造一个内容最小的合法交接包。
func mdpackBytes(full bool) []byte {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	inst := `{"name":"A 的服","core":"vanilla","mc":"1.21.1","javaMajor":17,"xmxMb":2048,"xmsMb":1024,"launchTarget":"jar:server.jar","createdAt":"2026-01-01T00:00:00Z"}`
	mf := fmt.Sprintf(`{"formatVersion":1,"mode":"handover","minedeckVersion":%q,"exportedAt":"2026-11-10T00:00:00Z",`+
		`"instance":%s,"core":{"core":"vanilla","mc":"1.21.1","kind":"game"},`+
		`"mods":[],"plugins":[],"worldBytes":5,"excluded":[],"full":%v,"counts":{"files":2,"bytes":30}}`, "3.0.0", inst, full)
	w, _ := zw.Create("manifest.json")
	w.Write([]byte(mf))
	w, _ = zw.Create("instance/server.properties")
	w.Write([]byte("server-port=25570\nlevel-name=world\n"))
	w, _ = zw.Create("instance/world/level.dat")
	w.Write([]byte("level"))
	if full {
		w, _ = zw.Create("instance/server.jar")
		w.Write([]byte("fake server"))
		w, _ = zw.Create("instance/eula.txt")
		w.Write([]byte("eula=true\n"))
	}
	zw.Close()
	return buf.Bytes()
}

// uploadForm 发一次 multipart 上传，断言状态码，返回响应体。
func (e *fullEnv) uploadForm(t *testing.T, field, filename string, content []byte, want int) []byte {
	t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, err := mw.CreateFormFile(field, filename)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fw.Write(content); err != nil {
		t.Fatal(err)
	}
	mw.Close()
	req := httptest.NewRequest("POST", "/api/transfer/upload", bytes.NewReader(body.Bytes()))
	req.Host = "127.0.0.1"
	req.RemoteAddr = "127.0.0.1:52000"
	req.Header.Set("X-Token", Token)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)
	if rec.Code != want {
		t.Errorf("上传 %s：HTTP %d，应为 %d：%s", filename, rec.Code, want, rec.Body)
	}
	return rec.Body.Bytes()
}

// 同一刻传来的几个交接包各存各的。落盘的名字原来只用时间起，Windows 的时钟走得粗，两次赶在同一刻就重名，
// 后一次回 500「The file exists」（2026-12-22 在 CI 上偶发，挂在 TestUploadChecksTempDiskOnlyWhenSpoolingPossible）。
func TestTransferUploadsAtSameMomentKeepOwnFiles(t *testing.T) {
	e := newFullEnv(t)
	const n = 16
	bodies := make([][]byte, n)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			bodies[i] = e.uploadForm(t, "file", "pack.mdpack", mdpackBytes(true), 200)
		}()
	}
	close(start)
	wg.Wait()
	seen := map[string]bool{}
	for _, b := range bodies {
		var up struct {
			Data struct {
				File string `json:"file"`
			} `json:"data"`
		}
		if err := json.Unmarshal(b, &up); err != nil || up.Data.File == "" {
			t.Fatalf("上传响应缺 file 字段：%s", b)
		}
		if seen[up.Data.File] {
			t.Errorf("两次上传存成了同一个文件：%s", up.Data.File)
		}
		seen[up.Data.File] = true
		if !strings.EqualFold(filepath.Ext(up.Data.File), ".mdpack") {
			t.Errorf("导入只认 .mdpack，落盘的名字是 %s", up.Data.File)
		}
	}
}

func TestTransferRoutes(t *testing.T) {
	e := newFullEnv(t)
	ip := "/api/instances/%E7%94%9F%E5%AD%98%E6%9C%8D" // 生存服

	// 不是 .mdpack / .zip 的文件当场拒绝
	e.uploadForm(t, "file", "pack.rar", []byte("x"), 400)

	// 坏包（不是 zip）：报「打不开」
	bad := e.uploadForm(t, "file", "bad.mdpack", []byte("not a zip"), 400)
	if !strings.Contains(string(bad), "打不开") {
		t.Errorf("坏包的报错：%s", bad)
	}
	// 里面没有 manifest.json 的 zip 也拒绝
	e.uploadForm(t, "file", "plain.zip", mdpacklessZip(), 400)
	// 扩展名比整条文件名的上限还长（30 个汉字就够）：原来截短文件名时下标成了负数，处理函数直接崩掉，
	// multipart 的临时文件留在系统盘上不清。现在当成「不是交接包」正常拒绝
	e.uploadForm(t, "file", "x."+strings.Repeat("很长的扩展名", 20), mdpackBytes(true), 400)
	// 清单读得出、但这个版本处理不了的包（更新版本导出的）：拒绝，并且不留在缓存目录里
	var newer bytes.Buffer
	nz := zip.NewWriter(&newer)
	nw, _ := nz.Create("manifest.json")
	nw.Write([]byte(`{"formatVersion":9,"mode":"handover","instance":{"name":"x"},"core":{"core":"vanilla","mc":"1.21.1"}}`))
	nz.Close()
	if msg := e.uploadForm(t, "file", "newer.mdpack", newer.Bytes(), 400); !strings.Contains(string(msg), "升级") {
		t.Errorf("更新版本的包应提示升级：%s", msg)
	}
	if left, _ := os.ReadDir(filepath.Join(app.CacheDir, "transfer", "import")); len(left) != 0 {
		t.Errorf("被拒的上传不该留在缓存目录里：%v", left)
	}
	// 上传名里的冒号、路径、超长名字都不进落盘的文件名（落盘的名字是程序自己起的）
	odd := e.uploadForm(t, "file", `..\ab:c`+strings.Repeat("长", 200)+".mdpack", mdpackBytes(true), 200)
	var oddUp struct {
		Data struct {
			File string `json:"file"`
		} `json:"data"`
	}
	if err := json.Unmarshal(odd, &oddUp); err != nil || filepath.Dir(oddUp.Data.File) != filepath.Join(app.CacheDir, "transfer", "import") ||
		strings.ContainsAny(filepath.Base(oddUp.Data.File), ":长") {
		t.Errorf("落盘的文件名应由程序自己起：%s", odd)
	}
	os.Remove(oddUp.Data.File)

	// 正经包：上传 → 摘要（file 必须带回去，向导提交导入凭这个路径找包）
	var up struct {
		Data struct {
			File  string `json:"file"`
			Name  string `json:"name"`
			Core  string `json:"core"`
			MC    string `json:"mc"`
			Mode  string `json:"mode"`
			Port  int    `json:"port"`
			Full  bool   `json:"full"`
			Mods  int    `json:"mods"`
			World int64  `json:"worldBytes"`
		} `json:"data"`
	}
	upBody := e.uploadForm(t, "file", "pack.mdpack", mdpackBytes(true), 200)
	if err := json.Unmarshal(upBody, &up); err != nil {
		t.Fatalf("摘要不是 JSON：%s", upBody)
	}
	if up.Data.Name != "A 的服" || up.Data.Core != "vanilla" || up.Data.MC != "1.21.1" || !up.Data.Full || up.Data.Port != 25570 {
		t.Errorf("摘要不对：%s", upBody)
	}
	if up.Data.File == "" {
		t.Errorf("上传响应缺 file 字段（导入提交要凭它找包）：%s", upBody)
	}
	sumFile := filepath.Join(app.CacheDir, "transfer", "import")
	// 上传的文件确实落在缓存目录（操作层只认这个目录）
	ents, err := os.ReadDir(sumFile)
	if err != nil || len(ents) == 0 {
		t.Errorf("上传的文件没落缓存目录：%v", err)
	}
	var cachedFile string
	for _, en := range ents {
		if strings.HasSuffix(en.Name(), ".mdpack") && !strings.HasPrefix(en.Name(), "bad") && !strings.HasPrefix(en.Name(), "plain") {
			cachedFile = filepath.Join(sumFile, en.Name())
		}
	}
	if cachedFile == "" {
		t.Fatalf("缓存目录里找不到刚上传的包：%v", ents)
	}

	// 导入：重名拒
	dup := e.call(t, "POST", "/api/transfer/import", `{"file":"`+filepath.ToSlash(cachedFile)+`","name":"生存服","eula":true}`, 400)
	if !strings.Contains(dup.Body.String(), "已有同名的服务器") {
		t.Errorf("重名导入的报错：%s", dup.Body)
	}
	// 导入：文件不在上传目录里拒
	e.call(t, "POST", "/api/transfer/import", `{"file":"C:\\Windows\\evil.mdpack","name":"新服","eula":true}`, 400)
	// 导入：新名字拿任务号（任务联网下核心，测试里不许联网，会失败——HTTP 层给对任务号即可）
	start := e.call(t, "POST", "/api/transfer/import", `{"file":"`+filepath.ToSlash(cachedFile)+`","name":"接手服","eula":true}`, 200)
	var ir struct {
		Data struct {
			TaskID string `json:"taskId"`
			Pack   struct {
				Name string `json:"name"`
				MC   string `json:"mc"`
			} `json:"pack"`
		} `json:"data"`
	}
	if err := json.Unmarshal(start.Body.Bytes(), &ir); err != nil || ir.Data.TaskID == "" || ir.Data.Pack.Name != "A 的服" {
		t.Errorf("导入响应：%s (%v)", start.Body, err)
	}
	// 上传的包由导入任务收尾时删除；任务在测试环境里联网不成会失败，等它结束再走，
	// 免得后台还在写测试的临时目录
	deadline := time.Now().Add(45 * time.Second)
	for {
		task := e.call(t, "GET", "/api/tasks/"+ir.Data.TaskID, "", 200)
		if strings.Contains(task.Body.String(), `"ended":true`) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("导入任务没在时限内结束：%s", task.Body)
		}
		time.Sleep(50 * time.Millisecond)
	}
	if _, err := os.Stat(cachedFile); !os.IsNotExist(err) {
		t.Errorf("导入结束后上传的包该删掉")
	}

	// 导出：实例停着就能打包（不联网）；远程请求的 dest 被忽略，落缓存目录。
	// 同一台服务器一次只打一个包，所以一个任务结束了再发下一个。导出任务在本环境里不联网也跑得完
	// （打包的都是本地文件）：等它结束再往下走，也免得后台还在写测试的临时目录。
	for _, c := range []struct {
		uri  string
		body string
		opts []reqOpt
	}{
		{ip + "/transfer/export", `{"dest":"C:\\裸奔"}`, []reqOpt{fromLAN}},
		{ip + "/transfer/export", `{"full":true,"mode":"distributable"}`, nil},
	} {
		rec := e.call(t, "POST", c.uri, c.body, 200, c.opts...)
		var r struct {
			Data struct {
				TaskID string `json:"taskId"`
			} `json:"data"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &r); err != nil || r.Data.TaskID == "" {
			t.Fatalf("导出响应：%s (%v)", rec.Body, err)
		}
		deadline := time.Now().Add(15 * time.Second)
		for {
			body := e.call(t, "GET", "/api/tasks/"+r.Data.TaskID, "", 200).Body.String()
			if strings.Contains(body, `"ended":true`) {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("导出任务 %s 没在时限内结束", r.Data.TaskID)
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	// 打包方式不认识的直接拒
	e.call(t, "POST", ip+"/transfer/export", `{"mode":"别的什么"}`, 400)
	// 不存在的服务器直接报错
	e.call(t, "POST", "/api/instances/nope/transfer/export", `{}`, 400)

}

// mdpacklessZip 一个没有 manifest.json 的普通 zip。
func mdpacklessZip() []byte {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, _ := zw.Create("readme.txt")
	w.Write([]byte("只是个 zip"))
	zw.Close()
	return buf.Bytes()
}

// 超过上限的上传：要说清楚是太大了、上限多少、还有什么办法，而不是一句「上传解析失败: http: request body too large」。
// 两条路都要是这句话：请求头里写明了大小的（不等传完就拒），和没写大小、读到上限才发现的。拒掉以后上传目录里不留东西。
func TestUploadTooLargeSaysSo(t *testing.T) {
	e := newFullEnv(t)
	oldT, oldM := transferUploadLimit, modpackUploadLimit
	transferUploadLimit, modpackUploadLimit = 4096, 4096
	t.Cleanup(func() { transferUploadLimit, modpackUploadLimit = oldT, oldM })

	big := bytes.Repeat([]byte("x"), 2<<20) // 上限之外还有 1 MiB 留给表单头的余量，要超过它
	post := func(path, filename string, withLength bool) (int, string) {
		t.Helper()
		var body bytes.Buffer
		mw := multipart.NewWriter(&body)
		fw, _ := mw.CreateFormFile("file", filename)
		fw.Write(big)
		mw.WriteField("name", "太大的包")
		mw.Close()
		req := httptest.NewRequest("POST", path, io.NopCloser(bytes.NewReader(body.Bytes())))
		if withLength {
			req.ContentLength = int64(body.Len())
		} else {
			req.ContentLength = -1
		}
		req.Host = "127.0.0.1"
		req.RemoteAddr = "127.0.0.1:52000"
		req.Header.Set("X-Token", Token)
		req.Header.Set("Content-Type", mw.FormDataContentType())
		rec := httptest.NewRecorder()
		e.h.ServeHTTP(rec, req)
		return rec.Code, rec.Body.String()
	}
	for _, c := range []struct{ path, file, want string }{
		{"/api/transfer/upload", "big.mdpack", "超过了 8 GB 的上限"},
		{"/api/import/modpack", "big.zip", "超过了 4 GB 的上限"},
	} {
		for _, withLength := range []bool{true, false} {
			code, body := post(c.path, c.file, withLength)
			if code != http.StatusRequestEntityTooLarge || !strings.Contains(body, c.want) || strings.Contains(body, "too large") || strings.Contains(body, "解析失败") {
				t.Errorf("%s（请求头带大小=%v）：HTTP %d，%s", c.path, withLength, code, body)
			}
		}
	}
	if !strings.Contains(transferTooLarge, "选「接管本地服」") {
		t.Errorf("交接包太大时要告诉用户还有接管这条路：%s", transferTooLarge)
	}
	for _, sub := range []string{filepath.Join("transfer", "import"), "import"} {
		if ents, _ := os.ReadDir(filepath.Join(app.CacheDir, sub)); len(ents) != 0 {
			t.Errorf("被拒的上传不该在 %s 里留下文件：%d 个", sub, len(ents))
		}
	}
}

func TestTransferExportRetentionAndDownloadAuth(t *testing.T) {
	e := newFullEnv(t)
	ip := "/api/instances/%E7%94%9F%E5%AD%98%E6%9C%8D"

	defaultDir := filepath.Join(app.CacheDir, "transfer")
	remoteDir := filepath.Join(defaultDir, "remote-downloads")
	if err := os.MkdirAll(remoteDir, 0o755); err != nil {
		t.Fatal(err)
	}
	oldTime := time.Now().Add(-25 * time.Hour)
	defaultOld := filepath.Join(defaultDir, "old-local.mdpack")
	if err := os.WriteFile(defaultOld, []byte("keep-me"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(defaultOld, oldTime, oldTime); err != nil {
		t.Fatal(err)
	}
	remoteOld := filepath.Join(remoteDir, "old-remote.mdpack")
	if err := os.WriteFile(remoteOld, []byte("sweep-me"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(remoteOld, oldTime, oldTime); err != nil {
		t.Fatal(err)
	}

	waitExport := func(rec *httptest.ResponseRecorder) (string, string, string) {
		t.Helper()
		var resp struct {
			Data struct {
				TaskID string `json:"taskId"`
			} `json:"data"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil || resp.Data.TaskID == "" {
			t.Fatalf("导出响应异常：%s (%v)", rec.Body, err)
		}
		deadline := time.Now().Add(15 * time.Second)
		for {
			taskBody := e.call(t, "GET", "/api/tasks/"+resp.Data.TaskID, "", 200).Body.String()
			if strings.Contains(taskBody, `"ended":true`) {
				var tr struct {
					Data struct {
						Result string   `json:"result"`
						Err    string   `json:"err"`
						Log    []string `json:"log"`
					} `json:"data"`
				}
				if err := json.Unmarshal([]byte(taskBody), &tr); err != nil {
					t.Fatalf("解析任务响应失败：%v body=%s", err, taskBody)
				}
				if tr.Data.Err != "" {
					t.Fatalf("导出任务失败：%s", tr.Data.Err)
				}
				return resp.Data.TaskID, tr.Data.Result, strings.Join(tr.Data.Log, "\n")
			}
			if time.Now().After(deadline) {
				t.Fatalf("导出任务 %s 超时", resp.Data.TaskID)
			}
			time.Sleep(20 * time.Millisecond)
		}
	}

	// 1. 本机导出：写入默认 cache/transfer/，不清理默认目录下 25 小时前旧包
	restoreNonLinux := app.SetLinuxHeadlessForTest(false)
	localTaskID, localResult, _ := waitExport(e.call(t, "POST", ip+"/transfer/export", `{}`, 200))
	if filepath.Dir(localResult) != filepath.Clean(defaultDir) {
		t.Fatalf("本机默认导出应落默认缓存目录 %q，实际=%q", defaultDir, localResult)
	}
	if _, err := os.Stat(defaultOld); err != nil {
		t.Fatalf("默认目录 25h 旧交接包必须完好无损，err=%v", err)
	}
	if _, err := os.Stat(remoteOld); err != nil {
		t.Fatalf("本机导出不应提前清理 remote-downloads：%v", err)
	}

	// 2. 非 Linux 局域网（Local=false, RemoteAdmin=false）导出不走 remote-downloads，且下载被拒 403
	e.call(t, "GET", "/api/transfer/download/"+localTaskID, "", 403, fromLAN)
	restoreNonLinux()

	// 3. Linux 远程管理员（Local=false, RemoteAdmin=true）导出：写入 remote-downloads/、清理该目录 25h 旧包、保留默认目录旧包、打印 24h 提示，且下载返回 200
	t.Cleanup(app.SetLinuxHeadlessForTest(true))
	remoteTaskID, remoteResult, remoteLog := waitExport(e.call(t, "POST", ip+"/transfer/export", `{"dest":"C:\\ignored"}`, 200, fromLAN))
	if filepath.Dir(remoteResult) != filepath.Clean(remoteDir) {
		t.Fatalf("Linux 远程管理员导出应落专属子文件夹 %q，实际=%q", remoteDir, remoteResult)
	}
	if !strings.Contains(remoteLog, "远程管理导出的交接包将在服务器下载缓存中保留 24 小时，请及时下载") {
		t.Fatalf("Linux 远程管理员导出日志缺少 24 小时保留提示：%s", remoteLog)
	}
	if _, err := os.Stat(defaultOld); err != nil {
		t.Fatalf("远程管理员导出后默认目录 25h 旧包仍须完好无损，err=%v", err)
	}
	if _, err := os.Stat(remoteOld); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("remote-downloads 下 25h 旧包应被自动清理，err=%v", err)
	}
	dlRec := e.call(t, "GET", "/api/transfer/download/"+remoteTaskID, "", 200, fromLAN)
	if dlRec.Body.Len() == 0 {
		t.Fatal("Linux RemoteAdmin 下载交接包返回空响应体")
	}
}
