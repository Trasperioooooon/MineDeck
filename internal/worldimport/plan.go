package worldimport

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"minedeck/internal/app"
	"minedeck/internal/inst"
	"minedeck/internal/mcsrc"
)

// ---------- 计划 ----------

// PlanReq 生成计划的请求：替换已有服务器的地图（Inst），或者新建服务器（NewInst + Core + MC）。
type PlanReq struct {
	ScanID    string     `json:"scanId"`
	Candidate string     `json:"candidate"`
	Inst      string     `json:"inst"`
	NewInst   bool       `json:"newInst"`
	Core      mcsrc.Core `json:"core"`
	MC        string     `json:"mc"`
}

// MakePlan 生成导入计划（不改任何东西）。
func (s *Service) MakePlan(ctx context.Context, owner string, req PlanReq) (*Plan, error) {
	r, err := s.getScan(owner, req.ScanID)
	if err != nil {
		return nil, err
	}
	info := r.cands[req.Candidate]
	if info == nil {
		return nil, fmt.Errorf("请选择要导入的地图")
	}
	var t *Target
	var i *inst.Instance
	if req.NewInst {
		if !mcsrc.ValidCore(req.Core) || req.MC == "" {
			return nil, fmt.Errorf("请选择核心和版本")
		}
		if mcsrc.KindOf(req.Core) == mcsrc.KindProxy {
			return nil, fmt.Errorf("代理端（Velocity / Waterfall）没有世界，不能用地图开服")
		}
		if req.Core == mcsrc.CoreOther {
			return nil, fmt.Errorf("核心「其他（按原样启动）」仅用于接管已有服务器，不能用于新建服务器")
		}
		t = &Target{New: true, Core: req.Core, MC: req.MC, LevelName: "world",
			Props: map[string]string{"online-mode": "true"}}
	} else {
		t, i, err = s.targetOf(req.Inst)
		if err != nil {
			return nil, err
		}
	}
	p := s.evaluate(ctx, r, info, t, i)
	p.ID = newID("p")
	p.Owner = owner
	p.CreatedAt = s.now()
	p.ExpiresAt = p.CreatedAt.Add(planTTL)
	s.mu.Lock()
	s.plans[p.ID] = p
	if r.ExpiresAt.Before(p.ExpiresAt) { // 计划不能比它用的检测结果活得久
		r.ExpiresAt = p.ExpiresAt
	}
	s.mu.Unlock()
	out := *p
	return &out, nil
}

