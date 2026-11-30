// 新界面的入口（前端结构第二节）：装外壳、登记路由、处理第一次打开的引导，把界面上的动作（弹登录框、弹提示、问离开前拦）
// 作为回调交给 core。core 不引用外面任何一层，要动界面的地方只调这里交进去的回调。
//
// 这一批只有标题栏和一个空首页。下一批接上的：底部胶囊（ctx.shell）、整页缩放、启动画面、局域网登录框、
// 离开前拦的弹窗、打开外链失败的提示、关窗确认、第一次打开的引导（没同意协议时不装胶囊、直接画引导页）。

import { configure } from "./core/api.js";
import { appInfo } from "./core/data.js";
import * as host from "./core/host.js";
import { instant } from "./core/motion.js";
import * as router from "./core/router.js";
import { mountDock } from "./shell/dock.js";
import { mountScale } from "./shell/scale.js";
import { mountSplash } from "./shell/splash.js";
import { mountTitlebar } from "./shell/titlebar.js";

configure({
  // 回了 401（局域网里没登录或会话过期）：下一批换成 shell/login.js 的登录框（登录以后用 core/api.js 的 setToken 写令牌）
  login: () => {},
  // 页面已经离开、保存这类写请求才回来说失败：下一批换成 kit/toast.js 的报错提示，不让它悄悄没了
  failedAfterLeave: () => {},
});
// 窗口版里打开外链失败：下一批换成 kit/toast.js 的报错提示
host.onOpenURLFailed(() => {});
host.handOffLinks();

const pages = document.getElementById("pages");
mountScale();
mountTitlebar(document.getElementById("titlebar"));
// 启动画面（窗口版冷启动）：先挂上第一帧（--bg 底色和第一行方块）再调 host.ready()，避免窗口现身时先闪空页面
mountSplash(document.getElementById("splash"), { pages });
host.ready(); // 冷启动：画出两帧再叫窗口现身，不等后端的数据
const shell = mountDock({
  dock: document.getElementById("dock"),
  wnav: document.getElementById("wnav"),
  pages,
});

router.start({
  el: pages,
  routes: [
    { path: "/", page: () => import("./pages/home/index.js") },
  ],
  // 旧地址对照表（前端结构第四节）：目标页有了才登记，其余的跟着各页加
  aliases: [
    { from: "/instances", to: "/" },
  ],
  fallback: "/",
  shell,
  // 离开前拦：下一批换成 shell/guard.js 的「有未保存的修改」（取消 / 不保存 / 保存）。这一批没有页面登记 guard，走不到这里
  ask: async () => "save",
});

// 外观跟着系统走（amh_theme 是 auto）时，系统换了明暗跟着换，这一帧暂停过渡、整页一次换色
matchMedia("(prefers-color-scheme: light)").addEventListener("change", e => {
  const root = document.documentElement;
  if (root.dataset.themePref !== "auto") return;
  instant(() => { root.dataset.theme = e.matches ? "light" : "dark"; });
  host.reportBg();
});

// 程序信息：读到配置以后才知道后端存着的窗口底色，这时报一次
appInfo.refresh().then(() => host.reportBg(), e => { if (!e.needLogin) reportError(e); });
