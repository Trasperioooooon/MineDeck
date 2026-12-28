package tunnel

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"minedeck/internal/dl/dltest"
)

// 这个包的测试不连外网：下 frpc、查平台接口的都用本机的假服务器（dl.Client 只连得上本机）。
//
// 准备 frpc 时进程里记着的东西（各家查到的当前版本、哪个版本换失败过）在用例之间会串：前一个用例的假服务器早关了，
// 后一个用例还拿着它给的版本和地址。所以这里把记的时长都设成 0（每次都重新查、换失败了下次照样试），
// 测这两样的用例自己设回来（useFrpcMemo）。
//
// 平台钉成 Windows amd64（frpcPlat）：现有用例都按它写（假的 PE、.exe 文件名、frpc_windows_amd64.zip），Mac 的 CI 上也照这个跑；
// Linux、Mac 的下载和解压由专门的用例换过来测（useFrpcPlatform）。
func TestMain(m *testing.M) {
	if mode := os.Getenv("MINEDECK_FAKE_FRPC_V"); mode != "" {
		fakeFrpcVersion(mode)
		os.Exit(0)
	}
	if out := os.Getenv(fakeFrpcRunEnv); out != "" {
		fakeFrpcRun(out)
		os.Exit(1)
	}
	dltest.NoInternet()
	frpcLatestTTL, frpcLatestFailTTL, frpcRetryAfter = 0, 0, 0
	frpcPlat = frpcPlatform{"windows", "amd64"}
	stopWait = 20 * time.Millisecond // 用例里手工登记的「运行中」没有人去撤，别每次 Stop 都等满；要测等待的用例自己改回来
	os.Exit(m.Run())
}

// fakeFrpcVersion 这个测试程序冒充「frpc -v」（TestReadOpenfrpVersionRunsWithLimits）：first 先打版本、再打一大段别的；
// late 先打一大段（远超 64 KiB）、再打版本。标准输出和标准错误都用上。
func fakeFrpcVersion(mode string) {
	junk := strings.Repeat("填充的输出 0123456789\n", 8000)
	if mode == "first" {
		fmt.Println("OF_0.72.1_e260f95c_261204")
	}
	_, _ = os.Stderr.WriteString(junk)
	if mode == "late" {
		fmt.Println("OF_0.72.1_e260f95c_261204")
	}
}

// fakeFrpcRunEnv 装着这个测试程序冒充跑着的 frpc 时要打的几行（见 fakeFrpcRun、stop_error_test.go 的 runFakeFrpc）。
const fakeFrpcRunEnv = "MINEDECK_FAKE_FRPC_RUN"

// fakeFrpcRun 这个测试程序冒充跑着的 frpc：把 out 一行一行打出来，然后等着被结束；最后一行是 exit 的，打完自己退出。
func fakeFrpcRun(out string) {
	rest, exits := strings.CutSuffix(out, "\nexit")
	fmt.Println(rest)
	if !exits {
		time.Sleep(time.Minute) // 等 Stop 来结束它；用例出了错没停的，也不会一直留着
	}
}

// useSelfAsFrpc 放好一个替身 frpc，启动以后按 out 打出几行（见 fakeFrpcRun）；只要它马上退出时传 "\nexit"。
// 放进去的文件只用来通过 EnsureFrpc 的检查，不执行，真正启动的是这个测试程序自己。
//
// 不要复制系统的程序来当替身：macOS 不许系统程序换个位置启动，会把它杀掉，负责检查的 syspolicyd 也会跟着崩溃，
// 反复几次以后整台电脑都启动不了新进程，只能强制重启。
func useSelfAsFrpc(t *testing.T, out string) {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(frpcDir("custom"), frpcPlat.exe("frpc")), fakeFrpcExe())
	old := startFrpc
	t.Cleanup(func() { startFrpc = old })
	startFrpc = func(cmd *exec.Cmd) error {
		cmd.Path, cmd.Args = self, []string{self}
		cmd.Env = append(cmd.Env, fakeFrpcRunEnv+"="+out)
		return cmd.Start()
	}
}

// resetFrpcMemo 清掉进程里记着的各家当前版本和换失败的记录，用例结束时再清一次。
func resetFrpcMemo(t *testing.T) {
	t.Helper()
	clear := func() {
		frpcMemo.Lock()
		defer frpcMemo.Unlock()
		frpcMemo.latest = map[string]frpcLatestMemo{}
		frpcMemo.failed = map[string]time.Time{}
	}
	clear()
	t.Cleanup(clear)
}

// useFrpcPlatform 这个用例里把这台设备当成 os/arch，用例结束时改回去。
func useFrpcPlatform(t *testing.T, os, arch string) {
	t.Helper()
	old := frpcPlat
	frpcPlat = frpcPlatform{os, arch}
	t.Cleanup(func() { frpcPlat = old })
}

// useFrpSHA256 这个用例里把这台设备的 frp 官方包的 SHA-256 换成 sum（测试的假包），用例结束时改回去。
func useFrpSHA256(t *testing.T, sum string) {
	t.Helper()
	key := frpcPlat.key()
	old, had := frpSHA256[key]
	frpSHA256[key] = sum
	t.Cleanup(func() {
		if had {
			frpSHA256[key] = old
		} else {
			delete(frpSHA256, key)
		}
	})
}
