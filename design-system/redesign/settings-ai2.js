// 全局设置 →「AI（可选）」拆成三个子页的草图（2026-12-22 第二稿）。样式在 settings-ai2.css，开关、分段沿用 settings-ai.css，连接弹窗在 ai-connect.js。
// 打开：settings.html?sec=ai&ai2=1（不带 ai2=1 还是原来那一页）。说明见 docs/计划/2026-12-22-AI设置两页-草图说明.md。
//
// 第一稿把所有参数摊成一张表单，作者说这类板块各家 AI 工具都有现成的，精简一下搬过来就好。这一稿照搬 cc-switch 和 opencode：
//   · 服务商（sub=svc）：cc-switch 的供应商列表。一家一行，标出「使用中」，别的点「使用」就切过去；右上角「连接服务商」走三步弹窗。更换模型、更换 Key、测试、移除收进 ⋯。
//     选模型、思考深度不在这里，跟着 opencode 放进 AI 助手的输入框。
//   · 外部 AI 工具（sub=mcp）：第一稿的那一页，没有改。
//   · 用量与权限（sub=pref）：每日上限、单价、助手的三项设置。
// 要改后端的：现在只存得下一家服务商和一个 Key，换一家旧 Key 就清掉；照这一稿做，要能同时存几家、各存各的 Key。
// 示例数据：连接了哪几家、花费、用量、会话数，MCP 的次数和记录，都是草图编的。
//
// 草图专用参数：p=none 看一家都没连；mcp=off|wait|port|token、pend=0 看外部 AI 工具的几种状态。
(() => {
  window.SETTINGS_SECS = window.SETTINGS_SECS || {};
  const Q = new URLSearchParams(location.search);
  const esc = s => String(s).replace(/[&<>"]/g, c => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" })[c]);
  const rise = (el, i = 0) => el.animate([{ opacity: 0, transform: "translateY(5px)" }, { opacity: 1, transform: "none" }], { duration: 220, delay: i * 22, easing: "cubic-bezier(.2, .7, .2, 1)", fill: "backwards" });
  const T = t => (t ? ` title="${esc(t)}"` : "");
  let C = null, V = null;
  const st = () => V || (V = {
    quota: { assistant: 5, game: 0, buddy: 0 }, used: { assistant: 1.3, game: 0.42, buddy: 0 }, lan: true, read: "ask",
    warn: { port: "port", token: "token" }[Q.get("mcp")] || "", mcp: Q.get("mcp") !== "off", conn: Q.get("mcp") !== "wait", pend: Q.get("pend") === "0" || Q.get("mcp") ? 0 : 2,
  });
  if (Q.get("p") === "none") { AIC.S.list.length = 0; AIC.S.active = ""; }
  const swRow = (a, on, label, tip) => `<button type="button" class="sai-swr${on ? " on" : ""}" role="switch" aria-checked="${on}" data-a="${a}"><span class="sai-sw"></span><span${T(tip)}>${label}</span></button>`;
  const seg = (k, opts, v) => `<div class="sai-seg" data-seg="${k}" role="radiogroup"><span class="sai-sgl"></span>${opts.map(([id, l]) => `<button type="button" role="radio" data-v="${id}" class="${id === v ? "on" : ""}">${l}</button>`).join("")}</div>`;
  const paintSeg = (box, animate) => { const on = box.querySelector("button.on"), hl = box.querySelector(".sai-sgl"); if (!on) return; if (!animate) hl.style.transition = "none"; hl.style.width = on.offsetWidth + "px"; hl.style.transform = `translateX(${on.offsetLeft}px)`; if (!animate) { void hl.offsetWidth; hl.style.transition = ""; } };
  const ask = (ic, title, body, ok) => C.KIT.confirm({ ic, tone: "dgr", title, body, btns: [{ k: "cancel", label: "取消" }, { k: "ok", label: ok, tone: "dgr" }] }).then(k => k === "ok");

  // 小菜单
  let pop = null;
  function closePop() { if (!pop) return; const p = pop; pop = null; p._a.classList.remove("open"); p.classList.remove("enter"); p.classList.add("leave"); setTimeout(() => p.remove(), 90); }
  function menu(anchor, items, pick) {
    if (pop && pop._a === anchor) return closePop(); closePop();
    const m = pop = Object.assign(document.createElement("div"), { className: "sai-dm enter" }); m._a = anchor; anchor.classList.add("open");
    m.innerHTML = items.map(([v, l, ic, dgr]) => `<div class="sai-it${dgr ? " sa3-dg" : ""}" role="menuitem" data-v="${v}"><i data-ic="${ic}"></i><span class="sai-im">${l}</span></div>`).join(""); document.body.appendChild(m); C.KIT.hydrate(m);
    const b = anchor.getBoundingClientRect(); m.style.left = Math.round(b.right - m.offsetWidth) + "px"; m.style.top = Math.round(b.bottom + 4) + "px";
    m.addEventListener("click", e => { const it = e.target.closest(".sai-it"); if (it) { closePop(); pick(it.dataset.v); } });
  }
  document.addEventListener("click", e => { if (pop && !e.composedPath().some(n => n === pop || n === pop._a)) closePop(); });
  document.addEventListener("keydown", e => { if (e.key === "Escape") closePop(); });

  // =====================================================================================================
  // 服务商
  // =====================================================================================================
  const testing = new Map(); // 正在测试、刚测完的那几行：id → 字
  function rowHTML(x) {
    const p = AIC.prov(x.id), on = x.id === AIC.S.active, t = testing.get(x.id);
    return `<div class="sa3-c${on ? " on" : ""}" data-id="${x.id}">${AIC.logo(x.id, "l")}<span class="tx"><b>${esc(x.id === "custom" ? "自定义接口" : p.name)}</b><span>${esc(x.model)}${x.advice ? `<em title="该模型不支持工具调用，不能代为操作服务器">只能提供建议</em>` : ""}</span></span>
      <span class="rt">${t ? `<span class="ts">${t}</span>` : on && x.cost ? `<span class="ts" title="按单价估算，以服务商账单为准">今日约 ${x.cost}</span>` : ""}${on ? `<span class="us"><i></i>使用中</span>` : `<button type="button" class="sai-pill" data-a="use">使用</button>`}<button type="button" class="sai-hb" data-a="more" aria-label="更多" title="更多"><i data-ic="more"></i></button></span></div>`;
  }
  const svcList = () => AIC.S.list.length ? `<div class="sa3-l">${AIC.S.list.map(rowHTML).join("")}</div>`
    : `<div class="sa3-e"><span><i data-ic="sparkle"></i></span><b>尚未连接服务商</b><button type="button" class="sa3-go" data-a="add"><i data-ic="plus"></i>连接服务商</button></div>`;
  function svcHTML() {
    st(); return `<div class="sa2 one" id="sa3"><section class="sai-col sa3"><div class="sa3-h"><span class="sai-t">AI 服务商</span><span class="sai-hi" title="API Key 加密存储于本机。对话内容由本机直接发送至所选服务商。"><i data-ic="lock"></i></span><span class="sai-sp"></span>
      <button type="button" class="sa3-go" data-a="add"${AIC.S.list.length ? "" : " hidden"}><i data-ic="plus"></i>连接服务商</button></div><div id="sa3-b">${svcList()}</div></section></div>`;
  }
  function paintSvc() {
    const r = document.getElementById("sa3"); if (!r) return; const b = r.querySelector("#sa3-b"), h = svcList();
    if (b._h !== h) { const was = new Set([...b.querySelectorAll("[data-id]")].map(x => x.dataset.id)); b._h = h; b.innerHTML = h; C.KIT.hydrate(b); b.querySelectorAll("[data-id]").forEach(x => was.has(x.dataset.id) || rise(x)); } // 程序里只换变了的那一行
    r.querySelector(".sa3-h .sa3-go").hidden = !AIC.S.list.length; C.setAIOff?.(!AIC.S.list.length);
  }
  AIC.onChange(paintSvc);
  function svcMount(ctx) {
    C = ctx; const r = document.getElementById("sa3");
    r.addEventListener("click", e => {
      const b = e.target.closest("[data-a]"); if (!b) return; const id = b.closest("[data-id]")?.dataset.id, S = AIC.S;
      if (b.dataset.a === "add") return AIC.open();
      if (b.dataset.a === "use") { S.active = id; return paintSvc(); }
      if (b.dataset.a === "more") menu(b, [["model", "更换模型", "refresh"], ...(AIC.prov(id).noKey ? [] : [["key", "更换 API Key", "key"]]), ["test", "测试连接", "bolt"], ["del", "移除", "trash", 1]], async v => {
        if (v === "model" || v === "key") return AIC.open({ id, step: v });
        if (v === "test") { testing.set(id, "正在测试"); paintSvc(); setTimeout(() => { testing.set(id, "连接正常 · 820 ms"); paintSvc(); setTimeout(() => { testing.delete(id); paintSvc(); }, 3500); }, 900); return; }
        const p = AIC.prov(id); if (!(await ask("trash", `移除 ${esc(p.short)}？`, S.active === id && S.list.length > 1 ? "将清除该服务商的配置与 API Key，并切换至其他服务商。" : S.active === id ? "将清除该服务商的配置与 API Key，AI 功能随之停用。" : "将清除该服务商的配置与 API Key。", "移除"))) return;
        S.list = S.list.filter(x => x.id !== id); if (S.active === id) S.active = S.list[0]?.id || ""; paintSvc();
      });
    });
  }

  // =====================================================================================================
  // 用量与权限
  // =====================================================================================================
  const FEATS = [["assistant", "AI 助手", "底部导航中的「AI 助手」"], ["game", "游戏内 AI", "玩家在游戏聊天中向 AI 提问"], ["buddy", "AI 伙伴", "游戏内可对话、跟随的 AI 角色"]];
  const wan = n => (n >= 1 ? n + " 万" : Math.round(n * 10000).toLocaleString("en-US"));
  function prefHTML() {
    st(); return `<div class="sa2 one" id="sa4"><section class="sai-col sa2-m"><div class="sa2-sh" style="margin-top:-6px"><span>用量</span></div>
        <div class="sa2-cost"><span>今日约</span><b title="按单价估算，以服务商账单为准">¥0.42</b><span>本月约 ¥8.16</span></div>
        ${FEATS.map(([id, n, t]) => `<div class="sa2-q" data-q="${id}"><div class="ln"><span${T(t)}>${n}</span><span class="us"></span><span class="lim"><span title="每日上限，点击修改"></span></span></div><div class="bar"><i></i></div></div>`).join("")}
        <div class="sa2-kv" style="margin-top:8px"><span title="每百万 token，按公开价格估算，可自填">单价</span><span class="v">输入 $0.30 · 输出 $1.20</span><button type="button" class="sai-hb" aria-label="自填单价" title="自填单价"><i data-ic="pencil"></i></button></div></section>
      <section class="sai-col sa2-r"><div class="sa2-sec"><div class="sa2-sh"><span>AI 助手</span></div>
        ${swRow("lan", V.lan, "局域网可用 AI 助手", "允许局域网登录的设备（如手机）使用 AI 助手")}
        <div class="sai-f sai-rd"><div class="sai-lb"><span title="仅限本机的 AI 助手；局域网设备和外部 AI 工具不能读取。存放密钥与密码的文件始终不可读取">读取本机其他文件</span></div>${seg("rd", [["ask", "每次询问"], ["always", "总是允许"], ["never", "不允许"]], V.read)}</div>
        <div class="sa2-kv"><span>会话记录</span><span class="v">12 个会话</span><button type="button" class="sai-pill dgr" data-a="sess">清空</button></div></div></section></div>`;
  }
  function paintPref() {
    const r = document.getElementById("sa4"); if (!r) return;
    for (const [id] of FEATS) {
      const q = r.querySelector(`[data-q="${id}"]`), lim = V.quota[id], u = V.used[id], l = q.querySelector(".lim > span"), f = lim ? Math.min(1, u / lim) : 0, bar = q.querySelector(".bar");
      q.querySelector(".us").textContent = `${wan(u)} /`; if (!l.querySelector("input")) l.textContent = lim ? `${lim} 万` : "不限";
      bar.firstElementChild.style.transform = `scaleX(${f})`; bar.classList.toggle("full", f >= 1); bar.style.visibility = lim ? "" : "hidden";
      C.KIT.numEdit(l, { get: () => V.quota[id], set: x => { V.quota[id] = x; paintPref(); }, min: 0, text: x => (x ? String(x) : ""), parse: s => (s === "" || s === "不限" ? 0 : /^\d+(\.\d+)?$/.test(s) ? +s : NaN), hint: "请输入每日上限（万 token），留空为不限", label: "每日上限" });
    }
  }
  function prefMount(ctx) {
    C = ctx; const r = document.getElementById("sa4"); r.classList.add("still"); paintPref(); void r.offsetWidth; r.classList.remove("still"); r.querySelectorAll(".sai-seg").forEach(s => paintSeg(s, false));
    r.addEventListener("click", async e => {
      const sb = e.target.closest(".sai-seg button");
      if (sb && !sb.classList.contains("on")) { if (sb.dataset.v === "always" && !(await ask("lock", "总是允许 AI 读取本机文件？", "以后 AI 读取本机文件不再询问（存放密钥与密码的文件除外）。", "总是允许"))) return; V.read = sb.dataset.v; const box = sb.parentElement; box.querySelectorAll("button").forEach(b => b.classList.toggle("on", b === sb)); return paintSeg(box, true); }
      const b = e.target.closest("[data-a]"); if (!b || b.disabled) return;
      if (b.dataset.a === "lan") { V.lan = !V.lan; b.classList.toggle("on", V.lan); b.setAttribute("aria-checked", V.lan); }
      if (b.dataset.a === "sess" && (await ask("trash", "清空全部会话？", "将删除本机保存的全部 AI 助手会话记录，删除后无法恢复。", "清空"))) { b.disabled = true; b.previousElementSibling.textContent = "暂无会话"; }
    });
  }

  // =====================================================================================================
  // 外部 AI 工具（MCP）
  // =====================================================================================================
  // 每家工具一行。act：add 点了直接打开那个工具添加；cmd 复制一条命令；copy 复制配置（弹窗里写放到哪）。
  // 添加链接和命令一律走本机桥（MineDeck.exe -mcp，stdio）：几家官方文档给的例子都是这一种，令牌也不用写进链接；换端口、重置令牌都不受影响。
  // Cursor 2026-11-30 改名 Grok Build，安装链接仍是 cursor://。Cherry Studio 的链接只在它的源码里看到、文档没写，做之前每一家都要真机点一遍。
  const TOOLS = [
    { id: "claude", name: "Claude Desktop", ic: "monitor", act: "copy", mode: "stdio", last: "10:42", n: 12, where: "在「设置 → 开发者 → 编辑配置」中打开 claude_desktop_config.json，将 minedeck 合并至 mcpServers，保存后完全退出并重新打开。",
      text: `{\n  "mcpServers": {\n    "minedeck": {\n      "command": "D:\\\\Games\\\\MineDeck\\\\MineDeck.exe",\n      "args": ["-mcp"]\n    }\n  }\n}` },
    { id: "cherry", name: "Cherry Studio", ic: "globe", act: "add", mode: "HTTP", last: "09:15", n: 3 },
    { id: "cursor", name: "Grok Build（原 Cursor）", ic: "monitor", act: "add" },
    { id: "vscode", name: "VS Code", ic: "monitor", act: "add" },
    { id: "trae", name: "Trae", ic: "monitor", act: "add" },
    { id: "cc", name: "Claude Code", ic: "console", act: "cmd" },
    { id: "codex", name: "Codex", ic: "console", act: "cmd" },
    { id: "other", name: "其他工具", ic: "more", act: "copy", mode: "HTTP", last: "昨天", n: 1, who: "Zed", where: "支持 Streamable HTTP 的工具填写地址和请求头；仅支持 stdio 的工具填写命令和参数。",
      text: `地址：http://127.0.0.1:27333/mcp\n请求头：Authorization: Bearer ········\n\n命令：D:\\Games\\MineDeck\\MineDeck.exe\n参数：-mcp` },
  ];
  const ACT = { add: ["plus", "添加", "打开该工具并添加 MineDeck"], cmd: ["copy", "复制命令", "复制后在终端中运行一次"], copy: ["copy", "复制配置", "查看并复制配置"] };
  const PEND = [["修改服务器配置", "Cherry Studio · 生存服 · 朋友", "刚刚"], ["安装 3 个模组", "Claude Desktop · 机械动力整合包", "2 分钟前"]];
  const LOG = [["ok", "启动服务器", "Claude Desktop · 生存服 · 朋友", "10:42"], ["ok", "创建备份", "Claude Desktop · 生存服 · 朋友", "10:40"], ["no", "删除备份", "已拒绝 · Claude Desktop · 原版快照测试", "10:31"],
    ["bad", "安装模组", "下载失败 · Cherry Studio · 机械动力整合包", "09:15"], ["ok", "加入待装清单", "Cherry Studio · 机械动力整合包", "09:12"], ["ok", "修改定时任务", "Claude Desktop · 生存服 · 朋友", "昨天"], ["ok", "创建服务器", "Claude Desktop · 原版快照测试", "昨天"]];

  function mcpHTML() {
    st(); const conn = V.mcp && V.conn;
    return `<div class="sa2 one" id="sa2m">
      <section class="sai-col sa2-m">
        <div class="sai-hd"><span class="sai-t">外部 AI 工具</span><span class="sai-sp"></span>
          <span class="sai-hi" title="仅限本机的 AI 工具连接。查看类操作直接执行，其余操作需在 MineDeck 中确认后执行。"><i data-ic="shield"></i></span></div>
        ${swRow("mcp", V.mcp, "允许外部 AI 工具连接", "通过 MCP 接口连接；首次开启时自动生成访问令牌")}
        <div id="sa2-mb"${V.mcp ? "" : ` class="sa2-off" inert`}>
          <div class="sa2-mt">添加到</div>
          <div class="sa2-tl">${TOOLS.map(t => { const [ic, l, tip] = ACT[t.act], on = conn && t.last;
            return `<div class="sa2-tr"><i data-ic="${t.ic}"></i><span class="nm">${t.name}</span><span class="st"${on ? T(`${t.mode} · 本次启动以来调用 ${t.n} 次`) : ""}>${on ? `<i></i>${t.who ? t.who + " · " : ""}最近调用：${t.last}` : ""}</span><button type="button" class="sai-pill" data-m="${t.id}"${T(tip)}><i data-ic="${ic}"></i>${l}</button></div>`; }).join("")}</div>
        </div>
        <div class="sa2-lk${V.mcp ? "" : " sa2-off"}" id="sa2-lk"${V.mcp ? "" : " inert"}>
          <div class="sa2-kv"><span title="stdio 方式不受端口变化影响">接口地址</span>${V.warn === "port" ? `<span class="sai-kw" title="原端口被占用，本次启动已更换端口；通过 HTTP 连接的 AI 工具需更新地址"><i data-ic="warn"></i></span>` : ""}<span class="v mono">http://127.0.0.1:${V.warn === "port" ? 27334 : 27333}/mcp</span><button type="button" class="sai-hb" data-m="url" aria-label="复制接口地址" title="复制"><i data-ic="copy"></i></button></div>
          <div class="sa2-kv"><span>访问令牌</span><span class="v${V.warn === "token" ? " sa2-w" : " mono"}">${V.warn === "token" ? "无法解密，请重置" : "········"}</span><button type="button" class="sai-pill" data-m="token">重置令牌</button></div></div>
      </section>
      <section class="sai-col sa2-r">
        ${V.pend ? `<div class="sa2-sec" id="sa2-pd"><div class="sa2-sh"><span>待确认</span></div><div class="sa2-pd">${PEND.map(([a, b, t]) => `<button type="button" data-m="pend"><span><b>${a}</b><small>${b} · ${t}</small></span><i data-ic="chevronRight"></i></button>`).join("")}</div></div>` : ""}
        <div class="sa2-sec" style="flex:1;min-height:0;display:flex;flex-direction:column"><div class="sa2-sh"><span title="查看类操作不记录">最近操作</span></div>
          ${conn ? `<div class="sai-lw sa2-lg"><div class="list">${LOG.map(([c, a, b, t]) => `<div class="sa2-lr ${c}"><i></i><span><b>${a}</b><small>${b}</small></span><time>${t}</time></div>`).join("")}</div><div class="thumb"></div></div>`
            : `<div class="sa2-em">${V.mcp ? "尚无外部 AI 工具连接" : "未开启"}</div>`}</div>
      </section></div>`;
  }
  // 复制好、打开了：图标换成勾 1.2 秒（同规范第 5 节「反馈」）
  function done(b) { if (b._d) return; b._d = 1; const i = b.querySelector(".ico"), o = i.outerHTML; b.classList.add("done"); i.outerHTML = C.KIT.icon("check"); setTimeout(() => { b.classList.remove("done"); b.querySelector(".ico").outerHTML = o; b._d = 0; }, 1200); }
  function mcpMount(ctx) {
    C = ctx; const r = document.getElementById("sa2m"), lw = r.querySelector(".sa2-lg"); if (lw) ctx.thinBar(lw);
    r.addEventListener("click", async e => {
      if (e.target.closest('[data-a="mcp"]')) {
        V.mcp = !V.mcp; const cp = r.parentElement; cp.innerHTML = mcpHTML(); ctx.KIT.hydrate(cp); mcpMount(ctx); return; // 程序里只换变了的，不整块重画
      }
      const b = e.target.closest("[data-m]"); if (!b) return; const t = TOOLS.find(x => x.id === b.dataset.m);
      if (b.dataset.m === "pend") { ctx.go("assistant.html?st=mcp"); return; }
      if (b.dataset.m === "token") { if ((await ctx.KIT.confirm({ ic: "key", tone: "dgr", title: "重置访问令牌？", body: "旧令牌立即失效，通过 HTTP 连接的 AI 工具需更新令牌；stdio 方式不受影响。", btns: [{ k: "cancel", label: "取消" }, { k: "ok", label: "重置", tone: "dgr" }] })) === "ok") b.textContent = "已重置"; return; }
      if (t?.act === "copy") { const k = await ctx.KIT.confirm({ ic: t.ic, title: t.name, w: 520, body: `${esc(t.where)}<pre class="sai-pre">${esc(t.text)}</pre>`, btns: [{ k: "cancel", label: "关闭" }, { k: "ok", label: "复制配置", tone: "acc" }] }); if (k === "ok") done(b); return; }
      done(b);
    });
  }
  window.SETTINGS_SECS["ai/mcp"] = { html: mcpHTML, mount: mcpMount };

  window.SETTINGS_SECS["ai/svc"] = { html: svcHTML, mount: svcMount };
  window.SETTINGS_SECS["ai/pref"] = { html: prefHTML, mount: prefMount };
  window.AI2_CNT = () => { st(); return V.pend ? `<span class="cnt" title="${V.pend} 项操作待确认">${V.pend}</span>` : ""; };
  window.AI2_SK = (sub, link, q) => `<i></i><b>状态</b>` + (sub === "mcp"
    ? [[null, "已连接"], ["wait", "未连过"], ["off", "关着"], ["port", "端口更换"], ["token", "令牌失效"]].map(([v, l]) => link("mcp", v, l, (q.get("mcp") || null) === v)).join("") + link("pend", q.get("pend") === "0" ? null : "0", "无待确认", q.get("pend") === "0")
    : [[null, "已连接三家"], ["none", "一家都没连"]].map(([v, l]) => link("p", v, l, (q.get("p") || null) === v)).join(""));
})();
