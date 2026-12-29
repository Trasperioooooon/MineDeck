package inst

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"minedeck/internal/app"
	"minedeck/internal/errhint"
	"minedeck/internal/java"
	"minedeck/internal/launch"
	"minedeck/internal/mcsrc"
	"minedeck/internal/serverprops"
	"minedeck/internal/tasks"
)

// 接管已有的服务器：把用户自己以前开的服务器文件夹就地登记成实例，交给 MineDeck 启停和管理。
//
// 不搬文件、不改存档和配置。往文件夹里写的只有：
//   - instance.json：MineDeck 自己的记录
//   - run.bat：按这里的设置生成的启动脚本。原来有 run.bat 的，先另存为 run.before-minedeck.bat
//   - user_jvm_args.txt（只有 Forge / NeoForge）：内存由 MineDeck 管，原来的另存为 user_jvm_args.before-minedeck.txt，
//     里面别的 JVM 参数带到自定义 JVM 参数里
//   - eula.txt：原来没同意过、这次用户勾了同意时才写
//   - log4j2_112-116.xml、log4j2_17-111.xml：1.12 ~ 1.16.5、1.7 ~ 1.11.2 的 log4shell 缓解配置，和新建时一样；
//     Spigot、老构建的 Paper 这类 CraftBukkit 系服务端写的是 MineDeck 自带的 log4j2_112-116_craftbukkit.xml、log4j2_17-111_craftbukkit.xml
//   - server.properties 的 server-port：只在请求里的端口和文件里的不一样时改这一项（原来的端口和 MineDeck 里别的服务器撞了，
//     界面默认换了一个，可用性走查 R08），别的项的值不变（存回去时非 ASCII 的字照 MineDeck 保存设置的一贯做法写成 \uXXXX）
//
// 接管失败不删任何东西（这个文件夹是用户的，不是半成品），并且把这次动过的那几个文件恢复原样：
// 失败之后文件夹和接管之前一模一样。

// AdoptReq 接管请求。除了 Dir，其余是识别结果经用户确认、修改之后的值。
type AdoptReq struct {
	Dir          string     `json:"dir"`
	Name         string     `json:"name"`
	Core         mcsrc.Core `json:"core"`
	MC           string     `json:"mc"`
	Build        string     `json:"build"`
	LaunchTarget string     `json:"launchTarget"` // 必须是识别出来的候选之一
	XmxMB        int        `json:"xmxMb"`
	JavaMajor    int        `json:"javaMajor"` // 0 = 按 Minecraft 版本自动选
	JavaPath     string     `json:"javaPath"`  // 指定用哪一个 java.exe（调用方保证是已知的 Java）；空 = 本机找，没有就下载
	EULA         bool       `json:"eula"`
	// Port 端口（可用性走查 R08）：0 或者和 server.properties 里现在的一样就不动；不一样就把 server-port 改成它
	//（原来的端口和 MineDeck 里别的服务器撞了，界面默认换了一个）。代理端不看：它的端口在自己的配置文件里
	Port         int    `json:"port"`
	LanBroadcast *bool  `json:"lanBroadcast,omitempty"`
	Place        string `json:"place,omitempty"` // "" | "inplace"（原地接管，同不传）| "copy"（复制到 MineDeck 目录接管，B3-15）
	Root         string `json:"root,omitempty"`  // place == "copy" 时的目标存放根目录（空=全局默认）
	Icon         string `json:"icon,omitempty"`  // 可选 64×64 PNG 图标（覆盖 server-icon.png，B3-02）
	Trusted      *bool  `json:"-"`               // nil 或 *Trusted==true 表示本机受信调用；false 表示非本机（如远程管理）不可信目录接管
}

func (r AdoptReq) isTrusted() bool {
	return r.Trusted == nil || *r.Trusted
}

var adoptSteps = []string{"检查服务器文件夹", "准备 Java 运行时", "登记到 MineDeck"}

const (
	runBatBackup  = "run.before-minedeck.bat"
	runShBackup   = "run.before-minedeck.sh"
	jvmArgsBackup = "user_jvm_args.before-minedeck.txt"
)

func runScriptBackup() string {
	return runScriptBackupForOS(runtime.GOOS)
}

func runScriptBackupForOS(goos string) string {
	if goos == "linux" || goos == "darwin" {
		return runShBackup
	}
	return runBatBackup
}

// ScanAdopt 识别一个已有的服务器文件夹（只读），给界面预填。
func (m *Manager) ScanAdopt(dir string) (*AdoptScan, error) {
	return m.ScanAdoptWithRoot(dir, "")
}

// ScanAdoptWithRoot 识别已有的服务器文件夹并核对目标存放根所在盘的剩余空间（B3-14）。
func (m *Manager) ScanAdoptWithRoot(dir, destRoot string) (*AdoptScan, error) {
	return m.ScanAdoptWithRootTrusted(dir, destRoot, true)
}

// ScanAdoptWithRootTrusted 同 ScanAdoptWithRoot；当 trusted 为假（非本机远程接管）时，
// 对预填的自定义 JVM 参数执行安全白名单过滤，并在 Notes 中列出未带入的危险参数与旧定时任务策略。
func (m *Manager) ScanAdoptWithRootTrusted(dir, destRoot string, trusted bool) (*AdoptScan, error) {
	dir, err := m.checkAdoptDir(dir)
	if err != nil {
		return nil, err
	}
	sc, err := scanServerDir(dir)
	if err != nil {
		return nil, err
	}
	if !trusted {
		sanitizeUntrustedAdoptScan(sc)
	}
	sc.Name = m.freeName(sc.Name)
	fillAdoptDiskInfo(sc, destRoot)
	return sc, nil
}

