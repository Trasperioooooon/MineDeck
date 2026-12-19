// 云服务器外壳（草图 design-system/redesign/cloud.js、cloud.css，说明 docs/计划/2026-12-15-云服务器连接-草图说明.md 第二、三节）：
// 标题栏的「现在管的是哪台」切换胶囊、点开的菜单、标题栏下面装远端界面的框、各种连接状态卡、切回本机、
// 看着云服务器时的状态轮询，以及框里发来的 minedeck:open-url 消息。
// 只在本机的 Windows 窗口里出现（程序信息到了、env.isWindow && env.isLocal && !env.isLinux、不是无界面版、平台是 Windows，
// 同设置页「云服务器」这一类的可见条件），并且至少登记了一台云服务器；否则标题栏和现在完全一样。
//
// 接口见 docs/设计与参考/API.md 的 /api/cloud/… 与conn 报告「状态和界面接入」「操作与 HTTP」两节：
//   GET  /api/cloud/conn                    → {states: [...]}，单台状态 {id, state, message, changedAt, seenFingerprint?, savedFingerprint?, retryAfter?}
//   POST /api/cloud/servers/{id}/connect    → 单台状态（body 可空或 {password?, remember?}）
//   POST /api/cloud/servers/{id}/cert       → 单台状态（{fingerprint}，传原样的 seenFingerprint）
//   POST /api/cloud/servers/{id}/entry      → {url}，一次性入口，直接给框的 src
//   POST /api/cloud/servers/{id}/leave      → {ok: true}，切回本机；十分钟内再切回这台直接取新入口，不用重连
//   POST /api/cloud/servers/{id}/disconnect → {ok: true}，取消连接或立即断开
//
// 入口地址只存在框的 src 上：不另存、不打日志、不进 localStorage 或任何地址栏。框带 sandbox，不给顶层跳转和弹窗。

import { api } from "../core/api.js";
import { appInfo } from "../core/data.js";
import { h, viewW, zoomK } from "../core/dom.js";
import { env } from "../core/env.js";
import * as host from "../core/host.js";
import * as router from "../core/router.js";
import { icon } from "../lib/icons.js";
import { setHold } from "../kit/hold.js";
import { createSwitch } from "../kit/switch.js";
import { toastErr } from "../kit/toast.js";

const POLL_MS = 5000; // 看着云服务器时每 5 秒同步一次状态
const SANDBOX = "allow-scripts allow-same-origin allow-forms allow-downloads"; // 不给 allow-top-navigation 和 allow-popups

// 状态小方点：连上了绿；连接中、等用户拿主意（核对证书、填密码）黄；出错红；还没连过淡
const dotOf = st => (st === "connected" ? "ok"
  : ["connecting", "certUnknown", "certChanged", "needPassword"].includes(st) ? "warm"
  : st && st !== "idle" ? "bad" : "");

// 指纹原值是小写十六进制 SHA-256：展示时转大写、两位一组冒号分隔、分两行（照 minedeck setup 打出来的样子）
const fmtFingerprint = fp => {
  const hex = String(fp || "").replace(/[^0-9a-fA-F]/g, "").toUpperCase();
  const groups = hex.match(/.{1,2}/g) || [];
  const half = Math.ceil(groups.length / 2);
  return groups.slice(0, half).join(":") + (groups.length > half ? "\n" + groups.slice(half).join(":") : "");
};

const fmtCount = n => `${Math.floor(n / 60)}:${String(n % 60).padStart(2, "0")}`;

// 地址怎么显示：网址连法写网址本身；SSH 写「用户@主机」，端口不是 22 时带上（同设置页）
const addrOf = s => {
  if (!s) return "";
  if (s.method === "ssh") {
    const port = Number(s.sshPort) || 22;
    return `${s.sshUser || ""}@${s.sshHost || ""}${port !== 22 ? `:${port}` : ""}`;
  }
  return s.url || "";
};

