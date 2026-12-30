// 新界面的入口（前端结构第二节）：装外壳、登记路由、处理第一次打开的引导，把界面上的动作（弹登录框、弹提示、问离开前拦）
// 作为回调交给 core。core 不引用外面任何一层，要动界面的地方只调这里交进去的回调。
//
// 已接上：标题栏（含未保存关窗拦截）、底部胶囊与向导底栏（ctx.shell）、局域网整页缩放、窗口版冷启动画面、
// 离开前拦弹窗、关窗确认弹窗、局域网登录框、防拖放另开小窗、全局悬停提示、条件未满足按钮、全局报错提示；
// 首页、新建、导入、任务进度、详情页、全局设置、工具箱几页的路由，跟着胶囊装的 AI 助手抽屉，
// 以及第一次打开的引导（没同意协议时不装胶囊、直接画引导页；引导里的排除项那一页还没走的，同意过也先停在那一页）。

import { configure } from "./core/api.js";
import { appInfo, servers } from "./core/data.js";
import { loadPacks, tr, useLanguage } from "./core/dom.js";
import { env, localOnlyHint } from "./core/env.js";
import * as host from "./core/host.js";
import { instant } from "./core/motion.js";
import * as router from "./core/router.js";
import { installHold } from "./kit/hold.js";
import { installTip } from "./kit/tip.js";
import { toast, toastErr } from "./kit/toast.js";
import { needsAsk as needsDefenderAsk } from "./parts/defender.js";
import { mountCloudShell } from "./shell/cloud.js";
import { installCloseAsk, markWindowDialog } from "./shell/close-ask.js";
import { mountDock } from "./shell/dock.js";
import { askLeave, askLeaveUpload } from "./shell/guard.js";
import { finishLogin, openLogin } from "./shell/login.js";
import { mountScale } from "./shell/scale.js";
import { mountSplash } from "./shell/splash.js";
import { labelTitlebar, mountTitlebar } from "./shell/titlebar.js";
import { mountWallpaper, reloadWallpaper } from "./shell/wallpaper.js";

if (window.__mdLanguage) {
  try {
    const module = await import("./core/i18n.js");
    await module.loadPacks(["shell"]);
    const { createPicker } = await import("./kit/language.js");
    useLanguage(module, options => createPicker({ confirmLeave, askLeave, ...options }));
  } catch {
    document.documentElement.lang = "zh-CN";
    delete window.__mdLanguage;
  }
  labelShell();
}

function labelShell() {
  document.getElementById("dock").setAttribute("aria-label", tr("shell.mainNav", "主导航"));
  document.getElementById("wnav").setAttribute("aria-label", tr("shell.wizardNav", "向导操作"));
  document.getElementById("splash").setAttribute("aria-label", tr("shell.splash", "MineDeck 正在启动"));
  labelTitlebar();
}

const CURRENT_TOS_VERSION = 2;

function needsWelcome(info) {
  if (info && info.local === false) return false;
  const cfg = info && info.config;
  if (!cfg || typeof cfg !== "object") return false;
  if (!cfg.onboarded || !cfg.tosAccepted) return true;
  return (Number(cfg.tosVersion) || 0) < CURRENT_TOS_VERSION;
}

let appStarted = false;
let welcomeActive = false;
const APP_INFO_WAIT = 5000; // 登录以后重装页面最多等程序信息多久（毫秒），见 afterLogin

// 登录换了以后重新取各页共用的数据，返回程序信息的那个请求。都另发新的：登录前发出去还没回来的那些会回 401
function refreshShared() {
  reloadWallpaper();
  servers.refresh(true).catch(() => {}); // 读不到时用它的那一页自己说
  const info = appInfo.refresh(true);
  info.then(i => {
    if (!needsWelcome(i)) host.reportBg();
  }, e => { if (!e.needLogin) reportError(e); });
  return info;
}

// 登录成功以后：刷新程序信息并重装当前页（router.reload：不问离开前拦；这一页有没存的修改时不重装，修改留着，再点保存就能存上）
function afterLogin() {
  const info = refreshShared();
  // 旧页马上拆，新页等程序信息刷新完再装：平台（Linux 上藏掉选文件夹的键这类）、是不是本机都在里面，不能先照 Windows 画。
  // 正在换页时沿用用户选好的目标，装页前同样等待程序信息。
  // 最多等 APP_INFO_WAIT：等着的时候内容区是空的、刷新键也被路由拦着，程序信息迟迟不回（连接挂住）时到点照常装，晚到的同样由各页补上
  router.reload(Promise.race([info.catch(() => {}), new Promise(r => setTimeout(r, APP_INFO_WAIT))]));
}

