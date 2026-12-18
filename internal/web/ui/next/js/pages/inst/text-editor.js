// 服务器详情页里共用的文本编辑区：「设置 → 代理配置」和「文件」都用这一份。
// 一次只编辑一份文件：读进来、深色底等宽字的编辑框（自己画的细滚动条）、底下共用的保存条（保存、放弃修改、几项没保存）、
// 「恢复上一份」、打开以后别处改过的不覆盖（409）、远程只能整份换的转发密钥、服务器开着时「保存后需重启生效」和「立即重启」。
// 页面只交进来怎么读、怎么存、怎么恢复上一份，以及几句因页面而异的字；编辑区画进页面给的那一块（box），保存条由页面摆。

import { isLeft } from "../../core/api.js";
import { h } from "../../core/dom.js";
import { confirm } from "../../kit/confirm.js";
import { setHold } from "../../kit/hold.js";
import { createSavebar } from "../../kit/savebar.js";
import { attachVScroll } from "../../kit/scroll.js";
import { emptyState, errorState, skeletonRows } from "../../kit/states.js";
import { setTip } from "../../kit/tip.js";
import { toast, toastErr } from "../../kit/toast.js";
import { icon } from "../../lib/icons.js";

const UNDO_TIP = "会用上次保存前的备份盖掉现在的内容。现在这份会另存，但不会变成下一次恢复的目标。";

/**
 * 建一个编辑区。o：
 *   getInst()         现在的服务器（看开没开、重启时用）
 *   read(path)        读一份：返回 { missing, truncated, content, hasContent, hash, secret, hasBackup }；读不出来抛错
 *   write(path, { content, base, ack })   存：返回 { hash?, hasBackup? }；别处改过了抛 status 409 的错
 *   undo(path, { ack })                   恢复上一份：返回 { kept? }
 *   restart()         立即重启这台服务器
 *   onChanged()       存完、恢复完以后（页面顺手刷新页头之类）
 *   readonly(path)    这一份现在不能改的原因（空串是能改）；能改不能改会变的，页面变了以后调 paintHold()
 *   label(path)       确认框、提示里怎么称呼这份文件（默认就是路径）
 *   noun              「配置」或「文件」（「这份配置在别处改过了」）
 *   who               重启的是什么（「代理端」「服务器」）
 *   tipAttr           "title"（代理配置页原样用 title）或 "tip"（自己画的悬停提示）
 *   texts             { noFile: { title, subtitle }, errTitle, errHint, missingSub, truncated, saveFail }
 */
