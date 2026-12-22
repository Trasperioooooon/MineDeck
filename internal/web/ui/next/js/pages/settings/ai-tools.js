// 设置 → AI → 外部 AI 工具（#/settings/ai/tools）。
// 左栏：开关 +「添加到」清单（每行一个工具，键的动作由 snippets[].kind 决定：link 调 POST /api/mcp/open、
// command 直接复制、config 打开配置预览弹窗）+ 接口地址与访问令牌；右栏：待确认（外部 AI 提的）与最近操作，
// 两样都每 5 秒取一次，数据没变不重画，离开页面就停（ctx.poll）。

import { isLeft } from "../../core/api.js";
import { appInfo } from "../../core/data.js";
import { h } from "../../core/dom.js";
import { env } from "../../core/env.js";
import { confirm, openModal } from "../../kit/confirm.js";
import { copyText } from "../../kit/copy.js";
import { setHold, setIdle } from "../../kit/hold.js";
import { attachVScroll } from "../../kit/scroll.js";
import { createSwitch } from "../../kit/switch.js";
import { setTip } from "../../kit/tip.js";
import { toastErr } from "../../kit/toast.js";
import { errorState, skeletonRows } from "../../kit/states.js";
import { icon } from "../../lib/icons.js";
import {
  MCP_HEAD_TIP, MCP_LOCAL_ONLY, canManageOf, fmtAgo, makeIcon,
} from "./ai-shared.js";

const POLL_MS = 5000;
const DONE_MS = 1200; // 打开成功以后图标换成勾停留多久（MASTER 第 5 节「反馈」）

