// Package webhook 把事件总线上的事件以 JSON POST 推送到用户配置的 URL（失败重试 3 次）。
package webhook

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"runtime"
	"strings"
	"time"

	"minedeck/internal/app"
	"minedeck/internal/dl"
	"minedeck/internal/events"
)

var testForceLinuxSSRF bool

func strictWebhookActive() bool {
	return runtime.GOOS == "linux" || testForceLinuxSSRF
}

var strictWebhookClient = &http.Client{
	Transport:     app.NewPublicStrictTransport(15 * time.Second),
	CheckRedirect: app.CheckPublicRedirect,
}

var allowLocalWebhookClient = &http.Client{
	Transport:     app.NewWebhookAllowLocalTransport(15 * time.Second),
	CheckRedirect: app.CheckWebhookAllowLocalRedirect,
}

// Init 订阅事件总线（URL 实时读取配置，改配置即时生效）。
func Init() {
	events.Subscribe(func(e events.Event) {
		rawURL := app.GetConfig().WebhookURL
		if rawURL == "" {
			return
		}
		body, err := json.Marshal(e)
		if err != nil {
			return
		}
		for attempt := 0; attempt < 3; attempt++ {
			if attempt > 0 {
				time.Sleep(time.Duration(attempt*3) * time.Second)
			}
			if post(rawURL, body) {
				return
			}
		}
	})
}

func post(rawURL string, body []byte) bool {
	client := dl.Client
	if strictWebhookActive() {
		u, err := url.Parse(strings.TrimSpace(rawURL))
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil {
			return false
		}
		if app.AllowLocalWebhookURL() {
			if app.IsDisallowedWebhookTargetHostAllowLocal(u.Hostname()) {
				return false
			}
			client = allowLocalWebhookClient
		} else {
			if app.IsDisallowedRemoteTargetHost(u.Hostname()) {
				return false
			}
			client = strictWebhookClient
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, rawURL, bytes.NewReader(body))
	if err != nil {
		return false
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", dl.UA)
	resp, err := client.Do(req)
	if err != nil {
		return false
	}
	resp.Body.Close()
	return resp.StatusCode >= 200 && resp.StatusCode < 300
}
