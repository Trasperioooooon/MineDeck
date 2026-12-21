// AI 助手消息项、确认卡片（对话内与外部 MCP 共用）、发送内容弹窗与分析预览弹窗的渲染模块。

import { esc, h } from "../../core/dom.js";
import { curve, ms, reduced } from "../../core/motion.js";
import { openModal } from "../../kit/confirm.js";
import { copyText, createCopyButton } from "../../kit/copy.js";
import { setHold } from "../../kit/hold.js";
import { attachVScroll } from "../../kit/scroll.js";
import { createSwitch } from "../../kit/switch.js";
import { icon } from "../../lib/icons.js";
import { parts as mdParts } from "../../lib/md.js";
import { fileTip, fmtSize, MAX_FILE_CHARS, midName } from "./attachments.js";

const TOOL_ST = {
  running: ["spinner", "执行中"],
  done: ["check", "已完成"],
  error: ["warn", "执行出错"],
  skipped: ["info", "未执行"],
  pending: ["clock", "待确认"],
  confirmed: ["check", "已确认，已执行"],
  failed: ["warn", "已确认，但执行失败"],
  rejected: ["x", "已拒绝"],
  expired: ["clock", "已过期"],
  invalid: ["warn", "已作废"],
  canceled: ["x", "因发送新消息已作废"],
};

export function fmtTokens(n) {
  const v = Number(n) || 0;
  if (v >= 10000) return `${(v / 1000).toFixed(1)}k`;
  return v.toLocaleString("en-US");
}

function fmtMoney(amount, currency) {
  const sym = currency === "USD" ? "$" : "¥";
  if (amount < 0.01) return `${sym}${amount.toFixed(4)}`;
  return `${sym}${amount.toFixed(2)}`;
}

function usageText(it) {
  const u = it.usage;
  if (!u) return "";
  const input = (u.input || 0) + (u.cacheRead || 0) + (u.cacheWrite || 0);
  let s = `输入 ${fmtTokens(input)}${u.cacheRead ? `（缓存命中 ${fmtTokens(u.cacheRead)}）` : ""} · 输出 ${fmtTokens(u.output)} token`;
  const c = it.cost;
  if (c && c.source === "local") s += " · 本机模型不计费";
  else if (c && c.amount > 0) s += ` · 约 ${fmtMoney(c.amount, c.currency)}`;
  if (u.estimated) s += "（按字数估算）";
  return s;
}

export function fmtExpires(iso) {
  const diff = Math.ceil((Date.parse(iso) - Date.now()) / 1000);
  if (!Number.isFinite(diff)) return { text: "", soon: false };
  if (diff <= 0) return { text: "已过期", soon: true };
  const m = Math.floor(diff / 60);
  const s = diff % 60;
  return {
    text: m > 0 ? `剩 ${m}:${String(s).padStart(2, "0")}` : `剩 ${s} 秒`,
    soon: diff <= 60,
  };
}

/** 渲染一张附件卡片（发送前或已发出的）。 */
export function renderFileCard(f, { sent = false, onRemove = null, onClick = null } = {}) {
  const tip = fileTip(f, sent);
  const isImg = f.kind === "image";
  const thumb = f.thumb || "";
  const cls = "as-fc" + (sent ? " is-sm" : "") + (isImg && !f.bad && thumb ? " is-img" : "") + (f.bad ? " is-bad" : "");

  const rmBtn = !sent && onRemove
    ? h("button", {
        type: "button",
        class: "as-fcx",
        "aria-label": `移除 ${f.name}`,
        "data-tip": "移除",
        html: icon("x"),
        onclick: e => { e.stopPropagation(); onRemove(f); },
      })
    : null;

  if (isImg && !f.bad && thumb) {
    const tag = sent ? "button" : "div";
    return h(tag, {
      type: sent ? "button" : undefined,
      class: cls,
      role: sent ? undefined : "listitem",
      "data-f": f.id || undefined,
      "data-tip": tip,
      onclick: sent && onClick ? () => onClick(f) : undefined,
    },
      h("img", { src: thumb, alt: f.name, draggable: "false" }),
      rmBtn,
    );
  }

  let sub = "";
  if (f.bad) sub = f.bad;
  else if (sent) sub = f.note || fmtSize(f.size);
  else if (f.gz) sub = `${fmtSize(f.rawSize || f.size)} · 已解压`;
  else sub = fmtSize(f.size) + ((f.chars || 0) > MAX_FILE_CHARS ? " · 已截取" : "");

  const icoName = f.bad ? "warn" : isImg ? "image" : "doc";
  const tag = sent ? "button" : "div";
  return h(tag, {
    type: sent ? "button" : undefined,
    class: cls,
    role: sent ? undefined : "listitem",
    "data-f": f.id || undefined,
    "data-tip": tip,
    onclick: sent && onClick ? () => onClick(f) : undefined,
  },
    h("span", { class: "as-fci", html: icon(icoName) }),
    h("span", { class: "as-fct" },
      h("span", { class: "as-fcn", text: midName(f.name, sent ? 14 : 16) }),
      h("span", { class: "as-fcs", text: sub }),
    ),
    rmBtn,
  );
}

