package catalog

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"minedeck/internal/app"
	"minedeck/internal/frpacct"
	"minedeck/internal/inst"
	"minedeck/internal/mcsrc"
	"minedeck/internal/modpack"
	"minedeck/internal/ops"
	"minedeck/internal/tasks"
	"minedeck/internal/tunnel"
)

const (
	stagedModpackTTL = 30 * time.Minute
	stagedModpackMax = 8
)

type stagedModpack struct {
	id            string
	pack          *modpack.Pack
	zipPath       string
	fileName      string
	created       time.Time
	levelNameOnly bool
}

type modpackStageStore struct {
	mu    sync.Mutex
	items map[string]*stagedModpack
}

func newModpackStageStore() *modpackStageStore {
	return &modpackStageStore{items: map[string]*stagedModpack{}}
}

func (s *modpackStageStore) pruneLocked(now time.Time) {
	for id, it := range s.items {
		if now.Sub(it.created) > stagedModpackTTL {
			delete(s.items, id)
			_ = os.Remove(it.zipPath)
		}
	}
	for len(s.items) >= stagedModpackMax {
		var oldestID string
		var oldestTime time.Time
		for id, it := range s.items {
			if oldestID == "" || it.created.Before(oldestTime) {
				oldestID = id
				oldestTime = it.created
			}
		}
		if oldestID == "" {
			break
		}
		if old := s.items[oldestID]; old != nil {
			_ = os.Remove(old.zipPath)
		}
		delete(s.items, oldestID)
	}
}

func (s *modpackStageStore) put(pack *modpack.Pack, zipPath, fileName string, levelNameOnly bool) string {
	var buf [8]byte
	_, _ = rand.Read(buf[:])
	id := "mp_" + hex.EncodeToString(buf[:])
	now := time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pruneLocked(now)
	s.items[id] = &stagedModpack{
		id:            id,
		pack:          pack,
		zipPath:       zipPath,
		fileName:      fileName,
		created:       now,
		levelNameOnly: levelNameOnly,
	}
	return id
}

func (s *modpackStageStore) get(id string) (*stagedModpack, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	it, ok := s.items[id]
	if !ok {
		return nil, false
	}
	if now.Sub(it.created) > stagedModpackTTL {
		delete(s.items, id)
		_ = os.Remove(it.zipPath)
		return nil, false
	}
	return it, true
}

func (s *modpackStageStore) delete(id string, removeFile bool) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	it, ok := s.items[id]
	if !ok {
		return false
	}
	delete(s.items, id)
	if removeFile && it.zipPath != "" {
		_ = os.Remove(it.zipPath)
	}
	return true
}

// wireStage3TunnelCreator 接入建服/导入整合包完成后随手配置内网穿透隧道的回调（B3-05 / B3-06 / C10）。
// 按官方公开文档与草图独立重写：支持自建全局 frps、OpenFrp、樱花穿透；新建与导入均保持 AutoStart=false。
func (c *cat) wireStage3TunnelCreator() {
	if c.Mgr == nil {
		return
	}
	c.Mgr.SetTunnelCreator(adaptTunnelCreator(c.createInstanceTunnel))
}

func adaptTunnelCreator(create inst.TunnelCreator) inst.TunnelCreator {
	return func(ctx context.Context, i *inst.Instance, req inst.CreateTunnelReq) error {
		err := create(ctx, i, req)
		var platformErr *frpacct.OnPlatformError
		if !errors.As(err, &platformErr) {
			return err
		}
		var result inst.TunnelCreationResult
		switch platformErr.Kind {
		case frpacct.OnPlatformCreated, frpacct.OnPlatformCreatedNoID:
			result = inst.TunnelCreated
		case frpacct.OnPlatformMaybe:
			result = inst.TunnelMaybeCreated
		default:
			return err
		}
		return &inst.TunnelSetupError{Err: err, PlatformResult: result, Detail: platformErr.Error()}
	}
}

