// 整页缩放（MASTER 第 4.1 节，前端结构第八节）：
// 页面固定按 1280×800 排。局域网的浏览器视口宽 < 1280 或高 < 800 时，按 min(宽 / 1280, 高 / 800, 1)
// 经 html { zoom } 等比缩小，同时在 <html data-scale> 上记下当前比例；视口够大时清空还原。
// 窗口版由宿主经 WebView2 的页面缩放处理，这里什么都不做，绝不缩两次。
// 嵌入模式（远端页面装进本机窗口 1280×760 的框里，没有自己的标题栏）：基准高度换成框的 760，
// 框正好 1280×760 时比例为 1，比它小时按同样的公式缩。

import { env } from "../core/env.js";

const BASE_W = 1280;
const BASE_H = 800;
const EMBED_H = 760; // 嵌入模式的基准高度（框的高，见文件头）
const MIN_SCALE = 0.1;

let scale = 1;

/** 当前整页缩放比例（窗口版和视口够大时为 1）。 */
export const currentScale = () => scale;

function apply() {
  const root = document.documentElement;
  if (env.isWindow) return;
  const baseH = env.isEmbed ? EMBED_H : BASE_H;
  const w = window.innerWidth;
  const h = window.innerHeight;
  if (w > 0 && h > 0 && (w < BASE_W || h < baseH)) {
    const s = Math.max(MIN_SCALE, Math.min(w / BASE_W, h / baseH, 1));
    scale = s;
    const text = String(s);
    root.style.zoom = text;
    root.dataset.scale = text;
  } else {
    scale = 1;
    root.style.zoom = "";
    delete root.dataset.scale;
  }
}

/** 启动整页缩放监听（窗口版什么都不做）。返回解除监听的函数。 */
export function mountScale() {
  if (env.isWindow) return () => {};
  apply();
  addEventListener("resize", apply);
  return () => {
    removeEventListener("resize", apply);
    scale = 1;
    document.documentElement.style.zoom = "";
    delete document.documentElement.dataset.scale;
  };
}
