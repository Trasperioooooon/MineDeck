// 分享故障案例（2026-12-23 作者定）。详情页控制台、AI 助手和「···」里的「故障记录」共用这一份。样式在 case-share.css，前缀 csh-。
//
// 照搬的做法：VS Code 的「报告问题」——要发的内容一段一段列出来，每段能关掉、能展开看原文；内容太长时点一下提交。
//   Firefox 的崩溃报告——写明提交以后谁能看见。删掉的：VS Code 的问题类型下拉、相似问题列表、登录后直接上传；Firefox 的邮箱、「总是发送」。
// 提交到哪里（作者 12-23 定）：只提交到官网的接收程序，不用 GitHub 账号，只有作者看得到；连不上时用「复制报告」发群里。第一稿是复制后打开 GitHub，已去掉。
// 没有照搬、MineDeck 自己定的：每次单独确认，没有「以后自动发送」；看到的就是发出去的，玩家名、服务器名、IP、网址、路径在列出来之前已经换掉（换掉的地方浅色标出）。
//
// 什么时候出来：
//   · 服务器异常退出以后做过改动，又正常运行了一段时间（比上次撑的时间长），横幅换成绿色的「已恢复运行」，右边「查看并分享报告」。
//   · 开服很久才退出的（如两小时后内存不足），短时间看不出好没好：横幅只给「标记为已解决」，点了才变成上面那一种。
//   · 什么都没改、重启就好了的，不出现。
//   · 点 × 收起，记录还在「···」→「故障记录…」里，能再分享、能删除。
// 「故障」一段不能关：没有它，别人对不上号。原因和解决办法由 AI 写好或自己写，都能改；空着也能发。
// 提交以后，「故障记录」里那一行的「查看并分享报告」换成「撤回」；删除一条已提交的记录要先确认（删了就撤不回来）。
//
// 反馈 MineDeck 自己的问题（2026-12-23 作者问起，第一稿，等作者定）：AI 帮忙的时候碰上是 MineDeck 的毛病，写成一份草稿，对话末尾多一行「记录了 MineDeck 的一处问题」；
//   点开是同一个弹窗，换成「问题、复现步骤、预期结果」三段能改的，加上环境。提交到同一个地方，由作者看过、去掉重复的，再转成 GitHub issue。
//   人自己也能写：「设置 → 关于与其他」右栏加一颗「反馈问题」，打开的是空的同一个弹窗。外部 AI（MCP）写的草稿也从这里进，键上写着几份。
//   不自动转成 issue：AI 会认错（模组的毛病当成 MineDeck 的），几个人的 AI 会报同一件事。
// 文案 2026-12-23 交 Gemini 审过一遍，照它改了六处。
// 草图参数（在 detail.html 上）：diag=solved|solvedq，cs=share|open|sent|fail|list|none；助手里是 assistant2.html?st=case。内容都是示例。
(() => {
  const esc = s => String(s).replace(/[&<>"]/g, c => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" })[c]);
  const ic = n => `<i data-ic="${n}"></i>`, mk = s => esc(s).replace(/&lt;(玩家\d+|IP 地址|服务器名|用户名|服务器文件夹|网址)&gt;/g, "<mark>$1</mark>");
  const LOG = `[14:02:11] [main/ERROR] [net.minecraftforge.fml.loading.ModSorter/LOADING]: Missing or unsupported mandatory dependencies:
	Mod ID: 'flywheel', Requested by: 'create', Expected range: '[0.6.11,0.6.12)', Actual version: '[MISSING]'
[14:02:11] [main/WARN] [ne.mi.co.ForgeConfigSpec/CORE]: Configuration file <服务器文件夹>\\config\\jei-server.toml is not correct. Correcting
[14:02:12] [main/FATAL] [net.minecraftforge.fml.ModLoader/LOADING]: Failed to complete lifecycle event CONSTRUCT, 1 errors found
[14:02:12] [main/ERROR] [minecraft/Main]: Failed to start the minecraft server
net.minecraftforge.fml.LoadingFailedException: Loading errors encountered: [
	Mod create requires flywheel 0.6.11 or above, and below 0.6.12
]
	at net.minecraftforge.fml.ModLoader.waitForTransition(ModLoader.java:246)
	at net.minecraftforge.server.loading.ServerModLoader.load(ServerModLoader.java:32)
[MineDeck] 服务器进程已退出（exit status 1）`;
  const SEC = [
    { id: "problem", n: "故障", s: "缺少前置模组", lock: 1, t: "规则：missing-deps（缺少前置模组）\n特征：missing-deps:flywheel\n机械动力（create）需要 Flywheel 0.6.11，当前未安装。\n出现 2 次，启动过程中退出。" },
    { id: "cause", n: "原因", s: "Create 0.5.1 需要单独安装 Flywheel 0.6.11", edit: 1 },
    { id: "fix", n: "解决办法", s: "安装 Flywheel 0.6.11 后正常启动", edit: 1 },
    { id: "change", n: "改动内容", s: "新增 1 个模组", t: "＋ flywheel 0.6.11-13（flywheel-forge-1.20.1-0.6.11-13.jar）" },
    { id: "env", n: "环境", s: "Forge 1.20.1-47.4.0 · Java 17 · 6 GB", t: "核心：Forge 47.4.0（Minecraft 1.20.1）\nJava：17\n内存：最大 6144 MB（本机 32 GB）\nJVM 参数：-XX:+UseG1GC\n系统：Windows 11\nMineDeck：3.5.0" },
    { id: "log", n: "关键日志", s: "11 行", term: 1, t: LOG },
    { id: "mods", n: "模组清单", s: "86 个", t: "create 0.5.1.j\nfarmersdelight 1.2.7\njei 15.20.0.112\nstorage-drawers 12.0.3\nwaystones 14.1.10\n……" },
  ];
  const CASES = [
    { n: "缺少前置模组", s: "安装 Flywheel 0.6.11 后恢复", t: "今天 14:06", ok: 1 },
    { n: "内存不足", s: "最大内存 4 GB → 6 GB，等待确认", t: "昨天 21:40" },
    { n: "模组不兼容", s: "停用 OptiFine 后恢复", t: "12-18", ok: 1, shared: 1 },
  ];
  // 反馈 MineDeck 自己的问题
  const BUG = [
    { id: "problem", n: "问题", s: "换过 Java 以后，控制台仍提示使用旧版本", edit: 1, lock: 1 },
    { id: "steps", n: "复现步骤", s: "在「启动与内存」里把 Java 17 换成 21，保存后启动服务器", edit: 1 },
    { id: "expect", n: "预期结果", s: "启动日志显示 Java 21", edit: 1 },
    { id: "env", n: "环境", s: "MineDeck 3.5.0 · Windows 11 · Forge 1.20.1", t: "MineDeck：3.5.0\n系统：Windows 11\n核心：Forge 47.4.0（Minecraft 1.20.1）" },
  ];
  let bug = false; const LIST = () => (bug ? BUG : SEC), NAME = () => (bug ? "反馈问题" : "分享故障报告");
  const off = new Set(), open = new Set();
  let m = null;
  function close() { if (!m) return; const x = m; m = null; x.classList.remove("enter"); x.classList.add("leave"); setTimeout(() => x.remove(), 140); }
  function show(html, w) {
    const old = m; m = document.createElement("div"); m.className = "csh-mask" + (old ? "" : " enter"); m.innerHTML = `<div class="csh" role="dialog" aria-modal="true" style="--w:${w}px">${html}</div>`;
    document.body.appendChild(m); old?.remove(); KIT.hydrate(m); m.addEventListener("click", click); m.addEventListener("input", e => { const s = LIST().find(x => x.id === e.target.dataset.ed); if (s) { s.s = e.target.value; e.target.closest(".csh-r").querySelector(".csh-x span").textContent = s.s || "未填写"; } });
  }
  const head = (t, r = "") => `<div class="csh-h"><h3>${t}</h3>${r}<button type="button" class="csh-ib" data-close aria-label="关闭">${ic("x")}</button></div>`;
  const row = s => { const o = open.has(s.id), on = !off.has(s.id);
    return `<div class="csh-r${on ? "" : " off"}" data-id="${s.id}"><div class="csh-rh"><button type="button" role="switch" class="csh-sw" aria-checked="${on}" aria-label="包含${s.n}"${s.lock ? ` aria-disabled="true" title="此项必须包含"` : ""}></button><button type="button" class="csh-x" aria-expanded="${o}"><b>${s.n}</b><span>${esc(s.s || "未填写")}</span>${ic("chevronRight")}</button></div>`
      + (o ? `<div class="csh-c">${s.edit ? `<textarea data-ed="${s.id}" maxlength="500" aria-label="${s.n}">${esc(s.s)}</textarea>` : `<pre${s.term ? ` class="t"` : ""}>${s.term ? mk(s.t).replace(/^(.*(?:ERROR|FATAL|Exception).*)$/gm, "<em>$1</em>") : mk(s.t)}</pre>`}</div>` : "") + `</div>`; };
  let fail = false;
  function share() {
    show(head(NAME(), bug ? "" : `<small title="玩家名 2 处&#10;IP 地址 3 处&#10;服务器名 1 处&#10;文件夹路径 1 处">已隐去 7 处个人信息</small>`)
      + `<div class="csh-w"><div class="csh-l">${LIST().map(row).join("")}</div></div>`
      + `<div class="csh-f"><p title="${bug ? "作者核实后，可能以自己的话公开到 GitHub" : "作者会从中整理出通用的解决办法并公开，不含原始报告"}">${fail ? `<em>提交失败，可稍后重试或复制报告</em>` : "提交后仅 MineDeck 作者可见"}</p><button type="button" class="csh-b" data-copy>${ic("copy")}复制报告</button><button type="button" class="csh-b p" data-go>提交</button></div>`, 600);
  }
  const sent = () => show(head(NAME()) + `<div class="csh-ok"><span class="g">${ic("check")}</span><h4>${bug ? "反馈已提交" : "报告已提交"}</h4><p>${bug ? "作者核实后处理" : "可在「故障记录」中撤回"}</p></div><div class="csh-f"><p></p><button type="button" class="csh-b p" data-close>完成</button></div>`, 440);
  const list = a => show(head("故障记录") + `<div class="csh-w"><div class="csh-l">${a.length ? a.map(c => `<div class="csh-i"><span class="st${c.ok ? "" : " o"}" title="${c.ok ? "已解决" : "尚未确认解决"}">${ic(c.ok ? "check" : "clock")}</span><div class="m"><b>${c.n}</b><span>${c.s}${c.shared ? " · 已提交" : ""}</span></div><time>${c.t}</time>`
      + (c.shared ? `<button type="button" class="csh-ib" data-undo aria-label="撤回提交" title="撤回提交">${ic("archiveRestore")}</button>` : c.ok ? `<button type="button" class="csh-ib" data-share aria-label="查看并分享报告" title="查看并分享报告">${ic("share")}</button>` : `<button type="button" class="csh-ib" data-done aria-label="标记为已解决" title="标记为已解决">${ic("check")}</button>`) + `<button type="button" class="csh-ib d" data-del aria-label="删除" title="删除">${ic("trash")}</button></div>`).join("") : `<div class="csh-e">暂无故障记录</div>`}</div></div>`, 520);
  function click(e) {
    if (e.target === m) return close();
    const t = e.target.closest("button"); if (!t) return; const d = t.dataset, r = t.closest(".csh-r");
    if ("close" in d) close(); else if ("share" in d) share(); else if ("go" in d) sent();
    else if ("undo" in d) { CASES.find(c => c.shared).shared = 0; list(CASES); }
    else if ("copy" in d) { const o = t.innerHTML; t.innerHTML = KIT.icon("check") + "已复制"; setTimeout(() => { t.innerHTML = o; }, 1200); }
    else if ("del" in d) { t.closest(".csh-i").animate([{}, { opacity: 0, transform: "translateX(32px)" }], { duration: 160 }).onfinish = () => t.closest(".csh-i").remove(); }
    else if ("done" in d) { const c = CASES[1]; c.ok = 1; c.s = "最大内存 4 GB → 6 GB 后恢复"; list(CASES); }
    else if (r) { const id = r.dataset.id, s = LIST().find(x => x.id === id), set = t.classList.contains("csh-sw") ? off : open; if (set === off && s.lock) return; set.has(id) ? set.delete(id) : set.add(id);
      const n = document.createElement("div"); n.innerHTML = row(s); KIT.hydrate(n); r.replaceWith(n.firstElementChild); }
  }
  document.addEventListener("keydown", e => { if (e.key === "Escape" && m) { e.stopPropagation(); close(); } }, true);
  const report = blank => { bug = true; off.clear(); open.clear(); if (blank) { BUG.forEach(x => { if (x.edit) { x.s = ""; open.add(x.id); } }); } share(); };
  window.CASE = { share, report, bugLine: () => `<div class="csh-a n">${ic("info")}<span>记录了 MineDeck 的一处问题</span><button type="button" class="csh-b" onclick="CASE.report()">查看并提交</button></div>`, list: () => list(CASES), start: k => { if (k === "open") { open.add("fix"); open.add("log"); } fail = k === "fail"; ({ share, open: share, sent, fail: share, list: () => list(CASES), none: () => list([]) })[k]?.(); },
    chat: () => `<div class="csh-a">${ic("check")}<span>服务器已恢复运行</span><button type="button" class="csh-b" onclick="CASE.share()">查看并分享报告</button></div>` };
})();
