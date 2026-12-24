// 保存条（MASTER 第 4.3 节、第 11 节第 1/2 条、detail-settings.js、前端结构第五节）。
// 吸在内容面板底部（52 高、圆角 18、--col 底），不吸在窗口底，底部胶囊压不到它。
// 与 ctx.guard 配套：页面告知脏项数、怎么存、怎么丢，保存条自动登记离开前拦。
// 干净时只有中性灰「保存」（点了没反应）；有改动时淡入「N 项修改未保存」「放弃修改」；
// 有填错（why 返回原因）时「保存」保持中性灰并悬停说原因，点了照常调 check 拦下并晃动标红。

import { h } from "../core/dom.js";
import { icon } from "../lib/icons.js";
import { setHold, setIdle } from "./hold.js";
import { swapItems } from "./swap.js";

/**
 * 保存的结果回来以后的草稿：途中又改过的那几项（now 和发出去那一刻的 sent 不一样的）留着、仍算没保存，其余换成后端回的 fresh。
 * 三个都是一层的对象，值可以是数组、对象（整项比）。
 */
export function keepEdits(now, sent, fresh) {
  const out = structuredClone(fresh);
  for (const k of Object.keys(now)) {
    if (JSON.stringify(now[k]) !== JSON.stringify(sent[k])) out[k] = now[k];
  }
  return out;
}

/**
 * keepEdits 的列表版：名单、区域这类按条加删的，途中加的、删的、改的各算各的，不拿整份旧的盖掉后端回的
 * （途中别处可能刚收回了一条）。keyOf 给每一条的编号，同一个编号的算同一条。
 */
export function keepListEdits(now, sent, fresh, keyOf) {
  const index = list => new Map(list.map(x => [keyOf(x), x]));
  const N = index(now), S = index(sent), out = index(fresh);
  for (const k of S.keys()) if (!N.has(k)) out.delete(k);
  for (const [k, x] of N) if (!S.has(k) || JSON.stringify(x) !== JSON.stringify(S.get(k))) out.set(k, x);
  return [...out.values()];
}

/**
 * 建一条保存条并可选自动登记 ctx.guard。
 * opts：
 *   ctx          路由交给页面的 ctx（传了则自动调 ctx.guard 登记离开前拦）
 *   dirty        () => number，返回未保存项数
 *   save         () => boolean | Promise<boolean | void>（返回 false 表示没存成、留在这页）
 *   discard      () => void | Promise<void>（丢掉草稿）
 *   check        () => boolean（可选：点击保存或离开前保存时的校验，返回 false 拦下）
 *   why          () => string（可选：有改动但条件没满足时的第一条原因，保存键变中性灰）
 *   saveText     默认 "保存"
 *   discardText  默认 "放弃修改"
 *   cleanTip     干净时保存键的悬停提示，默认 "暂无未保存的修改"
 */
