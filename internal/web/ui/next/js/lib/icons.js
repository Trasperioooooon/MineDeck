// 图标表（MASTER 第 7 节）：内联 SVG，16 的格子，描线 1.3、圆角端点，颜色跟着字。全程序只有这一份。
// 这一批只有标题栏的窗口三键；旧界面 app.js 里的图标和各页草图补的（EXTRA_ICONS）跟着用到它们的共用件和页面并进来，没人用的不带。

const PATHS = {
  // 窗口三键：同草图 home.html 的 winMin / winMax / winClose；还原是草图没画的，照同一个格子画两个叠着的方框
  winMin: '<path d="M4 8h8"/>',
  winMax: '<rect x="4" y="4" width="8" height="8" rx="1"/>',
  winRestore: '<rect x="3.5" y="5.5" width="7" height="7" rx="1"/><path d="M5.5 5.5V4.5a1 1 0 0 1 1-1h5a1 1 0 0 1 1 1v5a1 1 0 0 1-1 1h-1"/>',
  winClose: '<path d="M4.5 4.5l7 7M11.5 4.5l-7 7"/>',
  // ---- 阶段 2 第二批：外壳 ----
  toolbox: '<path d="M5.5 4V2.8A.8.8 0 016.3 2h3.4a.8.8 0 01.8.8V4"/><rect x="2" y="4" width="12" height="9.5" rx="1.6"/><path d="M2 8h12M6.5 8v1.6h3V8"/>',
  gear: '<path d="M6.72 3.37L6.87 1.60A6.5 6.5 0 0 1 9.13 1.60L9.28 3.37A4.8 4.8 0 0 1 10.36 3.82L11.73 2.68A6.5 6.5 0 0 1 13.32 4.27L12.18 5.64A4.8 4.8 0 0 1 12.63 6.72L14.4 6.87A6.5 6.5 0 0 1 14.4 9.13L12.63 9.28A4.8 4.8 0 0 1 12.18 10.36L13.32 11.73A6.5 6.5 0 0 1 11.73 13.32L10.36 12.18A4.8 4.8 0 0 1 9.28 12.63L9.13 14.40A6.5 6.5 0 0 1 6.87 14.40L6.72 12.63A4.8 4.8 0 0 1 5.64 12.18L4.27 13.32A6.5 6.5 0 0 1 2.68 11.73L3.82 10.36A4.8 4.8 0 0 1 3.37 9.28L1.6 9.13A6.5 6.5 0 0 1 1.6 6.87L3.37 6.72A4.8 4.8 0 0 1 3.82 5.64L2.68 4.27A6.5 6.5 0 0 1 4.27 2.68L5.64 3.82A4.8 4.8 0 0 1 6.72 3.37Z"/><circle cx="8" cy="8" r="2.1"/>',
  sparkle: '<path d="M7 2.4l1.25 3.35L11.6 7l-3.35 1.25L7 11.6 5.75 8.25 2.4 7l3.35-1.25z"/><path d="M12.2 10.2l.5 1.3 1.3.5-1.3.5-.5 1.3-.5-1.3-1.3-.5 1.3-.5z"/>',
  plus: '<path d="M8 3v10M3 8h10"/>',
  chevronRight: '<path d="M6.2 3.8 10.4 8l-4.2 4.2"/>',
};

/** 图标的 SVG 片段（字符串）。cls 是另加的类名；读屏名称写在按钮上，图标本身 aria-hidden。 */
export function icon(name, cls = "") {
  if (!PATHS[name]) console.warn("没有这个图标：" + name);
  return `<svg class="ico${cls ? " " + cls : ""}" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.3" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">${PATHS[name] || ""}</svg>`;
}
