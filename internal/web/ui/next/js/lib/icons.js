// 图标表（MASTER 第 7 节）：内联 SVG，16 的格子，描线 1.3、圆角端点，颜色跟着字。全程序只有这一份。
// 这一批只有标题栏的窗口三键；旧界面 app.js 里的图标和各页草图补的（EXTRA_ICONS）跟着用到它们的共用件和页面并进来，没人用的不带。

const PATHS = {
  // 窗口三键：同草图 home.html 的 winMin / winMax / winClose；还原是草图没画的，照同一个格子画两个叠着的方框
  winMin: '<path d="M4 8h8"/>',
  winMax: '<rect x="4" y="4" width="8" height="8" rx="1"/>',
  winRestore: '<rect x="3.5" y="5.5" width="7" height="7" rx="1"/><path d="M5.5 5.5V4.5a1 1 0 0 1 1-1h5a1 1 0 0 1 1 1v5a1 1 0 0 1-1 1h-1"/>',
  winClose: '<path d="M4.5 4.5l7 7M11.5 4.5l-7 7"/>',
};

/** 图标的 SVG 片段（字符串）。cls 是另加的类名；读屏名称写在按钮上，图标本身 aria-hidden。 */
export function icon(name, cls = "") {
  if (!PATHS[name]) console.warn("没有这个图标：" + name);
  return `<svg class="ico${cls ? " " + cls : ""}" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.3" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">${PATHS[name] || ""}</svg>`;
}
