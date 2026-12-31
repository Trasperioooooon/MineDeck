package catalog

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/text/encoding/simplifiedchinese"

	"minedeck/internal/atomicfile"
	"minedeck/internal/inst"
	"minedeck/internal/mcsrc"
	"minedeck/internal/modinfo"
	"minedeck/internal/ops"
	"minedeck/internal/serverprops"
)

// fileOps 模组清单、禁用 / 启用模组、读写配置文件（设计文档 §5.2）。
func (c *cat) fileOps() {
	type modsArgs struct {
		Inst     string `json:"inst"`
		Q        string `json:"q"`
		Detail   bool   `json:"detail"`
		Projects bool   `json:"projects"`
	}
	c.reg.Register(&ops.Op{
		Name: "instance.mods.list", Title: "查看模组清单", Level: ops.Read,
		Desc: "解析 mods 目录（插件服是 plugins 目录）里的 jar：文件名、模组 ID、版本、是否已禁用。给了 q 或 detail 为 true 时，" +
			"匹配的那几个再带上依赖（必需 / 不兼容、版本范围、装在哪一端）和 mixin 配置。",
		Params: withInst(map[string]*ops.Schema{
			"q":        ops.String("按文件名、模组 ID 或名称过滤（不分大小写）").Len(0, 100),
			"detail":   ops.Boolean("带上依赖和 mixin 配置"),
			"projects": ops.Boolean("按文件内容在 Modrinth 上认出是哪个项目（要联网，认出来的带 projectId）"),
		}),
		Run: func(ctx context.Context, _ ops.Caller, a ops.Args) (any, error) {
			p, err := bind[modsArgs](a)
			if err != nil {
				return nil, err
			}
			i, err := c.get(p.Inst)
			if err != nil {
				return nil, err
			}
			dir := modsDir(i)
			if dir == "" {
				return nil, ops.Errorf(400, "「%s」是 %s 核心，没有模组或插件文件夹", i.Name, i.Core)
			}
			mods, err := modinfo.ReadDir(filepath.Join(i.Dir, dir))
			if err != nil {
				return nil, ops.Wrap(500, err)
			}
			// 插件 / 模组页在热门和搜索结果里给装过的标「已安装」（可用性走查 R10）：按 SHA-1 在 Modrinth 上认项目，
			// 和待装清单查「服务器上已经有了」是同一套（modcart.ScanLocal）。联网失败只是认不出来，不报错
			projectOf := map[string]string{} // 文件名 → Modrinth 项目 ID
			if p.Projects && c.ModCart != nil {
				for pid, file := range c.ModCart.ScanLocal(ctx, filepath.Join(i.Dir, dir)).Projects {
					projectOf[file] = pid
				}
			}
			q := strings.ToLower(strings.TrimSpace(p.Q))
			detail := p.Detail || q != ""
			disabled := 0
			needJava := 0 // 模组声明的最高 Java 要求（fabric.mod.json 的 depends.java、mods.toml 的 java 区间；0=没声明）
			var list []any
			for _, m := range mods {
				if m.Disabled {
					disabled++
				}
				if j := modinfo.JavaMajorOf(m); j > needJava {
					needJava = j
				}
				if q != "" && !strings.Contains(strings.ToLower(m.File+" "+m.ID+" "+m.Name), q) {
					continue
				}
				if detail {
					list = append(list, m)
					continue
				}
				type brief struct {
					File      string `json:"file"`
					ID        string `json:"id,omitempty"`
					Name      string `json:"name,omitempty"`
					Version   string `json:"version,omitempty"`
					Disabled  bool   `json:"disabled,omitempty"`
					Err       string `json:"err,omitempty"`
					ProjectID string `json:"projectId,omitempty"`
				}
				list = append(list, brief{File: m.File, ID: m.ID, Name: m.Name, Version: m.Version, Disabled: m.Disabled, Err: m.Err, ProjectID: projectOf[m.File]})
			}
			if list == nil {
				list = []any{}
			}
			out := map[string]any{"dir": dir, "count": len(mods), "disabled": disabled, "mods": list}
			if needJava > 0 {
				out["needJava"] = needJava // 和实例的 javaMajor 比较：高于时界面提示换 Java（只提示不阻断）
			}
			return out, nil
		},
	})

	type toggleArgs struct {
		Inst   string `json:"inst"`
		File   string `json:"file"`
		Enable bool   `json:"enable"`
	}
	// toggle 算出改名前后的路径；state 是现在的状态（前置条件）
	toggle := func(p toggleArgs) (i *inst.Instance, from, to, state string, err error) {
		if i, err = c.get(p.Inst); err != nil {
			return
		}
		dir := modsDir(i)
		if dir == "" {
			err = ops.Errorf(400, "「%s」没有模组或插件文件夹", i.Name)
			return
		}
		name := filepath.Base(strings.TrimSpace(p.File))
		base := strings.TrimSuffix(name, ".disabled")
		if !strings.HasSuffix(strings.ToLower(base), ".jar") || name != strings.TrimSpace(p.File) {
			err = ops.Errorf(400, "file 应是 %s 文件夹里的 jar 文件名（如 xxx.jar 或 xxx.jar.disabled）", dir)
			return
		}
		on, off := filepath.Join(i.Dir, dir, base), filepath.Join(i.Dir, dir, base+".disabled")
		_, e1 := os.Stat(on)
		_, e2 := os.Stat(off)
		switch {
		case e1 == nil && e2 == nil:
			state = "两份都在"
		case e1 == nil:
			state = "启用"
		case e2 == nil:
			state = "禁用"
		default:
			err = ops.Errorf(404, "%s 文件夹里没有 %s", dir, base)
			return
		}
		if p.Enable {
			from, to = off, on
		} else {
			from, to = on, off
		}
		return
	}
	c.reg.Register(&ops.Op{
		Name: "instance.mods.toggle", Title: "禁用或启用模组", Level: ops.Write,
		Desc: "把 mods（或 plugins）目录里的 jar 改名成 .jar.disabled 来禁用，改回来就是启用；不删文件，可以撤销。重启服务器后生效。",
		Params: withInst(map[string]*ops.Schema{
			"file":   ops.String("jar 文件名（见 instance.mods.list 的 file）").Len(1, 200),
			"enable": ops.Boolean("true 启用，false 禁用"),
		}, "file", "enable"),
		Preview: func(_ context.Context, _ ops.Caller, a ops.Args) (*ops.Plan, error) {
			p, err := bind[toggleArgs](a)
			if err != nil {
				return nil, err
			}
			i, from, to, state, err := toggle(p)
			if err != nil {
				return nil, err
			}
			act := map[bool]string{true: "启用", false: "禁用"}[p.Enable]
			what := filepath.Base(strings.TrimSuffix(to, ".disabled"))
			if m := modinfo.Read(from); m.ID != "" {
				what += fmt.Sprintf("（%s %s）", m.ID, m.Version)
			}
			plan := &ops.Plan{Summary: fmt.Sprintf("%s「%s」的模组 %s", act, i.Name, what),
				Changes: []ops.Change{{What: "文件名", Before: filepath.Base(from), After: filepath.Base(to)}},
				Pre:     map[string]string{"模组文件": state}}
			if state == act {
				plan.Changes = nil
				plan.Summary = fmt.Sprintf("模组 %s 已经是%s的了", what, act)
			}
			if i.Status() != "stopped" {
				plan.Warning = "服务器正在运行：重启后才生效；运行中 jar 被占用时改名会失败，可以先停服"
			}
			return plan, nil
		},
		Run: func(_ context.Context, _ ops.Caller, a ops.Args) (any, error) {
			p, err := bind[toggleArgs](a)
			if err != nil {
				return nil, err
			}
			_, from, to, state, err := toggle(p)
			if err != nil {
				return nil, err
			}
			if state == "两份都在" {
				return nil, ops.Errorf(409, "%s 和 %s 都在，请先手动删掉一份", filepath.Base(from), filepath.Base(to))
			}
			if _, err := os.Stat(from); err != nil {
				return map[string]string{"file": filepath.Base(to), "note": "本来就是这个状态"}, nil
			}
			if err := os.Rename(from, to); err != nil {
				return nil, ops.Errorf(500, "改名失败（服务器运行中 jar 可能被占用，先停服再试）：%v", err)
			}
			return map[string]string{"file": filepath.Base(to)}, nil
		},
	})

	// 插件 / 模组页「已安装」列表里的「删除」（可用性走查 R10）。只许人在界面上点（AI 不能调用，同删除备份、删除服务器）；
	// 服务器必须停着；只认 mods / plugins 文件夹里的一个 jar 文件名，并过 inst.IsControlFile；不真的删，
	// 移进服务器文件夹里的 .minedeck/已删除/ 下面（为什么不进回收站见 inst/modtrash.go），想要回来就挪回去
	type trashArgs struct {
		Inst string `json:"inst"`
		File string `json:"file"`
	}
	c.reg.Register(&ops.Op{
		Name: "instance.mods.delete", Title: "删除插件或模组", Level: ops.HumanOnly,
		Desc: "把 mods（或 plugins）文件夹里的一个 jar 移进服务器文件夹的 .minedeck/已删除/ 下面，能找回；服务器必须停着。",
		Params: withInst(map[string]*ops.Schema{
			"file": ops.String("jar 文件名（见 instance.mods.list 的 file，停用的是 .jar.disabled）").Len(1, 200),
		}, "file"),
		Run: func(_ context.Context, _ ops.Caller, a ops.Args) (any, error) {
			p, err := bind[trashArgs](a)
			if err != nil {
				return nil, err
			}
			i, err := c.get(p.Inst)
			if err != nil {
				return nil, err
			}
			dir := modsDir(i)
			if dir == "" {
				return nil, ops.Errorf(400, "「%s」没有模组或插件文件夹", i.Name)
			}
			to, err := c.Mgr.TrashMod(i.Name, dir, p.File)
			if err != nil {
				return nil, ops.Wrap(400, err)
			}
			return map[string]string{"file": p.File, "movedTo": to, "dir": filepath.Join(filepath.FromSlash(inst.ModTrashDir), dir)}, nil
		},
	})

	type cfgReadArgs struct {
		Inst  string `json:"inst"`
		Path  string `json:"path"`
		Start int    `json:"start"`
		Lines int    `json:"lines"`
	}
	c.reg.Register(&ops.Op{
		Name: "instance.config.read", Title: "读取模组配置文件", Level: ops.Read,
		Desc: "读 config/、defaultconfigs/、<世界>/serverconfig/ 和 plugins/<插件>/ 下的配置文件。path 为空或是目录时列出里面的文件；" +
			"是文件时返回内容（从 start 行起最多 lines 行）。" +
			"代理端根目录的主配置也能读：Velocity 的 velocity.toml、forwarding.secret，Waterfall 的 config.yml。" +
			"这个操作不给 AI 调这些主配置（读文件之前就拒绝，报错不随文件内容变化）。" +
			"已登录的远程管理读不到 forwarding.secret 这类整份密钥的原文，只能看到它在不在和指纹；velocity.toml / config.yml 里的 forwarding-secret 那一行换成 ***。" +
			"config/minedeck 里有 MineDeck 与模组之间的令牌，AI 和远程管理都不能读。" +
			"符号链接、目录联接、硬链接如果实际就是这些文件，远程和 AI 都按那份文件认，不能只看路径上的名字。" +
			"不是文件管理器，服务器文件夹里别的路径一律不读。",
		Params: withInst(map[string]*ops.Schema{
			"path":  ops.String("相对实例目录的路径，如 config/create-common.toml、world/serverconfig；空串列出可读的目录").Len(0, 300),
			"start": ops.Integer("从第几行起（从 1 起），默认 1").Range(1, 1e7),
			"lines": ops.Integer("最多几行，默认 400").Range(1, 2000),
		}),
		Run: func(_ context.Context, caller ops.Caller, a ops.Args) (any, error) {
			p, err := bind[cfgReadArgs](a)
			if err != nil {
				return nil, err
			}
			i, err := c.get(p.Inst)
			if err != nil {
				return nil, err
			}
			roots := configRoots(i)
			if strings.Trim(strings.TrimSpace(p.Path), `/\.`) == "" {
				var out []map[string]any
				for _, r := range roots {
					if st, err := os.Stat(filepath.Join(i.Dir, r)); err == nil && st.IsDir() {
						out = append(out, map[string]any{"path": r, "dir": true})
					}
				}
				if out == nil {
					out = []map[string]any{}
				}
				return map[string]any{"roots": out}, nil
			}
			rel, abs, err := configPath(i, p.Path, false)
			if err != nil {
				return nil, err
			}
			if err := refuseModToken(caller, i, rel, abs); err != nil {
				return nil, err
			}
			kind := proxyFileKind(i, abs, rel)
			if err := refuseProxyMainAI(caller, kind); err != nil {
				return nil, err
			}
			st, err := os.Stat(abs)
			if err != nil {
				return nil, ops.Errorf(404, "没有 %s", rel)
			}
			if st.IsDir() {
				return map[string]any{"path": rel, "files": listConfigs(i.Dir, abs, 500, modTokenHidden(caller))}, nil
			}
			if st.Size() > 1<<20 {
				return nil, ops.Errorf(400, "%s 太大（%s），只读 1 MB 以内的配置文件", rel, fmtSize(st.Size()))
			}
			b, err := os.ReadFile(abs)
			if err != nil {
				return nil, ops.Wrap(500, err)
			}
			full := strings.ReplaceAll(decodeText(b), "\r\n", "\n")
			hash := configHash(full, true, caller.Local)
			// 远程管理看不到整份密钥，也不回字节数（防侧信道）；指纹改用本次启动随机键的 HMAC，
			// 好在整份替换时对上「是不是还是打开时那一版」，又不能拿指纹离线穷举原文。
			// 按实际文件认：plugins 下指回 forwarding.secret 的链接，名字不是密钥也一样不给原文。
			if !caller.Local && kind == ops.ProxyConfigSecret {
				return map[string]any{"path": rel, "secret": true, "exists": true, "hash": hash, "hasBackup": latestBackup(i, rel) != ""}, nil
			}
			view := full
			// 远程读带行内密钥的主配置时，先对全文遮蔽再按行分页：跨多行的 """...""" 密钥从中间某行起读也不会漏出后半段。
			if !caller.Local && kind.InlineSecret() {
				view = ops.RedactForwardingSecretText(view)
			}
			lines := strings.Split(view, "\n")
			start, n := max(p.Start, 1), p.Lines
			if n <= 0 {
				n = 400
			}
			end := min(len(lines), start-1+n)
			content := ""
			if start-1 < len(lines) {
				content = strings.Join(lines[start-1:end], "\n")
			}
			out := map[string]any{"path": rel, "size": st.Size(), "totalLines": len(lines), "start": start, "content": content, "more": end < len(lines), "hash": hash, "hasBackup": latestBackup(i, rel) != ""}
			if kind == ops.ProxyConfigSecret {
				out["secret"] = true
			}
			return out, nil
		},
	})

	type cfgWriteArgs struct {
		Inst    string    `json:"inst"`
		Path    string    `json:"path"`
		Mode    string    `json:"mode"`
		Edits   []cfgEdit `json:"edits"`
		Content *string   `json:"content"`
		Ack     bool      `json:"ack"`
		Base    string    `json:"base"` // 打开时的内容指纹；和现在的文件对不上就拒绝，免得后存的盖掉先存的
	}
	// cfgPlan 一次修改算出来的结果。old、next 是统一成 UTF-8、\n 换行的文本（和读给 AI 看的一样）；
	// 写回时按原文件的编码和换行还原，备份存原文件的字节，撤销时原样写回备份。
	type cfgPlan struct {
		i         *inst.Instance
		rel, abs  string
		old, next string
		exists    bool
		raw, undo []byte // 原文件、要恢复成的那份备份（mode=undo）
		format    textFormat
		kind      ops.ProxyConfigKind
	}
	// plan 算出写完之后的内容。AI 在读文件之前就拒绝，报错不随 find 变化，避免拿报错逐字试出密钥。
	plan := func(p cfgWriteArgs, caller ops.Caller) (pl cfgPlan, err error) {
		if pl.i, err = c.get(p.Inst); err != nil {
			return
		}
		i := pl.i
		if pl.rel, pl.abs, err = configPath(i, p.Path, true); err != nil {
			return
		}
		if err = refuseModToken(caller, i, pl.rel, pl.abs); err != nil {
			return
		}
		pl.kind = proxyFileKind(i, pl.abs, pl.rel)
		if err = refuseProxyMainAI(caller, pl.kind); err != nil {
			return
		}
		// 硬链接、文件符号链接：替换只会换掉这个名字，原来的那份还在，而且新文件不再被认成主配置，正文就会漏出去。
		// 目录联接解开以后还是原来的那一个目录项，照常写。
		if writeWouldDetach(i, pl.abs) {
			err = ops.Errorf(400, "这个路径是代理端主配置的另一个链接，请改原来的那份文件")
			return
		}
		// 整份密钥对远程只能整份替换。edit 的报错以前会随 find 变成「找不到 / 出现几次 / 恰好一次」，
		// 恰好一次还会把文件改掉，可以逐字试出原文。这里在读内容、对照 find 之前就拒绝，哪种 find 都是同一句。
		if !caller.Local && pl.kind == ops.ProxyConfigSecret && (p.Mode == "" || p.Mode == "edit") {
			err = ops.Errorf(400, "远程管理不能逐处修改整份转发密钥，只能整份替换")
			return
		}
		// 改之前的备份、撤销用的备份都在 .minedeck/config-backups 里：它被换成指到外面的目录联接的话，
		// 备份会写到外面去，清理旧备份、撤销时还会删外面的文件。真实落点也要在服务器文件夹里
		if realInside(i.Dir, backupDir(i)) != nil {
			err = ops.Errorf(400, "放配置备份的文件夹指到了服务器文件夹外面，或者查不清在哪里，没有修改")
			return
		}
		rel := pl.rel
		b, rerr := os.ReadFile(pl.abs)
		pl.exists = rerr == nil
		if pl.exists {
			pl.raw, pl.format = b, sniffText(b)
			pl.old = pl.format.decode(b)
		}
		exists, old := pl.exists, pl.old
		switch p.Mode {
		case "", "edit":
			if !exists {
				err = ops.Errorf(404, "没有 %s；新建文件请用 mode=replace", rel)
				return
			}
			if len(p.Edits) == 0 {
				err = ops.Errorf(400, "edits 不能为空")
				return
			}
			corpus := old
			// 远程改主配置时，对照的是遮过密钥的文本。find 落在密钥原文里时，和文件里根本没有这段一样，报错不泄漏、也不会改到那一行。
			if !caller.Local && pl.kind.InlineSecret() {
				corpus = ops.RedactForwardingSecretText(old)
			}
			if pl.next, err = applyCfgEdits(corpus, p.Edits); err != nil {
				return
			}
			if !caller.Local && pl.kind.InlineSecret() {
				pl.next = ops.RestoreUnchangedForwardingSecrets(old, pl.next)
			}
		case "replace":
			if p.Content == nil {
				err = ops.Errorf(400, "mode=replace 时要给 content")
				return
			}
			pl.next = *p.Content
			// 界面把编辑框全文写回。远程编辑框里的密钥行是 ***，没改过的要留磁盘上的原文，不能把 *** 写进文件。
			if !caller.Local && pl.kind.InlineSecret() {
				pl.next = ops.RestoreUnchangedForwardingSecrets(old, pl.next)
			}
		case "reset":
			if pl.kind != ops.ProxyConfigOther {
				err = ops.Errorf(400, "代理端主配置不能在这里删除")
				return
			}
			if !exists {
				err = ops.Errorf(404, "没有 %s，不用恢复默认", rel)
				return
			}
			pl.next = ""
		case "undo":
			bk := latestBackup(i, rel)
			if bk == "" {
				err = ops.Errorf(404, "%s 没有 MineDeck 留下的备份，撤销不了", rel)
				return
			}
			b, berr := readBackupInside(i, bk)
			if berr != nil {
				err = ops.Wrap(500, berr)
				return
			}
			pl.undo, pl.next = b, sniffText(b).decode(b)
		default:
			err = ops.Errorf(400, "mode 只能是 edit、replace、reset、undo")
			return
		}
		if p.Mode != "reset" && p.Mode != "undo" {
			if bad := placeholders(old, pl.next); bad != "" {
				err = ops.Errorf(400, "新内容里有 MineDeck 替换掉的隐私占位符（%s），不能原样写回；只改需要改的那几行（用 edits）", bad)
				return
			}
			_, err = pl.format.encode(pl.next) // GBK 的文件写不进 GBK 表示不了的字：提案阶段就报出来
		}
		return
	}
	c.reg.Register(&ops.Op{
		Name: "instance.config.write", Title: "修改模组配置文件", Level: ops.Write,
		Desc: "改 config/、defaultconfigs/、<世界>/serverconfig/ 或 plugins/<插件>/ 下的配置文件，改之前自动备份原文件，可以撤销。" +
			"mode：edit（默认，按 edits 逐处替换，每处的 find 要和文件里一字不差且只出现一次）、replace（用 content 整体替换或新建）、" +
			"reset（备份后删掉，让模组下次启动时重新生成默认配置）、undo（恢复到上一次修改之前）。" +
			"代理端根目录的主配置（Velocity 的 velocity.toml、forwarding.secret，Waterfall 的 config.yml）同样能改，规则一样：先备份，可以撤销，但不能 reset 删掉。" +
			"这个操作不给 AI 改这些主配置（读文件之前就拒绝）；config/minedeck 里有 MineDeck 与模组之间的令牌，AI 和远程管理都不能改。不是文件管理器，白名单以外的路径一律不写。" +
			"forwarding.secret 这类整份都是密钥的文件，远程管理要带 ack=true，表示界面上问过；ack 本身不是防线，远程本来就读不到原文、只能整份换，不能用 edit 逐处改。" +
			"保存 velocity.toml / config.yml 时，没改过的 forwarding-secret 行留着磁盘上的原文，不会把 *** 写进去。远程的提案对比也不带密钥原文。" +
			"给了 base（打开时的内容指纹）且和现在的文件对不上就拒绝。",
		Params: withInst(map[string]*ops.Schema{
			"path": ops.String("相对实例目录的路径，如 config/create-common.toml").Len(1, 300),
			"mode": ops.String("edit、replace、reset、undo，默认 edit").OneOf("", "edit", "replace", "reset", "undo"),
			"edits": ops.Array("逐处替换", ops.Object(map[string]*ops.Schema{
				"find":    ops.String("文件里的原文（一字不差，只出现一次）").Len(1, 20000),
				"replace": ops.String("换成的内容").Len(0, 20000),
			}, "find", "replace")).MaxLen(20),
			"content": ops.String("mode=replace 时的完整新内容").Len(0, 500000),
			"ack":     ops.Boolean("确认要修改转发密钥。远程管理改 forwarding.secret 这类文件时必须为 true；它只表示界面问过，不是另一道防线"),
			"base":    ops.String("打开时读到的内容指纹。和磁盘上现在的对不上就拒绝，免得后保存的盖掉先保存的").Len(0, 80),
		}, "path"),
		PrepareLog: func(args ops.Args, res any, err error) ops.Args {
			return c.prepareProxyConfigLog(args, res, err)
		},
		Preview: func(_ context.Context, caller ops.Caller, a ops.Args) (*ops.Plan, error) {
			p, err := bind[cfgWriteArgs](a)
			if err != nil {
				return nil, err
			}
			cp, err := plan(p, caller)
			if err != nil {
				return nil, err
			}
			if err := refuseSecretWithoutAck(caller, cp.kind, p.Ack); err != nil {
				return nil, err
			}
			i, rel, old, next, exists := cp.i, cp.rel, cp.old, cp.next, cp.exists
			pl := &ops.Plan{Pre: map[string]string{rel: configHash(old, exists, caller.Local)}}
			diff, showDiff := remotePlanDiff(caller.Local, cp.kind, old, next)
			switch p.Mode {
			case "reset":
				pl.Summary = fmt.Sprintf("恢复「%s」的 %s 为默认：先备份，再删掉它，模组下次启动时重新生成", i.Name, rel)
			case "undo":
				pl.Summary = fmt.Sprintf("撤销「%s」的 %s 上一次的修改（恢复到 MineDeck 留下的备份）", i.Name, rel)
				if showDiff && diff != "" {
					pl.Diff = diff
				}
			default:
				pl.Summary = fmt.Sprintf("修改「%s」的 %s（先备份原文件，可以撤销）", i.Name, rel)
				if !exists {
					pl.Summary = fmt.Sprintf("新建「%s」的 %s", i.Name, rel)
				}
				if showDiff && diff != "" {
					pl.Diff = diff
				}
				if old == next {
					pl.Summary += "：内容没有变化"
				}
			}
			if i.Status() != "stopped" {
				pl.Warning = "服务器正在运行：多数模组要重启后才读新配置，有的还会在关服时把旧值写回，最好先停服再改"
			}
			return pl, nil
		},
		Run: func(ctx context.Context, caller ops.Caller, a ops.Args) (any, error) {
			p, err := bind[cfgWriteArgs](a)
			if err != nil {
				return nil, err
			}
			// 能改的位置里有 <世界>/serverconfig/：换地图到一半时世界目录正在搬，不能往里写；改的这段时间也不让换地图开始。
			// 登记要在读文件之前：解析路径、读原文件、算新内容、备份、写回，整个过程都得登记着。
			// 上一版是算完才登记，读和写之间换地图能整个做完，结果按旧地图的配置算出来的内容写进了新地图
			// （2026-11-14 Codex 第二轮复审阻挡项 1）
			current, err := c.get(p.Inst)
			if err != nil {
				return nil, err
			}
			release, err := c.Mgr.UseWorldInstance(current, "修改配置文件")
			if err != nil {
				return nil, err
			}
			defer release()
			// 同一台服务器的配置文件修改排队做：读原文件、算新内容、备份、写回是一整段，两个同时改同一个文件时，
			// 后写的不能拿着改之前读到的内容把先写的盖掉。按服务器排队而不是按文件：同一个文件可以有几种写法（大小写、联接）
			unlock, err := inst.LockKeyContext(ctx, "config|"+p.Inst)
			if err != nil {
				return nil, err
			}
			defer unlock()
			cp, err := plan(p, caller)
			if err != nil {
				return nil, err
			}
			if err := refuseSecretWithoutAck(caller, cp.kind, p.Ack); err != nil {
				return nil, err
			}
			if p.Base != "" && p.Mode != "undo" && p.Base != configHash(cp.old, cp.exists, caller.Local) {
				return nil, ops.Errorf(409, "这份配置在别处改过了，请重新打开后再改")
			}
			if cfgPlannedHook != nil {
				cfgPlannedHook()
			}
			i, rel, abs := cp.i, cp.rel, cp.abs
			res := map[string]any{"path": rel, "mode": map[bool]string{true: p.Mode, false: "edit"}[p.Mode != ""]}
			if cp.exists && p.Mode != "undo" {
				bk, err := backupConfig(i, rel, cp.raw)
				if err != nil {
					return nil, ops.Errorf(500, "备份原文件失败，没有修改：%v", err)
				}
				res["backup"] = bk
			}
			if cp.exists && p.Mode == "undo" {
				// 另留一份现在的内容，不进撤销队列：恢复会删掉用掉的那份备份，不留的话外部改过的内容就找不回来
				kept, err := keepBeforeUndo(i, rel, cp.raw)
				if err != nil {
					return nil, ops.Errorf(500, "留存当前内容失败，没有恢复：%v", err)
				}
				res["kept"] = kept
			}
			res["lines"] = lineChange(cp.old, cp.next)
			switch p.Mode {
			case "reset":
				if err := os.Remove(abs); err != nil {
					return nil, ops.Wrap(500, err)
				}
			default:
				if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
					return nil, ops.Wrap(500, err)
				}
				data := cp.undo // 撤销：原样写回那份备份
				if p.Mode != "undo" {
					if data, err = cp.format.encode(cp.next); err != nil {
						return nil, err
					}
				}
				if err := writeAtomic(abs, data); err != nil {
					return nil, ops.Wrap(500, err)
				}
				if p.Mode == "undo" {
					_ = os.Remove(latestBackup(i, rel)) // 用掉的备份删掉：再撤销一次就回到更早的那份
				}
				res["hasBackup"] = latestBackup(i, rel) != ""
				// 按真正写进磁盘的字节解码并统一换行后再算新指纹，确保含 CRLF / BOM / GBK 时与下一次读接口分毫不差。
				writtenFull := strings.ReplaceAll(decodeText(data), "\r\n", "\n")
				res["hash"] = configHash(writtenFull, true, caller.Local)
			}
			return res, nil
		},
	})
}

