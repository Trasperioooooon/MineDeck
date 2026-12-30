// 运行环境（前端结构第二节）：是不是窗口版、是不是嵌入模式、是不是本机、ui 根下的图标字体配色在哪。
// 窗口版和嵌入模式的判断都在 core/host.js 里（宿主的函数只在那里碰），这里转交。

import { tr } from "./dom.js";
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
  tunnelKey() { return tr("network.rememberWindows", "使用 Windows 加密保存在本机，"); },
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
  tunnelKey() { return tr("network.rememberLinux", "加密保存，换机器或 secret.key 丢失后需要重填；"); },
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
  tunnelKey() { return tr("network.rememberMac", "使用系统钥匙串加密保存在本机，"); },
  frpcGone: LINUX_WORDS.frpcGone,
};

/** MineDeck 所在系统的说法。平台要等程序信息，渲染时再取，不要在模块加载时存下来。 */
export const words = () => (env.isLinux ? LINUX_WORDS : env.isMac ? MAC_WORDS : WIN_WORDS);

/** 复制的快捷键。看的是正打开着界面的这台电脑，不是 MineDeck 所在的系统：从 Windows 电脑打开 Mac 上的 MineDeck，按的仍是 Ctrl+C。
 *  Command 键的符号写成转义，不收进内嵌的字体子集：只在 Mac 上出现，由系统字体显示。 */
export const copyKeys = () => (/^Mac/.test(navigator.platform) ? tr("clipboard.mac", "\u2318C") : tr("clipboard.other", "Ctrl+C"));

