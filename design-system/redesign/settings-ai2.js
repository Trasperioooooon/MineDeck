// 全局设置 →「AI（可选）」拆成两个子页的草图（2026-12-22，主会话画的第一稿，AI 底座第二期）。样式在 settings-ai2.css，字段和弹窗沿用 settings-ai.css。
// 打开：settings.html?sec=ai&ai2=1（不带 ai2=1 还是原来那一页）。方案见 docs/计划/2026-12-19-AI底座评估和重设计-方案.md 第三节第二块。
//
// 为什么拆：原来一页里挤着服务商表单、每日额度、费用、助手、MCP 五样，MCP 在右栏最底下要滚才看得到；用预设的人一直看着四个灰掉的高级格子；
// 「这个模型能不能管服务器」要点一次测试才在一行小字里说。拆开以后两页都不用滚。
//
//   · AI 服务商（sub=svc）：左边还是服务商表单和保存条。四个高级格子（协议、鉴权、思考回传、思考深度）只在「自定义」时出来，用预设时写成一行字；
//     栏底固定一块「模型能力」：对话、管理服务器、查看图片三格，各写一个结论，右上角「测试连接」。换服务商时这一块不动。
//     右边是今天和本月的花费、三个功能的已用 / 上限（上限点了就地改，改完即存）、单价，下面是 AI 助手的三项设置。
//   · 外部 AI 工具（sub=mcp）：左边开关和各家 AI 工具，每家一行，右边那颗键是这一家最省事的接法；下面是接口地址和访问令牌。
//     右边是等确认的操作和外部 AI 最近做过的事（操作记录里 src=mcp 的那些）。
//
// 数据来源（程序里已经有的）：能力结论 provider.toolCapability（multi / single / none / 没测过）；图片看公开模型数据的 supports_vision；
//   花费 today / month 的 cost，用量 tokens，上限 quota；工具清单 mcp.clients（name、transport、calls、last）；待确认 mcp.pending 和提案流；最近操作 GET /api/ops/log?src=mcp。
// 要新加的（作者点头以后才写程序）：模型列表里每个模型的工具能力（现在用的 LiteLLM 数据里有 supports_function_calling，没有读）；各工具的添加链接和命令。
// 示例数据：用量、花费、自填单价、延迟、公开价格的更新日期和条数，MCP 的次数和记录，都是草图编的。模型列表里的能力和单价是 LiteLLM 2026-12-22 那份里的真实值。
//
// 草图专用参数：p=claude|mimo|ollama|custom|none 等看别的服务商（编号同 presets.go）；cap=single|none|unknown|fail 看能力的几种结论；mcp=off|wait|port|token 看关着、开着还没连过、端口被占用换过、令牌解不开；pend=0 看没有待确认。
(() => {
  window.SETTINGS_SECS = window.SETTINGS_SECS || {};
  const Q = new URLSearchParams(location.search);
  const EASE_IN = "cubic-bezier(.4, 0, 1, 1)", EASE_OUT = "cubic-bezier(.2, .7, .2, 1)", SLIDE = "cubic-bezier(.3, .7, .2, 1)";
  const esc = s => String(s).replace(/[&<>"]/g, c => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" })[c]);
  const rise = (el, i = 0) => el.animate([{ opacity: 0, transform: "translateY(5px)" }, { opacity: 1, transform: "none" }], { duration: 220, delay: i * 22, easing: EASE_OUT, fill: "backwards" });
  const T = t => (t ? ` title="${esc(t)}"` : "");
  let C = null;

  // ---- 服务商（名字、地址、建议模型照 internal/ai/presets.go） ----
  // 能力和单价取自 LiteLLM 公开数据（2026-12-22 的那份）：1 有、0 没有、null 数据里没写；本机模型和数据里没有的一律写「未知」，不猜
  const M = (id, tools, img, price) => ({ id, tools, img, price });
  const MODELS = {
    deepseek: [M("deepseek-v4-flash", 1, 1, "$0.30 / $1.20"), M("deepseek-v4-pro", 1, 0, "$1.32 / $3.96")],
    qwen: [M("qwen-plus", 1, null, "")],
    mimo: [M("mimo-v2.6-pro", 1, 1, "$0.44 / $0.87"), M("mimo-v2.6-flash", 1, 1, "$0.14 / $0.28"), M("mimo-v2.6-pro-ultraspeed", null, null, "")],
    ollama: [M("qwen3:8b", null, null, "本机"), M("gemma3:4b", null, null, "本机")],
    claude: [M("claude-fable-5-2", 1, 1, "$8.00 / $40.00"), M("claude-opus-5-6", 1, 1, "$4.00 / $20.00"), M("claude-opus-5-5", 1, 1, "$4.00 / $20.00"), M("claude-sonnet-5-6", 1, 1, "$2.00 / $10.00"), M("claude-haiku-5-5", 1, 1, "$0.10 / $0.50")],
  };
  // 服务商的名字、地址、说明、可选地址、Key 前缀都读原草图那一份（settings-ai.js 的 PRESETS，照 presets.go 抄的），这里只补模型
  const PRE = window.SAI_PRESETS.map(p => ({ ...p, proto: p.proto || "openai", model: p.model || "", models: MODELS[p.id] || [] }));
  const ECHO = { auto: "自动", on: "总是回传", off: "不回传" };
  const EFFORTS = ["默认（由模型决定）", "低（最快、最省）", "中", "高", "很高", "最高（最慢、最贵）"];
  // 现在实际走的协议：自定义看自己选的；预设看地址（MiMo 的可选地址里有走 Claude 协议的）
  const protoOf = c => (c.preset === "custom" ? c.proto : pre(c.preset)?.alts?.find(x => x.u === c.url)?.p || pre(c.preset)?.proto || "openai");
  // Key 前缀和地址对不上：只提醒，不拦
  const keyWarn = (p, k, u) => { const h = p?.hints?.find(x => x.px.some(y => k.startsWith(y))); let host = ""; try { host = new URL(u).host; } catch {} return h && !h.hosts.includes(host) ? h.note : ""; };
  const pre = id => PRE.find(p => p.id === id) || null;

  let V = null;
  function init() {
    const id = Q.get("p") === "none" ? "" : pre(Q.get("p"))?.id || "deepseek", p = pre(id);
    const saved = { preset: id, url: id === "custom" ? "https://api.example.com/v1" : p?.url || "", model: id === "custom" ? "my-model" : id === "ollama" ? "qwen3:8b" : p?.model || "", proto: "openai", auth: "默认", echo: "auto", effort: "默认（由模型决定）" };
    V = {
      saved, cur: { ...saved, key: "" }, keySet: !!p && !p.noKey, cap: id ? Q.get("cap") || "multi" : "unknown", testing: false, test: "", filter: "all",
      quota: { assistant: 5, game: 0, buddy: 0 }, used: { assistant: 1.3, game: 0.42, buddy: 0 }, lan: true, read: "ask",
      warn: { port: "port", token: "token" }[Q.get("mcp")] || "", mcp: Q.get("mcp") !== "off", conn: Q.get("mcp") !== "wait", pend: Q.get("pend") === "0" || Q.get("mcp") ? 0 : 2,
    };
  }
  const st = () => { if (!V) init(); return V; };

  // =====================================================================================================
  // AI 服务商
  // =====================================================================================================
  const cell = (k, label, body, tip) => `<div class="sai-f" data-f="${k}"><div class="sai-lb"><span${T(tip)}>${label}</span><i class="sai-dot"></i></div>${body}</div>`;
  const sel = (k, v, ph) => `<button type="button" class="sai-sel" data-a="${k}" aria-haspopup="menu"><span class="sai-selv${v ? "" : " sai-ph"}">${esc(v || ph)}</span><i data-ic="chevronDown" class="sai-chev"></i></button>`;
  const seg = (k, opts, v) => `<div class="sai-seg" data-seg="${k}" role="radiogroup"><span class="sai-sgl"></span>${opts.map(([id, l, t]) => `<button type="button" role="radio" data-v="${id}" class="${id === v ? "on" : ""}"${T(t)}>${l}</button>`).join("")}</div>`;
  const swRow = (a, on, label, tip) => `<button type="button" class="sai-swr${on ? " on" : ""}" role="switch" aria-checked="${on}" data-a="${a}"><span class="sai-sw"></span><span${T(tip)}>${label}</span></button>`;

  // 能力三格：每格一个结论。灯的颜色只分四种：能用、能用但差一点、不行、不知道
  function tiles() {
    const c = V.cap, p = pre(V.saved.preset), m = p?.models.find(x => x.id === V.saved.model);
    const chat = c === "fail" ? ["bad", "连接失败"] : c === "unknown" ? ["na", "未测试"] : ["ok", "可用"];
    const tool = { multi: ["ok", "支持", "支持连续调用工具，可以建服、修改配置、排查问题；写操作需确认后执行"], single: ["warn", "不稳定", "能调用工具，交回结果后第二轮失败"],
      none: ["warn", "只能提供建议", "该模型不支持工具调用，只能告诉你怎么做"], unknown: ["na", "未测试"], fail: ["na", "未测试"] }[c];
    const img = !m || m.img === null ? ["na", "未知", "公开模型数据中没有这一项"] : m.img ? ["ok", "支持", "依据公开模型数据"] : ["na", "不支持", "依据公开模型数据"];
    return [["对话", ...chat], ["管理服务器", ...tool], ["查看图片", ...img]].map(([n, cls, v, t]) => `<div class="sa2-tile ${cls}"${T(t)}><span>${n}</span><b><i></i><em>${v}</em></b></div>`).join("");
  }
  const dirtyN = () => ["preset", "url", "model", "proto", "auth", "echo", "effort"].filter(k => V.cur[k] !== V.saved[k]).length + (V.cur.key ? 1 : 0);
  const enabled = () => !!V.saved.preset && !!V.saved.model && (V.keySet || pre(V.saved.preset).noKey);
  const FEATS = [["assistant", "AI 助手", "底部导航里的「AI 助手」，对话、分析报错、管理服务器"], ["game", "游戏内 AI", "玩家在游戏里用指令向 AI 提问"], ["buddy", "AI 伙伴", "游戏里能对话、跟随的 AI 角色"]];
  const wan = n => (n >= 1 ? n + " 万" : Math.round(n * 10000).toLocaleString("en-US"));

  function svcHTML() {
    st(); const p = pre(V.cur.preset);
    return `<div class="sa2" id="sa2">
      <section class="sai-col sa2-l">
        <div class="sai-hd"><span class="sai-t">AI 服务商</span><span class="sai-stat" id="sa2-st"></span><span class="sai-sp"></span>
          <span class="sai-hi" title="API Key 加密存储于本机。对话内容直接发送至所选服务商，不经过 MineDeck。"><i data-ic="lock"></i></span>
          <button type="button" class="sai-hb" data-a="off" aria-label="停用 AI" title="停用 AI"><i data-ic="power"></i></button></div>
        <div class="sai-grid">${cell("preset", "服务商", sel("preset", p?.name, "未选择"))}${cell("model", "模型", `<label class="sai-in mono"><input data-in="model" value="${esc(V.cur.model)}" placeholder="选择或输入模型名" spellcheck="false"><button type="button" class="sai-ib" data-a="models" aria-label="模型列表" title="模型列表"><i data-ic="chevronDown"></i></button></label>`)}</div>
        ${cell("url", "接口地址", `<label class="sai-in mono"><input data-in="url" value="${esc(V.cur.url)}" placeholder="https://" spellcheck="false"><button type="button" class="sai-ib" data-a="alts" aria-label="可选地址" title="可选地址"><i data-ic="chevronDown"></i></button></label>`)}
        ${cell("key", "API Key", `<label class="sai-in"><input data-in="key" type="password" autocomplete="off" placeholder=""><span class="sai-kw" id="sa2-kw"><i data-ic="warn"></i></span><button type="button" class="sai-ib" data-a="clearkey" aria-label="清除 API Key" title="清除 API Key"><i data-ic="trash"></i></button></label>`)}
        <div id="sa2-adv"></div>
        <div class="sa2-cap"><div class="sa2-caph"><span>模型能力</span><span class="sa2-capr" id="sa2-tr"></span><button type="button" class="sai-btn" data-a="test"><i data-ic="bolt"></i>测试连接</button></div>
          <div class="sa2-tiles" id="sa2-tl">${tiles()}</div></div>
      </section>
      <div class="sai-bar"><span class="sai-sp"></span><span class="sai-n"><i></i><span></span></span><button type="button" class="sai-discard" data-a="discard">放弃修改</button><button type="button" class="sai-save" data-a="save">保存</button></div>
      <section class="sai-col sa2-r">
        <div class="sa2-sec"><div class="sa2-sh"><span>用量与花费</span></div>
          <div class="sa2-cost" id="sa2-cost"></div>
          ${FEATS.map(([id, n, t]) => `<div class="sa2-q" data-q="${id}"><div class="ln"><span${T(t)}>${n}</span><span class="us"></span><span class="lim"><span title="每日上限，点击修改"></span></span></div><div class="bar"><i></i></div></div>`).join("")}
          <div class="sa2-kv" style="margin-top:8px"><span title="每百万 token，按公开价格估算，可自填">单价</span><span class="v" id="sa2-price"></span><button type="button" class="sai-hb" data-a="price" aria-label="自填单价" title="自填单价"><i data-ic="pencil"></i></button></div></div>
        <div class="sa2-sec"><div class="sa2-sh"><span>AI 助手</span></div>
          ${swRow("lan", V.lan, "局域网可用 AI 助手", "通过手机等局域网设备登录后，也可以使用 AI 助手")}
          <div class="sai-f sai-rd"><div class="sai-lb"><span title="仅限本机的 AI 助手；局域网设备和外部 AI 工具不能读取。存放密钥与密码的文件始终不可读取">读取本机其他文件</span></div>${seg("rd", [["ask", "每次询问"], ["always", "总是允许"], ["never", "不允许"]], V.read)}</div>
          <div class="sa2-kv"><span>会话记录</span><span class="v">12 个会话</span><button type="button" class="sai-pill dgr" data-a="sess">清空</button></div></div>
      </section></div>`;
  }

  const root = () => document.getElementById("sa2");
  const setTipOf = (el, t) => { delete el.dataset.tip; el.title = t; };
  const effort = () => cell("effort", "思考深度", sel("effort", V.cur.effort), "仅对 Claude 协议生效；深度越高响应越慢、消耗越高");
  const paintSeg = (box, animate) => { const on = box.querySelector("button.on"), hl = box.querySelector(".sai-sgl"); if (!on) return; if (!animate) hl.style.transition = "none"; hl.style.width = on.offsetWidth + "px"; hl.style.transform = `translateX(${on.offsetLeft}px)`; if (!animate) { void hl.offsetWidth; hl.style.transition = ""; } };
  function paintSvc(first) { // first：刚挂上去，条和选中块直接到位，不播动画
    const r = root(); if (!r) return; const p = pre(V.cur.preset), n = dirtyN(), custom = V.cur.preset === "custom";
    r.querySelector("#sa2-st").innerHTML = enabled() ? `<span class="sai-pill2 ok"><i></i>已启用</span>` : `<span class="sai-pill2 warn"><i></i>未启用 · 缺少：${!V.saved.preset ? "服务商" : !V.saved.model ? "模型" : "API Key"}</span>`;
    const sv = r.querySelector('[data-f="preset"] .sai-selv'); sv.textContent = p?.name || "未选择"; sv.classList.toggle("sai-ph", !p);
    for (const k of ["model", "url", "key"]) { const i = r.querySelector(`[data-in="${k}"]`); if (i.value !== V.cur[k]) i.value = V.cur[k]; }
    const ki = r.querySelector('[data-in="key"]'), gone = V.cur.preset !== V.saved.preset; ki.disabled = !!p?.noKey;
    ki.placeholder = p?.noKey ? "无需 API Key" : V.keySet && !gone ? "已设置（留空不修改）" : "粘贴 API Key"; r.querySelector('[data-a="clearkey"]').hidden = !V.keySet || gone || !!p?.noKey;
    r.querySelector('[data-a="alts"]').hidden = !p?.alts;
    const kw = r.querySelector("#sa2-kw"), warn = keyWarn(p, V.cur.key.trim(), V.cur.url); kw.hidden = !warn; delete kw.dataset.tip; kw.title = warn;
    for (const k of ["preset", "model", "url", "key"]) r.querySelector(`[data-f="${k}"]`).classList.toggle("mod", k === "key" ? !!V.cur.key : V.cur[k] !== V.saved[k]);
    // 接口参数：预设写成一行，自定义换成四格
    const adv = r.querySelector("#sa2-adv"), cl = protoOf(V.cur) === "anthropic", key = custom ? "c" : p ? "p" + p.id + cl : "";
    if (adv.dataset.k !== key) {
      adv.dataset.k = key;
      adv.innerHTML = custom ? `<div class="sai-grid">${cell("proto", "协议", seg("proto", [["openai", "OpenAI 兼容"], ["anthropic", "Claude"]], V.cur.proto))}${cell("auth", "鉴权", sel("auth", V.cur.auth), "指定 API Key 所在的请求头")}`
          + `${cell("echo", "思考回传", seg("echo", [["auto", "自动"], ["on", "总是回传"], ["off", "不回传"]], V.cur.echo))}${effort()}</div>`
        : p ? `<div class="sa2-adv" title="由预设自动匹配；选择「自定义」时可修改">协议<b>${cl ? "Claude" : "OpenAI 兼容"}</b>${cl ? "" : `<i class="d"></i>思考回传<b>${ECHO[p.echo || "auto"]}</b>`}</div>${cl ? `<div class="sai-grid" style="margin-top:16px">${effort()}</div>` : ""}` : "";
      C.KIT.hydrate(adv); adv.querySelectorAll(".sai-seg").forEach(s => paintSeg(s, false)); if (!first) [...adv.children].forEach((x, i) => rise(x, i));
    }
    for (const k of ["auth", "effort"]) { const v = adv.querySelector(`[data-f="${k}"] .sai-selv`); if (v) v.textContent = V.cur[k]; } // 放弃修改后这几格也要换回去
    adv.querySelectorAll(".sai-seg").forEach(sg => { const v = V.cur[sg.dataset.seg]; if (sg.querySelector("button.on")?.dataset.v !== v) { sg.querySelectorAll("button").forEach(x => x.classList.toggle("on", x.dataset.v === v)); paintSeg(sg, true); } });
    const ef = adv.querySelector('[data-f="effort"]'); if (ef) { ef.classList.toggle("off", !cl); ef.classList.toggle("mod", V.cur.effort !== V.saved.effort); }
    setTipOf(r.querySelector('[data-f="preset"] .sai-lb > span'), p?.note || "请选择 AI 服务商；预设仅为配置模板，不代表推荐");
    // 能力：有没保存的改动时，结论还是上一份配置的，整块淡掉、不能测
    const h = tiles(), tl = r.querySelector("#sa2-tl"); if (tl._h !== h) { tl._h = h; tl.innerHTML = h; if (!first) [...tl.children].forEach((x, i) => rise(x, i)); }
    tl.style.opacity = n ? ".45" : ""; tl.style.transition = "opacity .2s";
    const tb = r.querySelector('[data-a="test"]'), why = n ? "请先保存修改" : !enabled() ? "请先完成配置" : "";
    tb.disabled = V.testing; if (why) { tb.setAttribute("aria-disabled", "true"); tb.dataset.hold = why; tb.title = why; } else { tb.removeAttribute("aria-disabled"); delete tb.dataset.hold; tb.title = "发送一次轻量请求，消耗少量 token，不计入每日上限"; }
    const tr = r.querySelector("#sa2-tr"); tr.textContent = V.testing ? "正在测试…" : n ? "" : V.test || (V.cap === "fail" ? "Key 无效（401）" : ""); tr.classList.toggle("bad", !V.testing && !n && V.cap === "fail");
    // 保存条
    r.querySelector(".sai-n").classList.toggle("on", n > 0); r.querySelector(".sai-discard").classList.toggle("on", n > 0); if (n) r.querySelector(".sai-n > span").textContent = `${n} 项修改未保存`;
    const s = r.querySelector(".sai-save"); s.classList.toggle("on", n > 0); s.toggleAttribute("aria-disabled", !n); if (!n) s.setAttribute("aria-disabled", "true");
    // 用量
    const local = pre(V.saved.preset)?.local, off = !enabled();
    const own = V.saved.model === "deepseek-v4-flash", pub = pre(V.saved.preset)?.models.find(x => x.id === V.saved.model)?.price, cur = own ? "¥" : "$";
    r.querySelector("#sa2-cost").innerHTML = off || (!local && !own && !pub) ? `<span>${off ? "配置后开始统计" : "单价未知，仅统计 token"}</span>` : local ? `<b>¥0</b><span>本机模型不计费</span>` : `<span>今日约</span><b title="按单价估算，以服务商账单为准">${cur}0.42</b><span>本月约 ${cur}8.16</span>`;
    for (const [id] of FEATS) {
      const q = r.querySelector(`[data-q="${id}"]`), lim = V.quota[id], u = off ? 0 : V.used[id];
      q.querySelector(".us").textContent = `${wan(u)} /`; const l = q.querySelector(".lim > span"); if (!l.querySelector("input")) l.textContent = lim ? `${lim} 万` : "不限";
      const f = lim ? Math.min(1, u / lim) : 0; q.querySelector(".bar i").style.transform = `scaleX(${f})`; const bar = q.querySelector(".bar"); bar.classList.toggle("full", f >= 1); bar.style.visibility = lim ? "" : "hidden";
      C.KIT.numEdit(l, { get: () => V.quota[id], set: x => { V.quota[id] = x; paintSvc(); }, min: 0, text: x => (x ? String(x) : ""), parse: s => (s === "" || s === "不限" ? 0 : /^\d+(\.\d+)?$/.test(s) ? +s : NaN), hint: "请输入每日上限（万 token），留空为不限", label: "每日上限" });
    }
    r.querySelector("#sa2-price").textContent = local ? "本机" : off ? "—" : own ? "输入 ¥1 · 输出 ¥2 · 自填" : pub ? `输入 ${pub.split(" / ")[0]} · 输出 ${pub.split(" / ")[1]}` : "未知";
  }

  // 菜单、模型列表
  let pop = null;
  function closePop() { if (!pop) return; const p = pop; pop = null; p._a.classList.remove("open"); p.classList.remove("enter"); p.classList.add("leave"); setTimeout(() => p.remove(), 90); }
  function openPop(anchor, cls, box) {
    if (pop && pop._a === anchor) { closePop(); return null; } closePop();
    const m = document.createElement("div"); m.className = cls + " enter"; m._a = anchor; anchor.classList.add("open"); document.body.appendChild(m); pop = m;
    m._place = () => { const b = (box || anchor).getBoundingClientRect(), up = b.bottom + 4 + m.offsetHeight > innerHeight - 8; m.style.left = Math.round(Math.max(8, Math.min(b.left, innerWidth - m.offsetWidth - 8))) + "px"; m.style.top = Math.round(up ? b.top - m.offsetHeight - 4 : b.bottom + 4) + "px"; m.classList.toggle("up", up); };
    return m;
  }
  function menu(anchor, items, cur, pick) {
    const m = openPop(anchor, "sai-dm"); if (!m) return;
    m.innerHTML = items.map(([v, l]) => `<div class="sai-it${v === cur ? " here" : ""}" role="menuitem" data-v="${esc(v)}"><span class="sai-im">${esc(l)}</span>${v === cur ? `<i data-ic="check" class="sai-ck"></i>` : ""}</div>`).join("");
    C.KIT.hydrate(m); m.style.minWidth = anchor.offsetWidth + "px"; m._place();
    m.addEventListener("click", e => { const it = e.target.closest(".sai-it"); if (!it) return; closePop(); if (it.dataset.v !== cur) pick(it.dataset.v); });
  }
  function models(anchor) {
    const p = pre(V.cur.preset), box = anchor.closest(".sai-in"), m = openPop(anchor, "sai-pop", box); if (!m) return;
    m.style.width = "400px";
    let q = "";
    m.innerHTML = `<div class="sai-ph2"><label class="sai-qq"><i data-ic="search"></i><input placeholder="搜索模型" spellcheck="false" autocomplete="off" aria-label="搜索模型"></label><button type="button" class="sai-ib" data-f="reload" aria-label="重新获取模型列表" title="重新获取模型列表"><i data-ic="refresh"></i></button></div><div class="sa2-mlb"></div>`;
    C.KIT.hydrate(m); const body = m.querySelector(".sa2-mlb");
    const draw = () => {
      const all = p?.models || [], rows = all.filter(x => (V.filter === "all" || x.tools) && x.id.toLowerCase().includes(q));
      body.innerHTML = `<div class="sa2-fl"><button type="button" data-f="all" class="${V.filter === "all" ? "on" : ""}">全部</button><button type="button" data-f="tools" class="${V.filter === "tools" ? "on" : ""}">可管理服务器</button></div><div class="sai-ml">`
        + rows.map(x => `<button type="button" class="sai-mo sa2-mo${x.id === V.cur.model ? " on" : ""}" data-id="${esc(x.id)}"><i data-ic="check"></i><span>${esc(x.id)}</span><span class="sa2-ab">${x.tools === null ? `<em>能力未知</em>` : ""}${x.tools ? `<i data-ic="server" title="可管理服务器"></i>` : ""}${x.img ? `<i data-ic="image" title="可查看图片"></i>` : ""}</span><span class="sa2-pr" title="每百万 token，输入 / 输出">${x.price || "单价未知"}</span></button>`).join("")
        + `</div><div class="sai-mmsg">${!all.length ? "未获取到模型列表，请直接输入模型名" : rows.length ? "也可直接输入模型名" : "无匹配模型"}</div>`;
      C.KIT.hydrate(body); m._place();
    };
    draw(); const qi = m.querySelector(".sai-qq input"); qi.addEventListener("input", () => { q = qi.value.trim().toLowerCase(); draw(); }); qi.focus();
    m.addEventListener("click", e => { const f = e.target.closest("[data-f]"); if (f?.dataset.f === "reload") { const ic = f.querySelector(".ico"); ic.classList.add("sai-spin"); setTimeout(() => ic.classList.remove("sai-spin"), 600); return; } if (f) { V.filter = f.dataset.f; draw(); return; } const o = e.target.closest("[data-id]"); if (o) { V.cur.model = o.dataset.id; closePop(); paintSvc(); } });
  }
  document.addEventListener("click", e => { if (pop && !e.composedPath().some(n => n === pop || n === pop._a)) closePop(); });
  document.addEventListener("keydown", e => { if (e.key === "Escape") closePop(); });

  async function prices() {
    const row = `<div class="sa2-kv"><span class="sai-mono">deepseek-v4-flash</span><span class="v">输入 ¥1 · 输出 ¥2 · 缓存命中 ¥0.02</span><button type="button" class="sai-hb" aria-label="删除" title="删除"><i data-ic="x"></i></button></div>`;
    const p = C.KIT.confirm({ ic: "pencil", title: "单价", w: 460, body: `<div class="sa2-kv"><span>公开价格</span><span class="v">2026-11-20 更新 · 1,862 个模型</span><button type="button" class="sai-hb" aria-label="刷新公开价格" title="刷新"><i data-ic="refresh"></i></button></div><div class="sa2-mt" style="font-size:13px">自填单价</div>${row}<button type="button" class="sai-add" style="width:100%;margin:4px 0 0"><i data-ic="plus"></i>添加</button>`, btns: [{ k: "ok", label: "完成", tone: "acc" }] });
    C.KIT.hydrate(document.querySelector(".kit-md:last-child") || document); await p;
  }
  async function save() {
    if (!dirtyN()) return true;
    if (V.keySet && V.cur.preset !== V.saved.preset && !V.cur.key) {
      const k = await C.KIT.confirm({ ic: "key", tone: "dgr", title: "清除旧 API Key 并保存？", body: `服务商已切换为「${esc(pre(V.cur.preset).name)}」，原有 API Key 不会迁移，保存后将被清除。`, btns: [{ k: "cancel", label: "取消" }, { k: "ok", label: "清除 API Key 并保存", tone: "dgr" }] });
      if (k !== "ok") return false; V.keySet = false;
    }
    if (V.cur.key) V.keySet = true;
    const { key, ...rest } = V.cur; V.saved = rest; V.cur.key = ""; V.cap = "unknown"; V.test = ""; paintSvc(); return true;
  }
  function test() {
    V.testing = true; paintSvc();
    setTimeout(() => { V.testing = false; V.cap = ["single", "none", "fail"].includes(Q.get("cap")) ? Q.get("cap") : "multi"; V.test = V.cap === "fail" ? "" : "首次响应 820 ms · 1,204 token"; paintSvc(); }, 900);
  }
  function svcMount(ctx) {
    C = ctx; const r = root(); r.classList.add("still"); paintSvc(true); void r.offsetWidth; r.classList.remove("still"); r.querySelectorAll(".sai-seg").forEach(s => paintSeg(s, false));
    r.addEventListener("input", e => { const k = e.target.dataset.in; if (k) { V.cur[k] = e.target.value; paintSvc(); } });
    r.addEventListener("click", async e => {
      const sb = e.target.closest(".sai-seg button");
      if (sb && !sb.classList.contains("on")) {
        const box = sb.closest(".sai-seg"), k = box.dataset.seg;
        if (k === "rd" && sb.dataset.v === "always" && (await C.KIT.confirm({ ic: "lock", tone: "dgr", title: "总是允许 AI 读取本机文件？", body: "以后 AI 读取本机文件不再询问（存放密钥与密码的文件除外）。", btns: [{ k: "cancel", label: "取消" }, { k: "ok", label: "总是允许", tone: "dgr" }] })) !== "ok") return;
        if (k === "rd") V.read = sb.dataset.v; else V.cur[k] = sb.dataset.v;
        box.querySelectorAll("button").forEach(b => b.classList.toggle("on", b === sb)); paintSeg(box, true); paintSvc(); return;
      }
      const b = e.target.closest("[data-a]"); if (!b || b.disabled) return;
      switch (b.dataset.a) {
        case "preset": menu(b, PRE.map(p => [p.id, p.name]), V.cur.preset, id => { const p = pre(id); Object.assign(V.cur, id === V.saved.preset ? V.saved : { preset: id, url: p.url, model: p.model, effort: EFFORTS[0] }); paintSvc(); }); break;
        case "models": e.preventDefault(); models(b); break;
        case "alts": { e.preventDefault(); const p = pre(V.cur.preset); menu(b, [[p.url, "默认"], ...p.alts.map(x => [x.u, x.l])], V.cur.url, u => { V.cur.url = u; paintSvc(); }); break; }
        case "sess": if ((await C.KIT.confirm({ ic: "trash", tone: "dgr", title: "清空全部会话？", body: "将删除本机保存的全部 AI 助手会话记录（含局域网设备创建的会话），删除后无法恢复。", btns: [{ k: "cancel", label: "取消" }, { k: "ok", label: "清空", tone: "dgr" }] })) === "ok") { b.disabled = true; b.previousElementSibling.textContent = "暂无会话"; } break;
        case "price": prices(); break;
        case "auth": menu(b, ["默认", "仅 Bearer", "仅 api-key", "同时发送"].map(x => [x, x]), V.cur.auth, v => { V.cur.auth = v; b.querySelector(".sai-selv").textContent = v; paintSvc(); }); break;
        case "effort": menu(b, EFFORTS.map(x => [x, x]), V.cur.effort, v => { V.cur.effort = v; b.querySelector(".sai-selv").textContent = v; paintSvc(); }); break;
        case "clearkey": e.preventDefault(); if ((await C.KIT.confirm({ ic: "trash", tone: "dgr", title: "清除 API Key？", body: "清除后 AI 功能将停用，需要时可重新填写。", btns: [{ k: "cancel", label: "取消" }, { k: "ok", label: "清除", tone: "dgr" }] })) === "ok") { V.keySet = false; V.cap = "unknown"; paintSvc(); } break;
        case "off": if ((await C.KIT.confirm({ ic: "power", tone: "dgr", title: "停用 AI？", body: "将清除服务商配置与 API Key；用量记录、每日上限与自填单价会保留。", btns: [{ k: "cancel", label: "取消" }, { k: "ok", label: "停用", tone: "dgr" }] })) === "ok") { V.saved = { ...V.saved, preset: "", url: "", model: "" }; V.cur = { ...V.saved, key: "" }; V.keySet = false; V.cap = "unknown"; V.test = ""; paintSvc(); } break;
        case "test": test(); break;
        case "save": save(); break;
        case "discard": V.cur = { ...V.saved, key: "" }; paintSvc(); break;
        case "lan": V.lan = !V.lan; b.classList.toggle("on", V.lan); b.setAttribute("aria-checked", V.lan); break;
      }
    });
  }

  // =====================================================================================================
  // 外部 AI 工具（MCP）
  // =====================================================================================================
  // 每家工具一行。act：add 点了直接打开那个工具添加；cmd 复制一条命令；copy 复制配置（弹窗里写放到哪）。
  // 添加链接和命令一律走本机桥（MineDeck.exe -mcp，stdio）：几家官方文档给的例子都是这一种，令牌也不用写进链接；换端口、重置令牌都不受影响。
  // Cursor 2026-11-30 改名 Grok Build，安装链接仍是 cursor://。Cherry Studio 的链接只在它的源码里看到、文档没写，做之前每一家都要真机点一遍。
  const TOOLS = [
    { id: "claude", name: "Claude Desktop", ic: "monitor", act: "copy", mode: "stdio", last: "10:42", n: 12, where: "「设置 → 开发者 → 编辑配置」打开 claude_desktop_config.json，把 minedeck 一项合并进 mcpServers，保存后完全退出再打开。",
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
  const ACT = { add: ["plus", "添加", "打开该工具并添加 MineDeck"], cmd: ["copy", "复制命令", "在终端里运行一次即可"], copy: ["copy", "复制配置", "查看并复制配置"] };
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
            return `<div class="sa2-tr"><i data-ic="${t.ic}"></i><span class="nm">${t.name}</span><span class="st"${on ? T(`${t.mode} · 本次启动以来调用 ${t.n} 次`) : ""}>${on ? `<i></i>${t.who ? t.who + " · " : ""}${t.last} 用过` : ""}</span><button type="button" class="sai-pill" data-m="${t.id}"${T(tip)}><i data-ic="${ic}"></i>${l}</button></div>`; }).join("")}</div>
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
      if (b.dataset.m === "token") { if ((await ctx.KIT.confirm({ ic: "key", tone: "dgr", title: "重置访问令牌？", body: "旧令牌立即失效，通过 HTTP 连接的 AI 工具需重新添加；stdio 方式不受影响。", btns: [{ k: "cancel", label: "取消" }, { k: "ok", label: "重置", tone: "dgr" }] })) === "ok") b.textContent = "已重置"; return; }
      if (t?.act === "copy") { const k = await ctx.KIT.confirm({ ic: t.ic, title: t.name, w: 520, body: `${esc(t.where)}<pre class="sai-pre">${esc(t.text)}</pre>`, btns: [{ k: "cancel", label: "关闭" }, { k: "ok", label: "复制配置", tone: "acc" }] }); if (k === "ok") done(b); return; }
      done(b);
    });
  }
  window.SETTINGS_SECS["ai/mcp"] = { html: mcpHTML, mount: mcpMount };

  window.SETTINGS_SECS["ai/svc"] = { html: svcHTML, mount: svcMount, dirty: () => (V ? dirtyN() : 0), save, discard: () => { V.cur = { ...V.saved, key: "" }; } };
  window.AI2_CNT = () => { st(); return V.pend ? `<span class="cnt" title="${V.pend} 项操作待确认">${V.pend}</span>` : ""; };
  window.AI2_SK = (sub, link, q) => `<i></i><b>状态</b>` + (sub === "svc"
    ? [["p", null, "DeepSeek"], ["p", "claude", "Claude"], ["p", "ollama", "Ollama"], ["p", "custom", "自定义"], ["p", "none", "未配置"]].map(([k, v, l]) => link(k, v, l, (q.get(k) || null) === v)).join("")
      + `<i></i><b>能力</b>` + [[null, "支持"], ["single", "不稳定"], ["none", "仅建议"], ["unknown", "未测"], ["fail", "失败"]].map(([v, l]) => link("cap", v, l, (q.get("cap") || null) === v)).join("")
    : [[null, "已连接"], ["wait", "未连过"], ["off", "关着"], ["port", "端口更换"], ["token", "令牌失效"]].map(([v, l]) => link("mcp", v, l, (q.get("mcp") || null) === v)).join("") + link("pend", q.get("pend") === "0" ? null : "0", "无待确认", q.get("pend") === "0"));
})();
