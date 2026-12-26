// 窄屏（手机、横过来的手机、竖着的平板）用例的辅助。用法：
//   const { PHONES, openNarrow, audit, checkPage } = require("./narrow");
//   "某页：两种手机上排得下": async t => { for (const v of PHONES) { const page = await openNarrow(t, "#/…", { viewport: v }); await checkPage(t, page, "某页"); } }
// 手机上来的一律是远程（局域网设备、Linux 版的远程管理员），所以 openNarrow 默认把仿真后端摆成非本机；要按本机看的传 local: true。
//
// audit 量的是眼睛看得到的毛病，执行者不看图也能照着改。html、body 的 overflow 是 hidden，量文档的 scrollWidth 看不出溢出，
// 所以一个一个元素拿边界矩形和屏幕比：
//   越界    有字、有图、能点的东西伸出屏幕左右两边（横着滑的条里面的不算；被外框截掉的算「截掉」）
//   截掉    能点的东西或字被外框切掉了一截，又滑不过去
//   竖条    字被挤成一两个字一行
//   藏着    能点的东西是全透明的（多半只在鼠标悬停时才现身，手指没有悬停）
//   太小    能点的东西按得到的地方不到 30 见方（整张卡片都能点、名字只是其中一处链接的不算）
//   叠字    两处不相干的字画在了同一块地方（贴在屏幕上的胶囊、标签条、保存条不算）
//   压住    能点的东西正中间那一点点不到（被别的东西盖着）。只查滚到看得见的那些
"use strict";

const PHONES = [{ width: 375, height: 812 }, { width: 412, height: 915 }];
const SMALL = { width: 320, height: 640 };
const LANDSCAPE = { width: 812, height: 375 };
const TABLET = { width: 768, height: 1024 };

/* 软键盘：无头浏览器里没有，用假的可视区域代替。传给 openNarrow 的 setup，之后 page.evaluate(() => __setKb(320)) 就是弹出 320 高的键盘
   （只缩可视区域，同安卓 Chrome 108 起和 iOS Safari）；另一种「页面被压矮」的直接 page.setViewportSize。 */
const fakeKeyboard = ctx => ctx.addInitScript(() => {
  let kb = 0;
  const vv = new EventTarget();
  const get = fn => ({ get: fn, enumerable: true });
  Object.defineProperties(vv, { height: get(() => innerHeight - kb), width: get(() => innerWidth), offsetTop: get(() => 0), offsetLeft: get(() => 0), scale: get(() => 1) });
  Object.defineProperty(window, "visualViewport", { configurable: true, value: vv });
  addEventListener("resize", () => vv.dispatchEvent(new Event("resize")));
  window.__setKb = n => { kb = n; vv.dispatchEvent(new Event("resize")); };
});

/* 手指：按下 at（{ x, y }），依次挪到 path 里的几处，按住 hold 毫秒再松开。page.touchscreen 只会点一下，长按和拖要自己发。 */
async function touch(t, page, at, { path = [], hold = 40 } = {}) {
  const cdp = await t.ctx.newCDPSession(page);
  const send = (type, p) => cdp.send("Input.dispatchTouchEvent", { type, touchPoints: p ? [p] : [] });
  await send("touchStart", at);
  for (const p of path) { await page.waitForTimeout(16); await send("touchMove", p); }
  await page.waitForTimeout(hold);
  await send("touchEnd");
  await cdp.detach();
}

async function openNarrow(t, hash = "#/", { local = false, state = {}, ...o } = {}) {
  await t.state({ local, ...state });
  const page = await t.open(hash, { viewport: PHONES[0], mobile: true, ...o });
  await page.waitForFunction(() => document.documentElement.hasAttribute("data-narrow"));
  await page.waitForSelector("#pages > .pg:not([inert])");
  return page;
}

