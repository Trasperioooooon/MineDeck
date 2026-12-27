// 节日飘雪的接入：什么时候下、在哪一页下、什么时候停，都在这里定。日子到了、是窗口版，main.js 才加载这一份。
// 画的部分在 shell/snow.js 和 lib/snow-field.js，到了首页、没关掉才 import()。用户关掉以后画的部分全部收掉，这里只留着开关。
//
// - 只在窗口版里下。浏览器和手机上不下：手机耗电，局域网的浏览器里标题栏没有地方放开关。
// - 日子（首尾都含）：北半球 12 月 24 日到 2 月 3 日；南半球 12 月 24 日到 1 月 3 日，另加 6 月 24 日到 8 月 3 日。
//   日期由宿主按本机的日期在建窗口时算一次、告诉页面（core/host.js 的 season()，cmd/minedeck/season.go）：放在宿主那边定，
//   界面测试里的假宿主不给这个值，用例就不随日期变。半球在这里按系统时区判断（lib/hemisphere.js），宿主在 Windows 上拿不到时区名。
// - 只在首页下。换到别的页面、正看着云服务器时淡出并停下，回到首页接着下（积的雪还在）。
// - 窗口不在前台时停下、画面留着，回到前台接着下：MineDeck 是和游戏一起开着的，窗口收进托盘、最小化、被游戏盖住时不该还在算。
// - 标题栏右边、窗口三键左边多一个雪花键：点一下关掉并记住，再点打开。
// - 关没关记在 localStorage 的 amh_snow：空着是开，off 是用户关了。每台设备各自记，来年还作数。
//
// 哪些元素积雪由页面自己打 data-snow 标记（见 shell/snow.js 开头）。底部胶囊和窗口三键是外壳的东西，由这里在下雪期间打上标记。

import { h } from "../core/dom.js";
import * as host from "../core/host.js";
import { current, loadStyles } from "../core/router.js";
import { setTip } from "../kit/tip.js";
import { icon } from "../lib/icons.js";

const KEY = "amh_snow";
const pref = () => { try { return localStorage.getItem(KEY) || ""; } catch { return ""; } };
const save = v => { try { if (v) localStorage.setItem(KEY, v); else localStorage.removeItem(KEY); } catch { /* 存不了就只管这一次 */ } };

// 宿主给的这个值对本机算不算数：两个半球都下的日子不用问半球，也就不加载那张表
async function inSeason() {
  const v = host.season();
  if (v !== "snow-north" && v !== "snow-south") return v === "snow";
  const { isSouthern } = await import("../lib/hemisphere.js");
  return isSouthern(Intl.DateTimeFormat().resolvedOptions().timeZone) === (v === "snow-south");
}

/**
 * 装上节日飘雪。这几天在本机所在的半球不下雪的，什么都不装。
 * @param {object} o
 * @param {HTMLElement} o.titlebar 标题栏，开关放在里面
 * @param {HTMLElement} o.dock 底部胶囊，下雪期间顶边积雪
 * @param {HTMLElement} o.pages 页面容器，看它知道什么时候换页
 */
export async function mountSeason({ titlebar, dock, pages }) {
  if (!await inSeason()) return;

  let wanted = pref() !== "off"; // 用户要不要下
  let snow = null, layers = null, loading = false;
  const winKeys = titlebar.querySelector(".tb-win");
  const shellMarks = [[dock, "data-snow"], [winKeys, "data-snow-shade"]];

  const btn = h("button", { type: "button", class: "k-btn-ico tb-snow", "aria-label": "飘雪", "data-snow-shade": "" });
  const paintBtn = () => {
    btn.setAttribute("aria-pressed", String(wanted));
    setTip(btn, wanted ? "关闭飘雪" : "开启飘雪"); // 用键盘按的时候提示可能正显示着，跟着换
    btn.innerHTML = icon(wanted ? "snow" : "snowOff");
  };

  // 现在显示的是不是首页，而且没在看云服务器（shell/cloud.js 看着云服务器时在 body 上加 cs-on）。
  // 看路由装着的那一页，不看地址：换页是异步的，离开前要问的页面在问的时候地址已经变了、页面还没换。旧页面一开始淡出，这里就是「不在」
  const here = () => current()?.path === "/" && !document.body.classList.contains("cs-on");

  function stop() {
    if (snow) snow.destroy();
    snow = null;
    if (layers) layers.forEach(el => el.remove());
    layers = null;
    for (const [el, attr] of shellMarks) if (el) el.removeAttribute(attr);
  }

  function start() {
    if (loading) return;
    loading = true;
    import("./snow.js").then(({ mountSnow }) => {
      loading = false;
      if (!wanted || !here() || snow) return;
      const back = h("div", { class: "fx-snow fx-snow-back", "aria-hidden": "true" });
      const front = h("div", { class: "fx-snow fx-snow-front", "aria-hidden": "true" });
      document.body.prepend(back); // 后层要排在页面内容前面，才画在它下面（见 parts/snow.css）
      document.body.append(front);
      layers = [back, front];
      for (const [el, attr] of shellMarks) if (el) el.setAttribute(attr, "");
      snow = mountSnow({ back, front });
      apply();
    }).catch(e => { loading = false; reportError(e); });
  }

  // 窗口在不在前台。focus 事件来了就算在，不在那一刻问 document.hasFocus()：Windows 上 Chromium 先发 focus、后把页面标成活动的，
  // 当场问到的还是假，之后又没有别的事件来，切走再切回来雪就一直停着。别的时候（刚进来、换页、从云服务器的界面出来）照 hasFocus 问
  let focused = false;
  const inFront = () => focused || document.hasFocus();

  function apply() {
    if (!wanted) return stop();
    const on = here();
    if (!snow) {
      if (on) start(); // 没加载过的，不在首页就先不加载
      return;
    }
    for (const el of layers) el.classList.toggle("is-away", !on); // 跟着页面一起淡出淡入（parts/snow.css）
    if (on && inFront()) snow.resume(); else snow.pause();
  }

  btn.addEventListener("click", () => {
    wanted = !wanted;
    save(wanted ? "" : "off");
    paintBtn();
    apply();
  });

  loadStyles(["parts/snow.css"]).then(() => {
    paintBtn();
    titlebar.insertBefore(btn, winKeys);
    addEventListener("focus", () => { focused = true; apply(); });
    addEventListener("blur", () => { focused = false; apply(); });
    // 换页（core/router.js）：旧页面一开始淡出就被标成 inert，新页面装上时容器里多一个子节点。路由用 pushState 写地址，不发 hashchange
    new MutationObserver(apply).observe(pages, { childList: true });
    new MutationObserver(apply).observe(pages, { attributes: true, attributeFilter: ["inert"], subtree: true });
    // 进出云服务器的界面
    new MutationObserver(apply).observe(document.body, { attributes: true, attributeFilter: ["class"] });
    apply();
  }).catch(reportError);
}
