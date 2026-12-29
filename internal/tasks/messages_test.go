package tasks

import (
	"encoding/json"
	"errors"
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
	task.LogWeb("旧", msg.New("test.first", nil, "新"))
	for i := 1; i <= logMax; i++ {
		task.Logf("日志 %d", i)
	}
	task.LogMessage(msg.New("test.last", nil, "尾"))
	task.AddWarning(Warning{TitleMsg: msg.New("test.warning", nil, "标题"), Note: "原说明", NoteMsg: msg.New("test.note", nil, "新说明")})
	task.Fail(msg.Legacy(msg.Errorf("test.error", nil, "新报错"), "原报错"))
	for _, tk := range []*Task{task, NewManagerAt(dir).Get(task.ID())} {
		if tk == nil {
			t.Fatal("未恢复任务")
		}
		sn := tk.WebSnapshot()
		if sn.TitleMsg.ID != "test.title" || sn.Steps[0].NameMsg.ID != "test.step" || sn.Warnings[0].Note != "新说明" || sn.Warnings[0].NoteMsg.ID != "test.note" || sn.ErrorMsg.ID != "test.error" || sn.Err != "新报错" {
			t.Fatal("提示未恢复")
		}
		if len(sn.LogMeta) != 4 || sn.LogMeta[0].Index != 0 || sn.LogMeta[1].OmittedCount != 3 || sn.LogMeta[1].Msg.ID != "progress.log.omitted" || sn.LogMeta[2].Index != logMax-1 || sn.LogMeta[3].Index != logMax || sn.Log[0] != "新" || sn.Log[logMax] != "❌ 新报错" {
			t.Fatal(sn.LogMeta)
		}
		b, _ := json.Marshal(tk.Snapshot())
		if strings.Contains(string(b), "Msg") || strings.Contains(string(b), "新报错") {
			t.Fatal("普通快照混入界面表示")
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
