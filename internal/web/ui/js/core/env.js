// 运行环境（前端结构第二节）：是不是窗口版、是不是嵌入模式、是不是本机、ui 根下的图标字体配色在哪。
// 窗口版和嵌入模式的判断都在 core/host.js 里（宿主的函数只在那里碰），这里转交。

import { appInfo } from "./data.js";
import { isEmbed, isWindow, macFrame } from "./host.js";

/**
 * 都是值（读属性，不带括号），免得一个是值、一个是函数，写成 if (env.isLocal) 恒为真：
 *   env.isWindow  窗口版（宿主注入了 hostWin… 那几个函数，且是顶层页面）；局域网的浏览器里是 false
 *   env.isEmbed   嵌入模式（地址带 embed=cloud 且不是顶层页面，装进本机窗口的框里）；只管版面，不参与鉴权
 *   env.isLocal   是不是本机：以 GET /api/app 的 local 为准；还没取到时，窗口版算本机，浏览器里先不算
 *   env.isLinux   MineDeck 跑在 Linux 上（GET /api/app 的 platform，同后端 runtime.GOOS）：启动脚本是 run.sh、路径举例放在数据目录下这类说法看它；
 *                 还没取到时算 false（照 Windows 的说法）
 *   env.isMac     MineDeck 跑在 Mac 上：窗口版看宿主同步给的标记，第一帧就有；浏览器里看 GET /api/app 的 platform，没取到时算 false
 *   env.isNarrow  正用窄屏排法（浏览器里宽度小于 1024，见 shell/scale.js；窗口版和嵌入模式恒为 false）。会随窗口大小变：
 *                 只在用到的那一刻读，别存起来；要跟着变的，挂 window 的 resize（scale.js 的监听最早装，轮到页面时已经更新过了）
 */
export const env = {
  get isWindow() { return isWindow; },
  get isMac() { return isWindow ? !!macFrame : appInfo.value?.platform === "darwin"; },
  get isEmbed() { return isEmbed; },
  get isLocal() { return appInfo.value ? !!appInfo.value.local : isWindow; },
  get isLinux() { return !!appInfo.value && appInfo.value.platform === "linux"; },
  get isNarrow() { return document.documentElement.hasAttribute("data-narrow"); },
};

/**
 * 「云服务器」这一类东西只在本机的 Windows 窗口里出现（标题栏胶囊 shell/cloud.js、新建向导第一步的入口共用这一个判断；
 * 设置页分类的可见性在 pages/settings/index.js 里另有一份一样的写法）：程序信息到了、是窗口版、是本机、
 * 不是 Linux、不是无界面版、平台是 Windows（或还没报平台）。
 */
export function cloudEligible() {
  const info = appInfo.value;
  return !!info && env.isWindow && env.isLocal && !env.isLinux && !env.isMac &&
    !info.headless && (!info.platform || info.platform === "windows");
}

// 因系统而异的说法集中在这里，Mac 的一份照 docs/计划/2026-12-27-Mac平台说法-对照表.md。Linux 和 Mac 没有另写的，照 Windows。
const WIN_WORDS = {
  brand: "Windows 本地 Minecraft 开服工具",
  autoStart: "开机自动启动 MineDeck",
  autoStartTip: "登录 Windows 后在系统托盘中静默启动 MineDeck，无需管理员权限（若移动过程序文件夹，需重新切换此开关以更新启动路径）。",
  autoStartLocal: "仅限本机操作；通过手机远程管理时需在主机上更改",
  run: "run.bat",
  runBackup: "run.before-minedeck.bat",
  runTip: "手动启动可双击该文件夹中的 run.bat，其参数与本页配置同步",
  exportDir: "D:\\Exports",
  mapDir: "D:\\Maps\\SkyCity",
  link: "链接请在资源管理器里处理",
  sameName: "Windows 不区分大小写，只差大小写的两个名称是同一个文件",
  maskUser: "替换 Windows 用户名",
  pathUser: "路径中的 Windows 用户名",
  aiKey: "加密存储于本机，更换电脑或 Windows 用户后需重新填写",
  tunnelKey: "使用 Windows 加密保存在本机，",
  frpcGone: "若文件无故消失，多为安全软件误拦截。在「设置 → 存储位置」加入 Windows 安全中心排除项后重新启动隧道，会自动重新下载。",
};
const LINUX_WORDS = {
  ...WIN_WORDS,
  run: "run.sh", // 同后端 inst.runScriptName，写出来就带执行权限
  runBackup: "run.before-minedeck.sh",
  runTip: "手动启动可在该文件夹中运行 ./run.sh，参数与本页配置同步",
  exportDir: "/var/lib/minedeck/exports", // 服务只能写数据目录，例子都放在它下面
  mapDir: "/var/lib/minedeck/imports/SkyCity",
  aiKey: "加密保存，换机器或 secret.key 丢失后需要重填", // 用数据目录里的 secret.key 加密（作者 12-16 定）
  tunnelKey: "加密保存，换机器或 secret.key 丢失后需要重填；",
  frpcGone: "若文件无故消失，重新启动隧道时会重新下载。", // 没有安全软件隔离文件这回事（同后端 tunnel.frpcBlockedHintFor）
};
const MAC_WORDS = {
  ...WIN_WORDS,
  brand: "Mac 本地 Minecraft 开服工具",
  autoStart: "登录时打开 MineDeck",
  autoStartTip: "登录 macOS 后静默启动 MineDeck，不显示窗口（若移动过应用，需重新切换此开关以更新启动路径）。",
  autoStartLocal: "登录时打开仅支持在本机修改",
  run: LINUX_WORDS.run,
  runBackup: LINUX_WORDS.runBackup,
  runTip: LINUX_WORDS.runTip,
  exportDir: "/Volumes/Games/exports",
  mapDir: "/Volumes/Games/SkyCity",
  link: "链接请在访达里处理",
  sameName: "Mac 默认不区分大小写，只差大小写的两个名称是同一个文件",
  maskUser: "替换用户名",
  pathUser: "路径中的用户名",
  aiKey: "加密存储于本机，更换电脑或 macOS 用户后需重新填写",
  tunnelKey: "使用系统钥匙串加密保存在本机，",
  frpcGone: LINUX_WORDS.frpcGone,
};

