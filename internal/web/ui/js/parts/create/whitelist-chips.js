// 底部「谁能进」访问控制条（正版验证 + 白名单与玩家芯片输入，B3-04 / A6）。
// 用于新建向导第四步、导入整合包第三步、导入地图第五步。
// 代理端（Velocity / Waterfall）整行合并为单句说明；普通服左正版验证、右白名单与玩家名芯片框。

import { h, tr } from "../../core/dom.js";
import { icon } from "../../lib/icons.js";
import { attachStrip } from "../../kit/scroll.js";
import { shake } from "../../kit/shake.js";
import { createSwitch } from "../../kit/switch.js";

const PLAYER_RE = /^[A-Za-z0-9_]{1,16}$/;

function onlineTip() {
  return tr("create.access.onlineTip", "开启后仅允许正版账号加入；关闭后允许离线账号加入，但不会使用正版 UUID，也不显示正版皮肤");
}

/**
 * 创建底部「谁能进」栏。
 * opts: {
 *   proxy?: boolean,
 *   onlineMode?: boolean,
 *   onlineModeDisabled?: boolean,
 *   onlineModeWhy?: string,
 *   whiteList?: boolean,
 *   players?: string[],
 *   onChange?({ onlineMode, whiteList, whitelistPlayers })
 * }
 */
