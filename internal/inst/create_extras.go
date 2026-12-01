package inst

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"minedeck/internal/dl"
	"minedeck/internal/frpacct"
	"minedeck/internal/mclog"
	"minedeck/internal/mcsrc"
	"minedeck/internal/tasks"
)

// CreateTunnelReq 新建服务器或导入整合包时顺手配置的穿透隧道参数（B3-05 / B3-06 / C10）。
// 按官方公开文档与草图独立重写：支持自建全局 frps、OpenFrp、樱花穿透（新建节点或导入已有隧道）。
type CreateTunnelReq struct {
	Provider   string `json:"provider"`             // custom | openfrp | natfrp
	RemotePort int    `json:"remotePort,omitempty"` // custom：公网端口 1–65535
	Node       any    `json:"node,omitempty"`       // openfrp/natfrp：新建隧道的节点 ID（数字或数字串）
	PublicGame *bool  `json:"publicGame,omitempty"` // natfrp：是否公开招人（nil 按 true）
	ProxyID    any    `json:"proxyId,omitempty"`    // openfrp/natfrp：导入已有隧道的平台编号（字符串或正整数）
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

const createTunnelStepName = "配置内网穿透隧道"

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
				return fmt.Errorf("白名单玩家名格式不对（1~16 位字母数字下划线）：%s", name)
			}
			seen[low] = true
			cleaned = append(cleaned, name)
		}
		if len(cleaned) > 100 {
			return fmt.Errorf("初始白名单最多添加 100 位玩家")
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
					return fmt.Errorf("自建 frps 的公网端口需在 1 到 65535 之间")
				}
			case "openfrp", "natfrp":
				if req.Tunnel.ProxyIDString() == "" && req.Tunnel.NodeID() <= 0 {
					return fmt.Errorf("请选择穿透节点或要导入的已有隧道")
				}
			default:
				return fmt.Errorf("不支持的内网穿透服务商：%s", p)
			}
			if m.getTunnelCreator() == nil {
				return fmt.Errorf("内网穿透功能尚未准备好")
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
func writeCreateExtras(ctx context.Context, t *tasks.Task, dir string, req CreateReq) error {
	if strings.TrimSpace(req.Icon) != "" {
		pngBytes, err := DecodeServerIcon(req.Icon)
		if err != nil {
			return err
		}
		if len(pngBytes) > 0 {
			if err := writeFileNoHardlink(filepath.Join(dir, "server-icon.png"), pngBytes, 0o644); err != nil {
				return fmt.Errorf("写入服务器图标失败：%w", err)
			}
			t.Logf("已写入服务器图标（server-icon.png）")
		}
	}
	if len(req.WhitelistPlayers) == 0 || mcsrc.KindOf(req.Core) == mcsrc.KindProxy {
		return nil
	}
	onlineMode := req.OnlineMode
	if props, err := LoadProps(filepath.Join(dir, "server.properties")); err == nil {
		if v, ok := props.Get("online-mode"); ok {
			onlineMode = strings.EqualFold(strings.TrimSpace(v), "true")
		}
	}
	wlPath := filepath.Join(dir, "whitelist.json")
	var fallback []string
	for _, name := range req.WhitelistPlayers {
		uuid := ""
		if onlineMode {
			u, err := lookupOnlineUUIDQuick(ctx, name)
			if err != nil {
				uuid = offlineUUID(name)
				fallback = append(fallback, name)
			} else {
				uuid = u
			}
		} else {
			uuid = offlineUUID(name)
		}
		if err := upsertPlayerFile(wlPath, name, map[string]any{
			"uuid": uuid,
			"name": name,
		}); err != nil {
			return fmt.Errorf("写入初始白名单失败：%w", err)
		}
	}
	t.Logf("已写入初始白名单（%d 位玩家）", len(req.WhitelistPlayers))
	if len(fallback) > 0 {
		t.AddWarning(tasks.Warning{
			Kind:  "whitelist-uuid",
			Title: fmt.Sprintf("%d 位白名单玩家未查到正版 UUID", len(fallback)),
			Note:  fmt.Sprintf("创建时未能连上 Mojang 查询 %s 的正版 UUID，已先写入离线 UUID；开服后在「玩家 → 白名单」里删掉再重新添加即可自动校准。", strings.Join(fallback, "、")),
		})
	}
	return nil
}

// runCreateTunnelStep 在服务器已登记完成后执行隧道创建（C10）。失败只记 tunnel-create 警告，不回滚、不让建服失败。
func (m *Manager) runCreateTunnelStep(parent context.Context, t *tasks.Task, stepIdx int, i *Instance, req CreateTunnelReq) {
	t.StartStep(stepIdx)
	fn := m.getTunnelCreator()
	if fn == nil {
		t.Logf("⚠ 内网穿透功能尚未就绪，跳过隧道配置")
		t.AddWarning(tasks.Warning{
			Kind:  "tunnel-create",
			Title: "未能配置内网穿透隧道",
			Note:  "内网穿透模块未初始化；服务器已正常创建，请稍后到「网络与联机」手动添加隧道。",
		})
		return
	}
	t.Logf("正在配置内网穿透隧道（%s）…", req.Provider)
	tctx, cancel := context.WithTimeout(context.WithoutCancel(parent), 90*time.Second)
	defer cancel()
	err := fn(tctx, i, req)
	if err == nil {
		t.Logf("内网穿透隧道已配置完成（默认未勾选随服自动开启，开服后可在「网络与联机」启动）")
		return
	}
	t.Logf("⚠ 内网穿透隧道未能完成配置（服务器已正常创建）：%v", err)
	var ope *frpacct.OnPlatformError
	if errors.As(err, &ope) {
		switch ope.Kind {
		case frpacct.OnPlatformCreated, frpacct.OnPlatformCreatedNoID:
			t.AddWarning(tasks.Warning{
				Kind:  "tunnel-create",
				Title: "穿透隧道已在平台上建好，但未写入本机（alreadyOnPlatform）",
				Note:  fmt.Sprintf("%s。请到这台服务器的「网络与联机」里选择「导入已有隧道」，不要再次新建以免重复占用平台名额。", ope.Error()),
			})
			return
		case frpacct.OnPlatformMaybe:
			t.AddWarning(tasks.Warning{
				Kind:  "tunnel-create",
				Title: "穿透隧道可能已在平台上建好（请核对已有隧道）",
				Note:  fmt.Sprintf("%s。请稍后到「网络与联机」→「已有隧道」刷新确认，没有再重建。", ope.Error()),
			})
			return
		}
	}
	t.AddWarning(tasks.Warning{
		Kind:  "tunnel-create",
		Title: "内网穿透隧道未完成配置",
		Note:  fmt.Sprintf("%v。服务器已正常创建，可稍后到「网络与联机」重新配置。", err),
	})
}