/** MineDeck 所在系统的说法。平台要等程序信息，渲染时再取，不要在模块加载时存下来。 */
export const words = () => (env.isLinux ? LINUX_WORDS : env.isMac ? MAC_WORDS : WIN_WORDS);

/** 复制的快捷键。看的是正打开着界面的这台电脑，不是 MineDeck 所在的系统：从 Windows 电脑打开 Mac 上的 MineDeck，按的仍是 Ctrl+C。
 *  Command 键的符号写成转义，不收进内嵌的字体子集：只在 Mac 上出现，由系统字体显示。 */
export const copyKeys = () => (/^Mac/.test(navigator.platform) ? "\u2318C" : "Ctrl+C");

const LOCAL_LINUX = "仅支持在经 SSH 转发打开的管理页里";
const LOCAL_EMBED = "仅支持用 SSH 方式连接这台云服务器时";

/**
 * 「仅本机」的操作去哪儿做（作者 12-16 定，同后端 ops.LocalOnlyMsg）：Windows 上原样返回。Linux 无界面版没有桌面窗口，
 * 「本机」指在服务器上经 SSH 转发打开的管理页（地址用 minedeck url 看）：「仅支持在本机」「仅支持在运行 MineDeck 的电脑上」
 * 换成那个说法，「仅限本机操作；通过手机远程管理时需在主机上…」「请在运行 MineDeck 的电脑上」整句换掉。渲染时调用（平台要等 appInfo）。
 * 嵌入模式（env.isEmbed，远端界面装进本机 Windows 窗口的框里）下再说法要换（作者 12-19 定，做法说明第四节）：
 * 「经 SSH 转发打开的管理页」对框里的用户太绕，他能做的其实是把这台云服务器改用 SSH 连法连接，所以改说
 * 「仅支持用 SSH 方式连接这台云服务器时…」「请用 SSH 方式连接这台云服务器后…」。只是说法，不碰任何判断。
 */
export function localOnly(text) {
  const s = String(text || "");
  if (!env.isLinux) return s;
  if (env.isEmbed) {
    return s
      .replace(/仅限本机操作；通过手机远程管理时需在主机上(?:操作|更改)/, `${LOCAL_EMBED}操作`)
      .replace(/仅支持在(?:本机|运行 MineDeck 的电脑上)/, LOCAL_EMBED)
      .replace(/请在运行 MineDeck 的电脑上/, "请用 SSH 方式连接这台云服务器后");
  }
  return s
    .replace(/仅限本机操作；通过手机远程管理时需在主机上(?:操作|更改)/, `${LOCAL_LINUX}操作（在服务器上运行 minedeck url 查看地址）`)
    .replace(/仅支持在(?:本机|运行 MineDeck 的电脑上)/, LOCAL_LINUX)
    .replace(/请在运行 MineDeck 的电脑上/, "请在经 SSH 转发打开的管理页里");
}

/**
 * Linux 上放行端口的说法（作者 12-16 定）：ufw 和 firewall-cmd 两条命令都给，
 * 再提醒云服务器的安全组。proto 是 tcp 或 udp；不带句号，调用处自己接。
 */
export function linuxFirewall(port, proto = "tcp") {
  const p = `${port}/${proto}`;
  return `执行 sudo ufw allow ${p}，或 sudo firewall-cmd --permanent --add-port=${p} && sudo firewall-cmd --reload；云服务器还要在安全组里放行该端口`;
}

/** ui 根下的东西（img/、fonts/、themes.css）的地址，末尾带斜杠。脚本里拼这几样的地址都走它，不各自数 ../。 */
export const SHARED = new URL("../../", import.meta.url).href;