var configExts = map[string]bool{".toml": true, ".json": true, ".json5": true, ".jsonc": true, ".yml": true, ".yaml": true, ".cfg": true,
	".conf": true, ".properties": true, ".txt": true, ".ini": true, ".snbt": true}

// configRoots 可以读写的配置目录（相对实例目录）。
func configRoots(i *inst.Instance) []string {
	level := "world"
	if p, err := serverprops.LoadProps(i.PropsPath()); err == nil {
		if v, ok := p.Get("level-name"); ok && strings.TrimSpace(v) != "" && !strings.ContainsAny(v, `/\:`) {
			level = strings.TrimSpace(v)
		}
	}
	return []string{"config", "defaultconfigs", level + "/serverconfig", "plugins"}
}

// proxyMainSpec 查 ops.ProxyMainFiles 总表：是不是这台代理端根目录里允许读写的主配置。
// 精确到文件名与归属核心，游戏服即使文件夹里碰巧有同名文件也不算。
func proxyMainSpec(i *inst.Instance, clean string) (ops.ProxyMainFileSpec, bool) {
	if i == nil || mcsrc.KindOf(i.Core) != mcsrc.KindProxy {
		return ops.ProxyMainFileSpec{}, false
	}
	spec, ok := ops.LookupProxyMainFile(clean)
	if !ok || mcsrc.Core(spec.Core) != i.Core {
		return ops.ProxyMainFileSpec{}, false
	}
	return spec, true
}

