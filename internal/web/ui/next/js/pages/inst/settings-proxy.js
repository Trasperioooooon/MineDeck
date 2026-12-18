// 服务器详情页 →「设置 → 代理配置」。
// 只列代理端主配置，以及插件文件夹里直接放着的文本配置。保存走已有的配置接口：先备份，可以恢复上一份。
// 编辑区和保存条是和「文件」页共用的那一份（text-editor.js）；这一页只管上面那一排文件和读写哪个接口。

import { isLeft } from "../../core/api.js";
import { h } from "../../core/dom.js";
import { confirm } from "../../kit/confirm.js";
import { createSlider } from "../../kit/slide.js";
import { errorState, skeletonRows } from "../../kit/states.js";
import { createTextEditor } from "./text-editor.js";

export const styles = ["pages/inst-settings.css"];

const READ_LINES = 2000;
const MAX_PLUGIN = 40;
const PLUGIN_FILE = /^plugins\/[^/]+\/[^/]+\.(toml|json|json5|jsonc|yml|yaml|cfg|conf|properties|txt|ini|snbt)$/i;

const MAIN = {
  velocity: [
    { path: "velocity.toml", note: "监听地址、后端列表、转发方式。多数项保存后要重启才读。" },
    { path: "forwarding.secret", note: "整份都是转发密钥，要和每台子服对上。" },
  ],
  waterfall: [
    { path: "config.yml", note: "监听地址、后端列表、是否转发。多数项保存后要重启才读。" },
  ],
};

const enc = name => encodeURIComponent(name);
const SCOPE_TIP = "只列主配置，和插件文件夹里直接放着的文本。不能上传、删除，也不能浏览整个文件夹。";