configure({
  // 回了 401（局域网里没登录或会话过期）：弹局域网登录框
  login: () => router.pauseStreamRetries(openLogin({ onSuccess: afterLogin })),
  // 在同一个标签页里粘贴了带令牌的地址。没开着登录框就是本来就登录着：页面好好的，不重装，填了一半的（向导）留着
  newToken: () => { if (!finishLogin()) refreshShared(); },
  // 页面已经离开、保存这类写请求才回来说失败：经右上角报错提示报出来（收到 PageLeft 一律不出声）
  failedAfterLeave: e => { toastErr(tr("request.failed", "操作失败"), e); },
  localOnlyHint,
});
// 窗口版里打开外链失败：经右上角报错提示报出来
host.onOpenURLFailed(e => { toastErr(tr("request.openLinkFailed", "无法打开链接"), e); });
host.onDownloadDone(({ folder, error }) => {
  if (error) toastErr("下载失败", error);
  else toast(`已保存到 ${folder}`);
});
host.handOffLinks();
host.guardDrops();
// 关窗口、从托盘退出、按刷新键以前要问的：正看着的云服务器那一页有没保存的修改、在上传时先问它，答了离开再问本机这一页。一次一个框，哪个选了留下都不往下走
let windowAsk = null;
let uploadFailures = 0;
async function confirmLeave(options = {}) {
  const before = uploadFailures;
  // 两页的上传都要等到整窗离开才中断。询问另一页时上传失败，也要撤销这次关窗或刷新。
  const watch = {
    ...options, // 切换语言也走这里，需保留目标语言。
    onAsk(box) { windowAsk = box; options.onAsk?.(box); },
  };
  try {
    return await cloud.confirmLeave(watch) && await router.confirmLeave(watch) && before === uploadFailures;
  } finally {
    windowAsk = null;
  }
}
const closeAsk = installCloseAsk({ confirmLeave, onStay: () => cloud.stay() });

installTip();
installHold();

const pages = document.getElementById("pages");
mountScale();
// 云服务器外壳的样式（切换胶囊、框、状态卡）：只在窗口版里用得上，局域网的浏览器不加载
if (env.isWindow) router.loadStyles(["parts/cloud-shell.css"]).catch(reportError);
// 云服务器外壳（标题栏切换胶囊、标题栏下面的框与状态卡）：只在本机 Windows 窗口里显示（作者 12-20 定：一台都没登记时
// 胶囊也在，菜单里是「本机」和「添加云服务器…」），别处标题栏和原来一样。页面经 ctx.shell.cloud 调它（设置里每行的「连接 / 切换」键）。
// needsWelcome 交进去：本机还没走完首次引导时不出胶囊，走完引导后不用刷新页面就出现（契约 12-19 第 3 条）
// 引导页（包括同意协议以后的排除项那一页）还开着时也算没走完：那时主路由还没起，胶囊里的「管理云服务器…」会落空（12-19 Codex 审查）
// 关窗以前要不要先来问：本机这一页在上传（路由报的）、框里那一页在上传或有没保存的修改（外壳报的），合起来告诉宿主
const held = { page: false, frame: false };
const tellHeld = (which, on, stay) => {
  held[which] = on;
  host.reportHeld(held.page || held.frame, stay);
  if (stay) {
    uploadFailures++;
    windowAsk?.api.close();
    closeAsk.cancel();
  }
};
const cloud = mountCloudShell({
  pages,
  needsWelcome: () => welcomeActive || needsWelcome(appInfo.value),
  onHeld: (on, stay) => tellHeld("frame", on, stay),
});
mountTitlebar(document.getElementById("titlebar"), {
  // 云服务器那一页有要问的时不在这里问：宿主也知道（tellHeld），关窗的消息一到它就来问，由那一次一起问全。这里先问的话，框还在，宿主来的时候又要问一遍
  beforeClose: () => (appInfo.value?.config?.minimizeToTray || cloud.held() ? true : router.confirmLeave({ onAsk: markWindowDialog })),
  afterLogo: bar => cloud.mountPill(bar),
});
// 启动画面（窗口版冷启动）：先挂上第一帧（--bg 底色和第一行方块）再调 host.ready()，避免窗口现身时先闪空页面
mountSplash(document.getElementById("splash"), { pages });
host.ready(); // 冷启动：画出两帧再叫窗口现身，不等后端的数据
router.watchRefresh(); // 排在启动画面后面：它盖着的时候按键只用来跳过
host.reportHeld(false); // 刚加载，没有离开就会中断的事：刷新以前还没传完的不能一直算着
host.watchUnsaved(router.unsaved); // 装在外层的框里时，外层收起框以前要知道这里有没有没保存的修改

