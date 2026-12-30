package inst

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"minedeck/internal/app"
	"minedeck/internal/atomicfile"
	"minedeck/internal/diskguard"
	"minedeck/internal/errhint"
	"minedeck/internal/events"
	"minedeck/internal/linkmode"
	"minedeck/internal/mcsrc"
	"minedeck/internal/zipguard"
)

type BackupInfo struct {
	File   string  `json:"file"`
	SizeMB float64 `json:"sizeMb"`
	Time   string  `json:"time"`
	// Label 做备份时填的标签（文件名里时间后面的那段，如「更新模组前」「还原前自动」）；没填的没有这一项。
	// 界面上列表优先显示它（可用性走查 R11）
	Label string `json:"label,omitempty"`
	// Dir 这份备份所在的文件夹（某个备份根下面这台服务器的子文件夹）。
	Dir string `json:"dir"`
	// Elsewhere 这份备份不在现在的备份存放文件夹里：是改存放位置以前做的，还留在原来的文件夹（照常列出、能还原能删）。
	// 界面据此提醒「还在原来的文件夹」，不然「备份放在」写的是新文件夹、列出来的却是别处的，点「打开」看到的是空文件夹（回访走查 11-16）
	Elsewhere bool `json:"elsewhere,omitempty"`
}

// backupNameRe 备份文件名：时间（20060102-150405，后面可能带 .纳秒）加可选的「-标签」。
var backupNameRe = regexp.MustCompile(`^(\d{8}-\d{6})(?:\.\d+)?(?:-(.+))?\.zip$`)

// parseBackupName 从备份文件名里拆出做备份的时间和标签；不是 MineDeck 起的名字（自己放进来的 zip）时 ok 为 false。
func parseBackupName(file string) (t time.Time, label string, ok bool) {
	m := backupNameRe.FindStringSubmatch(file)
	if m == nil {
		return time.Time{}, "", false
	}
	t, err := time.ParseInLocation("20060102-150405", m[1], time.Local)
	if err != nil {
		return time.Time{}, "", false
	}
	return t, m[2], true
}

// scheduledLabel 定时任务做的备份带的标签，也是认一份备份是不是定时备份的唯一依据（见 isScheduledBackup）。
// 老版本做的定时备份本来就带这个标签，不用改名就认得出；手动备份从此不许用它（见 CreateBackup），
// 免得一份手动备份混进定时备份里、按定时备份的份数被清掉。
const scheduledLabel = "定时"

// errScheduledLabel 手动备份填了留给定时备份的标签。
var errScheduledLabel = errors.New("标签「" + scheduledLabel + "」留给定时任务做的备份使用，请换一个标签")

// isScheduledBackup 这份备份是不是定时任务做的：MineDeck 起的名字，标签恰好是「定时」。
// 升级以前手动填「定时」做的备份分不出来，也算定时备份（那时手动备份还能用这个标签）。
// 不是 MineDeck 起的名字（自己放进来的 zip）不算，和手动备份一起计数，同以前一样。
func isScheduledBackup(file string) bool {
	_, label, ok := parseBackupName(file)
	return ok && label == scheduledLabel
}

// backupDirOf 返回实例在当前备份根下的备份目录（新备份只写这里）。filepath.Base 兜底：即便某个 instance.json
// 携带带路径分隔符的异常 name（多根扫描可能拾取到），也不会让备份读写逃出备份根。
func backupDirOf(name string) string { return filepath.Join(app.BackupsRoot(), filepath.Base(name)) }

// backupDirsOf 返回实例在全部已知备份根（app.AllBackupRoots，当前根在前）下的备份目录：改过备份目录或
// 恢复默认后，旧根里的备份照常列出、还原、删除，并计入保留份数。同样只取 filepath.Base(name)。
func backupDirsOf(name string) []string {
	roots := app.AllBackupRoots()
	dirs := make([]string, len(roots))
	for i, r := range roots {
		dirs[i] = filepath.Join(r, filepath.Base(name))
	}
	return dirs
}

// backupCopies 返回实例各备份目录里名为 file 的备份的完整路径（当前根在前）。防越界：file 只取 filepath.Base
// （去掉目录与盘符），须为 .zip 且 filepath.IsLocal（拒 NTFS 流名、设备名），目录又只来自已知备份根，客户端给的名字
// 因此落不到这些目录之外。列表按文件名去重、同名即同一份备份：还原取第一个，删除与滚动清理全删。
var (
	ErrBadBackupName  = errors.New("非法备份文件名")
	ErrBackupNotFound = errors.New("备份文件不存在")
)

func backupCopies(name, file string) ([]string, error) {
	f := filepath.Base(file)
	if !strings.HasSuffix(f, ".zip") || !filepath.IsLocal(f) {
		return nil, fmt.Errorf("%w", ErrBadBackupName)
	}
	var out []string
	for _, dir := range backupDirsOf(name) {
		p := filepath.Join(dir, f)
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			out = append(out, p)
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("%w: %s", ErrBackupNotFound, file)
	}
	return out, nil
}

