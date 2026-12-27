package catalog

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"minedeck/internal/inst"
	"minedeck/internal/ops"
	"minedeck/internal/tasks"
)

// registerReinstallOps 重新安装核心（B5-34，12-05 作者定的做法见 internal/inst/reinstall.go）。
// 登记在阶段 4（服务器详情页）这一组里：入口在详情页页头「···」和控制台的报错横幅。
func (c *cat) registerReinstallOps() {
	type reinstallArgs struct {
		Inst string `json:"inst"`
	}
	c.reg.Register(&ops.Op{
		Name:  "instance.core.reinstall",
		Title: "重新安装核心",
		Level: ops.HumanOnly,
		Desc: "只重新下载这台服务器的核心、重跑 Forge / NeoForge 官方安装器，存档、模组、插件、配置和启动设置不动（B5-34）；" +
			"只有代理端现有的 Java 低于这个版本的要求时，会连 Java 一起换上。" +
			"先在服务器文件夹的 .minedeck/reinstall 里另装一份，装好、核对过启动要用的文件都在才换进去；失败或取消不改服务器文件夹。" +
			"服务器须已停止（否则 409）；核心为「其他」或未记录版本时不能装（400）。未记录构建号的代理端按启动文件核对原构建，其他需要构建号的核心仍拒绝。在后台进行，返回 {taskId}，失败可重试。",
		Params: withInst(map[string]*ops.Schema{}),
		Preview: func(_ context.Context, _ ops.Caller, a ops.Args) (*ops.Plan, error) {
			p, err := bind[reinstallArgs](a)
			if err != nil {
				return nil, err
			}
			i, err := c.get(p.Inst)
			if err != nil {
				return nil, err
			}
			s := i.SettingsSnapshot()
			if why := inst.ReinstallBlock(s); why != "" {
				return nil, ops.Errorf(400, "%s", why)
			}
			kept := "存档、模组、插件、配置和启动设置不变"
			if from, to := inst.ReinstallJava(s); to > 0 {
				kept = fmt.Sprintf("当前的 Java %d 低于该版本的要求，将一并更换为 Java %d；插件、配置和其他启动设置不变", from, to)
			}
			target := fmt.Sprintf("%s %s", s.Core, s.MC)
			if !inst.MissingBuild(s.Build) {
				target += "，构建 " + s.Build
			}
			pl := &ops.Plan{Summary: fmt.Sprintf("重新安装「%s」的核心（%s）；%s", i.Name, target, kept)}
			if i.Status() != "stopped" {
				pl.Warning = inst.ErrReinstallRunning.Error()
			}
			return pl, nil
		},
		Run: func(_ context.Context, _ ops.Caller, a ops.Args) (any, error) {
			p, err := bind[reinstallArgs](a)
			if err != nil {
				return nil, err
			}
			i, err := c.get(p.Inst)
			if err != nil {
				return nil, err
			}
			tid, err := c.Mgr.ReinstallCoreAsync(i.Name)
			if err != nil {
				if errors.Is(err, inst.ErrReinstallBlocked) {
					return nil, ops.Errorf(400, "%s", inst.ReinstallBlock(i.SettingsSnapshot()))
				}
				// 没停、正在换地图或打包、刚被删掉：都是「现在不行」
				return nil, ops.Errorf(409, "%s", err.Error())
			}
			// 失败以后一键重试：原样再提交一次（程序重开以后也能重试，见 tasks.RetrySpec）
			if rb, merr := json.Marshal(reinstallArgs{Inst: i.Name}); merr == nil {
				c.Mgr.Tasks.SetRetry(tid, tasks.RetrySpec{Op: "instance.core.reinstall", Args: rb, Persist: true})
			}
			return map[string]string{"taskId": tid}, nil
		},
	})
}
