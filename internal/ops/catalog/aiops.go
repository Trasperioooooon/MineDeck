package catalog

import (
	"context"
	"errors"

	"minedeck/internal/ai"
	"minedeck/internal/ops"
)

// aiOps AI 设置（设计文档 §4.5、§10.3）。全部是「仅人工」：AI 永远看不到、也改不了自己的设置和 Key。
// 修改类的都「仅本机」（含 Key 和接口地址）；局域网登录的设备只能看。Key 只写不读：任何响应都只给 keySet。
func (c *cat) aiOps() {
	localMsg := ops.LocalOnlyMsg("AI 设置仅支持在本机修改（含 Key 和接口地址）", "AI 设置仅支持在经 SSH 转发打开的管理页里修改（含 Key 和接口地址）")
	presetIDs := []string{}
	hasOllama := false
	for _, p := range ai.Presets() {
		presetIDs = append(presetIDs, p.ID)
		if p.ID == "ollama" {
			hasOllama = true
		}
	}
	if !hasOllama {
		if p, ok := ai.PresetByID("ollama"); ok {
			presetIDs = append(presetIDs, p.ID)
		}
	}
	price := ops.Number("每百万 token 的单价").Range(0, 100000)
	priceItem := func() *ops.Schema {
		return ops.Object(map[string]*ops.Schema{
			"model":      ops.String("模型名").Len(1, 200),
			"currency":   ops.String("币种").OneOf("CNY", "USD"),
			"input":      price,
			"output":     price,
			"cacheRead":  price,
			"cacheWrite": price,
		}, "model", "currency", "input", "output")
	}

	c.reg.Register(&ops.Op{
		Name: "ai.settings.get", Title: "查看 AI 设置", Level: ops.HumanOnly, NoLog: true,
		Desc: "服务商预设、已保存的服务商列表和使用中项（不含 Key，只说是否已设置）、是否已启用、每日额度、今天和本月的用量、价格数据的状态和自填单价。不联网。",
		Run:  func(_ context.Context, caller ops.Caller, _ ops.Args) (any, error) { return c.aiView(caller), nil },
	})

	id := ops.String("服务商配置的 id，见 ai.settings.get 的 profiles")
	c.reg.Register(&ops.Op{
		Name: "ai.profile.save", Title: "保存 AI 服务商设置", Level: ops.HumanOnly, LocalOnly: true, AllowRemoteAdmin: true, LocalMsg: localMsg,
		Desc: "不传 id 时按 preset 新建，内置服务商每家限一份，重复报 409。传 id 时只改给出的字段，rev 不符报 409，设置和 Key 均不变。" +
			"换服务商或换到别的网站（协议、主机、端口不同）自动清除旧 Key，同站点只改路径或接口协议可沿用。新建后可先用 ai.test 测试，再调用 ai.profile.use。",
		Params: ops.Object(map[string]*ops.Schema{
			"id":        id,
			"activate":  ops.Boolean("同时设为使用中，省略时保留原选择"),
			"preset":    ops.String("服务商预设的编号，新建时必填").OneOf(presetIDs...),
			"protocol":  ops.String("协议（只有自定义时可选）").OneOf("openai", "anthropic"),
			"baseUrl":   ops.String("接口地址").Len(0, 500),
			"model":     ops.String("模型名").Len(0, 200),
			"maxOutput": ops.Integer("模型的输出上限（模型列表给的）").Range(0, 10000000),
			"effort":    ops.String("Claude 的思考深度；空串用模型默认").OneOf("", "low", "medium", "high", "xhigh", "max"),
			"key":       ops.String("API Key（只写不读；空串清除）").Len(0, 4096),
			"auth":      ops.String("自定义服务商的鉴权头；空串 = 按协议的默认").OneOf("", "bearer", "api-key", "both"),
			"echo":      ops.String("自定义服务商是否回传思考内容").OneOf("auto", "on", "off"),
			"rev":       ops.String("读设置时拿到的 profiles 对应项的 rev（ai.settings.get）；给了而且和现在的不一样，说明别的窗口刚改过，什么都不改，报 409；不给不检查"),
		}),
		Run: func(_ context.Context, caller ops.Caller, a ops.Args) (any, error) {
			pt, err := bind[ai.ProfilePatch](a)
			if err != nil {
				return nil, err
			}
			v, err := c.AI.SaveProfile(pt)
			return c.profileResult(caller, v, err)
		},
	})
	c.reg.Register(&ops.Op{
		Name: "ai.profile.use", Title: "切换 AI 服务商", Level: ops.HumanOnly, LocalOnly: true, AllowRemoteAdmin: true, LocalMsg: localMsg,
		Desc:   "按 id 切换应用内助手、游戏内 AI 和 AI 伙伴共用的服务商。保留每家的设置和 Key。",
		Params: ops.Object(map[string]*ops.Schema{"id": id}, "id"),
		Run: func(_ context.Context, caller ops.Caller, a ops.Args) (any, error) {
			req, err := bind[profileArgs](a)
			if err != nil {
				return nil, err
			}
			v, err := c.AI.UseProfile(req.ID)
			return c.profileResult(caller, v, err)
		},
	})
	c.reg.Register(&ops.Op{
		Name: "ai.profile.remove", Title: "删除 AI 服务商", Level: ops.HumanOnly, LocalOnly: true, AllowRemoteAdmin: true, LocalMsg: localMsg,
		Desc: "按 id 删除服务商设置和 Key。删除使用中项后改用后面第一家配置齐全的，删除最后一家后停用 AI。rev 不符（别的窗口刚改过这一家）报 409，什么都不删。",
		Params: ops.Object(map[string]*ops.Schema{"id": id,
			"rev": ops.String("读设置时拿到的 profiles 对应项的 rev，不给不检查")}, "id"),
		Run: func(_ context.Context, caller ops.Caller, a ops.Args) (any, error) {
			req, err := bind[struct {
				ID  string  `json:"id"`
				Rev *string `json:"rev"`
			}](a)
			if err != nil {
				return nil, err
			}
			v, err := c.AI.RemoveProfile(req.ID, req.Rev)
			return c.profileResult(caller, v, err)
		},
	})

	c.reg.Register(&ops.Op{
		Name: "ai.models.list", Title: "获取 AI 模型列表", Level: ops.HumanOnly, LocalOnly: true, AllowRemoteAdmin: true, LocalMsg: localMsg, NoLog: true,
		Desc: "向服务商要模型列表（要联网）。id 可指定已保存的配置，省略时默认使用中项。也可以用还没保存的服务商和地址；不传 Key 时，只有服务商没换、地址还是同一个网站才用已存的 Key。模型附带工具调用、图片输入能力和每百万 token 单价，未知为 null。返回 {models, source, warning}：source 为 live 或 preset；对方没有模型列表时用预设里的建议，并在 warning 里说明，仍可手填。",
		Params: ops.Object(map[string]*ops.Schema{
			"id":       id,
			"preset":   ops.String("服务商预设的编号").OneOf(presetIDs...),
			"protocol": ops.String("协议（只有自定义时可选）").OneOf("openai", "anthropic"),
			"baseUrl":  ops.String("接口地址").Len(0, 500),
			"key":      ops.String("还没保存的 API Key").Len(0, 4096),
			"auth":     ops.String("自定义服务商的鉴权头；空串 = 按协议的默认").OneOf("", "bearer", "api-key", "both"),
			"echo":     ops.String("自定义服务商是否回传思考内容").OneOf("auto", "on", "off"),
		}),
		Run: func(ctx context.Context, _ ops.Caller, a ops.Args) (any, error) {
			req, err := bind[ai.ModelsRequest](a)
			if err != nil {
				return nil, err
			}
			ms, err := c.AI.Models(ctx, req)
			if err != nil {
				return nil, profileError(upstream(err))
			}
			if ms.Models == nil {
				ms.Models = []ai.Model{}
			}
			return ms, nil
		},
	})

	c.reg.Register(&ops.Op{
		Name: "ai.test", Title: "测试 AI 连接", Level: ops.HumanOnly, LocalOnly: true, AllowRemoteAdmin: true, LocalMsg: localMsg, NoLog: true,
		Params: ops.Object(map[string]*ops.Schema{"id": id}),
		Desc:   "按 id 测试已保存的服务商，默认测试使用中项。发一个最小的请求（要联网，花一点点 token，不计入额度），报告延迟和能不能调用工具。",
		Run: func(ctx context.Context, _ ops.Caller, a ops.Args) (any, error) {
			req, err := bind[profileArgs](a)
			if err != nil {
				return nil, err
			}
			v, err := c.AI.TestProfile(ctx, req.ID)
			return v, profileError(err)
		},
	})

	c.reg.Register(&ops.Op{
		Name: "ai.quota.set", Title: "修改 AI 每日额度", Level: ops.HumanOnly, LocalOnly: true, AllowRemoteAdmin: true, LocalMsg: localMsg,
		Desc: "按功能设每天最多用多少 token（只算输入和输出，缓存不计入），0 表示不限。用完后这项功能暂停到第二天。",
		Params: ops.Object(map[string]*ops.Schema{
			"assistant": ops.Integer("应用内助手（局域网登录的设备和本机共用）").Range(0, 1e12),
			"gamechat":  ops.Integer("游戏内 AI").Range(0, 1e12),
			"companion": ops.Integer("AI 伙伴（玩家在聊天里叫着伙伴的名字说话时）").Range(0, 1e12),
		}),
		Run: func(_ context.Context, caller ops.Caller, a ops.Args) (any, error) {
			q, err := bind[map[ai.Feature]int64](a)
			if err != nil {
				return nil, err
			}
			if err := c.AI.SetQuota(q); err != nil {
				return nil, err
			}
			return c.aiView(caller), nil
		},
	})

	c.reg.Register(&ops.Op{
		Name: "ai.assistant.set", Title: "修改局域网能否使用 AI 助手", Level: ops.HumanOnly, LocalOnly: true, AllowRemoteAdmin: true, LocalMsg: localMsg,
		Desc:   "局域网登录的设备能不能用应用内助手（§10.3，默认开）。关掉后局域网打开的界面里没有助手入口，也不能确认助手的提案。",
		Params: ops.Object(map[string]*ops.Schema{"lan": ops.Boolean("局域网登录的设备可以用 AI 助手")}, "lan"),
		Run: func(_ context.Context, caller ops.Caller, a ops.Args) (any, error) {
			body, err := bind[struct {
				LAN bool `json:"lan"`
			}](a)
			if err != nil {
				return nil, err
			}
			if err := c.AI.SetLANAssistant(body.LAN); err != nil {
				return nil, ops.Wrap(500, err)
			}
			return c.aiView(caller), nil
		},
	})

	c.reg.Register(&ops.Op{
		Name: "ai.prices.set", Title: "修改 AI 自填单价", Level: ops.HumanOnly, LocalOnly: true, AllowRemoteAdmin: true, LocalMsg: localMsg,
		Desc: "改自填的单价（每百万 token，元或美元）。自填的优先于公开价格，也能补上查不到的模型。三种用法可以一起给：" +
			"prices 整张替换；removePrices 按模型名删（找不到的不算错）；addPrices 按模型名添加，已经有的就换掉。先替换，再删，再加，合起来最多 100 条。",
		Params: ops.Object(map[string]*ops.Schema{
			"prices":       ops.Array("自填单价（给了就整张替换）", priceItem()).MaxLen(100),
			"addPrices":    ops.Array("要添加或换掉的单价，按模型名对", priceItem()).MaxLen(100),
			"removePrices": ops.Array("要删掉的单价的模型名", ops.String("模型名").Len(1, 200)).MaxLen(100),
		}),
		Run: func(_ context.Context, caller ops.Caller, a ops.Args) (any, error) {
			// 两个窗口同时开着设置页时，界面按条发 addPrices、removePrices，不再整张发回来把另一边刚存的改回去（2026-11-17）
			p, err := bind[ai.PricesPatch](a)
			if err != nil {
				return nil, err
			}
			if err := c.AI.PatchPrices(p); err != nil {
				return nil, err
			}
			return c.aiView(caller), nil
		},
	})

	c.reg.Register(&ops.Op{
		Name: "ai.prices.refresh", Title: "刷新 AI 公开价格", Level: ops.HumanOnly, LocalOnly: true, AllowRemoteAdmin: true, LocalMsg: localMsg, NoLog: true,
		Desc: "马上重新下载 LiteLLM 的公开价格（先试 MineDeck 的下载镜像，再经 GitHub 加速站、直连）。没配置 AI 或只配了本机模型时不取。",
		Run: func(ctx context.Context, caller ops.Caller, _ ops.Args) (any, error) {
			if err := c.AI.RefreshPrices(ctx); err != nil {
				if errors.Is(err, ai.ErrDisabled) {
					return nil, err
				}
				return nil, ops.Wrap(502, err)
			}
			return c.aiView(caller), nil
		},
	})
}

type profileArgs struct {
	ID string `json:"id"`
}

func profileError(err error) error {
	switch {
	case errors.Is(err, ai.ErrProfileNotFound):
		return ops.Wrap(404, err)
	case errors.Is(err, ai.ErrStale), errors.Is(err, ai.ErrProfileExists):
		return ops.Wrap(409, err)
	}
	return err
}

func (c *cat) profileResult(caller ops.Caller, v ai.View, err error) (any, error) {
	if err != nil {
		return nil, profileError(err)
	}
	return c.decorateAIView(v, caller), nil
}

func (c *cat) aiView(caller ops.Caller) ai.View {
	return c.decorateAIView(c.AI.View(), caller)
}

func (c *cat) decorateAIView(v ai.View, caller ops.Caller) ai.View {
	v.Local = caller.Local
	v.CanManage = caller.Local || caller.RemoteAdmin
	return v
}

// upstream 服务商那边的错误按 502 报，自己这边的参数问题按 400。
func upstream(err error) error {
	var ae *ai.APIError
	var ne *ai.NetError
	if errors.As(err, &ae) || errors.As(err, &ne) {
		return ops.Wrap(502, err)
	}
	return err
}
