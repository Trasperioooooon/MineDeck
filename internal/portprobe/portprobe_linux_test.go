//go:build linux

package portprobe

import (
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
)

func TestLinuxProcNetParsingAndLsofFallback(t *testing.T) {
	proc := t.TempDir()
	if err := os.MkdirAll(filepath.Join(proc, "net"), 0o755); err != nil {
		t.Fatal(err)
	}

	// 25565 (0x63DD) LISTEN inode 1001; 25566 (0x63DE) ESTABLISHED inode 1002 (忽略);
	// 8080 (0x1F90) LISTEN inode 0 (无用户的内核态套接字，忽略); 22 (0x0016) LISTEN inode 2001 (模拟他人的无权限 fd)
	tcpData := "" +
		"  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode\n" +
		"   0: 00000000:63DD 00000000:0000 0A 00000000:00000000 00:00000000 00000000  1000        0 1001 1 00000000 100 0 0 10 0\n" +
		"   1: 0100007F:63DE 0100007F:9999 01 00000000:00000000 00:00000000 00000000  1000        0 1002 1 00000000 100 0 0 10 0\n" +
		"   2: 00000000:1F90 00000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 0 1 00000000 100 0 0 10 0\n" +
		"   3: 00000000:0016 00000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 2001 1 00000000 100 0 0 10 0\n"
	// 25567 (0x63DF) IPv6 LISTEN inode 1003
	tcp6Data := "" +
		"  sl  local_address                         remote_address                        st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode\n" +
		"   0: 00000000000000000000000000000000:63DF 00000000000000000000000000000000:0000 0A 00000000:00000000 00:00000000 00000000  1000        0 1003 1 00000000 100 0 0 10 0\n"
	// UDP 24454 (0x5F86) 07 inode 3001；UDP6 24455 (0x5F87) 01 已连接 inode 3002；端口 0000 忽略
	udpData := "" +
		"  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode ref pointer drops\n" +
		"   0: 00000000:5F86 00000000:0000 07 00000000:00000000 00:00000000 00000000  1000        0 3001 2 00000000 0\n" +
		"   1: 00000000:0000 00000000:0000 07 00000000:00000000 00:00000000 00000000  1000        0 3009 2 00000000 0\n"
	udp6Data := "" +
		"  sl  local_address                         remote_address                        st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode ref pointer drops\n" +
		"   0: 00000000000000000000000001000000:5F87 00000000000000000000000001000000:1234 01 00000000:00000000 00:00000000 00000000  1000        0 3002 2 00000000 0\n"

	for name, body := range map[string]string{
		"net/tcp":  tcpData,
		"net/tcp6": tcp6Data,
		"net/udp":  udpData,
		"net/udp6": udp6Data,
	} {
		if err := os.WriteFile(filepath.Join(proc, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	// PID 401 持有 inode 1001 和 3001；PID 402 也继承了 1001 和 1003 和 3002
	for pid, links := range map[string]map[string]string{
		"401": {"3": "socket:[1001]", "4": "socket:[1001]", "5": "socket:[3001]", "6": "pipe:[999]"},
		"402": {"3": "socket:[1001]", "4": "socket:[1003]", "5": "socket:[3002]"},
	} {
		fdDir := filepath.Join(proc, pid, "fd")
		if err := os.MkdirAll(fdDir, 0o755); err != nil {
			t.Fatal(err)
		}
		for fd, target := range links {
			if err := os.Symlink(target, filepath.Join(fdDir, fd)); err != nil {
				t.Fatal(err)
			}
		}
	}

	// 1. 己方端口 25565 已由 /proc/<pid>/fd 完整解析，不得额外启动 lsof
	depsNoLsof := linuxProbeDeps{
		procRoot: proc,
		lookPath: func(string) (string, error) {
			t.Fatal("已解析的端口不应触发 lsof 兜底")
			return "", nil
		},
		runLsof: runLsof,
	}
	var got25565 []int
	linuxPortTable(depsNoLsof, 25565, false, func(p, pid int) {
		if p == 25565 && pid > 0 && !slices.Contains(got25565, pid) {
			got25565 = append(got25565, pid)
		}
	})
	slices.Sort(got25565)
	if !slices.Equal(got25565, []int{401, 402}) {
		t.Fatalf("25565 所属 PID = %v, want [401 402]", got25565)
	}

	// 2. 未占用的端口 25566（仅有 ESTABLISHED，无 LISTEN）直接跳过扫描与 lsof
	var got25566 []int
	linuxPortTable(depsNoLsof, 25566, false, func(p, pid int) {
		got25566 = append(got25566, pid)
	})
	if len(got25566) != 0 {
		t.Fatalf("ESTABLISHED 不应算作监听: %v", got25566)
	}

	// 3. UDP 24454 (07) 与 UDP6 24455 (01)
	var udp24454, udp24455 []int
	linuxPortTable(depsNoLsof, 24454, true, func(p, pid int) { udp24454 = append(udp24454, pid) })
	linuxPortTable(depsNoLsof, 24455, true, func(p, pid int) { udp24455 = append(udp24455, pid) })
	if !slices.Equal(udp24454, []int{401}) || !slices.Equal(udp24455, []int{402}) {
		t.Fatalf("UDP 解析不对: 24454=%v 24455=%v", udp24454, udp24455)
	}

	// 4. 22 端口无法从 /proc/fd 解析：通过 exec.LookPath("lsof") 找 PATH 里的假 lsof 兜底
	fakeBinDir := t.TempDir()
	fakeLsof := filepath.Join(fakeBinDir, "lsof")
	if err := os.WriteFile(fakeLsof, []byte("#!/bin/sh\necho 'p888'\necho 'n*:22'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", fakeBinDir)

	depsWithFakeLsof := linuxProbeDeps{
		procRoot: proc,
		lookPath: exec.LookPath,
		runLsof:  runLsof,
	}
	var got22 []int
	linuxPortTable(depsWithFakeLsof, 22, false, func(p, pid int) {
		if p == 22 && pid > 0 {
			got22 = append(got22, pid)
		}
	})
	if !slices.Equal(got22, []int{888}) {
		t.Fatalf("lsof 兜底应解析到 22 端口 PID [888]，实际 %v", got22)
	}

	// 5. PATH 里没有 lsof 时，22 端口在全表扫描里仍记为 pid=0（表示被占但无权看清进程）
	t.Setenv("PATH", t.TempDir())
	allTCP := map[int]int{}
	linuxPortTable(depsWithFakeLsof, 0, false, func(p, pid int) {
		if cur, ok := allTCP[p]; !ok || (cur == 0 && pid > 0) {
			allTCP[p] = pid
		}
	})
	if allTCP[25565] == 0 || allTCP[25567] != 402 {
		t.Fatalf("全表扫描漏了已知端口: %v", allTCP)
	}
	if pid, ok := allTCP[22]; !ok || pid != 0 {
		t.Fatalf("无权解析且无 lsof 时 22 应记为占用(pid=0): %v", allTCP)
	}
	if _, ok := allTCP[8080]; ok {
		t.Fatalf("inode=0 不应出现在监听表: %v", allTCP)
	}
}

func TestLinuxProcessNameExeAndCommFallback(t *testing.T) {
	proc := t.TempDir()

	// 1. 有 exe：返回基名（超过 15 字符也不截断）且剥掉 " (deleted)"
	p1 := filepath.Join(proc, "101")
	if err := os.MkdirAll(p1, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/usr/lib/jvm/java-21/bin/very-long-java-binary (deleted)", filepath.Join(p1, "exe")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(p1, "comm"), []byte("very-long-java-\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := linuxProcessName(proc, 101); got != "very-long-java-binary" {
		t.Fatalf("ProcessName(101) = %q, want very-long-java-binary", got)
	}

	// 2. exe 读不到时退回 comm（模拟其他用户的进程）
	p2 := filepath.Join(proc, "102")
	if err := os.MkdirAll(p2, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(p2, "comm"), []byte("systemd\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := linuxProcessName(proc, 102); got != "systemd" {
		t.Fatalf("ProcessName(102) = %q, want systemd", got)
	}

	// 3. 进程不存在返回空串
	if got := linuxProcessName(proc, 999); got != "" {
		t.Fatalf("ProcessName(999) = %q, want empty", got)
	}
}

func TestLinuxRealIPv6SocketIfSupported(t *testing.T) {
	ln, err := net.Listen("tcp6", "[::1]:0")
	if err != nil {
		t.Skipf("当前环境不支持 IPv6 回环监听: %v", err)
	}
	defer ln.Close()
	port := ln.Addr().(*net.TCPAddr).Port
	owners := PortOwners(port, false)
	if !slices.Contains(owners, os.Getpid()) {
		t.Fatalf("PortOwners(%d, false) for IPv6 = %v, 应包含本进程 %d", port, owners, os.Getpid())
	}

	pc, err := net.ListenPacket("udp6", "[::1]:0")
	if err != nil {
		t.Skipf("当前环境不支持 IPv6 UDP 回环: %v", err)
	}
	defer pc.Close()
	uport := pc.LocalAddr().(*net.UDPAddr).Port
	uowners := PortOwners(uport, true)
	if !slices.Contains(uowners, os.Getpid()) {
		t.Fatalf("PortOwners(%d, true) for IPv6 = %v, 应包含本进程 %d", uport, uowners, os.Getpid())
	}
}

func TestLinuxFreePortSkipsLsofAndReturnsNil(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	ln.Close()
	if got := PortOwners(port, false); len(got) != 0 {
		// 极小概率并发被别的进程抢走则跳过
		if c, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port)); err == nil {
			c.Close()
			t.Fatalf("空闲端口 %d 不应有占用者: %v", port, got)
		}
	}
}
