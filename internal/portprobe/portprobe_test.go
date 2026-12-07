package portprobe

import (
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestBaseExe(t *testing.T) {
	for _, tc := range []struct {
		in, want string
	}{
		{`Apps\Java\bin\java.exe`, "java.exe"},
		{"/usr/lib/jvm/java-21/bin/java", "java"},
		{"java", "java"},
	} {
		if got := BaseExe(tc.in); got != tc.want {
			t.Errorf("BaseExe(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestPortProbeOwnSocketsAndProcessName(t *testing.T) {
	self := os.Getpid()
	wantName := filepath.Base(os.Args[0])
	if got := ProcessName(self); !strings.EqualFold(got, wantName) {
		t.Fatalf("ProcessName(%d) = %q, want %q", self, got, wantName)
	}
	if got := ProcessName(0); got != "" {
		t.Fatalf("ProcessName(0) = %q, want empty", got)
	}
	if got := ProcessName(-1); got != "" {
		t.Fatalf("ProcessName(-1) = %q, want empty", got)
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	tcpPort := ln.Addr().(*net.TCPAddr).Port

	owners := PortOwners(tcpPort, false)
	if !slices.Contains(owners, self) {
		t.Fatalf("PortOwners(%d, false) = %v, 应包含本进程 %d", tcpPort, owners, self)
	}
	listeners := TCPListeners()
	if gotPID, ok := listeners[tcpPort]; !ok || gotPID != self {
		t.Fatalf("TCPListeners()[%d] = (%d, %v), want (%d, true)", tcpPort, gotPID, ok, self)
	}

	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer pc.Close()
	udpPort := pc.LocalAddr().(*net.UDPAddr).Port

	udpOwners := PortOwners(udpPort, true)
	if !slices.Contains(udpOwners, self) {
		t.Fatalf("PortOwners(%d, true) = %v, 应包含本进程 %d", udpPort, udpOwners, self)
	}
}
