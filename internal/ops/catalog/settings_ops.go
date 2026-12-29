package catalog

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"minedeck/internal/ai"
	"minedeck/internal/app"
	"minedeck/internal/inst"
	"minedeck/internal/java"
	"minedeck/internal/msg"
	"minedeck/internal/ops"
	"minedeck/internal/relocate"
	"minedeck/internal/tasks"
	"minedeck/internal/update"
)

// stage5Ops v3.3.0 阶段 5（全局设置、引导页、下载与更新）新加的操作都登记在这里，风险等级同时写进 settings_levels_test.go。
// 见 docs/计划/2026-11-30-v3.3.0-阶段3到6并行约定.md 第四节。
func (c *cat) stage5Ops() {
	c.taskRetryOp()
	c.javaStage5Ops()
	c.aiStage5Ops()
	c.cacheStage5Ops()
	c.downloadUpdateStage5Ops()
	c.relocateStage5Ops()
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
					return nil, ops.Wrap(404, msg.Errorf("progress.retry.missing", nil, "任务不存在"))
				case errors.Is(err, tasks.ErrCannotRetry):
					return nil, ops.Wrap(409, msg.Reword(err.Error(), msg.FromError(err)))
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
				return nil, ops.Wrap(500, msg.Errorf("progress.retry.failed", nil, "重试未能生成新任务"))
			}
			commit()
			return map[string]string{"taskId": newID}, nil
		},
	})
}

var (
	checkKnownJava = java.CheckKnown
	redownloadJava = java.RedownloadPortable
)

