// AI 助手消息项的渲染模块（第二稿）：用户消息、提示行、助手回复（思考、正文、工具行）、
// 引导卡、读取文件的收起行。发送内容弹窗与分析预览弹窗在 session.js。
// 第二稿的变化：每条回答下面的用量行删掉（用量收进顶栏圆环）；等确认的提案不在对话里画卡片、
// 进底部确认框（dock.js）；连续的已完成 R 级查询合成一行「已查看 N 项」；S/W/D 各占一行写结局。

import { appInfo, servers } from "../../core/data.js";
import { h } from "../../core/dom.js";
import { guideBlocked } from "../../core/page-access.js";
import { createCopyButton, copyText } from "../../kit/copy.js";
import { icon } from "../../lib/icons.js";
import { parts as mdParts } from "../../lib/md.js";
import { fileTip, fmtSize, MAX_FILE_CHARS, midName } from "./attachments.js";
import { entryMissing, stepsText } from "./guide-steps.js";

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

/** 参数的键值展示（确认框的「具体参数」弹窗传 full: true 显示完整内容，读取行的展开内容照旧截到 600 字）。 */
export function renderKv(args, { full = false } = {}) {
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
    const val = !full && raw.length > 600 ? raw.slice(0, 600) + `…（共 ${raw.length} 字）` : raw;
    pre.appendChild(document.createTextNode(`: ${val}`));
  });
  return pre;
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

// ---- 工具在对话里怎么画（第二稿）----
// 等确认的提案（含读取本机文件）进底部确认框，对话里不画；引导卡不是确认，留在对话里。
// 连续的、已完成的 R 级查询合成一行「已查看 N 项」；正在跑的、失败的 R 各占一行；
// S/W/D 各占一行写结局（已允许 / 已拒绝 / 已过期 / 已作废 / 执行失败）。

/** 确认请求已发出，执行状态还没到，或对端尚不推送执行状态。此时不要把提案画成过期。 */
export const executing = new Set();

/** 提案已经过了有效期（后端不会主动推过期结局，前端按 expires 认作已过期；读文件和引导卡不过期） */
export function isExpiredProposal(t) {
  const p = t && t.status === "pending" ? t.proposal : null;
  if (!p || p.kind === "guide" || p.kind === "read" || executing.has(p.id)) return false;
  const exp = Date.parse(p.expires);
  return Number.isFinite(exp) && exp <= Date.now();
}

/** 这条工具等确认、该进底部确认框而不是画在对话里 */
export function isDockPending(t) {
  return t.status === "pending" && !!t.proposal && t.proposal.kind !== "guide" && !isExpiredProposal(t);
}

function baseNameOf(p) {
  return String(p || "").split(/[\\/]/).pop() || String(p || "");
}

/** 查询步骤行里的「对象」：后端没有专门字段，从参数里取（哪台服务器、什么文件、第一个值） */
function toolTarget(t) {
  let obj = t.args;
  if (typeof obj === "string") {
    try { obj = JSON.parse(obj); } catch { obj = null; }
  }
  if (!obj || typeof obj !== "object") return "";
  if (typeof obj.inst === "string" && obj.inst) return obj.inst;
  if (typeof obj.path === "string" && obj.path) return baseNameOf(obj.path);
  for (const [k, v] of Object.entries(obj)) {
    if (k === "inst") continue;
    if (typeof v === "string" && v) return v;
    if (typeof v === "number") return String(v);
  }
  return "";
}

/** 已完成、可并进「已查看 N 项」的 R 级查询 */
function isDoneR(t) {
  return !t.proposal && t.level === "R" && t.status === "done";
}

const OUTCOME_ROW = {
  confirmed: ["check", "已允许"],
  done: ["check", "已允许"],
  rejected: ["x", "已拒绝"],
  expired: ["clock", "已过期"],
  unknown: ["warn", "已确认，结果未知"],
  invalid: ["warn", "已作废"],
  canceled: ["x", "已作废"],
  failed: ["warn", "执行失败"],
  error: ["warn", "执行失败"],
  skipped: ["info", "未执行"],
};