// evaluate 按地图和目标算出计划内容。
func (s *Service) evaluate(ctx context.Context, r *scanResult, info *candInfo, t *Target, i *inst.Instance) *Plan {
	c := info.c
	p := &Plan{ScanID: r.ID, CandidateID: c.ID, Inst: t.Inst, NewInst: t.New, Core: string(t.Core), MC: t.MC, LevelName: t.LevelName}
	p.Issues = append(p.Issues, r.Issues...)
	p.Issues = append(p.Issues, c.Issues...)
	if r.Kind != KindJavaWorld && r.Kind != KindDamagedWorld {
		p.Issues = append(p.Issues, Issue{Sev: SevBlock, Code: "not-world", Msg: "这不是能导入的 Java 版世界"})
	}
	rel, is := relation(ctx, s.order, c.Meta, t)
	p.Relation = rel
	p.Issues = append(p.Issues, is...)
	fam := coreFamily(t.Core)
	modern, ok := isModern(ctx, s.order, t.MC)
	if !ok {
		p.Issues = append(p.Issues, Issue{Sev: SevBlock, Code: "target-version-unknown",
			Msg: "认不出服务器的 Minecraft 版本「" + t.MC + "」，没法确定世界该怎么摆。联网后再试一次"})
	}
	mp, is := planMapping(c, fam, modern, t.LevelName)
	p.Issues = append(p.Issues, is...)
	p.Issues = append(p.Issues, mp.notes...)
	p.Moves = mp.moves
	p.Layout = mp.layout
	p.Issues = append(p.Issues, modChecks(c, fam)...)
	p.Issues = append(p.Issues, worldRootChecks(t)...)
	p.Issues = append(p.Issues, playerNotes(c, t)...)
	p.Issues = append(p.Issues, playNotes(c)...)
	p.Issues = append(p.Issues, hardcoreNote(c, t)...)
	// 维度：地图没提供的分开说，不能让人以为是导丢了
	for _, d := range []struct{ id, name string }{{"minecraft:the_nether", "下界"}, {"minecraft:the_end", "末地"}} {
		if !hasDim(c, d.id) {
			p.Missing = append(p.Missing, d.name)
		}
	}
	if len(p.Missing) > 0 {
		p.Issues = append(p.Issues, Issue{Sev: SevInfo, Code: "dims-not-provided",
			Msg: "地图没有提供" + strings.Join(p.Missing, "、") + "。这不是导入丢了：服务器第一次用到时会生成全新的" + strings.Join(p.Missing, "、") + "，不会沿用旧地图的"})
	}
	// 目标的旧世界：level-name 的主目录和 _nether、_the_end，有哪个移哪个
	if t.Dir != "" {
		for _, n := range worldDirNames(t.LevelName) {
			there, err := present(filepath.Join(t.Dir, filepath.FromSlash(n)))
			if err != nil { // 预览里写的「会替换哪些」不能是猜的
				p.Issues = append(p.Issues, Issue{Sev: SevBlock, Code: "world-unreadable",
					Msg: "看不了这台服务器的世界文件夹「" + n + "」在不在，现在不能导入。可能有别的程序占着它", Detail: noPath(err)})
				continue
			}
			if there {
				p.Replace = append(p.Replace, n)
			}
		}
		p.Settings = settingSuggestions(c.Meta, t.Props)
		if i.Status() != "stopped" {
			p.MustStop = true
		}
		if i.LastExit() == "killed" && len(p.Replace) > 0 {
			p.Issues = append(p.Issues, Issue{Sev: SevWarn, Code: "last-killed",
				Msg: "这台服务器上次是被强制结束的，旧地图最后几分钟的进度可能没存上。恢复点保存的是现在磁盘上的样子"})
		}
		if others := otherWorlds(t.Dir, t.LevelName); len(others) > 0 {
			p.Issues = append(p.Issues, Issue{Sev: SevInfo, Code: "other-worlds",
				Msg:    "服务器文件夹里还有别的世界（多世界插件建的），它们不会被改动",
				Detail: strings.Join(firstN(others, 8), "、")})
		}
	}
	// 来源和要替换的世界是同一个位置（选了这台服务器自己的世界文件夹）：换的时候会把来源移进恢复点
	if t.Dir != "" && r.Source.Kind == "folder" {
		for _, root := range info.roots {
			src := filepath.Join(r.Source.Path, filepath.FromSlash(root))
			for _, n := range worldDirNames(t.LevelName) {
				dst := filepath.Join(t.Dir, filepath.FromSlash(n))
				if sameOrInside(src, dst) || sameOrInside(dst, src) {
					p.Issues = append(p.Issues, Issue{Sev: SevBlock, Code: "source-is-target",
						Msg: "选的地图就是这台服务器正在用的世界（或者在它里面），不能拿它替换它自己"})
				}
			}
		}
	}
	// 空间：暂存一份新地图，加上余量；旧世界是改名移走的，不再占一份。
	// 加法按不溢出的算：压缩包申报的大小不可信，合计大到加上余量会溢出成负数的话，以前这里的检查就放行了
	p.NeedBytes = needWithReserve(c.Bytes, stageReserve)
	root := t.Dir
	if root == "" {
		root = app.ServersRoot()
	}
	if free, err := diskFree(root); err == nil {
		p.FreeBytes = free
		if p.NeedBytes > p.FreeBytes {
			p.Issues = append(p.Issues, Issue{Sev: SevBlock, Code: "disk-full",
				Msg: fmt.Sprintf("磁盘空间不够：这张地图要 %s，服务器所在的盘只剩 %s", fmtBytes(p.NeedBytes), fmtBytes(p.FreeBytes))})
		}
	} else {
		// 查不到剩余空间不拦死（有的盘就是查不了），但要用户自己确认放得下才往下做：
		// 这时候「空间不够就不导入」这道保护实际上没有了，不能只是提一句
		p.Issues = append(p.Issues, Issue{Sev: SevConfirm, Code: "disk-unknown",
			Msg: fmt.Sprintf("没能查到服务器所在的盘还剩多少空间。这张地图要 %s，请先自己确认放得下", fmtBytes(p.NeedBytes))})
	}
	for _, is := range p.Issues {
		switch is.Sev {
		case SevBlock:
			p.Blocked = true
		case SevConfirm:
			p.NeedConfirm = true
		}
	}
	p.Fingerprint = r.Fingerprint + "|" + info.fp + "|" + targetFP(t)
	sortIssues(p.Issues)
	return p
}

