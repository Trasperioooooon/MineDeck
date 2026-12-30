// 请求、报错对象、日志流（前端结构第七节；接口和报错的形状见 docs/设计与参考/API.md）。
// 外壳和共用件用这里的 api；页面只用路由交给它的 ctx.api（router.js 用 bindApi 绑在这一页上）。
// 要动界面的地方（回了 401 要弹登录框、离开以后才失败的保存要报出来）只调 main.js 经 configure 交进来的回调，这里不引用外面任何一层。

import { tr } from "./dom.js";

const TOKEN_KEY = "amh_token";
let memToken = ""; // localStorage 存不下、读不出时用这一份（只有这一页能用）

/** 写令牌（空串是清掉）。令牌只经这里写，别处不自己碰 amh_token；局域网的登录框登录以后也用它。 */
export function setToken(t) {
  memToken = String(t || "");
  try {
    if (memToken) localStorage.setItem(TOKEN_KEY, memToken);
    else localStorage.removeItem(TOKEN_KEY);
  } catch { /* 存不下：memToken 那一份照样能用 */ }
}

const token = () => {
  let t = "";
  try { t = localStorage.getItem(TOKEN_KEY) || ""; } catch { /* 读不出：用 memToken */ }
  return t || memToken;
};

// 本机窗口打开时地址里带着这次启动的令牌（?token=）：记下来，再从地址里拿掉，免得被人看见、被书签带走。
// 模块一加载就做，在第一个请求之前；用 replaceState，不多一条历史；路径和 # 后面的地址不动，别的查询参数（?theme= 这类）留着，
// 只剩它一个时不留孤零零的 ?。?token= 只收长得像本机令牌的（32 或 64 位十六进制，同后端 isValidLocalTokenHex；
// 以前根地址的跳转页也是这个规矩）：别的站点引过来的乱值不存，照样从地址里拿掉；已经有令牌时不覆盖。
// back 是拿掉 #token= 以后回到哪个地址。# 后面真带着令牌时返回 true
const LOCAL_TOKEN_RE = /^[0-9a-f]{32}(?:[0-9a-f]{32})?$/i;
function takeToken(back = "") {
  let changed = false, took = false;
  let nextHash = location.hash || "";
  if (nextHash.startsWith("#token=")) {
    const hp = new URLSearchParams(nextHash.slice(1));
    const ht = hp.get("token");
    if (ht) { setToken(ht); took = true; }
    const to = hp.get("to") || ""; // 以前根地址的跳转页存不下令牌时放在 # 后面带过来、原来要去的地址在 to 里；跳转页没有了，这个写法照旧认
    nextHash = to.startsWith("/") ? "#" + to : back || "#/";
    changed = true;
  }
  const q = new URLSearchParams(location.search);
  if (q.has("token")) { // 空的也要拿掉
    const qt = q.get("token");
    if (LOCAL_TOKEN_RE.test(qt) && !token()) setToken(qt);
    q.delete("token");
    changed = true;
  }
  if (!changed) return false;
  const rest = String(q);
  history.replaceState(history.state, "", location.pathname + (rest ? "?" + rest : "") + (nextHash || "#/"));
  return took;
}
takeToken();
// 在同一个标签页里粘贴带令牌的地址（minedeck url 给的那种）：只有 # 后面变了，浏览器不重新载入，上面那次不会再跑，在这里接。
// 地址换回原来那一页，再照登录成功往下走。这一段比路由先挂上，路由看到的已经是换回来的地址；让它先处理完这一次再重装页面
addEventListener("hashchange", e => {
  if (!takeToken(new URL(e.oldURL).hash)) return;
  markLoggedIn();
  setTimeout(() => hooks.newToken(), 0);
});

let csrfToken = "";
const authMeta = {
  supported: false,
  authMode: "",
  https: false,
  listenMode: "",
  headless: false,
  passwordLogin: undefined,
  remoteAdmin: false,
  canManage: false,
  weakPassword: false,
  unseenAuthAlerts: 0,
  localPort: 0,
};

