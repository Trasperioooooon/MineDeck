package web

import (
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"minedeck/internal/app"
	"minedeck/internal/cases"
	"minedeck/internal/events"
)

// 故障记录的几条接口从头走一遍：真的事件、真的落盘。
func TestCaseRoutes(t *testing.T) {
	e := newFullEnv(t)
	ip := "/api/instances/" + url.PathEscape("生存服")
	get := func(method, path, body string, code int, v any) {
		t.Helper()
		var r struct{ Data json.RawMessage }
		if err := json.Unmarshal(e.call(t, method, path, body, code).Body.Bytes(), &r); err != nil {
			t.Fatal(err)
		}
		if v != nil {
			if err := json.Unmarshal(r.Data, v); err != nil {
				t.Fatalf("%s %s：%v %s", method, path, err, r.Data)
			}
		}
	}
	if s := e.call(t, "GET", ip+"/cases", "", 200).Body.String(); !strings.Contains(s, `"data":[]`) {
		t.Fatalf("没有时应是空数组：%s", s)
	}
	i, err := e.mgr.Get("生存服")
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range []string{"[MineDeck] 启动: java -jar server.jar nogui", "[12:00:00] [main/ERROR]: bad", "java.lang.IllegalStateException: x", "[MineDeck] 服务器进程已退出（exit status 1）"} {
		i.Console.Append(l)
	}
	events.Publish("instance.crash", map[string]any{"instance": "生存服"})
	var list []cases.Item
	for end := time.Now().Add(10 * time.Second); len(list) == 0 && time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		get("GET", ip+"/cases", "", 200, &list)
	}
	if len(list) != 1 {
		t.Fatal("没记下来")
	}
	u := "/api/cases/" + list[0].ID
	get("PUT", u+"/note", `{"inst":"生存服","cause":"原因一"}`, 200, nil)
	get("PUT", u+"/note", `{"inst":"生存服"}`, 400, nil)
	get("POST", u+"/resolve", "", 200, nil)
	var r cases.Report
	get("GET", u+"/report?omit=log,mods", "", 200, &r)
	if !strings.Contains(r.Text, "原因一") || strings.Contains(r.Text, "### 关键日志") || r.Digest == "" {
		t.Errorf("%+v", r)
	}
	get("POST", u+"/hide", "", 200, nil)
	get("POST", u+"/submit", `{"digest":"`+strings.Repeat("0", 64)+`"}`, 409, nil) // 和看过的不一样：不发
	get("POST", u+"/submit", `{}`, 400, nil)
	get("POST", u+"/withdraw", "", 200, nil) // 没提交过，不用联网
	if get("GET", ip+"/cases", "", 200, &list); !list[0].Hidden || list[0].Submitted || list[0].State != cases.Fixed {
		t.Errorf("%+v", list[0])
	}
	get("DELETE", u, "", 200, nil)
	if fs, _ := os.ReadDir(filepath.Join(app.Base, "data", "cases")); len(fs) != 0 {
		t.Errorf("文件没删：%d", len(fs))
	}
	for _, x := range [][2]string{{"DELETE", u}, {"GET", u + "/report"}, {"POST", u + "/resolve"}, {"POST", u + "/hide"}, {"POST", u + "/withdraw"}} {
		get(x[0], x[1], "", 404, nil)
	}
	get("GET", "/api/instances/none/cases", "", 404, nil)
}
