// 服务器详情页 · 联机标签（B3-06 / B3-07 / B4-07 / C1 / C9）。
// 按穿透平台官方公开 API 文档与 docs/设计与参考/API.md 独立实现，复用 parts/net-panel.js（mode: "manage"）。

import { isLeft } from "../../core/api.js";
import { h } from "../../core/dom.js";
import { openURL } from "../../core/host.js";
import * as router from "../../core/router.js";
import { confirm } from "../../kit/confirm.js";
import { createCopyButton } from "../../kit/copy.js";
import { setHold } from "../../kit/hold.js";
import { openMenu } from "../../kit/menu.js";
import { errorState } from "../../kit/states.js";
import { createSwitch } from "../../kit/switch.js";
import { setTip } from "../../kit/tip.js";
import { toast, toastErr } from "../../kit/toast.js";
import { icon } from "../../lib/icons.js";
import { createNetPanel, styles as netPanelStyles } from "../../parts/net-panel.js";

export const styles = [...netPanelStyles, "pages/inst-net.css"];

const PROV_NAME = { openfrp: "OpenFrp", natfrp: "樱花穿透" };
const CONSOLE_URL = {
  openfrp: "https://console.openfrp.net/",
  natfrp: "https://www.natfrp.com/tunnel/",
};

function normProv(p) {
  const s = String(p || "").toLowerCase();
  return s === "sakura" ? "natfrp" : s;
}

function provTitle(p) {
  return PROV_NAME[normProv(p)] || p;
}

function platIn(p, left = " ", right = " ") {
  const name = provTitle(p);
  return /^[A-Za-z]/.test(name) ? `${left}${name}${right}` : name;
}

function tunState(t) {
  if (!t) return { cls: "is-off", text: "已停止" };
  if (t.running && t.online) return { cls: "is-ok", text: "运行中" };
  if (t.running) return { cls: "is-warn", text: "连接中" };
  if (t.lastError) return { cls: "is-err", text: "连接失败" };
  return { cls: "is-off", text: "已停止" };
}

function boundTunnelsOf(tunnels, instName) {
  const mine = (tunnels || []).filter(t => t && t.boundInstance === instName);
  const game = mine.find(t => t.purpose !== "voice" && (normProv(t.provider) === "openfrp" || normProv(t.provider) === "natfrp")) || null;
  const voice = mine.find(t => t.purpose === "voice" && (normProv(t.provider) === "openfrp" || normProv(t.provider) === "natfrp")) || null;
  const custom = mine.find(t => t.provider === "custom" && t.purpose !== "voice") || null;
  return { game, voice, custom };
}

