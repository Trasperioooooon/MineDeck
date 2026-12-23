package catalog

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"minedeck/internal/frpacct"
	"minedeck/internal/ops"
	"minedeck/internal/tunnel"
)

// tunnelFields 新增、修改隧道的参数说明（凭据只写不读）。
var tunnelFields = map[string]*ops.Schema{
	"provider":      ops.String("服务商：openfrp、natfrp（樱花）、custom（自建 frps）"),
	"name":          ops.String("隧道名称"),
	"credential":    ops.String("OpenFrp 用户密钥 / 樱花访问密钥 / 自建 frps 的 token（只写不读；修改时留空表示不变）"),
	"proxyId":       ops.String("OpenFrp、樱花的隧道 ID（只能是数字）"),
	"serverAddr":    ops.String("自建 frps 的地址"),
	"serverPort":    ops.Integer("自建 frps 的端口"),
	"remotePort":    ops.Integer("自建 frps 上的公网端口"),
	"localIp":       ops.String("本地目标 IP（非本机只允许留空或 127.0.0.1）"),
	"localPort":     ops.Integer("本地端口（MC 服务器端口），只有自建 frps 用；樱花、OpenFrp 的端口在服务商后台填，这几项传了也不存"),
	"boundInstance": ops.String("绑定的实例名"),
	"autoStart":     ops.Boolean("绑定的实例启动时跟着启动"),
	"purpose":       ops.String("用途：game 游戏（默认）、voice 语音（Simple Voice Chat 的 UDP 隧道，公网地址会自动写进绑定实例的 voice_host）"),
	"proto":         ops.String("自定义 frps 的协议：tcp（默认）、udp（语音隧道用）"),
}

type tunnelArgs struct {
	ID string `json:"id"`
}

func (c *cat) tunnelState(id string) (tunnel.Status, error) {
	if err := c.Tun.LoadErr(); err != nil { // 没读成时列表是空的，说清原因，不报「隧道不存在」
		return tunnel.Status{}, ops.Wrap(http.StatusServiceUnavailable, err)
	}
	for _, st := range c.Tun.List() {
		if st.ID == id {
			return st, nil
		}
	}
	return tunnel.Status{}, ops.Errorf(404, "隧道不存在")
}

