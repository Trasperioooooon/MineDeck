package inst

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"minedeck/internal/app"
	"minedeck/internal/diskguard"
	"minedeck/internal/java"
	"minedeck/internal/linkmode"
	"minedeck/internal/mcsrc"
	"minedeck/internal/tasks"
)

const adoptCopyHeadroom int64 = 512 << 20 // 复制接管额外预留 512 MB 磁盘空间

var adoptCopySteps = []string{"复制服务器文件", "检查服务器文件夹", "准备 Java 运行时", "登记到 MineDeck"}

// detectMCSMNickname A3：接管 MCSManager 的 InstanceData/<id> 目录时，
// 读取同级 InstanceConfig/<id>.json 里的 nickname 作为建议服务器名。
func detectMCSMNickname(dir string) string {
	clean := filepath.Clean(dir)
	parent := filepath.Dir(clean)
	if !strings.EqualFold(filepath.Base(parent), "InstanceData") {
		return ""
	}
	id := filepath.Base(clean)
	if id == "" || id == "." || id == string(os.PathSeparator) {
		return ""
	}
	cfgPath := filepath.Join(filepath.Dir(parent), "InstanceConfig", id+".json")
	raw, err := readCapped(cfgPath, 512<<10)
	if err != nil {
		return ""
	}
	var doc struct {
		Nickname string `json:"nickname"`
		Config   struct {
			Nickname string `json:"nickname"`
		} `json:"config"`
	}
	if json.Unmarshal(raw, &doc) != nil {
		return ""
	}
	if s := strings.TrimSpace(doc.Nickname); s != "" {
		return s
	}
	return strings.TrimSpace(doc.Config.Nickname)
}

// scanAdoptWorlds 扫描待接管目录里的世界文件夹（含 level-name 与顶层带 level.dat 的目录）。
func scanAdoptWorlds(dir, levelName string) []AdoptWorldItem {
	seen := map[string]bool{}
	var out []AdoptWorldItem
	add := func(rel, folderPath string) {
		key := strings.ToLower(filepath.ToSlash(rel))
		if seen[key] {
			return
		}
		if !regularFile(filepath.Join(folderPath, "level.dat")) {
			return
		}
		seen[key] = true
		out = append(out, AdoptWorldItem{
			Name:      filepath.Base(folderPath),
			Folder:    filepath.ToSlash(rel),
			SizeBytes: measureDirBytesCapped(folderPath, 50_000),
		})
	}
	if levelName != "" {
		wp := filepath.Join(dir, filepath.FromSlash(levelName))
		if wp != dir && within(wp, dir) {
			add(levelName, wp)
		}
	}
	for _, e := range listDir(dir, 500) {
		if !e.IsDir() {
			continue
		}
		sub := filepath.Join(dir, e.Name())
		add(e.Name(), sub)
		if len(out) >= 12 {
			break
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		return out[i].Folder < out[j].Folder
	})
	return out
}

func measureDirBytes(dir string) int64 {
	return measureDirBytesCapped(dir, 200_000)
}

func measureDirBytesCapped(dir string, limit int) int64 {
	var total int64
	seen := 0
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if seen++; seen > limit {
			return filepath.SkipAll
		}
		if d.Type()&os.ModeSymlink != 0 || linkmode.IsLink(d.Type()) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.IsDir() {
			if info, ierr := d.Info(); ierr == nil && info.Mode().IsRegular() {
				total += info.Size()
			}
		}
		return nil
	})
	return total
}

func diskDriveLabel(root string) string {
	abs, err := filepath.Abs(root)
	if err != nil {
		abs = root
	}
	if runtime.GOOS == "windows" {
		if vol := filepath.VolumeName(abs); vol != "" {
			return strings.ToUpper(vol)
		}
	}
	return "/"
}

func existingAncestor(p string) string {
	cur := filepath.Clean(p)
	for {
		if st, err := os.Stat(cur); err == nil && st.IsDir() {
			return cur
		}
		next := filepath.Dir(cur)
		if next == cur {
			return cur
		}
		cur = next
	}
}

