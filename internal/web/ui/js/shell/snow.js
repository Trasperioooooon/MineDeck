/**
 * 按需加载的飘雪层。宿主提供已定位、无边框、无内边距、忽略指针事件的空容器。
 * back 放在底色与内容之间，front 放在内容与弹层之间。省略 front 时两层都画在 back。
 *
 * root 内的标记：
 *   data-snow           顶边积雪，自动读取圆角。值为 main 时接住近景雪，初始积雪略多。
 *   data-snow-cube      和 data-snow 一起用，右上角放像素小方块，请预留上方空间。
 *   data-snow-shade     只减淡经过的雪粒，保护文字。积雪的元素自带这个效果。
 *
 * 可选初值：initial = 0.88（已有积雪的比例，0 从空地开始），flat = false（平整起步），
 * density = 1（雪粒数量倍数），lull 默认随机天气，可指定首次停雪为 1、calm、gusts、wind
 * （随机间歇、短暂无风、连续阵风、由弱到强）。后续天气均随机。
 */
import { h } from "../core/dom.js";
import { reduced } from "../core/motion.js";

let active = null;
const marks = "[data-snow],[data-snow-shade]";
const markerAttrs = ["data-snow", "data-snow-cube", "data-snow-shade"];
const appearance = ["data-theme", "data-scheme", "data-accent"];

function palette() {
  const html = document.documentElement;
  const light = html.dataset.theme === "light";
  const style = getComputedStyle(html);
  const ink = style.getPropertyValue(light ? "--snow-ink-light" : "--snow-ink-dark").trim();
  return { light, ink: ink || style.color };
}

function layer(host, bottom) {
  const canvas = h("canvas", { "aria-hidden": "true" });
  canvas.style.cssText = "position:absolute;left:0;width:100%;pointer-events:none;" +
    (bottom ? "bottom:0" : "top:0;height:100%");
  host.append(canvas);
  return canvas;
}

// getBoundingClientRect 已含 html 的 zoom，设备像素比只用于画布清晰度。
function bounds(el) {
  const rect = el.getBoundingClientRect();
  const width = el.offsetWidth;
  return { x: rect.left, y: rect.top, width, height: el.offsetHeight, k: width ? rect.width / width : 0 };
}

function same(a, b) {
  return a && a.x === b.x && a.y === b.y && a.width === b.width && a.height === b.height && a.k === b.k;
}

function viewSize(back, front, ratio, ground) {
  const { width, height } = back;
  // 限高为层高的 31%，上方留出雪粒半径。独立的小画布不占用上半屏。
  const strip = Math.min(height, Math.ceil(height * 0.31) + 8);
  ground.style.height = strip + "px";
  const scale = ratio * back.k;
  return {
    width, height,
    ground: { width: Math.ceil(width * scale), height: Math.ceil(strip * scale),
      scale, x: 0, y: (strip - height) * scale },
    air: { width: Math.ceil(front.width * front.k * ratio), height: Math.ceil(front.height * front.k * ratio),
      scale, x: (back.x - front.x) * ratio, y: (back.y - front.y) * ratio },
  };
}

// 样式只在标记、布局或外观发生变化时重读。帧内只量外框，跟随 transform 和滚动。
function describe(node, id, styles) {
  const style = el => {
    if (!styles.has(el)) styles.set(el, getComputedStyle(el));
    return styles.get(el);
  };
  const clips = [];
  for (let p = node.parentElement; p && p !== document.documentElement; p = p.parentElement) {
    const s = style(p);
    const x = s.overflowX !== "visible", y = s.overflowY !== "visible";
    if (x || y) clips.push({ node: p, x, y });
  }
  const s = style(node);
  const r = s.borderTopLeftRadius;
  const radius = r.endsWith("%") ? node.offsetWidth * parseFloat(r) / 100 : parseFloat(r) || 0;
  return { node, id, clips, radius, surface: node.hasAttribute("data-snow"),
    main: node.dataset.snow === "main", cube: node.hasAttribute("data-snow-cube") };
}

