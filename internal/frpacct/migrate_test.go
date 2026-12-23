package frpacct

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"

	"minedeck/internal/app"
	"minedeck/internal/secret"
	"minedeck/internal/tunnel"
)

// 老版本存凭据的键名（同 legacyKeys，测试里写死，免得两边一起改错）。
const (
	oldOpenFrpKey = "tunnel.openfrp.authorization"
	oldNatFrpKey  = "tunnel.sakura.token"
)

// newSvcWith 用摆好的密钥存储建一个账户服务（迁移在 New 里做）。
func newSvcWith(t *testing.T, keys KeyStore) (*Service, *fakePlat) {
	t.Helper()
	tempBase(t)
	f := newFakePlat(t)
	s := New(Options{Keys: keys, Tun: tunnel.NewManager(), HTTP: f.client(), WebPort: 27333})
	t.Cleanup(s.Close)
	return s, f
}

func platHits(f *fakePlat) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, c := range f.hits {
		n += c
	}
	return n
}

// 升级上来的：老版本键名下的两样凭据挪到现在的键名下，旧的删掉，两家都算已连接、不用重新连接；挪的时候不联网。
func TestLegacyKeysMigrated(t *testing.T) {
	k := newMemKeys()
	k.m[oldOpenFrpKey], k.m[oldNatFrpKey] = fakeAuth, " "+fakeKey+"\n"
	s, f := newSvcWith(t, k)
	if platHits(f) != 0 {
		t.Fatal("挪凭据不该联网")
	}
	st := s.Status()
	if st.OpenFrp.State != "connected" || st.NatFrp.State != "connected" || st.NatFrp.Session {
		t.Fatalf("状态：%+v", st)
	}
	if k.get(keyOpenFrp) != fakeAuth || k.get(keyNatFrp) != fakeKey || k.get(oldOpenFrpKey) != "" || k.get(oldNatFrpKey) != "" {
		t.Fatalf("密钥存储：%v", k.m)
	}
	if platHits(f) != 0 {
		t.Fatal("看状态不该联网")
	}
	// 挪过来的凭据照常能用
	if o, err := s.Overview(context.Background(), NatFrp, false); err != nil || o.Name == "" {
		t.Fatalf("概览：%+v %v", o, err)
	}
}

// 现在的键名下已经有值时以现在的为准（解不开的也算），旧的照样删掉。
func TestLegacyKeysCurrentWins(t *testing.T) {
	k := newMemKeys()
	k.m[keyNatFrp], k.m[oldNatFrpKey] = fakeKey2, fakeKey
	k.m[keyOpenFrp], k.bad[keyOpenFrp], k.m[oldOpenFrpKey] = "sealed-elsewhere", true, fakeAuth
	s, _ := newSvcWith(t, k)
	if k.get(keyNatFrp) != fakeKey2 || k.get(oldNatFrpKey) != "" || k.get(oldOpenFrpKey) != "" || !k.bad[keyOpenFrp] {
		t.Fatalf("密钥存储：%v %v", k.m, k.bad)
	}
	if st := s.Status(); st.OpenFrp.State != "unreadable" || st.NatFrp.State != "connected" {
		t.Fatalf("状态：%+v", st)
	}
}

// 旧的解不开：删掉，状态是未连接，不报「解不开」（不是这一版存坏的）。
func TestLegacyUnreadableDropped(t *testing.T) {
	k := newMemKeys()
	k.m[oldNatFrpKey], k.bad[oldNatFrpKey] = "sealed-on-another-pc", true
	k.m[oldOpenFrpKey], k.bad[oldOpenFrpKey] = "sealed-on-another-pc", true
	s, _ := newSvcWith(t, k)
	if _, ok := k.m[oldNatFrpKey]; ok {
		t.Fatalf("解不开的旧凭据应删掉：%v", k.m)
	}
	if _, ok := k.m[oldOpenFrpKey]; ok {
		t.Fatalf("解不开的旧凭据应删掉：%v", k.m)
	}
	st := s.Status()
	if st.OpenFrp != (PlatformStatus{State: "none"}) || st.NatFrp != (PlatformStatus{State: "none"}) {
		t.Fatalf("状态应是未连接、不带原因：%+v", st)
	}
}