func (c *cat) createInstanceTunnel(ctx context.Context, i *inst.Instance, req inst.CreateTunnelReq) error {
	localPort := i.ConnectPort()
	if localPort <= 0 {
		if mcsrc.KindOf(i.Core) == mcsrc.KindProxy {
			localPort = 25565
		} else {
			localPort = i.Port()
		}
	}
	if localPort <= 0 {
		localPort = 25565
	}
	if (c.Port > 0 && localPort == c.Port) || (func() bool { lp := app.LocalAdminPort(); return lp > 0 && localPort == lp }()) {
		return ops.Errorf(403, "本地端口 %d 是 MineDeck 自身监听端口，不能配置穿透隧道", localPort)
	}
	var checkPort func(int) error
	if req.NonLocal {
		checkPort = c.nonLocalPortChecker(tunnel.PurposeGame)
	}
	switch req.Provider {
	case "custom":
		if req.NonLocal {
			if err := checkNonLocalTunnelTarget(c, ops.Caller{Local: false}, "custom", "", "127.0.0.1", localPort, tunnel.PurposeGame, true); err != nil {
				return err
			}
		}
		if c.Tun == nil {
			return fmt.Errorf("隧道管理尚未准备好")
		}
		cfg := app.GetConfig()
		if strings.TrimSpace(cfg.FrpsAddr) == "" || cfg.FrpsPort <= 0 {
			return fmt.Errorf("尚未配置全局自建 frps 服务端地址与端口，请先在「设置 → 内网穿透」填写")
		}
		_, err := c.Tun.Add(tunnel.Tunnel{
			Provider:   "custom",
			Name:       i.Name,
			RemotePort: req.RemotePort,
			LocalPort:  localPort,
			Bound:      i.Name,
			Purpose:    tunnel.PurposeGame,
			AutoStart:  false,
		})
		return err
	case frpacct.OpenFrp, frpacct.NatFrp:
		if req.NonLocal {
			if err := checkNonLocalTunnelTarget(c, ops.Caller{Local: false}, req.Provider, "", "127.0.0.1", localPort, tunnel.PurposeGame, false); err != nil {
				return err
			}
		}
		if c.Accounts == nil {
			return fmt.Errorf("穿透平台账户服务尚未准备好")
		}
		if proxyID := req.ProxyIDString(); proxyID != "" {
			_, err := c.Accounts.ImportTunnel(ctx, frpacct.ImportRequest{
				Provider:         req.Provider,
				ProxyID:          proxyID,
				Purpose:          tunnel.PurposeGame,
				Bound:            i.Name,
				LocalPort:        localPort,
				NonLocal:         req.NonLocal,
				CheckAllowedPort: checkPort,
			})
			return err
		}
		pub := false
		if req.PublicGame != nil {
			pub = *req.PublicGame
		}
		_, err := c.Accounts.CreateTunnel(ctx, frpacct.CreateRequest{
			Provider:         req.Provider,
			Node:             req.NodeID(),
			LocalPort:        localPort,
			Purpose:          tunnel.PurposeGame,
			Bound:            i.Name,
			NameHint:         i.Name,
			PublicGame:       pub,
			NonLocal:         req.NonLocal,
			CheckAllowedPort: checkPort,
		})
		return err
	default:
		return fmt.Errorf("不支持的内网穿透服务商：%s", req.Provider)
	}
}

