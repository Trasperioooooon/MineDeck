// 全局设置 → 云服务器（草图 design-system/redesign/settings-cloud.js，说明 docs/计划/2026-12-15-云服务器连接-草图说明.md 第二节）。
// 这一类只在本机的 Windows 窗口里出现（分类表在 index.js 里控：Linux 无界面版、局域网设备打开都不出现）。
// 内容面板一栏（同「手机远程管理」的栏）：第一行小标题「云服务器」和台数、右边一颗「添加」；下面一行一台
// （云图标、名字、地址、连接方式，右边「···」菜单里「编辑…」「删除…」），整行不点。一台都没有时栏正中一颗「添加云服务器」，
// 下面一块推广卡片（数据见 cloud-promos.js：这是广告链接，只有 url 是合法 https:// 地址的项才显示，一项都没有整块不出）。
// 添加 / 编辑用共用表单对话框（formDialog，600 宽）：「名称」（选填，留空保存时用地址里的主机名，SSH 用主机）、
// 「连接方式」分段（网址与访问密码 / SSH 通道），下面按连接方式换：
//   · 网址：「地址」。写 http:// 而主机不是局域网或本机地址时就地拦下（Linux 版在公网上只收 https）。
//   · SSH：「主机」和「SSH 端口」一行（端口默认 22），「用户名」，「认证方式」分段（密钥 / 密码）；
//     密钥时多一格「私钥文件」（文本框—.ppk 结尾的就地说明要先转换成 OpenSSH 格式）。
// 保存走 POST /api/cloud/servers（编辑走 PUT /api/cloud/servers/{id}）。填错时保存键看着灰、仍可点，
// 点了第一处填错的标红、晃一下、光标落过去；后端回 400 时把它的中文说明显示在表单里，不关表单。
// 删除用共用确认框（危险键），说明只删本机记的连接信息、不动服务器上的 MineDeck；删后行淡出收起（遵守「减少动态」）。
// 每行右边还有一颗「连接」键（后端报这台连着时叫「切换」）：点它走外壳（js/shell/cloud.js）的切台流程，
// 标题栏下面整块换成那台云服务器的界面；连接状态经 GET /api/cloud/conn 取，进这页时同步一次。

import { isLeft } from "../../core/api.js";
import { h } from "../../core/dom.js";
import { openURL } from "../../core/host.js";
import { play, reduced } from "../../core/motion.js";
import { confirm } from "../../kit/confirm.js";
import { createField } from "../../kit/field.js";
import { formDialog } from "../../kit/form-dialog.js";
import { closeMenu, openMenu } from "../../kit/menu.js";
import { attachVScroll } from "../../kit/scroll.js";
import { createSeg } from "../../kit/seg.js";
import { skeletonRows } from "../../kit/states.js";
import { toastErr } from "../../kit/toast.js";
import { icon } from "../../lib/icons.js";
import { CLOUD_PROMOS } from "./cloud-promos.js";

const VIA = { url: "网址与访问密码", ssh: "SSH 通道" };
const TIP_LIST = "在 MineDeck 窗口中直接管理部署在云服务器（VPS）或其他设备上的 MineDeck";
const TIP_URL = "服务器上运行 minedeck setup 完成后输出的访问地址；公网地址须使用 https://";
const TIP_VIA_URL = "与浏览器访问方式相同，通过访问地址与访问密码登录；公网地址须使用 https://";
const TIP_VIA_SSH = "通过 SSH 加密通道连接服务器，管理端口无需对公网开放；需具备 SSH 登录权限";
const TIP_KEY = "本机私钥文件的绝对路径，须为 OpenSSH 格式";
const TIP_AUTH_KEY = "推荐：私钥仅保存在本机";
const TIP_AUTH_PW = "SSH 登录密码";

