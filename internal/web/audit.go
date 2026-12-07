package web

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"minedeck/internal/app"
	"minedeck/internal/atomicfile"
)

const (
	authAuditFilename = "auth-audit.jsonl"
	authAuditMaxLines = 500
)

// AuthAuditEvent 表示认证与会话安全审计日志单条记录（不记录任何提交的密码原文）。
type AuthAuditEvent struct {
	TS        time.Time `json:"ts"`
	Event     string    `json:"event"`
	IP        string    `json:"ip"`
	Device    string    `json:"device"`
	SessionID string    `json:"sessionId,omitempty"`
	Detail    string    `json:"detail,omitempty"`
}

var auditMu sync.Mutex

func auditLogPath() string {
	if app.Base == "" {
		return ""
	}
	return filepath.Join(app.DataDir(), authAuditFilename)
}

func auditPathOverride(dir string) string {
	if dir != "" {
		return filepath.Join(dir, authAuditFilename)
	}
	return auditLogPath()
}

// deviceFromUA 从 User-Agent 提取简明设备描述（绝不存原始超长 UA）。
func deviceFromUA(ua string) string {
	u := strings.ToLower(ua)
	osName := "未知系统"
	switch {
	case strings.Contains(u, "iphone"):
		osName = "iPhone"
	case strings.Contains(u, "ipad"):
		osName = "iPad"
	case strings.Contains(u, "android"):
		osName = "Android"
	case strings.Contains(u, "windows"):
		osName = "Windows"
	case strings.Contains(u, "mac os x") || strings.Contains(u, "macintosh"):
		osName = "macOS"
	case strings.Contains(u, "linux"):
		osName = "Linux"
	}
	browser := ""
	switch {
	case strings.Contains(u, "edg/") || strings.Contains(u, "edge/"):
		browser = "Edge"
	case strings.Contains(u, "firefox/") || strings.Contains(u, "fxios/"):
		browser = "Firefox"
	case strings.Contains(u, "chrome/") || strings.Contains(u, "crios/"):
		browser = "Chrome"
	case strings.Contains(u, "safari/") && (osName == "iPhone" || osName == "iPad" || osName == "macOS"):
		browser = "Safari"
	case strings.Contains(u, "curl/"):
		browser = "curl"
	case strings.Contains(u, "minedeck"):
		browser = "MineDeck CLI"
	}
	if browser == "" {
		if osName == "未知系统" {
			return "浏览器"
		}
		return osName
	}
	return osName + " · " + browser
}

func appendAuthAudit(ev AuthAuditEvent) {
	if ev.TS.IsZero() {
		ev.TS = time.Now().UTC()
	}
	p := auditLogPath()
	if p == "" || !app.StorageReady() {
		return
	}
	if _, err := app.EnsureDataDir(); err != nil {
		return
	}

	lineBytes, err := json.Marshal(ev)
	if err != nil {
		return
	}

	auditMu.Lock()
	defer auditMu.Unlock()

	var lines [][]byte
	if raw, err := os.ReadFile(p); err == nil {
		for _, ln := range bytes.Split(raw, []byte("\n")) {
			ln = bytes.TrimSpace(ln)
			if len(ln) > 0 {
				lines = append(lines, ln)
			}
		}
	}
	lines = append(lines, lineBytes)
	if len(lines) > authAuditMaxLines {
		lines = lines[len(lines)-authAuditMaxLines:]
	}
	var out bytes.Buffer
	for _, ln := range lines {
		out.Write(ln)
		out.WriteByte('\n')
	}
	_ = atomicfile.Write(p, out.Bytes(), 0o600)

	if isSecurityAlertEvent(ev) {
		markUnseenAlert(ev.TS)
	}
}

func isSecurityAlertEvent(ev AuthAuditEvent) bool {
	switch ev.Event {
	case "ban_triggered", "ban_suppressed_summary", "session_revoked":
		return true
	case "login_success":
		return strings.Contains(ev.Detail, "新地址")
	default:
		return false
	}
}

func readAuthAuditEvents() []AuthAuditEvent {
	p := auditLogPath()
	if p == "" {
		return nil
	}
	auditMu.Lock()
	raw, err := os.ReadFile(p)
	auditMu.Unlock()
	if err != nil {
		return nil
	}
	var out []AuthAuditEvent
	for _, ln := range bytes.Split(raw, []byte("\n")) {
		ln = bytes.TrimSpace(ln)
		if len(ln) == 0 {
			continue
		}
		var ev AuthAuditEvent
		if json.Unmarshal(ln, &ev) == nil {
			out = append(out, ev)
		}
	}
	// 最新在前
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out
}

var alertStateMu sync.Mutex
var unseenAlertCount int
var lastAlertViewedAt time.Time
var knownLoginIPs = map[string]struct{}{}

func recordKnownIP(ip string) bool {
	if ip == "" {
		return false
	}
	alertStateMu.Lock()
	defer alertStateMu.Unlock()
	if len(knownLoginIPs) == 0 {
		// 首次登录或重启恢复从最近审计里加载已知 IP
		alertStateMu.Unlock()
		evs := readAuthAuditEvents()
		alertStateMu.Lock()
		for _, ev := range evs {
			if ev.Event == "login_success" && ev.IP != "" {
				knownLoginIPs[ev.IP] = struct{}{}
			}
		}
	}
	if len(knownLoginIPs) == 0 {
		knownLoginIPs[ip] = struct{}{}
		return false
	}
	_, seen := knownLoginIPs[ip]
	knownLoginIPs[ip] = struct{}{}
	return !seen
}

func markUnseenAlert(_ time.Time) {
	alertStateMu.Lock()
	unseenAlertCount++
	alertStateMu.Unlock()
}

func getUnseenAlertCount() int {
	alertStateMu.Lock()
	defer alertStateMu.Unlock()
	return unseenAlertCount
}

func clearUnseenAlerts() {
	alertStateMu.Lock()
	unseenAlertCount = 0
	lastAlertViewedAt = time.Now().UTC()
	alertStateMu.Unlock()
}