func (c *cat) tunnelOps() {
	// 自定义 frps 的隧道不许指向 MineDeck 自己的网页端口：新增、修改、启动（包括跟随实例启动）时由隧道层拒绝
	if c.Tun != nil && c.Port > 0 {
		c.Tun.SetGuardPort(c.Port)
	}
	c.reg.Register(&ops.Op{
		Name: "tunnel.list", Title: "查看隧道", Level: ops.Read,
		Desc: "穿透隧道的配置和状态（不含凭据）：服务商、绑定的实例、公网地址、是否运行、最近一次失败原因（启动失败、跟随启动失败、frpc 报错或意外退出；跑起来后清空）。" +
			"隧道配置文件在却没读出来（被别的程序占着、或者内容坏了）时报错，不返回空列表：这期间不能添加、修改、删除或启动隧道。",
		Run: func(context.Context, ops.Caller, ops.Args) (any, error) {
			// 没读成时报 503，不拿空列表冒充「没有隧道」（AI 助手、界面都会当真）。界面认这个状态码画「读不出来」的报错框，
			// 见 next/js/pages/settings/tunnels.js；每次问都会先再读一次，读成了就照常返回列表
			if err := c.Tun.LoadErr(); err != nil {
				return nil, ops.Wrap(http.StatusServiceUnavailable, err)
			}
			return c.Tun.List(), nil
		},
	})

	c.reg.Register(&ops.Op{
		Name: "tunnel.add", Title: "新增隧道", Level: ops.HumanOnly,
		Params: ops.Object(tunnelFields),
		Run: func(_ context.Context, caller ops.Caller, a ops.Args) (any, error) {
			t, err := bind[tunnel.Tunnel](a)
			if err != nil {
				return nil, err
			}
			if !caller.Local {
				if err := tunnel.CheckNonLocalIP(t.LocalIP); err != nil {
					return nil, ops.Errorf(403, "%s", err.Error())
				}
				if isLinuxHeadless() {
					if err := checkNonLocalTunnelTarget(c, caller, t.Provider, t.ProxyID, t.LocalIP, t.LocalPort, t.Purpose, true); err != nil {
						return nil, err
					}
				}
			}
			return c.Tun.Add(t)
		},
	})

	updateFields := map[string]*ops.Schema{
		"id":              ops.String("隧道编号"),
		"clearCredential": ops.Boolean("删掉存着的凭据，之后启动不带凭据（只有自定义 frps 能这样；这时 credential 要留空）"),
	}
	for k, v := range tunnelFields {
		updateFields[k] = v
	}
	c.reg.Register(&ops.Op{
		Name: "tunnel.update", Title: "修改隧道", Level: ops.HumanOnly,
		Desc:   "只改传了的项（运行中不能改）；凭据不传或留空表示不改，要删掉存着的凭据传 clearCredential；公网地址是运行中记下的，这里不改。",
		Params: ops.Object(updateFields, "id"),
		Run: func(ctx context.Context, caller ops.Caller, a ops.Args) (any, error) {
			// 只取传了的项（两个窗口同时开着时，没刷新的那一边只发自己改的，不把另一边刚存的改回去，2026-11-17）。
			// clearCredential 不是隧道配置，单独取出来；请求里带了 publicAddr 也不收（Patch 里没有这一项）
			t, err := bind[struct {
				ID string `json:"id"`
				tunnel.Patch
				ClearCredential bool `json:"clearCredential"`
			}](a)
			if err != nil {
				return nil, err
			}
			if !caller.Local {
				old, err := c.tunnelState(t.ID)
				if err != nil {
					return nil, err
				}
				merged := old
				if t.LocalIP != nil {
					merged.LocalIP = *t.LocalIP
				}
				if t.Provider != nil {
					merged.Provider = *t.Provider
				}
				if t.ProxyID != nil {
					merged.ProxyID = *t.ProxyID
				}
				if t.LocalPort != nil {
					merged.LocalPort = *t.LocalPort
				}
				if t.Purpose != nil {
					merged.Purpose = *t.Purpose
				}
				if t.AutoStart != nil {
					merged.AutoStart = *t.AutoStart
				}
				if err := tunnel.CheckNonLocalIP(merged.LocalIP); err != nil {
					return nil, ops.Errorf(403, "%s", err.Error())
				}
				if isLinuxHeadless() {
					targetProvider := strings.ToLower(strings.TrimSpace(merged.Provider))
					if t.ProxyID != nil && strings.TrimSpace(*t.ProxyID) != strings.TrimSpace(old.ProxyID) {
						return nil, ops.Errorf(403, "非本机请求禁止直接修改平台隧道编号，请改用穿透账户导入或迁移功能以核验本地端口")
					}
					if (targetProvider == frpacct.OpenFrp || targetProvider == frpacct.NatFrp) && targetProvider != strings.ToLower(strings.TrimSpace(old.Provider)) {
						return nil, ops.Errorf(403, "非本机请求禁止在此切换为平台隧道，请改用穿透账户导入或迁移功能")
					}
					if targetProvider == "custom" {
						if err := checkNonLocalTunnelTarget(c, caller, targetProvider, "", merged.LocalIP, merged.LocalPort, merged.Purpose, false); err != nil {
							return nil, err
						}
					} else if t.LocalPort != nil && *t.LocalPort != 0 {
						if err := c.checkNonLocalAllowedTunnelPort(*t.LocalPort, merged.Purpose); err != nil {
							return nil, ops.Errorf(403, "%s", err.Error())
						}
					}
				}
				// 跟随启动的隧道只在两种情况下去平台核验：这次把 autoStart 从关改成开；或者 autoStart 开着、这次改了
				// 提供方、隧道编号、本地地址、本地端口、用途之一。只改名字、绑定这些不核验，平台连不上时也改得了
				targetChanged := !strings.EqualFold(strings.TrimSpace(merged.Provider), strings.TrimSpace(old.Provider)) ||
					strings.TrimSpace(merged.ProxyID) != strings.TrimSpace(old.ProxyID) ||
					merged.LocalIP != old.LocalIP || merged.LocalPort != old.LocalPort || merged.Purpose != old.Purpose
				if merged.AutoStart && (!old.AutoStart || targetChanged) {
					if err := c.checkNonLocalTunnelRunTarget(ctx, caller, merged); err != nil {
						return nil, err
					}
				}
			}
			if err := c.Tun.PatchOpt(t.ID, t.Patch, tunnel.UpdateOpts{ClearCredential: t.ClearCredential}); err != nil {
				return nil, err
			}
			return "ok", nil
		},
	})

	idOnly := ops.Object(map[string]*ops.Schema{"id": ops.String("隧道编号（见 tunnel.list）")}, "id")
	c.reg.Register(&ops.Op{
		Name: "tunnel.delete", Title: "删除隧道", Level: ops.HumanOnly, Params: idOnly,
		Run: func(_ context.Context, _ ops.Caller, a ops.Args) (any, error) {
			p, err := bind[tunnelArgs](a)
			if err != nil {
				return nil, err
			}
			if err := c.Tun.Delete(p.ID); err != nil {
				return nil, err
			}
			return "ok", nil
		},
	})

	preview := func(summary func(tunnel.Status) string, warning string) func(context.Context, ops.Caller, ops.Args) (*ops.Plan, error) {
		return func(_ context.Context, _ ops.Caller, a ops.Args) (*ops.Plan, error) {
			p, err := bind[tunnelArgs](a)
			if err != nil {
				return nil, err
			}
			st, err := c.tunnelState(p.ID)
			if err != nil {
				return nil, err
			}
			return &ops.Plan{Summary: summary(st), Warning: warning, Pre: map[string]string{"隧道状态": strconv.FormatBool(st.Running)}}, nil
		}
	}
	c.reg.Register(&ops.Op{
		Name: "tunnel.start", Title: "启动隧道", Level: ops.Write, Params: idOnly,
		Desc: "启动这条隧道的 frpc，公网地址稍后显示在隧道列表里。",
		Preview: func(ctx context.Context, caller ops.Caller, a ops.Args) (*ops.Plan, error) {
			p, err := bind[tunnelArgs](a)
			if err != nil {
				return nil, err
			}
			st, err := c.tunnelState(p.ID)
			if err != nil {
				return nil, err
			}
			if !caller.Local {
				if err := c.checkNonLocalTunnelRunTarget(ctx, caller, st); err != nil {
					return nil, err
				}
			}
			return &ops.Plan{Summary: fmt.Sprintf("启动隧道「%s」", st.Name), Pre: map[string]string{"隧道状态": strconv.FormatBool(st.Running)}}, nil
		},
		Run: func(ctx context.Context, caller ops.Caller, a ops.Args) (any, error) {
			p, err := bind[tunnelArgs](a)
			if err != nil {
				return nil, err
			}
			if !caller.Local {
				st, err := c.tunnelState(p.ID)
				if err != nil {
					return nil, err
				}
				if err := c.checkNonLocalTunnelRunTarget(ctx, caller, st); err != nil {
					return nil, err
				}
			}
			if err := c.Tun.Start(p.ID); err != nil {
				return nil, err
			}
			return "ok", nil
		},
	})
	c.reg.Register(&ops.Op{
		Name: "tunnel.stop", Title: "停止隧道", Level: ops.Danger, Params: idOnly,
		Preview: preview(func(st tunnel.Status) string { return fmt.Sprintf("停止隧道「%s」", st.Name) }, "通过这条隧道连进来的玩家会掉线"),
		Run: func(_ context.Context, _ ops.Caller, a ops.Args) (any, error) {
			p, err := bind[tunnelArgs](a)
			if err != nil {
				return nil, err
			}
			if err := c.Tun.Stop(p.ID); err != nil {
				return nil, err
			}
			return "ok", nil
		},
	})
}