export function setCSRFToken(t) {
  csrfToken = String(t || "").trim();
}
export function hasAuthMeta() {
  return authMeta.supported;
}
export function getAuthMeta() {
  return { ...authMeta };
}
export function syncAuthMeta(obj) {
  if (!obj || typeof obj !== "object") return;
  if ("authMode" in obj) {
    authMeta.supported = true;
    authMeta.authMode = String(obj.authMode || "");
    if (authMeta.authMode === "session") setToken("");
  }
  if ("csrfToken" in obj && typeof obj.csrfToken === "string") {
    setCSRFToken(obj.csrfToken);
  }
  if ("https" in obj) authMeta.https = !!obj.https;
  if ("listenMode" in obj) authMeta.listenMode = String(obj.listenMode || "");
  if ("passwordLogin" in obj) authMeta.passwordLogin = typeof obj.passwordLogin === "boolean" ? obj.passwordLogin : undefined;
  if ("headless" in obj) {
    authMeta.headless = !!obj.headless;
    try {
      if (authMeta.headless) localStorage.setItem("amh_headless", "1");
      else localStorage.removeItem("amh_headless");
    } catch { /* 忽略隐私模式限制 */ }
  }
  if ("remoteAdmin" in obj) authMeta.remoteAdmin = !!obj.remoteAdmin;
  if ("canManage" in obj) authMeta.canManage = !!obj.canManage;
  if ("weakPassword" in obj) authMeta.weakPassword = !!obj.weakPassword;
  if ("unseenAuthAlerts" in obj) authMeta.unseenAuthAlerts = Number(obj.unseenAuthAlerts) || 0;
  if ("localPort" in obj) authMeta.localPort = Number(obj.localPort) || 0;
}

const hooks = { login: () => {}, newToken: () => {}, failedAfterLeave: () => {} };

let logins = 0; // 登录成功过几次。每个请求记下发出去时是第几次，回 401 时拿来比

/** 登录成功（登录框里输对了密码、从地址里拿到了令牌）以后调：这以前发出去、还没回来的请求带的是旧的登录状态，它们再回 401 说的是登录以前的事，不再弹登录框。 */
export function markLoggedIn() {
  logins++;
}

/**
 * main.js 交进来的回调。
 *   localOnlyHint(raw, hint) 调整嵌入页 403 的访问方式说明，原文仍在 raw 和 message。
 *   login()                  回了 401（局域网里没登录或会话过期），弹登录框。登录以前发出去的不调，见 markLoggedIn。
 *   newToken()               页面开着的时候从地址里拿到了令牌：照登录成功往下走，登录框开着就关掉。
 *   failedAfterLeave(err)    页面已经离开了、写请求（保存这类）才回来说失败：调用的地方已经拿到「已离开」，用户看不到，
 *                            要在别处报出来（右上角的报错提示）。401 不走这里，走 login。
 */
export function configure(o = {}) {
  if (o.localOnlyHint) hooks.localOnlyHint = o.localOnlyHint;
  if (o.login) hooks.login = o.login;
  if (o.newToken) hooks.newToken = o.newToken;
  if (o.failedAfterLeave) hooks.failedAfterLeave = o.failedAfterLeave;
}

/**
 * 请求失败时抛的报错，只有这一种。
 * message 和 raw 是原文（后端的 error，或者浏览器给的那句），一个字不删，进「详情」和「复制报错信息」；
 * hint 是供显示的提示（可能为空），嵌入页可调整访问方式的说法。status 是 HTTP 状态码，请求根本没发出去时是 0（这时 offline 为 true）；
 * fields 是后端在 ok、error、hint 以外另带的字段（portBusy、alreadyOnPlatform 这类）；needLogin：回的是 401。
 */
export class ApiError extends Error {
  constructor({ raw, hint = "", status = 0, fields = {}, offline = false, needLogin = false }) {
    super(raw);
    this.name = "ApiError";
    this.raw = raw;
    this.hint = status === 403 && hooks.localOnlyHint ? hooks.localOnlyHint(raw, hint) : hint;
    this.status = status;
    this.fields = fields;
    this.errorMsg = fields?.errorMsg;
    this.hintMsg = fields?.hintMsg;
    // 缺字段或类型不对时兼容旧后端。明确的 false 必须保留。
    this.safeSummary = typeof fields?.safeSummary === "boolean" ? fields.safeSummary : undefined;
    this.offline = offline;
    this.needLogin = needLogin;
  }
}

/** 页面已经离开了：绑在页面上的请求和等待，在调用的地方抛这个。ctx.run 会吞掉它，别处 catch 到了要原样往外抛。 */
export class PageLeft extends Error {
  constructor() {
    super("已离开这一页");
    this.name = "PageLeft";
  }
}
export const isLeft = e => e instanceof PageLeft;

const isAbort = e => !!e && e.name === "AbortError";
const abortError = () => new DOMException("已取消", "AbortError");

