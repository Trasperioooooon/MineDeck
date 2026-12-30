package tasks

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"slices"
	"strings"
	"testing"

	"minedeck/internal/msg"
)

func TestWebMessagesAcrossRestart(t *testing.T) {
	dir := t.TempDir()
	mg := NewManagerAt(dir)
	task, _ := mg.NewWithInfo("标题", []string{"步骤"}, Info{StepIDs: []string{"step"}, TitleMsg: msg.New("test.title", nil, "标题"), StepMessages: map[string]*msg.Message{"step": msg.New("test.step", nil, "步骤")}})
	task.SetRetry(RetrySpec{Op: "instance.create", Persist: true})
	task.StartStep(0)
	task.JavaDownloadProgress(21)(1, 10)
	task.NetRetryMessage("host", msg.New("test.retry", nil, "重试"))
	if sn := task.WebSnapshot(); sn.Net.WhatMsg == nil || sn.LabelMsg.Args["major"] != "21" || mg.WebList()[0].StepMsg.ID != "test.step" {
		t.Fatal(sn)
	}
	task.LogMessage(msg.New("test.first", nil, "首行"))
	for i := 1; i <= logMax; i++ {
		task.Logf("日志 %d", i)
	}
	task.LogMessage(msg.New("test.last", nil, "尾"))
	task.AddWarning(Warning{TitleMsg: msg.New("test.warning", nil, "标题"), NoteMsg: msg.New("test.note", nil, "说明")})
	task.Fail(msg.Errorf("test.error", nil, "报错"))
	for _, tk := range []*Task{task, NewManagerAt(dir).Get(task.ID())} {
		if tk == nil {
			t.Fatal("未恢复任务")
		}
		sn := tk.WebSnapshot()
		if sn.TitleMsg.ID != "test.title" || sn.Steps[0].NameMsg.ID != "test.step" || sn.Warnings[0].Note != "说明" || sn.Warnings[0].NoteMsg.ID != "test.note" || sn.ErrorMsg.ID != "test.error" || sn.Err != "报错" {
			t.Fatal("提示未恢复")
		}
		if len(sn.LogMeta) != 4 || sn.LogMeta[0].Index != 0 || sn.LogMeta[1].OmittedCount != 3 || sn.LogMeta[1].Msg.ID != "progress.log.omitted" || sn.LogMeta[2].Index != logMax-1 || sn.LogMeta[3].Index != logMax || sn.Log[0] != "首行" || sn.Log[logMax] != "❌ 报错" {
			t.Fatal(sn.LogMeta)
		}
		plain := tk.Snapshot()
		if b, _ := json.Marshal(plain); strings.Contains(string(b), "Msg") {
			t.Fatal("普通快照混入消息")
		}
		if !slices.Equal(plain.Log, sn.Log) || plain.Err != sn.Err || plain.Warnings[0].Note != sn.Warnings[0].Note {
			t.Fatal("两种快照的文字应当相同")
		}
	}
}
func TestWebMessageCleared(t *testing.T) {
	task, _ := NewManager().New("标题", []string{"A", "B"})
	task.JavaDownloadProgress(21)(1, 2)
	task.StartStep(1)
	if task.WebSnapshot().LabelMsg != nil {
		t.Fatal("上一标签未清除")
	}
	task.Fail(errors.New("失败"))
	if task.WebSnapshot().ErrorMsg != nil {
		t.Fatal("使用了未知消息")
	}
}

// 断网时的提示由 errhint 补上，任务页同样要取得到它的消息，重启后恢复的任务也一样。
func TestFallbackHintMessage(t *testing.T) {
	dir := t.TempDir()
	task, _ := NewManagerAt(dir).New("标题", []string{"下载"})
	task.SetRetry(RetrySpec{Op: "instance.create", Persist: true})
	task.Fail(fmt.Errorf("下载失败：%w", &net.OpError{Op: "dial", Net: "tcp", Addr: &net.TCPAddr{IP: net.ParseIP("203.0.113.5"), Port: 443}, Err: errors.New("connection refused")}))
	for _, tk := range []*Task{task, NewManagerAt(dir).Get(task.ID())} {
		if tk == nil {
			t.Fatal("未恢复任务")
		}
		sn := tk.WebSnapshot()
		if sn.ErrHint != "连不上远端服务器，请检查网络、代理或稍后再试" || sn.ErrHintMsg == nil || sn.ErrHintMsg.ID != "request.hint.unreachable" {
			t.Errorf("提示 %q，消息 %#v", sn.ErrHint, sn.ErrHintMsg)
		}
		if b, _ := json.Marshal(tk.Snapshot()); strings.Contains(string(b), "Msg") || !strings.Contains(string(b), sn.ErrHint) {
			t.Errorf("普通快照只应有原文：%s", b)
		}
	}
}
