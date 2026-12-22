package ai

import (
	"errors"
	"fmt"
	"maps"
	"net/http"
	"os"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

func addCustom(t *testing.T, s *Service, url, key string, activate bool) string {
	t.Helper()
	v, err := s.SaveProfile(ProfilePatch{Preset: strp(CustomID), BaseURL: &url, Model: strp("m"), Key: &key, Activate: activate})
	if err != nil {
		t.Fatal(err)
	}
	return v.Profiles[len(v.Profiles)-1].ID
}

func TestProfilePairing(t *testing.T) {
	a, b := twoSites(t)
	keys := &memKeys{m: map[string]string{"ai.key": "unused-legacy"}}
	opts := Options{Dir: t.TempDir(), Keys: keys, HTTP: a.srv.Client()}
	s := NewService(opts)
	first := addCustom(t, s, a.srv.URL, commitOldKey, true)
	second := addCustom(t, s, b.srv.URL, commitNewKey, false)
	if first == second || first == "main" || !profileID.MatchString(first) || !profileID.MatchString(second) || s.View().Active != first {
		t.Fatal("新项 id 或启用状态错误")
	}
	if keys.m["ai.key."+first] != commitOldKey || keys.m["ai.key."+second] != commitNewKey || keys.m["ai.key"] != "unused-legacy" {
		t.Fatal("没有按 id 分别存储 Key")
	}
	keys.failSet = func(string, string) error { t.Fatal("切换不应写密钥库"); return nil }
	ctx := t.Context()
	for _, id := range []string{second, first, second, first} {
		if _, err := s.UseProfile(id); err != nil {
			t.Fatal(err)
		}
		s = NewService(opts)
		cl, target, err := s.ClientWithCurrent(false)
		if err != nil || target.ID != id {
			t.Fatal("重启后未选中指定配置")
		}
		if _, err := cl.ListModels(ctx); err != nil {
			t.Fatal(err)
		}
		for _, x := range []string{first, second} {
			if _, err := s.Models(ctx, ModelsRequest{ID: x}); err != nil {
				t.Fatal(err)
			}
		}
	}
	for _, pair := range []struct {
		srv *fakeServer
		key string
	}{{a, commitOldKey}, {b, commitNewKey}} {
		reqs := pair.srv.requests()
		if len(reqs) != 6 {
			t.Fatalf("请求数 %d，期望 6", len(reqs))
		}
		for _, r := range reqs {
			if r.Header.Get("Authorization") != "Bearer "+pair.key {
				t.Fatal("地址和鉴权头不匹配")
			}
		}
	}
	if _, err := s.Models(ctx, ModelsRequest{ID: first, BaseURL: b.srv.URL}); err != nil {
		t.Fatal(err)
	}
	if got := b.requests(); len(got) != 7 || got[6].Header.Get("Authorization") != "" {
		t.Fatal("跨站点使用了保存的密钥")
	}
}

func TestProfileConcurrentSwitch(t *testing.T) {
	a, b := twoSites(t)
	s := NewService(Options{Dir: t.TempDir(), Keys: &memKeys{m: map[string]string{}}, HTTP: a.srv.Client()})
	ids := []string{addCustom(t, s, a.srv.URL, commitOldKey, true), addCustom(t, s, b.srv.URL, commitNewKey, false)}
	var wg sync.WaitGroup
	for range 3 {
		wg.Go(func() {
			for range 40 {
				cl, target, err := s.ClientWithCurrent(false)
				if err != nil {
					t.Error(err)
					return
				}
				if !(target.ID == ids[0] && cl.cfg.BaseURL == a.srv.URL && cl.cfg.Key == commitOldKey || target.ID == ids[1] && cl.cfg.BaseURL == b.srv.URL && cl.cfg.Key == commitNewKey) {
					t.Error("并发取到不同配置的地址和密钥")
					return
				}
				if _, err := cl.ListModels(t.Context()); err != nil {
					t.Error(err)
					return
				}
			}
		})
	}
	for i := range 20 {
		if _, err := s.UseProfile(ids[i%2]); err != nil {
			t.Error(err)
		}
	}
	wg.Wait()
	for _, srv := range []*fakeServer{a, b} {
		want := commitOldKey
		if srv == b {
			want = commitNewKey
		}
		for _, r := range srv.requests() {
			if r.Header.Get("Authorization") != "Bearer "+want {
				t.Fatal("并发切换时收到错误的 Key")
			}
		}
	}
}

// 模拟密钥库里恰好有与随机 id 同名的孤立项。
type orphanKeys struct{ *memKeys }

func (k orphanKeys) Get(name string) (string, error) {
	if _, ok := k.m[name]; !ok && k.m["cleared"] == "" {
		k.m[name] = commitOldKey
	}
	return k.memKeys.Get(name)
}

func TestProfileClearsOrphanBeforeCreate(t *testing.T) {
	keys := orphanKeys{&memKeys{m: map[string]string{}}}
	s := NewService(Options{Dir: t.TempDir(), Keys: keys, HTTP: (&noDial{}).client()})
	keys.failSet = func(name, value string) error {
		if _, err := os.Stat(s.settingsPath()); !os.IsNotExist(err) || value != "" || keys.m[name] != commitOldKey {
			t.Fatal("首步应在写设置前清除同名残留")
		}
		keys.m["cleared"] = "yes"
		return nil
	}
	v, err := s.SaveProfile(ProfilePatch{Preset: strp("deepseek"), Activate: true})
	if err != nil || v.KeySet || v.Enabled || keys.m["cleared"] == "" {
		t.Fatal("新配置继承了残留密钥")
	}
	if _, err := s.Client(false); !errors.Is(err, ErrDisabled) {
		t.Fatal("残留密钥不应被发送")
	}
}

func TestProfileWriteFailures(t *testing.T) {
	for _, op := range []string{"新建", "换密钥", "换地址", "换地址不填密钥", "删除"} {
		steps := []string{"清密钥", "写设置"}
		if op != "删除" && op != "换地址不填密钥" {
			steps = append(steps, "写密钥")
		}
		for _, step := range steps {
			t.Run(op+"/"+step, func(t *testing.T) {
				keys := &memKeys{m: map[string]string{}}
				opts := Options{Dir: t.TempDir(), Keys: keys, HTTP: (&noDial{}).client()}
				s := NewService(opts)
				id := addCustom(t, s, "https://original.example", commitOldKey, true)
				addCustom(t, s, "https://unrelated.example", "unrelated-token", false)
				s.prices.wait()
				before := s.View()
				oldKeys := maps.Clone(keys.m)
				onDisk, err := os.ReadFile(s.settingsPath())
				if err != nil {
					t.Fatal(err)
				}
				var calls []string
				keys.failSet = func(name, k string) error {
					if name == keyName(before.Profiles[1].ID) {
						t.Fatal("改动了无关配置")
					}
					action := "清密钥"
					if k != "" {
						action = "写密钥"
					}
					calls = append(calls, action)
					if action == step && k != commitOldKey {
						return errors.New("模拟写入失败")
					}
					return nil
				}
				if step == "写设置" {
					s.dir = s.settingsPath()
				} // 将已有文件作为目录，使写入失败，原文件保持可供重读。
				pt := ProfilePatch{ID: id, Key: strp(commitNewKey)}
				switch op {
				case "新建":
					pt.ID, pt.Preset, pt.Activate = "", strp("deepseek"), true
				case "换地址", "换地址不填密钥":
					pt.BaseURL = strp("https://other.example")
					if op == "换地址不填密钥" {
						pt.Key = nil
					}
				}
				if op == "删除" {
					_, err = s.RemoveProfile(id, nil)
				} else {
					_, err = s.SaveProfile(pt)
				}
				s.dir = opts.Dir
				keys.failSet = nil
				if err == nil || len(calls) == 0 || calls[0] != "清密钥" || step == "写密钥" && (len(calls) < 2 || calls[1] != "写密钥") {
					t.Fatalf("未触发指定失败，写入步骤 %v", calls)
				}
				if !maps.Equal(keys.m, oldKeys) {
					t.Fatal("失败后密钥库未还原")
				}
				got, err := os.ReadFile(s.settingsPath())
				if err != nil || string(got) != string(onDisk) {
					t.Fatal("设置文件未还原")
				}
				for _, v := range []View{s.View(), NewService(opts).View()} {
					if v.Active != before.Active || !reflect.DeepEqual(v.Profiles, before.Profiles) {
						t.Fatal("失败后内存或重启状态不一致")
					}
				}
			})
		}
	}
}

func TestProfileInFlight(t *testing.T) {
	for _, op := range []string{"切走", "切回", "换密钥", "改回原模型", "删除"} {
		t.Run(op, func(t *testing.T) {
			entered, release := make(chan struct{}), make(chan struct{})
			f := newFake(t, func(_ int, r recorded, w http.ResponseWriter) {
				if r.Header.Get("Authorization") != "Bearer "+commitOldKey {
					t.Error("测试请求的鉴权头不匹配")
				}
				close(entered)
				select {
				case <-release:
				case <-time.After(10 * time.Second):
					t.Error("请求没有释放")
				}
				serve(t, w, "claude/tools.sse")
			})
			opts := Options{Dir: t.TempDir(), Keys: &memKeys{m: map[string]string{}}, HTTP: f.srv.Client()}
			s := NewService(opts)
			pt := ProfilePatch{Preset: strp(CustomID), Protocol: ptrTo(Anthropic), BaseURL: &f.srv.URL, Model: strp("m"), Key: strp(commitOldKey), Activate: true}
			first, err := s.SaveProfile(pt)
			if err != nil {
				t.Fatal(err)
			}
			pt.Activate, pt.Key = false, strp(commitNewKey)
			v, err := s.SaveProfile(pt)
			if err != nil {
				t.Fatal(err)
			}
			id, other := first.Active, v.Profiles[1].ID
			cl, target, err := s.ClientWithCurrent(true)
			if err != nil {
				t.Fatal(err)
			}
			done := make(chan error, 1)
			go func() {
				res, err := s.TestProfile(t.Context(), id)
				if err == nil && (!res.OK || res.Eager == nil || res.Fallback == nil) {
					err = fmt.Errorf("未得到测试结论")
				}
				done <- err
			}()
			select {
			case <-entered:
			case <-time.After(10 * time.Second):
				t.Fatal("测试未发出")
			}
			_, err = s.UseProfile(other)
			if err != nil {
				t.Fatal(err)
			}
			switch op {
			case "切回":
				_, err = s.UseProfile(id)
			case "换密钥":
				_, err = s.SaveProfile(ProfilePatch{ID: id, Key: strp("changed")})
			case "改回原模型":
				if _, err = s.SaveProfile(ProfilePatch{ID: id, Model: strp("changed")}); err != nil {
					t.Fatal(err)
				}
				_, err = s.SaveProfile(ProfilePatch{ID: id, Model: strp("m")})
			case "删除":
				_, err = s.RemoveProfile(id, nil)
			}
			close(release)
			if err != nil {
				t.Fatal(err)
			}
			if err := <-done; err != nil {
				t.Fatal(err)
			}
			if err := s.NoteUnsupported(target); err != nil {
				t.Fatal(err)
			}
			cl.cfg.OnDropReasoning()
			accept := strings.HasPrefix(op, "切")
			for _, check := range []*Service{s, NewService(opts)} {
				b, _, err := check.selected(other)
				if err != nil || b.ToolCapability != "" || b.noEcho || b.Eager != nil || b.Fallback != nil {
					t.Fatal("在途结果污染了另一家")
				}
				a, _, err := check.selected(id)
				if op == "删除" {
					if !errors.Is(err, ErrProfileNotFound) {
						t.Fatal("晚到结果恢复了已删除项")
					}
					continue
				}
				if err != nil || (a.ToolCapability == ToolsNone) != accept || (a.Eager != nil) != accept || (a.Fallback != nil) != accept || a.noEcho != (accept && check == s) {
					t.Fatal("在途结果没有按发起时的 id 和版本生效")
				}
			}
		})
	}
}

// 删掉使用中的那一家：接上后面第一家配置齐全的，到末尾就回到开头；都不齐全时用紧挨着的下一家；删到一家不剩就停用。
func TestRemoveActivePicksUsableNext(t *testing.T) {
	s := NewService(Options{Dir: t.TempDir(), Keys: &memKeys{m: map[string]string{}}, HTTP: (&noDial{}).client()})
	first := addCustom(t, s, "https://first.example", commitOldKey, false)
	active := addCustom(t, s, "https://active.example", commitOldKey, true)
	noKey := func(preset string) string {
		v, err := s.SaveProfile(ProfilePatch{Preset: strp(preset), Model: strp("m")})
		if err != nil {
			t.Fatal(err)
		}
		return v.Profiles[len(v.Profiles)-1].ID
	}
	deepseek, openai := noKey("deepseek"), noKey("openai")
	for _, step := range []struct{ remove, active string }{
		{active, first},    // 后面两家没填 Key，跳过，绕回开头
		{first, deepseek},  // 剩下的都不齐全：紧挨着的下一家
		{deepseek, openai}, // 同上
		{openai, ""},
	} {
		v, err := s.RemoveProfile(step.remove, nil)
		if err != nil || v.Active != step.active || v.Disabled != (step.active == "") {
			t.Fatalf("删掉 %s 以后应改用 %q：%q（停用=%v）%v", step.remove, step.active, v.Active, v.Disabled, err)
		}
	}
}
