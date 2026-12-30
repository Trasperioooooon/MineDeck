package catalog

import (
	"context"
	"errors"
	"log"
	"path/filepath"
	"strings"
	"unicode"

	"minedeck/internal/hostdlg"
	"minedeck/internal/inst"
	"minedeck/internal/ops"
)

var (
	stage4HasWindow = hostdlg.HasWindow
	stage4SaveFile  = hostdlg.SaveFile
)

// sanitizeDownloadPrefix 清理用作默认保存文件名前缀的服务器名（去掉 Windows 文件名禁用的字符）。
func sanitizeDownloadPrefix(name string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(name) {
		if unicode.IsControl(r) || strings.ContainsRune(`<>:"/\|?*`, r) {
			b.WriteByte('_')
		} else {
			b.WriteRune(r)
		}
	}
	s := strings.Trim(b.String(), ". ")
	if s == "" {
		return "backup"
	}
	return s
}

// stage4Ops v3.3.0 阶段 4（服务器详情页）新加的操作都登记在这里，风险等级同时写进 inst_detail_levels_test.go。
// 见 docs/计划/2026-11-30-v3.3.0-阶段3到6并行约定.md 第四节。
func (c *cat) stage4Ops() {
	c.reg.Register(&ops.Op{
		Name:      "instance.backup.saveas",
		Title:     "备份另存为",
		Level:     ops.HumanOnly,
		LocalOnly: true,
		LocalMsg:  unsupportedOnLinuxMsg("另存为对话框仅支持在本机桌面窗口使用，请改用浏览器下载", "备份另存为"),
		Desc:      "弹出本机「另存为」系统对话框，将指定备份复制保存到用户选择的位置；非原生桌面窗口返回 fallback: true，由前端改走浏览器下载。",
		Params: withInst(map[string]*ops.Schema{
			"file": ops.String("备份文件名（.zip）").Len(1, 255),
		}, "file"),
		Run: func(ctx context.Context, _ ops.Caller, a ops.Args) (any, error) {
			p, err := bind[struct {
				Inst string `json:"inst"`
				File string `json:"file"`
			}](a)
			if err != nil {
				return nil, err
			}
			if _, err := c.get(p.Inst); err != nil {
				return nil, err
			}
			src, err := c.Mgr.BackupPath(p.Inst, p.File)
			if err != nil {
				switch {
				case errors.Is(err, inst.ErrBadBackupName):
					return nil, ops.Wrap(400, err)
				case errors.Is(err, inst.ErrBackupNotFound):
					return nil, ops.Wrap(404, err)
				default:
					return nil, ops.Wrap(500, err)
				}
			}
			// 没有原生窗口（-nogui）时前端改走浏览器下载。Linux 无界面版同样：经 SSH 转发打开的管理页（本机）点「下载」
			// 也走这里，回 fallback 让它改走浏览器下载，不报错（备份名照样先查，坏名字照旧 400 / 404）
			if isLinuxHeadless() || !stage4HasWindow() {
				return map[string]any{"saved": false, "fallback": true}, nil
			}
			defName := sanitizeDownloadPrefix(p.Inst) + "-" + filepath.Base(src)
			dst, err := stage4SaveFile("备份另存为", defName, log.Printf)
			if err != nil {
				if errors.Is(err, hostdlg.ErrBusy) {
					return nil, ops.Wrap(409, err)
				}
				return nil, ops.Wrap(500, err)
			}
			if dst == "" {
				return map[string]any{"saved": false, "cancelled": true}, nil
			}
			if err := inst.CopyBackupTo(ctx, src, dst); err != nil {
				return nil, ops.Wrap(500, err)
			}
			return map[string]any{"saved": true, "path": dst}, nil
		},
	})
	c.registerTunnelMoveOp()
	c.registerTunnelSwitchOp()
	c.registerStage4TunnelAutoStartOp()
	c.registerStage4AddonOps()
	c.registerStage4BuildOps()
	c.registerReinstallOps() // 重新安装核心（B5-34）
}