// 每个滚动祖先都可能只露出一部分。裁剪顶边而非把整条积雪压缩到可见宽度。
function measure(item, base, scrollports, sliding) {
  const { node, id, surface, main, cube } = item;
  const r = node.getBoundingClientRect();
  const left = (r.left - base.x) / base.k, top = (r.top - base.y) / base.k;
  const width = r.width / base.k, height = r.height / base.k;
  const right = left + width, bottom = top + height;
  let minX = Math.max(0, left), maxX = Math.min(base.width, right);
  let minY = Math.max(0, top), maxY = Math.min(base.height, bottom);
  let moving = false;
  for (const clip of item.clips) {
    const p = clip.node;
    if (clip.x && sliding.has(p)) moving = true;
    let box = scrollports.get(p);
    if (!box) {
      const b = bounds(p);
      const x = (b.x - base.x + p.clientLeft * b.k) / base.k;
      const y = (b.y - base.y + p.clientTop * b.k) / base.k;
      box = { x, y, right: x + p.clientWidth * b.k / base.k, bottom: y + p.clientHeight * b.k / base.k };
      scrollports.set(p, box);
    }
    if (clip.x) { minX = Math.max(minX, box.x); maxX = Math.min(maxX, box.right); }
    if (clip.y) { minY = Math.max(minY, box.y); maxY = Math.min(maxY, box.bottom); }
  }
  const visible = maxX > minX && maxY > minY &&
    (!node.checkVisibility || node.checkVisibility({ checkOpacity: true, checkVisibilityCSS: true }));
  const radius = Math.min(item.radius * width / (node.offsetWidth || 1), width / 2, height / 2);
  return { id, surface, main, cube, left, top, right, width, radius, minX, maxX, minY, maxY,
    visible, exposed: visible && !moving && top >= minY - 0.5 };
}

function surfaces(root, resize) {
  const ids = new WeakMap();
  let seq = 0, items = [], last = [];
  return {
    scan() {
      const styles = new Map(), previous = new Set(items.map(item => item.node));
      items = Array.from(root.querySelectorAll(marks), node => {
        if (!ids.has(node)) ids.set(node, ++seq);
        if (!previous.delete(node)) resize.observe(node);
        return describe(node, ids.get(node), styles);
      });
      for (const node of previous) resize.unobserve(node);
    },
    read(base, sliding) {
      const clips = new Map();
      const boxes = items.map(item => measure(item, base, clips, sliding));
      if (last.length === boxes.length && boxes.every((b, i) =>
        Object.keys(b).every(key => b[key] === last[i][key]))) return;
      last = boxes;
      return boxes;
    },
  };
}

// 离屏画布直接交给浏览器合成。只有不支持此路径时才在主线程加载计算和绘制代码。
function offscreen(ground, air, options) {
  if (typeof Worker === "undefined" || !ground.transferControlToOffscreen) return null;
  const url = new URL("../lib/snow-field.js", import.meta.url);
  let worker;
  try {
    worker = new Worker(url, { type: "module", name: "snow-field" });
  } catch {
    return null;
  }
  const groundCanvas = ground.transferControlToOffscreen(), airCanvas = air.transferControlToOffscreen();
  worker.postMessage({ init: { ...options, groundCanvas, airCanvas } }, [groundCanvas, airCanvas]);
  return { draw: frame => worker.postMessage(frame), stop: () => worker.terminate() };
}

/**
 * 开始下雪。
 * @param {object} o
 * @param {HTMLElement} o.back 页面底色与内容之间的容器
 * @param {HTMLElement} [o.front] 内容与弹层之间的容器
 * @param {ParentNode} [o.root=document] 查找标记的范围
 * @param {number} [o.initial=0.88]
 * @param {boolean} [o.flat=false]
 * @param {number} [o.density=1]
 * @param {string} [o.lull]
 * @returns {{ pause(): void, resume(): void, destroy(): void }}
 */