// fillAdoptDiskInfo B3-14：补充文件夹体积、目标盘剩余空间、盘符与是否足够复制。
func fillAdoptDiskInfo(sc *AdoptScan, destRoot string) {
	sc.DirBytes = measureDirBytes(sc.Dir)
	target := strings.TrimSpace(destRoot)
	if target == "" {
		target = app.ServersRoot()
	}
	target = filepath.Clean(target)
	sc.DiskDrive = diskDriveLabel(target)
	probe := existingAncestor(target)
	if free, err := diskguard.Free(probe); err == nil {
		sc.DiskFreeBytes = free
		sc.CanCopy = free >= sc.DirBytes+adoptCopyHeadroom
	}
}

// allocateAdoptCopyDir 为复制接管分配唯一目标目录（位于 req.Root 或默认 ServersRoot 下），并校验不与源目录重叠。
func allocateAdoptCopyDir(name, root, srcDir string) (string, error) {
	baseRoot := strings.TrimSpace(root)
	if baseRoot == "" {
		baseRoot = app.ServersRoot()
	}
	baseRoot = filepath.Clean(baseRoot)
	if err := os.MkdirAll(baseRoot, 0o755); err != nil {
		return "", withReadOnlyFSSandboxDetail(fmt.Errorf("存放文件夹不可用：%w", err))
	}
	slug := slugify(name)
	dest := filepath.Join(baseRoot, slug)
	for n := 2; ; n++ {
		if _, err := os.Stat(dest); os.IsNotExist(err) {
			break
		}
		if n > 999 {
			return "", fmt.Errorf("无法为复制接管的服务器分配文件夹（同名文件夹过多）")
		}
		dest = filepath.Join(baseRoot, fmt.Sprintf("%s-%d", slug, n))
	}
	realSrc := realPath(srcDir)
	realDest := realPath(dest)
	if sameDir(realSrc, realDest) || within(realDest, realSrc) || within(realSrc, realDest) {
		return "", fmt.Errorf("复制目标文件夹不能与原服务器文件夹重叠，请更换存放路径")
	}
	return dest, nil
}

