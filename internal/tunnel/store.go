package tunnel

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"minedeck/internal/app"
	"minedeck/internal/atomicfile"
	"minedeck/internal/secret"
)

func (m *Manager) file() string { return ListFile() }

// ListFile 隧道列表 tunnels.json 的完整路径（数据目录下，凭据加密保存，旁边的「tunnels.json.bak-…」是它的备份）。
func ListFile() string { return filepath.Join(app.Base, "tunnels.json") }

// LoadError tunnels.json 在，却没读成：读不出来（被别的程序占着、没有读取权限），或者读出来了解析不了（文件坏了）。
//
// 以前这两种都当成空列表悄悄往下走，之后任何一次保存（新增一条隧道、记公网地址）都把原文件整份换掉，
// 里面的隧道和凭据就全没了。现在这期间列表是空的，新增、修改、删除、导入、创建、启动一律拒绝，原文件一个字不动；
// 读成了（占着的程序放开了，或者用户修好、挪走了文件）就恢复正常，不用重启。文件不在（新装）不算，那是真的没有隧道。
type LoadError struct {
	Corrupt bool  // true：读出来了但解析不了；false：读不出来
	Err     error // 系统或 JSON 解析给的原文
}

func (e *LoadError) Error() string {
	if e.Corrupt {
		return "隧道配置文件 tunnels.json 的内容坏了，读不出里面的隧道。为了不盖掉原来的隧道和凭据，修好之前不能添加、修改、删除或启动隧道：" + e.Err.Error()
	}
	return "隧道配置文件 tunnels.json 读不出来（可能被别的程序占着，或者没有读取权限）。为了不盖掉原来的隧道和凭据，读出来之前不能添加、修改、删除或启动隧道：" + e.Err.Error()
}

func (e *LoadError) Unwrap() error { return e.Err }

// Hint 界面报错正文接的那句话，规矩同 SaveError.Hint（60 字以内，不带路径和英文句子）。两种情况下一步不一样，分开说。
func (e *LoadError) Hint() string {
	if e.Corrupt {
		return "MineDeck 文件夹里的 tunnels.json 内容坏了。用记事本修好它，或者改名挪走后从空列表开始"
	}
	return "MineDeck 文件夹里的 tunnels.json 读不出来，可能被别的程序占着。关掉占用它的程序后会自动重读"
}

