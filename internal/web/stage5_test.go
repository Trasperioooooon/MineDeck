package web

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"minedeck/internal/app"
)

func TestStage5Batch1RoutesEndToEnd(t *testing.T) {
	e := newFullEnv(t)

	// ---- C1: 全局自建 frps 配置 + serverFromSettings ----
	rec := e.call(t, "GET", "/api/app", "", 200)
	if !strings.Contains(rec.Body.String(), `"frpsAddr":""`) || !strings.Contains(rec.Body.String(), `"frpsTokenSet":false`) {
		t.Fatalf("GET /api/app 应带初始 frps 字段：%s", rec.Body)
	}
	e.call(t, "PUT", "/api/config", `{"frpsAddr":"frp.example.com","frpsPort":7000,"frpsToken":"frps-only-tok-999"}`, 403, fromLAN)
	rec = e.call(t, "PUT", "/api/config", `{"frpsAddr":"frp.example.com","frpsPort":7000,"frpsToken":"frps-only-tok-999"}`, 200)
	if !strings.Contains(rec.Body.String(), `"frpsAddr":"frp.example.com"`) || !strings.Contains(rec.Body.String(), `"frpsTokenSet":true`) || strings.Contains(rec.Body.String(), "frps-only-tok-999") {
		t.Fatalf("PUT /api/config 设置 frps 返回异常：%s", rec.Body)
	}
	// 新建使用全局设置的自建隧道（serverAddr="", serverPort=0）
	e.call(t, "POST", "/api/tunnels", `{"provider":"custom","name":"用设置","remotePort":25566,"localPort":25565}`, 200)
	tlist := e.call(t, "GET", "/api/tunnels", "", 200).Body.String()
	if !strings.Contains(tlist, `"serverFromSettings":true`) {
		t.Fatalf("GET /api/tunnels 应带 serverFromSettings:true：%s", tlist)
	}

	// ---- C2: POST /api/tasks/{id}/retry ----
	e.call(t, "POST", "/api/tasks/t999/retry", "", 404)
	wt, _ := e.mgr.Tasks.New("换地图", []string{"步"})
	wt.SetKind("world")
	wt.Fail(errors.New("坏档"))
	e.call(t, "POST", "/api/tasks/"+wt.ID()+"/retry", "", 409)
	tSnap := e.call(t, "GET", "/api/tasks/"+wt.ID(), "", 200).Body.String()
	if !strings.Contains(tSnap, `"canRetry":false`) {
		t.Fatalf("GET /api/tasks/{id} 应带 canRetry:false：%s", tSnap)
	}

	// ---- C3: POST /api/javas/check, POST /api/javas/redownload, GET /api/instances/{name}/diag ----
	e.call(t, "POST", "/api/javas/check", `{}`, 403, fromLAN)
	e.call(t, "POST", "/api/javas/check", `{"path":"C:\\not-in-list\\java.exe"}`, 400)
	e.call(t, "POST", "/api/javas/redownload", `{}`, 403, fromLAN)
	e.call(t, "POST", "/api/javas/redownload", `{"major":3}`, 400)

	// 往「生存服」（配便携 Java 17）控制台写入缺失 jvm.dll 的 JVM 报错，验证 GET /api/instances/生存服/diag 带出 javaBroken:{major:17}
	p17 := filepath.Join(app.RuntimesDir, "java-17", "bin", "java.exe")
	if err := os.MkdirAll(filepath.Dir(p17), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p17, []byte("fake"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := e.mgr.SetJava("生存服", 17, p17); err != nil {
		t.Fatal(err)
	}
	i, err := e.mgr.Get("生存服")
	if err != nil {
		t.Fatal(err)
	}
	i.Console.Append(`[MineDeck] 启动: D:\MineDeck\runtimes\java-17\bin\java.exe -jar server.jar nogui`)
	i.Console.Append("Error: missing `server' JVM at `D:\\MineDeck\\runtimes\\java-17\\bin\\server\\jvm.dll'.")
	i.Console.Append("Please install or use the JRE or JDK that contains these missing components.")
	i.Console.Append("[MineDeck] 服务器进程已退出（exit status 1）")
	diagBody := e.call(t, "GET", "/api/instances/%E7%94%9F%E5%AD%98%E6%9C%8D/diag", "", 200).Body.String()
	if !strings.Contains(diagBody, `"rule":"java-broken"`) || !strings.Contains(diagBody, `"javaBroken":{"major":17}`) {
		t.Fatalf("diag 应认出 java-broken 并带 javaBroken：{major:17}：%s", diagBody)
	}

	// ---- C4: GET /api/ai/settings readFiles & PUT /api/ai/read-files ----
	var aiResp struct {
		Data struct {
			ReadFiles string `json:"readFiles"`
		} `json:"data"`
	}
	if err := json.Unmarshal(e.call(t, "GET", "/api/ai/settings", "", 200).Body.Bytes(), &aiResp); err != nil {
		t.Fatal(err)
	}
	if aiResp.Data.ReadFiles != "ask" {
		t.Fatalf("默认 readFiles 应为 ask，实际 %q", aiResp.Data.ReadFiles)
	}
	e.call(t, "PUT", "/api/ai/read-files", `{"mode":"always"}`, 403, fromLAN)
	e.call(t, "PUT", "/api/ai/read-files", `{}`, 403, fromLAN)
	e.call(t, "PUT", "/api/ai/read-files", `{"mode":"bogus"}`, 400)
	if err := json.Unmarshal(e.call(t, "PUT", "/api/ai/read-files", `{"mode":"never"}`, 200).Body.Bytes(), &aiResp); err != nil {
		t.Fatal(err)
	}
	if aiResp.Data.ReadFiles != "never" {
		t.Fatalf("修改后 readFiles 应为 never，实际 %q", aiResp.Data.ReadFiles)
	}
}