func (c *cat) checkNonLocalTunnelRunTarget(ctx context.Context, caller ops.Caller, st tunnel.Status) error {
	if caller.Local {
		return nil
	}
	if err := tunnel.CheckNonLocalIP(st.LocalIP); err != nil {
		return ops.Errorf(403, "%s", err.Error())
	}
	if isLinuxHeadless() {
		p := strings.ToLower(strings.TrimSpace(st.Provider))
		if p == "custom" {
			return checkNonLocalTunnelTarget(c, caller, st.Provider, "", st.LocalIP, st.LocalPort, st.Purpose, false)
		}
		if p == frpacct.OpenFrp || p == frpacct.NatFrp {
			if c.Accounts == nil {
				return ops.Errorf(403, "穿透平台账户服务未就绪，远程管理无法核验平台隧道目标端口")
			}
			if err := c.Accounts.VerifyPlatformTunnelNonLocal(ctx, p, st.ProxyID, c.nonLocalPortChecker(st.Purpose)); err != nil {
				return ops.Errorf(403, "%s", err.Error())
			}
			return nil
		}
		if st.LocalPort > 0 {
			if err := c.checkNonLocalAllowedTunnelPort(st.LocalPort, st.Purpose); err != nil {
				return ops.Errorf(403, "%s", err.Error())
			}
		}
	}
	return nil
}
