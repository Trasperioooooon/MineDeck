package instfiles

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// proxyTree 一台 Velocity：根上的转发密钥和主配置，MineDeck 的配置备份（里面有旧的密钥），config/minedeck 的令牌，
// 一个插件文件夹（里面放转发密钥的硬链接用）。
func proxyTree(t *testing.T) string {
	return newServerDir(t, map[string]string{
		"forwarding.secret": "root-secret-value\n",
		"velocity.toml":     "bind = \"0.0.0.0:25577\"\r\nforwarding-secret = \"inline-secret-value\"\r\nmotd = \"大厅\"\r\n",
		".minedeck/config-backups/velocity.toml~1": "forwarding-secret = \"backup-secret-value\"\n",
		"config/minedeck/bridge.json":              `{"token":"bridge-token-value"}`,
		"config/other.toml":                        "x = 1\n",
		"plugins/Skins/config.yml":                 "k: v\n",
		"dest/":                                    "",
	})
}

// 局域网设备：.minedeck、config/minedeck 读不到；转发密钥按文件身份认（在 plugins 下做一个硬链接也认得出），
// 不能打开、下载、复制、改名、移走、删除，只能整份换；带行内密钥的主配置不能复制、改名、移走，能在编辑区改。
// 本机不受这些限制（方案第八节第 4 条甲）。
func TestFileMgrLANReadRules(t *testing.T) {
	dir := proxyTree(t)
	if err := os.Link(filepath.Join(dir, "forwarding.secret"), filepath.Join(dir, "plugins", "Skins", "fs.txt")); err != nil {
		t.Skipf("建不了硬链接：%v", err)
	}
	lan := openSpace(t, dir, false, true)
	for rel, want := range map[string]string{
		".minedeck":                whyLANOwn,
		".minedeck/config-backups": whyLANOwn,
		".minedeck/config-backups/velocity.toml~1": whyLANOwn,
		"config/minedeck":                          whyLANBridge,
		"config/minedeck/bridge.json":              whyLANBridge,
		"forwarding.secret":                        WhyLANSecret,
		"plugins/Skins/fs.txt":                     WhyLANSecret,
	} {
		if got := lan.ReadWhy(resolve(t, lan, rel)); got != want {
			t.Errorf("局域网读 %s 应当因为「%s」拒绝：「%s」", rel, want, got)
		}
	}
	for _, rel := range []string{"velocity.toml", "config", "config/other.toml", "plugins/Skins/config.yml", ""} {
		if got := lan.ReadWhy(resolve(t, lan, rel)); got != "" {
			t.Errorf("局域网照常能读 %s：%s", rel, got)
		}
	}
	link := resolve(t, lan, "plugins/Skins/fs.txt")
	if why, _ := lan.ItemWrite(link); why != WhyLANSecret {
		t.Errorf("转发密钥的硬链接不能改名、移走、删除：%q", why)
	}
	if why, _ := lan.ContentWrite(link); why != "" {
		t.Errorf("转发密钥能整份换（由 catalog 要求 ack）：%q", why)
	}
	if why := lan.CopyWhy(link); why != WhyLANSecret {
		t.Errorf("转发密钥的硬链接不能复制：%q", why)
	}
	vt := resolve(t, lan, "velocity.toml")
	if why, _ := lan.ItemWrite(vt); why != WhyLANInline {
		t.Errorf("带行内密钥的主配置不能改名、移走、删除：%q", why)
	}
	if why, _ := lan.ContentWrite(vt); why != "" {
		t.Errorf("带行内密钥的主配置能在编辑区改：%q", why)
	}
	if why := lan.CopyWhy(vt); why != WhyLANInline {
		t.Errorf("带行内密钥的主配置不能复制：%q", why)
	}
	_, err := lan.Rename("plugins/Skins/fs.txt", "fs2.txt")
	wantErr(t, "局域网改名转发密钥的硬链接", err, 400, WhyLANSecret)
	_, err = lan.Delete([]string{"forwarding.secret"})
	wantErr(t, "局域网删转发密钥", err, 400, WhyLANSecret)
	_, err = lan.PlanCopy([]string{"plugins/Skins/fs.txt"}, "dest")
	wantErr(t, "局域网复制转发密钥的硬链接", err, 400, WhyLANSecret)
	_, err = lan.PlanRead([]string{"plugins/Skins/fs.txt"})
	wantErr(t, "局域网下载转发密钥的硬链接", err, 403, WhyLANSecret)
	_, err = lan.List(resolve(t, lan, ".minedeck"))
	wantErr(t, "局域网列 .minedeck", err, 403, whyLANOwn)

	l, err := lan.List(resolve(t, lan, "plugins/Skins"))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range l.Entries {
		if e.Name == "fs.txt" && (!e.Secret || e.Text || e.Read != WhyLANSecret) {
			t.Errorf("列表里转发密钥的硬链接标成 secret、不能在编辑区打开：%+v", e)
		}
	}
	if skip, masked, err := lan.LANView(link); !skip || masked != nil || err != nil {
		t.Errorf("局域网单个下载转发密钥的硬链接不给：%v %v %v", skip, masked, err)
	}
	if skip, masked, err := lan.LANView(vt); skip || err != nil || strings.Contains(string(masked), "inline-secret-value") || !strings.Contains(string(masked), "25577") {
		t.Errorf("局域网下载 velocity.toml 给遮过的一份：%v %q %v", skip, masked, err)
	}

	// 本机：这些限制都没有
	local := openSpace(t, dir, false, false)
	for _, rel := range []string{".minedeck/config-backups/velocity.toml~1", "config/minedeck/bridge.json", "forwarding.secret", "plugins/Skins/fs.txt"} {
		if got := local.ReadWhy(resolve(t, local, rel)); got != "" {
			t.Errorf("本机能读 %s：%s", rel, got)
		}
	}
	if why, _ := local.ItemWrite(resolve(t, local, "plugins/Skins/fs.txt")); why != "" {
		t.Errorf("本机能改转发密钥的硬链接：%q", why)
	}
}

