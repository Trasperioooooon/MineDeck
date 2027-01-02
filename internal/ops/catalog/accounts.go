package catalog

import (
	"context"

	"minedeck/internal/app"
	"minedeck/internal/frpacct"
	"minedeck/internal/msg"
	"minedeck/internal/ops"
	"minedeck/internal/tunnel"
)

// NewAccounts 穿透平台账户（OpenFrp、樱花穿透）：凭据用 DPAPI 加密存进 secrets.json，port 是 MineDeck 这次的网页端口
// （拒绝指向它的隧道）。不联网；建的时候把老版本键名下的凭据挪过来（只动密钥存储）。main 自己建好传进来，退出时调 Close。
func NewAccounts(tun *tunnel.Manager, port int) *frpacct.Service {
	return frpacct.New(frpacct.Options{Keys: app.Secrets(), Tun: tun, WebPort: port})
}

// accountLocalMsg 在别的设备上调「仅本机」的账户操作时的说法。
const accountLocalMsg = "穿透平台账户的连接、节点和平台上的隧道只能在运行 MineDeck 的电脑上操作"

func accountAccessMessage() *msg.Message {
	if isLinuxHeadless() {
		return msg.New("network.service.accountAdmin", nil, "穿透平台账户的连接、节点和平台上的隧道仅支持在本机或由远程管理员操作")
	}
	return msg.New("network.service.account", nil, "穿透平台账户的连接、节点和平台上的隧道只能在运行 MineDeck 的电脑上操作")
}

