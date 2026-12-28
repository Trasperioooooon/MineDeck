package catalog

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"minedeck/internal/atomicfile"
	"minedeck/internal/dl"
	"minedeck/internal/inst"
	"minedeck/internal/mcsrc"
	"minedeck/internal/modcart"
	"minedeck/internal/ops"
	"minedeck/internal/tasks"
)

func (c *cat) registerStage4AddonOps() {
	c.reg.Register(&ops.Op{
		Name:  "instance.addons.list",
		Title: "查看已安装插件或模组及可用更新",
		Level: ops.HumanOnly,
		NoLog: true,
		Desc: "列出 mods（或 plugins）里所有已安装与停用的 jar（含 Modrinth 识别信息、依赖与可用更新；离线时降级返回本地列表）。" +
			"核心为 other 时不联网查询、仅列本地文件（noBrowse: true）；草稿清单指向本服时附带 draft（A31）。",
		Params: withInst(map[string]*ops.Schema{
			"updates": ops.Boolean("是否联网检查 Modrinth 可用更新（默认 true）"),
			"fresh":   ops.Boolean("不用几分钟内记下的 Modrinth 查询结果、全部重新问（人点了「刷新」时界面带上，默认 false）"),
		}),
		Run: func(ctx context.Context, caller ops.Caller, a ops.Args) (any, error) {
			p, err := bind[struct {
				Inst    string `json:"inst"`
				Updates *bool  `json:"updates"`
				Fresh   bool   `json:"fresh"`
			}](a)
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
			noBrowse := i.Core == mcsrc.CoreOther
			rtype, loaders, _, ok := resourceSpec(i.Core)
			if !ok {
				noBrowse = true
				rtype = ""
				loaders = nil
			}
			checkUpdates := !noBrowse && (p.Updates == nil || *p.Updates)
			qctx, cancel := context.WithTimeout(ctx, 45*time.Second)
			defer cancel()
			if p.Fresh {
				qctx = modcart.Fresh(qctx)
			}

			var (
				items    []modcart.InstalledAddon
				needJava int
			)
			mc := inspectMC(i)
			if c.ModCart != nil {
				items, needJava, err = c.ModCart.InspectInstalled(qctx, filepath.Join(i.Dir, dir), rtype, loaders, mc, checkUpdates)
			} else {
				var emptySvc *modcart.Service
				items, needJava, err = emptySvc.InspectInstalled(qctx, filepath.Join(i.Dir, dir), "", nil, mc, false)
			}
			if err != nil {
				return nil, ops.Wrap(500, err)
			}
			if items == nil {
				items = []modcart.InstalledAddon{}
			}
			disabled := 0
			updatable := 0
			for _, it := range items {
				if it.Disabled {
					disabled++
				}
				if it.Update != nil {
					updatable++
				}
			}
			out := map[string]any{
				"dir":       dir,
				"core":      string(i.Core),
				"rtype":     rtype,
				"noBrowse":  noBrowse,
				"count":     len(items),
				"disabled":  disabled,
				"updatable": updatable,
				"items":     items,
			}
			if needJava > 0 {
				out["needJava"] = needJava
			}
			if !noBrowse && c.ModCart != nil && c.ModCart.DraftInst() == i.Name {
				dItems := c.ModCart.List(modcart.Draft)
				dLocals := c.ModCart.Locals(modcart.Draft)
				if len(dItems)+len(dLocals) > 0 {
					var ct *cartTarget
					if ok {
						ct = &cartTarget{rtype: rtype, loaders: loaders, sub: dir, inst: i}
						if rtype == "mod" {
							ct.mc = i.MC
						}
					}
					out["draft"] = cartView(dItems, dLocals, ct, caller.Source.AI(), 0)
				}
			}
			return out, nil
		},
	})

	c.reg.Register(&ops.Op{
		Name:  "instance.mods.update",
		Title: "更新已安装的插件或模组",
		Level: ops.HumanOnly,
		Desc: "在后台更新 mods（或 plugins）里在 Modrinth 上识别出的插件或模组（files 留空更新全部可更新项；指定文件时自动联动更新有新版本的前置与依赖方）。" +
			"服务器必须处于停止状态；停用的 .jar.disabled 更新后保留 .disabled 后缀；旧版本移入 .minedeck/已删除/（每目录按操作批次保留最近 5 次）。返回 {taskId}。",
		Params: withInst(map[string]*ops.Schema{
			"files": ops.Array("要更新的已安装文件名；留空或省略表示更新全部可更新项", ops.String("jar 文件名").Len(1, 200)).MaxLen(200),
		}),
		Preview: func(ctx context.Context, _ ops.Caller, a ops.Args) (*ops.Plan, error) {
			p, err := bind[struct {
				Inst  string   `json:"inst"`
				Files []string `json:"files"`
			}](a)
			if err != nil {
				return nil, err
			}
			i, err := c.get(p.Inst)
			if err != nil {
				return nil, err
			}
			if i.Core == mcsrc.CoreOther {
				return nil, ops.Errorf(400, "「%s」使用「其他（按原样启动）」核心，不提供在线更新", i.Name)
			}
			rtype, loaders, sub, ok := resourceSpec(i.Core)
			if !ok {
				return nil, ops.Errorf(400, "「%s」不支持在线更新插件或模组", i.Name)
			}
			qctx, cancel := context.WithTimeout(ctx, 45*time.Second)
			defer cancel()
			items, _, err := c.ModCart.InspectInstalled(qctx, filepath.Join(i.Dir, sub), rtype, loaders, inspectMC(i), true)
			if err != nil {
				return nil, ops.Wrap(500, err)
			}
			planItems := modcart.PlanAddonUpdates(items, p.Files)
			if len(planItems) == 0 {
				return nil, ops.Errorf(400, "没有发现可更新的插件或模组")
			}
			pl := &ops.Plan{
				Summary: fmt.Sprintf("更新「%s」的 %d 项插件 / 模组（旧文件移入 .minedeck/已删除/，保留最近 5 次）", i.Name, len(planItems)),
			}
			for _, it := range planItems {
				what := it.Name
				if it.Reason == "pre" {
					what += "（联动前置，" + it.ViaName + " 需要）"
				} else if it.Reason == "dep" {
					what += "（联动更新，依赖 " + it.ViaName + "）"
				}
				pl.Changes = append(pl.Changes, ops.Change{
					What:   what,
					Before: it.Update.From,
					After:  it.Update.To,
				})
			}
			if i.Status() != "stopped" {
				pl.Warning = "请先停止服务器再更新插件或模组"
			}
			return pl, nil
		},
		Run: func(_ context.Context, _ ops.Caller, a ops.Args) (any, error) {
			p, err := bind[struct {
				Inst  string   `json:"inst"`
				Files []string `json:"files"`
			}](a)
			if err != nil {
				return nil, err
			}
			i, err := c.get(p.Inst)
			if err != nil {
				return nil, err
			}
			if i.Core == mcsrc.CoreOther {
				return nil, ops.Errorf(400, "「%s」使用「其他（按原样启动）」核心，不提供在线更新", i.Name)
			}
			rtype, loaders, sub, ok := resourceSpec(i.Core)
			if !ok {
				return nil, ops.Errorf(400, "「%s」不支持在线更新插件或模组", i.Name)
			}
			if i.Status() != "stopped" {
				return nil, ops.Errorf(409, "请先停止服务器再更新插件或模组")
			}
			release, err := c.Mgr.BeginWorldChangeInstance(i, "更新插件或模组")
			if err != nil {
				return nil, ops.Errorf(409, "%s", err.Error())
			}

			title := fmt.Sprintf("更新「%s」的全部可更新项", i.Name)
			if len(p.Files) == 1 {
				title = fmt.Sprintf("更新「%s」的 %s", i.Name, p.Files[0])
			} else if len(p.Files) > 1 {
				title = fmt.Sprintf("更新「%s」的 %d 项插件或模组", i.Name, len(p.Files))
			}
			task, tctx := c.Mgr.Tasks.New(title, []string{"检查可更新版本与关联前置", "下载新版本文件", "替换文件并归档旧版"})
			task.SetKind("mods-update")
			task.SetInst(i.Name)

			targetFiles := append([]string(nil), p.Files...)
			go func() {
				defer release()
				c.runAddonsUpdate(tctx, task, i, rtype, loaders, sub, targetFiles)
			}()
			return map[string]string{"taskId": task.ID()}, nil
		},
	})
}