func sanitizeUntrustedAdoptScan(sc *AdoptScan) {
	if sc == nil {
		return
	}
	if len(sc.ExtraJVM) > 0 {
		var nonLog4j []string
		for _, a := range sc.ExtraJVM {
			if !IsLog4jFlag(a) {
				nonLog4j = append(nonLog4j, a)
			}
		}
		sj := filterScriptJVM(nonLog4j)
		sc.ExtraJVM = sj.carried
		if len(sj.dropped) > 0 {
			names := make([]string, 0, len(sj.dropped))
			for _, d := range sj.dropped {
				names = append(names, fmt.Sprintf("%s（%s）", clipArg(d.arg), d.why))
			}
			sc.Notes = append(sc.Notes, fmt.Sprintf("出于远程接管安全限制，目录中 %d 个高危或不受支持的 JVM 参数不会自动带入：%s",
				len(names), tasks.ShortNames(names, 12)))
		}
	}
	if sc.prev != nil && (len(sc.prev.Policies.Schedules) > 0 || sc.prev.Policies.CrashRestart) {
		sc.Notes = append(sc.Notes, fmt.Sprintf("目录中原有的定时任务（%d 条）和崩溃自动重启设置不会在远程接管时自动带入，接管后可按需在设置中重新添加",
			len(sc.prev.Policies.Schedules)))
	}
}

func applyAdoptedPrevAndArgs(t *tasks.Task, inst *Instance, sc *AdoptScan, req AdoptReq, dir string, isArgs, isCopy bool) {
	trusted := req.isTrusted()
	if p := sc.prev; p != nil {
		inst.ConsoleEncoding = p.ConsoleEncoding
		if !p.CreatedAt.IsZero() {
			inst.CreatedAt = p.CreatedAt
		}
		if inst.LanBroadcast == nil && p.LanBroadcast != nil {
			inst.LanBroadcast = cloneBoolPtr(p.LanBroadcast)
		}
		if v := prevCoreForeign(p, req.Core, req.LaunchTarget); !isCopy || v != nil {
			inst.CoreForeign = v
		}
		if !isCopy { // 原位置接管还是同一台：关过的 MCDR 提示照旧不出（复制出来的是另一台，不带）
			inst.MCDRNoticeDismissed = p.MCDRNoticeDismissed
		}
		if trusted {
			inst.ExtraJVM = append([]string{}, p.ExtraJVM...)
			inst.Policies = p.Policies
			if isCopy {
				inst.Policies.AutoStart = false
			}
		} else {
			var nonLog4j []string
			for _, a := range p.ExtraJVM {
				if !IsLog4jFlag(a) {
					nonLog4j = append(nonLog4j, a)
				}
			}
			sj := filterScriptJVM(nonLog4j)
			inst.ExtraJVM = append([]string{}, sj.carried...)
			if len(sj.dropped) > 0 {
				names := make([]string, 0, len(sj.dropped))
				for _, d := range sj.dropped {
					names = append(names, fmt.Sprintf("%s（%s）", clipArg(d.arg), d.why))
				}
				t.Logf("远程接管已过滤旧 instance.json 中的 %d 个高危或不受支持 JVM 参数：%s", len(names), tasks.ShortNames(names, 12))
			}
			if n := len(p.Policies.Schedules); n > 0 || p.Policies.CrashRestart {
				t.Logf("远程接管未带入原有的定时任务（%d 条）与崩溃自动重启设置，需要时请在设置中重新添加", n)
			}
		}
	}
	if isArgs {
		_, extra, _ := readUserJVMArgs(filepath.Join(dir, "user_jvm_args.txt"))
		if !trusted && len(extra) > 0 {
			sj := filterScriptJVM(extra)
			if len(sj.dropped) > 0 {
				names := make([]string, 0, len(sj.dropped))
				for _, d := range sj.dropped {
					names = append(names, fmt.Sprintf("%s（%s）", clipArg(d.arg), d.why))
				}
				t.Logf("远程接管已过滤 user_jvm_args.txt 中的 %d 个高危或不受支持 JVM 参数：%s", len(names), tasks.ShortNames(names, 12))
			}
			extra = sj.carried
		}
		had := len(inst.ExtraJVM)
		inst.ExtraJVM = mergeArgs(inst.ExtraJVM, extra)
		if added := len(inst.ExtraJVM) - had; added > 0 {
			t.Logf("user_jvm_args.txt 里的 %d 个 JVM 参数已带到「自定义 JVM 参数」", added)
		}
	}
}

// adoptDirExample 「请填完整的路径」后面举的例子。Linux 上 MineDeck 服务只能写数据目录（服务单元的 ReadWritePaths），
// 原位置接管要往文件夹里写启动脚本，所以例子放在数据目录的 imports 下面。
func adoptDirExample(goos string) string {
	if goos == "darwin" {
		return "/Volumes/Games/MyServer"
	}
	if goos == "linux" {
		return "/var/lib/minedeck/imports/MyServer"
	}
	return `D:\MyServer`
}