// load 读 tunnels.json，分三种情况：
//   - 文件不在：新装，空列表是对的，照常保存。要程序文件夹本身看得到才算（见 reallyMissing）；
//   - 文件在但读不出来（被占着、没权限）：记进 m.loadErr；
//   - 读出来了但解析不了，或者没有 tunnels 这一项：记进 m.loadErr（Corrupt）。
//     只有空白的文件、{} 和 null 不算：里面没有能丢的东西，按空列表处理。
//
// m.loadErr 不为空时 m.tunnels、m.seq 不动（还是空的）。调用方持有 m.mu；NewManager 里别人还拿不到 m，不用锁。
// 只有 NewManager 和 retryLoad（m.loadErr 不为空、列表还是空的）调它，读成一次以后不会再调：
// 调的时候一条隧道也没在跑，换编号（renumberDuplicates）不会让哪个运行中的 frpc 对不上号。
func (m *Manager) load() {
	m.renum = nil // 上次读进来时没写进去的换号不作数：这次读到的是另一份，要不要换号、备份什么都按这次的来
	b, err := os.ReadFile(m.file())
	if errors.Is(err, fs.ErrNotExist) {
		if gone := m.reallyMissing(err); gone != nil {
			m.loadErr = &LoadError{Err: gone}
			return
		}
		m.loadErr = nil
		return
	}
	if err != nil {
		m.loadErr = &LoadError{Err: err}
		return
	}
	raw := b // 原样的字节：要给重复编号换号时，一般备份的就是它（见 newPendingRenumber）
	// 记事本存的 UTF-8 可能带 BOM：提示里让人用记事本修，修完不能因为这个又读不出来
	b = bytes.TrimPrefix(b, []byte("\xef\xbb\xbf"))
	if len(bytes.TrimSpace(b)) == 0 {
		// 老版本直接覆盖写，写到一半断电会留下空文件。里面本来就没有东西可丢，挡着不让保存只会让人多跑一趟
		log.Printf("tunnels.json 是空的，按没有隧道处理")
		m.loadErr = nil
		return
	}
	var data struct {
		Seq     int       `json:"seq"`
		Tunnels []*Tunnel `json:"tunnels"`
	}
	if err := json.Unmarshal(b, &data); err != nil {
		m.loadErr = &LoadError{Corrupt: true, Err: jsonErrAt(b, err)}
		return
	}
	if lacksTunnelsKey(b) {
		m.loadErr = &LoadError{Corrupt: true, Err: errors.New(`文件里找不到 "tunnels" 这一项（键名是不是改错了）`)}
		return
	}
	m.loadErr = nil
	// 列表里写着 null 的项（手改出来的）跳过：里面没有内容，留着的话下面一读字段就崩
	m.tunnels, m.seq = slices.DeleteFunc(data.Tunnels, func(t *Tunnel) bool { return t == nil }), data.Seq
	// 手改 tunnels.json 把 seq 调小时，把 seq 抬到现有 tun<数字> 编号的最大值，避免新增隧道撞号；
	// 只改内存里的值，不为它单独写回文件，下次保存时自然会写进去。
	for _, t := range m.tunnels {
		s, ok := strings.CutPrefix(t.ID, "tun")
		if !ok || s == "" || strings.ContainsFunc(s, func(r rune) bool { return r < '0' || r > '9' }) {
			continue
		}
		if n, err := strconv.Atoi(s); err == nil && n > m.seq {
			m.seq = n
		}
	}
	// 换号要在标记凭据解不开之前：m.broken 按编号记，重复的编号会把两条隧道的标记混在一起
	seqRead := m.seq // 换号之前的 seq：有明文凭据要加密时，备份里写的是它（见 newPendingRenumber）
	renamed := m.renumberDuplicates()
	m.broken = map[string]bool{}
	// 旧版存的明文凭据：加密后写回（失败保持原样、只记日志，启动时照旧能用）；解不开的标记出来，不让启动
	migrated, sealFailed := false, 0
	for _, t := range m.tunnels {
		// 老版本给樱花、OpenFrp 隧道存的 25565 / 25566 这类不参与启动的数：只在内存里清，不为它单独改写用户的文件，
		// 下次因为别的原因保存时自然就没了
		clearUnusedPorts(t)
		switch {
		case t.Credential == "":
		case !secret.IsSealed(t.Credential):
			if sealed, err := sealSecret(t.Credential); err != nil {
				sealFailed++
				also := ""
				if len(renamed) > 0 {
					also = "，换号前留的备份里这一条也是明文（和 tunnels.json 一样）"
				}
				log.Printf("隧道「%s」的凭据加密失败，暂时保留明文%s: %v", t.Name, also, err)
			} else {
				t.Credential, migrated = sealed, true
			}
		default:
			// 主密钥文件暂时不可用时，启动隧道再读一次，不让用户误删隧道。
			if err := secret.CheckReadable(t.Credential); err != nil && !errors.Is(err, secret.ErrKeyUnusable) {
				m.broken[t.ID] = true
			}
		}
	}
	if len(renamed) > 0 {
		m.renum = m.newPendingRenumber(raw, seqRead, renamed, migrated, sealFailed)
	}
	m.clearStaleSwitches()
	m.writeBackLoaded(migrated)
}

// sealSecret 读进来时给旧版明文凭据加密（load）。做成变量只给测试替换：Windows 上 DPAPI 实际不会失败，加密失败的那一支
// 只能这样测。新增、修改照旧直接调 secret.Seal。
var sealSecret = secret.Seal

// writeBackLoaded 读进来以后要改写文件的两件事合成一次写：旧版明文凭据加密（migrated）、重复编号换号（m.renum）。
// 写不回去不要紧：内存里已经是密文、编号已经不重复，这次运行照常用；没写进去的，下次哪里保存成功时一起写进去
// （m.renum 留着，那时照样先备份），下次启动也会再来一遍。写不回去不算没读成，不碰 m.loadErr。
func (m *Manager) writeBackLoaded(migrated bool) {
	p := m.renum
	if !migrated && p == nil {
		return
	}
	backup, err := m.write()
	if err != nil && migrated {
		log.Printf("隧道凭据加密后写回失败，文件里暂时还是明文，下次保存时再写: %v", saveCause(err))
	}
	if p != nil {
		m.noteRenumbered(p, backup, err)
	}
}