/**
 * 等 p，signal 断了就马上抛 PageLeft（p 自己晚到的结果不要了）。在 signal 上挂的监听等 p 落定就摘掉：
 * 一页停几个小时、几秒轮询一次时，不能每一轮都在 signal 上留一个抓着那次结果的回调。
 */
export function untilLeft(signal, p) {
  if (signal.aborted) return Promise.reject(new PageLeft());
  return new Promise((resolve, reject) => {
    const onAbort = () => reject(new PageLeft());
    signal.addEventListener("abort", onAbort, { once: true });
    Promise.resolve(p).then(
      v => { signal.removeEventListener("abort", onAbort); resolve(v); },
      e => { signal.removeEventListener("abort", onAbort); reject(signal.aborted ? new PageLeft() : e); },
    );
  });
}

/** 两个 signal 哪个断都断（局域网里的旧浏览器没有 AbortSignal.any 时自己合，落定以后 release 摘掉监听）。 */
function joinSignals(a, b) {
  if (!b || a === b) return { signal: a, release: () => {} };
  if (typeof AbortSignal.any === "function") return { signal: AbortSignal.any([a, b]), release: () => {} };
  const ac = new AbortController();
  const stop = () => ac.abort();
  if (a.aborted || b.aborted) ac.abort();
  else { a.addEventListener("abort", stop, { once: true }); b.addEventListener("abort", stop, { once: true }); }
  return { signal: ac.signal, release: () => { a.removeEventListener("abort", stop); b.removeEventListener("abort", stop); } };
}

async function request(method, path, { body, headers, signal, keepalive, full } = {}) {
  const form = typeof FormData !== "undefined" && body instanceof FormData;
  const m = String(method || "GET").toUpperCase();
  const hdr = {};
  const t = token();
  if (t) hdr["X-Token"] = t;
  if (m !== "GET" && m !== "HEAD" && csrfToken) hdr["X-CSRF-Token"] = csrfToken;
  if (body !== undefined && !form) hdr["Content-Type"] = "application/json";
  Object.assign(hdr, headers);
  const sentAt = logins;
  let res;
  try {
    res = await fetch(path, {
      method: m,
      headers: hdr,
      body: body === undefined ? undefined : form ? body : JSON.stringify(body),
      signal,
      keepalive: !!keepalive, // 页面关掉时还要送到的（工具箱的草稿）
    });
  } catch (e) {
    if (isAbort(e)) throw e;
    throw new ApiError({ raw: (e && e.message) || String(e), offline: true }); // Failed to fetch 一类：连不上 MineDeck
  }
  return readBody(res.status, () => res.json(), full, sentAt);
}

// 把响应体变成数据或 ApiError（fetch 和上传的 XHR 共用）。401 先认：响应体解不解得开都弹登录框。sentAt 是请求发出去时的 logins
async function readBody(status, json, full, sentAt) {
  let j, bad = null;
  try { j = await json(); } catch (e) {
    if (isAbort(e)) throw e;
    bad = e;
  }
  if (status === 401) {
    // 仅在当前页面保留本次回答的密码登录选项，旧后端没有这一项。
    // 认得出是 MineDeck 自己回的 401（ok: false、error 是原文）就照这一次的记，Windows 的不带、记成 false：同一个地址先连过 Linux、
    // 后来换成 Windows 主机时，Linux 那次记下的要清掉。认不出的（前面的反代自己回的）不动
    if (j && typeof j === "object" && j.ok === false && typeof j.error === "string") syncAuthMeta({ headless: j.headless === true, passwordLogin: j.passwordLogin });
    if (sentAt === logins) hooks.login();
    const { ok, error, hint, ...fields } = j && typeof j === "object" ? j : {};
    throw new ApiError({ raw: error || tr("request.loginRequired", "需要登录"), hint: typeof hint === "string" ? hint : "", status, fields, needLogin: true });
  }
  if (bad) throw new ApiError({ raw: tr("request.httpFailure", "服务异常 (HTTP {status})", { status: String(status) }), status });
  if (j && typeof j === "object") {
    syncAuthMeta(j);
    if (j.data && typeof j.data === "object") syncAuthMeta(j.data);
  }
  if (!j || !j.ok) {
    const { ok, error, hint, ...fields } = j && typeof j === "object" ? j : {};
    throw new ApiError({ raw: error || tr("request.unknown", "未知错误"), hint: typeof hint === "string" ? hint : "", status, fields });
  }
  return full ? j : j.data;
}