/** 渲染用户的一条消息。 */
export function renderUserItem(it, { onSent, onReuse }) {
  const wrap = h("div", {
    class: "as-u" + (it.withdrawn ? " is-wd" : ""),
    "data-item": it.id,
  });

  if (Array.isArray(it.files) && it.files.length) {
    const row = h("div", { class: "as-ufs" });
    for (const f of it.files) {
      row.appendChild(renderFileCard(f, { sent: true, onClick: () => onSent(it.id, "") }));
    }
    wrap.appendChild(row);
  }

  if (it.text) {
    wrap.appendChild(h("div", { class: "as-ub", text: it.text }));
  }

  const chips = [];
  if (it.attach) {
    chips.push(h("button", {
      type: "button",
      class: "as-chp",
      "data-tip": "点击查看实际发给 AI 的排错资料",
      onclick: () => onSent(it.id, ""),
    }, h("span", { html: icon("doc") }).firstElementChild, `已附排错资料（${it.attach.toLocaleString("en-US")} 字）`));
  }
  if (it.masked) {
    chips.push(h("button", {
      type: "button",
      class: "as-chp",
      "data-tip": "路径用户名、局域网 IP、密钥与密码已替换，点击查看实际发送内容",
      onclick: () => onSent(it.id, ""),
    }, h("span", { html: icon("lock") }).firstElementChild, "隐私信息已替换"));
  }
  if (chips.length) wrap.appendChild(h("div", { class: "as-chps" }, ...chips));

  if (it.withdrawn) {
    wrap.appendChild(h("div", { class: "as-wdn" },
      "未收到回复，该消息已撤回 · ",
      h("button", {
        type: "button",
        class: "as-lk",
        text: "放回输入框",
        onclick: () => onReuse(it),
      }),
    ));
  }
  return wrap;
}

/** 渲染系统提示行（已停止、出错、上限等）。 */
export function renderNoticeItem(it) {
  const lv = it.level === "warn" || it.level === "error" ? it.level : "info";
  const row = h("div", { class: `as-nt ${lv}`, "data-item": it.id },
    h("span", { html: icon(lv === "info" ? "info" : "warn") }).firstElementChild,
    h("span", { text: it.text || "" }),
  );
  if (it.detail) {
    row.appendChild(createCopyButton({
      text: it.detail,
      label: `复制报错原文：${it.text || ""}`,
      tip: "复制报错原文",
    }));
  }
  return row;
}

function renderKv(args) {
  let obj = args;
  if (typeof args === "string") {
    try { obj = JSON.parse(args); } catch { obj = null; }
  }
  const keys = obj && typeof obj === "object" ? Object.keys(obj) : [];
  if (!keys.length) return h("div", { class: "as-kv", text: "无参数" });
  const pre = h("pre", { class: "as-kv" });
  keys.forEach((k, idx) => {
    if (idx > 0) pre.appendChild(document.createTextNode("\n"));
    pre.appendChild(h("b", { text: k }));
    const raw = typeof obj[k] === "string" ? obj[k] : JSON.stringify(obj[k], null, 1);
    const val = raw.length > 600 ? raw.slice(0, 600) + `…（共 ${raw.length} 字）` : raw;
    pre.appendChild(document.createTextNode(`: ${val}`));
  });
  return pre;
}