// BackupPath 返回实例指定备份的完整磁盘路径（含旧备份根），严格校验文件名不含路径分隔符或越界成分（B4-08）。
func (m *Manager) BackupPath(name, file string) (string, error) {
	if _, err := m.Get(name); err != nil {
		return "", err
	}
	if file == "" || file != filepath.Base(file) || strings.ContainsAny(file, `/\`) || !strings.HasSuffix(file, ".zip") || !filepath.IsLocal(file) {
		return "", fmt.Errorf("%w", ErrBadBackupName)
	}
	copies, err := backupCopies(name, file)
	if err != nil {
		return "", err
	}
	return copies[0], nil
}

type ctxReader struct {
	ctx context.Context
	r   io.Reader
}

func (c ctxReader) Read(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	return c.r.Read(p)
}

// CopyBackupTo 将备份文件 src 安全复制到用户选择的 dst（B4-08）。
// 若用户选择的就是原文件本身（os.SameFile），直接返回 nil，避免截断覆盖原备份。
func CopyBackupTo(ctx context.Context, src, dst string) error {
	srcInfo, err := os.Stat(src)
	if err != nil {
		return fmt.Errorf("读取备份文件失败: %w", err)
	}
	if srcInfo.IsDir() {
		return fmt.Errorf("备份路径不是普通文件")
	}
	if dstInfo, err := os.Stat(dst); err == nil {
		if dstInfo.IsDir() {
			return fmt.Errorf("保存目标是一个文件夹")
		}
		if os.SameFile(srcInfo, dstInfo) {
			return nil
		}
	}
	in, err := os.Open(src)
	if err != nil {
		return fmt.Errorf("打开备份文件失败: %w", err)
	}
	defer in.Close()

	dir := filepath.Dir(dst)
	tmp, err := os.CreateTemp(dir, ".minedeck-backup-*.tmp")
	if err != nil {
		return fmt.Errorf("无法在目标文件夹创建文件: %w", err)
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := io.Copy(tmp, ctxReader{ctx: ctx, r: in}); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("写入备份文件失败: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("保存备份文件失败: %w", err)
	}
	if err := os.Rename(tmpPath, dst); err != nil {
		return fmt.Errorf("保存备份文件失败: %w", err)
	}
	cleanup = false
	return nil
}

// worldSuffixes 一个世界的几个文件夹，在世界名后面各接什么：Bukkit 系的服务端把下界和末地另放两个文件夹，原版放在世界里面。
var worldSuffixes = []string{"", "_nether", "_the_end"}

// worldDirs 返回实例的世界存档目录（vanilla 单目录 / bukkit 三目录）。
// level-name 指到实例目录外面、或者指回实例目录自己的不认，按 world 算：备份会把这些目录打包，
// 还原之前还会把它们删掉，而 server.properties 可以是别人给的（交接包、整合包的覆盖目录），也可以是手改的。
// 原来照单全收，level-name=../别的服务器 再点一次「还原备份」，删掉的就是隔壁那台服务器。
func (i *Instance) worldDirs() []string {
	level := LevelName(i.Dir)
	var out []string
	for _, s := range worldSuffixes {
		d := level + s
		full := filepath.Join(i.Dir, d)
		if st, err := os.Stat(full); err == nil && st.IsDir() {
			out = append(out, d)
		}
	}
	return out
}

// worldDirsStrict 同 worldDirs，但读不了 server.properties、看不了某个世界目录在不在时返回错误，不当成「没有」。
// 备份和还原用它：还原会按这份清单删旧世界再解压，清单错了删掉的就不是该删的，没删掉的又会和备份里的混在一起。
func (i *Instance) worldDirsStrict() ([]string, error) {
	level, err := LevelNameStrict(i.Dir)
	if err != nil {
		return nil, err
	}
	return worldDirsOf(i.Dir, level)
}

// worldDirsOf 服务器文件夹 dir 里，世界 level 现有的那几个文件夹；看不了在不在时返回错误（见 worldDirsStrict）。
func worldDirsOf(dir, level string) ([]string, error) {
	var out []string
	for _, s := range worldSuffixes {
		d := level + s
		st, err := os.Stat(filepath.Join(dir, d))
		switch {
		case err == nil:
			if st.IsDir() {
				out = append(out, d)
			}
		case errors.Is(err, fs.ErrNotExist):
		default:
			return nil, fmt.Errorf("看不了世界文件夹「%s」在不在：%w", d, err)
		}
	}
	return out, nil
}

// ListBackups 列出实例在全部已知备份根下的备份（新在前）；同名文件只列一份（当前根优先）。
func (m *Manager) ListBackups(name string) ([]BackupInfo, error) {
	if _, err := m.Get(name); err != nil {
		return nil, err
	}
	out := []BackupInfo{} // 显式非 nil：空目录时避免 JSON 编成 null 致前端备份页 .map 崩溃
	seen := map[string]bool{}
	for k, dir := range backupDirsOf(name) {
		ents, err := os.ReadDir(dir)
		if err != nil {
			if k == 0 && !os.IsNotExist(err) {
				return nil, err // 当前根读不了照旧报错；旧根可能已删或在拔掉的盘上，跳过
			}
			continue
		}
		for _, e := range ents {
			// 备份放在 exFAT、FAT 盘时，Mac 会给每个文件另存一个 ._ 开头的附属文件，它不是备份
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".zip") || seen[e.Name()] || zipguard.MacMetadata(e.Name(), false) {
				continue
			}
			info, err := e.Info()
			if err != nil {
				continue
			}
			seen[e.Name()] = true
			_, label, _ := parseBackupName(e.Name())
			out = append(out, BackupInfo{
				File:      e.Name(),
				SizeMB:    float64(info.Size()) / (1 << 20),
				Time:      info.ModTime().Format("2006-01-02 15:04:05"),
				Label:     label,
				Dir:       dir,
				Elsewhere: k > 0,
			})
		}
	}
	sort.Slice(out, func(a, b int) bool { return out[a].File > out[b].File })
	return out, nil
}

// CreateBackup 备份世界存档；运行中执行热备（save-off → save-all → 压缩 → save-on）。
// 这是手动备份的入口（界面、AI 助手、MCP 都走这里），标签不能是留给定时备份的「定时」；定时任务走 createScheduledBackup。
func (m *Manager) CreateBackup(name, label string) (string, error) {
	if err := CheckBackupLabel(label); err != nil {
		return "", err
	}
	return m.backupWorld(name, label)
}

// CheckBackupLabel 手动备份的标签能不能用：按写进文件名的样子（sanitizeLabel）比，恰好是留给定时备份的「定时」时不行。
// CreateBackup 做之前查；instance.backup.create 的预览也查，免得 AI 助手、MCP 出了确认卡片、点了确认才报错。
func CheckBackupLabel(label string) error {
	if sanitizeLabel(label) == scheduledLabel {
		return errScheduledLabel
	}
	return nil
}

// createScheduledBackup 定时任务做备份：标签是 scheduledLabel，清理时只和别的定时备份比、按定时备份的份数留（见 pruneBackups）。
func (m *Manager) createScheduledBackup(name string) (string, error) {
	return m.backupWorld(name, scheduledLabel)
}

// backupWorld 先拿这个盘的写入名额、登记「正在备份」（换地图要等它做完），再调 createBackupWith 做一份备份。
// 同 CreateBackup，不查标签：手动备份由 CreateBackup 查过，定时备份（createScheduledBackup）要用的就是「定时」。
func (m *Manager) backupWorld(name, label string) (string, error) {
	// 换地图到一半时世界目录正在被移来移去，打出来的备份是半截的（定时备份也走这里）。
	// 不只是开头看一眼：备份的这段时间一直登记着，换地图要等它做完才占得上位。
	// 还原备份是自己占着位再调下面的 createBackup，所以登记放在这里，不放在 createBackup 里
	i, err := m.Get(name)
	if err != nil {
		return "", err
	}
	// 先排队拿这个盘的写入名额，拿到了再登记「正在备份」。反过来的话，备份排在一次地图暂存后面等名额时
	// 已经登记着：暂存一结束备份开始，导入走到提交那一步看到有人在备份就放弃，那几个 GB 白复制了
	// （2026-11-14 第三轮修复的复审，发现 2）。等名额的时候没有登记，这期间换地图占上了位，
	// 下面的登记会失败、备份报「正在换地图」，和一直以来的先到先得一样
	lease, err := backupLease(name)
	if err != nil {
		return "", err
	}
	defer lease.Close()
	release, err := m.UseWorldInstance(i, "备份")
	if err != nil {
		return "", err
	}
	defer release()
	return m.createBackupWith(i, label, "", lease)
}

// backupLease 排队拿备份文件夹所在的盘的写入名额（压缩是本机上的大批量写盘，和地图暂存、解包一个一个来）。
// 查不到余量照旧备份，和加这道检查之前一样：有的盘就是查不了，不能因此连备份都做不了；查得到又不够时照拦。
func backupLease(name string) (*diskguard.Lease, error) {
	dir := backupDirOf(name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	return diskguard.Acquire(context.Background(), dir, diskguard.Options{AllowUnknown: true})
}

// saveConfirmWait 热备时发出 save-all flush（1.9 以前是 save-all）以后，等服务端说保存完了等多久（测试里改短）。
var saveConfirmWait = 15 * time.Second

// hotSaveCommand 热备时让服务端存盘的命令；plain 为 true 时发的是不带 flush 的 save-all，确认以后还要等存档文件写完（waitRegionQuiet）。
//
// 1.9 以前的 CraftBukkit 系（Spigot、Paper）收到 save-all flush 会一直刷「ThreadedAnvilChunkStorage (world): All chunks are saved」、
// 卡住主线程，一分钟后被 Spigot 的看门狗关掉，日志一分钟写上千万行（2026-12-05 在 Spigot 1.8.8、Paper 1.8.8-445 上实测，
// 用它们自带的日志配置也一样）；原版 1.8.9 发 flush 没事，Forge 1.7.10 也一直这么发。A02 修好以后这类服务器的状态会变成运行中，
// 热备才碰得上。所以只有 1.9 以前、看得出是 CraftBukkit 系的改发 save-all；paperclip 还没生成过服务端的（这段版本的 Paper
// 都是 CraftBukkit 系）、看不出是什么服务端的也改发：flush 发错了服务器会被关掉，save-all 发错了只是要多等一会儿。
// 1.9 起、版本判断不了的（只看本地清单）照旧 save-all flush。
func hotSaveCommand(s Settings, dir string) (cmd string, plain bool) {
	if ge, ok := mcsrc.NewerOrEqualCached(s.MC, "1.9"); !ok || ge {
		return "save-all flush", false
	}
	if j, known := runningServerJar(dir, s.LaunchTarget); known && !j.craftBukkit {
		return "save-all flush", false // 原版、Forge 这类
	}
	return "save-all", true
}

// 不带 flush 的 save-all 只是把区块交给服务端的后台线程去写，确认语出来的时候可能还没写完：等世界里的 region 文件
// 连续 regionQuiet 这么久不再变（个数、大小、修改时间），最多等 regionQuietMax（都是变量：测试里改短）。
var (
	regionQuiet    = 2 * time.Second
	regionQuietMax = 60 * time.Second
	regionPoll     = 250 * time.Millisecond
)

// waitRegionQuiet 等这几个世界目录（相对 dir）里的 region 文件不再变；等到了返回 true，等满 regionQuietMax 还在变返回 false。
// region 文件夹读不出来（regionStamp 回了错误）就不等了，把错误交回去：看不到文件就没法知道写完了没有，等满也白等。
func waitRegionQuiet(dir string, worlds []string) (bool, error) {
	deadline := time.Now().Add(regionQuietMax)
	last, err := regionStamp(dir, worlds)
	if err != nil {
		return false, err
	}
	since := time.Now()
	for time.Now().Before(deadline) {
		time.Sleep(regionPoll)
		cur, err := regionStamp(dir, worlds)
		if err != nil {
			return false, err
		}
		if cur != last {
			last, since = cur, time.Now()
			continue
		}
		if time.Since(since) >= regionQuiet {
			return true, nil
		}
	}
	return false, nil
}

// regionStamp 世界目录里 region 文件（主世界、下界、末地三处）的个数、总大小和最晚的修改时间。
// 文件夹按名字逐个列出来再挑 .mca，不用 filepath.Glob：实例目录、世界名里的方括号会被它当成通配符（国内老服常叫
// 「[1.8.8]起床战争」），一个文件也找不到。没有这个文件夹的不算（没去过下界、末地）；别的读不出来回错误。
// 大小和时间逐个 os.Stat，不用目录列表里记的：服务端开着这些文件写，Windows 上目录列表里记的大小和时间会落后。
func regionStamp(dir string, worlds []string) ([3]int64, error) {
	var st [3]int64
	for _, w := range worlds {
		for _, sub := range []string{"region", filepath.Join("DIM-1", "region"), filepath.Join("DIM1", "region")} {
			rdir := filepath.Join(dir, w, sub)
			ents, err := os.ReadDir(rdir)
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			if err != nil {
				return st, err
			}
			for _, e := range ents {
				if e.IsDir() || !strings.HasSuffix(e.Name(), ".mca") {
					continue
				}
				fi, err := os.Stat(filepath.Join(rdir, e.Name()))
				if err != nil {
					continue
				}
				st[0]++
				st[1] += fi.Size()
				st[2] = max(st[2], fi.ModTime().UnixNano())
			}
		}
	}
	return st, nil
}

// savedLine 这一行是不是服务端保存完成的确认。1.13 起是「Saved the game」，更早的版本（1.12.2，以及接管来的 1.7、1.8）是「Saved the world」。
func savedLine(line string) bool {
	return strings.Contains(line, "Saved the game") || strings.Contains(line, "Saved the world")
}

// backupHook 测试用：世界目录开始压缩之前调用。
var backupHook func()

// backupNow 给备份文件起名用的时钟（测试里换成不走的）；backupNameTries 名字撞上已有的备份时最多等几毫秒。
var (
	backupNow       = time.Now
	backupNameTries = 500
)

// errBackupUnsettled 这次备份没做成，是因为服务器正在启动、停止，或者备份期间停止、重启过。
// 等它稳定下来再备份就行：定时备份据此等一等再试（见 execSchedule），手动备份照原样把这句话报给用户。
type errBackupUnsettled struct{ msg string }

func (e *errBackupUnsettled) Error() string { return e.msg }

// createBackup 同 CreateBackup；spare 非空时滚动清理放过这份备份。还原前的自动备份靠它保住待还原的源备份——
// 份数已满且要还原的正是最旧那份时，源备份本会在解压前被清理掉。
func (m *Manager) createBackup(name, label, spare string) (string, error) {
	i, err := m.Get(name)
	if err != nil {
		return "", err
	}
	lease, err := backupLease(name)
	if err != nil {
		return "", err
	}
	defer lease.Close()
	return m.createBackupWith(i, label, spare, lease)
}

// createBackupWith 调用方已经拿到备份文件夹所在的盘的写入名额（lease），并且已经登记或者占着位。
func (m *Manager) createBackupWith(i *Instance, label, spare string, lease *diskguard.Lease) (string, error) {
	name := i.Name
	i.backupMu.Lock()
	defer i.backupMu.Unlock()
	worlds, err := i.worldDirsStrict()
	if err != nil {
		return "", err
	}
	if len(worlds) == 0 {
		return "", fmt.Errorf("还没有世界。服务器可能还没启动过。")
	}
	dir := backupDirOf(name)
	// 名额是排队结束以后才到手的，到这里才暂停存档，避免另一项写盘让服务器长时间停留在 save-off。
	i.procMu.Lock()
	p, gen, state := i.proc, i.runGen, i.state
	i.procMu.Unlock()
	if state != "" && state != "stopped" && state != "running" {
		return "", &errBackupUnsettled{"服务器正在启动或停止，请稍后再备份"}
	}
	if state == "running" {
		if p == nil {
			return "", &errBackupUnsettled{"服务器进程状态已变化，请重试备份"}
		}
		i.Console.Append("[MineDeck] 开始热备份：暂停自动保存...")
		_, lines, unsubscribe := i.Console.Subscribe()
		defer unsubscribe()
		if err := writeLine(p, "save-off"); err != nil {
			return "", err
		}
		defer func() {
			i.procMu.Lock()
			same := i.proc == p && i.runGen == gen
			i.procMu.Unlock()
			if same && writeLine(p, "save-on") == nil {
				i.Console.Append("[MineDeck] 热备份操作结束，已恢复自动保存")
			}
		}()
		saveCmd, plain := hotSaveCommand(i.SettingsSnapshot(), i.Dir)
		if err := writeLine(p, saveCmd); err != nil {
			return "", err
		}
		timer := time.NewTimer(saveConfirmWait)
		defer timer.Stop()
		flushed := false
		for !flushed {
			select {
			case line, ok := <-lines:
				if !ok {
					return "", &errBackupUnsettled{"没有收到服务器保存完成的确认，这次备份已作废"}
				}
				flushed = savedLine(line)
			case <-timer.C:
				// 等不到确认不作废，照常备份，和一直以来一样：区块多的大服、慢的盘保存一次就可能超过这个时间，
				// 上一版在这里直接返回错误，这样的服务器只要开着，手动备份和定时备份就一份都拿不到
				// （2026-11-14 第三轮修复的复审，发现 3）。服务器中途重启的那种作废在下面的 verify 里，不受影响
				i.Console.Append("[MineDeck] 没有等到服务器保存完成的确认，照常备份（最后这一小段时间的改动可能没有进这份备份）")
				flushed = true
			}
		}
		if plain {
			waited := time.Now()
			switch quiet, err := waitRegionQuiet(i.Dir, worlds); {
			case err != nil:
				i.Console.Append(fmt.Sprintf("[MineDeck] 没能查看存档文件写完了没有（%v），照常备份（最后这一小段时间的改动可能没有进这份备份）", err))
			case quiet:
				i.Console.Append(fmt.Sprintf("[MineDeck] 1.9 以前的 Spigot、Paper 不能用 save-all flush，等存档文件写完才开始压缩（等了 %.1f 秒）",
					time.Since(waited).Seconds()))
			default:
				i.Console.Append(fmt.Sprintf("[MineDeck] 等了 %d 秒存档文件还在变，照常备份（最后这一小段时间的改动可能没有进这份备份）", int(regionQuietMax/time.Second)))
			}
		}
	}
	// 文件名里的第一个候选时间在压缩开始前取，避免大世界压了几分钟后文件名时间比开始备份晚一大截；
	// 发布时若这个名字已被占住，再在 zipDirsExclusive 里按当时的时钟重取。
	startedAt := backupNow()
	if backupHook != nil {
		backupHook()
	}
	// 在发布压缩包之前再核对进程代际；热备中重启不能把跨两次运行的内容当成完整备份。
	// 状态也要和开始时一样：热备压到一半有人点了停止，进程还没退出（代际没变）压缩就结束了的那种，
	// 后半截是服务器一边停服存盘一边压的，同样不算完整。
	verify := func() error {
		i.procMu.Lock()
		defer i.procMu.Unlock()
		// 空串和 stopped 是一回事（Status 也这么算）
		same := i.state == state || ((i.state == "" || i.state == "stopped") && (state == "" || state == "stopped"))
		if i.proc != p || i.runGen != gen || !same {
			return &errBackupUnsettled{"备份期间服务器停止或重新启动，这次备份已作废，请重新备份"}
		}
		return nil
	}
	fname, err := zipDirsExclusive(i.Dir, worlds, dir, label, startedAt, lease, verify)
	if err != nil {
		// 压到一半读文件出错，多半是服务器这时正在停服或重启：存盘时会写临时文件再改名，列出来的文件转眼就不在了。
		// 这种也按「服务器停止或重启过」报，定时备份会等它稳定下来再试；核对通过的才是真的读不了
		if verr := verify(); verr != nil {
			return "", verr
		}
		var dup *errBackupNameDup
		if errors.As(err, &dup) {
			return "", dup
		}
		return "", fmt.Errorf("压缩备份失败: %w", err)
	}
	m.pruneBackups(name, spare, fname)
	events.Publish("backup.done", map[string]any{"instance": name, "file": fname})
	return fname, nil
}

// RestoreBackup 还原备份（仅停止状态；还原前自动再备份一次当前世界）。
//
// 只换世界：从包里认出世界，放进现在的世界名下面，包里别的文件一概不解（见 planWorldRestore）。
// 整包解进服务器文件夹的话，把整个服务器文件夹打成的包一还原，server.properties、名单、模组都会回到打包的时候；
// 改过世界名的，世界又会落到旧名字下，服务器读不到。
func (m *Manager) RestoreBackup(name, file string) error {
	i, err := m.Get(name)
	if err != nil {
		return err
	}
	if i.Status() != "stopped" {
		return fmt.Errorf("请先停止服务器再还原备份")
	}
	if why := m.WorldBusy(name); why != "" {
		return errors.New(why)
	}
	// 还原要先删旧世界再解压：这期间占上位，不让别人启动服务器、也不让换地图同时进行
	release, err := m.BeginWorldChangeInstance(i, "还原备份")
	if err != nil {
		return err
	}
	defer release()
	copies, err := backupCopies(name, file)
	if err != nil {
		return err
	}
	src := copies[0]
	// 先按「看不了就停下」的读法定下现在的世界名和世界目录：包里的世界放到这个名字下面，这份清单决定下面删哪些文件夹
	level, err := LevelNameStrict(i.Dir)
	if err != nil {
		return fmt.Errorf("没有还原，什么都没动：%w", err)
	}
	worlds, err := worldDirsOf(i.Dir, level)
	if err != nil {
		return fmt.Errorf("没有还原，什么都没动：%w", err)
	}
	// 打开备份、认世界、查落点都排在「还原前自动」之前：不能还原的包什么都不动，也不多做一份备份
	// （份数满了的话，多做一份就会清掉一份最旧的）
	zr, err := zipguard.Open(src, zipguard.Default)
	if err != nil {
		wrapErr := fmt.Errorf("备份打不开，没有还原：%w", err)
		if errors.Is(err, zip.ErrFormat) || errors.Is(err, zip.ErrChecksum) || errors.Is(err, zip.ErrAlgorithm) || errors.Is(err, zipguard.ErrTooLarge) {
			return errhint.Wrap(wrapErr, "备份压缩包打不开或已损坏，请检查备份文件是否完整")
		}
		return wrapErr
	}
	defer zr.Close()
	names, err := restoreVolumeNames(i.Dir)
	if err != nil {
		return fmt.Errorf("备份还原目标文件夹不可用: %w", err)
	}
	world, err := planWorldRestore(zr.File, level, names)
	if err != nil {
		return err
	}
	// 先看世界文件夹本身，再逐条查落点。反过来的话，世界文件夹的位置上是个普通文件时，Mac 和 Linux 上解真实路径
	// 会先报「查不清实际在哪里」，盖住更准的「是一个文件」
	if err := checkWorldFolders(i.Dir, world.folders); err != nil {
		return err
	}
	if err := checkEntryPaths(world.entries, i.Dir); err != nil {
		return err
	}
	if names.checkOldWorld != nil {
		for _, d := range worlds {
			if err := names.checkOldWorld(filepath.Join(i.Dir, d)); err != nil {
				return fmt.Errorf("看不了服务器文件夹里的「%s」，没有还原：%w", d, err)
			}
		}
	}
	if len(worlds) > 0 {
		if _, err := m.createBackup(name, "还原前自动", filepath.Base(src)); err != nil {
			return fmt.Errorf("还原前自动备份失败，已中止: %w", err)
		}
	}
	// 空间租约必须先于删旧世界，盘已经快满时旧世界仍在；又必须排在自动备份之后：两边多半在同一个盘上，
	// 一个盘只有一个写入名额，先占着的话自动备份就等不到了
	lease, err := diskguard.Acquire(context.Background(), i.Dir, diskguard.Options{AllowUnknown: true})
	if err != nil {
		return err
	}
	defer lease.Close()
	for _, d := range worlds {
		if err := os.RemoveAll(filepath.Join(i.Dir, d)); err != nil {
			return fmt.Errorf("清理旧世界失败: %w", err)
		}
	}
	if err := unzipEntriesTo(world.entries, i.Dir, lease); err != nil {
		wrapErr := fmt.Errorf("解压备份失败: %w", err)
		if errors.Is(err, zip.ErrFormat) || errors.Is(err, zip.ErrChecksum) || errors.Is(err, zip.ErrAlgorithm) || errors.Is(err, io.ErrUnexpectedEOF) {
			return errhint.Wrap(wrapErr, "这份备份可能损坏或没写完整，请检查备份文件")
		}
		return wrapErr
	}
	i.Console.Append("[MineDeck] 世界已还原至备份 " + filepath.Base(file))
	if !strings.EqualFold(world.from, level) {
		i.Console.Append(fmt.Sprintf("[MineDeck] 备份里的世界是「%s」，已放进现在的世界「%s」", world.from, level))
	}
	if world.skipped > 0 {
		i.Console.Append(fmt.Sprintf("[MineDeck] 备份里另有 %d 个文件不属于世界，没有还原", world.skipped))
	}
	// 记下现在的世界是从哪份备份来的（R11）：详情页「世界与备份」页顶照着写，重开程序后仍在
	wf := &WorldFrom{Backup: filepath.Base(src), At: time.Now().Format("2006-01-02 15:04:05")}
	if t, label, ok := parseBackupName(wf.Backup); ok {
		wf.BackupTime, wf.Label = t.Format("2006-01-02 15:04:05"), label
	} else if st, err := os.Stat(src); err == nil {
		wf.BackupTime = st.ModTime().Format("2006-01-02 15:04:05")
	}
	m.setWorldFrom(i, wf)
	return nil
}

// DeleteBackup 删除一份备份（各备份根里的同名文件一并删，免得删完又从旧根冒出来）。
func (m *Manager) DeleteBackup(name, file string) error {
	if _, err := m.Get(name); err != nil {
		return err
	}
	copies, err := backupCopies(name, file)
	if err != nil {
		return err
	}
	for _, p := range copies {
		if err := os.Remove(p); err != nil && !os.IsNotExist(err) { // 两个根可能是同一目录的不同写法
			return err
		}
	}
	return nil
}

// pruneBackups 按保留份数滚动清理：与列表一致，跨全部已知备份根计数，超出的最旧备份不论在哪个根都删。
// 定时备份（见 isScheduledBackup）和别的备份分开算，谁也挤不掉谁：定时备份按 app.ScheduledBackupKeep 留，
// 别的（手动备份、「还原前自动」、自己放进来的 zip）按 app.BackupKeep 留。不管这次做的是哪种，两类都清一遍，
// 改小了哪个份数，下一次备份时就生效。
//
// spare 里的在哪一类里都不删，排在最新的那几份里时照样占一个名额（同以前）：待还原的源备份（见 createBackup），和这一次
// 刚做好的那份。列表按文件名排，刚做好的也可能排到份数以外：自己放进来的 zip 名字不是日期开头的总在前面，电脑时钟往回
// 拨过也会这样。只是不删它，不多删别的来顶数：宁可暂时多留一份，也不能因此去删用户自己放进来的 zip。
func (m *Manager) pruneBackups(name string, spare ...string) {
	if !app.CanPruneBackups() {
		return
	}
	list, err := m.ListBackups(name)
	if err != nil {
		return
	}
	var seen [2]int // 两类各数到了第几份（列表新的在前）：[0] 定时备份以外的，[1] 定时备份
	keep := [2]int{app.BackupKeep(), app.ScheduledBackupKeep()}
	for _, b := range list {
		k := 0
		if isScheduledBackup(b.File) {
			k = 1
		}
		seen[k]++
		if seen[k] <= keep[k] || slices.Contains(spare, b.File) {
			continue
		}
		copies, _ := backupCopies(name, b.File)
		for _, p := range copies {
			_ = os.Remove(p)
		}
	}
}

func sanitizeLabel(s string) string {
	s = strings.Map(func(r rune) rune {
		if strings.ContainsRune(`\/:*?"<>| `, r) {
			return '_'
		}
		return r
	}, s)
	if len([]rune(s)) > 20 {
		s = string([]rune(s)[:20])
	}
	return s
}

