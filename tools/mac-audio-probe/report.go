package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const permissionHint = "可能没有允许录制系统音频。请在「系统设置」→「隐私与安全」→「录屏与系统录音」中允许 MineDeck 音频验证录制系统音频，然后重新打开应用。"

type metrics map[string]float64

type check struct {
	Name   string  `json:"name"`
	Pass   bool    `json:"pass"`
	Values metrics `json:"values"`
	Detail string  `json:"detail,omitempty"`
}

// 未完成的观察保留空值，避免将查询失败记成“否”。
type pauseObservations struct {
	Callbacks      *uint64 `json:"ioCallbacksDuringPause"`
	ProcessPresent *bool   `json:"processObjectPresentAfterStop"`
	ProcessError   string  `json:"processQueryError,omitempty"`
}

type report struct {
	System              string            `json:"system"`
	Started             time.Time         `json:"started"`
	Elapsed             float64           `json:"elapsedSeconds"`
	Passed              bool              `json:"passed"`
	Conclusion          string            `json:"conclusion"`
	Checks              []check           `json:"checks"`
	AuthorizationWait   float64           `json:"authorizationWaitSeconds"`
	AuthorizationDetail string            `json:"authorizationError,omitempty"`
	Observations        pauseObservations `json:"observations"`

	heard bool
}

func (r *report) add(name string, pass bool, values metrics, err error) {
	item := check{Name: name, Pass: pass && err == nil, Values: values}
	if err != nil {
		item.Detail = err.Error()
	}
	r.Checks = append(r.Checks, item)
}

func (r *report) finish(err error) {
	r.Elapsed = time.Since(r.Started).Seconds()
	if errors.Is(err, errAuthorizationTimeout) {
		r.Passed = false
		r.Checks = []check{}
		r.Conclusion = errAuthorizationTimeout.Error() + permissionHint + "未开始计分检查。"
		return
	}
	if err != nil {
		r.add("验证准备", false, metrics{}, err)
	}
	passed := 0
	for _, item := range r.Checks {
		if item.Pass {
			passed++
		}
	}
	r.Passed = r.heard && passed == len(r.Checks) && err == nil
	r.Conclusion = fmt.Sprintf("通过 %d 项，共 %d 项。", passed, len(r.Checks))
	if err != nil {
		r.Conclusion += err.Error()
	}
	if !r.heard && (err == nil || len(r.Checks) > 1) {
		r.Conclusion += "未录到测试音。" + permissionHint
	}
}

func (r report) text() string {
	var b strings.Builder
	fmt.Fprintf(&b, "MineDeck 音频验证\n%s\n%s，耗时 %.1f 秒\n等待授权 %.3f 秒\n%s\n", r.System, r.Started.Format(time.RFC3339), r.Elapsed, r.AuthorizationWait, r.Conclusion)
	if r.AuthorizationDetail != "" {
		fmt.Fprintf(&b, "授权预检最后一次错误  %s\n", r.AuthorizationDetail)
	}
	for _, c := range r.Checks {
		status := "未通过"
		if c.Pass {
			status = "通过"
		}
		fmt.Fprintf(&b, "\n%s  %s\n", status, c.Name)
		for _, key := range slices.Sorted(maps.Keys(c.Values)) {
			fmt.Fprintf(&b, "  %s  %.3f\n", key, c.Values[key])
		}
		if c.Detail != "" {
			fmt.Fprintf(&b, "  %s\n", c.Detail)
		}
	}
	if len(r.Checks) > 0 {
		b.WriteString("\n暂停期间的观察（不计分）\n")
		callbacks, process := "未测得", "未测得"
		if n := r.Observations.Callbacks; n != nil {
			callbacks = fmt.Sprintf("%d 次", *n)
		}
		if present := r.Observations.ProcessPresent; present != nil {
			process = "否"
			if *present {
				process = "是"
			}
		} else if r.Observations.ProcessError != "" {
			process = r.Observations.ProcessError
		}
		fmt.Fprintf(&b, "  系统 I/O 回调  %s\n  停止输出后音频进程对象仍在列表中  %s\n", callbacks, process)
	}
	return b.String()
}

func (r report) save(dir string) error {
	data, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return err
	}
	base := filepath.Join(dir, "MineDeck音频验证-"+r.Started.Format("20060102-150405.000"))
	return errors.Join(os.WriteFile(base+".json", append(data, '\n'), 0600), os.WriteFile(base+".txt", []byte(r.text()), 0600))
}