// proxyMainFile 是不是这台代理端根目录里允许读写的主配置。
func proxyMainFile(i *inst.Instance, clean string) bool {
	_, ok := proxyMainSpec(i, clean)
	return ok
}

// refuseProxyMainAI 在读文件之前拒绝 AI 读写代理端主配置。
// 名字对上、或者真实落点和主配置是同一个文件（plugins 下的链接、硬链接），都是同一句报错，不随文件内容变化。
// 读本机文件的另一个工具（file_read）不走这里：forwarding.secret 与 .minedeck/config-backups/ 在那边单独拦住。
func refuseProxyMainAI(c ops.Caller, kind ops.ProxyConfigKind) error {
	if c.Source.Human() || kind == ops.ProxyConfigOther {
		return nil
	}
	return ops.Errorf(403, "代理端主配置只能在界面里查看和修改")
}

// proxyFileKind 远程读写与 AI 拦截按这个结果决定。
// 先按文件身份（os.SameFile）查表：plugins 下指回根目录主配置的符号链接、目录联接、硬链接，就算请求路径名字不同也按那份文件认；
// 文件尚未生成时再按请求路径查表。
func proxyFileKind(i *inst.Instance, abs, rel string) ops.ProxyConfigKind {
	if k := inodeKind(i, abs); k != ops.ProxyConfigOther {
		return k
	}
	if spec, ok := proxyMainSpec(i, rel); ok {
		return spec.Kind
	}
	return ops.ProxyConfigOther
}

