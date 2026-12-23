package web

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"minedeck/internal/app"
)

func TestStage5Batch1RoutesEndToEnd(t *testing.T) {
	e := newFullEnv(t)
	remoteAllowed := isRemoteAdminPlatformAllowed()

	// ---- C1: 全局自建 frps 配置 + serverFromSettings ----
	rec := e.call(t, "GET", "/api/app", "", 200)
	if !strings.Contains(rec.Body.String(), `"frpsAddr":""`) || !strings.Contains(rec.Body.String(), `"frpsTokenSet":false`) {
		t.Fatalf("GET /api/app 应带初始 frps 字段：%s", rec.Body)
	}
	e.call(t, "PUT", "/api/config", `{"frpsAddr":"frp.example.com","frpsPort":7000,"frpsToken":"frps-only-tok-999"}`, 401, fromLAN, noToken)
	if remoteAllowed {
		rec = e.call(t, "PUT", "/api/config", `{"frpsAddr":"frp.example.com","frpsPort":7000,"frpsToken":"frps-only-tok-999"}`, 200, fromLAN)
		if !strings.Contains(rec.Body.String(), `"frpsAddr":"frp.example.com"`) || !strings.Contains(rec.Body.String(), `"frpsTokenSet":true`) || strings.Contains(rec.Body.String(), "frps-only-tok-999") {
			t.Fatalf("远程管理员 PUT /api/config 设置 frps 返回异常：%s", rec.Body)
		}
	} else {
		e.call(t, "PUT", "/api/config", `{"frpsAddr":"frp.example.com","frpsPort":7000,"frpsToken":"frps-only-tok-999"}`, 403, fromLAN)
	}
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
	e.call(t, "POST", "/api/javas/check", `{}`, 401, fromLAN, noToken)
	if remoteAllowed {
		e.call(t, "POST", "/api/javas/check", `{}`, 400, fromLAN)
	} else {
		e.call(t, "POST", "/api/javas/check", `{}`, 403, fromLAN)
	}
	e.call(t, "POST", "/api/javas/check", `{"path":"C:\\not-in-list\\java.exe"}`, 400)
	e.call(t, "POST", "/api/javas/redownload", `{}`, 401, fromLAN, noToken)
	if remoteAllowed {
		e.call(t, "POST", "/api/javas/redownload", `{}`, 400, fromLAN)
	} else {
		e.call(t, "POST", "/api/javas/redownload", `{}`, 403, fromLAN)
	}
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

func TestStage5Batch2RoutesEndToEnd(t *testing.T) {
	e := newFullEnv(t)
	remoteAllowed := isRemoteAdminPlatformAllowed()

	// ---- B5-08: DELETE /api/trusted-hosts ----
	app.TrustHost("mediafilez.forgecdn.net", app.TrustScopeModpack)
	e.call(t, "DELETE", "/api/trusted-hosts?host=mediafilez.forgecdn.net", "", 401, fromLAN, noToken)
	if remoteAllowed {
		rec := e.call(t, "DELETE", "/api/trusted-hosts?host=mediafilez.forgecdn.net", "", 200, fromLAN)
		if !strings.Contains(rec.Body.String(), `"removed":true`) {
			t.Fatalf("远程管理员 DELETE /api/trusted-hosts 返回异常：%s", rec.Body)
		}
	} else {
		e.call(t, "DELETE", "/api/trusted-hosts?host=mediafilez.forgecdn.net", "", 403, fromLAN)
	}
	app.TrustHost("mediafilez.forgecdn.net", app.TrustScopeModpack)
	rec := e.call(t, "DELETE", "/api/trusted-hosts?host=mediafilez.forgecdn.net", "", 200)
	if !strings.Contains(rec.Body.String(), `"removed":true`) {
		t.Fatalf("DELETE /api/trusted-hosts 返回异常：%s", rec.Body)
	}

	// ---- B5-09: GET /api/cache & POST /api/cache/clean ----
	e.call(t, "GET", "/api/cache", "", 200)
	e.call(t, "POST", "/api/cache/clean", "", 401, fromLAN, noToken)
	if remoteAllowed {
		rec = e.call(t, "POST", "/api/cache/clean", "", 200, fromLAN)
		if !strings.Contains(rec.Body.String(), `"total":0`) {
			t.Fatalf("远程管理员 POST /api/cache/clean 返回异常：%s", rec.Body)
		}
	} else {
		e.call(t, "POST", "/api/cache/clean", "", 403, fromLAN)
	}
	rec = e.call(t, "POST", "/api/cache/clean", "", 200)
	if !strings.Contains(rec.Body.String(), `"total":0`) {
		t.Fatalf("POST /api/cache/clean 返回异常：%s", rec.Body)
	}

	// ---- B5-15: GET /api/update/status ----
	rec = e.call(t, "GET", "/api/update/status", "", 200)
	if !strings.Contains(rec.Body.String(), `"phase":"idle"`) {
		t.Fatalf("GET /api/update/status 返回异常：%s", rec.Body)
	}

	// ---- B5-11: POST /api/javas/download ----
	e.call(t, "POST", "/api/javas/download", `{"major":21}`, 401, fromLAN, noToken)
	if remoteAllowed {
		e.call(t, "POST", "/api/javas/download", `{"major":3}`, 400, fromLAN)
	} else {
		e.call(t, "POST", "/api/javas/download", `{"major":3}`, 403, fromLAN)
	}
	e.call(t, "POST", "/api/javas/download", `{"major":3}`, 400)

	// ---- B5-17: POST /api/bg & DELETE /api/bg/{name} ----
	pngBytes := "\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR\x00\x00\x00\x01\x00\x00\x00\x01\x08\x02\x00\x00\x00\x90wS\xde"
	e.call(t, "POST", "/api/bg?name=sky.png", pngBytes, 401, fromLAN, noToken)
	if remoteAllowed {
		rec = e.call(t, "POST", "/api/bg?name=remote-sky.png", pngBytes, 200, fromLAN)
		if !strings.Contains(rec.Body.String(), `"name":"remote-sky.png"`) {
			t.Fatalf("远程管理员 POST /api/bg 返回异常：%s", rec.Body)
		}
		e.call(t, "DELETE", "/api/bg/remote-sky.png", "", 401, fromLAN, noToken)
		rec = e.call(t, "DELETE", "/api/bg/remote-sky.png", "", 200, fromLAN)
		if !strings.Contains(rec.Body.String(), `"removed":true`) {
			t.Fatalf("远程管理员 DELETE /api/bg/remote-sky.png 返回异常：%s", rec.Body)
		}
	} else {
		e.call(t, "POST", "/api/bg?name=remote-sky.png", pngBytes, 403, fromLAN)
		e.call(t, "DELETE", "/api/bg/remote-sky.png", "", 401, fromLAN, noToken)
		e.call(t, "DELETE", "/api/bg/remote-sky.png", "", 403, fromLAN)
	}
	e.call(t, "POST", "/api/bg?name=bad.svg", "<svg></svg>", 400)
	rec = e.call(t, "POST", "/api/bg?name=sky.png", pngBytes, 200)
	if !strings.Contains(rec.Body.String(), `"name":"sky.png"`) {
		t.Fatalf("POST /api/bg 返回异常：%s", rec.Body)
	}
	rec = e.call(t, "DELETE", "/api/bg/sky.png", "", 200)
	if !strings.Contains(rec.Body.String(), `"removed":true`) {
		t.Fatalf("DELETE /api/bg/sky.png 返回异常：%s", rec.Body)
	}

	// ---- B5-20: GET /api/relocate/check & POST /api/relocate ----
	if runtime.GOOS == "linux" {
		e.call(t, "GET", "/api/relocate/check", "", 400)
	} else {
		e.call(t, "GET", "/api/relocate/check", "", 200)
	}
	e.call(t, "POST", "/api/relocate", `{"destDir":"D:\\MineDeck"}`, 403, fromLAN)
	e.call(t, "POST", "/api/relocate", `{}`, 400)

	// ---- B5-03: 隧道名称超长与重名拦截 ----
	e.call(t, "POST", "/api/tunnels", `{"provider":"custom","name":"同名测试","serverAddr":"frp.example.com","serverPort":7000,"remotePort":25566,"localPort":25565}`, 200)
	e.call(t, "POST", "/api/tunnels", `{"provider":"custom","name":"同名测试","serverAddr":"frp.example.com","serverPort":7000,"remotePort":25567,"localPort":25565}`, 400)
	e.call(t, "POST", "/api/tunnels", `{"provider":"custom","name":"1234567890123456789012345678901","serverAddr":"frp.example.com","serverPort":7000,"remotePort":25568,"localPort":25565}`, 400)

	// ---- B5-13: 停用 AI 后 GET /api/app 带 aiDisabled:true ----
	e.call(t, "PUT", "/api/ai/profiles", `{"preset":"deepseek","activate":true}`, 200)
	e.call(t, "DELETE", "/api/ai/profiles/"+e.aiSettings(t).Data.Active, "", 200)
	appBody := e.call(t, "GET", "/api/app", "", 200).Body.String()
	if !strings.Contains(appBody, `"aiDisabled":true`) {
		t.Fatalf("停用 AI 后 GET /api/app 应带 aiDisabled:true：%s", appBody)
	}
}