/** 渲染确认卡片（支持写操作 W、危险操作 D、带同意条款 consent，供对话与外部 MCP 共用）。 */
export function renderProposalCard(p, status, { onConfirm, onReject }) {
  const danger = p.level === "D";
  const pending = !p.outcome && status === "pending";
  const plan = p.plan || {};

  const card = h("div", {
    class: "as-cd" + (danger ? " is-danger" : "") + (pending ? " is-pending" : ""),
    "data-pid": p.id,
  });

  // 头部
  const expEl = pending && p.expires
    ? h("span", { class: "as-exp", "data-exp": p.expires })
    : null;
  if (expEl) {
    const f = fmtExpires(p.expires);
    expEl.textContent = f.text;
    expEl.classList.toggle("is-soon", f.soon);
  }
  card.appendChild(h("div", { class: "as-cdh" },
    h("span", { class: "as-cdi", html: icon(danger ? "warn" : "bolt") }),
    h("span", { class: "as-cdt", text: p.title || p.op }),
    h("span", { class: "as-tag" + (danger ? " is-dgr" : ""), text: danger ? "危险操作" : "写操作" }),
    expEl,
  ));

  if (plan.summary) card.appendChild(h("div", { class: "as-cds", text: plan.summary }));

  // 改动清单
  if (Array.isArray(plan.changes) && plan.changes.length) {
    const dl = h("dl", { class: "as-cdc" });
    for (const c of plan.changes) {
      dl.appendChild(h("dt", { text: c.what || "" }));
      const dd = h("dd");
      if (p.op === "instance.policies.set") dd.style.whiteSpace = "pre-wrap";
      if (c.before) {
        dd.appendChild(h("del", { text: c.before }));
        dd.appendChild(document.createTextNode(" "));
        dd.appendChild(h("span", { class: "as-ar", text: "→" }));
        dd.appendChild(document.createTextNode(" "));
      }
      dd.appendChild(h("ins", { text: c.after || "" }));
      dl.appendChild(dd);
    }
    card.appendChild(dl);
  }

  // 危险警告
  if (plan.warning) {
    card.appendChild(h("div", { class: "as-cdw" },
      h("span", { html: icon("warn") }).firstElementChild,
      h("span", { text: plan.warning }),
    ));
  }

  // diff 文本对比
  if (plan.diff) {
    const pre = h("pre", { class: "as-cdd" });
    for (const line of String(plan.diff).split("\n")) {
      const cls = line.startsWith("+") ? "add" : line.startsWith("-") ? "del" : line.startsWith("@@") ? "hunk" : "";
      pre.appendChild(h("span", { class: cls || undefined, text: line }));
    }
    card.appendChild(pre);
  }

  // 折叠具体参数
  const argsWrap = h("div", { class: "as-cda" });
  const argsBtn = h("button", {
    type: "button",
    class: "as-dsc",
    "aria-expanded": "false",
    onclick: () => {
      const open = argsWrap.classList.toggle("is-open");
      argsBtn.setAttribute("aria-expanded", String(open));
    },
  }, h("span", { html: icon("chevronRight", "as-chev") }).firstElementChild, "具体参数");
  argsWrap.append(argsBtn, renderKv(p.args));
  card.appendChild(argsWrap);

  // 底部操作区或结局
  const foot = h("div", { class: "as-cf" });
  if (pending) {
    let ack = !danger;
    let consent = !p.consent;
    let ackSw = null;
    let consentSw = null;

    const okBtn = h("button", {
      type: "button",
      class: danger ? "k-btn k-btn-dgr" : "k-btn k-btn-pri",
      text: "确认执行",
    });

    const syncConfirmHold = () => {
      if (!consent) {
        setHold(okBtn, "请先勾选同意上方条款", { target: consentSw && consentSw.btn });
      } else if (!ack) {
        setHold(okBtn, "请先开启上方危险操作确认开关", { target: ackSw && ackSw.btn });
      } else {
        setHold(okBtn, "");
      }
    };

    if (p.consent) {
      consentSw = createSwitch({
        ariaLabel: p.consent.text || "同意条款",
        checked: false,
        onChange: on => { consent = on; syncConfirmHold(); },
      });
      const txt = h("span", { class: "as-sw-txt" }, p.consent.text || "我已阅读并同意相关条款");
      if (p.consent.url) {
        txt.append("（", h("a", { href: p.consent.url, target: "_blank", rel: "noopener noreferrer", text: "条款原文" }), "）");
      }
      foot.appendChild(h("div", { class: "as-sw-wrap" }, consentSw.el, txt));
    }
    if (danger) {
      ackSw = createSwitch({
        ariaLabel: "确认执行此危险操作",
        checked: false,
        onChange: on => { ack = on; syncConfirmHold(); },
      });
      foot.appendChild(h("div", { class: "as-sw-wrap" },
        ackSw.el,
        h("span", { class: "as-sw-txt", text: "我已查看上述改动，确认执行此危险操作" }),
      ));
    }

    // 拒绝理由行（点「拒绝…」才展开）
    const rsInput = h("input", {
      type: "text",
      maxlength: "300",
      placeholder: "说明拒绝理由（选填）",
      "aria-label": `拒绝「${p.title || p.op}」的理由`,
    });
    const rsBox = h("div", { class: "as-rs", hidden: true }, rsInput);

    let rejecting = false;
    let busy = false;
    const rejBtn = h("button", {
      type: "button",
      class: "k-btn k-btn-ghost",
      text: "拒绝…",
    });
    const cancelRejBtn = h("button", {
      type: "button",
      class: "k-btn",
      text: "取消",
      hidden: true,
    });

    const setBusy = on => {
      busy = on;
      okBtn.disabled = on;
      rejBtn.disabled = on;
      cancelRejBtn.disabled = on;
    };

    rejBtn.addEventListener("click", async () => {
      if (busy) return;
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
      setBusy(true);
      try {
        await onReject(p.id, rsInput.value.trim());
      } finally {
        if (card.isConnected) setBusy(false);
      }
    });

    cancelRejBtn.addEventListener("click", () => {
      if (busy) return;
      rejecting = false;
      rsBox.hidden = true;
      cancelRejBtn.hidden = true;
      rejBtn.textContent = "拒绝…";
      rejBtn.className = "k-btn k-btn-ghost";
      okBtn.hidden = false;
    });

    rsInput.addEventListener("keydown", e => {
      if (e.key === "Escape") {
        e.stopPropagation();
        cancelRejBtn.click();
      } else if (e.key === "Enter" && !e.isComposing && e.keyCode !== 229) {
        e.preventDefault();
        rejBtn.click();
      }
    });

    okBtn.addEventListener("click", async () => {
      if (busy) return;
      setBusy(true);
      try {
        await onConfirm(p.id, { ack: danger ? ack : false, consent: p.consent ? consent : false });
      } finally {
        if (card.isConnected) setBusy(false);
      }
    });

    syncConfirmHold();
    foot.append(rsBox, h("div", { class: "as-acts" }, cancelRejBtn, rejBtn, okBtn));
  } else {
    const st = status || p.outcome || "done";
    const [icName, label] = TOOL_ST[st] || ["info", st];
    const out = h("div", { class: `as-out ${st}` },
      h("span", { html: icon(icName) }).firstElementChild,
      h("span", null,
        label,
        p.reason ? `（理由：${p.reason}）` : "",
        p.error ? `：${p.error}` : "",
        p.by ? h("span", { class: "as-by", text: ` · ${p.by}` }) : null,
      ),
    );
    foot.appendChild(out);
  }

  card.appendChild(foot);
  return card;
}