/** S/W/D（以及其它带结局的工具）各占一行，写结局并可点开查看返回给 AI 的内容；拒绝、失败与作废带上原因 */
function renderOutcomeRow(t, itemId, { onSent }) {
  const st = isExpiredProposal(t) ? "expired" : (t.status || (t.proposal && t.proposal.outcome) || "done");
  const [icName, label0] = OUTCOME_ROW[st] || ["info", st];
  // 暂存（S）直接执行并记录，不经过确认，写「已暂存」而不是「已允许」
  const label = t.level === "S" && (st === "done" || st === "confirmed") ? "已暂存" : label0;
  const p = t.proposal || {};
  let extra = "";
  if (st === "rejected" && p.reason) extra = `（理由：${p.reason}）`;
  else if ((st === "failed" || st === "error") && (t.error || p.error)) extra = `：${t.error || p.error}`;
  else if ((p.error || p.reason) && st !== "confirmed" && st !== "done") extra = `（${p.error || p.reason}）`;
  const settled = t.status !== "pending"; // 自己过期、还没收尾的，没有返回给 AI 的内容可看
  return h(settled ? "button" : "div", {
    type: settled ? "button" : undefined,
    class: `as-tr as-oc ${st}`,
    "data-t": t.id,
    "data-pid": p.id || undefined,
    onclick: settled ? () => onSent(itemId, t.id) : undefined,
  },
    h("span", { html: icon(icName) }).firstElementChild,
    h("span", { class: "as-trn", text: t.title || p.title || t.name }),
    h("span", { class: "as-trs", text: label + extra }),
  );
}

/** 正在跑的：单独一行「正在…」 */
function renderRunningRow(t) {
  return h("div", { class: "as-tr running", "data-t": t.id },
    h("span", { html: icon("spinner", "as-spin") }).firstElementChild,
    h("span", { class: "as-trn", text: `正在${t.title || t.name}…` }),
  );
}

/** 失败或跳过的 R 级查询：单独一行写结论，不并进去 */
function renderFailedRow(t) {
  const bad = t.status === "error";
  return h("div", { class: `as-tr as-oc ${bad ? "error" : "skipped"}`, "data-t": t.id },
    h("span", { html: icon(bad ? "warn" : "info") }).firstElementChild,
    h("span", { class: "as-trn", text: t.title || t.name }),
    h("span", { class: "as-trs" + (bad ? " as-terr" : ""), text: t.error || (bad ? "执行失败" : "未执行") }),
  );
}

/** 连续的已完成 R 级查询合成一行，点开逐条列「标题 对象」，每条可打开发给 AI 的内容 */
function renderRGroup(batch, itemId, { onSent }) {
  const wrap = h("div", { class: "as-rg", "data-rg": batch[0].id });
  const ul = h("ul", { class: "as-rgl", hidden: true });
  for (const t of batch) {
    const target = toolTarget(t);
    ul.appendChild(h("li", null,
      h("button", {
        type: "button",
        class: "as-rgi",
        "data-t": t.id,
        onclick: () => onSent(itemId, t.id),
      },
        h("span", { class: "as-rgn", text: t.title || t.name }),
        target ? h("b", { text: target }) : null,
      ),
    ));
  }
  const btn = h("button", {
    type: "button",
    class: "as-rgh",
    "aria-expanded": "false",
    onclick: () => setGroupOpen(wrap, ul.hidden),
  },
    h("span", { html: icon("chevronRight", "as-chev") }).firstElementChild,
    h("span", { text: `已查看 ${batch.length} 项` }),
  );
  wrap.append(btn, ul);
  return wrap;
}

function setGroupOpen(wrap, open) {
  const btn = wrap.querySelector(":scope > .as-rgh");
  const ul = wrap.querySelector(":scope > .as-rgl");
  if (ul) ul.hidden = !open;
  if (btn) btn.setAttribute("aria-expanded", String(open));
  wrap.classList.toggle("is-open", open);
}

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