function startApp() {
  if (appStarted) return;
  appStarted = true;
  mountWallpaper();
  const shell = mountDock({
    dock: document.getElementById("dock"),
    wnav: document.getElementById("wnav"),
    pages,
  });
  shell.cloud = cloud; // 页面经 ctx.shell.cloud 切云服务器（设置 → 云服务器每行的「连接 / 切换」键）
  // AI 助手抽屉（阶段 6）：浮在页面上、跨路由常驻，不是地址。跟胶囊一起装，所以引导页没走完（没同意协议）时不装；
  // 按需加载，模块到了才挂，不挡路由起步；加载失败和挂的时候抛的错都报出来
  import("./shell/assistant.js").then(m => m.mountAssistant(shell)).catch(reportError);
  // 节日飘雪：窗口版、日子到了才加载（日子由宿主定，见 core/host.js 的 season；只在一个半球下的日子由它自己按时区判断）。
  // 和胶囊一起装，引导页没走完时不下
  if (host.season()) {
    import("./shell/season.js").then(m => m.mountSeason({
      titlebar: document.getElementById("titlebar"), dock: document.getElementById("dock"), pages,
    })).catch(reportError);
  }

  router.start({
    el: pages,
    onStreamRetry: () => toast(tr("request.streamRetry", "无法获取实时日志，正在自动重试"), { pinned: true, warn: true }),
    // 阶段 3 到 6 并行开发：各阶段的路由和旧地址只加在自己的分区里（docs/计划/2026-11-30-v3.3.0-阶段3到6并行约定.md 第四节）
    routes: [
      { path: "/", page: () => import("./pages/home/index.js") },
      // ---- 阶段 3：新建、导入、任务页 ----
      { path: "/new", page: () => import("./pages/new/index.js") },
      { path: "/import/:kind?", page: () => import("./pages/import/index.js") },
      { path: "/task/:id", page: () => import("./pages/task/index.js") },
      // ---- 阶段 3 结束 ----
      // ---- 阶段 4：服务器详情页 ----
      { path: "/inst/:name/:tab/:sub?", page: () => import("./pages/inst/index.js") },
      // ---- 阶段 4 结束 ----
      // ---- 阶段 5：全局设置、引导页、下载与更新 ----
      { path: "/settings/:sec/:sub?", page: () => import("./pages/settings/index.js") },
      // ---- 阶段 5 结束 ----
      // ---- 阶段 6：工具箱（AI 助手抽屉不是地址，在上面跟胶囊一起装） ----
      { path: "/toolbox/:tool?", page: () => import("./pages/toolbox/index.js") },
      // ---- 阶段 6 结束 ----
      { path: "/news", page: () => import("./pages/news/index.js") },
    ],
    // 旧地址对照表（前端结构第四节）：目标页有了才登记，其余的跟着各页加
    aliases: [
      { from: "/instances", to: "/" },
      // ---- 阶段 3 ----
      { from: "/create", to: "/new" },
      { from: "/create/new", to: "/new" },
      { from: "/import", to: "/import/modpack" },
      { from: "/import/world", to: "/import/map" },
      { from: "/create/import", to: "/import/modpack" },
      { from: "/create/world", to: "/import/map" },
      { from: "/create/transfer", to: "/import/transfer" },
      { from: "/create/adopt", to: "/import/adopt" },
      // ---- 阶段 3 结束 ----
      // ---- 阶段 4 ----
      { from: "/inst/:name", to: p => `/inst/${encodeURIComponent(p.name)}/console` },
      { from: "/inst/:name/backups", to: p => `/inst/${encodeURIComponent(p.name)}/world/backups` },
      { from: "/inst/:name/worldmap", to: p => `/inst/${encodeURIComponent(p.name)}/world/map` },
      { from: "/inst/:name/map", to: p => `/inst/${encodeURIComponent(p.name)}/world/map` },
      { from: "/inst/:name/common", to: p => `/inst/${encodeURIComponent(p.name)}/settings/common` },
      { from: "/inst/:name/jvm", to: p => `/inst/${encodeURIComponent(p.name)}/settings/jvm` },
      { from: "/inst/:name/raw", to: p => `/inst/${encodeURIComponent(p.name)}/settings/raw` },
      { from: "/inst/:name/props", to: p => `/inst/${encodeURIComponent(p.name)}/settings/raw` },
      { from: "/inst/:name/gameai", to: p => `/inst/${encodeURIComponent(p.name)}/ext/gameai` },
      { from: "/inst/:name/companion", to: p => `/inst/${encodeURIComponent(p.name)}/ext/companion` },
      { from: "/inst/:name/music", to: p => `/inst/${encodeURIComponent(p.name)}/ext/music` },
      { from: "/inst/:name/mods", to: p => `/inst/${encodeURIComponent(p.name)}/addons` },
      { from: "/inst/:name/plugins", to: p => `/inst/${encodeURIComponent(p.name)}/addons` },
      // 旧界面 beta.3 以前的标签编号：老书签落到 addons
      { from: "/inst/:name/res", to: p => `/inst/${encodeURIComponent(p.name)}/addons` },
      { from: "/inst/:name/cart", to: p => `/inst/${encodeURIComponent(p.name)}/addons` },
      // ---- 阶段 4 结束 ----
      // ---- 阶段 5 ----
      { from: "/settings", to: "/settings/tunnels" }, // 裸 #/settings 落到第一个分类（路由改成 :sec/:sub? 后 :sec 必填）
      { from: "/tunnels", to: "/settings/tunnels" },
      { from: "/settings/startup", to: "/settings/about" },
      { from: "/settings/notify", to: "/settings/about" },
      // ---- 阶段 5 结束 ----
      // ---- 阶段 6 ----
      { from: "/toolbox/skin-pack", to: "/toolbox/skin" },
      { from: "/toolbox/mrpack-export", to: "/toolbox/mrpack" },
      // ---- 阶段 6 结束 ----
    ],
    fallback: "/",
    shell,
    ask: askLeave,
    askStop: askLeaveUpload,
    onRunning: (on, stay) => tellHeld("page", on, stay),
    // 看着云服务器时整页刷新，框也跟着没了。两边的刷新键统一在外层询问。
    elsewhere: {
      held: () => cloud.held(),
      asking: () => cloud.asking() || closeAsk.asking(),
      reveal: markWindowDialog,
      confirm: () => confirmLeave({ onAsk: markWindowDialog }).then(ok => { if (!ok) cloud.stay(); return ok; }),
    },
  });
}