// inodeSpec abs 和这台服务器根目录里三份主配置之一是不是同一个文件（按 os.SameFile）。对不上或文件还不存在时返回 false。
// 这里不看核心、也不分代理端和游戏服（和这个 PR 之前一样）：根目录里有这几个名字的文件、又被链接到别处时，
// 宁可照旧拦住 AI、对远程遮住密钥。按请求路径认主配置（proxyMainSpec）才只认这台代理端自己的核心。
func inodeSpec(i *inst.Instance, abs string) (ops.ProxyMainFileSpec, bool) {
	if i == nil {
		return ops.ProxyMainFileSpec{}, false
	}
	for _, spec := range ops.ProxyMainFiles {
		if sameFileAs(abs, filepath.Join(i.Dir, spec.Name)) {
			return spec, true
		}
	}
	return ops.ProxyMainFileSpec{}, false
}

// inodeKind 返回 abs 按文件身份对应的代理端主配置种类；对不上就是 ProxyConfigOther。
func inodeKind(i *inst.Instance, abs string) ops.ProxyConfigKind {
	if spec, ok := inodeSpec(i, abs); ok {
		return spec.Kind
	}
	return ops.ProxyConfigOther
}

// writeWouldDetach 往这个路径写会不会换成另一个文件，从而不再和主配置或密钥是同一个文件。
// 末级是符号链接、或者硬链接（解开后的路径和根目录里那份不一样）就是。查不清也当成会，宁可不写。
func writeWouldDetach(i *inst.Instance, abs string) bool {
	spec, ok := inodeSpec(i, abs)
	if !ok {
		return false
	}
	st, err := os.Lstat(abs)
	if err != nil || st.Mode()&os.ModeSymlink != 0 {
		return true
	}
	real, err := inst.RealPathStrict(abs)
	if err != nil {
		return true
	}
	target, err := inst.RealPathStrict(filepath.Join(i.Dir, spec.Name))
	if err != nil {
		return true
	}
	return !inst.SameReal(real, target)
}

