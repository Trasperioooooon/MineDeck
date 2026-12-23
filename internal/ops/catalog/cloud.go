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
	const localMsg = "云服务器仅支持在开服电脑的 MineDeck 窗口中管理"

	// Linux 无界面版上统一拒绝
	headlessErr := func() (any, error) {
		return nil, ops.Errorf(400, "Linux 无界面版不支持云服务器管理：该功能用于 Windows 桌面端管理远程 VPS")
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
			"name":             ops.String("显示名称，去除首尾空白后为 1～40 个字符，且不与已有名称重复（不区分大小写）"),
			"method":           ops.String("连接方式：url（网址与访问密码）或 ssh（SSH 通道）").OneOf("url", "ssh"),
			"url":              ops.String("网址连接的地址（method=url 时必填），仅支持 http/https，格式为 https://主机名:端口，保存时自动规范化"),
			"sshHost":          ops.String("SSH 连接的主机（method=ssh 时必填），不含端口；IPv6 请直接填写，勿加方括号"),
			"sshPort":          ops.Integer("SSH 端口（1–65535；未传或为 0 时默认为 22）"),
			"sshUser":          ops.String("SSH 用户名（method=ssh 时必填）"),
			"sshAuth":          ops.String("SSH 认证方式：key（密钥）或 password（密码），method=ssh 时必填"),
			"sshKeyPath":       ops.String("本机私钥文件的绝对路径（sshAuth=key 时必填；仅校验格式，不读取文件）"),
			"rememberPassword": ops.Boolean("记住访问密码、SSH 密码或私钥口令；未传时新增默认为 true，修改时保持原值"),
			"publicAddr":       ops.String("联机页展示的公网地址手动覆盖项（可空；仅填写主机名或 IP，可带 :端口）"),
		}
	}

	c.reg.Register(&ops.Op{
		Name: "cloud.servers.list", Title: "列出云服务器", Level: ops.HumanOnly, LocalOnly: true, LocalMsg: localMsg, NoLog: true,
		Desc: "列出已登记的云服务器（仅本机窗口「设置 → 云服务器」使用；Linux 无界面版不支持此功能）。",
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
		Desc:   "将一台部署了 Linux 无界面版 MineDeck 的 VPS 登记至云服务器列表（仅本机；最多 32 台）。凭据（访问密码、SSH 密码）不在此处存储。",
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
		Desc: "按 id 修改已登记的云服务器（仅本机）。修改网址的主机名或端口将清除已记录的证书指纹，修改 SSH 主机或端口将清除已记录的主机密钥，更换连接方式将同时清除两者。",
		Params: func() *ops.Schema {
			p := inputParams()
			p["id"] = ops.String("要修改的云服务器 id（来自列表接口）")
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
		Desc: "按 id 从列表中删除一台云服务器（仅本机；仅删除本机记录，不影响服务器上的 MineDeck）。",
		Params: ops.Object(map[string]*ops.Schema{
			"id": ops.String("要删除的云服务器 id（来自列表接口）"),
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
	id := func() *ops.Schema { return ops.String("云服务器 id") }
	byID := func() *ops.Schema {
		return ops.Object(map[string]*ops.Schema{"id": id()}, "id")
	}
	register("status", "查看云服务器连接状态", nil, func(_ context.Context, _ connArgs) (any, error) {
		return map[string]any{"states": c.Cloud.Status()}, nil
	})
	register("connect", "连接云服务器", ops.Object(map[string]*ops.Schema{
		"id": id(), "password": ops.String("网址连接的访问密码"),
		"sshPassword": ops.String("SSH 密码"), "keyPassphrase": ops.String("SSH 私钥口令"),
		"remember": ops.Boolean("记住密码或口令，省略时沿用该服务器设置"),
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
