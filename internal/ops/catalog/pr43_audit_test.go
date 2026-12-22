package catalog

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"minedeck/internal/app"
	"minedeck/internal/inst"
	"minedeck/internal/mcp"
	"minedeck/internal/ops"
)

func TestPR43Audit_Verified_RegistryMatrix(t *testing.T) {
	reg, _ := newCatalog(t)
	NewMCP(reg, "test-sentinel", nil, mcp.Links{})
	levels := map[ops.Level]int{}
	local, delegated := 0, 0
	for _, op := range reg.List() {
		levels[op.Level]++
		if op.LocalOnly {
			local++
		}
		if op.AllowRemoteAdmin {
			delegated++
		}
		if op.Level < ops.Read || op.Level > ops.HumanOnly || op.AllowRemoteAdmin && !op.LocalOnly {
			t.Errorf("invalid registration %s", op.Name)
		}
		for _, c := range []ops.Caller{
			{Source: ops.SrcLAN},
			{Source: ops.SrcLAN, RemoteAdmin: true},
			{Source: ops.SrcUI, Local: true},
			{Source: ops.SrcAssistant, RemoteAdmin: true},
			{Source: ops.SrcMCP, Local: true},
			{Source: ops.SrcMCP},
		} {
			want := !op.LocalOnly || c.Local || (op.AllowRemoteAdmin && c.RemoteAdmin && (c.Source == ops.SrcLAN || c.Source == ops.SrcAssistant))
			if c.Source.AI() && op.Level == ops.HumanOnly {
				want = false
			}
			err := reg.Check(c, op.Name)
			if (err == nil) != want || (!want && ops.CodeOf(err) != 403) {
				t.Errorf("check %s src=%s local=%t admin=%t wantAllowed=%v err=%v", op.Name, c.Source, c.Local, c.RemoteAdmin, want, err)
			}
		}
	}
	t.Logf("登记=%d R=%d S=%d W=%d D=%d H=%d LocalOnly=%d AllowRemoteAdmin=%d",
		len(reg.List()), levels[ops.Read], levels[ops.Stage], levels[ops.Write], levels[ops.Danger], levels[ops.HumanOnly], local, delegated)
	if len(levels) != 5 || levels[ops.Stage] != 2 || local <= delegated || delegated == 0 {
		t.Fatal("风险等级或权限登记不完整")
	}
}

func TestPR43Audit_Verified_SettingsProposalNoWrite(t *testing.T) {
	reg, props := newCatalog(t)
	file := filepath.Join(filepath.Dir(props), "instance.json")
	before, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	args := ops.Args(`{"inst":"生存服","extraJvm":["-XX:+UseG1GC"]}`)
	for _, src := range []ops.Source{ops.SrcAssistant, ops.SrcMCP} {
		caller := ops.Caller{Source: src, Local: true, Session: "test-sentinel"}
		out, err := reg.Do(t.Context(), caller, "instance.settings.set", args)
		p, ok := out.(*ops.Proposal)
		if err != nil || !ok || p.Plan == nil || len(p.Plan.Changes) == 0 {
			t.Fatalf("%s proposal=%T err=%v", src, out, err)
		}
		if _, err := reg.Do(t.Context(), caller, "instance.settings.preview", args); ops.CodeOf(err) != 403 {
			t.Errorf("human-only preview: %v", err)
		}
		if after, err := os.ReadFile(file); err != nil || !bytes.Equal(after, before) {
			t.Fatalf("proposal changed instance.json: %v", err)
		}
	}
}

func TestPR43Audit_Verified_PortPlatformSplit(t *testing.T) {
	newCatalog(t)
	c := &cat{Env: Env{Port: 27333, Mgr: newTestMgrOnly(t)}}
	old := app.LocalAdminPort()
	app.SetLocalAdminPort(27334)
	t.Cleanup(func() { app.SetLocalAdminPort(old) })
	remote := ops.Caller{Source: ops.SrcLAN, RemoteAdmin: true}
	t.Cleanup(app.SetLinuxHeadlessForTest(true))
	for _, port := range []int{1023, 27333, 27334, 65536} {
		if ops.CodeOf(checkInstancePortNonLocal(c, remote, port)) != 403 || c.checkNonLocalAllowedTunnelPort(port, "") == nil {
			t.Errorf("expected instance and tunnel rejection for %d", port)
		}
	}
	if err := c.checkNonLocalAllowedTunnelPort(25565, ""); err != nil {
		t.Fatalf("registered game port: %v", err)
	}
	if err := c.checkNonLocalAllowedTunnelPort(25566, ""); err == nil {
		t.Error("unregistered port allowed")
	}
	for _, port := range []int{0, 1024, 25565, 65535} {
		if err := checkInstancePortNonLocal(c, remote, port); err != nil {
			t.Errorf("unexpected port rejection: %v", err)
		}
	}
	if err := checkInstancePortNonLocal(c, ops.Caller{Local: true}, 1023); err != nil {
		t.Error(err)
	}
	t.Cleanup(app.SetLinuxHeadlessForTest(false))
	if err := checkInstancePortNonLocal(c, ops.Caller{Source: ops.SrcLAN}, 1023); err != nil {
		t.Error("desktop guard changed")
	}
}

func TestPR43Audit_Verified_ConfigAndAdoptRoots(t *testing.T) {
	_, props := newCatalog(t)
	i := &inst.Instance{Dir: filepath.Dir(props)}
	config := filepath.Join(i.Dir, "config")
	if err := os.MkdirAll(config, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(config, "sentinel.txt"), []byte("test-sentinel"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := configPath(i, "config/sentinel.txt", true); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"server.properties", "velocity.toml", "instance.json", "user_jvm_args.txt", "../sentinel.txt", "plugins/sentinel.txt"} {
		if _, _, err := configPath(i, p, true); err == nil {
			t.Errorf("unexpected config root: %s", p)
		}
	}
	root := filepath.Join(app.Base, "imports")
	child := filepath.Join(root, "test-sentinel")
	nested := filepath.Join(child, "sub")
	if err := os.MkdirAll(nested, 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := validateRemoteAdoptDir(child); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{root, nested, i.Dir} {
		if _, err := validateRemoteAdoptDir(path); ops.CodeOf(err) != 403 {
			t.Errorf("unexpected adoption result: %v", err)
		}
	}
}