func sameFileAs(path, canonical string) bool {
	a, err := os.Stat(path)
	if err != nil || !a.Mode().IsRegular() {
		return false
	}
	b, err := os.Stat(canonical)
	if err != nil || !b.Mode().IsRegular() {
		return false
	}
	return os.SameFile(a, b)
}

// refuseSecretWithoutAck 已登录的远程管理改整份密钥文件时要带 ack。ack 只表示界面问过，不是另一道防线：
// 远程本来就读不到原文。本机不强制这个参数。普通 toml/yml 不用。别名路径指到密钥文件时同样要确认。
func refuseSecretWithoutAck(c ops.Caller, kind ops.ProxyConfigKind, ack bool) error {
	if c.Local || ack || kind != ops.ProxyConfigSecret {
		return nil
	}
	return ops.Errorf(400, "修改转发密钥需要确认")
}

type cfgEdit struct {
	Find    string `json:"find"`
	Replace string `json:"replace"`
}

// applyCfgEdits 按 edits 逐处替换。find 要和 text 里一字不差且只出现一次。text 是什么由调用方决定：
// 本机用原文，远程改带行内密钥的主配置时用遮过的文本，避免拿「找不到 / 出现几次」试出密钥。
func applyCfgEdits(text string, edits []cfgEdit) (string, error) {
	next := text
	for k, e := range edits {
		switch n := strings.Count(next, e.Find); {
		case e.Find == "":
			return "", ops.Errorf(400, "第 %d 处修改的 find 是空的", k+1)
		case n == 0 && placeholders("", e.Find) != "":
			return "", ops.Errorf(400, "第 %d 处修改：原文里有 MineDeck 隐藏掉的内容（***、<用户名> 这类），换一段不含它们的原文", k+1)
		case n == 0:
			return "", ops.Errorf(400, "第 %d 处修改：文件里找不到要替换的原文（要和文件里一字不差，包括空格和引号）", k+1)
		case n > 1:
			return "", ops.Errorf(400, "第 %d 处修改：要替换的原文出现了 %d 次，多带几个字，让它只出现一次", k+1, n)
		}
		next = strings.Replace(next, e.Find, e.Replace, 1)
	}
	return next, nil
}

