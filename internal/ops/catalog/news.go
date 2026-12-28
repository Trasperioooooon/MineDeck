package catalog

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"minedeck/internal/app"
	"minedeck/internal/inst"
	"minedeck/internal/mcsrc"
	"minedeck/internal/modcart"
	"minedeck/internal/news"
	"minedeck/internal/ops"
)

// 资讯：内容由 internal/news 取和校验，这里登记成操作，再补上要向 Modrinth 现问的两样（项目的图标和下载量、装不装得上）。
//
// 四个操作都是「仅人工」：内容是从网上取来的字，不进 AI 的上下文，免得有人借它给 AI 下指令（提示词注入）。
// 不限本机，局域网设备和远程管理员也能看。加入待装清单走现有的 modcart.add，那里会再向 Modrinth 核对一遍。

// NewNews 资讯的内容，缓存在 <程序目录>/data/news/。建的时候不联网，由 main 在启动后调 Start。
func NewNews() *news.Service {
	return news.New(news.Options{Dir: filepath.Join(app.Base, "data", "news"), Version: app.Version, Ready: app.StorageReady})
}

// newsTimeout 向 Modrinth 问一次最多多久。自动模式先问镜像、不行再问官方，两边各分一半（见 modcart 的 doJSONSub）。
const newsTimeout = 60 * time.Second

// 一个项目装不装得上一台服务器。装不上的原因另有直接沿用 modcart.Fit 的 client、loader、version、loader-version、missing、type。
const (
	fitOK         = "ok"
	fitCart       = "cart"        // 已经在这台的待装清单里
	fitVanilla    = "vanilla"     // 原版服务器，装不了模组和插件
	fitOther      = "other"       // 核心为「其他」，不从 Modrinth 装
	fitProxy      = "proxy"       // 代理端，项目没有代理端插件
	fitPluginOnly = "plugin-only" // 这台装插件，项目只有模组
	fitModOnly    = "mod-only"    // 这台装模组，项目只有插件
)

var (
	modLoaders    = []string{"fabric", "forge", "neoforge", "quilt"}
	pluginLoaders = []string{"paper", "purpur", "folia", "spigot", "bukkit", "sponge", "velocity", "waterfall", "bungeecord"}
)

type newsFit struct {
	ID  string `json:"id"` // 条目的编号
	Fit string `json:"fit"`
}

type newsServer struct {
	Name  string    `json:"name"`
	Core  string    `json:"core"`
	MC    string    `json:"mc"`
	Items []newsFit `json:"items"`
}

func (c *cat) newsOps() {
	c.reg.Register(&ops.Op{
		Name: "news.list", Title: "查看资讯", Level: ops.HumanOnly, NoLog: true,
		Desc: "资讯的全部条目。马上返回手上有的；缓存超过 6 小时会顺带在后台取，这时 fetching 为 true，带 wait 再问一次可以等到结果。",
		Params: ops.Object(map[string]*ops.Schema{
			"wait": ops.Boolean("正在取时等它取完再返回（默认 false）"),
		}),
		Run: func(ctx context.Context, _ ops.Caller, a ops.Args) (any, error) {
			p, err := bind[struct {
				Wait bool `json:"wait"`
			}](a)
			if err != nil {
				return nil, err
			}
			return c.News.Get(ctx, p.Wait), nil
		},
	})
	c.reg.Register(&ops.Op{
		Name: "news.refresh", Title: "刷新资讯", Level: ops.HumanOnly, NoLog: true,
		Desc: "马上取一次，取完返回，内容同 news.list。10 分钟内取成功过就不重复取。没取到不报错，原因在 failed 里。",
		Run: func(ctx context.Context, _ ops.Caller, _ ops.Args) (any, error) {
			return c.News.Refresh(ctx), nil
		},
	})
	c.reg.Register(&ops.Op{
		Name: "news.projects", Title: "查看资讯里各项目的 Modrinth 信息", Level: ops.HumanOnly, NoLog: true,
		Desc: "向 Modrinth 查资讯里全部项目的图标、加载器、累计下载和更新日期（要联网，查到的记几分钟）。",
		Run: func(ctx context.Context, _ ops.Caller, _ ops.Args) (any, error) {
			ctx, cancel := context.WithTimeout(ctx, newsTimeout)
			defer cancel()
			ps, err := c.ModCart.Projects(ctx, projectsOf(c.News.Items()))
			if err != nil {
				return nil, cartErr(err)
			}
			return map[string]any{"projects": ps}, nil
		},
	})
	c.reg.Register(&ops.Op{
		Name: "news.fit", Title: "核对资讯里的项目能装到哪些服务器", Level: ops.HumanOnly, NoLog: true,
		Desc:   "逐台服务器核对一条资讯能不能加入它的待装清单，专题逐个成员核对（要联网）。",
		Params: ops.Object(map[string]*ops.Schema{"id": ops.String("条目的编号（news.list 的 items[].id）").Len(1, 64)}, "id"),
		Run: func(ctx context.Context, _ ops.Caller, a ops.Args) (any, error) {
			p, err := bind[struct {
				ID string `json:"id"`
			}](a)
			if err != nil {
				return nil, err
			}
			items := addable(c.News.Items(), p.ID)
			if len(items) == 0 {
				return nil, ops.Errorf(404, "没有这一条，或者它不能加入待装清单")
			}
			if err := c.cartLoaded(); err != nil {
				return nil, err
			}
			ctx, cancel := context.WithTimeout(ctx, newsTimeout)
			defer cancel()
			servers, err := c.newsServers(ctx, items)
			if err != nil {
				return nil, cartErr(err)
			}
			return map[string]any{"servers": servers}, nil
		},
	})
}