// checkAdoptDir 这个文件夹能不能接管，返回清理后的绝对路径。
func (m *Manager) checkAdoptDir(dir string) (string, error) {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return "", fmt.Errorf("请先选择服务器所在的文件夹")
	}
	if !filepath.IsAbs(dir) {
		return "", fmt.Errorf("请填完整的路径（如 %s）", adoptDirExample(runtime.GOOS))
	}
	dir = filepath.Clean(dir)
	st, err := os.Stat(dir)
	if err != nil || !st.IsDir() {
		return "", errhint.Wrap(fmt.Errorf("找不到这个文件夹：%s", dir), "请确认选择的服务器文件夹路径没有填错或被移动")
	}
	// 后面的比较都用真实路径：经目录联接（junction）、符号链接、subst 的盘符绕一圈进来的同一个文件夹，要认得出是同一个。
	// 登记成实例的目录仍然是用户选的那个路径
	real := realPath(dir)
	if dir == filepath.Dir(dir) || real == filepath.Dir(real) {
		return "", fmt.Errorf("不能选整个磁盘，请选服务器所在的那个文件夹")
	}
	if isMountPoint(real) {
		return "", fmt.Errorf("不能选择整个磁盘或挂载点，请在里面新建一个子文件夹")
	}
	if hasNestedMountPoint(real) {
		return "", fmt.Errorf("这个文件夹内部包含系统挂载点，不能作为服务器文件夹接管")
	}
	progName := "MineDeck.exe"
	if runtime.GOOS != "windows" {
		progName = "MineDeck 主程序"
	}
	if within(realPath(app.Base), real) {
		return "", fmt.Errorf("不能选 MineDeck 自己的程序文件夹（或它的上层）。服务器和 %s 放在同一个文件夹里的话，请先把 %s 挪到一个单独的文件夹", progName, progName)
	}
	for _, r := range []string{app.RuntimesDir, app.CacheDir} {
		if r != "" && within(real, realPath(r)) {
			return "", fmt.Errorf("这个文件夹是 MineDeck 自己用的（%s），不能当服务器接管", r)
		}
	}
	// 备份目录：在它里面的不行；把它包在里面的也不行——那样连文件夹一起删服务器时会把备份一起删掉
	for _, r := range app.AllBackupRoots() {
		if r == "" {
			continue
		}
		if rr := realPath(r); within(real, rr) || within(rr, real) {
			return "", fmt.Errorf("这个文件夹和 MineDeck 的备份文件夹（%s）叠在一起了，不能当服务器接管", r)
		}
	}
	// 新建的服务器都放在这两个目录下面：把它们（或它们的上层）当成一台服务器，以后新建的就建到这台服务器里面去了
	for _, r := range []string{app.ServersDir, app.ServersRoot()} {
		if r != "" && within(realPath(r), real) {
			return "", fmt.Errorf("这是存放服务器的总文件夹，请选到里面具体那一台服务器的文件夹")
		}
	}
	for _, i := range m.List() {
		if err := overlapErr(real, realPath(i.Dir), i.Name); err != nil {
			return "", err
		}
	}
	return dir, nil
}

// overlapErr dir 和服务器 name 的目录 other 是同一个、或者一个套着另一个时，给出对应的报错（两个都传真实路径）。
func overlapErr(dir, other, name string) error {
	switch {
	case sameDir(other, dir):
		return fmt.Errorf("这个文件夹已经在列表里了，就是「%s」", name)
	case within(dir, other):
		return fmt.Errorf("这个文件夹在服务器「%s」的文件夹里面，不能单独接管", name)
	case within(other, dir):
		return fmt.Errorf("这个文件夹里面还放着服务器「%s」，请选到具体那一台服务器的文件夹", name)
	}
	return nil
}

// within child 是不是在 parent 里面（或者就是它）。Windows 上不分大小写。
func within(child, parent string) bool {
	rel, err := filepath.Rel(parent, child)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator))
}

func sameDir(a, b string) bool {
	rel, err := filepath.Rel(a, b)
	return err == nil && rel == "."
}

// freeName 名称被占用时加序号，给出一个没人用的。
func (m *Manager) freeName(name string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	taken := func(n string) bool { _, ok := m.insts[n]; return ok || m.creating[n] }
	if !taken(name) {
		return name
	}
	for n := 2; n < 100; n++ {
		if c := fmt.Sprintf("%s %d", name, n); !taken(c) {
			return c
		}
	}
	return name
}

// dirKey 「正在新建 / 接管」占位用的键，记的是目录：同一个文件夹（和它的上层、下层）不能同时被两个任务用。
// 实例名里不能有冒号，不会和名字的占位撞上。
const dirKeyPrefix = "dir:"

func dirKey(dir string) string { return dirKeyPrefix + foldPathKey(realPath(dir)) }

// foldPathKey 比较或索引两个真实路径用的键：Windows 与 Mac（默认 APFS 不分大小写）折成小写，
// Linux 区分大小写保留原样，避免 Foo 与 foo 两个不同服务器目录互相误判。
func foldPathKey(p string) string {
	if runtime.GOOS == "linux" {
		return p
	}
	return strings.ToLower(p)
}

func sameRealPath(a, b string) bool {
	if runtime.GOOS == "linux" {
		return a == b
	}
	return strings.EqualFold(a, b)
}

func sameFileName(a, b string) bool {
	if runtime.GOOS == "linux" {
		return a == b
	}
	return strings.EqualFold(a, b)
}

