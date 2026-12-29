// 服务器详情页 · 联机标签（B3-06 / B3-07 / B4-07 / C1 / C9）。
// 按穿透平台官方公开 API 文档与 docs/设计与参考/API.md 独立实现，复用 parts/net-panel.js（mode: "manage"）。
// 语音（#48，作者 12-09 定）：装得了 Simple Voice Chat 的核心，已绑平台游戏隧道时语音那一块一直在——没装时给「安装并新建语音隧道」，
// 点了在这块里一行一行走（parts/voice-setup.js，后端 instance.voice.setup），失败给「重试」；自建 frps 开着时那一块下面多一行「语音 UDP」。

import { api, ApiError, isLeft } from "../../core/api.js";
import { appInfo } from "../../core/data.js";
import { h, language, msgText, tr } from "../../core/dom.js";
import { localOnly } from "../../core/env.js";
import { openURL } from "../../core/host.js";
import { hostPort } from "../../core/public-host.js";
import * as router from "../../core/router.js";
import { confirm } from "../../kit/confirm.js";
import { createCopyButton } from "../../kit/copy.js";
import { setHold, setIdle } from "../../kit/hold.js";
import { openMenu } from "../../kit/menu.js";
import { errorState, skeletonRows } from "../../kit/states.js";
import { createSwitch } from "../../kit/switch.js";
import { setTip } from "../../kit/tip.js";
import { toast, toastErr } from "../../kit/toast.js";
import { icon } from "../../lib/icons.js";
import * as defender from "../../parts/defender.js";
import { tunnelAddr } from "../../parts/inst-util.js";
import { createNetPanel, styles as netPanelStyles } from "../../parts/net-panel.js";
import { pendingTunnelChanges, withTunnelChanges } from "../../parts/tunnel-changes.js";
import { createVoiceSteps, failWhat, runVoiceSetup, STEP_DOING, styles as voiceStyles, voiceErrEl } from "../../parts/voice-setup.js";

export const styles = [...netPanelStyles, ...voiceStyles, "pages/inst-net.css"];

// 语音那一块（草图 detail-net.js 的 VADD_TIP、voiceWhy、FV_TIP）
const VADD_TIP_SVC = "Simple Voice Chat 语音使用 UDP 协议，需单独创建隧道。MineDeck 将在游戏隧道所在节点创建，并自动写入 voice_host，玩家无需手动填写";
const VADD_TIP = "从 Modrinth 安装 Simple Voice Chat，在游戏隧道所在节点新建 UDP 隧道，并自动写入 voice_host，玩家无需手动填写";
const VOICE_LOCAL = () => localOnly("host");
const VOICE_NO_UDP = "当前节点不支持 UDP，请先为游戏隧道更换支持 UDP 的节点";
const RETRY_TIP = "从未完成的那一步继续";
const FV_TIP = "Simple Voice Chat 的 UDP 隧道，与公网联机地址使用同一端口，开启后自动写入 voice_host；跟随服务器启动";

// 启动失败的报错条（草图 detail-net.js 的 .terr）：警告图标、原因（最多三行，截掉时全文进悬停）。
// frpc 被杀毒软件拦下时（隧道的 frpcBlocked）右边一颗「加入排除项…」（作者 12-05 定）：只有窗口版有，
// 点了跳到「设置 → 存储位置」，那一行闪两下，在那里点「加入…」；不在这里当场提权。
// 返回 { el, set(隧道) }：set 照隧道的 lastError、frpcBlocked 换字、显隐（没有失败原因时整条藏起来）。
function createErrBar() {
  const txt = h("span", { class: "nt-err-txt" });
  const avBtn = defender.available
    ? h("button", {
        type: "button",
        class: "k-btn k-btn-sm nt-av-btn",
        hidden: true,
        text: tr("detail.address.blockedAction", "加入排除项…"),
        "data-tip": tr("detail.address.blockedTip", "前往「设置 → 存储位置」，将 frpc 与 MineDeck 加入 Windows 安全中心排除项"),
        onclick: () => { defender.requestFlash(); router.go("/settings/storage"); },
      })
    : null;
  const el = h("div", { class: "nt-err-bar", hidden: true }, h("span", { html: icon("warn") }), txt, avBtn);
  // 截掉了（超过三行）才把全文放进悬停，没截的不重复一遍。条子画出来以前量不到高度：换字时量一次，尺寸变了（挂上页面、显出来）再量
  let full = "";
  const fit = () => setTip(txt, full && txt.scrollHeight > txt.clientHeight + 1 ? full : "");
  if (typeof ResizeObserver === "function") new ResizeObserver(fit).observe(txt);
  return {
    el,
    set(t) {
      const msg = msgText(t?.lastErrorMsg, t?.lastError) || "";
      el.hidden = !msg;
      if (txt.textContent !== msg) txt.textContent = msg;
      if (avBtn) avBtn.hidden = !(msg && t.frpcBlocked);
      full = msg;
      fit();
    },
  };
}

const CONSOLE_URL = {
  openfrp: "https://console.openfrp.net/",
  natfrp: "https://www.natfrp.com/tunnel/",
};

function normProv(p) {
  const s = String(p || "").toLowerCase();
  return s === "sakura" ? "natfrp" : s;
}

function provTitle(p) {
  const prov = normProv(p);
  if (prov === "natfrp") return tr("detail.address.sakura", "樱花穿透");
  return prov === "openfrp" ? "OpenFrp" : p;
}

function platIn(p, left = " ", right = " ") {
  const name = provTitle(p);
  if (language && language.lang !== "zh-CN") return name;
  return /^[A-Za-z]/.test(name) ? `${left}${name}${right}` : name;
}

function tunState(t) {
  if (!t) return { cls: "is-off", text: tr("detail.address.empty", "已停止") };
  if (t.running && t.online) return { cls: "is-ok", text: tr("detail.address.running", "运行中") };
  if (t.lastError) return { cls: "is-err", text: tr("detail.address.failed", "连接失败") }; // 开着的也算：没连上就报错了，frpc 还在重试
  if (t.running) return { cls: "is-warn", text: tr("detail.address.connecting", "连接中") };
  return { cls: "is-off", text: tr("detail.address.stopped", "已停止") };
}

function boundTunnelsOf(tunnels, instName) {
  const mine = (tunnels || []).filter(t => t && t.boundInstance === instName);
  const game = mine.find(t => t.purpose !== "voice" && (normProv(t.provider) === "openfrp" || normProv(t.provider) === "natfrp")) || null;
  const voice = mine.find(t => t.purpose === "voice" && (normProv(t.provider) === "openfrp" || normProv(t.provider) === "natfrp")) || null;
  const custom = mine.find(t => t.provider === "custom" && t.purpose !== "voice") || null;
  // 自建 frps 的语音隧道：用设置里那个 frps 服务端的（「语音 UDP」那一行开出来的）优先，其次才是单独填了服务端的
  const customVoices = mine.filter(t => t.provider === "custom" && t.purpose === "voice");
  const customVoice = customVoices.find(t => !t.serverAddr && !Number(t.serverPort)) || customVoices[0] || null;
  return { game, voice, custom, customVoice };
}

// 切换到平台时，新隧道已经建好、原来的还没换下来：在卡片上重试成功以后，接着停掉并解绑原来的。离开这一页再回来也要记得。
const halfSwitched = new Set();