/** 增量重画 Markdown 块：已完成的块保留 DOM（不打断选区与横向滚动），仅更新最后变化的部分。 */
function paintMd(el, src) {
  const next = mdParts(src);
  const prev = el._parts || [];
  const kids = [...el.children];
  let i = 0;
  while (i < next.length && i < prev.length && prev[i].sig === next[i].sig && prev[i].html === next[i].html && kids[i]) {
    i++;
  }
  while (el.children.length > i) el.lastElementChild.remove();
  for (let k = i; k < next.length; k++) {
    const d = document.createElement("div");
    d.className = "as-mdb";
    d.innerHTML = next[k].html;
    d.querySelectorAll(".md-copy").forEach(b => {
      b.innerHTML = icon("copy");
      b.setAttribute("aria-label", "复制代码");
      b.dataset.tip = "复制代码";
      b.addEventListener("click", e => {
        e.stopPropagation();
        const code = d.querySelector(".md-pre code")?.textContent || "";
        copyText(code, { trigger: b });
      });
    });
    el.appendChild(d);
  }
  el._parts = next;
}

function toolSig(t) {
  return [t.status, (t.proposal && t.proposal.outcome) || "", (t.proposal && t.proposal.reason) || "", t.error || ""].join(":");
}

function renderToolRow(t, itemId, { onSent }) {
  const [icName, label] = TOOL_ST[t.status] || ["info", t.status];
  const row = h("div", { class: `as-tr ${t.status}`, "data-t": t.id });
  const head = h("button", {
    type: "button",
    class: "as-trh",
    "aria-expanded": "false",
    onclick: () => {
      const open = row.classList.toggle("is-open");
      head.setAttribute("aria-expanded", String(open));
    },
  },
    h("span", { html: icon(icName) }).firstElementChild,
    h("span", { class: "as-trn", text: t.title || t.name }),
    h("span", { class: "as-trs", text: label }),
    h("span", { html: icon("chevronRight", "as-chev") }).firstElementChild,
  );
  const body = h("div", { class: "as-trb" }, renderKv(t.args));
  if (t.error) body.appendChild(h("div", { class: "as-terr", text: t.error }));
  if (t.status === "done") {
    body.appendChild(h("button", {
      type: "button",
      class: "k-btn k-btn-sm",
      onclick: () => onSent(itemId, t.id),
    }, h("span", { class: "k-btn-lbl", html: icon("doc") }, "查看返回给 AI 的内容")));
  }
  row.append(head, body);
  return row;
}

