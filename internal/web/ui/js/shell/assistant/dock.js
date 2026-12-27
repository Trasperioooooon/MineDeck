// AI 助手底部确认框（第二稿）：当前会话等确认的提案、读取本机文件的请求和外部 AI 的提案排成一队，
// 按提出的先后一件一件显示，多于一件时写「1 / 2」；正在显示的那一件只要还有效就一直排第一，
// 不被后来的挤走；换上下一件的头 400 毫秒键不可点，防止连点落到下一件上。确认框整块顶替输入框
// （composer 的 DOM 不动，字、附件、光标都留着，处理完原样回来）。没有连接服务商、局域网助手关闭、
// 正在看会话记录时，外部 AI 的提案照样能在抽屉底部确认（仅本机）。
//
// 标题和下面的开关、操作键固定，中间（谁提的、摘要、改动清单、警告、文件对比）合成一个区域一起滚，
// 整个确认框最高占抽屉的七成。摘要和改动清单保留空白和换行、完整显示；参数的完整内容在标题右边的
// 小图标键里（不截断，长了在弹窗里滚）。危险操作先打开开关，要同意条款的先打开开关并能点开条款原文，
// 没打开时主键看着灰、点了晃一下开关。拒绝：点「拒绝」出现理由框（选填），再点「确认拒绝」。
// 有效期剩一分钟以内才显示倒计时；后端不会主动推过期结局，提案到点时挪走它、把对话里那一条重画成
// 「已过期」，并在输入框上方给出继续回复的入口。

import { api } from "../../core/api.js";
import { h } from "../../core/dom.js";
import { env, words } from "../../core/env.js";
import { confirm, openModal } from "../../kit/confirm.js";
import { setHold } from "../../kit/hold.js";
import { attachVScroll } from "../../kit/scroll.js";
import { createSwitch } from "../../kit/switch.js";
import { toastErr } from "../../kit/toast.js";
import { icon } from "../../lib/icons.js";
import { fmtExpires, fmtSize } from "./attachments.js";
import { executing, isDockPending, isExpiredProposal, renderKv } from "./render.js";

const readTip = () => `MineDeck 文件夹以外的文件，需经你允许后才会读取；MineDeck 文件夹里的服务器日志与配置无需询问。读取的内容发送前同样会${words().maskUser}、局域网 IP、API Key 与令牌。存放密钥与密码的文件始终不读取。`;
const ALWAYS_TIP = "以后 AI 读取本机文件不再询问（存放密钥与密码的文件除外），可在「设置 → AI → 用量与权限」改回";

function baseNameOf(p) {
  return String(p || "").split(/[\\/]/).pop() || String(p || "");
}

function appendPathWithWbr(el, rawPath) {
  const parts = String(rawPath || "").split("\\");
  parts.forEach((seg, idx) => {
    if (idx > 0) {
      el.appendChild(document.createTextNode("\\"));
      el.appendChild(document.createElement("wbr"));
    }
    el.appendChild(document.createTextNode(seg));
  });
}

function isExpiredIso(iso) {
  const exp = Date.parse(iso);
  return Number.isFinite(exp) && exp <= Date.now();
}

