// 草图 · AI 助手第二稿（2026-12-22）。作者说这一页照几个开源的 AI agent 工具取必要的、删掉冗杂的搬过来就好；这一稿照 opencode 桌面版（MIT）。第一稿在 assistant.html。
//
// 从 opencode 搬来的：
//   · 输入框是一整块：上面打字，下面一排「加附件、问哪台服务器、用哪个模型、思考深度、发送」。换模型不用再去设置页；模型列表按服务商分组，搜索框右边的 + 直接连接新的一家。
//   · 查询类的步骤折成一行「查看了 3 项」，点开才列；改过东西的单独一行写结果。
//   · 等人确认时，确认框整块顶替输入框，处理完输入框连同没发的字一起回来；一次有几件时写「1 / 2」，按先后一件一件处理。
//   · 用量收成标题旁的一个小圆环，悬停看上下文、今日用量和花费。
// 第一稿里删掉的：每条回答下面的 token 和费用一行、标题下面的「关联：… · 模型」、输入框下面的「今日已用」、输入框上面「有待确认操作」的提示、卡片里的「写操作」标签和「具体参数」折叠。
// 不能照搬、保留 MineDeck 自己的：每个写操作都要人确认，没有 opencode 的「总是允许」（只有读本机文件有）；危险操作要多打开一个开关；EULA 要本人同意；外部 AI 的请求也走这个确认框，写明是谁提的。
// 还没画的：附件卡片、出错重试、额度用完、会话太长、从局域网打开，沿用第一稿的样子，确认方向以后并过来。
// 草图参数：st=chat|dock|danger|eula|read|ext|run|empty|none|list|model，theme=light。对话内容、用量、花费都是示例。
(() => {
  const Q = new URLSearchParams(location.search), $ = (s, r = document) => r.querySelector(s), ic = (n, t) => `<i data-ic="${n}"${t ? ` title="${t}"` : ""}></i>`;
  const STATES = [["chat", "对话"], ["dock", "等你确认"], ["danger", "危险操作"], ["eula", "同意条款"], ["read", "读本机文件"], ["ext", "外部 AI"], ["run", "正在处理"], ["empty", "新会话"], ["model", "选模型"], ["list", "历史"], ["none", "没连服务商"], ["case", "修好以后"], ["bug", "MineDeck 的问题"]];
  const ST = STATES.some(x => x[0] === Q.get("st")) ? Q.get("st") : "chat";
  if (ST === "none") { AIC.S.list.length = 0; AIC.S.active = ""; }
  let srv = "生存服 · 朋友", effort = "默认", draft = "";

  const steps = (n, rows, open) => `<div class="a2-g"><button type="button" data-g aria-expanded="${!!open}">已查看 ${n} 项${ic("chevronRight")}</button><ul${open ? "" : " hidden"}>${rows.map(([a, b]) => `<li>${a} <b>${b}</b></li>`).join("")}</ul></div>`;
  const wrote = (t, s, no) => `<div class="a2-w${no ? " no" : ""}">${ic(no ? "x" : "check")}${t}<span>${s}</span></div>`;
  const TALK = `<div class="a2-u">服务器最近老是卡，帮我看看是怎么回事</div>`
    + steps(3, [["读取日志", "最近 200 行"], ["读取配置", "server.properties"], ["查看运行状态", "内存 3.6 / 4 GB"]])
    + `<div class="a2-m"><p>日志中多次出现 <code>Can't keep up!</code>，内存也接近上限。主要原因是视距偏高，区块计算量过大。</p><ol><li>视距从 12 降到 8，模拟距离从 10 降到 6。</li><li>最大内存可以提高到 6 GB，需要重启服务器。</li></ol><p>需要我先修改视距吗？</p></div><button type="button" class="a2-ib a2-cp" aria-label="复制" title="复制">${ic("copy")}</button>`
    + `<div class="a2-u">好，先把视距和模拟距离改了</div>`;
  const DONE = wrote("已修改服务器配置", "2 项") + `<div class="a2-m"><p>已写入 <code>server.properties</code>，重启服务器后生效。</p></div>`;
  const EMPTYQ = ["服务器为什么启动不了？", "帮我看看最近的报错", "朋友连不进来怎么办？", "内存设置多少合适？"];

  // 确认框：t 标题，w 哪台服务器（外部 AI 写明是谁提的），d 改动，sw 要先打开的开关
  const DOCK = {
    dock: [{ ic: "warn", t: "修改服务器配置", w: "生存服 · 朋友", mono: 1, d: [["view-distance", "<s>12</s>", "8"], ["simulation-distance", "<s>10</s>", "6"]], ok: "允许" }, { ic: "warn", t: "重启服务器", w: "生存服 · 朋友 · 3 人在线", d: [], ok: "允许" }],
    danger: [{ ic: "trash", dg: 1, t: "删除备份", w: "生存服 · 朋友", d: [["2026-12-20 04:00", "", "1.2 GB"], ["2026-12-19 04:00", "", "1.2 GB"]], sw: "删除后无法恢复，确认执行", ok: "删除 2 个备份" }],
    eula: [{ ic: "server", t: "新建服务器", w: "空岛生存 · Paper 1.21.4", d: [["正版验证", "", "开"], ["白名单", "", "关"], ["端口", "", "25565"], ["最大内存", "", "4096 MB"], ["局域网广播", "", "开"]], sw: `同意 <a href="#">Minecraft EULA</a>`, ok: "创建" }],
    read: [{ ic: "doc", t: "读取本机文件", w: "用于查看启动器报错", mono: 1, d: [["D:\\Games\\HMCL\\logs\\latest.log", "", "218 KB"]], always: 1, ok: "允许本次" }],
    ext: [{ ic: "warn", t: "安装 3 个模组", w: "Claude Desktop 提出 · 机械动力整合包", d: [["Sodium", "", "0.6.5"], ["Lithium", "", "0.14.3"], ["FerriteCore", "", "7.0.2"]], ok: "允许" }],
  };
  let queue = [...(DOCK[ST] || [])]; const total = queue.length;

  function composer() {
    const a = AIC.S.list.find(x => x.id === AIC.S.active), p = a && AIC.prov(a.id), run = ST === "run";
    return `<div class="a2-c"><textarea placeholder="${run ? "回复完成后可发送" : "向 AI 助手提问"}" aria-label="向 AI 助手提问">${draft}</textarea><div class="bt"><button type="button" class="a2-ch sq" aria-label="添加附件" title="添加附件，也可以直接拖入或粘贴">${ic("plus")}</button>
      <button type="button" class="a2-ch" data-p="srv" title="指定服务器">${ic("server")}<span class="n">${srv}</span></button><button type="button" class="a2-ch${a.advice ? " wn" : ""}" data-p="model" title="${a.advice ? "该模型只能提供建议，不能代为操作服务器" : p.name}">${AIC.logo(a.id, "t")}<span class="n">${a.model}</span></button>
      ${a.id === "claude" ? `<button type="button" class="a2-ch" data-p="effort" title="思考深度"><span class="n">${effort}</span></button>` : ""}<button type="button" class="a2-go${run ? "" : draft ? "" : " off"}" data-go aria-label="${run ? "停止" : "发送"}" title="${run ? "停止" : "发送"}">${ic(run ? "stop" : "arrowUp")}</button></div></div>`;
  }
  function dock(q) {
    return `<div class="a2-d${q.dg ? " dg" : ""}" role="group" aria-label="等待确认"><div class="hd">${ic(q.ic)}${q.t}${total > 1 ? `<small>${total - queue.length + 1} / ${total}</small>` : ""}</div><div class="wh">${q.w}</div>
      ${q.d.length ? `<div class="df${q.mono ? " m" : ""}">${q.d.map(([k, o, v]) => `<div><span title="${k.replace(/"/g, "")}">${k}</span>${o}<b>${v}</b></div>`).join("")}</div>` : ""}${q.sw ? `<div class="a2-sw"><button type="button" role="switch" aria-checked="false" data-sw></button><span>${q.sw}</span></div>` : ""}
      <textarea data-why hidden placeholder="拒绝理由（选填）"></textarea>
      <div class="ft"><button type="button" data-no>拒绝</button>${q.always ? `<button type="button" data-ok>总是允许</button>` : ""}<button type="button" class="${q.dg ? "x" : "p"}" data-ok data-main${q.sw ? ` aria-disabled="true"` : ""}>${q.ok}</button></div></div>`;
  }
  const none = () => !AIC.S.list.length;
  function paintFoot() {
    const f = $("#a2-f"); if (none()) { f.innerHTML = ""; return; } f.innerHTML = queue.length ? dock(queue[0]) : composer(); KIT.hydrate(f);
    f.firstElementChild.animate([{ opacity: 0, transform: "translateY(5px)" }, { opacity: 1, transform: "none" }], { duration: 220, easing: "cubic-bezier(.2,.7,.2,1)" });
  }
  function body() {
    if (none()) return `<div class="a2-e c"><span class="g">${ic("sparkle")}</span><h2>连接服务商后即可使用</h2><button type="button" class="a2-pri" data-connect>连接服务商</button></div>`;
    if (ST === "empty" || ST === "eula") return ST === "eula" ? `<div class="a2-u">帮我开一个空岛生存服，最新的 Paper</div>` + steps(2, [["查询版本", "Paper 1.21.4"], ["检查端口", "25565 可用"]]) + `<div class="a2-m"><p>设置如下，确认后开始创建，完成后会自动启动并检查。</p></div>` : `<div class="a2-e"><h2>开始提问</h2>${EMPTYQ.map(x => `<button type="button" class="q">${x}</button>`).join("")}</div>`;
    if (ST === "danger") return `<div class="a2-u">磁盘快满了，把最旧的两个备份删掉</div>` + steps(1, [["查看备份", "12 个，共 14.6 GB"]]) + `<div class="a2-m"><p>最旧的两个备份共 2.4 GB，其余 10 个保留。</p></div>`;
    if (ST === "read") return `<div class="a2-u">启动器里也报错了，日志在 HMCL 的文件夹里</div><div class="a2-m"><p>需要读取启动器的日志才能判断。</p></div>`;
    if (ST === "bug") return `<div class="a2-u">我把 Java 换成 21 了，怎么启动还是 17</div>` + steps(2, [["查看启动设置", "Java 21"], ["读取日志", "启动命令仍为 Java 17"]]) + `<div class="a2-m"><p>设置已经是 Java 21，启动命令却没有更新，这是 MineDeck 的问题。可以先在「启动与内存」中重新选择一次 Java 并保存。</p></div>` + CASE.bugLine();
    if (ST === "case") return `<div class="a2-u">服务器启动不了，帮我看看</div>` + steps(2, [["收集排错资料", "缺少前置模组"], ["搜索模组", "Flywheel 0.6.11"]]) + `<div class="a2-m"><p>机械动力需要 Flywheel 0.6.11，当前没有安装。安装后重新启动即可。</p></div>` + wrote("已安装模组", "Flywheel 0.6.11") + wrote("已启动服务器", "") + `<div class="a2-m"><p>服务器已正常启动，端口 25565 可以连接。</p></div>` + CASE.chat();
    return TALK + (ST === "dock" ? `<div class="a2-m"><p>将写入以下两项，随后重启服务器使其生效。</p></div>` : ST === "run" ? wrote("已修改服务器配置", "2 项") + `<span class="a2-wk">正在重启服务器</span>` : DONE);
  }
  function paint() {
    $("#a2-s").innerHTML = body(); KIT.hydrate($("#a2-s")); $("#a2-t").textContent = none() ? "AI 助手" : { empty: "新会话", eula: "创建空岛生存服", danger: "清理旧备份", read: "启动器报错", case: "启动失败排查", bug: "Java 版本不生效" }[ST] || "服务器卡顿排查"; $("#a2-rg").hidden = none() || ST === "empty"; paintFoot(); $("#a2-s").scrollTop = 1e6;
  }

  // 浮层
  let pop = null; const closePop = () => { pop?._a.classList.remove("open"); pop?.remove(); pop = null; };
  function float(a, html, w = 320) {
    if (pop?._a === a) return closePop(); closePop(); const m = pop = Object.assign(document.createElement("div"), { className: "a2-p", innerHTML: html }); m._a = a; a.classList.add("open"); m.style.width = w + "px"; document.body.appendChild(m); KIT.hydrate(m);
    const b = a.getBoundingClientRect(), up = b.top > innerHeight / 2; m.style.left = Math.max(8, Math.min(b.left, innerWidth - w - 28)) + "px"; m.style.top = (up ? b.top - m.offsetHeight - 6 : b.bottom + 6) + "px"; return m;
  }
  function modelPop(a) {
    const m = float(a, `<div class="sr">${ic("search")}<input placeholder="搜索模型" aria-label="搜索模型"><button type="button" data-connect aria-label="连接服务商" title="连接服务商">${ic("plus")}</button></div><div class="ls"></div>`); if (!m) return;
    const inp = $("input", m), ls = $(".ls", m), draw = () => { const q = inp.value.trim().toLowerCase();
      ls.innerHTML = AIC.S.list.map(x => { const p = AIC.prov(x.id), rows = p.models.filter(y => y.id.includes(q)); return rows.length ? `<div class="gp">${p.short}</div>` + rows.map(y => { const on = x.id === AIC.S.active && y.id === x.model; return `<button type="button" class="it m" data-pick="${x.id}|${y.id}"><span class="n">${y.id}</span>${y.tools === null ? `<small>能力未知</small>` : y.tools === 0 ? `<small class="w">只能提供建议</small>` : ""}${on ? ic("check") : ""}</button>`; }).join("") : ""; }).join("") || `<div class="gp">无匹配模型</div>`; KIT.hydrate(ls); };
    draw(); inp.addEventListener("input", draw); inp.focus(); const b = a.getBoundingClientRect(); m.style.top = b.top - m.offsetHeight - 6 + "px";
  }
  const one = (a, list, cur, k) => float(a, `<div class="ls">${list.map(x => `<button type="button" class="it" data-${k}="${x}"><span class="n">${x}</span>${x === cur ? ic("check") : ""}</button>`).join("")}</div>`, 220);
  const history = a => float(a, `<div class="sr">${ic("search")}<input placeholder="搜索会话" aria-label="搜索会话"></div><div class="ls"><div class="gp">今天</div>${[["服务器卡顿排查", "14:20", 1], ["清理旧备份", "11:05"], ["创建空岛生存服", "09:32"]].map(([n, t, c]) => `<button type="button" class="it"><span class="n">${n}</span><small>${t}</small>${c ? ic("check") : ""}</button>`).join("")}<div class="gp">更早</div>${[["朋友连不进来", "昨天"], ["安装机械动力", "12-18"]].map(([n, t]) => `<button type="button" class="it"><span class="n">${n}</span><small>${t}</small></button>`).join("")}</div>`);

  KIT_READY.then(() => {
    const th = document.documentElement.dataset.theme, link = (k, v, l, on) => { const q = new URLSearchParams(location.search); v === null ? q.delete(k) : q.set(k, v); return `<a href="?${q}" class="${on ? "on" : ""}">${l}</a>`; };
    $("#sk").innerHTML = `<b>主题</b>${link("theme", null, "深", th === "dark")}${link("theme", "light", "浅", th === "light")}<b>状态</b>${STATES.map(([k, l]) => link("st", k, l, k === ST)).join("")}`;
    $("#under").src = "home.html?embed=1" + (th === "light" ? "&theme=light" : "");
    KIT.hydrate(); paint(); if (ST === "model") modelPop($('[data-p="model"]')); if (ST === "list") history($("#a2-hs"));
    AIC.onChange(paint);
    document.addEventListener("click", e => {
      const t = e.target.closest("button"); if (pop && !e.composedPath().some(n => n === pop || n === pop._a)) closePop(); if (!t) return; const d = t.dataset;
      if ("connect" in d) { closePop(); AIC.open(); }
      else if (d.pick) { const [id, mo] = d.pick.split("|"), x = AIC.S.list.find(y => y.id === id); x.model = mo; x.advice = AIC.prov(id).models.find(y => y.id === mo)?.tools === 0; AIC.S.active = id; closePop(); paintFoot(); }
      else if (d.p === "model") modelPop(t); else if (d.p === "srv") one(t, ["不指定服务器", "生存服 · 朋友", "机械动力整合包", "原版快照测试", "群组代理"], srv, "srv"); else if (d.p === "effort") one(t, ["默认", "低", "中", "高", "很高", "最高"], effort, "eff");
      else if (d.srv) { srv = d.srv; closePop(); paintFoot(); } else if (d.eff) { effort = d.eff; closePop(); paintFoot(); } else if (t.id === "a2-hs") history(t);
      else if ("g" in d) { const u = t.nextElementSibling; u.hidden = !u.hidden; t.setAttribute("aria-expanded", !u.hidden); }
      else if (t.classList.contains("q")) { draft = t.textContent; paintFoot(); $("#a2-f textarea").focus(); }
      else if ("sw" in d) { const on = t.classList.toggle("on"); t.setAttribute("aria-checked", on); const ok = $("[data-main]"); on ? ok.removeAttribute("aria-disabled") : ok.setAttribute("aria-disabled", "true"); }
      else if ("no" in d) { const w = $("[data-why]"); if (w.hidden) { w.hidden = false; w.focus(); t.textContent = "确认拒绝"; t.parentElement.querySelectorAll("[data-ok]").forEach(x => { x.hidden = true; }); return; } settle(queue[0], true); }
      else if ("ok" in d) { if (t.getAttribute("aria-disabled") === "true") return KIT.shake($(".a2-sw")); settle(queue[0]); }
    });
    $("#a2-f").addEventListener("input", e => { if (e.target.closest(".a2-c")) { draft = e.target.value; $("[data-go]").classList.toggle("off", !draft); } });
    document.addEventListener("keydown", e => { if (e.key === "Escape") closePop(); });
  });
  function settle(q, no) { queue.shift(); const s = $("#a2-s"); s.insertAdjacentHTML("beforeend", wrote((no ? "已拒绝：" : "已允许：") + q.t, "", no)); KIT.hydrate(s); s.scrollTop = 1e6; paintFoot(); }
})();
