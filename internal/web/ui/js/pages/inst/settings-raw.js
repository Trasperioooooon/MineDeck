// 服务器详情页 →「设置 → 全部配置」（B4-22，对应 design-system/redesign/detail-settings-raw.js）。
// 展示 server.properties 全量键值对：布尔项用 true|false 胶囊分段、枚举项按版本提供下拉（含异常值警告态）、
// 其余项为行内等宽输入；支持归一化实时搜索与 Esc 清空、保存条与运行态重启提示、离开前未保存拦截。

import { isLeft } from "../../core/api.js";
import { h } from "../../core/dom.js";
import { confirm } from "../../kit/confirm.js";
import { createField } from "../../kit/field.js";
import { closeMenu, openMenu } from "../../kit/menu.js";
import { createSavebar } from "../../kit/savebar.js";
import { attachVScroll } from "../../kit/scroll.js";
import { createSeg } from "../../kit/seg.js";
import { errorState, skeletonRows } from "../../kit/states.js";
import { hideTip, setTip } from "../../kit/tip.js";
import { toast, toastErr } from "../../kit/toast.js";
import { icon } from "../../lib/icons.js";
import { defOf, optsOf, PROPS_CATALOG } from "../../lib/props-catalog.js";

export const styles = ["pages/inst-settings.css"];

const CATALOG_BY_KEY = new Map(PROPS_CATALOG.map(p => [p.key, p]));
const skey = s => String(s || "").toLowerCase().replace(/[\s\-_.]+/g, "");
const isBoolMeta = m => !!m && (m.type === "bool" || m.type === "gamerule-bool");

