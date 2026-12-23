package tunnel

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"minedeck/internal/errhint"
	"minedeck/internal/procutil"
)

// ---------- 跟着服务商的版本换 frpc ----------
//
// 服务商会把旧的 frpc 停掉：OpenFrp 2026-12-04 起把 OF_0.72.0 标成不受支持，旧客户端以「未能获取到任何可用配置」退出。
// 以前 frpc 下过一次就一直用，这种时候隧道一直起不来。现在每次启动先问服务商眼下发的是哪一版，对不上就换。
//
// 规矩（PR #37 复审以后定的）：
//   - 先下好再挪开旧的；下载、挪开、装新的任何一步失败，都把原来的放回去、用它启动，日志里说清没换成。
//     同一个版本没换成以后，frpcRetryAfter 之内不再试，免得每次启动都白等一遍下载。
//   - 读不出已有 frpc 的版本（没有版本记录，也问不出来）时当它是旧的，去换：换不成照样退回原来的。
//   - 按服务商加锁（同一台服务器的游戏、语音两条隧道会同时启动），拿到锁以后再看版本记录：前一条刚换好的，后一条直接用。
//   - 查版本最多等 frpcQueryTimeout；查到的结果在进程里留 frpcLatestTTL，同时启动的几条共用一次。
//     没查到也记一会儿（已有 frpc 的照用，不必每条都再等一遍超时）；文件夹里没有 frpc 的不吃这个，每次都重新查。
//   - 文件夹里没有 frpc 的（第一次用、被删了）照常下载，不受上面那个「多久之内不再试」的限制：没有可退回的东西。

// frpcRelease 服务商眼下发的 frpc：哪个版本、怎么下、怎么装。由各家的 latest 查出来。
type frpcRelease struct {
	ver  string // 版本号，只有字母、数字和 ._-（frpcVerOK）：要拼进缓存的文件名
	file string // 这台设备该下的文件（官方的叫法），控制台里说一句下的是哪个
	// fetch 下到缓存，不碰 frpc 文件夹。
	fetch func(ctx context.Context, con *procutil.Console) error
	// install 从缓存装进 dir，返回装好的 frpc；失败时 dir 里不留这次放进去的东西。skip 见 usableFrpc。
	install func(ctx context.Context, con *procutil.Console, dir string, skip []string) (string, error)
	// probe 没有版本记录时，问已有的这个 frpc 是哪个版本（OpenFrp 跑 frpc -v，樱花比大小和哈希）。问不出来返回空串。
	probe func(exe string) string
}

// frpcChannel 一家「跟着服务商版本走」的 frpc：OpenFrp、樱花。
type frpcChannel struct {
	id string // openfrp、natfrp：frpcDir 的子文件夹，也是锁和进程内记录的键
	// name 给人看的服务商名，只夹在两个中文字之间用：英文名两边带空格（" OpenFrp "），中文名不带（"樱花穿透"）
	name    string
	stamp   string // 版本记录的文件名，放在 frpc 旁边
	managed bool   // 文件夹里的 frpc 归谁管（见 usableFrpc）
	latest  func(ctx context.Context) (frpcRelease, error)
	// manual 自动下载一直不成时，手动放的那一句：这台设备该下的确切文件和要放进的文件夹。
	manual func(dir string) string
}

var (
	// frpcQueryTimeout 查服务商当前版本最多等多久。查不到时有 frpc 的照用，所以不能把启动拖太久。
	frpcQueryTimeout = 8 * time.Second
	// frpcLatestTTL 查到的当前版本在进程里留多久：同时启动的几条隧道共用一次查询，几分钟内再启动也不用再问。
	frpcLatestTTL = 5 * time.Minute
	// frpcLatestFailTTL 没查到也记一会儿：加了锁以后，第二条隧道不用再等一遍超时。
	frpcLatestFailTTL = 30 * time.Second
	// frpcRetryAfter 同一个版本没换成以后，多久之内不再试（还有原来的 frpc 可用）。
	frpcRetryAfter = 30 * time.Minute
	// frpcFreshTimeout 文件夹里没有 frpc 时，下载、解压一共最多多久；frpcReplaceTimeout 是已有 frpc、换新版的：
	// 换不成还有原来的可用，等太久不值得。
	frpcFreshTimeout   = 5 * time.Minute
	frpcReplaceTimeout = 3 * time.Minute
)

