/* 下雪（界面草图用，2026-12-26）。仿的是 Claude 桌面版 Claude Code 页节日里的样子：细小的雪粒落满整个窗口，
   落到界面元素的顶边就停住、慢慢堆起来，输入框的角上站一个像素雪人。这里换成 MineDeck 的首页：
   雪粒在面板后面落，不盖住任何文字；字标、概览条、卡片、底部胶囊这些元素的顶边各积一层雪；概览条右上角站一个雪人和 MineDeck 的小方块。

   用法：MDSnow.start({ targets: [{ sel, max, kind }], titlebar, vignette, seed, density, stage })，MDSnow.stop()，MDSnow.toggle()。
   怎么画：
   - 两张画布。底下那张铺满窗口、压在页面底色上面、所有内容下面，雪粒和积雪都画在这里，所以面板自然挡住落到它后面的雪粒。
     上面那张压在内容上面、胶囊和浮层下面，只画两样：标题栏那一条里的雪粒（标题栏是半透明加模糊的，雪粒落在它后面会糊掉），
     和像素画上的雪（要盖住字的黑描边，见下）。
   - 积雪是一列一列的高度（一列 1 像素）。雪粒穿过某个元素顶边时，有一部分落下来、加在最低的邻近一列上，其余的当作离得更远、从面板后面落过去。
     另外每个元素按宽度匀速补一点：看得见的雪粒大半被上面的元素接走了，只靠它们，下面几排永远积不起来。
   - 圆角上太陡的地方不积（坡度超过约 37 度）。像素画（字标、爱心）按它自己的格子积，画成一格一格的白方块：
     第一格盖在字顶上那一行黑描边上，雪就直接压着字面；留着描边的话，深色底上描边和底色分不出来，雪像是悬在字上面。
     雪的最下面留一像素的灰蓝，白字（DECK）上也分得出哪里是雪。
   - 元素的位置每一帧现量，页面滚动、横排滑动、爱心跳动时积雪跟着走。
   - 系统开了「减少动态」时不下雪粒，只留积满的雪和雪人。
   写进程序时要另外处理的（草图里没有做）：窗口收进托盘或不在前台时停下；雪粒改用合成器上的动画、积雪隔一两秒才重画一次，
   主线程就不用每帧都算（草图是每帧整张重画，实测占用见 docs/日志 里这份草图的记录）。 */