// sortIssues 严重的在前，同级保持原来的顺序。
func sortIssues(is []Issue) {
	rank := map[Severity]int{SevBlock: 0, SevConfirm: 1, SevWarn: 2, SevInfo: 3}
	sort.SliceStable(is, func(a, b int) bool { return rank[is[a].Sev] < rank[is[b].Sev] })
}

// otherWorlds 服务器根目录下别的世界（带 level.dat 的文件夹，level-name 那三个除外）。
func otherWorlds(dir, level string) []string {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	mine := map[string]bool{}
	for _, n := range worldDirNames(level) {
		mine[strings.ToLower(n)] = true
	}
	var out []string
	for _, e := range ents {
		if !e.IsDir() || mine[strings.ToLower(e.Name())] || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		if _, err := os.Stat(filepath.Join(dir, e.Name(), "level.dat")); err == nil {
			out = append(out, e.Name())
		}
	}
	return out
}

func fmtBytes(n int64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.1f GB", float64(n)/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%.0f MB", float64(n)/(1<<20))
	}
	return fmt.Sprintf("%d KB", (n+1023)/1024)
}

var (
	velocityOnRe = regexp.MustCompile(`(?m)^\s*velocity:\s*\n(?:\s+.*\n)*?\s+enabled:\s*true`)
	bungeeOnRe   = regexp.MustCompile(`(?m)^\s*bungeecord:\s*true`)
)

// behindProxy 这台服务器是不是在代理后面（玩家的 UUID 由代理转发过来）。
func behindProxy(dir string) bool {
	if dir == "" {
		return false
	}
	for _, f := range []string{filepath.Join("config", "paper-global.yml"), "paper.yml"} {
		if b, err := os.ReadFile(filepath.Join(dir, f)); err == nil && velocityOnRe.Match(b) {
			return true
		}
	}
	if b, err := os.ReadFile(filepath.Join(dir, "spigot.yml")); err == nil && bungeeOnRe.Match(b) {
		return true
	}
	return false
}

// playerNotes 玩家数据的说明：默认保留来源的玩家文件；单人存档主人的进度能不能接上，看账号和正版验证。
func playerNotes(c *Candidate, t *Target) []Issue {
	var is []Issue
	m := c.Meta
	online := strings.ToLower(strings.TrimSpace(t.Props["online-mode"])) != "false"
	proxy := behindProxy(t.Dir)
	owner, file := "", ""
	switch {
	case m.SingleplayerUUID != "":
		owner, file = m.SingleplayerUUID, "players/data/"+m.SingleplayerUUID+".dat"
	case m.HasPlayerTag:
		owner = m.PlayerUUID
		if owner != "" {
			file = "playerdata/" + owner + ".dat"
		}
	}
	if owner == "00000000-0000-0000-0000-000000000000" {
		owner, file = "", "" // 迁移时找不到主人 UUID 会写成占位的 UUID，对应不上任何账号
	}
	if m.HasPlayerTag || m.SingleplayerUUID != "" {
		base := "这是单人世界。地形和建筑会保留；单人角色身上的背包、经验、末影箱、位置能不能接上，要看主人用哪个账号进服。"
		var how string
		switch {
		case owner == "":
			how = "地图里没认出主人的 UUID，服务器上没法自动对应。"
		case proxy:
			how = "这台服务器在代理（Velocity / BungeeCord）后面，进服的 UUID 由代理决定：代理开着正版验证时，主人用同一个正版账号进服，一般会读到地图里自己的那份（" + file + "）。"
		case online:
			how = "主人用玩单人时的同一个正版账号进服，服务器会读地图里的 " + file + "（单人最后一次保存时写的），一般就接上了。"
		default:
			how = "这台服务器关着正版验证（离线模式），进服的 UUID 是按名字算出来的，和正版账号的不一样，接不上。想接上：让主人先进一次服再退出，停服后把世界里 " + file + " 复制一份，改名成新生成的那个玩家文件的名字（先把新生成的那个备份），再启动。"
		}
		if m.HasPlayerTag && m.SingleplayerUUID == "" && owner != "" && !c.hasPlayerFile(owner) {
			how = "主人的进度只存在 level.dat 里（地图里没有对应的玩家文件），服务器不会读 level.dat 里的这一份，首版也不会自动转换，所以接不上。"
		}
		is = append(is, Issue{Sev: SevWarn, Code: "singleplayer-owner", Msg: base + how,
			Detail: "主人 UUID：" + owner})
	}
	if c.PlayerFiles > 0 {
		is = append(is, Issue{Sev: SevInfo, Code: "players-kept",
			Msg: fmt.Sprintf("地图带了 %d 个玩家的进度文件，会原样保留，不会和这台服务器原来的玩家文件混在一起；同一个账号进服会接上自己的进度。箱子里的东西属于世界，跟着地图走", c.PlayerFiles)})
	}
	return is
}

