package tunnel

import (
	"os"
	"testing"
	"time"

	"minedeck/internal/dl/dltest"
)

// 这个包的测试不连外网：下 frpc、查平台接口的都用本机的假服务器（dl.Client 只连得上本机）。
//
// 准备 frpc 时进程里记着的东西（各家查到的当前版本、哪个版本换失败过）在用例之间会串：前一个用例的假服务器早关了，
// 后一个用例还拿着它给的版本和地址。所以这里把记的时长都设成 0（每次都重新查、换失败了下次照样试），
// 测这两样的用例自己设回来（useFrpcMemo）。
func TestMain(m *testing.M) {
	dltest.NoInternet()
	frpcLatestTTL, frpcLatestFailTTL, frpcRetryAfter = 0, 0, 0
	os.Exit(m.Run())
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
