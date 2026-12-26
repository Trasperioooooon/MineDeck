// 服务器详情页 →「扩展 → 音乐共享」（B4-23，对应 design-system/redesign/detail-ext.js 音乐共享段）。
// 仅 Forge / NeoForge / Mohist 可见。无总开关与底部保存条，音量与操作即时生效；
// 包含：本机音源列表与整机录音切换（首次整机录音确认）、0–200% 音量条、开始/停止广播、
// 检查清单（SVC / 桥接模组 / 语音端口 / 远程语音与手动 voice_host）、听众分组与排除名字。

import { isLeft } from "../../core/api.js";
import { h, viewH, viewW, zoomK } from "../../core/dom.js";
import { ms, reduced } from "../../core/motion.js";
import * as router from "../../core/router.js";
import { atLeast, spinWhile } from "../../kit/busy.js";
import { confirm } from "../../kit/confirm.js";
import { copyText } from "../../kit/copy.js";
import { setHold } from "../../kit/hold.js";
import { closeMenu, createSelect, openMenu } from "../../kit/menu.js";
import { attachVScroll } from "../../kit/scroll.js";
import { createSeg } from "../../kit/seg.js";
import { shake } from "../../kit/shake.js";
import { createSlider } from "../../kit/slide.js";
import { emptyState, errorState, skeletonRows } from "../../kit/states.js";
import { hideTip, setTip } from "../../kit/tip.js";
import { toast, toastErr } from "../../kit/toast.js";
import { icon } from "../../lib/icons.js";

export const styles = ["pages/inst-ext.css"];

const RESTART_RE = /重启服务器/;
const SYS_WARN = "整机录音会广播本机全部声音（含游戏音效与好友语音），可能导致好友听到自己的回声。";