// accountOps 穿透平台账户。全部「仅人工」（应用内助手、游戏内 AI、外部 AI 都调不到）；除了看连接状态，全部「仅本机」：
// 都要用到或改动平台凭据。只读、界面会轮询的几个不写操作记录。
func (c *cat) accountOps() {
	acc := c.Accounts
	wrap := func(err error) error {
		if err == nil {
			return nil
		}
		return ops.Wrap(frpacct.StatusCode(err), err)
	}
	reg := func(op *ops.Op) {
		op.Level = ops.HumanOnly
		if op.Name != "account.status" {
			op.LocalOnly, op.AllowRemoteAdmin, op.LocalMsg = true, true, accountLocalMsg
			op.LocalMessage = accountAccessMessage
		}
		c.reg.Register(op)
	}
	provider := func() *ops.Schema {
		return ops.String("穿透平台：openfrp、natfrp（樱花穿透）").OneOf(frpacct.OpenFrp, frpacct.NatFrp)
	}
	readParams := ops.Object(map[string]*ops.Schema{
		"provider": provider(),
		"refresh":  ops.Boolean("刷新：缓存超过 5 秒就重新向平台取（不带时用缓存，见 API.md）"),
	}, "provider")
	type readArgs struct {
		Provider string `json:"provider"`
		Refresh  bool   `json:"refresh"`
	}

	reg(&ops.Op{
		Name: "account.status", Title: "查看穿透平台账户的连接状态", NoLog: true,
		Desc: "两家平台连没连上（不联网、不带凭据），以及签到、购买这些官方页面的地址。局域网里打开时也能看，只是不带 lastError。",
		Run: func(_ context.Context, caller ops.Caller, _ ops.Args) (any, error) {
			if !caller.Local {
				return acc.Status().ForLAN(), nil // 上次没连上的那句话里可能有平台说的原话
			}
			return acc.Status(), nil
		},
	})
	reg(&ops.Op{
		Name: "account.overview", Title: "查看穿透平台账户概览", NoLog: true, Params: readParams,
		Run: func(ctx context.Context, _ ops.Caller, a ops.Args) (any, error) {
			p, err := bind[readArgs](a)
			if err != nil {
				return nil, err
			}
			o, err := acc.Overview(ctx, p.Provider, p.Refresh)
			return o, wrap(err)
		},
	})
	reg(&ops.Op{
		Name: "account.nodes", Title: "查看穿透平台的节点", NoLog: true, Params: readParams,
		Run: func(ctx context.Context, _ ops.Caller, a ops.Args) (any, error) {
			p, err := bind[readArgs](a)
			if err != nil {
				return nil, err
			}
			ns, err := acc.Nodes(ctx, p.Provider, p.Refresh)
			if err != nil {
				return nil, wrap(err)
			}
			return map[string]any{"provider": p.Provider, "nodes": ns}, nil
		},
	})
	reg(&ops.Op{
		Name: "account.tunnels", Title: "查看穿透平台上已有的隧道", NoLog: true, Params: readParams,
		Run: func(ctx context.Context, _ ops.Caller, a ops.Args) (any, error) {
			p, err := bind[readArgs](a)
			if err != nil {
				return nil, err
			}
			list, err := acc.PlatformList(ctx, p.Provider, p.Refresh)
			return list, wrap(err)
		},
	})

	reg(&ops.Op{
		Name: "account.openfrp.authorize", Title: "发起 OpenFrp 浏览器授权",
		Desc: "返回授权地址，由界面交给系统浏览器打开；用户在 OpenFrp 控制台上点同意以后，后台轮询拿到结果、保存凭据。",
		Run: func(ctx context.Context, _ ops.Caller, _ ops.Args) (any, error) {
			st, err := acc.AuthorizeOpenFrp(ctx)
			if err != nil {
				return nil, wrap(err)
			}
			return st, nil
		},
	})
	reg(&ops.Op{
		Name: "account.openfrp.cancel", Title: "取消等待 OpenFrp 授权",
		Run: func(context.Context, ops.Caller, ops.Args) (any, error) { return acc.CancelOpenFrpAuth(), nil },
	})
	reg(&ops.Op{
		Name: "account.natfrp.connect", Title: "连接樱花穿透账户",
		Desc: "用访问密钥连接（先向平台核对能用）；已经连着时就是更换访问密钥。remember 为 false 时只记在这次运行里。",
		Params: ops.Object(map[string]*ops.Schema{
			"accessKey": ops.String("樱花穿透的访问密钥（只写不读）").Len(1, 256),
			"remember":  ops.Boolean("记住密钥（默认是）：存进这台电脑的密钥存储；不记住时重启以后要重新连接"),
		}, "accessKey"),
		Run: func(ctx context.Context, _ ops.Caller, a ops.Args) (any, error) {
			p, err := bind[struct {
				AccessKey string `json:"accessKey"`
				Remember  *bool  `json:"remember"`
			}](a)
			if err != nil {
				return nil, err
			}
			st, err := acc.ConnectNatFrp(ctx, p.AccessKey, p.Remember == nil || *p.Remember)
			if err != nil {
				return nil, wrap(err)
			}
			return st, nil
		},
	})
	reg(&ops.Op{
		Name: "account.disconnect", Title: "断开穿透平台账户",
		Desc:   "删掉这台电脑上保存的平台凭据，取消在等的授权。已导入 MineDeck 的隧道不动（它们各自存着自己的凭据）。",
		Params: ops.Object(map[string]*ops.Schema{"provider": provider()}, "provider"),
		Run: func(_ context.Context, _ ops.Caller, a ops.Args) (any, error) {
			p, err := bind[readArgs](a)
			if err != nil {
				return nil, err
			}
			if err := acc.Disconnect(p.Provider); err != nil {
				return nil, wrap(err)
			}
			return acc.PlatformStatus(p.Provider), nil
		},
	})

	// 用途不在 schema 里列可选值（可选值里有空串，报错会写成「只能是 、game、voice 之一」），由 frpacct 报「未知的用途」
	purpose := ops.String("用途：game 游戏（默认，TCP 隧道）、voice 语音（Simple Voice Chat，UDP 隧道）").Len(0, 10)
	bound := ops.String("绑定到哪台服务器（实例名），可以不填").Len(0, 100)
	reg(&ops.Op{
		Name: "account.tunnel.create", Title: "在穿透平台上新建隧道",
		Desc: "在平台上新建一条隧道，落进本机的隧道列表（跟随服务器启动关着）。平台上建好了却没存进本机时，报错里带 alreadyOnPlatform。",
		Params: ops.Object(map[string]*ops.Schema{
			"provider":      provider(),
			"node":          ops.Integer("节点 ID（见 account.nodes）").Range(1, 1<<31-1),
			"localPort":     ops.Integer("本地端口：服务器的端口（语音隧道是 Simple Voice Chat 的端口）").Range(1, 65535),
			"purpose":       purpose,
			"boundInstance": bound,
			"nameHint":      ops.String("隧道名的提示，只取其中的字母和数字，可以不填").Len(0, 64),
			"publicGame":    ops.Boolean("樱花穿透：公开招人的服务器（只能用公开游戏节点）"),
		}, "provider", "node", "localPort"),
		Run: func(ctx context.Context, caller ops.Caller, a ops.Args) (any, error) {
			p, err := bind[struct {
				Provider   string `json:"provider"`
				Node       int    `json:"node"`
				LocalPort  int    `json:"localPort"`
				Purpose    string `json:"purpose"`
				Bound      string `json:"boundInstance"`
				NameHint   string `json:"nameHint"`
				PublicGame bool   `json:"publicGame"`
			}](a)
			if err != nil {
				return nil, err
			}
			var checkPort func(int) error
			if !caller.Local {
				checkPort = c.nonLocalPortChecker(p.Purpose)
			}
			st, err := acc.CreateTunnel(ctx, frpacct.CreateRequest{Provider: p.Provider, Node: p.Node, LocalPort: p.LocalPort,
				Purpose: p.Purpose, Bound: p.Bound, NameHint: p.NameHint, PublicGame: p.PublicGame,
				NonLocal: !caller.Local, CheckAllowedPort: checkPort})
			if err != nil {
				return nil, wrap(err)
			}
			return map[string]any{"tunnel": st}, nil
		},
	})
	proxyID := ops.String("平台上的隧道 ID（见 account.tunnels）").Len(1, 20)
	account := ops.String("列出隧道时的账户标记，留空不核对")
	reg(&ops.Op{
		Name: "account.tunnel.import", Title: "导入穿透平台上已有的隧道",
		Params: ops.Object(map[string]*ops.Schema{
			"provider":      provider(),
			"proxyId":       proxyID,
			"account":       account,
			"purpose":       purpose,
			"boundInstance": bound,
			"localPort":     ops.Integer("服务器的端口：给了就核对平台上这条的本地端口和它一样").Range(0, 65535),
		}, "provider", "proxyId"),
		Run: func(ctx context.Context, caller ops.Caller, a ops.Args) (any, error) {
			p, err := bind[struct {
				Provider  string `json:"provider"`
				ProxyID   string `json:"proxyId"`
				Account   string `json:"account"`
				Purpose   string `json:"purpose"`
				Bound     string `json:"boundInstance"`
				LocalPort int    `json:"localPort"`
			}](a)
			if err != nil {
				return nil, err
			}
			var checkPort func(int) error
			if !caller.Local {
				checkPort = c.nonLocalPortChecker(p.Purpose)
			}
			st, err := acc.ImportTunnel(ctx, frpacct.ImportRequest{Provider: p.Provider, ProxyID: p.ProxyID, Account: p.Account, Purpose: p.Purpose,
				Bound: p.Bound, LocalPort: p.LocalPort, NonLocal: !caller.Local, CheckAllowedPort: checkPort})
			if err != nil {
				return nil, wrap(err)
			}
			return map[string]any{"tunnel": st}, nil
		},
	})
	reg(&ops.Op{
		Name: "account.tunnel.remote.delete", Title: "删除平台上未在 MineDeck 中使用的隧道",
		Params: ops.Object(map[string]*ops.Schema{
			"provider": provider(),
			"proxyId":  proxyID,
			"account":  account,
		}, "provider", "proxyId"),
		Run: func(ctx context.Context, _ ops.Caller, a ops.Args) (any, error) {
			p, err := bind[struct {
				Provider string `json:"provider"`
				ProxyID  string `json:"proxyId"`
				Account  string `json:"account"`
			}](a)
			if err != nil {
				return nil, err
			}
			res, err := acc.DeleteOnPlatform(ctx, p.Provider, p.ProxyID, p.Account)
			return res, wrap(err)
		},
	})
	reg(&ops.Op{
		Name: "account.tunnel.delete", Title: "删除隧道（连平台上的一起删）",
		Desc:   "删除本机的一条樱花或 OpenFrp 隧道，同时删除当前连接的账户下平台上的那一条；只删本机记录用 tunnel.delete。",
		Params: ops.Object(map[string]*ops.Schema{"id": ops.String("本机的隧道编号（见 tunnel.list）")}, "id"),
		Run: func(ctx context.Context, _ ops.Caller, a ops.Args) (any, error) {
			p, err := bind[tunnelArgs](a)
			if err != nil {
				return nil, err
			}
			res, err := acc.DeleteWithPlatform(ctx, p.ID)
			if err != nil {
				return nil, wrap(err)
			}
			return res, nil
		},
	})
}
