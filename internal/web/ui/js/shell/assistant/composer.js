// AI 助手底部输入区（第二稿）：上面打字（两行起，最高和现在一样），下面一排「加附件、服务器、模型、
// 思考深度（只有走 Claude 协议的那一家才有）、发送」；回复中发送键变成停止。状态行（会话过长、额度用完、
// 失效、上次回复未完成、超出今日剩余、只提供建议、重试中）的文字和行为照旧，位置在输入框上面。
// 输入框下面原来的一行（服务商、今日已用）删掉了——用量收进顶栏圆环。
// 确认框顶替输入框时这个区整块隐藏、DOM 不动，处理完字、附件、光标原样回来。

import { api } from "../../core/api.js";
import { h } from "../../core/dom.js";
import { setHold } from "../../kit/hold.js";
import { openMenu } from "../../kit/menu.js";
import { toast, toastErr } from "../../kit/toast.js";
import { icon } from "../../lib/icons.js";
import { providerLogo } from "../../kit/ai-connect.js";
import { estimateSendTokens, MAX_FILES, prepareAttachment } from "./attachments.js";
import { isExpiredProposal, renderFileCard } from "./render.js";
import { effortLabel } from "./models.js";

const LAN_MODEL_TIP = "局域网设备不可更换模型，请在主机上修改";
const BUSY_TIP = "AI 正在回复，请先停止或等待完成";

const sentFileKey = (sid, itemId) => `${sid}:${itemId}`;