export function createSavebar(opts = {}) {
  const {
    ctx = null,
    dirty = () => 0,
    save = () => true,
    discard = () => {},
    check = null,
    why = null,
    saveText = "保存",
    discardText = "放弃修改",
    cleanTip = "暂无未保存的修改",
  } = opts;

  let saving = null; // 防并发：正在存时复用同一个 Promise
  let lastCount = 0;
  let noteKey = "";

  const noteEl = h("div", { class: "k-sbar-note" });
  const countTxt = h("span", { text: "" });
  const countEl = h("span", { class: "k-sbar-count", "aria-live": "polite" },
    h("i", { class: "k-sbar-dot", "aria-hidden": "true" }),
    countTxt,
  );
  const discardBtn = h("button", {
    type: "button",
    class: "k-btn k-btn-ghost k-sbar-discard",
    tabindex: "-1",
    text: discardText,
  });
  const saveLbl = h("span", { class: "k-btn-lbl", text: saveText });
  const saveBtn = h("button", {
    type: "button",
    class: "k-btn k-btn-pri k-sbar-save",
  }, saveLbl);

  const bar = h("div", { class: "k-sbar" },
    noteEl,
    h("span", { class: "k-sp" }),
    countEl,
    discardBtn,
    saveBtn,
  );

  const readDirty = () => Math.max(0, Number(dirty()) || 0);
  // 离开前拦看的项数。正在存的时候至少算一项：途中把值改回了原样，看着没有改动，其实存上去的是改之前发出去的那个
  const guardDirty = () => (saving ? Math.max(1, readDirty()) : readDirty());

  function update() {
    const n = readDirty();
    const isDirty = n > 0;
    bar.classList.toggle("is-dirty", isDirty);
    if (isDirty) {
      lastCount = n;
      countTxt.textContent = `${n} 项修改未保存`;
    } else if (!lastCount) {
      countTxt.textContent = "";
    }
    discardBtn.tabIndex = isDirty && !saving ? 0 : -1;
    discardBtn.disabled = !!saving;

    if (saving) {
      setIdle(saveBtn, true, "正在保存…");
      return;
    }
    if (!isDirty) {
      setIdle(saveBtn, true, cleanTip);
      return;
    }
    const reason = typeof why === "function" ? (why() || "") : "";
    if (reason) {
      // 有改动但有框填错：中性灰 + 悬停说原因，点了照常进 doSave -> check() 拦下
      setHold(saveBtn, reason, { passive: true });
    } else {
      setHold(saveBtn, "");
      setIdle(saveBtn, false, null);
    }
  }

  async function doSave() {
    if (saving) return saving;
    if (readDirty() <= 0) return true;
    if (typeof check === "function" && check() === false) return false;

    const p = (async () => {
      saveBtn.setAttribute("aria-busy", "true");
      saveLbl.innerHTML = `${icon("spinner", "k-spin")}保存中…`;
      update();
      try {
        const r = await save();
        return r !== false;
      } finally {
        saving = null;
        if (bar.isConnected) {
          saveBtn.removeAttribute("aria-busy");
          saveLbl.textContent = saveText;
          update();
        }
      }
    })();
    saving = p;
    update();
    return p;
  }

  async function doDiscard() {
    if (saving || readDirty() <= 0) return;
    await discard();
    update();
  }

  saveBtn.addEventListener("click", () => {
    if (saving || readDirty() <= 0) return;
    doSave();
  });
  discardBtn.addEventListener("click", () => { doDiscard(); });

  // 左侧提醒槽（如「保存后需重启生效」「已保存 + 立即重启」），变化时逐项换
  function setNote(content, key = null, { animate = true } = {}) {
    const k = key !== null ? String(key) : (typeof content === "string" ? content : "");
    if (k && k === noteKey && noteEl.childNodes.length) return;
    noteKey = k;
    const render = el => {
      el.replaceChildren();
      if (!content) return;
      if (content instanceof Node) el.appendChild(content);
      else if (Array.isArray(content)) el.append(...content.filter(Boolean));
      else {
        el.append(
          h("span", { html: icon("warn") }).firstElementChild,
          h("span", { text: String(content) }),
        );
      }
    };
    if (!animate || !noteEl.childNodes.length) {
      render(noteEl);
      return Promise.resolve();
    }
    return swapItems(noteEl, render, { dir: 1, axis: "y" });
  }

  let offGuard = () => {};
  if (ctx && typeof ctx.guard === "function") {
    offGuard = ctx.guard({
      dirty: guardDirty,
      save: doSave,
      discard: doDiscard,
    });
  }

  update();

  return {
    el: bar,
    saveBtn,
    discardBtn,
    update,
    dirty: guardDirty, // 自己登记离开前拦的页面（和别的几处合在一起问的）用这个，别再拿 dirty 自己算
    save: doSave,
    discard: doDiscard,
    setNote,
    destroy() { offGuard(); },
  };
}
