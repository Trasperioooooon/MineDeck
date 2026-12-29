package inst

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"minedeck/internal/linkmode"
	"minedeck/internal/msg"
	"minedeck/internal/serverprops"
)

// 别人给的文件（交接包、整合包的覆盖目录）落进实例目录之前要过的两道关：
// 哪些文件名是 MineDeck 自己的、不能由别人给；server.properties 里的 level-name 指没指到实例目录外面。
// 以后 MineDeck 再往实例目录里放自己读的文件，记得加进 controlRoot / controlDirs。

// controlRoot 实例根目录下由 MineDeck 自己写、自己读的文件（小写）：别人给的包里带了也不采用。
//   - instance.json、run.bat、run.sh、user_jvm_args.txt 决定这台电脑上执行什么。交接包不拦的话，导入在解包之后、收尾之前被打断
//     （关程序、断电），目录里留下的就是包里那份 instance.json——下次启动扫描会把它登记成一台服务器，
//     用哪个程序当 Java、带什么参数全由包说了算。整合包的覆盖目录是在登记之前写的（登记按内存里的设置重写 instance.json
//     和启动脚本），带一份 instance.json 进来，导入中途程序没了的话，下次启动会把它当成登记写到一半、照包里写的登记
//     （见 promoteCreatedRoots）。run.before-minedeck.bat / run.before-minedeck.sh 同样由 MineDeck 自己维护。
//   - log4j2_112-116.xml、log4j2_17-111.xml 是老版本的日志配置：MineDeck 看到这个文件在，就给启动参数加上对它的引用；
//     老版本 log4j 的配置文件能跑脚本、能发 JNDI 请求，和 JVM 参数是同一类东西。只用官方下载的那份。
//     两份 *_craftbukkit.xml 是 MineDeck 自带的（见 log4j_craftbukkit.go），同理只用 MineDeck 自己写的那份。
//   - gameai.json、gameai-state.json 是游戏内 AI 的设置和记账（谁能用、用了多少）：花的是这台电脑主人的钱，不能由包来定。
//   - 导入待决清单.txt 是整合包导入时没装上的文件的说明（给人看的那份，MineDeck 读的那份在 .minedeck/ 下面，见 pendingstore.go）：
//     别人给的包带一份进来，就能冒充「这台服务器还缺哪些文件、去哪下」。
var controlRoot = map[string]bool{
	"instance.json": true, "instance.json.tmp": true, "instance.json.bak": true,
	"run.bat": true, "run.before-minedeck.bat": true,
	"run.sh": true, "run.before-minedeck.sh": true,
	"user_jvm_args.txt":  true,
	"log4j2_112-116.xml": true,
	"log4j2_17-111.xml":  true,
	log4jXMLCB:           true,
	log4jXML17CB:         true,
	"gameai.json":        true, "gameai-state.json": true,
	PendingReportFile: true,
}

// CreatingMarker 新建服务器的目录还没登记成功时留下的记号（只在实例根上）。
// 有 instance.json 的目录不是半成品。没有这个记号的文件夹（接管、用户自己放进来的）不会被当成失败的临时目录。
const CreatingMarker = ".minedeck-creating"

// controlDirs 整个目录都不采用的（小写、斜杠结尾）：
//   - config/minedeck：MineDeck 和自家模组之间的端口、令牌。令牌是原来那台电脑上的，要用这些功能时 MineDeck 会重新生成。
//   - .minedeck：MineDeck 给配置文件留的备份、换地图的记录和恢复点、整合包导入时没装上的文件的清单（PendingListFile）。
//   - logs、crash-reports：排障功能和 AI 助手会读这里的内容，别人给的日志不收（MineDeck 自己导出的交接包里本来也没有）。
var controlDirs = []string{"config/minedeck/", ".minedeck/", "logs/", "crash-reports/"}

// IsControlFile rel（相对实例目录）是不是不能由别人给的文件。交接包解包、整合包应用覆盖目录时不采用，交接包导出时也不带。
func IsControlFile(rel string) bool {
	low := strings.ToLower(filepath.ToSlash(rel))
	if low == CreatingMarker || controlRoot[low] {
		return true
	}
	for _, d := range controlDirs {
		if strings.HasPrefix(low, d) {
			return true
		}
	}
	return false
}