export function createWhoBar(opts = {}) {
  let isProxy = !!opts.proxy;
  let onlineMode = !!opts.onlineMode;
  let whiteList = !!opts.whiteList;
  let players = Array.isArray(opts.players)
    ? opts.players.map(s => String(s).trim()).filter(s => PLAYER_RE.test(s))
    : [];

  const root = h("div", { class: "s3-who" });
  let strip = null;
  let onlineSw = null;
  let wlSw = null;
  let wlTile = null;
  let namesBox = null;
  let scrollEl = null;
  let inputEl = null;
  let noteEl = null;
  let noteTimer = 0;

  function emit() {
    if (typeof opts.onChange === "function") opts.onChange(getValue());
  }

  function showNote(msg, autoClear = true) {
    if (!noteEl) return;
    clearTimeout(noteTimer);
    noteEl.textContent = msg || "";
    if (msg && autoClear) {
      noteTimer = setTimeout(() => {
        if (noteEl && noteEl.textContent === msg) noteEl.textContent = "";
      }, 2800);
    }
  }

  function syncPlaceholder() {
    if (!inputEl) return;
    inputEl.placeholder = players.length ? "" : tr("create.access.placeholder", "输入玩家名，回车添加");
  }

  function makeChip(name) {
    return h("span", { class: "s3-nchip", "data-player": name },
      h("span", { text: name }),
      h("button", {
        type: "button",
        class: "s3-nx",
        "aria-label": tr("create.access.remove", "移除 {name}", { name }),
        html: icon("x"),
        onclick: e => {
          e.stopPropagation();
          players = players.filter(p => p !== name);
          renderChips();
          emit();
        },
      }),
    );
  }

  function renderChips() {
    if (!scrollEl || !inputEl) return;
    const nodes = players.map(makeChip);
    nodes.push(inputEl);
    scrollEl.replaceChildren(...nodes);
    syncPlaceholder();
    if (strip) strip.paint();
  }

  function addTokens(raw) {
    const parts = String(raw || "").split(/[\s,，;；\r\n]+/).map(s => s.trim()).filter(Boolean);
    if (!parts.length) return true;
    const bad = [];
    let added = false;
    for (const tok of parts) {
      if (!PLAYER_RE.test(tok)) {
        bad.push(tok);
        continue;
      }
      if (!players.some(p => p.toLowerCase() === tok.toLowerCase())) {
        players.push(tok);
        added = true;
      }
    }
    if (added) {
      if (namesBox) namesBox.classList.remove("is-bad");
      renderChips();
      emit();
      requestAnimationFrame(() => {
        if (scrollEl) scrollEl.scrollLeft = scrollEl.scrollWidth;
      });
    }
    if (bad.length) {
      if (namesBox) {
        namesBox.classList.add("is-bad");
        shake(namesBox);
      }
      showNote(tr("create.access.invalid", "玩家名不合法"));
      return false;
    }
    showNote("");
    return true;
  }

  function flushInput() {
    if (!inputEl) return true;
    const val = inputEl.value.trim();
    if (!val) return true;
    const ok = addTokens(val);
    if (ok) inputEl.value = "";
    return ok;
  }

  function build() {
    if (strip) { strip.destroy(); strip = null; }
    clearTimeout(noteTimer);
    onlineSw = wlSw = wlTile = namesBox = scrollEl = inputEl = noteEl = null;

    if (isProxy) {
      root.classList.add("is-proxy");
      root.replaceChildren(
        h("div", {
          class: "s3-wt is-one",
          "data-tip": "正版验证需在代理端自身配置文件中修改，白名单需在各后端子服中分别开启",
        }, "谁能进：代理端需在自身配置中设置"),
      );
      return;
    }

    root.classList.remove("is-proxy");

    onlineSw = createSwitch({
      label: tr("create.access.online", "正版验证"),
      checked: onlineMode,
      tip: opts.onlineModeDisabled && opts.onlineModeWhy ? opts.onlineModeWhy : onlineTip(),
      disabled: !!opts.onlineModeDisabled,
      reason: opts.onlineModeDisabled ? (opts.onlineModeWhy || "此项沿用压缩包中的 server.properties") : "",
      onChange: on => {
        onlineMode = on;
        emit();
      },
    });
    const onlineTile = h("div", { class: "s3-wt s3-wt-on" }, onlineSw.el);

    wlSw = createSwitch({
      label: tr("create.access.allowlist", "白名单"),
      checked: whiteList,
      tip: tr("create.access.allowlistTip", "开启后仅允许名单内的玩家加入；关闭后知晓地址的任意玩家均可加入"),
      onChange: on => {
        whiteList = on;
        wlTile.classList.toggle("is-open", whiteList);
        if (namesBox) {
          namesBox.classList.remove("is-bad");
          namesBox.inert = !whiteList;
        }
        showNote("");
        if (whiteList && inputEl) {
          requestAnimationFrame(() => inputEl.focus({ preventScroll: true }));
        }
        emit();
      },
    });

    inputEl = h("input", {
      type: "text",
      class: "s3-wlin",
      "aria-label": tr("create.access.add", "添加白名单玩家"),
      autocomplete: "off",
      spellcheck: "false",
    });
    inputEl.addEventListener("keydown", e => {
      if (e.isComposing || e.keyCode === 229) return;
      if (e.key === "Enter" || e.key === "," || e.key === "，" || e.key === " ") {
        e.preventDefault();
        flushInput();
      } else if (e.key === "Backspace" && !inputEl.value && players.length) {
        players.pop();
        renderChips();
        emit();
      }
    });
    inputEl.addEventListener("paste", e => {
      const text = e.clipboardData?.getData("text");
      if (text && /[\s,，;；\r\n]/.test(text)) {
        e.preventDefault();
        addTokens(text);
      }
    });
    inputEl.addEventListener("blur", () => {
      flushInput();
    });
    inputEl.addEventListener("input", () => {
      if (namesBox) namesBox.classList.remove("is-bad");
    });

    scrollEl = h("div", { class: "s3-wscroll" });
    namesBox = h("div", {
      class: "s3-wnames",
      onclick: () => { if (whiteList && inputEl) inputEl.focus({ preventScroll: true }); },
    }, scrollEl);
    namesBox.inert = !whiteList; // 白名单关着时名单框是透明的（new.css），里面的输入框不该还能被 Tab 到
    strip = attachStrip(namesBox, scrollEl, { edgeScroll: true });

    noteEl = h("span", { class: "s3-wlnote", role: "alert" });
    wlTile = h("div", { class: "s3-wt s3-wt-wl" + (whiteList ? " is-open" : "") },
      wlSw.el,
      namesBox,
      noteEl,
    );

    renderChips();
    root.replaceChildren(onlineTile, wlTile);
  }

  function getValue() {
    if (isProxy) {
      return { onlineMode: false, whiteList: false, whitelistPlayers: [] };
    }
    return {
      onlineMode,
      whiteList,
      whitelistPlayers: whiteList ? players.slice() : [],
    };
  }

  function validate() {
    if (isProxy || !whiteList) return { ok: true, why: "" };
    if (!flushInput()) {
      return { ok: false, why: tr("create.access.malformed", "玩家名不合法") };
    }
    return { ok: true, why: "" };
  }

  build();

  return {
    el: root,
    getValue,
    validate,
    setProxy(on) {
      const next = !!on;
      if (next === isProxy) return;
      isProxy = next;
      build();
    },
    setOnlineModeDisabled(disabled, why = "") {
      opts.onlineModeDisabled = !!disabled;
      opts.onlineModeWhy = why || "";
      if (onlineSw) {
        onlineSw.setDisabled(!!disabled, disabled ? (why || "此项沿用压缩包中的 server.properties") : "");
        onlineSw.setTip(disabled && why ? why : onlineTip());
      }
    },
    destroy() {
      clearTimeout(noteTimer);
      if (strip) { strip.destroy(); strip = null; }
    },
  };
}