// AdoptAsync 校验请求并在后台接管，返回任务编号。
func (m *Manager) AdoptAsync(req AdoptReq) (string, error) {
	sc, err := m.validateAdopt(&req)
	if err != nil {
		return "", err
	}
	if strings.EqualFold(strings.TrimSpace(req.Place), "copy") {
		destDir := sc.destDir
		destKey := sc.destKey
		t, ctx := m.newAdoptCopyTask(req)
		t.EnableCancel()
		go func() {
			defer m.releaseCreating(req.Name)
			defer m.releaseCreating(sc.key)
			defer m.releaseCreating(destKey)
			if err := m.runAdoptCopy(ctx, t, req, sc, destDir); err != nil {
				failCreate(t, err, m.discardFailed(err, req.Name, destDir))
				return
			}
			t.Finish(req.Name)
		}()
		return t.ID(), nil
	}
	t, ctx := m.newAdoptTask(req)
	go func() {
		defer m.releaseCreating(req.Name)
		defer m.releaseCreating(sc.key)
		if err := m.runAdopt(ctx, t, req, sc); err != nil {
			t.Fail(err) // 不清理目录：这是用户原来的文件夹（动过的文件 runAdopt 自己已经恢复原样）
			return
		}
		t.Finish(req.Name)
	}()
	return t.ID(), nil
}