// frpcLocks 每家服务商一把锁：准备 frpc 的整段（找、查版本、下载、挪开、装新的）同一时间只有一条隧道在做。
// 以前两条同时启动时，一条刚把旧文件挪开，另一条也去挪，就报「挪不开」；一条刚拿到路径，另一条把文件挪走了，启动时就找不到。
var frpcLocks = map[string]*sync.Mutex{"openfrp": {}, "natfrp": {}, "custom": {}}

// lockFrpc 拿这家的锁。拿不到（另一条隧道正在准备，第一次下载可能要好一阵）时先往这条隧道的日志里说一句再等，
// 免得看着像卡住了。
func lockFrpc(id string, con *procutil.Console) func() {
	l := frpcLocks[id]
	if !l.TryLock() {
		con.Append("[MineDeck] 另一条隧道正在准备 frpc，等它准备好 ...")
		l.Lock()
	}
	return l.Unlock
}

// frpcMemo 进程里记着的：各家最近一次查到的当前版本，和哪个版本换失败过、什么时候。
var frpcMemo = struct {
	sync.Mutex
	latest map[string]frpcLatestMemo
	failed map[string]time.Time // 服务商 id + "\x00" + 版本
}{latest: map[string]frpcLatestMemo{}, failed: map[string]time.Time{}}

type frpcLatestMemo struct {
	rel frpcRelease
	err error
	at  time.Time
}

// current 服务商眼下发的版本：frpcLatestTTL 之内查过就用上次的。没查到的留 frpcLatestFailTTL，
// 但 retryFailed 时（文件夹里没有 frpc、没有可退回的）不用记着的失败、重新查：报错里说的是「下次启动会自动再试」，
// 人马上再点一次启动，就得真的再试，不能拿半分钟前的失败搪塞。
func (c frpcChannel) current(retryFailed bool) (frpcRelease, error) {
	frpcMemo.Lock()
	m, ok := frpcMemo.latest[c.id]
	frpcMemo.Unlock()
	if ok && (m.err == nil || !retryFailed) {
		ttl := frpcLatestTTL
		if m.err != nil {
			ttl = frpcLatestFailTTL
		}
		if time.Since(m.at) < ttl {
			return m.rel, m.err
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), frpcQueryTimeout)
	defer cancel()
	rel, err := c.latest(ctx)
	if err == nil && !frpcVerOK(rel.ver) {
		err = fmt.Errorf("给的版本号 %q 里有不认识的字符", rel.ver)
	}
	frpcMemo.Lock()
	frpcMemo.latest[c.id] = frpcLatestMemo{rel: rel, err: err, at: time.Now()}
	frpcMemo.Unlock()
	return rel, err
}

func (c frpcChannel) failedRecently(ver string) bool {
	frpcMemo.Lock()
	defer frpcMemo.Unlock()
	at, ok := frpcMemo.failed[c.id+"\x00"+ver]
	return ok && time.Since(at) < frpcRetryAfter
}

func (c frpcChannel) markFailed(ver string) {
	frpcMemo.Lock()
	defer frpcMemo.Unlock()
	frpcMemo.failed[c.id+"\x00"+ver] = time.Now()
}