// ScrubControlFiles 把 dir 里的控制文件和控制目录删掉（不存在就算了）。交接包解包之后、收尾之前调：
// 入口先确认 dir 本身是真实目录（绝不跟随链接目录往外删）；Windows 上按控制名单直接删（保留系统对大小写与
// 8.3 短名别名的处理，同时对多段控制目录逐级校验中间父目录非符号链接/目录联接）；非 Windows（含 Linux 与
// macOS）一律走目录项大小写无关清理，全程校验非符号链接/目录联接，绝不跟随链接删到目录外。只能对刚建出来、
// 还没登记的目录用。
func ScrubControlFiles(dir string) {
	if dir == "" {
		return
	}
	dir = filepath.Clean(dir)
	st, err := os.Lstat(dir)
	if err != nil || !linkmode.IsPlainDirInfo(st) {
		return
	}
	if runtime.GOOS == "windows" {
		scrubControlWindows(dir)
		return
	}
	scrubControlCaseInsensitive(dir)
}

func scrubControlWindows(dir string) {
	for name := range controlRoot {
		_ = os.Remove(filepath.Join(dir, name))
	}
	for _, d := range controlDirs {
		segs := strings.Split(strings.TrimSuffix(d, "/"), "/")
		if len(segs) == 0 {
			continue
		}
		cur := dir
		plain := true
		for _, seg := range segs[:len(segs)-1] {
			cur = filepath.Join(cur, seg)
			if !linkmode.IsPlainDir(cur) {
				plain = false
				break
			}
		}
		if !plain {
			continue
		}
		target := filepath.Join(cur, segs[len(segs)-1])
		st, err := os.Lstat(target)
		if err != nil {
			continue
		}
		if linkmode.IsPlainDirInfo(st) {
			_ = os.RemoveAll(target)
		} else {
			_ = os.Remove(target)
		}
	}
}

func scrubControlCaseInsensitive(dir string) {
	st, err := os.Lstat(dir)
	if err != nil || !linkmode.IsPlainDirInfo(st) {
		return
	}
	ents, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range ents {
		name := e.Name()
		if controlRoot[strings.ToLower(name)] {
			_ = os.Remove(filepath.Join(dir, name))
		}
	}
	for _, d := range controlDirs {
		segs := strings.Split(strings.TrimSuffix(d, "/"), "/")
		scrubControlPath(dir, segs)
	}
}

func scrubControlPath(dir string, segs []string) {
	if len(segs) == 0 {
		return
	}
	ents, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	target := segs[0]
	for _, e := range ents {
		if !strings.EqualFold(e.Name(), target) {
			continue
		}
		p := filepath.Join(dir, e.Name())
		if len(segs) == 1 {
			if linkmode.IsPlainDirEntry(e) {
				if info, err := os.Lstat(p); err == nil && linkmode.IsPlainDirInfo(info) {
					_ = os.RemoveAll(p)
					continue
				}
			}
			_ = os.Remove(p)
			continue
		}
		// 中间目录只跟随真实文件夹，绝不穿过符号链接/目录联接往外删
		if linkmode.IsPlainDirEntry(e) {
			if info, err := os.Lstat(p); err == nil && linkmode.IsPlainDirInfo(info) {
				scrubControlPath(p, segs[1:])
			}
		}
	}
}

// SafeLevelName server.properties 的 level-name 能不能照着用：必须落在实例目录里面，也不能就是实例目录自己。
// 可以带子目录（worlds/main）。备份和还原按这个名字找世界目录、还原前还要把它删掉，所以指到外面的
// （../别的服务器）、指回实例目录自己的（. 或 a/..）都不认。
func SafeLevelName(v string) bool {
	v = strings.TrimSpace(v)
	if v == "" {
		return false
	}
	clean := filepath.Clean(filepath.FromSlash(v))
	if clean == "." || !filepath.IsLocal(clean) {
		return false
	}
	// 某一段去掉结尾的点和空格以后什么都不剩的（"..."、". ."）：Windows 会把这种名字解成它所在的目录，
	// 也就是实例目录自己或者上一层
	for k, seg := range strings.Split(filepath.ToSlash(clean), "/") {
		if strings.TrimRight(seg, ". ") == "" {
			return false
		}
		// MineDeck 的控制目录（换地图的记录和恢复点在里面）不能当世界：Windows 也会把结尾的点和空格去掉
		if k == 0 && strings.EqualFold(strings.TrimRight(seg, ". "), ".minedeck") {
			return false
		}
	}
	return true
}

// LevelName dir 这台服务器的世界目录名：服务端实际会用的那个（按 Java 的读法取 level-name，见 serverprops.JavaProps），
// 没写、或者不能照着用（见 SafeLevelName）时是 world。
func LevelName(dir string) string {
	if name, err := LevelNameStrict(dir); err == nil {
		return name
	}
	return "world"
}

