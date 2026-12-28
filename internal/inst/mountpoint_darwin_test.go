package inst

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"minedeck/internal/launch"
)

func TestMacVolumeRoot(t *testing.T) {
	root := t.TempDir()
	child := filepath.Join(root, "server")
	if err := os.Mkdir(child, 0700); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(child, "alias")
	if err := os.Symlink(root, alias); err != nil {
		t.Fatal(err)
	}
	if !isMountPoint("/") || !volumeRoot(alias, root) || !volumeRoot(root, root) {
		t.Fatal("未拦截根目录")
	}
	if volumeRoot(child, root) || isMountPoint(child) || hasNestedMountPoint(child) {
		t.Fatal("误拒绝普通子目录")
	}
	if within(root+"\\other", root) {
		t.Fatal("反斜杠不是路径分隔符")
	}
	if launch.ScriptName(runtime.GOOS) != "run.sh" || runScriptBackupForOS("darwin") != runShBackup || packStartScriptForOS("darwin") != "start.sh" {
		t.Fatal("启动脚本未按平台选择")
	}
}
