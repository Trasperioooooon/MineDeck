package main

import (
	"bytes"
	"testing"
)

func TestMacSecondInstanceAlert(t *testing.T) {
	dir := t.TempDir()
	var stderr bytes.Buffer
	var alerts []string
	oldAlert, oldStderr := singleInstanceAlert, singleInstanceStderr
	singleInstanceAlert = func(msg string) { alerts = append(alerts, msg) }
	singleInstanceStderr = &stderr
	t.Cleanup(func() { singleInstanceAlert, singleInstanceStderr = oldAlert, oldStderr })
	release, ok := ensureSingleInstance(dir, false)
	if !ok {
		t.Fatal(stderr.String())
	}
	defer release()
	for _, quiet := range []bool{true, false} {
		if unlock, ok := ensureSingleInstance(dir, quiet); ok {
			unlock()
			t.Fatal("第二份程序不应启动")
		}
		if stderr.String() != alreadyRunningMsg+"\n" {
			t.Fatalf("标准错误提示不符：%q", stderr.String())
		}
		stderr.Reset()
		if quiet && len(alerts) != 0 {
			t.Fatal("静默启动不应弹窗")
		}
	}
	if len(alerts) != 1 || alerts[0] != alreadyRunningMsg {
		t.Fatalf("直接启动第二份应提示一次：%v", alerts)
	}
}
