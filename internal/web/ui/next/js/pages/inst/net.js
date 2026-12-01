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
  let frpsCfg = null;
  let hasSVC = false;
  let voicePort = 24454;
  let busyOp = false;
  let busyLabel = "";
  let panel = null;
  let lastSig = "";

  const root = h("div", { class: "nt-page" });
  ctx.el.replaceChildren(root);

  function gamePortOf() {
    if (!inst) return 25565;
    if (inst.kind === "proxy") return Number(inst.connectPort) || 0;
    return Number(inst.port) || 25565;
  }

  async function refreshTunnelsAndApp() {
    const [tu, appRes, modsRes] = await Promise.all([
      ctx.api.get("/api/tunnels").catch(e => { if (isLeft(e)) throw e; return null; }),
      ctx.api.get("/api/app").catch(e => { if (isLeft(e)) throw e; return null; }),
      inst && inst.core !== "vanilla" && inst.kind !== "proxy"
        ? ctx.api.get(`/api/instances/${encName}/mods`).catch(e => { if (isLeft(e)) throw e; return null; })
        : Promise.resolve(null),
    ]);
    if (Array.isArray(tu)) tunnels = tu;
    const cfg = appRes && appRes.config;
    frpsCfg = cfg && cfg.frpsAddr
      ? { addr: cfg.frpsAddr, port: Number(cfg.frpsPort) || 7000, tokenSet: !!cfg.frpsTokenSet }
      : null;
    if (modsRes && Array.isArray(modsRes.mods)) {
      hasSVC = modsRes.mods.some(m => !m.disabled && (
        String(m.id || "").toLowerCase() === "voicechat" ||
        String(m.file || "").toLowerCase().includes("voicechat")
      ));
    }
  }

  await refreshTunnelsAndApp();

  async function syncAll() {
    await refreshTunnelsAndApp();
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

    const delSw = createSwitch({
      label: `同时删除${platIn(prov)}上的隧道`,
      checked: withPlatform,
      disabled: !acctOk,
      reason: !local
        ? "仅支持在运行 MineDeck 的电脑上删除平台隧道，此处仅移除本机记录"
        : !acctOk
          ? `${pName} 账户未连接，仅移除 MineDeck 本机记录`
          : "",
      onChange: on => { withPlatform = on; },
    });

    const notes = [];
    if (extraVoice) {
      notes.push(`关联的语音隧道「${extraVoice.name}」也会一并删除。`);
    }
    if (target.running || (extraVoice && extraVoice.running)) {
      notes.push("删除前会自动停止正在运行的隧道。");
    }

    const body = h("div", { class: "nt-del-body" },
      notes.length ? h("p", { class: "nt-del-note", text: notes.join(" ") }) : null,
      h("div", { class: "nt-del-sw" }, delSw.el),
    );

    const choice = await ctx.wait(confirm({
      title: `删除「${target.name}」？`,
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

  // ---- 新建 / 绑定已有 / 换节点 / 换平台主操作 ----
  async function runPlatformPrimaryAction(prov, snap) {
    if (busyOp) return;
    const { game: curGame } = boundTunnelsOf(tunnels, inst.name);
    const curProv = curGame ? normProv(curGame.provider) : "";
    const port = gamePortOf();

    busyOp = true;
    busyLabel = snap.swapMode ? "正在更换节点…" : (curGame && curProv !== prov ? `正在换到${platIn(prov, " ", "")}…` : "正在创建隧道…");
    panel?.rerender();

    try {
      if (snap.swapMode && curGame && curProv === prov) {
        // C9：同平台换节点（新节点建好并连稳后再停删旧节点）
        const res = await ctx.api.post(`/api/tunnels/${encodeURIComponent(curGame.id)}/move`, {
          provider: prov,
          node: Number(snap.selectedNode),
          ...(prov === "natfrp" && snap.publicGame ? { publicGame: true } : {}),
          deleteOldOnPlatform: true,
        });
        if (res && res.taskId) {
          await pollMoveTask(res.taskId, step => {
            busyLabel = `${step}…`;
            panel?.rerender();
          });
        }
        panel.setSwapMode(false);
        await syncAll();
        return;
      }

      if (curGame && curProv && curProv !== prov) {
        // C9：跨平台切换（原平台旧隧道停用解绑、不从原平台删除）
        const payload = snap.tab === "use"
          ? { provider: prov, proxyId: String(snap.selectedTunnel), deleteOldOnPlatform: false }
          : {
              provider: prov,
              node: Number(snap.selectedNode),
              ...(prov === "natfrp" && snap.publicGame ? { publicGame: true } : {}),
              deleteOldOnPlatform: false,
            };
        const res = await ctx.api.post(`/api/tunnels/${encodeURIComponent(curGame.id)}/move`, payload);
        if (res && res.taskId) {
          await pollMoveTask(res.taskId, step => {
            busyLabel = `${step}…`;
            panel?.rerender();
          });
        }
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
        localPort: voicePort,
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

  // ---- 自建 frps 保存 / 迁移老独立服务端（C1 + kickoff-s4 第 29 行） ----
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
        if (id) await ctx.api.post(`/api/tunnels/${encodeURIComponent(id)}/start`);
        toast("自建 frps 隧道已保存并启动");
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
        toast("自建 frps 隧道已更新并启动");
      }
      await syncAll();
    } catch (e) {
      if (!isLeft(e)) toastErr("保存自建 frps 失败", e);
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

  // ---- 渲染已绑定平台视图（游戏隧道 + 可选 Simple Voice Chat 语音隧道） ----
  function renderBoundCard(prov, pState) {
    const { game, voice } = boundTunnelsOf(tunnels, inst.name);
    if (!game || normProv(game.provider) !== prov) return null;
    const vt = voice && normProv(voice.provider) === prov ? voice : null;
    const st = tunState(game);
    const pName = provTitle(prov);

    const toggleBtn = h("button", {
      type: "button",
      class: "k-btn " + (game.running ? "k-btn-sdg" : "k-btn-pri"),
      disabled: busyOp,
      onclick: () => ctx.run(() => runTunnelToggle(game)),
    }, h("span", { class: "k-btn-lbl", html: icon(game.running ? "stop" : "play") }, game.running ? "停止" : "启动"));

    const swapBtn = h("button", {
      type: "button",
      class: "k-btn",
      disabled: busyOp,
      text: "更换节点",
      onclick: () => panel.setSwapMode(true, Number(game.nodeId) || 0),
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
            onSelect: () => ctx.run(() => openDeleteTunnelDialog(prov, game, vt)),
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
      tip: "开启后，服务器启动时自动拉起此隧道，停服后自动关闭（默认关闭）",
      onChange: on => ctx.run(() => runAutoStart(game, on, autoSw)),
    });

    const addrText = game.publicAddr || "";
    const addrRow = h("div", { class: "nt-addr-row" },
      h("span", {
        class: "nt-addr-val" + (addrText ? "" : " is-empty"),
        text: addrText || "启动后显示公网地址",
      }),
      addrText ? createCopyButton({ text: addrText, label: "复制公网地址", tip: "复制公网地址" }) : null,
    );

    const gameCard = h("div", { class: "nt-card" },
      h("div", { class: "nt-card-head" },
        h("div", { class: "nt-card-title" },
          h("span", { class: "nt-st" }, h("i", { class: `nt-dot ${st.cls}` }), h("span", { text: st.text })),
          nodeTag,
        ),
        h("div", { class: "nt-card-acts" }, toggleBtn, swapBtn, moreBtn),
      ),
      h("div", { class: "nt-card-body" },
        h("span", { class: "nt-lb", text: "公网联机地址" }),
        addrRow,
        game.lastError ? h("div", { class: "nt-err-bar" }, h("span", { html: icon("warn") }), h("span", { text: game.lastError })) : null,
      ),
      h("div", { class: "nt-card-foot" },
        autoSw.el,
        h("span", { class: "nt-meta-name", text: game.platformName || game.name }),
      ),
    );

    // 右侧：Simple Voice Chat 语音隧道卡片（仅装了 SVC 且启用时显示）
    let voiceCard = null;
    if (hasSVC || vt) {
      if (vt) {
        const vst = tunState(vt);
        const vToggle = h("button", {
          type: "button",
          class: "k-btn k-btn-sm " + (vt.running ? "k-btn-sdg" : "k-btn-pri"),
          disabled: busyOp,
          text: vt.running ? "停止" : "启动",
          onclick: () => ctx.run(() => runTunnelToggle(vt)),
        });
        const vDel = h("button", {
          type: "button",
          class: "k-btn-ico",
          "aria-label": "删除语音隧道",
          "data-tip": "删除语音隧道",
          html: icon("trash"),
          onclick: () => ctx.run(() => openDeleteTunnelDialog(prov, vt, null)),
        });
        const vAuto = createSwitch({
          label: "跟随服务器启动",
          checked: !!vt.autoStart,
          onChange: on => ctx.run(() => runAutoStart(vt, on, vAuto)),
        });
        const vAddr = vt.publicAddr || "";
        voiceCard = h("div", { class: "nt-card nt-voice-card" },
          h("div", { class: "nt-card-head" },
            h("div", { class: "nt-card-title" },
              h("span", { class: "nt-voice-ic", html: icon("voice") }),
              h("span", { class: "nt-voice-nm", text: "语音隧道" }),
              h("span", { class: "nt-st" }, h("i", { class: `nt-dot ${vst.cls}` }), h("span", { text: vst.text })),
            ),
            h("div", { class: "nt-card-acts" }, vToggle, vDel),
          ),
          h("div", { class: "nt-card-body" },
            h("span", { class: "nt-lb", text: "Simple Voice Chat UDP 地址" }),
            h("div", { class: "nt-addr-row" },
              h("span", { class: "nt-addr-val is-sm" + (vAddr ? "" : " is-empty"), text: vAddr || "启动后自动写入 voice_host" }),
              vAddr ? createCopyButton({ text: vAddr, label: "复制语音地址", tip: "复制语音地址" }) : null,
            ),
            vt.lastError ? h("div", { class: "nt-err-bar" }, h("span", { html: icon("warn") }), h("span", { text: vt.lastError })) : null,
          ),
          h("div", { class: "nt-card-foot" }, vAuto.el),
        );
      } else {
        const nodes = panel?.getState()?.nodes?.[prov] || [];
        const nodeObj = nodes.find(n => Number(n.id) === Number(game.nodeId));
        const noUdp = nodeObj && nodeObj.udp === false;
        const canCreate = local && pState?.accounts?.[prov]?.state === "connected" && !noUdp && Number(game.nodeId) > 0;
        const createBtn = h("button", {
          type: "button",
          class: "k-btn k-btn-pri",
          disabled: busyOp,
          text: `在同节点创建语音隧道（UDP ${voicePort}）`,
          onclick: () => ctx.run(() => createVoiceTunnel(prov, game)),
        });
        if (!local) setHold(createBtn, "仅支持在运行 MineDeck 的电脑上创建平台隧道");
        else if (pState?.accounts?.[prov]?.state !== "connected") setHold(createBtn, `请先连接 ${pName} 账户`);
        else if (noUdp) setHold(createBtn, "当前节点不支持 UDP，请先为游戏隧道更换支持 UDP 的节点");
        else if (!canCreate) setHold(createBtn, "未识别游戏隧道所在节点，无法自动在同节点创建");

        voiceCard = h("div", { class: "nt-card nt-voice-card is-empty" },
          h("div", { class: "nt-card-head" },
            h("div", { class: "nt-card-title" },
              h("span", { class: "nt-voice-ic", html: icon("voice") }),
              h("span", { class: "nt-voice-nm", text: "语音隧道" }),
            ),
          ),
          h("div", { class: "nt-card-body nt-voice-empty" },
            h("p", { text: "检测到已安装 Simple Voice Chat。创建同节点 UDP 语音隧道后，MineDeck 会自动同步 voice_host 配置，公网好友即可使用游戏内语音。" }),
            createBtn,
          ),
        );
      }
    }

    return h("div", { class: "nt-bound" + (voiceCard ? " has-voice" : "") }, gameCard, voiceCard);
  }

  // ---- 挂载共用件 parts/net-panel.js（mode: "manage"） ----
  const initBound = boundTunnelsOf(tunnels, inst.name);
  const initVia = initBound.game ? normProv(initBound.game.provider) : "lan";

  panel = createNetPanel({
    ctx,
    mode: "manage",
    port: gamePortOf() || 25565,
    proxy: inst.kind === "proxy",
    local,
    frps: frpsCfg,
    lanBroadcast: inst.lanBroadcast !== false,
    lanBroadcastHold: inst.lanBroadcastHold || "",
    via: initVia,
    frpsOn: !!(initBound.custom && initBound.custom.running),
    remotePort: initBound.custom && initBound.custom.remotePort ? String(initBound.custom.remotePort) : "",
    frpsSaveLabel: ({ frpsOn }) => (frpsOn ? "保存并连接" : "保存"),
    viaMeta: (key) => {
      const { game, custom } = boundTunnelsOf(tunnels, inst.name);
      if (key === "lan") {
        if (custom && custom.running) {
          const st = tunState(custom);
          return [h("i", { class: `np-dot ${st.cls}` }), `自建 frps ${st.text}`];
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
        onclick: () => panel.setSwapMode(false),
      }, h("span", { class: "k-btn-lbl", html: icon("arrowLeft") }, "返回"));
      return h("div", { class: "nt-swap-left" }, backBtn, h("span", { class: "nt-swap-title", text: "选择新节点" }));
    },
    renderBarRight: (prov, snap) => {
      const { game } = boundTunnelsOf(tunnels, inst.name);
      const otherPlat = game && normProv(game.provider) !== prov;
      let label = snap.tab === "use" ? "用这条" : "建隧道";
      let tip = "";
      if (snap.swapMode) {
        label = "确认更换";
        tip = "在新节点建好并确认连通后再停删旧节点，中途失败原隧道保持不变";
      } else if (otherPlat) {
        label = `换到${platIn(prov, " ", "")}`;
        tip = `建好并连通后停用并解绑原${platIn(game.provider)}隧道（不会删除原平台上的隧道）`;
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
          : (snap.tab === "use" ? "请先在下方选择一条可用隧道" : "请先在下方选择一个可用节点");
        setHold(btn, why);
      }
      return btn;
    },
    renderFrpsExtra: () => {
      const { custom } = boundTunnelsOf(tunnels, inst.name);
      if (!custom || custom.serverFromSettings || !custom.serverAddr) return null;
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
      return h("div", { class: "nt-legacy-frps" },
        h("span", { html: icon("warn") }),
        h("span", { class: "nt-legacy-txt", text: `当前使用独立服务端：${custom.serverAddr}:${custom.serverPort}` }),
        migBtn,
      );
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

  return {
    onInstUpdate(nextInst, nextLocal) {
      inst = nextInst;
      local = nextLocal;
      const nextTunnels = shell.getTunnels() || tunnels;
      tunnels = nextTunnels;
      const sig = JSON.stringify([
        inst.port, inst.connectPort, inst.lanBroadcast, inst.lanBroadcastHold,
        tunnels.filter(t => t.boundInstance === inst.name).map(t => [t.id, t.provider, t.running, t.online, t.publicAddr, t.autoStart, t.lastError, t.serverFromSettings, t.nodeId]),
      ]);
      if (sig === lastSig) return;
      lastSig = sig;
      panel.setPort(gamePortOf() || 25565);
      panel.setLanBroadcast(inst.lanBroadcast !== false, inst.lanBroadcastHold || "");
      panel.paintMeta();
      if (!panel.getState().swapMode) panel.rerender();
    },
    destroy() {
      if (panel) panel.destroy();
    },
  };
}
