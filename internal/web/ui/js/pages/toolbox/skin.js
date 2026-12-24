// 离线皮肤包生成页（#/toolbox/skin，旧地址 #/toolbox/skin-pack 自动重定向）。
// 一屏左右两栏 + 底部保存/结果条；保留底部导航胶囊，左右放 44 高悬浮「上一步」与「生成/下载皮肤包」。

import { isLeft, streamURL } from "../../core/api.js";
import { appInfo, servers } from "../../core/data.js";
import { h, viewH, viewW, zoomK } from "../../core/dom.js";
import { env } from "../../core/env.js";
import * as router from "../../core/router.js";
import { createCopyButton } from "../../kit/copy.js";
import { setHold } from "../../kit/hold.js";
import { placeBox } from "../../kit/place.js";
import { attachVScroll } from "../../kit/scroll.js";
import { createSeg } from "../../kit/seg.js";
import { toast, toastErr } from "../../kit/toast.js";
import { icon } from "../../lib/icons.js";
import { svg as coreSvg } from "../../lib/pixel16.js";

const MAX_SKINS = 18;
const MAX_SKIN_BYTES = 2 * 1024 * 1024;
// 只放后端资源包格式表里有的版本（internal/toolbox 的 PackFormatForMC），表里没有的按最新一档算，进游戏会提示版本不符。
// 页面打开时的版本仍是 1.21.4，不跟着快捷项换：它直接决定写进包里的 pack_format，没留意版本框的人生成出来的包不能悄悄变了
const MC_CHIPS = ["26.2", "1.21.1", "1.20.1", "1.12.2"];
const MODEL_SHORT = { slim: "纤细", wide: "经典" };
const MODEL_TIP = { slim: "纤细（3px）", wide: "经典（4px）" };
const CORE_LABELS = {
  vanilla: "原版", paper: "Paper", purpur: "Purpur", leaves: "Leaves", folia: "Folia",
  fabric: "Fabric", forge: "Forge", neoforge: "NeoForge", mohist: "Mohist", banner: "Taiyitist",
};

let rowSeq = 0;

function parseMC(raw) {
  let s = String(raw || "").trim().replace(/^[vV]/, "");
  if (!s) return [1, 21, 4];
  const cut = s.search(/[-+ ]/);
  if (cut >= 0) s = s.slice(0, cut);
  const parts = s.split(".");
  if (parts.length < 2 || parts.length > 3 || parts.some(p => !/^\d+$/.test(p))) return null;
  return [+parts[0], +parts[1], +(parts[2] || 0)];
}

function cmpTuple(a, b) {
  return (a[0] - b[0]) || (a[1] - b[1]) || (a[2] - b[2]);
}

function fmtBytes(n) {
  const v = Number(n) || 0;
  if (v < 1024) return `${v} B`;
  if (v < 1024 * 1024) return `${(v / 1024).toFixed(1)} KB`;
  return `${(v / (1024 * 1024)).toFixed(2)} MB`;
}

function makeRow(player = "") {
  return {
    id: ++rowSeq,
    player,
    model: "",
    slot: -1,
    keep: false,
    skip: false,
    file: null,
    fileName: "",
    w: 0,
    h: 0,
    legacy: false,
    faceUrl: "",
    fileErr: "",
  };
}

/** 从已加载的 64×64 或 64×32 Minecraft 皮肤图中裁出 8×8 脸部（按透明通道自动决定是否叠加外层帽子），输出 40×40 dataURL。 */
function cropSkinFace(img) {
  try {
    const out = document.createElement("canvas");
    out.width = 40;
    out.height = 40;
    const g = out.getContext("2d");
    g.imageSmoothingEnabled = false;
    g.drawImage(img, 8, 8, 8, 8, 0, 0, 40, 40);

    // 检测帽子区（32..63, 0..15）是否含透明像素：老皮肤不带透明通道时外层常为全黑/全白，不覆盖脸部
    const probe = document.createElement("canvas");
    probe.width = 32;
    probe.height = 16;
    const pg = probe.getContext("2d");
    pg.drawImage(img, 32, 0, 32, 16, 0, 0, 32, 16);
    const data = pg.getImageData(0, 0, 32, 16).data;
    let hasAlpha = false;
    for (let i = 3; i < data.length; i += 4) {
      if (data[i] < 255) { hasAlpha = true; break; }
    }
    if (hasAlpha) {
      g.drawImage(img, 40, 8, 8, 8, 0, 0, 40, 40);
    }
    return out.toDataURL("image/png");
  } catch {
    return "";
  }
}

async function inspectSkinPNG(file) {
  if (!file) return { err: "请选择皮肤 PNG 文件" };
  if (file.size === 0) return { err: "文件为空" };
  if (file.size > MAX_SKIN_BYTES) {
    return { err: `超过 2 MB（${fmtBytes(file.size)}）` };
  }
  try {
    const head = new Uint8Array(await file.slice(0, 8).arrayBuffer());
    const sig = [0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a];
    if (head.length < 8 || sig.some((b, i) => head[i] !== b)) {
      return { err: "不是标准 PNG 文件" };
    }
  } catch {
    return { err: "无法读取文件内容" };
  }
  const url = URL.createObjectURL(file);
  try {
    const info = await new Promise((resolve, reject) => {
      const img = new Image();
      img.onload = () => resolve({ w: img.naturalWidth, h: img.naturalHeight, faceUrl: cropSkinFace(img) });
      img.onerror = () => reject(new Error("PNG 解码失败"));
      img.src = url;
    });
    if ((info.w === 64 && info.h === 64) || (info.w === 64 && info.h === 32)) {
      return { w: info.w, h: info.h, legacy: info.h === 32, faceUrl: info.faceUrl, err: "" };
    }
    return { err: `尺寸不符：${info.w}×${info.h}` };
  } catch {
    return { err: "PNG 已损坏或无法解码" };
  } finally {
    URL.revokeObjectURL(url);
  }
}

