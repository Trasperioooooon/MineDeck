// 开启远程语音（#48，作者 12-09 定；草图 design-system/redesign/voice-ask.js）。三处共用这一份：
//   · 首页、详情页点「启动」时问一次的对话框（askVoiceBeforeStart）：后端说该问（instance.voice.get 的 askNow）才弹；
//     「不需要」记下来（instance.voice.ask.set）照常开服，「开启并启动」一步一步做完再开服，点遮罩、按 Esc 是这次不开服。
//   · 联机页语音卡、自建 frps 那一行里就地走的几步（createVoiceSteps + runVoiceSetup），不另弹框。
// 后端一个后台任务做完这几步（instance.voice.setup，kind voice），这里轮询任务快照，按步骤的状态一行一行换样子。
// 只在人点「启动」时问；AI、MCP、随 MineDeck 启动、崩溃自动重启、定时重启、「改成 N 并启动」都不经过这里。
// 样式在 styles/parts/voice-setup.css（前缀 vs-）。

import { isLeft } from "../core/api.js";
import { appInfo } from "../core/data.js";
import { h } from "../core/dom.js";
import { play } from "../core/motion.js";
import { openModal } from "../kit/confirm.js";
import { createCopyButton } from "../kit/copy.js";
import { createSwitch } from "../kit/switch.js";
import { errSummary, toastErr } from "../kit/toast.js";
import { icon } from "../lib/icons.js";

export const styles = ["parts/voice-setup.css"];

// 一键装得了 Simple Voice Chat 的核心（同后端 musicshare.svcTarget）：别的核心点「启动」时不问、也不去问后端
// （联机页不看这张表：别的核心上自己装好了 SVC 的，那边照样给新建语音隧道的入口）
const SVC_CORES = new Set(["neoforge", "forge", "mohist", "fabric", "paper", "leaves", "purpur", "folia"]);
const svcCore = core => SVC_CORES.has(String(core || ""));

const PLAT = { openfrp: "OpenFrp", natfrp: "樱花穿透" };
const LOADER = { neoforge: "NeoForge", forge: "Forge", fabric: "Fabric", paper: "Paper", purpur: "Purpur", folia: "Folia" };

export const STEP_NAME = { svc: "安装 Simple Voice Chat", tunnel: "新建语音隧道", host: "写入语音地址", bridge: "安装音乐共享组件" };
// 某一步失败时那句结论的开头（后面接后端的原句，同全程序的报错写法）
const FAIL_WHAT = { svc: "安装 Simple Voice Chat 失败", tunnel: "新建语音隧道失败", host: "写入语音地址失败", bridge: "安装音乐共享组件失败" };
/** 某一步失败时那句短话（自建 frps 那一行用；完整的一句进悬停）。 */
export const failWhat = k => FAIL_WHAT[k] || "无法开启远程语音";
// 自建 frps 那一行里走的时候写的那句
export const STEP_DOING = { svc: "正在安装 Simple Voice Chat", tunnel: "正在新建语音隧道", host: "正在写入语音地址", bridge: "正在安装音乐共享组件" };
const NO_TIP = "以后启动这台服务器时不再询问；可在「联机」页随时开启";
const MUSIC_TIP = "即 MineDeck 桥接模组，用于「扩展 → 音乐共享」；可稍后在该页安装";

const svcInstalled = v => !!(v && v.svc && v.svc.installed);
const isPlugin = v => !!(v && v.svc && v.svc.place === "plugins");

/** 这一步右边写的（这一步用的是什么）。 */
function valueOf(v, k) {
  if (k === "svc") {
    if (svcInstalled(v)) return `已安装 ${v.svc.version || "Simple Voice Chat"}`;
    return `Modrinth · ${LOADER[v.loader] || v.loader || ""} ${v.mc || ""}`.trim();
  }
  if (k === "tunnel") {
    const g = v.game;
    if (!g) return "";
    if (g.provider === "custom") return `自建 frps · 公网端口 ${g.remotePort || ""}`.trim();
    const node = g.provider === "openfrp" ? `#${g.nodeId}${g.nodeName ? " " + g.nodeName : ""}` : (g.nodeName || `#${g.nodeId}`);
    return `${PLAT[g.provider] || g.provider} · ${node}`;
  }
  if (k === "host") return "voice_host";
  return "MineDeck 内置";
}

