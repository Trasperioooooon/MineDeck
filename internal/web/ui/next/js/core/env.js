// 运行环境（前端结构第二节）：是不是窗口版、是不是本机、两套界面共用的东西在哪。

import { appInfo } from "./data.js";

/** 窗口版：宿主注入了 hostWin… 那几个函数（同旧界面的判断）。局域网的浏览器里没有。 */
export const inWindow = typeof window.hostWinClose === "function";

/** 是不是本机：以 GET /api/app 的 local 为准；还没取到时，窗口版算本机，浏览器里先不算。 */
export const isLocal = () => (appInfo.value ? !!appInfo.value.local : inWindow);

/** ui 根下两套界面共用的东西（img/、fonts/、themes.css）的地址，末尾带斜杠。切换那天新界面挪到 ui 根下，这里跟着改成 "../../"。 */
export const SHARED = new URL("../../../", import.meta.url).href;