export function mountCloudShell({ pages } = {}) {
  let barEl = null;
  let pill = null;
  let servers = [];          // 登记的云服务器列表
  const states = new Map();  // id → 最近一次同步到的单台状态
  const lastShown = new Map(); // id → 最近一次画在界面上的状态（轮询靠它认出来有没有变）
  let cur = "local";         // 现在管的是「local」还是哪台云服务器
  let flowSeq = 0;           // 切台流程的序号：晚到的结果不盖新流程
  let started = false;
  let refreshing = false;

  let overlay = null, frameEl = null, cardLayer = null, cardEl = null;
  let iframe = null;
  let frameStamp = null;     // { id, changedAt }：框里装的是哪一次 connected 取的入口
  let rateTimer = 0, rateRetryAt = 0;

  let menuEl = null;
  let pollTimer = 0;

  const serverOf = id => servers.find(s => s.id === id) || null;
  const stateOf = id => states.get(id) || null;

  // 只在本机的 Windows 窗口里：程序信息到了、是本机、不是 Linux、不是无界面版、平台是 Windows（同设置页这一类的可见条件）
  const eligible = () => !!appInfo.value && env.isWindow && env.isLocal && !env.isLinux &&
    !appInfo.value.headless && (!appInfo.value.platform || appInfo.value.platform === "windows");

  const applyState = st => { if (st && typeof st === "object" && typeof st.id === "string") states.set(st.id, st); };
  const applyStates = list => { if (Array.isArray(list)) for (const st of list) applyState(st); };

  // ================= 标题栏胶囊 =================
  function mountPill(bar) {
    if (!env.isWindow || barEl) return;
    barEl = bar;
    pill = h("button", {
      type: "button", class: "cs-pill", hidden: true,
      "aria-haspopup": "menu", "aria-expanded": "false",
      onclick: () => toggleMenu(),
    });
    bar.insertBefore(pill, bar.querySelector(".tb-sp") || null);
    start();
  }

  function start() {
    if (started) return;
    started = true;
    // 程序信息到了（或变了）才定夺：够条件才取列表、显示胶囊；不够条件就收起，正看着的那台也切回本机
    appInfo.subscribe(() => {
      if (eligible()) refresh().catch(reportError);
      else {
        paintPill();
        if (cur !== "local") openLocal().catch(reportError);
      }
    });
  }

  async function refresh() {
    if (refreshing) return;
    refreshing = true;
    try {
      if (!eligible()) { servers = []; states.clear(); paintPill(); return; }
      let list = [];
      try {
        const r = await api.get("/api/cloud/servers");
        list = Array.isArray(r && r.servers) ? r.servers : [];
      } catch { list = []; }
      servers = list;
      if (servers.length) {
        try {
          const c = await api.get("/api/cloud/conn");
          applyStates(c && c.states);
        } catch { /* 状态轮询会补 */ }
      } else {
        states.clear();
        if (cur !== "local" && !serverOf(cur)) await openLocal(); // 正看着的那台被删了
      }
      paintPill();
    } finally {
      refreshing = false;
    }
  }

  function paintPill() {
    if (!pill) return;
    const show = eligible() && servers.length > 0;
    pill.hidden = !show;
    if (!show) return;
    const s = cur === "local" ? null : serverOf(cur);
    const st = s ? (stateOf(s.id) || {}).state || "" : "";
    pill.classList.toggle("cs-remote", !!s);
    pill.title = s ? addrOf(s) : "";
    pill.replaceChildren(
      h("span", { class: "cs-pill-ic", html: icon(s ? "cloud" : "monitor") }),
      h("span", { class: "cs-pill-nm", text: s ? s.name : "本机" }),
      s ? h("span", { class: "cs-dot " + dotOf(st) }) : null,
      h("span", { class: "cs-pill-chev", html: icon("chevronDown") }),
    );
  }

  // ================= 切换菜单 =================
  function toggleMenu() {
    if (menuEl) { closeMenu(); return; }
    if (!pill || pill.hidden) return;
    const m = h("div", { class: "cs-menu", role: "menu", "aria-label": "现在管的是哪台" });
    const item = (id, s) => {
      const here = id === cur;
      const st = s ? (stateOf(s.id) || {}).state || "" : "";
      return h("button", {
        type: "button", class: "cs-mi" + (here ? " here" : ""), role: "menuitemradio", "aria-checked": String(here),
        title: s ? addrOf(s) : "",
        onclick: () => {
          closeMenu();
          if (here) return;
          if (id === "local") openLocal().catch(reportError);
          else open(id).catch(reportError);
        },
      },
        h("span", { class: "cs-mi-ic", html: icon(s ? "cloud" : "monitor") }),
        h("span", { class: "cs-mi-n", text: s ? s.name : "本机" }),
        s ? h("span", { class: "cs-dot " + dotOf(st) }) : null,
        h("span", { class: "cs-mi-a", text: s ? addrOf(s) : "" }),
        h("span", { class: "cs-mi-ck" + (here ? "" : " no"), html: icon("check") }),
      );
    };
    m.append(
      item("local", null),
      h("div", { class: "cs-sep" }),
      ...servers.map(s => item(s.id, s)),
      h("div", { class: "cs-sep" }),
      h("button", {
        type: "button", class: "cs-mi", role: "menuitem",
        onclick: () => { closeMenu(); openLocal().catch(reportError); router.go("/settings/cloud"); },
      },
        h("span", { class: "cs-mi-ic", html: icon("gear") }),
        h("span", { class: "cs-mi-n", text: "管理云服务器…" }),
      ),
    );
    (document.getElementById("menus") || document.body).append(m);
    // 摆在胶囊下面，左右不出窗口（整页缩放时按设计像素算，同共用菜单）
    const k = zoomK();
    const r = pill.getBoundingClientRect();
    const left = Math.min(Math.max(8, r.left / k), Math.max(8, viewW() - m.offsetWidth - 8));
    m.style.left = Math.round(left) + "px";
    m.style.top = Math.round(r.bottom / k + 6) + "px";
    pill.classList.add("open");
    pill.setAttribute("aria-expanded", "true");
    menuEl = m;
    document.addEventListener("pointerdown", onDocDown, true);
    document.addEventListener("keydown", onMenuKey, true);
    window.addEventListener("blur", onWinBlur);
    window.addEventListener("resize", onWinResize);
  }

  function closeMenu() {
    if (!menuEl) return;
    const m = menuEl;
    menuEl = null;
    document.removeEventListener("pointerdown", onDocDown, true);
    document.removeEventListener("keydown", onMenuKey, true);
    window.removeEventListener("blur", onWinBlur);
    window.removeEventListener("resize", onWinResize);
    m.remove();
    if (pill) { pill.classList.remove("open"); pill.setAttribute("aria-expanded", "false"); }
  }
  const onDocDown = e => {
    if (!menuEl) return;
    const t = e.target;
    if (t instanceof Node && (menuEl.contains(t) || (pill && pill.contains(t)))) return;
    closeMenu();
  };
  const onMenuKey = e => { if (e.key === "Escape" && menuEl) { e.preventDefault(); closeMenu(); } };
  const onWinBlur = () => closeMenu();
  const onWinResize = () => closeMenu();

  // ================= 标题栏下面的整块：框 + 状态卡 =================
  function buildOverlay() {
    frameEl = h("div", { class: "cs-frame", hidden: true });
    cardLayer = h("div", { class: "cs-card-layer", hidden: true });
    overlay = h("div", { class: "cs-overlay", hidden: true }, frameEl, cardLayer);
    document.body.append(overlay);
  }

  function showOverlay() {
    if (!overlay) buildOverlay();
    if (overlay.hidden) {
      // 接到 body 末尾再展开：比后挂的 AI 抽屉根节点先画（那一刻框已经卸掉，挪动不重载任何东西）
      document.body.append(overlay);
      overlay.hidden = false;
    }
    document.body.classList.add("cs-on");
    if (pages) pages.inert = true;
    for (const id of ["dock", "wnav"]) {
      const el = document.getElementById(id);
      if (el) el.inert = true;
    }
  }

  function hideOverlay() {
    if (!overlay) return;
    overlay.hidden = true;
    document.body.classList.remove("cs-on");
    if (pages) pages.inert = false;
    for (const id of ["dock", "wnav"]) {
      const el = document.getElementById(id);
      if (el) el.inert = false;
    }
  }

  function mountFrame(id, url) {
    removeFrame();
    const s = serverOf(id);
    iframe = h("iframe", {
      class: "cs-iframe",
      title: s ? `${s.name} 上的 MineDeck` : "云服务器上的 MineDeck",
      sandbox: SANDBOX,
      src: url,
    });
    frameEl.append(iframe);
  }

  // 收起框：先清掉 src 再移除，免得后台还在跑
  function removeFrame() {
    if (frameEl) frameEl.hidden = true;
    if (!iframe) return;
    try { iframe.src = "about:blank"; } catch { /* 忽略 */ }
    iframe.remove();
    iframe = null;
    frameStamp = null;
  }

  // ================= 切台流程 =================
  async function open(id) {
    const s = serverOf(id);
    if (!s || cur === id) return;
    const seq = ++flowSeq;
    const prev = cur;
    cur = id;
    closeMenu();
    removeFrame();
    clearInterval(rateTimer); rateTimer = 0;
    showOverlay();
    paintPill();
    if (prev !== "local") leaveServer(prev); // 不等它：连另一台时后端自己会关掉原中转口
    schedulePoll();
    await connectFlow(id, seq);
  }

  async function openLocal() {
    if (cur === "local") return;
    ++flowSeq;
    const prev = cur;
    cur = "local";
    closeMenu();
    stopPoll();
    clearInterval(rateTimer); rateTimer = 0;
    removeFrame();
    if (cardLayer) { cardLayer.hidden = true; cardLayer.replaceChildren(); cardEl = null; }
    hideOverlay();
    paintPill();
    leaveServer(prev);
  }

  function leaveServer(id) {
    api.post(`/api/cloud/servers/${encodeURIComponent(id)}/leave`).catch(() => { /* 留不留下不挡切换 */ });
  }

  async function connectFlow(id, seq) {
    // 先看后端现在是什么状态：留着的连接（切回本机十分钟内）直接取入口，不用重连
    let st = null;
    try {
      const r = await api.get("/api/cloud/conn");
      if (seq !== flowSeq || cur !== id) return;
      applyStates(r && r.states);
      st = stateOf(id);
    } catch { /* 查询失败就直接 connect */ }
    if (seq !== flowSeq || cur !== id) return;
    paintPill();
    if (st && st.state === "connected") {
      lastShown.set(id, st);
      await enterConnected(id, st, seq);
      return;
    }
    showStateCard(id, { id, state: "connecting", message: "", changedAt: "" });
    let res = null;
    try {
      res = await api.post(`/api/cloud/servers/${encodeURIComponent(id)}/connect`, {});
    } catch (e) {
      if (seq !== flowSeq || cur !== id) return;
      showStateCard(id, { id, state: "unreachable", message: (e && e.raw) || "连接请求失败", changedAt: "" });
      return;
    }
    if (seq !== flowSeq || cur !== id) return;
    applyState(res);
    lastShown.set(id, res);
    paintPill();
    await handleState(id, res, seq);
  }

  async function handleState(id, st, seq) {
    if (seq !== flowSeq || cur !== id) return;
    if (st && st.state === "connected") { await enterConnected(id, st, seq); return; }
    showStateCard(id, st || { id, state: "unreachable", message: "连接失败", changedAt: "" });
  }

  async function enterConnected(id, st, seq) {
    let r = null;
    try {
      r = await api.post(`/api/cloud/servers/${encodeURIComponent(id)}/entry`);
    } catch (e) {
      if (seq !== flowSeq || cur !== id) return;
      // 入口取失败（可能已经不是 connected 了）：重新同步一次状态，照状态卡走
      try {
        const c = await api.get("/api/cloud/conn");
        if (seq !== flowSeq || cur !== id) return;
        applyStates(c && c.states);
        const s2 = stateOf(id);
        if (s2 && s2.state !== "connected") { lastShown.set(id, s2); showStateCard(id, s2); return; }
      } catch { /* 同步失败就按下面报 */ }
      showStateCard(id, { id, state: "unreachable", message: (e && e.raw) || "无法打开这台云服务器的界面", changedAt: "" });
      return;
    }
    if (seq !== flowSeq || cur !== id) return;
    const url = r && typeof r.url === "string" ? r.url : "";
    if (!url) {
      showStateCard(id, { id, state: "unreachable", message: "入口地址无效", changedAt: "" });
      return;
    }
    mountFrame(id, url);
    frameStamp = { id, changedAt: (st && st.changedAt) || "" };
    lastShown.set(id, st || stateOf(id));
    clearInterval(rateTimer); rateTimer = 0;
    cardEl = null;
    cardLayer.replaceChildren();
    cardLayer.hidden = true;
    frameEl.hidden = false;
  }

  // ================= 状态轮询（只在看着云服务器时跑） =================
  function schedulePoll() {
    stopPoll();
    if (cur === "local" || document.hidden) return;
    pollTimer = setTimeout(async () => {
      pollTimer = 0;
      await pollOnce().catch(() => {});
      schedulePoll();
    }, POLL_MS);
  }
  function stopPoll() {
    if (pollTimer) { clearTimeout(pollTimer); pollTimer = 0; }
  }

  async function pollOnce() {
    const id = cur;
    if (id === "local") return;
    const seq = flowSeq;
    let r = null;
    try { r = await api.get("/api/cloud/conn"); } catch { return; } // 网络抖动不打断，下一轮照常
    if (seq !== flowSeq || cur !== id) return;
    applyStates(r && r.states);
    paintPill();
    const st = stateOf(id);
    if (!st) return;
    const prev = lastShown.get(id);
    if (st.state === "connected") {
      // connected 的时间变了（中间可能没看到 connecting）也要重新取一次入口
      if (!iframe || !frameStamp || frameStamp.id !== id || frameStamp.changedAt !== st.changedAt) {
        await enterConnected(id, st, seq);
      }
      return;
    }
    if (st.state === "rateLimited" && prev && prev.state === "rateLimited" && cardEl) {
      // 还在限流：只按服务器给的剩余秒数校正倒计时，不重画卡
      rateRetryAt = Date.now() + Math.max(0, Number(st.retryAfter) || 0) * 1000;
      lastShown.set(id, st);
      return;
    }
    const changed = !prev || prev.state !== st.state || prev.changedAt !== st.changedAt;
    if (changed) {
      lastShown.set(id, st);
      showStateCard(id, st); // 变成 needPassword 这类状态时，卡盖在框上面
    }
  }

  document.addEventListener("visibilitychange", () => {
    if (document.hidden) stopPoll();
    else if (cur !== "local") schedulePoll();
  });

  // ================= 框里发来的消息 =================
  // 只接这个 iframe 的 contentWindow 发来的、type 是 minedeck:open-url 的消息；地址只认 http / https，
  // 交给现有的打开外部链接的函数。别的来源、别的类型一律忽略。
  window.addEventListener("message", e => {
    if (!iframe || e.source !== iframe.contentWindow) return;
    const d = e.data;
    if (!d || typeof d !== "object" || d.type !== "minedeck:open-url") return;
    let u = null;
    try { u = new URL(String(d.url || "")); } catch { return; }
    if (u.protocol !== "http:" && u.protocol !== "https:") return;
    host.openURL(u.href);
  });

  // ================= 连接状态卡 =================
  const cardBtn = (label, tone, onclick, extra = {}) => h("button", {
    type: "button", class: "k-btn" + (tone ? ` k-btn-${tone}` : ""), onclick, ...extra,
  }, label);

  function cardShell({ ic, tone = "", title, sub, wide = false, body, acts, label }) {
    return h("div", { class: "cs-card" + (wide ? " is-wide" : ""), role: "group", "aria-label": label || title },
      h("div", { class: "cs-card-col" },
        h("div", { class: "cs-card-head" },
          h("span", { class: "cs-card-ic" + (tone ? ` is-${tone}` : ""), html: icon(ic) }),
          h("div", { class: "cs-card-ttl" },
            h("h3", { class: "cs-card-title", text: title }),
            sub ? h("span", { class: "cs-card-sub", text: sub }) : null,
          ),
        ),
        h("div", { class: "cs-card-body" }, body),
      ),
      h("div", { class: "cs-card-acts" }, acts),
    );
  }

  function renderCard(card) {
    cardEl = card;
    cardLayer.replaceChildren(card);
    cardLayer.hidden = false;
    const f = card.querySelector("[data-autofocus]") || card.querySelector(".k-btn-pri:not(:disabled)") || card.querySelector(".cs-card-acts .k-btn");
    if (f && typeof f.focus === "function") f.focus({ preventScroll: true });
  }

  function setCardBusy(on) {
    if (!cardEl) return;
    cardEl.querySelectorAll("button").forEach(b => { b.disabled = !!on; });
  }

  function showStateCard(id, st) {
    const s = serverOf(id);
    if (!s || cur !== id || !cardLayer) return;
    clearInterval(rateTimer); rateTimer = 0;
    const name = `「${s.name}」`;
    const sub = addrOf(s);
    const back = cardBtn("切回本机", "", () => { openLocal().catch(reportError); });
    const S = (st && st.state) || "idle";
    let card = null;

    switch (S) {
      case "connecting": {
        card = cardShell({
          ic: "refresh", title: `正在连接${name}`, sub, label: s.name,
          body: [h("p", { class: "cs-p", text: "正在探测服务器、核对证书并登录，请稍候。" })],
          acts: [cardBtn("取消", "", () => { cancelConnect(id); })],
        });
        card.querySelector(".cs-card-ic").classList.add("cs-spin");
        break;
      }
      case "certUnknown": {
        card = cardShell({
          ic: "lock", title: `核对${name}的证书`, sub, wide: true, label: s.name,
          body: [
            h("p", { class: "cs-p", text: "这台服务器用的是 MineDeck 生成的自签名证书。首次连接请确认下面的指纹与服务器上的一致，确认后本机会记住这张证书。" }),
            h("div", { class: "cs-f" },
              h("span", { class: "cs-lb", text: "证书指纹（SHA-256）" }),
              h("div", { class: "cs-code", text: fmtFingerprint(st.seenFingerprint) }),
            ),
            h("p", { class: "cs-faint", text: "在服务器上运行 sudo openssl x509 -in /var/lib/minedeck/data/tls-selfsigned.crt -noout -fingerprint -sha256 可查看指纹，输出应与上面一致。" }),
          ],
          acts: [
            cardBtn("取消", "", () => { cancelConnect(id); }),
            cardBtn("信任并连接", "pri", () => { trustCert(id, st); }),
          ],
        });
        break;
      }
      case "certChanged": {
        const backBtn = cardBtn("切回本机", "", () => { openLocal().catch(reportError); }, { "data-autofocus": true });
        card = cardShell({
          ic: "warn", tone: "danger", title: `${name}的证书已变更`, sub, wide: true, label: s.name,
          body: [
            h("p", { class: "cs-p", text: "与上次记录的指纹不一致。若刚在服务器上重新生成过证书（minedeck tls-regen），核对无误后可信任；否则请勿继续，连接可能已被他人拦截。" }),
            h("div", { class: "cs-pair" },
              h("div", { class: "cs-f" },
                h("span", { class: "cs-lb", text: "上次记录" }),
                h("div", { class: "cs-code is-old", text: fmtFingerprint(st.savedFingerprint) }),
              ),
              h("div", { class: "cs-f" },
                h("span", { class: "cs-lb", text: "本次" }),
                h("div", { class: "cs-code", text: fmtFingerprint(st.seenFingerprint) }),
              ),
            ),
          ],
          acts: [backBtn, cardBtn("仍然信任", "dgr", () => { trustCert(id, st); })],
        });
        break;
      }
      case "needPassword":
      case "badPassword": {
        const bad = S === "badPassword";
        const input = h("input", {
          class: "cs-in" + (bad ? " is-bad" : ""), type: "password", autocomplete: "off", spellcheck: "false",
          "aria-label": "访问密码", placeholder: "服务器上 MineDeck 的访问密码", "data-autofocus": true,
        });
        const msg = h("div", { class: "cs-msg", text: bad ? (st.message || "访问密码不正确，请重新输入") : (st.message || "") });
        const sw = createSwitch({
          label: "记住访问密码",
          checked: s.rememberPassword !== false,
          tip: "使用 Windows 系统加密保存在本机，仅当前 Windows 用户可解密；关闭后，登录过期时需重新输入",
        });
        const login = cardBtn("连接", "pri", () => { submitPassword(); });
        const submitPassword = async () => {
          const pw = input.value;
          if (!pw) { setHold(login, "请输入访问密码", { target: input }); return; }
          const seq = flowSeq;
          setCardBusy(true);
          try {
            const res = await api.post(`/api/cloud/servers/${encodeURIComponent(id)}/connect`, { password: pw, remember: sw.checked });
            if (seq !== flowSeq || cur !== id) return;
            applyState(res);
            lastShown.set(id, res);
            paintPill();
            await handleState(id, res, seq);
          } catch (e) {
            if (seq !== flowSeq || cur !== id) return;
            setCardBusy(false);
            toastErr("连接失败", e);
          }
        };
        input.addEventListener("input", () => {
          input.classList.remove("is-bad");
          if (bad) msg.textContent = "";
          setHold(login, input.value ? "" : "请输入访问密码", { target: input });
        });
        input.addEventListener("keydown", e => { if (e.key === "Enter") { e.preventDefault(); login.click(); } });
        setHold(login, "请输入访问密码", { target: input });
        card = cardShell({
          ic: "lock", tone: bad ? "danger" : "", title: `登录${name}`, sub, label: s.name,
          body: [
            h("div", { class: "cs-f" },
              h("span", { class: "cs-lb", text: "访问密码" }),
              input,
              msg,
            ),
            sw.el,
            h("p", { class: "cs-faint", text: "连续输错 5 次将被限制登录 15 分钟" }),
          ],
          acts: [back, login],
        });
        break;
      }
      case "rateLimited": {
        const num = h("span", { class: "cs-count-num" });
        const retry = cardBtn("重试", "pri", () => { retryConnect(id); });
        retry.disabled = true;
        card = cardShell({
          ic: "clock", tone: "warn", title: "登录尝试过多", sub, label: s.name,
          body: [
            h("p", { class: "cs-p", text: st.message || `${name}已临时限制这台电脑所在地址的登录。` }),
            h("div", { class: "cs-count" }, num, h("span", { class: "cs-count-lb", text: "后可重试" })),
          ],
          acts: [back, retry],
        });
        rateRetryAt = Date.now() + Math.max(0, Number(st.retryAfter) || 0) * 1000;
        const tick = () => {
          const left = Math.max(0, Math.ceil((rateRetryAt - Date.now()) / 1000));
          num.textContent = fmtCount(left);
          retry.disabled = left > 0;
          if (left <= 0 && rateTimer) { clearInterval(rateTimer); rateTimer = 0; }
        };
        tick();
        rateTimer = setInterval(tick, 1000);
        break;
      }
      case "tooOld": {
        card = cardShell({
          ic: "info", tone: "warn", title: `${name}上的 MineDeck 版本太老`, sub, label: s.name,
          body: [h("p", { class: "cs-p", text: st.message || "服务器上的 MineDeck 版本过旧，不支持远程登录。请先在服务器上更新 MineDeck，再重新连接。" })],
          acts: [back, cardBtn("重试", "pri", () => { retryConnect(id); })],
        });
        break;
      }
      case "unreachable": {
        card = cardShell({
          ic: "warn", tone: "danger", title: `无法连接到${name}`, sub, label: s.name,
          body: [
            h("div", { class: "cs-err", text: st.message || "连接失败" }),
            h("p", { class: "cs-faint", text: "请确认服务器上的 MineDeck 正在运行、网络通畅；云服务器还要在云厂商控制台的安全组中放行管理端口。" }),
          ],
          acts: [
            back,
            cardBtn("编辑…", "", () => { openLocal().catch(reportError); router.go("/settings/cloud"); }),
            cardBtn("重试", "pri", () => { retryConnect(id); }),
          ],
        });
        break;
      }
      default: {
        card = cardShell({
          ic: "warn", tone: "warn", title: `与${name}的连接已断开`, sub, label: s.name,
          body: [h("p", { class: "cs-p", text: (st && st.message) || "现在没有连接，可以重试。" })],
          acts: [back, cardBtn("重试", "pri", () => { retryConnect(id); })],
        });
      }
    }
    renderCard(card);
  }

  async function cancelConnect(id) {
    const seq = flowSeq;
    setCardBusy(true);
    try { await api.post(`/api/cloud/servers/${encodeURIComponent(id)}/disconnect`); } catch { /* 取消失败也回本机 */ }
    if (seq === flowSeq && cur === id) await openLocal();
  }

  async function trustCert(id, st) {
    const seq = flowSeq;
    setCardBusy(true);
    try {
      const res = await api.post(`/api/cloud/servers/${encodeURIComponent(id)}/cert`, { fingerprint: st.seenFingerprint });
      if (seq !== flowSeq || cur !== id) return;
      applyState(res);
      lastShown.set(id, res);
      paintPill();
      await handleState(id, res, seq);
    } catch (e) {
      if (seq !== flowSeq || cur !== id) return;
      setCardBusy(false);
      toastErr("确认证书失败", e);
    }
  }

  async function retryConnect(id) {
    const seq = flowSeq;
    setCardBusy(true);
    try {
      const res = await api.post(`/api/cloud/servers/${encodeURIComponent(id)}/connect`, {});
      if (seq !== flowSeq || cur !== id) return;
      applyState(res);
      lastShown.set(id, res);
      paintPill();
      await handleState(id, res, seq);
    } catch (e) {
      if (seq !== flowSeq || cur !== id) return;
      setCardBusy(false);
      toastErr("连接失败", e);
    }
  }

  // ================= 对外面（main.js 交给页面）的接口 =================
  return {
    mountPill,
    open: id => open(id).catch(reportError),
    openLocal: () => openLocal().catch(reportError),
    current: () => cur,
    stateOf: id => (stateOf(id) || {}).state || "",
    refresh: () => refresh().catch(reportError),
    eligible,
  };
}
