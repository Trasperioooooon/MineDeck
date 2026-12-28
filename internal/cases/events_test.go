package cases

import (
	"os"
	"os/exec"
	"testing"
	"time"

	"minedeck/internal/diag"
	"minedeck/internal/events"
)

func TestDefaultLifecycleSubscription(t *testing.T) {
	// 默认订阅的生命周期和进程相同。单独运行，避免其他用例发布事件时仍调用这里的服务。
	const helper = "MINEDECK_TEST_CASE_EVENTS"
	if os.Getenv(helper) == "" {
		cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestDefaultLifecycleSubscription$")
		cmd.Env = append(os.Environ(), helper+"=1")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("默认订阅验证失败：%v\n%s", err, out)
		}
		return
	}
	const name = "生存服"
	s := New(Options{Dir: t.TempDir(), Probe: func(string) (Probe, error) {
		return Probe{Report: diag.Report{Crashed: true, Findings: []diag.Finding{{Rule: "java-version", Title: "版本要求", Severity: "error"}}}}, nil
	}})
	publish := func(typ string, observed func(*run) bool) {
		t.Helper()
		events.Publish("instance."+typ, map[string]any{"instance": name})
		end := time.Now().Add(5 * time.Second)
		for {
			s.mu.Lock()
			ok := observed(s.runs[name])
			s.mu.Unlock()
			if ok {
				return
			}
			if time.Now().After(end) {
				t.Fatalf("没有处理 instance.%s", typ)
			}
			time.Sleep(time.Millisecond)
		}
	}
	publish("start", func(r *run) bool { return r != nil && r.ready.IsZero() })
	publish("ready", func(r *run) bool { return r != nil && !r.ready.IsZero() })
	publish("stop", func(r *run) bool { return r == nil })
	publish("crash", func(_ *run) bool { return s.openLocked(name) != nil })
}
