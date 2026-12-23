package catalog

import (
	"context"
	"fmt"
	"strings"

	"minedeck/internal/inst"
	"minedeck/internal/ops"
)

func (c *cat) registerStage4BuildOps() {
	c.reg.Register(&ops.Op{
		Name:  "instance.build.set",
		Title: "更换服务端构建",
		Level: ops.HumanOnly,
		Desc: "把同一 Minecraft 版本下的服务端核心切换到指定构建（B4-20；不支持 Vanilla、other 与代理端，服务器须处于停止状态）。" +
			"在后台下载核心或重跑 Forge / NeoForge 安装器并更新启动配置，返回 {taskId}。",
		Params: withInst(map[string]*ops.Schema{
			"build": ops.String("目标构建号或加载器版本（见 mc.builds）").Len(1, 100),
		}, "build"),
		Preview: func(_ context.Context, _ ops.Caller, a ops.Args) (*ops.Plan, error) {
			p, err := bind[struct {
				Inst  string `json:"inst"`
				Build string `json:"build"`
			}](a)
			if err != nil {
				return nil, err
			}
			i, err := c.get(p.Inst)
			if err != nil {
				return nil, err
			}
			build := strings.TrimSpace(p.Build)
			if build == "" {
				return nil, ops.Errorf(400, "请选择目标构建")
			}
			if !inst.CanSwitchBuild(i.Core) {
				return nil, ops.Errorf(400, "「%s」（%s）不支持指定构建", i.Name, i.Core)
			}
			pl := &ops.Plan{
				Summary: fmt.Sprintf("将「%s」（%s %s）切换为构建 %s", i.Name, i.Core, i.MC, build),
				Changes: []ops.Change{{What: "服务端构建", Before: i.Build, After: build}},
			}
			if i.Status() != "stopped" {
				pl.Warning = "请先停止服务器再更换构建"
			}
			return pl, nil
		},
		Run: func(_ context.Context, _ ops.Caller, a ops.Args) (any, error) {
			p, err := bind[struct {
				Inst  string `json:"inst"`
				Build string `json:"build"`
			}](a)
			if err != nil {
				return nil, err
			}
			i, err := c.get(p.Inst)
			if err != nil {
				return nil, err
			}
			if !inst.CanSwitchBuild(i.Core) {
				return nil, ops.Errorf(400, "「%s」（%s）不支持指定构建", i.Name, i.Core)
			}
			if i.Status() != "stopped" {
				return nil, ops.Errorf(409, "请先停止服务器再更换构建")
			}
			tid, err := c.Mgr.SwitchBuildAsync(i.Name, p.Build)
			if err != nil {
				if strings.Contains(err.Error(), "停止服务器") || strings.Contains(err.Error(), "正在") {
					return nil, ops.Errorf(409, "%s", err.Error())
				}
				return nil, ops.Errorf(400, "%s", err.Error())
			}
			return map[string]string{"taskId": tid}, nil
		},
	})
}
