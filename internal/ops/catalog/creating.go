package catalog

import (
	"context"
	"errors"
	"strings"

	"minedeck/internal/inst"
	"minedeck/internal/msg"
	"minedeck/internal/ops"
)

// 上次创建没走完的文件夹。只列、只删带创建记号且还没登记的目录。
// 不自动删，confirm 必须为 true。接管进来的目录没有这个记号。
func (c *cat) creatingOps() {
	c.reg.Register(&ops.Op{
		Name: "instance.creating.list", Title: "查看没建完的文件夹", Level: ops.HumanOnly, LocalOnly: true, AllowRemoteAdmin: true, NoLog: true,
		LocalMsg: ops.LocalOnlyMsg("查看没建完的文件夹仅支持在本机操作", "查看没建完的文件夹仅支持在经 SSH 转发打开的管理页里操作"),
		Desc: "列出服务器根目录和正在建的位置下、带有创建记号、还没有 instance.json 的文件夹。只读，不改任何文件；已经登记的服务器不出现在这里。" +
			"没有记号的目录（接管、自己拷进来的）不会列出。",
		Run: func(context.Context, ops.Caller, ops.Args) (any, error) {
			return map[string]any{"items": c.Mgr.CreatingLeftovers()}, nil
		},
	})
	c.reg.Register(&ops.Op{
		Name: "instance.creating.discard", Title: "删除没建完的文件夹", Level: ops.HumanOnly, LocalOnly: true, AllowRemoteAdmin: true,
		LocalMsg: ops.LocalOnlyMsg("删除没建完的文件夹仅支持在本机操作", "删除没建完的文件夹仅支持在经 SSH 转发打开的管理页里操作"),
		Desc: "按 instance.creating.list 给出的 id 删除一个没建完的文件夹。confirm 必须为 true。" +
			"正在创建、已经登记、没有记号或是链接的，都不删。里面如果有世界文件，调用方要先告诉用户。",
		Params: ops.Object(map[string]*ops.Schema{
			"id":      ops.String("instance.creating.list 里的 id"),
			"confirm": ops.Boolean("用户已确认删除这个没建完的文件夹，包括里面的文件"),
		}, "id", "confirm"),
		Run: func(_ context.Context, _ ops.Caller, a ops.Args) (any, error) {
			p, err := bind[struct {
				ID      string `json:"id"`
				Confirm bool   `json:"confirm"`
			}](a)
			if err != nil {
				return nil, err
			}
			if err := c.Mgr.DiscardCreatingLeftover(p.ID, p.Confirm); err != nil {
				text := strings.TrimPrefix(err.Error(), inst.ErrCreatingConflict.Error()+"：")
				code := 400
				if errors.Is(err, inst.ErrCreatingConflict) {
					code = 409
				}
				result := ops.Errorf(code, "%s", text)
				if m := msg.FromError(err); m != nil {
					result = msg.Reword(result, m)
				}
				return nil, result
			}
			return map[string]any{"removed": p.ID}, nil
		},
	})
}
