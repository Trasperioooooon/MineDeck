// 全局设置 →「云服务器」，以及添加 / 编辑云服务器的表单（12-15 第一稿，同 cloud.html 一起画的）。样式在 settings-cloud.css，选择器带 sc 前缀。
// 这一类放不放进设置、放在哪，要作者定：草图里 settings.html 带 cloud=1 才多出这一类（排在「手机远程管理」后面），不带时设置页和原来一模一样。
// 外壳 cloud.html 的「管理云服务器…」打开的就是 settings.html?sec=cloud&cloud=1（放在框里）；表单 window.CLOUD_FORM 外壳也用（菜单里「添加云服务器…」、卡上「编辑连接」）。
//
// 这里（内容面板 868 × 658，里面一栏，圆角 18、内边距 16 / 20，同「手机远程管理」的栏）：
//   · 第一行：小标题「云服务器」和台数；右边一句安静的链接「还没装？看安装说明」（作者定第一版不替用户在 VPS 上装 MineDeck，只指到文档），
//     和一颗「添加」（这一页唯一的实心强调色键）。
//   · 下面一行一台，56 高、圆角 10（规范第三节「栏里的块一律圆角 10」）：云图标、名字（连着的后面一个绿色小方点）和地址（等宽）、连法、
//     「连接」（连着的叫「切换」）、「···」（编辑…、删除…）。整行不点，免得点到行就连上一台服务器。
//   · 一台都没有：栏正中一颗「添加云服务器」和那句链接（空态只给一个主行动，MASTER 第 8 节）。
//   · 删除：共用确认框，危险键；说清只删本机记的连接信息和凭据，不碰服务器上的 MineDeck。行往右划 32 像素淡掉再收起（规范第七节「清单加减」）。
// 表单（共用确认框的样子，600 宽）：
//   · 第一行「名称」（选填）和「连接方式」（分段：网址与访问密码 / SSH 通道，40 高，选中块滑过去）。下面跟着连接方式换，换的时候框的高度跟着平滑变。
//   · 网址与访问密码：地址、访问密码、「记住访问密码」（默认开；Windows 系统加密存在本机，同程序现在存 Key 的 secrets.json）。
//     地址写 http:// 而主机不是局域网地址时就地拦下：Linux 版公网上只收 https，明文连不上，也不该把密码明文发出去。
//   · SSH 通道：主机和 SSH 端口一行，用户名和「MineDeck 端口」一行（留空 = 连上以后在服务器上运行 minedeck url 读出来），认证方式（分段：密钥 / 密码）。
//     密钥：默认找 %USERPROFILE%\.ssh 里的 id_ed25519、id_rsa，右边文件夹按钮另选；有口令的密钥多一格「密钥口令」和「记住密钥口令」；
//     PuTTY 的 .ppk 认不出，就地说清要先转换。密码：「SSH 密码」和「记住 SSH 密码」。推荐用密钥（说明文档里写了为什么）。
//     草图里点文件夹按钮依次换成三把示例密钥：没口令的 id_ed25519、有口令的 id_rsa、PuTTY 的 server.ppk。
//   · 填错的照规范第九节：「保存并连接」看着灰、还能点，点了第一处填错的标红、晃一下、光标落过去；离开一格时那一格查一次，红字写在那一格小标题的右边。
(() => {
  Object.assign(window.EXTRA_ICONS = window.EXTRA_ICONS || {}, {
    cloud: '<path d="M4.5 12.5h7.3a2.7 2.7 0 0 0 .3-5.38A4 4 0 0 0 4.4 6.3a3.1 3.1 0 0 0 .1 6.2z"/>',
  });
  window.SETTINGS_SECS = window.SETTINGS_SECS || {};
  const esc = s => String(s ?? "").replace(/[&<>"]/g, c => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" })[c]);
  const $ = (s, r = document) => r.querySelector(s), $$ = (s, r = document) => [...r.querySelectorAll(s)];
  const D = () => window.CLOUD_DATA;
  const SLIDE = "cubic-bezier(.3, .7, .2, 1)", E_IN = "cubic-bezier(.4, 0, 1, 1)", E_OUT = "cubic-bezier(.2, .7, .2, 1)";
  // 在 cloud.html 的框里时，连接、切换交给外壳；单独打开 settings.html 时跳到 cloud.html
  const SHELL = () => { try { return window.parent !== window ? window.parent.CLOUD_SHELL || null : null; } catch { return null; } };
  const themeQ = (extra = {}) => { const qs = new URLSearchParams(location.search), q = new URLSearchParams(); ["theme", "scheme", "accent", "bg", "card"].forEach(k => qs.get(k) && q.set(k, qs.get(k))); Object.entries(extra).forEach(([k, v]) => q.set(k, v)); return q.toString(); };
  const VIA = { url: "网址与访问密码", ssh: "SSH 通道" };
  const DOC_TIP = "在浏览器中打开 MineDeck 文档中的 Linux 版安装说明";
  const DOC = `<a class="sc-doc" href="#" data-sc-act="doc" title="${DOC_TIP}"><i data-ic="link"></i>还没装？看安装说明</a>`;

  // ================= 设置 → 云服务器 =================
  // 在线与否：打开这一页时在后台探一次（同一页里不反复探）。网址连法调免登录的探针 /api/auth/probe（不算登录尝试，不会触发限制登录）；
  // SSH 连法只试 SSH 端口能不能连上、不登录（登录失败多了会被服务器的防护封掉），所以 SSH 的「在线」只说明机器和端口在，MineDeck 在不在要连上才知道。
  // 草图里先「检测中」0.8 秒，再出示例结果（东京、杭州在线，家里那台不在家、无法访问）；在外壳里已经连着的直接是「已连接」
  const PROBED = new Set();
  const probeOf = s => !PROBED.has(s.id) ? "wait" : (s.probe || (s.id === "home" ? "down" : "up"));
  function stHTML(s) {
    const live = SHELL()?.state(s.id) === "ok", p = probeOf(s);
    const [cls, txt, tip] = live ? ["ok", "已连接", "已在 MineDeck 中连接"]
      : p === "wait" ? ["warm", "检测中", ""]
      : p === "up" ? ["ok", "在线", s.via === "ssh" ? "SSH 端口可访问；服务器上的 MineDeck 是否在运行，连接后才能确认" : "服务器上的 MineDeck 可访问（未登录）"]
      : ["off", "无法访问", `打开此页时检测，无法访问${s.via === "ssh" ? " SSH 端口" : "服务器上的 MineDeck"}`];
    return `<span class="sc-st ${cls}"${tip ? ` title="${esc(tip)}"` : ""}><i></i>${txt}</span>`;
  }
  function rowHTML(s) {
    const st = SHELL()?.state(s.id) || "", on = st === "ok";
    return `<div class="sc-row" data-id="${esc(s.id)}"><span class="sc-ic"><i data-ic="cloud"></i></span>`
      + `<div class="sc-tx"><div class="sc-nm"><span>${esc(s.name)}</span></div><div class="sc-ad">${esc(D().addr(s))}</div></div>`
      + `<span class="sc-via">${VIA[s.via]}</span>${stHTML(s)}`
      + `<button type="button" class="sc-b" data-sc-act="open"${on ? ` title="切换到这台云服务器"` : ""}>${on ? "切换" : "连接"}</button>`
      + `<button type="button" class="sc-ib" data-sc-act="more" title="更多" aria-label="更多" aria-haspopup="menu"><i data-ic="more"></i></button></div>`;
  }
  function listHTML() {
    const L = D().list;
    if (!L.length) return `<div class="sc-empty"><button type="button" class="sc-add" data-sc-act="add"><i data-ic="plus"></i>添加云服务器</button>${DOC}</div>`;
    return `<div class="sc-hd"><span class="sc-lb"><span title="在 MineDeck 窗口中直接管理装在云服务器（VPS）或其他电脑上的 MineDeck；切换后，整个界面即为那台的界面">云服务器</span></span>`
      + `<span class="sc-n">${L.length}</span><span class="sp"></span>${DOC}<button type="button" class="sc-add" data-sc-act="add"><i data-ic="plus"></i>添加</button></div>`
      + `<div class="sc-lw"><div class="list sc-list">${L.map(rowHTML).join("")}</div><span class="thumb"></span></div>`;
  }
  let C = null;
  const root = () => document.querySelector(".cp > .sc:not(.fade-out)");
  function html(ctx) { C = ctx; return `<div class="sc"><section class="sc-col">${listHTML()}</section></div>`; }
  function mount(ctx) {
    C = ctx; const r = root(); if (!r) return;
    r.addEventListener("click", onClick);
    const w = $(".sc-lw", r); if (w) ctx.thinBar(w);
    probeAll();
  }
  // 探完换那一格：旧字淡出、新字淡进（逐项换）
  function probeAll() {
    const todo = D().list.filter(s => !PROBED.has(s.id)); if (!todo.length) return;
    setTimeout(() => {
      todo.forEach(s => {
        PROBED.add(s.id);
        const old = document.querySelector(`.sc-row[data-id="${CSS.escape(s.id)}"] .sc-st`); if (!old) return;
        const box = document.createElement("div"); box.innerHTML = stHTML(s); const el = box.firstElementChild;
        old.animate([{ opacity: 1 }, { opacity: 0 }], { duration: 90, easing: E_IN, fill: "forwards" }).onfinish = () => {
          old.replaceWith(el); el.animate([{ opacity: 0, transform: "translateY(5px)" }, { opacity: 1, transform: "none" }], { duration: 220, easing: E_OUT });
        };
      });
    }, 800);
  }
  // 整栏重画（加了第一台、删光了）：旧的淡掉、新的淡进来；只是多一行时新的那一行从下面淡进来
  function repaint(added) {
    const r = root(); if (!r) return;
    const col = $(".sc-col", r), hadList = !!$(".sc-list", col);
    if (hadList && added && D().list.length > 1) {
      const row = document.createElement("div"); row.innerHTML = rowHTML(D().find(added)); const el = row.firstElementChild;
      window.KIT.hydrate(el); $(".sc-list", col).appendChild(el); $(".sc-n", col).textContent = D().list.length;
      el.animate([{ opacity: 0, transform: "translateY(5px)" }, { opacity: 1, transform: "none" }], { duration: 220, easing: E_OUT });
      $(".sc-lw", col)._paint?.(); probeAll(); return;
    }
    col.innerHTML = listHTML(); window.KIT.hydrate(col);
    col.firstElementChild?.animate([{ opacity: 0, transform: "translateY(5px)" }, { opacity: 1, transform: "none" }], { duration: 220, easing: E_OUT });
    const w = $(".sc-lw", col); if (w) C?.thinBar(w);
    probeAll();
  }
  function repaintRow(id) {
    const old = document.querySelector(`.sc-row[data-id="${CSS.escape(id)}"]`), s = D().find(id); if (!old || !s) return;
    const box = document.createElement("div"); box.innerHTML = rowHTML(s); const el = box.firstElementChild; window.KIT.hydrate(el);
    old.replaceWith(el);
  }
  function openServer(id) {
    const sh = SHELL();
    if (sh) sh.open(id); else location.href = `cloud.html?${themeQ({ srv: id })}`;
  }
  async function onClick(e) {
    const b = e.target.closest("[data-sc-act]"); if (!b) return;
    const row = b.closest(".sc-row"), id = row?.dataset.id;
    switch (b.dataset.scAct) {
      case "doc": e.preventDefault(); break;
      case "add": {
        const r = await formOpen(null); if (!r) return;
        repaint(r.server.id); SHELL()?.changed();
        if (r.connect) openServer(r.server.id);
        break;
      }
      case "open": openServer(id); break;
      case "more": openMore(b, id); break;
    }
  }
  // 「···」菜单：编辑…、删除…（同共用件页的下拉菜单）
  let dm = null;
  function openMore(btn, id) {
    if (dm && dm._btn === btn) { closeMore(); return; }
    closeMore(true);
    const m = dm = Object.assign(document.createElement("div"), { className: "sc-dm enter" });
    m.setAttribute("role", "menu");
    m.innerHTML = `<div class="sc-it" role="menuitem" data-k="edit"><i data-ic="doc"></i><span>编辑…</span></div><div class="sc-it dgr" role="menuitem" data-k="del"><i data-ic="trash"></i><span>删除…</span></div>`;
    window.KIT.hydrate(m); document.body.appendChild(m);
    const r = btn.getBoundingClientRect();
    m.style.left = Math.round(r.right - m.offsetWidth + 4) + "px"; m.style.top = Math.round(r.bottom + 6) + "px";
    m._btn = btn; btn.classList.add("open");
    m.addEventListener("click", async e => {
      const it = e.target.closest(".sc-it"); if (!it) return;
      closeMore();
      if (it.dataset.k === "edit") { const res = await formOpen(D().find(id)); if (res) { repaintRow(id); SHELL()?.changed(); } }
      else delServer(id);
    });
  }
  function closeMore(now) {
    if (!dm) return; const m = dm; dm = null; m._btn?.classList.remove("open");
    if (now) { m.remove(); return; }
    m.classList.remove("enter"); m.classList.add("leave"); setTimeout(() => m.remove(), 90);
  }
  document.addEventListener("pointerdown", e => { if (dm && !e.target.closest?.(".sc-dm") && !e.target.closest?.('[data-sc-act="more"]')) closeMore(); }, true);
  document.addEventListener("keydown", e => { if (e.key === "Escape" && dm) closeMore(); });
  document.addEventListener("scroll", () => closeMore(true), true);
  async function delServer(id) {
    const s = D().find(id); if (!s) return;
    const live = SHELL()?.state(id) === "ok";
    const k = await window.KIT.confirm({ ic: "trash", tone: "dgr", title: `删除云服务器「${esc(s.name)}」`,
      body: `将删除本机保存的连接信息和凭据，不影响服务器上的 MineDeck。${live ? "当前连接将断开。" : ""}`,
      btns: [{ k: "cancel", label: "取消" }, { k: "del", label: "删除", tone: "dgr" }] });
    if (k !== "del") return;
    D().remove(id); SHELL()?.removed(id);
    const row = document.querySelector(`.sc-row[data-id="${CSS.escape(id)}"]`);
    if (!row || !D().list.length) { repaint(); return; }
    row.animate([{ opacity: 1, transform: "none" }, { opacity: 0, transform: "translateX(32px)" }], { duration: 180, easing: E_IN, fill: "forwards" }).onfinish = () => {
      const h = row.offsetHeight;
      row.animate([{ height: h + "px", marginTop: "0px" }, { height: "0px", marginTop: "-2px" }], { duration: 180, easing: SLIDE, fill: "forwards" }).onfinish = () => {
        row.remove(); const n = document.querySelector(".sc-n"); if (n) n.textContent = D().list.length; document.querySelector(".sc-lw")?._paint?.();
      };
    };
  }
  window.SETTINGS_SECS.cloud = { html, mount };

  // ================= 添加 / 编辑的表单 =================
  const KEYS = [
    { path: "C:\\Users\\steve\\.ssh\\id_ed25519" },
    { path: "C:\\Users\\steve\\.ssh\\id_rsa", enc: true },
    { path: "C:\\Users\\steve\\Documents\\server.ppk", ppk: true },
  ];
  const keyOf = p => KEYS.find(k => k.path === p) || { path: p };
  // 局域网、私有组网的地址（这些可以用 http://；同 Linux 版 lan 模式放行的那几段）
  const isPrivateHost = h => /^(localhost|127\.|10\.|192\.168\.|169\.254\.)/i.test(h) || /^172\.(1[6-9]|2\d|3[01])\./.test(h) || /^100\.(6[4-9]|[7-9]\d|1[01]\d|12[0-7])\./.test(h)
    || /\.local$/i.test(h) || /^[a-z0-9-]+$/i.test(h);
  const portOk = v => v === "" || (/^\d{1,5}$/.test(v) && +v >= 1 && +v <= 65535);
  function check(F) { // 返回 [{ k, msg }]，按表单从上到下的顺序
    const bad = [], v = F.v;
    if (v.via === "url") {
      const u = v.url.trim();
      if (!u) bad.push({ k: "url", msg: "请填写地址" });
      else {
        const m = /^(https?):\/\/(\[[0-9a-f:]+\]|[^\s/:?#]+)(:\d{1,5})?\/?$/i.exec(u);
        if (!m) bad.push({ k: "url", msg: "地址格式不正确" });
        else if (m[1].toLowerCase() === "http" && !isPrivateHost(m[2])) bad.push({ k: "url", msg: "公网地址须使用 https://" });
        else if (m[3] && !portOk(m[3].slice(1))) bad.push({ k: "url", msg: "端口应为 1～65535" });
      }
      if (!F.edit && !v.pw) bad.push({ k: "pw", msg: "请填写访问密码" });
    } else {
      if (!v.host.trim()) bad.push({ k: "host", msg: "请填写主机" });
      else if (/[\s/@]/.test(v.host.trim())) bad.push({ k: "host", msg: "只填主机名或 IP" });
      if (!portOk(String(v.sshPort).trim())) bad.push({ k: "sshPort", msg: "1～65535" });
      if (!v.user.trim()) bad.push({ k: "user", msg: "请填写用户名" });
      if (!portOk(String(v.mdPort).trim())) bad.push({ k: "mdPort", msg: "1～65535" });
      if (v.auth === "key") {
        const k = keyOf(v.key);
        if (k.ppk) bad.push({ k: "key", msg: "不支持 .ppk，请先转换为 OpenSSH 格式" });
        else if (k.enc && !v.pass && !(F.edit && F.orig?.passSaved)) bad.push({ k: "pass", msg: "请填写密钥口令" });
      } else if (!F.edit && !v.sshpw) bad.push({ k: "sshpw", msg: "请填写 SSH 密码" });
    }
    return bad;
  }
  const fld = (k, label, input, cls = "", tip = "") => `<label class="sc-f ${cls}" data-f="${k}"><span class="sc-flb"><span${tip ? ` title="${esc(tip)}"` : ""}>${label}</span><span class="sc-msg"></span></span>${input}</label>`;
  const inp = (k, v, ph, extra = "") => `<input class="sc-in${extra.includes("mono") ? " mono" : ""}" data-k="${k}" value="${esc(v)}" placeholder="${esc(ph)}" spellcheck="false" autocomplete="off"${extra.replace("mono", "")}>`;
  const tg = (k, label, on, tip) => `<button type="button" class="sc-tg${on ? " on" : ""}" role="switch" aria-checked="${!!on}" data-tg="${k}" title="${esc(tip)}"><span class="sc-sw"></span><span>${label}</span></button>`;
  const seg = (k, opts, val, label, tips = {}) => `<div class="sc-seg" role="radiogroup" aria-label="${label}" data-seg="${k}"><span class="sc-sgl"></span>`
    + opts.map(([v, t]) => `<button type="button" role="radio" aria-checked="${v === val}" class="${v === val ? "on" : ""}" data-v="${v}"${tips[v] ? ` title="${esc(tips[v])}"` : ""}>${t}</button>`).join("") + `</div>`;
  const REM_PW = "使用 Windows 系统加密保存在本机，仅当前 Windows 用户可解密。关闭后，登录状态过期时（服务器上 7 天未使用或满 30 天）需重新输入";
  function urlPane(F) {
    const v = F.v;
    return `<div class="sc-pane" data-pane="url">`
      + fld("url", "地址", inp("url", v.url, "https://203.0.113.10:27333", " mono"), "", "服务器上运行 minedeck setup 后显示的访问地址；公网地址须为 https://")
      + fld("pw", "访问密码", `<input class="sc-in" type="password" data-k="pw" placeholder="${F.edit && F.orig?.remember ? "已保存（留空不修改）" : "服务器上 MineDeck 的访问密码"}" autocomplete="new-password" spellcheck="false">`)
      + tg("remember", "记住访问密码", v.remember, REM_PW) + `</div>`;
  }
  function keySub(F) {
    const v = F.v, k = keyOf(v.key);
    return `<div class="sc-f" data-f="key"><span class="sc-flb"><span title="默认使用 %USERPROFILE%\\.ssh 中的 id_ed25519 或 id_rsa；支持 OpenSSH 格式的私钥">密钥文件</span><span class="sc-msg"></span></span>`
      + `<div class="sc-path${k.ppk ? " bad" : ""}" data-k="key" tabindex="-1"><span class="mono">${esc(v.key)}</span><button type="button" class="sc-ib" data-sc-pick title="选择密钥文件" aria-label="选择密钥文件"><i data-ic="folder"></i></button></div></div>`
      + (k.enc ? `<div class="sc-r2 sc-encrow">${fld("pass", "密钥口令", `<input class="sc-in" type="password" data-k="pass" placeholder="${F.edit && F.orig?.passSaved ? "已保存（留空不修改）" : "此密钥设有口令"}" autocomplete="off">`)}`
        + `<div class="sc-tgcell">${tg("remPass", "记住密钥口令", v.remPass, "使用 Windows 系统加密保存在本机，仅当前 Windows 用户可解密")}</div></div>` : "");
  }
  function sshPane(F) {
    const v = F.v;
    return `<div class="sc-pane" data-pane="ssh">`
      + `<div class="sc-r2">${fld("host", "主机", inp("host", v.host, "203.0.113.10", " mono"))}${fld("sshPort", "SSH 端口", inp("sshPort", v.sshPort, "22", " mono inputmode=numeric"), "sc-narrow")}</div>`
      + `<div class="sc-r2">${fld("user", "用户名", inp("user", v.user, "root"), "", "登录服务器的 SSH 用户。用 root 或可免密 sudo 的用户时，连接后会自动读取 MineDeck 的本机令牌")}`
      + `${fld("mdPort", "MineDeck 端口", inp("mdPort", v.mdPort, "自动", " mono inputmode=numeric"), "sc-narrow", "服务器上 MineDeck 监听的本机端口。留空时，连接后在服务器上运行 minedeck url 读取")}</div>`
      + `<div class="sc-f"><span class="sc-flb"><span>认证方式</span></span>${seg("auth", [["key", "密钥"], ["password", "密码"]], v.auth, "认证方式", { key: "推荐：私钥只留在这台电脑上", password: "SSH 登录密码" })}</div>`
      + `<div class="sc-sub" data-sub="auth">${v.auth === "key" ? keySub(F) : pwSub(F)}</div></div>`;
  }
  const pwSub = F => `<div class="sc-r2 sc-encrow">${fld("sshpw", "SSH 密码", `<input class="sc-in" type="password" data-k="sshpw" placeholder="${F.edit && F.orig?.remember ? "已保存（留空不修改）" : "服务器的 SSH 登录密码"}" autocomplete="off">`)}`
    + `<div class="sc-tgcell">${tg("remember", "记住 SSH 密码", F.v.remember, "使用 Windows 系统加密保存在本机，仅当前 Windows 用户可解密。SSH 密码通常可登录整台服务器，请谨慎保存")}</div></div>`;

  function formOpen(s) {
    return new Promise(done => {
      const edit = !!s;
      const F = { edit, orig: s, shown: new Set(), v: {
        name: s?.name || "", via: s?.via || "url", url: s?.url || "", pw: "", remember: s ? !!s.remember : true,
        host: s?.host || "", sshPort: s?.sshPort ?? 22, user: s?.user || "root", mdPort: s?.mdPort || "", auth: s?.auth || "key",
        key: s?.key || KEYS[0].path, pass: "", remPass: true, sshpw: "",
      } };
      const mk = document.createElement("div"); mk.className = "kit-mask enter";
      mk.innerHTML = `<div class="kit-md sc-form" role="dialog" aria-modal="true" aria-label="${edit ? "编辑云服务器" : "添加云服务器"}" style="--w:600px"><div class="kit-mc">`
        + `<div class="kit-mh"><span class="kit-mi"><i data-ic="cloud"></i></span><h3>${edit ? "编辑云服务器" : "添加云服务器"}</h3></div>`
        + `<div class="sc-fb"><div class="sc-r2 sc-top">${fld("name", "名称", inp("name", F.v.name, "选填，留空时显示地址"))}`
        + `<div class="sc-f sc-fvia"><span class="sc-flb"><span>连接方式</span></span>${seg("via", [["url", "网址与访问密码"], ["ssh", "SSH 通道"]], F.v.via, "连接方式",
          { url: "与在浏览器中打开时相同：输入地址和访问密码登录。服务器上的管理端口需对公网开放（须 HTTPS）", ssh: "经 SSH 加密通道连到服务器本机的管理端口，管理端口无须对公网开放；需要 SSH 登录权限" })}</div></div>`
        + `<div class="sc-panes">${F.v.via === "url" ? urlPane(F) : sshPane(F)}</div>${edit ? "" : `<div class="sc-foot">${DOC}</div>`}</div></div>`
        + `<div class="kit-ma"><button type="button" class="kit-b" data-k="cancel">取消</button><button type="button" class="kit-b acc" data-k="ok">${edit ? "保存" : "保存并连接"}</button></div></div>`;
      window.KIT.hydrate(mk); document.body.appendChild(mk);
      const prevFocus = document.activeElement;
      const md = $(".kit-md", mk), ok = $('[data-k="ok"]', mk);
      requestAnimationFrame(() => { $$(".sc-seg", mk).forEach(g => placeSeg(g, true)); });
      const end = res => {
        if (mk.classList.contains("leave")) return;
        mk.classList.remove("enter"); mk.classList.add("leave"); setTimeout(() => mk.remove(), 140);
        prevFocus?.focus?.({ preventScroll: true }); done(res);
      };
      // 灰不灰、悬停说什么、点了标红哪一处（kit.js 第 9 条）；红字只给「离开过的格」和「点过一次灰键以后的全部」
      const paint = () => {
        const bad = check(F);
        $$(".sc-f[data-f]", mk).forEach(f => {
          const b = bad.find(x => x.k === f.dataset.f), show = b && (F.shown.has(f.dataset.f) || F.all);
          f.classList.toggle("bad", !!show); const m = $(".sc-msg", f); if (m) m.textContent = show ? b.msg : "";
        });
        if (bad.length) { ok.setAttribute("aria-disabled", "true"); ok.dataset.hold = bad[0].msg; ok.dataset.holdTarget = `.kit-mask .sc-f[data-f="${bad[0].k}"] .sc-in, .kit-mask .sc-f[data-f="${bad[0].k}"] .sc-path`; }
        else { ok.removeAttribute("aria-disabled"); delete ok.dataset.hold; delete ok.dataset.holdTarget; }
      };
      ok.addEventListener("pointerdown", () => { if (ok.getAttribute("aria-disabled") === "true") { F.all = true; paint(); } });
      ok.addEventListener("keydown", e => { if ((e.key === "Enter" || e.key === " ") && ok.getAttribute("aria-disabled") === "true") { F.all = true; paint(); } });
      mk.addEventListener("input", e => { const k = e.target.dataset?.k; if (!k) return; F.v[k] = e.target.value; paint(); });
      mk.addEventListener("focusout", e => { const f = e.target.closest?.(".sc-f[data-f]"); if (f && e.target.matches(".sc-in")) { F.shown.add(f.dataset.f); paint(); } });
      mk.addEventListener("keydown", e => {
        if (e.key === "Escape") { e.preventDefault(); e.stopPropagation(); end(null); }
        if (e.key === "Enter" && e.target.matches?.(".sc-in")) { e.preventDefault(); ok.click(); }
      });
      mk.addEventListener("click", e => {
        if (e.target === mk) { end(null); return; }
        const kb = e.target.closest("[data-k]");
        if (kb?.dataset.k === "cancel") { end(null); return; }
        if (kb?.dataset.k === "ok") { // 灰着时 kit.js 已经在捕获阶段拦下，走到这里就是能存
          const v = F.v, id = s?.id || D().newId();
          const nameOr = v.name.trim() || (v.via === "url" ? (() => { try { return new URL(v.url.trim()).hostname; } catch { return v.url.trim(); } })() : v.host.trim());
          const srv = v.via === "url"
            ? { id, name: nameOr, via: "url", url: v.url.trim().replace(/\/$/, ""), remember: v.remember, tls: /^https:/i.test(v.url) ? "self" : "none" }
            : { id, name: nameOr, via: "ssh", host: v.host.trim(), sshPort: +v.sshPort || 22, user: v.user.trim(), auth: v.auth, key: v.key, mdPort: String(v.mdPort).trim(),
                remember: v.auth === "password" ? v.remember : true, passSaved: v.auth === "key" && keyOf(v.key).enc && v.remPass ? true : undefined };
          D().put(srv); end({ server: srv, connect: !edit }); return;
        }
        const sg = e.target.closest(".sc-seg button[data-v]");
        if (sg) { pickSeg(sg); return; }
        const t = e.target.closest(".sc-tg[data-tg]");
        if (t) { const on = !t.classList.contains("on"); t.classList.toggle("on", on); t.setAttribute("aria-checked", on); F.v[t.dataset.tg] = on; return; }
        if (e.target.closest("[data-sc-pick]")) { // 草图：依次换成下一把示例密钥（程序里是系统的选文件对话框）
          const i = KEYS.findIndex(k => k.path === F.v.key); F.v.key = KEYS[(i + 1) % KEYS.length].path;
          F.shown.add("key"); swapSub(); return;
        }
        if (e.target.closest('[data-sc-act="doc"]')) e.preventDefault();
      });
      // 分段：选中块滑过去（0.32 秒），换连接方式 / 认证方式时下面那一块换掉、框的高度平滑变
      function placeSeg(g, instant) {
        const on = $("button.on", g), hl = $(".sc-sgl", g); if (!on || !hl) return;
        if (instant) hl.style.transition = "none";
        hl.style.width = on.offsetWidth + "px"; hl.style.transform = `translateX(${on.offsetLeft - 3}px)`;
        if (instant) { void hl.offsetWidth; hl.style.transition = ""; }
      }
      function pickSeg(b) {
        const g = b.closest(".sc-seg"), k = g.dataset.seg; if (b.classList.contains("on")) return;
        $$("button", g).forEach(x => { const on = x === b; x.classList.toggle("on", on); x.setAttribute("aria-checked", on); });
        placeSeg(g); F.v[k] = b.dataset.v;
        if (k === "via") swapPane(); else swapSub();
      }
      function morph(box, html, after) { // 旧的淡出（0.09 秒），框的高度跟着新内容平滑变（0.32 秒），新的淡进来（0.22 秒）
        const fb = $(".sc-fb", mk), h0 = fb.offsetHeight;
        box.animate([{ opacity: 1 }, { opacity: 0 }], { duration: 90, easing: E_IN, fill: "forwards" }).onfinish = () => {
          box.getAnimations().forEach(a => a.cancel());
          box.innerHTML = html; window.KIT.hydrate(box); after?.();
          const h1 = fb.offsetHeight;
          if (h0 !== h1) fb.animate([{ height: h0 + "px" }, { height: h1 + "px" }], { duration: 320, easing: SLIDE });
          box.animate([{ opacity: 0, transform: "translateY(5px)" }, { opacity: 1, transform: "none" }], { duration: 220, easing: E_OUT });
          paint();
        };
      }
      function swapPane() { const box = $(".sc-panes", mk); morph(box, F.v.via === "url" ? urlPane(F) : sshPane(F), () => $$(".sc-seg", box).forEach(g => placeSeg(g, true))); }
      function swapSub() { const box = $('.sc-sub[data-sub="auth"]', mk); morph(box, F.v.auth === "key" ? keySub(F) : pwSub(F)); }
      paint();
      setTimeout(() => (edit ? null : $('[data-k="name"]', mk))?.focus({ preventScroll: true }), 60);
      void md;
    });
  }
  window.CLOUD_FORM = { open: formOpen };
})();
