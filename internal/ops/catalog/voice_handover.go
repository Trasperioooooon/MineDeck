package catalog

import (
	"context"
	"errors"
	"fmt"

	"minedeck/internal/musicshare"
	"minedeck/internal/tasks"
	"minedeck/internal/tunnel"
)

// 准备好新隧道后才停旧隧道。失败时保留已创建的记录供重试，避免重复占用平台名额。
func (c *cat) activateVoiceTunnel(ctx context.Context, t *tasks.Task, tun voiceTunnelStore, inst, id string) (result musicshare.VoiceHostResult, err error) {
	if err := ctx.Err(); err != nil {
		return result, err
	}
	_, next, others := voiceTunnelsOf(tun.List(), inst)
	if next == nil || next.ID != id {
		return result, errors.New("语音隧道建好了，但列表里一时找不到它，请到「联机」页查看")
	}
	status := ""
	if i, err := c.Mgr.Get(inst); err == nil {
		status = i.Status()
	}
	started := false
	if !next.Running && (!next.AutoStart || status != "stopped") {
		if err := tun.Start(id); err != nil {
			return result, fmt.Errorf("语音隧道「%s」没能启动：%w", next.Name, err)
		}
		started = true
		t.Logf("已启动语音隧道「%s」", next.Name)
	} else if !next.Running {
		t.Logf("语音隧道「%s」跟随服务器启动，下次开服时一起启动", next.Name)
	}

	var changed []*tunnel.Status
	defer func() {
		if err == nil || len(others) == 0 {
			return
		}
		if started && voiceStatusMatches(tun, next, true) {
			if e := tun.Stop(id); e != nil {
				t.Logf("未能停止本次启动的语音隧道「%s」：%v", next.Name, e)
			}
		}
		for i := len(changed) - 1; i >= 0; i-- {
			old := changed[i]
			if e := restoreVoiceTunnel(tun, old); e != nil {
				t.Logf("未能恢复原语音隧道「%s」：%v", old.Name, e)
			}
		}
	}()

	for _, old := range others {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		// 停上一条时可能已经等待了几秒，不能继续处理已改绑或另行启动的记录。
		if !voiceStatusMatches(tun, old, old.Running) {
			return result, errors.New("语音隧道的绑定或状态已改变")
		}
		if old.Running {
			if err := tun.Stop(old.ID); err != nil {
				return result, fmt.Errorf("新的语音隧道有了，但原来的语音隧道「%s」没能停掉：%w", old.Name, err)
			}
			if !voiceStatusMatches(tun, old, false) {
				return result, errors.New("语音隧道的绑定或状态已改变")
			}
		}
		// 解绑失败时，前一步成功停止的这一条也需要重新启动。
		changed = append(changed, old)
		off := false
		if err := tun.BindActive(old.ID, "", &off); err != nil {
			return result, fmt.Errorf("新的语音隧道有了，但原来的语音隧道「%s」没能解除绑定：%w", old.Name, err)
		}
	}

	if err := ctx.Err(); err != nil {
		return result, err
	}
	t.StartStep(2)
	result, err = c.Music.ApplyVoiceHost(inst)
	if err == nil {
		for _, old := range changed {
			t.Logf("原来的语音隧道「%s」走的是%s，和现在的游戏隧道不是同一家：已停止并解除绑定", old.Name, voiceProvTitle(old.Provider))
		}
	}
	return result, err
}

func voiceStatusMatches(tun voiceTunnelStore, old *tunnel.Status, running bool) bool {
	now, ok := findTunnelStatus(tun.List(), old.ID)
	return ok && sameVoiceConfig(now, old) && now.Bound == old.Bound && now.AutoStart == old.AutoStart && now.Running == running
}

func sameVoiceConfig(now tunnel.Status, old *tunnel.Status) bool {
	return now.Provider == old.Provider && now.Purpose == old.Purpose && now.ProxyID == old.ProxyID &&
		now.LocalPort == old.LocalPort && now.RemotePort == old.RemotePort && now.LocalIP == old.LocalIP &&
		now.ServerAddr == old.ServerAddr && now.ServerPort == old.ServerPort && now.Proto == old.Proto
}

func restoreVoiceTunnel(tun voiceTunnelStore, old *tunnel.Status) error {
	now, ok := findTunnelStatus(tun.List(), old.ID)
	if !ok || !sameVoiceConfig(now, old) {
		return errors.New("语音隧道的配置已改变")
	}
	if now.Bound == "" && !now.AutoStart {
		if err := tun.BindActive(old.ID, old.Bound, &old.AutoStart); err != nil {
			return err
		}
	} else if now.Bound != old.Bound || now.AutoStart != old.AutoStart {
		return errors.New("语音隧道的绑定已改变")
	}
	if old.Running && !now.Running {
		return tun.Start(old.ID)
	}
	return nil
}