export function mountSnow({ back, front = back, root = document, initial = 0.88, flat = false, density = 1, lull }) {
  active?.destroy();
  const ground = layer(back, true), air = layer(front, false);
  const events = new AbortController();
  const passive = { signal: events.signal, passive: true };
  const media = matchMedia("(prefers-reduced-motion: reduce)");
  let paused = false, dead = false, still = reduced();
  let frame = 0, timer = 0, base, upper, ratio, reset = true;
  let scan = true, colors = true;
  const moves = [];
  const options = { initial: Math.max(0, Math.min(1, initial)), flat, density, lull };
  let output = offscreen(ground, air, options);
  if (!output) {
    import("../lib/snow-field.js").then(({ createSnowField }) => {
      if (dead) return;
      const draw = createSnowField({ ...options, groundCanvas: ground, airCanvas: air });
      output = { draw, stop: () => draw(null) };
      invalidate();
    });
  }
  const resize = new ResizeObserver(invalidate);
  const targets = surfaces(root, resize);
  const blocked = () => !output || paused || dead || document.hidden;
  // 滚动过程中绘制线程拿到的是前几帧的位置。保留表面和雪量，仅暂停移动区域的顶边积雪。
  const scrollX = new WeakMap();
  const sliding = new Map();
  function onScroll(e) {
    if (blocked()) return;
    const el = e.target;
    if (el instanceof Element && el.scrollLeft !== (scrollX.get(el) || 0)) {
      scrollX.set(el, el.scrollLeft);
      clearTimeout(sliding.get(el));
      sliding.set(el, setTimeout(() => {
        sliding.delete(el);
        invalidate(); // 减少动态时没有持续绘制，也要在停下后恢复
      }, 120));
    }
    invalidate();
  }

  function invalidate() {
    if (timer) clearTimeout(timer);
    timer = 0;
    if (!blocked() && !frame) frame = requestAnimationFrame(paint);
  }

  function paint() {
    frame = 0;
    if (blocked()) return;
    const b = bounds(back), f = front === back ? b : bounds(front);
    if (!b.k || !b.height || !f.k || !f.height) {
      base = null;
      resetPointer();
      output.draw(null);
      return;
    }
    const dpr = Math.min(devicePixelRatio || 1, 2);
    const changed = !same(base, b) || !same(upper, f) || ratio !== dpr;
    if (scan || changed) {
      targets.scan();
      scan = false;
    }
    base = b;
    upper = f;
    ratio = dpr;
    const boxes = targets.read(b, sliding);
    const view = changed ? viewSize(b, f, dpr, ground) : undefined;
    if (view || boxes || colors || reset || moves.length) {
      output.draw({ still, view, boxes, palette: colors ? palette() : undefined, reset, moves: moves.splice(0) });
      colors = reset = false;
    }
    // WAAPI 的 transform 没有 DOM 变动通知。静止时低频复核，移动后逐帧跟随。
    if (!still) {
      if (boxes || changed) invalidate();
      else timer = setTimeout(invalidate, 120);
    }
  }

  function resetPointer() {
    moves.length = 0;
    reset = true;
  }

  function leave() {
    resetPointer();
    invalidate();
  }

  function sync() {
    if (frame) cancelAnimationFrame(frame);
    if (timer) clearTimeout(timer);
    timer = frame = 0;
    resetPointer();
    if (blocked()) output?.draw(null);
    still = reduced();
    scan = colors = true;
    invalidate();
  }

  function pointer(e) {
    if (!e.isPrimary || blocked() || still || !base) return;
    const x = (e.clientX - base.x) / base.k, y = (e.clientY - base.y) / base.k;
    if (x < 0 || x > base.width || y < 0 || y > base.height) return leave();
    moves.push({ x, y, t: e.timeStamp / 1000 });
    invalidate();
  }

  // 只关心会改变顶边和滚动裁剪的行内样式，避免逐帧改变 transform 时全量扫描。
  const shape = css => (css || "").match(/(?:overflow[\w-]*|border[\w-]*-radius)\s*:[^;]*/gi)?.join();
  const mutations = new MutationObserver(changes => {
    if (blocked()) return;
    for (const m of changes) {
      if (m.target === ground || m.target === air) continue;
      if (appearance.includes(m.attributeName)) colors = true;
      if (m.attributeName !== "style" || shape(m.oldValue) !== shape(m.target.getAttribute("style"))) scan = true;
    }
    invalidate();
  });
  mutations.observe(root, { subtree: true, childList: true, attributes: true, attributeOldValue: true,
    attributeFilter: [...markerAttrs, "hidden", "style", "class", ...appearance] });
  if (root !== document && root !== document.documentElement) {
    mutations.observe(document.documentElement, { attributes: true, attributeFilter: [...appearance, "style"] });
  }
  resize.observe(back);
  if (front !== back) resize.observe(front);
  window.addEventListener("pointermove", pointer, passive);
  window.addEventListener("pointerup", e => { if (e.pointerType === "touch") leave(); }, passive);
  window.addEventListener("pointercancel", leave, passive);
  window.addEventListener("blur", leave, passive);
  document.addEventListener("pointerleave", leave, passive);
  document.addEventListener("visibilitychange", sync, passive);
  document.addEventListener("scroll", onScroll, { ...passive, capture: true });
  window.addEventListener("resize", sync, passive);
  for (const event of ["animationstart", "animationend", "transitionstart", "transitionend"])
    document.addEventListener(event, invalidate, passive);
  media.addEventListener("change", sync, passive);

  active = {
    pause() { if (!dead && !paused) { paused = true; sync(); } },
    resume() { if (!dead && paused) { paused = false; sync(); } },
    destroy() {
      if (dead) return;
      dead = true;
      if (frame) cancelAnimationFrame(frame);
      if (timer) clearTimeout(timer);
      for (const id of sliding.values()) clearTimeout(id);
      sliding.clear();
      events.abort();
      resize.disconnect();
      mutations.disconnect();
      output?.stop();
      ground.remove();
      air.remove();
      active = null;
    },
  };
  invalidate();
  return active;
}