// reallyMissing 读 tunnels.json 报「不存在」（readErr）以后再确认一次，是真的新装才返回 nil，否则返回读不出来的原因。
// Windows 上路径里某一级不在（网络盘断了、U 盘拔了、程序文件夹暂时访问不了）也报 ErrNotExist，
// 当成新装的话，路径一恢复，下一次保存就把原文件盖掉了（2026-11-15 Codex 复审 P1）。
// 所以三样都要对上才算新装：读的时候报的是「文件夹在、文件不在」（fileNotFound），程序文件夹看得到，
// 再看一眼文件还是「文件夹在、文件不在」。最后一步也要分清：Stat 文件夹成功以后路径又失联，报的是路径找不到，
// 不能放行（Codex 第二轮复审）。中间文件冒出来了，按「这次没读成」处理，下次再读。
func (m *Manager) reallyMissing(readErr error) error {
	if !fileNotFound(readErr) {
		return readErr
	}
	dir := filepath.Dir(m.file())
	fi, err := os.Stat(dir)
	if err != nil {
		return fmt.Errorf("程序文件夹访问不了：%w", err)
	}
	if !fi.IsDir() {
		return fmt.Errorf("程序文件夹的位置上不是文件夹：%s", dir)
	}
	if beforeFileRecheck != nil {
		beforeFileRecheck()
	}
	_, err = os.Lstat(m.file())
	switch {
	case err == nil:
		return errors.New("刚才读的时候说不存在，再看又在了，这次先不读")
	case !fileNotFound(err):
		return err
	}
	return nil
}

// beforeFileRecheck 测试用：reallyMissing 查完程序文件夹、再看文件之前调用，用来在这个空当里让路径失联。
var beforeFileRecheck func()

// lacksTunnelsKey 解析得了、却没有 tunnels 这一项，除了 seq 还有别的东西：多半是手改时把键名改错了（比如 "tunels"），
// 隧道和凭据还在别的键底下，当空列表存一次就没了（2026-11-15 Codex 复审）。MineDeck 从 v2.0.0 起写的文件总有这一项
// （一直是 json:"tunnels"，没有 omitempty）；{}、null、只有 seq 的里面没有能丢的东西，照空列表算。
// 键名按 encoding/json 的规矩不分大小写比。
func lacksTunnelsKey(b []byte) bool {
	var keys map[string]json.RawMessage
	if json.Unmarshal(b, &keys) != nil {
		return false
	}
	other := false
	for k := range keys {
		switch {
		case strings.EqualFold(k, "tunnels"):
			return false
		case !strings.EqualFold(k, "seq"):
			other = true
		}
	}
	return other
}

// jsonErrAt 解析报错带上大概在第几行：提示里让人用记事本修，得知道去哪儿找。
func jsonErrAt(b []byte, err error) error {
	var off int64 = -1
	var se *json.SyntaxError
	var te *json.UnmarshalTypeError
	switch {
	case errors.As(err, &se):
		off = se.Offset
	case errors.As(err, &te):
		off = te.Offset
	}
	if off < 0 || off > int64(len(b)) {
		return err
	}
	return fmt.Errorf("第 %d 行附近：%w", bytes.Count(b[:off], []byte("\n"))+1, err)
}

// retryLoad 上次没读成时再读一次，返回现在的状态（读成了、或者本来就读成了，是 nil）。调用方持有 m.mu。
// 没读成期间列表一直是空的、什么也存不进去，所以读成了直接换上，不会冲掉谁的改动。
// 只读一次、不等：它在锁里，启动时的那几次等待在 NewManager 里。
func (m *Manager) retryLoad() error {
	if m.loadErr == nil {
		return nil
	}
	prev := m.loadErr.Error()
	m.load()
	if m.loadErr == nil {
		log.Printf("隧道配置读出来了（%d 条隧道），恢复正常", len(m.tunnels))
		return nil
	}
	if s := m.loadErr.Error(); s != prev { // 界面每 4 秒问一次：原因没变就不重复记
		log.Printf("隧道配置还是没读出来: %s", s)
	}
	return m.loadErr
}