// remotePlanDiff 远程提案里的对比。整份密钥不放正文；主配置先把转发密钥遮成 ***，前后文里也不会露出原文。
// 本机照旧看得到原文。show 为 false 时不要把 diff 放进提案。
func remotePlanDiff(local bool, kind ops.ProxyConfigKind, old, next string) (diff string, show bool) {
	if !local && kind == ops.ProxyConfigSecret {
		return "", false
	}
	if !local && kind.InlineSecret() {
		old = ops.RedactForwardingSecretText(old)
		next = ops.RedactForwardingSecretText(next)
	}
	return ops.LineDiff(old, next, 3, 300), true
}

// configPath 检查并解析配置文件的路径：只能在 configRoots 下面，或是这台代理端的主配置文件，
// 不能往上跳、不能是绝对路径、不能经符号链接跑出实例目录；
// 文件（file 为 true 时必须是文件）的扩展名要在白名单里（代理端主配置按文件名放行，forwarding.secret 没有常见扩展名）。
// plugins 下只认插件自己的子目录（不碰 jar）。
func configPath(i *inst.Instance, p string, file bool) (rel, abs string, err error) {
	clean, okPath := ops.CleanConfigRel(p)
	if !okPath {
		return "", "", ops.Errorf(400, "路径不对：要写相对服务器文件夹的路径，如 config/xxx.toml")
	}
	if !proxyMainFile(i, clean) {
		ok := false
		for _, r := range configRoots(i) {
			if clean == r || strings.HasPrefix(clean, r+"/") {
				ok = true
				// plugins 下只认插件自己的文件夹（plugins/<插件>/…），直接放在 plugins 里的是 jar，不碰
				sub := strings.TrimPrefix(clean, "plugins/")
				if r == "plugins" && clean != "plugins" && !strings.Contains(sub, "/") && (file || filepath.Ext(sub) != "") {
					return "", "", ops.Errorf(400, "plugins 下只能读写插件自己文件夹里的配置，如 plugins/Essentials/config.yml")
				}
			}
		}
		if !ok {
			return "", "", ops.Errorf(400, "只能读写 %s 下的配置文件", strings.Join(configRoots(i), "、"))
		}
		ext := strings.ToLower(filepath.Ext(clean))
		if (file || ext != "") && !configExts[ext] {
			if file || !isDir(filepath.Join(i.Dir, filepath.FromSlash(clean))) {
				return "", "", ops.Errorf(400, "不是配置文件（只认 .toml .json .yml .cfg .properties .txt 等）：%s", clean)
			}
		}
	}
	abs = filepath.Join(i.Dir, filepath.FromSlash(clean))
	// 目录联接、符号链接：解开以后的真实落点必须还在实例目录里。查不清的不放行（v3.1.0 正式版前检查 B-9：
	// 以前这一步出错就跳过检查，服务器文件夹里有一个指到外面的目录联接，就能顺着它读写到外面去）。
	// 上一级文件夹也要在里面：写的时候临时文件建在上一级、替换和删除的是上一级里的这一项，上一级是指到外面的联接、
	// 末级又是指回来的符号链接时，只看末级会放过去（Codex 复审 beta.3 第四轮）
	err = realInside(i.Dir, abs)
	if err == nil {
		err = realInside(i.Dir, filepath.Dir(abs))
	}
	switch {
	case errors.Is(err, errOutside):
		return "", "", ops.Errorf(400, "路径不对：指到了服务器文件夹外面")
	case err != nil:
		return "", "", ops.Errorf(400, "查不清这个路径实际指到哪里（可能是断掉的目录联接），没有读写")
	}
	return clean, abs, nil
}

var errOutside = errors.New("真实落点在服务器文件夹外面")

// realInside p 的真实落点（解开目录联接、符号链接以后）在不在 root 里面：在返回 nil，不在返回 errOutside，
// 查不清（root 或 p 解不开）返回 inst.ErrRealPath。p 还不存在时按它还在的那一级上层算，新建文件也管得住。
// 不用 filepath.EvalSymlinks：Go 1.23 起它在 Windows 上不解开目录联接，经过联接的路径直接报错。
func realInside(root, p string) error {
	r, err := inst.RealPathStrict(root)
	if err != nil {
		return err
	}
	real, err := inst.RealPathStrict(p)
	if err != nil {
		return err
	}
	if rel, err := filepath.Rel(r, real); err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || !inst.InsideReal(r, real) {
		return errOutside
	}
	return nil
}

func isDir(p string) bool { st, err := os.Stat(p); return err == nil && st.IsDir() }

// listConfigs 列出目录下（最多四层）的配置文件。skip 说不列的（相对 base、正斜杠）跳过，是文件夹就不进去。
func listConfigs(base, dir string, limit int, skip func(rel string) bool) []map[string]any {
	out := []map[string]any{}
	_ = filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil || len(out) >= limit {
			return filepath.SkipDir
		}
		rel, _ := filepath.Rel(dir, p)
		r, _ := filepath.Rel(base, p)
		if skip(filepath.ToSlash(r)) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			if strings.Count(rel, string(filepath.Separator)) >= 3 {
				return filepath.SkipDir
			}
			return nil
		}
		if !configExts[strings.ToLower(filepath.Ext(p))] {
			return nil
		}
		st, err := d.Info()
		if err != nil {
			return nil
		}
		out = append(out, map[string]any{"path": filepath.ToSlash(r), "size": st.Size()})
		return nil
	})
	return out
}