// 上传要进度，用 XHR；回来的形状和别的请求一样。o：onProgress(已传, 总共)、signal（断了就取消上传）、headers、method、full
function upload(path, form, o = {}) {
  return new Promise((resolve, reject) => {
    if (o.signal && o.signal.aborted) { reject(abortError()); return; }
    const xhr = new XMLHttpRequest();
    const sentAt = logins;
    const onAbort = () => xhr.abort();
    const done = () => { if (o.signal) o.signal.removeEventListener("abort", onAbort); };
    const m = String(o.method || "POST").toUpperCase();
    xhr.open(m, path);
    const t = token();
    if (t) xhr.setRequestHeader("X-Token", t);
    if (m !== "GET" && m !== "HEAD" && csrfToken) xhr.setRequestHeader("X-CSRF-Token", csrfToken);
    for (const [k, v] of Object.entries(o.headers || {})) xhr.setRequestHeader(k, v);
    if (o.onProgress) xhr.upload.onprogress = e => { if (e.lengthComputable) o.onProgress(e.loaded, e.total); };
    xhr.onload = () => { done(); readBody(xhr.status, () => JSON.parse(xhr.responseText), o.full, sentAt).then(resolve, reject); };
    xhr.onerror = () => { done(); reject(new ApiError({ raw: "Failed to fetch", offline: true })); };
    xhr.onabort = () => { done(); reject(abortError()); };
    if (o.signal) o.signal.addEventListener("abort", onAbort, { once: true });
    xhr.send(form);
  });
}

/**
 * 外壳和共用件用的请求。都返回后端的 data（opts.full 时返回整个响应体），失败抛 ApiError；opts.signal 断了抛 AbortError。
 * opts：headers、keepalive、full、signal。upload(path, FormData, { onProgress, signal, headers })。
 */
export const api = {
  get: (path, opts = {}) => request("GET", path, opts),
  post: (path, body, opts = {}) => request("POST", path, { ...opts, body }),
  put: (path, body, opts = {}) => request("PUT", path, { ...opts, body }),
  del: (path, opts = {}) => request("DELETE", path, opts),
  upload,
};

/**
 * 绑在一页（或页里的一块）上的请求，路由给每一页、ctx.child() 给每一块各做一份。signal 断了（离开了）以后：
 * 没回来的一律在调用的地方抛 PageLeft；之后再调也是马上抛 PageLeft。
 * - 读（GET）连网络一起断；上传也断（离开以后几百 MB 不该还在后台传）。页面自己给的 opts.signal 也算，哪个断都断。
 * - 写（POST、PUT、DELETE）不断网络，只是结果不要了：用户点了保存马上换页，保存照样做完，不能因为换页悄悄取消
 *   （后端的请求随连接断开而取消）。它要是离开以后才失败，交给 configure 的 failedAfterLeave 报出来，不悄悄吞掉。
 */
export function bindApi(signal) {
  const read = send => (path, opts = {}) => {
    if (signal.aborted) return Promise.reject(new PageLeft());
    const j = joinSignals(signal, opts.signal);
    const p = send(path, opts, j.signal);
    p.then(j.release, j.release);
    return untilLeft(signal, p);
  };
  const write = (method, path, body, opts = {}) => {
    if (signal.aborted) return Promise.reject(new PageLeft());
    const p = request(method, path, { ...opts, body });
    p.catch(e => {
      if (signal.aborted && !isAbort(e) && !(e && (e.needLogin || e.fields?.canceled))) { // canceled：用户自己取消的，不算失败
        try { hooks.failedAfterLeave(e); } catch (x) { reportError(x); }
      }
    });
    return untilLeft(signal, p);
  };
  return {
    get: read((path, opts, sig) => request("GET", path, { ...opts, signal: sig })),
    post: (path, body, opts) => write("POST", path, body, opts),
    put: (path, body, opts) => write("PUT", path, body, opts),
    del: (path, opts) => write("DELETE", path, undefined, opts),
    upload: (path, form, opts = {}) => read((p, o, sig) => upload(p, form, {
      ...o, signal: sig, onProgress: o.onProgress && ((a, b) => { if (!signal.aborted) o.onProgress(a, b); }),
    }))(path, opts),
  };
}

/** 流式通道与下载路由的地址：凭 HttpOnly Cookie（或本机按端口隔离的媒体 Cookie）鉴权，不再把令牌拼进 URL 查询串。 */
export function streamURL(path) {
  return String(path || "");
}
