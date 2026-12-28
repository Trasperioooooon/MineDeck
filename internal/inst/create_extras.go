package inst

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"minedeck/internal/dl"
	"minedeck/internal/mclog"
	"minedeck/internal/mcsrc"
	"minedeck/internal/msg"
	"minedeck/internal/serverprops"
	"minedeck/internal/tasks"
)

// CreateTunnelReq 新建服务器或导入整合包时顺手配置的穿透隧道参数（B3-05 / B3-06 / C10）。
// 按官方公开文档与草图独立重写：支持自建全局 frps、OpenFrp、樱花穿透（新建节点或导入已有隧道）。
type CreateTunnelReq struct {
	Provider   string `json:"provider"`             // custom | openfrp | natfrp
	RemotePort int    `json:"remotePort,omitempty"` // custom：公网端口 1–65535
	Node       any    `json:"node,omitempty"`       // openfrp/natfrp：新建隧道的节点 ID（数字或数字串）
	PublicGame *bool  `json:"publicGame,omitempty"` // natfrp：是否公开招人（nil 按 false，不公开）
	ProxyID    any    `json:"proxyId,omitempty"`    // openfrp/natfrp：导入已有隧道的平台编号（字符串或正整数）
	NonLocal   bool   `json:"-"`                    // 由操作层按调用者身份注入，禁止客户端 JSON 伪造
}

// NodeID 解析节点 ID（大于 0 有效）。
func (r CreateTunnelReq) NodeID() int {
	switch v := r.Node.(type) {
	case int:
		return v
	case int64:
		return int(v)
	case float64:
		return int(v)
	case json.Number:
		if n, err := v.Int64(); err == nil {
			return int(n)
		}
	case string:
		if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil {
			return n
		}
	}
	return 0
}

// ProxyIDString 解析导入已有隧道的编号（非空有效）。
func (r CreateTunnelReq) ProxyIDString() string {
	switch v := r.ProxyID.(type) {
	case string:
		return strings.TrimSpace(v)
	case int:
		if v > 0 {
			return strconv.Itoa(v)
		}
	case int64:
		if v > 0 {
			return strconv.FormatInt(v, 10)
		}
	case float64:
		if v >= 1 {
			return strconv.FormatInt(int64(v), 10)
		}
	case json.Number:
		if n, err := v.Int64(); err == nil && n > 0 {
			return strconv.FormatInt(n, 10)
		}
	}
	return ""
}

// TunnelCreator 在实例登记完成后为新服务器配置一条穿透隧道（由操作层注入）。
type TunnelCreator func(ctx context.Context, i *Instance, req CreateTunnelReq) error

// TunnelCreationResult 表示穿透平台上的隧道创建结果。
type TunnelCreationResult uint8

const (
	TunnelCreated TunnelCreationResult = iota + 1
	TunnelMaybeCreated
)

// TunnelSetupError 由操作层的 TunnelCreator 回调在隧道未能写入本机时构造。
// 任务日志保留完整的原始错误，告警只使用平台返回的详情。
type TunnelSetupError struct {
	Err            error
	PlatformResult TunnelCreationResult
	Detail         string
}

func (e *TunnelSetupError) Error() string { return e.Err.Error() }
func (e *TunnelSetupError) Unwrap() error { return e.Err }

// SetTunnelCreator 登记新建/导入时创建穿透隧道的回调（操作层在启动时注入）。
func (m *Manager) SetTunnelCreator(fn TunnelCreator) {
	m.mu.Lock()
	m.tunnelCreator = fn
	m.mu.Unlock()
}

func (m *Manager) getTunnelCreator() TunnelCreator {
	m.mu.Lock()
	fn := m.tunnelCreator
	m.mu.Unlock()
	return fn
}

var createTunnelStepName = createStepMessages["setupTunnel"].Text

