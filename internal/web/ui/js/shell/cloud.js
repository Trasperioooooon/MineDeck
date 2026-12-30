// 云服务器外壳（草图 design-system/redesign/cloud.js、cloud.css，说明 docs/计划/2026-12-15-云服务器连接-草图说明.md 第二、三节）：
// 标题栏的「现在管的是哪台」切换胶囊、点开的菜单、标题栏下面装远端界面的框、各种连接状态卡、切回本机、
// 看着云服务器时的状态轮询，以及框里那一页发来的 minedeck:… 消息（外链、切回本机、有没有在上传、有几项没保存的修改）。
// 只在本机的 Windows 窗口里出现（程序信息到了、env.isWindow && env.isLocal && !env.isLinux、不是无界面版、平台是 Windows，
// 同设置页「云服务器」这一类的可见条件，判断共用 core/env.js 的 cloudEligible）；条件成立胶囊就一直显示
// （一台都没登记时菜单里是「本机」和「添加云服务器…」），只有本机还没走完首次引导时不出。
//
// 接口见 docs/设计与参考/API.md 的 /api/cloud/… 与 conn 报告「状态和界面接入」「操作与 HTTP」两节，
// SSH 连法的状态、字段、接口照 docs/计划/2026-12-19-云服务器SSH连法-契约.md：
//   GET  /api/cloud/conn                    → {states: [...]}，单台状态 {id, state, message, changedAt,
//                                             seenFingerprint?, savedFingerprint?, retryAfter?,
//                                             seenHostKey?, savedHostKey?, detail?, command?}
//   POST /api/cloud/servers/{id}/connect    → 单台状态（body 可空或 {password?, remember?}；
//                                             SSH 连法另收 {sshPassword?, keyPassphrase?, remember?}，不认 password）
//   POST /api/cloud/servers/{id}/cert       → 单台状态（{fingerprint}，传原样的 seenFingerprint）
//   POST /api/cloud/servers/{id}/hostkey    → 单台状态（{hostKey}，传原样的 seenHostKey；SSH 连法核对主机密钥）
//   POST /api/cloud/servers/{id}/token      → 单台状态（{line}，用户贴进来的 minedeck url 整行；SSH 连法读不到本机令牌时）
//   POST /api/cloud/servers/{id}/entry      → {url}，一次性入口，直接给框的 src
//   POST /api/cloud/servers/{id}/leave      → {ok: true}，切回本机；十分钟内再切回这台直接取新入口，不用重连
//   POST /api/cloud/servers/{id}/disconnect → {ok: true}，取消连接或立即断开
// SSH 连法独有的九种状态：hostKeyUnknown、hostKeyChanged、needSSHPassword、needKeyPassphrase、badKeyPassphrase、
// sshAuthFailed、keyError、needToken、forwardingDisabled（另有 connecting、unreachable 两张卡按连法换文案）
//
// 入口地址只存在框的 src 上：不另存、不打日志、不进 localStorage 或任何地址栏。框带 sandbox，不给顶层跳转和弹窗。

import { api } from "../core/api.js";
import { appInfo } from "../core/data.js";
import { h, viewH, viewW, zoomK, tr } from "../core/dom.js";
import { cloudEligible, env } from "../core/env.js";
import * as host from "../core/host.js";
import * as router from "../core/router.js";
import { icon } from "../lib/icons.js";
import { createCopyButton } from "../kit/copy.js";
import { setHold } from "../kit/hold.js";
import { createSwitch } from "../kit/switch.js";
import { errSummary, toast } from "../kit/toast.js";
import { markWindowDialog, showDeferred } from "./close-ask.js";
import { askLeave, askLeaveUpload } from "./guard.js";

const POLL_MS = 5000; // 看着云服务器时每 5 秒同步一次状态
const SANDBOX = "allow-scripts allow-same-origin allow-forms allow-downloads"; // 不给 allow-top-navigation 和 allow-popups

// 状态小方点：连上了绿；连接中、等用户拿主意（核对证书/主机密钥、填密码/口令、贴令牌）黄；出错红；还没连过淡
// （sshAuthFailed、keyError、forwardingDisabled 等出错的状态走下面的默认分支，是红的）
const dotOf = st => (st === "connected" ? "ok"
  : ["connecting", "certUnknown", "certChanged", "needPassword",
    "hostKeyUnknown", "hostKeyChanged", "needSSHPassword", "needKeyPassphrase", "badKeyPassphrase", "needToken",
  ].includes(st) ? "warm"
  : st && st !== "idle" ? "bad" : "");

// 指纹原值是小写十六进制 SHA-256：展示时转大写、两位一组冒号分隔、分两行（照 minedeck setup 打出来的样子）
const fmtFingerprint = fp => {
  const hex = String(fp || "").replace(/[^0-9a-fA-F]/g, "").toUpperCase();
  const groups = hex.match(/.{1,2}/g) || [];
  const half = Math.ceil(groups.length / 2);
  return groups.slice(0, half).join(":") + (groups.length > half ? "\n" + groups.slice(half).join(":") : "");
};

const fmtCount = n => `${Math.floor(n / 60)}:${String(n % 60).padStart(2, "0")}`;

// 主机密钥指纹是 <类型> SHA256:<base64> 的写法：卡上原样显示（等宽、可换行），不转大写、不加冒号。
// 查看命令按密钥类型给（契约的对应表）：ssh-ed25519 / ecdsa-sha2-* / ssh-rsa 分别对应三份 host key 公钥
const hostKeyCmdOf = hk => {
  const type = String(hk || "").split(" ")[0] || "";
  const file = type === "ssh-ed25519" ? "/etc/ssh/ssh_host_ed25519_key.pub"
    : type.startsWith("ecdsa-sha2-") ? "/etc/ssh/ssh_host_ecdsa_key.pub"
    : type === "ssh-rsa" ? "/etc/ssh/ssh_host_rsa_key.pub" : "";
  return file ? `ssh-keygen -lf ${file}` : "";
};

// 私钥路径的最后一段（文件名），口令卡的副标题、认证失败的说明里用
const fileNameOf = p => String(p || "").replace(/\\/g, "/").split("/").pop() || "";

// 一行原文 + 右边一颗复制键（detail 原样报错、让用户在服务器上运行的命令都这么显示）
const copyRow = (cls, text, label) => h("div", { class: "cs-copy-row" },
  h("div", { class: cls, text }),
  createCopyButton({ text, label, tip: label }),
);
const detailRow = text => copyRow("cs-err", text, "复制错误信息");
const codeRow = text => copyRow("cs-code", text, "复制命令");