/** 这一步的悬停：怎么做的。 */
function tipOf(v, k) {
  if (k === "svc") {
    return svcInstalled(v)
      ? "这台服务器已安装 Simple Voice Chat，跳过这一步"
      : `从 Modrinth 下载与这台服务器加载器、版本对应的最新正式版，核对校验值后放入 ${isPlugin(v) ? "plugins" : "mods"} 文件夹`;
  }
  if (k === "tunnel") {
    return v.game && v.game.provider === "custom"
      ? "在自建 frps 上新建一条 UDP 隧道，公网端口与游戏相同；跟随服务器启动的设置与游戏隧道相同"
      : "在游戏隧道所在节点新建一条 UDP 隧道，本地端口为 Simple Voice Chat 的端口；跟随服务器启动的设置与游戏隧道相同";
  }
  if (k === "host") return "将语音隧道的公网地址写入 Simple Voice Chat 的 voice_host，好友无需手动填写";
  return "即 MineDeck 桥接模组，用于「扩展 → 音乐共享」：房主电脑上播放的音乐经 Simple Voice Chat 播给玩家";
}

export const stepKeys = (v, bridge) => ["svc", "tunnel", "host", ...(bridge ? ["bridge"] : [])];

function stIcon(s) {
  if (s === "run") return icon("spinner", "k-spin");
  if (s === "ok" || s === "skip") return icon("check");
  if (s === "bad") return icon("warn");
  return '<i class="vs-ring"></i>';
}

/**
 * 那几行。v 是 instance.voice.get 的结果。返回 { el, set(k, st), state, setBridge(on), reset() }；
 * st 是 wait（还没做）| run | ok | skip（已装的 SVC）| bad。
 */
export function createVoiceSteps(v, { bridge = false } = {}) {
  const state = {};
  const rows = new Map();
  const el = h("div", { class: "vs-steps" });

  const rowOf = k => {
    const ico = h("span", { class: "vs-st" });
    const row = h("div", { class: "vs-row", "data-vs-k": k, "data-tip": tipOf(v, k) },
      ico,
      h("span", { class: "vs-nm", text: STEP_NAME[k] }),
      h("span", { class: "vs-v" + (k === "host" ? " is-mono" : ""), text: valueOf(v, k) }),
    );
    rows.set(k, { row, ico });
    return row;
  };
  const first = k => (k === "svc" && svcInstalled(v) ? "skip" : "wait");

  function set(k, st, { animate = true } = {}) {
    const r = rows.get(k);
    if (!r || state[k] === st) return;
    state[k] = st;
    r.row.className = `vs-row is-${st}`;
    r.ico.innerHTML = stIcon(st);
    if (animate && st !== "run" && st !== "wait") play(r.ico, [{ opacity: 0, transform: "scale(.6)" }, { opacity: 1, transform: "none" }], { dur: "--dur-in", ease: "--ease-out" });
  }

  for (const k of stepKeys(v, bridge)) {
    el.appendChild(rowOf(k));
    set(k, first(k), { animate: false });
  }

  return {
    el,
    state,
    set,
    /** 「同时安装音乐共享组件」开关拨了：多一行（或少一行），从下面淡进来、往上淡掉。 */
    setBridge(on) {
      const r = rows.get("bridge");
      if (on && !r) {
        const row = rowOf("bridge");
        el.appendChild(row);
        set("bridge", "wait", { animate: false });
        play(row, [{ opacity: 0, transform: "translateY(5px)" }, { opacity: 1, transform: "none" }], { dur: "--dur-in", ease: "--ease-out" });
      } else if (!on && r) {
        rows.delete("bridge");
        delete state.bridge;
        play(r.row, [{ opacity: 1 }, { opacity: 0, transform: "translateY(-5px)" }], { dur: "--dur-out", ease: "--ease-in", fill: "forwards" }).then(() => r.row.remove());
      }
    },
    /** 再来一次：失败的那一步回到「还没做」（做完的照旧打勾，后端会跳过它们）。 */
    reset() {
      for (const [k, st] of Object.entries(state)) if (st === "bad" || st === "run") set(k, "wait", { animate: false });
    },
  };
}