export async function mount(ctx, shell) {
  const encName = encodeURIComponent(shell.name);
  let inst = shell.getInst();
  let local = shell.isLocal();
  let tunnels = shell.getTunnels() || [];
  let tunnelsErr = typeof shell.getTunnelsError === "function" ? shell.getTunnelsError() : null;
  let frpsCfg = null;
  let lanIps = [];
  let vlans = [];
  let hasSVC = false;
  let rawVoicePort = 24454;
  let voicePortFound = false;
  let moveWarnText = "";
  let busyOp = false;
  let busyLabel = "";
  let panel = null;
  let boundRefs = null;
  let frpsMetaRefs = null;
  let lastPort = 0;
  let lastLanB = true;
  let lastLanHold = "";

  const root = h("div", { class: "nt-page" });
  ctx.el.replaceChildren(root);

  function gamePortOf() {
    if (!inst) return 25565;
    if (inst.kind === "proxy") return Number(inst.connectPort) || 0;
    return Number(inst.port) || 25565;
  }

  function effectiveVoicePort() {
    if (rawVoicePort === -1) return gamePortOf() || 25565;
    return rawVoicePort > 0 ? rawVoicePort : 24454;
  }

  async function refreshTunnelsAndApp() {
    let tunErr = null;
    const canMusic = !!(inst && inst.core !== "vanilla" && inst.kind !== "proxy");
    const [tu, appRes, modsRes, musicRes] = await Promise.all([
      ctx.api.get("/api/tunnels").catch(e => { if (isLeft(e)) throw e; tunErr = e; return null; }),
      ctx.api.get("/api/app").catch(e => { if (isLeft(e)) throw e; return null; }),
      canMusic
        ? ctx.api.get(`/api/instances/${encName}/mods`).catch(e => { if (isLeft(e)) throw e; return null; })
        : Promise.resolve(null),
      canMusic
        ? ctx.api.get(`/api/instances/${encName}/music`).catch(e => { if (isLeft(e)) throw e; return null; })
        : Promise.resolve(null),
    ]);
    if (Array.isArray(tu)) {
      tunnels = tu;
      tunnelsErr = null;
    } else if (tunErr) {
      tunnelsErr = tunErr;
    }
    const cfg = appRes && appRes.config;
    frpsCfg = cfg && cfg.frpsAddr
      ? { addr: cfg.frpsAddr, port: Number(cfg.frpsPort) || 7000, tokenSet: !!cfg.frpsTokenSet }
      : null;
    if (appRes && Array.isArray(appRes.lanIps)) lanIps = appRes.lanIps.slice();
    if (appRes && Array.isArray(appRes.vlans)) vlans = appRes.vlans.slice();
    if (modsRes && Array.isArray(modsRes.mods)) {
      hasSVC = modsRes.mods.some(m => !m.disabled && (
        String(m.id || "").toLowerCase() === "voicechat" ||
        String(m.file || "").toLowerCase().includes("voicechat")
      ));
    }
    if (musicRes && typeof musicRes === "object") {
      if (musicRes.svc && musicRes.svc.installed) hasSVC = true;
      if (musicRes.voice && musicRes.voice.found && typeof musicRes.voice.port === "number") {
        voicePortFound = true;
        rawVoicePort = musicRes.voice.port;
      }
    }
  }

  function renderTunnelsError(err) {
    if (panel) { panel.destroy(); panel = null; }
    boundRefs = null;
    frpsMetaRefs = null;
    const node = errorState("无法读取隧道配置", err, {
      onRetry: () => ctx.run(async () => {
        await refreshTunnelsAndApp();
        if (tunnelsErr) {
          renderTunnelsError(tunnelsErr);
          return;
        }
        mountPanel();
        shell.refresh();
      }),
    });
    if (node) root.replaceChildren(h("div", { class: "nt-err-state" }, node));
  }

  async function syncAll() {
    await refreshTunnelsAndApp();
    if (tunnelsErr && !panel) {
      renderTunnelsError(tunnelsErr);
      return;
    }
    if (panel) {
      panel.setFrps(frpsCfg);
      const { custom } = boundTunnelsOf(tunnels, inst.name);
      panel.setFrpsState({
        frpsOn: !!(custom && custom.running),
        remotePort: custom && custom.remotePort ? String(custom.remotePort) : "",
      });
      panel.rerender();
    }
    shell.refresh();
  }

  // ---- 后台移动任务轮询（C9 换节点 / 换平台） ----
  async function pollMoveTask(taskId, onStep) {
    for (;;) {
      const snap = await ctx.api.get(`/api/tasks/${encodeURIComponent(taskId)}`);
      if (snap && Array.isArray(snap.steps) && onStep) {
        const runningStep = snap.steps.find(s => s.status === "running");
        if (runningStep) onStep(runningStep.name);
      }
      if (snap && snap.ended) {
        if (snap.error) throw new Error(snap.error);
        return snap;
      }
      await ctx.wait(new Promise(r => setTimeout(r, 350)));
    }
  }

  async function runTunnelToggle(t) {
    if (!t || busyOp) return;
    busyOp = true;
    panel?.rerender();
    try {
      await ctx.api.post(`/api/tunnels/${encodeURIComponent(t.id)}/${t.running ? "stop" : "start"}`);
      await syncAll();
    } catch (e) {
      if (!isLeft(e)) toastErr(t.running ? "无法停止隧道" : "无法启动隧道", e);
    } finally {
      busyOp = false;
      panel?.rerender();
    }
  }

  async function runAutoStart(t, on, sw) {
    try {
      await ctx.api.put(`/api/tunnels/${encodeURIComponent(t.id)}/autostart`, { autoStart: on });
      t.autoStart = on;
      await refreshTunnelsAndApp();
      shell.refresh();
    } catch (e) {
      if (!isLeft(e)) {
        sw.setChecked(!on, { silent: true });
        toastErr("无法修改跟随服务器启动", e);
      }
    }
  }

  // ---- 删除隧道弹窗（支持连同平台删除 + 关联语音隧道一并删除） ----
  async function openDeleteTunnelDialog(prov, target, extraVoice) {
    const pName = provTitle(prov);
    const pState = panel?.getState();
    const acctOk = local && pState?.accounts?.[prov]?.state === "connected";
    let withPlatform = acctOk;

    const isVoiceTarget = target && target.purpose === "voice";
    const delSw = createSwitch({
      label: `同时删除${platIn(prov)}上的${extraVoice ? "这两条" : "该"}隧道`,
      checked: withPlatform,
      disabled: !acctOk,
      tip: `关闭时仅移除 MineDeck 中的记录，保留${platIn(prov)}上的隧道，后续可在「已有隧道」中重新绑定`,
      reason: !local
        ? "仅支持在运行 MineDeck 的电脑上删除平台隧道，此处仅移除本机记录"
        : !acctOk
          ? `${pName} 账户未连接，仅移除 MineDeck 本机记录`
          : "",
      onChange: on => { withPlatform = on; },
    });

    const notes = [];
    if (extraVoice) {
      notes.push(`关联的语音隧道「${extraVoice.name}」也将一并删除。`);
    }
    if (target.running || (extraVoice && extraVoice.running)) {
      notes.push("删除前会自动停止正在运行的隧道。");
    }

    const body = h("div", { class: "nt-del-body" },
      notes.length ? h("p", { class: "nt-del-note", text: notes.join(" ") }) : null,
      h("div", { class: "nt-del-sw" }, delSw.el),
    );

    const choice = await ctx.wait(confirm({
      title: `删除${isVoiceTarget ? "语音" : "游戏"}隧道「${target.name}」？`,
      icon: "trash",
      danger: true,
      width: 420,
      body,
      okText: "删除隧道",
      cancelText: "取消",
    }));
    if (choice !== "ok") return;

    busyOp = true;
    panel?.rerender();
    try {
      const toRemove = extraVoice ? [extraVoice, target] : [target];
      for (const item of toRemove) {
        if (item.running) {
          await ctx.api.post(`/api/tunnels/${encodeURIComponent(item.id)}/stop`);
        }
        if (withPlatform) {
          await ctx.api.del(`/api/tunnels/${encodeURIComponent(item.id)}/with-platform`);
        } else {
          await ctx.api.del(`/api/tunnels/${encodeURIComponent(item.id)}`);
        }
      }
      await syncAll();
    } catch (e) {
      if (!isLeft(e)) toastErr("删除隧道失败", e);
      await syncAll().catch(err => { if (isLeft(err)) throw err; });
    } finally {
      busyOp = false;
      panel?.rerender();
    }
  }

  function handleMoveWarnings(snapRes, voiceSkippedWhy) {
    const warns = Array.isArray(snapRes && snapRes.warnings) ? snapRes.warnings.map(String) : [];
    const msgs = [];
    if (warns.some(w => /old-platform-kept|未删|保留/.test(w))) {
      msgs.push("旧平台上的原隧道未能自动删除，仅移除了本机记录，请前往原平台控制台手动清理。");
    }
    if (warns.some(w => /voice-move-failed|语音/.test(w))) {
      msgs.push("语音隧道未能同步迁移，请在下方重新检查语音隧道状态。");
    }
    if (voiceSkippedWhy) msgs.push(voiceSkippedWhy);
    if (msgs.length) {
      moveWarnText = msgs.join(" ");
      toast(moveWarnText);
    } else {
      moveWarnText = "";
    }
  }

  // ---- 新建 / 绑定已有 / 换节点 / 换平台主操作 ----
  async function runPlatformPrimaryAction(prov, snap) {
    if (busyOp) return;
    const { game: curGame, voice: curVoice } = boundTunnelsOf(tunnels, inst.name);
    const curProv = curGame ? normProv(curGame.provider) : "";
    const port = gamePortOf();

    // 三.2：若当前绑有语音隧道，核对目标节点是否支持 UDP 并随 C9 一并迁移
    const nodes = panel?.getState()?.nodes?.[prov] || [];
    const targetNodeObj = nodes.find(n => Number(n.id) === Number(snap.selectedNode));
    let voiceExtra = {};
    let voiceSkippedWhy = "";
    if (curVoice && (snap.swapMode || snap.tab !== "use")) {
      if (targetNodeObj && targetNodeObj.udp === false) {
        voiceSkippedWhy = "目标节点不支持 UDP，语音隧道未随迁。";
      } else if (Number(snap.selectedNode) > 0) {
        voiceExtra = { moveVoice: true, voiceNode: Number(snap.selectedNode) };
      }
    }

    busyOp = true;
    busyLabel = snap.swapMode ? "更换中…" : (curGame && curProv !== prov ? `切换至${platIn(prov, " ", "")}…` : "创建中…");
    panel?.rerender();

    try {
      if (snap.swapMode && curGame && curProv === prov) {
        // C9：同平台换节点（新节点建好并连稳后再停删旧节点，有语音隧道时一并随迁）
        const res = await ctx.api.post(`/api/tunnels/${encodeURIComponent(curGame.id)}/move`, {
          provider: prov,
          node: Number(snap.selectedNode),
          ...(prov === "natfrp" && snap.publicGame ? { publicGame: true } : {}),
          deleteOldOnPlatform: true,
          ...voiceExtra,
        });
        let snapRes = null;
        if (res && res.taskId) {
          snapRes = await pollMoveTask(res.taskId, step => {
            busyLabel = `${step}…`;
            panel?.rerender();
          });
        }
        handleMoveWarnings(snapRes, voiceSkippedWhy);
        panel.setSwapMode(false);
        await syncAll();
        return;
      }

      if (curGame && curProv && curProv !== prov) {
        // C9：跨平台切换（原平台旧隧道停用解绑、不从原平台删除，有语音隧道且目标支持 UDP 时随迁）
        const payload = snap.tab === "use"
          ? { provider: prov, proxyId: String(snap.selectedTunnel), deleteOldOnPlatform: false }
          : {
              provider: prov,
              node: Number(snap.selectedNode),
              ...(prov === "natfrp" && snap.publicGame ? { publicGame: true } : {}),
              deleteOldOnPlatform: false,
              ...voiceExtra,
            };
        const res = await ctx.api.post(`/api/tunnels/${encodeURIComponent(curGame.id)}/move`, payload);
        let snapRes = null;
        if (res && res.taskId) {
          snapRes = await pollMoveTask(res.taskId, step => {
            busyLabel = `${step}…`;
            panel?.rerender();
          });
        }
        handleMoveWarnings(snapRes, voiceSkippedWhy);
        await syncAll();
        return;
      }

      // 首次在该平台建隧道或绑定已有隧道
      let newId = "";
      if (snap.tab === "use") {
        const hit = (snap.tunnels || []).find(t => String(t.proxyId) === String(snap.selectedTunnel));
        if (hit && hit.imported) {
          newId = hit.imported;
          const localTun = tunnels.find(t => t.id === newId);
          if (localTun && localTun.running) {
            await ctx.api.post(`/api/tunnels/${encodeURIComponent(newId)}/stop`);
          }
          await ctx.api.put(`/api/tunnels/${encodeURIComponent(newId)}`, { boundInstance: inst.name });
        } else {
          const res = await ctx.api.post(`/api/accounts/${prov}/tunnels/import`, {
            proxyId: String(snap.selectedTunnel),
            purpose: "game",
            boundInstance: inst.name,
            ...(port > 0 ? { localPort: port } : {}),
          });
          newId = res && res.tunnel ? res.tunnel.id : "";
        }
      } else {
        const res = await ctx.api.post(`/api/accounts/${prov}/tunnels`, {
          node: Number(snap.selectedNode),
          localPort: port || 25565,
          purpose: "game",
          boundInstance: inst.name,
          nameHint: inst.name,
          ...(prov === "natfrp" && snap.publicGame ? { publicGame: true } : {}),
        });
        newId = res && res.tunnel ? res.tunnel.id : "";
      }

      if (newId) {
        await ctx.api.post(`/api/tunnels/${encodeURIComponent(newId)}/start`).catch(e => {
          if (isLeft(e)) throw e;
          toastErr("隧道已创建，但自动启动失败", e);
        });
      }
      await syncAll();
    } catch (e) {
      if (!isLeft(e)) {
        const prefix = snap.swapMode
          ? "更换节点失败（原隧道保持不变）"
          : (curGame && curProv !== prov ? "切换平台失败（原隧道保持不变）" : "操作失败");
        toastErr(prefix, e);
      }
    } finally {
      busyOp = false;
      busyLabel = "";
      panel?.rerender();
    }
  }

  // ---- Simple Voice Chat 同节点创建语音隧道 ----
  async function createVoiceTunnel(prov, gameTun) {
    if (busyOp || !gameTun) return;
    busyOp = true;
    panel?.rerender();
    try {
      const res = await ctx.api.post(`/api/accounts/${prov}/tunnels`, {
        node: Number(gameTun.nodeId),
        localPort: effectiveVoicePort(),
        purpose: "voice",
        boundInstance: inst.name,
        nameHint: inst.name,
      });
      const vid = res && res.tunnel ? res.tunnel.id : "";
      if (vid) {
        await ctx.api.post(`/api/tunnels/${encodeURIComponent(vid)}/start`).catch(e => {
          if (isLeft(e)) throw e;
          toastErr("语音隧道已创建，但自动启动失败", e);
        });
      }
      await syncAll();
    } catch (e) {
      if (!isLeft(e)) toastErr("创建语音隧道失败", e);
    } finally {
      busyOp = false;
      panel?.rerender();
    }
  }

  // ---- 自建 frps 保存 / 迁移老独立服务端（C1 + 补 2） ----
  async function handleSaveFrps({ frpsOn, remotePort }) {
    if (busyOp) return;
    const { custom } = boundTunnelsOf(tunnels, inst.name);
    const localPort = gamePortOf() || 25565;
    const rPort = remotePort ? Number(remotePort) : localPort;

    busyOp = true;
    try {
      if (!frpsOn) {
        if (custom && custom.running) {
          await ctx.api.post(`/api/tunnels/${encodeURIComponent(custom.id)}/stop`);
        }
        if (custom && custom.autoStart) {
          await ctx.api.put(`/api/tunnels/${encodeURIComponent(custom.id)}/autostart`, { autoStart: false });
        }
        toast("已关闭自建 frps");
      } else if (!custom) {
        const res = await ctx.api.post("/api/tunnels", {
          provider: "custom",
          name: `${inst.name}-frps`,
          serverAddr: "",
          serverPort: 0,
          localPort,
          remotePort: rPort,
          boundInstance: inst.name,
          purpose: "game",
          proto: "tcp",
          autoStart: false,
        });
        const id = res && res.id ? res.id : "";
        let autoErr = null;
        if (id) {
          await ctx.api.post(`/api/tunnels/${encodeURIComponent(id)}/start`);
          try {
            await ctx.api.put(`/api/tunnels/${encodeURIComponent(id)}/autostart`, { autoStart: true });
          } catch (ae) {
            if (isLeft(ae)) throw ae;
            autoErr = ae;
          }
        }
        if (autoErr) toastErr("自建 frps 隧道已连接，但开启跟随服务器启动失败", autoErr);
        else toast("自建 frps 隧道已连接，并已开启跟随服务器启动");
      } else {
        const needPatch = Number(custom.remotePort) !== rPort || Number(custom.localPort) !== localPort;
        if (needPatch) {
          if (custom.running) {
            await ctx.api.post(`/api/tunnels/${encodeURIComponent(custom.id)}/stop`);
          }
          await ctx.api.put(`/api/tunnels/${encodeURIComponent(custom.id)}`, {
            remotePort: rPort,
            localPort,
          });
          await ctx.api.post(`/api/tunnels/${encodeURIComponent(custom.id)}/start`);
        } else if (!custom.running) {
          await ctx.api.post(`/api/tunnels/${encodeURIComponent(custom.id)}/start`);
        }
        let autoErr = null;
        if (!custom.autoStart) {
          try {
            await ctx.api.put(`/api/tunnels/${encodeURIComponent(custom.id)}/autostart`, { autoStart: true });
          } catch (ae) {
            if (isLeft(ae)) throw ae;
            autoErr = ae;
          }
        }
        if (autoErr) toastErr("自建 frps 隧道已更新并启动，但开启跟随服务器启动失败", autoErr);
        else toast("自建 frps 隧道已更新并启动，已开启跟随服务器启动");
      }
      await syncAll();
    } catch (e) {
      if (!isLeft(e)) {
        toastErr("保存自建 frps 失败", e);
        await syncAll().catch(() => {});
      }
    } finally {
      busyOp = false;
      panel?.rerender();
    }
  }

  async function migrateLegacyFrps(custom) {
    if (busyOp || !custom) return;
    busyOp = true;
    panel?.rerender();
    try {
      const wasRunning = !!custom.running;
      if (wasRunning) {
        await ctx.api.post(`/api/tunnels/${encodeURIComponent(custom.id)}/stop`);
      }
      await ctx.api.put(`/api/tunnels/${encodeURIComponent(custom.id)}`, {
        serverAddr: "",
        serverPort: 0,
        clearCredential: true,
      });
      if (wasRunning) {
        await ctx.api.post(`/api/tunnels/${encodeURIComponent(custom.id)}/start`);
      }
      toast("已改用全局设置里的自建 frps 服务端");
      await syncAll();
    } catch (e) {
      if (!isLeft(e)) toastErr("改用全局自建 frps 失败", e);
    } finally {
      busyOp = false;
      panel?.rerender();
    }
  }

  function boundShapeSig(prov) {
    const { game, voice } = boundTunnelsOf(tunnels, inst.name);
    const g = game && normProv(game.provider) === prov ? game : null;
    const v = voice && normProv(voice.provider) === prov ? voice : null;
    return JSON.stringify([
      prov, local, hasSVC, !!moveWarnText, moveWarnText,
      g ? [g.id, g.nodeId, g.nodeName, g.name, g.platformName] : null,
      v ? [v.id, v.nodeId, v.nodeName, v.name, v.platformName] : null,
    ]);
  }

  function patchSingleCard(refs, t, { emptyAddr, isVoice }) {
    if (!refs || !t) return;
    refs.curTun = t;
    const st = tunState(t);
    refs.dotEl.className = `nt-dot ${st.cls}`;
    refs.stTxtEl.textContent = st.text;

    const addr = t.publicAddr || "";
    refs.addrValEl.className = "nt-addr-val" + (isVoice ? " is-sm" : "") + (addr ? "" : " is-empty");
    refs.addrValEl.textContent = addr || emptyAddr;
    if (refs.addrSig !== addr) {
      refs.addrSig = addr;
      refs.copySlot.replaceChildren(
        addr ? createCopyButton({ text: addr, label: isVoice ? "复制语音地址" : "复制公网地址", tip: "复制" }) : document.createTextNode(""),
      );
    }

    if (t.lastError) {
      refs.errBar.hidden = false;
      refs.errTxt.textContent = t.lastError;
    } else {
      refs.errBar.hidden = true;
      refs.errTxt.textContent = "";
    }

    refs.toggleBtn.className = (isVoice ? "k-btn k-btn-sm " : "k-btn ") + (t.running ? "k-btn-sdg" : "k-btn-pri");
    refs.toggleBtn.disabled = busyOp;
    refs.toggleBtn.replaceChildren(
      h("span", { class: "k-btn-lbl", html: icon(t.running ? "stop" : "play") }, t.running ? "停止隧道" : "启动隧道"),
    );
    refs.autoSw.setChecked(!!t.autoStart, { silent: true });
  }

  function patchBoundCardInPlace() {
    if (!boundRefs || !boundRefs.el.isConnected) return false;
    const { game, voice } = boundTunnelsOf(tunnels, inst.name);
    if (!game || normProv(game.provider) !== boundRefs.prov) return false;
    const vt = voice && normProv(voice.provider) === boundRefs.prov ? voice : null;
    if (boundRefs.shapeSig !== boundShapeSig(boundRefs.prov)) return false;
    patchSingleCard(boundRefs.game, game, { emptyAddr: "启动后显示公网地址", isVoice: false });
    if (boundRefs.voice && vt) {
      patchSingleCard(boundRefs.voice, vt, { emptyAddr: "启动后自动写入 voice_host", isVoice: true });
    }
    return true;
  }

  // ---- 渲染已绑定平台视图（游戏隧道 + 可选 Simple Voice Chat 语音隧道；三.12 对齐 detail-net.js） ----
  function renderBoundCard(prov, pState) {
    boundRefs = null;
    const { game, voice } = boundTunnelsOf(tunnels, inst.name);
    if (!game || normProv(game.provider) !== prov) return null;
    const vt = voice && normProv(voice.provider) === prov ? voice : null;
    const pName = provTitle(prov);

    const gRef = { curTun: game, addrSig: "" };
    const gDot = h("i", { class: "nt-dot" });
    const gStTxt = h("span", {});
    const gAddrVal = h("span", { class: "nt-addr-val" });
    const gCopySlot = h("span", { class: "nt-copy-slot" });
    const gErrTxt = h("span", {});
    const gErrBar = h("div", { class: "nt-err-bar", hidden: true }, h("span", { html: icon("warn") }), gErrTxt);

    const toggleBtn = h("button", {
      type: "button",
      class: "k-btn",
      onclick: () => ctx.run(() => runTunnelToggle(gRef.curTun)),
    });

    const swapBtn = h("button", {
      type: "button",
      class: "k-btn k-btn-sm",
      disabled: busyOp,
      text: "更换节点",
      "data-tip": "更换到其他节点：将在新节点创建隧道并连接，完成后删除平台上的原隧道",
      onclick: () => panel.setSwapMode(true, Number(gRef.curTun.nodeId) || 0),
    });
    if (!local) setHold(swapBtn, "更换节点仅支持在运行 MineDeck 的电脑上操作");
    else if (pState?.accounts?.[prov]?.state !== "connected") setHold(swapBtn, `请先在「设置 → 内网穿透」连接${platIn(prov, " ", "")}账户`);

    const moreBtn = h("button", {
      type: "button",
      class: "k-btn-ico",
      "aria-label": "更多隧道操作",
      "data-tip": "更多",
      html: icon("more"),
      onclick: e => {
        e.stopPropagation();
        const url = pState?.links?.[prov]?.console || CONSOLE_URL[prov];
        const latest = boundTunnelsOf(tunnels, inst.name);
        const curG = latest.game || gRef.curTun;
        const curV = latest.voice && normProv(latest.voice.provider) === prov ? latest.voice : null;
        openMenu(moreBtn, [
          {
            label: `在${platIn(prov)}控制台打开`,
            icon: "share",
            onSelect: () => openURL(url),
          },
          { sep: true },
          {
            label: "删除隧道…",
            icon: "trash",
            danger: true,
            onSelect: () => ctx.run(() => openDeleteTunnelDialog(prov, curG, curV)),
          },
        ], { align: "right", minWidth: 188 });
      },
    });

    const nodeTag = game.nodeName || game.nodeId
      ? h("span", { class: "nt-node-tag", text: `${game.nodeId ? `#${game.nodeId} ` : ""}${game.nodeName || ""}`.trim() })
      : null;

    const autoSw = createSwitch({
      label: "跟随服务器启动",
      checked: !!game.autoStart,
      tip: "服务器启动时自动启动隧道，停止时自动关闭",
      onChange: on => ctx.run(() => runAutoStart(gRef.curTun, on, autoSw)),
    });

    gRef.dotEl = gDot;
    gRef.stTxtEl = gStTxt;
    gRef.addrValEl = gAddrVal;
    gRef.copySlot = gCopySlot;
    gRef.errBar = gErrBar;
    gRef.errTxt = gErrTxt;
    gRef.toggleBtn = toggleBtn;
    gRef.autoSw = autoSw;
    patchSingleCard(gRef, game, { emptyAddr: "启动后显示公网地址", isVoice: false });

    const gameCard = h("div", { class: "nt-card" },
      h("div", { class: "nt-card-head" },
        h("div", { class: "nt-card-title" },
          h("span", { class: "nt-voice-ic", html: icon("globe") }),
          h("span", { class: "nt-voice-nm", text: "游戏隧道" }),
          h("span", { class: "nt-st" }, gDot, gStTxt),
          nodeTag,
        ),
        h("div", { class: "nt-card-acts" }, swapBtn, moreBtn),
      ),
      h("div", { class: "nt-card-body" },
        h("span", { class: "nt-lb", text: "公网联机地址" }),
        h("div", { class: "nt-addr-row" }, gAddrVal, gCopySlot),
        h("div", { class: "nt-kv-row", "data-tip": `在${platIn(prov)}控制台中对应的隧道名称` },
          h("span", { class: "nt-kv-k", text: "隧道" }),
          h("span", { class: "nt-meta-name", text: game.platformName || game.name }),
          h("span", { class: "nt-proto-tag", text: "TCP" }),
        ),
        gErrBar,
      ),
      h("div", { class: "nt-card-foot" }, autoSw.el, toggleBtn),
    );

    // 右侧：Simple Voice Chat 语音隧道卡片（仅装了 SVC 且启用时显示）
    let voiceCard = null;
    let vRef = null;
    if (hasSVC || vt) {
      if (vt) {
        vRef = { curTun: vt, addrSig: "" };
        const vDot = h("i", { class: "nt-dot" });
        const vStTxt = h("span", {});
        const vAddrVal = h("span", { class: "nt-addr-val is-sm" });
        const vCopySlot = h("span", { class: "nt-copy-slot" });
        const vErrTxt = h("span", {});
        const vErrBar = h("div", { class: "nt-err-bar", hidden: true }, h("span", { html: icon("warn") }), vErrTxt);

        const vToggle = h("button", {
          type: "button",
          class: "k-btn k-btn-sm",
          onclick: () => ctx.run(() => runTunnelToggle(vRef.curTun)),
        });
        const vDel = h("button", {
          type: "button",
          class: "k-btn-ico",
          "aria-label": "删除语音隧道",
          "data-tip": "删除语音隧道",
          html: icon("trash"),
          onclick: () => ctx.run(() => openDeleteTunnelDialog(prov, vRef.curTun, null)),
        });
        const vAuto = createSwitch({
          label: "跟随服务器启动",
          checked: !!vt.autoStart,
          tip: "服务器启动时自动启动隧道，停止时自动关闭",
          onChange: on => ctx.run(() => runAutoStart(vRef.curTun, on, vAuto)),
        });

        vRef.dotEl = vDot;
        vRef.stTxtEl = vStTxt;
        vRef.addrValEl = vAddrVal;
        vRef.copySlot = vCopySlot;
        vRef.errBar = vErrBar;
        vRef.errTxt = vErrTxt;
        vRef.toggleBtn = vToggle;
        vRef.autoSw = vAuto;
        patchSingleCard(vRef, vt, { emptyAddr: "启动后自动写入 voice_host", isVoice: true });

        voiceCard = h("div", { class: "nt-card nt-voice-card" },
          h("div", { class: "nt-card-head" },
            h("div", { class: "nt-card-title" },
              h("span", { class: "nt-voice-ic", html: icon("voice") }),
              h("span", { class: "nt-voice-nm", text: "语音隧道" }),
              h("span", { class: "nt-st" }, vDot, vStTxt),
            ),
            h("div", { class: "nt-card-acts" }, vDel),
          ),
          h("div", { class: "nt-card-body" },
            h("span", { class: "nt-lb", text: "语音地址" }),
            h("div", { class: "nt-addr-row" }, vAddrVal, vCopySlot),
            h("div", { class: "nt-kv-row" },
              h("span", { class: "nt-kv-k", text: "隧道" }),
              h("span", { class: "nt-meta-name", text: vt.platformName || vt.name }),
              h("span", { class: "nt-proto-tag", text: "UDP" }),
            ),
            vErrBar,
          ),
          h("div", { class: "nt-card-foot" }, vAuto.el, vToggle),
        );
      } else {
        const nodes = panel?.getState()?.nodes?.[prov] || [];
        const nodeObj = nodes.find(n => Number(n.id) === Number(game.nodeId));
        const noUdp = nodeObj && nodeObj.udp === false;
        const canCreate = local && pState?.accounts?.[prov]?.state === "connected" && !noUdp && Number(game.nodeId) > 0;
        const vPortEff = effectiveVoicePort();
        const portDesc = voicePortFound && rawVoicePort === -1 ? `与游戏同端口（${vPortEff}）` : `UDP ${vPortEff}`;
        const createBtn = h("button", {
          type: "button",
          class: "k-btn k-btn-pri",
          disabled: busyOp,
          "data-tip": `Simple Voice Chat 语音使用 UDP 协议（本地 ${portDesc}），需单独创建隧道。MineDeck 将在游戏隧道所在节点创建，并自动写入 voice_host，玩家无需手动填写`,
          onclick: () => ctx.run(() => createVoiceTunnel(prov, game)),
        }, h("span", { class: "k-btn-lbl", html: icon(busyOp ? "spinner" : "plus", busyOp ? "k-spin" : "") }, busyOp ? "创建中" : "新建语音隧道"));
        if (!local) setHold(createBtn, "仅支持在运行 MineDeck 的电脑上创建平台隧道");
        else if (pState?.accounts?.[prov]?.state !== "connected") setHold(createBtn, `请先连接 ${pName} 账户`);
        else if (noUdp) setHold(createBtn, "当前节点不支持 UDP，请先为游戏隧道更换支持 UDP 的节点");
        else if (!canCreate) setHold(createBtn, "未识别游戏隧道所在节点，无法自动在同节点创建");

        voiceCard = h("div", { class: "nt-card nt-voice-card is-empty" },
          h("div", { class: "nt-card-head" },
            h("div", { class: "nt-card-title" },
              h("span", { class: "nt-voice-ic", html: icon("voice") }),
              h("span", { class: "nt-voice-nm", text: "语音隧道" }),
              h("span", { class: "nt-voice-sub", text: "Simple Voice Chat" }),
            ),
          ),
          h("div", { class: "nt-card-body nt-voice-empty" },
            h("p", { text: `检测到已安装 Simple Voice Chat（本地 ${portDesc}）。创建同节点 UDP 语音隧道后，MineDeck 会自动同步 voice_host 配置，公网好友即可使用游戏内语音。` }),
            createBtn,
          ),
        );
      }
    }

    const boundGrid = h("div", { class: "nt-bound" + (voiceCard ? " has-voice" : "") }, gameCard, voiceCard);
    const wrapChildren = [];
    if (moveWarnText) {
      const closeWarnBtn = h("button", {
        type: "button",
        class: "k-btn-ico",
        "aria-label": "关闭提示",
        html: icon("x"),
        onclick: () => {
          moveWarnText = "";
          panel?.rerender();
        },
      });
      wrapChildren.push(h("div", { class: "nt-warn-bar", role: "status" },
        h("span", { html: icon("warn") }),
        h("span", { class: "nt-warn-txt", text: moveWarnText }),
        closeWarnBtn,
      ));
    }
    wrapChildren.push(boundGrid);
    const wrapEl = h("div", { class: "nt-bound-wrap" }, ...wrapChildren);
    boundRefs = { prov, el: wrapEl, shapeSig: boundShapeSig(prov), game: gRef, voice: vRef };
    return wrapEl;
  }

  function mountPanel() {
    if (panel) { panel.destroy(); panel = null; }
    boundRefs = null;
    frpsMetaRefs = null;
    const initBound = boundTunnelsOf(tunnels, inst.name);
    const initVia = initBound.game ? normProv(initBound.game.provider) : "lan";
    lastPort = gamePortOf() || 25565;
    lastLanB = inst.lanBroadcast !== false;
    lastLanHold = inst.lanBroadcastHold || "";

    panel = createNetPanel({
      ctx,
      mode: "manage",
      port: lastPort,
      proxy: inst.kind === "proxy",
      local,
      lanIps,
      vlans,
      frps: frpsCfg,
      lanBroadcast: lastLanB,
      lanBroadcastHold: lastLanHold,
      via: initVia,
      frpsOn: !!(initBound.custom && (initBound.custom.running || initBound.custom.autoStart)),
      remotePort: initBound.custom && initBound.custom.remotePort ? String(initBound.custom.remotePort) : "",
      frpsSaveLabel: () => {
        const { custom } = boundTunnelsOf(tunnels, inst.name);
        return custom && (custom.running || custom.autoStart) ? "保存" : "保存并连接";
      },
      viaMeta: (key) => {
        const { game, custom } = boundTunnelsOf(tunnels, inst.name);
        if (key === "lan") {
          if (custom && (custom.running || custom.autoStart)) {
            const st = tunState(custom);
            const follow = custom.autoStart ? " · 跟随启动" : "";
            return [h("i", { class: `np-dot ${st.cls}` }), `自建 frps ${st.text}${follow}`];
          }
          return null;
        }
        if (game && normProv(game.provider) === key) {
          const st = tunState(game);
          return [h("i", { class: `np-dot ${st.cls}` }), `游戏隧道${st.text}`];
        }
        return null;
      },
      renderBound: (prov, pState) => renderBoundCard(prov, pState),
      renderBarLeft: () => {
        const backBtn = h("button", {
          type: "button",
          class: "k-btn k-btn-sm",
          disabled: busyOp,
          "data-tip": "返回隧道",
          onclick: () => panel.setSwapMode(false),
        }, h("span", { class: "k-btn-lbl", html: icon("arrowLeft") }, "返回"));
        return h("div", { class: "nt-swap-left" }, backBtn, h("span", { class: "nt-swap-title", text: "更换节点" }));
      },
      renderBarRight: (prov, snap) => {
        const { game } = boundTunnelsOf(tunnels, inst.name);
        const otherPlat = game && normProv(game.provider) !== prov;
        const newTab = snap.swapMode || snap.tab !== "use";
        let label = newTab ? "新建隧道" : "使用此隧道";
        let tip = newTab
          ? `本地端口 ${gamePortOf() || 25565}，公网端口${prov === "openfrp" ? "在节点允许范围内自动分配" : "由樱花穿透自动分配"}，其余采用平台默认配置`
          : "";
        if (snap.swapMode) {
          label = "确认更换";
          tip = "将在新节点创建隧道并连接，完成后删除平台上的原隧道；公网联机地址将会变化";
        } else if (otherPlat) {
          label = `切换至${platIn(prov, " ", "")}`;
          tip = `${newTab ? "创建" : "绑定"}后将停止并解绑当前${platIn(game.provider)}隧道，但保留平台上的原隧道`;
        }

        const ready = snap.tab === "use"
          ? !!snap.selectedTunnel
          : (snap.selectedNode != null && (!snap.swapMode || Number(snap.selectedNode) !== Number(snap.currentNodeId)));

        const btn = h("button", {
          type: "button",
          class: "k-btn k-btn-pri nt-act-btn",
          disabled: busyOp,
          onclick: () => ctx.run(() => runPlatformPrimaryAction(prov, snap)),
        },
          busyOp ? h("span", { html: icon("spinner", "k-spin") }).firstElementChild : null,
          document.createTextNode(busyOp && busyLabel ? busyLabel : label),
        );
        if (tip) setTip(btn, tip);
        if (!busyOp && !ready) {
          const why = snap.swapMode
            ? "请先在下方选择一个不同于当前的可用节点"
            : (snap.tab === "use" ? "请先选择隧道" : "请先选择节点");
          setHold(btn, why);
        }
        return btn;
      },
      renderFrpsExtra: () => {
        frpsMetaRefs = null;
        const { custom } = boundTunnelsOf(tunnels, inst.name);
        root.classList.toggle("has-custom-frps", !!(custom && (custom.running || custom.autoStart)));
        const items = [];
        if (custom && !custom.serverFromSettings && custom.serverAddr) {
          const migBtn = h("button", {
            type: "button",
            class: "k-btn k-btn-sm",
            disabled: busyOp,
            text: "改用设置里的",
            onclick: () => ctx.run(() => migrateLegacyFrps(custom)),
          });
          if (!frpsCfg) {
            setHold(migBtn, "请先在「设置 → 内网穿透」中填写自建 frps 的地址与端口");
          }
          items.push(h("div", { class: "nt-legacy-frps" },
            h("span", { html: icon("warn") }),
            h("span", { class: "nt-legacy-txt", text: `当前使用独立服务端：${custom.serverAddr}:${custom.serverPort}` }),
            migBtn,
          ));
        }
        if (custom && (custom.running || custom.autoStart || custom.lastError)) {
          const st = tunState(custom);
          const dotEl = h("i", { class: `nt-dot ${st.cls}` });
          const stEl = h("span", { text: st.text });
          const followEl = h("span", { class: "nt-frps-follow", text: custom.autoStart ? "跟随服务器启动" : "未跟随服务器启动" });
          frpsMetaRefs = { dotEl, stEl, followEl };
          items.push(h("div", { class: "nt-frps-meta" }, dotEl, stEl, h("span", { class: "nt-frps-follow", text: "·" }), followEl));
        } else if (!custom && frpsCfg) {
          items.push(h("div", { class: "nt-frps-meta" },
            h("span", { class: "nt-frps-follow", text: "保存并连接后将跟随服务器启动" }),
          ));
        }
        queueMicrotask(() => {
          const btn = root.querySelector(".np-frps-foot button");
          if (btn) setTip(btn, "保存配置，并跟随服务器启动");
        });
        if (!items.length) return null;
        return items.length === 1 ? items[0] : h("div", { class: "nt-frps-extra" }, ...items);
      },
      onToggleLanBroadcast: async on => {
        try {
          await ctx.api.put(`/api/instances/${encName}/lan-broadcast`, { enabled: on });
          shell.refresh();
        } catch (e) {
          if (!isLeft(e)) toastErr("修改局域网列表显示失败", e);
          throw e;
        }
      },
      onSaveFrps: val => ctx.run(() => handleSaveFrps(val)),
      onOpenSettings: () => router.go("/settings/tunnels"),
    });

    root.replaceChildren(panel.el);
  }

  await refreshTunnelsAndApp();
  if (tunnelsErr) {
    renderTunnelsError(tunnelsErr);
  } else {
    mountPanel();
  }

  return {
    onInstUpdate(nextInst, nextLocal) {
      inst = nextInst;
      local = nextLocal;
      const shellErr = typeof shell.getTunnelsError === "function" ? shell.getTunnelsError() : null;
      const shellTunnels = shell.getTunnels();
      if (shellErr && !panel) {
        tunnelsErr = shellErr;
        return;
      }
      if (!shellErr && Array.isArray(shellTunnels)) {
        tunnels = shellTunnels;
        tunnelsErr = null;
        if (!panel) {
          mountPanel();
          return;
        }
      }
      if (!panel) return;

      // 三.4：仅在对应字段变化时局部更新，绝不在局域网/自建 frps 页或已绑状态刷新时整块重建导致失焦
      const nextPort = gamePortOf() || 25565;
      if (nextPort !== lastPort) {
        lastPort = nextPort;
        panel.setPort(nextPort);
      }
      const nextLanB = inst.lanBroadcast !== false;
      const nextLanHold = inst.lanBroadcastHold || "";
      if (nextLanB !== lastLanB || nextLanHold !== lastLanHold) {
        lastLanB = nextLanB;
        lastLanHold = nextLanHold;
        panel.setLanBroadcast(nextLanB, nextLanHold);
      }
      panel.paintMeta();

      const pState = panel.getState();
      if (pState.via === "lan") {
        const { custom } = boundTunnelsOf(tunnels, inst.name);
        if (custom && frpsMetaRefs) {
          const st = tunState(custom);
          frpsMetaRefs.dotEl.className = `nt-dot ${st.cls}`;
          frpsMetaRefs.stEl.textContent = st.text;
          frpsMetaRefs.followEl.textContent = custom.autoStart ? "跟随服务器启动" : "未跟随服务器启动";
        }
        return;
      }
      if (pState.swapMode) return;
      if (!patchBoundCardInPlace()) {
        panel.rerender();
      }
    },
    destroy() {
      if (panel) panel.destroy();
    },
  };
}
