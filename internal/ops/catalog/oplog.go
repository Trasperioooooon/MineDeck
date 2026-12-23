package catalog

import (
	"context"

	"minedeck/internal/ops"
)

func (c *cat) logOps() {
	c.reg.Register(&ops.Op{
		Name: "ops.log", Title: "查看操作记录", Level: ops.Read,
		Desc: "谁在什么时候做了哪些修改（读操作不记），新的在前。来源：ui 本机界面、api 本机程序、lan 局域网设备、" +
			"assistant 应用内助手、gamechat 游戏内 AI、companion AI 伙伴、schedule 定时任务、崩溃自动重启和隧道跟随实例自动启停。" +
			"读 tunnels.json 时给重复的隧道编号换号也记在 schedule 下（op tunnel.renumber，actor「读取隧道配置」）：args 里 renamed 是换了号的几条" +
			"（tunnel 隧道名、from 原编号、to 新编号），backup 是换号前留的备份的文件名，backupSealed 为 true 表示备份里原来的明文凭据已经加密，" +
			"backupSealFailed（有才写）是其中加密失败、备份里还是明文的条数；" +
			"写不回去的记为失败，之后保存写进去时再补一条成功的。" +
			"读操作里只有一种要记：应用内助手读 MineDeck 文件夹以外的本机文件（op file.read），args 里 path 是脱敏后的路径，" +
			"allow 是怎么放行的（setting 是设置里总是允许、AI 直接读的，记在助手的会话名下；once、always 是确认卡片上人点的，记在点的人名下），" +
			"不记文件内容。",
		Params: ops.Object(map[string]*ops.Schema{
			"inst":  ops.String("只看这个实例"),
			"src":   ops.String("只看这个来源"),
			"op":    ops.String("只看这个操作（按前缀匹配，如 instance.players.）"),
			"limit": ops.Integer("最多几条，默认 100，最多 1000"),
		}),
		Run: func(_ context.Context, _ ops.Caller, a ops.Args) (any, error) {
			q, err := bind[struct {
				Inst  string     `json:"inst"`
				Src   ops.Source `json:"src"`
				Op    string     `json:"op"`
				Limit int        `json:"limit"`
			}](a)
			if err != nil {
				return nil, err
			}
			rows, err := c.reg.Log.Query(ops.Query{Inst: q.Inst, Src: q.Src, Op: q.Op, Limit: q.Limit})
			if err != nil {
				return nil, err
			}
			out := make([]loggedOp, len(rows))
			for i, r := range rows {
				out[i].Record = r
				if op := c.reg.Op(r.Op); op != nil { // 以前版本有、现在没有了的操作没有名字，界面写编号
					out[i].Title = op.Title
				}
			}
			return out, nil
		},
	})
}

// loggedOp 一条操作记录，加上操作的中文名：界面照着列，不用另存一份编号和名字的对照。
type loggedOp struct {
	ops.Record
	Title string `json:"title,omitempty"`
}