export function createTextEditor(ctx, o = {}) {
  const {
    getInst,
    read,
    write,
    undo: undoReq,
    restart,
    onChanged = () => {},
    readonly = () => "",
    label = p => p,
    noun = "配置",
    who = "服务器",
    tipAttr = "title",
    texts = {},
  } = o;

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
  let ready = false; // 读过一次了（换文件、读完以前不算没保存）
  let loading = false; // 换了文件、新的那份还没读回来：编辑区显示加载中，不能打字、保存、恢复
  let loadSeq = 0; // 读当前这份的序号：连着换文件时只认最后一次读
  let pendingRestart = false;
  let restarting = false;
  let alive = true;

  let box = null;
  let actsEl = null;
  let undoBtn = null;
  let roEl = null;
  let edEl = null;
  let edScroll = null; // 编辑框的细滚动条（scroll.js），换掉编辑框前要收掉
  let savebar = null;

  const inst = () => (typeof getInst === "function" ? getInst() : null);
  const running = () => { const i = inst(); return !!i && i.status !== "stopped"; };
  const live = () => { const i = inst(); return !!i && i.status === "running"; };
  const roWhy = () => (current && !loading && !fileErr && !missing ? (readonly(current) || "") : "");
  const dirty = () => ready && !loading && !missing && !truncated && !fileErr && cur !== base;

  function setHint(el, text) {
    if (tipAttr === "title") el.title = text || "";
    else setTip(el, text || "");
  }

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
        h("span", { text: `已保存，重启${who}后生效` }),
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
    const i = inst();
    if (restarting || !i) return;
    const online = Math.floor(Number(i.onlineCount) || 0);
    if (online > 0) {
      const ch = await ctx.wait(confirm({
        icon: "refresh",
        danger: true,
        title: `重启「${i.name}」？`,
        body: `当前有 ${online} 名玩家在线，重启将断开其连接。`,
        okText: "立即重启",
        cancelText: "取消",
      }));
      if (ch !== "ok") return;
    }
    restarting = true;
    paintSaveNote();
    try {
      await restart();
      pendingRestart = false;
      toast("已发起重启");
      onChanged();
    } catch (e) {
      if (isLeft(e)) throw e;
      toastErr(`重启${who}失败`, e);
    } finally {
      restarting = false;
      paintSaveNote();
    }
  }

  /** 换到另一份（还没读）：编辑区换成加载中，旧的编辑框不留着，免得把上一份的正文和指纹存到这一份的路径上。 */
  function select(path) {
    current = path || "";
    pendingRestart = false;
    loading = !!current;
  }

  /**
   * 读 current 那一份，结果放进状态。连着点两份时先发的可能后回来：
   * 回来时已经不是最后一次读的，就不动状态，返回 false（由最后那次读来画）。离开了抛 PageLeft。
   */
  async function load() {
    const seq = ++loadSeq;
    const path = current;
    let got = null;
    let err = null;
    if (path) {
      try {
        got = await read(path);
      } catch (e) {
        if (isLeft(e)) throw e;
        err = e;
      }
      if (seq !== loadSeq) return false;
    }
    loading = false;
    ready = true;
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
    missing = !!got.missing;
    truncated = !!got.truncated;
    isSecret = !!got.secret;
    secretOnly = !!got.secret && !got.hasContent;
    fileHash = got.hash || "";
    hasBackup = !!got.hasBackup;
    base = got.content || "";
    cur = base;
    return true;
  }

  async function save() {
    if (!dirty()) return true;
    if (roWhy()) return false;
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
      const res = await write(path, { content: next, base: fileHash, ack: secret });
      if (path === current) {
        if (res && res.hash) fileHash = String(res.hash);
        if (res && typeof res.hasBackup === "boolean") hasBackup = res.hasBackup;
        if (secretOnly) {
          // 整份密钥存完不回显，输入框清空；存的这一会儿又改了的，留着新输入、照旧算没保存
          base = "";
          if (cur === next) {
            cur = "";
            const inp = box && box.querySelector(".px-new");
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
      toast(`已保存 ${label(path)}`);
      onChanged();
      return true;
    } catch (e) {
      if (isLeft(e)) throw e;
      if (e && e.status === 409) {
        const ch = await ctx.wait(confirm({
          icon: "warn",
          danger: true,
          title: `这份${noun}在别处改过了`,
          body: "磁盘上的内容已经变化，本次未覆盖保存。要丢弃当前修改并重新读取最新内容，还是先保留当前修改以便复制出来？",
          okText: "重新读取",
          cancelText: "保留当前修改",
        }));
        if (ch === "ok" && path === current) {
          try {
            await load();
            pendingRestart = false;
            paint();
          } catch (err) {
            if (isLeft(err)) throw err;
            paint();
          }
        }
        return false;
      }
      toastErr(texts.saveFail || `保存${noun}失败`, e);
      return false;
    }
  }

  function discard() {
    cur = base;
    const ta = box && box.querySelector(".px-ed");
    if (ta && ta.value !== base) ta.value = base;
    if (edScroll) edScroll.paint();
    const inp = box && box.querySelector(".px-new");
    if (inp && inp.value !== base) inp.value = base;
    if (savebar) savebar.update();
    paintSaveNote();
  }

  async function undo() {
    if (!current || loading || missing || !!fileErr || !hasBackup || roWhy()) return;
    const path = current;
    const secret = isSecret;
    const body = "现在磁盘上的内容会被上次保存前的备份盖掉。当前这份会另存一份，但不能靠再点一次找回来。"
      + (dirty() ? "页面上未保存的修改也会一并丢掉。" : "");
    const ch = await ctx.wait(confirm({
      icon: "restore",
      danger: true,
      title: secret ? "恢复上一份转发密钥？" : `恢复上一份 ${label(path)}？`,
      body,
      okText: "确认恢复",
      cancelText: "取消",
    }));
    if (ch !== "ok") return;
    try {
      const res = await undoReq(path, { ack: secret });
      toast(res && res.kept ? `已恢复上一份 ${label(path)}，原内容已另存至 ${res.kept}` : `已恢复上一份 ${label(path)}`);
      // 恢复的这一会儿已经换到别的文件：那一份的内容和没存的修改不动，只在还停在这份时重读
      if (path === current) {
        await load();
        pendingRestart = live();
        paint();
      }
      onChanged();
    } catch (e) {
      if (isLeft(e)) throw e;
      toastErr("没能恢复上一份", e);
    }
  }

  const nounFile = noun === "文件" ? "文件" : `${noun}文件`; // 「配置文件」「文件」

  function undoHoldReason() {
    if (!current) return `没有可恢复的${nounFile}`;
    if (loading) return `正在读取这份${noun}`;
    if (missing) return `${nounFile}尚未生成，没有可恢复的备份`;
    if (fileErr) return `这份${noun}当前无法读取，不能恢复上一份`;
    const ro = roWhy();
    if (ro) return ro;
    if (!hasBackup) return "还没有可恢复的备份";
    return "";
  }

  function paintUndo() {
    if (!undoBtn) return;
    const hold = undoHoldReason();
    setHold(undoBtn, hold);
    if (tipAttr === "title") undoBtn.title = hold || UNDO_TIP;
    else setTip(undoBtn, hold || UNDO_TIP);
  }

  /** 能改不能改变了（服务器开关、任务占着、局域网开关）：只换编辑框的只读、左下的「只读」和「恢复上一份」，不重画。 */
  function paintHold() {
    const ro = roWhy();
    if (edEl && !truncated) {
      if (edEl.tagName === "TEXTAREA") edEl.readOnly = !!ro;
      else edEl.disabled = !!ro;
    }
    if (roEl) {
      roEl.hidden = !ro;
      setHint(roEl, ro);
    }
    paintUndo();
    if (savebar) savebar.update();
    paintSaveNote();
  }

  function dropEdScroll() {
    if (edScroll) {
      edScroll.destroy();
      edScroll = null;
    }
  }

  /**
   * 建好放编辑区的那一块和保存条（页面重画外框时再调一次：旧的保存条会先收掉）。
   * into：放编辑区的元素（代理配置页是 .px-box，文件页是栏里的一块）。返回 { box, savebar }。
   */
  function mountInto(into) {
    dropEdScroll();
    if (savebar) {
      savebar.destroy();
      savebar = null;
    }
    box = into;
    undoBtn = h("button", {
      type: "button",
      class: "k-btn px-undo",
      onclick: () => ctx.run(undo),
    }, h("span", { class: "k-btn-lbl", html: icon("restore") }, "恢复上一份"));
    roEl = h("span", { class: "px-ro", hidden: true },
      h("span", { html: icon("lock") }).firstElementChild,
      h("span", { text: "只读" }),
    );
    actsEl = h("div", { class: "px-acts" }, roEl, undoBtn);
    savebar = createSavebar({
      ctx,
      dirty: () => (dirty() ? 1 : 0),
      save,
      discard,
      why: () => roWhy(),
      saveText: "保存",
    });
    return { box, savebar };
  }

  /** 按现在的状态画编辑区（换了文件、读回来、出错时）。 */
  function paint() {
    if (!box || !alive) return;
    const bodyNodes = [];
    let edWrap = null;
    let ed = null;
    edEl = null;
    if (loading) {
      bodyNodes.push(skeletonRows({ count: 4, widths: [72, 48, 66, 40] }));
    } else if (!current) {
      const nf = texts.noFile || { title: `没有可改的${noun}`, subtitle: "" };
      bodyNodes.push(emptyState({ icon: "info", title: nf.title, subtitle: nf.subtitle }));
    } else if (fileErr) {
      bodyNodes.push(errorState(texts.errTitle || `这份${noun}读不出来`, fileErr, {
        hint: texts.errHint || "",
        onRetry: () => ctx.run(async () => { await load(); paint(); }),
      }));
    } else if (missing) {
      bodyNodes.push(emptyState({
        icon: "doc",
        title: `还没有 ${current}`,
        subtitle: texts.missingSub || "第一次启动以后才会生成。",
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
      edEl = inp;
      bodyNodes.push(h("div", { class: "px-remote" },
        h("p", { class: "px-note" }, "看不到现在的密钥，只能整份换成新的。"),
        inp,
      ));
    } else {
      const ta = h("textarea", {
        class: "px-ed",
        spellcheck: "false",
        wrap: "off",
        "aria-label": label(current),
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
      edEl = ta;
      edWrap = h("div", { class: "px-edw" }, ta);
      bodyNodes.push(edWrap);
      if (truncated && texts.truncated) {
        bodyNodes.push(h("p", { class: "px-note" }, texts.truncated));
      }
    }
    dropEdScroll();
    box.replaceChildren(...bodyNodes.filter(Boolean), actsEl);
    if (ed) edScroll = attachVScroll({ wrap: edWrap, list: ed });
    paintHold();
  }

  return {
    get current() { return current; },
    get ready() { return ready; },
    get loading() { return loading; },
    get box() { return box; },
    get savebar() { return savebar; },
    get secretOnly() { return secretOnly; },
    dirty,
    select,
    load,
    mountInto,
    paint,
    paintHold,
    save: () => (savebar ? savebar.save() : save()),
    discard,
    /** 服务器状态变了（每次轮询都会来）：没开着就不再提示重启。 */
    onInstUpdate(prevStatus) {
      const i = inst();
      if (!ready) return;
      if (prevStatus !== (i && i.status)) {
        if (!live()) pendingRestart = false;
        paintSaveNote();
      }
    },
    destroy() {
      alive = false;
      dropEdScroll();
      if (savebar) {
        savebar.destroy();
        savebar = null;
      }
    },
  };
}