// ensure 准备好这家的 frpc，返回可执行文件的路径。
func (c frpcChannel) ensure(con *procutil.Console) (string, error) {
	unlock := lockFrpc(c.id, con)
	defer unlock()
	dir := frpcDir(c.id)
	// 明显坏掉的先处理掉（见 frpcexe.go）；拿到锁以后才看，前一条隧道刚换好的这里就看得到
	exe, skip, err := usableFrpc(dir, con, c.managed)
	var kept *frpcKeptError
	if errors.As(err, &kept) && frpcDownloadable && frpcPlat.supported() && !kept.occupies(frpcPlat.installName()) {
		// 人放的东西不能运行（多半下错了），又没占着要装的那个名字：不动它，下载官方的放在旁边（挑的时候跳过它，见 skip）
		con.Append(fmt.Sprintf("[MineDeck] frpc 文件夹里的 %s 不能运行，没有动它，接着自动下载%s的 frpc", kept.list(), c.name))
		err = nil
	}
	if err != nil {
		return "", err
	}
	if exe != "" {
		// 不能下载的系统、三家都没有现成 frpc 的平台上不联网核对；文件夹是链接（里面的东西其实在别处）、
		// 不是标准名（人自己放的、自己起的名字）的不归 MineDeck 换
		if !frpcDownloadable || !frpcPlat.supported() || !plainDir(dir) || !isStdFrpcName(filepath.Base(exe)) {
			return exe, nil
		}
		return c.keepCurrent(con, dir, exe, skip)
	}
	if !frpcDownloadable {
		return "", errFrpcNotWindows
	}
	if !frpcPlat.supported() {
		return "", errNoFrpcBuild(frpcPlat)
	}
	return c.fresh(con, dir, skip)
}

// fresh 文件夹里没有能用的 frpc：下载服务商当前的版本。
func (c frpcChannel) fresh(con *procutil.Console, dir string, skip []string) (string, error) {
	rel, err := c.current(true)
	if err != nil {
		_ = os.MkdirAll(dir, 0o755) // 手动放的那一句叫人把文件放进这个文件夹，先建好
		return "", frpcFetchFailed(fmt.Sprintf("没能向%s查到 frpc 的版本和下载地址", c.name), err, c.manual(dir))
	}
	con.Append(fmt.Sprintf("[MineDeck] 下载%s的 frpc（%s，版本 %s）...", c.name, rel.file, rel.ver))
	ctx, cancel := context.WithTimeout(context.Background(), frpcFreshTimeout)
	defer cancel()
	if err := rel.fetch(ctx, con); err != nil {
		_ = os.MkdirAll(dir, 0o755)
		return "", frpcFetchFailed(fmt.Sprintf("下载%s的 frpc 没成", c.name), err, c.manual(dir))
	}
	got, err := rel.install(ctx, con, dir, skip)
	var unplaced *frpcInstallError
	if errors.As(err, &unplaced) {
		return "", frpcInstallFailed(fmt.Sprintf("安装%s的 frpc 没成", c.name), err, dir, c.manual(dir))
	}
	if err != nil {
		return "", err
	}
	c.writeStamp(con, got, rel.ver)
	return got, nil
}

// keepCurrent 已经有 frpc：是服务商当前的版本就照用，不是就换；查不到、换不成都照用原来的。
func (c frpcChannel) keepCurrent(con *procutil.Console, dir, exe string, skip []string) (string, error) {
	rel, err := c.current(false)
	if err != nil {
		con.Append(fmt.Sprintf("[MineDeck] 没能向%s核对 frpc 的版本，先用已有的（%v）", c.name, err))
		return exe, nil
	}
	local, stamped := readFrpcStamp(exe, c.stamp)
	if stamped && local == rel.ver {
		return exe, nil
	}
	// 刚换失败过的先看这个：没有版本记录的旧文件不用每次启动都再问一遍版本（OpenFrp 要运行一次 frpc -v）
	if c.failedRecently(rel.ver) {
		con.Append(fmt.Sprintf("[MineDeck] 前面换成%s当前的 frpc（%s）没成，%d 分钟之内不再重试，先用已有的启动", c.name, rel.ver, int(frpcRetryAfter/time.Minute)))
		return exe, nil
	}
	if !stamped {
		if local = rel.probe(exe); local == rel.ver {
			c.writeStamp(con, exe, rel.ver)
			return exe, nil
		}
	}
	have := "读不出版本"
	if local != "" {
		have = "是 " + local
	}
	con.Append(fmt.Sprintf("[MineDeck] 已有的 frpc %s，不是%s当前的版本 %s，正在更换 ...", have, c.name, rel.ver))
	got, err := c.replace(con, dir, skip, rel)
	if err == nil {
		return got, nil
	}
	var gone *frpcRestoreError
	if errors.As(err, &gone) {
		c.markFailed(rel.ver)
		return "", err // 原来的也没能放回去：没有能用的了
	}
	// 名字被用户的东西占着的不记「换失败」：等人删掉它，下次启动就换，不用等过冷却
	var taken *frpcNameTakenError
	if errors.As(err, &taken) {
		con.Append("[MineDeck] frpc 没换成，先用原来的启动：" + err.Error())
		return exe, nil
	}
	c.markFailed(rel.ver)
	con.Append(fmt.Sprintf("[MineDeck] frpc 没换成，先用原来的启动。下次启动隧道会再试（%d 分钟之内不重试这个版本）。没换成的原因：%v",
		int(frpcRetryAfter/time.Minute), err))
	return exe, nil
}