/** 一条报错：一句结论（errSummary 拼法），右边复制原文。 */
export function voiceErrEl(fail) {
  const { text, raw } = fail.summary;
  return h("div", { class: "vs-err", role: "alert" },
    h("span", { class: "vs-err-ico", html: icon("warn") }),
    h("span", { class: "vs-err-txt", text }),
    createCopyButton({ text: raw || text, label: "复制报错信息", tip: "复制报错信息" }),
  );
}

const sleep = (ctx, t) => ctx.wait(new Promise(r => ctx.timer(r, t)));

/**
 * 交给后端开启远程语音并等它做完（POST .../voice/setup，再轮询任务快照）。steps 是 createVoiceSteps 画的那几行，跟着换样子；
 * onStep(k) 每走到一步调一下（自建 frps 那一行写「正在…」用）。
 * 返回 { ok: true } 或 { ok: false, key（停在哪一步；还没开始就被拦下时为空）, summary: { text, raw } }。离开这一页时抛「已离开」。
 */
export async function runVoiceSetup(ctx, name, { bridge = false, steps = null, onStep = null, poll = 400 } = {}) {
  const enc = encodeURIComponent(name);
  const keys = steps ? Object.keys(steps.state) : ["svc", "tunnel", "host", ...(bridge ? ["bridge"] : [])];
  const done = new Set(keys.filter(k => steps && (steps.state[k] === "ok" || steps.state[k] === "skip")));
  const failOf = (key, err) => ({ ok: false, key, summary: errSummary(failWhat(key), err) });
  let res;
  try {
    res = await ctx.api.post(`/api/instances/${enc}/voice/setup`, { bridge });
  } catch (e) {
    if (isLeft(e)) throw e;
    return failOf("", e);
  }
  const id = res && res.taskId;
  if (!id) return failOf("", new Error("后端没有返回任务编号"));
  let lastRun = "";
  for (;;) {
    let snap;
    try {
      snap = await ctx.api.get(`/api/tasks/${encodeURIComponent(id)}`);
    } catch (e) {
      if (isLeft(e)) throw e;
      await sleep(ctx, poll);
      continue; // 偶尔取不到快照（网络抖一下）：接着等，任务还在后端跑
    }
    const list = Array.isArray(snap && snap.steps) ? snap.steps : [];
    let failKey = "";
    list.forEach((s, i) => {
      const k = keys[i];
      if (!k) return;
      // 一开始就跳过的（已装的 SVC）一直画跳过：后端那一步只是看一眼，不转圈
      const skip = steps && steps.state[k] === "skip";
      const st = s.status === "error" ? "bad" : skip ? "skip" : s.status === "running" ? "run" : s.status === "done" ? "ok" : (done.has(k) ? steps.state[k] : "wait");
      if (steps) steps.set(k, st);
      if (st === "run" && lastRun !== k) {
        lastRun = k;
        if (typeof onStep === "function") onStep(k);
      }
      if (st === "bad") failKey = k;
    });
    if (snap && snap.ended) {
      if (snap.error) return failOf(failKey || keys.find(k => !steps || (steps.state[k] !== "ok" && steps.state[k] !== "skip")) || "", { message: snap.error, hint: snap.errHint || "" });
      return { ok: true, result: snap.result || "" };
    }
    await sleep(ctx, poll);
  }
}

/**
 * 「开启远程语音」对话框。v 是 instance.voice.get 的结果。
 * 返回 Promise：「start」（做完了，或者失败以后点了「仅启动服务器」）、「no」（不需要）、「cancel」（这次不开服）。
 */