// LoadErr tunnels.json 在却没读成时返回 *LoadError（先再读一次）；读成了、或者文件本来就不在，返回 nil。
// 操作层查隧道列表前先问它：没读成时报出来，不拿一个空列表冒充「没有隧道」。
func (m *Manager) LoadErr() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.retryLoad()
}

// scrubCustomConfigs 删掉旧版留在 runtimes/frpc/custom 里、写着明文 token 的配置文件。
// 每次启动隧道都会重新生成配置；程序刚启动时上次的 frpc 已随作业对象一起结束，删了没有影响。
func scrubCustomConfigs() {
	dir := frpcDir("custom")
	ents, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range ents {
		n := e.Name()
		if e.IsDir() || !strings.HasPrefix(n, "tun") || !strings.HasSuffix(n, ".toml") {
			continue
		}
		p := filepath.Join(dir, n)
		if b, err := os.ReadFile(p); err == nil && strings.Contains(string(b), "auth.token") && !strings.Contains(string(b), ".Envs.") {
			if err := os.Remove(p); err != nil {
				log.Printf("删除带明文 token 的旧 frpc 配置失败（%s）: %v", p, err)
			}
		}
	}
}

// SaveError 隧道配置没能写进 tunnels.json。新增、修改、删除隧道遇到它时，内存里的改动已经退回，
// 和磁盘上的那份一致：报了失败就是真的没改，不会出现「报成功、重启以后这条隧道没了」（以前写盘的错误被吞掉，
// 2026-11-14 PR #13 复审顺带发现）。
type SaveError struct{ Err error }

func (e *SaveError) Error() string {
	return "隧道配置没能写进磁盘（tunnels.json），这次的改动没有保存：" + e.Err.Error()
}

func (e *SaveError) Unwrap() error { return e.Err }

// Hint 界面报错正文接的那句话（原文带着路径和系统的英文报错，接不上）。规矩见 ui/js/kit/toast.js 的 errSummary：60 字以内，不带路径和英文句子。
func (e *SaveError) Hint() string {
	return "隧道配置写不进磁盘，这次没有保存。请检查磁盘是否已满、MineDeck 所在的文件夹是否只读"
}

// saveCause 系统给的原因。SaveError 自己的说法是「改动没有保存」，内存里照样留着改动的地方（迁移凭据、记公网地址）
// 用它就说错了，只报原因。
func saveCause(err error) error {
	if se := (*SaveError)(nil); errors.As(err, &se) {
		return se.Err
	}
	return err
}

// save 把隧道配置整份写进 tunnels.json，调用方持有 m.mu。先写同一文件夹里的临时文件再改名换上去，
// 写到一半断电或磁盘满了，原来的 tunnels.json 还是完整的旧版本。用 WriteProtected：用户把 tunnels.json 设成只读时
// 照旧拒绝覆盖（以前的 os.WriteFile 也是写不进去），只是现在会报出来。
//
// tunnels.json 没读成（m.loadErr）时一律不写：内存里是空列表，写下去就把原文件里的隧道和凭据盖掉了。
// 新增、修改、删除在改内存之前就已经用 retryLoad 挡下；这里再挡一道，兜住以后新加的保存点。
// 报的是 LoadError 本身，不包成 SaveError：「这次的改动没有保存、检查磁盘」说的不是这回事。
//
// 读进来时给重复编号换过号、还没写回去（m.renum）的，先在旁边留一份读进来时的那份的备份再写，见 write；
// 写进去了，程序日志和操作记录补一条（启动时那条记的是没写进去）。
func (m *Manager) save() error {
	p := m.renum
	removed := m.clearStaleSwitches()
	backup, err := m.write()
	if err != nil {
		for t, id := range removed {
			t.SwitchFrom = id
		}
	}
	if err == nil && p != nil {
		m.noteRenumberSaved(p, backup)
	}
	return err
}

