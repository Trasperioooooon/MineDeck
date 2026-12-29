// config.json 读不出来时的那一句提示（GET /api/app 的 configBroken）：引导页（「下载源 ｜ 服务器存放文件夹」下面一行）和
// 首页提示胶囊的浮层（「全局设置」一栏）两处用同样的字，照草图 design-system/redesign/welcome.js、home.html 的 CFGB。
// 程序这时照默认设置运行，原文件另存在 config.json 旁边；另存没成功时换一句。

import { esc, h, tr, trNodes } from "../core/dom.js";

/**
 * cb 是 /api/app 的 configBroken（没有就返回 null）。mono 是包文件名的等宽字样式类（各页自己的）。返回：
 *   head  第一段（HTML）「config.json 无法读取，本次按默认设置运行」
 *   sub   第二段（HTML）另存成了哪个文件，或者没能另存
 *   tone  第二段的颜色：另存了 "warn"，没能另存 "bad"
 *   tip   悬停说明（纯文本，换行分两句）
 */
export function configBrokenText(cb, mono) {
  if (!cb || typeof cb !== "object") return null;
  // 首页接收 HTML。先用文本节点装入译文与文件名，再序列化。
  const file = text => h("span", { class: mono, text });
  const head = h("span", null, trNodes("home.config.failed", "{configFile} 无法读取，本次按默认设置运行", {
    configFile: file("config.json"),
  })).innerHTML;
  const keepTip = tr("home.config.session", "本次运行期间，不会按保留份数自动删除旧备份；下次启动后恢复清理，默认保留手动 10 份、定时 24 份。");
  if (cb.kept && cb.keptAs) {
    return {
      head,
      sub: h("span", null, trNodes("home.config.saved", "原设置已另存为 {backupFile}", {
        backupFile: file(cb.keptAs),
      })).innerHTML,
      tone: "warn",
      tip: tr("home.config.restore", "如需用回原设置，请先关闭 MineDeck，将另存的文件修正后重命名为 config.json。在此之前，接管的服务器和其他存放位置中的服务器不会显示。\n{keepTip}", { keepTip }),
    };
  }
  return {
    head,
    sub: esc(tr("home.config.retained", "原文件未能另存，下次保存设置时将被覆盖")),
    tone: "bad",
    tip: tr("home.config.keep", "如需保留原设置，请先关闭 MineDeck，自行复制一份 config.json。\n{keepTip}", { keepTip }),
  };
}

/** 引导页把两段写成一行。整句取词，中间的标点和语序由各语言自己决定。返回 { nodes, tip }，没有 cb 时返回 null。 */
export function configBrokenLine(cb, mono) {
  const text = configBrokenText(cb, mono);
  if (!text) return null;
  const configFile = h("span", { class: mono, text: "config.json" });
  return {
    nodes: cb.kept && cb.keptAs
      ? trNodes("welcome.config.saved", "{configFile} 无法读取，本次按默认设置运行；原设置已另存为 {backupFile}", {
          configFile, backupFile: h("span", { class: mono, text: cb.keptAs }),
        })
      : trNodes("welcome.config.retained", "{configFile} 无法读取，本次按默认设置运行；原文件未能另存，下次保存设置时将被覆盖", { configFile }),
    tip: text.tip,
  };
}
