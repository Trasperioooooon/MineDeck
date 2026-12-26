// 图标表（MASTER 第 7 节）：内联 SVG，16 的格子，描线 1.3、圆角端点，颜色跟着字。全程序只有这一份。
// 没人用的不留。草图（design-system/redesign/kit.js）也从这里取图标。

const PATHS = {
  // 窗口三键：同草图 home.html 的 winMin / winMax / winClose；还原是草图没画的，照同一个格子画两个叠着的方框
  winMin: '<path d="M4 8h8"/>',
  winMax: '<rect x="4" y="4" width="8" height="8" rx="1"/>',
  winRestore: '<rect x="3.5" y="5.5" width="7" height="7" rx="1"/><path d="M5.5 5.5V4.5a1 1 0 0 1 1-1h5a1 1 0 0 1 1 1v5a1 1 0 0 1-1 1h-1"/>',
  winClose: '<path d="M4.5 4.5l7 7M11.5 4.5l-7 7"/>',
  // ---- 阶段 2 第二批：共用件 ----
  check: '<path d="M3.4 8.4l3 3 6.2-6.6"/>',
  warn: '<path d="M8 2.5L14.3 13.2H1.7z"/><path d="M8 6.4v3.2M8 11.4v.01"/>',
  x: '<path d="M4 4l8 8M12 4l-8 8"/>',
  info: '<circle cx="8" cy="8" r="5.8"/><path d="M8 7.3v3.5M8 5.2v.01"/>',
  copy: '<rect x="5.5" y="5.5" width="8" height="8" rx="1.5"/><path d="M10.5 5.5V4A1.5 1.5 0 009 2.5H4A1.5 1.5 0 002.5 4v5A1.5 1.5 0 004 10.5h1.5"/>',
  refresh: '<path d="M13 8a5 5 0 1 1-1.46-3.54"/><path d="M12.3 1.9v2.8H9.5"/>',
  spinner: '<path d="M8 2.2a5.8 5.8 0 105.8 5.8"/>',
  plus: '<path d="M8 3v10M3 8h10"/>',
  minus: '<path d="M4 8h8"/>',
  chevronDown: '<path d="M4 6.5 8 10.5l4-4"/>',
  chevronLeft: '<path d="M9.8 3.8 5.6 8l4.2 4.2"/>',
  chevronRight: '<path d="M6.2 3.8 10.4 8l-4.2 4.2"/>',
  search: '<circle cx="7" cy="7" r="4.3"/><path d="M10.3 10.3l3.2 3.2"/>',
  server: '<rect x="2.5" y="2.5" width="11" height="4.5" rx="1.2"/><rect x="2.5" y="9" width="11" height="4.5" rx="1.2"/><path d="M5 4.75h.01M5 11.25h.01"/>',

  // ---- 阶段 2 第二批：外壳 ----
  toolbox: '<path d="M5.5 4V2.8A.8.8 0 016.3 2h3.4a.8.8 0 01.8.8V4"/><rect x="2" y="4" width="12" height="9.5" rx="1.6"/><path d="M2 8h12M6.5 8v1.6h3V8"/>',
  gear: '<path d="M6.72 3.37L6.87 1.60A6.5 6.5 0 0 1 9.13 1.60L9.28 3.37A4.8 4.8 0 0 1 10.36 3.82L11.73 2.68A6.5 6.5 0 0 1 13.32 4.27L12.18 5.64A4.8 4.8 0 0 1 12.63 6.72L14.4 6.87A6.5 6.5 0 0 1 14.4 9.13L12.63 9.28A4.8 4.8 0 0 1 12.18 10.36L13.32 11.73A6.5 6.5 0 0 1 11.73 13.32L10.36 12.18A4.8 4.8 0 0 1 9.28 12.63L9.13 14.40A6.5 6.5 0 0 1 6.87 14.40L6.72 12.63A4.8 4.8 0 0 1 5.64 12.18L4.27 13.32A6.5 6.5 0 0 1 2.68 11.73L3.82 10.36A4.8 4.8 0 0 1 3.37 9.28L1.6 9.13A6.5 6.5 0 0 1 1.6 6.87L3.37 6.72A4.8 4.8 0 0 1 3.82 5.64L2.68 4.27A6.5 6.5 0 0 1 4.27 2.68L5.64 3.82A4.8 4.8 0 0 1 6.72 3.37Z"/><circle cx="8" cy="8" r="2.1"/>',
  sparkle: '<path d="M7 2.4l1.25 3.35L11.6 7l-3.35 1.25L7 11.6 5.75 8.25 2.4 7l3.35-1.25z"/><path d="M12.2 10.2l.5 1.3 1.3.5-1.3.5-.5 1.3-.5-1.3-1.3-.5 1.3-.5z"/>',

  // ---- 阶段 2 第三批：首页 ----
  clock: '<circle cx="8" cy="8" r="5.8"/><path d="M8 4.7V8l2.4 1.5"/>',
  bolt: '<path d="M9 2.2L4.2 9.2H7.3L6.6 13.8 11.8 6.6H8.4z" fill="currentColor"/>',
  star: '<path d="M8 1.8l1.9 3.9 4.3.6-3.1 3 .7 4.3L8 11.6l-3.8 2 .7-4.3-3.1-3 4.3-.6z"/>',
  starOn: '<path d="M8 1.8l1.9 3.9 4.3.6-3.1 3 .7 4.3L8 11.6l-3.8 2 .7-4.3-3.1-3 4.3-.6z" fill="currentColor"/>',
  more: '<circle cx="3.5" cy="8" r="1.15" fill="currentColor" stroke="none"/><circle cx="8" cy="8" r="1.15" fill="currentColor" stroke="none"/><circle cx="12.5" cy="8" r="1.15" fill="currentColor" stroke="none"/>',
  console: '<rect x="2" y="3" width="12" height="10" rx="1.6"/><path d="M4.8 6.5l1.8 1.5-1.8 1.5M8 10h3"/>',
  play: '<path d="M6 4l6 4-6 4z" fill="currentColor"/>',
  stop: '<rect x="4.6" y="4.6" width="6.8" height="6.8" rx="1.3" fill="currentColor"/>',
  globe: '<circle cx="8" cy="8" r="5.9"/><path d="M2.1 8h11.8M8 2.1c1.7 1.7 2.5 3.8 2.5 5.9S9.7 12.2 8 13.9C6.3 12.2 5.5 10.1 5.5 8S6.3 3.8 8 2.1z"/>',
  link: '<path d="M6.6 9.4 9.4 6.6"/><path d="M7 4.6 8.2 3.4a2.6 2.6 0 013.7 3.7L10.7 8.3"/><path d="M9 11.4 7.8 12.6a2.6 2.6 0 01-3.7-3.7L5.3 7.7"/>',
  folder: '<path d="M2.4 12.6V4.6h3.4l1.4 1.6h6.4v6.4z"/>',
  trash: '<path d="M2.8 4.4h10.4M6.3 4.4V2.8h3.4v1.6M4.3 4.4l.6 8.8h6.2l.6-8.8"/>',
  package: '<path d="M8 1.9l5.4 2.9v6.4L8 14.1 2.6 11.2V4.8z"/><path d="M2.7 4.9L8 7.7l5.3-2.8M8 7.7v6.3"/>',
  plug: '<path d="M6 2.2v2.6M10 2.2v2.6M4.6 4.8h6.8v2.4a3.4 3.4 0 01-6.8 0zM8 10.6v3.2"/>',
  doc: '<path d="M4.2 2.3h4.6l3 3v8.4H4.2z"/><path d="M8.6 2.4v3h3M6.2 8.6h3.6M6.2 10.9h3.6"/>',
  camera: '<path d="M2.6 5.6h2.1l1-1.5h4.6l1 1.5h2.1v7.4h-10.8z"/><circle cx="8" cy="9" r="2.2"/>',
  alipay: '<rect x="1.8" y="1.8" width="12.4" height="12.4" rx="3"/><path d="M4.4 5h7.2M8 3.4v3.4M4.8 7.2h5.8c-.9 2.6-3 4.4-5.2 4.4-1.1 0-1.7-.6-1.7-1.3 0-1.4 2.2-2 4.7-1.2 1.6.5 3 1.3 4.6 2.2"/>',
  wechat: '<path d="M10.95 6.6A5 4.3 0 1 0 2.17 8.76L1.6 11.3l1.9-1.58A5 4.3 0 0 0 6.6 10.27"/><path d="M14.02 12.51A4.2 3.6 0 1 0 12.9 13.32l1.7 1.08z"/><circle cx="4.3" cy="5.3" r=".75" fill="currentColor" stroke="none"/><circle cx="7.7" cy="5.3" r=".75" fill="currentColor" stroke="none"/><circle cx="9.3" cy="9.5" r=".7" fill="currentColor" stroke="none"/><circle cx="12.3" cy="9.5" r=".7" fill="currentColor" stroke="none"/>',
  // 阶段 3 到 6 并行开发：新图标只加在自己的分区里，加之前搜一遍别重名（并行约定第四节）
  // ---- 阶段 3：新建、导入、任务页 ----
  arrowLeft: '<path d="M12.5 8H4M7 4.5L3.5 8 7 11.5"/>',
  download: '<path d="M8 2.5v7.5M4.7 6.8L8 10l3.3-3.2M3 13h10"/>',
  share: '<path d="M7 4.4H3.4a1 1 0 00-1 1v7a1 1 0 001 1h7a1 1 0 001-1V8.8"/><path d="M9.7 2.2h4.1v4.1"/><path d="M13.6 2.4 6.7 9.3"/>',
  wifi: '<path d="M1.6 6.2a9 9 0 0112.8 0M3.8 8.6a5.8 5.8 0 018.4 0M6 11a2.7 2.7 0 014 0"/><circle cx="8" cy="13.3" r=".9" fill="currentColor" stroke="none"/>',
  voice: '<rect x="5.8" y="1.8" width="4.4" height="7.6" rx="2.2"/><path d="M3.4 7.6a4.6 4.6 0 009.2 0M8 12.2v2"/>',
  map: '<path d="M2.4 4.2L6 2.6l4 1.6 3.6-1.6v9.2L10 13.4l-4-1.6-3.6 1.6z"/><path d="M6 2.6v9.2M10 4.2v9.2"/>',
  archiveRestore: '<rect x="1.8" y="2.4" width="12.4" height="3.2" rx=".7"/><path d="M3 5.6v7a1.2 1.2 0 001.2 1.2h1.2M13 5.6v7a1.2 1.2 0 01-1.2 1.2h-1.2"/><path d="M6 10l2-2 2 2M8 8v5.8"/>',
  folderInput: '<path d="M2.4 7.2V4.6h3.4l1.4 1.6h6.4v6.4H2.4v-1.4"/><path d="M1 9.4h6.2M5.2 7.4l2 2-2 2"/>',
  launcher: '<rect x="2.2" y="2.2" width="11.6" height="11.6" rx="2"/><path d="M5.2 6h5.6M5.2 8.5h3.8M5.2 11h2.4"/>',
  // ---- 阶段 3 结束 ----
  // ---- 阶段 4：服务器详情页 ----
  arrowRight: '<path d="M3.5 8H12M9 4.5L12.5 8 9 11.5"/>',
  arrowUp: '<path d="M8 13V3.4M4.4 7 8 3.4 11.6 7"/>',
  chevronUp: '<path d="M4 9.5 8 5.5l4 4"/>',
  upload: '<path d="M8 10.5V3M4.7 6.2L8 3l3.3 3.2M3 13h10"/>',
  save: '<path d="M3.4 2.6h7l3 3v7.8h-10z"/><path d="M5.4 2.6v3.2h4.4V2.6M5.4 13.4V9.2h5.2v4.2"/>',
  restore: '<path d="M7.5 4.6 3 8l4.5 3.4zM13 4.6 8.5 8l4.5 3.4z" fill="currentColor"/>',
  player: '<circle cx="8" cy="5.4" r="2.6"/><path d="M3.5 12.9c0-2.5 2-4.2 4.5-4.2s4.5 1.7 4.5 4.2"/>',
  textSize: '<path d="M2 4h7M5.5 4v8.5M10 8h4.5M12.25 8v4.5"/>',
  lock: '<rect x="3.5" y="7" width="9" height="6.5" rx="1.4"/><path d="M5.5 7V5a2.5 2.5 0 015 0v2"/>',
  shield: '<path d="M8 2.2l5 1.8v3.7c0 2.9-2.1 5.2-5 6.1-2.9-.9-5-3.2-5-6.1V4z"/><path d="M5.9 8.1l1.5 1.5 2.8-3"/>',
  crown: '<path d="M2.6 5.3l2.8 2.6L8 3.6l2.6 4.3 2.8-2.6-1.1 6.2H3.7z"/><path d="M3.7 13.4h8.6"/>',
  crownOn: '<path d="M2.6 5.3l2.8 2.6L8 3.6l2.6 4.3 2.8-2.6-1.1 6.2H3.7z" fill="currentColor"/><path d="M3.7 13.4h8.6"/>',
  kick: '<path d="M9.3 2.8H4.1a1.3 1.3 0 00-1.3 1.3v7.8a1.3 1.3 0 001.3 1.3h5.2"/><path d="M10.9 5.4L13.5 8l-2.6 2.6M13.3 8H6.6"/>',
  ban: '<circle cx="8" cy="8" r="5.6"/><path d="M4.1 4.1l7.8 7.8"/>',
  pencil: '<path d="M10.6 2.8l2.6 2.6-7.6 7.6-3.2.6.6-3.2z"/><path d="M9.2 4.2l2.6 2.6"/>',
  bot: '<rect x="3" y="4.6" width="10" height="8.2" rx="2"/><path d="M8 2.2v2.4M6.1 8.3h.01M9.9 8.3h.01M6.3 10.7h3.4"/>',
  pick: '<path d="M3.2 12.8l6.4-6.4"/><path d="M5.6 3.6c2.4-1 5-.4 6.8 1.4 1.8 1.8 2.4 4.4 1.4 6.8"/>',
  heart: '<path d="M8 13.2S2.6 9.9 2.6 6.1A2.8 2.8 0 018 4.7a2.8 2.8 0 015.4 1.4C13.4 9.9 8 13.2 8 13.2z"/>',
  music: '<path d="M6 12V3.7l7-1.5v8.3"/><circle cx="4.3" cy="12" r="1.8"/><circle cx="11.3" cy="10.5" r="1.8"/>',
  headphones: '<path d="M2.8 10.2V8.3a5.2 5.2 0 0110.4 0v1.9"/><rect x="2.3" y="9.4" width="2.8" height="4.1" rx="1"/><rect x="10.9" y="9.4" width="2.8" height="4.1" rx="1"/>',
  send: '<path d="M13.5 2.5L7.5 8.5M13.5 2.5L9.4 13.5 7.5 8.5 2.5 6.6z"/>',
  pending: '<circle cx="8" cy="8" r="2.2"/>',
  palette: '<path d="M8 2.2a5.8 5.8 0 100 11.6c.9 0 1.3-.6 1.1-1.3-.3-.9.2-1.7 1.2-1.7h1.4a2.1 2.1 0 002.1-2.1C13.8 4.8 11.2 2.2 8 2.2z"/><path d="M5.2 7.2h.01M6.8 4.9h.01M9.6 4.9h.01M11.2 7.2h.01" stroke-width="1.8"/>',
  // ---- 阶段 4 结束 ----
  // ---- 阶段 5：全局设置、引导页、下载与更新 ----
  sun: '<circle cx="8" cy="8" r="3.1"/><path d="M8 1.6v1.7M8 12.7v1.7M14.4 8h-1.7M3.3 8H1.6M12.5 3.5l-1.2 1.2M4.7 11.3l-1.2 1.2M12.5 12.5l-1.2-1.2M4.7 4.7L3.5 3.5"/>',
  moon: '<path d="M13 9.6A5.6 5.6 0 016.4 3 5.6 5.6 0 1013 9.6z"/>',
  // 节日飘雪的开关（shell/season.js）：六瓣雪花，分叉靠近瓣尖、中间留空，16 像素下才不糊成一团；关着的时候加一道斜线
  snow: '<path d="M8 14.2L8 1.8M2.63 11.1L13.37 4.9M2.63 4.9L13.37 11.1M6.6 2.4L8 3.9L9.4 2.4M12.15 3.99L11.55 5.95L13.55 6.41M13.55 9.59L11.55 10.05L12.15 12.01M9.4 13.6L8 12.1L6.6 13.6M3.85 12.01L4.45 10.05L2.45 9.59M2.45 6.41L4.45 5.95L3.85 3.99"/>',
  snowOff: '<path d="M8 14.2L8 1.8M2.63 11.1L13.37 4.9M2.63 4.9L13.37 11.1M6.6 2.4L8 3.9L9.4 2.4M12.15 3.99L11.55 5.95L13.55 6.41M13.55 9.59L11.55 10.05L12.15 12.01M9.4 13.6L8 12.1L6.6 13.6M3.85 12.01L4.45 10.05L2.45 9.59M2.45 6.41L4.45 5.95L3.85 3.99" opacity=".5"/><path d="M2.4 2.4l11.2 11.2"/>',
  monitor: '<rect x="2.4" y="3" width="11.2" height="7.4" rx="1"/><path d="M6 13h4M8 10.4V13"/>',
  coffee: '<path d="M3 5.6h8.5v2.9a3.4 3.4 0 01-3.4 3.4H6.4A3.4 3.4 0 013 8.5z"/><path d="M11.5 6.3h1.2a1.6 1.6 0 010 3.1h-1.2"/><path d="M5.4 2.6v1.4M8 2.6v1.4"/>',
  phone: '<rect x="4.5" y="2.5" width="7" height="11" rx="1.4"/><path d="M7 11.4h2"/>',
  power: '<path d="M8 2.2v5.6"/><path d="M5.1 4.7a4.6 4.6 0 105.8 0"/>',
  key: '<circle cx="5.3" cy="10.7" r="2.7"/><path d="M7.3 8.7l5.2-5.2M10.4 5.6l1.7 1.7M11.9 4.1l1.5 1.5"/>',
  // ---- 阶段 5 结束 ----
  // ---- 阶段 6：AI 助手面板、工具箱 ----
  arrowUp: '<path d="M8 12.5v-9M4.2 7.3L8 3.5l3.8 3.8"/>',
  pencil: '<path d="M11.2 2.4l2.4 2.4-7.9 7.9H3.3v-2.4z"/><path d="M9.7 3.9l2.4 2.4"/>',
  clip: '<path d="M9.8 4.6L5.2 9.2a1.6 1.6 0 002.3 2.3l5-5a3.1 3.1 0 00-4.4-4.4l-5.2 5.2a4.6 4.6 0 006.5 6.5l4.4-4.4"/>',
  image: '<rect x="2.2" y="3" width="11.6" height="10" rx="1.6"/><circle cx="5.7" cy="6.3" r="1.1"/><path d="M2.6 11.6l3.4-3.2 2.5 2.3 2-1.8 3 2.7"/>',
  upload: '<path d="M8 10.5V3.2M5 6l3-3 3 3"/><path d="M2.8 10.5v2a1 1 0 001 1h8.4a1 1 0 001-1v-2"/>',
  player: '<circle cx="8" cy="5.4" r="2.6"/><path d="M3.2 13.4c.5-2.5 2.4-4 4.8-4s4.3 1.5 4.8 4"/>',
  lock: '<rect x="3.2" y="7.2" width="9.6" height="6.3" rx="1.5"/><path d="M5.4 7.2V5.3a2.6 2.6 0 015.2 0v1.9"/>',
  list: '<path d="M5.5 4.5h8M5.5 8h8M5.5 11.5h8"/><circle cx="3" cy="4.5" r=".8" fill="currentColor" stroke="none"/><circle cx="3" cy="8" r=".8" fill="currentColor" stroke="none"/><circle cx="3" cy="11.5" r=".8" fill="currentColor" stroke="none"/>',
  // ---- 阶段 6 结束 ----
  // ---- 文件管理（详情页「文件」，2026-12-16，同草图 detail-files.js 的 EXTRA_ICONS）----
  folderPlus: '<path d="M2 4.2c0-.7.5-1.2 1.2-1.2h2.9l1.5 1.6h5.2c.7 0 1.2.5 1.2 1.2v6c0 .7-.5 1.2-1.2 1.2H3.2C2.5 13 2 12.5 2 11.8z"/><path d="M8 7.1v3.8M6.1 9h3.8"/>',
  filePlus: '<path d="M9.2 2H4.4c-.7 0-1.2.5-1.2 1.2v9.6c0 .7.5 1.2 1.2 1.2h7.2c.7 0 1.2-.5 1.2-1.2V5.6z"/><path d="M9.2 2v3.6h3.6M8 7.9v3.8M6.1 9.8h3.8"/>',
  archive: '<rect x="2" y="2.6" width="12" height="3" rx=".8"/><path d="M3 5.6v6.8c0 .6.4 1 1 1h8c.6 0 1-.4 1-1V5.6M6.6 8.2h2.8"/>',
  moveTo: '<path d="M2 4.2c0-.7.5-1.2 1.2-1.2h2.9l1.5 1.6h5.2c.7 0 1.2.5 1.2 1.2v6c0 .7-.5 1.2-1.2 1.2H3.2C2.5 13 2 12.5 2 11.8z"/><path d="M5.8 9h4.4M8.6 7.4L10.2 9l-1.6 1.6"/>',
  trashBack: '<path d="M2.8 4.4h10.4M6.2 4.4V2.9h3.6v1.5M4.1 4.4l.6 8.4c0 .4.4.7.8.7h5c.4 0 .8-.3.8-.7l.6-8.4"/><path d="M6.3 10.3a1.9 1.9 0 103.5-1.1M10 7.4v1.8H8.2"/>',
  unzip: '<rect x="2" y="2.6" width="12" height="3" rx=".8"/><path d="M3 5.6v6.8c0 .6.4 1 1 1h8c.6 0 1-.4 1-1V5.6"/><path d="M8 7.4v4M6.4 9.8L8 11.4l1.6-1.6"/>',
  // ---- 文件管理结束 ----
  // ---- 云服务器（设置 → 云服务器，2026-12，同草图 settings-cloud.js 的 EXTRA_ICONS）----
  cloud: '<path d="M4.5 12.5h7.3a2.7 2.7 0 0 0 .3-5.38A4 4 0 0 0 4.4 6.3a3.1 3.1 0 0 0 .1 6.2z"/>',
  // ---- 云服务器结束 ----
  // ---- 资讯（底部胶囊，同草图 news.html 的 EXTRA_ICONS）----
  news: '<path d="M2.6 3.4h8.6v8.7a1.5 1.5 0 001.5 1.5H4.1a1.5 1.5 0 01-1.5-1.5z"/><path d="M11.2 6h2.2v6.1a1.5 1.5 0 01-1.5 1.5"/><path d="M4.9 6h4M4.9 8.4h4M4.9 10.8h2.6"/>',
  // ---- 资讯结束 ----
};

/** 图标的 SVG 片段（字符串）。cls 是另加的类名；读屏名称写在按钮上，图标本身 aria-hidden。 */
export function icon(name, cls = "") {
  if (!PATHS[name]) console.warn("没有这个图标：" + name);
  return `<svg class="ico${cls ? " " + cls : ""}" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.3" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">${PATHS[name] || ""}</svg>`;
}
