// 在真实程序首页单独挂载。夹具自己提供两层和标记，程序入口不加载飘雪。
"use strict";

async function open(t, reducedMotion = "reduce") {
  const page = await t.open("#/", { reducedMotion });
  await page.waitForSelector(".hm-hd");
  await page.evaluate(async () => {
    await document.fonts.ready;
    const div = (parent, css) => {
      const el = document.createElement("div");
      el.style.cssText = css;
      parent.append(el);
      return el;
    };
    const host = div(document.body, "position:fixed;left:120px;top:94px;width:640px;height:390px");
    const layer = "position:absolute;inset:0;pointer-events:none";
    const back = div(host, layer), root = div(host, "position:absolute;inset:0");
    const front = div(host, layer);
    const panel = "position:absolute;top:110px;width:220px;height:60px;border-radius:12px";
    const a = div(root, panel + ";left:40px"), b = div(root, panel + ";left:340px");
    a.dataset.snow = "";
    const outside = div(host, panel + ";left:340px");
    outside.dataset.snow = "";
    // 复制到临时画布再读像素，兼容已交给工作线程的画布。
    function pixels(x, y, w, h, element = front) {
      const src = element.matches("canvas") ? element : element.querySelector("canvas");
      if (!src || !src.width || !src.height) return 0;
      const dst = document.createElement("canvas");
      dst.width = w;
      dst.height = h;
      const ctx = dst.getContext("2d");
      ctx.drawImage(src, -x, -y, src.offsetWidth, src.offsetHeight);
      const data = ctx.getImageData(0, 0, w, h).data;
      let n = 0;
      for (let i = 3; i < data.length; i += 4) if (data[i] > 10) n++;
      return n;
    }
    const shot = () => Array.from(host.querySelectorAll("canvas"), c => c.toDataURL()).join();
    window.f = { div, host, back, root, front, a, b, pixels, shot, options: { back, front, root } };
  });
  return page;
}

async function mount(t, motion) {
  const page = await open(t, motion);
  await page.evaluate(async () => {
    const { mountSnow } = await import("/js/shell/snow.js");
    f.mount = mountSnow;
    f.snow = mountSnow(f.options);
  });
  await page.waitForFunction(() => f.pixels(0, 0, 640, 150, f.back) > 0);
  return page;
}

async function frozen(page) {
  // 等浏览器合成最后一帧，再同时核对两层的所有像素。
  await page.waitForTimeout(100);
  await page.evaluate(() => { f.saved = f.shot(); });
  await page.waitForTimeout(220);
  return page.evaluate(() => f.saved === f.shot());
}

// 拨快时钟直接跑绘制代码，几十分钟的雪几秒钟下完。画布是假的，只记最后一帧积雪的点。随机数固定，每次结果一样。
// 光标可以停在 rest 处。返回从左到右每一列积雪的高度，单位为像素。
const fastForward = (page, minutes, { rest, ...options }) => page.evaluate(async ([minutes, rest, options]) => {
  const { createSnowField } = await import("/js/lib/snow-field.js");
  const width = 640, height = 400, tops = new Map();
  let tick, now = 0, seed = 7, last = false;
  const canvas = arc => {
    const c = { width: 0, height: 0 }, ctx = { canvas: c, arc, getTransform: () => ({ a: 1, e: 0, f: 0 }) };
    for (const name of ["save", "restore", "beginPath", "rect", "clip", "moveTo", "fill", "fillRect", "clearRect", "setTransform", "resetTransform"]) ctx[name] = () => {};
    c.getContext = () => ctx;
    return c;
  };
  const { random } = Math, raf = window.requestAnimationFrame;
  Math.random = () => (seed = seed * 48271 % 2147483647) / 2147483647;
  window.requestAnimationFrame = cb => { tick = cb; return 1; };
  try {
    const update = createSnowField({ initial: 0.88, flat: false, density: 1, ...options, airCanvas: canvas(() => {}),
      groundCanvas: canvas((x, y) => { if (last) tops.set(Math.round(x), Math.max(tops.get(Math.round(x)) || 0, height - y)); }) });
    const box = { width, height, scale: 1, x: 0, y: 0 }, palette = { light: false, ink: "#fff" };
    const run = frames => { for (let i = 0; i < frames; i++) tick(now += 50.001); };
    update({ still: false, view: { width, height, ground: box, air: box }, boxes: [], palette, reset: true, moves: [] });
    run(2);
    if (rest) for (const x of [rest.x - 30, rest.x]) { update({ still: false, moves: [{ x, y: rest.y, t: now / 1000 }] }); run(1); }
    run(minutes * 60 * 20);
    last = true;
    update({ still: false, palette, moves: [] }); // 换一次颜色，整片重画
    run(1);
    update(null);
  } finally {
    Math.random = random;
    window.requestAnimationFrame = raf;
  }
  return [...tops].sort((a, b) => a[0] - b[0]).map(([, h]) => Math.round(h));
}, [minutes, rest, options]);