export function createDock(ctx) {
  const { state, act } = ctx;
  const el = h("div", { class: "as-dock", role: "group", "aria-label": "等待确认", hidden: true });

  let currentKey = ""; // 正在显示的那一件的 key
  let timer = 0;
  let guardTimer = 0; // 换上下一件的头 400 毫秒禁点，防连点误落下一件
  let vsBody = null;
  let expiredSid = "";
  const expiredPainted = new Set(); // 已在对话里重画成「已过期」的提案 id

  // ---- 队列派生：当前会话等确认的 + 外部 AI 的，按提出的先后排 ----
  function rawQueue() {
    const out = [];
    const s = state.cur;
    if (s) {
      for (const it of s.items || []) {
        for (const t of it.tools || []) {
          if (!isDockPending(t)) continue; // 排除已过期和引导卡
          out.push({
            key: t.proposal.id,
            src: "session",
            sessionId: s.id,
            itemId: it.id,
            tool: t,
            p: t.proposal,
            time: it.t || t.proposal.expires || "",
          });
        }
      }
    }
    if (env.isLocal) {
      for (const p of state.mcpPending) {
        if (isExpiredIso(p.expires)) continue;
        out.push({ key: p.id, src: "mcp", p, time: p.created || p.expires || "" });
      }
    }
    out.sort((a, b) => (Date.parse(a.time) || 0) - (Date.parse(b.time) || 0));
    return out;
  }

  function queue() {
    const q = rawQueue();
    // 正在显示的那一件只要还有效就一直排第一：会话提案按回复开始时间算，可能早于正在处理的外部提案
    const idx = currentKey ? q.findIndex(x => x.key === currentKey) : -1;
    if (idx > 0) {
      const [cur] = q.splice(idx, 1);
      q.unshift(cur);
    }
    return q;
  }

  // ---- 确认 / 拒绝 / 读文件的提交（走现在的接口）----
  async function confirmProposal(pid, { ack, consent }) {
    executing.add(pid);
    try {
      await api.post(`/api/ops/proposals/${encodeURIComponent(pid)}/confirm`, { ack: !!ack, consent: !!consent });
      return true;
    } catch (e) {
      toastErr("确认执行失败", e);
      return false;
    } finally {
      executing.delete(pid);
    }
  }

  async function rejectProposal(pid, reason) {
    try {
      await api.post(`/api/ops/proposals/${encodeURIComponent(pid)}/reject`, { reason: reason || "" });
      return true;
    } catch (e) {
      toastErr("拒绝操作失败", e);
      return false;
    }
  }

  async function decideFileRead(sessionId, readId, decision) {
    if (!sessionId) return false;
    if (decision === "always") {
      const ans = await confirm({
        title: "总是允许 AI 读取本机文件？",
        body: "以后 AI 读取本机文件不再询问（存放密钥与密码的文件除外）。可在「设置 → AI → 用量与权限」改回「每次询问」。",
        danger: true,
        okText: "总是允许读取",
        cancelText: "取消",
      });
      if (ans !== "ok") return false;
    }
    try {
      await api.post(`/api/assistant/sessions/${encodeURIComponent(sessionId)}/fileread`, { id: readId, decision });
      return true;
    } catch (e) {
      toastErr("处理读取请求失败", e);
      return false;
    }
  }

  // ---- 渲染 ----
  /** 提交一件：途中这一件的键都不能点。做成了就一直锁着，等推送换成下一件；没成的放开再试。
   *  锁只管这一件：执行可能要几分钟，这期间换上来的下一件照常能处理 */
  async function submit(box, fn, btn = null, doing = "") {
    if (box.dataset.busy) return;
    const lock = on => {
      if (on) box.dataset.busy = "1"; else delete box.dataset.busy;
      box.querySelectorAll("button, input").forEach(b => { b.disabled = on; });
    };
    const old = btn && btn.textContent;
    lock(true);
    if (btn && doing) btn.textContent = doing;
    if (await fn()) return;
    lock(false);
    if (btn && doing) btn.textContent = old;
  }

  /** 改动清单、摘要、警告、文件对比：完整显示，放进统一的滚动区里一起滚 */
  function renderChanges(p) {
    const plan = p.plan || {};
    const nodes = [];
    if (plan.summary) nodes.push(h("div", { class: "as-dk-sum", text: plan.summary }));
    if (Array.isArray(plan.changes) && plan.changes.length) {
      const dl = h("dl", { class: "as-dk-cl" });
      for (const c of plan.changes) {
        dl.appendChild(h("dt", { text: c.what || "" }));
        const dd = h("dd");
        if (c.before) {
          dd.appendChild(h("del", { text: c.before }));
          dd.appendChild(h("span", { class: "as-ar", text: " → " }));
        }
        dd.appendChild(h("ins", { text: c.after || "" }));
        dl.appendChild(dd);
      }
      nodes.push(h("div", { class: "as-dk-clbox" }, dl));
    }
    if (plan.warning) {
      nodes.push(h("div", { class: "as-dk-warn" },
        h("span", { html: icon("warn") }).firstElementChild,
        h("span", { text: plan.warning }),
      ));
    }
    if (plan.diff) {
      const pre = h("pre", { class: "as-dk-diff" });
      for (const line of String(plan.diff).split("\n")) {
        const cls = line.startsWith("+") ? "add" : line.startsWith("-") ? "del" : line.startsWith("@@") ? "hunk" : "";
        pre.appendChild(h("span", { class: cls || undefined, text: line }));
      }
      nodes.push(pre);
    }
    return nodes;
  }

  /** 标题右边的小图标键：点开看参数的完整内容，不截断，长了在弹窗里滚 */
  function openParams(p) {
    const kv = renderKv(p.args, { full: true });
    let vs = null;
    const { promise } = openModal({
      title: "具体参数",
      width: 560,
      extra: h("div", { class: "as-dk-args" }, kv),
      buttons: [{ key: "close", label: "关闭", tone: "primary" }],
      focus: "close",
      backdropClose: true,
      cancelValue: "close",
      onMount: () => { vs = attachVScroll(kv); },
    });
    promise.finally(() => { if (vs) vs.destroy(); });
  }

  /** 普通提案（会话内的或外部 AI 的） */
  function renderProposal(item, total) {
    const p = item.p;
    const danger = p.level === "D";
    const external = item.src === "mcp";
    const args = p.args && typeof p.args === "object" ? p.args : null;
    // 外部 AI 的提案只认它自己参数里的服务器（新建服务器认 args.name），不能带入当前会话的服务器
    const ownInst = (args && (args.inst || (p.op === "instance.create" && args.name))) || "";
    const inst = external ? ownInst : (ownInst || (state.cur && state.cur.inst) || "");
    const who = external
      ? `${p.actor || "外部 AI"} 提出${inst ? ` · ${inst}` : ""}`
      : (inst || "");

    const head = h("div", { class: "as-dk-hd" },
      h("span", { class: "as-dk-ic" + (danger ? " is-danger" : ""), html: icon(danger ? "warn" : "bolt") }),
      h("span", { class: "as-dk-title", text: p.title || p.op }),
      h("button", {
        type: "button",
        class: "k-btn-ico as-dk-args-btn",
        "aria-label": "查看具体参数",
        "data-tip": "具体参数",
        html: icon("doc"),
        onclick: () => openParams(p),
      }),
      total > 1 ? h("small", { class: "as-dk-pos", text: `1 / ${total}` }) : null,
    );

    const expEl = p.expires ? h("span", { class: "as-exp", "data-exp": p.expires, hidden: true }) : null;
    if (expEl) head.appendChild(expEl);

    const bodyNodes = [
      who ? h("div", { class: "as-dk-who", text: who }) : null,
      ...renderChanges(p),
    ].filter(Boolean);
    const bodyEl = bodyNodes.length ? h("div", { class: "as-dk-body" }, ...bodyNodes) : null;

    const box = h("div", { class: "as-dk" + (danger ? " is-danger" : ""), "data-pid": p.id },
      head,
      bodyEl,
    );

    // 开关：危险操作的确认开关、同意条款的开关，两样都要时两个都要开
    let ack = !danger;
    let consent = !p.consent;
    let ackSw = null;
    let consentSw = null;
    const okBtn = h("button", {
      type: "button",
      class: danger ? "k-btn k-btn-dgr" : "k-btn k-btn-pri",
      text: "确认执行",
    });
    const syncHold = () => {
      if (!consent) setHold(okBtn, "请先打开上方同意条款的开关", { target: consentSw && consentSw.btn });
      else if (!ack) setHold(okBtn, "请先打开上方危险操作确认开关", { target: ackSw && ackSw.btn });
      else setHold(okBtn, "");
    };
    const swRows = [];
    if (p.consent) {
      consentSw = createSwitch({
        ariaLabel: p.consent.text || "同意条款",
        checked: false,
        onChange: on => { consent = on; syncHold(); },
      });
      const txt = h("span", { class: "as-sw-txt" }, p.consent.text || "我已阅读并同意相关条款");
      if (p.consent.url) {
        txt.append("（", h("a", { href: p.consent.url, target: "_blank", rel: "noopener noreferrer", text: "条款原文" }), "）");
      }
      swRows.push(h("div", { class: "as-sw-wrap" }, consentSw.el, txt));
    }
    if (danger) {
      ackSw = createSwitch({
        ariaLabel: "确认执行此危险操作",
        checked: false,
        onChange: on => { ack = on; syncHold(); },
      });
      swRows.push(h("div", { class: "as-sw-wrap" },
        ackSw.el,
        h("span", { class: "as-sw-txt", text: "我已查看上述改动，确认执行此危险操作" }),
      ));
    }

    // 拒绝：点「拒绝」出现理由框（选填），再点「确认拒绝」
    const rsInput = h("input", {
      type: "text",
      maxlength: "300",
      placeholder: "拒绝理由（选填）",
      "aria-label": `拒绝「${p.title || p.op}」的理由`,
    });
    const rsBox = h("div", { class: "as-rs", hidden: true }, rsInput);
    const rejBtn = h("button", { type: "button", class: "k-btn k-btn-ghost", text: "拒绝" });
    const cancelRejBtn = h("button", { type: "button", class: "k-btn", text: "取消", hidden: true });
    let rejecting = false;

    rejBtn.addEventListener("click", async () => {
      if (box.dataset.busy) return;
      if (!rejecting) {
        rejecting = true;
        rsBox.hidden = false;
        cancelRejBtn.hidden = false;
        rejBtn.textContent = "确认拒绝";
        rejBtn.className = "k-btn k-btn-sdg";
        okBtn.hidden = true;
        rsInput.focus({ preventScroll: true });
        return;
      }
      await submit(box, () => rejectProposal(p.id, rsInput.value.trim()));
    });
    cancelRejBtn.addEventListener("click", () => {
      rejecting = false;
      rsBox.hidden = true;
      cancelRejBtn.hidden = true;
      rejBtn.textContent = "拒绝";
      rejBtn.className = "k-btn k-btn-ghost";
      okBtn.hidden = false;
    });
    rsInput.addEventListener("keydown", e => {
      if (e.key === "Escape") { e.stopPropagation(); cancelRejBtn.click(); }
      else if (e.key === "Enter" && !e.isComposing && e.keyCode !== 229) { e.preventDefault(); rejBtn.click(); }
    });

    okBtn.addEventListener("click", () => submit(box,
      () => confirmProposal(p.id, { ack: danger ? ack : false, consent: p.consent ? consent : false }), okBtn, "正在执行…"));

    syncHold();
    box.append(...swRows, rsBox, h("div", { class: "as-dk-ft" },
      h("div", { class: "as-acts" }, cancelRejBtn, rejBtn, okBtn),
    ));
    return box;
  }

  /** 读取本机文件：拒绝、总是允许（先确认一次）、允许本次 */
  function renderRead(item, total) {
    const p = item.p;
    const name = p.label || baseNameOf(p.path);
    const head = h("div", { class: "as-dk-hd" },
      h("span", { class: "as-dk-ic", html: icon("doc") }),
      h("span", { class: "as-dk-title", text: p.title || "读取本机文件", "data-tip": readTip() }),
      h("span", { class: "as-tag is-neu", text: "只读" }),
      total > 1 ? h("small", { class: "as-dk-pos", text: `1 / ${total}` }) : null,
    );
    const pathEl = h("div", { class: "as-rdf" });
    appendPathWithWbr(pathEl, p.path || "");
    const pathBox = h("div", { class: "as-dk-rdp" }, pathEl);
    if (p.size > 0) pathBox.appendChild(h("div", { class: "as-rdm", text: fmtSize(p.size) }));

    const bodyEl = h("div", { class: "as-dk-body" },
      pathBox,
      p.why ? h("div", { class: "as-dk-sum" },
        h("span", { class: "as-why", text: "原因" }),
        document.createTextNode(p.why),
      ) : null,
    );
    const box = h("div", { class: "as-dk as-dk-read", "data-pid": p.id },
      head,
      bodyEl,
    );

    const noBtn = h("button", { type: "button", class: "k-btn k-btn-ghost", "data-act": "rdno", "aria-label": `拒绝读取 ${name}`, text: "拒绝" });
    const allBtn = h("button", { type: "button", class: "k-btn", "data-act": "rdall", "data-tip": ALWAYS_TIP, text: "总是允许" });
    const okBtn = h("button", { type: "button", class: "k-btn k-btn-pri", "data-act": "rdok", "aria-label": `允许本次读取 ${name}`, text: "允许本次" });
    const run = decision => submit(box, () => decideFileRead(item.sessionId, p.id, decision));
    noBtn.addEventListener("click", () => run("reject"));
    allBtn.addEventListener("click", () => run("always"));
    okBtn.addEventListener("click", () => run("once"));
    box.appendChild(h("div", { class: "as-dk-ft" }, h("div", { class: "as-acts as-rf" }, noBtn, allBtn, okBtn)));
    return box;
  }

  /** 队列变了：第一件还是原来那件就只改「1 / 2」，不重画——正在填的拒绝理由、打开了的开关不能丢 */
  function update(q) {
    const box = el.firstElementChild;
    if (!q.length || !box || q[0].key !== currentKey) { render(q); return; }
    const pos = box.querySelector(".as-dk-pos");
    if (q.length < 2) { if (pos) pos.remove(); return; }
    const text = `1 / ${q.length}`;
    if (pos) pos.textContent = text;
    else box.querySelector(".as-dk-hd").append(h("small", { class: "as-dk-pos", text }));
  }

  /** 画队列里的第一件；currentKey 不在队列里了（处理掉、过期、被作废）就换成下一件 */
  function render(q) {
    const prevKey = currentKey;
    clearTimeout(guardTimer);
    guardTimer = 0;
    if (vsBody) { vsBody.destroy(); vsBody = null; }
    if (!q.length) {
      currentKey = "";
      el.replaceChildren();
      return;
    }
    const item = q[0];
    currentKey = item.key;
    const node = item.p.kind === "read"
      ? renderRead(item, q.length)
      : renderProposal(item, q.length);
    el.replaceChildren(node);
    const bodyEl = node.querySelector(":scope > .as-dk-body");
    if (bodyEl) {
      vsBody = attachVScroll(bodyEl);
      requestAnimationFrame(() => { if (vsBody) vsBody.paint(); });
    }
    // 换上下一件的头 400 毫秒禁点，防连点落到下一件上；第一件刚出现时不用
    if (prevKey && prevKey !== currentKey) {
      const btns = [...node.querySelectorAll("button")];
      btns.forEach(b => { b.disabled = true; });
      guardTimer = setTimeout(() => {
        guardTimer = 0;
        if (!node.isConnected || node.dataset.busy) return;
        btns.forEach(b => { b.disabled = false; });
      }, 400);
    }
    tickExpiry(); // 倒计时：剩一分钟以内才显示
  }

  // ---- 有效期倒计时：剩一分钟以内才显示；后端不会主动推过期结局，到点时挪走确认框、重画对话消息并刷新状态行 ----
  function tickExpiry() {
    let changed = false;
    const s = state.cur;
    if (expiredSid !== state.curId) {
      expiredSid = state.curId;
      expiredPainted.clear();
    }
    if (s) {
      for (const it of s.items || []) {
        let hit = false;
        for (const t of it.tools || []) {
          if (isExpiredProposal(t) && !expiredPainted.has(t.proposal.id)) {
            expiredPainted.add(t.proposal.id);
            hit = true;
          }
        }
        if (hit) {
          changed = true;
          if (state.view === "chat") ctx.ui.patchItemDom(it);
        }
      }
    }
    const expEl = el.querySelector("[data-exp]");
    if (expEl) {
      const f = fmtExpires(expEl.dataset.exp);
      if (Number.isFinite(f.left)) {
        if (f.left <= 0 && executing.has(currentKey)) {
          expEl.hidden = true;
        } else if (f.left <= 0) {
          // 后端不会主动推过期结局：挪走这一件并刷新底部区，让对话里画成「已过期」、输入框给出「继续回复」
          changed = true;
        } else {
          expEl.hidden = !f.soon; // 剩一分钟以内才显示
          expEl.textContent = f.text;
          expEl.classList.toggle("is-soon", f.soon);
        }
      }
    }
    if (changed) {
      act.syncFoot();
      ctx.composer.sync();
    }
  }

  function startTimer() {
    stopTimer();
    timer = setInterval(() => {
      if (!state.open || el.hidden) return;
      tickExpiry();
    }, 1000);
  }

  function stopTimer() {
    clearInterval(timer);
    timer = 0;
  }

  return { el, queue, update, startTimer, stopTimer };
}