export function mount(ctx, shell) {
  let inst = shell.getInst();
  let loaded = false;
  let keys = [];
  let base = {};
  let cur = {};
  let searchQ = "";
  let pendingRestart = false;
  let restarting = false;

  let root = null;
  let countEl = null;
  let boxEl = null;
  let listEl = null;
  let vscroll = null;
  let searchField = null;
  let savebar = null;
  const rows = new Map();
  const destroyables = [];

  const isRunningOrStarting = () => !!inst && inst.status !== "stopped";
  const isLive = () => !!inst && inst.status === "running";

  function dirtyKeys() {
    if (!loaded) return [];
    return keys.filter(k => cur[k] !== base[k]);
  }

  function countText(visible) {
    if (!keys.length) return "";
    return skey(searchQ) ? `找到 ${visible} 项` : `共 ${keys.length} 项`;
  }

  async function doRestart() {
    if (restarting || !inst) return;
    const online = Math.floor(Number(inst.onlineCount) || 0);
    if (online > 0) {
      const ch = await ctx.wait(confirm({
        icon: "refresh",
        danger: true,
        title: `重启「${inst.name}」？`,
        body: `当前有 ${online} 名玩家在线，重启将断开其连接。`,
        okText: "立即重启",
        cancelText: "取消",
      }));
      if (ch !== "ok") return;
    }
    restarting = true;
    paintSaveNote();
    try {
      await ctx.api.post(`/api/instances/${encodeURIComponent(inst.name)}/restart`);
      pendingRestart = false;
      toast("已发起重启");
      shell.refreshNoWait();
    } catch (e) {
      if (isLeft(e)) throw e;
      toastErr("重启服务器失败", e);
    } finally {
      restarting = false;
      paintSaveNote();
    }
  }

  function paintSaveNote() {
    if (!savebar) return;
    if (pendingRestart && isLive()) {
      const btn = h("button", {
        type: "button",
        class: "k-btn st-sbar-re",
        disabled: restarting || undefined,
      },
        h("span", { html: icon(restarting ? "spinner" : "refresh", restarting ? "k-spin" : "") }).firstElementChild,
        h("span", { text: restarting ? "正在重启" : "立即重启" }),
      );
      btn.addEventListener("click", () => ctx.run(doRestart));
      savebar.setNote([
        h("span", { html: icon("warn") }).firstElementChild,
        h("span", { text: "已保存，重启服务器后生效" }),
        btn,
      ], restarting ? "pending-busy" : "pending");
      return;
    }
    if (isRunningOrStarting() && dirtyKeys().length > 0) {
      savebar.setNote("保存后需重启生效", "live");
      return;
    }
    savebar.setNote("", "none");
  }

  function setRowValue(k, val) {
    cur[k] = val;
    const rec = rows.get(k);
    if (rec && rec.rowEl) rec.rowEl.classList.toggle("is-mod", cur[k] !== base[k]);
    if (savebar) savebar.update();
    paintSaveNote();
  }

  function applySearch() {
    if (!listEl || !boxEl || !keys.length) return;
    const q = skey(searchQ);
    let visible = 0;
    for (const rec of rows.values()) {
      const hit = !q || skey(rec.search).includes(q);
      rec.rowEl.hidden = !hit;
      if (hit) {
        visible++;
        if (rec.seg) rec.seg.place(false);
      }
    }
    if (countEl) countEl.textContent = countText(visible);
    boxEl.classList.toggle("is-none", visible === 0);
    if (vscroll) vscroll.paint();
  }

  async function saveProps() {
    const dirty = dirtyKeys();
    if (!dirty.length) return true;
    const pairs = dirty.map(k => ({ key: k, value: cur[k] }));
    try {
      await ctx.api.put(`/api/instances/${encodeURIComponent(inst.name)}/properties`, { pairs });
      for (const { key: k, value } of pairs) {
        base[k] = value; // 存上的是发出去的那个值；途中这一项又改了的，仍算没保存
        const rec = rows.get(k);
        if (rec && rec.rowEl) rec.rowEl.classList.toggle("is-mod", cur[k] !== base[k]);
      }
      if (isLive()) pendingRestart = true;
      paintSaveNote();
      toast("已保存 server.properties");
      shell.refreshNoWait();
      return true;
    } catch (e) {
      if (isLeft(e)) throw e;
      toastErr("保存 server.properties 失败", e);
      return false;
    }
  }

  function discardProps() {
    for (const k of dirtyKeys()) {
      cur[k] = base[k];
      const rec = rows.get(k);
      if (rec && rec.sync) rec.sync(cur[k]);
      if (rec && rec.rowEl) rec.rowEl.classList.remove("is-mod");
    }
    if (savebar) savebar.update();
    paintSaveNote();
  }

  function buildRow(k) {
    const mc = (inst && inst.mc) || "";
    const m = CATALOG_BY_KEY.get(k) || null;
    const val = cur[k];
    const ctlAria = m ? `${k}（${m.label}）` : k;
    const tip = m ? `${m.desc}\n默认：${defOf(m, mc) === "" ? "空" : defOf(m, mc)}` : "";

    let ctlNode = null;
    let syncFn = () => {};
    let segRef = null;

    if (isBoolMeta(m)) {
      const lower = String(val).toLowerCase();
      const odd = lower !== "true" && lower !== "false";
      const seg = createSeg({
        label: ctlAria,
        size: "pill",
        value: odd ? "" : lower,
        options: [["true", "true"], ["false", "false"]],
        onChange: v => {
          wrap.classList.remove("is-odd");
          setTip(wrap, "");
          setRowValue(k, v);
        },
      });
      segRef = seg;
      destroyables.push(seg);
      const wrap = h("div", {
        class: "rw-seg-wrap" + (odd ? " is-odd" : ""),
        "data-tip": odd ? `文件中当前值为「${val}」，服务端将按 false 处理` : undefined,
      }, seg.el);
      ctlNode = wrap;
      syncFn = v => {
        const lv = String(v).toLowerCase();
        const isOdd = lv !== "true" && lv !== "false";
        wrap.classList.toggle("is-odd", isOdd);
        setTip(wrap, isOdd ? `文件中当前值为「${v}」，服务端将按 false 处理` : "");
        seg.setValue(isOdd ? "" : lv, { animate: true, silent: true });
      };
    } else if (m && m.type === "sel") {
      const opts = optsOf(m, mc);
      const optValues = opts.map(o => o[0]);
      const sv = h("span", { class: "rw-sv" });
      const btn = h("button", {
        type: "button",
        class: "rw-sel",
        "aria-haspopup": "menu",
        "aria-expanded": "false",
        "aria-label": ctlAria,
      }, sv, h("span", { html: icon("chevronDown") }).firstElementChild);

      const paintSel = v => {
        const isOdd = !optValues.includes(v);
        btn.classList.toggle("is-odd", isOdd);
        setTip(btn, isOdd ? `文件中当前值为「${v}」，不在可选范围内` : "");
        if (v === "") {
          sv.replaceChildren(h("span", { class: "is-ph", text: "空" }));
        } else {
          sv.textContent = v;
        }
      };
      paintSel(val);

      btn.addEventListener("click", () => {
        openMenu(btn, opts.map(([ov, ol]) => ({
          label: ov,
          sub: ol,
          value: ov,
          mono: true,
          checked: ov === cur[k],
        })), {
          align: "left",
          minWidth: 200,
          onSelect: it => {
            if (it.value === cur[k]) return;
            paintSel(it.value);
            setRowValue(k, it.value);
          },
        });
      });

      ctlNode = h("div", { class: "rw-sel-wrap" }, btn);
      syncFn = v => paintSel(v);
    } else if (k === "motd") {
      // 二.11：motd 保留两行换行（遵循 B4-17 两行规则），避免单行 input 剥离换行符
      const normMotd = raw => String(raw ?? "").replace(/\r\n?/g, "\n");
      const ta = h("textarea", {
        class: "rw-v is-motd",
        rows: "2",
        wrap: "off",
        placeholder: "空",
        autocomplete: "off",
        spellcheck: "false",
        "aria-label": ctlAria,
      });
      ta.value = normMotd(val);
      ta.addEventListener("input", () => {
        let next = normMotd(ta.value);
        if (next.split("\n").length > 2) {
          const pos = ta.selectionStart ?? next.length;
          next = next.split("\n").slice(0, 2).join("\n");
          ta.value = next;
          ta.setSelectionRange(Math.min(pos, next.length), Math.min(pos, next.length));
        } else if (next !== ta.value) {
          ta.value = next;
        }
        setRowValue(k, next);
      });
      ta.addEventListener("keydown", e => {
        if (e.key === "Enter") {
          const rest = ta.value.slice(0, ta.selectionStart) + ta.value.slice(ta.selectionEnd);
          if (rest.includes("\n")) e.preventDefault();
        }
      });
      ctlNode = ta;
      syncFn = v => {
        const next = normMotd(v);
        if (ta.value !== next) ta.value = next;
      };
    } else {
      const inp = h("input", {
        type: "text",
        class: "rw-v",
        value: val,
        placeholder: "空",
        autocomplete: "off",
        spellcheck: "false",
        "aria-label": ctlAria,
      });
      inp.addEventListener("input", () => setRowValue(k, inp.value));
      inp.addEventListener("keydown", e => {
        if (e.key === "Enter") {
          e.preventDefault();
          inp.blur();
        }
      });
      ctlNode = inp;
      syncFn = v => {
        if (inp.value !== v) inp.value = v;
      };
    }

    const keyEl = h("span", { class: "rw-k", text: k });
    const rowEl = h("div", {
      class: "rw-row" + (k === "motd" ? " is-motd-row" : "") + (cur[k] !== base[k] ? " is-mod" : ""),
      "data-k": k,
    },
      keyEl,
      h("span", { class: "rw-cn", "data-tip": tip || undefined, text: m ? m.label : "" }),
      ctlNode,
      h("span", { class: "st-dot", "data-tip": "未保存" }),
    );
    rows.set(k, {
      rowEl,
      keyEl,
      search: `${k} ${m ? m.label : ""}`,
      sync: syncFn,
      seg: segRef,
    });
    return rowEl;
  }

  function fitKeys() {
    for (const rec of rows.values()) {
      const el = rec.keyEl;
      if (el) setTip(el, el.scrollWidth > el.clientWidth + 1 ? el.textContent : "");
    }
  }

  function renderPage() {
    rows.clear();
    for (const d of destroyables.splice(0)) {
      if (d && typeof d.destroy === "function") d.destroy();
    }

    countEl = h("span", { class: "rw-c", text: countText(keys.length) });
    searchField = createField({
      variant: "search",
      placeholder: "搜索配置项",
      value: searchQ,
      disabled: keys.length === 0,
      debounce: 150,
      onInput: v => {
        searchQ = v;
        applySearch();
      },
      onClear: () => {
        searchQ = "";
        applySearch();
      },
    });
    searchField.el.classList.add("rw-search");
    setTip(searchField.el, "键名或中文名，如 rcon、视距；Esc 清空");
    searchField.input.addEventListener("keydown", e => {
      if (e.isComposing || e.keyCode === 229) return; // 输入法正在组字：Esc 是取消候选字，不是清空搜索框
      if (e.key === "Escape" && searchField.value) {
        e.preventDefault();
        e.stopPropagation();
        searchField.setValue("", { silent: true });
        searchQ = "";
        applySearch();
      }
    });

    const tb = h("div", { class: "rw-tb" },
      h("span", { class: "rw-f", text: "server.properties" }),
      countEl,
      h("span", { class: "st-sp" }),
      searchField.el,
    );

    listEl = h("div", { class: "rw-list" }, ...keys.map(buildRow));
    const scrollWrap = h("div", { class: "rw-scroll" }, listEl);
    boxEl = h("section", { class: "rw-box", "aria-label": "server.properties 的全部键值" },
      scrollWrap,
      h("div", { class: "rw-none", text: "没有匹配的配置项" }),
      keys.length === 0
        ? h("div", {
          class: "rw-empty",
          "data-tip": "首次启动服务器后，服务端会自动生成全部配置项",
          text: "配置文件尚未生成",
        })
        : null,
    );

    savebar = createSavebar({
      ctx,
      dirty: () => dirtyKeys().length,
      save: saveProps,
      discard: discardProps,
      cleanTip: keys.length ? "暂无未保存的修改" : "配置文件尚未生成",
    });

    root = h("div", { class: "rw" }, tb, boxEl, savebar.el);
    ctx.el.replaceChildren(root);

    vscroll = attachVScroll({ wrap: scrollWrap, list: listEl });
    listEl.addEventListener("scroll", () => closeMenu(), { passive: true });
    requestAnimationFrame(() => {
      if (root && root.isConnected) {
        fitKeys();
        for (const rec of rows.values()) {
          if (rec.seg) rec.seg.place(false);
        }
        vscroll.paint();
      }
    });
    if (document.fonts && document.fonts.ready) {
      document.fonts.ready.then(() => {
        if (!root || !root.isConnected) return;
        fitKeys();
        for (const rec of rows.values()) {
          if (rec.seg) rec.seg.place(false);
        }
      });
    }

    paintSaveNote();
    savebar.update();
  }

  function renderLoading() {
    ctx.el.replaceChildren(h("div", { class: "st-state" }, skeletonRows({ count: 6, widths: [72, 56, 68, 48, 64, 52] })));
  }

  function renderError(err) {
    const node = errorState("无法加载全部配置", err, { onRetry: () => ctx.run(load) });
    if (node) ctx.el.replaceChildren(h("div", { class: "st-state" }, node));
  }

  async function load() {
    renderLoading();
    try {
      const data = await ctx.api.get(`/api/instances/${encodeURIComponent(inst.name)}/properties`);
      const pairs = Array.isArray(data.pairs) ? data.pairs : [];
      base = {};
      cur = {};
      for (const kv of pairs) {
        const k = String(kv.key || "").trim();
        if (!k) continue;
        const v = String(kv.value ?? "");
        base[k] = v;
        cur[k] = v;
      }
      keys = Object.keys(base).sort((a, b) => a.localeCompare(b, "en"));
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
      const prevStatus = inst && inst.status;
      inst = nextInst;
      if (!loaded) return;
      if (prevStatus !== (inst && inst.status)) {
        if (!isLive()) pendingRestart = false;
        paintSaveNote();
      }
    },
    destroy() {
      closeMenu({ instant: true });
      hideTip();
      if (vscroll) { vscroll.destroy(); vscroll = null; }
      if (savebar) { savebar.destroy(); savebar = null; }
      for (const d of destroyables.splice(0)) {
        if (d && typeof d.destroy === "function") d.destroy();
      }
    },
  };
}