module.exports = {
  "只导入不装载。首页没有自动请求模块，导入不改变页面或启动动画": async t => {
    const page = await open(t);
    const result = await page.evaluate(async () => {
      const requested = performance.getEntriesByType("resource").some(e => e.name.endsWith("/js/shell/snow.js"));
      const before = document.documentElement.outerHTML;
      const add = EventTarget.prototype.addEventListener, raf = window.requestAnimationFrame;
      let listeners = 0, frames = 0;
      EventTarget.prototype.addEventListener = function (...args) { listeners++; return add.apply(this, args); };
      window.requestAnimationFrame = cb => { frames++; return raf(cb); };
      try {
        const m = await import("/js/shell/snow.js");
        return [requested, typeof m.mountSnow, document.documentElement.outerHTML === before, listeners, frames];
      } finally {
        EventTarget.prototype.addEventListener = add;
        window.requestAnimationFrame = raf;
      }
    });
    t.eq(result, [false, "function", true, 0, 0], "只导入时无副作用");
    t.eq(page.workers().length, 0, "没有启动工作线程");
  },

  "只在范围内的标记上积雪。动态增删、重画和移除标记": async t => {
    const page = await mount(t);
    await page.waitForFunction(() => f.pixels(40, 100, 220, 10) > 0);
    t.eq(await page.evaluate(() => f.pixels(340, 100, 220, 10)), 0, "同位置的范围外标记和未标记面板都不接雪");
    await page.evaluate(() => {
      f.a.removeAttribute("data-snow");
      f.b.dataset.snow = "main";
    });
    await page.waitForFunction(() => !f.pixels(40, 100, 220, 10) && f.pixels(340, 100, 220, 10));
    await page.evaluate(() => {
      f.b.remove();
      f.a = f.a.cloneNode();
      f.a.dataset.snow = "";
      f.a.dataset.snowCube = "";
      f.root.replaceChildren(f.a);
    });
    await page.waitForFunction(() => !f.pixels(340, 100, 220, 10) && f.pixels(190, 74, 50, 28) > 50);
    await page.evaluate(() => f.a.remove());
    await page.waitForFunction(() => f.pixels(0, 0, 640, 390) === 0);
  },

  "宿主暂停和页面隐藏互不覆盖，恢复后画面继续变化": async t => {
    const page = await mount(t, "no-preference");
    await page.evaluate(() => {
      f.visibility = hidden => {
        Object.defineProperty(document, "hidden", { value: hidden, configurable: true });
        document.dispatchEvent(new Event("visibilitychange"));
      };
      f.snow.pause();
      f.snow.pause();
      f.visibility(true);
      f.visibility(false);
    });
    t.ok(await frozen(page), "变回可见没有解除手动暂停");
    await page.evaluate(() => f.snow.resume());
    await page.waitForFunction(() => f.saved !== f.shot());
    await page.evaluate(() => f.visibility(true));
    t.ok(await frozen(page), "隐藏后停止");
    await page.evaluate(() => f.visibility(false));
    await page.waitForFunction(() => f.saved !== f.shot());
    await page.evaluate(() => f.snow.pause());
    t.ok(await frozen(page), "再次暂停");
  },

  "减少动态只留静态积雪，运行时响应偏好和外观切换": async t => {
    const page = await mount(t);
    t.ok(await frozen(page), "初始静止");
    t.eq(await page.evaluate(() => f.pixels(0, 135, 640, 240)), 0, "没有飘雪");
    await page.evaluate(() => { document.documentElement.dataset.theme = "light"; });
    await page.waitForFunction(() => f.saved !== f.shot());
    t.ok(await frozen(page), "换色后仍静止");
    // 两个方案可共用同一雪色。用不同的令牌值确认属性变化会触发重新取色。
    await page.addStyleTag({ content: `
      html[data-scheme="solarized"] { --snow-ink-light: var(--text); }
      html[data-scheme="solarized"][data-accent="blue"] { --snow-ink-light: var(--bg); }
    ` });
    await page.evaluate(() => { document.documentElement.dataset.scheme = "solarized"; });
    await page.waitForFunction(() => f.saved !== f.shot());
    await page.evaluate(() => {
      f.saved = f.shot();
      document.documentElement.dataset.accent = "blue";
    });
    await page.waitForFunction(() => f.saved !== f.shot());
    await page.emulateMedia({ reducedMotion: "no-preference" });
    await page.waitForFunction(() => f.pixels(0, 135, 640, 240) > 0);
    await page.emulateMedia({ reducedMotion: "reduce" });
    await page.waitForFunction(() => !f.pixels(0, 135, 640, 240) && f.pixels(40, 100, 220, 10));
    t.ok(await frozen(page), "中途开启减少动态后恢复静止");
  },

  "横向滚动只暂停移动卡片的顶边积雪，停下后按原雪形恢复": async t => {
    const page = await mount(t);
    await page.evaluate(() => {
      f.track = f.div(f.root, "position:absolute;left:20px;top:64px;width:300px;height:116px;overflow:auto");
      f.div(f.track, "width:800px;height:1px");
      f.track.append(f.a);
      f.a.style.cssText = "position:absolute;left:0;top:46px;width:220px;height:60px";
      f.a.dataset.snow = f.b.dataset.snow = "main";
      f.a.dataset.snowCube = "";
      f.b.style.top = "210px";
    });
    const cover = () => page.evaluate(() => [f.pixels(20, 68, 220, 42), f.pixels(340, 200, 220, 10)]);
    await t.until(async () => (await cover()).every(n => n > 0), "滚动区内外都有积雪");
    const before = await cover();
    await page.evaluate(() => {
      let left = 0;
      f.move = () => {
        f.track.scrollLeft = 1 + (left++ % 70);
        f.raf = requestAnimationFrame(f.move);
      };
      f.move();
    });
    try {
      await t.until(async () => (await cover())[0] === 0, "移动中不在滞后的坐标绘制顶边积雪");
      t.eq((await cover())[1], before[1], "不影响静止区域的积雪");
    } finally {
      await page.evaluate(() => { cancelAnimationFrame(f.raf); f.track.scrollLeft = 0; });
    }
    await t.until(async () => (await cover())[0] === before[0], "回到原位不重置雪量，减少动态时也会恢复");
    t.ok(await frozen(page), "静止后无需循环绘制");
  },

  "整页缩放、容器偏移、横向裁剪和滚动": async t => {
    const page = await mount(t);
    await page.evaluate(() => {
      document.documentElement.style.zoom = "0.8";
      f.front.style.left = "20px";
      f.track = f.div(f.root, "position:absolute;left:140px;top:64px;width:200px;height:112px;overflow:auto");
      f.track.append(f.a);
      f.a.style.cssText = "position:absolute;left:0;top:46px;width:440px;height:60px";
      f.a.dataset.snow = "main";
      f.a.dataset.snowCube = "";
    });
    await page.waitForFunction(() => f.pixels(120, 101, 200, 9) && !f.pixels(0, 101, 120, 9));
    t.eq(await page.evaluate(() => f.pixels(320, 60, 300, 60)), 0, "右边未露出的积雪和小景被裁剪");
    await page.evaluate(() => { f.track.scrollLeft = 240; });
    await page.waitForFunction(() => f.pixels(259, 78, 46, 26) > 50);
    t.eq(await page.evaluate(() => f.pixels(0, 60, 120, 60)), 0, "滚到右端后左侧仍裁剪");
    await page.evaluate(() => { f.track.style.transform = "translateX(90px)"; });
    await page.waitForFunction(() => f.pixels(349, 78, 46, 26) > 50 && !f.pixels(259, 78, 46, 26));
  },

  "缩放不是整数倍时，小方块逐格对齐画布像素，没有透出底色的接缝": async t => {
    const page = await mount(t);
    await page.evaluate(() => { f.a.dataset.snowCube = ""; });
    // 整页缩放和系统缩放在画布里是同一个倍数。小方块的左边在 201，150% 时落在半个像素上
    for (const zoom of [1.25, 1.5, 1.75]) {
      await page.evaluate(z => { document.documentElement.style.zoom = z; }, zoom);
      let seams;
      await t.until(async () => (seams = await page.evaluate(z => {
        const src = f.front.querySelector("canvas");
        if (src.width !== Math.ceil(640 * z)) return "画布还没有换尺寸";
        const dst = document.createElement("canvas");
        dst.width = src.width;
        dst.height = src.height;
        const ctx = dst.getContext("2d");
        ctx.drawImage(src, 0, 0);
        // 只数中间每一格都填满的那几行，四周各让开一格
        const x = Math.ceil(204 * z), y = Math.ceil(95 * z);
        const data = ctx.getImageData(x, y, Math.floor(230 * z) - x, Math.floor(107 * z) - y).data;
        let n = 0;
        for (let i = 3; i < data.length; i += 4) if (data[i] < 255) n++;
        return n;
      }, zoom)) === 0, () => `缩放 ${zoom}：小方块里不该有半透明的像素，现在是 ${seams}`);
    }
  },

  "按层的实际位置和缩放换算指针。挖空时洞顶保留，移开后回填": async t => {
    const page = await open(t, "no-preference");
    const pos = await page.evaluate(async () => {
      const { mountSnow } = await import("/js/shell/snow.js");
      document.documentElement.style.zoom = "0.8";
      f.snow = mountSnow({ ...f.options, initial: 1, flat: true });
      const b = f.back.getBoundingClientRect();
      const k = b.width / f.back.offsetWidth;
      f.grain = depth => f.pixels(158, f.back.firstElementChild.offsetHeight - depth - 2, 4, 4, f.back);
      return { x: b.left + 160 * k, y: b.bottom - 42 * k };
    });
    await page.waitForFunction(() => f.grain(42) && f.grain(75));
    await page.mouse.move(pos.x, pos.y);
    await page.waitForFunction(() => !f.grain(42) && f.grain(75));
    await page.mouse.move(pos.x + 100, pos.y);
    await page.waitForFunction(() => f.grain(42));
  },

  "一直开着也留得住雪丘。从积满开始，四十分钟后沉下去一截，高低起伏还在": async t => {
    const page = await open(t);
    const full = 400 * 0.31, heights = await fastForward(page, 40, { initial: 1, flat: true });
    const average = heights.reduce((sum, h) => sum + h, 0) / heights.length, relief = Math.max(...heights) - Math.min(...heights);
    t.ok(average < full * 0.75, `应当沉下去：平均 ${Math.round(average)} 像素，积满是 ${full}`);
    t.ok(average > full * 0.3 && relief > full * 0.25, `雪丘应当还在：平均 ${Math.round(average)} 像素，高低相差 ${relief} 像素`);
  },

  "光标停在积雪里不动，过一会儿雪自己合上，上方不会独自越堆越高": async t => {
    const page = await open(t);
    const heights = await fastForward(page, 20, { rest: { x: 200, y: 370 } });
    const at = Math.floor(200 / 640 * heights.length), column = Math.max(...heights.slice(at - 1, at + 2));
    const beside = [...heights.slice(at - 8, at - 3), ...heights.slice(at + 4, at + 9)], level = beside.reduce((sum, h) => sum + h, 0) / beside.length;
    t.ok(column - level < 25, `光标上方 ${column} 像素，两旁平均 ${Math.round(level)} 像素`);
  },

  "没有离屏画布时沿用同一套动效，跟随元素动画，隐藏容器可重新显示": async t => {
    const page = await open(t, "no-preference");
    await page.evaluate(async () => {
      const { mountSnow } = await import("/js/shell/snow.js");
      f.a.dataset.snowCube = "";
      HTMLCanvasElement.prototype.transferControlToOffscreen = undefined;
      f.snow = mountSnow(f.options);
    });
    await page.waitForFunction(() => f.pixels(197, 80, 38, 26) > 120);
    t.eq(page.workers().length, 0, "运行在主线程");
    await page.evaluate(() => {
      const animation = f.a.animate([{ transform: "translateX(0)" }, { transform: "translateX(300px)" }],
        { duration: 1200, fill: "both" });
      animation.pause();
      animation.currentTime = 600;
      f.animation = animation;
    });
    await page.waitForFunction(() => f.pixels(347, 80, 38, 26) > 120 && f.pixels(197, 80, 38, 26) < 80);
    await page.evaluate(() => f.animation.finish());
    await page.waitForFunction(() => f.pixels(497, 80, 38, 26) > 120 && f.pixels(347, 80, 38, 26) < 80);
    await page.evaluate(() => { f.host.hidden = true; });
    t.ok(await frozen(page), "容器不可见时停止");
    await page.evaluate(() => { f.host.hidden = false; });
    await page.waitForFunction(() => f.saved !== f.shot());
    await page.evaluate(() => f.snow.pause());
    t.ok(await frozen(page), "主线程路径可以暂停");
    await page.evaluate(() => f.snow.destroy());
  },

  "重复挂载、无前层和卸载。恢复 DOM，取消监听和观察器": async t => {
    const page = await open(t, "no-preference");
    const check = await page.evaluate(async () => {
      const { mountSnow } = await import("/js/shell/snow.js");
      f.before = f.host.outerHTML;
      const add = EventTarget.prototype.addEventListener;
      const { MutationObserver: MO, ResizeObserver: RO } = window;
      f.handlers = [];
      f.observers = new Set();
      const track = Base => class extends Base {
        observe(...args) { f.observers.add(this); return super.observe(...args); }
        disconnect() { f.observers.delete(this); super.disconnect(); }
      };
      EventTarget.prototype.addEventListener = function (type, fn, opts) {
        f.handlers.push(opts?.signal);
        return add.call(this, type, fn, opts);
      };
      window.MutationObserver = track(MO);
      window.ResizeObserver = track(RO);
      try {
        const old = mountSnow(f.options);
        f.snow = mountSnow({ back: f.back, root: f.root });
        old.destroy();
        old.resume();
      } finally {
        EventTarget.prototype.addEventListener = add;
        window.MutationObserver = MO;
        window.ResizeObserver = RO;
      }
      const nodes = [...f.host.querySelectorAll("canvas")];
      return [nodes.length, f.front.childElementCount, nodes.every(c => c.ariaHidden === "true" &&
        c.tabIndex < 0 && getComputedStyle(c).pointerEvents === "none"), f.handlers.length > 0, f.observers.size];
    });
    t.eq(check, [2, 0, true, true, 2], "只剩新实例，忽略鼠标和键盘");
    await page.waitForFunction(() => f.pixels(40, 100, 220, 10, f.back.lastElementChild) > 0);
    t.eq(await page.evaluate(() => {
      f.snow.destroy();
      f.snow.destroy();
      f.snow.resume();
      return [f.host.outerHTML === f.before, f.handlers.every(s => s?.aborted), f.observers.size];
    }), [true, true, 0], "监听、节点和观察器都清理了");
    await t.until(() => !page.workers().length, "工作线程退出");
  },
};
