package tunnel

import (
	"fmt"
	"log"
	"strconv"
	"strings"
)

// pendingRenumber 读进来时换了号、还没写进 tunnels.json 的那次换号。
type pendingRenumber struct {
	backup     []byte // 改写之前在旁边留的备份的内容，见 newPendingRenumber
	backupErr  error  // 备份内容编不出来：这时备份留不下，也就不写（见 write）
	renamed    []renumbered
	sealed     bool // backup 里原来的明文凭据已经加密，不是读进来时逐字节的样子
	sealFailed int  // sealed 时，加密失败、备份里还是明文的条数
}

// newPendingRenumber 换了号的那份 tunnels.json 被改写之前要留的备份：一般是读进来时的原样字节（raw，BOM 也在）。
// 原文件里有旧版明文凭据、这次加密了（migrated）的，原样留就是把明文长期放在程序文件夹里；这时备份写成凭据已加密、
// 编号和 seq 还是换号前的那一版，也就是老版本这次启动会写回去的样子。加密失败的那几条（sealFailed 条）还是明文，
// 和 tunnels.json 一样。只拷一份来改，m.tunnels 不动。
func (m *Manager) newPendingRenumber(raw []byte, seq int, renamed []renumbered, migrated bool, sealFailed int) *pendingRenumber {
	p := &pendingRenumber{backup: raw, renamed: renamed}
	if !migrated {
		return p
	}
	from := make(map[string]string, len(renamed)) // 新编号 → 换号前的编号（新编号不会和任何一条撞）
	for _, r := range renamed {
		from[r.To] = r.From
	}
	before := make([]*Tunnel, len(m.tunnels))
	for i, t := range m.tunnels {
		c := *t
		if id, ok := from[c.ID]; ok {
			c.ID = id
		}
		before[i] = &c
	}
	b, err := encodeSealedBackup(seq, before)
	if err != nil {
		// 不能退回原样字节：里面有明文。记下来，write 按备份留不下处理，不写
		p.backup, p.backupErr = nil, fmt.Errorf("凭据加密过的那一版编不出来：%w", err)
		return p
	}
	p.backup, p.sealed, p.sealFailed = b, true, sealFailed
	return p
}

// encodeSealedBackup 凭据加密过的那种备份的编法，和保存用同一个（encodeTunnels）。做成变量只给测试替换：隧道配置里
// 只有字符串、数字和真假，真数据编不出来的情况造不出来；保存照旧直接调 encodeTunnels，替换了也只让备份这一边编不出来。
var encodeSealedBackup = encodeTunnels

// args 换号那条操作记录的 args：换了哪几条、备份的文件名（只写文件名；没留下备份时没有）、备份里的凭据是不是这次加密的、
// 其中加密失败还是明文的有几条（有才写）。
func (p *pendingRenumber) args(backup string) map[string]any {
	a := map[string]any{"renamed": p.renamed}
	if backup != "" {
		a["backup"] = backup
		if p.sealed {
			a["backupSealed"] = true
			if p.sealFailed > 0 {
				a["backupSealFailed"] = p.sealFailed
			}
		}
	}
	return a
}

// backupSays 程序日志里说备份在哪的那一句。
func (p *pendingRenumber) backupSays(backup string) string {
	s := "读进来时的那份 tunnels.json 备份在同一文件夹里的 " + backup
	if p.sealed {
		s += "，原文件里的旧版明文凭据在备份里已经加密"
		if p.sealFailed > 0 {
			s += fmt.Sprintf("（加密失败的 %d 条除外）", p.sealFailed)
		}
		s += "，备份不是原文件逐字节的样子"
	}
	return s
}

// renumbered 读 tunnels.json 时换了编号的一条隧道（也是操作记录里 renamed 的一项）。
type renumbered struct {
	Tunnel string `json:"tunnel"` // 隧道名
	From   string `json:"from"`
	To     string `json:"to"`
}

// renumberActor 读 tunnels.json 时给重复编号换号，操作记录里写的「谁做的」。
const renumberActor = "读取隧道配置"

// renumberDuplicates 编号和前面某条重复的隧道换一个新编号（A58）。以前手改 tunnels.json 把 seq 调小，新增的隧道会拿到
// 已有的编号；按编号改、删、启动时只认得靠前的那条（get），后面那条改不了、删不掉，两条自定义 frps 的隧道还会写同一份
// frpc 配置。靠前的那条留着原编号：别处记着的编号（以前的操作记录、AI 的提案、网页上开着的卡片）分不清指的是哪一条，
// 一律算它的。新编号照 Add 的办法让 seq 往上加；调用方已经把 seq 抬到现有 tun<数字> 的最大值，再对一遍已有的编号兜底。
// 只在 load 里调：那时还没有隧道在跑（见 load 的说明），没有哪个 frpc 还记着旧编号。
func (m *Manager) renumberDuplicates() []renumbered {
	taken := make(map[string]bool, len(m.tunnels))
	for _, t := range m.tunnels {
		taken[t.ID] = true
	}
	kept := make(map[string]bool, len(m.tunnels))
	var out []renumbered
	for _, t := range m.tunnels {
		if !kept[t.ID] {
			kept[t.ID] = true
			continue
		}
		id := ""
		for id == "" || taken[id] {
			m.seq++
			id = "tun" + strconv.Itoa(m.seq)
		}
		taken[id] = true
		out = append(out, renumbered{Tunnel: t.Name, From: t.ID, To: id})
		t.ID = id
	}
	return out
}

// noteRenumbered 换号的结果在程序日志和操作记录里各记一条：几条、各换成了什么、备份叫什么（只写文件名）。
// werr 是写回 tunnels.json 的结果：没写进去时这次运行照新编号用，之后保存或下次启动时再写。
func (m *Manager) noteRenumbered(p *pendingRenumber, backup string, werr error) {
	parts := make([]string, len(p.renamed))
	for i, r := range p.renamed {
		parts[i] = fmt.Sprintf("「%s」%s→%s", r.Tunnel, r.From, r.To)
	}
	msg := fmt.Sprintf("tunnels.json 里有 %d 条隧道的编号和前面的重复，已换成新编号：%s", len(p.renamed), strings.Join(parts, "、"))
	if backup != "" {
		msg += "。" + p.backupSays(backup)
	}
	var err error
	if werr != nil {
		err = fmt.Errorf("换好的编号没能写回 tunnels.json，这次运行照新编号用，之后保存或下次启动时再写：%w", saveCause(werr))
		msg += "。" + err.Error()
	}
	log.Print(msg)
	m.noteSoon(AutoAction{Op: "tunnel.renumber", Actor: renumberActor, Args: p.args(backup), Err: err})
}

// noteRenumberSaved 启动时没写进去的换号，这次保存写进去了：程序日志和操作记录各补一条成功的，带上备份的文件名。
func (m *Manager) noteRenumberSaved(p *pendingRenumber, backup string) {
	log.Printf("读 tunnels.json 时换过的重复编号这次写进去了，%s", p.backupSays(backup))
	m.noteSoon(AutoAction{Op: "tunnel.renumber", Actor: renumberActor, Args: p.args(backup)})
}