// df：直接停在引导页的排除项那一页（已经同意过协议、配置里记着那一页还没走，见 parts/defender.js 的 needsAsk）
async function showWelcome(info, { df = false } = {}) {
  welcomeActive = true;
  try {
    const mod = await import("./pages/welcome/index.js");
    await Promise.all([router.loadStyles(mod.styles || ["pages/welcome.css"]), loadPacks(mod.packs)]);
    const hostEl = document.createElement("div");
    hostEl.className = "pg wl-pg";
    hostEl.tabIndex = -1;
    pages.replaceChildren(hostEl);
    mod.mountWelcome({
      el: hostEl,
      labelShell,
      info,
      df,
      onDone: async () => {
        welcomeActive = false;
        hostEl.remove();
        await appInfo.refresh().catch(() => {});
        cloud.refresh(); // 引导走完了：照新的程序信息刷新外壳，胶囊不用刷新页面就出现（契约 12-19 第 3 条）
        host.reportBg();
        if (!location.hash || location.hash === "#") {
          history.replaceState(history.state, "", location.pathname + location.search + "#/");
        }
        startApp();
      },
    });
  } catch (e) {
    welcomeActive = false;
    reportError(e);
    startApp();
    cloud.refresh();
  }
}

// 外观跟着系统走（amh_theme 是 auto）时，系统换了明暗跟着换，这一帧暂停过渡、整页一次换色
matchMedia("(prefers-color-scheme: light)").addEventListener("change", e => {
  const root = document.documentElement;
  if (root.dataset.themePref !== "auto") return;
  instant(() => { root.dataset.theme = e.matches ? "light" : "dark"; });
  if (!welcomeActive) host.reportBg();
});

// 程序信息：未完成引导或未同意新版协议时先出引导页（同意前不装胶囊、不上报窗口底色，保持零写入 B5-18）；
// 同意过了、引导里的排除项那一页还没走（搬完从新位置重新打开以后、上次在那一页上关了窗口）的，直接出那一页（12-06）；
// 其余情况或 401/断连直接起主路由，让首页与登录框接手。
appInfo.refresh().then(info => {
  if (needsWelcome(info)) {
    showWelcome(info);
    return;
  }
  if (info && !info.headless && needsDefenderAsk(info)) {
    showWelcome(info, { df: true });
    return;
  }
  startApp();
  host.reportBg();
}, e => {
  if (!e || !e.needLogin) reportError(e);
  startApp();
});