// 局域网或本机地址（这些可以用 http://）：127.*、10.*、172.16–31.*、192.168.*、localhost、[::1]、fe80:
function isPrivateHost(host) {
  let s = String(host || "").toLowerCase();
  if (s === "localhost") return true;
  if (s.startsWith("[") && s.endsWith("]")) {
    s = s.slice(1, -1);
    return s === "::1" || s.startsWith("fe80:");
  }
  if (s === "::1" || s.startsWith("fe80:")) return true;
  const m = /^(\d{1,3})\.(\d{1,3})\.(\d{1,3})\.(\d{1,3})$/.exec(s);
  if (!m) return false;
  const parts = m.slice(1);
  if (parts.some(p => (p.length > 1 && p.startsWith("0")) || Number(p) > 255)) return false;
  const [a, b] = parts.map(Number);
  return a === 127 || a === 10 || (a === 192 && b === 168) || (a === 172 && b >= 16 && b <= 31);
}

const portOk = v => /^\d{1,5}$/.test(v) && +v >= 1 && +v <= 65535;

// 各格的校验：返回空串是通过，否则是就地显示的红字（提交时 formDialog 全量检查，第一处标红、晃一下、光标落过去）
function checkName(v) {
  const s = String(v || "").trim();
  if (!s) return ""; // 留空保存时用地址里的主机名（SSH 用主机）
  return [...s].length > 40 ? "名称长度须为 1～40 个字符" : "";
}

function checkUrl(v) {
  const u = String(v || "").trim();
  if (!u) return "请填写地址";
  let m;
  try { m = new URL(u); } catch { return "地址格式无效，示例：https://主机名:端口"; }
  const scheme = m.protocol.slice(0, -1).toLowerCase();
  if (scheme !== "http" && scheme !== "https") return "地址仅支持 http:// 或 https:// 协议";
  if (!m.hostname) return "地址须包含主机名，示例：https://主机名:端口";
  if (m.username || m.password) return "地址中不可包含用户名或密码";
  if (m.search || m.hash) return "地址中不可包含查询参数或片段";
  if (m.pathname !== "" && m.pathname !== "/") return "地址中不可包含路径，仅填写协议、主机名及可选端口";
  if (m.port && !portOk(m.port)) return "端口应为 1～65535";
  if (scheme === "http" && !isPrivateHost(m.hostname)) return "公网地址须使用 https://（Linux 版在公网仅支持 HTTPS）";
  return "";
}

function checkHost(v) {
  const s = String(v || "").trim();
  if (!s) return "请填写主机";
  if (/[\s/@\[\]]/.test(s)) return "仅填写主机名或 IP，不可包含空白字符、@、/ 或方括号";
  return "";
}

function checkPort(v) {
  const s = String(v || "").trim();
  if (!s) return ""; // 留空按 22 存
  return portOk(s) ? "" : "端口应为 1～65535";
}

function checkUser(v) {
  const s = String(v || "").trim();
  if (!s) return "请填写用户名";
  if (/[\s@:]/.test(s)) return "用户名不可包含空白字符、@ 或 :";
  return "";
}

function checkKey(v) {
  const s = String(v || "").trim();
  if (!s) return "请填写私钥文件路径";
  if (/\.ppk$/i.test(s)) return "不支持 .ppk，请先转换为 OpenSSH 格式";
  if (!/^([a-zA-Z]:[\\/]|\\\\|\/)/.test(s)) return "私钥文件路径须为绝对路径";
  return "";
}

// 地址怎么显示：网址连法写网址本身；SSH 写「用户@主机」，端口不是 22 时带上
function addrOf(s) {
  if (s.method === "ssh") {
    const port = Number(s.sshPort) || 22;
    return `${s.sshUser || ""}@${s.sshHost || ""}${port !== 22 ? `:${port}` : ""}`;
  }
  return s.url || "";
}