// write 同 save，另外返回为换号前的那份留的备份的文件名（不带文件夹；没有要备份的是空的）。
// 备份留不下（包括备份内容编不出来，见 newPendingRenumber）就不写：那份被换掉以后，重复编号原来的样子就只在备份里了。
// 备份留下了、写却没写成时，m.renum 留着，下次保存再写；备份一般也留着（keepBackup 认得出已经有一份一模一样的，
// 不会再多一份），只有凭据这次加密过的那种认不出来，刚留的就删掉（见 dropBackup）。
func (m *Manager) write() (backup string, err error) {
	if m.loadErr != nil {
		return "", m.loadErr
	}
	b, err := encodeTunnels(m.seq, m.tunnels)
	if err != nil {
		return "", &SaveError{Err: err}
	}
	fresh := false
	if p := m.renum; p != nil {
		berr := p.backupErr
		if berr == nil {
			backup, fresh, berr = keepBackup(m.file(), p.backup)
		}
		if berr != nil {
			return "", &SaveError{Err: fmt.Errorf("改写之前没能先给读进来时的那份留备份：%w", berr)}
		}
	}
	if err := atomicfile.WriteProtected(m.file(), b, 0o600); err != nil { // 凭据文件收紧权限
		if fresh && m.renum.sealed {
			backup = dropBackup(m.file(), backup)
		}
		return backup, &SaveError{Err: err}
	}
	m.renum = nil
	return backup, nil
}

// encodeTunnels tunnels.json 的写法。保存和凭据加密过的那种备份（newPendingRenumber）共用，两边一个样子。
func encodeTunnels(seq int, tunnels []*Tunnel) ([]byte, error) {
	return json.MarshalIndent(struct {
		Seq     int       `json:"seq"`
		Tunnels []*Tunnel `json:"tunnels"`
	}{seq, tunnels}, "", "  ")
}

// dropBackup 写回没成时删掉刚留的、凭据这次加密过的那种备份，返回还在的备份名（删掉了是空的）。同一份凭据每次加密的密文
// 都不一样，这种备份 keepBackup 认不出「内容一样的旧备份」，tunnels.json 只读时不删就每次启动多一份；
// 写回没成，原文件还在，用不着它，下次写之前会再留一份。删不掉就留着，照实报它的名字。
func dropBackup(path, name string) string {
	if err := os.Remove(filepath.Join(filepath.Dir(path), name)); err != nil {
		log.Printf("tunnels.json 没写进去，刚留的备份 %s 也没删掉: %v", name, err)
		return name
	}
	return ""
}

// 备份文件名里的时间取哪个钟（测试里钉住）、同一个名字被占了时最多试几个（-2、-3……）。
var (
	backupNow       = time.Now
	backupNameTries = 100
)

// keepBackup 在 path 旁边留一份内容是 orig 的备份，返回备份的文件名（不带文件夹）和是不是这次新留的。名字是
// 「原名.bak-年月日-时分秒」，.gitignore 里的 /tunnels.json* 管得到。旁边已经有一份内容一模一样的就用那份，不再另存：
// tunnels.json 设成只读时每次启动都写不回去，不能每次都多一份。同一秒里再来一次、内容又不一样，名字就加上 -2、-3；
// 发布用 atomicfile.WriteNew，名字被占了只会报错，绝不盖掉已有的备份。备份里有凭据（旧版明文的已经加密，见 newPendingRenumber；
// 加密失败的还是明文），权限和 tunnels.json 一样收紧。
func keepBackup(path string, orig []byte) (string, bool, error) {
	dir, base := filepath.Dir(path), filepath.Base(path)
	if name := sameBackup(dir, base, orig); name != "" {
		return name, false, nil
	}
	stem := base + ".bak-" + backupNow().Format("20060102-150405")
	for i := 1; i <= backupNameTries; i++ {
		name := stem
		if i > 1 {
			name = fmt.Sprintf("%s-%d", stem, i)
		}
		err := atomicfile.WriteNew(filepath.Join(dir, name), orig, 0o600)
		if err == nil {
			return name, true, nil
		}
		if !errors.Is(err, fs.ErrExist) {
			return "", false, err
		}
	}
	return "", false, fmt.Errorf("%s 起头的 %d 个名字都被占了", stem, backupNameTries)
}