// LevelNameStrict 同 LevelName，但分得清「没有 server.properties、没写这一项」（那就是默认的 world）和
// 「文件在、却读不了」（返回错误）。
//
// 要按世界名去搬、去删世界目录的地方（换地图、换回、还原备份）用它：读不了的时候要是默认成 world，
// 自定义了世界名的服务器就会被导进错的文件夹、或者删错文件夹（2026-11-14 Codex 第二轮复审阻挡项 2）。
// 只是拿来显示的地方照旧用 LevelName。
func LevelNameStrict(dir string) (string, error) {
	b, err := os.ReadFile(filepath.Join(dir, "server.properties"))
	if errors.Is(err, fs.ErrNotExist) {
		return "world", nil
	}
	if err != nil {
		return "", msg.Errorf("start.config.unreadable", msg.Args{"error": msg.Cause(err)}, "读不了 server.properties，没法确定这台服务器用的是哪个世界：%w", err)
	}
	return levelNameOf(b), nil
}

// levelNameOf 一份 server.properties 的内容里写的世界名（Java 的读法）。没写、或者不能照着用（见 SafeLevelName）时是 world。
// 统一成斜杠分隔、去掉 ./ 和重复的分隔符：./world、worlds\main 和 world、worlds/main 是同一个文件夹。
func levelNameOf(props []byte) string {
	v := serverprops.JavaProps(props)["level-name"]
	if !SafeLevelName(v) {
		return "world"
	}
	return filepath.ToSlash(filepath.Clean(filepath.FromSlash(strings.TrimSpace(v))))
}

// CheckLevelName 看 dir 里 server.properties 的 level-name 有没有指到实例目录外面。没有这个文件、没写这一项都算没问题。
// 别人给的 server.properties（交接包、整合包的覆盖目录）落盘以后调：有问题就不要这个包。
// 查的是服务端实际会读到的值（Java 的读法）；它和 MineDeck 自己读到的对不上的（同一项写了两行、
// 用冒号或空白当分隔、带反斜杠转义这些写法）也算有问题——正常的文件不会这么写，而这正是骗过检查的办法。
func CheckLevelName(dir string) (name string, ok bool) {
	b, err := os.ReadFile(filepath.Join(dir, "server.properties"))
	if errors.Is(err, fs.ErrNotExist) {
		return "", true
	}
	if err != nil { // 文件在、却读不了：里面写的是什么不知道，不能当成没问题
		return "（server.properties 读不了：" + err.Error() + "）", false
	}
	return CheckLevelNameData(b)
}

// CheckLevelNameData 同 CheckLevelName，查的是一段还没落盘的 server.properties 内容（整合包转服务端包时要写进产物的那一份）。
func CheckLevelNameData(b []byte) (name string, ok bool) {
	jv := strings.TrimSpace(serverprops.JavaProps(b)["level-name"])
	mv, _ := serverprops.ParseProps(b).Get("level-name")
	// MineDeck 自己读的时候只解了 Unicode 转义，别的转义还留着（服务端存盘时会给 ! # : = 前面加反斜杠）：
	// 解完再比，名字里带感叹号的世界不至于被当成有歧义
	mv = strings.TrimSpace(serverprops.UnescapeJava(mv))
	// 有一行以没成对的反斜杠结尾（续行）也算：服务端把下一行接在这一行后面，别的开服工具改写这一行时下一行又露出来。
	// 服务端存盘时值里的反斜杠是成对的，正常的文件不会有续行（2026-12-06 Carbon 复核 R4-1）
	if serverprops.HasContinuation(b) {
		if jv == "" {
			jv = mv
		}
		return jv + "（文件里有一行以反斜杠结尾、把下一行接了上去，写法有歧义）", false
	}
	if jv != mv {
		if jv == "" {
			jv = mv
		}
		return jv + "（这一项在文件里的写法有歧义）", false
	}
	// MineDeck 自己改写这个文件（导入时设端口、写白名单，设置页里改一项）以后，服务端读到的也得是这一个。两边分行、去空白、
	// 解转义的规矩但凡还有一处对不上，改写就可能把检查时没生效的一行变成生效的 level-name：续行（R4-1）、键两头 Java 不认的
	// 空白（N4-1）都这样骗过检查。直接把改写出来的按服务端的读法再读一遍比，以后再有对不上的也拦得住（2026-12-06 Carbon 复核）
	if after := strings.TrimSpace(serverprops.JavaProps(serverprops.ParseProps(b).Bytes())["level-name"]); after != jv {
		if after == "" {
			after = jv
		}
		return after + "（MineDeck 改写这个文件以后服务端读到的这一项会变，写法有歧义）", false
	}
	if jv == "" {
		return "", true
	}
	return jv, SafeLevelName(jv)
}