export function mount(ctx) {
  let alive = true;
  // conn：id → 最近一次 GET /api/cloud/conn 同步到的单台状态；loaded：列表成功读回来过（推广卡片要等确认是空的才出，
  // 不能在列表还没读回来、或读失败时先当成空的闪出来——已经登记了云服务器的用户不该看到，Codex 12-20 复审）
  const st = { list: [], conn: new Map(), loaded: false, first: true }; // first：第一次还没读回来，列表放骨架
  const rowEls = new Map();
  const openDlgs = new Set();
  function trackDlg(p) {
    const api = p && p.api;
    if (api) {
      openDlgs.add(api);
      p.finally(() => openDlgs.delete(api));
    }
    return p;
  }

  // ---- 列表 ----
  const countEl = h("span", { class: "sc-n" });
  const listEl = h("div", { class: "sc-list" });
  const lwEl = h("div", { class: "sc-lw" }, listEl);
  const addBtn = h("button", {
    type: "button",
    class: "k-btn k-btn-pri sc-add",
    onclick: () => ctx.run(() => addServer()),
  }, h("span", { html: icon("plus") }).firstElementChild, "添加");
  const headEl = h("div", { class: "sc-hd" },
    h("span", { class: "sc-lb" }, h("span", { "data-tip": TIP_LIST, text: "云服务器" })),
    countEl,
    h("span", { class: "sp" }),
    addBtn,
  );
  // 空态下面的推广卡片（数据见 cloud-promos.js）：只显示 url 是合法 https:// 地址的项，一项都没有整块不出。
  // 整块放在 emptyEl 里，列表有内容时随 emptyEl 一起藏起来；点「前往了解」经 openURL 交给系统默认浏览器打开，不在这页跳转
  const promos = CLOUD_PROMOS.filter(p => {
    try {
      const u = new URL(String((p && p.url) || ""));
      return u.protocol === "https:" && !!u.hostname;
    } catch { return false; }
  });
  const promoEl = promos.length ? h("div", { class: "sc-promo", hidden: true },
    h("div", { class: "sc-promo-hd" },
      h("span", { class: "sc-promo-title", text: "云服务器提供商" }),
      h("span", {
        class: "sc-promo-ad", text: "广告",
        "data-tip": "通过以下链接购买，MineDeck 作者可获得推广返佣，不影响购买价格",
      }),
    ),
    h("div", { class: "sc-promo-cards" }, ...promos.map(p => h("div", { class: "sc-promo-card" },
      h("div", { class: "sc-promo-name", text: p.name }),
      h("div", { class: "sc-promo-desc", text: p.desc }),
      h("button", {
        type: "button", class: "k-btn k-btn-sm sc-promo-go", text: "前往了解",
        onclick: () => openURL(p.url),
      }),
    ))),
  ) : null;
  const emptyEl = h("div", { class: "sc-empty" },
    h("button", {
      type: "button",
      class: "k-btn k-btn-pri sc-add",
      onclick: () => ctx.run(() => addServer()),
    }, h("span", { html: icon("plus") }).firstElementChild, "添加云服务器"),
    promoEl,
  );
  const col = h("section", { class: "sc-col", "aria-label": "云服务器" }, headEl, lwEl, emptyEl);
  const root = h("div", { class: "sc" }, col);
  ctx.el.replaceChildren(root);
  const vscroll = attachVScroll(listEl, { fade: true });

  // 「连接 / 切换」键的字：后端报这台连着（connected）时叫「切换」，否则「连接」
  const connLabel = id => ((st.conn.get(id) || {}).state === "connected" ? "切换" : "连接");

  function rowEl(s) {
    const connBtn = h("button", {
      type: "button",
      class: "k-btn k-btn-sm sc-conn",
      text: connLabel(s.id),
      onclick: () => ctx.run(() => connectServer(s)),
    });
    const moreBtn = h("button", {
      type: "button",
      class: "k-btn-ico sc-more",
      "aria-label": "更多",
      "aria-haspopup": "menu",
      "aria-expanded": "false",
      "data-tip": "更多",
      html: icon("more"),
      onclick: () => openMore(moreBtn, s),
    });
    const el = h("div", { class: "sc-row", "data-id": s.id },
      h("span", { class: "sc-ic", html: icon("cloud") }),
      h("div", { class: "sc-tx" },
        h("div", { class: "sc-nm" }, h("span", { text: s.name })),
        h("div", { class: "sc-ad", text: addrOf(s) }),
      ),
      h("span", { class: "sc-via", text: VIA[s.method] || s.method || "" }),
      connBtn,
      moreBtn,
    );
    rowEls.set(s.id, el);
    return el;
  }

  // 点「连接 / 切换」：走外壳的切台流程，标题栏下面整块换成那台云服务器的界面（本机这页藏起来不销毁）
  async function connectServer(s) {
    const cloud = ctx.shell && ctx.shell.cloud;
    if (!cloud || typeof cloud.open !== "function") return;
    closeMenu({ instant: true });
    cloud.open(s.id);
  }

  // 连接状态变了以后只换键上的字，不重画整行
  function paintConnLabels() {
    for (const [id, row] of rowEls) {
      const b = row.querySelector(".sc-conn");
      if (b) b.textContent = connLabel(id);
    }
  }

  function paint() {
    if (st.first) {
      headEl.hidden = emptyEl.hidden = true;
      listEl.replaceChildren(skeletonRows({ count: 3 }));
      return;
    }
    const L = st.list;
    const empty = L.length === 0;
    headEl.hidden = empty;
    lwEl.hidden = empty;
    emptyEl.hidden = !empty;
    if (promoEl) promoEl.hidden = !(empty && st.loaded);
    countEl.textContent = String(L.length);
    if (empty) return;
    rowEls.clear();
    listEl.replaceChildren(...L.map(rowEl));
    vscroll.paint();
  }

  async function refresh() {
    const r = await ctx.api.get("/api/cloud/servers");
    if (!alive) return;
    st.list = Array.isArray(r && r.servers) ? r.servers : [];
    st.loaded = true;
    st.first = false;
    paint();
    refreshConn();
    // 列表变了（添加、编辑、删除）也通知外壳，标题栏胶囊的菜单跟着更新
    const cloud = ctx.shell && ctx.shell.cloud;
    if (cloud && typeof cloud.refresh === "function") cloud.refresh();
  }

  // 连接状态单独取一次：失败不挡列表（外壳轮询会再同步）
  async function refreshConn() {
    try {
      const c = await ctx.api.get("/api/cloud/conn");
      if (!alive) return;
      st.conn = new Map((Array.isArray(c && c.states) ? c.states : []).map(x => [x.id, x]));
      paintConnLabels();
    } catch (e) {
      if (!isLeft(e)) { /*稍后再同步*/ }
    }
  }

  // ---- 「···」菜单：编辑…、删除… ----
  function openMore(btn, s) {
    openMenu(btn, [
      { label: "编辑…", icon: "pencil", onSelect: () => ctx.run(() => editServer(s)) },
      { label: "删除…", icon: "trash", danger: true, onSelect: () => ctx.run(() => delServer(s)) },
    ], { align: "right", minWidth: 148 });
  }

  // ---- 删除：共用确认框（危险键）；删后行往右淡出再收起（「减少动态」开着直接拿掉） ----
  async function collapseRow(row) {
    if (reduced() || typeof row.animate !== "function") { row.remove(); return; }
    await play(row, [{ opacity: 1, transform: "none" }, { opacity: 0, transform: "translateX(32px)" }],
      { dur: "--dur-out", ease: "--ease-in", fill: "forwards" });
    if (!row.isConnected) return;
    const hgt = row.offsetHeight;
    await play(row, [{ height: `${hgt}px`, marginTop: "0px" }, { height: "0px", marginTop: "-2px" }],
      { dur: "--dur-in", ease: "--ease-slide", fill: "forwards" });
    row.remove();
  }

  async function delServer(s) {
    const ans = await trackDlg(confirm({
      icon: "trash",
      danger: true,
      title: `删除云服务器「${s.name}」`,
      body: "仅删除本机保存的连接信息与凭据，不影响服务器上的 MineDeck。",
      okText: "删除",
    }));
    if (ans !== "ok" || !alive) return;
    try {
      await ctx.api.del(`/api/cloud/servers/${encodeURIComponent(s.id)}`);
    } catch (e) {
      if (!isLeft(e)) toastErr("删除云服务器失败", e);
      return;
    }
    // 删掉了就通知外壳：标题栏胶囊和菜单马上更新，正看着这台的话切回本机（页面已经离开也要通知）
    const cloud = ctx.shell && ctx.shell.cloud;
    if (cloud && typeof cloud.refresh === "function") cloud.refresh();
    if (!alive) return;
    st.list = st.list.filter(x => x.id !== s.id);
    const row = rowEls.get(s.id);
    rowEls.delete(s.id);
    if (row) await collapseRow(row);
    if (alive) paint();
  }

  // ---- 添加 / 编辑的表单 ----
  async function addServer() {
    const ok = await openForm(null);
    if (ok && alive) await refresh().catch(e => { if (!isLeft(e)) toastErr("读取云服务器列表失败", e); });
  }

  async function editServer(s) {
    const ok = await openForm(s);
    if (ok && alive) await refresh().catch(e => { if (!isLeft(e)) toastErr("读取云服务器列表失败", e); });
  }

  function openForm(server) {
    const edit = !!server;
    let dlgApi = null;

    const via = createSeg({
      options: [["url", "网址与访问密码", TIP_VIA_URL], ["ssh", "SSH 通道", TIP_VIA_SSH]],
      value: server && server.method === "ssh" ? "ssh" : "url",
      label: "连接方式",
      onChange: () => onSegChange(),
    });
    const auth = createSeg({
      options: [["key", "密钥", TIP_AUTH_KEY], ["password", "密码", TIP_AUTH_PW]],
      value: server && server.sshAuth === "password" ? "password" : "key",
      label: "认证方式",
      onChange: () => onSegChange(),
    });

    const nameF = createField({
      label: "名称",
      value: (server && server.name) || "",
      placeholder: "选填，留空时默认使用主机名",
      maxlength: 40,
      validate: checkName,
      onInput: () => syncHold(),
    });
    const urlF = createField({
      label: "地址",
      mono: true,
      value: (server && server.url) || "",
      placeholder: "https://203.0.113.10:27333",
      tip: TIP_URL,
      validate: v => (via.value === "url" ? checkUrl(v) : ""),
      onInput: () => syncHold(),
    });
    const hostF = createField({
      label: "主机",
      mono: true,
      value: (server && server.sshHost) || "",
      placeholder: "203.0.113.10",
      validate: v => (via.value === "ssh" ? checkHost(v) : ""),
      onInput: () => syncHold(),
    });
    const portF = createField({
      label: "SSH 端口",
      mono: true,
      inputmode: "numeric",
      value: server && server.sshPort ? String(server.sshPort) : "22",
      placeholder: "22",
      validate: v => (via.value === "ssh" ? checkPort(v) : ""),
      onInput: () => syncHold(),
    });
    portF.el.classList.add("sc-narrow");
    const userF = createField({
      label: "用户名",
      value: (server && server.sshUser) || "",
      placeholder: "root",
      validate: v => (via.value === "ssh" ? checkUser(v) : ""),
      onInput: () => syncHold(),
    });
    const keyF = createField({
      label: "私钥文件",
      mono: true,
      value: (server && server.sshKeyPath) || "",
      placeholder: "C:\\Users\\you\\.ssh\\id_ed25519",
      tip: TIP_KEY,
      validate: v => (via.value === "ssh" && auth.value === "key" ? checkKey(v) : ""),
      onInput: () => syncHold(),
    });

    // 打上标记，界面测试按这个找格子
    nameF.el.dataset.scF = "name";
    urlF.el.dataset.scF = "url";
    hostF.el.dataset.scF = "host";
    portF.el.dataset.scF = "port";
    userF.el.dataset.scF = "user";
    keyF.el.dataset.scF = "key";
    via.el.dataset.scSeg = "via";
    auth.el.dataset.scSeg = "auth";

    const urlPane = h("div", { class: "sc-pane" }, urlF.el);
    const keyRow = h("div", { class: "sc-sub" }, keyF.el);
    const sshPane = h("div", { class: "sc-pane" },
      h("div", { class: "sc-r2" }, hostF.el, portF.el),
      userF.el,
      h("div", null,
        h("div", { class: "sc-flb" }, h("span", { text: "认证方式" })),
        auth.el,
      ),
      keyRow,
    );
    const content = h("div", { class: "sc-fml" },
      h("div", { class: "sc-r2" },
        nameF.el,
        h("div", { class: "sc-fvia" },
          h("div", { class: "sc-flb" }, h("span", { text: "连接方式" })),
          via.el,
        ),
      ),
      h("div", { class: "sc-panes" }, urlPane, sshPane),
    );

    // 当前连接方式 / 认证方式下，按表单从上到下的顺序第一处填错的红字（保存键灰着时悬停说这一句；空串是全对）
    function firstError() {
      const msgs = [checkName(nameF.value)];
      if (via.value === "url") {
        msgs.push(checkUrl(urlF.value));
      } else {
        msgs.push(checkHost(hostF.value), checkPort(portF.value), checkUser(userF.value));
        if (auth.value === "key") msgs.push(checkKey(keyF.value));
      }
      return msgs.find(Boolean) || "";
    }

    function syncHold() {
      if (!dlgApi) return;
      dlgApi.setSubmitHold(firstError());
    }

    // 换连接方式 / 认证方式：下面那一块换掉，新露出的淡进来（「减少动态」开着直接落定）；藏起来的那栏红字清掉
    let lastVia = via.value;
    let lastAuth = auth.value;
    function onSegChange() {
      const showUrl = via.value === "url";
      const viaChanged = via.value !== lastVia;
      const authChanged = auth.value !== lastAuth;
      lastVia = via.value;
      lastAuth = auth.value;
      urlPane.hidden = !showUrl;
      sshPane.hidden = showUrl;
      const keyShown = !showUrl && auth.value === "key";
      const keyWasHidden = keyRow.hidden;
      keyRow.hidden = !keyShown;
      if (viaChanged) {
        const show = showUrl ? urlPane : sshPane;
        for (const f of (showUrl ? [hostF, portF, userF, keyF] : [urlF])) f.setError("");
        play(show, [{ opacity: 0, transform: "translateY(5px)" }, { opacity: 1, transform: "none" }],
          { dur: "--dur-in", ease: "--ease-out" });
        // 刚露出来时宽度为 0 量不准，滑块重放一次
        auth.place(false);
      }
      if (authChanged && keyShown && keyWasHidden) {
        play(keyRow, [{ opacity: 0, transform: "translateY(5px)" }, { opacity: 1, transform: "none" }],
          { dur: "--dur-in", ease: "--ease-out" });
      }
      if (!keyShown) keyF.setError("");
      syncHold();
    }

    // 初始按当前连接方式 / 认证方式摆好哪一块显示
    urlPane.hidden = via.value !== "url";
    sshPane.hidden = via.value !== "ssh";
    keyRow.hidden = !(via.value === "ssh" && auth.value === "key");

    function defaultName() {
      if (via.value === "url") {
        try { return new URL(urlF.value.trim()).hostname; } catch { return urlF.value.trim(); }
      }
      return hostF.value.trim();
    }

    function buildBody() {
      const name = nameF.value.trim() || defaultName();
      const body = via.value === "url"
        ? { name, method: "url", url: urlF.value.trim().replace(/\/+$/, "") }
        : {
            name,
            method: "ssh",
            sshHost: hostF.value.trim(),
            sshPort: Number(portF.value.trim()) || 22,
            sshUser: userF.value.trim(),
            sshAuth: auth.value,
            ...(auth.value === "key" ? { sshKeyPath: keyF.value.trim() } : {}),
          };
      if (edit && server.publicAddr) body.publicAddr = server.publicAddr;
      return body;
    }

    const p = trackDlg(formDialog({
      title: edit ? "编辑云服务器" : "添加云服务器",
      icon: "cloud",
      width: 600,
      okText: "保存",
      cancelText: "取消",
      content,
      fields: [nameF, urlF, hostF, portF, userF, keyF],
      focusEl: nameF.input,
      onMount: api => {
        dlgApi = api;
        via.place(false);
        auth.place(false);
        syncHold();
      },
      onSubmit: async () => {
        const body = buildBody();
        if (edit) await ctx.api.put(`/api/cloud/servers/${encodeURIComponent(server.id)}`, body);
        else await ctx.api.post("/api/cloud/servers", body);
        return true;
      },
    }));
    // 关掉以后分段选和输入框的控制器一起收掉
    p.finally(() => {
      dlgApi = null;
      via.destroy();
      auth.destroy();
      for (const f of [nameF, urlF, hostF, portF, userF, keyF]) f.destroy();
    });
    return p;
  }

  paint();
  ctx.run(async () => {
    try { await refresh(); } catch (e) {
      if (isLeft(e)) throw e;
      st.first = false;
      paint();
      toastErr("读取云服务器列表失败", e);
    }
  });

  return {
    unmount() {
      alive = false;
      vscroll.destroy();
      closeMenu({ instant: true });
      for (const d of [...openDlgs]) d.close();
      openDlgs.clear();
    },
  };
}
