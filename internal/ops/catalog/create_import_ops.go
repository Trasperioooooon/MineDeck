package catalog

import (
	"context"
	"fmt"

	"minedeck/internal/ops"
)

// stage3Ops v3.3.0 阶段 3（新建、导入、任务页）新加的操作都登记在这里，风险等级同时写进 create_import_levels_test.go。
// 见 docs/计划/2026-11-30-v3.3.0-阶段3到6并行约定.md 第四节。
func (c *cat) stage3Ops() {
	c.wireStage3TunnelCreator()
	c.stage3ModpackOps()
	c.stage3WorldLauncherOps()

	c.reg.Register(&ops.Op{
		Name: "app.memcap", Title: "查询可用内存上限", Level: ops.HumanOnly, NoLog: true,
		Desc:   "返回当前可分配内存硬上限（当前可用内存按 512 MB 向下取整，最少 512 MB）；传 inst 且该服务器正在运行时，会先加回它自身占用的物理内存。",
		Params: ops.Object(map[string]*ops.Schema{"inst": ops.String("可选，服务器名称（用于加回正在运行的该服自身内存）")}),
		Run: func(_ context.Context, _ ops.Caller, a ops.Args) (any, error) {
			p, err := bind[struct {
				Inst string `json:"inst"`
			}](a)
			if err != nil {
				return nil, err
			}
			return c.memCapFor(p.Inst), nil
		},
	})

	c.reg.Register(&ops.Op{
		Name: "app.net.interfaces", Title: "检测局域网与虚拟局域网网卡", Level: ops.HumanOnly, NoLog: true,
		Desc: "列出筛选后的局域网 IP（lanIps，按常见局域网网段排序，已过滤 Hyper-V/WSL/VMware/VirtualBox/Docker 及 169.254 自动地址）" +
			"与检测到的虚拟局域网网卡（vlans：Radmin VPN、ZeroTier、Tailscale、EasyTier、Hamachi、蒲公英、WireGuard 等）。",
		Run: func(context.Context, ops.Caller, ops.Args) (any, error) {
			return collectNetIfaces(), nil
		},
	})

	type lanBroadcastArgs struct {
		Inst    string `json:"inst"`
		Enabled bool   `json:"enabled"`
	}
	c.reg.Register(&ops.Op{
		Name: "instance.lanbroadcast.set", Title: "开关局域网列表显示", Level: ops.HumanOnly,
		Desc: "开启或关闭服务器运行时的局域网 UDP 广播（224.0.2.60:4445），立即生效；代理端后的群组子服不允许单独开启。",
		Params: withInst(map[string]*ops.Schema{
			"enabled": ops.Boolean("是否在局域网列表中显示"),
		}, "enabled"),
		Preview: func(_ context.Context, _ ops.Caller, a ops.Args) (*ops.Plan, error) {
			p, err := bind[lanBroadcastArgs](a)
			if err != nil {
				return nil, err
			}
			i, err := c.get(p.Inst)
			if err != nil {
				return nil, err
			}
			if p.Enabled {
				if why := i.ProxySubServerReason(); why != "" {
					return nil, ops.Errorf(400, "%s", why)
				}
			}
			cur := i.LanBroadcastSnapshot()
			plan := &ops.Plan{
				Summary: fmt.Sprintf("%s「%s」在局域网列表中显示", onOff(p.Enabled), p.Inst),
				Pre:     map[string]string{"局域网列表显示": onOff(cur)},
			}
			if cur != p.Enabled {
				plan.Changes = append(plan.Changes, ops.Change{What: "局域网列表显示", Before: onOff(cur), After: onOff(p.Enabled)})
			}
			return plan, nil
		},
		Run: func(_ context.Context, _ ops.Caller, a ops.Args) (any, error) {
			p, err := bind[lanBroadcastArgs](a)
			if err != nil {
				return nil, err
			}
			if err := c.Mgr.SetLanBroadcast(p.Inst, p.Enabled); err != nil {
				return nil, ops.Wrap(400, err)
			}
			return map[string]any{"enabled": p.Enabled}, nil
		},
	})
}
