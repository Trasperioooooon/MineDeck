package cases

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"minedeck/internal/casewire"
)

func TestWithdrawAfterRemovingInstance(t *testing.T) {
	for _, mode := range []string{"已提交", "未收到回应", "提交过程中删除", "离线移除"} {
		t.Run(mode, func(t *testing.T) {
			const name = "周末生存服"
			b := newBench(t, t.TempDir())
			b.crash("missing-deps", "缺少前置模组", "oldmod")
			id := b.one().ID
			if err := b.s.Resolve(id); err != nil {
				t.Fatal(err)
			}
			report, err := b.s.Report(id, nil)
			if err != nil {
				t.Fatal(err)
			}
			var saved, deleted string
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.Method {
				case http.MethodPost:
					var in casewire.Submission
					if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
						t.Error(err)
					}
					saved = in.Token
					if mode == "提交过程中删除" {
						b.s.Forget(name)
					}
					if mode == "未收到回应" {
						w.WriteHeader(504)
						return
					}
				case http.MethodDelete:
					deleted = r.Header.Get(casewire.TokenHeader)
				}
				_, _ = w.Write([]byte(`{"ok":true}`))
			}))
			defer server.Close()
			b.s.o.Endpoint = server.URL
			err = b.s.Submit(t.Context(), id, nil, report.Digest)
			if (err != nil) != (mode == "未收到回应") {
				t.Fatalf("提交结果异常：%v", err)
			}
			if mode != "离线移除" && mode != "提交过程中删除" {
				b.s.OnOp(name, "instance.delete", "", nil)
			}
			again := benchWithInstances(t, b.dir, map[string]time.Time{name: b.clock().Add(time.Hour)})
			again.s.o.Endpoint = server.URL
			again.none("新服务器不能看到旧记录")
			list := again.s.Feedback()
			if len(list) != 1 || list[0].ID != id || !list[0].Submitted || list[0].Inst != "" || list[0].Unsure != (mode == "未收到回应") {
				t.Fatalf("原报告应能从反馈列表撤回：%+v", list)
			}
			if mode != "离线移除" {
				raw, err := os.ReadFile(filepath.Join(b.dir, id+".json"))
				if err != nil || strings.Contains(string(raw), "oldmod") || strings.Contains(string(raw), name) {
					t.Fatalf("删除后不应保留正文或原实例名：%v", err)
				}
			}
			if _, err := again.s.Report(id, nil); err != ErrNoCase {
				t.Fatal("不能用新服务器的环境重新生成旧报告")
			}
			if err := again.s.Withdraw(t.Context(), id); err != nil || saved == "" || saved != deleted {
				t.Fatalf("撤回结果异常：%v", err)
			}
			if len(again.s.Feedback()) != 0 || len(benchWithInstances(t, b.dir, map[string]time.Time{}).s.Feedback()) != 0 {
				t.Fatal("撤回后不应再显示提交")
			}
		})
	}
}

func TestWithdrawAfterHistoryLimit(t *testing.T) {
	b := newBench(t, t.TempDir())
	b.crash("mixin", "问题")
	c := b.one()
	if err := b.s.Resolve(c.ID); err != nil {
		t.Fatal(err)
	}
	if err := b.s.edit(c.ID, func(item *Case) { item.Token = newID(); item.SubmittedAt = b.clock() }); err != nil {
		t.Fatal(err)
	}
	for range maxCases {
		b.wait(reopenAfter + time.Hour)
		b.crash("java-version", "其他问题")
		items := b.s.List("周末生存服")
		if err := b.s.Resolve(items[0].ID); err != nil {
			t.Fatal(err)
		}
	}
	list := b.s.Feedback()
	if len(list) != 1 || list[0].ID != c.ID || !list[0].Submitted {
		t.Fatalf("超出上限仍应能撤回：%+v", list)
	}
}
