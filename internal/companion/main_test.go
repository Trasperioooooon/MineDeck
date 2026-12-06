package companion_test

import (
	"os"
	"testing"

	"minedeck/internal/dl/dltest"
)

// 这个包里测下载失败的几条用例是并行跑的（install_test.go 里的 t.Parallel），所以下载重试的间隔整包一起改短，
// 不能一条一条改（见 dltest.FastRetryAlways）。包里没有靠真的等间隔来测的用例。
func TestMain(m *testing.M) {
	dltest.FastRetryAlways()
	os.Exit(m.Run())
}