func (c *cat) javaStage5Ops() {
	c.reg.Register(&ops.Op{
		Name: "java.check", Title: "检查 Java 是否可启动", Level: ops.HumanOnly, LocalOnly: true, AllowRemoteAdmin: true, NoLog: true,
		LocalMsg: ops.LocalOnlyMsg("检查 Java 仅支持在本机操作", "检查 Java 仅支持在经 SSH 转发打开的管理页里操作"),
		LocalMessage: func() *msg.Message {
			if runtime.GOOS == "linux" {
				return msg.New("runtime.checkSSH", nil, "检查 Java 仅支持在经 SSH 转发打开的管理页里操作")
			}
			return msg.New("runtime.checkLocal", nil, "检查 Java 仅支持在本机操作")
		},
		Desc:   "对列表里已知的一套 Java 跑一次 java -version，核对是否能正常启动、大版本是否正确，并把结果记入内存缓存。",
		Params: ops.Object(map[string]*ops.Schema{"path": ops.String("java.exe 或 JDK 目录的路径").Len(0, 500)}),
		Run: func(ctx context.Context, _ ops.Caller, a ops.Args) (any, error) {
			p, err := bind[struct {
				Path string `json:"path"`
			}](a)
			if err != nil {
				return nil, err
			}
			if strings.TrimSpace(p.Path) == "" {
				return nil, ops.Errorf(400, "缺少参数 path")
			}
			resp, err := checkKnownJava(ctx, p.Path)
			if err != nil {
				return nil, ops.Errorf(400, "%s", err.Error())
			}
			return resp, nil
		},
	})

	var (
		redlMu      sync.Mutex
		redlRunning = map[int]string{}
		dlMu        sync.Mutex
		dlRunning   = map[int]string{}
	)
	runningUsersOfJava := func(dir string) []string {
		var running []string
		for _, i := range c.Mgr.List() {
			_, cfgPath := i.JavaSnapshot()
			runPath := i.RunningJavaPath()
			cfgMatch := inst.JavaPathInside(cfgPath, dir)
			runMatch := inst.JavaPathInside(runPath, dir)
			if runMatch || (cfgMatch && slices.Contains([]string{"starting", "running", "stopping"}, i.Status())) {
				running = append(running, i.Name)
			}
		}
		return running
	}

	c.reg.Register(&ops.Op{
		Name: "java.redownload", Title: "重新下载便携 Java", Level: ops.HumanOnly, LocalOnly: true, AllowRemoteAdmin: true,
		LocalMsg: ops.LocalOnlyMsg("重新下载 Java 仅支持在本机操作", "重新下载 Java 仅支持在经 SSH 转发打开的管理页里操作"),
		Desc:     "启动后台任务重新下载并校验 MineDeck 的便携 Java（先下到临时目录、检查通过后再替换，有开着的服务器正在用它时回 409）。",
		Params:   ops.Object(map[string]*ops.Schema{"major": ops.Integer("要重新下载的 Java 大版本，如 8、17、21")}),
		Run: func(_ context.Context, _ ops.Caller, a ops.Args) (any, error) {
			p, err := bind[struct {
				Major int `json:"major"`
			}](a)
			if err != nil {
				return nil, err
			}
			if p.Major < 8 || p.Major > 64 {
				return nil, ops.Errorf(400, "参数 major 应在 8 到 64 之间")
			}
			dir := java.Dir(p.Major)
			if running := runningUsersOfJava(dir); len(running) > 0 {
				return nil, ops.Errorf(409, "服务器正在使用 Java %d 运行（%s），请先停止服务器再重新下载", p.Major, strings.Join(running, "、"))
			}
			if java.Removing(p.Major) {
				return nil, ops.Errorf(409, "Java %d 正在卸载，请稍后再试", p.Major)
			}

			redlMu.Lock()
			if id, ok := redlRunning[p.Major]; ok {
				redlMu.Unlock()
				return map[string]string{"taskId": id}, nil
			}
			t, tctx := c.Mgr.Tasks.New(fmt.Sprintf("重新下载 Java %d", p.Major), []string{"重新下载 Java 运行时", "检查并替换"})
			t.SetKind("java")
			if rb, merr := json.Marshal(map[string]any{"major": p.Major}); merr == nil {
				t.SetRetry(tasks.RetrySpec{Op: "java.redownload", Args: rb, Persist: true})
			}
			redlRunning[p.Major] = t.ID()
			redlMu.Unlock()

			major := p.Major
			go func() {
				t.StartStep(0)
				err := redownloadJava(
					tctx,
					major,
					func(targetDir string) error {
						if running := runningUsersOfJava(targetDir); len(running) > 0 {
							return ops.Errorf(409, "服务器正在使用 Java %d 运行（%s），请先停止服务器再重新下载", major, strings.Join(running, "、"))
						}
						return nil
					},
					func() { t.StartStep(1) },
					t.Logf,
					t.ProgressWith(fmt.Sprintf("重新下载 Java %d", major), tasks.Progress{Kind: "other", ItemID: "replaceJava"}),
					t.NetSwitch,
				)
				redlMu.Lock()
				delete(redlRunning, major)
				redlMu.Unlock()
				if err != nil {
					t.Fail(err)
					return
				}
				t.Finish(fmt.Sprintf("java-%d", major))
			}()
			return map[string]string{"taskId": t.ID()}, nil
		},
	})

	c.reg.Register(&ops.Op{
		Name: "java.download", Title: "下载 Java 运行时", Level: ops.HumanOnly, LocalOnly: true, AllowRemoteAdmin: true,
		LocalMsg: ops.LocalOnlyMsg("下载 Java 仅支持在本机操作", "下载 Java 仅支持在经 SSH 转发打开的管理页里操作"),
		Desc:     "从设置页直接启动后台任务下载并检查一套 MineDeck 管理的 Java 运行时（同一时间串行下载，重复发起复用同一任务）。",
		Params:   ops.Object(map[string]*ops.Schema{"major": ops.Integer("要下载的 Java 大版本，如 8、11、16、17、21、25")}),
		Run: func(_ context.Context, _ ops.Caller, a ops.Args) (any, error) {
			p, err := bind[struct {
				Major int `json:"major"`
			}](a)
			if err != nil {
				return nil, err
			}
			if p.Major < 8 || p.Major > 64 {
				return nil, ops.Errorf(400, "参数 major 应在 8 到 64 之间")
			}
			if java.Removing(p.Major) {
				return nil, ops.Errorf(409, "Java %d 正在卸载，请稍后再试", p.Major)
			}

			dlMu.Lock()
			if id, ok := dlRunning[p.Major]; ok {
				dlMu.Unlock()
				return map[string]string{"taskId": id}, nil
			}
			t, tctx := c.Mgr.Tasks.New(fmt.Sprintf("下载 Java %d", p.Major), []string{"下载 Java 运行时", "检查是否可启动"})
			t.SetKind("java")
			if rb, merr := json.Marshal(map[string]any{"major": p.Major}); merr == nil {
				t.SetRetry(tasks.RetrySpec{Op: "java.download", Args: rb, Persist: true})
			}
			dlRunning[p.Major] = t.ID()
			dlMu.Unlock()

			major := p.Major
			go func() {
				t.StartStep(0)
				exePath, err := ensureJava(tctx, major, t.Logf, t.JavaDownloadProgress(major), t.NetSwitch)
				if err == nil {
					t.StartStep(1)
					t.Logf("正在检查 Java %d 是否可以正常启动…", major)
					chk, cerr := checkKnownJava(tctx, exePath)
					if cerr != nil {
						err = cerr
					} else if !chk.OK {
						err = fmt.Errorf("Java %d 未通过启动检查：%s", major, chk.Reason)
					}
				}
				dlMu.Lock()
				delete(dlRunning, major)
				dlMu.Unlock()
				if err != nil {
					t.Fail(err)
					return
				}
				t.Logf("Java %d 已就绪：%s", major, exePath)
				t.Finish(fmt.Sprintf("java-%d", major))
			}()
			return map[string]string{"taskId": t.ID()}, nil
		},
	})
}

