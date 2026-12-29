// 手机端第三版草图。每台手机各有一份示例状态，点按只改草图，不访问设备、网络、相机和剪贴板。
// 导航只有两层：底部三个入口是根页面，其余页面整页推入，共用一个返回栈。
KIT_READY.then(() => {
  "use strict";
  const root = document.documentElement;
  // 共用脚本会带入上次看草图时的配色，这份草图固定从默认的方块配色、深色开始
  root.dataset.scheme = "craft"; root.dataset.theme = "dark"; root.dataset.accent = "auto";
  const $ = (s, r = document) => r.querySelector(s);
  const query = new URLSearchParams(location.search);
  const LANGS = { zh: "简体中文", en: "English", ja: "日本語", ko: "한국어", de: "Deutsch", fr: "Français" };
  const LOCALE = { zh: "zh-CN", en: "en-US", ja: "ja-JP", ko: "ko-KR", de: "de-DE", fr: "fr-FR" };
  const SCHEMES = ["craft", "fluent", "github", "graphite", "nord", "catppuccin", "solarized"];
  const TONES = { vanilla: "#5b8c3a", paper: "#6e7189", fabric: "#a08a5a", purpur: "#9b6bc7" };
  const HOST_ICON = { phone: "phone", lan: "monitor", https: "cloud", ssh: "cloud" };
  let lang = LANGS[query.get("lang")] ? query.get("lang") : "zh";
  let scene, phones = [];
  const still = () => document.hidden || matchMedia("(prefers-reduced-motion: reduce)").matches;
  const touch = matchMedia("(pointer: coarse)").matches;

  const esc = v => String(v).replace(/[&<>"]/g, c => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" }[c]));
  function t(key, v = {}) {
    let s = window.MD_WORDS[lang]?.[key] ?? window.MD_WORDS.zh[key];
    if (s === undefined) { console.error("缺少文字", key); return key; }
    return esc(icu(s, v));
  }
  // 文案用 ICU 写法，与 Flutter 的语言资源相同：{name} 取值，{n, plural, =1{…} one{…} other{…}} 按数量选句
  function icu(s, v, hash) {
    let out = "";
    for (let i = 0; i < s.length; i++) {
      if (s[i] === "#" && hash !== undefined) { out += hash; continue; }
      if (s[i] !== "{") { out += s[i]; continue; }
      const end = pair(s, i), inner = s.slice(i + 1, end), m = inner.match(/^\s*(\w+)\s*,\s*plural\s*,([\s\S]*)$/);
      i = end;
      if (!m) { out += v[inner.trim()] ?? ""; continue; }
      const n = Number(v[m[1]] ?? 0), pick = {};
      for (let j = 0; j < m[2].length; j++) {
        const k = m[2].slice(j).match(/^\s*(=\d+|\w+)\s*\{/); if (!k) continue;
        const from = j + k[0].length - 1, to = pair(m[2], from);
        pick[k[1]] = m[2].slice(from + 1, to); j = to;
      }
      out += icu(pick["=" + n] ?? pick[new Intl.PluralRules(LOCALE[lang]).select(n)] ?? pick.other ?? "", v, n);
    }
    return out;
  }
  function pair(s, i) { for (let d = 0, j = i; j < s.length; j++) { if (s[j] === "{") d++; else if (s[j] === "}" && !--d) return j; } return s.length; }
  const when = ago => new Intl.DateTimeFormat(LOCALE[lang], { month: "numeric", day: "numeric", hour: "2-digit", minute: "2-digit", hour12: false })
    .format(new Date(Date.UTC(2026, 11, 28, 5, 20) - ago * 36e5));
  const clock = s => `${Math.floor(s / 3600)}:${String(Math.floor(s / 60) % 60).padStart(2, "0")}:${String(s % 60).padStart(2, "0")}`;
  const I = (name, cls) => KIT.icon(name, cls);
  const ib = (act, icon, label, cls = "") => `<button type="button" class="ib ${cls}" data-act="${act}" aria-label="${t(label)}">${I(icon)}</button>`;
  const pill = (act, icon, text, cls = "", attr = "") => `<button type="button" class="pill ${cls}" data-act="${act}" ${attr}>${icon ? I(icon) : ""}${text}</button>`;
  const chev = () => I("chevronRight");
  const tone = s => `style="--tone:${TONES[s.core]}"`;
  const av = s => `<span class="av">${MDPixel16.svg(s.core, 32)}</span>`;
  const row = (act, icon, title, sub = "", { cls = "", val = "", mute = false, end } = {}) => {
    const tag = act ? "button" : "div";
    return `<${tag} class="row ${cls}" ${act ? `type="button" data-act="${act}"` : ""}><span class="ic ${mute ? "mute" : ""}">${icon.length === 1 ? icon : I(icon)}</span>
      <span class="grow"><b>${title}</b>${sub ? `<small class="lines">${sub}</small>` : ""}</span>${val ? `<span class="val">${val}</span>` : ""}${end ?? (act ? chev() : "")}</${tag}>`;
  };
  const list = (...rows) => `<div class="list">${rows.filter(Boolean).join("")}</div>`;
  const toggle = (act, text, on) => `<button type="button" class="toggle" role="switch" aria-checked="${on}" data-act="${act}"><span class="grow">${text}</span><i class="sw"></i></button>`;
  const cells = (n, of = 24) => `<div class="px">${Array.from({ length: of }, (_, i) => `<i class="${i < n ? "on" : ""}"></i>`).join("")}</div>`;
  const STATE = { running: ["on", "stateRunning"], stopped: ["", "stateStopped"], starting: ["wait", "stateStarting"], stopping: ["wait", "stateStopping"], unknown: ["", "stateUnknown"] };
  const state = st => `<span class="state ${STATE[st][0]}"><i class="lamp"></i>${t(STATE[st][1])}</span>`;

  function sample(kind) {
    const log = (mc, names = []) => [
      `07:25:00 Starting minecraft server version ${mc}`, "07:25:01 Loading properties", "07:25:02 Default game type: SURVIVAL",
      '07:25:03 Preparing level "world"', "07:25:04 Preparing spawn area: 86%", '07:25:06 Done (5.641s)! For help, type "help"',
      ...names.map((n, i) => `09:39:2${i} ${n} joined the game`), ...(names[0] ? [`09:40:35 <${names[0]}> 出发去雪山吧`] : []),
      "09:41:03 Saving the game (this may take a moment!)", "09:41:04 Saved the game",
    ];
    const S = {
      hosts: [
        { id: "pc", kind: "lan", name: "家里的电脑", addr: "192.168.1.8:27333", up: true, keep: true },
        { id: "vps", kind: "https", name: "东京云主机", addr: "panel.example.net", up: true, keep: true },
      ],
      servers: [
        { host: "pc", name: "松林生存服", core: "vanilla", label: "Vanilla", mc: "1.21.11", st: "running", on: ["Spruce_7", "Mica_2", "StoneCat"], cap: 12, up: 8168, mem: 4, addr: ["addressLan", "192.168.1.8:25565"], list: ["Spruce_7", "Mica_2", "StoneCat", "SnowSeed"], white: true, backs: [1.6, 25, 49, 97] },
        { host: "pc", name: "红石试验场", core: "fabric", label: "Fabric", mc: "1.21.8", st: "stopped", on: [], cap: 8, up: 0, mem: 6, last: 21, addr: ["addressLan", "192.168.1.8:25566"], list: ["Mica_2"], white: false, backs: [22] },
        { host: "vps", name: "云上群岛", core: "paper", label: "Paper", mc: "1.21.11", st: "running", on: ["CopperFox", "Dune_9"], cap: 20, up: 20301, mem: 8, addr: ["addressPublic", "play.example.net:25565"], list: ["CopperFox", "Dune_9"], white: true, backs: [4, 28] },
      ],
      power: false,
    };
    const phone = { host: "phone", name: t("localName"), core: "vanilla", label: "Vanilla", mc: "1.21.11", st: "running", on: ["Spruce_7"], cap: 4, up: 1263, mem: 2, addr: ["addressLan", "192.168.1.20:25565"], list: ["Spruce_7"], white: true, backs: [] };
    if (kind === "empty") { S.hosts = []; S.servers = []; }
    if (kind === "lost") S.hosts[1].up = false;
    if (kind === "trouble") { Object.assign(S.hosts[0], { up: false, out: true }); S.hosts[1].up = false; }
    if (kind === "failed") Object.assign(S.servers[1], { fail: true });
    if (kind === "phone") { S.hosts.unshift({ id: "phone", kind: "phone", name: "", up: true }); S.servers.unshift(phone); }
    S.makePhone = mem => { S.hosts.unshift({ id: "phone", kind: "phone", name: "", up: true }); S.servers.unshift({ ...phone, on: [], up: 0, mem, list: [] }); };
    S.servers.forEach((s, i) => { s.id = i; s.log = s.st === "running" ? log(s.mc, s.on) : log(s.mc).concat("09:52:10 Stopping server"); });
    return S;
  }

  // 在手机上打开时没有顶部的场景条，改从「设置」底部进入各个场景。只供评审，不属于应用界面，所以不进文案表
  const solo = () => innerWidth <= 560;
  const reviewList = () => Object.entries(SCENES).map(([k, [name, ...starts]]) =>
    `<div class="cap">草图场景<small>${name}</small></div>${list(...starts.map((s, i) => row(`scene:${k}:${i}`, String(i + 1), s.title, "", { mute: true })))}`).join("");

  class Phone {
    constructor(frame, start, lead) {
      this.frame = frame; this.start = start;
      this.el = $("#device").content.firstElementChild.cloneNode(true);
      this.el.classList.toggle("lead", lead);
      KIT.hydrate(this.el);
      this.glass = $(".glass", this.el); this.views = $(".views", this.el);
      $(".keys", this.el).innerHTML = [..."qwertyuiop asdfghjkl zxcvbnm".split(" ").map(r => [...r]), [".m123", ".m,", ".w", ".m.", ".m↵"]]
        .map(r => `<div>${r.map(k => k[0] === "." ? `<i class="${k[1]}">${k.slice(2)}</i>` : `<i>${k}</i>`).join("")}</div>`).join("");
      this.wire(); this.reset();
    }
    reset() {
      clearInterval(this.tick); this.jobs?.forEach(clearTimeout); this.jobs = [];
      this.S = sample(this.start.data); this.tab = this.start.tab ?? "home"; this.stack = []; this.views.innerHTML = "";
      this.rootEl = this.node({ name: "root" }); this.views.append(this.rootEl);
      for (const [name, arg] of this.start.path ?? []) this.push(name, arg, { quiet: true });
      $("figcaption", this.el).textContent = this.start.title;
      this.tick = setInterval(() => {
        for (const s of this.S.servers) if (s.st === "running") s.up++;
        for (const n of this.el.querySelectorAll("[data-up]")) n.textContent = clock(this.S.servers[n.dataset.up].up);
      }, 1000);
      this.chrome();
      if (this.start.sheet) this.act(this.start.sheet);
    }
    later(ms, fn) { this.jobs.push(setTimeout(() => { fn(); this.draw(); }, ms)); }
    host(id) { return this.S.hosts.find(h => h.id === id); }
    hostName(h) { return h.kind === "phone" ? t("hostPhone") : esc(h.name); }
    hostKind(h) { return h.kind === "phone" ? "Android" : h.kind === "lan" ? t("hostLan") : h.kind.toUpperCase(); }
    get top() { return this.stack.at(-1); }

    // —— 页面节点 ——
    node(p) {
      const n = document.createElement("section");
      p.el = n; this.paint(p); return n;
    }
    paint(p) {
      const n = p.el, y = $(".scroll", n)?.scrollTop ?? 0, had = n.innerHTML !== "";
      const v = p.name === "root" ? this.rootView() : PAGES[p.name].call(this, p);
      n.className = `page ${v.cls ?? ""} ${v.act ? "has-act" : ""}`;
      n.innerHTML = `${v.bar ?? ""}${v.raw ?? `<div class="scroll">${v.body}</div>`}${v.act ? `<div class="act">${v.act}</div>` : ""}${v.after ?? ""}`;
      const sc = $(".scroll", n);
      if (!sc) return;
      sc.scrollTop = p.name === "console" ? 1e6 : had ? y : 0;
      if (v.cls?.includes("over")) { const f = () => n.classList.toggle("scrolled", sc.scrollTop > 96); sc.onscroll = f; f(); }
      if (p.name === "console") sc.onscroll = () => $(".latest", n)?.toggleAttribute("hidden", sc.scrollHeight - sc.scrollTop - sc.clientHeight < 40);
    }
    draw() {
      this.paint({ name: "root", el: this.rootEl });
      this.stack.forEach(p => this.paint(p));
      this.chrome();
    }
    chrome() { this.glass.classList.toggle("on-term", ["console", "scan"].includes(this.top?.name)); }
    run(el, frames, ms, done) {
      if (still()) return done?.();
      const a = el.animate(frames, { duration: ms, easing: "cubic-bezier(.2,.82,.2,1)", fill: "both" });
      let over = false; const end = () => { if (over) return; over = true; a.cancel(); done?.(); };
      a.onfinish = end; setTimeout(end, ms + 120);
    }
    push(name, arg, { quiet, from } = {}) {
      const under = this.top?.el ?? this.rootEl;
      const p = { name, arg, form: {} };
      this.stack.push(p); this.views.append(this.node(p)); this.chrome();
      if (quiet) return;
      if (from) {
        // 封面条展开成整页：起点取卡片封面的位置，终点是全屏
        const g = this.glass.getBoundingClientRect(), z = g.width / this.glass.offsetWidth, r = from.getBoundingClientRect();
        const c = [r.top - g.top, g.right - r.right, g.bottom - r.bottom, r.left - g.left].map(x => (x / z).toFixed(1) + "px").join(" ");
        this.run(p.el, [{ clipPath: `inset(${c} round 18px)`, opacity: .4 }, { opacity: 1, offset: .35 }, { clipPath: "inset(0 0 0 0 round 0px)" }], 380);
      } else if (name === "console") this.run(p.el, [{ transform: "translateY(100%)" }, { transform: "none" }], 340);
      else {
        this.run(p.el, [{ transform: "translateX(100%)" }, { transform: "none" }], 320);
        this.run(under, [{ transform: "none", filter: "none" }, { transform: "translateX(-22%)", filter: "brightness(.6)" }], 320);
      }
    }
    pop(n = 1, x = 0) {
      if (!this.stack.length) return;
      const gone = this.stack.splice(-n), last = gone.at(-1), below = this.top?.el ?? this.rootEl;
      gone.slice(0, -1).forEach(p => p.el.remove());
      this.blur(); this.draw();
      const w = this.glass.offsetWidth, down = last.name === "console";
      this.run(last.el, [{ transform: down ? "none" : `translateX(${x}px)` }, { transform: down ? "translateY(100%)" : "translateX(100%)" }], 260, () => last.el.remove());
      if (!down) this.run(below, [{ transform: `translateX(${-22 * (1 - x / w)}%)`, filter: "brightness(.6)" }, { transform: "none", filter: "none" }], 260);
    }
    home() { this.pop(this.stack.length || 1); this.tab = "home"; this.draw(); }
    blur() { this.glass.classList.remove("typing"); document.activeElement?.blur?.(); }

    // —— 底部弹层 ——
    sheet(html) {
      this.close(true);
      const v = document.createElement("div");
      v.className = "veil"; v.innerHTML = `<div class="sheet" role="dialog" aria-modal="true"><div class="grab"></div>${html}</div>`;
      this.glass.append(v); this.modal = v;
      const s = v.firstElementChild;
      this.run(v, [{ backgroundColor: "transparent" }, {}], 220);
      this.run(s, [{ transform: "translateY(100%)" }, { transform: "none" }], 320);
      let y0 = null, dy = 0;
      s.onpointerdown = e => { if (!e.target.closest("button,input")) { y0 = e.clientY; s.setPointerCapture(e.pointerId); } };
      s.onpointermove = e => { if (y0 !== null) { dy = Math.max(0, e.clientY - y0); s.style.transform = `translateY(${dy}px)`; } };
      s.onpointerup = s.onpointercancel = () => { if (y0 === null) return; y0 = null; if (dy > 90) this.close(); else s.style.transform = ""; dy = 0; };
      v.onclick = e => { if (e.target === v) this.close(); };
    }
    close(now) {
      const v = this.modal; this.modal = null; if (!v) return;
      this.glass.classList.remove("typing");
      if (now) return v.remove();
      this.run(v.firstElementChild, [{ transform: v.firstElementChild.style.transform || "none" }, { transform: "translateY(100%)" }], 220, () => v.remove());
      this.run(v, [{}, { backgroundColor: "transparent" }], 220);
    }

    // —— 根页面 ——
    rootView() {
      const v = { home: this.homeView, hosts: this.hostsView, settings: this.settingsView }[this.tab].call(this);
      const item = (id, icon, key) => `<button type="button" data-act="tab:${id}" aria-current="${this.tab === id}"><span class="pip">${I(icon)}</span>${t(key)}</button>`;
      return { ...v, cls: `root ${v.cls ?? ""}`, after: `<nav class="nav">${item("home", "server", "navServers")}${item("hosts", "monitor", "navHosts")}${item("settings", "gear", "navSettings")}</nav>` };
    }
    card(s) {
      const up = this.host(s.host).up, st = up ? s.st : "unknown";
      const info = st === "running" ? `<span class="kv">${I("player")}<span>${s.on.length}<em> / ${s.cap}</em></span></span><span class="kv mono">${I("clock")}<span data-up="${s.id}">${clock(s.up)}</span></span>`
        : `<span class="kv muted">${I("clock")}${s.last ? t("lastStarted", { time: when(s.last) }) : t("neverStarted")}</span>`;
      const key = st === "stopped" ? pill(`start:${s.id}`, "play", t("actionStart"), "solid") : pill(`console:${s.id}`, "console", t("console"), "soft");
      return `<article class="card ${up ? "" : "off"}"><button type="button" class="cover fade" ${tone(s)} data-act="server:${s.id}">${av(s)}
        <span class="grow"><b class="cut">${esc(s.name)}</b><small class="cut">${s.label} ${s.mc}</small></span>${state(st)}</button>
        ${up ? `<div class="foot">${info}${key}</div>` : ""}${s.fail && st === "stopped" ? `<button type="button" class="trouble" data-act="reason:${s.id}">${I("warn")}<span class="grow">${t("lastStartFailed")}</span>${t("viewReason")}</button>` : ""}</article>`;
    }
    homeView() {
      const { hosts, servers } = this.S;
      const bar = `<header class="bar brand">${MDWordmark.svg({ cell: 3 })}${hosts.length ? ib("add", "plus", "hostAdd") : ""}</header>`;
      if (!hosts.length) return { raw: `<div class="hello"><div class="art"><img src="../../internal/web/ui/img/logo-144.png" alt="">${MDWordmark.svg({ cell: 4 })}</div>
        <h1>${t("homeEmptyTitle")}</h1>${this.ways()}</div>` };
      const on = servers.filter(s => s.st === "running" && this.host(s.host).up);
      const sum = on.length ? t("homeSummary", { running: on.length, players: on.reduce((n, s) => n + s.on.length, 0) }) : t(hosts.some(h => h.up) ? "homeIdle" : "homeOffline");
      return { bar, body: `<p class="total"><i class="lamp" style="color:var(${on.length ? "--success" : "--faint"})"></i>${sum}</p>` + hosts.map(h =>
        `<button type="button" class="host" data-act="host:${h.id}">${I(HOST_ICON[h.kind])}<b class="cut">${this.hostName(h)}</b><small class="grow">${this.hostKind(h)}</small>${chev()}</button>
        ${h.up ? "" : `<div class="lost"><span class="grow">${t(h.out ? "hostSignedOut" : "hostOffline")}</span>${pill(h.out ? `go:password:${h.kind}` : `again:${h.id}`, h.out ? "key" : "refresh", t("actionReconnect"))}</div>`}
        ${servers.filter(s => s.host === h.id).map(s => this.card(s)).join("") || `<div class="list blank">${t("hostNoServers")}</div>`}`).join("") };
    }
    ways() {
      const way = (act, icon, title, note) => `<button type="button" class="pick" data-act="${act}"><span class="ic">${I(icon)}</span><span class="grow"><b>${t(title)}</b><small>${t(note)}</small></span>${chev()}</button>`;
      return (this.host("phone") ? "" : way("go:local", "phone", "hostThisPhone", "hostThisPhoneNote")) +
        way("go:scan", "monitor", "hostLan", "hostLanNote") + way("go:cloud", "cloud", "hostCloud", "hostCloudNote");
    }
    hostsView() {
      return { bar: `<header class="bar plain"><h2 class="grow">${t("navHosts")}</h2>${ib("add", "plus", "hostAdd")}</header>`,
        body: this.S.hosts.map(h => `<div class="list" style="margin-bottom:12px"><button type="button" class="row" data-act="host:${h.id}"><span class="ic">${I(HOST_ICON[h.kind])}</span>
          <span class="grow"><b>${this.hostName(h)}</b><small class="cut">${h.addr ? esc(h.addr) : t("hostThisPhoneNote")}</small></span>
          <span class="state ${h.up ? "on" : "bad"}"><i class="lamp"></i>${t(h.up ? "hostConnected" : "hostOffline")}</span></button></div>`).join("") || `<div class="list blank">${t("homeEmptyTitle")}</div>` };
    }
    settingsView() {
      const pref = root.dataset.theme, big = root.hasAttribute("data-large");
      const name = s => ({ craft: t("schemeCraft"), graphite: t("schemeGraphite"), github: "GitHub" }[s] ?? s[0].toUpperCase() + s.slice(1));
      return { bar: `<header class="bar plain"><h2 class="grow">${t("navSettings")}</h2></header>`,
        body: `<div class="cap">${t("look")}</div><div class="list"><div class="modes">${[["system", "modeSystem"], ["light", "modeLight"], ["dark", "modeDark"]].map(([id, k]) =>
          `<button type="button" data-act="mode:${id}" aria-pressed="${id === pref}"><i></i>${t(k)}</button>`).join("")}</div>
          <div class="swatches">${SCHEMES.map(s => `<button type="button" data-act="scheme:${s}" aria-pressed="${s === root.dataset.scheme}"><i data-scheme="${s}" data-theme="${pref}" data-accent="auto"></i>${name(s)}</button>`).join("")}</div></div>
          <div style="height:12px"></div>` + list(row("lang", "globe", t("language"), "", { val: LANGS[lang] }),
          `<button type="button" class="row" role="switch" aria-checked="${big}" data-act="large"><span class="ic">${I("textSize")}</span><span class="grow"><b>${t("textLarge")}</b></span><i class="sw"></i></button>`) +
          list(row("about", "info", t("about"), "", { val: "AGPL-3.0", mute: true })) + (solo() ? reviewList() : "") };
    }

    // —— 操作 ——
    act(spec, el) {
      const [name, ...arg] = spec.split(":"), fn = ACTS[name];
      if (!fn) return console.error("没有这个操作", spec);
      fn.call(this, ...arg, el);
    }
    operate(s, op) {
      const say = l => s.log.push(l), now = () => new Date().toTimeString().slice(0, 8);
      const boot = () => { s.st = "starting"; s.fail = false; say(`${now()} Starting minecraft server version ${s.mc}`); this.later(2400, () => { s.st = "running"; s.up = 0; s.on = []; say(`${now()} Done (2.318s)! For help, type "help"`); }); };
      if (op === "start") boot();
      else { s.st = "stopping"; say(`${now()} Stopping server`); this.later(1500, () => { s.on = []; s.up = 0; s.last = .1; s.st = "stopped"; if (op === "restart") boot(); }); }
      this.draw();
    }
    wire() {
      this.el.addEventListener("click", e => { const b = e.target.closest("[data-act]"); if (b && !b.disabled) this.act(b.dataset.act, b); });
      this.el.addEventListener("input", e => { const k = e.target.dataset.in; if (!k) return; const box = this.modal ? (this.modal.form ??= {}) : this.top.form; box[k] = e.target.value; for (const b of this.el.querySelectorAll("[data-need]")) b.disabled = !e.target.value.trim(); });
      this.el.addEventListener("keydown", e => { if (e.key === "Enter" && e.target.dataset.go) this.act(e.target.dataset.go, e.target); });
      this.el.addEventListener("focusin", e => { if (e.target.matches("input") && !touch) this.glass.classList.add("typing"); });
      this.el.addEventListener("focusout", () => setTimeout(() => { if (!this.el.contains(document.activeElement) || !document.activeElement.matches("input")) this.glass.classList.remove("typing"); }, 60));
      // 从左边缘右滑返回，页面跟着手指走
      let x0 = null, x = 0;
      this.glass.addEventListener("pointerdown", e => { const g = this.glass.getBoundingClientRect(); if (this.stack.length && !this.modal && e.clientX - g.left < 26 && this.top.name !== "console") { x0 = e.clientX; x = 0; } });
      this.glass.addEventListener("pointermove", e => { if (x0 === null) return; x = Math.max(0, e.clientX - x0); this.top.el.style.transform = `translateX(${x}px)`; });
      const up = () => { if (x0 === null) return; x0 = null; const p = this.top.el; if (x > 90) this.pop(1, x); else p.style.transform = ""; };
      this.glass.addEventListener("pointerup", up); this.glass.addEventListener("pointercancel", up);
    }
  }

  const back = (title, right = "", icon = "arrowLeft") => `<header class="bar">${ib("back", icon, "actionBack")}<h2 class="grow cut">${title}</h2>${right}</header>`;
  const logLine = l => {
    const m = l.match(/^(\d\d:\d\d:\d\d) (.*)$/); if (!m) return `<p><b>${esc(l)}</b></p>`;
    const x = esc(m[2]); return `<p><time>${m[1]}</time> ${/Done|joined|Saved/.test(l) ? `<b>${x}</b>` : /WARN|Stopping/.test(l) ? `<u>${x}</u>` : x}</p>`;
  };

  // —— 推入的页面 ——
  const PAGES = {
    server(p) {
      const s = this.S.servers[p.arg], h = this.host(s.host), st = h.up ? s.st : "unknown", run = st === "running";
      const [label, addr] = s.addr;
      const tiles = `<div class="tiles"><div class="tile"><small>${t("statPlayers")}</small><b class="mono">${run ? s.on.length : 0}<em> / ${s.cap}</em></b></div>
        <div class="tile"><small>${t("statUptime")}</small><b class="mono">${run ? `<span data-up="${s.id}">${clock(s.up)}</span>` : "—"}</b></div>
        <div class="tile"><small>${t("statMemory")}</small><b class="mono">${s.mem}<em> GB</em></b></div></div>`;
      const join = run ? `<div class="addr"><span class="grow"><small>${t(label)}</small><code class="mono">${addr}</code></span>${ib("copy", "copy", "addressCopy")}${ib("share:" + s.id, "share", "addressShare", "tint")}</div>`
        : `<div class="addr"><span class="grow muted">${t("addressStopped")}</span></div>`;
      const log = `<button type="button" class="logcard log" data-act="console:${s.id}"><header>${I("console")}<span class="grow">${t("console")}</span>${chev()}</header>${s.log.slice(-3).map(l => logLine(l).replace("<p>", '<p class="cut">')).join("")}</button>`;
      const phone = h.kind === "phone";
      const rows = list(row(`players:${s.id}`, "player", t("players"), run && s.on.length ? s.on.map(esc).join(["zh", "ja"].includes(lang) ? "、" : ", ") : t("playersNobody")),
        phone ? row(`world:${s.id}`, "map", t("world"), t("worldContents")) : row(`backups:${s.id}`, "archive", t("backups"), s.backs.length ? `${when(s.backs[0])} · ${t("backupsCount", { n: s.backs.length })}` : t("backupsEmpty")),
        phone && row("go:power", "bolt", t("power"), "", { val: this.S.power ? t("powerDone") : "" }));
      const act = st === "stopped" ? pill(`start:${s.id}`, "play", t("actionStartServer"), "solid big") : st === "unknown" ? pill(`again:${h.id}`, "refresh", t("actionReconnect"), "big")
        : run ? pill(`ask:restart:${s.id}`, "refresh", t("actionRestart"), "big") + pill(`ask:stop:${s.id}`, "stop", t("actionStop"), "danger big")
          : pill("", "", t(STATE[st][1]), "big", "disabled") + (st === "starting" ? pill(`ask:stop:${s.id}`, "stop", t("actionStop"), "danger big") : "");
      return { cls: "over", bar: back(esc(s.name), ib(`more:${s.id}`, "more", "actionMore")), act,
        body: `<header class="hero fade" ${tone(s)}><div class="hero-in">${av(s)}<div class="grow"><h1>${esc(s.name)}</h1><p>${s.label} ${s.mc} · ${this.hostName(h)}</p></div></div>${state(st)}</header>
        <div class="stack">${s.fail && !run ? `<button type="button" class="trouble" style="margin:0" data-act="reason:${s.id}">${I("warn")}<span class="grow">${t("lastStartFailed")}</span>${t("viewReason")}</button>` : ""}${tiles}${join}${log}${rows}</div>` };
    },
    console(p) {
      const s = this.S.servers[p.arg], run = s.st === "running", v = p.form.cmd ?? "";
      return { cls: "term log", bar: `<header class="bar">${ib("back", "chevronDown", "actionBack")}<span class="grow"><h2 class="cut" style="font-size:var(--t-head)">${esc(s.name)}</h2><small class="cut">${this.hostName(this.host(s.host))}</small></span>${state(s.st)}<span style="width:8px"></span></header>`,
        body: s.log.map(logLine).join(""),
        after: `<button type="button" class="pill latest" data-act="latest" hidden>${I("chevronDown")}${t("consoleLatest")}</button>
          <div class="quick">${["list", "save-all", "say ", "time set day", "weather clear"].map(c => `<button type="button" data-act="fill:${c}" ${run ? "" : "disabled"}>${c}</button>`).join("")}</div>
          <div class="prompt"><label><span>/</span><input data-in="cmd" data-go="send" autocomplete="off" autocapitalize="off" spellcheck="false" enterkeyhint="send" value="${esc(v)}" placeholder="${t(run ? "consolePlaceholder" : "consoleStopped")}" ${run ? "" : "disabled"}></label>
          <button type="button" class="ib" data-act="send" data-need aria-label="${t("consoleSend")}" ${run && v.trim() ? "" : "disabled"}>${I("arrowUp")}</button></div>` };
    },
    players(p) {
      const s = this.S.servers[p.arg], run = s.st === "running";
      const who = n => row("", n[0].toUpperCase(), esc(n), "", { mute: true });
      return { bar: back(t("players")), act: pill(`invite:${s.id}`, "plus", t("whitelistAdd"), "solid big"),
        body: `<div class="cap" style="padding-top:6px">${t("playersOnline")}<small>${run ? s.on.length : 0} / ${s.cap}</small></div>${run && s.on.length ? list(...s.on.map(who)) : `<div class="list blank">${t("playersNobody")}</div>`}
          <div class="cap">${t("whitelist")}<small>${s.list.length}</small><span class="state ${s.white ? "on" : ""}"><i class="lamp"></i>${t(s.white ? "whitelistOn" : "whitelistOff")}</span></div>
          ${s.list.length ? list(...s.list.map(who)) : `<div class="list blank">${t("whitelistEmpty")}</div>`}` };
    },
    backups(p) {
      const s = this.S.servers[p.arg];
      return { bar: back(t("backups")), act: p.busy ? pill("", "", t("backupRunning"), "big", "disabled") : pill(`backup:${s.id}`, "archive", t("backupNow"), "solid big"),
        body: (p.busy ? `<div class="list" style="padding:16px;margin-bottom:12px">${cells(p.busy)}</div>` : "") + (s.backs.length ? list(...s.backs.map((b, i) => row("", "archive", when(b), "", { val: `${(218.4 - i * 7.3).toFixed(1)} MB`, mute: i > 0 }))) : `<div class="list blank">${t("backupsEmpty")}</div>`) };
    },
    world(p) {
      const s = this.S.servers[p.arg], b = p.busy;
      return { bar: back(t("world")), act: b ? pill("", "", t(b[0]), "big", "disabled") : pill(`ask:export:${s.id}`, "upload", t("worldExport"), "solid big"),
        body: `<div class="card"><div class="cover fade" ${tone(s)}>${av(s)}<span class="grow"><b class="cut">${esc(s.name)}</b><small>${t("worldContents")}</small></span></div>${b ? `<div style="padding:16px 8px 8px">${cells(b[1])}</div>` : ""}</div>
          ${p.saved ? `<div class="cap">${t("worldLast")}</div>${list(row("", "check", `${esc(s.name)}-1228.zip`, "", { val: "241 KB" }))}` : ""}<p class="note">${t("worldUninstall")}</p>` };
    },
    host(p) {
      const h = this.host(p.arg), mine = this.S.servers.filter(s => s.host === h.id);
      return { cls: "over", bar: back(this.hostName(h), h.kind === "phone" ? "" : ib(`hostmore:${h.id}`, "more", "actionMore")),
        act: h.up ? "" : pill(`again:${h.id}`, "refresh", t("actionReconnect"), "solid big"),
        body: `<header class="hero fade" style="--tone:var(--muted)"><div class="hero-in"><span class="av">${I(HOST_ICON[h.kind])}</span><div class="grow"><h1>${this.hostName(h)}</h1><p>${this.hostKind(h)} · ${t("hostServers", { n: mine.length })}</p></div></div>
          <span class="state ${h.up ? "on" : "bad"}"><i class="lamp"></i>${t(h.up ? "hostConnected" : "hostOffline")}</span></header>
          ${h.addr ? list(row("", "link", t("hostAddress"), esc(h.addr), { mute: true }), h.kind !== "lan" && row("", "shield", t(h.kind === "ssh" ? "hostKey" : "hostFingerprint"), "9F 2C 41 D8 … 07 BE", { mute: true })) : ""}
          <div class="cap">${t("navServers")}</div>${mine.map(s => this.card(s)).join("") || `<div class="list blank">${t("hostNoServers")}</div>`}` };
    },
    scan() {
      return { cls: "camera", raw: `<div class="cam" data-act="found"><div class="view"><span class="qr"></span><i></i><i></i><i></i><i></i></div></div>`, bar: back(t("scanTitle"), "", "x"),
        after: `<div class="low"><p>${t("scanHint")}</p>${pill("go:address", "pencil", t("scanManual"), "big")}</div>` };
    },
    address(p) { return step(p, t("connectAddress"), t("scanHint"), input(p, "addr", "hostAddress", { hint: t("connectAddressHint"), mono: 1 }), "go:password:lan"); },
    https(p) { return step(p, t("connectAddress"), "", input(p, "addr", "hostAddress", { hint: "https://", mono: 1 }), "go:password:https"); },
    password(p) {
      p.form.keep ??= true;
      return step(p, t("connectPassword"), `<span class="mono">${p.arg === "https" ? "https://panel.example.org" : "192.168.1.31:27333"}</span>`, input(p, "pw", "connectPasswordLabel", { type: "password" }) + input(p, "name", "connectName", { hint: t("optional") }) +
        (p.arg === "lan" ? `<div class="warnbox">${I("warn")}<span>${t("connectPlain")}</span></div>` : "") + toggle("keep", t("connectRemember"), p.form.keep), p.arg === "lan" ? "join:lan" : "go:verify:https", "connect");
    },
    cloud() {
      const way = (id, icon, a, b) => `<button type="button" class="pick" data-act="go:${id}"><span class="ic">${I(icon)}</span><span class="grow"><b>${t(a)}</b><small>${t(b)}</small></span>${chev()}</button>`;
      return { cls: "step", bar: back(""), body: `<h1>${t("connectMethod")}</h1>${way("https", "globe", "methodHttps", "methodHttpsNote")}${way("ssh", "key", "methodSsh", "methodSshNote")}` };
    },
    ssh(p) { return step(p, t("sshTarget"), "", `<div class="two">${input(p, "addr", "sshHost", { hint: "203.0.113.24", mono: 1 })}${input(p, "port", "sshPort", { hint: "22", mono: 1 })}</div>${input(p, "user", "sshUser", { hint: "root", mono: 1 })}`, "go:sshauth"); },
    sshauth(p) {
      p.form.keep ??= false; // SSH 凭据能登录整台云主机，默认不保存
      const key = p.form.way === "key", opt = (id, k) => `<button type="button" data-act="way:${id}" aria-pressed="${(p.form.way ?? "pw") === id}" style="font:600 15px/1.2 var(--font)">${t(k)}</button>`;
      return step(p, t("sshAuth"), "", `<div class="mem" style="grid-template-columns:1fr 1fr;margin-top:18px">${opt("pw", "sshPassword")}${opt("key", "sshKeyFile")}</div>` + (key ? list(row("noop", "key", t("sshPickKey"))).replace('class="list"', 'class="list" style="margin-top:14px"') : input(p, "pw", "sshPassword", { type: "password" })) + input(p, "name", "connectName", { hint: t("optional") }) + toggle("keep", t("connectRemember"), p.form.keep), "go:verify:ssh", "connect", key);
    },
    verify(p) {
      return { cls: "step", bar: back(""), act: `<div class="grow" style="display:grid;gap:4px">${pill(`join:${p.arg}`, "check", t("verifySame"), "solid big wide")}${pill("differs", "", t("verifyDiffers"), "text wide")}</div>`,
        body: `<h1>${t("verifyTitle")}</h1><p>${t("verifyNote")}</p><div class="finger">${"9F2C 41D8 A07B E315 5C90 2BF6 88D1 4E3A 71C0 D92F 0A64 B7E8 3F15 C6A9 520D 07BE".split(" ").map(x => `<span>${x}</span>`).join("")}</div>` };
    },
    changed(p) {
      const row4 = (hex, hot) => `<div class="finger${hot ? " hot" : ""}" style="margin-top:0">${hex.split(" ").map(x => `<span>${x}</span>`).join("")}</div>`;
      return { cls: "step", bar: back(""), act: `<div class="grow" style="display:grid;gap:4px">${pill("go:password:https", "check", t("verifyTrust"), "big wide")}${pill("back", "", t("verifyDiffers"), "text wide")}</div>`,
        body: `<h1>${t("verifyChanged")}</h1><div class="warnbox">${I("warn")}<span>${t("verifyChangedNote")}</span></div>
          <div class="cap">${t("verifyNew")}</div>${row4("71C0 D92F 0A64 B7E8 3F15 C6A9 520D 07BE 9F2C 41D8 A07B E315 5C90 2BF6 88D1 4E3A", true)}
          <div class="cap">${t("verifyOld")}</div>${row4("9F2C 41D8 A07B E315 5C90 2BF6 88D1 4E3A 71C0 D92F 0A64 B7E8 3F15 C6A9 520D 07BE")}` };
    },
    local(p) {
      // 档位按手机内存给出，这里以 16 GB 的手机为例。4 GB 的手机只有一档，直接显示
      const mem = p.form.mem ?? 2, ok = p.form.eula;
      return { cls: "step", bar: back(""), act: pill("create", "play", t("localCreate"), "solid big"),
        body: `<h1>${t("localTitle")}</h1><p>${t("localDownload")}</p><div class="cap">${t("localMemory")}</div><div class="mem" style="margin:0">${[1, 2, 3, 4, 6].map(n => `<button type="button" data-act="mem:${n}" aria-pressed="${n === mem}">${n} GB</button>`).join("")}</div>
          <div style="height:14px"></div>${list(row("", "package", t("localVersion"), "", { val: "1.21.11 · Java 21" }), row("", "wifi", t("localScope"), "", { val: t("localScopeNote") }), row("go:power", "bolt", t("power"), "", { val: this.S.power ? t("powerDone") : "" }))}
          <div class="list" style="${p.nag ? "box-shadow:var(--ring-held)" : ""}"><button type="button" class="row" role="switch" aria-checked="${!!ok}" data-act="eula"><span class="ic mute">${I("doc")}</span><span class="grow"><b>${t("localEula")}</b></span><i class="sw"></i></button></div>${p.nag ? `<p class="note" style="color:var(--danger-text)">${t("localEulaNeeded")}</p>` : ""}` };
    },
    making(p) {
      const n = p.n ?? p.arg ?? 0, at = n < 4 ? 0 : n < 18 ? 1 : 2;
      return { cls: "step", bar: back(""), act: pill("back", "", t("actionCancel"), "big"),
        body: `<h1>${t("stateStarting")}</h1><div style="height:26px"></div>${cells(n)}<div class="steps">${["stepJava", "stepDownload", "stepLoad"].map((k, i) => `<div class="${i < at ? "done" : i === at ? "now" : ""}"><i class="lamp" style="${i > at ? "opacity:.35" : ""}"></i><span>${t(k)}</span><span class="mono">${i === 1 && at === 1 ? Math.round((n - 4) / 14 * 100) + "%" : ""}</span></div>`).join("")}</div>` };
    },
    power() {
      return { cls: "step", bar: back(""), act: `<div class="grow" style="display:grid;gap:4px">${pill("powered", "", t("powerOpen"), "solid big wide")}${pill("back", "", t("powerLater"), "text wide")}</div>`,
        body: `<h1>${t("power")}</h1><p>${t("powerNote")}</p><div style="height:20px"></div>${list(...["powerStep1", "powerStep2", "powerStep3"].map((k, i) => row("", String(i + 1), t(k))))}<p class="note">${t("worldSwipe")}</p>` };
    },
  };
  function input(p, key, label, { hint = "", type = "text", mono } = {}) {
    return `<label class="field"><small>${t(label)}</small><input type="${type}" class="${mono ? "mono" : ""}" data-in="${key}" autocomplete="off" autocapitalize="off" spellcheck="false" value="${esc(p.form[key] ?? "")}" placeholder="${hint}"></label>`;
  }
  function step(p, title, sub, body, next, label = "actionContinue") {
    return { cls: "step", bar: back(""), act: pill(next, "", t(label), "solid big"), body: `<h1>${title}</h1>${sub ? `<p>${sub}</p>` : ""}${body}` };
  }

  // —— 点按之后做什么 ——
  const ACTS = {
    noop() {}, "": () => {},
    scene(id, i) { show(id, +i); },
    back() { this.pop(); },
    tab(id) { if (this.tab === id) return $(".scroll", this.rootEl)?.scrollTo({ top: 0, behavior: "smooth" }); this.tab = id; this.draw(); },
    server(id, el) { this.push("server", +id, { from: el }); },
    host(id) { this.push("host", id); },
    console(id) { this.push("console", +id); },
    players(id) { this.push("players", +id); },
    backups(id) { this.push("backups", +id); },
    world(id) { this.push("world", +id); },
    go(name, arg) { this.close(); this.push(name, typeof arg === "string" ? arg : undefined); },
    start(id) { this.operate(this.S.servers[id], "start"); },
    again(id) { const h = this.host(id); h.up = true; this.draw(); },
    add() { this.sheet(`<h2>${t("hostAdd")}</h2>${this.ways()}`); },
    ask(op, id) {
      const s = this.S.servers[id], n = s.on.length, hit = n ? t("stopPlayers", { n }) : t("stopNobody");
      // 标题只说做什么，服务器名只在下面的封面条里出现一次
      const [title, icon, label] = { stop: ["actionStopServer", "stop", "actionStop"], restart: ["actionRestartServer", "refresh", "actionRestart"], export: ["worldExport", "upload", "exportConfirm"] }[op];
      if (op === "export" && s.st !== "running") return ACTS.export.call(this, id);
      this.sheet(`<h2>${t(title)}</h2>
        <div class="who fade" ${tone(s)}>${av(s)}<span class="grow"><b class="cut">${esc(s.name)}</b><small style="display:block">${this.hostName(this.host(s.host))}</small></span>${state(s.st)}</div>
        <p class="after">${op === "export" ? t("exportNote") + " " : ""}${hit}</p>
        <div class="btns">${pill(op === "export" ? `export:${id}` : `do:${op}:${id}`, icon, t(label), op === "stop" ? "kill big" : "solid big")}${pill("close", "", t("actionCancel"), "text")}</div>`);
    },
    do(op, id) { this.close(); this.operate(this.S.servers[id], op); },
    close() { this.close(); },
    export(id) {
      this.close(); const p = this.top, s = this.S.servers[id];
      const flow = [["exportSaving", 5], ["exportPacking", 12], ["exportPacking", 19], ["exportPicking", 24]];
      flow.forEach(([k, n], i) => this.later(i * 700, () => { p.busy = [k, n]; if (!i) { s.st = "stopped"; s.on = []; s.last = .1; } }));
      this.later(3000, () => { p.busy = null; p.saved = true; this.sheet(`<h2>${t("exportDone")}</h2><div class="btns">${pill(`do:start:${id}`, "play", t("actionStartServer"), "solid big")}${pill("close", "", t("keepStopped"), "text")}</div>`); });
    },
    more(id) {
      const s = this.S.servers[id], run = s.st === "running";
      this.sheet(`<div class="who fade" style="margin-top:4px;--tone:${TONES[s.core]}">${av(s)}<span class="grow"><b class="cut">${esc(s.name)}</b><small style="display:block">${s.label} ${s.mc}</small></span></div>
        <div class="rows">${run ? row("close", "copy", t("addressCopy"), s.addr[1], { end: "" }) + row(`share:${id}`, "share", t("addressShare"), "", { end: "" }) : ""}${row("close", "refresh", t("actionRefresh"), "", { end: "" })}</div>`);
    },
    hostmore(id) {
      const h = this.host(id);
      this.sheet(`<h2>${this.hostName(h)}</h2><div class="rows">${row("close", "refresh", t("actionRefresh"), "", { end: "" })}${row("close", "pencil", t("hostEdit"), "", { end: "" })}${row(`drop:${id}`, "plug", t("hostDisconnect"), "", { end: "" })}${row(`forget:${id}`, "trash", t("hostRemove"), t("hostRemoveNote"), { cls: "red", end: "" })}</div>`);
    },
    drop(id) { this.close(); this.host(id).up = false; this.draw(); },
    forget(id) { this.close(true); this.S.hosts = this.S.hosts.filter(h => h.id !== id); this.stack = this.stack.filter(p => { if (p.name === "host") p.el.remove(); return p.name !== "host"; }); this.draw(); },
    reason(id) { this.sheet(`<h2>${t("lastStartFailed")}</h2><div class="logcard log" style="margin-top:14px"><p>09:12:44 FAILED TO BIND TO PORT!</p><p>java.net.BindException: Address already in use</p></div><div class="btns">${pill(`do:start:${id}`, "play", t("actionStartServer"), "solid big")}${pill("close", "", t("actionClose"), "text")}</div>`); },
    copy(el) { el.innerHTML = I("check"); el.setAttribute("aria-label", t("addressCopied")); setTimeout(() => { el.innerHTML = I("copy"); }, 1200); },
    share(id) { const s = this.S.servers[id]; this.sheet(`<h2>${t("addressShare")}</h2><p>${esc(s.name)}<br><span class="mono">${s.addr[1]}</span></p><div class="btns">${pill("close", "", t("actionClose"), "big")}</div>`); },
    // 控制台
    fill(...c) { const p = this.top; p.form.cmd = c.slice(0, -1).join(":"); this.paint(p); $("input", p.el).focus(); },
    send() {
      const p = this.top, s = this.S.servers[p.arg], c = (p.form.cmd ?? "").trim().replace(/^\//, ""); if (!c) return;
      s.log.push("> " + c); p.form.cmd = "";
      s.log.push(`${new Date().toTimeString().slice(0, 8)} ${c === "list" ? `There are ${s.on.length} of a max of ${s.cap} players online: ${s.on.join(", ")}` : c.startsWith("say ") ? `[Server] ${c.slice(4)}` : c === "save-all" ? "Saved the game" : "Done"}`);
      this.paint(p); $("input", p.el).focus();
    },
    latest() { const s = $(".scroll", this.top.el); s.scrollTo({ top: s.scrollHeight, behavior: "smooth" }); },
    // 玩家与备份
    invite(id) { this.sheet(`<h2>${t("whitelistAdd")}</h2><label class="field" style="margin-top:14px"><small>${t("playerName")}</small><input class="mono" data-in="who" data-go="admit:${id}" autocomplete="off" autocapitalize="off" spellcheck="false" maxlength="16"></label><div class="btns">${pill(`admit:${id}`, "plus", t("whitelistAdd"), "solid big", "data-need disabled")}</div>`); if (!still()) setTimeout(() => $(".sheet input", this.glass)?.focus(), 330); },
    admit(id) { const n = this.modal.form?.who?.trim(); if (!/^\w{1,16}$/.test(n ?? "")) return; const s = this.S.servers[id]; if (!s.list.includes(n)) s.list.push(n); this.close(); this.draw(); },
    backup(id) { const p = this.top, s = this.S.servers[id]; [6, 13, 19, 24].forEach((n, i) => this.later(i * 500, () => { p.busy = n; })); this.later(2200, () => { p.busy = 0; s.backs.unshift(0); }); },
    // 添加开服机
    found() { this.stack.pop().el.remove(); this.push("password", "lan"); },
    keep() { const f = this.top.form; f.keep = !f.keep; this.draw(); },
    way(id) { this.top.form.way = id; this.draw(); },
    differs() { this.home(); },
    join(kind) {
      const id = "new" + this.S.hosts.length, n = this.S.servers.length;
      this.S.hosts.unshift({ id, kind, name: { lan: "书房的电脑", https: "新加坡云主机", ssh: "新加坡云主机" }[kind], addr: { lan: "192.168.1.31:27333", https: "panel.example.org", ssh: "root@203.0.113.24:22" }[kind], up: true });
      this.S.servers.push({ id: n, host: id, name: "晨雾谷", core: "purpur", label: "Purpur", mc: "1.21.11", st: "stopped", on: [], cap: 16, up: 0, mem: 6, last: 70, addr: ["addressLan", "192.168.1.31:25565"], list: [], white: false, backs: [], log: ["09:52:10 Stopping server"] });
      this.home();
    },
    // 本机开服
    mem(n) { this.top.form.mem = +n; this.draw(); },
    eula() { const p = this.top; p.form.eula = !p.form.eula; p.nag = false; this.draw(); },
    create() {
      const p = this.top; if (!p.form.eula) { p.nag = true; return this.draw(); }
      this.push("making"); const m = this.top;
      for (let n = 1; n <= 24; n++) this.later(n * 170, () => { m.n = n; });
      this.later(4400, () => {
        if (!this.stack.includes(m)) return;
        this.S.makePhone(p.form.mem ?? 2); this.S.servers.forEach((s, i) => { s.id = i; s.log ??= ["09:41:00 Starting minecraft server version 1.21.11", '09:41:14 Done (14.6s)! For help, type "help"']; });
        this.stack.splice(0).forEach(x => x.el.remove()); this.tab = "home"; this.push("server", 0, { quiet: true });
      });
    },
    powered() { this.S.power = true; this.pop(); },
    // 设置
    mode(m) { root.dataset.theme = m === "system" ? (matchMedia("(prefers-color-scheme: dark)").matches ? "dark" : "light") : m; refresh(); },
    scheme(s) { root.dataset.scheme = s; refresh(); },
    large() { root.toggleAttribute("data-large"); refresh(); },
    lang() { this.sheet(`<h2>${t("language")}</h2><div class="rows">${Object.entries(LANGS).map(([k, v]) => row(`speak:${k}`, "globe", v, "", { mute: k !== lang, end: k === lang ? I("check") : "" })).join("")}</div>`); },
    speak(k) { this.close(true); lang = k; refresh(); },
    about() { this.sheet(`<h2>MineDeck</h2><p>${t("aboutNote")}</p><div class="btns">${pill("close", "", t("actionClose"), "big")}</div>`); },
  };

  const SCENES = {
    manage: ["日常管理", { title: "首页", data: "failed" }, { title: "服务器", path: [["server", 0]] }, { title: "控制台", path: [["server", 0], ["console", 0]] }],
    detail: ["停止、玩家、备份", { title: "停止前确认", path: [["server", 0]], sheet: "ask:stop:0" }, { title: "玩家", path: [["server", 0], ["players", 0]] }, { title: "备份", path: [["server", 0], ["backups", 0]] }],
    connect: ["添加开服机", { title: "添加", data: "lost", sheet: "add" }, { title: "扫码", path: [["scan"]] }, { title: "核对指纹", path: [["cloud"], ["verify", "https"]] }],
    phone: ["手机开服", { title: "首次开服", path: [["local"]] }, { title: "准备中", path: [["making", 11]] }, { title: "运行中", data: "phone", path: [["server", 0]] }],
    trouble: ["异常情况", { title: "断线与登录失效", data: "trouble" }, { title: "指纹变化", path: [["changed"]] }, { title: "启动失败", data: "failed", path: [["server", 1]], sheet: "reason:1" }],
    first: ["首次使用、设置", { title: "首次使用", data: "empty" }, { title: "开服机", data: "lost", tab: "hosts" }, { title: "设置", tab: "settings" }],
  };
  function refresh() {
    root.lang = LOCALE[lang]; $("#lang").value = lang;
    $("#mode").textContent = root.dataset.theme === "dark" ? "浅色" : "深色";
    $("#larger").setAttribute("aria-pressed", root.hasAttribute("data-large"));
    phones.forEach(p => p.draw());
  }
  function show(id, only) {
    scene = SCENES[id] ? id : "manage";
    phones.forEach(p => { clearInterval(p.tick); p.jobs.forEach(clearTimeout); });
    let [, ...starts] = SCENES[scene];
    if (only !== undefined) starts = [starts[only]];
    phones = starts.map((s, i) => new Phone(i, s, i === 0));
    $("#board").replaceChildren(...phones.map(p => p.el));
    $("#scenes").innerHTML = Object.entries(SCENES).map(([k, [name]]) => `<button type="button" data-k="${k}" aria-pressed="${k === scene}">${name}</button>`).join("");
    phones.forEach(p => p.stack.forEach(x => p.paint(x)));
    fit();
  }
  const fit = () => root.style.setProperty("--fit", Math.min(1, Math.max(.6, (innerHeight - $(".desk").offsetHeight - 78) / 864)).toFixed(3));
  addEventListener("resize", fit); fit();
  $("#scenes").onclick = e => { const k = e.target.dataset.k; if (!k) return; show(k); try { history.replaceState(null, "", "?scene=" + k); } catch { /* 嵌在别的页面里时不能改地址 */ } };
  $("#lang").innerHTML = Object.entries(LANGS).map(([k, v]) => `<option value="${k}">${v}</option>`).join("");
  $("#lang").onchange = e => { lang = e.target.value; refresh(); };
  $("#mode").onclick = () => { root.dataset.theme = root.dataset.theme === "dark" ? "light" : "dark"; refresh(); };
  $("#larger").onclick = () => { root.toggleAttribute("data-large"); refresh(); };
  $("#reset").onclick = () => show(scene);
  if (["light", "dark"].includes(query.get("theme"))) root.dataset.theme = query.get("theme");
  if (query.get("large")) root.setAttribute("data-large", "");
  show(query.get("scene")); refresh();
  window.__phones = () => phones;
});