const READ_TIP = "MineDeck 文件夹以外的文件，需经你允许后才会读取；MineDeck 文件夹里的服务器日志与配置无需询问。读取的内容发送前同样会替换 Windows 用户名、局域网 IP、API Key 与令牌。存放密钥与密码的文件始终不读取。";
const ALWAYS_TIP = "以后 AI 读取本机文件不再询问（存放密钥与密码的文件除外），可在「设置 → AI」改回";
const SECRET_TIP = "存放密钥与密码的文件始终不读取，不受「总是允许」影响";

const READ_ROW = {
  once: ["check", "已允许读取", "仅本次"],
  always: ["check", "已允许读取", "已设为总是允许"],
  auto: ["check", "已读取", "已完成"],
  rejected: ["x", "已拒绝读取", ""],
  blocked: ["lock", "未读取", "设置为不允许"],
  canceled: ["x", "未读取", "因发送新消息已作废"],
  secret: ["lock", "未读取", "始终不读取"],
  error: ["warn", "读取失败", ""],
};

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

function renderReadCard(t, { onDecideRead }) {
  const p = t.proposal || {};
  const name = baseNameOf(p.path);
  const card = h("div", { class: "as-cd as-rd is-pending", "data-pid": p.id });

  card.appendChild(h("div", { class: "as-cdh" },
    h("span", { class: "as-cdi", html: icon("doc") }),
    h("span", { class: "as-cdt", text: p.title || "读取本机文件", "data-tip": READ_TIP }),
    h("span", { class: "as-tag is-neu", text: "只读" }),
  ));

  const pathEl = h("div", { class: "as-rdf" });
  appendPathWithWbr(pathEl, p.path || "");
  const pathBox = h("div", { class: "as-rdp" }, pathEl);
  if (p.size > 0) {
    pathBox.appendChild(h("div", { class: "as-rdm", text: fmtSize(p.size) }));
  }
  card.appendChild(pathBox);

  if (p.why) {
    card.appendChild(h("div", { class: "as-cds" },
      h("span", { class: "as-why", text: "原因" }),
      document.createTextNode(p.why),
    ));
  }

  let busy = false;
  const noBtn = h("button", {
    type: "button",
    class: "k-btn k-btn-ghost",
    "data-act": "rdno",
    "aria-label": `拒绝读取 ${name}`,
    text: "拒绝",
  });
  const allBtn = h("button", {
    type: "button",
    class: "k-btn",
    "data-act": "rdall",
    "data-tip": ALWAYS_TIP,
    text: "总是允许读取",
  });
  const okBtn = h("button", {
    type: "button",
    class: "k-btn k-btn-pri",
    "data-act": "rdok",
    "aria-label": `允许本次读取 ${name}`,
    text: "允许本次",
  });

  const setBusy = on => {
    busy = on;
    noBtn.disabled = on;
    allBtn.disabled = on;
    okBtn.disabled = on;
  };

  const runDecision = async decision => {
    if (busy || typeof onDecideRead !== "function") return;
    setBusy(true);
    try {
      await onDecideRead(p.id, decision);
    } finally {
      if (card.isConnected) setBusy(false);
    }
  };

  noBtn.addEventListener("click", () => runDecision("reject"));
  allBtn.addEventListener("click", () => runDecision("always"));
  okBtn.addEventListener("click", () => runDecision("once"));

  card.appendChild(h("div", { class: "as-cf" }, h("div", { class: "as-acts as-rf" }, noBtn, allBtn, okBtn)));
  return card;
}