func (c *cat) aiStage5Ops() {
	localMsg := ops.LocalOnlyMsg("AI 设置仅支持在本机修改（含 Key 和接口地址）", "AI 设置仅支持在经 SSH 转发打开的管理页里修改（含 Key 和接口地址）")
	c.reg.Register(&ops.Op{
		Name: "ai.readfiles.set", Title: "设置 AI 读取本机文件权限", Level: ops.HumanOnly, LocalOnly: true, LocalMsg: localMsg,
		Desc: "设置本机 AI 助手读取 MineDeck 文件夹以外本机文件的权限档位：ask（每次询问，默认）、always（总是允许）、never（不允许）；仅本机可改。",
		Params: ops.Object(map[string]*ops.Schema{
			"mode": ops.String("权限档位：ask、always、never").OneOf("", "ask", "always", "never"),
		}),
		Run: func(_ context.Context, caller ops.Caller, a ops.Args) (any, error) {
			p, err := bind[struct {
				Mode string `json:"mode"`
			}](a)
			if err != nil {
				return nil, err
			}
			if p.Mode == "" {
				return nil, ops.Errorf(400, "缺少参数 mode")
			}
			if err := c.AI.SetReadFiles(ai.ReadFilesMode(p.Mode)); err != nil {
				return nil, ops.Errorf(400, "%s", err.Error())
			}
			return c.aiView(caller), nil
		},
	})
}

