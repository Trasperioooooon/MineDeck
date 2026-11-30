package catalog

import (
	"context"

	"minedeck/internal/ops"
)

// stage3Ops v3.3.0 阶段 3（新建、导入、任务页）新加的操作都登记在这里，风险等级同时写进 stage3_levels_test.go。
// 见 docs/计划/2026-11-30-v3.3.0-阶段3到6并行约定.md 第四节。
func (c *cat) stage3Ops() {
	c.reg.Register(&ops.Op{
		Name: "app.memcap", Title: "查询可用内存上限", Level: ops.Read, NoLog: true,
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
}
