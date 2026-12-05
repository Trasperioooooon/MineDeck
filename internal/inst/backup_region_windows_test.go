package inst

import (
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

// region 文件夹打不开（这里用一个不许别人共享的句柄占着它，像杀毒软件、同步盘锁着的时候）：regionStamp 回错误，
// 不当成没有区块文件；waitRegionQuiet 马上把错误交回去，不说等到了，也不白等满 regionQuietMax。
// 没有这个文件夹的（没去过下界、末地）照旧不算错，见 TestRegionStampBracketDirs。
func TestRegionStampReadError(t *testing.T) {
	dir := t.TempDir()
	writeTree(t, dir, map[string]string{"world/region/r.0.0.mca": "region"})
	p, err := windows.UTF16PtrFromString(filepath.Join(dir, "world", "region"))
	if err != nil {
		t.Fatal(err)
	}
	// 文件夹要带 FILE_FLAG_BACKUP_SEMANTICS 才打得开；共享方式给 0，别人再打开它就是共享冲突
	h, err := windows.CreateFile(p, windows.GENERIC_READ, 0, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(h)

	if _, err := regionStamp(dir, []string{"world"}); err == nil {
		t.Fatal("region 文件夹打不开应回错误")
	}
	start := time.Now()
	quiet, err := waitRegionQuiet(dir, []string{"world"})
	if quiet || err == nil {
		t.Errorf("看不到文件不能说等到了：%v %v", quiet, err)
	}
	if took := time.Since(start); took > regionQuietMax/2 {
		t.Errorf("打不开应马上返回，用了 %v", took)
	}
}