/* 在页面里跑：返回 [{ kind, what, detail }]。root 只查这个选择器里面的（默认整个 body）。 */
function auditInPage({ root, minTap, atEnd }) {
  const W = document.documentElement.clientWidth, H = document.documentElement.clientHeight;
  const out = [], seen = new Set();
  const TAP = 'button, a[href], input, textarea, select, [role="button"], [role="link"], [role="switch"], [role="tab"], [role="radio"], [role="checkbox"], [role="menuitem"], [role="option"]';
  const name = el => {
    const cls = typeof el.className === "string" && el.className.trim() ? "." + el.className.trim().split(/\s+/).join(".") : "";
    const txt = (el.getAttribute("aria-label") || el.textContent || "").replace(/\s+/g, " ").trim().slice(0, 24);
    return el.tagName.toLowerCase() + (el.id ? "#" + el.id : "") + cls + (txt ? `「${txt}」` : "");
  };
  const put = (kind, el, detail) => {
    const key = kind + name(el);
    if (seen.has(key)) return;
    seen.add(key);
    out.push({ kind, what: name(el), detail });
  };
  const shown = el => el.checkVisibility({ visibilityProperty: true }) && !el.closest("[inert]");
  const sr = el => el.closest(".k-sr") || getComputedStyle(el).clipPath === "inset(50%)";
  // 往外找：横着能滑的容器（里面伸出去是应该的），或者把它切掉的容器
  const clipOf = el => {
    const r = el.getBoundingClientRect();
    for (let p = el.parentElement; p && p !== document.body; p = p.parentElement) {
      const s = getComputedStyle(p);
      if (s.position === "fixed" && p === el) break;
      if (/(auto|scroll)/.test(s.overflowX) && p.scrollWidth > p.clientWidth + 1 && !p.classList.contains("pg") && !p.classList.contains("k-dlg")) return { slide: true };
      if (s.overflowX !== "visible") {
        const b = p.getBoundingClientRect();
        if (r.right > b.right + 1 || r.left < b.left - 1) return { cut: p, by: Math.round(Math.max(r.right - b.right, b.left - r.left)) };
      }
      if (s.position === "fixed") break;
    }
    return {};
  };
  const texts = []; // [{ el, rects }]：每处字真正占的地方，最后两两比
  const floating = el => {
    for (let p = el; p && p !== document.body; p = p.parentElement) if (/fixed|sticky/.test(getComputedStyle(p).position)) return p;
    return null;
  };
  // 去掉被自己滚的框（终端、弹窗里的列表）藏起来的部分，剩下看得见的那块
  const seenBox = el => {
    const r = el.getBoundingClientRect();
    const b = { left: r.left, right: r.right, top: r.top, bottom: r.bottom };
    for (let p = el.parentElement; p && p !== document.body && !p.classList.contains("pg"); p = p.parentElement) {
      if (getComputedStyle(p).overflowY === "visible") continue;
      const q = p.getBoundingClientRect();
      b.left = Math.max(b.left, q.left); b.right = Math.min(b.right, q.right);
      b.top = Math.max(b.top, q.top); b.bottom = Math.min(b.bottom, q.bottom);
    }
    return b;
  };
  const all = document.querySelector(root) ? document.querySelectorAll(root + ", " + root + " *") : [];
  for (const el of all) {
    if (el.closest("svg") && el.tagName.toLowerCase() !== "svg") continue;
    if (!shown(el) || sr(el)) continue;
    const r = el.getBoundingClientRect();
    if (r.width < 1 || r.height < 1) continue;
    const own = [...el.childNodes].filter(n => n.nodeType === 3 && n.nodeValue.trim());
    const tap = el.matches(TAP);
    const pic = /^(img|canvas|svg|video)$/i.test(el.tagName);
    if (!own.length && !tap && !pic) continue;
    const st = getComputedStyle(el);

    let op = 1;
    for (let p = el; p && p !== document.body; p = p.parentElement) op *= parseFloat(getComputedStyle(p).opacity);
    if (op < 0.05) {
      if (tap && !el.matches('[aria-hidden="true"]') && st.pointerEvents !== "none") put("藏着", el, "全透明，点得到却看不见");
      continue;
    }

    const c = clipOf(el);
    if (!c.slide) {
      if (c.cut && !(st.textOverflow === "ellipsis")) put("截掉", el, `被 ${name(c.cut).slice(0, 60)} 切掉 ${c.by}px`);
      else if (!c.cut && (r.right > W + 1 || r.left < -1)) put("越界", el, `左 ${Math.round(r.left)} 右 ${Math.round(r.right)}，屏宽 ${W}`);
    }
    // 字：真的占了多宽多少行（元素自己的宽可能是撑开的）
    if (own.length && !pic) {
      const range = document.createRange();
      let chars = 0, lines = 0, wide = 0;
      for (const n of own) {
        range.selectNodeContents(n);
        const rects = [...range.getClientRects()].filter(x => x.width > 0);
        chars += n.nodeValue.trim().length;
        lines += new Set(rects.map(x => Math.round(x.top))).size;
        wide = Math.max(wide, ...rects.map(x => x.width));
      }
      if (!c.slide && !floating(el)) {
        const b = seenBox(el);
        const rects = own.flatMap(n => { range.selectNodeContents(n); return [...range.getClientRects()]; })
          .map(x => ({ l: Math.max(x.left, b.left), r: Math.min(x.right, b.right), t: Math.max(x.top, b.top), b: Math.min(x.bottom, b.bottom) })).filter(x => x.r - x.l > 3 && x.b - x.t > 3);
        if (rects.length) texts.push({ el, rects });
      }
      const fs = parseFloat(st.fontSize);
      if (chars >= 4 && lines >= 3 && wide < fs * 2.6) put("竖条", el, `${chars} 个字挤成 ${lines} 行，最宽 ${Math.round(wide)}px`);
      if (st.whiteSpace.startsWith("nowrap") && st.overflowX !== "visible" && st.textOverflow !== "ellipsis" && !/(auto|scroll)/.test(st.overflowX) && el.scrollWidth > el.clientWidth + 1)
        put("截掉", el, `字比自己的框宽 ${el.scrollWidth - el.clientWidth}px，又没有省略号`);
    }
    if (tap && !el.matches('[aria-hidden="true"]')) {
      // 按得到的大小：自己的框，加上 ::before 往外撑的那一圈（kit.css 给小图标键用的办法）。
      // 自己要裁字的（overflow 不是 visible）撑出去的会被一起裁掉，点不到，不算
      let w = r.width, hh = r.height;
      for (const ps of st.overflowX === "visible" && st.overflowY === "visible" ? ["::before", "::after"] : []) {
        const b = getComputedStyle(el, ps);
        if (b.content === "none" || b.position !== "absolute") continue;
        const px = k => parseFloat(b[k]) || 0;
        if (px("top") < 0 && px("bottom") < 0) hh = Math.max(hh, r.height - px("top") - px("bottom"));
        if (px("left") < 0 && px("right") < 0) w = Math.max(w, r.width - px("left") - px("right"));
      }
      let inBig = false; // 外面套着更大一块也能点的（卡片、整行、点哪儿都进输入框的框）
      for (let p = el.parentElement, i = 0; p && i < 6; p = p.parentElement, i++) {
        const b = p.getBoundingClientRect();
        if (b.height >= minTap && b.width >= minTap && b.height < 400 && /pointer|text/.test(getComputedStyle(p).cursor)) { inBig = true; break; }
      }
      const inText = st.display === "inline" || (inBig && /^(A|INPUT|TEXTAREA)$/.test(el.tagName)); // 正文里的链接也不算
      if (!inText && !el.closest("label, .k-field-box, .k-step, .wnav-dots") && (hh < minTap - 0.5 || w < minTap - 0.5)) put("太小", el, `${Math.round(w)}×${Math.round(hh)}`);
      const x = r.left + r.width / 2, y = r.top + r.height / 2;
      const sb = seenBox(el); // 在自己滚的框里、眼下滚到外面去的不算
      if (x > 0 && x < W && y > 0 && y < H && x > sb.left && x < sb.right && y > sb.top && y < sb.bottom && !c.slide && !c.cut) {
        const hit = document.elementFromPoint(x, y);
        // 吸在上下两头的东西压着滚过去的内容是正常的，滚一下就出来。已经滚到底了还压在贴底的东西下面，那就永远点不到
        const dock = hit && hit.closest(atEnd ? ".k-side" : "#dock, #wnav, .k-side, .k-sbar, .k-dlg-acts");
        if (hit && hit !== el && !el.contains(hit) && !hit.contains(el) && !dock) put("压住", el, `正中间点到的是 ${name(hit)}`);
      }
    }
  }
  for (let i = 0; i < texts.length; i++) {
    for (let j = i + 1; j < texts.length; j++) {
      const a = texts[i], b = texts[j];
      if (a.el.contains(b.el) || b.el.contains(a.el)) continue;
      const hit = a.rects.some(x => b.rects.some(y => Math.min(x.r, y.r) - Math.max(x.l, y.l) > 3 && Math.min(x.b, y.b) - Math.max(x.t, y.t) > 6));
      if (hit) put("叠字", b.el, `和 ${name(a.el)} 画在一起`);
    }
  }
  return out;
}

