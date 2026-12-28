package music

import (
	"errors"
	"slices"
	"testing"
)

func TestTapMembers(t *testing.T) {
	tree := processTree{
		10: {10, 1, 100}, 11: {11, 10, 101}, 12: {12, 11, 102},
		13: {13, 10, 99}, // 子进程比当前父进程早启动，父进程号已复用。
		21: {21, 1, 101}, 22: {22, 21, 102},
		30: {30, 31, 103}, 31: {31, 30, 103},
	}
	target := tree[10]
	outputs := map[uint32]uint32{10: 500, 12: 501, 13: 502, 22: 503, 30: 504, 40: 505}
	check := func(want ...tapMember) {
		t.Helper()
		got, err := tree.members(target, outputs)
		if err != nil || !slices.Equal(got, want) {
			t.Fatalf("发声进程 %v，预期 %v，错误 %v", got, want, err)
		}
	}
	check(tapMember{target, 500}, tapMember{tree[12], 501})
	delete(outputs, 10)
	outputs[11] = 506
	check(tapMember{tree[11], 506}, tapMember{tree[12], 501})
	delete(tree, 11)
	check()
	tree[10] = tapProcess{10, 1, 200}
	if _, err := tree.members(target, outputs); !errors.Is(err, ErrProcessExited) {
		t.Fatalf("PID 复用后应停止，得到 %v", err)
	}
}

func TestTapAppOwner(t *testing.T) {
	tree := processTree{2: {2, 1, 10}, 3: {3, 2, 20}, 4: {4, 3, 30}, 5: {5, 4, 40}}
	paths := map[uint32]string{2: "Terminal.app/Contents/MacOS/Terminal", 3: "Browser.app/Contents/MacOS/Browser",
		4: "Browser.app/Contents/Frameworks/Helper.app/Contents/MacOS/Helper", 5: "player"}
	for pid, want := range map[uint32]uint32{3: 3, 4: 3, 5: 5} {
		got := appOwner(tree.lineage(pid), func(id uint32) string { return paths[id] })
		if got.pid != want {
			t.Fatalf("进程 %d 归属 %d，预期 %d", pid, got.pid, want)
		}
	}
}
