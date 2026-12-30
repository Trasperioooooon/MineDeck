package tmpsweep

import (
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

// time.Time 没有单独设置单调时钟的公开接口。只调整测试用副本的单调读数，
// 再用公开接口核对两个时差，避免 Go 改变内部表示以后用例失效。
func copyStartTime(t *testing.T, wallAge, monoAge time.Duration) time.Time {
	t.Helper()
	now := time.Now()
	started := now.Add(-wallAge)
	if wallAge != monoAge {
		ext := reflect.ValueOf(&started).Elem().FieldByName("ext")
		if ext.Kind() != reflect.Int64 || started == started.Round(0) {
			t.Fatal("无法构造带单调读数的启动时间")
		}
		*(*int64)(ext.Addr().UnsafePointer()) += int64(wallAge - monoAge)
	}
	if now.Sub(started) != monoAge || now.Round(0).Sub(started) != wallAge {
		t.Fatal("启动时间的单调读数或墙钟读数构造错误")
	}
	return started
}

func TestServerPackCopiesClockLimits(t *testing.T) {
	const h, m = time.Hour, time.Minute
	for _, tc := range []struct {
		name                      string
		wallAge, monoAge, fileAge time.Duration
		remove                    bool
	}{
		{"休眠前正在复制", 3 * h, 5 * m, 2 * h, false},
		{"休眠前已有旧副本", 3 * h, 5 * m, 4 * h, true},
		{"回拨后保留单调时限内的副本", 10 * m, 5 * h, 2 * h, false},
		{"回拨后清理旧副本", 10 * m, 5 * h, 6 * h, true},
		{"拨快后保留启动后的副本", 10*h + 10*m, 10 * m, 10 * h, false},
		{"刚启动保留半小时前的副本", 0, 0, 30 * m, false},
		{"刚启动清理两小时前的副本", 0, 0, 2 * h, true},
		{"保留未来时间的副本", 5 * h, 5 * h, -3 * h, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			p := filepath.Join(dir, ".minedeck-copy-12345.tmp")
			put(t, p, tc.fileAge)
			got := ServerPackCopies(dir, time.Hour, copyStartTime(t, tc.wallAge, tc.monoAge))
			if (got.Files == 1) != tc.remove || exists(p) == tc.remove {
				t.Fatalf("应删除=%v，实际清理 %d 个，文件仍存在=%v", tc.remove, got.Files, exists(p))
			}
		})
	}
}
