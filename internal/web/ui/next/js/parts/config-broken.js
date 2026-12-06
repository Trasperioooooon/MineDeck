// config.json 读不出来时的那一句提示（GET /api/app 的 configBroken）：引导页（「下载源 ｜ 服务器存放文件夹」下面一行）和
// 首页提示胶囊的浮层（「全局设置」一栏）两处用同样的字，照草图 design-system/redesign/welcome.js、home.html 的 CFGB。
// 程序这时照默认设置运行，原文件另存在 config.json 旁边；另存没成功时换一句。

import { esc } from "../core/dom.js";

// 悬停里的第二句：两种情况一样
const KEEP_TIP = "按默认设置运行期间，备份保留份数为默认值（手动 10 份、定时 24 份），下次备份时将删除超出的旧备份。";

/**
 * cb 是 /api/app 的 configBroken（没有就返回 null）。mono 是包文件名的等宽字样式类（各页自己的）。返回：
 *   head  第一段（HTML）「config.json 无法读取，本次按默认设置运行」
 *   sub   第二段（HTML）另存成了哪个文件，或者没能另存
 *   tone  第二段的颜色：另存了 "warn"，没能另存 "bad"
 *   tip   悬停说明（纯文本，换行分两句）
 */
export function configBrokenText(cb, mono) {
  if (!cb || typeof cb !== "object") return null;
  const file = name => `<span class="${mono}">${esc(name)}</span>`;
  const head = `${file("config.json")} 无法读取，本次按默认设置运行`;
  if (cb.kept && cb.keptAs) {
    return {
      head,
      sub: `原设置已另存为 ${file(cb.keptAs)}`,
      tone: "warn",
      tip: "如需用回原设置，请先关闭 MineDeck，将另存的文件修正后重命名为 config.json。在此之前，接管的服务器和其他存放位置中的服务器不会显示。\n" + KEEP_TIP,
    };
  }
  return {
    head,
    sub: "原文件未能另存，下次保存设置时将被覆盖",
    tone: "bad",
    tip: "如需保留原设置，请先关闭 MineDeck，自行复制一份 config.json。\n" + KEEP_TIP,
  };
}