// 密钥存储读不了：什么都不删，旧的留着；读得了以后，下一次看状态（局域网里也是这个请求）就挪好了。
func TestLegacyKeptWhileStoreUnreadable(t *testing.T) {
	k := newMemKeys()
	k.m[oldNatFrpKey] = fakeKey
	k.loadErr = errors.New("测试：secrets.json 读不了")
	s, _ := newSvcWith(t, k)
	_ = s.Status()
	if k.m[oldNatFrpKey] != fakeKey || k.m[keyNatFrp] != "" {
		t.Fatalf("读不了时不该动：%v", k.m)
	}
	k.mu.Lock()
	k.loadErr = nil
	k.mu.Unlock()
	if st := s.Status(); st.NatFrp.State != "connected" {
		t.Fatalf("读得了以后应挪好：%+v", st)
	}
	if k.get(keyNatFrp) != fakeKey || k.get(oldNatFrpKey) != "" {
		t.Fatalf("密钥存储：%v", k.m)
	}
}

// 写不进去：旧的留着、先拿来用（照已连接算）；写得进去以后挪好、删掉旧的。
func TestLegacyKeptWhileStoreUnwritable(t *testing.T) {
	k := newMemKeys()
	k.m[oldOpenFrpKey] = fakeAuth
	k.setErr = errors.New("测试：secrets.json 写不进去")
	s, _ := newSvcWith(t, k)
	if st := s.Status(); st.OpenFrp.State != "connected" {
		t.Fatalf("旧凭据读得出来，应算已连接：%+v", st)
	}
	if k.get(oldOpenFrpKey) != fakeAuth || k.get(keyOpenFrp) != "" {
		t.Fatalf("写不进去时旧的要留着：%v", k.m)
	}
	if _, err := s.Overview(context.Background(), OpenFrp, false); err != nil {
		t.Fatalf("这时先用旧的：%v", err)
	}
	k.mu.Lock()
	k.setErr = nil
	k.mu.Unlock()
	if st := s.Status(); st.OpenFrp.State != "connected" || k.get(keyOpenFrp) != fakeAuth || k.get(oldOpenFrpKey) != "" {
		t.Fatalf("写得进去以后应挪好：%+v %v", st, k.m)
	}
}

// 没挪完时断开：旧的一起删掉，之后不会又被挪回来变成已连接。
func TestDisconnectDropsLegacy(t *testing.T) {
	k := newMemKeys()
	k.m[oldNatFrpKey] = fakeKey
	k.setErr = errors.New("测试：secrets.json 写不进去")
	s, _ := newSvcWith(t, k)
	if st := s.PlatformStatus(NatFrp); st.State != "connected" {
		t.Fatalf("状态：%+v", st)
	}
	if err := s.Disconnect(NatFrp); err == nil {
		t.Fatal("写不进去时断开应报错（旧的删不掉）")
	}
	k.mu.Lock()
	k.setErr = nil
	k.mu.Unlock()
	if err := s.Disconnect(NatFrp); err != nil {
		t.Fatal(err)
	}
	if st := s.PlatformStatus(NatFrp); st.State != "none" || k.get(oldNatFrpKey) != "" || k.get(keyNatFrp) != "" {
		t.Fatalf("断开以后：%+v %v", st, k.m)
	}
}

// 用真的密钥存储（secrets.json、DPAPI）走一遍：挪完以后文件里没有老版本的键名，新的键名下是加密存的同一串。
func TestLegacyKeysMigratedRealStore(t *testing.T) {
	needDPAPI(t)
	tempBase(t)
	p := filepath.Join(app.Base, "secrets.json")
	sealed, err := secret.Seal(fakeAuth)
	if err != nil {
		t.Fatal(err)
	}
	// 樱花那一项是别的电脑上加密的（这里解不开）
	b, _ := json.Marshal(map[string]string{oldOpenFrpKey: sealed, oldNatFrpKey: "dpapi:AAAA", "cf.key": "dpapi:BBBB"})
	if err := os.WriteFile(p, b, 0o600); err != nil {
		t.Fatal(err)
	}
	store := secret.NewStore(p)
	f := newFakePlat(t)
	s := New(Options{Keys: store, Tun: tunnel.NewManager(), HTTP: f.client(), WebPort: 27333})
	t.Cleanup(s.Close)
	if st := s.Status(); st.OpenFrp.State != "connected" || st.NatFrp.State != "none" {
		t.Fatalf("状态：%+v", st)
	}
	var m map[string]string
	raw, _ := os.ReadFile(p)
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	if _, ok := m[oldOpenFrpKey]; ok {
		t.Fatalf("文件里还有老版本的键：%s", raw)
	}
	if _, ok := m[oldNatFrpKey]; ok {
		t.Fatalf("文件里还有老版本的键：%s", raw)
	}
	if m["cf.key"] != "dpapi:BBBB" || !secret.IsSealed(m[keyOpenFrp]) {
		t.Fatalf("别的项不该动、新的要加密存：%s", raw)
	}
	if v, err := store.Get(keyOpenFrp); err != nil || v != fakeAuth {
		t.Fatalf("新的键名下：%q %v", v, err)
	}
}