// replace 换成 rel：先下好，再挪开标准名的旧文件、装新的；装不成把旧的放回去。
func (c frpcChannel) replace(con *procutil.Console, dir string, skip []string, rel frpcRelease) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), frpcReplaceTimeout)
	defer cancel()
	if !c.managed { // 先查：要装的名字被用户的东西占着的话，不用白下一趟
		var err error
		if skip, err = spareUnsureFrpc(dir, skip); err != nil {
			return "", err
		}
	}
	if err := rel.fetch(ctx, con); err != nil {
		return "", fmt.Errorf("下载新版本没成：%w", err)
	}
	parked, err := parkFrpc(dir, skip)
	if err != nil {
		return "", fmt.Errorf("挪不开原来的 frpc：%w", err)
	}
	got, err := rel.install(ctx, con, dir, skip)
	if err != nil {
		if rerr := parked.restore(); rerr != nil {
			return "", &frpcRestoreError{err: err, restore: rerr}
		}
		return "", err
	}
	parked.drop()
	c.writeStamp(con, got, rel.ver)
	return got, nil
}

// frpcRestoreError 换新版没成，原来的 frpc 也没能放回原处（被别的程序占着名字、没有权限）。
type frpcRestoreError struct{ err, restore error }

func (e *frpcRestoreError) Error() string {
	return fmt.Sprintf("换新版的 frpc 没成（%v），原来的也没能放回去（%v）", e.err, e.restore)
}
func (e *frpcRestoreError) Unwrap() []error { return []error{e.err, e.restore} }

func (c frpcChannel) writeStamp(con *procutil.Console, exe, ver string) {
	if err := writeFrpcStamp(exe, c.stamp, ver); err != nil {
		con.Append(fmt.Sprintf("[MineDeck] 记下 frpc 的版本失败（不影响这次启动）：%v", err))
	}
}

// frpcFetchFailed 自动下载 frpc 没成时交回去的错误：哪一步没成、下次启动会再试；一直不成时手动放的办法（确切的文件名和文件夹）
// 放在括号里，后面是下载那一步的原因。卡片上的失败原因按字数截断，原因写在最后。
func frpcFetchFailed(step string, err error, manual string) error {
	wrapErr := fmt.Errorf("%s（下次启动隧道会自动再试；一直不成的话，%s）: %w", step, manual, err)
	if isLocalIOHint(err) {
		return wrapErr
	}
	return errhint.Wrap(wrapErr, frpcDownloadHint)
}

// frpcInstallError 下好的 frpc 没能解开、放进文件夹（盘满、没有权限、包坏了、包里没有 frpc）。
// 首次准备（fresh）认出它，报错里带上手动放的办法；换版本（replace）还有原来的可用，不带。
type frpcInstallError struct{ err error }

func (e *frpcInstallError) Error() string { return e.err.Error() }
func (e *frpcInstallError) Unwrap() error { return e.err }

