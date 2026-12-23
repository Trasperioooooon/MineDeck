package update

import (
	"os"
	"testing"

	"minedeck/internal/dl/dltest"
)

// TestMain 挡掉外网：这个包的用例都用 httptest 起的假官网、假 GitHub。哪条用例漏换了某个地址，就会真的去问线上，
// 结果跟着线上发了什么版本变。12-06 发 v3.3.1-beta.1 以后，TestSiteLatestCheckAndChecksumPolicy 就因为没换
// apiBase、问到了线上新发的测试版而挂了（它要测的是官网给的 stable 和 beta 之间取哪个）。挡掉以后，漏换的地址一律马上连不上，
// 检查更新照「哪边连不上就用另一边」走，哪台机器、什么时候跑都一样。
func TestMain(m *testing.M) {
	maybeRunUpdateTestHelper()
	dltest.NoInternet()
	os.Exit(m.Run())
}