export function createComposer(ctx) {
  const { state, act } = ctx;
  const el = h("div", { class: "as-ft" });

  let statusLinesEl = null;
  let attachChipWrap = null;
  let filesRowEl = null;
  let taEl = null;
  let clipBtn = null;
  let sendBtn = null;
  let serverChip = null;
  let modelChip = null;
  let effortChip = null;
  let modelLogo = null;
  let imgPicker = null;
  let filePicker = null;

  function autoGrowTa() {
    if (!taEl) return;
    const cs = getComputedStyle(taEl);
    const lh = parseFloat(cs.lineHeight) || 20;
    const pad = (parseFloat(cs.paddingTop) || 0) + (parseFloat(cs.paddingBottom) || 0);
    const min = Math.ceil(lh * 2 + pad); // 两行起
    taEl.style.height = "auto";
    taEl.style.height = `${Math.max(min, Math.min(148, taEl.scrollHeight))}px`;
  }

  // ---- 附件 ----
  let recheckSeq = 0;
  let rechecking = null; // { sid, vision }

  async function addFiles(fileList) {
    const incoming = [...(fileList || [])];
    if (!incoming.length) return;
    const sid = state.curId;
    const vision = currentVision();
    for (const f of incoming) {
      if (state.curId !== sid) return;
      if (state.pendingFiles.length >= MAX_FILES) {
        toast(`一条消息最多附带 ${MAX_FILES} 个附件`);
        break;
      }
      const prep = await prepareAttachment(f, { vision });
      if (state.curId !== sid) return;
      if (prep.kind === "image") prep._vision = vision;
      state.pendingFiles.push(prep);
    }
    if (state.curId !== sid) return;
    renderPendingFiles();
    sync();
  }

  /** 换了模型导致看图能力变化时，把待发图片重新走一遍校验与缩略图生成（文件自身的毛病照旧报） */
  async function recheckImages(vision) {
    const sid = state.curId;
    if (rechecking && rechecking.sid === sid && rechecking.vision === vision) return;
    const targets = state.pendingFiles.filter(f => f.kind === "image" && f.file && f._vision !== vision);
    if (!targets.length) return;
    const seq = ++recheckSeq;
    rechecking = { sid, vision };
    try {
      const updates = new Map();
      for (const old of targets) {
        const prep = await prepareAttachment(old.file, { vision });
        if (seq !== recheckSeq || state.curId !== sid) return;
        prep._vision = vision;
        updates.set(old.id, prep);
      }
      if (seq !== recheckSeq || state.curId !== sid) return;
      state.pendingFiles = state.pendingFiles.map(f => updates.get(f.id) || f);
      renderPendingFiles();
      sync();
    } finally {
      if (seq === recheckSeq) rechecking = null;
    }
  }

  function clearFiles() {
    state.pendingFiles = [];
    renderPendingFiles();
  }

  function renderPendingFiles() {
    if (!filesRowEl) return;
    filesRowEl.replaceChildren();
    for (const f of state.pendingFiles) {
      filesRowEl.appendChild(renderFileCard(f, {
        sent: false,
        onRemove: target => {
          state.pendingFiles = state.pendingFiles.filter(x => x.id !== target.id);
          renderPendingFiles();
          sync();
        },
      }));
    }
  }

  function currentVision() {
    if (state.cur && typeof state.cur.vision === "boolean") return state.cur.vision;
    if (state.status && typeof state.status.vision === "boolean") return state.status.vision;
    return true;
  }

  function currentQuota() {
    if (state.cur && state.cur.quota) return state.cur.quota;
    if (state.status && state.status.quota) return state.status.quota;
    return { used: 0, limit: 0 };
  }

  // 这次发送的估算（同后端）：发出去的是去掉首尾空白的文字；排错资料只在这次会附上时算；
  // 对话历史里的图片（会话的 images）每一轮都会照发，也算进去
  function estimateThisSend(s) {
    return estimateSendTokens({
      text: taEl ? taEl.value.trim() : "",
      attachTokens: s.attach > 0 ? s.attachTokens || 0 : 0,
      files: state.pendingFiles,
      images: s.images || 0,
    });
  }

  // 超额提示里点明历史图片：每轮都重发的图往往是撑爆额度的大头，删附件也省不下来
  function imagesNote(s) {
    return s.images > 0 ? `（含对话里每轮都会重发的 ${s.images.toLocaleString("en-US")} 张图片）` : "";
  }

  /** 统计当前会话里仍在等待的、以及已自己过期的提案（后端不主动推过期结局） */
  function pendingSummary(s) {
    const calls = (s.items || []).flatMap(it => it.tools || []);
    const running = calls.some(t => t.status === "running" && t.proposal);
    const tools = calls.filter(t => t.status === "pending");
    const hasGuide = tools.some(t => t.proposal?.kind === "guide");
    const hasRead = tools.some(t => t.proposal?.kind === "read");
    const hasLiveProp = tools.some(t => t.proposal && t.proposal.kind !== "guide" && t.proposal.kind !== "read" && !isExpiredProposal(t));
    const hasExpiredProp = tools.some(t => isExpiredProposal(t));
    const hasLivePending = hasGuide || hasRead || hasLiveProp || (!!s.waiting && !hasExpiredProp && !running);
    return { hasGuide, hasRead, hasExpiredProp, hasLivePending, running };
  }

  // ---- 状态行（文字和行为照旧）----
  function paintStatusLines(retryText = "") {
    if (!statusLinesEl) return;
    statusLinesEl.replaceChildren();
    const s = state.cur;
    if (!s) return;

    const addLine = (ic, text, { warn = false, action = null } = {}) => {
      const row = h("div", { class: "as-sl" + (warn ? " is-warn" : "") },
        h("span", { html: icon(ic) }).firstElementChild,
        h("span", { text }),
        action,
      );
      statusLinesEl.appendChild(row);
    };

    if (retryText) addLine("spinner", retryText, { warn: true });

    if (s.adviceOnly && !s.stale) {
      addLine("info", "当前模型只能提供建议，可在「设置 → AI」更换模型。");
    }

    if (s.stale) {
      addLine("warn", s.stale, {
        warn: true,
        action: h("button", {
          type: "button",
          class: "k-btn k-btn-sm",
          text: "开启新对话",
          onclick: () => act.createNewSession(s.inst || ""),
        }),
      });
    }

    const ps = pendingSummary(s);
    const continueBtn = () => h("button", {
      type: "button",
      class: "k-btn k-btn-sm",
      text: "继续回复",
      onclick: async () => {
        try { await api.post(`/api/assistant/sessions/${encodeURIComponent(s.id)}/continue`); }
        catch (e) { toastErr("继续回复失败", e); }
      },
    });

    if (ps.hasLivePending) {
      addLine("clock", ps.hasGuide
        ? "手动操作后请回到此处反馈；发送新消息将取消未处理的卡片"
        : ps.hasRead
        ? "有读取文件或操作请求待确认；直接发新消息会让未处理的卡片作废"
        : "有操作卡片待确认；直接发新消息会让未确认的卡片作废", { warn: true });
    } else if (ps.hasExpiredProp && !ps.running && !s.busy && !s.stale) {
      addLine("clock", "待确认的操作已过期", { warn: true, action: continueBtn() });
    }

    if (s.needReply && !s.busy && !s.stale) {
      addLine("info", "上次回复未完成", { action: continueBtn() });
    }

    if (s.long) {
      addLine("info", "当前对话较长，建议开启新对话以节省 token", {
        action: h("button", {
          type: "button",
          class: "k-btn k-btn-sm",
          text: "新对话",
          onclick: () => act.createNewSession(s.inst || ""),
        }),
      });
    }

    // 额度判断
    const q = currentQuota();
    if (q.limit > 0 && q.used >= q.limit) {
      addLine("warn", "今日 AI 助手额度已用完，请在「设置 → AI → 用量与权限」调整上限或明日再用", { warn: true });
    } else if (q.limit > 0 && taEl) {
      const est = estimateThisSend(s);
      const rem = Math.max(0, q.limit - q.used);
      if (est > rem && (taEl.value.trim() || state.pendingFiles.some(f => !f.bad) || s.attach)) {
        addLine("warn", `本次约 ${est.toLocaleString("en-US")} token${imagesNote(s)}，超出今日剩余的 ${rem.toLocaleString("en-US")}`, { warn: true });
      }
    }
  }

  // ---- 底部一排的芯片状态 ----
  let logoPreset = null;
  function syncChips() {
    const s = state.cur;
    if (!s || !serverChip || !modelChip) return;
    const info = ctx.models.chipInfo();

    // 服务器：局域网设备也可以换
    serverChip.querySelector(".as-ch-n").textContent = s.inst || "不指定服务器";
    serverChip.setAttribute("aria-label", `服务器：${s.inst || "不指定服务器"}，点击更换`);

    // 模型：只能提供建议时用警告色；局域网设备只读；回复中 hold 住
    if (logoPreset !== info.preset) {
      const fresh = providerLogo(info.preset, "s");
      modelLogo.replaceWith(fresh);
      modelLogo = fresh;
      logoPreset = info.preset;
    }
    modelChip.querySelector(".as-ch-n").textContent = info.model || "选择模型";
    modelChip.classList.toggle("is-warn", !!info.adviceOnly);
    modelChip.setAttribute("aria-label", `模型：${info.model || "未选择"}，点击更换`);
    if (!info.canManage) {
      setHold(modelChip, ""); // 先清掉可能留着的 hold（它会连 aria-disabled 一起拿掉，所以要先调）
      modelChip.setAttribute("aria-disabled", "true");
      modelChip.dataset.tip = LAN_MODEL_TIP;
    } else if (info.busy) {
      setHold(modelChip, BUSY_TIP);
    } else {
      setHold(modelChip, "");
      if (info.adviceOnly) modelChip.dataset.tip = "该模型只能提供建议，不能代为操作服务器";
      else modelChip.removeAttribute("data-tip");
    }

    // 思考深度：只有走 Claude 协议的那一家才有
    if (effortChip) {
      effortChip.hidden = info.protocol !== "anthropic";
      effortChip.querySelector(".as-ch-n").textContent = effortLabel(info.effort);
      effortChip.setAttribute("aria-label", `思考深度：${effortLabel(info.effort)}，点击修改`);
      if (!info.canManage) {
        effortChip.setAttribute("aria-disabled", "true");
        effortChip.dataset.tip = LAN_MODEL_TIP;
      } else {
        effortChip.removeAttribute("aria-disabled");
        effortChip.removeAttribute("data-tip");
      }
    }
  }

  // ---- 整体同步（状态事件来时调用，不重建输入框）----
  function sync() {
    const s = state.cur;
    if (!taEl || !sendBtn || !clipBtn) return;
    if (!s) { // 会话刚删掉：输入区的 DOM 是留着用的，上一个会话的提示不能还挂着
      statusLinesEl.replaceChildren();
      attachChipWrap.replaceChildren();
      return;
    }

    paintStatusLines();
    syncChips();
    const v = currentVision();
    if (state.pendingFiles.some(f => f.kind === "image" && f.file && f._vision !== v)) recheckImages(v);

    // 排错资料 chip
    if (attachChipWrap) {
      attachChipWrap.replaceChildren();
      if (s.attach > 0) {
        attachChipWrap.appendChild(h("div", { class: "as-att" },
          h("span", { html: icon("doc") }).firstElementChild,
          `已附排错资料（${s.attach.toLocaleString("en-US")} 字）`,
        ));
      }
    }

    const q = currentQuota();
    const quotaFull = q.limit > 0 && q.used >= q.limit;
    const locked = !!s.stale || quotaFull;
    taEl.disabled = locked;
    taEl.closest(".as-cb")?.classList.toggle("is-off", locked);

    // 加附件键状态
    if (locked) {
      setHold(clipBtn, s.stale || "今日额度已用完，暂时无法添加附件");
    } else if (state.pendingFiles.length >= MAX_FILES) {
      setHold(clipBtn, `一条消息最多附带 ${MAX_FILES} 个附件`);
    } else {
      setHold(clipBtn, "");
    }

    // 发送 / 停止按钮状态
    if (s.busy) {
      sendBtn.className = "as-snd is-stop";
      sendBtn.innerHTML = icon("stop");
      sendBtn.setAttribute("aria-label", "停止回复");
      setHold(sendBtn, "");
      sendBtn.dataset.tip = "停止回复";
    } else {
      const { hasLivePending: liveWaiting, running } = pendingSummary(s);
      sendBtn.className = "as-snd" + (liveWaiting ? " is-plain" : "");
      sendBtn.innerHTML = icon("arrowUp");
      sendBtn.setAttribute("aria-label", "发送消息");

      const textVal = taEl.value.trim();
      const badFile = state.pendingFiles.find(f => f.bad);
      const goodFiles = state.pendingFiles.filter(f => !f.bad);
      const est = estimateThisSend(s);
      const overQuota = q.limit > 0 && q.used < q.limit && est > (q.limit - q.used) && (textVal || goodFiles.length || s.attach);

      if (running) {
        setHold(sendBtn, "正在执行…");
      } else if (s.stale) {
        setHold(sendBtn, s.stale);
      } else if (quotaFull) {
        setHold(sendBtn, "今日 AI 助手额度已用完");
      } else if (badFile) {
        const badEl = filesRowEl?.querySelector(".as-fc.is-bad");
        setHold(sendBtn, `请先移除无法发送的附件：${badFile.name}（${badFile.bad}）`, { target: badEl || filesRowEl });
      } else if (overQuota) {
        const why = s.images > 0
          ? `本次约 ${est.toLocaleString("en-US")} token${imagesNote(s)}，超出今日剩余额度，可以开新会话或调高上限`
          : `本次约 ${est.toLocaleString("en-US")} token，超出今日剩余额度，请删减附件或调高上限`;
        setHold(sendBtn, why, { target: goodFiles.length ? filesRowEl : taEl });
      } else if (!textVal && !goodFiles.length && !s.attach) {
        setHold(sendBtn, "请输入内容或添加附件", { target: taEl });
      } else {
        setHold(sendBtn, "");
        sendBtn.dataset.tip = liveWaiting ? "发送（未处理的确认卡片将作废）" : "发送（Enter）";
      }
    }
  }

  // ---- 发送 / 停止 ----
  async function doSend() {
    const s = state.cur;
    if (!s || state.sending) return;
    if (s.busy) {
      try { await api.post(`/api/assistant/sessions/${encodeURIComponent(s.id)}/stop`); }
      catch (e) { toastErr("停止失败", e); }
      return;
    }
    const text = (taEl ? taEl.value : "").trim();
    const goodFiles = state.pendingFiles.filter(f => !f.bad);
    const attach = s.attach > 0;
    if (!text && !goodFiles.length && !attach) return;

    state.sending = true;
    const sid = s.id;
    const savedRawFiles = goodFiles.map(f => f.file).filter(Boolean);
    const prevCount = s.items.length;
    try {
      if (goodFiles.length > 0) {
        const form = new FormData();
        form.append("text", text);
        if (attach) form.append("attach", "true");
        const thumbs = {};
        goodFiles.forEach((f, i) => {
          form.append(`file_${i}`, f.uploadFile || f.file, (f.uploadFile && f.uploadFile.name) || f.name);
          if (f.thumb) thumbs[String(i)] = f.thumb;
        });
        if (Object.keys(thumbs).length) form.append("thumbs", JSON.stringify(thumbs));
        await api.post(`/api/assistant/sessions/${encodeURIComponent(sid)}/messages`, form);
      } else {
        await api.post(`/api/assistant/sessions/${encodeURIComponent(sid)}/messages`, { text, attach });
      }
      if (state.curId === sid) {
        if (taEl) { taEl.value = ""; autoGrowTa(); }
        state.pendingFiles = [];
        renderPendingFiles();
        sync();
        act.scrollBottom(true);
      }
      // 记下这次发出去的原始 File 句柄：如果第一轮撤回，点「放回输入框」可以一并恢复
      if (savedRawFiles.length) {
        setTimeout(() => {
          if (state.curId !== sid || !state.cur || state.cur.id !== sid) return;
          const curItems = state.cur.items || [];
          const added = curItems.slice(prevCount).find(x => x.kind === "user");
          if (added) state.lastSentFiles.set(sentFileKey(sid, added.id), savedRawFiles);
        }, 200);
      }
    } catch (e) {
      toastErr("发送失败", e);
    } finally {
      state.sending = false;
    }
  }

  function openClipMenu() {
    const vision = currentVision();
    openMenu(clipBtn, [
      {
        label: "上传图片",
        sub: "PNG / JPG / WebP / GIF · ≤ 10 MB",
        icon: "image",
        disabled: !vision,
        reason: !vision ? "当前模型不支持图片输入" : "",
        onSelect: () => { imgPicker.value = ""; imgPicker.click(); },
      },
      {
        label: "上传文件",
        sub: "日志 / 配置 / .log.gz · ≤ 5 MB",
        icon: "doc",
        onSelect: () => { filePicker.value = ""; filePicker.click(); },
      },
    ], { align: "left", minWidth: 240 });
  }

  /** 撤回的消息「放回输入框」：文字和附件一并恢复 */
  function recycle(it) {
    if (taEl && it.text) {
      taEl.value = it.text;
      autoGrowTa();
      taEl.focus({ preventScroll: true });
    }
    const saved = state.curId ? state.lastSentFiles.get(sentFileKey(state.curId, it.id)) : null;
    if (saved && saved.length) {
      addFiles(saved);
    }
    sync();
  }

  let builtFor = null; // 输入框里的字是给哪个会话打的
  let carry = false;

  /** 进入对话视图时调用。DOM 只建一次：重连、回复推来时整块重画对话，打了一半的字不能丢；换到别的会话才清空 */
  function build() {
    if (!taEl) create();
    if (builtFor !== null && builtFor !== state.curId && !carry) taEl.value = "";
    builtFor = state.curId;
    carry = false;
    renderPendingFiles();
    sync();
    requestAnimationFrame(autoGrowTa); // 挂进页面以后才量得出高度
  }

  function create() {
    statusLinesEl = h("div", { class: "as-stl" });
    attachChipWrap = h("div");
    filesRowEl = h("div", { class: "as-fl", role: "list", "aria-label": "待发送附件" });

    imgPicker = h("input", {
      type: "file",
      accept: ".png,.jpg,.jpeg,.webp,.gif,image/png,image/jpeg,image/webp,image/gif",
      multiple: true,
      hidden: true,
    });
    filePicker = h("input", {
      type: "file",
      accept: ".txt,.log,.gz,.json,.json5,.toml,.yml,.yaml,.properties,.cfg,.conf,.ini,.md,.csv,.xml",
      multiple: true,
      hidden: true,
    });
    imgPicker.addEventListener("change", () => { if (imgPicker.files && imgPicker.files.length) addFiles(imgPicker.files); });
    filePicker.addEventListener("change", () => { if (filePicker.files && filePicker.files.length) addFiles(filePicker.files); });

    clipBtn = h("button", {
      type: "button",
      class: "k-btn-ico as-ch-sq",
      "aria-label": "添加附件",
      "data-tip": "添加图片或文件，也可以直接拖入或粘贴",
      html: icon("clip"),
      onclick: () => openClipMenu(),
    });

    taEl = h("textarea", {
      class: "as-ta",
      rows: "2",
      placeholder: "向 AI 助手提问",
      "aria-label": "发送给 AI 助手的消息",
    });
    taEl.addEventListener("input", () => { autoGrowTa(); sync(); });
    taEl.addEventListener("keydown", e => {
      if (e.key === "Enter" && !e.shiftKey && !e.isComposing && e.keyCode !== 229) {
        e.preventDefault();
        if (state.cur && state.cur.busy) return;
        if (sendBtn && sendBtn.getAttribute("aria-disabled") === "true") {
          sendBtn.click();
          return;
        }
        doSend();
      }
    });
    taEl.addEventListener("paste", e => {
      const files = [...(e.clipboardData && e.clipboardData.files ? e.clipboardData.files : [])];
      if (!files.length) return;
      e.preventDefault();
      addFiles(files);
    });

    serverChip = h("button", {
      type: "button",
      class: "as-ch as-ch-srv",
      "aria-label": "选择服务器",
      onclick: () => ctx.models.openServerPicker(serverChip),
    }, h("span", { class: "as-ch-ic", html: icon("server") }), h("span", { class: "as-ch-n" }));

    modelLogo = providerLogo("", "s");
    logoPreset = null;
    modelChip = h("button", {
      type: "button",
      class: "as-ch as-ch-model",
      "aria-label": "选择模型",
      onclick: () => ctx.models.openModelPicker(modelChip),
    }, modelLogo, h("span", { class: "as-ch-n" }));

    effortChip = h("button", {
      type: "button",
      class: "as-ch as-ch-effort",
      "aria-label": "思考深度",
      hidden: true,
      onclick: () => ctx.models.openEffortPicker(effortChip),
    }, h("span", { class: "as-ch-n" }));

    sendBtn = h("button", {
      type: "button",
      class: "as-snd",
      "aria-label": "发送消息",
      html: icon("arrowUp"),
      onclick: () => doSend(),
    });

    const bar = h("div", { class: "as-bar" },
      clipBtn, serverChip, modelChip, effortChip,
      h("span", { class: "as-sp" }),
      sendBtn,
    );
    const box = h("div", { class: "as-cb" },
      taEl,
      bar,
    );

    el.replaceChildren(statusLinesEl, attachChipWrap, filesRowEl, box, imgPicker, filePicker);
  }

  return {
    el,
    build,
    /** 接下来换会话是换服务器、换模型带来的：字留着 */
    carryDraft() { carry = true; },
    sync,
    addFiles,
    clearFiles,
    recycle,
    doSend,
    paintStatusLines,
    setDraft(text) {
      if (!taEl) return;
      taEl.value = text;
      autoGrowTa();
      sync();
    },
    focus() { if (taEl) taEl.focus({ preventScroll: true }); },
  };
}