// placeholders 新内容里有没有 MineDeck 给 AI 看的脱敏占位符（原文里本来没有的）：有的话说明 AI 把脱敏后的内容原样写回了。
var secretLineRe = regexp.MustCompile(`(?im)^\s*[\w.\-]*(password|passwd|secret|token|api[_-]?key|credential)[\w.\-]*\s*[=:]\s*["']?\*\*\*["']?\s*$`)

func placeholders(old, next string) string {
	var bad []string
	for _, ph := range []string{"<用户名>", "<局域网IP>", "<程序目录>", "<令牌>", "<计算机名>"} {
		if strings.Contains(next, ph) && !strings.Contains(old, ph) {
			bad = append(bad, ph)
		}
	}
	if len(secretLineRe.FindAllString(next, -1)) > len(secretLineRe.FindAllString(old, -1)) {
		bad = append(bad, "***")
	}
	return strings.Join(bad, "、")
}

// remoteConfigHashKey 程序启动时用 crypto/rand 生成的 32 字节随机键。
// 远程读写配置时用它算 HMAC-SHA256 指纹：同一次运行内保持一致（带着 hash 作为 base 保存能对上），
// 又无法拿远程指纹离线穷举整份 forwarding.secret 或 velocity.toml 里的行内密钥。
var remoteConfigHashKey = func() []byte {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic("catalog: 生成配置指纹随机键失败：" + err.Error())
	}
	return b
}()

// configHash 计算配置文件内容指纹：文件不存在回 "无"；本机回 SHA-256 十六进制；远程回带启动随机键的 HMAC-SHA256 十六进制。
func configHash(s string, exists, local bool) string {
	if !exists {
		return "无"
	}
	if local {
		sum := sha256.Sum256([]byte(s))
		return hex.EncodeToString(sum[:])
	}
	mac := hmac.New(sha256.New, remoteConfigHashKey)
	mac.Write([]byte(s))
	return hex.EncodeToString(mac.Sum(nil))
}

// backupDir 实例的配置备份目录。
func backupDir(i *inst.Instance) string { return filepath.Join(i.Dir, ".minedeck", "config-backups") }

// maxKeptBackups 恢复前另存的 .kept~ 副本每份配置最多保留份数（与 backupConfig 一致）。
const maxKeptBackups = 20

var keptTimeRe = regexp.MustCompile(`^\d{8}-\d{6}\.\d{3}$`)

// cleanKeptBackups 清理同一份配置多余的旧 .kept~ 副本，保留最近 maxKeptBackups 份。
// 仅在 backupDir 真实落点仍在实例目录内时操作，严格匹配 "<key>.kept~YYYYMMDD-HHMMSS.mmm" 且删除前用 os.Lstat 确认为普通文件；
// 单条清理失败只忽略，不影响已完成的主恢复流程。
func cleanKeptBackups(i *inst.Instance, rel string) {
	dir := backupDir(i)
	if realInside(i.Dir, dir) != nil {
		return
	}
	key := backupKey(rel)
	prefix := key + ".kept~"
	ents, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	var all []string
	for _, e := range ents {
		if !e.Type().IsRegular() {
			continue
		}
		name := e.Name()
		if !strings.HasPrefix(name, prefix) {
			continue
		}
		if keptTimeRe.MatchString(strings.TrimPrefix(name, prefix)) {
			all = append(all, filepath.Join(dir, name))
		}
	}
	if len(all) <= maxKeptBackups {
		return
	}
	sort.Strings(all)
	for _, target := range all[:len(all)-maxKeptBackups] {
		if st, err := os.Lstat(target); err == nil && st.Mode().IsRegular() {
			_ = os.Remove(target)
		}
	}
}

// keepBeforeUndo 恢复之前把现在的内容另存一份。名字不用「路径~时间」，撤销队列认不出它，再撤销一次不会把它当成上一份。
// 写完后顺手清理同一配置超出最近 20 份的旧 .kept~ 副本；返回正斜杠相对实例目录的路径（.minedeck/config-backups/...），不返回宿主机绝对路径。
func keepBeforeUndo(i *inst.Instance, rel string, content []byte) (string, error) {
	dir := backupDir(i)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	key := backupKey(rel)
	name := key + ".kept~" + configBackupNow().Format("20060102-150405.000")
	if err := atomicfile.WriteProtected(filepath.Join(dir, name), content, 0o644); err != nil {
		return "", err
	}
	cleanKeptBackups(i, rel)
	return ".minedeck/config-backups/" + name, nil
}

// lineChange 两段文本差了多少行，只给操作记录看，不带正文。
func lineChange(old, next string) string {
	d := ops.LineDiff(old, next, 0, 0)
	plus, minus := 0, 0
	for _, line := range strings.Split(d, "\n") {
		switch {
		case strings.HasPrefix(line, "+ "):
			plus++
		case strings.HasPrefix(line, "- "):
			minus++
		}
	}
	if plus == 0 && minus == 0 {
		return "0 行"
	}
	return fmt.Sprintf("+%d −%d 行", plus, minus)
}

// prepareProxyConfigLog 代理端主配置和密钥文件的操作记录只留路径、模式和行数变化，不留正文。
// 操作记录去正文的两处分工：
//   - 此处（Op.PrepareLog）：处理实际执行的写操作，结合实例按路径与文件身份（inodeKind）识别链接别名，并附上行数变化 lines；
//     writeWouldDetach 已在写之前拒掉硬链接与文件符号链接，目录联接/目录符号链接写完仍指回原主配置，直接按路径与文件身份判断即可。
//   - ops.redactArgs：面向不经过 PrepareLog 的记录路径（如提案 propose / 拒绝 reject / 作废 void，以及直接调用 Record），按规范路径兜底去掉 content / edits。
func (c *cat) prepareProxyConfigLog(args ops.Args, res any, _ error) ops.Args {
	var lines string
	if m, ok := res.(map[string]any); ok {
		lines, _ = m["lines"].(string)
	}
	var obj map[string]any
	if json.Unmarshal(args, &obj) != nil || obj == nil {
		return args
	}
	raw, _ := obj["path"].(string)
	clean, ok := ops.CleanConfigRel(raw)
	// 路径清不干净的（跳出上级、绝对路径、盘符）认不出是哪份文件，写入也一定会被拒：正文一律不留
	strip := !ok || ops.ProxyMainLogPath(clean)
	if !strip {
		if name, _ := obj["inst"].(string); name != "" {
			if i, err := c.get(name); err == nil {
				abs := filepath.Join(i.Dir, filepath.FromSlash(clean))
				strip = inodeKind(i, abs) != ops.ProxyConfigOther || isModToken(i, clean, abs)
			}
		}
	}
	if !strip {
		return args
	}
	out := map[string]any{"path": raw}
	if instName, _ := obj["inst"].(string); instName != "" {
		out["inst"] = instName
	}
	if mode, _ := obj["mode"].(string); mode != "" {
		out["mode"] = mode
	}
	if lines != "" {
		out["lines"] = lines
	}
	return ops.ArgsOf(out)
}

