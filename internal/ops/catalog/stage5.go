package catalog

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"

	"minedeck/internal/app"
	"minedeck/internal/ops"
	"minedeck/internal/tasks"
)

// stage5Ops v3.3.0 阶段 5（全局设置、引导页、下载与更新）新加的操作都登记在这里，风险等级同时写进 stage5_levels_test.go。
// 见 docs/计划/2026-11-30-v3.3.0-阶段3到6并行约定.md 第四节。
func (c *cat) stage5Ops() {
	c.taskRetryOp()
}

func (c *cat) taskRetryOp() {
	c.reg.Register(&ops.Op{
		Name: "task.retry", Title: "重试失败任务", Level: ops.HumanOnly,
		Desc:   "按失败任务记录的原请求重新提交一次，返回新任务的编号（taskId）；不可重试的任务回 409。",
		Params: ops.Object(map[string]*ops.Schema{"id": ops.String("失败任务的编号")}, "id"),
		Run: func(ctx context.Context, caller ops.Caller, a ops.Args) (any, error) {
			p, err := bind[struct {
				ID string `json:"id"`
			}](a)
			if err != nil {
				return nil, err
			}
			spec, commit, rollback, err := c.Mgr.Tasks.BeginRetry(p.ID, app.CacheDir)
			if err != nil {
				switch {
				case errors.Is(err, tasks.ErrTaskNotFound):
					return nil, ops.Errorf(404, "任务不存在")
				case errors.Is(err, tasks.ErrCannotRetry):
					return nil, ops.Errorf(409, "%s", err.Error())
				default:
					return nil, err
				}
			}
			retryArgs := spec.Args
			if spec.RestoreRel != "" {
				retryArgs = rewriteRetryFileArg(retryArgs, filepath.Join(app.CacheDir, filepath.FromSlash(spec.RestoreRel)))
			}
			res, err := c.reg.Do(ctx, caller, spec.Op, ops.Args(retryArgs))
			if err != nil {
				rollback()
				return nil, err
			}
			newID := extractTaskID(res)
			if newID == "" && spec.Op == "instance.java.set" {
				// 期间该版本 Java 已就绪导致同步换上：包成已完成的 java 任务，保证重试接口始终返回 taskId
				var ja struct {
					Inst  string `json:"inst"`
					Major int    `json:"major"`
				}
				_ = json.Unmarshal(retryArgs, &ja)
				t, _ := c.Mgr.Tasks.New(fmt.Sprintf("为「%s」准备 Java %d", ja.Inst, ja.Major), []string{"准备 Java 运行时", "换上新的 Java"})
				t.SetKind("java")
				t.SetInst(ja.Inst)
				t.StartStep(0)
				t.StartStep(1)
				if jp, _ := extractStringField(res, "java"); jp != "" {
					t.Logf("已换成 Java %d：%s（下次启动生效）", ja.Major, jp)
				}
				t.Finish(ja.Inst)
				newID = t.ID()
			}
			if newID == "" {
				rollback()
				return nil, ops.Errorf(500, "重试未能生成新任务")
			}
			commit()
			return map[string]string{"taskId": newID}, nil
		},
	})
}

func rewriteRetryFileArg(raw json.RawMessage, filePath string) json.RawMessage {
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil || m == nil {
		return raw
	}
	if _, has := m["file"]; !has {
		return raw
	}
	m["file"] = filePath
	b, err := json.Marshal(m)
	if err != nil {
		return raw
	}
	return b
}

func extractTaskID(v any) string {
	s, _ := extractStringField(v, "taskId")
	return s
}

func extractStringField(v any, key string) (string, bool) {
	switch m := v.(type) {
	case map[string]string:
		s, ok := m[key]
		return s, ok
	case map[string]any:
		s, ok := m[key].(string)
		return s, ok
	}
	return "", false
}
