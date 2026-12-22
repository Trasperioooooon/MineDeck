// AI 助手底部确认框（第二稿）：当前会话等确认的提案、读取本机文件的请求和外部 AI 的提案排成一队，
// 按提出的先后一件一件显示，多于一件时写「1 / 2」。确认框整块顶替输入框（composer 的 DOM 不动，
// 字、附件、光标都留着，处理完原样回来）。没有连接服务商、局域网助手关闭、正在看会话记录时，
// 外部 AI 的提案照样能在抽屉底部确认（仅本机）。
//
// 改动清单、命令和执行时间完整显示：换行、不截断、不用省略号；清单长了在框里自己滚，底下的键一直看得见。
// 参数的完整内容在标题右边的小图标键里（原来「具体参数」的内容）。危险操作先打开开关，要同意条款的
// 先打开开关并能点开条款原文，没打开时主键看着灰、点了晃一下开关。拒绝：点「拒绝」出现理由框（选填），
// 再点「确认拒绝」。有效期剩一分钟以内才显示倒计时；过期、被作废、在别的窗口处理掉了，换成下一件或输入框。

import { api } from "../../core/api.js";
import { h } from "../../core/dom.js";
import { env } from "../../core/env.js";
import { confirm, openModal } from "../../kit/confirm.js";
import { setHold } from "../../kit/hold.js";
import { attachVScroll } from "../../kit/scroll.js";
import { createSwitch } from "../../kit/switch.js";
import { toastErr } from "../../kit/toast.js";
import { icon } from "../../lib/icons.js";
import { fmtExpires } from "./attachments.js";
import { renderKv } from "./render.js";

const READ_TIP = "MineDeck 文件夹以外的文件，需经你允许后才会读取；MineDeck 文件夹里的服务器日志与配置无需询问。读取的内容发送前同样会替换 Windows 用户名、局域网 IP、API Key 与令牌。存放密钥与密码的文件始终不读取。";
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