var unsafeName = regexp.MustCompile(`[^\w.\-]+`)

// backupKey 一个配置文件的备份名用的前缀。路径只由字母、数字、下划线、点、横线组成（再加斜杠）时照旧是「斜杠换成 __」，
// 和以前留下的备份同名，撤销照常找得到。别的路径（中文、空格、本身带 __ 的）以前把这些字整段换成 _，两份不同的配置会撞成同一个名字，
// 恢复上一份可能拿另一个文件的内容盖上来（PR #52 复审记下的主线问题，文件管理能编辑任意路径以后更容易碰上）：
// 这种在后面加上「#」和路径的短哈希，「#」本身不会出现在照旧的名字里，两种名字也不会互相撞（2026-12-16）。
//
// 照旧的那种名字只给「换回去不会有歧义」的路径：不带 __、斜杠两边没有下划线（config/a_/b.yml 和 config/a/_b.yml 都会成
// config__a___b.yml）；文件名不以 .kept 结尾（不然「x.kept」的备份前缀「x.kept~」正好是 x 的恢复前留存「x.kept~时间」，
// 恢复上一份会把另一个文件留存的内容拿过来，2026-12-17 Codex 复审）。名字太长的截短再加哈希，免得超过一段 255 字节。
func backupKey(rel string) string {
	flat := strings.ReplaceAll(rel, "/", "__")
	key := unsafeName.ReplaceAllString(flat, "_")
	plain := key == flat && !strings.Contains(rel, "__") && !strings.Contains(rel, "_/") && !strings.Contains(rel, "/_") &&
		!strings.HasSuffix(strings.ToLower(rel), ".kept") && len(key) <= maxBackupKey
	if plain {
		return key
	}
	if len(key) > maxBackupKey {
		key = key[:maxBackupKey]
	}
	sum := sha256.Sum256([]byte(rel))
	return key + "#" + hex.EncodeToString(sum[:4])
}

// maxBackupKey 备份名里可读的那一段最长多少字节：后面还要接「#哈希」「.kept~时间」，一段文件名不能超过 255。
const maxBackupKey = 180

// configBackupNow 备份名里的时间，测试里换成固定的，好预先在那个名字上放东西。
var configBackupNow = time.Now

// backupConfig 备份一份配置文件：<实例>/.minedeck/config-backups/<路径>~<时间>，同一个文件最多留 20 份。返回备份的相对路径。
func backupConfig(i *inst.Instance, rel string, content []byte) (string, error) {
	dir := backupDir(i)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	key := backupKey(rel)
	name := key + "~" + configBackupNow().Format("20060102-150405.000")
	// 名字带到毫秒，但不保证是新文件：已有同名的（比如外面某个文件的硬链接）时，原地写会改到外面那份，
	// 所以用替换写（A11）。Windows 和 Mac 上只读的照旧报错不覆盖，和以前的 os.WriteFile 一样（Linux 的替换就是改名，只读的也会被换掉）。
	r, _ := filepath.Rel(i.Dir, filepath.Join(dir, name))
	if err := atomicfile.WriteProtected(filepath.Join(dir, name), content, 0o644); err != nil {
		return "", fmt.Errorf("写 %s 失败：%w", filepath.ToSlash(r), err)
	}
	if all := backupsOf(i, rel); len(all) > 20 {
		for _, old := range all[:len(all)-20] {
			_ = os.Remove(old)
		}
	}
	return filepath.ToSlash(r), nil
}

// backupsOf 一个配置文件的全部备份，从旧到新。
func backupsOf(i *inst.Instance, rel string) []string {
	key := backupKey(rel) + "~"
	ents, _ := os.ReadDir(backupDir(i))
	var out []string
	for _, e := range ents {
		// 只认普通文件：MineDeck 留的备份不会是链接，指到外面的符号链接不当备份（Codex 复审 beta.3 第四轮）
		if e.Type().IsRegular() && strings.HasPrefix(e.Name(), key) {
			out = append(out, filepath.Join(backupDir(i), e.Name()))
		}
	}
	sort.Strings(out) // 名字里的时间可以按字典序排
	return out
}

// readBackupInside 读一份配置备份：按打开以后的句柄核对它实际在服务器文件夹里、是普通文件，读的就是核对过的那一个。
func readBackupInside(i *inst.Instance, bk string) ([]byte, error) {
	f, err := inst.OpenFileInside(bk, i.Dir)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if st, err := f.Stat(); err != nil || !st.Mode().IsRegular() {
		return nil, fmt.Errorf("这份备份不是普通文件")
	}
	return io.ReadAll(f)
}

func latestBackup(i *inst.Instance, rel string) string {
	if all := backupsOf(i, rel); len(all) > 0 {
		return all[len(all)-1]
	}
	return ""
}

// textFormat 配置文件原来的编码和换行。读给 AI 看时统一成 UTF-8 和 \n，写回时照原样还原：
// 不把 GBK 的配置改成 UTF-8（老版本 Java 在中文 Windows 上默认按 GBK 读插件配置），不丢 BOM，Windows 换行不变成 \n。
type textFormat struct{ gbk, bom, crlf bool }

var utf8BOM = []byte("\xef\xbb\xbf")

func sniffText(b []byte) textFormat {
	body := bytes.TrimPrefix(b, utf8BOM)
	return textFormat{gbk: !utf8.Valid(body), bom: len(body) < len(b), crlf: bytes.Contains(body, []byte("\r\n"))}
}

func (f textFormat) decode(b []byte) string { return strings.ReplaceAll(decodeText(b), "\r\n", "\n") }

func (f textFormat) encode(s string) ([]byte, error) {
	if f.crlf {
		s = strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\n", "\r\n")
	}
	if f.gbk {
		b, err := simplifiedchinese.GBK.NewEncoder().Bytes([]byte(s))
		if err != nil {
			return nil, ops.Errorf(400, "原文件是 GBK 编码，新内容里有 GBK 表示不了的字（如表情符号），写不进去")
		}
		return b, nil
	}
	if f.bom {
		return append(append([]byte{}, utf8BOM...), s...), nil
	}
	return []byte(s), nil
}

// cfgPlannedHook 测试用：改配置文件的操作读完原文件、算好新内容、还没写回的那一刻调用。
var cfgPlannedHook func()

// writeAtomic 先写临时文件再改名，写到一半断电不会留下半个配置文件；临时文件名每次不同，两个同时写不会混在一起。
// server.properties 照它自己的写法：运行中的服务器可能一直开着这份文件（见 serverprops.WriteFile）。
func writeAtomic(path string, b []byte) error {
	if strings.EqualFold(filepath.Base(path), "server.properties") {
		return serverprops.WriteFile(path, b)
	}
	return atomicfile.Write(path, b, 0o644)
}