// sameBackup dir 里已有的、内容和 orig 一模一样的「base.bak-…」备份的文件名，没有时为空。只认普通文件，
// 不顺着链接去读别处的东西；读不出来的当没有，另存一份。
func sameBackup(dir, base string, orig []byte) string {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	for _, e := range ents {
		if !e.Type().IsRegular() || !strings.HasPrefix(e.Name(), base+".bak-") {
			continue
		}
		if fi, err := e.Info(); err != nil || fi.Size() != int64(len(orig)) {
			continue
		}
		if b, err := os.ReadFile(filepath.Join(dir, e.Name())); err == nil && bytes.Equal(b, orig) {
			return e.Name()
		}
	}
	return ""
}

// MigrateGlobalFrps 把旧版各条自建 frps 隧道里的服务端迁到全局设置（v3.3.0 B5-02）：
//   - 全局自建 frps 空着时，拿第一条可解密凭据的自建隧道的服务器地址、端口和令牌填进全局设置；
//   - 与全局设置一致（地址、端口、令牌均相同）的自建隧道转为「用设置里的」（serverAddr=""、serverPort=0、credential=""）；
//   - 与全局设置不同的老自建隧道照旧保留自己那份，不动它；
//   - 没有老自建隧道时不写 config.json（守住同意协议前不建任何文件的约定）。
//
// 只由 main 在启动时调用一次，不放在 NewManager 里，避免影响直接测 NewManager 的单测。
func (m *Manager) MigrateGlobalFrps() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.loadErr != nil {
		return
	}
	cfg := app.GetConfig()
	if cfg.FrpsMigrated {
		return
	}
	hasLegacy := false
	for _, t := range m.tunnels {
		if t.Provider == "custom" && normServerAddr(t.ServerAddr) != "" && t.ServerPort > 0 {
			hasLegacy = true
			break
		}
	}
	if !hasLegacy {
		return
	}

	gAddr := normServerAddr(cfg.FrpsAddr)
	gPort := cfg.FrpsPort
	var gToken string
	if gAddr == "" && gPort == 0 {
		found := false
		for _, t := range m.tunnels {
			if t.Provider != "custom" || t.ServerPort < 1 || t.ServerPort > 65535 {
				continue
			}
			addr := normServerAddr(t.ServerAddr)
			if addr == "" || checkServerAddr(addr) != nil {
				continue
			}
			plain, err := secret.Unseal(t.Credential)
			if err != nil {
				continue
			}
			gAddr, gPort, gToken = addr, t.ServerPort, plain
			found = true
			break
		}
		if !found {
			return
		}
		// 先确认全局地址和令牌都已保存，再清除隧道自己的配置。
		if _, err := app.UpdateConfigWithFrpsToken(func(c *app.Config) error {
			c.FrpsAddr = gAddr
			c.FrpsPort = gPort
			c.FrpsMigrated = true
			return nil
		}, &gToken); err != nil {
			log.Println("迁移自建 frps 服务端到全局设置失败:", err)
			return
		}
	} else {
		if _, broken := app.FrpsTokenState(); broken {
			return
		}
		gToken = app.FrpsToken()
		if _, err := app.UpdateConfigStrict(func(c *app.Config) error {
			c.FrpsMigrated = true
			return nil
		}); err != nil {
			log.Println("记录自建 frps 迁移状态失败:", err)
			return
		}
	}

	type saved struct {
		t    *Tunnel
		prev Tunnel
	}
	var changed []saved
	for _, t := range m.tunnels {
		if t.Provider != "custom" || m.running[t.ID] != nil || m.starting[t.ID] != nil {
			continue
		}
		if normServerAddr(t.ServerAddr) != gAddr || t.ServerPort != gPort {
			continue
		}
		plain, err := secret.Unseal(t.Credential)
		if err != nil || plain != gToken {
			continue
		}
		changed = append(changed, saved{t: t, prev: *t})
		t.ServerAddr = ""
		t.ServerPort = 0
		t.Credential = ""
	}
	if len(changed) == 0 {
		return
	}
	if err := m.save(); err != nil {
		for _, s := range changed {
			*s.t = s.prev
		}
		log.Println("保存已迁移的自建 frps 隧道失败:", err)
	}
}
