// 服务器详情页 →「设置 → 代理配置」。
// 只列代理端主配置，以及插件文件夹里直接放着的文本配置。保存走已有的配置接口：先备份，可以恢复上一份。
// 不是文件管理器：不能上传、删除，也不能浏览整个服务器文件夹。

import { isLeft } from "../../core/api.js";
import { h } from "../../core/dom.js";
import { confirm } from "../../kit/confirm.js";
import { createSavebar } from "../../kit/savebar.js";
import { emptyState, errorState, skeletonRows } from "../../kit/states.js";
import { toast, toastErr } from "../../kit/toast.js";
import { icon } from "../../lib/icons.js";

export const styles = ["pages/inst-settings.css"];

const READ_LINES = 2000;
const MAX_PLUGIN = 40;
const PLUGIN_FILE = /^plugins\/[^/]+\/[^/]+\.(toml|json|json5|jsonc|yml|yaml|cfg|conf|properties|txt|ini|snbt)$/i;

const MAIN = {
  velocity: [
    { path: "velocity.toml", note: "监听地址、后端服务器列表、转发方式。改完要重启代理端才生效。" },
    { path: "forwarding.secret", note: "转发密钥，要和每台子服对上。整份都是密钥，操作记录里不会留下原文。" },
  ],
  waterfall: [
    { path: "config.yml", note: "监听地址、后端服务器、是否转发。改完要重启代理端才生效。" },
  ],
};

const enc = name => encodeURIComponent(name);

