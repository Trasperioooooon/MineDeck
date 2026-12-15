// 「云服务器」外壳草图（12-15 第一稿；作者 12-15 要的：在 Windows 版里直接管 VPS 上的 MineDeck，不弹新窗口，同一个窗口里切换）。
// 样式在 cloud.css，示例数据在 cloud-data.js，添加 / 编辑的表单和「设置 → 云服务器」在 settings-cloud.js。说明文档：docs/计划/2026-12-15-云服务器连接-草图说明.md。
//
// 主方案（?ui 不带）：同一个窗口里切换。
//   · 标题栏还是本机这一条（左边小图标、右边窗口三键），小图标右边多一颗「现在管的是哪台」：本机时是淡字「本机 ▾」；
//     换到云服务器以后是强调色浅底的「☁ 东京 VPS ■ ▾」，小方点是连接状态。点开是一张菜单：本机、各台云服务器（后面是地址，连着的带绿点）、
//     「添加云服务器…」「管理云服务器…」（后者回到本机，打开「设置 → 云服务器」）。一台都没加过时这颗不出现，入口只在设置里（要作者定）。
//   · 换到云服务器以后，标题栏下面整块就是那台 VPS 上 MineDeck 的界面（它自己的底部胶囊、设置、首页，全是那台的）；
//     本机那一页不卸掉，切回来马上就是原样。草图里两边都是框（iframe）里放现成的草图页：本机放 home.html，云服务器默认放「空的首页」
//     （刚装好、还没建服务器的 VPS），左下角能换成首页或联机页（联机页是 detail.html?host=vps：云服务器上的「直连」一块和安全组那句话）。
//   · 还没连上、连不上、要用户拿主意时，标题栏下面换成一张卡（样子同共用确认框），说清是哪一步、要用户做什么；这些都是本机这边画的，
//     不指望远端那一页（远端可能根本连不上，也可能版本太老）。
//   · 连上以后又断了：远端那一页留着，盖一层暗色，顶上一条「连接已中断，正在重新连接」，带「立即重连」「切回本机」。
// 对照版（?ui=tabs）：窗口里的标签页。标题栏小图标右边一排标签：「本机」固定在最前、关不掉；每开一台云服务器多一张，悬停出 ×；
//   最后一颗 ＋：没开着的几台、「添加云服务器…」「管理云服务器…」。每张标签各留各的样子。两种做法的比较在 cloud-compare.html 和说明文档。
//
// 草图参数：
//   ui=tabs                对照版（标签页）
//   srv=tokyo|hz|home      现在管的是哪台（不带 = 本机）；tokyo 是网址加访问密码（自签证书），hz 是 SSH 通道，home 是局域网里的明文网址
//   st=…                   那台的连接状态（不带 = 连上了）：connecting 连接中、unreachable 连不上、badpw 密码错、banned 被临时限制登录、
//                          cert-new 第一次核对证书指纹、cert-changed 证书指纹变了、hostkey-new 第一次核对 SSH 主机密钥、hostkey-changed 主机密钥变了、
//                          ssh-auth SSH 认证失败、ssh-token 读不到本机令牌、old 服务器上的 MineDeck 太老、lost 连上以后断了
//   rv=home|full|net|storage  远端那一页放什么：空的首页（默认）、有服务器的首页、联机页（云服务器上的样子）、设置 → 存储位置（远程管理员改不了的样子）
//   lv=settings            本机这边打开「设置 → 云服务器」（不带 = 首页）
//   none=1                 一台云服务器都没加过（标题栏那颗不出现）
//   open=tokyo,hz          对照版里开着哪几张标签（不带时只开 srv 那一张）
//   menu=1                 一打开就展开菜单（截图用）
// 草图里的连接是假的：「连接中」每一步 0.65 秒，走完算连上；从地址栏直接打开 st=connecting 时停在第二步。
(() => {
  const QS = new URLSearchParams(location.search);
  const $ = (s, r = document) => r.querySelector(s), $$ = (s, r = document) => [...r.querySelectorAll(s)];
  const esc = s => String(s ?? "").replace(/[&<>"]/g, c => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" })[c]);
  const D = window.CLOUD_DATA;
  const UI = QS.get("ui") === "tabs" ? "tabs" : "switch";
  const NONE = QS.get("none") === "1";
  if (QS.get("embed")) document.documentElement.classList.add("cl-embed"); // 放在对比页的框里：草图切换条收起来
  const servers = () => NONE ? [] : D.list;
  const srvOf = id => NONE ? null : D.find(id);
  const THEME = ["theme", "scheme", "accent", "bg", "card"];
  const themeQ = (extra = {}) => { const q = new URLSearchParams(); THEME.forEach(k => QS.get(k) && q.set(k, QS.get(k))); Object.entries(extra).forEach(([k, v]) => v != null && q.set(k, v)); return q.toString(); };

  // ---- 框里放哪张草图 ----
  let RV = ["home", "full", "net", "storage"].includes(QS.get("rv")) ? QS.get("rv") : "home";
  let LV = QS.get("lv") === "settings" ? "settings" : "home";
  const remoteSrc = () => RV === "storage" ? `settings.html?${themeQ({ sec: "storage", host: "vps" })}` : RV === "net" ? `detail.html?${themeQ({ kind: "forge", tab: "net", host: "vps" })}` : RV === "full" ? `home.html?${themeQ()}` : `home.html?${themeQ({ empty: "1" })}`;
  const localSrc = () => LV === "settings" ? `settings.html?${themeQ({ sec: "cloud", cloud: "1" })}` : `home.html?${themeQ()}`;

  // ---- 每台的连接状态：id → { st, view, at（连接中走到第几步）, timer } ----
  const ST = ["connecting", "unreachable", "badpw", "banned", "cert-new", "cert-changed", "hostkey-new", "hostkey-changed", "ssh-auth", "ssh-token", "old", "lost"];
  const T = new Map();
  let cur = "local";
  let OPEN = []; // 对照版：开着的云服务器标签（本机那张不在里面）
  const ensure = id => { if (!T.has(id)) T.set(id, { st: "", view: null, at: 0, timer: 0 }); return T.get(id); };
  // 小方点：连上了绿；连接中、断了重连中、等用户核对（指纹、粘令牌）黄；别的错误红
  const dotOf = st => st === "ok" ? "ok" : ["connecting", "lost", "cert-new", "hostkey-new", "ssh-token"].includes(st) ? "warm" : st ? "bad" : "";
  const kind = s => s.via === "ssh" ? "ssh" : /^https:/i.test(s.url) ? "https" : "http";
  const stepsOf = s => kind(s) === "ssh" ? ["建立 SSH 连接", "读取本机令牌", "打开管理页"] : kind(s) === "https" ? ["连接服务器", "核对证书", "登录"] : ["连接服务器", "登录"];
  // 状态只对某种连法有：草图切换条点了它而现在这台不是那种连法时，换到列表里第一台是那种连法的
  const fits = (st, s) => {
    if (["cert-new", "cert-changed"].includes(st)) return kind(s) === "https";
    if (["hostkey-new", "hostkey-changed", "ssh-auth", "ssh-token"].includes(st)) return kind(s) === "ssh";
    if (["badpw", "banned"].includes(st)) return s.via === "url";
    return true;
  };

  // ================= 连接（草图里是假的：一步 0.65 秒） =================
  function connect(id, from = 0, hold = false) {
    const s = srvOf(id); if (!s) return;
    const t = ensure(id); clearTimeout(t.timer);
    t.at = from; setSt(id, "connecting");
    if (hold) return;
    const n = stepsOf(s).length;
    const tick = () => {
      if (t.st !== "connecting") return;
      if (++t.at >= n) { setSt(id, "ok"); return; }
      paintSteps(id); t.timer = setTimeout(tick, 650);
    };
    t.timer = setTimeout(tick, 650);
  }
  function setSt(id, st) {
    const t = ensure(id); if (st !== "connecting") clearTimeout(t.timer);
    t.st = st;
    if (t.view) paintView(id);
    paintWhere(); syncURL();
  }

  // ================= 内容：每台一块 .cl-view，换台时淡出淡进 =================
  function viewOf(id) {
    const t = id === "local" ? (T.get("local") || T.set("local", { st: "ok", view: null }).get("local")) : ensure(id);
    if (t.view) return t.view;
    const v = t.view = document.createElement("div"); v.className = "cl-view"; v.hidden = true; v.dataset.id = id;
    $("#stage").appendChild(v);
    if (id === "local") v.appendChild(mkFrame(localSrc(), "本机的 MineDeck")); else if (t.st) paintView(id); // 还没开始连的，由 connect 画
    return v;
  }
  function mkFrame(src, title) {
    const f = document.createElement("iframe"); f.src = src; f.title = title;
    // 框里那一页自己的草图切换条（左下角那条）收起来，免得和这一页的叠在一起；它标题栏里那条本来就被这里的标题栏盖着
    f.addEventListener("load", () => { try { const d = f.contentDocument, x = d.createElement("style"); x.textContent = ".sk, .sk2, #sk, #sk2, body > .tip { display: none !important; }"; d.head.appendChild(x); } catch { /* 不同源时管不着 */ } });
    return f;
  }
  function paintView(id) {
    const t = T.get(id), v = t.view, s = srvOf(id); if (!v || !s) return;
    if (t.st === "ok" || t.st === "lost") {
      if (!$("iframe", v)) v.prepend(mkFrame(remoteSrc(), `${s.name} 上的 MineDeck`));
      const card = $(".cl-state", v); if (card) leaveEl(card);
      const lost = $(".cl-lost", v);
      if (t.st === "lost" && !lost) { const el = document.createElement("div"); el.className = "cl-lost"; el.innerHTML = lostHTML(s); KIT.hydrate(el); v.appendChild(el); el.animate([{ opacity: 0 }, { opacity: 1 }], { duration: 220, easing: "cubic-bezier(.2, .7, .2, 1)" }); }
      if (t.st !== "lost" && lost) leaveEl(lost);
      return;
    }
    $(".cl-lost", v)?.remove();
    const old = $(".cl-state:not(.going)", v);
    const el = document.createElement("div"); el.className = "cl-state"; el.innerHTML = cardHTML(id); KIT.hydrate(el);
    v.appendChild(el); mountCard(id, el);
    const card = $(".cl-card", el);
    if (old) { // 逐项换：旧卡往上 5 像素淡掉（0.09 秒），新卡从下面 5 像素淡进来（0.22 秒）
      old.classList.add("going"); old.style.zIndex = 1;
      $(".cl-card", old).animate([{ opacity: 1, transform: "none" }, { opacity: 0, transform: "translateY(-5px)" }], { duration: 90, easing: "cubic-bezier(.4, 0, 1, 1)", fill: "forwards" }).onfinish = () => old.remove();
      card.animate([{ opacity: 0, transform: "translateY(5px)" }, { opacity: 1, transform: "none" }], { duration: 220, delay: 60, easing: "cubic-bezier(.2, .7, .2, 1)", fill: "backwards" });
    }
  }
  const leaveEl = el => { if (el.classList.contains("going")) return; el.classList.add("going"); el.animate([{ opacity: 1 }, { opacity: 0 }], { duration: 160, easing: "cubic-bezier(.4, 0, 1, 1)", fill: "forwards" }).onfinish = () => el.remove(); };
  function show(id, prev) {
    const nv = viewOf(id), pv = prev != null ? T.get(prev)?.view : null;
    if (pv && pv !== nv) {
      pv.classList.remove("fade-in"); pv.classList.add("fade-out");
      setTimeout(() => { pv.hidden = true; pv.classList.remove("fade-out"); }, 90);
      setTimeout(() => { nv.hidden = false; nv.classList.add("fade-in"); setTimeout(() => nv.classList.remove("fade-in"), 240); }, 90);
    } else nv.hidden = false;
  }
  function go(id) {
    closeMenu(true);
    if (id !== "local" && !srvOf(id)) return;
    if (id === cur) { if (id === "local" && LV === "settings") reloadLocal(); return; }
    const prev = cur; cur = id;
    if (id !== "local") {
      const t = ensure(id);
      if (UI === "tabs" && !OPEN.includes(id)) OPEN.push(id);
      if (!t.st) { viewOf(id); connect(id); }
    }
    show(id, prev); paintWhere(); paintSk2(); syncURL();
  }
  function reloadLocal() { const v = T.get("local")?.view, f = v && $("iframe", v); if (f && !f.src.endsWith(localSrc())) f.src = localSrc(); }
  function manage() { LV = "settings"; reloadLocal(); go("local"); syncURL(); paintSk2(); }
  // 从卡上「切回本机」、连接中「取消」：这一台的连接丢掉（草图里就是把这一块删了，下次点它重新连）；对照版顺手关掉那张标签
  function drop(id) {
    const t = T.get(id); if (!t) return;
    clearTimeout(t.timer);
    if (UI === "tabs") OPEN = OPEN.filter(x => x !== id);
    if (cur === id) { cur = "local"; show("local", id); }
    T.delete(id); setTimeout(() => t.view?.remove(), 120);
    paintWhere(); paintSk2(); syncURL();
  }
  async function addNew() {
    closeMenu(true);
    const r = await window.CLOUD_FORM?.open(null);
    if (r?.server) { paintWhere(); if (r.connect) go(r.server.id); }
  }
  async function edit(id) {
    const r = await window.CLOUD_FORM?.open(srvOf(id));
    if (r?.server) { paintWhere(); connect(id); }
  }

  // ================= 连接状态那一张卡 =================
  const ib = (ic, tip, extra = "") => `<button type="button" class="cl-ib" title="${esc(tip)}" aria-label="${esc(tip)}"${extra}><i data-ic="${ic}"></i></button>`;
  // 命令只在空格处折行（不在「-noout」的连字符后面断开）；指纹按冒号自己排了两行
  const code = (text, cls = "") => `<div class="cl-code ${cls}">${cls.includes("fp") ? esc(text) : text.split(" ").map(w => `<span class="nw">${esc(w)}</span>`).join(" ")}${ib("copy", "复制", ` data-copy="${esc(text)}"`)}</div>`;
  const btn = (act, label, tone = "", extra = "") => `<button type="button" class="kit-b ${tone}" data-act="${act}"${extra}>${label}</button>`;
  const errLine = text => `<div class="cl-err"><span class="mono">${esc(text)}</span>${ib("copy", "复制报错信息", ` data-copy="${esc(text)}"`)}</div>`;
  const keyName = s => (s.key || "").split(/[\\/]/).pop() || "密钥";
  const hostOf = s => { try { return new URL(s.url).host; } catch { return s.url; } };
  const fpLines = fp => { const p = fp.split(":"); return p.slice(0, 16).join(":") + ":\n" + p.slice(16).join(":"); };
  const CERT_CMD = "sudo openssl x509 -in /var/lib/minedeck/data/tls-selfsigned.crt -noout -fingerprint -sha256";
  const HOSTKEY_CMD = "ssh-keygen -lf /etc/ssh/ssh_host_ed25519_key.pub";
  const UNBAN_CMD = "sudo -u minedeck minedeck auth-unban";
  const URL_CMD = "sudo -u minedeck minedeck url";
  function cardHTML(id) {
    const s = srvOf(id), t = T.get(id), st = t.st, nm = `「${esc(s.name)}」`;
    let tone = "acc", ic = "cloud", title = "", tip = "", body = "", btns = "", w = 520;
    const back = btn("local", "切回本机");
    switch (st) {
      case "connecting": {
        title = `正在连接${nm}`;
        body = `<div class="cl-steps">${stepsOf(s).map((x, i) => `<div class="cl-step" data-i="${i}"><span class="si"></span><span>${esc(x)}</span></div>`).join("")}</div>`;
        btns = btn("cancel", "取消");
        break;
      }
      case "unreachable": {
        tone = "dgr"; ic = "warn"; title = `无法连接到${nm}`;
        const p = D.mgmtPort(s), lan = kind(s) === "http";
        const how = s.via === "ssh" ? `请确认服务器已开机，并已在云厂商控制台的安全组中放行 TCP ${p}。`
          : lan ? "请确认服务器与这台电脑在同一局域网，且服务器上的 MineDeck 正在运行。"
          : `请确认服务器上的 MineDeck 正在运行，并已在云厂商控制台的安全组中放行 TCP ${p}。`;
        body = errLine(`dial tcp ${s.via === "ssh" ? s.host + ":" + p : hostOf(s)}: i/o timeout`) + `<p class="cl-p">${how}</p>`;
        btns = back + btn("edit", "编辑连接") + btn("retry", "重试", "acc");
        break;
      }
      case "badpw": {
        tone = "dgr"; ic = "lock"; title = `登录${nm}`;
        tip = "连续输错 5 次，服务器会在 15 分钟内拒绝这台电脑所在地址的登录；之后再输错，限制时间会变长。";
        body = `<div class="cl-f"><span class="cl-lb"><span>访问密码</span></span>`
          + `<input class="cl-in bad" id="cl-pw" type="password" autocomplete="off" spellcheck="false" aria-label="访问密码" placeholder="服务器上 MineDeck 的访问密码">`
          + `<div class="cl-msg" id="cl-pwmsg">${s.remember ? "已保存的访问密码不正确，可能已在服务器上修改" : "访问密码不正确"}</div></div>`
          + `<button type="button" class="cl-tg${s.remember ? " on" : ""}" role="switch" aria-checked="${!!s.remember}" id="cl-rem" title="使用 Windows 系统加密保存在本机，仅当前 Windows 用户可解密；关闭后，登录过期时需重新输入"><span class="cl-sw"></span><span>记住访问密码</span></button>`
          + `<p class="cl-faint">连续输错 5 次将被限制登录 15 分钟</p>`;
        btns = back + btn("login", "登录", "acc", ` aria-disabled="true" data-hold="请输入访问密码" data-hold-target="#cl-pw"`);
        break;
      }
      case "banned": {
        tone = "warn"; ic = "clock"; title = "登录尝试过多";
        body = `<p class="cl-p">${nm}已临时限制这台电脑所在地址的登录。</p>`
          + `<div class="cl-count"><span class="mono" id="cl-left">14:32</span><span>后可重试</span></div>`
          + `<div class="cl-f"><span class="cl-lb"><span title="在服务器上运行，可立即解除限制，无须修改访问密码">立即解除</span></span>${code(UNBAN_CMD)}</div>`;
        btns = back + btn("retry", "重试", "acc", ` aria-disabled="true" data-hold="限制解除后方可重试" id="cl-retry"`);
        break;
      }
      case "cert-new": {
        ic = "lock"; title = `核对${nm}的证书`;
        tip = "服务器使用 MineDeck 生成的自签名证书。首次连接时请确认指纹与服务器上的一致，确认后本机会记住该证书。";
        body = `<div class="cl-f"><span class="cl-lb"><span>证书指纹（SHA-256）</span></span>${code(fpLines(D.cert), "fp")}</div>`
          + `<div class="cl-f"><span class="cl-lb"><span title="在服务器上运行，输出的 Fingerprint 应与上面一致；首次运行 minedeck setup 时也打印过这串指纹">在服务器上查看</span></span>${code(CERT_CMD)}</div>`;
        btns = btn("cancel", "取消") + btn("trust", "信任并连接", "acc");
        w = 560;
        break;
      }
      case "cert-changed": {
        tone = "dgr"; ic = "warn"; title = `${nm}的证书已变更`;
        body = `<p class="cl-p">与上次记录的指纹不一致。若刚在服务器上重新生成过证书（<b>minedeck tls-regen</b>），核对无误后可信任；否则请勿继续，连接可能已被他人拦截。</p>`
          + `<div class="cl-pair"><div class="cl-f"><span class="cl-lb"><span>上次记录</span></span>${code(fpLines(D.certOld), "fp old")}</div>`
          + `<div class="cl-f"><span class="cl-lb"><span>本次</span></span>${code(fpLines(D.cert), "fp")}</div></div>`;
        btns = back + btn("trust", "信任新证书", "dgr");
        w = 560;
        break;
      }
      case "hostkey-new": {
        ic = "key"; title = `核对${nm}的主机密钥`;
        tip = "首次通过 SSH 连接这台服务器。请确认主机密钥指纹与服务器上的一致，确认后本机会记住该密钥。";
        body = `<div class="cl-f"><span class="cl-lb"><span>主机密钥指纹（${esc(D.hostKey.type)}）</span></span>${code(D.hostKey.fp, "fp")}</div>`
          + `<div class="cl-f"><span class="cl-lb"><span title="在服务器上运行，输出中的 SHA256:… 应与上面一致">在服务器上查看</span></span>${code(HOSTKEY_CMD)}</div>`;
        btns = btn("cancel", "取消") + btn("trust", "信任并连接", "acc");
        break;
      }
      case "hostkey-changed": {
        tone = "dgr"; ic = "warn"; title = `${nm}的主机密钥已变更`;
        body = `<p class="cl-p">与上次记录的不一致。若服务器刚重装过系统，核对无误后可信任；否则请勿继续，连接可能已被他人拦截。</p>`
          + `<div class="cl-pair"><div class="cl-f"><span class="cl-lb"><span>上次记录（${esc(D.hostKeyOld.type)}）</span></span>${code(D.hostKeyOld.fp, "fp old")}</div>`
          + `<div class="cl-f"><span class="cl-lb"><span>本次（${esc(D.hostKey.type)}）</span></span>${code(D.hostKey.fp, "fp")}</div></div>`;
        btns = back + btn("trust", "信任新密钥", "dgr");
        break;
      }
      case "ssh-auth": {
        tone = "dgr"; ic = "key"; title = "SSH 认证失败";
        tip = "为免触发服务器的登录防护（如 fail2ban）封禁这台电脑的地址，认证失败后不会自动重试。";
        body = (s.auth === "password" ? `<p class="cl-p">用户名或 SSH 密码不正确（用户 <b>${esc(s.user)}</b>）。</p>`
          : `<p class="cl-p">服务器不接受密钥 <b class="mono">${esc(keyName(s))}</b>（用户 <b>${esc(s.user)}</b>）。</p>`)
          + errLine(`ssh: handshake failed: ssh: unable to authenticate, attempted methods [none ${s.auth === "password" ? "password" : "publickey"}], no supported methods remain`);
        btns = back + btn("edit", "编辑连接", "acc");
        break;
      }
      case "ssh-token": {
        tone = "warn"; ic = "key"; title = "未能读取 MineDeck 本机令牌";
        tip = "SSH 用户不是 root、也没有免密 sudo 时，无法自动读取服务器上 MineDeck 的本机令牌（仅 minedeck 用户可读）。粘贴一次即可，之后会加密保存在本机。";
        body = `<p class="cl-p">在服务器上运行下面的命令，将输出的整行地址粘贴到此处。</p>${code(URL_CMD)}`
          + `<div class="cl-f"><input class="cl-in mono" id="cl-tok" autocomplete="off" spellcheck="false" aria-label="minedeck url 的输出" placeholder="http://127.0.0.1:27333/next/#token=…"><div class="cl-msg" id="cl-tokmsg"></div></div>`;
        btns = back + btn("token", "连接", "acc", ` aria-disabled="true" data-hold="请粘贴 minedeck url 输出的地址" data-hold-target="#cl-tok"`);
        break;
      }
      case "old": {
        tone = "warn"; ic = "info"; title = `${nm}上的 MineDeck 不支持远程登录`;
        body = `<p class="cl-p">服务器上的 MineDeck 版本过旧，请先在服务器上更新，再重新连接。</p>`
          + `<a class="cl-link" href="#" data-act="doc" title="在浏览器中打开 MineDeck 文档中的 Linux 安装与更新说明"><i data-ic="link"></i>查看安装与更新说明</a>`;
        btns = back + btn("retry", "重试", "acc");
        break;
      }
    }
    const head = `<div class="kit-mh"><span class="kit-mi ${tone}"><i data-ic="${ic}"></i></span><div class="cl-ttl"><h3${tip ? ` title="${esc(tip)}"` : ""}>${title}</h3><span class="cl-sub">${esc(D.addr(s))}</span></div></div>`;
    return `<div class="kit-md cl-card" role="group" aria-label="${esc(s.name)}" style="--w:${w}px"><div class="kit-mc">${head}${body}</div><div class="kit-ma">${btns}</div></div>`;
  }
  const lostHTML = s => `<div class="cl-bar" role="status"><i data-ic="warn"></i><span class="tx">与「${esc(s.name)}」的连接已中断，正在重新连接（第 2 次）</span>`
    + `${btn("reconnect", "立即重连")}${btn("local", "切回本机")}</div>`;
  function paintSteps(id) {
    const t = T.get(id), v = t?.view; if (!v) return;
    $$(".cl-state:not(.going) .cl-step", v).forEach(el => {
      const i = +el.dataset.i, k = i < t.at ? "done" : i === t.at ? "now" : "";
      if (el.dataset.k === k) return;
      el.dataset.k = k; el.className = "cl-step " + k;
      el.querySelector(".si").innerHTML = k === "done" ? KIT.icon("check") : k === "now" ? KIT.icon("spinner") : `<i class="pd"></i>`;
    });
  }
  function mountCard(id, el) {
    const t = T.get(id);
    if (t.st === "connecting") paintSteps(id);
    const pw = $("#cl-pw", el), lg = $('[data-act="login"]', el);
    if (pw) {
      pw.addEventListener("input", () => {
        pw.classList.remove("bad"); $("#cl-pwmsg", el).textContent = "";
        if (pw.value) { lg.removeAttribute("aria-disabled"); } else lg.setAttribute("aria-disabled", "true");
      });
      pw.addEventListener("keydown", e => { if (e.key === "Enter") { e.preventDefault(); lg.click(); } });
      setTimeout(() => pw.focus({ preventScroll: true }), 240);
    }
    const tok = $("#cl-tok", el), tb = $('[data-act="token"]', el);
    if (tok) {
      const ok = v => /^https?:\/\/127\.0\.0\.1:\d+\/next\/#token=[\w-]{16,}$/.test(v.trim());
      tok.addEventListener("input", () => {
        const v = tok.value, good = ok(v);
        tok.classList.toggle("bad", !!v && !good); $("#cl-tokmsg", el).textContent = v && !good ? "格式不正确：应为 minedeck url 输出的整行地址" : "";
        if (good) tb.removeAttribute("aria-disabled"); else tb.setAttribute("aria-disabled", "true");
        tb.dataset.hold = v && !good ? "地址格式不正确" : "请粘贴 minedeck url 输出的地址";
      });
      setTimeout(() => tok.focus({ preventScroll: true }), 240);
    }
    const left = $("#cl-left", el);
    if (left) { // 倒计时：服务器回 429 带的 Retry-After，草图从 14:32 往下走
      let n = 14 * 60 + 32;
      const iv = setInterval(() => {
        if (!left.isConnected) { clearInterval(iv); return; }
        n--; left.textContent = `${Math.floor(n / 60)}:${String(n % 60).padStart(2, "0")}`;
        if (n <= 0) { clearInterval(iv); const r = $("#cl-retry", el); r?.removeAttribute("aria-disabled"); }
      }, 1000);
    }
    // 默认聚焦：危险的那几张（证书、主机密钥变了）落在「切回本机」，别的落在主键（同共用确认框）
    const f = ["cert-changed", "hostkey-changed"].includes(t.st) ? $('[data-act="local"]', el) : $(".kit-b.acc:not([aria-disabled])", el);
    if (f && !pw && !tok) setTimeout(() => f.focus({ preventScroll: true, focusVisible: false }), 240);
  }

  // ================= 卡上、断线条上的按钮 =================
  document.addEventListener("click", e => {
    const c = e.target.closest?.("[data-copy]");
    if (c) { try { navigator.clipboard?.writeText(c.dataset.copy).catch(() => {}); } catch { /* 草图里复制不了也打勾 */ } tick(c); return; }
    const b = e.target.closest?.("[data-act]"); if (!b || !b.closest(".cl-view")) return;
    const id = b.closest(".cl-view").dataset.id, s = srvOf(id); if (!s) return;
    const n = stepsOf(s).length;
    switch (b.dataset.act) {
      case "local": case "cancel": drop(id); break;
      case "retry": connect(id, 0); break;
      case "edit": edit(id); break;
      case "trust": connect(id, kind(s) === "ssh" ? 0 : 1); break;
      case "login": connect(id, n - 1); break;
      case "token": connect(id, 1); break;
      case "reconnect": { const tx = b.parentElement.querySelector(".tx"); tx.textContent = "正在重新连接…"; b.setAttribute("aria-disabled", "true"); setTimeout(() => setSt(id, "ok"), 1200); break; }
      case "doc": e.preventDefault(); break;
    }
  });
  document.addEventListener("click", e => { const g = e.target.closest?.("#cl-rem"); if (g) { g.classList.toggle("on"); g.setAttribute("aria-checked", g.classList.contains("on")); } });
  function tick(b) {
    if (b._t) clearTimeout(b._t); else b._old = b.innerHTML;
    b.classList.add("done"); b.innerHTML = KIT.icon("check");
    b._t = setTimeout(() => { b.classList.remove("done"); b.innerHTML = b._old; b._t = 0; }, 1200);
  }

  // ================= 标题栏：「现在管的是哪台」或一排标签 =================
  function paintWhere() {
    const w = $("#where");
    if (UI === "switch") {
      const s = cur === "local" ? null : srvOf(cur), st = s ? T.get(cur)?.st : "";
      w.innerHTML = `<button type="button" class="cl-chip${s ? " remote" : ""}${dm ? " open" : ""}" id="chip" aria-haspopup="menu" aria-expanded="${!!dm}"`
        + `${s ? ` title="${esc(D.addr(s))}"` : ""}${!s && !servers().length ? " hidden" : ""}>`
        + (s ? `<i data-ic="cloud"></i><span class="nm">${esc(s.name)}</span><span class="cl-dot ${dotOf(st)}"></span>` : `<i data-ic="monitor"></i><span class="nm">本机</span>`)
        + `<i data-ic="chevronDown" class="chev"></i></button>`;
    } else {
      const tab = id => {
        const s = id === "local" ? null : srvOf(id), st = s ? T.get(id)?.st : "";
        return `<div class="cl-tab${id === cur ? " on" : ""}" role="tab" tabindex="0" aria-selected="${id === cur}" data-tab="${id}"${s ? ` title="${esc(D.addr(s))}"` : ""}>`
          + (s ? `<i data-ic="cloud"></i><span class="nm">${esc(s.name)}</span><span class="cl-dot ${dotOf(st)}"></span><span class="x" data-x="${id}" role="button" aria-label="关闭"><i data-ic="x"></i></span>`
            : `<i data-ic="monitor"></i><span class="nm">本机</span>`) + `</div>`;
      };
      const had = new Set($$(".cl-tab", w).map(x => x.dataset.tab));
      w.innerHTML = `<div class="cl-tabs" role="tablist">${["local", ...OPEN.filter(id => srvOf(id))].map(tab).join("")}`
        + `<button type="button" class="cl-plus${dm ? " open" : ""}" id="plus" aria-haspopup="menu" title="打开云服务器" aria-label="打开云服务器"><i data-ic="plus"></i></button></div>`;
      if (had.size) $$(".cl-tab", w).forEach(x => { if (!had.has(x.dataset.tab)) x.classList.add("enter"); });
    }
    KIT.hydrate(w);
  }
  document.addEventListener("click", e => {
    if (e.target.closest?.("#chip")) { toggleMenu($("#chip")); return; }
    if (e.target.closest?.("#plus")) { toggleMenu($("#plus")); return; }
    const x = e.target.closest?.("[data-x]");
    if (x) { e.stopPropagation(); closeTab(x.dataset.x); return; }
    const tb = e.target.closest?.(".cl-tab[data-tab]"); if (tb) go(tb.dataset.tab);
  });
  function closeTab(id) {
    const el = $(`.cl-tab[data-tab="${CSS.escape(id)}"]`);
    const i = OPEN.indexOf(id), next = cur === id ? (OPEN[i - 1] || "local") : cur;
    const done = () => {
      const t = T.get(id);
      OPEN = OPEN.filter(x => x !== id);
      if (cur === id) { cur = next; show(next, id); }
      if (t) { clearTimeout(t.timer); T.delete(id); setTimeout(() => t.view?.remove(), 120); }
      paintWhere(); paintSk2(); syncURL();
    };
    if (!el) { done(); return; }
    el.animate([{ opacity: 1, transform: "none" }, { opacity: 0, transform: "translateX(32px)" }], { duration: 180, easing: "cubic-bezier(.4, 0, 1, 1)", fill: "forwards" }).onfinish = done;
  }

  // ---- 菜单 ----
  let dm = null;
  function menuHTML() {
    const row = (id, s) => {
      const here = id === cur, st = s ? T.get(id)?.st : "";
      return `<div class="cl-it${here ? " here" : ""}" role="menuitemradio" aria-checked="${here}" data-go="${id}"${s ? ` title="${esc(D.addr(s))}"` : ""}>`
        + `<i data-ic="${s ? "cloud" : "monitor"}"></i><span class="n">${s ? esc(s.name) : "本机"}</span>`
        + (st ? `<span class="cl-dot ${dotOf(st)}"></span>` : "")
        + `<span class="a">${s ? esc(D.addr(s)) : ""}</span><i data-ic="check" class="ck${here ? "" : " no"}"></i></div>`;
    };
    const tail = `<div class="cl-it" role="menuitem" data-mact="add"><i data-ic="plus"></i><span class="n">添加云服务器…</span></div>`
      + `<div class="cl-it" role="menuitem" data-mact="manage"><i data-ic="gear"></i><span class="n">管理云服务器…</span></div>`;
    if (UI === "switch") return row("local", null) + (servers().length ? `<div class="cl-sep"></div>` + servers().map(s => row(s.id, s)).join("") : "") + `<div class="cl-sep"></div>` + tail;
    const rest = servers().filter(s => !OPEN.includes(s.id));
    return (rest.length ? `<div class="cl-cap">打开云服务器</div>` + rest.map(s => row(s.id, s)).join("") + `<div class="cl-sep"></div>` : "") + tail;
  }
  function toggleMenu(anchor) {
    if (dm) { closeMenu(); return; }
    const m = dm = Object.assign(document.createElement("div"), { className: "cl-dm enter" });
    m.setAttribute("role", "menu"); m.innerHTML = menuHTML(); KIT.hydrate(m);
    document.body.appendChild(m);
    const r = anchor.getBoundingClientRect();
    m.style.left = Math.round(Math.min(r.left, innerWidth - m.offsetWidth - 8)) + "px"; m.style.top = Math.round(r.bottom + 6) + "px";
    anchor.classList.add("open"); anchor.setAttribute("aria-expanded", "true");
    m.addEventListener("click", e => {
      const it = e.target.closest(".cl-it"); if (!it) return;
      if (it.dataset.mact === "add") { addNew(); return; }
      if (it.dataset.mact === "manage") { closeMenu(); manage(); return; }
      if (it.classList.contains("here")) { closeMenu(); return; }
      go(it.dataset.go);
    });
  }
  function closeMenu(now) {
    if (!dm) return; const m = dm; dm = null;
    $$("#chip, #plus").forEach(a => { a.classList.remove("open"); a.setAttribute("aria-expanded", "false"); });
    if (now) { m.remove(); return; }
    m.classList.remove("enter"); m.classList.add("leave"); setTimeout(() => m.remove(), 90);
  }
  document.addEventListener("pointerdown", e => { if (dm && !e.target.closest?.(".cl-dm, #chip, #plus")) closeMenu(); }, true);
  document.addEventListener("keydown", e => { if (e.key === "Escape" && dm) closeMenu(); });
  addEventListener("blur", () => closeMenu()); // 点到框里（另一个文档）时这一页失去焦点，菜单跟着收

  // ================= 草图切换条 =================
  const STN = { "": "正常", connecting: "连接中", unreachable: "连不上", badpw: "密码错", banned: "限制登录", "cert-new": "证书·首次", "cert-changed": "证书·变了",
    "hostkey-new": "主机密钥·首次", "hostkey-changed": "主机密钥·变了", "ssh-auth": "SSH 认证", "ssh-token": "读不到令牌", old: "版本旧", lost: "断线" };
  function skBar() {
    const link = (patch, label, on, title) => { const q = new URLSearchParams(location.search); Object.entries(patch).forEach(([k, v]) => v == null ? q.delete(k) : q.set(k, v)); return `<a href="?${q}" class="${on ? "on" : ""}"${title ? ` title="${esc(title)}"` : ""}>${label}</a>`; };
    const th = document.documentElement.dataset.theme;
    $("#sk").innerHTML = `<b>草图</b><b>主题</b>${link({ theme: null }, "深", th === "dark")}${link({ theme: "light" }, "浅", th === "light")}<i></i>`
      + `<b>做法</b>${link({ ui: null, open: null }, "同一窗口切换", UI === "switch", "主方案")}${link({ ui: "tabs" }, "标签页", UI === "tabs", "对照版")}<i></i>`
      + `<b>示例</b>${link({ none: null }, "有云服务器", !NONE)}${link({ none: "1", srv: null, st: null, open: null }, "一台都没有", NONE, "标题栏那颗不出现，入口只在「设置 → 云服务器」")}<i></i>`
      + `<a href="cloud-compare.html?${themeQ()}" title="两种做法并排看">对比</a>`;
  }
  function paintSk2() {
    const el = $("#sk2");
    if (NONE) { el.innerHTML = `<b>本机这边</b><a data-lv="home" class="${LV === "home" ? "on" : ""}">首页</a><a data-lv="settings" class="${LV === "settings" ? "on" : ""}">设置 → 云服务器</a>`; return; }
    const st = cur === "local" ? null : (T.get(cur)?.st === "ok" ? "" : T.get(cur)?.st);
    el.innerHTML = `<b>连接状态</b>` + Object.entries(STN).map(([k, v]) => `<a data-st="${k}" class="${st === k ? "on" : ""}">${v}</a>`).join("")
      + `<i></i><b>远程页</b>${[["home", "空的首页"], ["full", "首页"], ["net", "联机页"], ["storage", "存储位置"]].map(([k, v]) => `<a data-rv="${k}" class="${RV === k ? "on" : ""}">${v}</a>`).join("")}`
      + `<i></i><b>本机页</b>${[["home", "首页"], ["settings", "设置 → 云服务器"]].map(([k, v]) => `<a data-lv="${k}" class="${LV === k && cur === "local" ? "on" : ""}">${v}</a>`).join("")}`;
  }
  document.addEventListener("click", e => {
    const a = e.target.closest?.("#sk2 a"); if (!a) return;
    e.preventDefault();
    if (a.dataset.lv != null) { LV = a.dataset.lv; reloadLocal(); if (cur !== "local") go("local"); paintSk2(); syncURL(); return; }
    if (a.dataset.rv != null) {
      RV = a.dataset.rv;
      T.forEach((t, id) => { const f = id !== "local" && t.view && $("iframe", t.view); if (f) f.src = remoteSrc(); });
      if (cur === "local") { const s = servers()[0]; if (s) { const t = ensure(s.id); if (!t.st) t.st = "ok"; go(s.id); } }
      paintSk2(); syncURL(); return;
    }
    if (a.dataset.st != null) {
      const st = a.dataset.st;
      let id = cur !== "local" && fits(st, srvOf(cur)) ? cur : (servers().find(s => fits(st, s))?.id);
      if (!id) return;
      const t = ensure(id), nst = st || "ok";
      if (t.view) { if (nst === "connecting") connect(id, 1, true); else setSt(id, nst); } // 已经有那一块：就地换卡
      else { t.st = nst; if (nst === "connecting") t.at = 1; } // 还没有：go 里 viewOf 按这个状态画
      if (id !== cur) go(id);
      paintSk2(); syncURL(); return;
    }
  });

  function syncURL() {
    const q = new URLSearchParams(location.search);
    const put = (k, v) => v ? q.set(k, v) : q.delete(k);
    put("srv", cur === "local" ? "" : cur);
    const st = cur === "local" ? "" : T.get(cur)?.st; put("st", st && st !== "ok" ? st : "");
    put("lv", LV === "settings" ? "settings" : ""); put("rv", RV !== "home" ? RV : "");
    put("open", UI === "tabs" && OPEN.length ? OPEN.join(",") : "");
    q.delete("menu");
    history.replaceState(null, "", "?" + q);
    skBar();
  }

  // ================= 给框里「设置 → 云服务器」用的（同源，草图里直接调） =================
  window.CLOUD_SHELL = {
    open: id => go(id),
    state: id => T.get(id)?.st || "",
    removed: id => { if (T.has(id)) drop(id); else paintWhere(); },
    changed: () => paintWhere(),
  };

  // ================= 开始 =================
  KIT_READY.then(() => {
    const srv = QS.get("srv"), st = ST.includes(QS.get("st")) ? QS.get("st") : "";
    if (UI === "tabs") OPEN = (QS.get("open") || "").split(",").filter(id => srvOf(id));
    if (srv && srvOf(srv)) {
      const s = srvOf(srv), use = st && fits(st, s) ? st : "";
      const t = ensure(srv); t.st = use || "ok";
      if (UI === "tabs" && !OPEN.includes(srv)) OPEN.push(srv);
      cur = srv;
      if (use === "connecting") t.at = 1; // 从地址栏打开的「连接中」停在第二步
    }
    // 对照版里开着的别的几张：都算连上了（各留各的样子）
    OPEN.forEach(id => { const t = ensure(id); if (!t.st) t.st = "ok"; });
    viewOf(cur).hidden = false;
    paintWhere(); paintSk2(); syncURL();
    if (QS.get("menu") === "1") setTimeout(() => toggleMenu($("#chip:not([hidden])") || $("#plus")), 300);
  });
})();
