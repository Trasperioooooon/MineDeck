package catalog

import (
	"context"
	"errors"

	"minedeck/internal/app"
	"minedeck/internal/cloudconn"
	"minedeck/internal/ops"
)

// 「云服务器」列表的存取（docs/计划/2026-12-15-云服务器连接-草图说明.md 第二节「设置 → 云服务器」）：
// Windows 版窗口里登记自己 VPS 上装的 Linux 无界面版 MineDeck，之后在窗口里直接管它。
// 列表存在 config.json 的 cloudServers 下，凭据与中转口交给连接管理器。
// 列表和连接操作都仅本机、仅人工，不写操作记录；Linux 无界面版是被管理的一端，不提供这些操作。
func (c *cat) cloudOps() {
	const localMsg = "云服务器只能在开服电脑的 MineDeck 窗口里管理"

	// Linux 无界面版上统一拒绝
	headlessErr := func() (any, error) {
		return nil, ops.Errorf(400, "Linux 无界面版没有云服务器：它是 Windows 版窗口里用来管理 VPS 的")
	}
	// 校验失败的都按 400 回，按 id 找不到的按 404 回
	wrapErr := func(err error) (any, error) {
		if errors.Is(err, app.ErrCloudServerNotFound) {
			return nil, ops.Wrap(404, err)
		}
		return nil, ops.Wrap(400, err)
	}

	// 增和改共用的参数说明（只有用户能填的键；id 和记下的指纹不在这里）。每次调用重新建一份，
	// 两个操作不共用 Schema 指针。
	inputParams := func() map[string]*ops.Schema {
		return map[string]*ops.Schema{
			"name":             ops.String("显示名，去掉首尾空白后 1 到 40 个字符，不与已有的重名（不区分大小写）"),
			"method":           ops.String("连接方式：url（网址加访问密码）或 ssh（SSH 通道）").OneOf("url", "ssh"),
			"url":              ops.String("网址连法的地址（method=url 时必填），只收 http/https，写成 https://主机名:端口，存的时候规范化"),
			"sshHost":          ops.String("SSH 连法的主机（method=ssh 时必填），不带端口；IPv6 直接写、不带方括号"),
			"sshPort":          ops.Integer("SSH 端口（1–65535；不传或 0 按 22 存）"),
			"sshUser":          ops.String("SSH 用户名（method=ssh 时必填）"),
			"sshAuth":          ops.String("SSH 认证方式：key（密钥）或 password（密码），method=ssh 时必填"),
			"sshKeyPath":       ops.String("本机私钥文件的绝对路径（sshAuth=key 时必填；只校验写法，不读文件）"),
			"rememberPassword": ops.Boolean("记住访问密码、SSH 密码或私钥口令；不传时新加的按 true、修改时保持原值"),
			"publicAddr":       ops.String("联机页给朋友看的公网地址的手动覆盖（可空；只写主机名或 IP，可带 :端口）"),
		}
	}

	c.reg.Register(&ops.Op{
		Name: "cloud.servers.list", Title: "列出云服务器", Level: ops.HumanOnly, LocalOnly: true, LocalMsg: localMsg, NoLog: true,
		Desc: "列出登记的云服务器（仅本机窗口「设置 → 云服务器」用；Linux 无界面版没有这个功能）。",
		Run: func(_ context.Context, _ ops.Caller, _ ops.Args) (any, error) {
			if isLinuxHeadless() {
				return headlessErr()
			}
			return map[string]any{"servers": app.ListCloudServers()}, nil
		},
	})

	// 写操作也设 NoLog：ops.log 对局域网会话和 AI 可读，云服务器列表及其管理地址、本机私钥路径仅属本机窗口，不能经操作记录外泄。
	c.reg.Register(&ops.Op{
		Name: "cloud.servers.add", Title: "添加云服务器", Level: ops.HumanOnly, LocalOnly: true, LocalMsg: localMsg, NoLog: true,
		Desc:   "把一台装了 Linux 无界面版 MineDeck 的 VPS 登记进云服务器列表（仅本机；最多 32 台）。凭据（访问密码、SSH 密码）不在这儿存。",
		Params: ops.Object(inputParams()),
		Run: func(_ context.Context, _ ops.Caller, a ops.Args) (any, error) {
			if isLinuxHeadless() {
				return headlessErr()
			}
			in, err := bind[app.CloudServerInput](a)
			if err != nil {
				return nil, err
			}
			s, err := app.AddCloudServer(in)
			if err != nil {
				return wrapErr(err)
			}
			return map[string]any{"server": s}, nil
		},
	})

	c.reg.Register(&ops.Op{
		Name: "cloud.servers.update", Title: "修改云服务器", Level: ops.HumanOnly, LocalOnly: true, LocalMsg: localMsg, NoLog: true,
		Desc: "按 id 修改登记的云服务器（仅本机）。改了网址的主机名或端口会清掉记下的证书指纹，改了 SSH 主机或端口会清掉记下的主机密钥，换连接方式两种都清。",
		Params: func() *ops.Schema {
			p := inputParams()
			p["id"] = ops.String("要修改的云服务器的 id（列表里拿到的）")
			return ops.Object(p, "id")
		}(),
		Run: func(_ context.Context, _ ops.Caller, a ops.Args) (any, error) {
			if isLinuxHeadless() {
				return headlessErr()
			}
			var p struct {
				ID string `json:"id"`
				app.CloudServerInput
			}
			if err := a.Bind(&p); err != nil {
				return nil, ops.Wrap(400, err)
			}
			s, err := c.Cloud.UpdateServer(p.ID, p.CloudServerInput)
			if err != nil {
				return wrapErr(err)
			}
			return map[string]any{"server": s}, nil
		},
	})

	c.reg.Register(&ops.Op{
		Name: "cloud.servers.delete", Title: "删除云服务器", Level: ops.HumanOnly, LocalOnly: true, LocalMsg: localMsg, NoLog: true,
		Desc: "按 id 从列表里删掉一台云服务器（仅本机；只删本机记的这一项，不碰服务器上的 MineDeck）。",
		Params: ops.Object(map[string]*ops.Schema{
			"id": ops.String("要删除的云服务器的 id（列表里拿到的）"),
		}, "id"),
		Run: func(_ context.Context, _ ops.Caller, a ops.Args) (any, error) {
			if isLinuxHeadless() {
				return headlessErr()
			}
			p, err := bind[struct {
				ID string `json:"id"`
			}](a)
			if err != nil {
				return nil, err
			}
			if err := c.Cloud.DeleteServer(p.ID); err != nil {
				return wrapErr(err)
			}
			return map[string]any{"ok": true}, nil
		},
	})

	type connArgs struct {
		ID string `json:"id"`
		cloudconn.ConnectInput
		HostKey     string `json:"hostKey"`
		Line        string `json:"line"`
		Fingerprint string `json:"fingerprint"`
	}
	register := func(action, title string, params *ops.Schema, run func(context.Context, connArgs) (any, error)) {
		c.reg.Register(&ops.Op{
			Name: "cloud.conn." + action, Title: title, Params: params,
			Level: ops.HumanOnly, LocalOnly: true, LocalMsg: localMsg, NoLog: true,
			Run: func(ctx context.Context, _ ops.Caller, a ops.Args) (any, error) {
				if isLinuxHeadless() {
					return headlessErr()
				}
				p, err := bind[connArgs](a)
				if err != nil {
					return nil, err
				}
				result, err := run(ctx, p)
				if err != nil {
					return wrapErr(err)
				}
				return result, nil
			},
		})
	}
	id := func() *ops.Schema { return ops.String("云服务器列表里的 id") }
	byID := func() *ops.Schema {
		return ops.Object(map[string]*ops.Schema{"id": id()}, "id")
	}
	register("status", "查看云服务器连接状态", nil, func(_ context.Context, _ connArgs) (any, error) {
		return map[string]any{"states": c.Cloud.Status()}, nil
	})
	register("connect", "连接云服务器", ops.Object(map[string]*ops.Schema{
		"id": id(), "password": ops.String("网址连法的访问密码"),
		"sshPassword": ops.String("SSH 密码"), "keyPassphrase": ops.String("SSH 私钥口令"),
		"remember": ops.Boolean("记住密码或口令，省略时沿用该台设置"),
	}, "id"), func(ctx context.Context, p connArgs) (any, error) {
		return c.Cloud.ConnectWith(ctx, p.ID, p.ConnectInput)
	})
	register("cert", "确认云服务器证书", ops.Object(map[string]*ops.Schema{
		"id": id(), "fingerprint": ops.String("刚核对过的证书 SHA-256 指纹"),
	}, "id", "fingerprint"), func(ctx context.Context, p connArgs) (any, error) {
		return c.Cloud.AcceptCert(ctx, p.ID, p.Fingerprint)
	})
	register("hostkey", "确认 SSH 主机密钥", ops.Object(map[string]*ops.Schema{
		"id": id(), "hostKey": ops.String("刚核对过的 SSH 主机密钥指纹"),
	}, "id", "hostKey"), func(ctx context.Context, p connArgs) (any, error) {
		return c.Cloud.AcceptHostKey(ctx, p.ID, p.HostKey)
	})
	register("token", "提交云服务器本机地址", ops.Object(map[string]*ops.Schema{
		"id": id(), "line": ops.String("minedeck url 输出的整行本机地址"),
	}, "id", "line"), func(ctx context.Context, p connArgs) (any, error) {
		return c.Cloud.PasteToken(ctx, p.ID, p.Line)
	})
	register("entry", "打开云服务器管理页", byID(), func(_ context.Context, p connArgs) (any, error) {
		url, err := c.Cloud.Entry(p.ID)
		return map[string]any{"url": url}, err
	})
	register("leave", "切回本机", byID(), func(_ context.Context, p connArgs) (any, error) {
		return map[string]any{"ok": true}, c.Cloud.Leave(p.ID)
	})
	register("disconnect", "断开云服务器", byID(), func(_ context.Context, p connArgs) (any, error) {
		return map[string]any{"ok": true}, c.Cloud.Disconnect(p.ID)
	})
}