/** 等进场、换页、滑动这些动效放完（转圈、骨架这种不停的不等），最多一秒半：放到一半的东西是半透明的、位置也不对。 */
const settle = page => page.evaluate(() => {
  const running = document.getAnimations().filter(a => a.playState === "running" && a.effect && a.effect.getComputedTiming().endTime < 5000);
  return Promise.race([Promise.allSettled(running.map(a => a.finished)), new Promise(r => setTimeout(r, 1500))]).then(() => null);
});

const audit = async (page, { root = "body", minTap = 30, atEnd = false } = {}) => {
  await settle(page);
  return page.evaluate(auditInPage, { root, minTap, atEnd });
};

/** 查一页：没有越界、截掉、竖条、太小、压住；再滚到底看一遍（底下的内容不能永远藏在胶囊后面）。ignore：允许的毛病（对「类别 名字」匹配的正则）。 */
async function checkPage(t, page, title, { root, minTap, ignore = null, scroll = true } = {}) {
  const v = page.viewportSize();
  const where = `${title}（${v.width}×${v.height}）`;
  const check = async (when, atEnd) => {
    const bad = (await audit(page, { root, minTap, atEnd })).filter(x => !ignore || !ignore.test(`${x.kind} ${x.what}`));
    t.ok(!bad.length, `${where}${when}有 ${bad.length} 处排不下：\n` + bad.map(x => `  ${x.kind}  ${x.what}  ${x.detail}`).join("\n"));
  };
  await check("", false);
  if (!scroll) return;
  // 滚到真的底：滚到底边会自动取下一批的列表，取完再接着滚
  let tall = -1;
  for (let i = 0; i < 12; i++) {
    const r = await page.evaluate(() => {
      const pg = document.querySelector("#pages > .pg:not([inert])");
      const before = pg.scrollTop;
      pg.scrollTop = pg.scrollHeight;
      return { left: pg.scrollLeft, h: pg.scrollHeight, moved: pg.scrollTop !== before };
    });
    t.ok(r.left === 0, where + "页面被横着滚开了");
    // 内容不满一屏或已经在底部时没有滚动事件，仍需执行下方的底部遮挡检查。
    if (!r.moved || r.h === tall) break;
    tall = r.h;
    await page.waitForTimeout(250);
  }
  await check("滚到底以后", true);
}

module.exports = { PHONES, SMALL, LANDSCAPE, TABLET, openNarrow, fakeKeyboard, settle, audit, checkPage, touch };