// 地址怎么显示：网址连法写网址本身；SSH 写「用户@主机」，端口不是 22 时带上（同设置页）
const addrOf = s => {
  if (!s) return "";
  if (s.method === "ssh") {
    const port = Number(s.sshPort) || 22;
    return `${s.sshUser || ""}@${s.sshHost || ""}${port !== 22 ? `:${port}` : ""}`;
  }
  return s.url || "";
};

/**
 * o：pages 本机页面的容器；needsWelcome() 本机还没走完首次引导；
 * onHeld(on, stay) 报告框内有无上传或未保存的修改。已答复离开后上传失败，以 stay 撤销整窗离开。
 */
export function mountCloudShell({ pages, needsWelcome, onHeld } = {}) {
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
  let rateTick = null;       // 限流卡的倒计时函数：窗口藏起来时停，回来时接着走
  let pendingEntry = null;   // { id, seq }：窗口藏着时到了 connected，等窗口回来再取入口
  let rememberPick = null;   // 这一次切台流程里用户在密码卡上拨过的「记住访问密码」（null = 还没拨过，取这台的设置）
  let dialogWatch = null;    // 看着云服务器时盯着本机新弹的对话框
  let frameHeld = false;     // 框里那一页说它有离开就会中断的事（正在上传）
  let frameUnsaved = 0;      // 框里那一页说它有几项没保存的修改
  let asked = null;          // 正在问能不能离开框里那一页：{ p, watch, box: 正开着的框, recheck, failed: 问着时上传失败、又没有撤销离开 }，见 askFrame
  let passed = false;        // 这一次关窗、刷新里已经答过离开框里那一页
  let revoked = false;       // 这个框已经凭上传失败撤销过一次离开。去留不能由远端的页面决定：同一个框只认一次，之后只是不自动放行，确认框留着由用户选
  let goSeq = 0;             // 用户要去别处的序号（问着时又选了别的，最后一次算数）

  const serverOf = id => servers.find(s => s.id === id) || null;

  // 本机的业务对话框（删除确认、表单之类）。窗口本身的关窗确认和关窗时问离开的框（「有未保存的修改」「文件正在上传」）打了 is-window，不算
  const localDialogs = () => [...document.querySelectorAll("#dialogs > .k-mask:not(.is-leave):not(.is-window)")];

  // 看着云服务器时，本机新弹的对话框不在云服务器界面上弹：藏起来（display: none + inert，按键也不接），
  // 胶囊上加一个小点；切回本机时再放出来（12-19 定，防止在云服务器界面上点到本机的确认框、操作错机器）
  function deferDialog(m) {
    if (m.classList.contains("is-window") || m.classList.contains("cs-deferred")) return;
    // 状态卡上复制键写不进剪贴板时弹的「请手动复制」：是用户刚在卡上点出来的、只有原文和「关闭」，当场要看到，不推迟
    if (m.querySelector(".k-copy-fb")) return;
    m.classList.add("cs-deferred");
    m.inert = true;
    dialogWatch.observe(m, { attributeFilter: ["inert"] }); // 关窗时放出来了（markWindowDialog）：重画胶囊上的小点
  }
  function watchDialogs() {
    const box = document.getElementById("dialogs");
    if (!box || dialogWatch) return;
    dialogWatch = new MutationObserver(() => {
      for (const m of localDialogs()) deferDialog(m);
      paintPill();
    });
    for (const m of localDialogs()) deferDialog(m);
    dialogWatch.observe(box, { childList: true });
  }
  function releaseDialogs() {
    if (dialogWatch) { dialogWatch.disconnect(); dialogWatch = null; }
    // 从下往上放，最上面那个最后拿到焦点
    for (const m of document.querySelectorAll("#dialogs > .k-mask.cs-deferred")) showDeferred(m);
  }
  const hasDeferred = () => !!document.querySelector("#dialogs > .k-mask.cs-deferred");
  const stateOf = id => states.get(id) || null;

  // 只在本机的 Windows 窗口里出现（判断共用 core/env.js 的 cloudEligible，新建向导第一步的入口也用它）
  const eligible = cloudEligible;

  // 本机还没走完首次引导时不出胶囊（契约 12-19 第 3 条）：走没走完由 main.js 交进来的函数判断（同它自己决定出不出引导页的 needsWelcome）
  const welcomePending = () => (typeof needsWelcome === "function" ? !!needsWelcome() : false);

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

  // 正在刷新时又来一次（比如删除紧跟着添加）：记下来，这一轮完了再补一轮，不吞掉
  let refreshAgain = false;
  async function refresh() {
    if (refreshing) { refreshAgain = true; return; }
    refreshing = true;
    try {
      await refreshOnce();
    } finally {
      refreshing = false;
    }
    if (refreshAgain) { refreshAgain = false; await refresh(); }
  }

  async function refreshOnce() {
    if (!eligible()) { servers = []; states.clear(); paintPill(); return; }
    let list = [];
    try {
      const r = await api.get("/api/cloud/servers");
      list = Array.isArray(r && r.servers) ? r.servers : [];
    } catch { list = []; }
    servers = list;
    // 删掉的台不留状态；正看着的那台被删了就切回本机（不管还剩几台）
    for (const id of [...states.keys()]) if (!serverOf(id)) states.delete(id);
    for (const id of [...lastShown.keys()]) if (!serverOf(id)) lastShown.delete(id);
    if (cur !== "local" && !serverOf(cur)) await openLocal();
    if (servers.length) {
      try {
        const c = await api.get("/api/cloud/conn");
        applyStates(c && c.states);
      } catch { /* 状态轮询会补 */ }
    }
    paintPill();
  }

  function paintPill() {
    if (!pill) return;
    // 条件成立胶囊就一直在（一台都没登记时菜单里是「本机」和「添加云服务器…」）；正看着云服务器时也始终在：
    // 引导保存失败等情况下从设置里连过去，也要有切回本机的入口（12-19 Codex 审查）。本机还没走完首次引导时不出
    const show = eligible() && (cur !== "local" || !welcomePending());
    pill.hidden = !show;
    if (!show) return;
    const s = cur === "local" ? null : serverOf(cur);
    const st = s ? (stateOf(s.id) || {}).state || "" : "";
    const waiting = !!s && hasDeferred();
    pill.classList.toggle("cs-remote", !!s);
    pill.title = waiting ? "本机有待处理的对话框，切回本机查看" : s ? addrOf(s) : "";
    // replaceChildren 会把 null 当成文字「null」插进去，先滤掉
    pill.replaceChildren(...[
      h("span", { class: "cs-pill-ic", html: icon(s ? "cloud" : "monitor") }),
      h("span", { class: "cs-pill-nm", text: s ? s.name : tr("shell.cloud.local", "本机") }),
      s ? h("span", { class: "cs-dot " + dotOf(st) }) : null,
      waiting ? h("span", { class: "cs-pill-wait", "aria-label": "本机有待处理的对话框" }) : null,
      h("span", { class: "cs-pill-chev", html: icon("chevronDown") }),
    ].filter(Boolean));
  }

  // ================= 切换菜单 =================
  function toggleMenu() {
    if (menuEl) { closeMenu(); return; }
    if (!pill || pill.hidden) return;
    const m = h("div", { class: "cs-menu", role: "menu", "aria-label": tr("shell.cloud.switch", "切换管理的服务器") });
    // 本机有对话框开着时不让切到云服务器：先把本机的事处理完（12-19 定）
    const blocked = cur === "local" && localDialogs().length > 0;
    const item = (id, s) => {
      const here = id === cur;
      const st = s ? (stateOf(s.id) || {}).state || "" : "";
      const off = blocked && id !== "local";
      return h("button", {
        type: "button", class: "cs-mi" + (here ? " here" : ""), role: "menuitemradio", "aria-checked": String(here),
        "aria-disabled": off ? "true" : undefined,
        title: off ? "请先处理本机的对话框" : s ? addrOf(s) : "",
        onclick: () => {
          if (off) return;
          closeMenu();
          if (here) return;
          leaveFrame(() => (id === "local" ? openLocal() : open(id)));
        },
      },
        h("span", { class: "cs-mi-ic", html: icon(s ? "cloud" : "monitor") }),
        h("span", { class: "cs-mi-n", text: s ? s.name : tr("shell.cloud.current", "本机") }),
        s ? h("span", { class: "cs-dot " + dotOf(st) }) : null,
        h("span", { class: "cs-mi-a", text: s ? addrOf(s) : "" }),
        h("span", { class: "cs-mi-ck" + (here ? "" : " no"), html: icon("check") }),
      );
    };
    // 最后一项：一台都没登记时是「添加云服务器…」（加号图标），有登记时照旧是「管理云服务器…」；
    // 两种都先切回本机、关菜单，再去 #/settings/cloud
    const items = [item("local", null), h("div", { class: "cs-sep" }), ...servers.map(s => item(s.id, s))];
    if (servers.length) items.push(h("div", { class: "cs-sep" }));
    items.push(h("button", {
      type: "button", class: "cs-mi", role: "menuitem",
      onclick: () => { closeMenu(); leaveFrame(goSettings); },
    },
      h("span", { class: "cs-mi-ic", html: icon(servers.length ? "gear" : "plus") }),
      h("span", { class: "cs-mi-n", text: servers.length ? tr("shell.cloud.manage", "管理云服务器…") : tr("shell.cloud.add", "添加云服务器…") }),
    ));
    m.append(...items);
    (document.getElementById("menus") || document.body).append(m);
    // 摆在胶囊下面，左右不出窗口（整页缩放时按设计像素算，同共用菜单）
    const k = zoomK();
    const r = pill.getBoundingClientRect();
    const left = Math.min(Math.max(8, r.left / k), Math.max(8, viewW() - m.offsetWidth - 8));
    const top = Math.round(r.bottom / k + 6);
    m.style.left = Math.round(left) + "px";
    m.style.top = top + "px";
    // 登记的台数多时菜单不出窗口，超出的部分滚动（样式里 overflow-y: auto）
    m.style.maxHeight = Math.max(120, viewH() - top - 8) + "px";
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
    watchDialogs();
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
    releaseDialogs();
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
    if (asked) asked.failed = false; // 框没了，失败过的上传不用再等用户答，下一行照常放行
    frameSays({ held: false, unsaved: 0 }); // 里面的跟着没了；问着的时候框没了（自动重连换了新的框、这台被删了）也在这里放行
    if (frameEl) frameEl.hidden = true;
    if (!iframe) return;
    try { iframe.src = "about:blank"; } catch { /* 忽略 */ }
    iframe.remove();
    iframe = null;
    revoked = false;
    frameStamp = null;
  }

  // ================= 收起框以前先问一声 =================
  // 切回本机、换一台、去设置、关窗口、整页刷新都会直接拿掉框，里面没保存的修改跟着丢、正在上传的跟着断。两样都由里面那一页自己报
  // （minedeck:unsaved、minedeck:held），从没报过的（包括不认识这两个消息的旧版本）不问，和以前一样直接收起。
  // 框由这边弹，不请里面那一页弹、也不等它答：那是远端服务器的界面，可信程度比本机的低，它不答复的话，这边就切不走、关不掉窗口了。
  // 所以没保存的修改也没法在这里替它存，框上只有「取消」和「不保存」。
  const frameBusy = () => frameHeld || frameUnsaved > 0;
  function frameSays({ held = frameHeld, unsaved = frameUnsaved, failed = false }) {
    const before = frameBusy();
    frameHeld = held;
    frameUnsaved = unsaved;
    const now = frameBusy();
    // 框里已选离开时，外层可能还在询问本机的修改。只有这次已确认的上传能撤销那次询问。
    // 撤销离开每个框只认一次：里面那一页反复报「失败、又在传」时，用户再选一次离开一定走得掉、关得掉窗口。
    const veto = failed && !revoked && (passed || !!(asked && asked.box));
    const stay = veto && passed;
    if (veto) revoked = true;
    if (!now || stay) passed = false;
    if (asked && asked.box) asked.recheck(failed, veto);
    if (onHeld && (now !== before || stay)) onHeld(now, stay);
  }
  const held = () => frameBusy() && !passed;

  /**
   * 框里那一页有没保存的修改、正在上传时弹框问，返回 Promise<能不能走>；都没有、这一次关窗或刷新里已经答过离开的，直接能走。
   * 同时只问一次，正问着时再来的拿到同一个结果。答了离开也不去动里面，框拿掉它们就没了。onAsk 同 router.confirmLeave。
   */
  function askFrame({ onAsk } = {}) {
    // 正问着的一律等那一次答完：问的时候上传失败、已经没有在传的了，也不能越过还开着的确认框
    if (!asked && !held()) return Promise.resolve(true);
    if (!asked) {
      const turn = asked = { p: null, watch: new Set(), box: null, recheck: null, failed: false };
      turn.p = askInTurn(turn).finally(() => { asked = null; });
    }
    if (onAsk) {
      asked.watch.add(onAsk);
      if (asked.box) onAsk(asked.box);
    }
    return asked.p;
  }

  // 两样都有时一次一个框，先问没保存的修改（丢了找不回来），再问上传，先后同路由问本机那一页（core/router.js 的 ask）
  async function askInTurn(turn) {
    const s = serverOf(cur);
    const one = async (still, open, leave) => {
      if (!still()) return true;
      const over = new AbortController();
      const box = turn.box = open(over.signal);
      turn.recheck = (failed, veto) => {
        // 问修改或问上传期间上传失败：这个框头一次这样报时留在原处，之后只是不自动放行，确认框留着由用户选。
        // 失败和传完都会让 frameHeld 变假，失败另记在 turn.failed 上：这一轮里框再发什么都不当作传完，还没问到的上传照样问。
        // 传完、存好或框已移除才自动放行。
        if (failed && veto) over.abort(leave === "discard" ? "cancel" : "stay");
        else if (failed) turn.failed = true;
        else if (!still()) over.abort(leave);
      };
      markWindowDialog(box); // 不标的话会被当成本机的对话框，看着云服务器时藏起来（deferDialog）
      for (const f of turn.watch) f(box);
      try { return (await box) === leave; } finally { turn.box = null; }
    };
    return await one(() => frameUnsaved > 0, over => askLeave({ count: frameUnsaved, where: s ? s.name : "云服务器", over }), "discard")
      && one(() => frameHeld || turn.failed, over => askLeaveUpload({ over }), "leave");
  }

  // 用户要离开框里那一页（切回本机、换一台、去设置）：问过、能走才去。问着的时候又选了别的，答了离开就去最后选的那一个，答了留下都作废
  async function leaveFrame(go) {
    const my = ++goSeq;
    try {
      if (await askFrame() && my === goSeq) await go();
    } catch (e) { reportError(e); }
  }
  async function goSettings() {
    await openLocal();
    router.go("/settings/cloud");
  }

  // ================= 切台流程 =================
  async function open(id) {
    const s = serverOf(id);
    if (!s || cur === id) return;
    // 本机有对话框开着时不切过去：点到的确认框会作用在本机上（12-19 定）
    if (cur === "local" && localDialogs().length > 0) {
      toast("请先处理本机的对话框，再切换至云服务器");
      return;
    }
    const seq = ++flowSeq;
    const prev = cur;
    cur = id;
    rememberPick = null;
    pendingEntry = null;
    closeMenu();
    removeFrame();
    stopRateTick();
    showOverlay();
    paintPill();
    // 旧台的卡立刻换成新台的「正在连接」：不留一段旧卡还能点、却作用到旧台的空档
    showStateCard(id, { id, state: "connecting", message: "", changedAt: "" });
    if (prev !== "local") leaveServer(prev); // 不等它：连另一台时后端自己会关掉原中转口
    schedulePoll();
    await connectFlow(id, seq);
  }

  // disconnect 为真时（状态卡上点「取消」）断开这台，而不是留着等十分钟
  async function openLocal({ disconnect = false } = {}) {
    if (cur === "local") return;
    ++flowSeq;
    const prev = cur;
    cur = "local";
    pendingEntry = null;
    closeMenu();
    stopPoll();
    stopRateTick();
    removeFrame();
    if (cardLayer) { cardLayer.hidden = true; cardLayer.replaceChildren(); cardEl = null; }
    hideOverlay();
    paintPill();
    if (disconnect) {
      api.post(`/api/cloud/servers/${encodeURIComponent(prev)}/disconnect`).catch(() => { /* 断不断开都已回本机 */ });
    } else {
      leaveServer(prev);
    }
  }

  function leaveServer(id, opts) {
    api.post(`/api/cloud/servers/${encodeURIComponent(id)}/leave`, undefined, opts).catch(() => { /* 留不留下不挡切换 */ });
  }

  function stopRateTick() {
    clearInterval(rateTimer);
    rateTimer = 0;
    rateTick = null;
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
    // 还在限流、或者密码错还在等：直接给对应的卡继续倒数，不在倒计时结束前再去连（切回本机再回来也一样；12-19 Codex 审查）
    if (st && (st.state === "rateLimited" || st.state === "badPassword") && Number(st.retryAfter) > 0) {
      lastShown.set(id, st);
      showStateCard(id, st);
      return;
    }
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
    // 窗口藏着（最小化、收进托盘）时不取入口：取入口就是「用户在看这台」，等窗口回来再取
    if (document.hidden) {
      pendingEntry = { id, seq };
      return;
    }
    pendingEntry = null;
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
      showStateCard(id, { id, state: "unreachable", message: (e && e.raw) || "无法打开该云服务器的管理页", changedAt: "" });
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
    stopRateTick();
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

  // 窗口藏起来：停轮询、停倒计时；回来：倒计时按截止时间接着走，先同步一次状态（藏着时到了 connected 的这时取入口）
  document.addEventListener("visibilitychange", () => {
    if (document.hidden) {
      stopPoll();
      if (rateTimer) { clearInterval(rateTimer); rateTimer = 0; }
      return;
    }
    if (cur === "local") return;
    if (rateTick && !rateTimer) {
      rateTick();
      if (rateTick) rateTimer = setInterval(rateTick, 1000); // 已经到点时 rateTick 会把自己清掉，不再起空转的计时器
    }
    const p = pendingEntry;
    if (p && p.id === cur && p.seq === flowSeq) {
      pendingEntry = null;
      const st = stateOf(cur);
      if (st && st.state === "connected") enterConnected(cur, st, p.seq).catch(reportError);
    }
    pollOnce().catch(() => {}).finally(() => schedulePoll());
  });

  // 刷新或关掉本机窗口：正看着的云服务器发一次 leave（keepalive，页面没了也送得到），让后端开始十分钟计时
  window.addEventListener("pagehide", () => {
    if (cur === "local") return;
    stopPoll();
    leaveServer(cur, { keepalive: true });
  });

  // ================= 框里发来的消息 =================
  // 只接这个 iframe 的 contentWindow 发来的消息：minedeck:open-url 交给现有的打开外部链接的函数（地址只认 http / https）；
  // minedeck:leave（框里要求切回本机，契约 12-19 第 2 条）走同在胶囊菜单里选「本机」的流程（发 leave，连接留十分钟），是它自己要走，不再问它；
  // minedeck:held { on } 它有没有离开就会中断的事，minedeck:unsaved { count } 它有几项没保存的修改
  // （见 askFrame，里面那一侧是 core/host.js 的 reportHeld、watchUnsaved）。
  // 别的来源、别的类型一律忽略。
  window.addEventListener("message", e => {
    if (!iframe || e.source !== iframe.contentWindow) return;
    const d = e.data;
    if (!d || typeof d !== "object") return;
    if (d.type === "minedeck:refresh") {
      // 只接受当前获得焦点的框发来的请求，外层仍自行判断是否允许刷新。不另外要求「用户操作期间」：浏览器自己的快捷键不算用户操作，
      // 宿主关掉快捷键以后 F5、Ctrl+R 算不算没有定论，要求它的话按键可能没有反应。同一个框发 minedeck:leave 本来也不需要。
      if (!env.isWindow || document.activeElement !== iframe) return;
      router.refresh(d.revealOnly === true);
      return;
    }
    if (d.type === "minedeck:leave") {
      openLocal().catch(reportError);
      return;
    }
    if (d.type === "minedeck:held") {
      if (d.refresh === true) e.source.postMessage({ type: "minedeck:refresh-ready" }, e.origin);
      // 旧版只报告上传结束，无法区分成功和失败。先留在原页，再次离开时已没有上传。
      frameSays({ held: d.on === true, failed: frameHeld && d.on === false && d.failed !== false });
      return;
    }
    if (d.type === "minedeck:unsaved") { frameSays({ unsaved: Number.isInteger(d.count) && d.count > 0 ? d.count : 0 }); return; }
    if (d.type !== "minedeck:open-url") return;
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
    stopRateTick();
    // 这张卡属于哪一次流程：换了台、切回本机、取消以后，卡上的键一律不再发请求（防止作用到别的台）
    const cardSeq = flowSeq;
    const live = () => cardSeq === flowSeq && cur === id;
    const name = `「${s.name}」`;
    const sub = addrOf(s);
    // 「切回本机」「编辑…」也只作用于这一次流程：留住旧卡的键、换台以后再点，不能把新台撤掉或给新台发 leave（12-19 审查）
    // 卡可能盖在还开着的框上面（会话过期、断线）：框里正在上传的照样先问
    const goBack = () => { if (live()) leaveFrame(() => openLocal()); };
    const goEdit = () => { if (live()) leaveFrame(goSettings); };
    const back = cardBtn("切回本机", "", goBack);
    const S = (st && st.state) || "idle";
    let card = null;

    switch (S) {
      case "connecting": {
        card = cardShell({
          ic: "refresh", title: `正在连接${name}`, sub, label: s.name,
          body: [h("p", { class: "cs-p", text: s.method === "ssh"
            ? "正在建立 SSH 连接、读取本机令牌并打开管理页，请稍候。"
            : "正在探测服务器、核对证书并登录，请稍候。" })],
          acts: [cardBtn("取消", "", () => { if (live()) cancelConnect(); })],
        });
        card.querySelector(".cs-card-ic").classList.add("cs-spin");
        break;
      }
      case "certUnknown": {
        card = cardShell({
          ic: "lock", title: `核对${name}的证书`, sub, wide: true, label: s.name,
          body: [
            h("p", { class: "cs-p", text: "该服务器使用 MineDeck 生成的自签名证书。首次连接请核对下方证书指纹是否与服务器一致，确认后本机将记住此证书。" }),
            h("div", { class: "cs-f" },
              h("span", { class: "cs-lb", text: "证书指纹（SHA-256）" }),
              h("div", { class: "cs-code", text: fmtFingerprint(st.seenFingerprint) }),
            ),
            h("div", { class: "cs-f" },
              h("span", { class: "cs-lb", text: "在服务器上运行" }),
              codeRow("sudo -u minedeck minedeck tls-fingerprint"),
            ),
            h("p", { class: "cs-p", text: "运行上述命令可查看证书指纹，输出应与上方一致。" }),
            h("p", { class: "cs-faint", text: "较早版本无此命令，可运行 sudo openssl x509 -in /var/lib/minedeck/data/tls-selfsigned.crt -noout -fingerprint -sha256" }),
          ],
          acts: [
            cardBtn("取消", "", () => { if (live()) cancelConnect(); }),
            cardBtn("信任并连接", "pri", () => { if (live()) trustCert(id, st, live); }),
          ],
        });
        break;
      }
      case "certChanged": {
        const backBtn = cardBtn("切回本机", "", goBack, { "data-autofocus": true });
        card = cardShell({
          ic: "warn", tone: "danger", title: `${name}的证书已变更`, sub, wide: true, label: s.name,
          body: [
            h("p", { class: "cs-p", text: "证书指纹与上次记录不一致。若刚在服务器上重新生成过证书（minedeck tls-regen），核对无误后可信任；否则请勿继续，连接可能已被他人拦截。" }),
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
          acts: [backBtn, cardBtn("仍然信任", "dgr", () => { if (live()) trustCert(id, st, live); })],
        });
        break;
      }
      case "hostKeyUnknown": {
        const cmd = hostKeyCmdOf(st.seenHostKey);
        card = cardShell({
          ic: "key", title: `核对${name}的主机密钥`, sub, wide: true, label: s.name,
          body: [
            h("p", { class: "cs-p", text: "本机尚未记录该服务器的主机密钥。首次连接请核对下方指纹是否与服务器一致，确认后本机将记住该主机密钥。" }),
            h("div", { class: "cs-f" },
              h("span", { class: "cs-lb", text: "主机密钥指纹" }),
              h("div", { class: "cs-code", text: st.seenHostKey || "" }),
            ),
            cmd ? h("div", { class: "cs-f" },
              h("span", { class: "cs-lb", text: "在服务器上查看" }),
              codeRow(cmd),
            ) : null,
            cmd ? h("p", { class: "cs-faint", text: "命令输出中应包含与上方一致的指纹。" }) : null,
          ],
          acts: [
            cardBtn("取消", "", () => { if (live()) cancelConnect(); }),
            cardBtn("指纹一致，继续", "pri", () => { if (live()) confirmHostKey(id, st, live); }),
          ],
        });
        break;
      }
      case "hostKeyChanged": {
        const backBtn = cardBtn("切回本机", "", goBack, { "data-autofocus": true });
        const cmd = hostKeyCmdOf(st.seenHostKey);
        card = cardShell({
          ic: "warn", tone: "danger", title: `${name}的主机密钥已变更`, sub, wide: true, label: s.name,
          body: [
            h("p", { class: "cs-p", text: "主机密钥与上次记录不一致。若服务器刚重装过系统，属正常情况；否则可能有人冒充该服务器。" }),
            h("div", { class: "cs-pair" },
              h("div", { class: "cs-f" },
                h("span", { class: "cs-lb", text: "上次记录" }),
                h("div", { class: "cs-code is-old", text: st.savedHostKey || "" }),
              ),
              h("div", { class: "cs-f" },
                h("span", { class: "cs-lb", text: "本次" }),
                h("div", { class: "cs-code", text: st.seenHostKey || "" }),
              ),
            ),
            cmd ? h("div", { class: "cs-f" },
              h("span", { class: "cs-lb", text: "在服务器上查看" }),
              codeRow(cmd),
            ) : null,
          ],
          acts: [backBtn, cardBtn("仍然信任", "dgr", () => { if (live()) confirmHostKey(id, st, live); })],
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
        const msg = h("div", { class: "cs-msg", text: bad ? (st.message || "访问密码错误，请重新输入") : (st.message || "") });
        // 密码错且后端带了 retryAfter 大于 0（契约 12-19 第 1 条）：「访问密码错误」下面写「请等 N 秒再试」并每秒倒数，
        // 到点前「连接」键不能点，输入框照常能输；倒计时照限流卡的写法（rateTick，窗口藏起来时暂停、回来接着走），不另起一套
        const waitSecs = bad ? Math.max(0, Number(st.retryAfter) || 0) : 0;
        const waitLine = waitSecs > 0 ? h("div", { class: "cs-msg cs-wait" }) : null;
        // 第一次进密码卡取这台的设置；同一次流程里输错重来，保留用户最后一次拨的选择
        const sw = createSwitch({
          label: "记住访问密码",
          checked: rememberPick ?? (s.rememberPassword !== false),
          tip: "使用 Windows 系统加密保存在本机，仅当前 Windows 用户可解密；关闭后，登录过期时需重新输入",
          onChange: v => { if (live()) rememberPick = v; },
        });
        const login = cardBtn("连接", "pri", () => { submitPassword(); });
        if (waitLine) login.disabled = true;
        const submitPassword = async () => {
          if (!live()) return;
          const pw = input.value;
          if (!pw) { setHold(login, "请输入访问密码", { target: input }); return; }
          const seq = flowSeq;
          rememberPick = sw.checked;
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
            msg.textContent = errSummary("连接失败", e).text; // 错误写在卡上，不出提示（看着云服务器时屏幕上的提示都是本机的）
          }
        };
        input.addEventListener("input", () => {
          input.classList.remove("is-bad");
          if (bad) msg.textContent = "";
          setHold(login, input.value ? "" : "请输入访问密码", { target: input });
        });
        input.addEventListener("keydown", e => { if (e.key === "Enter") { e.preventDefault(); login.click(); } });
        setHold(login, "请输入访问密码", { target: input });
        if (waitLine) {
          rateRetryAt = Date.now() + waitSecs * 1000;
          const tick = () => {
            const left = Math.max(0, Math.ceil((rateRetryAt - Date.now()) / 1000));
            waitLine.textContent = left > 0 ? `请等待 ${left} 秒后重试` : "";
            login.disabled = left > 0;
            if (left <= 0) stopRateTick();
          };
          rateTick = tick;
          tick();
          if (rateTick && !document.hidden) rateTimer = setInterval(tick, 1000);
        }
        card = cardShell({
          ic: "lock", tone: bad ? "danger" : "", title: `登录${name}`, sub, label: s.name,
          body: [
            h("div", { class: "cs-f" },
              h("span", { class: "cs-lb", text: "访问密码" }),
              input,
              msg,
              waitLine,
            ),
            sw.el,
            h("p", { class: "cs-faint", text: "连续输入错误 5 次将被限制登录 15 分钟" }),
          ],
          acts: [back, login],
        });
        break;
      }
      case "needSSHPassword": {
        const f = sshSecretField({
          id, live, s, label: "SSH 密码", placeholder: "该服务器的 SSH 密码", secretKey: "sshPassword",
          holdMsg: "请输入 SSH 密码", switchLabel: "记住 SSH 密码",
          switchTip: "保存 SSH 密码相当于在本机存储整台服务器的登录凭据",
        });
        card = cardShell({
          ic: "lock", title: `登录${name}`, sub, label: s.name,
          body: [f.field, f.sw.el],
          acts: [back, f.login],
        });
        break;
      }
      case "needKeyPassphrase":
      case "badKeyPassphrase": {
        const bad = S === "badKeyPassphrase";
        const keyFile = fileNameOf(s.sshKeyPath);
        const f = sshSecretField({
          id, live, s, label: "私钥口令", placeholder: "该私钥的口令", secretKey: "keyPassphrase",
          holdMsg: "请输入私钥口令", switchLabel: "记住私钥口令",
          switchTip: "使用 Windows 系统加密保存在本机，仅当前 Windows 用户可解密",
          bad, badMsg: "私钥口令错误",
        });
        card = cardShell({
          ic: "key", tone: bad ? "danger" : "", title: "输入私钥口令", sub: keyFile || sub, label: s.name,
          body: [f.field, f.sw.el],
          acts: [back, f.login],
        });
        break;
      }
      case "sshAuthFailed": {
        // 密钥法说清是哪个用户、哪把密钥被拒；密码法带密码框可以重输。都不自动重试（悬停说明原因）
        const keyAuth = s.sshAuth !== "password";
        const keyFile = fileNameOf(s.sshKeyPath);
        const body = [
          h("p", { class: "cs-p", text: keyAuth
            ? `服务器拒绝了用户 ${s.sshUser || ""} 使用私钥 ${keyFile} 登录。请确认对应公钥已添加到服务器该用户的 ~/.ssh/authorized_keys 中。`
            : "用户名或 SSH 密码错误。" }),
        ];
        if (st.detail) body.push(detailRow(st.detail));
        const acts = [
          back,
          cardBtn("编辑…", "", goEdit),
        ];
        if (!keyAuth) {
          const f = sshSecretField({
            id, live, s, label: "SSH 密码", placeholder: "该服务器的 SSH 密码", secretKey: "sshPassword",
            holdMsg: "请输入 SSH 密码", switchLabel: "记住 SSH 密码",
            switchTip: "保存 SSH 密码相当于在本机存储整台服务器的登录凭据",
          });
          body.push(f.field, f.sw.el);
          acts.push(f.login);
        }
        card = cardShell({
          ic: "warn", tone: "danger", title: `${name}的 SSH 认证失败`, sub, label: s.name,
          body, acts,
        });
        card.querySelector(".cs-card-title").setAttribute("data-tip", "不会自动重试，以避免触发服务器上的 fail2ban 等安全封禁机制");
        break;
      }
      case "keyError": {
        const body = [h("p", { class: "cs-p", text: st.message || "该私钥无法使用。" })];
        if (st.detail) body.push(detailRow(st.detail));
        card = cardShell({
          ic: "key", tone: "danger", title: "无法使用该私钥", sub, label: s.name,
          body,
          acts: [back, cardBtn("编辑…", "", goEdit)],
        });
        break;
      }
      case "needToken": {
        const input = h("input", {
          class: "cs-in", type: "text", autocomplete: "off", spellcheck: "false",
          "aria-label": "粘贴 minedeck url 输出的整行地址", placeholder: "http://127.0.0.1:27333/next/#token=…", "data-autofocus": true,
        });
        const msg = h("div", { class: "cs-msg" });
        const holdMsg = "请粘贴 minedeck url 输出的整行地址";
        const login = cardBtn("连接", "pri", () => { submit(); });
        const submit = async () => {
          if (!live()) return;
          const line = input.value.trim();
          if (!line) { setHold(login, holdMsg, { target: input }); return; }
          const seq = flowSeq;
          setCardBusy(true);
          try {
            const res = await api.post(`/api/cloud/servers/${encodeURIComponent(id)}/token`, { line });
            if (seq !== flowSeq || cur !== id) return;
            applyState(res);
            lastShown.set(id, res);
            paintPill();
            await handleState(id, res, seq);
          } catch (e) {
            if (seq !== flowSeq || cur !== id) return;
            setCardBusy(false);
            input.classList.add("is-bad");
            // 回 400 把错误写在输入框下面，不弹提示（后端的文案说清要贴的是哪一行）
            msg.textContent = (e && e.raw) || "格式错误，请检查粘贴内容";
          }
        };
        input.addEventListener("input", () => {
          input.classList.remove("is-bad");
          msg.textContent = "";
          setHold(login, input.value.trim() ? "" : holdMsg, { target: input });
        });
        input.addEventListener("keydown", e => { if (e.key === "Enter") { e.preventDefault(); login.click(); } });
        setHold(login, holdMsg, { target: input });
        const body = [
          h("p", { class: "cs-p", text: "未能自动读取服务器上 MineDeck 的本机令牌（SSH 用户非 root 且无免密 sudo 权限，或服务器尚未安装 MineDeck 时可能出现此情况）。请在服务器上运行以下命令，并将输出的整行地址粘贴到下方。" }),
        ];
        if (st.detail) body.push(detailRow(st.detail));
        body.push(
          h("div", { class: "cs-f" },
            h("span", { class: "cs-lb", text: "在服务器上运行" }),
            codeRow(st.command || "sudo -u minedeck minedeck url")),
          h("div", { class: "cs-f" },
            h("span", { class: "cs-lb", text: "粘贴命令输出的整行地址" }),
            input, msg),
        );
        card = cardShell({
          ic: "key", tone: "warn", title: "无法读取 MineDeck 本机令牌", sub, label: s.name,
          body,
          acts: [back, login],
        });
        break;
      }
      case "forwardingDisabled": {
        const body = [
          h("p", { class: "cs-p", text: "请在服务器的 /etc/ssh/sshd_config 中将 AllowTcpForwarding 设为 yes 或 local，然后重启 SSH 服务（sudo systemctl restart ssh 或 sshd）。若该用户 ~/.ssh/authorized_keys 中对应公钥前含有 no-port-forwarding，请将其移除；若含有 restrict，请保留该限制并在其后追加 port-forwarding（也可追加 permitopen=\"127.0.0.1:<MineDeck 端口>\" 仅放行 MineDeck）。" }),
        ];
        if (st.detail) body.push(detailRow(st.detail));
        card = cardShell({
          ic: "warn", tone: "danger", title: "服务器禁止了 SSH 端口转发", sub, label: s.name,
          body,
          acts: [back, cardBtn("重试", "pri", () => { if (live()) retryConnect(id, live); })],
        });
        break;
      }
      case "rateLimited": {
        const num = h("span", { class: "cs-count-num" });
        const retry = cardBtn("重试", "pri", () => { if (live()) retryConnect(id, live); });
        retry.disabled = true;
        card = cardShell({
          ic: "clock", tone: "warn", title: "登录尝试过多", sub, label: s.name,
          body: [
            h("p", { class: "cs-p", text: st.message || `${name}已临时限制本机所在地址的登录。` }),
            h("div", { class: "cs-count" }, num, h("span", { class: "cs-count-lb", text: "后可重试" })),
          ],
          acts: [back, retry],
        });
        rateRetryAt = Date.now() + Math.max(0, Number(st.retryAfter) || 0) * 1000;
        const tick = () => {
          const left = Math.max(0, Math.ceil((rateRetryAt - Date.now()) / 1000));
          num.textContent = fmtCount(left);
          retry.disabled = left > 0;
          if (left <= 0) stopRateTick();
        };
        rateTick = tick;
        tick();
        if (rateTick && !document.hidden) rateTimer = setInterval(tick, 1000);
        break;
      }
      case "tooOld": {
        card = cardShell({
          ic: "info", tone: "warn", title: `${name}上的 MineDeck 版本过旧`, sub, label: s.name,
          body: [h("p", { class: "cs-p", text: st.message || "服务器上的 MineDeck 版本过旧，不支持远程登录。请先在服务器上更新 MineDeck，再重新连接。" })],
          acts: [back, cardBtn("重试", "pri", () => { if (live()) retryConnect(id, live); })],
        });
        break;
      }
      case "unreachable": {
        const ssh = s.method === "ssh";
        const body = [h("div", { class: "cs-err", text: st.message || "连接失败" })];
        // SSH 连法有 detail（原始报错）时上面一行危险色显示、右边一颗复制键
        if (ssh && st.detail) body.push(detailRow(st.detail));
        if (ssh && st.command) {
          // SSH 连上了、MineDeck 不通：问题在服务器上的 MineDeck，给查服务状态的命令，不提示放行 SSH 端口（12-19 真机）
          body.push(h("p", { class: "cs-faint", text: "SSH 已连接，但服务器上的 MineDeck 无法访问。请在服务器上运行以下命令检查服务运行状态。" }));
          body.push(codeRow(st.command));
        } else {
          body.push(h("p", { class: "cs-faint", text: ssh
            ? `请确认 SSH 主机和端口无误，并已在云厂商控制台的安全组中放行 TCP ${Number(s.sshPort) || 22}。`
            : "请确认服务器上的 MineDeck 正在运行且网络畅通；云服务器还需在云厂商控制台的安全组中放行管理端口。" }));
        }
        card = cardShell({
          ic: "warn", tone: "danger", title: `无法连接到${name}`, sub, label: s.name,
          body,
          acts: [
            back,
            cardBtn("编辑…", "", goEdit),
            cardBtn("重试", "pri", () => { if (live()) retryConnect(id, live); }),
          ],
        });
        break;
      }
      default: {
        card = cardShell({
          ic: "warn", tone: "warn", title: `与${name}的连接已断开`, sub, label: s.name,
          body: [h("p", { class: "cs-p", text: (st && st.message) || "当前未连接，请重试。" })],
          acts: [back, cardBtn("重试", "pri", () => { if (live()) retryConnect(id, live); })],
        });
      }
    }
    renderCard(card);
  }

  // 取消：先让这次流程作废、回本机（之后到的连接结果一律不再取入口），再告诉后端断开
  function cancelConnect() {
    leaveFrame(() => openLocal({ disconnect: true }));
  }

  // 卡上的错误写在卡上，不出提示：看着云服务器时屏幕上出现的提示都当成本机的（见 cloud-shell.css 的 body.cs-on #toasts）
  function cardError(what, e) {
    if (!cardEl) return;
    let line = cardEl.querySelector(".cs-card-err");
    if (!line) {
      line = h("div", { class: "cs-err cs-card-err" });
      const body = cardEl.querySelector(".cs-card-body");
      if (body) body.append(line);
    }
    line.textContent = errSummary(what, e).text;
  }

  // SSH 连法要凭据的几张卡（needSSHPassword、needKeyPassphrase/badKeyPassphrase、sshAuthFailed 密码法重输）共用：
  // 输入框 + 错误行 + 「记住」开关 + 「连接」键。提交调 connect，带 sshPassword 或 keyPassphrase 和 remember
  // （SSH 连法不带 password 键）；空输入在前端拦下。记住开关同密码卡：第一次取这台的设置，输错重来保留最后一次拨的
  function sshSecretField({ id, live, s, label, placeholder, secretKey, holdMsg, switchLabel, switchTip, bad = false, badMsg = "" }) {
    const input = h("input", {
      class: "cs-in" + (bad ? " is-bad" : ""), type: "password", autocomplete: "off", spellcheck: "false",
      "aria-label": label, placeholder, "data-autofocus": true,
    });
    const msg = h("div", { class: "cs-msg", text: bad ? badMsg : "" });
    const sw = createSwitch({
      label: switchLabel,
      checked: rememberPick ?? (s.rememberPassword !== false),
      tip: switchTip,
      onChange: v => { if (live()) rememberPick = v; },
    });
    const login = cardBtn("连接", "pri", () => { submit(); });
    const submit = async () => {
      if (!live()) return;
      const value = input.value;
      if (!value) { setHold(login, holdMsg, { target: input }); return; }
      const seq = flowSeq;
      rememberPick = sw.checked;
      setCardBusy(true);
      try {
        const res = await api.post(`/api/cloud/servers/${encodeURIComponent(id)}/connect`, { [secretKey]: value, remember: sw.checked });
        if (seq !== flowSeq || cur !== id) return;
        applyState(res);
        lastShown.set(id, res);
        paintPill();
        await handleState(id, res, seq);
      } catch (e) {
        if (seq !== flowSeq || cur !== id) return;
        setCardBusy(false);
        msg.textContent = errSummary("连接失败", e).text; // 错误写在卡上，不出提示
      }
    };
    input.addEventListener("input", () => {
      input.classList.remove("is-bad");
      if (bad) msg.textContent = "";
      setHold(login, input.value ? "" : holdMsg, { target: input });
    });
    input.addEventListener("keydown", e => { if (e.key === "Enter") { e.preventDefault(); login.click(); } });
    setHold(login, holdMsg, { target: input });
    return { input, msg, sw, login, field: h("div", { class: "cs-f" }, h("span", { class: "cs-lb", text: label }), input, msg) };
  }

  async function trustCert(id, st, live) {
    if (!live()) return;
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
      cardError("确认证书失败", e);
    }
  }

  // 核对主机密钥：传原样的 seenHostKey，确认以后后端接着连，返回新的状态（同 trustCert）
  async function confirmHostKey(id, st, live) {
    if (!live()) return;
    const seq = flowSeq;
    setCardBusy(true);
    try {
      const res = await api.post(`/api/cloud/servers/${encodeURIComponent(id)}/hostkey`, { hostKey: st.seenHostKey });
      if (seq !== flowSeq || cur !== id) return;
      applyState(res);
      lastShown.set(id, res);
      paintPill();
      await handleState(id, res, seq);
    } catch (e) {
      if (seq !== flowSeq || cur !== id) return;
      setCardBusy(false);
      cardError("确认主机密钥失败", e);
    }
  }

  async function retryConnect(id, live) {
    if (!live()) return;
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
      cardError("连接失败", e);
    }
  }

  // ================= 对外面（main.js 交给页面）的接口 =================
  return {
    mountPill,
    open: id => leaveFrame(() => open(id)),
    openLocal: () => leaveFrame(() => openLocal()),
    // 关窗口、从托盘退出、整页刷新以前先过这里（main.js）。答了离开以后还要问本机这一页、问服务器停不停，这时框还在，记着答过了，不再问一遍；
    // 最后没有关成、没刷新（选了留下、取消、最小化到托盘）的调 stay()，下次从头问起
    confirmLeave: async o => {
      const ok = await askFrame(o);
      passed = ok && frameBusy();
      return ok;
    },
    stay: () => { passed = false; },
    held, // 框里那一页在上传、有没保存的修改，收起以前要先问
    asking: () => !!asked, // 问它的框正开着
    current: () => cur,
    stateOf: id => (stateOf(id) || {}).state || "",
    refresh: () => refresh().catch(reportError),
    eligible,
  };
}