// validateAdopt 校验接管请求（重新识别一遍文件夹，不信请求里带来的事实），通过后登记「创建中」占位。
func (m *Manager) validateAdopt(req *AdoptReq) (*AdoptScan, error) {
	req.Name = strings.TrimSpace(req.Name)
	if err := validateName(req.Name); err != nil {
		return nil, err
	}
	if !mcsrc.ValidCore(req.Core) {
		return nil, fmt.Errorf("请选择服务端的类型")
	}
	req.MC, req.Build = strings.TrimSpace(req.MC), strings.TrimSpace(req.Build)
	if req.MC == "" || len(req.MC) > 40 || strings.ContainsAny(req.MC, "\r\n\t\"") {
		return nil, fmt.Errorf("请填写版本号（如 1.20.1）")
	}
	if len(req.Build) > 60 || strings.ContainsAny(req.Build, "\r\n\t\"") {
		return nil, fmt.Errorf("构建版本不对")
	}
	if req.JavaMajor != 0 && (req.JavaMajor < 8 || req.JavaMajor > 30) {
		return nil, fmt.Errorf("Java 版本应在 8 到 30 之间")
	}
	if req.Port < 0 || req.Port > 65535 {
		return nil, fmt.Errorf("端口需为 1 ~ 65535 的整数")
	}
	if mcsrc.KindOf(req.Core) == mcsrc.KindProxy {
		req.Port = 0 // 代理端的端口在它自己的配置文件里，server.properties 里的数它不读
	}
	if req.JavaPath != "" {
		if req.JavaMajor == 0 {
			return nil, fmt.Errorf("指定了 Java 的路径，还要写明它是哪个版本")
		}
		// 是不是已知的 Java 由操作层查；这里再守一道：只能是 java.exe（Mac 上是 java），路径里不能有会写坏 run.bat 的字符
		if !java.IsExeName(filepath.Base(req.JavaPath)) || strings.ContainsAny(req.JavaPath, "\"\r\n") {
			return nil, errhint.Wrap(fmt.Errorf("Java 的路径不对：%s", req.JavaPath), "填写的 Java 路径不可用，请重新选择或核对位置")
		}
		if st, err := os.Stat(req.JavaPath); err != nil || st.IsDir() {
			return nil, errhint.Wrap(fmt.Errorf("找不到 Java：%s", req.JavaPath), "填写的 Java 路径不可用，请重新选择或核对位置")
		}
	}
	dir, err := m.checkAdoptDir(req.Dir)
	if err != nil {
		return nil, err
	}
	req.Dir = dir
	sc, err := scanServerDir(dir)
	if err != nil {
		return nil, err
	}
	ok := false
	for _, c := range sc.Targets {
		if c.Target == req.LaunchTarget {
			ok = true
		}
	}
	if !ok {
		return nil, fmt.Errorf("选的启动文件不在这个文件夹里，请重新识别一次")
	}
	kind := mcsrc.KindOf(req.Core)
	place := strings.ToLower(strings.TrimSpace(req.Place))
	if place != "" && place != "inplace" && place != "copy" {
		return nil, fmt.Errorf("未知的接管放置方式：%s（可选 copy 或 inplace）", req.Place)
	}
	req.Place = place
	if strings.TrimSpace(req.Icon) != "" {
		if _, err := DecodeServerIcon(req.Icon); err != nil {
			return nil, err
		}
	}
	if kind != mcsrc.KindProxy && !sc.EULA && !req.EULA {
		return nil, fmt.Errorf("需要同意 Minecraft EULA 才能开服")
	}
	destDir := ""
	if place == "copy" {
		fillAdoptDiskInfo(sc, req.Root)
		if sc.DiskFreeBytes > 0 && !sc.CanCopy {
			return nil, fmt.Errorf("目标盘（%s）剩余空间不足以复制该服务器（需要约 %.2f GiB，可用 %.2f GiB），请更换存放文件夹或改用「在原位置接管」",
				sc.DiskDrive, float64(sc.DirBytes+adoptCopyHeadroom)/(1<<30), float64(sc.DiskFreeBytes)/(1<<30))
		}
		var derr error
		destDir, derr = allocateAdoptCopyDir(req.Name, req.Root, dir)
		if derr != nil {
			return nil, derr
		}
		if (req.Core == mcsrc.CoreMohist || req.Core == mcsrc.CoreBanner) && !isASCII(destDir) {
			return nil, fmt.Errorf("Mohist / Taiyitist（原 Banner）不能放在带中文的路径下（目标将创建于 %s）。请把存放文件夹设为纯英文路径", destDir)
		}
	} else if (req.Core == mcsrc.CoreMohist || req.Core == mcsrc.CoreBanner) && !isASCII(dir) {
		return nil, fmt.Errorf("Mohist / Taiyitist（原 Banner）不能放在带中文的路径下（现在是 %s）。请把文件夹挪到纯英文路径下再接管", dir)
	}
	if req.XmxMB < 512 {
		req.XmxMB = 2048
	}
	real := realPath(dir) // 在锁外算好：要问系统
	var destKey string
	if destDir != "" {
		destKey = dirKey(destDir)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, taken := m.insts[req.Name]; taken {
		return nil, fmt.Errorf("已有同名的服务器「%s」", req.Name)
	}
	if m.creating[req.Name] {
		return nil, fmt.Errorf("「%s」正在创建中，请稍候", req.Name)
	}
	// 识别文件夹花了时间，这期间别的请求可能已经登记了同一个文件夹、或者它的上层、下层：拿着锁再查一遍。
	// 正在新建、正在接管的也算（它们的目录记在 creating 里，键是 dirKey）
	for _, i := range m.insts {
		if err := overlapErr(real, realPath(i.Dir), i.Name); err != nil {
			return nil, err
		}
	}
	// Windows 与 Mac（默认 APFS 不分大小写）折成小写比；Linux 区分大小写保留原样，Foo 与 foo 不互相撞车
	keyNorm := foldPathKey(real)
	for k := range m.creating {
		if other, ok := strings.CutPrefix(k, dirKeyPrefix); ok && (within(keyNorm, other) || within(other, keyNorm)) {
			return nil, fmt.Errorf("这个文件夹（或它的上层、下层）正在新建或接管中，请稍候")
		}
	}
	if destKey != "" && m.creating[destKey] {
		return nil, fmt.Errorf("另一个服务器正在创建同名目标文件夹，请稍后再试")
	}
	sc.key = dirKeyPrefix + keyNorm
	m.creating[req.Name], m.creating[sc.key] = true, true
	if destKey != "" {
		sc.destDir, sc.destKey = destDir, destKey
		m.creating[destKey] = true
	}
	return sc, nil
}

// adoptMetaWait 接管时向官方问「这个版本要哪个 Java」最多等多久。网通时三四秒；网很差时各个源挨个重试要几分钟，这段时间界面停在
// 第一步，到点就改用服务端自己写的、本地清单推的。是变量：测试里改短。
var adoptMetaWait = 20 * time.Second

// adoptJavaMajor 接管（在原位置、复制一份两条路共用）的第一步：这台服务器用哪个大版本的 Java。
// known 是官方清单里有没有这个版本：有才能按版本选 Java、判断要不要加 log4shell 缓解；本地清单认得就不联网（见 mcsrc.KnownVersion）。
func adoptJavaMajor(ctx context.Context, t *tasks.Task, req AdoptReq, sc *AdoptScan) (major int, known bool, err error) {
	kind := mcsrc.KindOf(req.Core)
	if kind != mcsrc.KindProxy {
		if known, err = mcsrc.KnownVersion(ctx, req.MC); err != nil {
			t.Logf("没拿到 Minecraft 版本清单（%v），按版本自动判断的事先跳过", err)
		}
	}
	if req.JavaMajor != 0 {
		t.Logf("按你选的用 Java %d", req.JavaMajor)
		return req.JavaMajor, known, nil
	}
	if kind == mcsrc.KindProxy {
		major, err = mcsrc.ProxyJava(ctx, req.Core, req.MC, t.Logf)
		return major, false, err
	}
	if known {
		mctx, cancel := context.WithTimeout(ctx, adoptMetaWait)
		meta, err := mcsrc.GetVersionMeta(mctx, req.MC)
		cancel()
		if err == nil {
			t.Logf("MC %s 需要 Java %d（来自官方元数据）", req.MC, meta.JavaMajor)
			return meta.JavaMajor, known, nil
		}
		t.Logf("没拿到 MC %s 的官方元数据（%v）", req.MC, err)
	}
	for _, c := range sc.Targets {
		if sameLaunchTarget(c.Target, req.LaunchTarget) && c.MC == req.MC && c.JavaMajor > 0 {
			t.Logf("服务端自己写明需要 Java %d", c.JavaMajor)
			major = c.JavaMajor
		}
	}
	if major == 0 {
		if major = javaFromCachedManifest(req.MC); major > 0 {
			t.Logf("按本地的版本清单，MC %s 使用 Java %d", req.MC, major)
		}
	}
	if major < 8 { // 哪条路都没定下来
		return 0, known, fmt.Errorf("没法按版本「%s」自动选 Java（官方清单里没有这个版本，或者现在连不上网）。请返回上一步，在「Java」里手动选一个版本再试", req.MC)
	}
	return major, known, nil
}

func (m *Manager) runAdopt(ctx context.Context, t *tasks.Task, req AdoptReq, sc *AdoptScan) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Minute)
	defer cancel()
	dir := req.Dir
	kind := mcsrc.KindOf(req.Core)

	// ---- 步骤 0：检查文件夹，定下用哪个 Java ----
	t.StartStep(0)
	t.Logf("服务器文件夹：%s", dir)
	t.Logf("启动方式：%s", strings.TrimPrefix(strings.TrimPrefix(req.LaunchTarget, "jar:"), "args:"))
	major, known, err := adoptJavaMajor(ctx, t, req, sc)
	if err != nil {
		return err
	}

	// ---- 步骤 1：准备 Java（指定的 > 本机已装 > 便携 > 下载） ----
	t.StartStep(1)
	javaPath := req.JavaPath
	if javaPath != "" {
		if err := checkChosenJava(javaPath, major); err != nil {
			return err
		}
	} else {
		var err error
		if javaPath, err = resolveJava(ctx, major, t.Logf, t.JavaDownloadProgress(major), t.NetSwitch); err != nil {
			return err
		}
	}
	t.Logf("Java 就绪: %s", javaPath)

	// ---- 步骤 2：写入 MineDeck 的文件并登记 ----
	t.StartStep(2)
	// 文件夹在准备 Java 的这段时间里可能变了（被别的程序挪走、启动文件被删）：再确认一次
	lf := launchFileInDir(dir, req.LaunchTarget)
	if _, err := os.Stat(filepath.Join(dir, lf)); err != nil {
		return fmt.Errorf("启动文件不见了：%s", lf)
	}
	isArgs := strings.HasPrefix(req.LaunchTarget, "args:")
	inst := &Instance{
		Settings: Settings{
			Name: req.Name, Core: req.Core, MC: req.MC, Build: req.Build,
			JavaMajor: major, JavaPath: javaPath,
			XmxMB: req.XmxMB, XmsMB: min(1024, req.XmxMB),
			LaunchTarget: req.LaunchTarget,
			CreatedAt:    time.Now(),
			Adopted:      true,
			LanBroadcast: cloneBoolPtr(req.LanBroadcast),
		},
		Dir: dir, Console: newConsole(),
	}
	applyAdoptedPrevAndArgs(t, inst, sc, req, dir, isArgs, false)

	// 下面开始动文件夹里的文件。会改到的几个先记下原样：中途哪一步失败，就全部恢复，文件夹和接管之前一模一样。
	touched := []string{launch.ScriptName(runtime.GOOS), runScriptBackup(), "instance.json", "instance.json.tmp"}
	if isArgs {
		touched = append(touched, "user_jvm_args.txt", jvmArgsBackup)
	}
	if kind != mcsrc.KindProxy {
		touched = append(touched, "eula.txt", log4jXML, log4jXML17, log4jXMLCB, log4jXML17CB)
	}
	// 接管的是一个没建完的文件夹（带创建记号）：动手之前先去掉记号，失败时和别的文件一起放回去。不去的话，写完 instance.json、
	// 还没单独登记时程序没了，下次启动会把它当成「登记写到一半」，把上一层补记成扫描根（promoteCreatedRoots）。
	marked := creatingMarkerOwned(dir)
	if marked {
		touched = append(touched, CreatingMarker)
	}
	// 端口要改（R08：原来的端口和 MineDeck 里别的服务器撞了）：server.properties 也算动过的，失败时一起恢复。不改端口就不碰它
	newPort := 0
	if req.Port > 0 && req.Port != propsPort(dir) {
		newPort = req.Port
		touched = append(touched, "server.properties")
	}
	restore, err := snapshotFiles(dir, touched)
	if err != nil {
		return err
	}
	if marked {
		if err := ClearCreatingMarker(dir); err != nil {
			restore()
			return withReadOnlyFSSandboxDetail(fmt.Errorf("没能去掉文件夹里「没建完」的记号（%w），没有接管", err))
		}
	}
	if newPort > 0 {
		old := propsPort(dir)
		if err := serverprops.ForceProp(filepath.Join(dir, "server.properties"), "server-port", strconv.Itoa(newPort)); err != nil {
			restore()
			return withReadOnlyFSSandboxDetail(fmt.Errorf("没能改 server.properties 里的端口：%w", err))
		}
		t.Logf("server.properties 里的端口从 %d 改成了 %d（和 MineDeck 里别的服务器错开），朋友连的地址跟着变", old, newPort)
	}
	if err := m.writeAdoptFiles(ctx, t, inst, req, kind, known); err != nil {
		restore()
		return withReadOnlyFSSandboxDetail(err)
	}
	if strings.TrimSpace(req.Icon) != "" {
		if pngBytes, err := DecodeServerIcon(req.Icon); err == nil && len(pngBytes) > 0 {
			_ = writeFileNoHardlink(filepath.Join(dir, "server-icon.png"), pngBytes, 0o644)
		}
	}
	_ = os.Remove(filepath.Join(dir, settingsBackup)) // 以前移出列表时留的那份已经并进新的 instance.json
	// 下次启动还要认得它：只登记这一个文件夹。不把上一层记成扫描根——那样上一层里别的带 instance.json 的文件夹
	// （比如老版本 MineDeck 的 servers 目录里的另外几台）会不经接管就自己出现在列表里
	app.RememberInstanceDir(dir)
	inst.initPendingCount()
	m.mu.Lock()
	m.insts[req.Name] = inst
	m.mu.Unlock()
	if newPort > 0 {
		t.Logf("接管完成 ✔ 世界、模组、插件都没有动，配置文件只改了端口")
	} else {
		t.Logf("接管完成 ✔ 世界、模组、插件和配置文件都没有动")
	}
	return nil
}