// validateCreateExtras 校验图标（64×64 PNG）、初始白名单玩家名（B3-04）、随建隧道参数（C10）。
func (m *Manager) validateCreateExtras(req *CreateReq) error {
	if strings.TrimSpace(req.Icon) != "" {
		if _, err := DecodeServerIcon(req.Icon); err != nil {
			return err
		}
	}
	if len(req.WhitelistPlayers) > 0 {
		cleaned := make([]string, 0, len(req.WhitelistPlayers))
		seen := make(map[string]bool, len(req.WhitelistPlayers))
		for _, raw := range req.WhitelistPlayers {
			name := strings.TrimSpace(raw)
			if name == "" {
				continue
			}
			low := strings.ToLower(name)
			if seen[low] {
				continue
			}
			if !mclog.ValidName(name) {
				return msg.Errorf("install.extra.player", msg.Args{"player": name}, "白名单玩家名格式不对（1~16 位字母数字下划线）：%s", name)
			}
			seen[low] = true
			cleaned = append(cleaned, name)
		}
		if len(cleaned) > 100 {
			return msg.Errorf("install.extra.tooMany", nil, "初始白名单最多添加 100 位玩家")
		}
		if mcsrc.KindOf(req.Core) == mcsrc.KindProxy && len(cleaned) > 0 {
			return fmt.Errorf("代理端不支持白名单玩家列表")
		}
		req.WhitelistPlayers = cleaned
	}
	if req.Tunnel != nil {
		p := strings.ToLower(strings.TrimSpace(req.Tunnel.Provider))
		if p == "" {
			req.Tunnel = nil
		} else {
			req.Tunnel.Provider = p
			switch p {
			case "custom":
				if req.Tunnel.RemotePort < 1 || req.Tunnel.RemotePort > 65535 {
					return msg.Errorf("install.extra.port", nil, "自建 frps 的公网端口需在 1 到 65535 之间")
				}
			case "openfrp", "natfrp":
				if req.Tunnel.ProxyIDString() == "" && req.Tunnel.NodeID() <= 0 {
					return msg.Errorf("install.extra.node", nil, "请选择穿透节点或要导入的已有隧道")
				}
			default:
				return msg.Errorf("install.extra.unsupported", msg.Args{"provider": p}, "不支持的内网穿透服务商：%s", p)
			}
			if m.getTunnelCreator() == nil {
				return msg.Errorf("install.extra.unready", nil, "内网穿透功能尚未准备好")
			}
		}
	}
	return nil
}

// mojangProfileBase 供单元测试替换 Mojang 查询地址，默认直连官方接口。
var mojangProfileBase = "https://api.mojang.com/users/profiles/minecraft/"

func lookupOnlineUUIDQuick(ctx context.Context, player string) (string, error) {
	var resp struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := dl.FetchJSON(cctx, []string{mojangProfileBase + player}, &resp); err != nil || len(resp.ID) != 32 {
		return "", fmt.Errorf("未能查到 %s 的正版 UUID", player)
	}
	id := resp.ID
	return id[0:8] + "-" + id[8:12] + "-" + id[12:16] + "-" + id[16:20] + "-" + id[20:32], nil
}

// writeCreateExtras 写入用户上传的 64×64 服务器图标（server-icon.png）与初始白名单玩家（whitelist.json）。
// 要排在别人给的 server.properties（整合包覆盖目录、现成服务端和服务端包里的）落盘、改完端口和白名单以后：
// 用户给的图标盖掉包里的，白名单玩家的 UUID 按那时的正版验证设置算（见 writeInitialWhitelist）。
// withCreateWhitelistCtx、runServerImport 都是这个顺序。
func writeCreateExtras(ctx context.Context, t *tasks.Task, dir string, req CreateReq) error {
	if strings.TrimSpace(req.Icon) != "" {
		pngBytes, err := DecodeServerIcon(req.Icon)
		if err != nil {
			return err
		}
		if len(pngBytes) > 0 {
			if err := writeFileNoHardlink(filepath.Join(dir, "server-icon.png"), pngBytes, 0o644); err != nil {
				return msg.Errorf("install.extra.iconFailed", msg.Args{"error": msg.Cause(err)}, "写入服务器图标失败：%w", err)
			}
			t.LogMessage(msg.New("install.extra.iconReady", nil, "已写入服务器图标（server-icon.png）"))
		}
	}
	if len(req.WhitelistPlayers) == 0 || mcsrc.KindOf(req.Core) == mcsrc.KindProxy {
		return nil
	}
	return writeInitialWhitelist(ctx, t, dir, req.WhitelistPlayers, req.OnlineMode)
}

// serverOnlineMode 服务端开起来以后实际用的正版验证设置：按服务端的读法读 dir 里的 server.properties
// （同一项写了几行认最后一行）。文件在、没写这一项的，服务端按默认的正版；文件还没有的按 fallback（新建表单、导入页上选的）。
func serverOnlineMode(dir string, fallback bool) bool {
	props := serverprops.JavaPropsOf(filepath.Join(dir, "server.properties"))
	if props == nil {
		return fallback
	}
	v, ok := props["online-mode"]
	if !ok {
		return true
	}
	return strings.EqualFold(strings.TrimSpace(v), "true")
}