/** 读取本机文件处理完以后在对话里留下的一行（等确认时在底部确认框里） */
function renderReadRow(t, itemId, { onSent }) {
  const p = t.proposal || {};
  const [icName, lead, st] = READ_ROW[t.status] || READ_ROW.canceled;
  const ok = t.status === "once" || t.status === "always" || t.status === "auto";
  const tipParts = [p.path || ""];
  if (t.status === "auto") tipParts.push("已在「设置 → AI → 用量与权限」中设为总是允许读取本机其他文件");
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
      h("a", { class: "as-lk", href: "#/settings/ai/usage", text: "可在「设置 → AI → 用量与权限」更改" }),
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

// 仅按固定页面编号拼内部地址。说明、参数里的路径和网址都不能成为跳转目标。
const guidePages = new Set([
  "new", "import.modpack", "import.map", "import.transfer", "import.adopt",
  "settings.tunnels", "settings.download", "settings.java", "settings.storage",
  "settings.ai", "settings.ai.tools", "settings.ai.usage",
  "settings.remote", "settings.cloud", "settings.appearance", "settings.about",
  "instance.console", "instance.players", "instance.net", "instance.world.backups", "instance.world.map",
  "instance.addons", "instance.tasks", "instance.files", "instance.settings.common", "instance.settings.jvm",
  "instance.settings.raw", "instance.settings.proxy", "instance.ext.gameai", "instance.ext.companion", "instance.ext.music",
]);

function guideHref({ target, inst }) {
  if (target === "home") return inst ? "" : "#/";
  if (!guidePages.has(target)) return "";
  if (!target.startsWith("instance.")) return inst ? "" : "#/" + target.replaceAll(".", "/");
  if (typeof inst !== "string" || !inst || inst.trim() !== inst || inst === "." || inst === ".." || /[\\/:#?%\p{Cc}]/u.test(inst)) return "";
  return `#/inst/${encodeURIComponent(inst)}/${target.slice("instance.".length).replaceAll(".", "/")}`;
}

/** 引导卡留在对话里（它不是确认，用户要边看边做） */
function renderGuideCard(t, sessionId, onDecideGuide) {
  const p = t.proposal;
  // 核对过的入口在这个窗口里没有时，不给「前往」和「已完成」，步骤换成原因
  const missing = entryMissing(p.guide?.entry);
  const g = { ...p.guide, ...(missing ? { target: "" } : null) };
  const pending = t.status === "pending" && !p.outcome;
  const card = h("div", { class: "as-cd" + (pending ? " is-pending" : ""), "data-pid": p.id },
    h("div", { class: "as-cdh" },
      h("span", { class: "as-cdi", html: icon("info") }),
      h("span", { class: "as-cdt", text: "需要手动操作" }),
    ),
    h("div", { class: "as-cds", text: g.label || "页面不可用" }),
    h("div", { class: "as-cds", text: missing || stepsText(g) }),
  );
  if (!pending) {
    const text = t.status === "done" ? "已反馈完成，尚未核实" : t.status === "skipped" ? "已跳过" : "引导已取消";
    card.appendChild(h("div", { class: "as-out", text }));
    return card;
  }
  const href = guideHref(g);
  // 目标页可能在这个客户端、这台服务器上没有：显示时和点击时各判断一次。卡片会留很久，服务器、核心和权限都可能变过。
  // 页面自己遇到没有的标签会转到别处，所以不能先跳过去再说
  const why = h("div", { class: "as-out", role: "status", hidden: true });
  let passed = false; // 核对过，放行接着的这一次点击
  const link = href ? h("a", {
    class: "k-btn", href, text: "前往",
    onclick: async e => {
      if (passed || e.ctrlKey || e.metaKey || e.shiftKey || e.altKey) return; // 核对过的照普通链接走；另开一页的，由浏览器处理
      e.preventDefault();
      e.stopPropagation(); // 抽屉一见链接被点就可能收起（shell/assistant.js），打不开时原因要留在眼前
      await recheck();
      if (!card.isConnected || link.hidden) return;
      passed = true;
      link.click();
      passed = false;
    },
  }) : null;
  const check = () => {
    const text = href ? guideBlocked(g.target, g.inst) : "";
    why.textContent = text;
    why.hidden = !text;
    if (link) link.hidden = done.hidden = !!text;
    return !text;
  };
  const recheck = () => Promise.allSettled([appInfo.refresh(), servers.refresh()]).then(check);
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
  card.append(why, h("div", { class: "as-cf" },
    h("div", { class: "as-acts as-rf" }, skip, link, href ? done : null),
  ));
  // 共用数据可能还没跟上（没取过，或者服务器刚建好）：取一次新的再定
  if (!check() || (g.inst && !servers.value)) recheck();
  return card;
}

/** 一条助手回复里所有工具的对话渲染（等确认的排除在外，进底部确认框） */
function renderTools(tools, itemId, handlers) {
  const frag = document.createDocumentFragment();
  const { session, onSent, onDecideGuide } = handlers;
  for (let i = 0; i < tools.length; i++) {
    const t = tools[i];
    if (isDockPending(t)) continue;
    if (t.proposal && t.proposal.kind === "guide") frag.appendChild(renderGuideCard(t, session.id, onDecideGuide));
    else if (t.proposal && t.proposal.kind === "read") frag.appendChild(renderReadRow(t, itemId, { onSent }));
    else if (t.status === "running") frag.appendChild(renderRunningRow(t)); // 暂存类直接执行，同样会有「正在」
    else if (isDoneR(t)) {
      const batch = [t];
      while (i + 1 < tools.length && isDoneR(tools[i + 1])) batch.push(tools[++i]);
      frag.appendChild(renderRGroup(batch, itemId, { onSent }));
    } else if (!t.proposal && t.level === "R" && (t.status === "error" || t.status === "skipped")) {
      frag.appendChild(renderFailedRow(t));
    } else {
      frag.appendChild(renderOutcomeRow(t, itemId, { onSent }));
    }
  }
  return frag;
}

/** 工具形状签名：只有它变了才重画工具区（流式正文不触发，展开状态靠 key 恢复） */
function toolsSig(tools) {
  return tools.map(t => [t.id, isExpiredProposal(t) ? "expired" : t.status, (t.proposal && t.proposal.outcome) || "", (t.proposal && t.proposal.reason) || "", (t.proposal && t.proposal.error) || t.error || ""].join(":")).join("|");
}

/** 增量同步一条助手回复（思考、正文、工具行、状态行）。用量行不再画在这条下面。 */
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

  // 3. 工具行（等确认的进底部确认框，这里只画留在对话里的）
  let tls = el.querySelector(":scope > .as-tls");
  const tools = it.tools || [];
  const drawable = tools.some(t => !isDockPending(t));
  if (drawable) {
    if (!tls) {
      tls = h("div", { class: "as-tls" });
      const anchor = md || thk;
      if (anchor) anchor.after(tls);
      else el.prepend(tls);
    }
    const sig = toolsSig(tools);
    if (tls._sig !== sig) {
      // 重画前记下展开着的组和行的 key，重画后按 key 恢复（流式更新不能把展开的折回）
      const openKeys = new Set();
      tls.querySelectorAll(".as-rg.is-open").forEach(n => openKeys.add("g:" + n.dataset.rg));
      tls.querySelectorAll(".as-tr.is-open[data-t]").forEach(n => openKeys.add("t:" + n.dataset.t));
      const frag = renderTools(tools, it.id, handlers);
      tls.replaceChildren(frag);
      tls.querySelectorAll(".as-rg").forEach(n => { if (openKeys.has("g:" + n.dataset.rg)) setGroupOpen(n, true); });
      tls.querySelectorAll(".as-tr.is-open[data-t], .as-tr[data-t]").forEach(n => {
        if (!openKeys.has("t:" + n.dataset.t)) return;
        n.classList.add("is-open");
        n.querySelector(":scope > .as-trh")?.setAttribute("aria-expanded", "true");
      });
      tls._sig = sig;
    }
  } else if (tls) {
    tls.remove();
    tls = null;
  }

  // 4. 尾部状态（正在回复/调用工具、回复已中断）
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

  for (const c of ["as-ty", "as-pt"]) {
    const n = el.querySelector(`:scope > .${c}`);
    if (n && n !== el.lastElementChild) el.appendChild(n);
  }
}

/** 建一条消息的节点（用户、提示、助手）。handlers 见 syncAsstItem。 */
export function renderItemNode(it, handlers) {
  if (it.kind === "user") {
    return renderUserItem(it, { onSent: handlers.onSent, onReuse: handlers.onReuse });
  }
  if (it.kind === "notice") return renderNoticeItem(it);
  const el = h("div", { class: "as-a", "data-item": it.id });
  syncAsstItem(el, it, handlers);
  return el;
}
