// 三个入口共用菜单。语言只影响本设备，不通过设置接口保存。
import { h, language, tr } from "../core/dom.js";
import { hasWizardDraft, unsaved } from "../core/router.js";
import { icon } from "../lib/icons.js";
import { openMenu } from "./menu.js";

let switching = false;

export function createPicker({ confirmLeave, askLeave, editing, busy, packs, container, refresh, align = "right" }) {
  const { lang, names, preference } = language;
  const name = names[lang];
  const label = tr("lang.title", "语言");
  const glyph = key => h("span", { "aria-hidden": "true", html: icon(key) });
  const button = h("button", {
    type: "button", class: "k-btn lang-open", "aria-label": tr("lang.current", "语言 · {lang}", { lang: name }),
    "aria-haspopup": "listbox", "aria-expanded": "false",
    onclick() {
      if (switching || busy?.()) return;
      const options = [["auto", tr("lang.auto", "跟随系统")], ...Object.entries(names)].map(([value, text]) => ({
        value, label: text, lang: value === "auto" ? lang : value, checked: preference === value,
      }));
      openMenu(button, options, { role: "listbox", label, align, keepAtAnchor: true, onSelect: item => change(item.value) });
    },
  }, glyph("globe"), h("span", { lang, text: name }), glyph("chevronDown"));

  async function change(choice) {
    if (switching || (choice === preference && !language.failed.size) || busy?.()) return;
    switching = true;
    try {
      const targetLanguage = language.resolveLanguage(choice).lang;
      // 密码和向导草稿不能靠重放写请求恢复，也不能替用户保存。
      if ((editing?.() || hasWizardDraft()) &&
          await askLeave({ targetLanguage, discardOnly: true }) !== "discard") return;
      if (!await confirmLeave({ targetLanguage }) || unsaved() || busy?.() || !button.isConnected) return;
      try {
        localStorage.setItem("amh_lang", choice);
      } catch {
        // 无法持久化时只供本次重载读取一次，不在地址中传入数据。
        if (!refresh) history.replaceState({ ...history.state, mdLangOnce: choice }, "");
      }
      if (!refresh) {
        location.reload();
        return;
      }
      container.inert = true;
      try {
        await language.activate(choice, packs);
        document.documentElement.lang = targetLanguage;
        refresh();
      } finally { container.inert = false; }
    } finally { switching = false; }
  }

  return button;
}