// writeInitialWhitelist 把初始白名单玩家（新建表单、导入页上填的）写进 dir 的 whitelist.json。
// UUID 按 serverOnlineMode 算：正版的查 Mojang，查不到先写离线 UUID、给 whitelist-uuid 警告；离线的直接算。
// 名单里已经有同名玩家的（整合包、服务端包自带的 whitelist.json，可能是在另一种正版验证设置下写的），用算出来的 UUID 盖掉那一条；
// 正版却没查到的留着原来那条，不拿离线 UUID 去盖。名单里别的玩家原样留着。
// 查的时候 ctx 结束了（用户取消、导入的总时限到了）不算没查到：直接回 ctx 的错，后面的玩家不写、不给警告。
func writeInitialWhitelist(ctx context.Context, t *tasks.Task, dir string, players []string, fallbackOnline bool) error {
	onlineMode := serverOnlineMode(dir, fallbackOnline)
	wlPath := filepath.Join(dir, "whitelist.json")
	var fallback, kept []string
	for _, name := range players {
		uuid := offlineUUID(name)
		if onlineMode {
			u, err := lookupOnlineUUIDQuick(ctx, name)
			switch {
			case err == nil:
				uuid = u
			case ctx.Err() != nil:
				// lookupOnlineUUIDQuick 只说没查到，看不出是不是 ctx 结束了，要看外面这个 ctx；它自己那 5 秒到了照旧算没查到
				return ctx.Err()
			case slices.ContainsFunc(readPlayerFile(wlPath), func(e PlayerEntry) bool { return strings.EqualFold(e.Name, name) }):
				kept = append(kept, name)
				continue
			default:
				fallback = append(fallback, name)
			}
		}
		if err := putPlayerFile(wlPath, name, map[string]any{"uuid": uuid, "name": name}); err != nil {
			return msg.Errorf("install.extra.listFailed", msg.Args{"error": msg.Cause(err)}, "写入初始白名单失败：%w", err)
		}
	}
	// 按实际写的分开说：正版服里查到正版 UUID 的、留着原来那条的、先写离线 UUID 的不是一回事
	if !onlineMode {
		t.LogMessage(msg.Sprintf("install.extra.offline", msg.Args{"count": len(players)}, "已写入初始白名单（%d 位玩家，按离线模式算的 UUID）", len(players)))
	} else if n := len(players) - len(kept) - len(fallback); n > 0 {
		t.LogMessage(msg.Sprintf("install.extra.online", msg.Args{"count": n}, "已写入初始白名单（%d 位玩家，按正版模式查到的 UUID）", n))
	}
	if len(kept) > 0 {
		t.LogMessage(msg.Sprintf("install.extra.kept", msg.Args{"players": playerNames(kept)}, "没查到 %s 的正版 UUID，白名单里原来就有，留着原来那一条", strings.Join(kept, "、")))
	}
	if len(fallback) > 0 {
		t.LogMessage(msg.Sprintf("install.extra.fallback", msg.Args{"players": playerNames(fallback)}, "没查到 %s 的正版 UUID，先写入了离线 UUID", strings.Join(fallback, "、")))
		t.AddWarning(tasks.Warning{
			Kind:     "whitelist-uuid",
			TitleMsg: msg.Sprintf("install.extra.uuidWarning", msg.Args{"count": len(fallback)}, "%d 位白名单玩家未查到正版 UUID", len(fallback)),
			Note:     fmt.Sprintf("创建时未能连上 Mojang 查询 %s 的正版 UUID，已先写入离线 UUID；开服后在「玩家 → 白名单」里删掉再重新添加即可自动校准。", strings.Join(fallback, "、")),
			NoteMsg:  msg.Sprintf("install.extra.uuidAdvice", msg.Args{"players": playerNames(fallback)}, "创建时未能查到正版 UUID，已先写入离线 UUID；开服后在「玩家 → 白名单」中仅移除并重新添加 %s 即可自动校准。白名单中原有的记录已保留，无需处理。", strings.Join(fallback, "、")),
		})
	}
	return nil
}

// 玩家列表只有一项时直接传入名字，多项时由词包决定分隔方式。
// 二分组合使嵌套深度随名单长度对数增长。
func playerNames(names []string) any {
	if len(names) == 0 {
		return ""
	}
	if len(names) == 1 {
		return names[0]
	}
	mid := len(names) / 2
	first, rest := playerNames(names[:mid]), playerNames(names[mid:])
	return msg.Sprintf("install.extra.players", msg.Args{"first": first, "rest": rest}, "%s、%s", first, rest)
}