func (c *cat) runAddonsUpdate(ctx context.Context, t *tasks.Task, i *inst.Instance, rtype string, loaders []string, sub string, targetFiles []string) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Minute)
	defer cancel()

	destDir := filepath.Join(i.Dir, sub)
	t.StartStep(0)
	// 真更新的这一次不用记着的查询结果（modcart 的 cache.go）：换上的要是这一刻最新的版本
	installed, _, err := c.ModCart.InspectInstalled(modcart.Fresh(ctx), destDir, rtype, loaders, inspectMC(i), true)
	if err != nil {
		t.Fail(err)
		return
	}
	plan := modcart.PlanAddonUpdates(installed, targetFiles)
	if len(plan) == 0 {
		t.Logf("没有需要更新的项目")
		t.Finish("[]")
		return
	}
	t.Logf("共规划更新 %d 项（含关联前置与依赖项）", len(plan))

	// 步骤 1：先将全部新版本下载到 .download 临时文件并核对 SHA-1；任一失败则清理临时文件，原文件丝毫不动。
	t.StartStep(1)
	tmpFiles := make([]string, len(plan))
	cleanupTmp := func() {
		for _, tf := range tmpFiles {
			if tf != "" {
				_ = os.Remove(tf)
			}
		}
	}
	for idx, it := range plan {
		t.Logf("下载 %s %s -> %s（%s）", it.Name, it.Update.From, it.Update.To, it.Update.FileName)
		tf, derr := c.ModCart.DownloadToTemp(ctx, it.Update, destDir, t.FileDownloadProgress(it.Update.FileName), dl.SwitchLogger(t, it.Update.FileName))
		if derr != nil {
			cleanupTmp()
			t.Fail(derr)
			return
		}
		tmpFiles[idx] = tf
	}

	// 步骤 2：逐项将旧包归入同一批次移入 .minedeck/已删除/<sub>/（按操作次数保留最近 5 次），再把新包原子改名就位（停用项保留 .disabled）。
	t.StartStep(2)
	type updatedItem struct {
		OldFile  string `json:"oldFile"`
		File     string `json:"file"`
		Name     string `json:"name"`
		From     string `json:"from"`
		To       string `json:"to"`
		Reason   string `json:"reason,omitempty"`
		ViaName  string `json:"viaName,omitempty"`
		Disabled bool   `json:"disabled,omitempty"`
	}
	updated := make([]updatedItem, 0, len(plan))
	batchID := fmt.Sprintf("upd-%s-%d", t.ID(), time.Now().UnixNano())
	for idx, it := range plan {
		if _, err := os.Lstat(filepath.Join(destDir, it.OldFile)); err == nil {
			if moved, terr := c.Mgr.TrashModBatchInLocked(i, sub, it.OldFile, batchID); terr != nil {
				cleanupTmp()
				t.Fail(fmt.Errorf("归档旧版 %s 失败：%w", it.OldFile, terr))
				return
			} else {
				t.Logf("旧版本已移入 %s", filepath.ToSlash(moved))
			}
		}
		destPath := filepath.Join(destDir, it.DestFile)
		if err := atomicfile.Replace(tmpFiles[idx], destPath); err != nil {
			cleanupTmp()
			t.Fail(fmt.Errorf("写入新版本 %s 失败：%w", it.DestFile, err))
			return
		}
		tmpFiles[idx] = ""
		updated = append(updated, updatedItem{
			OldFile:  it.OldFile,
			File:     it.DestFile,
			Name:     it.Name,
			From:     it.Update.From,
			To:       it.Update.To,
			Reason:   it.Reason,
			ViaName:  it.ViaName,
			Disabled: it.Disabled,
		})
		note := ""
		if it.Reason != "" && it.ViaName != "" {
			note = fmt.Sprintf("（随 %s 更新）", it.ViaName)
		}
		t.Logf("已更新 %s：%s -> %s%s", it.Name, it.Update.From, it.Update.To, note)
	}

	b, _ := json.Marshal(updated)
	t.Finish(strings.TrimSpace(string(b)))
}

// inspectMC 返回传给 modcart.InspectInstalled 的游戏版本过滤串：
// 代理端（velocity / waterfall）的 i.MC 保存代理自身版本号，置空以避免误杀全部插件更新候选。
func inspectMC(i *inst.Instance) string {
	if i == nil || mcsrc.KindOf(i.Core) == mcsrc.KindProxy {
		return ""
	}
	return i.MC
}