func (c *cat) stage3ModpackOps() {
	store := newModpackStageStore()

	c.reg.Register(&ops.Op{
		Name: "instance.import.scan", Title: "扫描整合包压缩包", Level: ops.HumanOnly, LocalOnly: true, AllowRemoteAdmin: true, NoLog: true,
		Desc: "两步导入整合包第一步（B3-09）：解析上传到缓存目录的整合包或现成服务端压缩包，暂存 uploadId 并返回核心、版本、文件数、图标预览与现成服务端 server.properties 摘要。",
		Params: ops.Object(map[string]*ops.Schema{
			"file":     ops.String("已上传到缓存目录的整合包文件"),
			"fileName": ops.String("上传时的原文件名（只用来显示，不参与任何路径）"),
		}, "file"),
		Run: func(ctx context.Context, _ ops.Caller, a ops.Args) (any, error) {
			p, err := bind[struct {
				File     string `json:"file"`
				FileName string `json:"fileName"`
			}](a)
			if err != nil {
				return nil, err
			}
			if filepath.Dir(filepath.Clean(p.File)) != filepath.Join(app.CacheDir, "import") {
				return nil, ops.Errorf(400, "整合包文件不在上传文件夹里")
			}
			pack, err := modpack.Parse(p.File)
			if modpack.MayBeClient(err) {
				if ok, e := modpack.UnwrapLauncher(p.File); e != nil {
					err = e
				} else if ok {
					pack, err = modpack.Parse(p.File)
				}
			}
			if modpack.MayBeClient(err) || pack != nil && pack.NeedsConversion() {
				start, e := c.Toolbox.AnalyzeImport(p.File, p.FileName)
				if e != nil {
					_ = os.Remove(p.File)
					return nil, toolboxErr(e)
				}
				return map[string]any{"action": "convert", "conversion": start}, nil
			}
			if err != nil {
				_ = os.Remove(p.File)
				return nil, err
			}
			if pack.Format == modpack.FormatServer && pack.Root == "" {
				if name := modpack.DisplayNameFromUpload(p.FileName); name != "" {
					pack.Name = name
				}
			}
			pack.Reclassify(app.TrustedHostFunc(app.TrustScopeModpack))
			extra := modpack.InspectScan(pack)
			levelNameOnly := false
			if extra.HasServerProps {
				levelNameOnly, err = importWorldProps(ctx, pack, nil)
				if err != nil {
					_ = os.Remove(p.File)
					return nil, err
				}
			}
			uploadID := store.put(pack, p.File, p.FileName, levelNameOnly)

			hostSet := map[string]bool{}
			for _, pf := range pack.Pending {
				if pf.Reason == modpack.ReasonHost {
					for _, rawURL := range pf.URLs {
						if u, perr := url.Parse(rawURL); perr == nil && u.Hostname() != "" {
							hostSet[strings.ToLower(u.Hostname())] = true
						}
					}
				}
			}
			pendingHosts := make([]string, 0, len(hostSet))
			for h := range hostSet {
				pendingHosts = append(pendingHosts, h)
			}
			sort.Strings(pendingHosts)

			res := map[string]any{
				"uploadId":       uploadID,
				"format":         pack.Format,
				"name":           pack.Name,
				"version":        pack.Version,
				"summary":        pack.Summary,
				"core":           pack.Core,
				"kind":           mcsrc.KindOf(pack.Core),
				"mc":             pack.MC,
				"loader":         pack.Loader,
				"mcFromLog":      pack.MCFromLog,
				"filesTotal":     len(pack.Files) + len(pack.CFRefs) + len(pack.Pending),
				"overridesCount": extra.OverridesCount,
				"cfCount":        len(pack.CFRefs),
				"hasCfKey":       strings.TrimSpace(app.CFKey()) != "",
				"pendingCount":   len(pack.Pending),
				"pendingHosts":   pendingHosts,
				"clientOnly":     len(pack.ClientOnly),
			}
			if extra.Icon != "" {
				res["icon"] = extra.Icon
			}
			if pack.Format == modpack.FormatServer {
				// 只带启动脚本的服务端包：核心不在包里，导入时按包里写明的版本下载安装（界面上说一声，这一步要联网、要几分钟）
				res["installCore"] = pack.InstallCore
				res["hasServerProps"] = extra.HasServerProps
				if levelNameOnly {
					res["levelNameOnly"] = true
				}
				res["eula"] = extra.EULA
				if extra.Port > 0 {
					res["port"] = extra.Port
				}
				if extra.MOTD != "" {
					res["motd"] = extra.MOTD
				}
				if len(extra.Files) > 0 {
					res["files"] = extra.Files
				}
			}
			return res, nil
		},
	})

	c.reg.Register(&ops.Op{
		Name: "instance.import.convert", Title: "检查整合包中的客户端模组", Level: ops.HumanOnly, LocalOnly: true, AllowRemoteAdmin: true, NoLog: true,
		Params: ops.Object(map[string]*ops.Schema{"uploadId": ops.String("扫描返回的暂存编号")}, "uploadId"),
		Run: func(_ context.Context, _ ops.Caller, a ops.Args) (any, error) {
			v, err := bind[struct {
				UploadID string `json:"uploadId"`
			}](a)
			if err != nil {
				return nil, err
			}
			staged, ok := store.get(strings.TrimSpace(v.UploadID))
			if !ok {
				return nil, ops.Errorf(404, "整合包暂存已过期，请重新选择")
			}
			if staged.pack.Format == modpack.FormatServer {
				return nil, ops.Errorf(400, "现成服务端无需转换")
			}
			// 继续使用原上传，不把文件路径交给前端。只有成功移交后才摘除暂存记录。
			start, err := c.Toolbox.AnalyzeImport(staged.zipPath, staged.fileName)
			if err != nil {
				return nil, toolboxErr(err)
			}
			store.delete(staged.id, false)
			return start, nil
		},
	})

	c.reg.Register(&ops.Op{
		Name: "instance.import.discard", Title: "放弃暂存的整合包", Level: ops.HumanOnly, LocalOnly: true, AllowRemoteAdmin: true, NoLog: true,
		Desc:   "清理两步导入整合包暂存的上传压缩包，释放缓存空间。",
		Params: ops.Object(map[string]*ops.Schema{"uploadId": ops.String("扫描返回的暂存编号")}, "uploadId"),
		Run: func(_ context.Context, _ ops.Caller, a ops.Args) (any, error) {
			p, err := bind[struct {
				UploadID string `json:"uploadId"`
			}](a)
			if err != nil {
				return nil, err
			}
			removed := store.delete(strings.TrimSpace(p.UploadID), true)
			return map[string]any{"discarded": removed}, nil
		},
	})

	createTwoStepParams := map[string]*ops.Schema{
		"uploadId": ops.String("第一步扫描返回的暂存编号"),
	}
	for k, v := range createParams {
		if k == "name" || k == "xmxMb" || k == "port" || k == "eula" || k == "onlineMode" || k == "allowFlight" ||
			k == "motd" || k == "difficulty" || k == "gamemode" || k == "root" || k == "whitelist" ||
			k == "whitelistPlayers" || k == "lanBroadcast" || k == "icon" || k == "tunnel" {
			createTwoStepParams[k] = v
		}
	}
	createTwoStepParams["localSource"] = ops.String("本地来源目录（可选）：老服务器目录，待决文件凡在这里有的按原样保留（仅本机生效）")

	c.reg.Register(&ops.Op{
		Name: "instance.import.create", Title: "从已扫描的整合包创建服务器", Level: ops.HumanOnly, LocalOnly: true, AllowRemoteAdmin: true,
		Desc:   "两步导入整合包第二步（B3-09）：按 uploadId 与确认后的参数启动导入任务，返回 taskId。",
		Params: ops.Object(createTwoStepParams, "uploadId"),
		Run: func(ctx context.Context, caller ops.Caller, a ops.Args) (any, error) {
			p, err := bind[struct {
				UploadID string `json:"uploadId"`
				inst.CreateReq
			}](a)
			if err != nil {
				return nil, err
			}
			req := p.CreateReq
			if !caller.Local {
				if strings.TrimSpace(req.Root) != "" || strings.TrimSpace(req.LocalSource) != "" {
					return nil, ops.Errorf(403, "非本机请求禁止指定主机存放目录或本地来源目录")
				}
				if err := checkInstancePortNonLocal(c, caller, req.Port); err != nil {
					return nil, err
				}
				req.Root, req.LocalSource = "", ""
			}
			if req.Tunnel != nil {
				req.Tunnel.NonLocal = !caller.Local
			}
			staged, ok := store.get(strings.TrimSpace(p.UploadID))
			if !ok {
				return nil, ops.Errorf(404, "整合包暂存已过期或不存在，请重新选择文件")
			}
			xmx, err := c.defaultOrCheckMem(req.XmxMB)
			if err != nil {
				return nil, err
			}
			req.XmxMB = xmx

			// 重新 Parse 一份干净的 Pack（避免前一次校验失败后复用修改过的结构，也保持 Retry 与一次上传一致）
			pack, err := modpack.Parse(staged.zipPath)
			if err != nil {
				store.delete(staged.id, true)
				return nil, err
			}
			if pack.Format == modpack.FormatServer && pack.Root == "" {
				if name := modpack.DisplayNameFromUpload(staged.fileName); name != "" {
					pack.Name = name
				}
			}
			if err := checkModpackPortsNonLocal(c, caller, pack, req.Port); err != nil {
				return nil, err
			}

			if staged.levelNameOnly {
				copied, err := importWorldProps(ctx, pack, &req)
				if err != nil {
					return nil, err
				}
				if !copied {
					return nil, ops.Errorf(404, "整合包暂存已过期，请重新选择")
				}
			}
			stash, _ := c.Mgr.Tasks.StashUpload(pack.ZipPath)
			id, err := c.Mgr.ImportModpackAsync(pack, req, app.CFKey())
			if err != nil {
				c.Mgr.Tasks.RemoveStash(stash)
				if staged.levelNameOnly {
					_ = os.Remove(pack.ZipPath)
				}
				return nil, err
			}
			// 任务接管 pack.ZipPath。另写了导入副本时，原暂存包由暂存表清理。
			store.delete(staged.id, staged.levelNameOnly)

			// 构造重试参数，指向已存的 instance.import 以便 C2 重试
			retryMap := map[string]any{}
			_ = json.Unmarshal(a, &retryMap)
			delete(retryMap, "uploadId")
			if !caller.Local {
				delete(retryMap, "root")
				delete(retryMap, "localSource")
			}
			retryMap["file"] = pack.ZipPath
			retryMap["fileName"] = staged.fileName
			if rb, merr := json.Marshal(retryMap); merr == nil {
				c.Mgr.Tasks.SetRetry(id, tasks.RetrySpec{
					Op:         "instance.import",
					Args:       rb,
					StashFile:  stash,
					RestoreRel: filepath.ToSlash(filepath.Join("import", filepath.Base(pack.ZipPath))),
					Persist:    true,
				})
			}
			return map[string]any{
				"taskId": id,
				"pack": map[string]any{
					"name": pack.Name, "mc": pack.MC, "core": pack.Core, "loader": pack.Loader, "mcFromLog": pack.MCFromLog,
					"format": pack.Format, "installCore": pack.InstallCore, "files": len(pack.Files) + len(pack.CFRefs), "pending": len(pack.Pending),
				},
			}, nil
		},
	})
}
