// 右上角提示（MASTER 第 11 节第 5、7、8 条、commons.html、待修清单 A66、前端结构第五节）。
// 全程序只有这一个出提示的地方，位置由外壳 #toasts 统一控制（标题栏下 12、离右 16，宽 360）。
// 普通 3.5 秒、点一下关；报错和带按钮 20 秒，鼠标停在上面或「详情」开着时暂停，恢复后至少再留 4 秒。
// 收到 PageLeft（isLeft(e)）一律不出声。
// A66 限高：最多同时显示 4 条且不超出可用视口高度（底边给底部胶囊留 86px），超出的入队等待并在底部汇总。

import { isLeft } from "../core/api.js";
import { h, viewH, zoomK, language, msgText, tr } from "../core/dom.js";
import { curve, ms, reduced } from "../core/motion.js";
import { icon } from "../lib/icons.js";
import { openModal } from "./confirm.js";
import { createCopyButton } from "./copy.js";
import { attachVScroll } from "./scroll.js";

const NORMAL_MS = 3500;
const LINGER_MS = 20000;
const RESUME_MIN_MS = 4000;
const MAX_VISIBLE = 4;

// ---------- 报错正文汇总（结论在前，后端给的人话接在后面，ApiError 的 raw / hint / offline） ----------
const ERR_INLINE_MAX = 60;
// 旧后端和本地错误没有摘要标志，沿用简中原文的筛选规则。
const LEGACY_TRACES = [
  /(?:^|[^A-Za-z0-9])[A-Za-z]:[\\/]/,
  /[^\s\\「『"'“‘(（]\\[^\s\\」』"'”’)）]/,
  /(?:^|[^\w.\/\\\u3400-\u9fff-])\/[\w.\u3400-\u9fff-]+\//,
  /[\w.\u3400-\u9fff-]+\/[^\s/]*\.[A-Za-z][A-Za-z0-9]{0,7}\b/,
  /fork\/exec|exit status|\bi\/o\b/i,
  /\b[a-z][a-z0-9+.-]*:\/\/[^\s」』"'”’)）>]/i,
  /: /,
  /\b[a-z]{2,}(?: [a-z]{2,})+\b/,
  /\b(?:bad gateway|bad request|not found|forbidden|unauthori[sz]ed|internal server error|service unavailable|gateway time-?out|too many requests|access denied|permission denied|connection (?:refused|reset|closed)|timed out|no such host|broken pipe)\b(?!\.[A-Za-z0-9])/i,
  /\bEOF\b/,
  /\bHTTP\s*\d{3}\b/i,
  /\b0x[0-9a-f]{4,}\b/i,
];
const ERR_OFFLINE = /^(?:Failed to fetch|NetworkError when attempting to fetch resource|Load failed)\b/i;
const LEGACY_FALLBACKS = new Set(["未知错误", "导入失败", "上传失败", "添加失败", "登录失败"]);

// 外语界面里，前端自己生成的原因已经是译文。拉丁字母约为汉字的一半宽，上限取两倍，占的行数才相近。
// 后端的报错仍以中文原文判断，不受影响。
const CJK = /[\p{Script=Han}\p{Script=Hiragana}\p{Script=Katakana}\p{Script=Hangul}]/u;
const foreign = () => !!language && language.lang !== "zh-CN";

function canSummarize(say, err) {
  const max = foreign() && !CJK.test(say) ? ERR_INLINE_MAX * 2 : ERR_INLINE_MAX;
  if (!say || [...say].length > max || /[\r\n]/.test(say)) return false;
  if (typeof err?.safeSummary === "boolean") return err.safeSummary;
  return /[\u3400-\u9fff]/.test(say) && !LEGACY_FALLBACKS.has(say) && !LEGACY_TRACES.some(re => re.test(say));
}

/**
 * 把结论 what 与报错对象拼成一句给人看的中文摘要，并保留完整原文 raw 进「详情」/「复制报错信息」。
 */
export function errSummary(what, err) {
  const raw = err == null
    ? ""
    : String(typeof err === "object" ? (err.raw || err.message || err) : err);
  const msg = raw.trim();
  const offline = !!(err && typeof err === "object" && (err.offline || ((err instanceof TypeError || err.name === "TypeError") && ERR_OFFLINE.test(msg))));
  const hint = err && typeof err === "object" && typeof err.hint === "string" ? err.hint.trim() : "";
  const say = hint || msg;

  let text = what;
  if (offline) {
    text = tr("toast.offline", "{what}：连不上 MineDeck", { what });
  } else if (canSummarize(say, err)) {
    // 展示资格和原有标点按原文判断，不从译文推断状态。详情与复制仍用 raw。
    const own = hint && !err.hintMsg && canSummarize(msg) ? language?.fixedText(err.errorMsg) : "";
    const reason = own || msgText(hint ? err?.hintMsg : err?.errorMsg, say);
    if (reason === what || (!foreign() && say.startsWith(what))) text = reason;
    else text = (own ? msg : say).includes("：")
      ? tr("toast.sentences", "{what}。{reason}", { what, reason })
      : tr("toast.reason", "{what}：{reason}", { what, reason });
  }
  return { text, raw: raw || what };
}

/**
 * 报错详情只读对话框（commons.html「报错信息」）：原文可选中、右上角复制图标、自带细滚动条。
 * actions：修复去处按钮 [{ label, aria?, onClick }]，排在「关闭」前面。
 * 返回关闭时落定的 Promise。
 */
export function errDetail(raw, actions = []) {
  const text = String(raw || "");
  const copyBtn = createCopyButton({ text, label: tr("toast.copy", "复制报错信息"), tip: tr("toast.copyTip", "复制报错信息") });
  const pre = h("div", { class: "k-raw-text", tabindex: "0", text });
  const rawWrap = h("div", { class: "k-raw" }, pre);
  let vscroll = null;

  const buttons = [
    ...actions.map((a, i) => ({
      key: `fix-${i}`,
      label: a.label,
      onClick: () => {
        if (typeof a.onClick === "function") a.onClick();
      },
    })),
    { key: "close", label: tr("toast.close", "关闭"), tone: "primary" },
  ];

  const { promise } = openModal({
    title: tr("toast.title", "报错信息"),
    width: 520,
    headAction: copyBtn,
    extra: rawWrap,
    buttons,
    focus: "close",
    backdropClose: true,
    cancelValue: "close",
    onMount: () => {
      vscroll = attachVScroll(pre);
    },
  });
  promise.finally(() => { if (vscroll) vscroll.destroy(); });
  return promise;
}

// ---------- 队列与限高管理 ----------
const visible = []; // 当前在屏上的提示项
const queue = [];   // 超出限高/条数上限等待露面的提示项
let moreEl = null;

function getBox() {
  let box = document.getElementById("toasts");
  if (!box) {
    box = h("div", { id: "toasts", "aria-live": "polite" });
    document.body.appendChild(box);
  }
  return box;
}

function maxStackHeight() {
  // 视口高 - 标题栏 40 - 顶部间隔 12 - 底部胶囊保留 86 - 汇总条余量 56
  return Math.max(160, viewH() - 40 - 12 - 86 - 56);
}

function syncMoreBar() {
  const box = getBox();
  if (!queue.length) {
    if (moreEl) { moreEl.remove(); moreEl = null; }
    return;
  }
  if (!moreEl) {
    moreEl = h("div", { class: "k-toast-more" },
      h("span", { class: "k-toast-more-txt" }),
      h("button", { type: "button", class: "k-btn k-btn-sm", text: tr("toast.dismissAll", "全部关闭"), onclick: () => clearToasts() }),
    );
    box.appendChild(moreEl);
  }
  moreEl.querySelector(".k-toast-more-txt").textContent = tr("toast.queued", "还有 {count} 条提示", { count: queue.length });
  box.appendChild(moreEl); // 保持在最底
}

function canMountNow() {
  if (visible.length === 0) return true; // 至少保证有一条在屏上
  if (visible.length >= MAX_VISIBLE) return false;
  const box = getBox();
  const usedH = visible.reduce((sum, item) => sum + item.el.offsetHeight + 8, 0);
  return usedH + 72 <= maxStackHeight() && box.scrollHeight <= maxStackHeight();
}

function flushQueue() {
  while (queue.length && canMountNow()) {
    const next = queue.shift();
    if (!next.gone) mountItem(next);
  }
  syncMoreBar();
}

function mountItem(item) {
  const box = getBox();
  if (moreEl && moreEl.parentNode === box) box.insertBefore(item.el, moreEl);
  else box.appendChild(item.el);
  visible.push(item);
  item.mounted = true;
  item.start();
}

function removeWithFlip(item) {
  const box = getBox();
  const k = zoomK();
  const sibs = [...box.children].filter(x => x !== item.el);
  const before = new Map(sibs.map(x => [x, x.getBoundingClientRect().top]));
  item.el.remove();
  const idx = visible.indexOf(item);
  if (idx >= 0) visible.splice(idx, 1);

  if (!reduced()) {
    const dur = ms("--dur-slide") || 320;
    const ease = curve("--ease-slide");
    for (const x of sibs) {
      if (!x.isConnected) continue;
      const dy = (before.get(x) - x.getBoundingClientRect().top) / k;
      if (Math.abs(dy) > 0.5 && typeof x.animate === "function") {
        x.animate([{ transform: `translateY(${dy}px)` }, { transform: "none" }], { duration: dur, easing: ease });
      }
    }
  }
  flushQueue();
}

/**
 * 弹出一条右上角提示。
 * opts：
 *   err       是否为报错提示（true 时带「详情」与关闭键，停留 20 秒）
 *   warn      没有错误原文的警告，使用警告图标和 alert 角色，不加详情键
 *   raw       报错原文（默认同 msg）
 *   actions   按钮数组 [{ label, aria?, close?, onClick }]
 *   duration  覆盖停留毫秒数（不传按普通 3500 / 报错与带按钮 20000）
 *   pinned    true 时不自动倒计时（需调用 dismiss 关掉）
 * 返回 { el, dismiss }；若消息是 PageLeft 则不出声、返回 null。
 */
export function toast(msg, opts = {}) {
  if (isLeft(msg)) return null;
  const { err = false, raw = undefined, actions = [], duration = 0, pinned = false } = opts;
  const warn = err || opts.warn;
  const linger = !!(err || actions.length > 0);
  const text = String(msg ?? "");
  const detailText = raw === undefined ? text : String(raw);

  const item = {
    el: null,
    mounted: false,
    gone: false,
    start: null,
    dismiss: null,
  };

  let left = duration > 0 ? duration : (linger ? LINGER_MS : NORMAL_MS);
  let timer = 0;
  let since = 0;
  let holds = 0;

  const kill = () => {
    if (item.gone) return;
    item.gone = true;
    clearTimeout(timer);
    timer = 0;
    if (!item.mounted) {
      const qi = queue.indexOf(item);
      if (qi >= 0) queue.splice(qi, 1);
      syncMoreBar();
      return;
    }
    if (reduced()) {
      removeWithFlip(item);
      return;
    }
    item.el.classList.remove("is-enter");
    item.el.classList.add("is-leave");
    setTimeout(() => {
      if (item.el.isConnected) removeWithFlip(item);
    }, ms("--dur-page-out") || 140);
  };

  const run = () => {
    if (item.gone || holds || pinned) return;
    since = Date.now();
    timer = setTimeout(kill, left);
  };
  const hold = () => {
    holds++;
    if (timer) {
      clearTimeout(timer);
      timer = 0;
      left = Math.max(0, left - (Date.now() - since));
    }
  };
  const release = () => {
    holds = Math.max(0, holds - 1);
    if (!holds && !item.gone) {
      left = Math.max(left, RESUME_MIN_MS);
      run();
    }
  };

  const runAction = a => {
    if (typeof a.onClick === "function") a.onClick();
    if (a.close) kill();
  };

  // 详情开着时这条提示还盖在遮罩上面、还能点：再点不叠第二个一样的框
  let detailOpen = false;
  const openDetail = () => {
    if (detailOpen) return;
    detailOpen = true;
    hold();
    errDetail(detailText, actions.map(a => ({ ...a, onClick: () => runAction(a) }))).then(() => {
      detailOpen = false;
      release();
    });
  };

  const actsNode = (err || actions.length)
    ? h("div", { class: "k-toast-acts" },
        err ? h("button", {
          type: "button",
          class: "k-btn k-btn-sm",
          text: tr("toast.details", "详情"),
          "aria-label": tr("toast.detailsTip", "查看报错详情"),
          onclick: e => { e.stopPropagation(); openDetail(); },
        }) : null,
        ...actions.map(a => h("button", {
          type: "button",
          class: "k-btn k-btn-sm",
          text: a.label,
          "aria-label": a.aria || undefined,
          onclick: e => { e.stopPropagation(); runAction(a); },
        })),
      )
    : null;

  const el = h("div", {
    class: "k-toast" + (reduced() ? "" : " is-enter") + (warn ? " is-err" : ""),
    role: warn ? "alert" : "status",
    "data-tip": err ? tr("toast.inspect", "点击查看详情") : (linger ? undefined : tr("toast.dismiss", "点击关闭")),
  },
    h("span", { class: "k-toast-ico", html: icon(warn ? "warn" : "check") }),
    h("span", { class: "k-toast-msg", "data-source": tr("shell.local", "本机："), text }),
    linger
      ? h("button", {
          type: "button",
          class: "k-btn-ico k-toast-x",
          "aria-label": tr("toast.closeAria", "关闭这条提示"),
          "data-tip": tr("toast.closeTip", "关闭"),
          html: icon("x"),
          onclick: e => { e.stopPropagation(); kill(); },
        })
      : h("span"),
    actsNode,
  );

  el.addEventListener("click", () => {
    if (err) openDetail();
    else if (!linger) kill();
  });
  if (linger) {
    el.addEventListener("mouseenter", hold);
    el.addEventListener("mouseleave", release);
  }

  item.el = el;
  item.start = run;
  item.dismiss = kill;

  if (canMountNow()) {
    mountItem(item);
  } else {
    queue.push(item);
    syncMoreBar();
  }

  return { el, dismiss: kill };
}

/**
 * 报错提示：收到 PageLeft 一律不出声（返回 null）；否则按 errSummary 拼结论，完整原文进「详情」。
 */
export function toastErr(what, err, opts = {}) {
  if (isLeft(err)) return null;
  const { text, raw } = errSummary(what, err);
  return toast(text, { ...opts, err: true, raw });
}

/** 立即清空所有可见与排队中的提示。 */
export function clearToasts() {
  queue.length = 0;
  syncMoreBar();
  for (const item of [...visible]) item.dismiss();
}