// addable 编号为 id 的那一条里能加入待装清单的：模组、插件就是它自己，专题是它的成员。
func addable(all []news.Item, id string) []news.Item {
	k := slices.IndexFunc(all, func(it news.Item) bool { return it.ID == id })
	if k < 0 {
		return nil
	}
	want := []string{id}
	if all[k].Kind == news.KindTopic {
		want = all[k].Members
	}
	var out []news.Item
	for _, w := range want {
		if i := slices.IndexFunc(all, func(it news.Item) bool { return it.ID == w }); i >= 0 && all[i].Modrinth != "" {
			out = append(out, all[i])
		}
	}
	return out
}

func projectsOf(items []news.Item) []string {
	var ids []string
	for _, it := range items {
		if it.Modrinth != "" {
			ids = append(ids, it.Modrinth)
		}
	}
	return ids
}

// newsServers 每台服务器对每一条的核对结果。加载器和版本一样的服务器只问一次。
func (c *cat) newsServers(ctx context.Context, items []news.Item) ([]newsServer, error) {
	list := make([]inst.Settings, 0) // 先各取一份：下面要联网，这期间有人可能正在改服务器的设置
	for _, i := range c.Mgr.List() {
		list = append(list, i.SettingsSnapshot())
	}
	var targets []modcart.Target
	group := map[string]int{} // 加载器加版本 → targets 的下标
	at := make([]int, len(list))
	for n, i := range list {
		at[n] = -1
		t, err := c.cartTarget(modcartArgs{Core: string(i.Core), MC: i.MC}) // 和真正加入时用同一套规矩
		if err != nil {
			continue
		}
		key := strings.Join(t.loaders, ",") + "|" + t.mc
		k, ok := group[key]
		if !ok {
			k = len(targets)
			group[key] = k
			targets = append(targets, modcart.Target{Type: t.rtype, Loaders: t.loaders, MC: t.mc})
		}
		at[n] = k
	}
	got, err := c.ModCart.Fit(ctx, projectsOf(items), targets)
	if err != nil {
		return nil, err
	}
	out := make([]newsServer, 0, len(list))
	for n, i := range list {
		srv := newsServer{Name: i.Name, Core: string(i.Core), MC: i.MC, Items: make([]newsFit, 0, len(items))}
		cart := c.ModCart.List(i.Name)
		for _, it := range items {
			fit := fitOther
			switch {
			case at[n] >= 0:
				g := got[it.Modrinth]
				fit = fitOf(i.Core, g.Fit[at[n]], targets[at[n]].Type, g.Loaders)
			case i.Core == mcsrc.CoreVanilla:
				fit = fitVanilla
			}
			if slices.ContainsFunc(cart, func(x modcart.Item) bool { return x.ProjectID == it.Modrinth }) {
				fit = fitCart
			}
			srv.Items = append(srv.Items, newsFit{ID: it.ID, Fit: fit})
		}
		out = append(out, srv)
	}
	return out, nil
}

// fitOf 把 modcart 给的原因换成给界面的：加载器对不上的再细分，界面上的说法不一样。
func fitOf(core mcsrc.Core, reason, rtype string, loaders []string) string {
	has := func(want []string) bool {
		return slices.ContainsFunc(loaders, func(l string) bool { return slices.Contains(want, l) })
	}
	switch {
	case reason == "":
		return fitOK
	case reason != "loader" || len(loaders) == 0:
		return reason
	case mcsrc.KindOf(core) == mcsrc.KindProxy:
		return fitProxy
	case rtype == "plugin" && !has(pluginLoaders):
		return fitPluginOnly
	case rtype == "mod" && !has(modLoaders):
		return fitModOnly
	}
	return reason
}