// 认定失效时连老版本键名下的那份一起删。摆的是真存储上会有的情形：新值要先加密、加密写不进去（挪不过来），删除却做得成。
// 这时旧凭据先照已连接用；平台说它无效以后状态回到未连接、旧的也删掉，不会下次又被挪回来当成好的用。
func TestExpireDropsLegacy(t *testing.T) {
	k := newMemKeys()
	k.m[oldNatFrpKey] = fakeKey2 // 假平台只认 fakeKey
	k.sealErr = errors.New("测试：加密失败")
	s, _ := newSvcWith(t, k)
	if st := s.PlatformStatus(NatFrp); st.State != "connected" {
		t.Fatalf("旧凭据挪不过来时先照已连接用：%+v", st)
	}
	if _, err := s.Overview(context.Background(), NatFrp, false); codeOf(err) != 409 {
		t.Fatalf("平台说凭据无效：%v", err)
	}
	if st := s.PlatformStatus(NatFrp); st.State != "none" || st.Reason != ReasonExpired {
		t.Fatalf("认定失效以后：%+v", st)
	}
	if _, ok := k.m[oldNatFrpKey]; ok {
		t.Fatalf("旧的应一起删掉：%v", k.m)
	}
}

type tempUnusableErr struct{}

func (tempUnusableErr) Error() string { return "系统钥匙串暂时锁定" }
func (tempUnusableErr) Is(target error) bool {
	return target == secret.ErrUnreadable || target == secret.ErrKeyUnusable
}

type lockableKeyStore struct {
	*memKeys
	mu         sync.Mutex
	lockedKeys map[string]bool
}

func (l *lockableKeyStore) Get(name string) (string, error) {
	l.mu.Lock()
	locked := l.lockedKeys[name]
	l.mu.Unlock()
	if locked {
		return "", tempUnusableErr{}
	}
	return l.memKeys.Get(name)
}

// macOS 下系统钥匙串暂时不可用（未解锁或用户点拒绝，同时满足 ErrUnreadable 与 ErrKeyUnusable）时，
// 旧键名下的凭据绝不能被静默删除；解锁恢复后下一次访问自动完成迁移。
func TestLegacyKeptWhenKeyTemporarilyUnusableOnDarwin(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("仅验证 macOS 钥匙串暂时不可用时的旧键防误删保护")
	}
	base := newMemKeys()
	base.m[oldOpenFrpKey] = fakeAuth
	base.m[oldNatFrpKey] = fakeKey
	base.m[keyNatFrp] = fakeKey2
	ks := &lockableKeyStore{
		memKeys: base,
		lockedKeys: map[string]bool{
			oldOpenFrpKey: true, // L175：读旧键返回 ErrKeyUnusable
			keyNatFrp:     true, // L181：旧键可读但读新键返回 ErrKeyUnusable
		},
	}

	s, _ := newSvcWith(t, ks)
	if base.get(oldOpenFrpKey) != fakeAuth || base.get(keyOpenFrp) != "" {
		t.Fatalf("钥匙串锁定时不应删掉旧 OpenFrp 凭据：%v", base.m)
	}
	if base.get(oldNatFrpKey) != fakeKey || base.get(keyNatFrp) != fakeKey2 {
		t.Fatalf("新键读取受阻时不应删掉旧樱花凭据：%v", base.m)
	}

	ks.mu.Lock()
	ks.lockedKeys = nil
	ks.mu.Unlock()

	st := s.Status()
	if st.OpenFrp.State != "connected" || st.NatFrp.State != "connected" {
		t.Fatalf("钥匙串解锁后状态应恢复已连接：%+v", st)
	}
	if base.get(keyOpenFrp) != fakeAuth || base.get(oldOpenFrpKey) != "" || base.get(keyNatFrp) != fakeKey2 || base.get(oldNatFrpKey) != "" {
		t.Fatalf("钥匙串解锁后应完成迁移并清理旧键：%v", base.m)
	}
}
