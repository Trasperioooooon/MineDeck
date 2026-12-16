// 运行环境（前端结构第二节）：是不是窗口版、是不是本机、两套界面共用的东西在哪。
// 窗口版的判断在 core/host.js 里（宿主的函数只在那里碰），这里转交。

import { appInfo } from "./data.js";
import { isWindow } from "./host.js";

/**
 * 都是值（读属性，不带括号），免得一个是值、一个是函数，写成 if (env.isLocal) 恒为真：
 *   env.isWindow  窗口版（宿主注入了 hostWin… 那几个函数）；局域网的浏览器里是 false
 *   env.isLocal   是不是本机：以 GET /api/app 的 local 为准；还没取到时，窗口版算本机，浏览器里先不算
 *   env.isLinux   MineDeck 跑在 Linux 上（GET /api/app 的 platform，同后端 runtime.GOOS）：启动脚本是 run.sh、路径举例放在数据目录下这类说法看它；
 *                 还没取到时算 false（照 Windows 的说法）
 */
export const env = {
  get isWindow() { return isWindow; },
  get isLocal() { return appInfo.value ? !!appInfo.value.local : isWindow; },
  get isLinux() { return !!appInfo.value && appInfo.value.platform === "linux"; },
};

/** ui 根下两套界面共用的东西（img/、fonts/、themes.css）的地址，末尾带斜杠。切换那天新界面挪到 ui 根下，这里跟着改成 "../../"。 */
export const SHARED = new URL("../../../", import.meta.url).href;
