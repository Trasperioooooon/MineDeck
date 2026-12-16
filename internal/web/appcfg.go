package web

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"minedeck/internal/app"
	"minedeck/internal/ops"
	"minedeck/internal/secret"
	"minedeck/internal/update"
)

// OnShutdown 由 main 注入：前端「退出程序」按钮触发（浏览器回退模式下唯一的退出途径）。
var OnShutdown func()

func (s *Server) handleApp(w http.ResponseWriter, r *http.Request) {
	info, _ := authInfoOf(r)
	c := callerOf(r)
	cfg := app.GetConfig()
	s.do(w, r, "app.info", nil, func(body map[string]any) {
		canManage := c.Local || c.RemoteAdmin
		remoteSwitchLocked := app.IsRemoteSwitchLocked(cfg)
		tlsSelfSigned := IsSelfSignedTLS(cfg)

		body["platform"] = runtime.GOOS
		body["headless"] = app.IsLinuxHeadless()
		body["https"] = info.IsHTTPS
		body["tlsActive"] = app.RuntimeTLS || info.IsHTTPS
		body["tlsSelfSigned"] = tlsSelfSigned
		body["listenMode"] = app.RuntimeListenMode
		body["effectiveListenMode"] = cfg.EffectiveListenMode()
		body["localPort"] = app.RuntimeLocalPort
		body["local"] = c.Local
		body["remoteAdmin"] = c.RemoteAdmin
		body["canManage"] = canManage
		body["remoteSwitchLocked"] = remoteSwitchLocked
		if info.Session != nil {
			weakPw := app.IsLinuxHeadless() && info.Session.WeakPassword
			body["authMode"] = "session"
			body["csrfToken"] = info.Session.CSRFToken
			body["sessionId"] = info.Session.ID
			body["weakPassword"] = weakPw
		} else {
			body["authMode"] = "token"
		}
		if n := getUnseenAlertCount(); n > 0 {
			body["unseenAuthAlerts"] = n
		}
		data, ok := body["data"].(map[string]any)
		if ok {
			if problem := secret.KeyFileProblem(); problem != "" {
				data["keyFileError"] = problem
			}
			data["headless"] = body["headless"]
			data["https"] = body["https"]
			data["tlsActive"] = body["tlsActive"]
			data["tlsSelfSigned"] = tlsSelfSigned
			data["listenMode"] = body["listenMode"]
			data["effectiveListenMode"] = body["effectiveListenMode"]
			data["localPort"] = body["localPort"]
			data["local"] = c.Local
			data["remoteAdmin"] = c.RemoteAdmin
			data["canManage"] = canManage
			data["remoteSwitchLocked"] = remoteSwitchLocked
			data["authMode"] = body["authMode"]
			if info.Session != nil {
				data["csrfToken"] = info.Session.CSRFToken
				data["sessionId"] = info.Session.ID
				data["weakPassword"] = app.IsLinuxHeadless() && info.Session.WeakPassword
			}
			if n, has := body["unseenAuthAlerts"]; has {
				data["unseenAuthAlerts"] = n
			}
		}
		if data, ok := body["data"].(map[string]any); ok {
			if warn := update.SystemdEnvWarning(); warn != "" {
				data["serviceUnitWarning"] = warn
			}
		}
	})
}

func (s *Server) handleShutdown(w http.ResponseWriter, r *http.Request) {
	s.do(w, r, "app.shutdown", optionalBodyArgs(r))
}