export function openVoiceAsk(ctx, name, v) {
  const steps = createVoiceSteps(v);
  let bridge = false;
  let phase = "ask"; // ask | busy | fail
  // 能用音乐共享、还没装桥接模组的：给开关（默认关），开着时多一行
  const musicSw = v.music && !v.bridge
    ? createSwitch({ label: "同时安装音乐共享组件", tip: MUSIC_TIP, onChange: on => { bridge = on; steps.setBridge(on); } })
    : null;
  const box = h("div", { class: "vs-ask" }, steps.el, musicSw ? h("div", { class: "vs-music" }, musicSw.el) : null);
  const title = [document.createTextNode("为"), h("span", { class: "vs-nw", text: `「${name}」` }), document.createTextNode("开启远程语音")];

  const { promise, api } = openModal({
    title,
    icon: "voice",
    width: 440,
    extra: box,
    backdropClose: true,
    buttons: [
      {
        key: "no",
        label: "不需要",
        tip: NO_TIP,
        onClick: a => {
          if (phase === "fail") { a.close("cancel"); return false; }
          return undefined; // 落成「no」
        },
      },
      {
        key: "go",
        label: "开启并启动",
        tone: "primary",
        onClick: a => {
          if (phase === "fail") { a.close("start"); return false; }
          if (phase === "ask") ctx.run(() => go(a));
          return false;
        },
      },
    ],
    focus: "go",
  });

  async function go(a) {
    phase = "busy";
    a.setBusy(true);
    // 进行中那两颗：没东西可做，照旧灰着、点了没反应（MASTER 第 6 节：灰着的主键是中性灰）
    a.setButton("no", { disabled: true }, false);
    a.setButton("go", { disabled: true, label: "开启中", icon: "spinner" }, false);
    const spin = a.button("go")?.querySelector(".ico");
    if (spin) spin.classList.add("k-spin");
    if (musicSw) musicSw.setDisabled(true);
    let res;
    try {
      res = await runVoiceSetup(ctx, name, { bridge, steps });
    } catch (e) {
      a.setBusy(false);
      a.close("cancel");
      throw e;
    }
    a.setBusy(false);
    if (res.ok) {
      a.close("start");
      return;
    }
    // 失败：开关收起（这一次不再装），报错淡进来，两颗键换成「关闭」「仅启动服务器」
    phase = "fail";
    const sw = box.querySelector(".vs-music");
    if (sw) play(sw, [{ opacity: 1 }, { opacity: 0 }], { dur: "--dur-out", ease: "--ease-in", fill: "forwards" }).then(() => sw.remove());
    const err = voiceErrEl(res);
    steps.el.after(err);
    play(err, [{ opacity: 0, transform: "translateY(5px)" }, { opacity: 1, transform: "none" }], { dur: "--dur-in", ease: "--ease-out" });
    a.setButton("no", { disabled: false, label: "关闭", tip: "" });
    await a.setButton("go", { disabled: false, label: "仅启动服务器" });
    a.button("go")?.focus({ preventScroll: true });
  }

  return promise;
}

/**
 * 点「启动」以前：该问就问（本机打开、装得了 SVC、后端说 askNow）。返回「start」（接着开服）或「cancel」（这次不开服）。
 * 取不到语音状态时不拦开服。
 */
export async function askVoiceBeforeStart(ctx, inst) {
  if (!inst || !svcCore(inst.core)) return "start";
  const info = await ctx.wait(appInfo.load().catch(() => null)); // 局域网里打开不问（建不了平台隧道），也不去取语音状态
  if (!info || !(info.canManage ?? info.local)) return "start";
  const enc = encodeURIComponent(inst.name);
  let v = null;
  try {
    v = await ctx.api.get(`/api/instances/${enc}/voice`);
  } catch (e) {
    if (isLeft(e)) throw e;
    return "start";
  }
  if (!v || !v.askNow) return "start";
  const choice = await ctx.wait(openVoiceAsk(ctx, inst.name, v));
  if (choice === "no") {
    try {
      await ctx.api.put(`/api/instances/${enc}/voice/ask`, { ask: "no" });
    } catch (e) {
      if (isLeft(e)) throw e;
      toastErr("没能记下「不需要」", e);
    }
    return "start";
  }
  return choice === "start" ? "start" : "cancel";
}