// 访问方式只决定提示。权限仍由后端判断，平台信息到达后再选用完整句子。
const LOCAL_MESSAGES = {
  host: {
    get desktop() { return tr("access.host.desktop", "仅支持在运行 MineDeck 的电脑上操作"); },
    get ssh() { return tr("access.host.ssh", "仅支持在经 SSH 转发打开的管理页里操作"); },
    get embedded() { return tr("access.host.embedded", "仅支持用 SSH 方式连接这台云服务器时操作"); },
  },
  local: {
    desktop: "仅支持在本机操作",
    ssh: "仅支持在经 SSH 转发打开的管理页里操作",
    embedded: "仅支持用 SSH 方式连接这台云服务器时操作",
  },
  gameAI: {
    desktop: "仅支持在本机修改游戏内 AI 设置",
    ssh: "仅支持在经 SSH 转发打开的管理页里修改游戏内 AI 设置",
    embedded: "仅支持用 SSH 方式连接这台云服务器时修改游戏内 AI 设置",
  },
  reinstallJava: {
    get desktop() { return tr("access.reinstallJava.desktop", "重新下载 Java 仅支持在运行 MineDeck 的电脑上操作"); },
    get ssh() { return tr("access.reinstallJava.ssh", "重新下载 Java 仅支持在经 SSH 转发打开的管理页里操作"); },
    get embedded() { return tr("access.reinstallJava.embedded", "重新下载 Java 仅支持用 SSH 方式连接这台云服务器时操作"); },
  },
  deleteTunnel: {
    get desktop() { return tr("access.deleteTunnel.desktop", "仅支持在运行 MineDeck 的电脑上删除平台隧道，此处仅移除本机记录"); },
    get ssh() { return tr("access.deleteTunnel.ssh", "仅支持在经 SSH 转发打开的管理页里删除平台隧道，此处仅移除本机记录"); },
    get embedded() { return tr("access.deleteTunnel.embedded", "仅支持用 SSH 方式连接这台云服务器时删除平台隧道，此处仅移除本机记录"); },
  },
  swapNode: {
    get desktop() { return tr("access.swapNode.desktop", "更换节点仅支持在运行 MineDeck 的电脑上操作"); },
    get ssh() { return tr("access.swapNode.ssh", "更换节点仅支持在经 SSH 转发打开的管理页里操作"); },
    get embedded() { return tr("access.swapNode.embedded", "更换节点仅支持用 SSH 方式连接这台云服务器时操作"); },
  },
  selectNode: {
    get desktop() { return tr("access.selectNode.desktop", "仅支持在本机选择穿透节点"); },
    get ssh() { return tr("access.selectNode.ssh", "仅支持在经 SSH 转发打开的管理页里选择穿透节点"); },
    get embedded() { return tr("access.selectNode.embedded", "仅支持用 SSH 方式连接这台云服务器时选择穿透节点"); },
  },
  importModpack: {
    get desktop() { return tr("access.importModpack.desktop", "导入整合包仅支持在本机操作"); },
    get ssh() { return tr("access.importModpack.ssh", "导入整合包仅支持在经 SSH 转发打开的管理页里操作"); },
    get embedded() { return tr("access.importModpack.embedded", "导入整合包仅支持用 SSH 方式连接这台云服务器时操作"); },
  },
  selectFolder: {
    desktop: "选择本机文件夹仅支持在本机操作，请上方上传 .zip",
    ssh: "选择本机文件夹仅支持在经 SSH 转发打开的管理页里操作，请上方上传 .zip",
    embedded: "选择本机文件夹仅支持用 SSH 方式连接这台云服务器时操作，请上方上传 .zip",
  },
  scanLauncher: {
    desktop: "扫描本机启动器存档仅支持在本机操作",
    ssh: "扫描本机启动器存档仅支持在经 SSH 转发打开的管理页里操作",
    embedded: "扫描本机启动器存档仅支持用 SSH 方式连接这台云服务器时操作",
  },
  adopt: {
    desktop: "接管本机服务器仅支持在本机操作",
    ssh: "接管本机服务器仅支持在经 SSH 转发打开的管理页里操作",
    embedded: "接管本机服务器仅支持用 SSH 方式连接这台云服务器时操作",
  },
  changePath: {
    get desktop() { return tr("access.changePath.desktop", "更改存放路径仅支持在本机操作"); },
    get ssh() { return tr("access.changePath.ssh", "更改存放路径仅支持在经 SSH 转发打开的管理页里操作"); },
    get embedded() { return tr("access.changePath.embedded", "更改存放路径仅支持用 SSH 方式连接这台云服务器时操作"); },
  },
  pending: {
    desktop: "远程管理仅可查看清单；处理文件请在运行 MineDeck 的电脑上操作。",
    ssh: "远程管理仅可查看清单；处理文件请在经 SSH 转发打开的管理页里操作。",
    embedded: "远程管理仅可查看清单；处理文件请用 SSH 方式连接这台云服务器后操作。",
  },
  storage: {
    desktop: "仅限本机操作；通过手机远程管理时需在主机上更改",
    ssh: "仅支持在经 SSH 转发打开的管理页里操作（在服务器上运行 minedeck url 查看地址）",
    embedded: "仅支持用 SSH 方式连接这台云服务器时操作",
  },
  background: {
    desktop: "仅支持在本机修改背景图",
    ssh: "仅支持在经 SSH 转发打开的管理页里修改背景图",
    embedded: "仅支持用 SSH 方式连接这台云服务器时修改背景图",
  },
  java: {
    desktop: "仅限本机操作；通过手机远程管理时需在主机上操作",
    ssh: "仅支持在经 SSH 转发打开的管理页里操作（在服务器上运行 minedeck url 查看地址）",
    embedded: "仅支持用 SSH 方式连接这台云服务器时操作",
  },
  ai: {
    desktop: "AI 设置仅支持在本机修改（含 Key 和接口地址）",
    ssh: "AI 设置仅支持在经 SSH 转发打开的管理页里修改（含 Key 和接口地址）",
    embedded: "AI 设置仅支持用 SSH 方式连接这台云服务器时修改（含 Key 和接口地址）",
  },
  mcp: {
    desktop: "MCP 接口设置仅支持在本机修改",
    ssh: "MCP 接口设置仅支持在经 SSH 转发打开的管理页里修改",
    embedded: "MCP 接口设置仅支持用 SSH 方式连接这台云服务器时修改",
  },
  trust: {
    desktop: "信任站点仅支持在本机修改",
    ssh: "信任站点仅支持在经 SSH 转发打开的管理页里修改",
    embedded: "信任站点仅支持用 SSH 方式连接这台云服务器时修改",
  },
  clearCache: {
    desktop: "清理下载缓存仅支持在本机操作",
    ssh: "清理下载缓存仅支持在经 SSH 转发打开的管理页里操作",
    embedded: "清理下载缓存仅支持用 SSH 方式连接这台云服务器时操作",
  },
  setupAI: {
    desktop: "请在运行 MineDeck 的电脑上前往「设置 → AI」完成配置",
    ssh: "请在经 SSH 转发打开的管理页里前往「设置 → AI」完成配置",
    embedded: "请用 SSH 方式连接这台云服务器后前往「设置 → AI」完成配置",
  },
  tunnels: {
    desktop: "局域网访问时仅可查看连接状态；连接、签到、购买和自建 frps 的设置请在运行 MineDeck 的电脑上操作。",
    ssh: "局域网访问时仅可查看连接状态；连接、签到、购买和自建 frps 的设置请在经 SSH 转发打开的管理页里操作。",
    embedded: "局域网访问时仅可查看连接状态；连接、签到、购买和自建 frps 的设置请用 SSH 方式连接这台云服务器后操作。",
  },
  publicAddress: {
    desktop: "公网地址仅支持在本机修改，或由远程管理员修改",
    ssh: "公网地址仅支持在经 SSH 转发打开的管理页里修改，或由远程管理员修改",
    embedded: "公网地址仅支持用 SSH 方式连接这台云服务器时修改，或由远程管理员修改",
  },
};

