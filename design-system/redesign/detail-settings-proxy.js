// 服务器详情页 →「设置 → 代理配置」草图（2026-12-09，等作者看过再改 internal/web/ui/next/ 里的程序）。
// 外壳：detail.html 里代理端的设置子页多了「代理配置」。地址 ?kind=proxy&tab=settings&sub=proxy
// 几种样子用 &px= ：
//   （不写）本机打开 velocity.toml，编辑区是深色底、浅色字
//   remote  远程管理：forwarding.secret 不出原文，只有「换成新的」
//   missing 还没有这份文件
//   error   这一份读不出来，文件列表还在
// 说明性的话放在悬停里，不铺在页上。保存条复用 detail-settings.css 的 .st-bar，保存按钮的字是「保存」。
// 编辑框不出系统滚动条：同程序（internal/web/ui/next 里用 kit/scroll.js），外面套一层 .px-edw，右边是自己画的细条（ctx.thinBar）。
// 恢复上一份与远程保存密钥都走共用的 KIT.confirm（危险样式，默认聚焦「取消」）；缺失/读取失败时「恢复上一份」按 kit.js 第 9 条置灰并悬停/点击说明原因。
(() => {
  window.DETAIL_TABS = window.DETAIL_TABS || {};
  const EASE_IN = "cubic-bezier(.4, 0, 1, 1)", EASE_OUT = "cubic-bezier(.2, .7, .2, 1)";
  const esc = s => String(s).replace(/[&<>"]/g, c => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" })[c]);
  const setTip = (el, text) => {
    if (!el || (el.getAttribute("title") ?? el.dataset.tip ?? "") === (text || "")) return;
    if (text) el.title = text; else el.removeAttribute("title");
    delete el.dataset.tip;
  };
  const rise = (el, i = 0) => el.animate(
    [{ opacity: 0, transform: "translateY(5px)" }, { opacity: 1, transform: "none" }],
    { duration: 220, delay: i * 22, easing: EASE_OUT, fill: "backwards" },
  );

  const FILES = [
    ["velocity.toml", "监听地址、后端列表、转发方式。多数项保存后要重启才读。"],
    ["forwarding.secret", "整份都是转发密钥，要和每台子服对上。"],
    ["ViaVersion/config.yml", "插件文件夹里直接放着的文本配置。再深一层这里不列。"],
  ];
  const SAMPLE = `bind = "0.0.0.0:25577"\nmotd = "大厅"\nplayer-info-forwarding-mode = "modern"\n\n[servers]\nlobby = "127.0.0.1:25566"\n`;
  const UNDO_TIP = "会用上次保存前的备份盖掉现在的内容。现在这份会另存，但不会变成下一次恢复的目标。";

  let C = null;
  const STATE = {};

  function getMode(ctx = C) {
    const m = ctx?.QS?.get("px") || "edit";
    return ["edit", "remote", "missing", "error"].includes(m) ? m : "edit";
  }

  function data(ctx = C) {
    const mode = getMode(ctx);
    const key = `${ctx?.kind || "proxy"}:${mode}`;
    if (!STATE[key]) {
      const init = mode === "edit" ? SAMPLE : "";
      STATE[key] = {
        mode,
        file: mode === "remote" ? "forwarding.secret" : "velocity.toml",
        base: init,
        cur: init,
        saving: false,
        pending: false,
        restarting: false,
        notice: "",
      };
    }
    return STATE[key];
  }

  const root = () => document.querySelector(".cp > .px:not(.fade-out)");
  // 编辑框的细滚动条：第一次挂上，之后再调就是重画一次（内容变了、换了值以后）
  const paintThin = () => { const w = root()?.querySelector(".px-edw"); if (w && C) C.thinBar(w); };
  const editable = D => D && (D.mode === "edit" || D.mode === "remote");
  const isDirty = D => editable(D) && D.cur !== D.base;
  const running = () => C && C.st !== "stopped";
  const live = () => C && C.st === "running";

  function undoHoldReason(mode) {
    if (mode === "missing") return "配置文件尚未生成，没有可恢复的备份";
    if (mode === "error") return "这份配置当前无法读取，不能恢复上一份";
    return "";
  }

  function saveCleanTip(mode) {
    if (mode === "missing") return "配置文件尚未生成";
    if (mode === "error") return "当前配置无法读取";
    return "暂无未保存的修改";
  }

  function noteMode(D) {
    if (!editable(D)) return "";
    if (D.notice === "restored") return "restored";
    if (D.notice === "saved") return "saved";
    if (D.pending && live()) return "pending";
    if (running() && isDirty(D)) return "live";
    return "";
  }

  function noteHTML(D, mode) {
    if (mode === "live") return `<i data-ic="warn"></i><span>保存后需重启生效</span>`;
    if (mode === "restored") return `<i data-ic="check"></i><span>已另存当前内容，并恢复上一份</span>`;
    if (mode === "saved") return `<i data-ic="check"></i><span>${D.mode === "remote" ? "已替换转发密钥" : `已保存 ${esc(D.file)}`}</span>`;
    if (mode === "pending") {
      return `<i data-ic="warn"></i><span>已保存，重启代理端后生效</span>`
        + `<button type="button" class="st-btn" data-px="restart"${D.restarting ? " disabled" : ""}>`
        + `${D.restarting ? `<i data-ic="spinner" class="st-spin"></i>正在重启` : `<i data-ic="refresh"></i>立即重启`}</button>`;
    }
    return "";
  }

  function paintNote(D, instant) {
    const el = root()?.querySelector(".st-note");
    if (!el) return;
    const mode = noteMode(D);
    if (el.dataset.mode === mode && !D.restarting) return;
    el.dataset.mode = mode;
    const tok = el._tok = (el._tok || 0) + 1;
    const show = () => {
      if (el._tok !== tok) return;
      el.innerHTML = noteHTML(D, mode);
      C.KIT.hydrate(el);
      if (!instant) [...el.children].forEach(rise);
    };
    if (instant || !el.children.length) { show(); return; }
    el.getAnimations({ subtree: true }).forEach(a => a.cancel());
    el.animate([{ opacity: 1, transform: "none" }, { opacity: 0, transform: "translateY(-5px)" }], { duration: 90, easing: EASE_IN }).onfinish = show;
  }

  function paintBar(D) {
    const r = root();
    if (!r) return;
    const on = isDirty(D);
    const nEl = r.querySelector(".st-n");
    const disEl = r.querySelector(".st-discard");
    const saveEl = r.querySelector(".st-save");
    if (on) nEl.lastElementChild.textContent = "1 项修改未保存";
    nEl.classList.toggle("on", on);
    disEl.classList.toggle("on", on);
    disEl.tabIndex = on ? 0 : -1;
    if (!D.saving) {
      saveEl.classList.toggle("on", on);
      if (on) {
        saveEl.removeAttribute("aria-disabled");
        setTip(saveEl, "");
      } else {
        saveEl.setAttribute("aria-disabled", "true");
        setTip(saveEl, saveCleanTip(D.mode));
      }
    }
    paintNote(D);
  }

  function html(ctx) {
    C = ctx;
    const D = data(ctx);
    const mode = D.mode;
    const remote = mode === "remote";
    const cur = D.file;
    const chips = FILES.map(([name, tip]) =>
      `<button type="button" role="tab" aria-selected="${name === cur}" class="px-chip${name === cur ? " on" : ""}" title="${esc(tip)}">${esc(name)}</button>`).join("");

    let body;
    if (mode === "missing") {
      body = `<div class="px-empty"><span class="px-ei"><i data-ic="doc"></i></span><b>还没有 velocity.toml</b><span>第一次启动以后才会生成。</span></div>`;
    } else if (mode === "error") {
      body = `<div class="px-empty"><span class="px-ei bad"><i data-ic="warn"></i></span><b>这份配置读不出来</b><span>文件太大，或路径指到了服务器文件夹外面。可以换上面另一份。</span></div>`;
    } else if (remote) {
      body = `<div class="px-remote"><p class="px-hint">看不到现在的密钥，只能整份换成新的。</p>`
        + `<input type="text" class="px-new" value="${esc(D.cur)}" placeholder="输入新的转发密钥" aria-label="新的转发密钥" spellcheck="false" autocomplete="off"></div>`;
    } else {
      body = `<div class="px-edw"><textarea class="px-ed list" spellcheck="false" wrap="off" aria-label="velocity.toml">${esc(D.cur)}</textarea><span class="thumb"></span></div>`;
    }

    const hold = undoHoldReason(mode);
    const undoAttrs = hold
      ? ` aria-disabled="true" data-hold="${esc(hold)}" title="${esc(hold)}"`
      : ` title="${esc(UNDO_TIP)}"`;

    const dirty = isDirty(D);
    const on = dirty ? " on" : "";
    const saveAttrs = dirty ? "" : ` aria-disabled="true" title="${esc(saveCleanTip(mode))}"`;

    return `<div class="px" id="px">`
      + `<div class="px-files" role="tablist" aria-label="代理配置文件" title="只列主配置，和插件文件夹里直接放着的文本。不能上传、删除，也不能浏览整个文件夹。">${chips}</div>`
      + `<div class="px-box">${body}`
      + `<div class="px-acts"><button type="button" class="btn px-undo" data-px="undo"${undoAttrs}><i data-ic="restore"></i>恢复上一份</button></div></div>`
      + `<div class="st-bar"><span class="st-note" data-mode=""></span><span class="st-sp"></span>`
      + `<span class="st-n${on}" aria-live="polite"><i></i><span>1 项修改未保存</span></span>`
      + `<button type="button" class="st-discard${on}" data-px="discard"${dirty ? "" : ' tabindex="-1"'}>放弃修改</button>`
      + `<button type="button" class="st-save${on}" data-px="save"${saveAttrs}>保存</button></div>`
      + `</div>`;
  }

  async function doSave(D) {
    if (D.saving) return D.saving;
    if (!isDirty(D)) return true;
    if (D.mode === "remote") {
      const k = await C.KIT.confirm({
        ic: "key",
        tone: "dgr",
        title: "保存转发密钥？",
        body: "这份文件是转发密钥，要和每台子服对上。保存会盖掉现在的内容，旧的一份会先备份。",
        btns: [{ k: "cancel", label: "取消" }, { k: "ok", label: "确认保存", tone: "dgr" }],
      });
      if (k !== "ok") return false;
    }
    const r = root();
    const s = r?.querySelector(".st-save");
    if (s) s.innerHTML = `${C.KIT.icon("spinner", "st-spin")}保存`;
    D.notice = "";
    return D.saving = new Promise(done => setTimeout(() => {
      D.saving = false;
      if (D.mode === "remote") {
        D.base = "";
        D.cur = "";
        const inp = root()?.querySelector(".px-new");
        if (inp) inp.value = "";
      } else {
        D.base = D.cur;
      }
      if (live()) {
        D.pending = true;
      } else {
        D.notice = "saved";
      }
      const r2 = root();
      if (r2) r2.querySelector(".st-save").textContent = "保存";
      paintBar(D);
      done(true);
    }, 450));
  }

  function doDiscard(D) {
    if (!isDirty(D) || D.saving) return;
    D.cur = D.base;
    D.notice = "";
    const r = root();
    if (r) {
      const ed = r.querySelector(".px-ed");
      if (ed && ed.value !== D.base) { ed.value = D.base; paintThin(); }
      const inp = r.querySelector(".px-new");
      if (inp && inp.value !== D.base) inp.value = D.base;
    }
    paintBar(D);
  }

  async function doUndo(D) {
    if (!editable(D) || D.saving) return;
    const remote = D.mode === "remote";
    const k = await C.KIT.confirm({
      ic: "restore",
      tone: "dgr",
      title: remote ? "恢复上一份转发密钥？" : `恢复上一份 ${esc(D.file)}？`,
      body: "现在磁盘上的内容会被上次保存前的备份盖掉。当前这份会另存一份，但不能靠再点一次找回来。",
      btns: [{ k: "cancel", label: "取消" }, { k: "ok", label: "确认恢复", tone: "dgr" }],
    });
    if (k !== "ok") return;
    const restored = remote ? "" : SAMPLE;
    D.base = restored;
    D.cur = restored;
    D.pending = false;
    D.notice = "restored";
    const r = root();
    if (r) {
      const ed = r.querySelector(".px-ed");
      if (ed) { ed.value = restored; paintThin(); }
      const inp = r.querySelector(".px-new");
      if (inp) inp.value = restored;
    }
    paintBar(D);
  }

  function doRestart(D) {
    if (D.restarting) return;
    D.restarting = true;
    const el = root()?.querySelector(".st-note");
    if (el) {
      el.innerHTML = noteHTML(D, "pending");
      C.KIT.hydrate(el);
    }
    setTimeout(() => {
      D.restarting = false;
      D.pending = false;
      paintNote(D);
    }, 1500);
  }

  function mount(ctx) {
    C = ctx;
    const r = root();
    if (!r) return;
    const D = data(ctx);
    paintNote(D, true);
    paintThin();

    r.addEventListener("input", e => {
      if (e.target.classList.contains("px-ed") || e.target.classList.contains("px-new")) {
        D.cur = e.target.value;
        if (e.target.classList.contains("px-ed")) paintThin();
        D.notice = "";
        paintBar(D);
      }
    });

    r.addEventListener("click", e => {
      const b = e.target.closest("[data-px]");
      if (!b || b.getAttribute("aria-disabled") === "true" || b.disabled) return;
      if (b.dataset.px === "undo") doUndo(D);
      else if (b.dataset.px === "save") doSave(D);
      else if (b.dataset.px === "discard") doDiscard(D);
      else if (b.dataset.px === "restart") doRestart(D);
    });
  }

  window.DETAIL_TABS["settings/proxy"] = {
    html,
    mount,
    dirty: () => (C && isDirty(data(C)) ? 1 : 0),
    save: () => (C ? doSave(data(C)) : true),
    discard: () => { if (C) doDiscard(data(C)); },
  };
})();
