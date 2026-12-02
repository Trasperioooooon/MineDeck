// 四条导入流程入口分发（#/import/:kind）与共用小工具（格式化、上传进度条、Java 列表、文件拖放）。
// kind: "modpack"（默认）| "map" | "transfer" | "adopt"

import { isLeft } from "../../core/api.js";
import { h } from "../../core/dom.js";
import { icon } from "../../lib/icons.js";
import { attachVScroll } from "../../kit/scroll.js";
import { setTip, showTip } from "../../kit/tip.js";
import { styles as memStyles } from "../../parts/mem-grid.js";
import { styles as cartStyles } from "../../parts/mod-cart.js";
import { styles as netStyles } from "../../parts/net-panel.js";
import { mountAdopt } from "./adopt.js";
import { mountMap } from "./map.js";
import { mountModpack } from "./modpack.js";
import { mountTransfer } from "./transfer.js";

export const styles = ["pages/new.css", "pages/import.css", ...memStyles, ...cartStyles, ...netStyles];

const FLOWS = {
  modpack: mountModpack,
  map: mountMap,
  transfer: mountTransfer,
  adopt: mountAdopt,
};

const normKind = raw => {
  const k = String(raw || "modpack").toLowerCase();
  if (k === "world") return "map";
  return Object.prototype.hasOwnProperty.call(FLOWS, k) ? k : "modpack";
};

export function fmtBytes(n) {
  let v = Number(n) || 0;
  if (v <= 0) return "0 B";
  const u = ["B", "KB", "MB", "GB"];
  let i = 0;
  while (v >= 1024 && i < u.length - 1) { v /= 1024; i++; }
  return v.toFixed(i ? 1 : 0) + " " + u[i];
}