// waitConsole 等待控制台出现指定子串（热备时等待 "Saved the game"）。
func (i *Instance) waitConsole(substr string, timeout time.Duration) bool {
	_, ch, cancel := i.Console.Subscribe()
	defer cancel()
	deadline := time.After(timeout)
	for {
		select {
		case line := <-ch:
			if strings.Contains(line, substr) {
				return true
			}
		case <-deadline:
			return false
		}
	}
}

type errBackupNameDup struct{ fname string }

func (e *errBackupNameDup) Error() string {
	return fmt.Sprintf("备份文件的名字和已有的一份撞上了（%s），这次没有备份，请再试一次", e.fname)
}

// zipDirs 将 baseDir 下的若干子目录打包为 zip（跳过 session.lock）。
func zipDirs(baseDir string, dirs []string, dest string) error {
	lease, err := diskguard.Acquire(context.Background(), filepath.Dir(dest), diskguard.Options{AllowUnknown: true})
	if err != nil {
		return err
	}
	defer lease.Close()
	return zipDirsWith(baseDir, dirs, dest, lease, nil)
}

func formatBackupName(t time.Time, label string) string {
	base := t.Format("20060102-150405.000000000")
	if label != "" {
		base += "-" + sanitizeLabel(label)
	}
	return base + ".zip"
}

