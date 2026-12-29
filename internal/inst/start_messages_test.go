package inst

import (
	"strings"
	"testing"

	"minedeck/internal/msg"
)

func TestStartFailureMessages(t *testing.T) {
	i := &Instance{Dir: t.TempDir(), Console: newConsole()}
	e := &portBusyError{port: 25565, owner: "owner"}
	if i.startFailed(e, true) != e {
		t.Fatal("错误被替换")
	}
	text, m := i.StartFailure()
	rec := loadStartRecord(i.Dir)
	if text != e.Error() || rec.Error != text || m.ID != "start.port.owner" || rec.ErrorMsg.Args["port"] != "25565" {
		t.Fatal(rec)
	}
	poll, _, cancel := i.Console.SubscribeMessages()
	defer cancel()
	lines, meta, _ := poll()
	if len(lines) != 1 || meta[0].ID != "start.error" || meta[0].Args["reason"].(*msg.Message).ID != m.ID {
		t.Fatal(lines, meta)
	}
	saveStartFail(i.Dir, "旧记录", nil)
	if old := loadStartRecord(i.Dir); old.ErrorMsg != nil || old.Error != "旧记录" {
		t.Fatal(old)
	}
}

func TestWorldOperationMessages(t *testing.T) {
	m, _ := importEnv(t)
	i := &Instance{Settings: Settings{Name: "demo"}}
	m.insts[i.Name] = i
	release, err := m.UseWorldMessage(i, msg.New("start.preparing", nil, "准备启动"))
	if err != nil {
		t.Fatal(err)
	}
	_, err = m.BeginWorldChangeInstance(i, "测试")
	if err == nil || !strings.Contains(err.Error(), "准备启动") || msg.FromError(err).Args["operation"].(*msg.Message).ID != "start.preparing" {
		t.Fatal(err)
	}
	release()
	if m.WorldUsers(i.Name) != "" || len(m.worldUseMsg) != 0 {
		t.Fatal("占用释放后残留消息")
	}
}
