package tunnel

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"minedeck/internal/app"
)

// 平台上的隧道名、节点编号和节点名（internal/frpacct 新建、导入时记下）：存得进 tunnels.json、列表里带出来；
// 以前存下的没有这几项照常能读、能存；自定义 frps 的隧道不留这几项。
func TestPlatformFieldsSavedAndOldFileStillWorks(t *testing.T) {
	if runtime.GOOS != "windows" && runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		t.Skip("当前平台暂不支持密钥加密存储")
	}
	tempBase(t)
	old := `{"seq":1,"tunnels":[{"id":"tun1","provider":"natfrp","name":"老隧道","credential":"plain-old-fake-key","proxyId":"9","autoStart":false}]}`
	if err := os.WriteFile(filepath.Join(app.Base, "tunnels.json"), []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	m := NewManager()
	if err := m.LoadErr(); err != nil {
		t.Fatalf("老的 tunnels.json 应当照常能读：%v", err)
	}
	if l := m.List(); len(l) != 1 || l[0].Name != "老隧道" || l[0].PlatformName != "" || l[0].NodeID != 0 {
		t.Fatalf("老隧道：%+v", l)
	}
	added, err := m.Add(Tunnel{Provider: "openfrp", Name: "mc_25565_ab12", Credential: "fake-user-token", ProxyID: "300001",
		PlatformName: " mc_25565_ab12 ", NodeID: 2, NodeName: "香港-2" + strings.Repeat("长", 100)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Add(Tunnel{Provider: "custom", Name: "自建", ServerAddr: "frp.example.com", ServerPort: 7000, RemotePort: 25570, LocalPort: 25565,
		PlatformName: "不该留", NodeID: 5, NodeName: "不该留"}); err != nil {
		t.Fatal(err)
	}
	// 重新读一遍：老隧道还在，新的几项存进去了
	m2 := NewManager()
	got := map[string]Status{}
	for _, st := range m2.List() {
		got[st.Name] = st
	}
	if len(got) != 3 || got["老隧道"].ProxyID != "9" {
		t.Fatalf("重新读：%+v", got)
	}
	n := got["mc_25565_ab12"]
	if n.ID != added.ID || n.PlatformName != "mc_25565_ab12" || n.NodeID != 2 || len([]rune(n.NodeName)) != 64 || !strings.HasPrefix(n.NodeName, "香港-2") {
		t.Fatalf("新的几项：%+v", n)
	}
	if c := got["自建"]; c.PlatformName != "" || c.NodeID != 0 || c.NodeName != "" {
		t.Fatalf("自定义 frps 不该留平台的几项：%+v", c)
	}
	// 只改名字（界面的编辑只发改了的项）：平台的几项留着
	name := "改过的名字"
	if err := m2.PatchOpt(n.ID, Patch{Name: &name}, UpdateOpts{}); err != nil {
		t.Fatal(err)
	}
	for _, st := range m2.List() {
		if st.ID == n.ID && (st.Name != name || st.PlatformName != "mc_25565_ab12" || st.NodeID != 2) {
			t.Fatalf("改名以后：%+v", st)
		}
	}
	// 改了平台隧道编号：平台上的名字和节点不再是这条的，跟着清掉
	pid := "300002"
	if err := m2.PatchOpt(n.ID, Patch{ProxyID: &pid}, UpdateOpts{}); err != nil {
		t.Fatal(err)
	}
	for _, st := range m2.List() {
		if st.ID == n.ID && (st.ProxyID != pid || st.PlatformName != "" || st.NodeID != 0 || st.NodeName != "") {
			t.Fatalf("改编号以后：%+v", st)
		}
	}
}