// zipDirsExclusive 先把世界压缩进临时文件并过完 verify，再用 atomicfile.PublishNew 只在目标不存在时一步发布上去：
// 不在备份文件夹里预先建 0 字节占位 .zip（避免 Windows 上杀毒或资源管理器打开占位导致替换拒绝访问），
// 同一进程同跳时钟、预先存在的同名文件，或跨进程在压缩期间同时备份同一台服时，都不会盖掉已有的备份。
func zipDirsExclusive(baseDir string, dirs []string, outDir, label string, startedAt time.Time, lease *diskguard.Lease, verify func() error) (string, error) {
	tmp, err := writeBackupTemp(baseDir, dirs, outDir, lease, verify)
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp)
	for tries := 0; ; tries++ {
		ts := startedAt
		if tries > 0 {
			ts = backupNow()
		}
		fname := formatBackupName(ts, label)
		dest := filepath.Join(outDir, fname)
		err := atomicfile.PublishNew(tmp, dest)
		if err == nil {
			return fname, nil
		}
		if !errors.Is(err, fs.ErrExist) {
			return "", err
		}
		if tries >= backupNameTries {
			return "", &errBackupNameDup{fname: fname}
		}
		time.Sleep(time.Millisecond)
	}
}

func zipDirsWith(baseDir string, dirs []string, dest string, lease *diskguard.Lease, verify func() error) error {
	tmp, err := writeBackupTemp(baseDir, dirs, filepath.Dir(dest), lease, verify)
	if err != nil {
		return err
	}
	defer os.Remove(tmp)
	return atomicfile.Replace(tmp, dest)
}

