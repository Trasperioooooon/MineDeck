// 引导卡上的步骤。带 entry 的是核对过的入口（internal/assistant/guide_entries.json），步骤由程序给出；
// 不带的是模型自己写的：它看不到界面，写的按钮不一定存在，卡片上照实标明。

import { season } from "../../core/host.js";

// 飘雪开关只有窗口版在适用的日子才有（shell/season.js）。日期由宿主给，同步就能读到；半球要加载一张表才能判断，晚一点到
let snow = !!season();
if (snow) import("../season.js").then(m => m.inSeason()).then(on => { snow = on; }, reportError);

/** 核对过的入口在这个窗口里没有时的原因，有就回空串。 */
export const entryMissing = entry => (entry === "window.snow" && !snow ? "当前没有飘雪开关，仅窗口版在适用季节提供。" : "");

/** 卡片上的步骤。 */
export const stepsText = g => (!g.instruction || g.entry ? g.instruction || "" : "AI 说明（未核实）：" + g.instruction);