// frpcInstallFailed 下好了却没能装进 dir 时交回去的错误，写法同 frpcFetchFailed。不带「请检查网络」那句提示：卡在本机，和网络无关。
func frpcInstallFailed(step string, err error, dir, manual string) error {
	_ = os.MkdirAll(dir, 0o755) // 手动放的那一句叫人把文件放进这个文件夹，先建好
	return fmt.Errorf("%s（下次启动隧道会自动再试；一直不成的话，%s）: %w", step, manual, err)
}

// frpcVerOK 服务商给的版本号能不能拼进缓存的文件名、记进版本记录：只有字母、数字和 ._-，不全是点，不以点结尾
// （Windows 上文件夹名末尾的点会被去掉，拼出来的路径就对不上了），不太长。
func frpcVerOK(ver string) bool {
	if len(ver) > 80 || strings.Trim(ver, ".") == "" || strings.HasSuffix(ver, ".") {
		return false
	}
	return !strings.ContainsFunc(ver, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '.' || r == '_' || r == '-')
	})
}

// ---------- 版本记录 ----------

// readFrpcStamp 版本记录和这个 exe 对得上时，返回记下的版本。记录是三行：版本、exe 的大小、exe 的修改时间（纳秒）。
// 文件换过（大小或修改时间变了）就当没有记录，免得用户自己覆盖了 exe、记录还写着旧的。
func readFrpcStamp(exe, stamp string) (ver string, ok bool) {
	st, err := os.Stat(exe)
	if err != nil {
		return "", false
	}
	b, err := os.ReadFile(filepath.Join(filepath.Dir(exe), stamp))
	if err != nil {
		return "", false
	}
	lines := strings.Split(strings.TrimRight(string(b), "\n"), "\n")
	if len(lines) != 3 || !frpcVerOK(lines[0]) {
		return "", false
	}
	size, err1 := strconv.ParseInt(lines[1], 10, 64)
	mtime, err2 := strconv.ParseInt(lines[2], 10, 64)
	if err1 != nil || err2 != nil || st.Size() != size || st.ModTime().UnixNano() != mtime {
		return "", false
	}
	return lines[0], true
}

func writeFrpcStamp(exe, stamp, ver string) error {
	if !frpcVerOK(ver) {
		return fmt.Errorf("版本号 %q 不能记", ver)
	}
	st, err := os.Stat(exe)
	if err != nil {
		return err
	}
	body := fmt.Sprintf("%s\n%d\n%d\n", ver, st.Size(), st.ModTime().UnixNano())
	return os.WriteFile(filepath.Join(filepath.Dir(exe), stamp), []byte(body), 0o644)
}

// ---------- 换版本时挪开旧文件 ----------

// parkedFrpc 换版本时挪开的旧 frpc：每一项是 [原来的路径, 挪到的路径]。
type parkedFrpc [][2]string

// parkFrpc 把 dir 里标准名的 frpc 改名挪开（skip 里判坏了没删的不动）：给新装的同名文件让位，也免得排在前面的旧文件还被先挑中。
// 挪到「原名.bak」。上次留下的 .bak 删不掉时（多半是另一条隧道还用它跑着：Windows 上运行中的程序能改名、不能删），
// 换一个带时间的名字，不去盖它。这两种名字都不会被当成 frpc 挑中（见 isFrpcExeName）。
// 中途失败时已经挪开的放回去；放不回去时返回 *frpcRestoreError（原来的已经不在原处了，不能再拿原来的路径去启动）。
func parkFrpc(dir string, skip []string) (parkedFrpc, error) {
	var parked parkedFrpc
	for _, name := range stdFrpcNames() {
		p := filepath.Join(dir, name)
		if slices.Contains(skip, p) {
			continue
		}
		if _, err := os.Lstat(p); err != nil {
			continue
		}
		bak := p + ".bak"
		if err := os.Remove(bak); err != nil && !errors.Is(err, fs.ErrNotExist) {
			bak = p + "." + time.Now().Format("20060102-150405.000000000") + ".bak"
		}
		if err := renameFile(p, bak); err != nil {
			if rerr := parked.restore(); rerr != nil {
				return nil, &frpcRestoreError{err: err, restore: rerr}
			}
			return nil, err
		}
		parked = append(parked, [2]string{p, bak})
	}
	return parked, nil
}