func writeBackupTemp(baseDir string, dirs []string, outDir string, lease *diskguard.Lease, verify func() error) (string, error) {
	f, err := os.CreateTemp(outDir, ".minedeck-backup-*.tmp")
	if err != nil {
		return "", err
	}
	tmp := f.Name()
	ok := false
	defer func() {
		if !ok {
			_ = os.Remove(tmp)
		}
	}()
	zw := zip.NewWriter(lease.Writer(f))
	var werr error
	for _, d := range dirs {
		root := filepath.Join(baseDir, d)
		werr = filepath.Walk(root, func(p string, info os.FileInfo, err error) error {
			if err != nil {
				return err
			}
			if info.IsDir() || info.Name() == "session.lock" {
				return nil
			}
			rel, err := filepath.Rel(baseDir, p)
			if err != nil {
				return err
			}
			w, err := zw.Create(filepath.ToSlash(rel))
			if err != nil {
				return err
			}
			r, err := os.Open(p)
			if err != nil {
				return err
			}
			_, cerr := io.Copy(w, r)
			r.Close()
			return cerr
		})
		if werr != nil {
			break
		}
	}
	if cerr := zw.Close(); werr == nil {
		werr = cerr
	}
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	if werr != nil {
		return "", werr
	}
	if verify != nil {
		if err := verify(); err != nil {
			return "", err
		}
	}
	ok = true
	return tmp, nil
}