// copyDirForAdopt B3-15：把源服务器目录完整复制到目标目录，跳过符号链接/联接与临时锁文件，支持取消和字节进度。
func copyDirForAdopt(ctx context.Context, srcDir, destDir string, totalBytes int64, lease *diskguard.Lease, onProg func(done, total int64)) error {
	var copied int64
	buf := make([]byte, 256*1024)
	return filepath.WalkDir(srcDir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		rel, err := filepath.Rel(srcDir, p)
		if err != nil {
			return err
		}
		if rel == "." {
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 || linkmode.IsLink(d.Type()) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		base := d.Name()
		// 跳过 MineDeck 内部创建记号、未写完临时文件与单人/服务端运行锁
		if base == CreatingMarker || base == "instance.json.tmp" || strings.EqualFold(base, "session.lock") {
			return nil
		}
		target := filepath.Join(destDir, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return nil
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		in, err := os.Open(p)
		if err != nil {
			return fmt.Errorf("读取源文件 %s 失败：%w", rel, err)
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
		if err != nil {
			in.Close()
			return fmt.Errorf("写入目标文件 %s 失败：%w", rel, err)
		}
		for {
			if cerr := ctx.Err(); cerr != nil {
				out.Close()
				in.Close()
				return cerr
			}
			n, rerr := in.Read(buf)
			if n > 0 {
				if lease != nil {
					if lerr := lease.Check(int64(n)); lerr != nil {
						out.Close()
						in.Close()
						return lerr
					}
				}
				if _, werr := out.Write(buf[:n]); werr != nil {
					out.Close()
					in.Close()
					return fmt.Errorf("写入目标文件 %s 失败：%w", rel, werr)
				}
				copied += int64(n)
				if onProg != nil {
					onProg(copied, totalBytes)
				}
			}
			if rerr == io.EOF {
				break
			}
			if rerr != nil {
				out.Close()
				in.Close()
				return fmt.Errorf("读取源文件 %s 失败：%w", rel, rerr)
			}
		}
		if err := out.Close(); err != nil {
			in.Close()
			return err
		}
		return in.Close()
	})
}

func (m *Manager) runAdoptCopy(ctx context.Context, t *tasks.Task, req AdoptReq, sc *AdoptScan, destDir string) error {
	parent := ctx
	ctx, cancel := context.WithTimeout(parent, 60*time.Minute)
	defer cancel()
	kind := mcsrc.KindOf(req.Core)

	// ---- 步骤 0：复制服务器文件 ----
	t.StartStep(0)
	t.Logf("原文件夹：%s", req.Dir)
	t.Logf("复制目标：%s", destDir)
	if err := MkdirCreating(destDir, req.Name); err != nil {
		return withReadOnlyFSSandboxDetail(err)
	}
	totalBytes := sc.DirBytes
	if totalBytes <= 0 {
		totalBytes = measureDirBytes(req.Dir)
	}
	lease, err := diskguard.Acquire(ctx, destDir, diskguard.Options{
		Need:         totalBytes,
		Reserve:      adoptCopyHeadroom,
		AllowUnknown: true,
	})
	if err != nil {
		return err
	}
	copyErr := copyDirForAdopt(ctx, req.Dir, destDir, totalBytes, lease, t.ProgressFn("复制服务器文件"))
	lease.Close()
	if copyErr != nil {
		return withReadOnlyFSSandboxDetail(copyErr)
	}
	t.Logf("服务器文件复制完成（原文件夹未作任何修改）")

	// ---- 步骤 1：检查服务器文件夹 ----
	t.StartStep(1)
	t.Logf("启动方式：%s", strings.TrimPrefix(strings.TrimPrefix(req.LaunchTarget, "jar:"), "args:"))
	known := false
	if kind != mcsrc.KindProxy {
		var kerr error
		if known, kerr = mcsrc.KnownVersion(ctx, req.MC); kerr != nil {
			t.Logf("没拿到 Minecraft 版本清单（%v），按版本自动判断的事先跳过", kerr)
		}
	}
	major := req.JavaMajor
	switch {
	case major != 0:
		t.Logf("按你选的用 Java %d", major)
	case kind == mcsrc.KindProxy:
		var err error
		if major, err = mcsrc.ProxyJava(ctx, req.Core, req.MC, t.Logf); err != nil {
			return err
		}
	default:
		if known {
			if meta, merr := mcsrc.GetVersionMeta(ctx, req.MC); merr == nil {
				major = meta.JavaMajor
				t.Logf("MC %s 需要 Java %d（来自官方元数据）", req.MC, major)
			}
		}
		if major == 0 {
			for _, c := range sc.Targets {
				if c.Target == req.LaunchTarget && c.MC == req.MC && c.JavaMajor > 0 {
					major = c.JavaMajor
					t.Logf("服务端自己写明需要 Java %d", major)
				}
			}
		}
	}
	if major < 8 {
		return fmt.Errorf("没法按版本「%s」自动选 Java（官方清单里没有这个版本，或者现在连不上网）。请返回上一步，在「Java」里手动选一个版本再试", req.MC)
	}

	// ---- 步骤 2：准备 Java 运行时 ----
	t.StartStep(2)
	javaPath := req.JavaPath
	if javaPath != "" {
		if err := checkChosenJava(javaPath, major); err != nil {
			return err
		}
	} else {
		var jerr error
		if javaPath, jerr = java.Resolve(ctx, major, t.Logf, t.ProgressFn(fmt.Sprintf("下载 Java %d", major))); jerr != nil {
			return jerr
		}
	}
	t.Logf("Java 就绪: %s", javaPath)

	// ---- 步骤 3：登记到 MineDeck ----
	t.StartStep(3)
	if _, err := os.Stat(filepath.Join(destDir, launchFile(req.LaunchTarget))); err != nil {
		return fmt.Errorf("复制后的启动文件不见了：%s", launchFile(req.LaunchTarget))
	}
	isArgs := strings.HasPrefix(req.LaunchTarget, "args:")
	foreign := true // 核心是从原来的文件夹复制来的，不是 MineDeck 装的（重新安装核心时多一句提醒，见 CoreForeignOf）
	inst := &Instance{
		Settings: Settings{
			Name: req.Name, Core: req.Core, MC: req.MC, Build: req.Build,
			JavaMajor: major, JavaPath: javaPath,
			XmxMB: req.XmxMB, XmsMB: min(1024, req.XmxMB),
			LaunchTarget: req.LaunchTarget,
			CreatedAt:    time.Now(),
			Adopted:      false, // 副本由 MineDeck 托管，原文件夹保持独立不动
			LanBroadcast: cloneBoolPtr(req.LanBroadcast),
			CoreForeign:  &foreign,
		},
		Dir: destDir, Console: newConsole(),
	}
	if p := sc.prev; p != nil {
		inst.ExtraJVM = append([]string{}, p.ExtraJVM...)
		inst.Policies, inst.ConsoleEncoding = p.Policies, p.ConsoleEncoding
		inst.Policies.AutoStart = false // 复制出来的是另一台：原来那台要是也在列表里，两台一起随 MineDeck 启动会抢端口（#47）
		if !p.CreatedAt.IsZero() {
			inst.CreatedAt = p.CreatedAt
		}
		if inst.LanBroadcast == nil && p.LanBroadcast != nil {
			inst.LanBroadcast = cloneBoolPtr(p.LanBroadcast)
		}
		if v := prevCoreForeign(p, req.Core, req.LaunchTarget); v != nil { // 以前管过、核心没换：照原来算
			inst.CoreForeign = v
		}
	}
	if isArgs {
		_, extra, _ := readUserJVMArgs(filepath.Join(destDir, "user_jvm_args.txt"))
		had := len(inst.ExtraJVM)
		inst.ExtraJVM = mergeArgs(inst.ExtraJVM, extra)
		if added := len(inst.ExtraJVM) - had; added > 0 {
			t.Logf("user_jvm_args.txt 里的 %d 个 JVM 参数已带到「自定义 JVM 参数」", added)
		}
	}
	if req.Port > 0 && req.Port != propsPort(destDir) && kind != mcsrc.KindProxy {
		old := propsPort(destDir)
		if err := ForceProp(filepath.Join(destDir, "server.properties"), "server-port", strconv.Itoa(req.Port)); err != nil {
			return fmt.Errorf("没能改 server.properties 里的端口：%w", err)
		}
		t.Logf("server.properties 里的端口从 %d 改成了 %d", old, req.Port)
	}
	if strings.TrimSpace(req.Icon) != "" {
		if pngBytes, err := DecodeServerIcon(req.Icon); err != nil {
			return err
		} else if len(pngBytes) > 0 {
			if err := writeFileNoHardlink(filepath.Join(destDir, "server-icon.png"), pngBytes, 0o644); err != nil {
				return fmt.Errorf("写入服务器图标失败：%w", err)
			}
			t.Logf("已写入服务器图标（server-icon.png）")
		}
	}
	if err := parent.Err(); err != nil {
		return err
	}
	if !t.BeginCommit() {
		return context.Canceled
	}
	if err := m.writeAdoptFiles(ctx, t, inst, req, kind, known); err != nil {
		return err
	}
	_ = os.Remove(filepath.Join(destDir, settingsBackup))
	if err := markCreated(destDir); err != nil {
		t.Logf("服务器已复制并登记。创建记号没能去掉（%v），不影响使用", err)
	}
	inst.initPendingCount()
	m.mu.Lock()
	m.insts[req.Name] = inst
	m.mu.Unlock()
	t.Logf("接管完成 ✔ 已将服务器复制到 MineDeck 目录管理，原来的文件夹原封不动（两边是互不相干的两台服务器）")
	return nil
}
