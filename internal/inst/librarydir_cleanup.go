package inst

import (
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"strings"

	"minedeck/internal/app"
	"minedeck/internal/atomicfile"
	"minedeck/internal/mcsrc"
)

// 清理 Forge 服务器里多余的「{LIBRARY_DIR}」文件夹。
//
// 来历：Forge 1.17 以后的安装器清单把原版服务端的位置写成 {LIBRARY_DIR}/net/minecraft/server/...，v3.3.0 没有展开这个占位符，
// 装 Forge 时（新建服务器、导入整合包和服务端包、瘦身交接包导入）把预先下好的原版服务端放进了名字就叫「{LIBRARY_DIR}」的文件夹
// （每台约 47 MB）。
// 安装器只到 libraries 里找，找不到又自己下了一份，所以这个文件夹从来没有被用到：开服、重新安装核心、更换构建都不看它。
// v3.3.1 起不再生成（见 forgeinstaller.VanillaRelPath），这里清掉已经留下的。
//
// 什么时候清：程序启动、服务器都加载完以后清一遍（NewManager）。升级必然重开程序，老服务器不用开服也清得到；
// 这时 MineDeck 自己还没有开任何服务器，界面和随 MineDeck 启动也都还没开始，占着维护位不会挡住谁。没清掉的下次启动再试。
//
// 清哪些：MineDeck 只在自己装 Forge 时留下过它，所以只看核心是 MineDeck 装的 Forge 服务器；接管来的、用包里核心的，
// 里面有同名的也不碰。
//
// 这是没有经过用户确认、直接在他的文件夹里删东西，删了找不回来，所以拿不准的一律留着（见 removeLibraryDir）。

const (
	libraryDirName = "{LIBRARY_DIR}"
	// libraryDirHold 清理时占位的原因，别的操作被它挡住时照着报
	libraryDirHold = "清理多余的文件夹"
)

func init() { keepWorldFrom[libraryDirHold] = true } // 不动世界，做完不清 WorldFrom

// cleanLibraryDirs 把各台服务器里多余的「{LIBRARY_DIR}」文件夹清掉。还没同意协议时不动盘上的东西（见 app.StorageReady）。
func (m *Manager) cleanLibraryDirs() {
	if !app.StorageReady() {
		return
	}
	for _, i := range m.List() {
		m.cleanLibraryDir(i)
	}
}

// cleanLibraryDir 清一台。清不掉不算错，只记一行程序日志，不影响加载和以后的启动。
func (m *Manager) cleanLibraryDir(i *Instance) {
	s := i.SettingsSnapshot()
	if s.Core != mcsrc.CoreForge || CoreForeignOf(s) {
		return
	}
	if _, err := os.Lstat(filepath.Join(i.Dir, libraryDirName)); errors.Is(err, fs.ErrNotExist) {
		return // 绝大多数服务器没有它，每次启动只多查这一下
	}
	removed, err := m.removeLibraryDirOf(i, s.MC)
	switch {
	case err != nil:
		log.Printf("「%s」里多余的 %s 文件夹没有清理（%v）。不影响使用，下次打开 MineDeck 时再试", s.Name, libraryDirName, err)
	case removed:
		log.Printf("「%s」里多余的 %s 文件夹已清理", s.Name, libraryDirName)
	}
}

// removeLibraryDirOf 占着维护位删（同重新安装核心、更换构建）：服务器开着，或者正在重装、换构建、打包、修改文件时占不上，
// 这次就不删；反过来删的时候这些也开始不了。
func (m *Manager) removeLibraryDirOf(i *Instance, mc string) (removed bool, err error) {
	release, err := m.BeginWorldChangeInstance(i, libraryDirHold)
	if err != nil {
		return false, err
	}
	defer release()
	if why := runningElsewhere(i); why != "" {
		return false, fmt.Errorf("%s，服务器可能是在 MineDeck 以外启动的", why)
	}
	return removeLibraryDir(i.Dir, mc)
}