export function createDock(ctx) {
  const { state, act } = ctx;
  const el = h("div", { class: "as-dock", role: "group", "aria-label": "等待确认", hidden: true });

  let currentKey = ""; // 正在显示的那一件的 key
  const dismissed = new Set(); // 本地已经过期、先挪走的（等后端推送真正的结局）
  let timer = 0;
  let vsList = null;

  // ---- 队列派生：当前会话等确认的 + 外部 AI 的，按提出的先后排 ----
  function rawQueue() {
    const out = [];
    const s = state.cur;
    if (s) {
      for (const it of s.items || []) {
        for (const t of it.tools || []) {
          if (t.status !== "pending" || !t.proposal) continue;
          if (t.proposal.kind === "guide") continue; // 引导卡留在对话里，不进确认框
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
        out.push({ key: p.id, src: "mcp", p, time: p.created || p.expires || "" });
      }
    }
    out.sort((a, b) => (Date.parse(a.time) || 0) - (Date.parse(b.time) || 0));
    return out;
  }

  function queue() {
    const q = rawQueue();
    // 后端已经给出结局的，本地过期标记可以清掉
    const live = new Set(q.map(x => x.key));
    for (const k of [...dismissed]) if (!live.has(k)) dismissed.delete(k);
    return q.filter(x => !dismissed.has(x.key));
  }

  // ---- 确认 / 拒绝 / 读文件的提交（走现在的接口）----
  async function confirmProposal(pid, { ack, consent }) {
    try {
      await api.post(`/api/ops/proposals/${encodeURIComponent(pid)}/confirm`, { ack: !!ack, consent: !!consent });
      return true;
    } catch (e) {
      toastErr("确认执行失败", e);
      return false;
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

  async function decideFileRead(readId, decision) {
    if (!state.curId) return false;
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
      await api.post(`/api/assistant/sessions/${encodeURIComponent(state.curId)}/fileread`, { id: readId, decision });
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

  /** 改动清单：完整显示，换行、不截断、不用省略号；长了在框里自己滚 */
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
      const box = h("div", { class: "as-dk-clbox" }, dl);
      nodes.push(box);
      requestAnimationFrame(() => {
        if (!box.isConnected) return;
        if (vsList) { vsList.destroy(); vsList = null; }
        vsList = attachVScroll(box);
        vsList.paint();
      });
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

  /** 标题右边的小图标键：点开看参数的完整内容（原来「具体参数」里的东西） */
  function openParams(p) {
    openModal({
      title: "具体参数",
      width: 560,
      extra: h("div", { class: "as-dk-args" }, renderKv(p.args)),
      buttons: [{ key: "close", label: "关闭", tone: "primary" }],
      focus: "close",
      backdropClose: true,
      cancelValue: "close",
    });
  }

  /** 普通提案（会话内的或外部 AI 的） */
  function renderProposal(item, total) {
    const p = item.p;
    const danger = p.level === "D";
    const external = item.src === "mcp";
    const inst = (p.args && typeof p.args === "object" && p.args.inst) || (state.cur && state.cur.inst) || "";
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

    const box = h("div", { class: "as-dk" + (danger ? " is-danger" : "") , "data-pid": p.id },
      head,
      who ? h("div", { class: "as-dk-who", text: who }) : null,
      ...renderChanges(p),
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
      h("span", { class: "as-dk-title", text: p.title || "读取本机文件", "data-tip": READ_TIP }),
      h("span", { class: "as-tag is-neu", text: "只读" }),
      total > 1 ? h("small", { class: "as-dk-pos", text: `1 / ${total}` }) : null,
    );
    const pathEl = h("div", { class: "as-rdf" });
    appendPathWithWbr(pathEl, p.path || "");
    const pathBox = h("div", { class: "as-dk-rdp" }, pathEl);
    if (p.size > 0) pathBox.appendChild(h("div", { class: "as-rdm", text: fmtSizeOf(p.size) }));

    const box = h("div", { class: "as-dk as-dk-read", "data-pid": p.id },
      head,
      pathBox,
      p.why ? h("div", { class: "as-dk-sum" },
        h("span", { class: "as-why", text: "原因" }),
        document.createTextNode(p.why),
      ) : null,
    );

    const noBtn = h("button", { type: "button", class: "k-btn k-btn-ghost", "data-act": "rdno", "aria-label": `拒绝读取 ${name}`, text: "拒绝" });
    const allBtn = h("button", { type: "button", class: "k-btn", "data-act": "rdall", "data-tip": ALWAYS_TIP, text: "总是允许" });
    const okBtn = h("button", { type: "button", class: "k-btn k-btn-pri", "data-act": "rdok", "aria-label": `允许本次读取 ${name}`, text: "允许本次" });
    const run = decision => submit(box, () => decideFileRead(p.id, decision));
    noBtn.addEventListener("click", () => run("reject"));
    allBtn.addEventListener("click", () => run("always"));
    okBtn.addEventListener("click", () => run("once"));
    box.appendChild(h("div", { class: "as-dk-ft" }, h("div", { class: "as-acts as-rf" }, noBtn, allBtn, okBtn)));
    return box;
  }

  function fmtSizeOf(n) {
    if (!Number.isFinite(n) || n < 0) return "0 B";
    if (n < 1024) return `${n} B`;
    if (n < 1024 * 1024) return `${(n / 1024).toFixed(n < 10240 ? 1 : 0)} KB`;
    return `${(n / (1024 * 1024)).toFixed(1)} MB`;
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
    if (vsList) { vsList.destroy(); vsList = null; }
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
    tickExpiry(); // 倒计时：剩一分钟以内才显示
  }

  // ---- 有效期倒计时：剩一分钟以内才显示；到点本地先挪到下一件 ----
  function tickExpiry() {
    const q = queue();
    const item = q[0];
    const expEl = el.querySelector("[data-exp]");
    if (!item || !expEl) return;
    const f = fmtExpires(expEl.dataset.exp);
    if (!Number.isFinite(f.left)) return;
    if (f.left <= 0) {
      // 过期了：本地先挪走，等后端推送「已过期」的结局；对话里的结果行由后端推送画
      dismissed.add(item.key);
      act.syncFoot();
      return;
    }
    expEl.hidden = !f.soon; // 剩一分钟以内才显示
    expEl.textContent = f.text;
    expEl.classList.toggle("is-soon", f.soon);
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