// JavaPathInside 判断 path 是否位于 dir 目录内部（例如便携 Java 目录内的 java 可执行文件），不把 dir 本身或外部路径算进去。
// 优先按真实路径比对，兼容短名、符号链接与目录联接；路径不存在或打不开时退回解析已有祖先后的词法相对路径。
func JavaPathInside(path, dir string) bool {
	path, dir = strings.TrimSpace(path), strings.TrimSpace(dir)
	if path == "" || dir == "" {
		return false
	}
	if rp, err1 := RealPathStrict(path); err1 == nil {
		if rd, err2 := RealPathStrict(dir); err2 == nil {
			return rp != rd && InsideReal(rd, rp)
		}
	}
	rp, rd := realPath(path), realPath(dir)
	rel, err := filepath.Rel(rd, rp)
	return err == nil && rel != "." && filepath.IsLocal(rel)
}

// checkChosenJava 接管时人指定的 java.exe 还能不能用。指向 MineDeck 的便携 Java（runtimes/java-major 里面）时经
// java.UsePortable 查，和卸载互斥（A34）：这套正在卸载、已经卸了或者没装完整都不接管。接管从校验起就占着「正在创建」，
// 卸载是先记上「正在卸载」再查有没有正在创建的；这边先占「正在创建」再看「正在卸载」，两边总有一边看得到另一边。
// 这里只按 major 认是哪一套便携 Java：major 和 path 对得上由操作层保证（instance.adopt 先过 knownJava，path 必须是这个大版本的）。
func checkChosenJava(path string, major int) error {
	stat := func() error {
		if st, err := os.Stat(path); err != nil || st.IsDir() {
			return fmt.Errorf("找不到 Java：%s", path)
		}
		return nil
	}
	if !JavaPathInside(path, java.Dir(major)) {
		return stat()
	}
	switch err := java.UsePortable(major, stat); {
	case errors.Is(err, java.ErrRemoving):
		return fmt.Errorf("选的 Java %d 正在卸载，没有接管。等卸载完再试，或者换一个 Java", major)
	case errors.Is(err, java.ErrNotInstalled):
		return fmt.Errorf("选的 Java %d 已经卸载了或者没装完整，没有接管。请换一个 Java 再试", major)
	default:
		return err
	}
}

