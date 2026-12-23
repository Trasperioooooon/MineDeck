package portprobe

import (
	"os"
	"os/exec"
	"testing"
)

func TestParentPID(t *testing.T) {
	cmd := exec.Command("cmd.exe", "/c", "pause")
	in, err := cmd.StdinPipe() // 管道不关，pause 就一直等着
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { in.Close(); _ = cmd.Process.Kill(); _ = cmd.Wait() }()
	if got := ParentPID(cmd.Process.Pid); got != os.Getpid() {
		t.Fatalf("子进程的上一级应为本进程 %d，实际 %d", os.Getpid(), got)
	}
	if ParentPID(0) != 0 || ParentPID(-1) != 0 {
		t.Fatal("无效的进程编号应返回 0")
	}
}