(function (root) {
  "use strict";

  // 可重复的随机数：每次打开、每次截图看到的积雪形状都一样，方便对着图讨论
  function rng(seed) {
    let s = seed >>> 0;
    return () => {
      s = (s + 0x6D2B79F5) >>> 0;
      let t = Math.imul(s ^ (s >>> 15), 1 | s);
      t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t;
      return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
    };
  }
  const hash = n => { n = Math.imul((n | 0) ^ ((n | 0) >>> 16), 0x45d9f3b); n = Math.imul(n ^ (n >>> 16), 0x45d9f3b); return ((n ^ (n >>> 16)) >>> 0) / 4294967296; };
  const smooth = t => t * t * (3 - 2 * t);
  const noise = x => { const i = Math.floor(x), f = x - i; return hash(i) + (hash(i + 1) - hash(i)) * smooth(f); };
  const clamp = (v, a, b) => v < a ? a : v > b ? b : v;
  const isNum = v => v === v; // 不能积雪的列记成 NaN

  // 深色底上雪是白的；浅色底上白雪粒看不见，雪粒改用偏蓝的灰，积雪照旧是白的、外面描一圈同色的细线
  const PALETTE = {
    dark: { flake: "255,255,255", pile: "#ffffff", edge: "", shade: "#a9b7cd" },
    light: { flake: "112,128,146", pile: "#ffffff", edge: "rgba(84,108,134,.62)", shade: "#aebccf" },
  };

  // 雪人：自己画的 11×15 格，一格 2 像素。礼帽、胡萝卜鼻子、红围巾、两颗煤球扣子
  const SNOWMAN = [
    "....HHH....",
    "....HHH....",
    "...HHHHH...",
    "...WWWWW...",
    "...WEWEW...",
    "...WWWNN...",
    "...WWWWW...",
    "..RRRRRRR..",
    ".AWWWWWWWA.",
    "A.WWWCWWW.A",
    "..WWWWWWW..",
    ".WWWWCWWWW.",
    ".WWWWWWWWW.",
    ".SWWWWWWWS.",
    "..SSSSSSS..",
  ];
  const SPRITE_COLORS = { H: "#23272e", W: "#ffffff", S: "#cddaea", E: "#23272e", N: "#f08a2e", C: "#3a4049", R: "#d9534a", A: "#7a5230" };
  const SPRITE_ON_DARK = { H: "#7d8798", A: "#b07b4f" }; // 深色底上礼帽和树枝手臂换浅一档，不然和底色糊在一起
  // 小方块头顶的雪：盖在程序图标（16 格的等距方块）顶面的上半截，下面的草绿还露着
  const CUBE_SNOW = [
    ".......WW.......",
    ".....WWWWWW.....",
    "...WWWWWWWWWW...",
    "..SWWWWWWWWWWS..",
    "....SSWWWWSS....",
  ];
  const CELL = 2;

  let S = null; // 正在下的这一场

  function mkCanvas(id, z, fixed) {
    const c = document.createElement("canvas");
    c.id = id;
    c.setAttribute("aria-hidden", "true");
    c.style.cssText = `position:${fixed ? "fixed" : "absolute"};left:0;top:0;z-index:${z};pointer-events:none;`;
    return c;
  }

  // 圆角矩形顶边的样子：base[j] 是第 j 列的顶边比元素最高处低多少像素；不能积雪的列记 NaN
  function roundBase(el, w, h) {
    const cs = getComputedStyle(el);
    const r = clamp(parseFloat(cs.borderTopLeftRadius) || 0, 0, Math.min(w, h) / 2);
    // 连续曲率圆角（corner-shape: superellipse(k)）：曲线是 |x|^n + |y|^n = 1，n = 2^k；普通圆弧 n = 2
    const m = /superellipse\(([\d.]+)\)/.exec(cs.getPropertyValue("corner-top-left-shape") || "");
    const n = m ? Math.pow(2, parseFloat(m[1])) : 2;
    const base = new Float32Array(w);
    for (let j = 0; j < w; j++) {
      const x = j + 0.5, d = Math.min(x, w - x); // 离最近一侧边的距离
      if (d >= r) { base[j] = 0; continue; }
      const u = 1 - d / r;
      base[j] = r * (1 - Math.pow(1 - Math.pow(u, n), 1 / n));
    }
    // 太陡的地方雪待不住：相邻两列高差超过 0.75 像素（约 37 度）的不积
    const steep = new Uint8Array(w);
    for (let j = 0; j < w; j++) steep[j] = Math.abs(base[Math.min(w - 1, j + 1)] - base[Math.max(0, j - 1)]) / 2 > 0.75 ? 1 : 0;
    for (let j = 0; j < w; j++) if (steep[j]) base[j] = NaN;
    return base;
  }

  // 像素画（一格一格的 <rect> 拼成的 SVG：字标、爱心）：每一列从上往下数第一个有颜色的格子就是顶边
  function pixelBase(svg, w) {
    const vb = svg.viewBox.baseVal, k = w / (vb && vb.width ? vb.width : w);
    const base = new Float32Array(w).fill(NaN);
    for (const r of svg.querySelectorAll("rect")) {
      const x0 = Math.round(+r.getAttribute("x") * k), x1 = Math.round((+r.getAttribute("x") + +r.getAttribute("width")) * k), y = +r.getAttribute("y") * k;
      for (let j = Math.max(0, x0); j < Math.min(w, x1); j++) if (!(base[j] <= y)) base[j] = y;
    }
    return { base, cell: k }; // cell：一格多少像素，积雪照这个格子画
  }

  // 一个元素顶上的雪：h 是每列现在的高度，cap 是每列最多能积多高
  function buildPile(t, el, w, hgt, seedFrac, bump) {
    const px = t.kind === "pixel" ? pixelBase(el, w) : null;
    const base = px ? px.base : roundBase(el, w, hgt);
    const cap = new Float32Array(w), h = new Float32Array(w);
    const off = hash(t.id * 977 + 13) * 1000;
    let j = 0, land = 0;
    while (j < w) {
      if (!isNum(base[j])) { j++; continue; }
      let e = j;
      while (e < w && isNum(base[e]) && Math.abs(base[e] - base[Math.max(j, e - 1)]) <= 1.5) e++;
      const run = e - j, taper = Math.max(2, Math.min(8, run / 3));
      for (let c = j; c < e; c++) {
        const d = Math.min(c - j, e - 1 - c) + 0.5;
        const env = smooth(clamp(d / taper, 0, 1)); // 每一段两头收薄
        // 一段薄、一段鼓起一个缓包：全是一样厚的话看着像一条白边，不像雪
        // 很短的一段（爱心的两瓣、字的一笔）不留空：本来就窄，赶上薄的那一段就什么都没有了
        const lump = Math.max(run < 24 ? 0.75 : 0, smooth(clamp((noise(c / 34 + off) - 0.25) / 0.6, 0, 1)));
        cap[c] = t.max * env * (0.2 + 0.8 * lump) * (0.8 + 0.2 * noise(c / 11 + off * 3));
      }
      land += run;
      j = e;
    }
    const mound = c => bump ? bump.h * Math.exp(-(((c - bump.x) / bump.w) ** 2)) : 0; // 雪人脚下多堆一点，看着是站在雪里
    const R = rng(t.id * 7919 + 5);
    for (let c = 0; c < w; c++) {
      if (!isNum(base[c])) continue;
      cap[c] = Math.max(cap[c], mound(c));
      h[c] = Math.max(cap[c] * seedFrac * (seedFrac >= 1 ? 1 : 0.8 + 0.2 * R()), mound(c) * 0.9);
    }
    for (let c = 1; c < w - 1; c++) if (cap[c] && cap[c - 1] && cap[c + 1]) h[c] = Math.min(cap[c], (h[c - 1] + 2 * h[c] + h[c + 1]) / 4);
    return { base, cap, h, w, land, cell: px ? px.cell : 0, acc: 0 };
  }

  // 一粒雪落在第 c 列：往两边各看 3 列，落到最低的那一列上，再向左右匀一点，堆出来的是缓坡而不是一根根的刺
  function deposit(p, c, vol) {
    if (c < 0 || c >= p.w || !isNum(p.base[c])) return false;
    let best = -1, bestY = -1e9;
    for (let j = Math.max(0, c - 3); j <= Math.min(p.w - 1, c + 3); j++) {
      if (!isNum(p.base[j]) || Math.abs(p.base[j] - p.base[c]) > 1.5 || p.h[j] >= p.cap[j] - 0.05) continue;
      const y = p.base[j] - p.h[j];
      if (y > bestY) { bestY = y; best = j; }
    }
    if (best < 0) return false; // 这一带积满了，这粒雪从后面落过去
    const put = (j, v) => { if (j >= 0 && j < p.w && isNum(p.base[j])) p.h[j] = Math.min(p.cap[j], p.h[j] + v); };
    put(best, vol * 0.5); put(best - 1, vol * 0.25); put(best + 1, vol * 0.25);
    return true;
  }

  function start(cfg) {
    stop();
    // land：雪粒穿过元素顶边时落下来的比例；grain：一粒雪加多少（平方像素）；ambient：每秒每像素宽另补多少粒
    const C = Object.assign({ targets: [], titlebar: "", vignette: null, stage: null, seed: 0.7, density: 1, grain: 6, land: 0.3, ambient: 0.003, fps: 30 }, cfg || {});
    const reduce = matchMedia("(prefers-reduced-motion: reduce)");
    // stage：整页被缩放着放在一个固定大小的框里时（给人看的预览包），画布跟着放进框里，位置按框自己的坐标算
    const stage = C.stage ? document.querySelector(C.stage) : null, host = stage || document.body;
    const back = mkCanvas("md-snow-back", -1, !stage), front = mkCanvas("md-snow-front", C.frontZ || 6, !stage);
    host.prepend(back);
    host.append(front);
    const bctx = back.getContext("2d"), fctx = front.getContext("2d");
    const st = S = { C, back, front, raf: 0, on: true, piles: new Map(), flakes: [], meta: new WeakMap(), dirty: [], frontH: 0, t: 0, last: 0, cube: null, stopFns: [] };

    let W = 0, H = 0, dpr = 1, tbH = 0, pal = PALETTE.dark, ox = 0, oy = 0, k = 1;
    const R = rng(20261226);

    // 把量出来的位置换成画布自己的坐标（没有 stage 时就是窗口坐标）
    const frameOrigin = () => {
      if (!stage) { ox = oy = 0; k = 1; return; }
      const sr = stage.getBoundingClientRect();
      ox = sr.left; oy = sr.top; k = sr.width / stage.offsetWidth || 1;
    };
    const loc = r => ({ left: (r.left - ox) / k, top: (r.top - oy) / k, right: (r.right - ox) / k, bottom: (r.bottom - oy) / k, width: r.width / k, height: r.height / k });

    function theme() {
      const m = /(\d+)[,\s]+(\d+)[,\s]+(\d+)/.exec(getComputedStyle(document.body).backgroundColor) || [0, 0, 0, 0];
      pal = (0.2126 * m[1] + 0.7152 * m[2] + 0.0722 * m[3]) / 255 > 0.55 ? PALETTE.light : PALETTE.dark;
    }

    function spawn(f, anywhere) {
      const q = R();
      // 三档大小：多数是刚看得见的小点，少数大一点、亮一点、落得快一点（离得近）
      f.s = q < 0.55 ? 1 + R() * 0.35 : q < 0.88 ? 1.5 + R() * 0.5 : 2.3 + R() * 0.7;
      f.a = q < 0.55 ? 0.32 + R() * 0.26 : q < 0.88 ? 0.58 + R() * 0.26 : 0.86 + R() * 0.14;
      f.vy = 8 + f.s * 9 + R() * 6;
      f.amp = (3 + R() * 7) * (f.s / 2);
      f.w = 0.5 + R() * 0.7;
      f.ph = R() * Math.PI * 2;
      f.x = R() * (W + 80) - 40;
      f.y = anywhere ? R() * H : -4 - R() * 24;
      f.py = f.y;
    }

    function resize() {
      frameOrigin();
      W = stage ? stage.offsetWidth : root.innerWidth;
      H = stage ? stage.offsetHeight : root.innerHeight;
      dpr = clamp((root.devicePixelRatio || 1) * k, 1, 2);
      const tb = C.titlebar && document.querySelector(C.titlebar);
      tbH = tb ? Math.round(loc(tb.getBoundingClientRect()).bottom) : 0;
      back.width = Math.round(W * dpr); back.height = Math.round(H * dpr);
      back.style.width = W + "px"; back.style.height = H + "px";
      st.frontH = 0; // 上面那张的高度在画的时候按用到哪里再定
      const n = reduce.matches ? 0 : Math.round(W * H / (1280 * 800) * 190 * C.density);
      while (st.flakes.length < n) { const f = {}; spawn(f, true); st.flakes.push(f); }
      st.flakes.length = n;
      theme();
    }

    // 横着滑的一排里的元素：只画露出来的那一段，两头照那一排自己的渐隐淡掉。找一次记下来，渐隐的宽度半秒重读一次
    function scrollerOf(el, now) {
      let m = st.meta.get(el);
      if (!m) {
        m = { sc: null, fl: 0, fr: 0, at: -1e9 };
        for (let a = el.parentElement; a && a !== document.body && a !== stage; a = a.parentElement) {
          const cs = getComputedStyle(a);
          if (cs.overflowX !== "visible" || cs.overflowY !== "visible") { m.sc = a; break; }
        }
        st.meta.set(el, m);
      }
      if (m.sc && now - m.at > 500) {
        const mask = getComputedStyle(m.sc).maskImage || "";
        const lf = /rgb\(0, 0, 0\) (\d+)px, rgb\(0, 0, 0\) calc/.exec(mask), rf = /calc\(100% - (\d+)px\)/.exec(mask);
        m.fl = lf ? +lf[1] : 0; m.fr = rf ? +rf[1] : 0; m.at = now;
      }
      return m;
    }

    // 量出这一帧要积雪的元素。同一个选择器里的第几个元素对应同一堆雪：卡片被重画（换排序、换筛选）以后雪还在
    function collect(now) {
      const out = [];
      C.targets.forEach((t, ti) => {
        document.querySelectorAll(t.sel).forEach((el, i) => {
          const r = loc(el.getBoundingClientRect());
          if (r.width < 8 || r.height < 4 || r.bottom < 0 || r.top > H || r.right < 0 || r.left > W) return;
          const w = Math.round(r.width), key = ti + ":" + i, vig = !!(C.vignette && el.matches(C.vignette.on));
          let p = st.piles.get(key);
          if (!p || p.w !== w) {
            p = buildPile({ id: ti * 100 + i, kind: t.kind, max: t.max }, el, w, r.height, reduce.matches ? 1 : C.seed, vig ? { x: w - C.vignette.inset - 30, w: 26, h: 7 } : null);
            st.piles.set(key, p);
          }
          const m = scrollerOf(el, now);
          let clip = null;
          if (m.sc) { const ar = loc(m.sc.getBoundingClientRect()); clip = { l: ar.left, r: ar.right, fl: m.fl, fr: m.fr }; }
          out.push({ p, r, clip, vig });
        });
      });
      return out;
    }

    // 像素画上的雪：几列并成一格，这一格里平均积了小半格就画一格白方块，积得多的叠两格。
    // 第一格盖在最上面那一行描边上（画在上面那张画布上），最下面一像素是灰蓝的
    function drawCells(ctx, it) {
      const { p, r } = it, x0 = Math.round(r.left), y0 = Math.round(r.top), c = p.cell;
      const cells = [];
      for (let g = 0; g * c < p.w; g++) {
        const a = Math.round(g * c), b = Math.min(p.w, Math.round((g + 1) * c));
        if (!isNum(p.base[a])) continue;
        let sum = 0;
        for (let j = a; j < b; j++) sum += p.h[j];
        const f = sum / (b - a) / c, n = f >= 1.3 ? 2 : f >= 0.45 ? 1 : 0;
        if (n) cells.push([x0 + a, y0 + Math.round(p.base[a]) - Math.round((n - 1) * c), b - a, Math.round(n * c)]);
      }
      if (pal.edge) { ctx.fillStyle = pal.edge; for (const [x, y, w, h] of cells) ctx.fillRect(x - 1, y - 1, w + 2, h + 1); }
      ctx.fillStyle = pal.pile;
      for (const [x, y, w, h] of cells) ctx.fillRect(x, y, w, h);
      ctx.fillStyle = pal.shade;
      for (const [x, y, w, h] of cells) ctx.fillRect(x, y + h - 1, w, 1);
    }

    function drawPile(ctx, it) {
      const { p, r, clip } = it, x0 = Math.round(r.left), y0 = Math.round(r.top);
      const alphaAt = x => !clip ? 1 : clamp(clip.fl ? (x - clip.l) / clip.fl : x >= clip.l ? 1 : 0, 0, 1) * clamp(clip.fr ? (clip.r - x) / clip.fr : x <= clip.r ? 1 : 0, 0, 1);
      const pass = (style, grow) => {
        ctx.fillStyle = style;
        let cur = -1;
        for (let j = 0; j < p.w; j++) {
          const hh = Math.round(p.h[j]);
          if (hh <= 0 || !isNum(p.base[j])) continue;
          const a = Math.round(alphaAt(x0 + j + 0.5) * 8) / 8;
          if (a <= 0) continue;
          if (a !== cur) { if (cur >= 0) ctx.fill(); ctx.beginPath(); ctx.globalAlpha = a; cur = a; }
          // 往下多画 1 像素压到元素后面：圆角上顶边不在整像素上，不多画这一点会露一道缝
          ctx.rect(x0 + j - grow, y0 + Math.floor(p.base[j]) - hh - grow, 1 + grow * 2, hh + 1 + grow);
        }
        if (cur >= 0) ctx.fill();
        ctx.globalAlpha = 1;
      };
      if (pal.edge) pass(pal.edge, 1);
      pass(pal.pile, 0);
    }

    function drawSprite(ctx, rows, x, y, colors) {
      rows.forEach((row, ry) => {
        for (let rx = 0; rx < row.length; rx++) {
          const c = colors[row[rx]];
          if (!c) continue;
          ctx.fillStyle = c;
          ctx.fillRect(x + rx * CELL, y + ry * CELL, CELL, CELL);
        }
      });
    }
    // 浅色底上给白的东西描一圈细线，不然看不出来
    function outlineSprite(ctx, rows, x, y, which) {
      if (!pal.edge) return;
      ctx.fillStyle = pal.edge;
      rows.forEach((row, ry) => { for (let rx = 0; rx < row.length; rx++) if (which.includes(row[rx])) ctx.fillRect(x + rx * CELL - 1, y + ry * CELL - 1, CELL + 2, CELL + 2); });
    }

    function drawVignette(ctx, it) {
      const x0 = Math.round(it.r.right) - C.vignette.inset, y0 = Math.round(it.r.top) + 1;
      const cubeW = 16 * CELL, manW = SNOWMAN[0].length * CELL, manH = SNOWMAN.length * CELL;
      const cubeX = x0 - cubeW, manX = cubeX - manW - 5;
      outlineSprite(ctx, SNOWMAN, manX, y0 - manH, "WS");
      drawSprite(ctx, SNOWMAN, manX, y0 - manH, pal.edge ? SPRITE_COLORS : Object.assign({}, SPRITE_COLORS, SPRITE_ON_DARK));
      if (st.cube && st.cube.complete && st.cube.naturalWidth) {
        ctx.imageSmoothingEnabled = false;
        ctx.drawImage(st.cube, cubeX, y0 - cubeW, cubeW, cubeW);
        outlineSprite(ctx, CUBE_SNOW, cubeX, y0 - cubeW, "WS");
        drawSprite(ctx, CUBE_SNOW, cubeX, y0 - cubeW, SPRITE_COLORS);
      }
    }

    function frame(now) {
      st.raf = 0;
      if (!st.on) return;
      const still = reduce.matches;
      if (!still) st.raf = requestAnimationFrame(frame);
      if (now - st.last < 1000 / (C.fps + 1)) return; // 帧率封顶：雪落得慢，30 帧已经够顺，省下一半的开销
      const dt = Math.min(0.1, st.last ? (now - st.last) / 1000 : 0);
      st.last = now; st.t += dt;
      frameOrigin();
      const items = collect(now);

      if (!still) {
        const wind = 5 * Math.sin(st.t * 0.13) + 2.5 * Math.sin(st.t * 0.41 + 1.7); // 风慢慢换向，整片雪一起飘
        for (const f of st.flakes) {
          f.py = f.y;
          f.y += f.vy * dt;
          f.x += (wind * (0.3 + 0.25 * f.s) + f.amp * f.w * Math.cos(f.ph + st.t * f.w)) * dt;
          let landed = false;
          for (const it of items) {
            if (f.x < it.r.left || f.x >= it.r.right || f.y < it.r.top - 14 || f.py > it.r.top + 14) continue;
            if (it.clip && (f.x < it.clip.l || f.x > it.clip.r)) continue;
            const c = Math.floor(f.x - Math.round(it.r.left)), b = it.p.base[c];
            if (!isNum(b)) continue;
            const surf = Math.round(it.r.top) + Math.floor(b) - (it.p.cell ? 0 : Math.round(it.p.h[c]));
            if (f.py < surf && f.y >= surf) { landed = R() < C.land && deposit(it.p, c, C.grain); break; }
          }
          if (landed || f.y > H + 4 || f.x < -60 || f.x > W + 60) spawn(f, false);
        }
        for (const it of items) { // 按宽度匀速补的那一部分
          const p = it.p;
          p.acc += C.ambient * p.land * dt;
          while (p.acc >= 1) { p.acc -= 1; deposit(p, Math.floor(R() * p.w), C.grain); }
        }
      }

      bctx.setTransform(dpr, 0, 0, dpr, 0, 0);
      bctx.clearRect(0, 0, W, H);
      for (const f of st.flakes) { bctx.fillStyle = `rgba(${pal.flake},${f.a})`; bctx.fillRect(f.x, f.y, f.s, f.s); }
      for (const it of items) if (!it.p.cell) drawPile(bctx, it);
      if (C.vignette) for (const it of items) if (it.vig) drawVignette(bctx, it);

      // 上面那张：只铺到用得着的高度（标题栏和像素画都在窗口上半截），整张铺满的话每帧合成的开销实测多出一半
      let need = tbH;
      for (const it of items) if (it.p.cell) need = Math.max(need, Math.ceil(it.r.bottom) + 4);
      need = Math.min(H, need);
      if (need > st.frontH || need < st.frontH - 120) {
        st.frontH = need;
        front.width = Math.round(W * dpr); front.height = Math.round(need * dpr);
        front.style.width = W + "px"; front.style.height = need + "px";
        st.dirty = [];
      }
      // 只清画过的地方（上一帧的和这一帧的），不整张重画
      fctx.setTransform(dpr, 0, 0, dpr, 0, 0);
      for (const [x, y, w, h] of st.dirty) fctx.clearRect(x, y, w, h);
      st.dirty = tbH ? [[0, 0, W, tbH]] : [];
      for (const f of st.flakes) if (f.y < tbH) { fctx.fillStyle = `rgba(${pal.flake},${f.a})`; fctx.fillRect(f.x, f.y, f.s, f.s); }
      for (const it of items) if (it.p.cell) {
        const box = [Math.floor(it.r.left) - 2, Math.floor(it.r.top - it.p.cell) - 2, Math.ceil(it.r.width) + 4, Math.ceil(it.r.height + it.p.cell) + 4];
        fctx.clearRect(...box);
        st.dirty.push(box);
        drawCells(fctx, it);
      }
    }

    const kick = () => { if (st.on && !st.raf && !document.hidden) { st.last = 0; st.raf = requestAnimationFrame(frame); } };
    const onResize = () => { resize(); kick(); };
    const onVis = () => { if (document.hidden) { cancelAnimationFrame(st.raf); st.raf = 0; } else kick(); };
    root.addEventListener("resize", onResize);
    document.addEventListener("visibilitychange", onVis);
    document.addEventListener("scroll", kick, true); // 「减少动态」时不循环，滚动以后补画一帧，积雪跟着元素走
    reduce.addEventListener("change", onResize);
    st.stopFns.push(() => { root.removeEventListener("resize", onResize); document.removeEventListener("visibilitychange", onVis); document.removeEventListener("scroll", kick, true); reduce.removeEventListener("change", onResize); });
    st.kick = kick;

    if (C.vignette && C.vignette.cube) { st.cube = new Image(); st.cube.onload = kick; st.cube.src = C.vignette.cube; }
    resize();
    kick();
    return st;
  }

  function stop() {
    if (!S) return;
    cancelAnimationFrame(S.raf);
    S.on = false;
    S.stopFns.forEach(f => f());
    S.back.remove(); S.front.remove();
    S = null;
  }

  // 标题栏上的雪花键：关掉以后雪粒、积雪、雪人一起收起来，再点接着下（积雪还在）
  function toggle() {
    if (!S) return false;
    S.on = !S.on;
    S.back.style.display = S.front.style.display = S.on ? "" : "none";
    if (S.on) S.kick(); else { cancelAnimationFrame(S.raf); S.raf = 0; }
    return S.on;
  }

  root.MDSnow = { start, stop, toggle, get on() { return !!(S && S.on); } };
})(window);