export function mount(ctx, shell) {
  let inst = shell.getInst();
  let files = [];
  let current = "";
  let loaded = false;
  let loadErr = null;
  let root = null;
  let chipsEl = null;
  let chipSlider = null; // 文件那一排的滑动选中框（slide.js，同设置页的分组标签）

  const ed = createTextEditor(ctx, {
    getInst: () => inst,
    read: readConfig,
    write: (path, { content, base, ack }) => ctx.api.put(`/api/instances/${enc(inst.name)}/config`, {
      path, mode: "replace", content,
      ...(ack ? { ack: true } : {}),
      ...(base ? { base } : {}),
    }),
    undo: (path, { ack }) => ctx.api.put(`/api/instances/${enc(inst.name)}/config`, {
      path, mode: "undo", ...(ack ? { ack: true } : {}),
    }),
    restart: () => ctx.api.post(`/api/instances/${enc(inst.name)}/restart`),
    onChanged: () => shell.refreshNoWait(),
    noun: "配置",
    who: "代理端",
    tipAttr: "title",
    texts: {
      noFile: { title: "没有可改的配置", subtitle: "这台代理端还没有主配置，插件文件夹里也没有直接放着的文本配置。" },
      errTitle: "这份配置读不出来",
      errHint: "可以换上面另一份。",
      missingSub: "第一次启动以后才会生成。",
      truncated: "这份配置超过 2000 行，这一页改不了。请在运行 MineDeck 的电脑上用外部编辑器打开。",
      saveFail: "保存配置失败",
    },
  });

  async function readConfig(path) {
    try {
      const data = await ctx.api.get(`/api/instances/${enc(inst.name)}/config?path=${enc(path)}&lines=${READ_LINES}`);
      const hasContent = typeof data.content === "string";
      return {
        missing: false,
        truncated: !!data.more,
        content: hasContent ? data.content : "",
        hasContent,
        hash: String(data.hash || ""),
        secret: !!data.secret,
        hasBackup: !!data.hasBackup,
      };
    } catch (e) {
      if (isLeft(e)) throw e;
      if (e && e.status === 404) return { missing: true, truncated: false, content: "", hasContent: false, hash: "", secret: false, hasBackup: false };
      throw e;
    }
  }

  async function loadList() {
    const mains = (MAIN[inst && inst.core] || []).map(m => ({ ...m, kind: "main" }));
    let plugins = [];
    try {
      const data = await ctx.api.get(`/api/instances/${enc(inst.name)}/config?path=plugins`);
      plugins = (data.files || [])
        .map(f => String(f.path || ""))
        .filter(p => PLUGIN_FILE.test(p))
        .sort((a, b) => a.localeCompare(b, "en"));
    } catch (e) {
      if (isLeft(e)) throw e;
      if (!(e && e.status === 404)) throw e;
    }
    const extra = plugins.length > MAX_PLUGIN;
    files = mains.concat(plugins.slice(0, MAX_PLUGIN).map(path => ({
      path,
      kind: "plugin",
      note: "插件文件夹里直接放着的文本配置。再深一层这里不列。",
      extra,
    })));
    if (!files.some(f => f.path === current)) current = files[0] ? files[0].path : "";
  }

  async function pick(path) {
    if (path === current) return;
    if (ed.dirty()) {
      const ch = await ctx.wait(confirm({
        icon: "warn",
        danger: true,
        title: "放弃未保存的修改？",
        body: "当前这份配置还有修改没保存，换文件后会丢掉。",
        okText: "放弃修改",
        cancelText: "继续编辑",
      }));
      if (ch !== "ok") return;
    }
    current = path;
    ed.select(path);
    renderBox();
    if (!(await ed.load())) return; // 又换了一份：等最后那次读回来再画
    loaded = true;
    renderBox();
  }

  function chipLabel(f) {
    return f.kind === "plugin" ? f.path.slice("plugins/".length) : f.path;
  }

  function renderBox() {
    if (!root || !ed.box) {
      render();
      return;
    }
    if (chipsEl) {
      for (const btn of chipsEl.querySelectorAll(".st-chip")) {
        const on = btn.dataset.px === current;
        btn.classList.toggle("is-on", on);
        btn.setAttribute("aria-selected", on ? "true" : "false");
      }
      if (chipSlider) chipSlider.place();
    }
    ed.paint();
  }

  function dropChipSlider() {
    if (chipSlider) {
      chipSlider.destroy();
      chipSlider = null;
    }
  }

  function render() {
    dropChipSlider();
    chipsEl = null;
    if (loadErr) {
      root = h("div", { class: "px" }, errorState("无法读取代理配置", loadErr, { onRetry: () => ctx.run(reload) }));
      ctx.el.replaceChildren(root);
      return;
    }
    const local = shell.isLocal();
    const filesTip = local
      ? SCOPE_TIP
      : `${SCOPE_TIP} 正在远程管理：这些配置可以改；打开服务器文件夹只能在运行 MineDeck 的电脑上。`;
    chipsEl = h("div", { class: "px-files", role: "tablist", "aria-label": "可改的配置", title: filesTip });
    for (const f of files) {
      const on = f.path === current;
      const tip = f.note + (f.extra ? " 插件配置较多，这里只列出前 40 个。" : "");
      const btn = h("button", {
        type: "button",
        class: "st-chip" + (on ? " is-on" : ""),
        role: "tab",
        "aria-selected": on ? "true" : "false",
        "data-px": f.path,
        title: tip,
        text: chipLabel(f),
        onclick: () => ctx.run(() => pick(f.path)),
      });
      chipsEl.append(btn);
    }
    const { box, savebar } = ed.mountInto(h("div", { class: "px-box" }));
    const parts = [files.length ? chipsEl : null, box, savebar.el];
    root = h("div", { class: "px" }, ...parts.filter(Boolean));
    ctx.el.replaceChildren(root);
    if (files.length) {
      chipSlider = createSlider(chipsEl, { itemSelector: ".st-chip.is-on", axis: "both" });
      requestAnimationFrame(() => { if (chipSlider && root && root.isConnected) chipSlider.place(false); });
    }
    renderBox();
  }

  async function reload() {
    loadErr = null;
    ctx.el.replaceChildren(h("div", { class: "px" }, skeletonRows({ count: 4, widths: [72, 48, 66, 40] })));
    try {
      await loadList();
      ed.select(current);
      await ed.load();
      loaded = true;
    } catch (e) {
      if (isLeft(e)) return;
      loadErr = e;
      loaded = false;
    }
    render();
  }

  ctx.run(reload);

  return {
    onInstUpdate(next) {
      const prev = inst && inst.status;
      inst = next;
      if (!loaded) return;
      ed.onInstUpdate(prev);
    },
    destroy() {
      dropChipSlider();
      ed.destroy();
    },
  };
}
