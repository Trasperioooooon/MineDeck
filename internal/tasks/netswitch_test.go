package tasks

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// B5-40：换线路以后快照里留 switchShowFor，下一格进度不清掉它；换步骤、到点、任务结束才没有。
func TestNetSwitch(t *testing.T) {
	mg := NewManager()
	tk, _ := mg.New("新建", []string{"下载", "安装"})
	tk.StartStep(0)
	b, _ := json.Marshal(tk.Snapshot())
	if strings.Contains(string(b), `"netSwitch"`) {
		t.Fatalf("没换过线路时不该有 netSwitch：%s", b)
	}

	tk.NetSwitch("https://bmclapi2.bangbang93.com/version/1.21.1/server", "piston-data.mojang.com")
	tk.ProgressFn("下载 server.jar")(1<<20, 50<<20)
	sw := tk.Snapshot().NetSwitch
	if sw == nil || sw.Host != "piston-data.mojang.com" || sw.From != "bmclapi2.bangbang93.com" || sw.Ago != 0 {
		t.Fatalf("换线路以后、下载又动起来也该留着：%+v", sw)
	}
	if s := tk.Snapshot(); s.Net != nil {
		t.Fatalf("换线路不是重试，不该有 net：%+v", s.Net)
	}

	tk.StartStep(1)
	if sw := tk.Snapshot().NetSwitch; sw != nil {
		t.Fatalf("换步骤后应清掉：%+v", sw)
	}

	old := switchShowFor
	switchShowFor = 30 * time.Millisecond
	defer func() { switchShowFor = old }()
	tk.NetSwitch("a.example", "b.example")
	time.Sleep(60 * time.Millisecond)
	if sw := tk.Snapshot().NetSwitch; sw != nil {
		t.Fatalf("过了 switchShowFor 应不再有：%+v", sw)
	}

	switchShowFor = time.Minute
	tk.NetSwitch("a.example", "b.example")
	tk.Finish("S1")
	if sw := tk.Snapshot().NetSwitch; sw != nil {
		t.Fatalf("任务结束后不该再有：%+v", sw)
	}
}