export function mount(ctx) {
  let alive = true;
  let canManage = true;
  let local = true;
  let mcp = null;       // GET /api/mcp
  let config = null;    // GET /api/mcp/config（仅本机取；局域网取不到，清单按连过的工具画）
  let configErr = null;
  let proposals = [];   // GET /api/ops/proposals 里外部 AI（MCP）提的
  let logs = [];        // GET /api/ops/log?src=mcp&limit=30
  let pendSig = "";
  let logSig = "";

  // ---- 骨架 ----
  const mcpSw = createSwitch({
    label: "允许外部 AI 工具连接",
    tip: "通过 MCP 接口连接；首次开启时自动生成访问令牌",
    onChange: next => ctx.run(() => toggleMcp(next)),
  });
  const head = h("div", { class: "sat-h" },
    h("span", { class: "sat-t", text: "外部 AI 工具" }),
    h("span", { class: "sat-sp" }),
    h("span", { class: "sat-hi", "data-tip": MCP_HEAD_TIP(), html: icon("shield") }),
  );
  const toolsEl = h("div", { class: "sat-tools" });
  const offWrap = h("div", { class: "sat-offwrap" },
    h("div", { class: "sat-mt", text: "添加到" }),
    toolsEl,
  );
  const urlText = h("span", { class: "sat-v sat-mono" });
  const urlWarn = h("span", { class: "sat-kw", hidden: true, html: icon("warn") });
  const urlCopyBtn = h("button", {
    type: "button", class: "k-btn-ico", "aria-label": "复制接口地址", "data-tip": "复制接口地址", html: icon("copy"),
    onclick: () => { if (mcp && mcp.url) copyText(mcp.url, { trigger: urlCopyBtn }); },
  });
  const urlRow = h("div", { class: "sat-kv" },
    h("span", { class: "sat-k", "data-tip": "stdio 方式不受端口变化影响", text: "接口地址" }),
    urlWarn,
    h("span", { class: "sat-sp" }),
    urlText,
    urlCopyBtn,
  );
  const tokenText = h("span", { class: "sat-v sat-mono sat-faint", text: "········" });
  const tokenBtn = h("button", { type: "button", class: "k-btn k-btn-chip", text: "重置令牌" });
  const tokenRow = h("div", { class: "sat-kv" },
    h("span", {
      class: "sat-k",
      "data-tip": "已生成并加密存储于本机，仅在复制配置时附带。若令牌泄露请立即重置；重置后需更新 HTTP 客户端配置，stdio 方式无需修改。",
      text: "访问令牌",
    }),
    h("span", { class: "sat-sp" }),
    tokenText,
    tokenBtn,
  );
  const linkBox = h("div", { class: "sat-lk" }, urlRow, tokenRow);
  const leftCol = h("section", { class: "sat-col sat-m", "aria-label": "外部 AI 工具" },
    head,
    h("div", { class: "sat-sw" }, mcpSw.el),
    offWrap,
    linkBox,
  );

  const pendBox = h("div", { class: "sat-sec", hidden: true },
    h("div", { class: "sat-sh", text: "待确认" }),
    h("div", { class: "sat-pend" }),
  );
  const logList = h("div", { class: "sat-loglist" });
  const logEmpty = h("div", { class: "sat-em", hidden: true });
  const logBox = h("div", { class: "sat-sec sat-sec-log" },
    h("div", { class: "sat-sh" }, h("span", { "data-tip": "查看类操作不记录", text: "最近操作" })),
    h("div", { class: "sat-logwrap" }, logList, logEmpty),
  );
  const rightCol = h("section", { class: "sat-col sat-r", "aria-label": "待确认与最近操作" }, pendBox, logBox);

  const root = h("div", { class: "sat" }, leftCol, rightCol);
  ctx.el.replaceChildren(root);
  const logScroll = attachVScroll(logList, { fade: true });
  const toolsScroll = attachVScroll(toolsEl, { fade: true });

  tokenBtn.addEventListener("click", () => ctx.run(resetToken));

  // ---- 数据 ----
  const canEdit = () => canManage && local && (!mcp || mcp.local !== false);

  function absorbMcp(v) {
    if (!v || typeof v !== "object") return;
    mcp = v;
    if (typeof v.local === "boolean") local = v.local && local;
    paintSwitch();
    paintLink();
    paintTools();
  }

  function paintSwitch() {
    const on = !!(mcp && mcp.enabled);
    mcpSw.setChecked(on, { silent: true });
    const edit = canEdit();
    mcpSw.setDisabled(!edit, edit ? "" : MCP_LOCAL_ONLY());
    mcpSw.setTip(on
      ? "已开启。写操作与危险操作需在 MineDeck 中确认后执行。"
      : "关闭时外部 AI 无法连接 MineDeck；开启时将自动生成访问令牌。");
    offWrap.classList.toggle("sat-off", !on);
    offWrap.inert = !on;
    linkBox.classList.toggle("sat-off", !on);
    linkBox.inert = !on;
  }

  function paintLink() {
    const m = mcp || {};
    urlText.textContent = m.url || "http://127.0.0.1:27333/mcp";
    const portChanged = !!m.portChanged;
    urlWarn.hidden = !portChanged;
    if (portChanged) setTip(urlWarn, "原端口被占用，本次启动已更换端口；通过 HTTP 连接的 AI 工具需更新地址");
    const broken = !!m.tokenBroken;
    tokenText.textContent = broken ? "无法解密，请重置" : "········";
    tokenText.classList.toggle("sat-warn", broken);
    tokenText.classList.toggle("sat-faint", !broken);
    if (!canEdit()) { setIdle(tokenBtn, false); setHold(tokenBtn, MCP_LOCAL_ONLY()); }
    else { setHold(tokenBtn, ""); setIdle(tokenBtn, false); setTip(tokenBtn, "重置后旧令牌立即失效"); }
  }

  // 清单：snippet 一行一个工具；连过的按 clients[].name 对到行上，对不上的写在「其他工具」
  function paintTools() {
    const on = !!(mcp && mcp.enabled);
    const snippets = config && Array.isArray(config.snippets) ? config.snippets : [];
    const clients = mcp && Array.isArray(mcp.clients) ? mcp.clients : [];
    const matched = new Set();
    const rows = [];
    for (const s of snippets) {
      const client = clients.find(c => c && c.name === s.name);
      if (client) matched.add(client);
      rows.push(toolRow(s, client));
    }
    const others = clients.filter(c => c && !matched.has(c));
    if (others.length) rows.push(otherRow(others, snippets));
    if (!rows.length) {
      toolsEl.replaceChildren(h("div", { class: "sat-em", text: configErr ? "配置清单读取失败" : on ? "尚无外部 AI 工具连接" : "未开启" }));
      toolsScroll.paint();
      return;
    }
    toolsEl.replaceChildren(...rows);
    toolsScroll.paint();
  }

  function toolRow(s, client) {
    const kind = s.kind || "config"; // 没有 kind 的按 config 处理
    const isStdio = s.transport === "stdio";
    const status = client
      ? h("span", { class: "sat-st", "data-tip": clientTip(client) },
        h("i"),
        h("span", { text: "最近调用：" + fmtAgo(client.last) }))
      : h("span", { class: "sat-st" });
    let actBtn = null;
    if (kind === "link") {
      actBtn = h("button", { type: "button", class: "k-btn k-btn-chip", "data-tip": "打开该工具并添加 MineDeck" },
        makeIcon("plus"), h("span", { text: "添加" }));
      actBtn.addEventListener("click", () => ctx.run(() => openTool(s, actBtn)));
    } else if (kind === "command") {
      actBtn = h("button", { type: "button", class: "k-btn k-btn-chip", "data-tip": "复制后在终端中运行一次" },
        makeIcon("copy"), h("span", { text: "复制命令" }));
      actBtn.addEventListener("click", () => {
        if (!canEdit()) return;
        copyText(s.text || "", { trigger: actBtn });
      });
    } else {
      actBtn = h("button", { type: "button", class: "k-btn k-btn-chip", "data-tip": "查看并复制配置" },
        makeIcon("copy"), h("span", { text: "复制配置" }));
      actBtn.addEventListener("click", () => ctx.run(() => previewConfig(s, actBtn)));
    }
    if (!canEdit()) setHold(actBtn, MCP_LOCAL_ONLY());
    return h("div", { class: "sat-tr" },
      makeIcon(isStdio ? "monitor" : "globe", "sat-tr-ico"),
      h("span", { class: "sat-nm", text: s.name }),
      status,
      actBtn,
    );
  }

  function otherRow(others, snippets) {
    const names = others.map(c => c.name || "外部 AI").join("、");
    const lasts = others.map(c => fmtAgo(c.last)).filter(Boolean);
    const status = h("span", { class: "sat-st", "data-tip": others.map(c => clientTip(c)).join("\n") },
      h("i"),
      h("span", { text: names + (lasts.length ? " · 最近调用：" + lasts[0] : "") }));
    const http = snippets.find(s => s.transport !== "stdio" && (s.kind || "config") === "config");
    let actBtn = null;
    if (http) {
      actBtn = h("button", { type: "button", class: "k-btn k-btn-chip", "data-tip": "查看并复制配置" },
        makeIcon("copy"), h("span", { text: "复制配置" }));
      actBtn.addEventListener("click", () => ctx.run(() => previewConfig(http, actBtn)));
      if (!canEdit()) setHold(actBtn, MCP_LOCAL_ONLY());
    }
    return h("div", { class: "sat-tr" },
      makeIcon("more", "sat-tr-ico"),
      h("span", { class: "sat-nm", text: "其他工具" }),
      status,
      actBtn,
    );
  }

  function clientTip(c) {
    const mode = c.transport === "stdio" ? "stdio" : "HTTP";
    return [c.name, mode, c.protocol ? "协议 " + c.protocol : "", c.calls ? "调用工具 " + c.calls + " 次" : "", fmtAgo(c.last)]
      .filter(Boolean).join(" · ");
  }

  // ---- 动作 ----
  async function toggleMcp(next) {
    if (!canEdit()) { mcpSw.setChecked(!!(mcp && mcp.enabled), { silent: true }); return; }
    try {
      const v = await ctx.api.put("/api/mcp", { enabled: next });
      if (!alive) return;
      absorbMcp(v);
      if (next && !config && local) await loadConfig();
    } catch (e) {
      mcpSw.setChecked(!!(mcp && mcp.enabled), { silent: true });
      if (!isLeft(e)) toastErr("切换 MCP 接口失败", e);
    }
  }

  async function openTool(s, btn) {
    if (!canEdit()) return;
    try {
      await ctx.api.post("/api/mcp/open", { id: s.id });
      if (!alive) return;
      flashDone(btn);
    } catch (e) {
      if (!isLeft(e)) toastErr("打开失败", e);
    }
  }

  // 配置预览弹窗：令牌显示为占位，点「复制配置」才拿到完整的（同原来的做法）
  async function previewConfig(s, trigger) {
    if (!canEdit()) return;
    let cfg = config;
    if (!cfg) { await loadConfig(); cfg = config; }
    if (!cfg) return;
    const text = s.text || "";
    const shown = cfg.token ? text.replaceAll(cfg.token, "<令牌，复制时自动带上>") : text;
    const pre = h("pre", { class: "sat-pre", text: shown });
    openModal({
      title: s.name + "配置",
      body: s.where || "",
      extra: pre,
      width: 520,
      buttons: [
        { key: "close", label: "关闭" },
        {
          key: "copy",
          label: "复制配置",
          tone: "primary",
          onClick: async () => {
            await copyText(text, { trigger });
            return true;
          },
        },
      ],
      cancelValue: "close",
    });
  }

  async function resetToken() {
    if (!canEdit()) return;
    const ans = await confirm({
      icon: "key",
      danger: true,
      title: "重置 MCP 访问令牌？",
      body: "重置后旧令牌立即失效。通过 HTTP 连接的 AI 工具（Cherry Studio、Cursor、VS Code 等）需更新为新令牌；stdio 方式（Claude Desktop）无需修改。",
      okText: "重置",
    });
    if (ans !== "ok" || !alive) return;
    try {
      const v = await ctx.api.post("/api/mcp/token", {});
      if (!alive) return;
      absorbMcp(v);
      config = null; // 令牌换了，配置片段里的令牌也跟着换，下次打开重新取
    } catch (e) {
      if (!isLeft(e)) toastErr("重置 MCP 令牌失败", e);
    }
  }

  // 图标换成勾停一下（打开成功的反馈）
  function flashDone(btn) {
    const ico = btn.querySelector(".ico");
    if (!ico || btn.dataset.done) return;
    btn.dataset.done = "1";
    const old = ico.outerHTML;
    ico.outerHTML = icon("check");
    setTimeout(() => {
      if (!alive) return;
      const cur = btn.querySelector(".ico");
      if (cur) cur.outerHTML = old;
      delete btn.dataset.done;
    }, DONE_MS);
  }

  // ---- 待确认与最近操作（每 5 秒取一次，没变不重画）----
  function paintPend() {
    const list = proposals;
    const sig = JSON.stringify(list.map(p => [p.id, p.title, p.op, p.actor, p.created]));
    if (sig === pendSig) return;
    pendSig = sig;
    pendBox.hidden = !list.length;
    const box = pendBox.querySelector(".sat-pend");
    box.replaceChildren(...list.map(p => h("button", {
      type: "button",
      onclick: () => {
        // 打开 AI 助手抽屉，在那张确认卡片上处理（外壳提供，页面不直接引用 shell/）
        if (ctx.shell && typeof ctx.shell.openAssistant === "function") ctx.shell.openAssistant({ view: "chat" });
      },
    },
      h("span", { class: "sat-pend-tx" },
        h("b", { text: p.title || p.op || "外部 AI 请求操作" }),
        h("small", { text: [p.actor || "外部 AI", p.caller && p.caller.inst, fmtAgo(p.created)].filter(Boolean).join(" · ") }),
      ),
      makeIcon("chevronRight", "sat-pend-ico"),
    )));
  }

  function paintLog() {
    const list = logs;
    const sig = JSON.stringify(list.map(r => [r.t, r.op, r.title, r.ok]));
    if (sig === logSig) return;
    logSig = sig;
    const on = !!(mcp && mcp.enabled);
    logEmpty.hidden = list.length > 0;
    if (!list.length) {
      logEmpty.textContent = on ? "尚无外部 AI 工具连接" : "未开启";
      logList.replaceChildren();
      return;
    }
    logList.replaceChildren(...list.map(r => h("div", { class: "sat-lr" + (r.ok ? "" : " bad") },
      h("i"),
      h("span", { class: "sat-lr-tx" },
        h("b", { text: r.title || r.op || "操作" }),
        h("small", { text: [r.actor, r.inst].filter(Boolean).join(" · ") }),
      ),
      h("time", { text: fmtAgo(r.t) }),
    )));
    logScroll.paint();
  }

  async function pollPend() {
    try {
      const v = await ctx.api.get("/api/ops/proposals");
      if (!alive) return;
      // 只要外部 AI（MCP）提的；助手自己会话里的提案不在这页列
      proposals = (Array.isArray(v) ? v : []).filter(p => p && p.caller && p.caller.src === "mcp");
      paintPend();
    } catch (e) {
      if (!isLeft(e)) throw e;
    }
  }

  async function pollLog() {
    try {
      const v = await ctx.api.get("/api/ops/log?src=mcp&limit=30");
      if (!alive) return;
      // event 为 propose 的不列
      logs = (Array.isArray(v) ? v : []).filter(r => r && r.event !== "propose");
      paintLog();
    } catch (e) {
      if (!isLeft(e)) throw e;
    }
  }

  async function loadConfig() {
    if (!local) return;
    try {
      const v = await ctx.api.get("/api/mcp/config");
      if (!alive) return;
      config = v;
      configErr = null;
      paintTools();
    } catch (e) {
      if (!alive || isLeft(e)) return;
      configErr = e;
      paintTools();
    }
  }

  // ---- 首次载入 ----
  paintSwitch();
  paintLink();
  toolsEl.replaceChildren(skeletonRows({ count: 4 }));
  ctx.run(async () => {
    await appInfo.load().catch(() => {});
    canManage = canManageOf(null);
    local = env.isLocal;
    try {
      const all = await Promise.all([
        ctx.api.get("/api/mcp"),
        ctx.api.get("/api/ai/settings").catch(() => null),
      ]);
      if (!alive) return;
      const mcpV = all[0], aiV = all[1];
      if (aiV) canManage = canManageOf(aiV);
      absorbMcp(mcpV);
      if (mcpV && mcpV.enabled && local) await loadConfig();
      else paintTools();
      await Promise.all([pollPend(), pollLog()]);
    } catch (e) {
      if (!alive || isLeft(e)) return;
      toolsEl.replaceChildren(errorState("读取外部 AI 工具设置失败", e, { onRetry: () => ctx.run(reload) }));
    }
  });
  // 两样都每 5 秒取一次；离开页面路由统一收掉
  ctx.poll(() => pollPend(), POLL_MS);
  ctx.poll(() => pollLog(), POLL_MS);

  async function reload() {
    toolsEl.replaceChildren(skeletonRows({ count: 4 }));
    try {
      const mcpV = await ctx.api.get("/api/mcp");
      if (!alive) return;
      absorbMcp(mcpV);
      if (mcpV && mcpV.enabled && local) await loadConfig();
      else paintTools();
    } catch (e) {
      if (!alive || isLeft(e)) return;
      toolsEl.replaceChildren(errorState("读取外部 AI 工具设置失败", e, { onRetry: () => ctx.run(reload) }));
    }
  }

  return {
    unmount() {
      alive = false;
      logScroll.destroy();
      toolsScroll.destroy();
    },
  };
}