// runCreateTunnelStep 在服务器已登记完成后执行隧道创建（C10）。失败只记 tunnel-create 警告，不回滚、不让建服失败。
func (m *Manager) runCreateTunnelStep(parent context.Context, t *tasks.Task, stepIdx int, i *Instance, req CreateTunnelReq) {
	t.StartStep(stepIdx)
	fn := m.getTunnelCreator()
	if fn == nil {
		t.LogMessage(msg.New("install.extra.unavailable", nil, "⚠ 内网穿透功能尚未就绪，跳过隧道配置"))
		t.AddWarning(tasks.Warning{
			Kind:     "tunnel-create",
			TitleMsg: msg.New("install.extra.missing", nil, "未能配置内网穿透隧道"),
			Note:     "内网穿透模块未初始化；服务器已正常创建，请稍后到「网络与联机」手动添加隧道。",
			NoteMsg:  msg.New("install.extra.manual", nil, "内网穿透模块未初始化；服务器已正常创建，请稍后到「联机」手动添加隧道。"),
		})
		return
	}
	t.LogMessage(msg.Sprintf("install.extra.creating", msg.Args{"provider": req.Provider}, "正在配置内网穿透隧道（%s）…", req.Provider))
	tctx, cancel := context.WithTimeout(context.WithoutCancel(parent), 90*time.Second)
	defer cancel()
	err := fn(tctx, i, req)
	if err == nil {
		display := msg.New("install.extra.ready", nil, "内网穿透隧道已保存，尚未连接，未跟随服务器启动；可到「联机」启动隧道或开启「跟随服务器启动」")
		if req.Provider == "custom" {
			display = msg.New("install.extra.customReady", nil, "自建 frps 隧道已保存，尚未连接，未跟随服务器启动；可到「联机」开启「自建 frps」并点击「保存并连接」")
		}
		t.LogWeb("内网穿透隧道已配置完成（默认未勾选随服自动开启，开服后可在「网络与联机」启动）", display)
		return
	}
	t.LogMessage(msg.Sprintf("install.extra.failed", msg.Args{"error": msg.Cause(err)}, "⚠ 内网穿透隧道未能完成配置（服务器已正常创建）：%v", err))
	var setupErr *TunnelSetupError
	if errors.As(err, &setupErr) {
		switch setupErr.PlatformResult {
		case TunnelCreated:
			t.AddWarning(tasks.Warning{
				Kind:     "tunnel-create",
				TitleMsg: msg.New("install.extra.exists", nil, "穿透隧道已在平台上建好，但未写入本机（alreadyOnPlatform）"),
				Note:     fmt.Sprintf("%s。请到这台服务器的「网络与联机」里选择「导入已有隧道」，不要再次新建以免重复占用平台名额。", setupErr.Detail),
				NoteMsg:  msg.Sprintf("install.extra.existsHelp", msg.Args{"detail": setupErr.Detail}, "%s。请到这台服务器的「联机」里选择「已有隧道」，不要再次新建以免重复占用平台名额。", setupErr.Detail),
			})
			return
		case TunnelMaybeCreated:
			t.AddWarning(tasks.Warning{
				Kind:     "tunnel-create",
				TitleMsg: msg.New("install.extra.uncertain", nil, "穿透隧道可能已在平台上建好（请核对已有隧道）"),
				Note:     fmt.Sprintf("%s。请稍后到「网络与联机」→「已有隧道」刷新确认，没有再重建。", setupErr.Detail),
				NoteMsg:  msg.Sprintf("install.extra.uncertainHelp", msg.Args{"detail": setupErr.Detail}, "%s。请稍后到「联机」→「已有隧道」刷新确认，没有再重建。", setupErr.Detail),
			})
			return
		}
	}
	t.AddWarning(tasks.Warning{
		Kind:     "tunnel-create",
		TitleMsg: msg.New("install.extra.incomplete", nil, "内网穿透隧道未完成配置"),
		Note:     fmt.Sprintf("%v。服务器已正常创建，可稍后到「网络与联机」重新配置。", err),
		NoteMsg:  msg.Sprintf("install.extra.incompleteHelp", msg.Args{"error": msg.Cause(err)}, "%v。服务器已正常创建，可稍后到「联机」重新配置。", err),
	})
}
