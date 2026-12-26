// 节日飘雪的接入（js/shell/season.js）：什么时候下、在哪一页下、什么时候停、开关记不记得住。
// 画的那部分（js/shell/snow.js、js/lib/snow-field.js）的用例在 snow.test.js。
// 下不下由宿主按日期定、注入 window.__MD_SEASON；测试里的假宿主不给这个值，要下雪的用例自己给。
"use strict";

const SNOWING = ctx => ctx.addInitScript(() => { window.__MD_SEASON = "snow"; });

async function open(t, o = {}) {
  const page = await t.open("#/", { host: true, ...o });
  await page.waitForSelector(".hm-strip");
  return page;
}

// 现在的样子：开关、两层、画布、外壳打的标记、记下的偏好
const look = page => page.evaluate(() => {
  const btn = document.querySelector(".tb-snow"), layers = [...document.querySelectorAll(".fx-snow")];
  return {
    btn: btn ? [btn.getAttribute("aria-pressed"), btn.dataset.tip] : null,
    layers: layers.map(el => (el.classList.contains("fx-snow-back") ? "back" : "front") + (el.classList.contains("is-away") ? " away" : "")),
    canvases: document.querySelectorAll(".fx-snow canvas").length,
    dock: document.getElementById("dock").hasAttribute("data-snow"),
    keys: document.querySelector(".tb-win").hasAttribute("data-snow-shade"),
    pref: localStorage.getItem("amh_snow"),
  };
});
// 这一次打开页面以来请求过哪些和下雪有关的文件（接入的、画的两份、样式）
const fetched = page => page.evaluate(() => performance.getEntriesByType("resource")
  .map(e => new URL(e.name).pathname).filter(p => /\/(shell\/season|shell\/snow|lib\/snow-field)\.js$|\/parts\/snow\.css$/.test(p)).sort());
const shot = page => page.evaluate(() => Array.from(document.querySelectorAll(".fx-snow canvas"), c => c.toDataURL()).join());
// 画面还在不在变：隔一会儿取两次比
async function moving(page) {
  const a = await shot(page);
  await page.waitForTimeout(300);
  return a !== await shot(page);
}
const snowing = (t, page, what) => t.until(() => moving(page), what, 6000);
async function still(t, page, what) {
  await page.waitForTimeout(250); // 等已经排上的那一帧画完
  t.eq(await moving(page), false, what);
}

