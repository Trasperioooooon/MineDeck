package app

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"minedeck/internal/atomicfile"
)

// config.json 读不出来（手改出了错、内容不是 MineDeck 的设置）时，程序照默认设置跑，这次运行一保存设置就把它整份重写：
// 接管来的服务器、另加的存放位置、局域网密码、备份保留份数这些都会丢。读不出来时先把原文件原样另存一份，
// 本次运行暂停按份数清理旧备份。

var (
	utf8BOM = []byte("\xef\xbb\xbf")
	// brokenConfigNow 另存的文件名里的时间取哪个钟（测试里钉住）。
	brokenConfigNow = time.Now
	// configBroken 这次启动时 config.json 读不出来、照默认设置运行的情况（见 ConfigBroken）；别的情况是 nil。
	configBroken      atomic.Pointer[BrokenConfig]
	backupKeepUnknown atomic.Bool
)

// CanPruneBackups 仅在新安装或此次启动成功读取了保留设置时允许按份数清理。
// 与 ConfigBroken 提示不同，空白配置和文件读取失败时同样暂停清理。
func CanPruneBackups() bool { return !backupKeepUnknown.Load() }

// BrokenConfig 这次启动时 config.json 在、却读不出来（keepBrokenConfig 处理过的）。发布版里日志看不见，
// 界面靠它在引导页和首页提示一句（GET /api/app 的 configBroken）。只记在内存里，下次启动读得出来就没有了。
type BrokenConfig struct {
	Kept   bool   `json:"kept"`             // 原文件另存成功了没有
	KeptAs string `json:"keptAs,omitempty"` // 另存成的文件名（不带文件夹，和 config.json 在同一个文件夹里）；Kept 为真时才有
}

// ConfigBroken 这次启动时 config.json 读不出来、照默认设置运行的话，返回那时的情况和 true；文件不在、只有空白、
// 读文件本身报错、读得出来的，返回 false。
func ConfigBroken() (BrokenConfig, bool) {
	if p := configBroken.Load(); p != nil {
		return *p, true
	}
	return BrokenConfig{}, false
}

// keepBrokenConfig 把读不出来的 config.json（orig 是读到的原样字节，why 是读不出来的原因）另存到旁边，日志里说清楚另存到了哪，
// 结果记进内存（ConfigBroken）。
func keepBrokenConfig(orig []byte, why error) {
	name, err := keepBrokenCopy(ConfigFile(), orig)
	if err != nil {
		configBroken.Store(&BrokenConfig{})
		log.Printf("config.json 读不出来（%v），这次先按默认设置运行；原文件没能另存（%v），下次保存设置时会被盖掉", why, err)
		return
	}
	configBroken.Store(&BrokenConfig{Kept: true, KeptAs: name})
	log.Printf("config.json 读不出来（%v），这次先按默认设置运行。原文件已另存为 %s；下次保存设置时 config.json 会按默认设置重写，"+
		"要用回原来的设置，先关掉 MineDeck，把 %s 改好以后改名成 config.json", why, name, name)
}

// keepBrokenCopy 在 path 旁边留一份内容是 orig 的副本，返回副本的文件名（不带文件夹）。名字是「原名.broken-年月日-时分秒」，
// 同一秒里已经有了就加 -2、-3……；用 atomicfile.WriteNew 发布，名字被占了只会报错，不会盖掉已有的副本。
// 旁边已经有一份内容一模一样的就用那份：这次运行没保存过设置的话，下次启动 config.json 还是坏的，不能每启动一次多一份。
// 做法照 tunnel 包的 keepBackup（tunnels.json 的备份）。副本里有访问密码的哈希，权限收紧；助手读本机文件时
// 「原名后面接点的」备份一样不读（见 catalog 的 protectedFiles）。
func keepBrokenCopy(path string, orig []byte) (string, error) {
	dir, prefix := filepath.Dir(path), filepath.Base(path)+".broken-"
	if ents, err := os.ReadDir(dir); err == nil {
		for _, e := range ents {
			if !e.Type().IsRegular() || !strings.HasPrefix(e.Name(), prefix) {
				continue
			}
			if fi, err := e.Info(); err != nil || fi.Size() != int64(len(orig)) {
				continue
			}
			if b, err := os.ReadFile(filepath.Join(dir, e.Name())); err == nil && bytes.Equal(b, orig) {
				return e.Name(), nil
			}
		}
	}
	stem := prefix + brokenConfigNow().Format("20060102-150405")
	const tries = 100
	for i := 1; i <= tries; i++ {
		name := stem
		if i > 1 {
			name = fmt.Sprintf("%s-%d", stem, i)
		}
		err := atomicfile.WriteNew(filepath.Join(dir, name), orig, 0o600)
		if err == nil {
			return name, nil
		}
		if !errors.Is(err, fs.ErrExist) {
			return "", err
		}
	}
	return "", fmt.Errorf("%s 起头的 %d 个名字都被占了", stem, tries)
}