func (c *cat) downloadUpdateStage5Ops() {
	c.reg.Register(&ops.Op{
		Name: "app.trustedhost.remove", Title: "移除信任的下载站点", Level: ops.HumanOnly, LocalOnly: true, AllowRemoteAdmin: true,
		LocalMsg: ops.LocalOnlyMsg("信任站点仅支持在本机修改", "信任站点仅支持在经 SSH 转发打开的管理页里修改"),
		Desc:     "从全局配置中移除一条已信任的自定义下载站点，下次整合包导入遇到该站点时重新询问。",
		Params: ops.Object(map[string]*ops.Schema{
			"host":  ops.String("要移除的主机名（不含协议与端口）").Len(0, 255),
			"scope": ops.String("可选作用域（为空时移除该主机的全部记录）").Len(0, 64),
		}),
		Run: func(_ context.Context, caller ops.Caller, a ops.Args) (any, error) {
			p, err := bind[struct {
				Host  string `json:"host"`
				Scope string `json:"scope"`
			}](a)
			if err != nil {
				return nil, err
			}
			host := strings.TrimSpace(p.Host)
			if host == "" {
				return nil, ops.Errorf(400, "缺少参数 host")
			}
			removed, err := app.RemoveTrustedHost(host, p.Scope)
			if err != nil {
				return nil, err
			}
			return map[string]any{
				"removed":      removed,
				"trustedHosts": c.publicConfig(caller).TrustedHosts,
			}, nil
		},
	})

	c.reg.Register(&ops.Op{
		Name: "app.update.status", Title: "查看更新下载进度", Level: ops.HumanOnly, NoLog: true,
		Desc: "返回两步更新的当前下载状态（idle、downloading、ready、error）以及已下载/总字节数。",
		Run: func(_ context.Context, _ ops.Caller, _ ops.Args) (any, error) {
			return update.Status(), nil
		},
	})

	c.reg.Register(&ops.Op{
		Name: "app.update.download", Title: "下载新版本更新", Level: ops.HumanOnly,
		Desc: "在后台下载并校验最新可用版本（两步更新的第一步），完成后由 app.update.apply 触发重启替换。",
		Run: func(ctx context.Context, _ ops.Caller, _ ops.Args) (any, error) {
			st, err := update.StartDownload(ctx, app.GetConfig().UpdateRepo)
			if err != nil {
				if err.Error() == "已是最新版本" {
					return nil, ops.Errorf(400, "%s", err.Error())
				}
				return nil, ops.Wrap(502, err)
			}
			return st, nil
		},
	})
}

var (
	checkRelocate   = relocate.Check
	executeRelocate = relocate.Execute
)

func (c *cat) relocateStage5Ops() {
	c.reg.Register(&ops.Op{
		Name: "app.relocate.check", Title: "检查程序存放位置", Level: ops.HumanOnly, NoLog: true,
		Desc: "检查首次运行时程序是否位于桌面、下载、文档、盘根、临时目录或 OneDrive 同步目录，并给出建议搬家路径。",
		Run: func(_ context.Context, _ ops.Caller, _ ops.Args) (any, error) {
			if isLinuxHeadless() {
				return nil, headlessUnsupportedErr("检查程序存放位置")
			}
			return checkRelocate(), nil
		},
	})

	c.reg.Register(&ops.Op{
		Name: "app.relocate.execute", Title: "移动 MineDeck 至专门文件夹", Level: ops.HumanOnly, LocalOnly: true,
		LocalMsg: unsupportedOnLinuxMsg("移动程序文件夹仅支持在本机操作", "移动程序文件夹"),
		Desc:     "复制程序至目标文件夹、写入初始配置、创建桌面快捷方式并从新位置重新打开，随后退出当前进程（仅本机）。",
		Params: ops.Object(map[string]*ops.Schema{
			"destDir":      ops.String("目标文件夹的完整路径").Len(0, 500),
			"source":       ops.String("服务端核心与 Java 下载线路").OneOf("", "auto", "mirror", "official"),
			"modSource":    ops.String("模组与插件下载线路").OneOf("", "auto", "mirror", "official"),
			"updateSource": ops.String("软件更新线路").OneOf("", "auto", "site", "github"),
		}),
		Run: func(_ context.Context, _ ops.Caller, a ops.Args) (any, error) {
			if isLinuxHeadless() {
				return nil, headlessUnsupportedErr("移动程序文件夹")
			}
			req, err := bind[relocate.Request](a)
			if err != nil {
				return nil, err
			}
			if strings.TrimSpace(req.DestDir) == "" {
				return nil, ops.Errorf(400, "缺少参数 destDir")
			}
			res, err := executeRelocate(req)
			if err != nil {
				if errors.Is(err, relocate.ErrDestHasCopy) {
					return nil, ops.Wrap(409, msg.Reword(err.Error(), msg.FromError(err)))
				}
				return nil, err
			}
			if c.Shutdown != nil {
				go func() {
					time.Sleep(300 * time.Millisecond)
					c.Shutdown()
				}()
			}
			return res, nil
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
