// 「开启远程语音」（#48，12-09 作者定：点「启动」时问一次 + 联机页的语音卡一直在）。两处共用这一份：
//   · 对话框（open）：首页、详情页点「启动」时，满足下面的条件才弹；共用件页「语音」那一块把三种样子摆在一起（html）。
//   · 就地跑的几步（run）：联机页语音卡里点「安装并新建语音隧道」「新建语音隧道」时，卡片里一行一行走，不另弹框。
// 样式在 voice-ask.css（前缀 va-）。
//
// 什么时候问（作者 12-09 定，第 2 条）：只问已经绑了游戏隧道（OpenFrp、樱花，或者自建 frps）的服务器，而且同时满足——
//   在运行 MineDeck 的电脑上打开（局域网建不了平台隧道）；核心装得了 Simple Voice Chat（Forge、NeoForge、Mohist、Fabric、Paper 系；
//   原版、代理端、Banner、其他不问）；还没有语音隧道；平台账户连着（自建 frps 是设置里填了服务端）；这台服务器没回答过。
//   只在人点「启动」时问；AI、MCP、随 MineDeck 启动、崩溃自动重启、定时重启、「改为 N 并启动」都不问，所以选「不需要」以后开服和以前一样。
// 对话框：标题点名是哪台服务器；栏里三行（四行）是要做的几步，右边写这一步用的是什么，悬停说怎么做的；
//   能用音乐共享的核心（Forge 1.20.1+、NeoForge 1.20.5+、Mohist）多一个开关「同时安装音乐共享组件」（默认关），打开时多一行。
//   「不需要」：记下来，这台服务器以后不再问，照常开服；以后在「联机」页的语音卡里随时能开。「开启并启动」：一步一步做完再开服。
//   点遮罩、按 Esc 是取消：这次不开服（同别的询问框）。进行中关不掉（同程序共用确认框的 setBusy）。
//   某一步失败：那一行标红，下面一条报错（一句结论，原文在右边的复制里），音乐共享的开关收起，两颗键换成「关闭」「仅启动服务器」；做完的几步留着（装好的 Simple Voice Chat 不删），
//   下次开服还会问（没回答过），再点「开启并启动」从没做完的那一步接着做。全部做完：对话框收起，接着开服，不另弹提示（MASTER 第 11 节第 5 条）。
// 程序：后端一个操作做完这几步（instance.voice.setup，后台任务 kind=voice，界面轮询进度）；草图里每步装作等 0.9 秒。
(() => {
  Object.assign(window.EXTRA_ICONS = window.EXTRA_ICONS || {}, {
    voice: '<rect x="5.8" y="1.8" width="4.4" height="7.6" rx="2.2"/><path d="M3.4 7.6a4.6 4.6 0 009.2 0M8 12.2v2"/>', // 同 detail-net.js
  });
  const esc = s => String(s ?? "").replace(/[&<>"]/g, c => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" })[c]);
  const IN = "cubic-bezier(.4, 0, 1, 1)", OUT = "cubic-bezier(.2, .7, .2, 1)";
  const wait = ms => new Promise(ok => setTimeout(ok, ms));
  const icon = (n, c = "") => window.KIT.icon(n, c);

  // ---- 几步 ----
  // o：{ name, loader（「Forge 1.20.1」）, plugin（插件服：装进 plugins）, svcVer（已装的版本，空是没装）, plat（openfrp | natfrp | custom）,
  //      where（这条语音隧道建在哪，「OpenFrp · #8 镇江多线」「自建 frps · 公网端口 31234」）, music（能用音乐共享：给开关）, bridge（开关开着）,
  //      fail（草图：哪一步失败，svc | tunnel） }
  const NAME = { svc: "安装 Simple Voice Chat", tunnel: "新建语音隧道", host: "写入语音地址", bridge: "安装音乐共享组件" };
  const VAL = { svc: o => (o.svcVer ? `已安装 ${o.svcVer}` : `Modrinth · ${o.loader}`), tunnel: o => o.where, host: () => "voice_host", bridge: () => "MineDeck 内置" };
  const TIP = {
    svc: o => o.svcVer ? "这台服务器已安装 Simple Voice Chat，跳过这一步"
      : `从 Modrinth 下载与这台服务器加载器、版本对应的最新正式版，核对校验值后放入 ${o.plugin ? "plugins" : "mods"} 文件夹`,
    tunnel: o => o.plat === "custom" ? "在自建 frps 上新建一条 UDP 隧道，公网端口与游戏相同；跟随服务器启动的设置与游戏隧道相同"
      : "在游戏隧道所在节点新建一条 UDP 隧道，本地端口为 Simple Voice Chat 的端口；跟随服务器启动的设置与游戏隧道相同",
    host: () => "将语音隧道的公网地址写入 Simple Voice Chat 的 voice_host，好友无需手动填写",
    bridge: () => "即 MineDeck 桥接模组，用于「扩展 → 音乐共享」：房主电脑上播放的音乐经 Simple Voice Chat 播给玩家",
  };
  // 失败时页面上的那句（一句结论）和复制出来的原文（草图编的）
  const FAIL = {
    svc: ["下载 Simple Voice Chat 失败：连接 Modrinth 超时", "多次尝试后仍下载失败（api.modrinth.com: 读取超时）"],
    tunnel: ["隧道数量已达账户上限", "平台返回：隧道数量已达上限，无法新建隧道"],
  };
  const keysOf = o => ["svc", "tunnel", "host", ...(o.music && o.bridge ? ["bridge"] : [])];
  const stIcon = s => s === "run" ? `<i data-ic="spinner" class="va-spin"></i>` : s === "ok" || s === "skip" ? `<i data-ic="check"></i>` : s === "bad" ? `<i data-ic="warn"></i>` : `<i class="va-ring"></i>`;
  const rowHTML = (o, k, s) => `<div class="va-row is-${s}" data-va-k="${k}" title="${esc(TIP[k](o))}"><span class="va-st">${stIcon(s)}</span>`
    + `<span class="va-nm">${NAME[k]}</span><span class="va-v${k === "host" ? " mono" : ""}">${esc(VAL[k](o))}</span></div>`;
  // st：每一步的状态 wait | run | ok | skip | bad；没给的按「还没做」，已装的 SVC 是 skip
  const first = (o, k) => (k === "svc" && o.svcVer ? "skip" : "wait");
  function stepsHTML(o, st = {}) { return `<div class="va-steps">${keysOf(o).map(k => rowHTML(o, k, st[k] || first(o, k))).join("")}</div>`; }
  const errHTML = k => `<div class="va-err"><i data-ic="warn"></i><span>${esc(FAIL[k][0])}</span>`
    + `<button type="button" class="va-cp" data-va="copy" data-raw="${esc(FAIL[k][1])}" title="复制报错信息" aria-label="复制报错信息"><i data-ic="copy"></i></button></div>`;
  const setRow = (box, o, k, s) => {
    const r = box.querySelector(`[data-va-k="${k}"]`); if (!r) return;
    r.className = `va-row is-${s}`; const i = r.querySelector(".va-st"); i.innerHTML = stIcon(s); window.KIT.hydrate(i);
    if (s !== "run") i.animate([{ opacity: 0, transform: "scale(.6)" }, { opacity: 1, transform: "none" }], { duration: 220, easing: OUT });
  };
  // 一步一步走：box 里是 stepsHTML 画的那几行。返回 Promise<失败的那一步，全做完是 "">
  async function runSteps(box, o) {
    for (const k of keysOf(o)) {
      if (k === "svc" && o.svcVer) continue;
      setRow(box, o, k, "run"); await wait(900);
      if (o.fail === k) { setRow(box, o, k, "bad"); return k; }
      setRow(box, o, k, "ok");
      if (k === "svc") { o.svcVer = "2.6.25"; } // 装好了：下次（重做）这一步跳过
    }
    return "";
  }
  // 在 after 后面插一条报错（淡进来），返回它
  function showErr(after, k) {
    after.insertAdjacentHTML("afterend", errHTML(k)); const e = after.nextElementSibling; window.KIT.hydrate(e);
    e.animate([{ opacity: 0, transform: "translateY(5px)" }, { opacity: 1, transform: "none" }], { duration: 220, easing: OUT });
    return e;
  }
  document.addEventListener("click", e => {
    const b = e.target.closest?.("[data-va=copy]"); if (!b) return;
    navigator.clipboard?.writeText(b.dataset.raw || "").catch(() => {});
    b.innerHTML = icon("check"); b.classList.add("done"); setTimeout(() => { b.innerHTML = icon("copy"); b.classList.remove("done"); }, 1200);
  });

  // ---- 对话框 ----
  const NO_TIP = "以后启动这台服务器时不再询问；可在「联机」页随时开启";
  const MUSIC_TIP = "即 MineDeck 桥接模组，用于「扩展 → 音乐共享」；可稍后在该页安装";
  const btns = phase => phase === "fail"
    ? `<button type="button" class="kit-b" data-va="close">关闭</button><button type="button" class="kit-b acc" data-va="start">仅启动服务器</button>`
    : `<button type="button" class="kit-b${phase === "busy" ? " busy" : ""}" data-va="no"${phase === "busy" ? ' aria-disabled="true"' : ` title="${NO_TIP}"`}>不需要</button>`
      + `<button type="button" class="kit-b acc${phase === "busy" ? " busy" : ""}" data-va="go"${phase === "busy" ? ' aria-disabled="true"' : ""}>`
      + (phase === "busy" ? `${icon("spinner", "va-spin")}开启中` : "开启并启动") + `</button>`;
  const musicHTML = o => !o.music ? "" : `<button type="button" class="va-tg${o.bridge ? " on" : ""}" data-va="music" role="switch" aria-checked="${!!o.bridge}" title="${MUSIC_TIP}"`
    + `${o.busy ? ' aria-disabled="true"' : ""}><span class="va-sw"></span>同时安装音乐共享组件</button>`;
  // phase：ask（问）| busy（进行中）| fail（某一步失败，o.fail 是哪一步）。st 同 stepsHTML
  function html(o, phase = "ask", st = {}) {
    return `<div class="kit-md va-md" role="dialog" aria-modal="true" style="--w:440px"><div class="kit-mc">`
      + `<div class="kit-mh"><span class="kit-mi"><i data-ic="voice"></i></span><h3>为<span class="va-nw">「${esc(o.name)}」</span>开启远程语音</h3></div>`
      + stepsHTML(o, st) + (phase === "fail" ? errHTML(o.fail) : musicHTML({ ...o, busy: phase !== "ask" })) + `</div>`
      + `<div class="kit-ma">${btns(phase)}</div></div>`;
  }
  // 一样一样换（规范第七节逐项换）：按钮那一排换字换键
  function swapActs(md, phase) {
    const ma = md.querySelector(".kit-ma");
    ma.animate([{ opacity: 1 }, { opacity: 0 }], { duration: 90, easing: IN, fill: "forwards" }).onfinish = () => {
      ma.innerHTML = btns(phase); window.KIT.hydrate(ma); ma.getAnimations().forEach(a => a.cancel());
      ma.animate([{ opacity: 0, transform: "translateY(5px)" }, { opacity: 1, transform: "none" }], { duration: 220, easing: OUT });
      if (phase === "fail") ma.querySelector('[data-va="start"]').focus({ preventScroll: true });
    };
  }
  // 真弹出来。返回 Promise<"start"（开始开服：做完了，或点了「仅启动服务器」）| "no"（不需要，照常开服、以后不再问）| "cancel"（这次不开服）>
  function open(o0) {
    const o = { ...o0, bridge: false };
    return new Promise(done => {
      const mk = document.createElement("div"); mk.className = "kit-mask enter"; mk.innerHTML = html(o);
      document.body.appendChild(mk); window.KIT.hydrate(mk);
      const md = mk.querySelector(".va-md"), prev = document.activeElement;
      let busy = false, over = false;
      const end = k => {
        if (over) return; over = true;
        mk.classList.remove("enter"); mk.classList.add("leave"); setTimeout(() => mk.remove(), 140);
        prev?.focus?.({ preventScroll: true }); done(k);
      };
      const go = async () => {
        busy = true; swapActs(md, "busy");
        const tg = md.querySelector(".va-tg"); if (tg) tg.setAttribute("aria-disabled", "true");
        const bad = await runSteps(md.querySelector(".va-steps"), o);
        if (bad) { // 失败：开关收起（这一次不再装），报错淡进来，两颗键换成「关闭」「仅启动服务器」
          busy = false; const t = md.querySelector(".va-tg");
          t?.animate([{ opacity: .45 }, { opacity: 0 }], { duration: 90, easing: IN, fill: "forwards" }).finished.then(() => t.remove());
          showErr(md.querySelector(".va-steps"), bad); swapActs(md, "fail"); return;
        }
        await wait(450); end("start");
      };
      mk.addEventListener("click", e => {
        const b = e.target.closest("[data-va]");
        if (!b) { if (e.target === mk && !busy) end("cancel"); return; }
        if (b.getAttribute("aria-disabled") === "true") return;
        const k = b.dataset.va;
        if (k === "no") end("no");
        else if (k === "go") go();
        else if (k === "close") end("cancel");
        else if (k === "start") end("start");
        else if (k === "music") { // 拨开关：多一行（或少一行），从下面淡进来、往上淡掉
          o.bridge = !o.bridge; b.classList.toggle("on", o.bridge); b.setAttribute("aria-checked", o.bridge);
          const box = md.querySelector(".va-steps");
          if (o.bridge) { box.insertAdjacentHTML("beforeend", rowHTML(o, "bridge", "wait")); const r = box.lastElementChild; window.KIT.hydrate(r);
            r.animate([{ opacity: 0, transform: "translateY(5px)" }, { opacity: 1, transform: "none" }], { duration: 220, easing: OUT }); }
          else { const r = box.querySelector('[data-va-k="bridge"]'); r?.animate([{ opacity: 1 }, { opacity: 0, transform: "translateY(-5px)" }], { duration: 90, easing: IN, fill: "forwards" }).finished.then(() => r.remove()); }
        }
      });
      mk.addEventListener("keydown", e => { if (e.key === "Escape") { e.preventDefault(); e.stopPropagation(); if (!busy) end("cancel"); } });
      const f = md.querySelector('[data-va="go"]'); f.classList.add("fk"); f.focus({ preventScroll: true });
      mk.addEventListener("pointerdown", e => { if (!e.target.closest(".fk")) md.querySelectorAll(".fk").forEach(x => x.classList.remove("fk")); });
    });
  }

  window.VOICE_ASK = { html, stepsHTML, runSteps, showErr, open, NAME, MUSIC_TIP };
})();