// propsPort 文件夹里 server.properties 写的端口，按服务端的读法（同 Instance.Port）；没写、读不出来按服务端默认的 25565。
func propsPort(dir string) int {
	if v, ok := serverprops.JavaPropsOf(filepath.Join(dir, "server.properties"))["server-port"]; ok {
		if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && n > 0 {
			return n
		}
	}
	return 25565
}

// writeAdoptFiles 接管时往文件夹里写的全部东西：eula.txt、log4shell 缓解、两份备份、run.bat、instance.json。
// 出错就返回，由调用方把动过的文件恢复原样。
func (m *Manager) writeAdoptFiles(ctx context.Context, t *tasks.Task, inst *Instance, req AdoptReq, kind mcsrc.CoreKind, known bool) error {
	if kind != mcsrc.KindProxy {
		if err := ensureAdoptedEULA(t, inst.Dir, req.EULA); err != nil {
			return err
		}
		if known && inst.Core != mcsrc.CoreOther { // log4shell 防护（老版本），和新建时一样；「其他（按原样启动）」不注入原版日志配置（B3-16）
			own := len(inst.ExtraJVM)
			if err := applyLog4jMitigation(ctx, t, inst); err != nil {
				t.Logf("没能判断要不要加 log4shell 防护（%v），先跳过", err)
			}
			inst.ExtraJVM = withJVMFlags(inst.ExtraJVM[:own:own], inst.ExtraJVM[own:])
		}
	}
	if err := backupAdoptedScripts(t, inst); err != nil {
		return err
	}
	if err := writeRunScript(inst); err != nil {
		return err
	}
	return m.saveInstance(inst)
}

func ensureAdoptedEULA(t *tasks.Task, dir string, agreed bool) error {
	// EULA 以现在文件里的为准（准备 Java 的这段时间里可能变了），没同意过又没勾同意的不写
	if b, err := readCapped(filepath.Join(dir, "eula.txt"), 64<<10); err == nil && reEULA.Match(b) {
		return nil
	}
	if !agreed {
		return fmt.Errorf("需要同意 Minecraft EULA 才能开服")
	}
	if err := writeFileNoHardlink(filepath.Join(dir, "eula.txt"),
		[]byte("# 用户已在 MineDeck 中确认同意 Minecraft EULA (https://aka.ms/MinecraftEULA)\neula=true\n"), 0o644); err != nil {
		return err
	}
	t.Logf("已写入 eula.txt（你在上一步同意了 Minecraft EULA）")
	return nil
}