export function mount(ctx, shell) {
  let inst = shell.getInst();
  let files = [];
  let current = "";
  let base = "";
  let cur = "";
  let missing = false;
  let truncated = false;
  let isSecret = false;
  let secretOnly = false;
  let fileHash = "";
  let loaded = false;
  let loadErr = null;
  let pendingRestart = false;
  let restarting = false;
  let savebar = null;
  let root = null;

  const running = () => !!inst && inst.status !== "stopped";
  const live = () => !!inst && inst.status === "running";
  const dirty = () => loaded && !missing && !truncated && cur !== base;
  const metaOf = path => files.find(f => f.path === path) || null;

  function paintSaveNote() {
    if (!savebar) return;
    if (pendingRestart && live()) {
      const btn = h("button", {
        type: "button",
        class: "k-btn st-sbar-re",
        disabled: restarting || undefined,
      },
        h("span", { html: icon(restarting ? "spinner" : "refresh", restarting ? "k-spin" : "") }).firstElementChild,
        h("span", { text: restarting ? "正在重启" : "立即重启" }),
      );
      btn.addEventListener("click", () => ctx.run(doRestart));
      savebar.setNote([
        h("span", { html: icon("warn") }).firstElementChild,
        h("span", { text: "已保存，重启代理端后生效" }),
        btn,
      ], restarting ? "pending-busy" : "pending");
      return;
    }
    if (running() && dirty()) {
      savebar.setNote("保存后需重启生效", "live");
      return;
    }
    savebar.setNote("", "none");
  }

  async function doRestart() {
    if (restarting || !inst) return;
    const online = Math.floor(Number(inst.onlineCount) || 0);
    if (online > 0) {
      const ch = await ctx.wait(confirm({
        icon: "refresh",
        danger: true,
        title: `重启「${inst.name}」？`,
        body: `当前有 ${online} 名玩家在线，重启将断开其连接。`,
        okText: "立即重启",
        cancelText: "取消",
      }));
      if (ch !== "ok") return;
    }
    restarting = true;
    paintSaveNote();
    try {
      await ctx.api.post(`/api/instances/${enc(inst.name)}/restart`);
      pendingRestart = false;
      toast("已发起重启");
      shell.refreshNoWait();
    } catch (e) {
      if (isLeft(e)) throw e;
      toastErr("重启代理端失败", e);
    } finally {
      restarting = false;
      paintSaveNote();
    }
  }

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
      };
    } catch (e) {
      if (isLeft(e)) throw e;
      if (e && e.status === 404) return { missing: true, truncated: false, content: "", hasContent: false, hash: "", secret: false };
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
      note: "插件自己文件夹里的文本配置。再往里一层的文件这里不列。改完通常要重启才生效。",
      extra,
    })));
    if (!files.some(f => f.path === current)) current = files[0] ? files[0].path : "";
  }

  async function loadCurrent() {
    if (!current) {
      missing = true;
      truncated = false;
      isSecret = false;
      secretOnly = false;
      fileHash = "";
      base = "";
      cur = "";
      return;
    }
    const got = await readConfig(current);
    missing = got.missing;
    truncated = got.truncated;
    isSecret = !!got.secret;
    secretOnly = !!got.secret && !got.hasContent;
    fileHash = got.hash || "";
    base = got.content;
    cur = got.content;
  }

  async function pick(path) {
    if (path === current) return;
    if (dirty()) {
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
    pendingRestart = false;
    try {
      await loadCurrent();
      loaded = true;
      loadErr = null;
    } catch (e) {
      if (isLeft(e)) throw e;
      loadErr = e;
    }
    render();
  }

  async function save() {
    if (!dirty()) return true;
    const path = current;
    const next = cur;
    const secret = isSecret;
    if (secret) {
      const ch = await ctx.wait(confirm({
        icon: "warn",
        danger: true,
        title: "保存转发密钥？",
        body: "这份文件是转发密钥，要和每台子服对上。保存会盖掉现在的内容，旧的一份会先备份。",
        okText: "确认保存",
        cancelText: "取消",
      }));
      if (ch !== "ok") return false;
    }
    try {
      const res = await ctx.api.put(`/api/instances/${enc(inst.name)}/config`, {
        path, mode: "replace", content: next,
        ...(secret ? { ack: true } : {}),
        ...(fileHash ? { base: fileHash } : {}),
      });
      if (path === current) {
        if (res && res.hash) fileHash = String(res.hash);
        if (secretOnly) {
          base = "";
          cur = "";
          const inp = root && root.querySelector(".px-new");
          if (inp && inp.value !== "") inp.value = "";
        } else {
          base = next;
          cur = next;
        }
      }
      if (live()) pendingRestart = true;
      paintSaveNote();
      if (savebar) savebar.update();
      toast(`已保存 ${path}`);
      shell.refreshNoWait();
      return true;
    } catch (e) {
      if (isLeft(e)) throw e;
      if (e && e.status === 409) {
        const ch = await ctx.wait(confirm({
          icon: "warn",
          danger: true,
          title: "这份配置在别处改过了",
          body: "磁盘上的内容已经变化，本次未覆盖保存。要丢弃当前修改并重新读取最新内容，还是先保留当前修改以便复制出来？",
          okText: "重新读取",
          cancelText: "保留当前修改",
        }));
        if (ch === "ok" && path === current) {
          try {
            await loadCurrent();
            loadErr = null;
            pendingRestart = false;
            render();
          } catch (err) {
            if (isLeft(err)) throw err;
            loadErr = err;
            render();
          }
        }
        return false;
      }
      toastErr("保存配置失败", e);
      return false;
    }
  }

  function discard() {
    cur = base;
    const ta = root && root.querySelector(".px-ed");
    if (ta && ta.value !== base) ta.value = base;
    const inp = root && root.querySelector(".px-new");
    if (inp && inp.value !== base) inp.value = base;
    if (savebar) savebar.update();
    paintSaveNote();
  }

  async function undo() {
    if (!current || missing) return;
    const path = current;
    const secret = isSecret;
    const body = "会用上次保存前留下的备份盖掉现在磁盘上的内容。现在这份会另存一份，但不会成为下一次「恢复上一份」的目标。"
      + (dirty() ? "页面上未保存的修改也会一并丢掉。" : "");
    const ch = await ctx.wait(confirm({
      icon: "warn",
      danger: true,
      title: secret ? "恢复上一份转发密钥？" : "恢复上一份？",
      body,
      okText: "确认恢复",
      cancelText: "取消",
    }));
    if (ch !== "ok") return;
    try {
      const res = await ctx.api.put(`/api/instances/${enc(inst.name)}/config`, {
        path, mode: "undo", ...(secret ? { ack: true } : {}),
      });
      toast(res && res.kept ? `已恢复上一份 ${path}，原内容已另存至 ${res.kept}` : `已恢复上一份 ${path}`);
      await loadCurrent();
      pendingRestart = live();
      render();
      shell.refreshNoWait();
    } catch (e) {
      if (isLeft(e)) throw e;
      toastErr("没能恢复上一份", e);
    }
  }

  function chipLabel(f) {
    return f.kind === "plugin" ? f.path.slice("plugins/".length) : f.path;
  }

  function render() {
    if (savebar) {
      savebar.destroy();
      savebar = null;
    }
    const local = shell.isLocal();
    const note = h("p", { class: "px-note" },
      "只改列出的这些文本配置：代理端自己的主配置，以及插件文件夹里直接放着的配置。不能上传、删除，也不能浏览整个服务器文件夹。保存前会自动留一份备份。",
    );
    const remote = local ? null : h("p", { class: "px-note" },
      "正在远程管理：这些配置可以改；打开服务器文件夹只能在运行 MineDeck 的电脑上。",
    );
    if (loadErr) {
      root = h("div", { class: "px" }, note, remote, errorState("无法读取代理配置", loadErr, { onRetry: () => ctx.run(reload) }));
      ctx.el.replaceChildren(root);
      return;
    }
    const chips = h("div", { class: "px-files", role: "tablist", "aria-label": "可改的配置" });
    for (const f of files) {
      const on = f.path === current;
      const btn = h("button", {
        type: "button",
        class: "st-chip" + (on ? " is-on" : ""),
        role: "tab",
        "aria-selected": on ? "true" : "false",
        "data-px": f.path,
        title: f.path,
        text: chipLabel(f),
        onclick: () => ctx.run(() => pick(f.path)),
      });
      chips.append(btn);
    }
    const meta = metaOf(current);
    const fileNote = meta
      ? h("p", { class: "px-note" }, meta.note + (meta.extra ? " 插件配置较多，这里只列出前 40 个。" : ""))
      : null;
    const box = h("div", { class: "px-box" });
    if (!current) {
      box.append(emptyState({ icon: "info", title: "没有可改的配置", subtitle: "这台代理端还没有主配置，插件文件夹里也没有直接放着的文本配置。" }));
    } else if (missing) {
      box.append(emptyState({
        icon: "info",
        title: `还没有 ${current}`,
        subtitle: "代理端第一次启动时会自己生成。生成以后就可以在这里改，不必打开服务器文件夹。",
      }));
    } else if (secretOnly) {
      const inp = h("input", {
        type: "text",
        class: "px-new",
        spellcheck: "false",
        autocomplete: "off",
        placeholder: "输入新的转发密钥",
        "aria-label": "新的转发密钥，整份替换",
      });
      inp.value = cur;
      inp.addEventListener("input", () => {
        cur = inp.value;
        if (savebar) savebar.update();
        paintSaveNote();
      });
      const undoBtn = h("button", { type: "button", class: "k-btn", text: "恢复上一份", onclick: () => ctx.run(undo) });
      box.append(
        h("p", { class: "px-note" }, "远程管理看不到现在的密钥，只能整份换成新的。保存前仍会先确认。"),
        inp,
        h("div", { class: "px-acts" }, undoBtn),
      );
    } else {
      const ta = h("textarea", {
        class: "px-ed",
        spellcheck: "false",
        wrap: "off",
        "aria-label": current,
        readonly: truncated ? "" : undefined,
      });
      ta.value = cur;
      if (!truncated) {
        ta.addEventListener("input", () => {
          cur = ta.value;
          if (savebar) savebar.update();
          paintSaveNote();
        });
      }
      box.append(ta);
      if (truncated) {
        box.append(h("p", { class: "px-note" }, "这份配置超过 2000 行，这一页改不了。请在运行 MineDeck 的电脑上用外部编辑器打开。"));
      }
      const undoBtn = h("button", {
        type: "button",
        class: "k-btn",
        text: "恢复上一份",
        onclick: () => ctx.run(undo),
      });
      box.append(h("div", { class: "px-acts" }, undoBtn));
    }
    const parts = [note, remote, files.length ? chips : null, fileNote, box];
    if (current && !missing && !truncated) {
      savebar = createSavebar({
        ctx,
        dirty: () => (dirty() ? 1 : 0),
        save,
        discard,
        saveText: "保存配置",
      });
      parts.push(savebar.el);
    }
    root = h("div", { class: "px" }, ...parts.filter(Boolean));
    ctx.el.replaceChildren(root);
    paintSaveNote();
    if (savebar) savebar.update();
  }

  async function reload() {
    loadErr = null;
    ctx.el.replaceChildren(h("div", { class: "px" }, skeletonRows({ count: 4, widths: [72, 48, 66, 40] })));
    try {
      await loadList();
      await loadCurrent();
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
      if (prev !== (inst && inst.status)) {
        if (!live()) pendingRestart = false;
        paintSaveNote();
      }
    },
    destroy() {
      if (savebar) {
        savebar.destroy();
        savebar = null;
      }
    },
  };
}