function checkExclude(v) {
  for (const n of String(v || "").split(/[,，;；\s]+/).filter(Boolean)) {
    if ([...n].length > 36) return "名称过长";
    if (/[\\=#!:\u0000-\u001f]/.test(n)) return "含禁用字符";
  }
  return "";
}

function checkVoiceHost(v) {
  const s = String(v || "").trim();
  if (s && !/^[A-Za-z0-9.-]+(:\d{1,5})?$/.test(s)) return "格式无效";
  return "";
}

function fmtTime(iso) {
  if (!iso) return "";
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return String(iso);
  return `${String(d.getHours()).padStart(2, "0")}:${String(d.getMinutes()).padStart(2, "0")}`;
}

export function mount(ctx, shell) {
  let inst = shell.getInst();
  let loaded = false;
  let view = null;
  let sources = [];
  let devices = [];
  let mode = "process";
  let selectedPid = 0;
  let selectedExe = "";
  let selectedDev = "";
  let vol = 100;
  let excludeBase = "";
  let excludeDraft = "";
  let svcBusy = false;
  let brBusy = false;
  let castBusy = false;
  let stopLivePoll = null;

  let root = null;
  let vhPop = null;
  let liveRefs = null;
  let lisRefs = null;
  const scrolls = [];
  const destroyables = [];

  // 这台电脑只能录整机（Windows 10）：不列程序，也不发单程序采集
  const systemOnly = () => !!(view && view.capability && view.capability.mode === "system");

  function stopPolling() {
    if (stopLivePoll) {
      stopLivePoll();
      stopLivePoll = null;
    }
  }

  function liveViewMeta(live) {
    const isPhaseLive = !!(live && live.phase === "live");
    const hasCnt = isPhaseLive && typeof live.listeners === "number" && live.listeners >= 0;
    const pillCls = isPhaseLive ? "is-ok" : "is-warm";
    const pillText = isPhaseLive ? "广播中" : "连接中…";
    const lisText = !hasCnt
      ? "连接桥接模组后显示听众数"
      : live.listeners > 0
        ? `${live.listeners} 人在听`
        : "暂无听众";
    const netText = isPhaseLive
      ? `缓冲 ${live.buffered ?? 0} 帧 · 往返 ${live.rttMs ?? 0} ms · 已发 ${(live.sent ?? 0).toLocaleString("en-US")} 帧`
      : "正在连接桥接模组…";
    return { isPhaseLive, pillCls, pillText, lisText, netText };
  }

  function renderListenerGroups(groupsList, lisBox) {
    const pl = (view && view.players) || {};
    const running = !!(view && view.serverStatus === "running");
    lisBox.classList.toggle("is-none", !running);
    groupsList.replaceChildren();
    if (!running) return;
    const mkChips = (arr, cls = "") => h("div", { class: "ex-chips" }, ...arr.map(n => h("span", { class: "ex-chip is-ro " + cls, text: n })));
    const voice = pl.voice || [];
    const excluded = pl.excluded || [];
    const noVoice = pl.noVoice || [];
    groupsList.appendChild(h("div", { class: "ex-grp" },
      h("span", { class: "ex-gl", text: voice.length ? `可收听音乐 · ${voice.length} 人` : excluded.length ? "暂无其他听众" : "暂无玩家连接语音" }),
      voice.length ? mkChips(voice, "is-ok") : null,
    ));
    if (excluded.length) {
      groupsList.appendChild(h("div", { class: "ex-grp" },
        h("span", { class: "ex-gl", text: "不再发给" }),
        mkChips(excluded),
      ));
    }
    if (noVoice.length) {
      groupsList.appendChild(h("div", { class: "ex-grp" },
        h("span", { class: "ex-gl is-warn", text: `在线未连语音 · ${noVoice.length} 人` }),
        mkChips(noVoice, "is-warn"),
      ));
    }
  }

  function patchLiveUI() {
    const live = view && view.broadcast;
    if (!live || !liveRefs) return;
    const meta = liveViewMeta(live);
    if (liveRefs.pillEl) {
      liveRefs.pillEl.className = "ex-pill is-sm " + meta.pillCls;
      liveRefs.pillTxt.textContent = meta.pillText;
    }
    if (liveRefs.titleEl) liveRefs.titleEl.textContent = live.source || "正在广播";
    if (liveRefs.subEl) liveRefs.subEl.textContent = live.input || (meta.isPhaseLive ? "广播进行中" : "等待桥接模组响应");
    if (liveRefs.lisEl) liveRefs.lisEl.textContent = meta.lisText;
    if (liveRefs.netEl) liveRefs.netEl.textContent = meta.netText;
    if (liveRefs.warnSlot) {
      liveRefs.warnSlot.replaceChildren(
        live.warning
          ? h("div", { class: "ex-warn" }, h("span", { html: icon("warn") }).firstElementChild, h("span", { text: live.warning }))
          : document.createTextNode(""),
      );
      liveRefs.warnSlot.hidden = !live.warning;
    }
    if (lisRefs) {
      renderListenerGroups(lisRefs.groupsList, lisRefs.lisBox);
      if (lisRefs.scroll) lisRefs.scroll.paint();
    }
  }

  function ensureLivePoll() {
    if (view && view.supported && view.broadcast) {
      if (!stopLivePoll) {
        let skipFirst = true;
        stopLivePoll = ctx.poll(async () => {
          if (skipFirst) {
            skipFirst = false;
            return;
          }
          try {
            const next = await fetchView();
            if (!next.latest()) return;
            const wasLive = !!(view && view.broadcast);
            view = next.data;
            if (!view.broadcast) {
              stopPolling();
              if (wasLive) {
                await refreshSources();
                renderPage();
              }
              return;
            }
            patchLiveUI();
          } catch (e) {
            if (isLeft(e)) return;
          }
        }, 2000);
      }
    } else {
      stopPolling();
    }
  }

  function clearCleanup() {
    for (const sc of scrolls.splice(0)) sc.destroy();
    for (const d of destroyables.splice(0)) {
      if (d && typeof d.destroy === "function") d.destroy();
    }
  }

  function closeVhPop({ instant = false } = {}) {
    if (!vhPop) return;
    const cur = vhPop;
    vhPop = null;
    cur.cleanup();
    if (cur.anchor) cur.anchor.classList.remove("is-open");
    if (instant || reduced()) {
      cur.el.remove();
    } else {
      cur.el.classList.remove("is-enter");
      cur.el.classList.add("is-leave");
      setTimeout(() => cur.el.remove(), ms("--dur-out") || 90);
    }
  }

  function openVhPop(anchor) {
    if (vhPop && vhPop.anchor === anchor) {
      closeVhPop();
      return;
    }
    closeMenu({ instant: true });
    closeVhPop({ instant: true });

    const host = document.getElementById("menus") || document.body;
    const curVal = (view.voice && view.voice.voiceHost) || "";
    const inp = h("input", {
      type: "text",
      value: curVal,
      maxlength: "200",
      placeholder: "如 frp-abc.example.com:34567（留空清除）",
      spellcheck: "false",
      autocomplete: "off",
      "aria-label": "voice_host",
    });
    const msgEl = h("span", { class: "ex-msg" });
    const saveBtn = h("button", { type: "button", class: "k-btn-ico", "data-tip": "保存", "aria-label": "保存 voice_host", html: icon("save") });
    const box = h("label", { class: "ex-in is-mono" }, inp, msgEl, saveBtn);

    const doSave = async () => {
      const v = inp.value.trim();
      const err = checkVoiceHost(v);
      if (err) {
        box.classList.add("is-bad");
        msgEl.textContent = err;
        shake(box);
        inp.focus();
        return;
      }
      try {
        await ctx.api.put(`/api/instances/${encodeURIComponent(inst.name)}/music/voicehost`, { value: v });
        closeVhPop();
        toast("已保存 voice_host");
        await refreshAll();
      } catch (e) {
        if (isLeft(e)) throw e;
        toastErr("保存 voice_host 失败", e);
      }
    };
    inp.addEventListener("input", () => box.classList.remove("is-bad"));
    inp.addEventListener("keydown", e => { if (e.key === "Enter") { e.preventDefault(); ctx.run(doSave); } });
    saveBtn.addEventListener("click", e => { e.preventDefault(); ctx.run(doSave); });

    const pop = h("div", {
      class: "ex-pop" + (reduced() ? "" : " is-enter"),
      role: "dialog",
      "aria-label": "手动填写 voice_host",
    },
      h("div", { class: "ex-ph", text: "voice_host" }),
      box,
    );
    host.appendChild(pop);

    const k = zoomK();
    const rect = anchor.getBoundingClientRect();
    const r = { right: rect.right / k, top: rect.top / k, bottom: rect.bottom / k };
    const w = pop.offsetWidth;
    const hgt = pop.offsetHeight;
    const vw = viewW();
    const vh = viewH();
    const up = (r.bottom + 6 + hgt) > (vh - 8) && (r.top - 6 - hgt) >= 8;
    const left = Math.min(Math.max(8, r.right - w), Math.max(8, vw - w - 8));
    const top = up ? Math.max(8, r.top - 6 - hgt) : Math.min(r.bottom + 6, Math.max(8, vh - hgt - 8));
    pop.style.left = Math.round(left) + "px";
    pop.style.top = Math.round(top) + "px";

    anchor.classList.add("is-open");
    inp.focus();
    inp.select();

    const onDocDown = e => {
      if (e.target instanceof Node && (pop.contains(e.target) || anchor.contains(e.target))) return;
      closeVhPop();
    };
    const onDocKey = e => {
      if (e.key === "Escape") { e.preventDefault(); e.stopPropagation(); closeVhPop(); }
    };
    document.addEventListener("pointerdown", onDocDown, true);
    document.addEventListener("keydown", onDocKey, true);

    vhPop = {
      anchor,
      el: pop,
      cleanup() {
        document.removeEventListener("pointerdown", onDocDown, true);
        document.removeEventListener("keydown", onDocKey, true);
      },
    };
  }

  function computeBlockers() {
    const out = [];
    const restart = view.restart || [];
    if (!view.local) out.push("音频采集与广播仅支持在本机操作");
    if (view.elsewhere) out.push(`正在给「${view.elsewhere}」广播，请先停止`);
    if (!view.svc || !view.svc.installed) out.push("请先安装 Simple Voice Chat");
    else if (restart.includes("Simple Voice Chat")) out.push("Simple Voice Chat 需重启服务器后生效");
    if (!view.bridge || !view.bridge.installed) out.push("请先安装桥接模组");
    else if (restart.includes("桥接模组")) out.push("桥接模组需重启服务器后生效");
    if (view.serverStatus !== "running") out.push(view.serverStatus === "starting" ? "服务器启动中，请等待完成" : "请先启动服务器");
    if (mode === "process" && !selectedPid) out.push("请先在上方选择音频源程序");
    return out;
  }

  async function saveVolume(nextVol) {
    try {
      await ctx.api.put(`/api/instances/${encodeURIComponent(inst.name)}/music/settings`, { volume: nextVol });
    } catch (e) {
      if (!isLeft(e)) toastErr("调整音量失败", e);
    }
  }

  async function startCast() {
    if (castBusy) return;
    castBusy = true;
    try {
      if (mode === "system" && !view.systemConfirmed) {
        const ch = await ctx.wait(confirm({
          icon: "warn",
          danger: true,
          title: "确认使用整机录音？",
          body: `${SYS_WARN} 本机确认一次后将不再提示。`,
          okText: "继续广播",
          cancelText: "取消",
        }));
        if (ch !== "ok") return;
        try {
          await ctx.api.post("/api/music/confirm-system");
          view.systemConfirmed = true;
        } catch (e) {
          if (isLeft(e)) throw e;
          toastErr("确认整机录音失败", e);
          return;
        }
      }
      if (root && root.isConnected) renderPage();
      const body = mode === "process"
        ? { mode: "process", pid: selectedPid, exe: selectedExe }
        : { mode: "system", device: selectedDev };
      await ctx.api.post(`/api/instances/${encodeURIComponent(inst.name)}/music/start`, body);
      await refreshAll();
    } catch (e) {
      if (isLeft(e)) throw e;
      toastErr("开始广播失败", e);
    } finally {
      castBusy = false;
      if (root && root.isConnected) renderPage();
    }
  }

  async function stopCast() {
    if (castBusy) return;
    castBusy = true;
    if (root && root.isConnected) renderPage();
    try {
      await ctx.api.post(`/api/instances/${encodeURIComponent(inst.name)}/music/stop`);
      await refreshAll();
    } catch (e) {
      if (isLeft(e)) throw e;
      toastErr("停止广播失败", e);
    } finally {
      castBusy = false;
      if (root && root.isConnected) renderPage();
    }
  }

  function buildCastColumn() {
    liveRefs = null;
    const live = view.broadcast || null;
    const blockers = live ? [] : computeBlockers();
    const visibleWhy = blockers.find(x => !RESTART_RE.test(x)) || "";

    const refreshBtn = h("button", {
      type: "button",
      class: "k-btn-ico ex-corner",
      "data-tip": "刷新音源列表",
      "aria-label": "刷新音源列表",
      hidden: !!(live || mode !== "process") || undefined,
      html: icon("refresh"),
    });
    refreshBtn.addEventListener("click", () => ctx.run(() => spinWhile(refreshBtn, async () => {
      const got = await ctx.wait(atLeast(fetchSources(view, true))); // 整块重画会把这颗键换掉，转够了再画
      if (!got?.latest()) return; // 没取到；或者转着的时候自动取过一次，那一份更新
      applySources(got.data);
      renderPage();
    })));

    const liveMeta = live ? liveViewMeta(live) : null;
    const pillTxt = live ? document.createTextNode(liveMeta.pillText) : null;
    const pillEl = live ? h("span", { class: "ex-pill is-sm " + liveMeta.pillCls }, h("i"), pillTxt) : null;

    const head = h("div", { class: "ex-hd" },
      h("span", { class: "ex-t", text: "广播" }),
      pillEl,
      !live && view.last ? h("span", { class: "ex-last", text: `上次广播于 ${fmtTime(view.last.at)} 停止：${view.last.reason}` }) : null,
      refreshBtn,
    );

    let midNode = null;
    if (live) {
      const titleEl = h("b", { text: live.source || "正在广播" });
      const subEl = h("span", { class: "ex-mono", text: live.input || (liveMeta.isPhaseLive ? "广播进行中" : "等待桥接模组响应") });
      const lisEl = h("span", { text: liveMeta.lisText });
      const netEl = h("div", { class: "ex-lvn ex-mono", text: liveMeta.netText });
      const warnSlot = h("div", { hidden: !live.warning || undefined },
        live.warning ? h("div", { class: "ex-warn" }, h("span", { html: icon("warn") }).firstElementChild, h("span", { text: live.warning })) : null,
      );
      liveRefs = { pillEl, pillTxt, titleEl, subEl, lisEl, netEl, warnSlot };
      midNode = h("div", { class: "ex-live" },
        h("span", { class: "ex-av is-big", html: icon("music") }),
        h("div", { class: "ex-lvt" }, titleEl, subEl),
        h("div", { class: "ex-lvl" }, h("span", { html: icon("headphones") }).firstElementChild, lisEl),
        netEl,
        warnSlot,
      );
    } else if (mode === "system") {
      const devOptions = [
        { value: "", label: "系统默认播放设备" },
        ...devices.map(d => ({ value: d.id, label: d.name + (d.default ? "（默认）" : "") })),
      ];
      const devSel = createSelect({
        label: "播放设备",
        value: selectedDev,
        options: devOptions,
        onChange: v => { selectedDev = v; },
      });
      destroyables.push({ destroy: () => devSel.close() });
      midNode = h("div", { class: "ex-sys" },
        h("div", { class: "ex-warn is-tall" },
          h("span", { html: icon("warn") }).firstElementChild,
          h("span", { text: "整机录音会广播本机全部声音" }),
        ),
        h("div", { class: "ex-fld" }, h("span", { class: "ex-lb", text: "播放设备" }), devSel.el),
      );
    } else {
      const srcList = h("div", { class: "ex-list ex-srcs", role: "radiogroup", "aria-label": "音频源程序" });
      for (const s of sources) {
        const on = s.pid === selectedPid;
        const label = s.name && s.name !== s.exe ? `${s.name}（${s.exe}）` : (s.exe || s.name || "");
        const devLabel = Array.isArray(s.devices) && s.devices.length ? s.devices.join(" / ") : (s.device || "");
        const playing = !!(s.playing || s.active);
        const row = h("div", {
          class: "ex-src" + (on ? " is-on" : ""),
          "data-pid": String(s.pid),
          role: "radio",
          tabindex: "0",
          "aria-checked": String(on),
        },
          h("span", { class: "ex-av", html: icon("music") }),
          h("div", { class: "ex-cm" },
            h("b", { text: label }),
            h("span", { class: "ex-c2", text: `${playing ? "正在出声" : "未出声"}${devLabel ? ` · ${devLabel}` : ""}` }),
          ),
        );
        row.addEventListener("click", () => {
          selectedPid = s.pid;
          selectedExe = s.exe || "";
          renderPage();
        });
        srcList.appendChild(row);
      }
      const srcScroll = h("div", { class: "ex-scroll" }, srcList);
      midNode = h("div", { class: "ex-scroll-box" + (sources.length ? "" : " is-none") },
        srcScroll,
        h("div", { class: "ex-none", text: "暂无出声程序" }),
      );
      scrolls.push(attachVScroll({ wrap: srcScroll, list: srcList }));
      const slider = createSlider(srcList, { itemSelector: ".ex-src.is-on", axis: "y" });
      destroyables.push(slider);
      requestAnimationFrame(() => { if (srcList.isConnected) slider.place(false); });
    }

    // 采集方式分段
    const modeSeg = createSeg({
      label: "采集方式",
      value: mode,
      disabled: !!live,
      options: [
        {
          value: "process",
          label: "单程序采集",
          disabled: systemOnly(),
          reason: systemOnly() ? `当前系统（${view.capability.os || "Windows 10"}）仅支持整机录音，单程序采集需要 Windows 11` : "",
        },
        { value: "system", label: "整机录音" },
      ],
      onChange: v => ctx.run(() => {
        mode = v;
        renderPage();
      }),
    });
    destroyables.push(modeSeg);

    // 音量条（0-200，步进 5）
    const fill = h("i", { class: "ex-slf" });
    const handle = h("i", { class: "ex-slh" });
    const valLbl = h("b", { class: "ex-slv ex-mono", text: `${vol}%` });
    const track = h("span", { class: "ex-slt" }, fill, h("i", { class: "ex-slm" }));
    const sl = h("div", {
      class: "ex-sl",
      role: "slider",
      tabindex: "0",
      "aria-label": "音量",
      "aria-valuemin": "0",
      "aria-valuemax": "200",
      "aria-valuenow": String(vol),
    }, track, handle);
    const paintVol = v => {
      vol = Math.max(0, Math.min(200, v));
      fill.style.width = `${vol / 2}%`;
      handle.style.left = `${vol / 2}%`;
      valLbl.textContent = `${vol}%`;
      sl.setAttribute("aria-valuenow", String(vol));
    };
    paintVol(vol);
    sl.addEventListener("pointerdown", e => {
      e.preventDefault();
      sl.focus();
      const applyX = clientX => {
        const b = track.getBoundingClientRect();
        const ratio = Math.max(0, Math.min(1, (clientX - b.left) / Math.max(1, b.width)));
        paintVol(Math.round(ratio * 40) * 5);
      };
      applyX(e.clientX);
      sl.setPointerCapture(e.pointerId);
      const onMove = ev => applyX(ev.clientX);
      const onUp = () => {
        sl.removeEventListener("pointermove", onMove);
        sl.removeEventListener("pointerup", onUp);
        ctx.run(() => saveVolume(vol));
      };
      sl.addEventListener("pointermove", onMove);
      sl.addEventListener("pointerup", onUp);
    });
    sl.addEventListener("keydown", e => {
      const delta = { ArrowRight: 5, ArrowUp: 5, ArrowLeft: -5, ArrowDown: -5, PageUp: 25, PageDown: -25 }[e.key];
      if (delta) {
        e.preventDefault();
        paintVol(vol + delta);
        ctx.run(() => saveVolume(vol));
      }
    });

    // 开始 / 停止广播按钮（三.7：防连点）
    const castBtn = h("button", {
      type: "button",
      class: "k-btn ex-btn-big " + (live ? "k-btn-sdg" : "k-btn-pri"),
      "data-act": live ? "stop-cast" : "start-cast",
      disabled: castBusy || undefined,
    },
      h("span", { html: icon(castBusy ? "spinner" : (live ? "stop" : "play"), castBusy ? "k-spin" : "") }).firstElementChild,
      h("span", { text: castBusy ? (live ? "正在停止…" : "正在开始…") : (live ? "停止广播" : (mode === "system" ? "开始广播（整机录音）" : "开始广播")) }),
    );
    if (!live && blockers.length) {
      setHold(castBtn, blockers.join("\n"));
    } else {
      castBtn.addEventListener("click", () => ctx.run(() => (live ? stopCast() : startCast())));
    }

    return h("section", { class: "ex-col" },
      head,
      h("div", { class: "ex-mid" }, midNode),
      h("div", { class: "ex-lim" }, h("span", { class: "ex-ll" }, h("b", { text: "采集方式" })), modeSeg.el),
      h("div", { class: "ex-lim" }, h("span", { class: "ex-ll" }, h("b", { text: "音量" })), sl, valLbl),
      h("div", { class: "ex-act" },
        h("span", { class: "ex-why" },
          visibleWhy ? h("span", { html: icon("warn") }).firstElementChild : null,
          visibleWhy ? h("span", { text: visibleWhy }) : null,
        ),
        castBtn,
      ),
    );
  }

  function buildCheckColumn() {
    const restart = view.restart || [];
    const mkRow = (key, ic, icCls, label, valNodes, actNodes) => h("div", { class: "ex-ck2", "data-ck": key },
      h("span", { class: "ex-cki " + icCls, html: icon(ic) }),
      h("span", { class: "ex-ckl", text: label }),
      h("span", { class: "ex-ckv" }, ...valNodes),
      h("span", { class: "ex-cka" }, ...actNodes),
    );

    const rows = [];
    // 核心
    rows.push(mkRow("core", "check", "is-ok", "核心", [h("span", { class: "ex-mono", text: `${inst.core} ${inst.mc}` })], []));

    // SVC
    const svcOn = !!(view.svc && view.svc.installed);
    const svcAct = [];
    if (!svcOn) {
      const btn = h("button", { type: "button", class: "k-btn k-btn-sm", "data-act": "install-svc", disabled: svcBusy || undefined },
        h("span", { html: icon(svcBusy ? "spinner" : "download", svcBusy ? "k-spin" : "") }).firstElementChild,
        h("span", { text: svcBusy ? "下载中…" : "安装" }),
      );
      btn.addEventListener("click", () => ctx.run(async () => {
        svcBusy = true;
        renderPage();
        try {
          await ctx.api.post(`/api/instances/${encodeURIComponent(inst.name)}/music/svc`);
          toast("已安装 Simple Voice Chat");
          await refreshAll();
        } catch (e) {
          if (isLeft(e)) throw e;
          toastErr("安装 Simple Voice Chat 失败", e);
        } finally {
          svcBusy = false;
          if (root && root.isConnected) renderPage();
        }
      }));
      svcAct.push(btn);
    }
    rows.push(mkRow(
      "svc",
      svcOn ? "check" : "warn",
      svcOn ? "is-ok" : "is-bad",
      "Simple Voice Chat",
      svcOn
        ? [h("span", { class: "ex-mono", text: view.svc.version || "已安装" }), restart.includes("Simple Voice Chat") ? h("span", { class: "ex-tag is-warn", text: "重启生效" }) : null]
        : [h("span", { class: "ex-faint", text: "未安装" })],
      svcAct,
    ));

    // 桥接模组
    const brOn = !!(view.bridge && view.bridge.installed);
    const brAct = [];
    if (brOn) {
      const moreBtn = h("button", { type: "button", class: "k-btn-ico", "data-tip": "更多", "aria-label": "桥接模组选项", html: icon("more") });
      moreBtn.addEventListener("click", () => {
        const nextVar = view.bridge.variant === "javafml" ? "main" : "javafml";
        openMenu(moreBtn, [{
          label: nextVar === "javafml" ? "切换为备用加载方式" : "切换为默认加载方式",
          icon: "package",
          disabled: view.serverStatus !== "stopped",
          reason: "服务器运行中不可替换，请先停服",
          onSelect: () => ctx.run(async () => {
            try {
              await ctx.api.post(`/api/instances/${encodeURIComponent(inst.name)}/music/install`, { variant: nextVar });
              toast("已切换桥接模组加载方式");
              await refreshAll();
            } catch (e) {
              if (!isLeft(e)) toastErr("切换桥接模组失败", e);
            }
          }),
        }]);
      });
      brAct.push(moreBtn);
    } else {
      const btn = h("button", { type: "button", class: "k-btn k-btn-sm", "data-act": "install-bridge", disabled: brBusy || undefined },
        h("span", { html: icon(brBusy ? "spinner" : "download", brBusy ? "k-spin" : "") }).firstElementChild,
        h("span", { text: brBusy ? "安装中…" : "安装" }),
      );
      if (!svcOn) {
        setHold(btn, "请先安装 Simple Voice Chat。");
      } else {
        btn.addEventListener("click", () => ctx.run(async () => {
          brBusy = true;
          renderPage();
          try {
            await ctx.api.post(`/api/instances/${encodeURIComponent(inst.name)}/music/install`, { variant: "main" });
            toast("已安装桥接模组");
            await refreshAll();
          } catch (e) {
            if (isLeft(e)) throw e;
            toastErr("安装桥接模组失败", e);
          } finally {
            brBusy = false;
            if (root && root.isConnected) renderPage();
          }
        }));
      }
      brAct.push(btn);
    }
    rows.push(mkRow(
      "bridge",
      brOn ? "check" : "warn",
      brOn ? "is-ok" : "is-bad",
      "桥接模组",
      brOn
        ? [h("span", { class: "ex-mono", text: `${view.bridge.version || "0.2.0"}${view.bridge.variant === "javafml" ? "（备用）" : ""}` }), restart.includes("桥接模组") ? h("span", { class: "ex-tag is-warn", text: "重启生效" }) : null]
        : [h("span", { class: "ex-faint", text: "未安装" })],
      brAct,
    ));

    // 语音端口（三.7：-1 表示与游戏同端口，不写 UDP -1）
    const vFound = !!(view.voice && view.voice.found);
    const vPortNum = view.voice ? Number(view.voice.port) : 0;
    const vPortText = vPortNum === -1 ? "与游戏同端口" : `UDP ${vPortNum}`;
    rows.push(mkRow(
      "port",
      "plug",
      "",
      "语音端口",
      [vFound ? h("span", { class: vPortNum === -1 ? "" : "ex-mono", text: vPortText }) : h("span", { class: "ex-faint", text: "未生成" })],
      [],
    ));

    // 远程语音
    const vHost = (view.voice && view.voice.voiceHost) || "";
    const rmMore = h("button", { type: "button", class: "k-btn-ico", "data-act": "vh-menu", "data-tip": "更多", "aria-label": "远程语音更多选项", html: icon("more") });
    rmMore.addEventListener("click", () => {
      openMenu(rmMore, [{
        label: "手动填写 voice_host…",
        icon: "pencil",
        onSelect: () => openVhPop(rmMore),
      }]);
    });
    const rmActs = [];
    if (!vHost) {
      const toNet = h("button", { type: "button", class: "k-btn k-btn-sm", text: "去联机" });
      toNet.addEventListener("click", () => router.go(`/inst/${encodeURIComponent(inst.name)}/net`));
      rmActs.push(toNet);
    }
    rmActs.push(rmMore);
    rows.push(mkRow(
      "remote",
      "globe",
      "",
      "远程语音",
      [vHost ? h("span", { class: "ex-mono ex-host", text: vHost }) : h("span", { class: "ex-faint", text: "未配置隧道" })],
      rmActs,
    ));

    return h("section", { class: "ex-col ex-check" },
      h("div", { class: "ex-hd" }, h("span", { class: "ex-t", text: "检查清单" })),
      h("div", { class: "ex-cks2" }, ...rows),
    );
  }

  function buildListenersColumn() {
    const copyBtn = h("button", { type: "button", class: "k-btn-ico ex-corner", "data-tip": "复制发给好友的说明", "aria-label": "复制给好友的说明", html: icon("copy") });
    copyBtn.addEventListener("click", () => ctx.run(async () => {
      if (await copyText(view.guide || "", { trigger: copyBtn })) toast("已复制好友说明");
    }));

    const groupsList = h("div", { class: "ex-list" });
    const lisScroll = h("div", { class: "ex-scroll" }, groupsList);
    const lisBox = h("div", { class: "ex-scroll-box" },
      lisScroll,
      h("div", { class: "ex-none", text: "服务器运行后将显示已连接语音的玩家" }),
    );
    renderListenerGroups(groupsList, lisBox);
    const lisVScroll = attachVScroll({ wrap: lisScroll, list: groupsList });
    scrolls.push(lisVScroll);
    lisRefs = { groupsList, lisBox, scroll: lisVScroll };

    const exVal = excludeDraft;
    const exInp = h("input", { type: "text", value: exVal, maxlength: "400", placeholder: "如 Steve", spellcheck: "false", autocomplete: "off", "aria-label": "我在游戏里的名字" });
    const exMsg = h("span", { class: "ex-msg" });
    const exSave = h("button", { type: "button", class: "k-btn-ico", "data-act": "save-exclude", "data-tip": "保存", "aria-label": "保存排除玩家名", html: icon("save") });
    const exBox = h("label", { class: "ex-in" }, exInp, exMsg, exSave);
    const doSaveExclude = async () => {
      const v = exInp.value.trim();
      const err = checkExclude(v);
      if (err) {
        exBox.classList.add("is-bad");
        exMsg.textContent = err;
        shake(exBox);
        exInp.focus();
        return;
      }
      try {
        await ctx.api.put(`/api/instances/${encodeURIComponent(inst.name)}/music/settings`, { exclude: v });
        excludeDraft = v;
        excludeBase = v;
        toast("已保存排除名单");
        await refreshAll();
      } catch (e) {
        if (isLeft(e)) throw e;
        toastErr("保存排除名单失败", e);
      }
    };
    exInp.addEventListener("input", () => {
      excludeDraft = exInp.value;
      exBox.classList.remove("is-bad");
    });
    exInp.addEventListener("keydown", e => { if (e.key === "Enter") { e.preventDefault(); ctx.run(doSaveExclude); } });
    exSave.addEventListener("click", e => { e.preventDefault(); ctx.run(doSaveExclude); });

    return h("section", { class: "ex-col ex-lis" },
      h("div", { class: "ex-hd" }, h("span", { class: "ex-t", text: "听众" }), copyBtn),
      lisBox,
      h("div", { class: "ex-fld" }, h("span", { class: "ex-lb", text: "我在游戏里的名字" }), exBox),
    );
  }

  function renderPage() {
    clearCleanup();
    liveRefs = null;
    lisRefs = null;
    if (!view.supported) {
      stopPolling();
      ctx.el.replaceChildren(h("div", { class: "ex-state" },
        emptyState({
          icon: "music",
          title: "暂不支持当前版本",
          subtitle: view.reason || "仅支持 NeoForge、Forge 与 Mohist 服务器",
        }),
      ));
      return;
    }

    root = h("div", { class: "ex ex-mus" },
      buildCastColumn(),
      h("div", { class: "ex-side" }, buildCheckColumn(), buildListenersColumn()),
    );
    ctx.el.replaceChildren(root);
    ensureLivePoll();
  }

  // 这一页的状态好几处都会取：广播时的轮询，保存、开始、停止以后，服务器状态变了。都从这里取、都先问 latest() 再用：
  // 已经又取过的整份不要。旧的「没在广播」要是写了回来，停止键和轮询都会跟着没了，后端却还在播
  let viewAsk = 0;
  async function fetchView() {
    const my = ++viewAsk;
    const data = await ctx.api.get(`/api/instances/${encodeURIComponent(inst.name)}/music`);
    return { data, latest: () => my === viewAsk };
  }

  // 只取，不动选中的程序。latest() 说的是用的时候它还是不是最近取的一次。
  // say 是自己点的刷新：没取到要说一声。进页面、停播以后自动取的不说，都留着上次的
  let srcAsk = 0;
  async function fetchSources(v, say = false) {
    if (!v || !v.local) return null;
    const my = ++srcAsk;
    try {
      const data = await ctx.api.get("/api/music/sources");
      return { data, latest: () => my === srcAsk };
    } catch (e) {
      if (isLeft(e)) throw e;
      if (say && !e.needLogin) toastErr("无法刷新音源列表", e);
      return null;
    }
  }

  // 换上新的音源。原来选中的程序关掉了会改选别的，所以用完要马上重画：
  // 画面上还亮着原来那个的时候点「开始广播」，播出去的不能是另一个程序的声音
  function applySources(data) {
    sources = Array.isArray(data.sources) ? data.sources : [];
    devices = Array.isArray(data.devices) ? data.devices : [];
    if (data.device && !selectedDev) selectedDev = data.device;
    if (selectedPid && !sources.some(s => s.pid === selectedPid)) {
      selectedPid = 0;
      selectedExe = "";
    }
    if (!selectedPid && sources.length) {
      const pref = sources.find(s => s.exe && view.settings && s.exe === view.settings.exe) || sources.find(s => s.active || s.playing) || sources[0];
      if (pref) {
        selectedPid = pref.pid;
        selectedExe = pref.exe || "";
      }
    }
  }

  async function refreshSources() {
    const got = await fetchSources(view);
    if (got?.latest()) applySources(got.data);
  }

  // 状态和音源都取回来再一起换。先换一半的话，画面上还是单程序采集，这时点「开始广播」交出去的却是整机
  async function refreshAll() {
    const next = await fetchView();
    const got = await fetchSources(next.data);
    if (!next.latest()) return;
    view = next.data;
    if (view.settings) {
      if (typeof view.settings.volume === "number") vol = view.settings.volume;
      if (view.settings.mode && !view.broadcast && !loaded) mode = view.settings.mode; // 上次用的只在进页面时照着来，之后以这一页选的为准
      const serverEx = view.settings.exclude || "";
      if (!loaded || excludeDraft === excludeBase) excludeDraft = serverEx;
      excludeBase = serverEx;
    } else if (!loaded) {
      excludeDraft = "";
      excludeBase = "";
    }
    if (systemOnly()) mode = "system";
    if (view.broadcast && view.broadcast.mode) mode = view.broadcast.mode;
    if (got?.latest()) applySources(got.data);
    if (loaded) renderPage();
  }

  function renderLoading() {
    ctx.el.replaceChildren(h("div", { class: "ex-state" }, skeletonRows({ count: 5, widths: [64, 58, 72, 48, 60] })));
  }

  function renderError(err) {
    const node = errorState("无法加载音乐共享", err, { onRetry: () => ctx.run(load) });
    if (node) ctx.el.replaceChildren(h("div", { class: "ex-state" }, node));
  }

  async function load() {
    renderLoading();
    try {
      await refreshAll();
      loaded = true;
      renderPage();
    } catch (e) {
      if (isLeft(e)) return;
      renderError(e);
    }
  }

  ctx.run(load);

  return {
    onInstUpdate(nextInst) {
      const prev = inst && inst.status;
      inst = nextInst;
      if (loaded && prev !== (inst && inst.status)) {
        ctx.run(() => refreshAll());
      }
    },
    destroy() {
      stopPolling();
      clearCleanup();
      closeVhPop({ instant: true });
      closeMenu({ instant: true });
      hideTip();
    },
  };
}