// 局域网打包下载、压缩：转发密钥跳过、带行内密钥的配置写遮过的那一份。
func TestFileMgrLANZipMasksSecrets(t *testing.T) {
	dir := proxyTree(t)
	if err := os.Link(filepath.Join(dir, "forwarding.secret"), filepath.Join(dir, "plugins", "Skins", "fs.txt")); err != nil {
		t.Skipf("建不了硬链接：%v", err)
	}
	lan := openSpace(t, dir, false, true)
	items, err := lan.PlanRead([]string{"velocity.toml", "plugins"})
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	st, err := lan.WriteZip(context.Background(), &buf, items, nil)
	if err != nil {
		t.Fatal(err)
	}
	got := zipEntriesOf(t, buf.Bytes())
	if v, ok := got["velocity.toml"]; !ok || strings.Contains(v, "inline-secret-value") || !strings.Contains(v, "***") || !strings.Contains(v, "25577") {
		t.Errorf("局域网打包时 velocity.toml 是遮过的：%q", v)
	}
	if _, ok := got["plugins/Skins/fs.txt"]; ok || st.Secret != 1 {
		t.Errorf("局域网打包时转发密钥的硬链接跳过：%v %+v", keysOf(got), st)
	}
	if got["plugins/Skins/config.yml"] != "k: v\n" {
		t.Errorf("别的照常打进去：%v", keysOf(got))
	}

	// 本机原样
	local := openSpace(t, dir, false, false)
	items, _ = local.PlanRead([]string{"velocity.toml", "forwarding.secret"})
	buf.Reset()
	if _, err := local.WriteZip(context.Background(), &buf, items, nil); err != nil {
		t.Fatal(err)
	}
	got = zipEntriesOf(t, buf.Bytes())
	if !strings.Contains(got["velocity.toml"], "inline-secret-value") || got["forwarding.secret"] != "root-secret-value\n" {
		t.Errorf("本机打包原样：%v", got)
	}
}

// 局域网打包下载、压缩、复制一个文件夹，里面有 .minedeck 或 config/minedeck：这两处局域网读不到（API.md「服务器文件」
// 第五条：整个 .minedeck/ 和 config/minedeck/ 局域网读不到），打进包里、复制出来都不行。
//
// 实际：ReadWhy 只查选中的那一项本身；WriteZip、Copy 往里走的时候（walkFiles）只跳链接和临时文件，lanTransform 只认代理端主配置，
// 于是选 config 就把 config/minedeck 的令牌打了进去（操作层够得着，见 catalog 的 TestFileMgrLANDownloadSkipsOwnFolders）；
// 选服务器文件夹本身（空串）就把 .minedeck 里的配置备份（含转发密钥的旧内容）、最近删除里的旧密钥一起打了进去——
// 这一半操作层够不着（paths 每一项要 1 到 4096 个字），只是 instfiles 这一层的缺口（transfer.go WriteZip、Copy；stage.go walkFiles）。
func TestFileMgrLANZipAndCopySkipOwnFolders(t *testing.T) {
	dir := proxyTree(t)
	lan := openSpace(t, dir, false, true)
	// 选服务器文件夹本身（空串）：2026-12-17 起批量操作一律不收，读不到里面的任何东西
	if _, err := lan.PlanRead([]string{""}); err == nil {
		t.Error("局域网下载整个服务器文件夹应当被拒")
	}
	for _, sel := range []string{"config"} {
		items, err := lan.PlanRead([]string{sel})
		if err != nil {
			t.Fatalf("局域网下载 %q：%v", sel, err)
		}
		var buf bytes.Buffer
		if _, err := lan.WriteZip(context.Background(), &buf, items, nil); err != nil {
			t.Fatal(err)
		}
		raw := buf.String()
		for _, leak := range []string{"bridge-token-value", "backup-secret-value", "root-secret-value", "inline-secret-value"} {
			if strings.Contains(raw, leak) {
				t.Errorf("局域网打包下载 %q 漏出了 %s：%v", sel, leak, keysOf(zipEntriesOf(t, buf.Bytes())))
			}
		}
	}
	res, err := lan.Copy(context.Background(), []string{"config"}, "dest", nil)
	if err != nil {
		t.Fatal(err)
	}
	if exists(filepath.Join(dir, "dest", "config", "minedeck", "bridge.json")) {
		t.Errorf("局域网复制 config 把 config/minedeck 的令牌复制到了读得到的地方：%+v", res)
	}
}

func keysOf(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}