// unzipTo 解压 zip 至目录（zip-slip 防护）。
func unzipTo(src, destDir string) error {
	zr, err := zipguard.Open(src, zipguard.Default)
	if err != nil {
		return err
	}
	defer zr.Close()
	lease, err := diskguard.Acquire(context.Background(), destDir, diskguard.Options{AllowUnknown: true})
	if err != nil {
		return err
	}
	defer lease.Close()
	if err := checkBackupPaths(zr.File, destDir); err != nil {
		return err
	}
	return unzipReaderTo(zr.Reader, destDir, lease)
}

// restoreEntry 要从备份里解出来的一项，和它落到服务器文件夹里的位置（斜杠分隔的相对路径）。
type restoreEntry struct {
	f    *zip.File
	name string
	dir  bool // 文件夹：建出来就行
	// checkSelf 落点本身也不能是链接（见 checkBackupTargetPath）
	checkSelf bool
}

// wholePack 整个包原样解：每一项落到它在包里的路径，反斜杠按分隔符算。
func wholePack(files []*zip.File) []restoreEntry {
	out := make([]restoreEntry, len(files))
	for k, f := range files {
		out[k] = restoreEntry{f: f, name: strings.ReplaceAll(f.Name, "\\", "/"), dir: f.FileInfo().IsDir()}
	}
	return out
}