func backupAdoptedScripts(t *tasks.Task, inst *Instance) error {
	if runtime.GOOS == "linux" || runtime.GOOS == "darwin" {
		if b, err := os.ReadFile(filepath.Join(inst.Dir, "run.sh")); err == nil && !isOurRunSh(b) {
			if saved, err := backupOnce(inst.Dir, "run.sh", runShBackup); err != nil {
				return withReadOnlyFSSandboxDetail(fmt.Errorf("备份原来的 run.sh 失败: %w", err))
			} else if saved {
				t.Logf("原来的 run.sh 另存为 %s", runShBackup)
			}
		}
	} else {
		if b, err := os.ReadFile(filepath.Join(inst.Dir, "run.bat")); err == nil && !isOurRunBat(b) {
			if saved, err := backupOnce(inst.Dir, "run.bat", runBatBackup); err != nil {
				return withReadOnlyFSSandboxDetail(fmt.Errorf("备份原来的 run.bat 失败: %w", err))
			} else if saved {
				t.Logf("原来的 run.bat 另存为 %s", runBatBackup)
			}
		}
	}
	if strings.HasPrefix(inst.LaunchTarget, "args:") {
		if b, err := os.ReadFile(filepath.Join(inst.Dir, "user_jvm_args.txt")); err == nil && !isOurJVMArgs(b) {
			if saved, err := backupOnce(inst.Dir, "user_jvm_args.txt", jvmArgsBackup); err != nil {
				return withReadOnlyFSSandboxDetail(fmt.Errorf("备份原来的 user_jvm_args.txt 失败: %w", err))
			} else if saved {
				t.Logf("原来的 user_jvm_args.txt 另存为 %s（里面的内存设置改由 MineDeck 管）", jvmArgsBackup)
			}
		}
	}
	return nil
}

// snapshotFiles 记下 dir 里这几个文件现在的样子（内容，或者「没有」），返回一个把它们恢复原样的函数。
// 都是很小的文本文件；哪个大得反常（超过 4 MB）就报错不接管，免得把它读进内存。
func snapshotFiles(dir string, names []string) (restore func(), err error) {
	type snap struct {
		path    string
		data    []byte
		perm    fs.FileMode
		existed bool
	}
	var snaps []snap
	for _, n := range names {
		p := filepath.Join(dir, n)
		st, err := os.Stat(p)
		if err != nil {
			snaps = append(snaps, snap{path: p})
			continue
		}
		if st.IsDir() || st.Size() > 4<<20 {
			return nil, fmt.Errorf("文件夹里的 %s 不是正常的文件（是个文件夹，或者大得反常），没有接管", n)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return nil, fmt.Errorf("读不了 %s：%w", n, err)
		}
		perm := st.Mode().Perm()
		if perm == 0 {
			perm = 0o644
		}
		snaps = append(snaps, snap{path: p, data: b, perm: perm, existed: true})
	}
	return func() {
		for _, s := range snaps {
			if s.existed {
				_ = writeFileNoHardlink(s.path, s.data, s.perm)
				_ = os.Chmod(s.path, s.perm)
			} else {
				_ = os.Remove(s.path)
			}
		}
	}, nil
}

// mergeArgs 把 extra 里还没有的参数接到 args 后面（顺序不变，不重复）。
func mergeArgs(args, extra []string) []string {
	out := append([]string{}, args...)
	for _, a := range extra {
		dup := false
		for _, b := range out {
			if a == b {
				dup = true
			}
		}
		if !dup {
			out = append(out, a)
		}
	}
	return out
}

// launchFile LaunchTarget 指的那个文件（相对实例目录）。
func launchFile(target string) string {
	if rest, ok := strings.CutPrefix(target, "args:"); ok {
		return filepath.FromSlash(rest)
	}
	return strings.TrimPrefix(target, "jar:")
}

func launchFileInDir(dir, target string) string {
	return launchFile(resolveLaunchTarget(dir, target))
}

// isOurJVMArgs 这个 user_jvm_args.txt 是不是 MineDeck（或改名前的 AutoMCHUB）生成的。
func isOurJVMArgs(b []byte) bool {
	return strings.HasPrefix(string(b), "# MineDeck 生成") || strings.HasPrefix(string(b), "# AutoMCHUB 生成")
}

// backupOnce 把 dir 里的 name 复制一份成 backup。备份已经有了就不再覆盖：留着的是最早那份，也就是用户自己的原件。
func backupOnce(dir, name, backup string) (saved bool, err error) {
	dst := filepath.Join(dir, backup)
	if _, err := os.Stat(dst); err == nil {
		return false, nil
	}
	return true, copyFile(filepath.Join(dir, name), dst)
}

func (m *Manager) newAdoptCopyTask(req AdoptReq) (*tasks.Task, context.Context) {
	return m.Tasks.NewWithInfo(fmt.Sprintf("接管服务器 %s（%s %s）", req.Name, req.Core, req.MC), adoptCopySteps, tasks.Info{
		StepMessages: createStepMessages,
		Kind:         "adopt", Inst: req.Name, Core: string(req.Core), MC: req.MC,
		StepIDs: []string{"copyServer", "checkServer", "prepareJava", "registerServer"},
	})
}

func (m *Manager) newAdoptTask(req AdoptReq) (*tasks.Task, context.Context) {
	return m.Tasks.NewWithInfo(fmt.Sprintf("接管服务器 %s（%s %s）", req.Name, req.Core, req.MC), adoptSteps, tasks.Info{
		StepMessages: createStepMessages,
		Kind:         "adopt", Inst: req.Name, Core: string(req.Core), MC: req.MC,
		StepIDs: []string{"checkServer", "prepareJava", "registerServer"},
	})
}