function renderReadRow(t, itemId, { onSent }) {
  const p = t.proposal || {};
  const [icName, lead, st] = READ_ROW[t.status] || READ_ROW.canceled;
  const ok = t.status === "once" || t.status === "always" || t.status === "auto";
  const tipParts = [p.path || ""];
  if (t.status === "auto") tipParts.push("已在「设置 → AI」中设为总是允许读取本机其他文件");
  else if (t.status === "secret") tipParts.push(SECRET_TIP);
  const tip = tipParts.filter(Boolean).join("\n");

  const row = h("div", {
    class: `as-tr ${ok ? "done" : t.status}`,
    "data-pid": p.id,
    "data-t": t.id,
  });

  const head = h("button", {
    type: "button",
    class: "as-trh",
    "aria-expanded": "false",
    "data-tip": tip || undefined,
    onclick: () => {
      const open = row.classList.toggle("is-open");
      head.setAttribute("aria-expanded", String(open));
    },
  },
    h("span", { html: icon(icName) }).firstElementChild,
    h("span", { class: "as-trn", text: `${lead} ${p.label || baseNameOf(p.path)}` }),
    h("span", { class: "as-trs", text: st }),
    h("span", { html: icon("chevronRight", "as-chev") }).firstElementChild,
  );
  row.appendChild(head);

  if (t.status === "blocked") {
    row.appendChild(h("div", { class: "as-rdn" },
      h("a", { class: "as-lk", href: "#/settings/ai", text: "可在「设置 → AI」更改" }),
    ));
  }

  const body = h("div", { class: "as-trb" }, renderKv(t.args));
  if (t.status === "error" && t.error) {
    body.appendChild(h("div", { class: "as-terr", text: t.error }));
  }
  if (ok) {
    body.appendChild(h("button", {
      type: "button",
      class: "k-btn k-btn-sm",
      onclick: () => onSent(itemId, t.id),
    }, h("span", { class: "k-btn-lbl", html: icon("doc") }, "查看返回给 AI 的内容")));
  }
  row.appendChild(body);
  return row;
}

function collapseReadCard(oldNode, nextNode) {
  if (reduced() || !oldNode.classList.contains("as-cd")) {
    oldNode.replaceWith(nextNode);
    return;
  }
  const h0 = oldNode.offsetHeight;
  const bg = getComputedStyle(oldNode).backgroundColor;
  oldNode.replaceWith(nextNode);
  const h1 = nextNode.offsetHeight;
  if (!h0 || !h1) return;
  nextNode.style.overflow = "hidden";
  const anim = nextNode.animate(
    [
      { height: `${h0}px`, backgroundColor: bg },
      { height: `${h1}px`, backgroundColor: "transparent" },
    ],
    { duration: ms("--dur-in", 220), easing: curve("--ease-slide") },
  );
  anim.onfinish = anim.oncancel = () => { nextNode.style.overflow = ""; };
}

// 仅按固定页面编号拼内部地址。说明、参数里的路径和网址都不能成为跳转目标。
const guidePages = new Set([
  "new", "import.modpack", "import.map", "import.transfer", "import.adopt",
  "settings.tunnels", "settings.download", "settings.java", "settings.storage", "settings.ai",
  "settings.remote", "settings.cloud", "settings.appearance", "settings.about",
  "instance.console", "instance.players", "instance.net", "instance.world.backups", "instance.world.map",
  "instance.addons", "instance.tasks", "instance.files", "instance.settings.common", "instance.settings.jvm",
  "instance.settings.raw", "instance.settings.proxy", "instance.ext.gameai", "instance.ext.companion", "instance.ext.music",
]);