export function mountSkin(ctx) {
  const st = {
    mc: "1.21.4",
    packName: "朋友皮肤包",
    desc: "",
    mode: "player",
    destDir: "",
    local: appInfo.value ? appInfo.value.local !== false : env.isLocal,
    verNote: "",
    rows: [makeRow("")],
    preview: null,
    previewOrigIdx: [],
    previewErr: "",
    building: false,
    result: null,
    msg: "",
  };

  let pvTimer = 0;
  let pvSeq = 0;
  let activePop = null;
  let activePopCleanup = null;
  let vsRows = null;

  function closePop() {
    if (activePopCleanup) { activePopCleanup(); activePopCleanup = null; }
    if (activePop) { activePop.remove(); activePop = null; }
  }

  function openPop(anchor, content, { width = 0, align = "right" } = {}) {
    closePop();
    const host = document.getElementById("menus") || document.body;
    const pop = h("div", { class: "tb-pop" }, ...(Array.isArray(content) ? content : [content]));
    if (width) pop.style.width = `${width}px`;
    host.appendChild(pop);

    const k = zoomK();
    const r = anchor.getBoundingClientRect();
    const rect = { left: r.left / k, right: r.right / k, top: r.top / k, bottom: r.bottom / k };
    const pw = pop.offsetWidth;
    const ph = pop.offsetHeight;
    const vw = viewW();
    const vh = viewH();
    const up = rect.bottom + 6 + ph > vh - 12 && rect.top - 6 - ph >= 12;
    const top = Math.round(up ? rect.top - 6 - ph : rect.bottom + 6);
    const rawLeft = align === "right" ? rect.right - pw : rect.left;
    const left = Math.round(Math.min(Math.max(12, rawLeft), Math.max(12, vw - pw - 12)));
    pop.style.top = `${top}px`;
    pop.style.left = `${left}px`;
    // 窄屏（横过来的手机最明显）上下都可能放不下：压矮、在自己里面滚，不伸出屏幕
    if (env.isNarrow) placeBox(pop, anchor, pop.querySelector(".tb-pop-list") || pop, 6);

    const onDown = e => {
      if (pop.contains(e.target) || anchor.contains(e.target)) return;
      closePop();
    };
    const onKey = e => {
      if (e.key === "Escape") { e.stopPropagation(); closePop(); }
    };
    const onScroll = e => {
      if (pop.contains(e.target)) return;
      closePop();
    };
    const onResize = () => closePop();
    document.addEventListener("pointerdown", onDown, true);
    document.addEventListener("keydown", onKey, true);
    document.addEventListener("scroll", onScroll, true);
    window.addEventListener("resize", onResize);

    activePop = pop;
    activePopCleanup = () => {
      document.removeEventListener("pointerdown", onDown, true);
      document.removeEventListener("keydown", onKey, true);
      document.removeEventListener("scroll", onScroll, true);
      window.removeEventListener("resize", onResize);
    };
    return pop;
  }

  // ---- DOM 构建 ----
  const mcAsideEl = h("span", { class: "tb-aside" });
  const mcInput = h("input", {
    type: "text",
    id: "sp-mc",
    class: "tb-inp is-mono",
    value: st.mc,
    maxlength: "40",
    placeholder: "1.21.4",
    spellcheck: "false",
    autocomplete: "off",
    "aria-label": "目标 Minecraft 版本",
  });
  const mcChipsEl = h("div", { class: "tb-chips" });
  const mcNoteEl = h("div", { class: "tb-fnote" });

  const modeSeg = createSeg({
    label: "分配方式",
    value: st.mode,
    options: [
      { value: "player", label: "按玩家名", tip: "根据玩家名的离线 UUID 计算客户端对应的默认皮肤槽位，每位玩家对应一项" },
      { value: "sequential", label: "按顺序", tip: "不依赖玩家名，按顺序分配或手动指定默认皮肤槽位；适合批量替换默认角色外观" },
    ],
    onChange: val => {
      if (val === st.mode) return;
      st.mode = val;
      for (const r of st.rows) { r.keep = false; r.skip = false; }
      dirty();
      renderRows();
      schedulePreview(0);
    },
  });

  const nameInput = h("input", {
    type: "text",
    id: "sp-name",
    class: "tb-inp",
    value: st.packName,
    maxlength: "100",
    placeholder: "MineDeck 离线皮肤包",
    "aria-label": "资源包名称",
  });
  const descInput = h("input", {
    type: "text",
    id: "sp-desc",
    class: "tb-inp",
    value: st.desc,
    maxlength: "200",
    placeholder: "留空自动生成",
    "aria-label": "资源包描述（选填）",
  });

  const setCol = h("div", { class: "tb-col tb-set" },
    h("h3", { class: "tb-col-hd", text: "资源包设置" }),
    h("div", { class: "tb-fld" },
      h("span", { class: "tb-lb" }, "游戏版本", h("span", { class: "tb-sp" }), mcAsideEl),
      mcInput,
      mcChipsEl,
      mcNoteEl,
    ),
    h("div", { class: "tb-fld" },
      h("span", { class: "tb-lb", text: "分配方式" }),
      modeSeg.el,
    ),
    h("div", { class: "tb-fld" },
      h("span", { class: "tb-lb", text: "资源包名称" }),
      nameInput,
    ),
    h("div", { class: "tb-fld" },
      h("span", { class: "tb-lb", text: "资源包描述（选填）" }),
      descInput,
    ),
  );

  const countEl = h("span", { class: "tb-col-cnt" });
  const fromSrvBtn = h("button", {
    type: "button",
    class: "tb-tbtn",
    "data-tip": "读取指定服务器的在线、白名单与管理员玩家名，并同步其游戏版本",
  }, h("span", { html: icon("server") }).firstElementChild, "从服务器读取");
  const addRowBtn = h("button", {
    type: "button",
    class: "tb-ib",
    "aria-label": "添加一行",
    "data-tip": "添加一行",
    html: icon("plus"),
  });

  const rowsEl = h("div", { class: "tb-rows", id: "sp-rows" });
  const dropEl = h("button", {
    type: "button",
    class: "tb-drop",
    "data-tip": "支持一次拖入多张 PNG，每张占一行；支持 64×64 或旧版 64×32，单张不超过 2 MB",
  }, h("span", { html: icon("upload") }).firstElementChild, "拖入皮肤 PNG，或点击选择");

  const lstCol = h("div", { class: "tb-col tb-lst" },
    h("h3", { class: "tb-col-hd" },
      "皮肤列表",
      countEl,
      h("span", { class: "tb-sp" }),
      fromSrvBtn,
      addRowBtn,
    ),
    rowsEl,
    dropEl,
  );

  const stripEl = h("div", { class: "tb-strip", id: "sp-strip" });

  // 隐藏文件选择器
  let pickRowIdx = -1;
  const singlePicker = h("input", { type: "file", accept: "image/png,.png", hidden: true });
  const multiPicker = h("input", { type: "file", accept: "image/png,.png", multiple: true, hidden: true });

  // 底部左右浮钮（保留底部胶囊）
  const backBtn = h("button", {
    type: "button",
    class: "wbtn wbtn-back",
    onclick: () => router.go("/toolbox"),
  }, h("span", { class: "wbtn-lbl", html: icon("chevronRight") }, "上一步"));

  const nextBtn = h("button", {
    type: "button",
    class: "wbtn wbtn-next wbtn-plain",
  });

  const pageEl = h("div", { class: "tb-page" },
    h("h1", { class: "tb-q", text: "离线皮肤包生成" }),
    h("div", { class: "tb-panel tb-skp" }, setCol, lstCol, stripEl),
    singlePicker,
    multiPicker,
  );
  const navEl = h("div", { class: "tb-nav" }, h("div", { class: "tb-nav-in" }, backBtn, nextBtn));
  ctx.el.replaceChildren(pageEl, navEl);

  vsRows = attachVScroll(rowsEl);

  // ---- 辅助：预演映射与校验 ----
  function buildPreviewPayload() {
    if (st.mode === "player") {
      const origIdx = [];
      const entries = [];
      st.rows.forEach((r, i) => {
        const name = r.player.trim();
        if (name) {
          origIdx.push(i);
          entries.push({ player: name, model: r.model, slot: -1, keep: !!r.keep, skip: !!r.skip });
        }
      });
      return { entries, origIdx };
    }
    return {
      origIdx: st.rows.map((_, i) => i),
      entries: st.rows.map(r => ({
        player: r.player.trim(),
        model: r.model,
        slot: Number.isInteger(r.slot) ? r.slot : -1,
        keep: !!r.keep,
        skip: !!r.skip,
      })),
    };
  }

  function previewItemForRow(rowIdx) {
    if (!st.preview || !Array.isArray(st.preview.items)) return null;
    const pIdx = st.previewOrigIdx.indexOf(rowIdx);
    return pIdx >= 0 ? st.preview.items[pIdx] || null : null;
  }

  function conflictForRow(rowIdx) {
    if (!st.preview || !Array.isArray(st.preview.conflicts)) return null;
    const pIdx = st.previewOrigIdx.indexOf(rowIdx);
    if (pIdx < 0) return null;
    return st.preview.conflicts.find(c => Array.isArray(c.entries) && c.entries.includes(pIdx)) || null;
  }

  function rowElAt(idx) {
    return rowsEl.querySelector(`.tb-srow[data-idx="${idx}"]`);
  }

  function setMsg(text) {
    st.msg = text || "";
    const msgEl = stripEl.querySelector(".tb-msg");
    if (msgEl) {
      msgEl.textContent = st.msg;
      msgEl.dataset.tip = st.msg || "";
    }
  }

  function dirty() {
    setMsg("");
    if (!st.result) return;
    st.result = null;
    renderStrip();
    syncNextBtn();
  }

  function syncDescTip() {
    const validCount = st.rows.filter(r => !r.skip && r.file && !r.fileErr).length;
    const def = `${st.packName.trim() || "MineDeck 离线皮肤包"}（适配 Minecraft ${st.mc.trim() || "1.21.4"}，共 ${validCount} 个默认皮肤）`;
    descInput.dataset.tip = `写入 pack.mcmeta，显示于游戏资源包列表中\n留空时默认填入：${def}`;
  }

  function renderMcMeta() {
    mcChipsEl.replaceChildren(...MC_CHIPS.map(v => h("button", {
      type: "button",
      class: "tb-chip" + (st.mc.trim() === v ? " is-on" : ""),
      "data-mc": v,
      text: v,
      onclick: () => {
        st.mc = v;
        st.verNote = "";
        mcInput.value = v;
        dirty();
        renderMcMeta();
        schedulePreview(0);
      },
    })));

    mcInput.classList.toggle("is-bad", !!st.previewErr);
    mcNoteEl.className = "tb-fnote" + (st.previewErr ? " is-bad" : "");
    mcNoteEl.replaceChildren();
    if (st.previewErr) {
      mcNoteEl.append(
        h("span", { html: icon("warn") }).firstElementChild,
        h("span", { text: st.previewErr }),
      );
    } else if (st.verNote) {
      mcNoteEl.append(
        h("span", { html: icon("info") }).firstElementChild,
        h("span", { text: st.verNote }),
      );
    }

    if (st.previewErr || !st.preview) {
      mcAsideEl.textContent = "";
      delete mcAsideEl.dataset.tip;
    } else {
      const p = st.preview;
      mcAsideEl.textContent = `${p.slotCount} 个默认槽位`;
      const armTip = p.modernSlots
        ? "自 1.19.3 起，离线玩家的手臂模型（纤细或经典）同样由玩家名对应的 UUID 决定；资源包仅可替换贴图，无法更改手臂模型。"
        : "1.19.2 及更早版本仅含 Steve 与 Alex 两个默认皮肤，超过 2 位玩家必然冲突；建议仅配置常用两位，或切换为「按顺序」。";
      const fmtLine = p.minFormat
        ? `min_format ${p.minFormat} · pack_format ${p.packFormat}`
        : `pack_format ${p.packFormat}`;
      mcAsideEl.dataset.tip = `${armTip}\n${fmtLine}`;
    }
    syncDescTip();
  }

  function renderSlotArea(wrap, r, i) {
    wrap.replaceChildren();
    if (st.previewErr) {
      wrap.appendChild(h("span", { class: "tb-slot is-none", text: "—" }));
      return;
    }
    if (r.skip) {
      wrap.appendChild(h("span", {
        class: "tb-slot is-skipped",
        "data-tip": "已跳过，不会写入资源包；修改玩家名或槽位后将重新计算",
        text: "已跳过",
      }));
      return;
    }
    const item = previewItemForRow(i);
    if (st.mode === "player") {
      if (!item || !item.slot || item.slot.index < 0) {
        wrap.appendChild(h("span", { class: "tb-slot is-none", text: "输入玩家名后显示" }));
        return;
      }
      const sl = item.slot;
      const tipLines = [sl.path];
      if (item.uuid) tipLines.push(`离线 UUID ${item.uuid}`);
      if (item.conflict) tipLines.push("与其他玩家命中同一默认皮肤槽位，单个资源包内同一槽位仅可保留一项");
      wrap.appendChild(h("span", {
        class: "tb-slot" + (item.conflict ? " is-clash" : ""),
        "data-tip": tipLines.join("\n"),
      }, sl.character || sl.id, h("small", { text: MODEL_SHORT[sl.model] || sl.modelLabel || "" })));

      if (item.conflict) {
        wrap.appendChild(h("button", {
          type: "button",
          class: "tb-keep",
          "data-keep": String(i),
          "data-tip": "保留此项，同槽位的其他项将跳过",
          text: "保留",
          onclick: () => resolveConflictKeep(i),
        }));
      }
      return;
    }

    // sequential 模式
    const sl = item && item.slot && item.slot.index >= 0 ? item.slot : null;
    const isAuto = r.slot < 0;
    const tip = sl
      ? `${sl.path}${item.conflict ? "\n多项指定了同一默认皮肤槽位，请更换槽位或选择保留其中一项" : "\n点击更换槽位"}`
      : "点击选择默认皮肤槽位";
    const pickBtn = h("button", {
      type: "button",
      class: "tb-slot is-pick" + (item && item.conflict ? " is-clash" : ""),
      "data-pick": String(i),
      "data-tip": tip,
      onclick: () => openSlotPicker(i, pickBtn),
    },
      isAuto ? h("span", { class: "tb-slot-au", text: "自动" }) : null,
      sl ? (sl.character || sl.id) : "等待分配",
      sl ? h("small", { text: MODEL_SHORT[sl.model] || "" }) : null,
      h("span", { html: icon("chevronDown") }).firstElementChild,
    );
    wrap.appendChild(pickBtn);
    if (item && item.conflict) {
      wrap.appendChild(h("button", {
        type: "button",
        class: "tb-keep",
        "data-keep": String(i),
        "data-tip": "保留此项，同槽位的其他项将跳过",
        text: "保留",
        onclick: () => resolveConflictKeep(i),
      }));
    }
  }

  /** 冲突解决：保留 keepRowIdx，同一冲突组内其余条目设 skip=true（兼容真后端与仿真后端校验）。 */
  function resolveConflictKeep(keepRowIdx) {
    const c = conflictForRow(keepRowIdx);
    if (!c) return;
    const group = (c.entries || []).map(pIdx => st.previewOrigIdx[pIdx]).filter(x => x !== undefined);
    for (const idx of group) {
      if (!st.rows[idx]) continue;
      st.rows[idx].keep = idx === keepRowIdx;
      st.rows[idx].skip = idx !== keepRowIdx;
    }
    dirty();
    renderRows();
    schedulePreview(0);
  }

  function openSlotPicker(rowIdx, anchor) {
    const r = st.rows[rowIdx];
    const slots = (st.preview && st.preview.slots) || [];
    if (!r || !slots.length) return;
    const modern = !!(st.preview && st.preview.modernSlots);

    // 统计被其它未跳过行占用的槽位
    const taken = new Map();
    st.rows.forEach((other, k) => {
      if (k === rowIdx || other.skip) return;
      const it = previewItemForRow(k);
      if (it && it.slot && it.slot.index >= 0) taken.set(it.slot.index, k + 1);
    });

    const pickAuto = model => {
      r.slot = -1;
      r.model = model;
      r.keep = false;
      r.skip = false;
      closePop();
      dirty();
      schedulePreview(0);
    };
    const pickSlot = slotIdx => {
      r.slot = slotIdx;
      r.model = "";
      r.keep = false;
      r.skip = false;
      closePop();
      dirty();
      schedulePreview(0);
    };

    const grid = h("div", { class: "tb-sgrid" },
      h("span", { class: "tb-sgrid-rl", text: "自动" }),
      h("span", { class: "tb-sgrid-auto" },
        ...[["", "手臂不限"], ["wide", "经典"], ["slim", "纤细"]].map(([m, label]) => h("button", {
          type: "button",
          class: "tb-sc" + (r.slot < 0 && r.model === m ? " is-on" : ""),
          "data-auto": m,
          "data-tip": `自动分配一个空闲的${m ? MODEL_TIP[m] + "手臂" : ""}默认皮肤槽位`,
          text: label,
          onclick: () => pickAuto(m),
        })),
      ),
    );

    const makeCell = sl => h("button", {
      type: "button",
      class: "tb-sc" + (r.slot === sl.index ? " is-on" : "") + (taken.has(sl.index) ? " is-used" : ""),
      "data-slot": String(sl.index),
      "data-tip": sl.path + (taken.has(sl.index) ? `\n已由第 ${taken.get(sl.index)} 行占用` : ""),
      text: sl.character || sl.id,
      onclick: () => pickSlot(sl.index),
    });

    if (modern) {
      for (const m of ["slim", "wide"]) {
        grid.appendChild(h("span", { class: "tb-sgrid-rl", text: MODEL_SHORT[m] }));
        for (const sl of slots.filter(s => s.model === m)) grid.appendChild(makeCell(sl));
      }
    } else {
      grid.appendChild(h("span", { class: "tb-sgrid-rl", text: "默认" }));
      for (const sl of slots) grid.appendChild(makeCell(sl));
    }

    openPop(anchor, [h("div", { class: "tb-pop-hd", text: "选择默认皮肤槽位" }), grid], { align: "right" });
  }

  function renderRows() {
    countEl.textContent = `${st.rows.length} / ${MAX_SKINS}`;
    const full = st.rows.length >= MAX_SKINS;
    addRowBtn.disabled = full;
    addRowBtn.dataset.tip = full ? "最多支持 18 张皮肤" : "添加一行";
    dropEl.classList.toggle("is-off", full);
    dropEl.disabled = full;
    dropEl.dataset.tip = full ? "最多支持 18 张皮肤" : "支持一次拖入多张 PNG，每张占一行；支持 64×64 或旧版 64×32，单张不超过 2 MB";

    rowsEl.replaceChildren(...st.rows.map((r, i) => {
      // 40×40 缩略图按钮
      const thumbBtn = h("button", {
        type: "button",
        class: "tb-sth" + (!r.file && !r.fileErr ? " is-empty" : "") + (r.fileErr ? " is-bad" : ""),
        "aria-label": r.file ? `更换第 ${i + 1} 行皮肤 PNG` : `选择第 ${i + 1} 行皮肤 PNG`,
        "data-tip": r.fileErr ? `${r.fileErr}\n点击更换皮肤 PNG` : r.file ? "点击更换皮肤 PNG" : "选择皮肤 PNG（64×64 或旧版 64×32，不超过 2 MB）",
        onclick: () => {
          pickRowIdx = i;
          singlePicker.value = "";
          singlePicker.click();
        },
      });
      if (r.fileErr) {
        thumbBtn.appendChild(h("span", { html: icon("warn") }).firstElementChild);
      } else if (r.file && r.faceUrl) {
        const cv = h("canvas", { width: "40", height: "40", "aria-hidden": "true" });
        const img = new Image();
        img.onload = () => {
          const g = cv.getContext("2d");
          g.imageSmoothingEnabled = false;
          g.drawImage(img, 0, 0, 40, 40);
        };
        img.src = r.faceUrl;
        thumbBtn.append(cv, h("span", { class: "tb-sth-ov", html: icon("refresh") }));
      } else {
        thumbBtn.appendChild(h("span", { html: icon("upload") }).firstElementChild);
      }

      // 玩家名 / 备注输入框
      const pnInput = h("input", {
        type: "text",
        class: "tb-pn",
        value: r.player,
        maxlength: "32",
        placeholder: st.mode === "player" ? "玩家名（区分大小写）" : "备注（选填）",
        "aria-label": st.mode === "player" ? `第 ${i + 1} 行玩家名` : `第 ${i + 1} 行备注`,
        spellcheck: "false",
        autocomplete: "off",
      });
      pnInput.addEventListener("input", () => {
        r.player = pnInput.value;
        r.keep = false;
        r.skip = false;
        pnInput.classList.remove("is-bad");
        dirty();
        schedulePreview(180);
      });

      // 文件元数据行
      let fmEl;
      if (r.fileErr) {
        fmEl = h("div", {
          class: "tb-fm is-bad",
          "data-tip": "皮肤尺寸必须是 64×64 或旧版 64×32，且不超过 2 MB",
          text: `${r.fileName || "图片"} · ${r.fileErr}`,
        });
      } else if (r.file) {
        fmEl = h("div", { class: "tb-fm" },
          `${r.fileName} · ${r.w}×${r.h}`,
          r.legacy ? h("span", { class: "tb-fm-lg", "data-tip": "旧版 64×32 贴图：打包时将按客户端规则镜像扩展为 64×64", text: " · 自动扩展为 64×64" }) : null,
        );
      } else {
        fmEl = h("div", { class: "tb-fm", text: "未选择皮肤 PNG" });
      }

      const slotWrap = h("span", { class: "tb-slotw" });
      renderSlotArea(slotWrap, r, i);

      const delBtn = h("button", {
        type: "button",
        class: "tb-del",
        "aria-label": `移除第 ${i + 1} 行`,
        "data-tip": st.rows.length > 1 ? "移除该行" : "至少保留一行",
        disabled: st.rows.length <= 1,
        html: icon("x"),
        onclick: () => {
          if (st.rows.length <= 1) return;
          st.rows.splice(i, 1);
          dirty();
          renderRows();
          schedulePreview(0);
        },
      });

      return h("div", {
        class: "tb-srow" + (r.skip ? " is-skip" : ""),
        "data-idx": String(i),
        "data-row": String(r.id),
      }, thumbBtn, h("div", { class: "tb-stx" }, pnInput, fmEl), slotWrap, delBtn);
    }));

    if (vsRows) vsRows.paint();
    syncDescTip();
    syncNextBtn();
  }

  function patchRowSlots() {
    rowsEl.querySelectorAll(".tb-srow").forEach((rowEl, i) => {
      const r = st.rows[i];
      if (!r) return;
      rowEl.classList.toggle("is-skip", !!r.skip);
      const wrap = rowEl.querySelector(".tb-slotw");
      if (wrap) renderSlotArea(wrap, r, i);
    });
    renderMcMeta();
    syncNextBtn();
  }

  function renderStrip() {
    stripEl.replaceChildren();
    if (st.result) {
      const r = st.result;
      const facts = `${fmtBytes(r.size)} · ${r.textureCount} 张贴图 · pack_format ${r.packFormat}${r.savedPath ? " · 已保存至文件夹" : ""}`;
      const resBox = h("div", { class: "tb-res" },
        h("span", { class: "tb-res-ok", html: icon("check") }),
        h("span", { class: "tb-res-fn", "data-tip": r.fileName + (r.savedPath ? `\n已保存至 ${r.savedPath}` : ""), text: r.fileName }),
        h("span", { class: "tb-res-facts", text: facts }),
        h("span", { class: "tb-sp" }),
        h("span", { class: "tb-res-hk", "data-tip": "用于填写服务器 server.properties 中的 resource-pack-sha1 项", text: "resource-pack-sha1" }),
        h("span", { class: "tb-res-hv", "data-tip": r.sha1, text: r.sha1 }),
        createCopyButton({ text: r.sha1, label: "复制 resource-pack-sha1", tip: "复制 resource-pack-sha1" }),
      );
      stripEl.append(resBox, h("span", { class: "tb-msg", text: st.msg }));
      return;
    }

    // 未生成态：本机文件夹选择框。只能靠选文件夹的框，Linux 上弹不出，整个框不出，只用浏览器下载（作者 12-16 定）
    if (env.isLinux) {
      stripEl.append(h("span", { class: "tb-sp" }), h("span", { class: "tb-msg", text: st.msg }));
      return;
    }
    let pathBox;
    if (!st.local) {
      pathBox = h("div", {
        class: "tb-pathf is-off",
        "data-tip": "在浏览器中远程访问时仅支持下载；在本机运行 MineDeck 时可直接保存至文件夹",
      },
        h("span", { html: icon("folder") }).firstElementChild,
        h("span", { class: "tb-pathf-ph", text: "同时保存至本机文件夹（选填）" }),
      );
    } else {
      const clearBtn = st.destDir
        ? h("button", {
            type: "button",
            class: "tb-ib",
            "aria-label": "清除保存路径",
            "data-tip": "清除保存路径",
            html: icon("x"),
            onclick: e => {
              e.stopPropagation();
              st.destDir = "";
              renderStrip();
            },
          })
        : null;
      pathBox = h("button", {
        type: "button",
        class: "tb-pathf",
        "data-tip": st.destDir ? "生成后将同时保存副本至该文件夹；点击更换文件夹" : "留空则仅提供浏览器下载；选择文件夹后，生成时将同步保存副本",
        onclick: async () => {
          try {
            const res = await ctx.api.post("/api/pickdir");
            if (res && res.path) {
              st.destDir = res.path;
              renderStrip();
            }
          } catch (e) {
            if (!isLeft(e)) toastErr("无法打开文件夹选择窗口", e);
          }
        },
      },
        h("span", { html: icon("folder") }).firstElementChild,
        st.destDir
          ? h("span", { class: "tb-pathf-val", text: st.destDir })
          : h("span", { class: "tb-pathf-ph", text: "同时保存至本机文件夹（选填）" }),
        clearBtn,
      );
    }

    stripEl.append(pathBox, h("span", { class: "tb-sp" }), h("span", { class: "tb-msg", text: st.msg }));
  }

  function validateHold() {
    if (st.building || st.result) return { why: "", target: null, rowIdx: -1 };
    if (st.previewErr) return { why: st.previewErr, target: mcInput, rowIdx: -1 };
    const active = st.rows.map((r, i) => [r, i]).filter(([r]) => !r.skip);
    if (!active.length) return { why: "请至少添加一张皮肤", target: rowsEl, rowIdx: -1 };
    if (st.preview && st.preview.conflicts && st.preview.conflicts.length) {
      const c = st.preview.conflicts[0];
      const mapped = (c.entries || []).map(pIdx => st.previewOrigIdx[pIdx]).filter(x => x !== undefined);
      const first = mapped[0] ?? 0;
      const who = mapped.map(idx => (st.rows[idx] && st.rows[idx].player.trim()) || `第 ${idx + 1} 行`).join("、");
      return {
        why: `${who} 命中同一默认皮肤槽位，请先选择保留项`,
        target: () => rowElAt(first)?.querySelector(".tb-slot"),
        rowIdx: first,
      };
    }
    const badFile = active.find(([r]) => !!r.fileErr);
    if (badFile) {
      const idx = badFile[1];
      return { why: `第 ${idx + 1} 行的 PNG 文件无效`, target: () => rowElAt(idx)?.querySelector(".tb-sth"), rowIdx: idx };
    }
    if (st.mode === "player") {
      const noName = active.find(([r]) => !r.player.trim());
      if (noName) {
        const idx = noName[1];
        return { why: `第 ${idx + 1} 行未填写玩家名`, target: () => rowElAt(idx)?.querySelector(".tb-pn"), rowIdx: idx };
      }
    }
    const noFile = active.find(([r]) => !r.file);
    if (noFile) {
      const idx = noFile[1];
      return { why: `第 ${idx + 1} 行未选择皮肤 PNG`, target: () => rowElAt(idx)?.querySelector(".tb-sth"), rowIdx: idx };
    }
    return { why: "", target: null, rowIdx: -1 };
  }

  function syncNextBtn() {
    nextBtn.replaceChildren();
    if (st.building) {
      nextBtn.appendChild(h("span", { class: "wbtn-lbl" },
        h("span", { html: icon("spinner", "tb-spin") }).firstElementChild,
        "生成中",
      ));
      setHold(nextBtn, "");
      nextBtn.disabled = true;
      return;
    }
    nextBtn.disabled = false;
    if (st.result) {
      nextBtn.appendChild(h("span", { class: "wbtn-lbl" },
        h("span", { html: icon("download") }).firstElementChild,
        "下载皮肤包",
      ));
      setHold(nextBtn, "");
      nextBtn.dataset.tip = st.result.notice || "需由每位玩家将资源包放入各自客户端的 resourcepacks 文件夹并启用后生效；已设置正版皮肤的在线账号不会被默认皮肤覆盖。";
      return;
    }
    nextBtn.appendChild(h("span", { class: "wbtn-lbl", text: "生成皮肤包" }));
    const v = validateHold();
    if (v.why) {
      setHold(nextBtn, v.why, {
        target: v.target,
        onHold: ({ why }) => {
          if (v.rowIdx >= 0) rowElAt(v.rowIdx)?.scrollIntoView({ block: "nearest" });
          setMsg(why);
        },
      });
    } else {
      setHold(nextBtn, "");
    }
  }

  // ---- 后端预演 ----
  async function runPreview() {
    const seq = ++pvSeq;
    const mcTuple = parseMC(st.mc);
    if (!mcTuple) {
      st.preview = null;
      st.previewOrigIdx = [];
      st.previewErr = "无法识别该 Minecraft 版本格式，请输入类似 1.20.1 或 1.21.4 的版本号";
      patchRowSlots();
      return;
    }
    if (cmpTuple(mcTuple, [1, 8, 0]) < 0) {
      st.preview = null;
      st.previewOrigIdx = [];
      st.previewErr = "不支持 1.8 以下版本";
      patchRowSlots();
      return;
    }
    const { entries, origIdx } = buildPreviewPayload();
    try {
      const res = await ctx.api.post("/api/toolbox/skin-pack/preview", {
        mc: st.mc.trim() || "1.21.4",
        mode: st.mode,
        entries,
      });
      if (seq !== pvSeq) return;
      st.preview = res;
      st.previewOrigIdx = origIdx;
      st.previewErr = "";
      patchRowSlots();
    } catch (e) {
      if (isLeft(e) || seq !== pvSeq) return;
      st.preview = null;
      st.previewOrigIdx = [];
      st.previewErr = (e && e.raw) || (e && e.message) || "无法预演皮肤槽位";
      patchRowSlots();
    }
  }

  function schedulePreview(delay = 0) {
    clearTimeout(pvTimer);
    if (delay <= 0) ctx.run(runPreview);
    else pvTimer = setTimeout(() => ctx.run(runPreview), delay);
  }

  // ---- 处理图片文件 ----
  async function applyFileToRow(rowIdx, file) {
    const r = st.rows[rowIdx];
    if (!r || !file) return;
    r.fileName = file.name;
    const check = await inspectSkinPNG(file);
    if (!st.rows.includes(r)) return;
    if (check.err) {
      r.file = null;
      r.w = 0;
      r.h = 0;
      r.legacy = false;
      r.faceUrl = "";
      r.fileErr = check.err;
    } else {
      r.file = file;
      r.w = check.w;
      r.h = check.h;
      r.legacy = check.legacy;
      r.faceUrl = check.faceUrl;
      r.fileErr = "";
    }
    dirty();
    renderRows();
  }

  async function addDroppedFiles(fileList) {
    const files = [...(fileList || [])];
    if (!files.length) return;
    let added = 0;
    for (const file of files) {
      let targetIdx = st.rows.findIndex(r => !r.file && !r.fileErr);
      if (targetIdx < 0) {
        if (st.rows.length >= MAX_SKINS) {
          toast(`最多支持 ${MAX_SKINS} 张皮肤`);
          break;
        }
        const nr = makeRow("");
        st.rows.push(nr);
        targetIdx = st.rows.length - 1;
      }
      await applyFileToRow(targetIdx, file);
      added++;
    }
    if (added > 0) schedulePreview(0);
  }

  // ---- 从服务器读取玩家 ----
  async function openServerImport() {
    let list = [];
    try {
      list = (await servers.load()) || [];
    } catch (e) {
      if (!isLeft(e)) toastErr("无法获取服务器列表", e);
      return;
    }
    const candidates = list.filter(i => i.kind !== "proxy");
    if (!candidates.length) {
      toast("还没有可读取玩家的服务器");
      return;
    }
    const listBox = h("div", { class: "tb-pop-list" }, ...candidates.map(srv => h("button", {
      type: "button",
      class: "tb-prow",
      "data-srv": srv.name,
      onclick: async () => {
        closePop();
        fromSrvBtn.disabled = true;
        try {
          const pl = await ctx.api.get(`/api/instances/${encodeURIComponent(srv.name)}/players`);
          const names = [];
          const seen = new Set();
          const add = n => { const t = String(n || "").trim(); if (t && !seen.has(t)) { seen.add(t); names.push(t); } };
          (pl.online || []).forEach(add);
          (pl.whitelist || []).forEach(x => add(typeof x === "string" ? x : x && x.name));
          (pl.ops || []).forEach(x => add(typeof x === "string" ? x : x && x.name));
          if (!names.length) {
            toast(`「${srv.name}」里还没有记录到任何玩家`);
            return;
          }
          const existing = new Set(st.rows.map(r => r.player.trim()).filter(Boolean));
          let inserted = 0;
          for (const p of names) {
            if (existing.has(p)) continue;
            const empty = st.rows.find(r => !r.player.trim() && !r.file);
            if (empty) empty.player = p;
            else if (st.rows.length < MAX_SKINS) st.rows.push(makeRow(p));
            else break;
            existing.add(p);
            inserted++;
          }
          const mcChanged = !!srv.mc && st.mc.trim() !== srv.mc;
          if (mcChanged) {
            st.mc = srv.mc;
            mcInput.value = srv.mc;
            st.verNote = `已同步为「${srv.name}」的版本`;
          }
          dirty();
          renderMcMeta();
          renderRows();
          schedulePreview(0);
          const tail = mcChanged ? `，版本已同步为 ${srv.mc}` : "";
          toast(inserted ? `已从「${srv.name}」填入 ${inserted} 位玩家${tail}` : `名单里的玩家已在列表中${tail}`);
        } catch (e) {
          if (!isLeft(e)) toastErr("读取服务器玩家名单失败", e);
        } finally {
          fromSrvBtn.disabled = false;
        }
      },
    },
      h("span", { html: coreSvg(srv.core || "unknown", 32) }).firstElementChild,
      h("span", { class: "tb-prow-n", text: srv.name }),
      h("span", { class: "tb-prow-k", text: `${CORE_LABELS[srv.core] || srv.core || ""} ${srv.mc || ""}`.trim() }),
    )));
    openPop(fromSrvBtn, [h("div", { class: "tb-pop-hd", text: "选择服务器以读取玩家" }), listBox], { width: 320, align: "right" });
  }

  // ---- 生成或下载皮肤包 ----
  async function handleNextClick() {
    if (st.building) return;
    if (st.result) {
      const a = h("a", {
        href: streamURL(`/api/toolbox/skin-pack/download/${encodeURIComponent(st.result.downloadId)}`),
        download: st.result.fileName || "skin-pack.zip",
        hidden: true,
      });
      document.body.appendChild(a);
      a.click();
      a.remove();
      return;
    }

    st.building = true;
    setMsg("");
    syncNextBtn();
    try {
      const fd = new FormData();
      const entries = st.rows.map(r => ({
        player: r.player.trim(),
        model: r.model,
        slot: Number.isInteger(r.slot) ? r.slot : -1,
        keep: !!r.keep,
        skip: !!r.skip,
      }));
      fd.append("meta", JSON.stringify({
        mc: st.mc.trim() || "1.21.4",
        packName: st.packName.trim() || "朋友皮肤包",
        description: st.desc.trim(),
        mode: st.mode,
        entries,
        destDir: st.local ? st.destDir.trim() : "",
      }));
      st.rows.forEach((r, idx) => {
        if (!r.skip && r.file) {
          fd.append(`file_${idx}`, r.file, r.fileName || `skin-${idx}.png`);
        }
      });
      const res = await ctx.api.upload("/api/toolbox/skin-pack/build", fd);
      st.result = res;
      renderStrip();
      syncNextBtn();
    } catch (e) {
      if (!isLeft(e)) {
        const msg = (e && e.raw) || (e && e.message) || "生成皮肤包失败";
        setMsg(msg);
        toastErr("生成皮肤包失败", e);
      }
    } finally {
      st.building = false;
      syncNextBtn();
    }
  }

  // ---- 事件绑定 ----
  mcInput.addEventListener("input", () => {
    st.mc = mcInput.value;
    st.verNote = "";
    mcInput.classList.remove("is-bad");
    dirty();
    renderMcMeta();
    schedulePreview(180);
  });
  nameInput.addEventListener("input", () => {
    st.packName = nameInput.value;
    dirty();
    syncDescTip();
  });
  descInput.addEventListener("input", () => {
    st.desc = descInput.value;
    dirty();
  });

  fromSrvBtn.addEventListener("click", () => ctx.run(openServerImport));
  addRowBtn.addEventListener("click", () => {
    if (st.rows.length >= MAX_SKINS) return;
    st.rows.push(makeRow(""));
    dirty();
    renderRows();
    schedulePreview(0);
    const lastInp = rowsEl.lastElementChild?.querySelector(".tb-pn");
    if (lastInp) lastInp.focus({ preventScroll: true });
  });

  singlePicker.addEventListener("change", () => {
    const f = singlePicker.files && singlePicker.files[0];
    if (f && pickRowIdx >= 0) ctx.run(() => applyFileToRow(pickRowIdx, f));
  });
  multiPicker.addEventListener("change", () => {
    if (multiPicker.files && multiPicker.files.length) ctx.run(() => addDroppedFiles(multiPicker.files));
  });

  dropEl.addEventListener("click", () => {
    if (st.rows.length >= MAX_SKINS) return;
    multiPicker.value = "";
    multiPicker.click();
  });
  dropEl.addEventListener("dragover", e => {
    if (st.rows.length >= MAX_SKINS) return;
    e.preventDefault();
    dropEl.classList.add("is-drag");
  });
  dropEl.addEventListener("dragleave", () => dropEl.classList.remove("is-drag"));
  dropEl.addEventListener("drop", e => {
    e.preventDefault();
    dropEl.classList.remove("is-drag");
    if (st.rows.length >= MAX_SKINS) return;
    if (e.dataTransfer && e.dataTransfer.files && e.dataTransfer.files.length) {
      ctx.run(() => addDroppedFiles(e.dataTransfer.files));
    }
  });

  nextBtn.addEventListener("click", () => ctx.run(handleNextClick));

  ctx.sub(appInfo, info => {
    if (!info) return;
    const nextLocal = info.local !== false;
    if (nextLocal !== st.local) {
      st.local = nextLocal;
      renderStrip();
    }
  });

  renderMcMeta();
  renderRows();
  renderStrip();
  schedulePreview(0);

  return () => {
    clearTimeout(pvTimer);
    closePop();
    modeSeg.destroy();
    if (vsRows) { vsRows.destroy(); vsRows = null; }
  };
}