export async function mount(ctx, shell) {
  const encName = encodeURIComponent(shell.name);
  let inst = shell.getInst();
  let local = shell.isLocal();
  let canManage = typeof shell.canManage === "function" ? shell.canManage() : local;
  let tunnels = shell.getTunnels() || [];
  let tunnelsErr = typeof shell.getTunnelsError === "function" ? shell.getTunnelsError() : null;
  let frpsCfg = null;
  let lanIps = [];
  let vlans = [];
  let hasSVC = false;
  let rawVoicePort = 24454;
  let voicePortFound = false;
  // instance.voice.get 的结果（装得了 SVC 的核心才取）；voiceRun / fvRun：平台语音卡、自建 frps 那一行里正在走或停下的那一次
  // （{ phase: "run" | "fail", steps, fail, step }），重画时照它画，不丢进度
  let voiceView = null;
  let voiceRun = null;
  let fvRun = null;
  let moveWarnText = "";
  let busyOp = false;
  let busyLabel = "";
  let frpsConnecting = false;
  let panel = null;
  let boundRefs = null;
  let frpsMetaRefs = null;
  let frpsExtraEl = null;
  let frpsExtraSigNow = "";
  let lastPort = 0;
  let lastPortKnown = true; // 代理端第一次启动以前不知道端口（gamePortOf 是 0），「直连」那块据此不写端口
  let lastLanB = true;
  let lastLanHold = "";
  let lastLocal = canManage;
  const lastUnboundAcctState = { openfrp: "none", natfrp: "none" };

  const root = h("div", { class: "nt-page" }, skeletonRows({ count: 6, widths: [66, 52, 70, 48, 60, 42] }));
  ctx.el.replaceChildren(root);

  function gamePortOf() {
    if (!inst) return 25565;
    if (inst.kind === "proxy") return Number(inst.connectPort) || 0;
    return Number(inst.port) || 25565;
  }

  // 这台服务器开得了远程语音：一键装得了 SVC 的核心，或者别的核心上自己装好了 SVC（同后端 voiceBlock）
  function voiceUsable() {
    return !!(voiceView && (voiceView.capable || hasSVC));
  }

  function effectiveVoicePort() {
    if (rawVoicePort === -1) return gamePortOf() || 25565;
    return rawVoicePort > 0 ? rawVoicePort : 24454;
  }

  async function refreshTunnelsAndApp() {
    let tunErr = null;
    // 语音状态对装得了模组或插件的核心都取：一键装不了 SVC 的（Banner、「其他」）自己装好了，照样给新建语音隧道的入口（同 v3.3.x）
    const canVoice = !!(inst && inst.core !== "vanilla" && inst.kind !== "proxy");
    const [tu, appRes, voiceRes] = await Promise.all([
      ctx.api.get("/api/tunnels").catch(e => { if (isLeft(e)) throw e; tunErr = e; return null; }),
      ctx.api.get("/api/app").catch(e => { if (isLeft(e)) throw e; return null; }),
      canVoice
        ? ctx.api.get(`/api/instances/${encName}/voice`).catch(e => { if (isLeft(e)) throw e; return null; })
        : Promise.resolve(null),
    ]);
    if (Array.isArray(tu)) {
      tunnels = tu;
      tunnelsErr = null;
    } else if (tunErr) {
      tunnelsErr = tunErr;
    }
    const cfg = appRes && appRes.config;
    // 取到的程序信息里「直连」要看的两样（headless、publicHost）和共用数据不一样时才写回去：联机面板、页头、首页都看 appInfo
    // （publicHost 变了面板自己跟着换，见 net-panel.js 的 syncPublicHost）。没变就不写，免得每次同步隧道都惊动 appInfo 的全部订阅者，
    // Windows 版上这两样永远一样、从来不写（Codex 复审后的顾问意见，12-19）。
    const curInfo = appInfo.value;
    if (appRes && typeof appRes === "object" && (!curInfo || !!curInfo.headless !== !!appRes.headless
      || ((curInfo.config && curInfo.config.publicHost) || "") !== ((appRes.config && appRes.config.publicHost) || ""))) {
      appInfo.set(appRes);
    }
    frpsCfg = cfg && cfg.frpsAddr
      ? { addr: cfg.frpsAddr, port: Number(cfg.frpsPort) || 7000, tokenSet: !!cfg.frpsTokenSet }
      : null;
    if (appRes && Array.isArray(appRes.lanIps)) lanIps = appRes.lanIps.slice();
    if (appRes && Array.isArray(appRes.vlans)) vlans = appRes.vlans.slice();
    // 装没装 Simple Voice Chat、语音端口：后端读 mods（Paper 系是 plugins）里 jar 的元数据和 SVC 的配置（#48，instance.voice.get）
    if (voiceRes && typeof voiceRes === "object") {
      voiceView = voiceRes;
      hasSVC = !!(voiceRes.svc && voiceRes.svc.installed);
      const cfg = voiceRes.config || {};
      voicePortFound = !!cfg.found;
      rawVoicePort = cfg.found && typeof cfg.port === "number" ? cfg.port : 24454;
    } else if (!canVoice) {
      voiceView = null;
      hasSVC = false;
    }
  }

  function renderTunnelsError(err) {
    if (panel) { panel.destroy(); panel = null; }
    boundRefs = null;
    frpsMetaRefs = null;
    const node = errorState(tr("detail.address.unavailable", "无法读取隧道配置"), err, {
      onRetry: () => ctx.run(async () => {
        await refreshTunnelsAndApp();
        if (tunnelsErr) {
          renderTunnelsError(tunnelsErr);
          return;
        }
        mountPanel();
        shell.refreshNoWait();
      }),
    });
    if (node) root.replaceChildren(h("div", { class: "nt-err-state" }, node));
  }

  async function syncAll({ preserveFrpsDraft = false, skipRerender = false } = {}) {
    await refreshTunnelsAndApp();
    if (tunnelsErr && !panel) {
      renderTunnelsError(tunnelsErr);
      return;
    }
    if (panel) {
      panel.setFrps(frpsCfg);
      if (!preserveFrpsDraft) {
        const { custom } = boundTunnelsOf(tunnels, inst.name);
        panel.setFrpsState({
          frpsOn: !!(custom && (custom.running || custom.autoStart)),
          remotePort: custom && custom.remotePort ? String(custom.remotePort) : "",
        });
      }
      if (!skipRerender) panel.rerender();
    }
    shell.refreshNoWait();
  }

  // ---- 后台移动任务轮询（C9 换节点 / 换平台） ----
  async function pollMoveTask(taskId, onStep) {
    for (;;) {
      const snap = await ctx.api.get(`/api/tasks/${encodeURIComponent(taskId)}`);
      if (snap && Array.isArray(snap.steps) && onStep) {
        const runningStep = snap.steps.find(s => s.status === "running");
        if (runningStep) onStep(msgText(runningStep.nameMsg, runningStep.name));
      }
      if (snap && snap.ended) {
        if (snap.error) throw new ApiError({ raw: snap.error, fields: { errorMsg: snap.errorMsg } });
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
      if (!t.running && halfSwitched.has(t.id)) await finishSwitch(t);
      else await ctx.api.post(`/api/tunnels/${encodeURIComponent(t.id)}/${t.running ? "stop" : "start"}`);
      await syncAll();
    } catch (e) {
      if (!isLeft(e)) toastErr(t.running ? tr("detail.address.stopFailed", "无法停止隧道") : tr("detail.address.startFailed", "无法启动隧道"), e);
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
      shell.refreshNoWait();
    } catch (e) {
      if (!isLeft(e)) {
        sw.setChecked(!on, { silent: true });
        toastErr(tr("detail.address.followFailed", "无法修改跟随服务器启动"), e);
      }
    }
  }

  // ---- 删除隧道弹窗（支持连同平台删除 + 关联语音隧道一并删除） ----
  async function openDeleteTunnelDialog(prov, target, extraVoice) {
    if (busyOp) {
      toast("正在修改隧道，请稍后再删除");
      return;
    }
    const pName = provTitle(prov);
    const pState = panel?.getState();
    const acctOk = canManage && pState?.accounts?.[prov]?.state === "connected";
    let withPlatform = acctOk;

    const isVoiceTarget = target && target.purpose === "voice";
    const delSw = createSwitch({
      label: `同时删除${platIn(prov)}上的${extraVoice ? "这两条" : "该"}隧道`,
      checked: withPlatform,
      disabled: !acctOk,
      tip: `关闭时仅移除 MineDeck 中的记录，保留${platIn(prov)}上的隧道，后续可在「已有隧道」中重新绑定`,
      reason: !canManage
        ? localOnly("deleteTunnel")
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

  function formatMoveWarningKind(kind, raw = "") {
    if (kind === "old-platform-kept" || /old-platform-kept|未删|保留/.test(raw)) {
      return tr("detail.address.platformKept", "旧隧道已从本机移除，但未能从原平台删除，请前往原平台控制台手动清理。");
    }
    if (kind === "old-local-kept" || /old-local-kept/.test(raw)) {
      return tr("detail.address.localKept", "新隧道已接管，但未能移除旧隧道的本机记录，请稍后手动删除旧隧道。");
    }
    if (kind === "voice-move-failed" || /voice-move-failed|语音/.test(raw)) {
      return tr("detail.address.voiceFailed", "语音隧道未能同步迁移，请在下方重新检查语音隧道状态。");
    }
    return raw || kind;
  }

  function formatMoveWarning(w) {
    if (w && typeof w === "object") {
      const kind = String(w.kind || "").trim();
      const original = String(w.title || "").trim();
      // 旧后端没有消息，标题和说明只有中文。外语界面改用按类别准备的译文，不认识的类别仍显示原文。
      if (language && language.lang !== "zh-CN" && !msgText(w.titleMsg, "")) {
        const known = formatMoveWarningKind(kind);
        if (known !== kind) return known;
      }
      const title = msgText(w.titleMsg, original);
      const note = msgText(w.noteMsg, String(w.note || "").trim());
      if (title && note) {
        return /[。！？：；]$/.test(original) ? `${title} ${note}` : tr("toast.reason", "{what}：{reason}", { what: title, reason: note });
      }
      if (title || note) return title || note;
      return formatMoveWarningKind(kind);
    }
    const s = String(w || "").trim();
    return s ? formatMoveWarningKind(s, s) : "";
  }

  function handleMoveWarnings(snapRes, extraNotes) {
    const rawWarns = Array.isArray(snapRes && snapRes.warnings) ? snapRes.warnings : [];
    const msgs = [];
    const seen = new Set();
    const pushMsg = text => {
      const t = String(text || "").trim();
      if (!t || seen.has(t)) return;
      seen.add(t);
      msgs.push(t);
    };
    for (const w of rawWarns) {
      pushMsg(formatMoveWarning(w));
    }
    const extras = Array.isArray(extraNotes) ? extraNotes : [extraNotes];
    for (const ex of extras) pushMsg(ex);
    if (msgs.length) {
      moveWarnText = msgs.join(" ");
      toast(moveWarnText);
    } else {
      moveWarnText = "";
    }
  }

  const customVoiceGone = tr("detail.address.customVoiceStopped", "原自建 frps 的语音隧道已停止并解除绑定，如需语音请在此处重新开启。");

  // 真正换掉一边的游戏隧道时才把同一边的语音隧道一起解绑。游戏走平台、语音单独走自建的情形不动。
  // 平台之间换且没有随迁语音时，另解绑原平台的语音。所有游戏隧道解绑成功后才处理语音。
  async function unbindReplaced(changes, list, toCustom, newPlatform = "") {
    const mine = list.filter(t => t.boundInstance === inst.name);
    const platform = t => ["openfrp", "natfrp"].includes(normProv(t.provider));
    const old = mine.filter(t => toCustom ? platform(t) : t.provider === "custom");
    const game = old.filter(t => t.purpose !== "voice");
    const voice = game.length ? old.filter(t => t.purpose === "voice") : [];
    const other = newPlatform ? mine.filter(t => t.purpose === "voice" && platform(t) && normProv(t.provider) !== newPlatform) : [];
    for (const t of [...game, ...voice, ...other]) {
      await changes.stop(t);
      await changes.patch(t, { boundInstance: "", autoStart: false });
    }
    return { voice: voice.length, other: other.length };
  }

  async function enablePlatform(changes, list, prov, snap, port) {
    const hit = snap.tab === "use" && (snap.tunnels || []).find(t => String(t.proxyId) === String(snap.selectedTunnel));
    let next;
    if (hit?.imported) {
      next = list.find(t => t.id === hit.imported && normProv(t.provider) === prov && t.purpose !== "voice");
      if (!next) throw connectionError(null, tr("detail.address.tunnelMissing", "隧道不存在"));
      await changes.stop(next);
      await changes.patch(next, { boundInstance: inst.name });
    } else if (snap.tab === "use") {
      next = await changes.platform(`/api/accounts/${prov}/tunnels/import`, {
        proxyId: String(snap.selectedTunnel), purpose: "game", boundInstance: inst.name,
        ...(port > 0 ? { localPort: port } : {}),
      });
    } else {
      next = await changes.platform(`/api/accounts/${prov}/tunnels`, {
        node: Number(snap.selectedNode), localPort: port || 25565, purpose: "game",
        boundInstance: inst.name, nameHint: inst.name,
        ...(prov === "natfrp" && snap.publicGame ? { publicGame: true } : {}),
      });
    }
    // 首次使用可以留在已创建的卡片上重试。替换旧隧道时，新进程启动失败就撤回这次本机操作。
    if (!hit?.imported) halfSwitched.add(next.id);
    try {
      await changes.start(next);
    } catch (e) {
      if (isLeft(e) || hit?.imported) throw e;
      toastErr(tr("detail.address.gameStartFailed", "隧道已创建，但自动启动失败"), e);
      return { voice: 0, other: 0 }; // 原来的隧道照旧开着
    }
    const gone = await unbindReplaced(changes, list, false, prov);
    halfSwitched.delete(next.id);
    return gone;
  }

  async function finishSwitch(t) {
    const gone = await withTunnelChanges(ctx, inst.name, async (changes, list) => {
      const next = list.find(x => x.id === t.id);
      if (!next) throw connectionError(null, tr("detail.address.tunnelMissing", "隧道不存在"));
      await changes.start(next);
      const replaced = await unbindReplaced(changes, list, false, normProv(next.provider));
      halfSwitched.delete(t.id);
      return replaced;
    });
    warnReplaced(gone);
  }

  const warnReplaced = gone => handleMoveWarnings(null, [
    gone.other ? tr("detail.address.platformVoiceStopped", "原平台语音隧道已停止并解除本机绑定（保留平台记录），如需语音请在新平台重新配置。") : "",
    gone.voice ? customVoiceGone : "",
  ]);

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
        voiceSkippedWhy = curProv && curProv !== prov
          ? tr("detail.address.noUDPUnbound", "目标节点不支持 UDP，原平台语音隧道已停止并解除本机绑定，如需语音请更换支持 UDP 的节点后重新配置。")
          : tr("detail.address.noUDP", "目标节点不支持 UDP，语音隧道未随迁。");
      } else if (Number(snap.selectedNode) > 0) {
        voiceExtra = { moveVoice: true, voiceNode: Number(snap.selectedNode) };
      }
    }

    busyOp = true;
    busyLabel = snap.swapMode ? tr("detail.address.swapping", "更换中…")
      : curGame && curProv !== prov ? tr("detail.address.switching", "切换至{provider}…", { provider: platIn(prov, " ", "") })
      : tr("detail.address.creating", "创建中…");
    panel?.rerender();
    // 迁移任务每查一轮都报一次在跑的那一步：字变了才刷主键（每轮都换一颗的话，转圈每轮从头转、悬停提示也被打掉）
    const onMoveStep = step => {
      const label = `${step}…`;
      if (label === busyLabel) return;
      busyLabel = label;
      panel?.rerender();
    };

    let moved = false;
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
          snapRes = await pollMoveTask(res.taskId, onMoveStep);
        }
        moved = true;
        panel.setSwapMode(false); // 节点已经换好，后面清理没成也不停在「更换节点」
        const gone = await withTunnelChanges(ctx, inst.name, (changes, list) => unbindReplaced(changes, list, false));
        handleMoveWarnings(snapRes, [voiceSkippedWhy, gone.voice ? customVoiceGone : ""]);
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
          snapRes = await pollMoveTask(res.taskId, onMoveStep);
        }
        moved = true;
        const gone = await withTunnelChanges(ctx, inst.name, (changes, list) => unbindReplaced(changes, list, false, voiceExtra.moveVoice ? "" : prov));
        const extraNotes = [];
        if (gone.voice) extraNotes.push(customVoiceGone);
        if (voiceSkippedWhy) extraNotes.push(voiceSkippedWhy);
        if (gone.other && !voiceSkippedWhy) {
          extraNotes.push(tr("detail.address.switchVoiceStopped", "已切换至{provider}，原{oldProvider}语音隧道已停止并解除本机绑定（保留平台记录），如需语音请在新平台重新配置。", { provider: platIn(prov, " ", ""), oldProvider: platIn(curProv) }));
        }
        handleMoveWarnings(snapRes, extraNotes);
        await syncAll();
        return;
      }

      // 首次在该平台建隧道或绑定已有隧道
      warnReplaced(await withTunnelChanges(ctx, inst.name, (changes, list) => enablePlatform(changes, list, prov, snap, port)));
      await syncAll();
    } catch (e) {
      if (!isLeft(e)) {
        const prefix = moved ? tr("detail.address.movedIncomplete", "已启用新隧道，但停止或解绑旧隧道失败")
          : snap.swapMode ? tr("detail.address.swapFailed", "更换节点失败（原隧道保持不变）")
          : (curGame && curProv !== prov ? tr("detail.address.switchFailed", "切换平台失败（原隧道保持不变）") : tr("request.failed", "操作失败"));
        toastErr(prefix, e);
        await syncAll().catch(err => { if (isLeft(err)) throw err; });
      }
    } finally {
      busyOp = false;
      busyLabel = "";
      panel?.rerender();
    }
  }

  // ---- 开启远程语音（#48）：后端一个任务装 SVC、在游戏隧道旁边建语音隧道、写 voice_host，这里一行一行跟着走 ----
  // 平台那一块：就地走，做完换成语音隧道那一块；失败停在那一步，下面一条报错加「重试」（从没做完的那一步接着做）
  async function startVoiceRun() {
    if (busyOp || !voiceView || (voiceRun && voiceRun.phase === "run") || (fvRun && fvRun.phase === "run")) return;
    if (!voiceRun) voiceRun = { phase: "run", steps: createVoiceSteps(voiceView), fail: null };
    else {
      voiceRun.phase = "run";
      voiceRun.fail = null;
      voiceRun.steps.reset();
    }
    panel?.rerender();
    const res = await runVoiceSetup(ctx, inst.name, { steps: voiceRun.steps });
    if (res.ok) voiceRun = null;
    else {
      voiceRun.phase = "fail";
      voiceRun.fail = res;
    }
    await syncAll();
    panel?.rerender();
  }

  // 自建 frps 那一行：走的时候写正在做哪一步，失败一句短话（原句进悬停）加「重试」
  async function startFvRun() {
    if (busyOp || !voiceView || (fvRun && fvRun.phase === "run") || (voiceRun && voiceRun.phase === "run")) return;
    const steps = createVoiceSteps(voiceView);
    if (fvRun && fvRun.steps) for (const [k, st] of Object.entries(fvRun.steps.state)) if (st === "ok") steps.set(k, "ok", { animate: false });
    fvRun = { phase: "run", steps, step: "", fail: null };
    swapFrpsExtra();
    const res = await runVoiceSetup(ctx, inst.name, {
      steps,
      onStep: k => {
        if (!fvRun) return;
        fvRun.step = k;
        swapFrpsExtra();
      },
    });
    if (res.ok) fvRun = null;
    else if (fvRun) {
      fvRun.phase = "fail";
      fvRun.fail = res;
    }
    await syncAll({ skipRerender: true });
    swapFrpsExtra();
  }

  async function deleteCustomVoice(t) {
    if (busyOp || !t) return;
    const choice = await ctx.wait(confirm({
      icon: "trash",
      danger: true,
      title: `删除语音隧道「${t.name}」？`,
      body: "voice_host 将同时清空，好友需在服务器重启后重新连接语音。",
      okText: "删除隧道",
      cancelText: "取消",
    }));
    if (choice !== "ok") return;
    busyOp = true;
    try {
      if (t.running) await ctx.api.post(`/api/tunnels/${encodeURIComponent(t.id)}/stop`);
      await ctx.api.del(`/api/tunnels/${encodeURIComponent(t.id)}`);
      await syncAll({ skipRerender: true });
    } catch (e) {
      if (!isLeft(e)) toastErr("无法删除语音隧道", e);
    } finally {
      busyOp = false;
      swapFrpsExtra();
      syncFrpsFoot();
    }
  }

  // 开启远程语音的键拦下的原因（空串是能点）：局域网、节点不支持 UDP，其余照后端给的 block
  function voiceWhy(noUdp) {
    if (!(voiceView?.canManage ?? canManage)) return VOICE_LOCAL();
    if (noUdp) return VOICE_NO_UDP;
    return (voiceView && voiceView.block) || "";
  }

  function nextCustomFrpsName() {
    const used = new Set((tunnels || []).map(t => String(t?.name || "").trim().toLowerCase()));
    const clip = (s, maxRunes) => [...String(s || "")].slice(0, maxRunes).join("");
    const base = `${clip(inst.name, 25)}-frps`;
    if (!used.has(base.toLowerCase())) return base;
    for (let n = 2; n < 1000; n++) {
      const suf = `-frps-${n}`;
      const cand = `${clip(inst.name, 30 - suf.length)}${suf}`;
      if (!used.has(cand.toLowerCase())) return cand;
    }
    return `frps-${Date.now()}`;
  }

  // 「语音 UDP」那一行开出来的语音隧道和游戏那条用的是同一个 frps 服务端（设置里的那个）。单独填了服务端的自建 frps 语音隧道
  // 是人特意另配的（老界面里可以这样加），关、开、改端口都不带它。
  const followsFrps = t => !!t && !t.serverAddr && !Number(t.serverPort);

  // 语音端口原本和游戏相同才跟着改；单独指定的端口保持原样。
  async function bringCustomVoiceAlong(changes, cv, rPort, oldGamePort) {
    if (!cv) return false;
    const moved = oldGamePort != null && Number(cv.remotePort) === oldGamePort && oldGamePort !== rPort;
    if (moved) {
      await changes.stop(cv);
      await changes.patch(cv, { remotePort: rPort });
    }
    await changes.start(cv);
    await changes.auto(cv, true);
    return moved;
  }

  // 隧道修改全部成功以后再写语音地址。端口变了会在连上时写，没变的只补回关掉时清空的值。
  // 和隧道的修改一样用 api，离开这一页也要写完：留着已经关掉的地址，好友下次连不上语音。
  // 写以前现取一次：人可能在别处（另一个窗口、音乐共享页）刚改过它，照页面上记着的旧样子去清、去写会盖掉。
  async function syncVoiceHost(cv, frpsOn) {
    const v = await api.get(`/api/instances/${encName}/voice`).catch(() => null);
    const cur = v?.config?.voiceHost;
    const mine = v?.remote?.tunnels?.find(x => x.id === cv.id);
    if (frpsOn) {
      if (!v?.config?.found || cur) return;
    } else if (!v?.remote?.managed || !cur || mine?.publicAddr !== cur) {
      return;
    }
    // 取不到地址不拦保存，下次开服前会再写。
    await api.put(`/api/instances/${encName}/music/voicehost`, frpsOn ? { fromTunnel: true } : { value: "" }).catch(() => {});
  }

  // 后端原因按原文决定能否显示在摘要里。页面自己的结论可以直接显示。
  function connectionError(tunnel, fallback) {
    if (tunnel?.lastError) return new ApiError({ raw: tunnel.lastError, fields: { errorMsg: tunnel.lastErrorMsg } });
    return new ApiError({ raw: fallback, fields: { safeSummary: true } });
  }

  // /start 只保证进程已启动。切换平台前等 frps 确认映射，不能凭上次的公网地址判定成功。
  async function waitForFrpsSwitch(next) {
    const deadline = Date.now() + 25000;
    for (;;) {
      const list = await ctx.api.get("/api/tunnels");
      const t = (list || []).find(x => x.id === next.id && x.provider === "custom" && x.boundInstance === inst.name &&
        x.remotePort === next.remotePort && x.localPort === next.localPort);
      if (!t || !t.running) throw connectionError(t, tr("detail.address.customInactive", "自建 frps 隧道未运行"));
      if (t.online) return list;
      if (t.lastError || Date.now() >= deadline) {
        throw connectionError(t, tr("detail.address.customTimeout", "等待自建 frps 连接超时"));
      }
      await ctx.wait(new Promise(resolve => setTimeout(resolve, 300)));
    }
  }

  async function startCustomGame(changes, custom, localPort, remotePort) {
    if (!custom) {
      // 失败后留在本机供下次重试，映射确认前不能跟随服务器启动。
      custom = await ctx.api.post("/api/tunnels", {
        provider: "custom", name: nextCustomFrpsName(), serverAddr: "", serverPort: 0,
        localPort, remotePort, boundInstance: inst.name, purpose: "game", proto: "tcp", autoStart: false,
      });
      if (!custom?.id) throw connectionError(null, tr("detail.address.noCustomId", "未取得自建 frps 隧道编号"));
    } else {
      await changes.stop(custom);
      if (Number(custom.remotePort) !== remotePort || Number(custom.localPort) !== localPort) {
        await changes.patch(custom, { remotePort, localPort });
      }
    }
    await changes.start(custom);
    return custom;
  }

  // 保存按钮的提示和实际停用操作按同一组绑定关系判断。
  function linkedVoice(custom, customVoice) {
    return followsFrps(customVoice) && (!custom || followsFrps(custom)) ? customVoice : null;
  }

  async function changeFrps(changes, list, frpsOn, rPort) {
    const { game, custom, customVoice } = boundTunnelsOf(list, inst.name);
    // 两条都使用设置里的服务端才联动。单独填过服务端的老隧道不动。
    const cv = linkedVoice(custom, customVoice);
    if (!frpsOn) {
      for (const t of [custom, cv]) {
        if (!t) continue;
        await changes.stop(t);
        await changes.auto(t, false);
      }
      if (cv) await syncVoiceHost(cv, false);
      return { stoppedVoice: !!cv };
    }
    const oldPort = custom ? Number(custom.remotePort) : null;
    const next = await startCustomGame(changes, custom, gamePortOf() || 25565, rPort);
    // 只有从平台切过来才等映射。单独使用自建 frps 时保留 frpc 的自动重连。
    if (game) {
      const latest = await waitForFrpsSwitch(next);
      // 试连最长 25 秒。其他窗口已改绑的隧道不能按试连前的快照停掉。
      const before = list.filter(t => t.boundInstance === inst.name);
      if (!changes.current(next, latest) || before.some(t => !changes.current(t, latest))) {
        throw connectionError(null, tr("detail.address.changed", "隧道状态已改变，请重试"));
      }
    }
    await changes.auto(next, true);
    const gone = game && await unbindReplaced(changes, list, true);
    // 语音没成只撤语音自己的，游戏隧道照旧开着
    try {
      const moved = await changes.part(() => bringCustomVoiceAlong(changes, cv, rPort, oldPort));
      if (cv && !moved) await syncVoiceHost(cv, true);
    } catch (e) {
      toastErr(tr("detail.address.voiceStartFailed", "自建 frps 隧道已启动，但语音隧道未能一起启动"), e);
    }
    return { voiceGone: gone?.voice };
  }

  // ---- 自建 frps 保存 / 迁移老独立服务端（C1 + 补 2） ----
  async function handleSaveFrps({ frpsOn, remotePort }) {
    if (busyOp) return;
    // 远程语音正在开启（它要在这条游戏隧道旁边建语音隧道）：等它做完，不然这边关了、那边还在建
    if ((fvRun && fvRun.phase === "run") || (voiceRun && voiceRun.phase === "run")) {
      toast(tr("detail.address.voiceBusy", "正在开启远程语音，请稍后再保存"));
      return;
    }
    const rPort = Number(remotePort || gamePortOf() || 25565);

    busyOp = true;
    frpsConnecting = frpsOn;
    syncFrpsFoot();
    panel?.paintMeta();
    try {
      const { voiceGone, stoppedVoice } = await withTunnelChanges(ctx, inst.name, (changes, list) => changeFrps(changes, list, frpsOn, rPort));
      if (!frpsOn) {
        fvRun = null;
        toast(stoppedVoice
          ? tr("detail.address.disabledVoice", "已停止这台服务器的自建 frps 游戏隧道和语音隧道，并取消两条隧道跟随服务器启动")
          : tr("detail.address.disabled", "已停止这台服务器的自建 frps 游戏隧道，并取消跟随服务器启动"));
      } else if (voiceGone) {
        toast(tr("detail.address.voiceUnbound", "原平台语音隧道已停止并解除本机绑定，如需语音请在下方重新开启"));
      }
      await syncAll({ skipRerender: true });
    } catch (e) {
      if (!isLeft(e)) {
        toastErr(tr("detail.address.saveFailed", "保存自建 frps 失败"), e);
        await syncAll({ preserveFrpsDraft: true, skipRerender: true }).catch(err => { if (isLeft(err)) throw err; });
      }
    } finally {
      busyOp = false;
      frpsConnecting = false;
      syncFrpsFoot();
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
      toast(tr("detail.address.switched", "已改用全局设置里的自建 frps 服务端"));
      await syncAll({ skipRerender: true });
    } catch (e) {
      if (!isLeft(e)) {
        toastErr(tr("detail.address.migrateFailed", "改用全局自建 frps 失败"), e);
        await syncAll({ skipRerender: true }).catch(err => { if (isLeft(err)) throw err; });
      }
    } finally {
      busyOp = false;
      panel?.rerender();
    }
  }

  function boundShapeSig(prov, pState) {
    const { game, voice } = boundTunnelsOf(tunnels, inst.name);
    const g = game && normProv(game.provider) === prov ? game : null;
    const v = voice && normProv(voice.provider) === prov ? voice : null;
    const acctState = pState?.accounts?.[prov]?.state || "none";
    return JSON.stringify([
      prov, canManage, acctState, hasSVC, voicePortFound && rawVoicePort === -1, effectiveVoicePort(),
      !!(voiceView && voiceView.capable), (voiceView && voiceView.block) || "", voiceRun ? voiceRun.phase : "",
      !!moveWarnText, moveWarnText,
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

    const addr = tunnelAddr(t);
    refs.addrValEl.className = "nt-addr-val" + (isVoice ? " is-sm" : "") + (addr ? "" : " is-empty");
    refs.addrValEl.textContent = addr || emptyAddr;
    if (refs.addrSig !== addr) {
      refs.addrSig = addr;
      refs.copySlot.replaceChildren(
        addr ? createCopyButton({ text: addr, label: isVoice ? "复制语音地址" : tr("detail.address.copy", "复制公网地址"), tip: tr("detail.address.copyTip", "复制") }) : document.createTextNode(""),
      );
    }

    refs.err.set(t);

    refs.toggleBtn.className = (isVoice ? "k-btn k-btn-sm " : "k-btn ") + (t.running ? "k-btn-sdg" : "k-btn-pri");
    refs.toggleBtn.disabled = busyOp;
    refs.toggleBtn.replaceChildren(
      h("span", { class: "k-btn-lbl", html: icon(t.running ? "stop" : "play") }, t.running ? tr("detail.address.stop", "停止隧道") : tr("detail.address.start", "启动隧道")),
    );
    refs.autoSw.setChecked(!!t.autoStart, { silent: true });
  }

  function patchBoundCardInPlace() {
    if (!boundRefs || !boundRefs.el.isConnected) return false;
    const bound = boundOn(boundRefs.prov);
    if (!bound) return false;
    const { game, voice: vt } = bound;
    if (boundRefs.shapeSig !== boundShapeSig(boundRefs.prov, panel?.getState())) return false;
    patchSingleCard(boundRefs.game, game, { emptyAddr: tr("detail.address.missing", "启动后显示公网地址"), isVoice: false });
    if (boundRefs.voice && vt) {
      patchSingleCard(boundRefs.voice, vt, { emptyAddr: "启动后自动写入 voice_host", isVoice: true });
    }
    return true;
  }

  // 这台服务器在 prov 上绑着的游戏隧道（和语音隧道），没绑是 null。renderBoundCard 画不画卡片、面板的 hasBound 都照它，
  // 两边只有这一处判断（2026-12-06 Carbon 复核 N3-2：原来各写一遍，以后改了一边，已绑卡就会每次刷新都整块淡出淡入）
  function boundOn(prov) {
    const { game, voice } = boundTunnelsOf(tunnels, inst.name);
    if (!game || normProv(game.provider) !== prov) return null;
    return { game, voice: voice && normProv(voice.provider) === prov ? voice : null };
  }

  // ---- 渲染已绑定平台视图（游戏隧道 + 可选 Simple Voice Chat 语音隧道；三.12 对齐 detail-net.js） ----
  function renderBoundCard(prov, pState) {
    boundRefs = null;
    lastUnboundAcctState[prov] = pState?.accounts?.[prov]?.state || "none";
    const bound = boundOn(prov);
    if (!bound) return null;
    const { game, voice: vt } = bound;

    const gRef = { curTun: game, addrSig: "" };
    const gDot = h("i", { class: "nt-dot" });
    const gStTxt = h("span", {});
    const gAddrVal = h("span", { class: "nt-addr-val" });
    const gCopySlot = h("span", { class: "nt-copy-slot" });
    const gErr = createErrBar();

    const toggleBtn = h("button", {
      type: "button",
      class: "k-btn",
      onclick: () => ctx.run(() => runTunnelToggle(gRef.curTun)),
    });

    const swapBtn = h("button", {
      type: "button",
      class: "k-btn k-btn-sm",
      disabled: busyOp,
      text: tr("detail.address.switch", "更换节点"),
      "data-tip": tr("detail.address.switchTip", "更换到其他节点：将在新节点创建隧道并连接，完成后删除平台上的原隧道"),
      onclick: () => panel.setSwapMode(true, Number(gRef.curTun.nodeId) || 0),
    });
    if (!canManage) setHold(swapBtn, localOnly("swapNode"));
    else if (pState?.accounts?.[prov]?.state !== "connected") setHold(swapBtn, tr("detail.address.account", "请先在「设置 → 内网穿透」连接{provider}账户", { provider: platIn(prov, " ", "") }));

    const moreBtn = h("button", {
      type: "button",
      class: "k-btn-ico",
      "aria-label": tr("detail.address.more", "更多隧道操作"),
      "data-tip": tr("detail.address.moreTip", "更多"),
      html: icon("more"),
      onclick: e => {
        e.stopPropagation();
        const url = pState?.links?.[prov]?.console || CONSOLE_URL[prov];
        const latest = boundTunnelsOf(tunnels, inst.name);
        const curG = latest.game || gRef.curTun;
        const curV = latest.voice && normProv(latest.voice.provider) === prov ? latest.voice : null;
        openMenu(moreBtn, [
          {
            label: tr("detail.address.providerConsole", "在{provider}控制台打开", { provider: platIn(prov) }),
            icon: "share",
            onSelect: () => openURL(url),
          },
          { sep: true },
          {
            label: tr("detail.address.delete", "删除隧道…"),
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
    // 外语界面里节点名独占一行仍放不下时才省略，悬停给全名。中文界面保持原来的提示。
    if (nodeTag && language && language.lang !== "zh-CN") {
      new ResizeObserver(() => setTip(nodeTag, nodeTag.scrollWidth > nodeTag.clientWidth + 1 ? nodeTag.textContent : "")).observe(nodeTag);
    }

    const autoSw = createSwitch({
      label: tr("detail.address.follow", "跟随服务器启动"),
      checked: !!game.autoStart,
      tip: tr("detail.address.followTip", "服务器启动时自动启动隧道，停止时自动关闭"),
      onChange: on => ctx.run(() => runAutoStart(gRef.curTun, on, autoSw)),
    });

    gRef.dotEl = gDot;
    gRef.stTxtEl = gStTxt;
    gRef.addrValEl = gAddrVal;
    gRef.copySlot = gCopySlot;
    gRef.err = gErr;
    gRef.toggleBtn = toggleBtn;
    gRef.autoSw = autoSw;
    patchSingleCard(gRef, game, { emptyAddr: tr("detail.address.pending", "启动后显示公网地址"), isVoice: false });

    const gameCard = h("div", { class: "nt-card" },
      h("div", { class: "nt-card-head" },
        h("div", { class: "nt-card-title" },
          h("span", { class: "nt-voice-ic", html: icon("globe") }),
          h("span", { class: "nt-voice-nm", text: tr("detail.address.game", "游戏隧道") }),
          h("span", { class: "nt-st" }, gDot, gStTxt),
          nodeTag,
        ),
        h("div", { class: "nt-card-acts" }, swapBtn, moreBtn),
      ),
      h("div", { class: "nt-card-body" },
        h("span", { class: "nt-lb", text: tr("detail.address.public", "公网联机地址"), "data-tip": tr("detail.address.publicTip", "公网玩家在多人游戏中添加服务器时使用此地址") }),
        h("div", { class: "nt-addr-row" }, gAddrVal, gCopySlot),
        h("div", { class: "nt-kv-row", "data-tip": tr("detail.address.nameTip", "在{provider}控制台中对应的隧道名称", { provider: platIn(prov) }) },
          h("span", { class: "nt-kv-k", text: tr("detail.address.tunnel", "隧道") }),
          h("span", { class: "nt-meta-name", text: game.platformName || game.name }),
          h("span", { class: "nt-proto-tag", text: tr("detail.address.protocol", "TCP") }),
        ),
        gErr.el,
      ),
      h("div", { class: "nt-card-foot" }, autoSw.el, toggleBtn),
    );

    // 右侧：Simple Voice Chat 语音隧道卡片（#48：装得了 SVC 的核心一直显示，别的核心自己装好了 SVC 才显示；正在开启、开启失败时照旧画那几步）
    let voiceCard = null;
    let vRef = null;
    if (voiceUsable() || vt) {
      if (vt && !voiceRun) {
        vRef = { curTun: vt, addrSig: "" };
        const vDot = h("i", { class: "nt-dot" });
        const vStTxt = h("span", {});
        const vAddrVal = h("span", { class: "nt-addr-val is-sm" });
        const vCopySlot = h("span", { class: "nt-copy-slot" });
        const vErr = createErrBar();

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
          label: tr("detail.address.follow", "跟随服务器启动"),
          checked: !!vt.autoStart,
          tip: tr("detail.address.followTip", "服务器启动时自动启动隧道，停止时自动关闭"),
          onChange: on => ctx.run(() => runAutoStart(vRef.curTun, on, vAuto)),
        });

        vRef.dotEl = vDot;
        vRef.stTxtEl = vStTxt;
        vRef.addrValEl = vAddrVal;
        vRef.copySlot = vCopySlot;
        vRef.err = vErr;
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
            h("span", { class: "nt-lb", text: "语音地址", "data-tip": "MineDeck 已自动写入 Simple Voice Chat 的 voice_host，玩家无需手动填写" }),
            h("div", { class: "nt-addr-row" }, vAddrVal, vCopySlot),
            h("div", { class: "nt-kv-row", "data-tip": tr("detail.address.nameTip", "在{provider}控制台中对应的隧道名称", { provider: platIn(prov) }) },
              h("span", { class: "nt-kv-k", text: tr("detail.address.tunnel", "隧道") }),
              h("span", { class: "nt-meta-name", text: vt.platformName || vt.name }),
              h("span", { class: "nt-proto-tag", text: "UDP" }),
            ),
            vErr.el,
          ),
          h("div", { class: "nt-card-foot" }, vAuto.el, vToggle),
        );
      } else {
        const nodes = panel?.getState()?.nodes?.[prov] || [];
        const nodeObj = nodes.find(n => Number(n.id) === Number(game.nodeId));
        const noUdp = !!(nodeObj && nodeObj.udp === false);
        const why = voiceWhy(noUdp);
        const vPortEff = effectiveVoicePort();
        const portDesc = voicePortFound && rawVoicePort === -1 ? `与游戏同端口 ${vPortEff}` : `本地 UDP ${vPortEff}`;
        const voiceBtn = (label, tip, sm) => {
          const b = h("button", {
            type: "button",
            class: sm ? "k-btn k-btn-sm" : "k-btn k-btn-pri",
            "data-tip": tip,
            onclick: () => ctx.run(startVoiceRun),
          }, h("span", { class: "k-btn-lbl", html: sm ? "" : icon("plus") }, label));
          if (why) setHold(b, why);
          else if (busyOp) setIdle(b, true, tip);
          return b;
        };
        let body;
        if (voiceRun) {
          // 正在开启（那几步一行一行换）或停在某一步（报错加「重试」）
          const kids = [voiceRun.steps.el];
          if (voiceRun.phase === "fail" && voiceRun.fail) {
            kids.push(voiceErrEl(voiceRun.fail), h("div", { class: "nt-vretry" }, voiceBtn("重试", RETRY_TIP, true)));
          }
          body = h("div", { class: "nt-card-body nt-voice-empty is-run" }, ...kids);
        } else {
          body = h("div", { class: "nt-card-body nt-voice-empty" },
            h("div", { class: "nt-vline", text: hasSVC ? `已安装 Simple Voice Chat（${portDesc}）` : "未安装 Simple Voice Chat" }),
            voiceBtn(hasSVC ? "新建语音隧道" : "安装并新建语音隧道", hasSVC ? VADD_TIP_SVC : VADD_TIP, false),
          );
        }
        voiceCard = h("div", { class: "nt-card nt-voice-card is-empty" },
          h("div", { class: "nt-card-head" },
            h("div", { class: "nt-card-title" },
              h("span", { class: "nt-voice-ic", html: icon("voice") }),
              h("span", { class: "nt-voice-nm", text: "语音隧道" }),
              h("span", { class: "nt-voice-sub", text: "Simple Voice Chat" }),
            ),
          ),
          body,
        );
      }
    }

    const boundGrid = h("div", { class: "nt-bound" + (voiceCard ? " has-voice" : "") }, gameCard, voiceCard);
    const wrapChildren = [];
    if (moveWarnText) {
      const closeWarnBtn = h("button", {
        type: "button",
        class: "k-btn-ico",
        "aria-label": tr("detail.close", "关闭提示"),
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
    boundRefs = { prov, el: wrapEl, shapeSig: boundShapeSig(prov, pState), game: gRef, voice: vRef };
    return wrapEl;
  }

  // ---- 自建 frps 那一块下面的几行：老独立服务端提示、状态行和报错条、「保存并连接后将跟随服务器启动」 ----
  // 哪几行出现由 frpsExtraRows 定（老服务端提示带着地址）；frpsExtraEl 是上一次画的那块（一行都没有时为 null），frpsExtraSigNow 是它的 frpsExtraSig
  function frpsExtraRows(custom) {
    return {
      legacy: custom && !custom.serverFromSettings && custom.serverAddr ? hostPort(custom.serverAddr, custom.serverPort) : "",
      meta: !!(custom && (custom.running || custom.autoStart || custom.lastError)),
      hint: !custom && !!frpsCfg,
      voice: fvoiceSig(custom),
    };
  }

  // 「语音 UDP」那一行（#48，草图 detail-net.js 的 fvoiceRow）：自建 frps 开着（这台的自建 frps 隧道跟随服务器启动、用的是设置里的服务端）、
  // 核心一键装得了 Simple Voice Chat、或者已经自己装好（voiceUsable）才有。没开时一颗「开启」；走的时候写正在做哪一步；失败一句短话（原句进悬停）加「重试」；
  // 开了以后状态同自建 frps 那条，右边删除。签名变了才重画这一块（见 swapFrpsExtra）
  function fvoiceShown(custom) {
    return !!(custom && custom.autoStart && !custom.serverAddr && voiceUsable());
  }
  function fvoiceSig(custom) {
    if (!fvoiceShown(custom)) return "";
    const { customVoice: cv } = boundTunnelsOf(tunnels, inst.name);
    return JSON.stringify([canManage, hasSVC, (voiceView && voiceView.block) || "", busyOp,
      fvRun ? [fvRun.phase, fvRun.step, fvRun.fail ? fvRun.fail.summary.text : ""] : null,
      cv ? [cv.id, cv.name, tunState(cv).cls] : null]);
  }
  function buildFvoiceRow(custom) {
    const { customVoice: cv } = boundTunnelsOf(tunnels, inst.name);
    const why = !(voiceView?.canManage ?? canManage) ? VOICE_LOCAL() : ((voiceView && voiceView.block) || "");
    const smBtn = (label, tip) => {
      const b = h("button", { type: "button", class: "k-btn k-btn-sm", "data-tip": tip, text: label, onclick: () => ctx.run(startFvRun) });
      if (why) setHold(b, why);
      else if (busyOp) setIdle(b, true, tip);
      return b;
    };
    let right;
    if (fvRun && fvRun.phase === "run") {
      right = [h("span", { class: "nt-fv-st" },
        h("span", { class: "nt-fv-spin", html: icon("spinner", "k-spin") }),
        h("span", { text: STEP_DOING[fvRun.step] || STEP_DOING.svc }))];
    } else if (fvRun && fvRun.phase === "fail") {
      right = [
        h("span", { class: "nt-fv-bad", text: failWhat(fvRun.fail.key), "data-tip": fvRun.fail.summary.raw || fvRun.fail.summary.text }),
        smBtn("重试", RETRY_TIP),
      ];
    } else if (cv) {
      const st = tunState(cv);
      const del = h("button", {
        type: "button",
        class: "k-btn-ico",
        "aria-label": "删除语音隧道",
        "data-tip": "删除语音隧道",
        html: icon("trash"),
        onclick: () => ctx.run(() => deleteCustomVoice(cv)),
      });
      if (!canManage) setHold(del, VOICE_LOCAL());
      right = [h("span", { class: "nt-fv-st" }, h("i", { class: `nt-dot ${st.cls}` }), h("span", { text: st.text })), del];
    } else {
      right = [smBtn("开启", hasSVC ? "新建 UDP 隧道，并自动写入 voice_host" : "从 Modrinth 安装 Simple Voice Chat，新建 UDP 隧道，并自动写入 voice_host")];
    }
    return h("div", { class: "nt-fvoice" },
      h("span", { class: "nt-fv-name", "data-tip": FV_TIP },
        h("span", { class: "nt-fv-ic", html: icon("voice") }),
        h("span", { class: "nt-fv-t", text: "语音" }),
        h("span", { class: "nt-proto-tag", text: "UDP" }),
      ),
      h("span", { class: "nt-fv-sp" }),
      ...right,
    );
  }
  const frpsExtraSig = custom => JSON.stringify(frpsExtraRows(custom));

  function buildFrpsExtra() {
    frpsMetaRefs = null;
    const { custom } = boundTunnelsOf(tunnels, inst.name);
    root.classList.toggle("has-custom-frps", !!(custom && (custom.running || custom.autoStart)));
    const rows = frpsExtraRows(custom);
    const items = [];
    if (rows.legacy) {
      const migBtn = h("button", {
        type: "button",
        class: "k-btn k-btn-sm",
        disabled: busyOp,
        text: tr("detail.address.migrate", "改用设置里的"),
        onclick: () => ctx.run(() => migrateLegacyFrps(custom)),
      });
      if (!frpsCfg) {
        setHold(migBtn, tr("detail.address.migrateTip", "请先在「设置 → 内网穿透」中填写自建 frps 的地址与端口"));
      }
      items.push(h("div", { class: "nt-legacy-frps" },
        h("span", { html: icon("warn") }),
        h("span", { class: "nt-legacy-txt", text: tr("detail.address.legacy", "当前使用独立服务端：{server}", { server: rows.legacy }) }),
        migBtn,
      ));
    }
    if (rows.meta) {
      const st = tunState(custom);
      const dotEl = h("i", { class: `nt-dot ${st.cls}` });
      const stEl = h("span", { text: st.text });
      const followEl = h("span", { class: "nt-frps-follow", text: custom.autoStart ? tr("detail.address.following", "跟随服务器启动") : tr("detail.address.manual", "未跟随服务器启动") });
      const err = createErrBar();
      err.set(custom);
      frpsMetaRefs = { dotEl, stEl, followEl, err };
      items.push(h("div", { class: "nt-frps-meta" }, dotEl, stEl, h("span", { class: "nt-frps-follow", text: "·" }), followEl));
      items.push(err.el);
    } else if (rows.hint) {
      items.push(h("div", { class: "nt-frps-meta" },
        h("span", { class: "nt-frps-follow", text: tr("detail.address.autoHint", "保存并连接后将跟随服务器启动") }),
      ));
    }
    if (rows.voice) items.push(buildFvoiceRow(custom));
    queueMicrotask(() => syncFrpsFoot());
    frpsExtraSigNow = JSON.stringify(rows);
    frpsExtraEl = !items.length ? null : items.length === 1 ? items[0] : h("div", { class: "nt-frps-extra" }, ...items);
    return frpsExtraEl;
  }

  // 轮询刷新时这几行该有的变了（比如打开时没在跑、没报错，之后在别处启动失败）：只换这一块，
  // 不整块重画（会丢公网端口框的焦点和草稿，见 onInstUpdate 的三.4）
  function swapFrpsExtra() {
    const old = frpsExtraEl && frpsExtraEl.isConnected ? frpsExtraEl : null;
    const body = old ? old.parentNode : root.querySelector(".np-frpp .np-lbody");
    if (!body) return;
    const next = buildFrpsExtra();
    if (old && next) old.replaceWith(next);
    else if (old) old.remove();
    else if (next) body.insertBefore(next, body.querySelector(":scope > .np-frps-foot"));
  }

  function frpsSaveLabel() {
    if (frpsConnecting) return tr("detail.address.saving", "连接中…");
    const { custom } = boundTunnelsOf(tunnels, inst.name);
    return custom && (custom.running || custom.autoStart) ? tr("detail.address.save", "保存") : tr("detail.address.saveConnect", "保存并连接");
  }

  function syncFrpsFoot(frpsOnOverride) {
    const frpsPane = root.querySelector(".np-frpp");
    const frpsFoot = root.querySelector(".np-frps-foot");
    if (!frpsPane || !frpsFoot) return;
    const isOff = frpsPane.classList.contains("is-off");
    const isOn = frpsOnOverride !== undefined ? !!frpsOnOverride : frpsPane.classList.contains("is-on");
    const hasCustomActive = root.classList.contains("has-custom-frps");
    frpsFoot.inert = isOff || (!isOn && !hasCustomActive);
    const btn = frpsFoot.querySelector("button");
    if (btn) {
      btn.disabled = busyOp;
      const label = frpsSaveLabel();
      if (btn.textContent !== label) btn.textContent = label;
      const { custom, customVoice } = boundTunnelsOf(tunnels, inst.name);
      setTip(btn, isOn ? tr("detail.address.saveTip", "保存配置，并跟随服务器启动")
        : linkedVoice(custom, customVoice) ? tr("detail.address.disableVoiceTip", "停止这台服务器的自建 frps 游戏隧道和语音隧道，并取消两条隧道跟随服务器启动")
        : tr("detail.address.disableTip", "停止这台服务器的自建 frps 游戏隧道，并取消跟随服务器启动"));
    }
  }

  function mountPanel() {
    if (panel) { panel.destroy(); panel = null; }
    boundRefs = null;
    frpsMetaRefs = null;
    const initBound = boundTunnelsOf(tunnels, inst.name);
    const initVia = initBound.game ? normProv(initBound.game.provider) : "lan";
    lastPort = gamePortOf() || 25565;
    lastPortKnown = gamePortOf() > 0;
    lastLanB = inst.lanBroadcast !== false;
    lastLanHold = inst.lanBroadcastHold || "";
    lastLocal = canManage;

    panel = createNetPanel({
      ctx,
      mode: "manage",
      port: lastPort,
      portKnown: lastPortKnown,
      proxy: inst.kind === "proxy",
      local: canManage,
      lanIps,
      vlans,
      frps: frpsCfg,
      frpsTarget: () => boundTunnelsOf(tunnels, inst.name).custom?.serverAddr,
      lanBroadcast: lastLanB,
      lanBroadcastHold: lastLanHold,
      via: initVia,
      frpsOn: !!(initBound.custom && (initBound.custom.running || initBound.custom.autoStart)),
      remotePort: initBound.custom && initBound.custom.remotePort ? String(initBound.custom.remotePort) : "",
      frpsSaveLabel,
      viaMeta: (key) => {
        const { game, custom } = boundTunnelsOf(tunnels, inst.name);
        if (key === "lan") {
          if (frpsConnecting) return [h("i", { class: "np-dot is-warn" }), tr("detail.address.linking", "自建 frps 连接中")];
          if (custom && (custom.running || custom.autoStart || custom.lastError)) {
            const st = tunState(custom);
            const label = custom.autoStart
              ? tr("detail.address.customFollow", "自建 frps {status} · 跟随启动", { status: st.text })
              : tr("detail.address.customStatus", "自建 frps {status}", { status: st.text });
            return [h("i", { class: `np-dot ${st.cls}` }), label];
          }
          return null;
        }
        if (game && normProv(game.provider) === key) {
          const st = tunState(game);
          return [h("i", { class: `np-dot ${st.cls}` }), tr("detail.address.tunnelStatus", "游戏隧道{status}", { status: st.text })];
        }
        return null;
      },
      renderBound: (prov, pState) => renderBoundCard(prov, pState),
      // 和 renderBoundCard 画不画出卡片同一个判断（boundOn），只是不画（面板拿它决定刷新时就地换还是整块换）
      hasBound: prov => !!boundOn(prov),
      renderBarLeft: () => {
        const backBtn = h("button", {
          type: "button",
          class: "k-btn-ico",
          disabled: busyOp,
          "aria-label": tr("detail.address.back", "返回隧道"),
          "data-tip": tr("detail.address.back", "返回隧道"),
          html: icon("arrowLeft"),
          onclick: () => panel.setSwapMode(false),
        });
        return h("div", { class: "nt-swap-left" }, backBtn, h("span", { class: "nt-swap-title", text: tr("detail.address.switch", "更换节点") }));
      },
      renderBarRight: (prov, snap) => {
        const { game, voice } = boundTunnelsOf(tunnels, inst.name);
        const otherPlat = game && normProv(game.provider) !== prov;
        const newTab = snap.swapMode || snap.tab !== "use";
        let label = newTab ? tr("network.list.new", "新建隧道") : tr("network.nodes.use", "使用此隧道");
        const port = String(gamePortOf() || 25565);
        let tip = !newTab ? "" : prov === "openfrp"
          ? tr("detail.address.newOpenTip", "本地端口 {port}，公网端口在节点允许范围内自动分配，其余采用平台默认配置", { port })
          : tr("detail.address.newSakuraTip", "本地端口 {port}，公网端口由樱花穿透自动分配，其余采用平台默认配置", { port });
        if (snap.swapMode) {
          label = tr("detail.address.swap", "确认更换");
          tip = tr("detail.address.swapTip", "将在新节点创建隧道并连接，完成后删除平台上的原隧道；公网联机地址将会变化");
        } else if (otherPlat) {
          label = tr("detail.address.usePlatform", "切换至{provider}", { provider: platIn(prov, " ", "") });
          const provider = platIn(game.provider);
          tip = newTab
            ? tr("detail.address.makeThenStop", "创建后将停止并解绑当前{provider}隧道，但保留平台上的原隧道", { provider })
            : voice && normProv(voice.provider) !== prov
              ? tr("detail.address.bindThenStopVoice", "绑定后将停止并解绑当前{provider}游戏隧道及伴随语音隧道，但保留平台上的原隧道", { provider })
              : tr("detail.address.bindThenStop", "绑定后将停止并解绑当前{provider}隧道，但保留平台上的原隧道", { provider });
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
            ? tr("detail.address.selectOther", "请先在下方选择一个不同于当前的可用节点")
            : (snap.tab === "use" ? tr("network.validation.tunnel", "请先选择隧道") : tr("network.validation.node", "请先选择节点"));
          setHold(btn, why);
        }
        return btn;
      },
      renderFrpsExtra: buildFrpsExtra,
      onChange: val => {
        if (val && val.via === "lan") syncFrpsFoot(val.frpsOn);
      },
      onToggleLanBroadcast: async on => {
        try {
          await ctx.api.put(`/api/instances/${encName}/lan-broadcast`, { enabled: on });
          shell.refreshNoWait();
        } catch (e) {
          if (!isLeft(e)) toastErr(tr("detail.address.broadcastFailed", "修改局域网列表显示失败"), e);
          throw e;
        }
      },
      onSaveFrps: val => ctx.run(() => handleSaveFrps(val)),
      onOpenSettings: () => router.go("/settings/tunnels"),
    });

    root.replaceChildren(panel.el);
  }

  // 上次离开时没做完的修改还在后台继续：做完以前这一页按正在处理显示，不接受新的修改
  const unfinished = pendingTunnelChanges(inst.name);
  if (unfinished) {
    busyOp = true;
    ctx.run(async () => {
      await ctx.wait(unfinished);
      busyOp = false;
      await syncAll();
      syncFrpsFoot();
    });
  }

  await refreshTunnelsAndApp();
  if (tunnelsErr) {
    renderTunnelsError(tunnelsErr);
  } else {
    mountPanel();
    if (busyOp) syncFrpsFoot();
  }

  return {
    onInstUpdate(nextInst, nextLocal, nextManage) {
      const nextCanManage = typeof nextManage === "boolean"
        ? nextManage
        : (typeof shell.canManage === "function" ? shell.canManage() : nextLocal);
      const localChanged = nextCanManage !== lastLocal;
      inst = nextInst;
      local = nextLocal;
      canManage = nextCanManage;
      lastLocal = nextCanManage;
      if (localChanged && panel) panel.setLocal(nextCanManage);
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

      // 三.4：仅在对应字段变化时局部更新，绝不在局域网/自建 frps 页、未绑平台输入态或已绑状态刷新时整块重建导致失焦
      const nextPort = gamePortOf() || 25565;
      if (nextPort !== lastPort) {
        lastPort = nextPort;
        panel.setPort(nextPort);
      }
      const nextPortKnown = gamePortOf() > 0;
      if (nextPortKnown !== lastPortKnown) {
        lastPortKnown = nextPortKnown;
        panel.setPortKnown(nextPortKnown);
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
        root.classList.toggle("has-custom-frps", !!(custom && (custom.running || custom.autoStart)));
        if (frpsExtraSig(custom) !== frpsExtraSigNow) swapFrpsExtra();
        else if (custom && frpsMetaRefs) {
          const st = tunState(custom);
          frpsMetaRefs.dotEl.className = `nt-dot ${st.cls}`;
          frpsMetaRefs.stEl.textContent = st.text;
          frpsMetaRefs.followEl.textContent = custom.autoStart ? tr("detail.address.liveFollow", "跟随服务器启动") : tr("detail.address.liveManual", "未跟随服务器启动");
          if (frpsMetaRefs.err) frpsMetaRefs.err.set(custom);
        }
        syncFrpsFoot();
        return;
      }
      if (pState.swapMode) return;
      if (patchBoundCardInPlace()) return;

      const { game } = boundTunnelsOf(tunnels, inst.name);
      const curBoundHere = !!(game && normProv(game.provider) === pState.via);
      const wasBoundHere = !!(boundRefs && boundRefs.el.isConnected && boundRefs.prov === pState.via);
      const curAcctState = pState.accounts?.[pState.via]?.state || "none";
      if (!curBoundHere && !wasBoundHere && !localChanged && curAcctState === lastUnboundAcctState[pState.via]) {
        return;
      }
      panel.rerender();
    },
    destroy() {
      if (panel) panel.destroy();
    },
  };
}