// 穿透设置页仍传入这两条原文。只兼容完整旧值，不解析或改写句子。
const legacyTunnelTips = new Map([
  [LOCAL_MESSAGES.tunnels.desktop, LOCAL_MESSAGES.tunnels],
  [LOCAL_MESSAGES.publicAddress.desktop, LOCAL_MESSAGES.publicAddress],
]);

// 后端无法区分浏览器和云服务器框。只在显示 403 时调整固定的访问方式，保留操作名称和其他条件。
export function localOnlyHint(raw, hint) {
  const text = hint || raw;
  if (!env.isEmbed || typeof text !== "string") return hint;
  const display = text
    .replace("仅支持在本机或由远程管理员修改", "仅支持用 SSH 方式连接这台云服务器时修改，或由远程管理员修改")
    .replace("仅支持在本机或由远程管理员操作", "仅支持用 SSH 方式连接这台云服务器时操作，或由远程管理员操作")
    .replace("仅支持在经 SSH 转发打开的管理页里或远程管理员会话下操作", "仅支持用 SSH 方式连接这台云服务器时或在远程管理员会话下操作")
    .replace("仅支持在经 SSH 转发打开的管理页里", "仅支持用 SSH 方式连接这台云服务器时");
  return display === text ? hint : display;
}

export function localOnly(action) {
  const messages = LOCAL_MESSAGES[action] || legacyTunnelTips.get(action);
  if (!messages) return String(action || "");
  const mode = !env.isLinux ? "desktop" : env.isEmbed ? "embedded" : "ssh";
  return messages[mode];
}

/**
 * Linux 上放行端口的说法（作者 12-16 定）：ufw 和 firewall-cmd 两条命令都给，
 * 再提醒云服务器的安全组。proto 是 tcp 或 udp；不带句号，调用处自己接。
 */
export function linuxFirewall(port, proto = "tcp") {
  const p = `${port}/${proto}`;
  return tr("network.firewall", "执行 sudo ufw allow {p}，或 sudo firewall-cmd --permanent --add-port={p} && sudo firewall-cmd --reload；云服务器还要在安全组里放行该端口", { p });
}

/** ui 根下的东西（img/、fonts/、themes.css）的地址，末尾带斜杠。脚本里拼这几样的地址都走它，不各自数 ../。 */
export const SHARED = new URL("../../", import.meta.url).href;