// spareUnsureFrpc 樱花的文件夹（managed 为假）里可能有用户自己放的东西。usableFrpc 碰到第一个能用的就交回去，
// 后面的标准名文件它没查过；换版本挪开它们之前在这里逐个查一遍（只查不删）：
//   - 不是这个系统的程序的、判断不了的：不挪不删，加进 skip（挪开以后换成了会被删掉，那就是删了用户的东西）；
//   - 能用的（被换下来的旧版）、半截的（樱花的规矩本来就删）：照旧挪开，换成以后删掉。
//
// 留下的正好占着要装的名字时报错：新版放不进去，走「换不成就用原来的」。
func spareUnsureFrpc(dir string, skip []string) ([]string, error) {
	for _, name := range stdFrpcNames() {
		p := filepath.Join(dir, name)
		if slices.Contains(skip, p) {
			continue
		}
		if _, err := os.Lstat(p); err != nil {
			continue
		}
		state, why, _ := inspectFrpc(p)
		if state != exeNotProgram && state != exeUnknown {
			continue
		}
		skip = append(skip, p)
		if strings.EqualFold(name, frpcPlat.installName()) {
			what, todo := "不能运行", "删掉它以后再启动隧道，就会换成新版"
			if state == exeUnknown { // 多半是一时读不了（被占着、正被杀毒软件扫着），不叫人马上删
				what, todo = "判断不了能不能运行", "下次启动隧道会再检查；一直这样、又确认不需要它的话，删掉它就会换成新版"
			}
			return skip, &frpcNameTakenError{fmt.Sprintf("frpc 文件夹里的 %s %s（%s），又占着新版要用的名字。MineDeck 没有动它；%s",
				name, what, why, todo)}
		}
	}
	return skip, nil
}

// frpcNameTakenError 樱花换版本时，要装的名字被用户放的、拿不准的东西占着（见 spareUnsureFrpc）。
type frpcNameTakenError struct{ msg string }

func (e *frpcNameTakenError) Error() string { return e.msg }

// restore 换不成时把挪开的放回原名。原名已经被占着的（不是这次装进去的：装不成时那一步会清掉自己放的）不盖，报出来。
func (parked parkedFrpc) restore() error {
	var errs []error
	for i := len(parked) - 1; i >= 0; i-- {
		orig, bak := parked[i][0], parked[i][1]
		if _, err := os.Lstat(orig); err == nil {
			errs = append(errs, fmt.Errorf("%s 已经被占着，原来的留在 %s", filepath.Base(orig), filepath.Base(bak)))
			continue
		}
		if err := os.Rename(bak, orig); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// drop 换成以后删掉挪开的旧文件。删不掉的（还在运行）留着，下次换版本时再试着删（dropStaleBaks）。
func (parked parkedFrpc) drop() {
	for _, pair := range parked {
		_ = os.Remove(pair[1])
	}
	if len(parked) > 0 {
		dropStaleBaks(filepath.Dir(parked[0][0]))
	}
}

// dropStaleBaks 以前换版本时留下的、当时删不掉的 .bak（「标准名.时间.bak」），这会儿能删的删掉。
// 按名字逐个比，不用 filepath.Glob：文件夹名里带 [ ] 时会被当成通配符（同 extractZipFlat）。
func dropStaleBaks(dir string) {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range ents {
		n := e.Name()
		if e.IsDir() || !strings.HasSuffix(n, ".bak") {
			continue
		}
		for _, std := range stdFrpcNames() {
			if strings.HasPrefix(n, std+".") {
				_ = os.Remove(filepath.Join(dir, n))
				break
			}
		}
	}
}