module.exports = {
  "日子没到：窗口版里没有开关、没有画布，下雪的脚本和样式都没有请求；首页的标记在但没有作用": async t => {
    const page = await open(t);
    await page.waitForTimeout(400);
    t.eq(await look(page), { btn: null, layers: [], canvases: 0, dock: false, keys: false, pref: null }, "什么都没有加");
    t.eq(await fetched(page), [], "没有请求下雪的文件");
    t.eq(await page.evaluate(() => [document.querySelector(".hm-strip").dataset.snow, document.querySelector(".hm-strip").hasAttribute("data-snow-cube"),
      document.querySelectorAll(".hm-lc[data-snow]").length > 0, document.querySelector(".hm-mark").hasAttribute("data-snow-shade")]),
    ["main", true, true, true], "首页自己打了标记");
  },

  "浏览器里不下：就算有人给了宿主的那个值也不管用": async t => {
    const page = await t.open("#/", { setup: SNOWING });
    await page.waitForSelector(".hm-strip");
    await page.waitForTimeout(400);
    t.eq([await page.evaluate(() => [!!document.querySelector(".tb-snow"), document.querySelectorAll(".fx-snow").length]), await fetched(page)], [[false, 0], []], "没有开关、没有层、没有请求");
  },

  "日子到了：首页下雪，后层排在最前、前层在内容上面；开关关掉以后收干净并记住，刷新以后仍然关着、不加载，再点打开": async t => {
    const page = await open(t, { setup: SNOWING });
    await t.until(async () => (await look(page)).canvases === 2, "两张画布出现", 6000);
    t.eq(await look(page), { btn: ["true", "关闭飘雪"], layers: ["back", "front"], canvases: 2, dock: true, keys: true, pref: null }, "开着的样子");
    t.eq(await fetched(page), ["/js/lib/snow-field.js", "/js/shell/season.js", "/js/shell/snow.js", "/styles/parts/snow.css"], "到这时才请求下雪的几份文件");
    t.eq(await page.evaluate(() => {
      const back = document.querySelector(".fx-snow-back"), front = document.querySelector(".fx-snow-front");
      return [document.body.firstElementChild === back, getComputedStyle(front).zIndex, getComputedStyle(back).pointerEvents, getComputedStyle(front).pointerEvents,
        back.getAttribute("aria-hidden"), front.getAttribute("aria-hidden")];
    }), [true, "4", "none", "none", "true", "true"], "两层的位置、层级，不接鼠标、不进读屏");
    await snowing(t, page, "雪在动");

    // 关掉
    await page.click(".tb-snow");
    t.eq(await look(page), { btn: ["false", "开启飘雪"], layers: [], canvases: 0, dock: false, keys: false, pref: "off" }, "关掉：层和标记都收掉，记下 off");
    // 刷新以后仍然关着，画的那一份不加载
    await page.reload();
    await page.waitForSelector(".tb-snow");
    await page.waitForTimeout(400);
    t.eq([await look(page), await fetched(page)], [{ btn: ["false", "开启飘雪"], layers: [], canvases: 0, dock: false, keys: false, pref: "off" }, ["/js/shell/season.js", "/styles/parts/snow.css"]], "刷新以后还是关着，画的那两份没有取");
    // 再点打开
    await page.click(".tb-snow");
    await t.until(async () => (await look(page)).canvases === 2, "再点：又下了", 6000);
    t.eq(await look(page), { btn: ["true", "关闭飘雪"], layers: ["back", "front"], canvases: 2, dock: true, keys: true, pref: null }, "打开：偏好清掉，照日子来");
    await snowing(t, page, "又在动");
  },

  "只在首页下：点底部导航换到别的页面，雪跟着旧页面淡出并停下，回首页淡入接着下；后退、前进、直接改地址也一样": async t => {
    const page = await open(t, { setup: SNOWING });
    await t.until(async () => (await look(page)).canvases === 2, "两张画布出现", 6000);
    await snowing(t, page, "首页在下");
    const away = () => t.until(async () => (await look(page)).layers.join() === "back away,front away", "两层淡出");
    const back = () => t.until(async () => (await look(page)).layers.join() === "back,front", "两层回来");
    const opacity = () => page.evaluate(() => [...document.querySelectorAll(".fx-snow")].map(el => getComputedStyle(el).opacity).join());
    // 点底部导航
    await page.click('#dock [data-dock="settings"]');
    await away();
    await t.until(async () => (await opacity()) === "0,0", "淡到看不见");
    await still(t, page, "换页：停下了");
    await page.click('#dock [data-dock="home"]');
    await back();
    await t.until(async () => (await opacity()) === "1,1", "淡回来");
    await snowing(t, page, "回首页：接着下");
    // 页面里用 router.go 换页（写地址用 pushState，不发 hashchange）
    await page.evaluate(async () => (await import("/js/core/router.js")).go("/settings/about"));
    await away();
    await page.evaluate(async () => (await import("/js/core/router.js")).go("/"));
    await back();
    // 后退、前进
    await page.goBack();
    await away();
    await page.goForward();
    await back();
    // 页面自己改地址
    await page.evaluate(() => { location.hash = "#/settings/about"; });
    await away();
    await page.evaluate(() => { location.hash = "#/"; });
    await back();
    await snowing(t, page, "又回首页：接着下");
  },

  "正看着云服务器时淡出并停下，切回本机接着下": async t => {
    const page = await open(t, { setup: SNOWING });
    await t.until(async () => (await look(page)).canvases === 2, "两张画布出现", 6000);
    // shell/cloud.js 看着云服务器时在 body 上加 cs-on
    await page.evaluate(() => document.body.classList.add("cs-on"));
    await t.until(async () => (await look(page)).layers.join() === "back away,front away", "看云服务器：淡出");
    await still(t, page, "看云服务器：停下了");
    await page.evaluate(() => document.body.classList.remove("cs-on"));
    await t.until(async () => (await look(page)).layers.join() === "back,front", "切回本机：回来");
    await snowing(t, page, "切回本机：接着下");
  },

  "不在首页打开时不加载画的那一份，到了首页才加载": async t => {
    const page = await t.open("#/settings/about", { host: true, setup: SNOWING });
    await page.waitForSelector(".tb-snow");
    await page.waitForTimeout(400);
    t.eq([(await look(page)).layers, await fetched(page)], [[], ["/js/shell/season.js", "/styles/parts/snow.css"]], "设置页：有开关，没有层，没取画的那两份");
    await page.evaluate(() => { location.hash = "#/"; });
    await t.until(async () => (await look(page)).canvases === 2, "到首页：下起来", 6000);
  },

  "接入的脚本迟迟不来也不挡首页，来了照样下起来": async t => {
    let come;
    const gate = new Promise(r => { come = r; });
    const page = await open(t, { setup: async ctx => { await SNOWING(ctx); await ctx.route("**/js/shell/season.js", async r => { await gate; await r.continue(); }); } });
    t.eq((await look(page)).btn, null, "首页已经起来，还没有开关");
    come();
    await t.until(async () => (await look(page)).canvases === 2, "来了：下起来", 6000);
  },

  "用键盘开关的时候，正显示着的悬停提示跟着换": async t => {
    const page = await open(t, { setup: SNOWING });
    await page.waitForSelector(".tb-snow");
    await page.focus(".tb-snow");
    await page.hover(".tb-snow");
    const tip = () => page.evaluate(() => document.querySelector(".k-tip.is-on")?.textContent || "");
    await t.until(async () => (await tip()) === "关闭飘雪", "提示出来");
    await page.keyboard.press("Space");
    await t.until(async () => (await tip()) === "开启飘雪", "关掉以后提示跟着换");
  },

  "窗口不在前台时停下、画面留着，回到前台接着下": async t => {
    const page = await open(t, { setup: SNOWING });
    await t.until(async () => (await look(page)).canvases === 2, "两张画布出现", 6000);
    await snowing(t, page, "在前台：在下");
    // 测试里的页面一直算有焦点：换掉 hasFocus 再发失焦事件
    await page.evaluate(() => { document.hasFocus = () => false; dispatchEvent(new Event("blur")); });
    await still(t, page, "失焦：停下");
    t.eq((await look(page)).layers, ["back", "front"], "失焦：两层还在，画面留着");
    await page.evaluate(() => { delete document.hasFocus; dispatchEvent(new Event("focus")); });
    await snowing(t, page, "回到前台：接着下");
  },
};