function guideHref({ target, inst }) {
  if (!guidePages.has(target)) return "";
  if (!target.startsWith("instance.")) return inst ? "" : "#/" + target.replaceAll(".", "/");
  if (typeof inst !== "string" || !inst || inst.trim() !== inst || inst === "." || inst === ".." || /[\\/:#?%\p{Cc}]/u.test(inst)) return "";
  return `#/inst/${encodeURIComponent(inst)}/${target.slice("instance.".length).replaceAll(".", "/")}`;
}

function renderGuideCard(t, sessionId, onDecideGuide) {
  const p = t.proposal;
  const g = p.guide || {};
  const pending = t.status === "pending" && !p.outcome;
  const card = h("div", { class: "as-cd" + (pending ? " is-pending" : ""), "data-pid": p.id },
    h("div", { class: "as-cdh" },
      h("span", { class: "as-cdi", html: icon("info") }),
      h("span", { class: "as-cdt", text: "需要手动操作" }),
    ),
    h("div", { class: "as-cds", text: g.label || "页面不可用" }),
    h("div", { class: "as-cds", text: g.instruction || "" }),
  );
  if (!pending) {
    const text = t.status === "done" ? "已反馈完成，尚未核实" : t.status === "skipped" ? "已跳过" : "引导已取消";
    card.appendChild(h("div", { class: "as-out", text }));
    return card;
  }
  const href = guideHref(g);
  const skip = h("button", { type: "button", class: "k-btn k-btn-ghost", text: "跳过" });
  const done = h("button", { type: "button", class: "k-btn k-btn-pri", text: "已完成" });
  const decide = async decision => {
    if (skip.disabled) return;
    skip.disabled = done.disabled = true;
    try {
      await onDecideGuide(sessionId, p.id, decision);
    } finally {
      if (card.isConnected) skip.disabled = done.disabled = false;
    }
  };
  skip.onclick = () => decide("skip");
  done.onclick = () => decide("done");
  card.appendChild(h("div", { class: "as-cf" },
    h("div", { class: "as-acts as-rf" }, skip, href ? h("a", { class: "k-btn", href, text: "前往" }) : null, href ? done : null),
  ));
  return card;
}

function renderToolNode(t, itemId, { session, onSent, onConfirm, onReject, onDecideRead, onDecideGuide }) {
  if (t.proposal?.kind === "guide") return renderGuideCard(t, session.id, onDecideGuide);
  if (t.proposal && t.proposal.kind === "read") {
    return t.status === "pending"
      ? renderReadCard(t, { onDecideRead })
      : renderReadRow(t, itemId, { onSent });
  }
  if (t.proposal) return renderProposalCard(t.proposal, t.status, { onConfirm, onReject });
  return renderToolRow(t, itemId, { onSent });
}

/** 增量同步一条助手回复（思考、正文、工具调用/确认卡片、状态行、用量）。 */
export function syncAsstItem(el, it, handlers) {
  const { session } = handlers;
  const isLast = !!(session && session.items[session.items.length - 1] === it);
  const busy = !!(session && session.busy);

  // 1. 思考折叠块
  let thk = el.querySelector(":scope > .as-thk");
  if (it.think) {
    if (!thk) {
      const head = h("button", {
        type: "button",
        class: "as-thh",
        "aria-expanded": "false",
        onclick: () => {
          const open = thk.classList.toggle("is-open");
          head.setAttribute("aria-expanded", String(open));
        },
      }, h("span", { html: icon("chevronRight") }).firstElementChild, h("span"));
      thk = h("div", { class: "as-thk" }, head, h("div", { class: "as-thb" }));
      el.prepend(thk);
    }
    const live = busy && isLast && !it.text && !it._tool && !(it.tools && it.tools.length) && !it.partial;
    thk.classList.toggle("is-live", live);
    thk.querySelector(".as-thh > span").textContent = live ? "思考中…" : "思考";
    const tb = thk.querySelector(".as-thb");
    if (tb.textContent !== it.think) tb.textContent = it.think;
  } else if (thk) {
    thk.remove();
    thk = null;
  }

  // 2. 正文 Markdown
  let md = el.querySelector(":scope > .as-md");
  if (it.text) {
    if (!md) {
      md = h("div", { class: "as-md" });
      if (thk) thk.after(md);
      else el.prepend(md);
    }
    paintMd(md, it.text);
  } else if (md) {
    md.remove();
    md = null;
  }

  // 3. 工具调用与确认卡片
  let tls = el.querySelector(":scope > .as-tls");
  const tools = it.tools || [];
  if (tools.length) {
    if (!tls) {
      tls = h("div", { class: "as-tls" });
      const anchor = md || thk;
      if (anchor) anchor.after(tls);
      else el.prepend(tls);
    }
    for (const t of tools) {
      // 工具先以「执行中」的普通行出现（只有 data-t），后端判定以后才带上提案（data-pid），两种都要认得
      let node = t.proposal ? tls.querySelector(`:scope > [data-pid="${CSS.escape(t.proposal.id)}"]`) : null;
      if (!node) node = tls.querySelector(`:scope > [data-t="${CSS.escape(t.id)}"]`);
      const sig = toolSig(t);
      if (!node) {
        node = renderToolNode(t, it.id, handlers);
        node._sig = sig;
        tls.appendChild(node);
      } else if (node._sig !== sig) {
        const nextNode = renderToolNode(t, it.id, handlers);
        if ((!t.proposal || t.proposal.kind === "read") && node.classList.contains("is-open")) {
          nextNode.classList.add("is-open");
          nextNode.querySelector(".as-trh")?.setAttribute("aria-expanded", "true");
        }
        nextNode._sig = sig;
        if (t.proposal && t.proposal.kind === "read" && node.classList.contains("as-cd")) {
          collapseReadCard(node, nextNode);
        } else {
          node.replaceWith(nextNode);
        }
      }
    }
  } else if (tls) {
    tls.remove();
    tls = null;
  }

  // 4. 尾部状态（正在回复/调用工具、回复已中断、用量）
  let typing = "";
  if (busy) {
    if (it._tool) typing = `正在调用 ${it._tool}…`;
    else if (isLast && !it.text && !tools.length && !it.think) typing = it._thinking ? "思考中…" : "正在回复…";
  }
  const syncTail = (cls, nodes) => {
    let n = el.querySelector(`:scope > .${cls}`);
    if (nodes) {
      if (!n) {
        n = h("div", { class: cls });
        el.appendChild(n);
      }
      n.replaceChildren(...nodes);
    } else if (n) {
      n.remove();
    }
  };
  syncTail("as-ty", typing ? [h("span", { html: icon("spinner", "as-spin") }).firstElementChild, h("span", { text: typing })] : null);
  syncTail("as-pt", it.partial ? [h("span", { html: icon("info") }).firstElementChild, h("span", { text: "回复已中断" })] : null);
  const us = usageText(it);
  syncTail("as-us", us ? [document.createTextNode(us)] : null);

  for (const c of ["as-ty", "as-pt", "as-us"]) {
    const n = el.querySelector(`:scope > .${c}`);
    if (n && n !== el.lastElementChild) el.appendChild(n);
  }
}

/** 打开「实际发给 AI 的内容」只读弹窗（保留脱敏说明文字）。 */
export function openSentModal({ title = "实际发送给 AI 的内容", text = "" }) {
  const pre = h("pre", { class: "as-pre", tabindex: "0", text });
  const copyBtn = createCopyButton({ text, label: "复制发送内容", tip: "复制" });
  copyBtn.classList.add("as-prw-copy");
  const wrap = h("div", { class: "as-prw" }, pre, copyBtn);
  let vs = null;
  const { promise } = openModal({
    title,
    body: "发送前已自动将路径里的用户名、局域网 IP、密钥与密码替换为占位符。",
    width: 560,
    extra: wrap,
    buttons: [{ key: "close", label: "关闭", tone: "primary" }],
    focus: "close",
    backdropClose: true,
    cancelValue: "close",
    onMount: () => { vs = attachVScroll(pre); },
  });
  promise.finally(() => { if (vs) vs.destroy(); });
  return promise;
}

/** 打开「让 AI 分析」发送预览弹窗（可编辑提问 + 展开/查看脱敏排错资料）。 */
export function openPreviewModal({ inst, lead = "", text = "", chars = 0, tokens = 0 }) {
  const ta = h("textarea", { rows: "2", value: lead, "aria-label": "想问 AI 的话" });
  const pre = h("pre", { class: "as-pre", tabindex: "0", text });
  const copyBtn = createCopyButton({ text, label: "复制排错资料", tip: "复制" });
  copyBtn.classList.add("as-prw-copy");
  const prw = h("div", { class: "as-prw" }, pre, copyBtn);

  const extra = [
    h("div", { class: "as-pvq" },
      h("label", { class: "as-pvq-lb", text: "想问 AI 的话" }),
      ta,
    ),
    h("div", { class: "as-pvq" },
      h("span", { class: "as-pvq-lb", text: `将附带的排错资料（约 ${chars.toLocaleString("en-US")} 字 · 约 ${fmtTokens(tokens)} token）` }),
      prw,
    ),
  ];

  let vs = null;
  const { promise } = openModal({
    title: `发送预览 · ${inst}`,
    body: "发送前已自动将路径里的用户名、局域网 IP、密钥与密码替换为占位符，确认无误后再发给 AI。",
    width: 600,
    extra,
    buttons: [
      { key: "cancel", label: "取消" },
      { key: "send", label: "发送并开始分析", tone: "primary" },
    ],
    focus: "send",
    backdropClose: false,
    cancelValue: "cancel",
    onMount: () => { vs = attachVScroll(pre); },
  });
  promise.finally(() => { if (vs) vs.destroy(); });
  return promise.then(key => (key === "send" ? { ok: true, lead: ta.value.trim() } : { ok: false }));
}
