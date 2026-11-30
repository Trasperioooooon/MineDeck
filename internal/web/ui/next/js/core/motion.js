// 动效（前端结构第二节、MASTER 第 5 节）：时长和曲线从 tokens.css 读，不在脚本里另抄一份数；「减少动态」的总开关在这里。
// 这一批只有路由的换页淡入淡出和换外观那一帧暂停过渡用到；逐项换、一批换（kit/swap.js）、整像素补间（步骤小点、按钮变宽）
// 跟着用到它们的共用件和外壳一起加，加在这个文件里。

const root = document.documentElement;
const reduce = matchMedia("(prefers-reduced-motion: reduce)");
const cache = new Map();

const token = name => {
  if (!cache.has(name)) cache.set(name, getComputedStyle(root).getPropertyValue(name).trim());
  return cache.get(name);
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
 * 播一段 Web Animations。o：dur、delay（token 名或毫秒）、ease（token 名）、fill。
 * 返回播完的 Promise（被打断、元素被拿掉也算播完）；「减少动态」开着时不播、马上算完。
 */
export function play(el, keyframes, o = {}) {
  if (reduced() || typeof el.animate !== "function") return Promise.resolve();
  const a = el.animate(keyframes, {
    duration: ms(o.dur || "--dur-state"),
    delay: o.delay ? ms(o.delay) : 0,
    easing: curve(o.ease || "--ease-std"),
    fill: o.fill || "none",
  });
  return a.finished.then(() => {}, () => {});
}

/** 换外观：fn 里改 <html> 的属性，这一帧暂停全部过渡，整页一次换色（base.css 的 .md-instant），两帧以后恢复。 */
export function instant(fn) {
  root.classList.add("md-instant");
  try { fn(); } finally {
    requestAnimationFrame(() => requestAnimationFrame(() => root.classList.remove("md-instant")));
  }
}