func checkBackupPaths(files []*zip.File, destDir string) error {
	return checkEntryPaths(wholePack(files), destDir)
}

// checkEntryPaths 逐条查落点（见 checkBackupTargetPath），有一条不行就报错。只看不写。
func checkEntryPaths(ents []restoreEntry, destDir string) error {
	cleanDest := filepath.Clean(destDir)
	realDest, err := RealPathStrict(cleanDest)
	if err != nil {
		return fmt.Errorf("备份还原目标文件夹不可用: %w", err)
	}
	for _, e := range ents {
		if _, err := checkBackupTargetPath(cleanDest, realDest, e); err != nil {
			return err
		}
	}
	return nil
}

// checkBackupTargetPath 校验备份条目不会借由 ..、符号链接或目录联接落到 destDir 之外（A12）。
func checkBackupTargetPath(cleanDest, realDest string, e restoreEntry) (string, error) {
	if e.f.Mode()&fs.ModeSymlink != 0 {
		return "", fmt.Errorf("备份内含符号链接: %s", e.f.Name)
	}
	// 反斜杠不在这里换成斜杠，包里的路径在前面已经换过（packPath、wholePack）：还原世界时 e.name 开头是现在的世界名，
	// Linux、Mac 上世界名里可以有反斜杠，换掉的话就和删旧世界时用的不是同一个文件夹了
	rel := filepath.FromSlash(e.name)
	target := filepath.Join(cleanDest, rel)
	if target == cleanDest || !strings.HasPrefix(target, cleanDest+string(os.PathSeparator)) {
		return "", fmt.Errorf("备份内含非法路径: %s", e.f.Name)
	}
	// 从上一级文件夹查起，逐级看已存在的部分是不是符号链接、目录联接。不查目标本身：OneDrive 这类云同步的文件
	// 在 Go 里可能也只报 ModeIrregular，和联接分不开，查它会让现有的世界文件挡住整次还原；目标本身指到外面的，
	// 由下面的 RealPathStrict + InsideReal 拦住。
	// 还原世界时的文件夹（checkSelf）从目标本身查起：解的时候对它只建不删，目标本身是链接的话会被当成已经建好了，
	// 原样留在还原出来的世界里。文件夹没有上面说的误报，云同步的真文件夹不算链接（见 linkmode.IsLink）。
	cur := filepath.Dir(target)
	if e.checkSelf {
		cur = target
	}
	for cur != cleanDest {
		if st, err := os.Lstat(cur); err == nil {
			if linkmode.IsLink(st.Mode()) {
				rel, _ := filepath.Rel(cleanDest, cur)
				return "", fmt.Errorf("服务器文件夹里的「%s」是指向别处的链接，没有还原", filepath.ToSlash(rel))
			}
		} else if !errors.Is(err, fs.ErrNotExist) {
			return "", fmt.Errorf("检查备份落点失败: %s（%w）", e.name, err)
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		cur = parent
	}
	realTarget, err := RealPathStrict(target)
	if err != nil || !InsideReal(realDest, realTarget) {
		// 上面几级都不是链接，走到这里多半是服务器文件夹里已有的目标本身指到了外面
		rel, _ := filepath.Rel(cleanDest, target)
		return "", fmt.Errorf("服务器文件夹里的「%s」指到了服务器文件夹外面，或者查不清实际在哪里，没有还原", filepath.ToSlash(rel))
	}
	return target, nil
}

func unzipReaderTo(zr *zip.Reader, destDir string, lease *diskguard.Lease) error {
	return unzipEntriesTo(wholePack(zr.File), destDir, lease)
}

// unzipEntriesTo 把 ents 里的每一项解到它的落点；落点在写之前再查一遍。空文件夹也建出来。
func unzipEntriesTo(ents []restoreEntry, destDir string, lease *diskguard.Lease) error {
	cleanDest := filepath.Clean(destDir)
	realDest, err := RealPathStrict(cleanDest)
	if err != nil {
		return fmt.Errorf("备份还原目标文件夹不可用: %w", err)
	}
	for _, e := range ents {
		if lease != nil {
			if err := lease.Check(0); err != nil {
				return err
			}
		}
		target, err := checkBackupTargetPath(cleanDest, realDest, e)
		if err != nil {
			return err
		}
		if e.dir {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		rc, err := e.f.Open()
		if err != nil {
			return err
		}
		w, err := openInPlaceNoHardlink(target, 0o644)
		if err != nil {
			rc.Close()
			return err
		}
		var dst io.Writer = w
		if lease != nil {
			dst = lease.Writer(w)
		}
		_, cerr := io.Copy(dst, rc)
		rc.Close()
		if werr := w.Close(); cerr == nil {
			cerr = werr
		}
		if cerr != nil {
			return cerr
		}
	}
	return nil
}