// runningElsewhere 服务器像不像正在 MineDeck 以外开着：像就返回依据，不像是空串。MineDeck 只知道自己开的，用户双击 run.bat
// 开着的，重开程序以后也当作停着。两样有一样对得上就算：
//   - 世界里的 session.lock 读不出来。Minecraft 1.16 起开着世界时一直锁着它，Windows 上锁着的文件别的程序读不了；
//     别的系统上照样读得出来，只能靠下面那样；
//   - 它的端口有程序在听。只读系统的监听表，不试绑（试绑所有网卡会让防火墙弹窗）。开着的时候改过端口的，这里对不上，靠上面那样。
func runningElsewhere(i *Instance) string {
	lock := filepath.Join(i.Dir, filepath.FromSlash(LevelName(i.Dir)), "session.lock")
	if regularFile(lock) {
		if _, err := readCapped(lock, 1); err != nil {
			return "世界正在使用"
		}
	}
	port := i.Port()
	if _, busy := queryListenPorts()[port]; busy {
		return fmt.Sprintf("端口 %d 正在使用", port)
	}
	return ""
}

// removeLibraryDir 核对以后删掉服务器文件夹 dir 里的「{LIBRARY_DIR}」文件夹，返回删没删。三样都对得上才删：
//   - 从它往上到盘符，每一级都是普通文件夹，不是链接、目录联接（plainDirMode）。先查这一样：后面问真实路径会跟着链接走；
//   - 磁盘上的名字逐字相同，实际就在服务器文件夹这一层（比 InsideReal 严，那个只管在不在里面）。Windows、Mac 按路径找文件
//     不分大小写，用户自己的「{library_dir}」也找得到，它不是 MineDeck 留下的那个：返回 false，不算错；
//   - 里面只有 MineDeck 放过的那份原版服务端（libraryDirExtra）。有别的东西就整个留着，不挑着删。
//
// os.RemoveAll 遇到目录联接、符号链接只删链接本身，不会顺着删到外面；上面几样是为了连链接本身也不碰。
func removeLibraryDir(dir, mc string) (removed bool, err error) {
	target := filepath.Join(dir, libraryDirName)
	for cur := target; ; {
		st, err := os.Lstat(cur)
		if err != nil {
			return false, err
		}
		if !plainDirMode(st.Mode()) {
			return false, fmt.Errorf("%s 不是普通文件夹，可能是指向别处的链接", cur)
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		cur = parent
	}
	root, err := RealPathStrict(dir)
	if err != nil {
		return false, err
	}
	real, err := RealPathStrict(target)
	if err != nil {
		return false, err
	}
	if real != filepath.Join(root, libraryDirName) {
		return false, nil
	}
	extra, err := libraryDirExtra(target, mc)
	if err != nil {
		return false, err
	}
	if extra != "" {
		return false, fmt.Errorf("里面有别的东西：%s", extra)
	}
	if err := atomicfile.RetryRemove(func() error { return os.RemoveAll(target) }); err != nil {
		return false, err
	}
	return true, nil
}

// plainDirMode 是不是普通文件夹：类型位里只有 ModeDir。符号链接、目录联接不带这一位；OneDrive 这类按需同步的真文件夹
// 带着 ModeDir|ModeIrregular，linkmode.IsPlainDirInfo 算它，这里不算：清理不是非做不可的事，不去动别的程序正在同步的东西。
func plainDirMode(m fs.FileMode) bool { return m.Type() == fs.ModeDir }

// libraryDirExtra 找 target 里面第一样不是 MineDeck 放进去的东西（链接、联接、别的文件和文件夹），返回它的相对路径；没有是空串。
// 只剩路上的几层空文件夹也算没有：上次删到一半被占用时会留下这个样子。
func libraryDirExtra(target, mc string) (string, error) {
	extra := ""
	err := filepath.WalkDir(target, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(target, p)
		if err != nil {
			return err
		}
		if rel = filepath.ToSlash(rel); !libraryDirOurs(rel, mc, d.Type()) {
			extra = rel
			return fs.SkipAll
		}
		return nil
	})
	return extra, err
}

// libraryDirOurs 「{LIBRARY_DIR}」里的 rel（斜杠分隔的相对路径）是不是 MineDeck 放进去的。v3.3.0 往里放的只有一个文件，
// 位置照安装器清单写：net/minecraft/server/<mc>/server-<mc>.jar，新版 Forge 的文件名是 server-<mc>-bundled.jar；
// 除了它，就是路上的几层文件夹。mc 是这台服务器的 Minecraft 版本。
func libraryDirOurs(rel, mc string, t fs.FileMode) bool {
	dir := "net/minecraft/server/" + mc
	if plainDirMode(t) {
		return rel == "." || strings.HasPrefix(dir+"/", rel+"/")
	}
	return t.IsRegular() && (rel == dir+"/server-"+mc+".jar" || rel == dir+"/server-"+mc+"-bundled.jar")
}