// hasPlayerFile 来源里有没有这个 UUID 的玩家文件（扫描时记下的清单里查）。
func (c *Candidate) hasPlayerFile(uuid string) bool {
	for _, u := range c.players {
		if strings.EqualFold(u, uuid) {
			return true
		}
	}
	return false
}

// hardcoreNote 用极限模式的地图新建服务器：新服务器会打开极限模式（见 hardcoreProps），新建向导的核对里说一句。
// 替换已有服务器的地图时不在这里：那边是「可以一起改的设置」，由人勾（见 settingSuggestions）。
func hardcoreNote(c *Candidate, t *Target) []Issue {
	if !t.New || !c.Meta.Hardcore {
		return nil
	}
	return []Issue{{Sev: SevInfo, Code: "hardcore",
		Msg: "这是一张极限模式的地图：新建的服务器会在 server.properties 里打开极限模式（hardcore=true）。极限模式下难度固定为困难，玩家死了只能旁观"}}
}

// playNotes 冒险 / 小游戏地图的玩法提示：数据包、资源包、命令。
func playNotes(c *Candidate) []Issue {
	var is []Issue
	if len(c.Datapacks) > 0 {
		is = append(is, Issue{Sev: SevInfo, Code: "datapacks",
			Msg:    fmt.Sprintf("地图自带 %d 个数据包，导入后由游戏按地图里的设置加载，会参与玩法。导入本身不运行包里的任何程序", len(c.Datapacks)),
			Detail: strings.Join(firstN(c.Datapacks, 10), "、")})
	}
	if c.ResourcePak {
		is = append(is, Issue{Sev: SevWarn, Code: "resources-zip",
			Msg: "地图带了资源包（resources.zip）。专用服务器不会把它自动发给玩家：要大家看到正确的材质，请把它放到一个大家都能下载的地址，在设置里填资源包地址，或者让每个人自己安装"})
	}
	v, ok := c.Meta.gameRule("commandBlocksEnabled", "command_blocks_work")
	if !ok {
		v, ok = c.Meta.gameRule("commandBlocksWork", "command_blocks_work")
	}
	if ok && (v == "0" || v == "false") {
		is = append(is, Issue{Sev: SevWarn, Code: "command-blocks-off",
			Msg: "这张地图的游戏规则里关掉了命令方块（command_blocks_work）。如果地图靠命令方块运作，要在游戏里用 /gamerule 打开"})
	} else if c.Meta.AllowCommands {
		is = append(is, Issue{Sev: SevInfo, Code: "commands",
			Msg: "地图允许使用命令。如果地图用到命令方块，要确认服务器允许命令方块运行：老版本在 server.properties 的 enable-command-block，新版本 server.properties 里没有这一项，改由游戏规则管（1.21.11 起叫 command_blocks_work）。MineDeck 不会自动改"})
	}
	if len(c.Readme) > 0 {
		is = append(is, Issue{Sev: SevInfo, Code: "readme",
			Msg: "地图带了说明书，里面可能写着推荐的版本、人数和需要的设置，导入前看一眼"})
	}
	return is
}

func (s *Service) getPlan(owner, id string) (*Plan, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.plans[id]
	if p == nil || p.Owner != owner {
		return nil, fmt.Errorf("找不到这份导入计划，可能已经过期，请重新检测")
	}
	if s.now().After(p.ExpiresAt) {
		return nil, fmt.Errorf("这份导入计划已经过期，请重新检测")
	}
	return p, nil
}
