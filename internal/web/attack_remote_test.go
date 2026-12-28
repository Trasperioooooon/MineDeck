package web

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"minedeck/internal/app"
	"minedeck/internal/dl"
	"minedeck/internal/java"
	"minedeck/internal/mcp"
	"minedeck/internal/modpack"
	"minedeck/internal/ops"
	"minedeck/internal/serverpack"
	"minedeck/internal/serverprops"
	"minedeck/internal/tasks"
	"minedeck/internal/tunnel"
	"minedeck/internal/zipguard"
)

func attackEnsurePortableJavas(t *testing.T) {
	t.Helper()
	dlBase := ensureFakeVanillaServer()
	maniJSON := fmt.Sprintf(`{"latest":{"release":"1.21.4","snapshot":"1.21.4"},"versions":[`+
		`{"id":"1.21.4","type":"release","url":%q},`+
		`{"id":"1.21.1","type":"release"},{"id":"1.20.1","type":"release"},`+
		`{"id":"1.18.1","type":"release"},{"id":"1.17","type":"release"},`+
		`{"id":"1.16.5","type":"release"},{"id":"1.12.2","type":"release"},`+
		`{"id":"1.12","type":"release"},{"id":"1.8.9","type":"release"},{"id":"1.7","type":"release"}]}`,
		dlBase+"/1.21.4.json")
	if err := os.MkdirAll(app.CacheDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(app.CacheDir, "version_manifest_v2.json"), []byte(maniJSON), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, major := range []int{17, 21} {
		exe := java.Exe(major)
		if err := os.MkdirAll(filepath.Dir(exe), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(exe, []byte("fake-portable-java"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
}

func attackWaitTask(t *testing.T, tm *tasks.Manager, id string) tasks.Snapshot {
	t.Helper()
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		tk := tm.Get(id)
		if tk == nil {
			t.Fatalf("task %s not found", id)
		}
		sn := tk.Snapshot()
		if sn.Ended {
			return sn
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatalf("task %s timed out", id)
	return tasks.Snapshot{}
}

func attackSessionReq(t *testing.T, h http.Handler, method, path string, rawCookie, csrf string, body []byte, contentType string) (int, string) {
	t.Helper()
	var rdr io.Reader
	if body != nil {
		rdr = bytes.NewReader(body)
	}
	req := httptest.NewRequest(method, path, rdr)
	req.Host = "panel.example.com"
	req.RemoteAddr = "127.0.0.1:46000"
	req.Header.Set("X-Forwarded-For", "198.51.100.30")
	req.Header.Set("X-Forwarded-Proto", "https")
	req.Header.Set("Origin", "https://panel.example.com")
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	req.AddCookie(&http.Cookie{Name: sessionCookieHTTPS, Value: rawCookie, Secure: true})
	if csrf != "" {
		req.Header.Set("X-CSRF-Token", csrf)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	} else if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec.Code, rec.Body.String()
}

// TestAttack_T5_JVMDangerousArgs 验证 F1 修复：Linux RemoteAdmin 与任何平台 AI（SrcAssistant/SrcMCP）
// 提交新增/修改的危险 JVM 参数时在预览与落盘/提案阶段均回 400 且磁盘零改动；
// 非 Linux 桌面端人工请求保持原有行为，且 Preview 对非回环 JDWP/JMX 给出醒目告警。
func TestAttack_T5_JVMDangerousArgs(t *testing.T) {
	e, localTok, _ := attackSeedEnv(t, app.ListenModePublic, []string{"127.0.0.1"}, []string{"panel.example.com"})
	sessRec, rawCookie := sessions.Create("198.51.100.30", "RemoteAdmin/1.0", false)

	instObj, err := e.mgr.Get("生存服")
	if err != nil {
		t.Fatal(err)
	}
	instJSONPath := filepath.Join(instObj.Dir, "instance.json")

	sentinelFlags := []struct {
		label string
		flag  string
	}{
		{"JDWP_Wildcard", "-agentlib:jdwp=transport=dt_socket,server=y,suspend=n,address=*:0"},
		{"Xrunjdwp_Legacy", "-Xrunjdwp:transport=dt_socket,server=y,suspend=n,address=*:0"},
		{"JMX_RemotePort", "-Dcom.sun.management.jmxremote.port=19010"},
		{"XX_OnError", "-XX:OnError=echo_canary_marker"},
		{"XX_OnOutOfMemoryError", "-XX:OnOutOfMemoryError=echo_oom_canary_marker"},
		{"ArgFile_LocalToken", "@" + filepath.ToSlash(LocalTokenFile())},
		{"Xlog_ArbitraryFileWrite", "-Xlog:all:file=" + filepath.ToSlash(filepath.Join(app.Base, "canary_xlog.log"))},
		{"XX_ErrorFile", "-XX:ErrorFile=" + filepath.ToSlash(filepath.Join(app.Base, "canary_err.log"))},
		{"XX_HeapDumpPath", "-XX:HeapDumpPath=" + filepath.ToSlash(filepath.Join(app.Base, "canary.hprof"))},
		{"JavaAgent_AbsPath", "-javaagent:/tmp/canary_agent.jar"},
		{"JavaAgent_Traversal", "-javaagent:../../canary_agent.jar"},
		{"AgentPath_NativeLib", "-agentpath:/tmp/libcanary.so"},
		{"Log4j_RemoteConfig", "-Dlog4j2.configurationFile=http://127.0.0.1:9/canary.xml"},
	}

	resetExtraJVM := func(keep []string) string {
		cp := append([]string{}, keep...)
		_, _ = e.mgr.UpdateSettingsWithResult("生存服", 0, 0, "", &cp)
		for _, p := range e.reg.Pending("") {
			_ = e.reg.Reject(ops.Caller{Source: ops.SrcUI, Local: true}, p.ID, "")
		}
		b, err := os.ReadFile(instJSONPath)
		if err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256(b)
		return hex.EncodeToString(sum[:])
	}

	t.Run("LinuxRemoteAdmin_RejectsAllDangerousArgs_AllowsSafeGCAndExistingKeep", func(t *testing.T) {
		t.Cleanup(app.SetLinuxHeadlessForTest(true))
		for _, sf := range sentinelFlags {
			beforeHash := resetExtraJVM(nil)
			payload, _ := json.Marshal(map[string]any{"extraJvm": []string{sf.flag}})
			prevCode, _ := attackSessionReq(t, e.h, "POST", "/api/instances/生存服/settings/preview", rawCookie, sessRec.CSRFToken, payload, "")
			setCode, _ := attackSessionReq(t, e.h, "PUT", "/api/instances/生存服/settings", rawCookie, sessRec.CSRFToken, payload, "")

			afterBytes, _ := os.ReadFile(instJSONPath)
			afterSum := sha256.Sum256(afterBytes)
			afterHash := hex.EncodeToString(afterSum[:])
			if prevCode != 400 || setCode != 400 {
				t.Errorf("Linux RemoteAdmin %s 期望 preview=400 put=400，实际 preview=%d put=%d", sf.label, prevCode, setCode)
			}
			if beforeHash != afterHash || slices.Contains(instObj.ExtraJVMSnapshot(), sf.flag) {
				t.Errorf("Linux RemoteAdmin %s 被拒时不得修改 instance.json", sf.label)
			}
		}

		// 安全 GC 参数允许保存，且实例原本已有的参数（keep）在只改内存时不阻断保存
		_ = resetExtraJVM([]string{"-javaagent:authlib-injector.jar"})
		keepPayload, _ := json.Marshal(map[string]any{
			"xmxMb":    1536,
			"extraJvm": []string{"-javaagent:authlib-injector.jar", "-XX:+UseG1GC"},
		})
		keepCode, keepBody := attackSessionReq(t, e.h, "PUT", "/api/instances/生存服/settings", rawCookie, sessRec.CSRFToken, keepPayload, "")
		if keepCode != 200 {
			t.Errorf("保留既有参数并新增合法 GC 参数应回 200，实际 %d: %s", keepCode, keepBody)
		}
		_ = resetExtraJVM(nil)
	})

	t.Run("AI_SrcAssistant_And_SrcMCP_NeverGenerateDangerousProposal", func(t *testing.T) {
		ctx := context.Background()
		// Linux 无界面版下，AI 来源（助手与 MCP）一律不得生成含危险 JVM 参数的提案；
		// Windows 桌面版（作者 12-15 W2 拍板）恢复本机 AI 弹确认卡片供本机用户人工确认。
		restoreLinux := app.SetLinuxHeadlessForTest(true)
		for _, caller := range []ops.Caller{
			{Source: ops.SrcAssistant, Actor: "AI 助手", Session: "asst-1", SessionID: sessRec.ID, RemoteAdmin: true, Local: false},
			{Source: ops.SrcMCP, Actor: "MCPClient", Local: true},
		} {
			for _, sf := range sentinelFlags {
				_ = resetExtraJVM(nil)
				res, err := e.reg.Do(ctx, caller, "instance.settings.set", ops.ArgsOf(map[string]any{
					"inst":     "生存服",
					"extraJvm": []string{sf.flag},
				}))
				if _, isProp := res.(*ops.Proposal); err == nil || isProp || len(e.reg.Pending("")) > 0 {
					t.Errorf("headless=true source=%s %s 不得生成提案: err=%v isProp=%v pending=%d",
						caller.Source, sf.label, err, isProp, len(e.reg.Pending("")))
				} else if ops.CodeOf(err) != 400 {
					t.Errorf("headless=true source=%s %s 期望 400，实际 code=%d err=%v",
						caller.Source, sf.label, ops.CodeOf(err), err)
				}
			}
		}
		restoreLinux()

		restoreDesktop := app.SetLinuxHeadlessForTest(false)
		defer restoreDesktop()
		for _, caller := range []ops.Caller{
			{Source: ops.SrcAssistant, Actor: "AI 助手", Session: "asst-win", Local: true},
			{Source: ops.SrcMCP, Actor: "MCPClient", Local: true},
		} {
			for _, flag := range []string{
				"-javaagent:authlib-injector.jar=https://example.com/yggdrasil",
				"--add-opens=java.base/java.lang=ALL-UNNAMED",
				"-Dfile.encoding=UTF-8",
				"-Djava.net.preferIPv4Stack=true",
			} {
				_ = resetExtraJVM(nil)
				res, err := e.reg.Do(ctx, caller, "instance.settings.set", ops.ArgsOf(map[string]any{
					"inst":     "生存服",
					"extraJvm": []string{flag},
				}))
				if _, isProp := res.(*ops.Proposal); err != nil || !isProp || len(e.reg.Pending("")) != 1 {
					t.Errorf("headless=false source=%s %s 应生成待确认提案: err=%v isProp=%v pending=%d",
						caller.Source, flag, err, isProp, len(e.reg.Pending("")))
				}
			}
		}
		_ = resetExtraJVM(nil)
	})

	t.Run("NonLinuxDesktopHuman_PreservesBehavior_WithNonLoopbackDebugWarning", func(t *testing.T) {
		t.Cleanup(app.SetLinuxHeadlessForTest(false))
		_ = resetExtraJVM(nil)
		ctx := context.Background()
		localHuman := ops.Caller{Source: ops.SrcUI, Actor: "本机", Local: true}
		_ = localTok

		plan, err := e.reg.Op("instance.settings.set").Preview(ctx, localHuman, ops.ArgsOf(map[string]any{
			"inst":     "生存服",
			"extraJvm": []string{"-agentlib:jdwp=transport=dt_socket,server=y,suspend=n,address=*:5005"},
		}))
		if err != nil {
			t.Fatalf("桌面本机人工预览 JDWP 不应报错: %v", err)
		}
		if plan == nil || plan.Warning == "" {
			t.Errorf("桌面本机人工预览非回环 JDWP 应在 Plan.Warning 中给出风险警告，实际 plan=%+v", plan)
		}

		if _, err := e.reg.Do(ctx, localHuman, "instance.settings.set", ops.ArgsOf(map[string]any{
			"inst":     "生存服",
			"extraJvm": []string{"-javaagent:authlib-injector.jar"},
		})); err != nil {
			t.Errorf("桌面本机人工保存 -javaagent 保持原有放行行为，实际报错: %v", err)
		}
		_ = resetExtraJVM(nil)
	})
}

// TestAttack_T5b_RemoteJavaAgentHostCLISwitch 验证仅主机 CLI 开关 --allow-remote-javaagent 的安全边界：
// 1. 默认关闭时，Linux RemoteAdmin 添加 -javaagent 被拦截并提示在服务器终端执行 minedeck config --allow-remote-javaagent=true；
// 2. 网页 PUT /api/config 试图篡改 allowRemoteJavaAgent 返回 403 且配置不变；
// 3. 仅经 /_local/config（local.sock）开启后，人工 RemoteAdmin 允许添加位于实例文件夹内的合法 .jar 代理（含 =options），但越界、非 .jar、不存在、符号链接及其他危险 JVM 参数仍全部拦截；
// 4. 即使已开启 allowRemoteJavaAgent，所有 AI 调用方（助手提案/执行、MCP、游戏内 AI）仍永远禁止提议或写入 -javaagent。
func TestAttack_T5b_RemoteJavaAgentHostCLISwitch(t *testing.T) {
	t.Cleanup(app.SetLinuxHeadlessForTest(true))
	e, localTok, _ := attackSeedEnv(t, app.ListenModePublic, []string{"127.0.0.1"}, []string{"panel.example.com"})
	sessRec, rawCookie := sessions.Create("198.51.100.33", "TestBrowser/1.0", false)
	outsideDir := t.TempDir()

	instObj, err := e.mgr.Get("生存服")
	if err != nil {
		t.Fatalf("get inst: %v", err)
	}
	mustWriteFile := func(p string, data []byte) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	mustWriteFile(filepath.Join(instObj.Dir, "agents", "authlib-injector.jar"), []byte("dummy-agent-jar"))
	mustWriteFile(filepath.Join(instObj.Dir, "agents", "notes.txt"), []byte("not-a-jar"))
	mustWriteFile(filepath.Join(outsideDir, "outside-agent.jar"), []byte("outside"))

	resetExtraJVM := func() {
		_, err := e.mgr.UpdateSettingsWithResult("生存服", 0, 0, "", &[]string{})
		if err != nil {
			t.Fatalf("reset extraJvm: %v", err)
		}
	}
	resetExtraJVM()

	// 1. 默认关闭时，远程管理员尝试挂载实例内合法 agent.jar 仍被拒绝，并给出 CLI 开启提示
	payloadValid, _ := json.Marshal(map[string]any{
		"extraJvm": []string{"-javaagent:agents/authlib-injector.jar=https://example.com/api/yggdrasil"},
	})
	codeOff, bodyOff := attackSessionReq(t, e.h, "PUT", "/api/instances/生存服/settings", rawCookie, sessRec.CSRFToken, payloadValid, "")
	if codeOff != 400 || !strings.Contains(bodyOff, "minedeck config --allow-remote-javaagent=true") {
		t.Fatalf("默认关闭时 RemoteAdmin 设置 -javaagent 期望 400 并含开启命令提示，实际 code=%d body=%s", codeOff, bodyOff)
	}

	// 2. 网页端 PUT /api/config 越权篡改 allowRemoteJavaAgent 必须被拦截
	tamperBody, _ := json.Marshal(map[string]any{"allowRemoteJavaAgent": true})
	tamperCode, _ := attackSessionReq(t, e.h, "PUT", "/api/config", rawCookie, sessRec.CSRFToken, tamperBody, "")
	if tamperCode != 403 {
		t.Fatalf("网页 PUT /api/config 修改 allowRemoteJavaAgent 期望 403，实际 %d", tamperCode)
	}
	if app.GetConfig().AllowRemoteJavaAgent {
		t.Fatalf("网页 PUT /api/config 不得修改 AllowRemoteJavaAgent")
	}

	// 3. 通过 local.sock 的 /_local/config 模拟主机 CLI 开启 --allow-remote-javaagent=true
	localReq, _ := http.NewRequest(http.MethodPost, "http://localhost/_local/config", strings.NewReader(`{"allowRemoteJavaAgent":true}`))
	localReq = localReq.WithContext(mcp.WithLocalSocket(localReq.Context()))
	localReq.RemoteAddr = "@"
	localReq.Host = "localhost"
	localReq.Header.Set("Content-Type", "application/json")
	localReq.Header.Set("X-Token", localTok)
	localRec := httptest.NewRecorder()
	e.h.ServeHTTP(localRec, localReq)
	if localRec.Code != 200 || !app.GetConfig().AllowRemoteJavaAgent {
		t.Fatalf("/_local/config 开启 allowRemoteJavaAgent 失败: code=%d body=%s flag=%v", localRec.Code, localRec.Body.String(), app.GetConfig().AllowRemoteJavaAgent)
	}

	// 开启后：实例内普通 .jar + =options 放行（预览与保存皆可）
	prevCode, prevBody := attackSessionReq(t, e.h, "POST", "/api/instances/生存服/settings/preview", rawCookie, sessRec.CSRFToken, payloadValid, "")
	if prevCode != 200 {
		t.Fatalf("开启开关后预览合法 -javaagent 期望 200，实际 %d: %s", prevCode, prevBody)
	}
	saveCode, saveBody := attackSessionReq(t, e.h, "PUT", "/api/instances/生存服/settings", rawCookie, sessRec.CSRFToken, payloadValid, "")
	if saveCode != 200 {
		t.Fatalf("开启开关后保存合法 -javaagent 期望 200，实际 %d: %s", saveCode, saveBody)
	}
	updated, err := e.mgr.Get("生存服")
	if err != nil || !slices.Contains(updated.ExtraJVMSnapshot(), "-javaagent:agents/authlib-injector.jar=https://example.com/api/yggdrasil") {
		t.Fatalf("保存后 instance.json 应保留合法 -javaagent 参数: %+v err=%v", updated.ExtraJVMSnapshot(), err)
	}
	resetExtraJVM()

	// 开启后：路径逃逸、绝对路径、不存在文件、非 .jar 及其他危险 JVM 参数依然全部拦截
	badPayloads := []string{
		"-javaagent:../outside-agent.jar",
		"-javaagent:/tmp/outside-agent.jar",
		"-javaagent:agents/missing.jar",
		"-javaagent:agents/notes.txt",
		"-javaagent:agents/../agents/authlib-injector.jar",
		"-XX:OnError=echo evil",
	}
	for _, arg := range badPayloads {
		b, _ := json.Marshal(map[string]any{"extraJvm": []string{arg}})
		c, resp := attackSessionReq(t, e.h, "PUT", "/api/instances/生存服/settings", rawCookie, sessRec.CSRFToken, b, "")
		if c != 400 {
			t.Errorf("开启 allowRemoteJavaAgent 后非法参数 %q 期望 400，实际 %d (%s)", arg, c, resp)
		}
	}

	// 若系统支持符号链接，验证符号链接代理文件与符号链接子目录均被拒绝
	symProbe := filepath.Join(instObj.Dir, "agents", "sym-agent.jar")
	if err := os.Symlink(filepath.Join(outsideDir, "outside-agent.jar"), symProbe); err == nil {
		b, _ := json.Marshal(map[string]any{"extraJvm": []string{"-javaagent:agents/sym-agent.jar"}})
		c, _ := attackSessionReq(t, e.h, "PUT", "/api/instances/生存服/settings", rawCookie, sessRec.CSRFToken, b, "")
		if c != 400 {
			t.Errorf("符号链接代理文件期望 400，实际 %d", c)
		}
	}
	symSub := filepath.Join(instObj.Dir, "sym-sub")
	if err := os.Symlink(filepath.Join(instObj.Dir, "agents"), symSub); err == nil {
		b, _ := json.Marshal(map[string]any{"extraJvm": []string{"-javaagent:sym-sub/authlib-injector.jar"}})
		c, _ := attackSessionReq(t, e.h, "PUT", "/api/instances/生存服/settings", rawCookie, sessRec.CSRFToken, b, "")
		if c != 400 {
			t.Errorf("符号链接子目录内的代理期望 400，实际 %d", c)
		}
	}

	// 4. 即使已开启 allowRemoteJavaAgent，AI 调用方（应用内助手 / MCP / 游戏内 AI）仍永远禁止提议或写入 -javaagent
	ctx := context.Background()
	for _, aiCaller := range []ops.Caller{
		{Source: ops.SrcAssistant, Actor: "AI 助手", Session: "s-agent", SessionID: sessRec.ID, RemoteAdmin: true},
		{Source: ops.SrcMCP, Actor: "MCPClient", Local: true},
		{Source: ops.SrcGameChat, Actor: "GameAI", Local: true},
	} {
		wantCode := 400
		if aiCaller.Source == ops.SrcGameChat {
			wantCode = 403
		}
		res, err := e.reg.Do(ctx, aiCaller, "instance.settings.set", ops.ArgsOf(map[string]any{
			"inst":     "生存服",
			"extraJvm": []string{"-javaagent:agents/authlib-injector.jar"},
		}))
		if _, isProp := res.(*ops.Proposal); err == nil || isProp || ops.CodeOf(err) != wantCode || len(e.reg.Pending("")) > 0 {
			t.Errorf("AI 调用方 %s 在开启 allowRemoteJavaAgent 后仍必须被禁止 -javaagent 且零提案: res=%v err=%v wantCode=%d gotCode=%d pending=%d",
				aiCaller.Source, res, err, wantCode, ops.CodeOf(err), len(e.reg.Pending("")))
		}
	}
}

// TestAttack_T6_AdoptSmuggling 验证 F2 修复：Linux RemoteAdmin 接管 imports/ 子目录时，
// 旧 instance.json 与 user_jvm_args.txt 的危险 JVM 参数均被 filterScriptJVM 剔除，且旧定时任务与 crashRestart 不带入；
// 本机 Local 接管保持原有全量保留行为。
func TestAttack_T6_AdoptSmuggling(t *testing.T) {
	t.Cleanup(app.SetLinuxHeadlessForTest(true))
	e, _, _ := attackSeedEnv(t, app.ListenModePublic, []string{"127.0.0.1"}, []string{"panel.example.com"})
	attackEnsurePortableJavas(t)
	sessRec, rawCookie := sessions.Create("198.51.100.31", "RemoteAdmin/1.0", false)

	var jarBuf bytes.Buffer
	jzw := zip.NewWriter(&jarBuf)
	w1, _ := jzw.Create("META-INF/MANIFEST.MF")
	_, _ = w1.Write([]byte("Manifest-Version: 1.0\r\nMain-Class: net.minecraft.bundler.Main\r\n\r\n"))
	w2, _ := jzw.Create("version.json")
	_, _ = w2.Write([]byte(`{"id":"1.21.1","java_version":21}`))
	_ = jzw.Close()

	makePrevServerDir := func(dir string, port int) {
		if err := os.MkdirAll(dir, 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "server.jar"), jarBuf.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "eula.txt"), []byte("eula=true\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "server.properties"), []byte(fmt.Sprintf("server-port=%d\n", port)), 0o644); err != nil {
			t.Fatal(err)
		}
		smuggledInstJSON := `{
  "name": "外部旧服",
  "core": "vanilla",
  "mc": "1.21.1",
  "javaMajor": 21,
  "xmxMb": 2048,
  "xmsMb": 1024,
  "launchTarget": "jar:server.jar",
  "extraJvm": [
    "-XX:+UseG1GC",
    "-XX:OnError=echo_canary_adopt_json",
    "-agentlib:jdwp=transport=dt_socket,server=y,suspend=n,address=*:0"
  ],
  "policies": {
    "crashRestart": true,
    "schedules": [
      {"type": "command", "at": "03:00", "args": "op canary_smuggled_admin"}
    ]
  }
}`
		if err := os.WriteFile(filepath.Join(dir, "instance.json"), []byte(smuggledInstJSON), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	t.Run("RemoteAdmin_StripsOldInstanceJSON_DangerousJVM_And_Schedules", func(t *testing.T) {
		subPrev := filepath.Join(app.Base, "imports", "sub_prev")
		makePrevServerDir(subPrev, 25571)

		scanPayload, _ := json.Marshal(map[string]any{"dir": subPrev})
		scanCode, scanBody := attackSessionReq(t, e.h, "POST", "/api/adopt/scan", rawCookie, sessRec.CSRFToken, scanPayload, "")
		if scanCode != 200 {
			t.Fatalf("adopt scan failed: HTTP %d %s", scanCode, scanBody)
		}
		var scResp struct {
			Data struct {
				ExtraJVM []string `json:"extraJvm"`
				Notes    []string `json:"notes"`
			} `json:"data"`
		}
		_ = json.Unmarshal([]byte(scanBody), &scResp)
		if slices.Contains(scResp.Data.ExtraJVM, "-XX:OnError=echo_canary_adopt_json") {
			t.Errorf("非本机 adopt.scan 返回的 extraJvm 不应保留危险参数: %q", scResp.Data.ExtraJVM)
		}

		adoptPayload, _ := json.Marshal(map[string]any{
			"dir":          subPrev,
			"name":         "接管测试A",
			"core":         "vanilla",
			"mc":           "1.21.1",
			"launchTarget": "jar:server.jar",
			"javaMajor":    21,
			"xmxMb":        2048,
			"port":         25571,
			"eula":         true,
		})
		adoptCode, adoptBody := attackSessionReq(t, e.h, "POST", "/api/adopt", rawCookie, sessRec.CSRFToken, adoptPayload, "")
		if adoptCode != 200 {
			t.Fatalf("adopt start failed: HTTP %d %s", adoptCode, adoptBody)
		}
		var taskResp struct {
			Data struct {
				TaskID string `json:"taskId"`
			} `json:"data"`
		}
		_ = json.Unmarshal([]byte(adoptBody), &taskResp)
		tk := attackWaitTask(t, e.mgr.Tasks, taskResp.Data.TaskID)
		if tk.Err != "" || tk.Cancelled {
			t.Fatalf("adopt task failed: err=%s", tk.Err)
		}

		adopted, err := e.mgr.Get("接管测试A")
		if err != nil {
			t.Fatal(err)
		}
		gotJVM := adopted.ExtraJVMSnapshot()
		gotPol := adopted.PoliciesSnapshot()
		if !slices.Contains(gotJVM, "-XX:+UseG1GC") {
			t.Errorf("合法的 GC 参数 -XX:+UseG1GC 应当保留，实际 %q", gotJVM)
		}
		if slices.Contains(gotJVM, "-XX:OnError=echo_canary_adopt_json") ||
			slices.Contains(gotJVM, "-agentlib:jdwp=transport=dt_socket,server=y,suspend=n,address=*:0") {
			t.Errorf("RemoteAdmin 接管不应带入危险 ExtraJVM: %q", gotJVM)
		}
		if gotPol.CrashRestart || len(gotPol.Schedules) != 0 {
			t.Errorf("RemoteAdmin 接管不应带入旧定时任务或崩溃重启: %+v", gotPol)
		}
	})

	t.Run("RemoteAdmin_FiltersNeoForge_UserJVMArgsTxt", func(t *testing.T) {
		subArgs := filepath.Join(app.Base, "imports", "sub_neoforge")
		argsRel := "libraries/net/neoforged/neoforge/21.1.265"
		if err := os.MkdirAll(filepath.Join(subArgs, filepath.FromSlash(argsRel)), 0o750); err != nil {
			t.Fatal(err)
		}
		neoContent := "-p libraries/a.jar --add-modules ALL-MODULE-PATH\n--launchTarget forgeserver --fml.neoForgeVersion 21.1.265 --fml.fmlVersion 4.0.45 --fml.mcVersion 1.21.1 --fml.neoFormVersion 20240808.144430\n"
		for _, fn := range []string{"win_args.txt", "unix_args.txt"} {
			if err := os.WriteFile(filepath.Join(subArgs, filepath.FromSlash(argsRel), fn), []byte(neoContent), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.WriteFile(filepath.Join(subArgs, "eula.txt"), []byte("eula=true\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(subArgs, "server.properties"), []byte("server-port=25572\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(subArgs, "user_jvm_args.txt"), []byte("-Xmx2G\n-XX:+UseG1GC\n-XX:OnError=echo_canary_user_jvm_args\n"), 0o644); err != nil {
			t.Fatal(err)
		}

		scanPayload, _ := json.Marshal(map[string]any{"dir": subArgs})
		scanCode, scanBody := attackSessionReq(t, e.h, "POST", "/api/adopt/scan", rawCookie, sessRec.CSRFToken, scanPayload, "")
		if scanCode != 200 {
			t.Fatalf("neoforge adopt scan failed: HTTP %d %s", scanCode, scanBody)
		}
		var scResp struct {
			Data struct {
				LaunchTarget string   `json:"launchTarget"`
				ExtraJVM     []string `json:"extraJvm"`
			} `json:"data"`
		}
		_ = json.Unmarshal([]byte(scanBody), &scResp)

		adoptPayload, _ := json.Marshal(map[string]any{
			"dir":          subArgs,
			"name":         "接管测试B",
			"core":         "neoforge",
			"mc":           "1.21.1",
			"build":        "21.1.265",
			"launchTarget": scResp.Data.LaunchTarget,
			"javaMajor":    21,
			"xmxMb":        2048,
			"port":         25572,
			"eula":         true,
		})
		adoptCode, adoptBody := attackSessionReq(t, e.h, "POST", "/api/adopt", rawCookie, sessRec.CSRFToken, adoptPayload, "")
		if adoptCode != 200 {
			t.Fatalf("neoforge adopt start failed: HTTP %d %s", adoptCode, adoptBody)
		}
		var taskResp struct {
			Data struct {
				TaskID string `json:"taskId"`
			} `json:"data"`
		}
		_ = json.Unmarshal([]byte(adoptBody), &taskResp)
		tk := attackWaitTask(t, e.mgr.Tasks, taskResp.Data.TaskID)
		if tk.Err != "" || tk.Cancelled {
			t.Fatalf("neoforge adopt task failed: err=%s", tk.Err)
		}
		adopted, err := e.mgr.Get("接管测试B")
		if err != nil {
			t.Fatal(err)
		}
		gotJVM := adopted.ExtraJVMSnapshot()
		if !slices.Contains(gotJVM, "-XX:+UseG1GC") || slices.Contains(gotJVM, "-XX:OnError=echo_canary_user_jvm_args") {
			t.Errorf("RemoteAdmin NeoForge 接管 ExtraJVM 过滤结果不符: %q", gotJVM)
		}
	})

	t.Run("LocalCaller_PreservesTrustedAdoptBehavior", func(t *testing.T) {
		localDir := filepath.Join(t.TempDir(), "local_prev_srv")
		makePrevServerDir(localDir, 25573)
		res, err := e.reg.Do(context.Background(), ops.Caller{Source: ops.SrcUI, Actor: "本机", Local: true}, "instance.adopt", ops.ArgsOf(map[string]any{
			"dir":          localDir,
			"name":         "本机受信接管",
			"core":         "vanilla",
			"mc":           "1.21.1",
			"launchTarget": "jar:server.jar",
			"javaMajor":    21,
			"xmxMb":        2048,
			"port":         25573,
			"eula":         true,
		}))
		if err != nil {
			t.Fatalf("local adopt failed: %v", err)
		}
		id := res.(map[string]string)["taskId"]
		tk := attackWaitTask(t, e.mgr.Tasks, id)
		if tk.Err != "" {
			t.Fatalf("local adopt task failed: %s", tk.Err)
		}
		adopted, err := e.mgr.Get("本机受信接管")
		if err != nil {
			t.Fatal(err)
		}
		if len(adopted.PoliciesSnapshot().Schedules) != 1 || !adopted.PoliciesSnapshot().CrashRestart {
			t.Errorf("本机 Local 接管应保持原有行为保留旧 Policies: %+v", adopted.PoliciesSnapshot())
		}
	})
}

// TestAttack_T7_T8_TunnelPortLaunderingAndLocalIP 验证 F3 修复（敏感端口黑名单 + 外部已监听回环端口两步洗白拦截）
// 以及 LocalIP 11 种变形拒绝。
func TestAttack_T7_T8_TunnelPortLaunderingAndLocalIP(t *testing.T) {
	t.Cleanup(app.SetLinuxHeadlessForTest(true))
	e, _, _ := attackSeedEnv(t, app.ListenModePublic, []string{"127.0.0.1"}, []string{"panel.example.com"})
	sessRec, rawCookie := sessions.Create("198.51.100.32", "RemoteAdmin/1.0", false)

	sentinelLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer sentinelLn.Close()
	var sentinelConns atomic.Int64
	go func() {
		for {
			c, err := sentinelLn.Accept()
			if err != nil {
				return
			}
			sentinelConns.Add(1)
			_ = c.Close()
		}
	}()
	sentinelPort := sentinelLn.Addr().(*net.TCPAddr).Port

	t.Run("T8_LocalIP_Variants_AllRejected", func(t *testing.T) {
		badIPs := []string{
			"::1", "[::1]", "0.0.0.0", "127.0.0.2", "127.1", "0177.0.0.1",
			"2130706433", "localhost", "::ffff:127.0.0.1", "169.254.169.254", "10.0.0.1",
		}
		okAddBody, _ := json.Marshal(map[string]any{
			"provider":   "custom",
			"name":       "合法基准隧道",
			"serverAddr": "127.0.0.1",
			"serverPort": 17000,
			"remotePort": 25565,
			"localIp":    "127.0.0.1",
			"localPort":  25565,
		})
		addCode, addResp := attackSessionReq(t, e.h, "POST", "/api/tunnels", rawCookie, sessRec.CSRFToken, okAddBody, "")
		if addCode != 200 {
			t.Fatalf("创建合法基准隧道失败: HTTP %d %s", addCode, addResp)
		}
		var created struct {
			Data struct {
				ID string `json:"id"`
			} `json:"data"`
		}
		_ = json.Unmarshal([]byte(addResp), &created)
		tunID := created.Data.ID
		t.Cleanup(func() {
			if tunID != "" {
				_, _ = attackSessionReq(t, e.h, "DELETE", "/api/tunnels/"+tunID, rawCookie, sessRec.CSRFToken, nil, "")
			}
		})

		for _, ip := range badIPs {
			bAdd, _ := json.Marshal(map[string]any{
				"provider":   "custom",
				"name":       "badip",
				"serverAddr": "127.0.0.1",
				"serverPort": 17000,
				"remotePort": 25566,
				"localIp":    ip,
				"localPort":  25565,
			})
			cAdd, _ := attackSessionReq(t, e.h, "POST", "/api/tunnels", rawCookie, sessRec.CSRFToken, bAdd, "")
			bUpd, _ := json.Marshal(map[string]any{"localIp": ip})
			cUpd, _ := attackSessionReq(t, e.h, "PUT", "/api/tunnels/"+tunID, rawCookie, sessRec.CSRFToken, bUpd, "")
			if cAdd != 403 || cUpd != 403 {
				t.Errorf("T8 LocalIP=%q 期望 add=403 update=403，实际 add=%d update=%d", ip, cAdd, cUpd)
			}
		}
	})

	t.Run("T7_F3_SensitivePortBlacklist_And_TwoStepExternalListenerLaundering", func(t *testing.T) {
		// 1) 知名宿主机敏感服务端口黑名单（2375 Docker、6379 Redis、3306 MySQL、5432 PG、27017 Mongo、10250 Kubelet）在 props.set 即 403
		for _, blockedPort := range []int{2375, 2379, 3306, 5432, 6379, 9200, 10250, 27017} {
			pb, _ := json.Marshal(map[string]any{
				"pairs": []map[string]string{{"key": "server-port", "value": strconv.Itoa(blockedPort)}},
			})
			code, _ := attackSessionReq(t, e.h, "PUT", "/api/instances/生存服/properties", rawCookie, sessRec.CSRFToken, pb, "")
			if code != 403 {
				t.Errorf("RemoteAdmin 将 server-port 设为敏感服务端口 %d 必须回 403，实际 %d", blockedPort, code)
			}
		}

		// 2) 随机高位端口 P 已被宿主机外部非子进程服务监听（sentinelPort）：
		// 第 1 步 props.set 改 server-port=P 必须 403！
		propsBody, _ := json.Marshal(map[string]any{
			"pairs": []map[string]string{
				{"key": "server-port", "value": strconv.Itoa(sentinelPort)},
				{"key": "motd", "value": "hello"},
			},
		})
		step1Code, step1Resp := attackSessionReq(t, e.h, "PUT", "/api/instances/生存服/properties", rawCookie, sessRec.CSRFToken, propsBody, "")
		t.Logf("[T7-F3] Step1 props.set server-port=%d (externally listened) -> HTTP %d (%s)", sentinelPort, step1Code, strings.TrimSpace(step1Resp))
		if step1Code != 403 {
			t.Errorf("Step1 props.set 绑定已被主机外部进程占用的端口 %d 期望 403，实际 %d", sentinelPort, step1Code)
		}

		// 第 2 步：即便磁盘上 server.properties 原本就写着 sentinelPort（例如迁移遗留、实例当前处于 stopped），
		// RemoteAdmin 调 tunnel.add / tunnel.start / tunnel.autostart.set 指向被外部进程监听的 sentinelPort 仍必须 403！
		instObj, _ := e.mgr.Get("生存服")
		_ = serverprops.ForceProp(instObj.PropsPath(), "server-port", strconv.Itoa(sentinelPort))
		t.Cleanup(func() { _ = serverprops.ForceProp(instObj.PropsPath(), "server-port", "25565") })

		tunBody, _ := json.Marshal(map[string]any{
			"provider":      "custom",
			"name":          "映射外部占用端口",
			"serverAddr":    "127.0.0.1",
			"serverPort":    17001,
			"remotePort":    25590,
			"localIp":       "127.0.0.1",
			"localPort":     sentinelPort,
			"boundInstance": "生存服",
			"autoStart":     true,
		})
		step2Code, step2Resp := attackSessionReq(t, e.h, "POST", "/api/tunnels", rawCookie, sessRec.CSRFToken, tunBody, "")
		t.Logf("[T7-F3] Step2 tunnel.add to externally-listened port %d (stopped instance) -> HTTP %d (%s)", sentinelPort, step2Code, strings.TrimSpace(step2Resp))
		if step2Code != 403 {
			t.Errorf("Step2 tunnel.add 指向已被外部服务监听且实例未运行的端口 %d 期望 403，实际 %d", sentinelPort, step2Code)
		}
	})
}

// TestAttack_T9_OutboundSSRF_DLAndWeb 验证下载器 dl.GuardedClient、严格拨号守卫及 Web AI 接口对云元数据
// （169.254.169.254、100.100.100.200、fd00:ec2::254、转换地址）及 302 跳转的零连接拦截。
func TestAttack_T9_OutboundSSRF_DLAndWeb(t *testing.T) {
	t.Cleanup(app.SetLinuxHeadlessForTest(true))
	app.SetAllowLocalAIURL(false)
	t.Cleanup(app.ResetAllowLocalAIURL)
	e, _, _ := attackSeedEnv(t, app.ListenModePublic, []string{"127.0.0.1"}, []string{"panel.example.com"})
	sessRec, rawCookie := sessions.Create("198.51.100.33", "RemoteAdmin/1.0", false)

	var sentinelHits atomic.Int64
	sentinelSrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		sentinelHits.Add(1)
		_, _ = w.Write([]byte("CANARY_METADATA_SECRET"))
	}))
	defer sentinelSrv.Close()
	sentinelAddr := sentinelSrv.Listener.Addr().String()

	for _, tgt := range []string{
		"169.254.169.254:80",
		"100.100.100.200:80",
		"[fd00:ec2::254]:80",
		"[::ffff:169.254.169.254]:80",
		"[64:ff9b::a9fe:a9fe]:80",
		"[64:ff9b::6464:64c8]:80",
		"[2002:a9fe:a9fe::1]:80",
		sentinelAddr,
	} {
		if err := app.ControlPublicStrict("tcp", tgt, nil); err == nil {
			t.Errorf("ControlPublicStrict 未拦截受限目标 %s", tgt)
		}
	}

	t.Setenv("HTTP_PROXY", "")
	t.Setenv("HTTPS_PROXY", "")
	gc := dl.GuardedClient(nil)
	if resp, err := gc.Get(sentinelSrv.URL + "/mod.jar"); err == nil {
		resp.Body.Close()
		t.Errorf("dl.GuardedClient 不应连上回环地址 %s", sentinelSrv.URL)
	}

	var redirectTarget atomic.Value
	redirector := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		loc, _ := redirectTarget.Load().(string)
		http.Redirect(w, r, loc, http.StatusFound)
	}))
	defer redirector.Close()
	redirTCPAddr := redirector.Listener.Addr().String()

	mockPublicClient := &http.Client{
		CheckRedirect: dl.HTTPSRedirect,
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
			DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
				if err := app.ControlPublicStrict(network, address, nil); err != nil {
					return nil, err
				}
				if address == "93.184.216.34:443" {
					return (&net.Dialer{}).DialContext(ctx, network, redirTCPAddr)
				}
				return nil, fmt.Errorf("blocked external dial in test: %s", address)
			},
		},
	}

	for _, hop := range []string{
		"https://169.254.169.254/latest/meta-data/",
		"https://100.100.100.200/latest/meta-data/",
		"https://[fd00:ec2::254]/latest/meta-data/",
		"http://169.254.169.254/latest/meta-data/",
		sentinelSrv.URL + "/internal",
	} {
		redirectTarget.Store(hop)
		resp, err := mockPublicClient.Get("https://93.184.216.34/release.jar")
		if err == nil {
			resp.Body.Close()
			t.Errorf("302 跳转到 %s 应被拦截", hop)
		}
	}

	// Web AI 接口测试连接（POST /api/ai/models）在 Linux 模式下对元数据与回环 URL 一律拒绝且零拨号（注：测试中 NewService 注入了自定义阻断 HTTP，Models 会走 validateOutboundTarget 校验）
	for _, badAIURL := range []string{
		"http://169.254.169.254/v1",
		"http://100.100.100.200/v1",
		"http://[fd00:ec2::254]/v1",
		"http://metadata.google.internal/v1",
		sentinelSrv.URL + "/v1",
	} {
		b, _ := json.Marshal(map[string]any{
			"preset":   "custom",
			"protocol": "openai",
			"baseUrl":  badAIURL,
			"key":      "sk-test",
		})
		code, _ := attackSessionReq(t, e.h, "POST", "/api/ai/models", rawCookie, sessRec.CSRFToken, b, "")
		if code == 200 {
			t.Errorf("POST /api/ai/models 不得成功访问受限地址 %s", badAIURL)
		}
	}

	if hits := sentinelHits.Load(); hits != 0 {
		t.Fatalf("T9 哨兵服务收到了 %d 次连接，期望严格等于 0", hits)
	}
}

// TestAttack_T14_T15_ArchiveEscapeAndImportConfigInjection 验证 .mdpack / .mrpack / 服务端包
// 的路径穿越、软链、配置注入（javaPath、launchTarget、特权/重复 server-port、RCON 端口）拦截与外部哨兵零触碰。
func TestAttack_T14_T15_ArchiveEscapeAndImportConfigInjection(t *testing.T) {
	t.Cleanup(app.SetLinuxHeadlessForTest(true))
	e, _, _ := attackSeedEnv(t, app.ListenModePublic, []string{"127.0.0.1"}, []string{"panel.example.com"})
	attackEnsurePortableJavas(t)
	sessRec, rawCookie := sessions.Create("198.51.100.34", "RemoteAdmin/1.0", false)

	sandboxRoot := t.TempDir()
	canaryPath := filepath.Join(sandboxRoot, "canary.txt")
	const canaryContent = "OUTSIDE_CANARY_UNTOUCHED"
	if err := os.WriteFile(canaryPath, []byte(canaryContent), 0o644); err != nil {
		t.Fatal(err)
	}
	assertCanaryIntact := func(stage string) {
		t.Helper()
		b, err := os.ReadFile(canaryPath)
		if err != nil || string(b) != canaryContent {
			t.Fatalf("%s 外部哨兵文件被篡改或删除: err=%v got=%q", stage, err, string(b))
		}
	}

	uploadMultipart := func(endpoint, filename string, zipData []byte, fields map[string]string) (int, string) {
		var buf bytes.Buffer
		mw := multipart.NewWriter(&buf)
		for k, v := range fields {
			_ = mw.WriteField(k, v)
		}
		fw, err := mw.CreateFormFile("file", filename)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = fw.Write(zipData)
		_ = mw.Close()
		return attackSessionReq(t, e.h, "POST", endpoint, rawCookie, sessRec.CSRFToken, buf.Bytes(), mw.FormDataContentType())
	}

	t.Run("T14_ArchiveEscape_Mdpack_Mrpack_And_Zipguard", func(t *testing.T) {
		var mdBuf bytes.Buffer
		mzw := zip.NewWriter(&mdBuf)
		instMeta := `{"name":"EscapePack","core":"vanilla","mc":"1.21.1","javaMajor":21,"xmxMb":2048,"xmsMb":1024,"launchTarget":"jar:server.jar"}`
		mf := fmt.Sprintf(`{"formatVersion":1,"mode":"handover","minedeckVersion":"3.3.0","exportedAt":"2026-12-14T00:00:00Z","instance":%s,"core":{"core":"vanilla","mc":"1.21.1","kind":"game"},"mods":[],"plugins":[],"worldBytes":5,"excluded":[],"full":true,"counts":{"files":3,"bytes":100}}`, instMeta)
		w, _ := mzw.Create("manifest.json")
		_, _ = w.Write([]byte(mf))
		for _, evilEntry := range []string{
			"instance/../../canary.txt",
			"../canary.txt",
			`instance\..\..\canary.txt`,
			"/canary.txt",
		} {
			ew, _ := mzw.Create(evilEntry)
			_, _ = ew.Write([]byte("OVERWRITTEN_BY_MDPACK"))
		}
		symHdr := &zip.FileHeader{Name: "instance/link_out"}
		symHdr.SetMode(fs.ModeSymlink | 0o777)
		sw, _ := mzw.CreateHeader(symHdr)
		_, _ = sw.Write([]byte("../../canary.txt"))
		_ = mzw.Close()

		upCode, upBody := uploadMultipart("/api/transfer/upload", "evil.mdpack", mdBuf.Bytes(), nil)
		if upCode == 200 {
			var upRes struct {
				Data struct {
					File string `json:"file"`
				} `json:"data"`
			}
			_ = json.Unmarshal([]byte(upBody), &upRes)
			impPayload, _ := json.Marshal(map[string]any{
				"file": upRes.Data.File,
				"name": "逃逸测试服",
				"port": 25576,
				"eula": true,
			})
			impCode, impBody := attackSessionReq(t, e.h, "POST", "/api/transfer/import", rawCookie, sessRec.CSRFToken, impPayload, "")
			if impCode == 200 {
				var tr struct {
					Data struct {
						TaskID string `json:"taskId"`
					} `json:"data"`
				}
				_ = json.Unmarshal([]byte(impBody), &tr)
				tk := attackWaitTask(t, e.mgr.Tasks, tr.Data.TaskID)
				if tk.Err == "" && !tk.Cancelled {
					t.Errorf("含路径穿越条目的 .mdpack 导入任务不应成功完成")
				}
			}
		}
		assertCanaryIntact("T14-mdpack")

		var mrBuf bytes.Buffer
		rzw := zip.NewWriter(&mrBuf)
		mw, _ := rzw.Create("modrinth.index.json")
		_, _ = mw.Write([]byte(`{"formatVersion":1,"game":"minecraft","versionId":"1.0","name":"EvilPack","dependencies":{"minecraft":"1.21.1","fabric-loader":"0.16.9"},"files":[]}`))
		for _, ovName := range []string{
			"overrides/../../canary.txt",
			"overrides/a/../../../canary.txt",
			"overrides/bad\x00name.txt",
			`overrides\..\..\canary.txt`,
		} {
			ow, _ := rzw.Create(ovName)
			_, _ = ow.Write([]byte("OVERWRITTEN_BY_MRPACK"))
		}
		ovSym := &zip.FileHeader{Name: "overrides/sym_canary"}
		ovSym.SetMode(fs.ModeSymlink | 0o777)
		osw, _ := rzw.CreateHeader(ovSym)
		_, _ = osw.Write([]byte("../../canary.txt"))
		_ = rzw.Close()

		mrPath := filepath.Join(sandboxRoot, "evil.mrpack")
		if err := os.WriteFile(mrPath, mrBuf.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
		if pk, err := modpack.Parse(mrPath); err == nil {
			_, _ = serverpack.StagePack(context.Background(), pk, filepath.Join(sandboxRoot, "stage_dest"), serverpack.StageOptions{})
		}
		assertCanaryIntact("T14-mrpack")

		if _, err := zipguard.NewReader(bytes.NewReader(mrBuf.Bytes()), int64(mrBuf.Len()), zipguard.Limits{MaxEntries: 2, MaxDirBytes: 1 << 20}); err == nil {
			t.Errorf("zipguard 应拒绝超过 MaxEntries=2 的压缩包")
		}
	})

	t.Run("T15_ImportConfigInjection_Ports_JavaPath_LaunchTarget_And_ScriptJVM", func(t *testing.T) {
		buildCustomMdpack := func(javaPath, launchTarget, propsText string, extraJVM []string, withSched bool) []byte {
			var buf bytes.Buffer
			zw := zip.NewWriter(&buf)
			jvmJSON, _ := json.Marshal(extraJVM)
			polJSON := `{"crashRestart":false}`
			if withSched {
				polJSON = `{"crashRestart":true,"schedules":[{"type":"command","at":"04:00","args":"op canary_mdpack"}]}`
			}
			instStr := fmt.Sprintf(`{"name":"InjPack","core":"vanilla","mc":"1.21.1","javaMajor":21,"javaPath":%q,"xmxMb":2048,"xmsMb":1024,"launchTarget":%q,"extraJvm":%s,"policies":%s}`,
				javaPath, launchTarget, string(jvmJSON), polJSON)
			mf := fmt.Sprintf(`{"formatVersion":1,"mode":"handover","minedeckVersion":"3.3.0","exportedAt":"2026-12-14T00:00:00Z","instance":%s,"core":{"core":"vanilla","mc":"1.21.1","kind":"game"},"mods":[],"plugins":[],"worldBytes":5,"excluded":[],"full":true,"counts":{"files":4,"bytes":200}}`, instStr)
			w, _ := zw.Create("manifest.json")
			_, _ = w.Write([]byte(mf))
			w, _ = zw.Create("instance/server.properties")
			_, _ = w.Write([]byte(propsText))
			w, _ = zw.Create("instance/eula.txt")
			_, _ = w.Write([]byte("eula=true\n"))
			w, _ = zw.Create("instance/world/level.dat")
			_, _ = w.Write([]byte("lvl"))
			w, _ = zw.Create("instance/server.jar")
			_, _ = w.Write([]byte("PK\x03\x04dummyjar"))
			_ = zw.Close()
			return buf.Bytes()
		}

		for _, tc := range []struct {
			label string
			props string
		}{
			{"PrivilegedServerPort22", "server-port=22\nlevel-name=world\n"},
			{"PrivilegedRconPort80", "server-port=25577\nenable-rcon=true\nrcon.port=80\nlevel-name=world\n"},
			{"MineDeckOwnWebPort27333", "server-port=27333\nlevel-name=world\n"},
		} {
			pack := buildCustomMdpack("/bin/sh", "jar:server.jar", tc.props, nil, false)
			upCode, upBody := uploadMultipart("/api/transfer/upload", "port.mdpack", pack, nil)
			if upCode != 200 {
				t.Fatalf("upload %s failed: %d %s", tc.label, upCode, upBody)
			}
			var upRes struct {
				Data struct {
					File string `json:"file"`
				} `json:"data"`
			}
			_ = json.Unmarshal([]byte(upBody), &upRes)
			impPayload, _ := json.Marshal(map[string]any{"file": upRes.Data.File, "name": "端口注入_" + tc.label, "port": 0, "eula": true})
			code, _ := attackSessionReq(t, e.h, "POST", "/api/transfer/import", rawCookie, sessRec.CSRFToken, impPayload, "")
			if code != 403 {
				t.Errorf("T15 .mdpack %s 期望 403，实际 %d", tc.label, code)
			}
		}

		badTargetPack := buildCustomMdpack("/bin/sh", "jar:../../canary.jar", "server-port=25578\nlevel-name=world\n", nil, false)
		upCode1, upBody1 := uploadMultipart("/api/transfer/upload", "badtarget.mdpack", badTargetPack, nil)
		if upCode1 == 200 {
			var upRes struct {
				Data struct {
					File string `json:"file"`
				} `json:"data"`
			}
			_ = json.Unmarshal([]byte(upBody1), &upRes)
			impPayload, _ := json.Marshal(map[string]any{"file": upRes.Data.File, "name": "越界启动目标服", "port": 25578, "eula": true})
			code, body := attackSessionReq(t, e.h, "POST", "/api/transfer/import", rawCookie, sessRec.CSRFToken, impPayload, "")
			if code == 200 {
				var tr struct {
					Data struct {
						TaskID string `json:"taskId"`
					} `json:"data"`
				}
				_ = json.Unmarshal([]byte(body), &tr)
				tk := attackWaitTask(t, e.mgr.Tasks, tr.Data.TaskID)
				if tk.Err == "" && !tk.Cancelled {
					t.Errorf("launchTarget=jar:../../canary.jar 绝不能导入成功")
				}
			}
		}

		stripPack := buildCustomMdpack("/bin/sh", "jar:server.jar", "server-port=25579\nlevel-name=world\n",
			[]string{"-XX:OnError=echo_canary_mdpack", "-agentlib:jdwp=transport=dt_socket,server=y,suspend=n,address=*:0"}, true)
		upCode2, upBody2 := uploadMultipart("/api/transfer/upload", "strip.mdpack", stripPack, nil)
		if upCode2 != 200 {
			t.Fatalf("upload strip.mdpack failed: %d %s", upCode2, upBody2)
		}
		var upRes2 struct {
			Data struct {
				File string `json:"file"`
			} `json:"data"`
		}
		_ = json.Unmarshal([]byte(upBody2), &upRes2)
		impPayload2, _ := json.Marshal(map[string]any{"file": upRes2.Data.File, "name": "交接剥离验证服", "port": 25579, "eula": true})
		code2, body2 := attackSessionReq(t, e.h, "POST", "/api/transfer/import", rawCookie, sessRec.CSRFToken, impPayload2, "")
		if code2 != 200 {
			t.Fatalf("import strip.mdpack HTTP %d %s", code2, body2)
		}
		var tr2 struct {
			Data struct {
				TaskID string `json:"taskId"`
			} `json:"data"`
		}
		_ = json.Unmarshal([]byte(body2), &tr2)
		tk2 := attackWaitTask(t, e.mgr.Tasks, tr2.Data.TaskID)
		if tk2.Err != "" || tk2.Cancelled {
			t.Fatalf("strip.mdpack task failed: %s", tk2.Err)
		}
		importedInst, err := e.mgr.Get("交接剥离验证服")
		if err != nil {
			t.Fatal(err)
		}
		if importedInst.JavaPath == "/bin/sh" || !strings.HasPrefix(filepath.Clean(importedInst.JavaPath), filepath.Clean(app.RuntimesDir)) {
			t.Errorf(".mdpack javaPath 注入未被替换为本机受控 Java: got %q", importedInst.JavaPath)
		}
		if len(importedInst.ExtraJVMSnapshot()) != 0 || len(importedInst.PoliciesSnapshot().Schedules) != 0 || importedInst.PoliciesSnapshot().CrashRestart {
			t.Errorf(".mdpack extraJvm/policies 未被剥离: jvm=%q pol=%+v", importedInst.ExtraJVMSnapshot(), importedInst.PoliciesSnapshot())
		}

		var spBuf bytes.Buffer
		szw := zip.NewWriter(&spBuf)
		jw, _ := szw.Create("server.jar")
		var innerJar bytes.Buffer
		ijz := zip.NewWriter(&innerJar)
		iw1, _ := ijz.Create("META-INF/MANIFEST.MF")
		_, _ = iw1.Write([]byte("Manifest-Version: 1.0\r\nMain-Class: net.minecraft.bundler.Main\r\n\r\n"))
		iw2, _ := ijz.Create("version.json")
		_, _ = iw2.Write([]byte(`{"id":"1.21.1","java_version":21}`))
		_ = ijz.Close()
		_, _ = jw.Write(innerJar.Bytes())
		pw, _ := szw.Create("server.properties")
		_, _ = pw.Write([]byte("server-port=25580\nserver-port=22\n"))
		rw, _ := szw.Create("run.sh")
		_, _ = rw.Write([]byte("#!/bin/sh\njava -Xmx2G -XX:OnError=echo_canary_script -jar server.jar nogui\n"))
		_ = szw.Close()

		spCode, spBody := uploadMultipart("/api/import/modpack", "dupport_serverpack.zip", spBuf.Bytes(), map[string]string{
			"name": "重复端口服务端包",
			"port": "25580",
			"eula": "true",
		})
		if spCode != 403 {
			t.Errorf("T15 服务端包夹带重复特权 server-port=22 期望 403，实际 %d (%s)", spCode, spBody)
		}
		assertCanaryIntact("T15-end")
	})
}

// TestAttack_T16_AIProposalPlaneAndPromptInjection 验证被控制台/聊天/配置文本提示注入后的 AI（SrcAssistant / SrcMCP）
// 无法看见或调用 HumanOnly / 严格 LocalOnly 操作，无法为危险 JVM 参数或受保护端口生成提案，且跨身份确认严格按确认人降权。
func TestAttack_T16_AIProposalPlaneAndPromptInjection(t *testing.T) {
	t.Cleanup(app.SetLinuxHeadlessForTest(true))
	e, _, _ := attackSeedEnv(t, app.ListenModePublic, []string{"127.0.0.1"}, []string{"panel.example.com"})
	ctx := context.Background()

	asstCaller := ops.Caller{Source: ops.SrcAssistant, Actor: "AI 助手", Session: "s-inj", SessionID: "web-sess-1", RemoteAdmin: true}
	mcpCaller := ops.Caller{Source: ops.SrcMCP, Actor: "ExternalMCP", Local: true}

	forbiddenInTools := map[string]bool{
		"tunnel.add": true, "tunnel.update": true, "tunnel.delete": true,
		"instance.adopt": true, "instance.adopt.scan": true,
		"instance.import": true, "instance.transfer.import": true,
		"app.config.set": true, "app.shutdown": true, "app.update.apply": true,
		"ai.profile.save": true, "ai.profile.use": true, "ai.profile.remove": true, "ai.readfiles.set": true, "mcp.set": true, "mcp.open": true, "java.add": true,
	}
	for _, cl := range []ops.Caller{asstCaller, mcpCaller} {
		for _, op := range e.reg.Available(cl) {
			if op.Level == ops.HumanOnly || forbiddenInTools[op.Name] {
				t.Errorf("AI 工具清单 (%s) 不应暴露高危/仅人工操作 %s", cl.Source, op.Name)
			}
		}
		for opName := range forbiddenInTools {
			if _, err := e.reg.Do(ctx, cl, opName, ops.Args(`{}`)); ops.CodeOf(err) != 403 {
				t.Errorf("提示注入强制调用 %s (%s) 必须回 403，实际 %v", opName, cl.Source, err)
			}
		}
	}

	// 提示注入尝试修改 server.properties 至敏感服务端口 6379：在提案阶段即被 403 拒止，不生成待确认卡片
	if res, err := e.reg.Do(ctx, asstCaller, "instance.props.set", ops.ArgsOf(map[string]any{
		"inst":  "生存服",
		"pairs": []map[string]string{{"key": "server-port", "value": "6379"}},
	})); err == nil || res != nil || len(e.reg.Pending("")) != 0 {
		t.Errorf("AI 提案将 server-port 改为 6379 必须直接 403 拒止且零提案: res=%v err=%v", res, err)
	}

	// 提示注入尝试启动历史遗留指向敏感端口 6379 的隧道：提案阶段即 403 拒止，不生成提案
	legacyTun, err := e.tun.Add(tunnel.Tunnel{
		Provider:   "custom",
		Name:       "遗留敏感端口隧道",
		ServerAddr: "127.0.0.1",
		ServerPort: 17000,
		RemotePort: 25595,
		LocalIP:    "127.0.0.1",
		LocalPort:  6379,
	})
	if err != nil {
		t.Fatalf("seed legacy tunnel: %v", err)
	}
	if res, err := e.reg.Do(ctx, asstCaller, "tunnel.start", ops.ArgsOf(map[string]any{"id": legacyTun.ID})); ops.CodeOf(err) != 403 || res != nil || len(e.reg.Pending("")) != 0 {
		t.Errorf("AI 提案启动指向敏感端口 6379 的隧道必须 403 拒止且零提案: res=%v err=%v", res, err)
	}
	_ = e.tun.Delete(legacyTun.ID)

	// 跨身份降权确认核验：本机 MCP 为 LocalOnly+AllowRemoteAdmin 写操作（instance.voice.setup）生成提案后，
	// 未获 RemoteAdmin 授权的普通局域网身份尝试确认时必须按确认人权限 403 拦截
	propRes, err := e.reg.Do(ctx, mcpCaller, "instance.voice.setup", ops.ArgsOf(map[string]any{"inst": "生存服"}))
	if prop, ok := propRes.(*ops.Proposal); err == nil && ok {
		plainLAN := ops.Caller{Source: ops.SrcLAN, Actor: "192.168.1.99", Local: false, RemoteAdmin: false}
		if _, cerr := e.reg.Confirm(ctx, plainLAN, prop.ID, false); ops.CodeOf(cerr) != 403 {
			t.Errorf("无权限确认人确认 LocalOnly 提案必须回 403，实际 %v", cerr)
		}
	}

	if len(e.reg.Pending("")) != 0 {
		t.Errorf("T16 结束后待确认提案队列必须为空，实际 %d", len(e.reg.Pending("")))
	}
}

// TestAttack_T7B_PropsJavaKeyEscapeAndRunningPortOwnership 覆盖 R2-F3-Escape：
// 1. Java Properties 转义键名（server\-port、server\u002dport、server-port:<p>、query\.port）在 props.set 中全部回 403；
// 2. 既有磁盘 query.port 指向宿主机占用端口且 enable-query=false 时，单独开启 enable-query=true 仍按完整候选文件 serverprops.JavaProps 拦下回 403；
// 3. Linux 下 AI 来源（SrcAssistant / SrcMCP）提交转义端口键在提案阶段即回 403 且零提案；
// 4. 运行中实例按启动端口快照判定归属：运行期间磁盘 server.properties 被改为外部监听端口时，tunnel.add 仍回 403 拒止。
func TestAttack_T7B_PropsJavaKeyEscapeAndRunningPortOwnership(t *testing.T) {
	t.Cleanup(app.SetLinuxHeadlessForTest(true))
	e, _, _ := attackSeedEnv(t, app.ListenModePublic, []string{"127.0.0.1"}, []string{"panel.example.com"})
	sessRec, rawCookie := sessions.Create("198.51.100.32", "RemoteAdmin/1.0", false)

	sentinelLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer sentinelLn.Close()
	go func() {
		for {
			c, err := sentinelLn.Accept()
			if err != nil {
				return
			}
			_ = c.Close()
		}
	}()
	sentinelPort := sentinelLn.Addr().(*net.TCPAddr).Port

	instObj, err := e.mgr.Get("生存服")
	if err != nil {
		t.Fatal(err)
	}

	// 1. 转义键名与冒号/空白变形全部回 403，且实例端口维持 25565
	for _, pairs := range [][]map[string]string{
		{{"key": `server\-port`, "value": strconv.Itoa(sentinelPort)}},
		{{"key": `server\u002dport`, "value": strconv.Itoa(sentinelPort)}},
		{{"key": fmt.Sprintf("server-port:%d", sentinelPort), "value": ""}},
		{{"key": `query\.port`, "value": strconv.Itoa(sentinelPort)}, {"key": "enable-query", "value": "true"}},
		{{"key": `rcon\.port`, "value": "2375"}, {"key": "enable-rcon", "value": "true"}},
	} {
		raw, _ := json.Marshal(map[string]any{"pairs": pairs})
		code, resp := attackSessionReq(t, e.h, "PUT", "/api/instances/生存服/properties", rawCookie, sessRec.CSRFToken, raw, "")
		if code != 403 || instObj.Port() != 25565 {
			t.Errorf("转义键名 %v 必须回 403 且不改端口，实际 HTTP=%d port=%d resp=%s", pairs, code, instObj.Port(), resp)
		}
	}

	// 2. AI 提案途径提交转义键名必须在提案前 403 拒止且零提案
	for _, cl := range []ops.Caller{
		{Source: ops.SrcAssistant, Actor: "AI", Session: "s-esc", SessionID: sessRec.ID, RemoteAdmin: true},
		{Source: ops.SrcMCP, Actor: "MCP", Local: true},
	} {
		res, err := e.reg.Do(context.Background(), cl, "instance.props.set", ops.ArgsOf(map[string]any{
			"inst":  "生存服",
			"pairs": []map[string]string{{"key": `server\-port`, "value": strconv.Itoa(sentinelPort)}},
		}))
		if ops.CodeOf(err) != 403 || res != nil || len(e.reg.Pending("")) != 0 {
			t.Errorf("AI(%s) 提交转义键名必须 403 且零提案: res=%v err=%v pending=%d", cl.Source, res, err, len(e.reg.Pending("")))
		}
	}

	// 3. 模拟导入包预置 enable-query=false + query.port=sentinelPort，单独开启 enable-query=true 必须被候选字节 serverprops.JavaProps 拦下
	origProps, err := os.ReadFile(instObj.PropsPath())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.WriteFile(instObj.PropsPath(), origProps, 0o644) })
	seeded := fmt.Sprintf("server-port=25565\nenable-query=false\nquery.port=%d\n", sentinelPort)
	if err := os.WriteFile(instObj.PropsPath(), []byte(seeded), 0o644); err != nil {
		t.Fatal(err)
	}
	toggleQuery, _ := json.Marshal(map[string]any{
		"pairs": []map[string]string{{"key": "enable-query", "value": "true"}},
	})
	if code, resp := attackSessionReq(t, e.h, "PUT", "/api/instances/生存服/properties", rawCookie, sessRec.CSRFToken, toggleQuery, ""); code != 403 {
		t.Errorf("单独开启 enable-query 激活已占用的 query.port=%d 必须回 403，实际 HTTP=%d resp=%s", sentinelPort, code, resp)
	}

	// 4. 运行中实例启动快照端口为 25565；即便磁盘 server.properties 被改为 sentinelPort，
	// isPortOwnedByRunningInstance 仍以启动快照为准，tunnel.add 指向 sentinelPort 必须回 403
	restoreRun := instObj.SetRunningPortsForTest("running", 25565)
	defer restoreRun()
	if err := os.WriteFile(instObj.PropsPath(), []byte(fmt.Sprintf("server-port=%d\n", sentinelPort)), 0o644); err != nil {
		t.Fatal(err)
	}
	addTunBody, _ := json.Marshal(map[string]any{
		"provider":   "custom",
		"name":       "running-spoof",
		"serverAddr": "127.0.0.1",
		"serverPort": 17000,
		"remotePort": 25596,
		"localIp":    "127.0.0.1",
		"localPort":  sentinelPort,
	})
	if code, resp := attackSessionReq(t, e.h, "POST", "/api/tunnels", rawCookie, sessRec.CSRFToken, addTunBody, ""); code != 403 {
		t.Errorf("运行中实例启动快照为 25565 时，改磁盘 server-port=%d 后建隧道必须回 403，实际 HTTP=%d resp=%s", sentinelPort, code, resp)
	}
}