export function fmtRelTime(ts) {
  const n = Number(ts) || 0;
  if (!(n > 0)) return "未知";
  const diff = Math.max(0, Date.now() - n);
  const min = Math.floor(diff / 60000);
  if (min < 2) return "刚刚";
  if (min < 60) return `${min} 分钟前`;
  const hr = Math.floor(min / 60);
  if (hr < 24) return `${hr} 小时前`;
  const day = Math.floor(hr / 24);
  if (day < 30) return `${day} 天前`;
  const d = new Date(n);
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}-${String(d.getDate()).padStart(2, "0")}`;
}

export function validPortNum(raw) {
  const s = String(raw ?? "").trim();
  if (!/^\d+$/.test(s)) return 0;
  const n = Number(s);
  return n >= 1 && n <= 65535 ? n : 0;
}

export function joinPath(base, name) {
  const b = String(base || "MineDeck\\servers").replace(/[\\/]+$/, "");
  const sep = b.includes("/") && !b.includes("\\") ? "/" : "\\";
  const clean = String(name || "").trim().replace(/[<>:"/\\|?*\x00-\x1f]/g, "") || "new-server";
  return `${b}${sep}${clean}`;
}

export function readFrpsFromInfo(info) {
  const cfg = info && info.config;
  if (cfg && cfg.frpsAddr) {
    return { addr: cfg.frpsAddr, port: Number(cfg.frpsPort) || 7000, tokenSet: !!cfg.frpsTokenSet };
  }
  return null;
}

export function memInfoFromApp(info) {
  const ramMb = Number(info?.ramMb) || 0;
  if (!(ramMb > 0)) return { ramMb: 0, availMb: 0, capMb: 0, availUnknown: true };
  const availMb = Number(info?.availRamMb ?? info?.availMb) || 0;
  const capMb = availMb >= 512 ? Math.floor(availMb / 512) * 512 : 0;
  return { ramMb, availMb, capMb, availUnknown: !(availMb > 0) };
}

/** 绑定压缩包文件拖放（A4：仅用于归档文件，绝不用于文件夹）。 */
export function bindArchiveDrop(zoneEl, onFile) {
  let depth = 0;
  zoneEl.addEventListener("dragenter", e => {
    e.preventDefault();
    depth++;
    zoneEl.classList.add("is-over");
  });
  zoneEl.addEventListener("dragover", e => {
    e.preventDefault();
    if (e.dataTransfer) e.dataTransfer.dropEffect = "copy";
  });
  zoneEl.addEventListener("dragleave", () => {
    depth = Math.max(0, depth - 1);
    if (depth === 0) zoneEl.classList.remove("is-over");
  });
  zoneEl.addEventListener("drop", e => {
    e.preventDefault();
    depth = 0;
    zoneEl.classList.remove("is-over");
    const file = e.dataTransfer?.files?.[0];
    if (file && typeof onFile === "function") onFile(file);
  });
}

/** 30 格上传进度条 DOM 控制器。 */
export function createUploadProgress(fileName, onCancel) {
  const cells = Array.from({ length: 30 }, () => h("i"));
  const subEl = h("div", { class: "imp-dzs", text: "正在上传…" });
  const barEl = h("div", { class: "imp-upbar" }, ...cells);
  const cancelBtn = onCancel
    ? h("button", {
        type: "button",
        class: "k-btn-ico",
        "aria-label": "取消上传",
        "data-tip": "取消上传",
        html: icon("x"),
        onclick: e => { e.stopPropagation(); onCancel(); },
      })
    : null;
  const el = h("div", { class: "imp-dzc" },
    h("span", { class: "imp-dzi", html: icon("spinner", "k-spin") }),
    h("b", { class: "imp-dzt is-mono", text: fileName }),
    h("div", { class: "imp-upr" }, barEl, cancelBtn),
    subEl,
  );
  return {
    el,
    setProgress(loaded, total) {
      if (total > 0) {
        const pct = Math.min(100, Math.round((loaded / total) * 100));
        const lit = Math.floor((pct / 100) * 30);
        cells.forEach((c, i) => c.classList.toggle("is-on", i < lit));
        subEl.textContent = loaded >= total
          ? "上传完成，正在识别…"
          : `已上传 ${fmtBytes(loaded)} / ${fmtBytes(total)}（${pct}%）`;
      } else {
        subEl.textContent = `已上传 ${fmtBytes(loaded)}…`;
      }
    },
    setScanning() {
      cells.forEach(c => c.classList.add("is-on"));
      subEl.textContent = "正在识别文件…";
    },
  };
}

/**
 * 交接包与接管本地服第二步共用的 Java 运行时选择器（读 GET /api/javas）。
 * opts: { api, defaultLabel, valueMajor, valuePath, allowPath?, onChange({ javaMajor, javaPath }) }
 */
export function createJavaPicker(opts = {}) {
  const allowPath = opts.allowPath !== false;
  let selMajor = Number(opts.valueMajor) || 0;
  let selPath = allowPath ? String(opts.valuePath || "") : "";
  let javas = { portable: [], scanned: [], incomplete: [] };
  let destroyed = false;

  const listEl = h("div", { class: "imp-jlist", role: "radiogroup", "aria-label": "选择 Java 运行时" });
  const wrapEl = h("div", { class: "s3-lwrap" }, listEl);
  const vscroll = attachVScroll(wrapEl);

  function render() {
    const items = [
      { key: "auto", label: opts.defaultLabel || "自动匹配", major: 0, path: "", tag: "推荐", disabled: false, tip: "" },
    ];
    const incompleteSet = new Set(
      (javas.incomplete || []).map(x => Number(typeof x === "object" ? x?.major : x) || 0).filter(Boolean),
    );
    const seenMajor = new Set();
    const addedMajor = new Set();

    for (const j of javas.portable || []) {
      const m = Number(j.major) || 0;
      if (!m) continue;
      const broken = j.check?.ok === false || !!j.incomplete || incompleteSet.has(m);
      const why = broken
        ? (j.check?.error || j.check?.reason || "该便携版 Java 不完整或已损坏，不可使用")
        : "";
      if (!allowPath && !broken && addedMajor.has(m)) continue;
      if (!broken) {
        seenMajor.add(m);
        addedMajor.add(m);
      }
      items.push({
        key: `p:${j.path || m}`,
        label: `Java ${m}（便携版）`,
        major: m,
        path: allowPath ? (j.path || "") : "",
        tag: broken ? "不可用" : "本机已有",
        disabled: broken,
        tip: why || (allowPath && j.path ? j.path : ""),
      });
    }
    for (const j of javas.scanned || []) {
      const m = Number(j.major) || 0;
      if (!m) continue;
      const broken = j.check?.ok === false;
      const why = broken
        ? (j.check?.error || j.check?.reason || "该 Java 检查未通过，不可使用")
        : "";
      if (!allowPath && !broken && addedMajor.has(m)) continue;
      if (!broken) {
        seenMajor.add(m);
        addedMajor.add(m);
      }
      items.push({
        key: `s:${j.path || m}`,
        label: j.version ? `Java ${m}（${j.version}）` : `Java ${m}`,
        major: m,
        path: allowPath ? (j.path || "") : "",
        tag: broken ? "不可用" : "本机已有",
        disabled: broken,
        tip: why || (allowPath && j.path ? j.path : ""),
      });
    }
    for (const m of [8, 11, 16, 17, 21, 25]) {
      if (!seenMajor.has(m)) {
        items.push({ key: `dl:${m}`, label: `Java ${m}`, major: m, path: "", tag: "自动下载", disabled: false, tip: "" });
      }
    }

    const nodes = items.map(it => {
      const on = !it.disabled && it.major === selMajor && (!allowPath || it.path === selPath);
      const btn = h("button", {
        type: "button",
        role: "radio",
        "aria-checked": String(on),
        "aria-disabled": it.disabled ? "true" : undefined,
        class: "imp-jrow" + (on ? " is-on" : "") + (it.disabled ? " is-dis" : ""),
        "data-java-major": String(it.major),
        onclick: () => {
          if (it.disabled) {
            showTip(btn, it.tip || "该 Java 不可用");
            return;
          }
          selMajor = it.major;
          selPath = allowPath ? it.path : "";
          render();
          if (typeof opts.onChange === "function") opts.onChange({ javaMajor: selMajor, javaPath: selPath });
        },
      },
        h("span", { text: it.label }),
        h("span", { class: "imp-jrow-tag", text: it.tag }),
      );
      if (it.tip) setTip(btn, it.tip);
      return btn;
    });
    listEl.replaceChildren(...nodes);
    vscroll.paint();
  }

  render();
  if (opts.api) {
    opts.api.get("/api/javas").then(res => {
      if (destroyed || !res) return;
      javas = res;
      render();
    }, e => { if (!isLeft(e)) { /* 保留默认选项 */ } });
  }

  return {
    el: wrapEl,
    getValue: () => ({ javaMajor: selMajor, javaPath: selPath }),
    destroy() {
      destroyed = true;
      vscroll.destroy();
    },
  };
}

export function mount(ctx) {
  let activeKind = "";
  let flowCtx = null;
  let flowInst = null;

  function loadFlow(kind, force = false) {
    const k = normKind(kind);
    if (!force && k === activeKind && flowInst) return;
    if (flowInst && typeof flowInst.unmount === "function") {
      try { flowInst.unmount(); } catch (e) { reportError(e); }
    }
    if (flowCtx) flowCtx.end();
    activeKind = k;
    flowCtx = ctx.child(ctx.el);
    flowInst = FLOWS[k](flowCtx) || null;
  }

  loadFlow(ctx.params?.kind, true);

  return {
    update(params, { again } = {}) {
      loadFlow(params?.kind, !!again);
    },
    unmount() {
      if (flowInst && typeof flowInst.unmount === "function") {
        try { flowInst.unmount(); } catch (e) { reportError(e); }
      }
      if (flowCtx) flowCtx.end();
      flowInst = null;
      flowCtx = null;
    },
  };
}
