// 动效（前端结构第二节、MASTER 第 5 节）：时长和曲线从 tokens.css 读，不在脚本里另抄一份数；「减少动态」的总开关在这里。
// 路由的换页淡入淡出、换外观那一帧暂停过渡，和整像素补间（tweenPx：向导底栏的步骤小点、按钮变宽，引导页底下的主键换字；
// 原来写在 shell/dock.js 里，12-06 引导页也要用，挪到这里）。逐项换、一批换在 kit/swap.js。

const root = document.documentElement;
const reduce = matchMedia("(prefers-reduced-motion: reduce)");
const cache = new Map();

// 读 token 的值。读到空串（样式表还没加载上）不记，下次再读
const token = name => {
  if (cache.has(name)) return cache.get(name);
  const v = getComputedStyle(root).getPropertyValue(name).trim();
  if (v) cache.set(name, v);
  return v;
};

/** 「减少动态」开着没有。脚本里的动效先问它，开着就直接落到终点。 */
export const reduced = () => reduce.matches;

/** 时长（毫秒）：传 token 名（"--dur-page-in"）或直接给毫秒数。 */
export function ms(t) {
  if (typeof t === "number") return t;
  const v = token(t);
  return v.endsWith("ms") ? parseFloat(v) : v.endsWith("s") ? parseFloat(v) * 1000 : 0;
}

/** 曲线：传 token 名（"--ease-out"），取不到时按 ease。 */
export const curve = name => token(name) || "ease";

/**
 * 播一段 Web Animations。o：dur、delay（token 名或毫秒，0 也算给了）、ease（token 名）、fill。
 * 返回播完的 Promise（被打断、元素被拿掉也算播完）。「减少动态」开着时不播，直接落到最后一帧（fill 是 forwards / both 的停在那里）。
 */
export function play(el, keyframes, o = {}) {
  if (typeof el.animate !== "function") return Promise.resolve();
  const still = reduced();
  const a = el.animate(keyframes, {
    duration: still ? 0 : ms(o.dur ?? "--dur-state"),
    delay: still ? 0 : ms(o.delay ?? 0),
    easing: curve(o.ease ?? "--ease-std"),
    fill: o.fill ?? "none",
  });
  return a.finished.then(() => {}, () => {});
}

let freezes = 0;
/** 换外观：fn 里改 <html> 的属性，这一帧暂停全部过渡，整页一次换色（base.css 的 .md-instant），两帧以后恢复。连着调时等最后一次的两帧。 */
export function instant(fn) {
  const mine = ++freezes;
  root.classList.add("md-instant");
  try { fn(); } finally {
    requestAnimationFrame(() => requestAnimationFrame(() => { if (mine === freezes) root.classList.remove("md-instant"); }));
  }
}

// ---------- 整像素补间（同草图 wizard.html、welcome.js 的 bezier / tweenPx）：小东西改宽度、位置时按整像素一格一格走，
// 不用 CSS 过渡，免得收尾那段小数像素看着抖（MASTER 第 5 节）。曲线从 tokens.css 读 ----------

function bezier(x1, y1, x2, y2) {
  const cx = 3 * x1;
  const bx = 3 * (x2 - x1) - cx;
  const ax = 1 - cx - bx;
  const cy = 3 * y1;
  const by = 3 * (y2 - y1) - cy;
  const ay = 1 - cy - by;
  const X = t => ((ax * t + bx) * t + cx) * t;
  const Y = t => ((ay * t + by) * t + cy) * t;
  const dX = t => (3 * ax * t + 2 * bx) * t + cx;
  return x => {
    let t = x;
    for (let i = 0; i < 8; i++) {
      const d = dX(t);
      if (Math.abs(d) < 1e-6) break;
      t -= (X(t) - x) / d;
    }
    return Y(Math.min(1, Math.max(0, t)));
  };
}

const easeCache = new Map();
/** 曲线 token（"--ease-slide"）换成 0~1 → 0~1 的函数给 tweenPx 用；不是 cubic-bezier 的按直线。 */
export function easeFn(tokenName) {
  const raw = curve(tokenName);
  if (easeCache.has(raw)) return easeCache.get(raw);
  const m = /cubic-bezier\(\s*([\d.-]+)\s*,\s*([\d.-]+)\s*,\s*([\d.-]+)\s*,\s*([\d.-]+)\s*\)/.exec(raw);
  const fn = m ? bezier(+m[1], +m[2], +m[3], +m[4]) : (x => x);
  easeCache.set(raw, fn);
  return fn;
}

const tweens = Object.create(null);
/** 作废 key 上还没走完的补间（停在眼下那一帧）。 */
export function cancelTween(key) {
  tweens[key] = (tweens[key] || 0) + 1;
}
/** 作废 key 以 prefix 开头的那些补间（向导底栏增减步数时一点一个 key，"dotn0"、"dotn1"……）。 */
export function cancelTweens(prefix) {
  for (const k of Object.keys(tweens)) {
    if (k.startsWith(prefix)) cancelTween(k);
  }
}
/**
 * 按帧补间：frame(e) 每帧调一次，e 是曲线走到的进度（0~1），由调用方换算成整像素；走完调 done。
 * 同一个 key 再调时上一次的作废（连着点从眼下接着走）。「减少动态」开着、或者时长是 0 时直接落到终点。
 */
export function tweenPx(key, dur, ease, frame, done) {
  const id = tweens[key] = (tweens[key] || 0) + 1;
  if (reduced() || !(dur > 0)) {
    frame(1);
    if (done) done();
    return;
  }
  const t0 = performance.now();
  const tick = now => {
    if (tweens[key] !== id) return;
    const p = Math.min(1, (now - t0) / dur);
    frame(ease(p));
    if (p < 1) requestAnimationFrame(tick);
    else if (done) done();
  };
  requestAnimationFrame(tick);
}
