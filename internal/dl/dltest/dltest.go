// Package dltest 测试用：不让 dl.Client 连外网（NoInternet），下载失败以后各轮之间不白等（FastRetry）。
package dltest

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"testing"
	"time"

	"minedeck/internal/dl"
)

// NoInternet 让 dl.Client 只连得上本机，别的地址一拨号就报错。放在包的 TestMain 里，在跑任何测试之前调。
//
// 版本清单、Java 运行时、核心这些下载都走 dl.Client。测试里只要有哪一步没有用假的地址顶替，就会真的连出去：
// 结果跟着网络好坏变，慢的时候一等几十秒，还可能真的下一个两百兆的 Java。挡在拨号这一层以后，这些地方一律
// 马上失败，走的是「没有网」那条路，哪台机器上都一样。
//
// 改的是 dl.Client 现有的那个 Transport，不是换一个新的客户端：别处要是先把 dl.Client 存了一份，也一样管得到。
func NoInternet() {
	tr := dl.Client.Transport.(*http.Transport)
	tr.Proxy = nil // 走代理的话拨的是代理的地址，下面按地址挡就不准了
	tr.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, _, _ := net.SplitHostPort(addr)
		if ip := net.ParseIP(host); host != "localhost" && (ip == nil || !ip.IsLoopback()) {
			return nil, fmt.Errorf("测试里不许连外网：%s", addr)
		}
		return (&net.Dialer{}).DialContext(ctx, network, addr)
	}
}

// FastRetry 这条用例里，下载失败以后各轮之间不再等（程序里第二轮前等 2 秒、第三轮前等 4 秒），用例结束时改回去。
//
// 测「下载失败」的用例用它：三轮照样走完、报的错照样是真的，只是不为等间隔白花 6 秒（2026-12-07 量过，
// 十三条这样的用例一共等了八十多秒）。要测「总时限能不能把等着下一轮的下载停下来」的用例不要用，那种用例要的就是真的等。
// 改的是 dl 包里一个全局的量，所以只能用在不并行的用例里；并行的见 FastRetryAlways。
func FastRetry(t testing.TB) {
	t.Helper()
	t.Cleanup(dl.SetRetryWait(func(int) time.Duration { return time.Millisecond }))
}

// FastRetryAlways 同 FastRetry，但管整个测试程序、不改回去：放在包的 TestMain 里。
//
// 包里测下载失败的用例是并行跑的（t.Parallel）时用它：一条一条改，先结束的那条会把还在跑的那条的间隔改回去。
// 整包都不等以后，这个包里就测不了「总时限把等着的下载停下来」了，有这种用例的包不要用。
func FastRetryAlways() {
	dl.SetRetryWait(func(int) time.Duration { return time.Millisecond })
}