func (s *Server) handleSetConfig(w http.ResponseWriter, r *http.Request) {
	info, _ := authInfoOf(r)
	beforeCfg := app.GetConfig()
	var finishPwChange func()
	defer func() {
		if finishPwChange != nil {
			finishPwChange()
		}
	}()

	parse := func() (ops.Args, error) {
		a, err := bodyArgs(r)()
		if err != nil {
			return nil, err
		}
		var probe struct {
			LANPassword string `json:"lanPassword"`
		}
		if json.Unmarshal(a, &probe) == nil && probe.LANPassword != "" {
			finishPwChange = sessions.BeginWebPasswordChange()
		}
		return a, nil
	}

	s.do(w, r, "app.config.set", parse, func(body map[string]any) {
		afterCfg := app.GetConfig()
		// 只有这次请求自己带了新密码（finishPwChange 非空）才走轮换或全清：别的设备同时改了密码、这里只存无关设置时，
		// 前后哈希也对不上，这时当成本次改了密码会把刚改完密码那位的新会话一起清掉
		if finishPwChange != nil && afterCfg.AccessPasswordHash != beforeCfg.AccessPasswordHash {
			if info.Session != nil {
				ipStr := info.ClientIP.Unmap().String()
				if rec, rawTok, ok := sessions.RotateAfterPasswordChange(info.Session.ID, ipStr, r.UserAgent()); ok {
					writeSessionCookie(w, r, info, rawTok, rec.ExpiresAt)
					body["csrfToken"] = rec.CSRFToken
					body["weakPassword"] = false
				} else {
					sessions.ClearAll(ipStr, r.UserAgent(), "修改访问密码时当前会话已失效，现有会话全部下线")
					clearSessionCookies(w)
				}
			} else {
				sessions.ClearAll(info.ClientIP.Unmap().String(), r.UserAgent(), "修改访问密码，现有会话全部下线")
			}
			sessions.NoteHashChangedLocally(afterCfg.AccessPasswordHash, remoteAccessEnabled(afterCfg))
			loginLimiter.Unban("all")
		} else if remoteAccessEnabled(beforeCfg) && !remoteAccessEnabled(afterCfg) {
			sessions.ClearAll(info.ClientIP.Unmap().String(), r.UserAgent(), "关闭远程访问，所有会话已下线")
			sessions.NoteHashChangedLocally(afterCfg.AccessPasswordHash, false)
		}
		if finishPwChange != nil {
			finishPwChange()
		}
	})
}

func (s *Server) handleUpdateCheck(w http.ResponseWriter, r *http.Request) {
	s.do(w, r, "app.update.check", nil)
}

func (s *Server) handleUpdateApply(w http.ResponseWriter, r *http.Request) {
	s.do(w, r, "app.update.apply", optionalBodyArgs(r))
}

// ---------- 壁纸个性化（程序旁 bg/ 目录；只是界面装饰，不走操作层） ----------

var bgExt = map[string]string{
	".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg",
	".webp": "image/webp", ".gif": "image/gif", ".avif": "image/avif", ".bmp": "image/bmp",
}

func bgDir() string { return filepath.Join(app.Base, "bg") }

// handleBGList 列出 bg/ 目录内的图片文件名（前端随机取一张作背景）。
func (s *Server) handleBGList(w http.ResponseWriter, r *http.Request) {
	var imgs []string
	if ents, err := os.ReadDir(bgDir()); err == nil {
		for _, e := range ents {
			if e.IsDir() {
				continue
			}
			if _, ok := bgExt[strings.ToLower(filepath.Ext(e.Name()))]; ok {
				imgs = append(imgs, e.Name())
			}
		}
	}
	if imgs == nil {
		imgs = []string{}
	}
	writeJSON(w, map[string]any{"images": imgs})
}

// handleBGImage 提供 bg/ 目录内的单张图片（filepath.Base 去除路径成分防穿越）。
func (s *Server) handleBGImage(w http.ResponseWriter, r *http.Request) {
	name := filepath.Base(r.PathValue("name"))
	ct, ok := bgExt[strings.ToLower(filepath.Ext(name))]
	if !ok {
		http.NotFound(w, r)
		return
	}
	f, err := os.Open(filepath.Join(bgDir(), name))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || st.IsDir() {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Cache-Control", "max-age=3600")
	http.ServeContent(w, r, name, st.ModTime(), f)
}
