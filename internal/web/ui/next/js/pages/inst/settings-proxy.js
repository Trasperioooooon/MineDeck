// 服务器详情页 →「设置 → 代理配置」。
// 只列代理端主配置，以及插件文件夹里直接放着的文本配置。保存走已有的配置接口：先备份，可以恢复上一份。
// 不是文件管理器：不能上传、删除，也不能浏览整个服务器文件夹。

import { isLeft } from "../../core/api.js";
import { h } from "../../core/dom.js";
import { confirm } from "../../kit/confirm.js";
import { setHold } from "../../kit/hold.js";
import { createSavebar } from "../../kit/savebar.js";
import { attachVScroll } from "../../kit/scroll.js";
import { createSlider } from "../../kit/slide.js";
import { emptyState, errorState, skeletonRows } from "../../kit/states.js";
import { toast, toastErr } from "../../kit/toast.js";
import { icon } from "../../lib/icons.js";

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
const UNDO_TIP = "会用上次保存前的备份盖掉现在的内容。现在这份会另存，但不会变成下一次恢复的目标。";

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
  let fileErr = null;
  let hasBackup = false;
  let loaded = false;
  let loadErr = null;
  let pendingRestart = false;
  let restarting = false;
  let savebar = null;
  let root = null;
  let chipsEl = null;
  let boxEl = null;
  let actsEl = null;
  let undoBtn = null;
  let edScroll = null; // 编辑框的细滚动条（scroll.js），换掉编辑框前要收掉
  let chipSlider = null; // 文件那一排的滑动选中框（slide.js，同设置页的分组标签）
  let loadSeq = 0; // 读当前这份的序号：连着换文件时只认最后一次读
  let loading = false; // 换了文件、新的那份还没读回来：编辑区显示加载中，不能打字、保存、恢复

  const running = () => !!inst && inst.status !== "stopped";
  const live = () => !!inst && inst.status === "running";
  const dirty = () => loaded && !loading && !missing && !truncated && !fileErr && cur !== base;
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

  // 读 current 那一份，结果放进页面状态。连着点两个文件时先发的可能后回来：
  // 回来时已经不是最后一次读的，就不动页面状态，返回 false（由最后那次读来画）。
  async function loadCurrent() {
    const seq = ++loadSeq;
    const path = current;
    let got = null;
    let err = null;
    if (path) {
      try {
        got = await readConfig(path);
      } catch (e) {
        if (isLeft(e)) throw e;
        err = e;
      }
      if (seq !== loadSeq) return false;
    }
    loading = false;
    fileErr = err;
    if (!path || err) {
      missing = !path;
      truncated = false;
      isSecret = false;
      secretOnly = false;
      fileHash = "";
      hasBackup = false;
      base = "";
      cur = "";
      return true;
    }
    missing = got.missing;
    truncated = got.truncated;
    isSecret = !!got.secret;
    secretOnly = !!got.secret && !got.hasContent;
    fileHash = got.hash || "";
    hasBackup = !!got.hasBackup;
    base = got.content;
    cur = got.content;
    return true;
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
    // 新的那份读回来之前，编辑区换成加载中：旧的编辑框不留着，免得把上一份的正文和指纹存到这一份的路径上
    loading = true;
    renderBox();
    if (!(await loadCurrent())) return; // 又换了一份：等最后那次读回来再画
    loaded = true;
    renderBox();
  }

  async function save() {
    if (!dirty()) return true;
    const path = current;
    const next = cur;
    const secret = isSecret;
    if (secret) {
      const ch = await ctx.wait(confirm({
        icon: "key",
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
        if (res && typeof res.hasBackup === "boolean") hasBackup = res.hasBackup;
        if (secretOnly) {
          // 整份密钥存完不回显，输入框清空；存的这一会儿又改了的，留着新输入、照旧算没保存
          base = "";
          if (cur === next) {
            cur = "";
            const inp = root && root.querySelector(".px-new");
            if (inp && inp.value !== "") inp.value = "";
          }
        } else {
          // 只挪 base：存的这一会儿又打了字的话，cur 比存进去的新，照旧算没保存
          base = next;
        }
        paintUndo();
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
            pendingRestart = false;
            renderBox();
          } catch (err) {
            if (isLeft(err)) throw err;
            renderBox();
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
    if (edScroll) edScroll.paint();
    const inp = root && root.querySelector(".px-new");
    if (inp && inp.value !== base) inp.value = base;
    if (savebar) savebar.update();
    paintSaveNote();
  }

  async function undo() {
    if (!current || loading || missing || !!fileErr || !hasBackup) return;
    const path = current;
    const secret = isSecret;
    const body = "现在磁盘上的内容会被上次保存前的备份盖掉。当前这份会另存一份，但不能靠再点一次找回来。"
      + (dirty() ? "页面上未保存的修改也会一并丢掉。" : "");
    const ch = await ctx.wait(confirm({
      icon: "restore",
      danger: true,
      title: secret ? "恢复上一份转发密钥？" : `恢复上一份 ${path}？`,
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
      // 恢复的这一会儿已经换到别的文件：那一份的内容和没存的修改不动，只在还停在这份时重读
      if (path === current) {
        await loadCurrent();
        pendingRestart = live();
        renderBox();
      }
      shell.refreshNoWait();
    } catch (e) {
      if (isLeft(e)) throw e;
      toastErr("没能恢复上一份", e);
    }
  }

  function chipLabel(f) {
    return f.kind === "plugin" ? f.path.slice("plugins/".length) : f.path;
  }

  function undoHoldReason() {
    if (!current) return "没有可恢复的配置文件";
    if (loading) return "正在读取这份配置";
    if (missing) return "配置文件尚未生成，没有可恢复的备份";
    if (fileErr) return "这份配置当前无法读取，不能恢复上一份";
    if (!hasBackup) return "还没有可恢复的备份";
    return "";
  }

  function paintUndo() {
    if (!undoBtn) return;
    const hold = undoHoldReason();
    setHold(undoBtn, hold);
    undoBtn.title = hold || UNDO_TIP;
  }

  function dropEdScroll() {
    if (edScroll) {
      edScroll.destroy();
      edScroll = null;
    }
  }

  function renderBox() {
    if (!root || !boxEl) {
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
    const bodyNodes = [];
    let edWrap = null;
    let ed = null;
    if (loading) {
      bodyNodes.push(skeletonRows({ count: 4, widths: [72, 48, 66, 40] }));
    } else if (!current) {
      bodyNodes.push(emptyState({ icon: "info", title: "没有可改的配置", subtitle: "这台代理端还没有主配置，插件文件夹里也没有直接放着的文本配置。" }));
    } else if (fileErr) {
      bodyNodes.push(errorState("这份配置读不出来", fileErr, {
        hint: "可以换上面另一份。",
        onRetry: () => ctx.run(async () => { await loadCurrent(); renderBox(); }),
      }));
    } else if (missing) {
      bodyNodes.push(emptyState({
        icon: "doc",
        title: `还没有 ${current}`,
        subtitle: "第一次启动以后才会生成。",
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
      bodyNodes.push(h("div", { class: "px-remote" },
        h("p", { class: "px-note" }, "看不到现在的密钥，只能整份换成新的。"),
        inp,
      ));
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
      ed = ta;
      edWrap = h("div", { class: "px-edw" }, ta);
      bodyNodes.push(edWrap);
      if (truncated) {
        bodyNodes.push(h("p", { class: "px-note" }, "这份配置超过 2000 行，这一页改不了。请在运行 MineDeck 的电脑上用外部编辑器打开。"));
      }
    }
    dropEdScroll();
    boxEl.replaceChildren(...bodyNodes, actsEl);
    if (ed) edScroll = attachVScroll({ wrap: edWrap, list: ed });
    paintUndo();
    paintSaveNote();
    if (savebar) savebar.update();
  }

  function dropChipSlider() {
    if (chipSlider) {
      chipSlider.destroy();
      chipSlider = null;
    }
  }

  function render() {
    dropEdScroll();
    dropChipSlider();
    if (savebar) {
      savebar.destroy();
      savebar = null;
    }
    chipsEl = null;
    boxEl = null;
    actsEl = null;
    undoBtn = null;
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
    undoBtn = h("button", {
      type: "button",
      class: "k-btn px-undo",
      onclick: () => ctx.run(undo),
    }, h("span", { class: "k-btn-lbl", html: icon("restore") }, "恢复上一份"));
    actsEl = h("div", { class: "px-acts" }, undoBtn);
    boxEl = h("div", { class: "px-box" });
    savebar = createSavebar({
      ctx,
      dirty: () => (dirty() ? 1 : 0),
      save,
      discard,
      saveText: "保存",
    });
    const parts = [files.length ? chipsEl : null, boxEl, savebar.el];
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
      dropEdScroll();
      dropChipSlider();
      if (savebar) {
        savebar.destroy();
        savebar = null;
      }
    },
  };
}
