// 请求、报错对象、日志流（前端结构第七节；接口和报错的形状见 docs/设计与参考/API.md）。
// 外壳和共用件用这里的 api；页面只用路由交给它的 ctx.api（router.js 用 bindApi 绑在这一页上）。
// 要动界面的地方（回了 401 要弹登录框）只调 main.js 经 configure 交进来的回调，这里不引用外面任何一层。

const TOKEN_KEY = "amh_token"; // 和旧界面共用：同一个来源，换着打开 / 和 /next/ 不用重新拿令牌

// 本机窗口打开时地址里带着这次启动的令牌（?token=）：记下来，再从地址里拿掉，免得被人看见、被书签带走。
// 模块一加载就做，在第一个请求之前；路径和 # 后面的地址不动，别的查询参数（?theme= 这类）留着。
(function takeToken() {
  const q = new URLSearchParams(location.search);
  const t = q.get("token");
  if (!t) return;
  try { localStorage.setItem(TOKEN_KEY, t); } catch { /* 存不下就只有这一页能用 */ }
  q.delete("token");
  const rest = String(q);
  history.replaceState(null, "", location.pathname + (rest ? "?" + rest : "") + (location.hash || "#/"));
})();

const token = () => { try { return localStorage.getItem(TOKEN_KEY) || ""; } catch { return ""; } };

const hooks = { login: () => {} };

/** main.js 交进来的回调。login()：回了 401（局域网里没登录或会话过期），弹登录框。 */
export function configure({ login } = {}) {
  if (login) hooks.login = login;
}

/**
 * 请求失败时抛的报错，只有这一种。
 * message 和 raw 是原文（后端的 error，或者浏览器给的那句），一个字不删，进「详情」和「复制报错信息」；
 * hint 是后端另给的一句给人看的话（可能为空）；status 是 HTTP 状态码，请求根本没发出去时是 0（这时 offline 为 true）；
 * fields 是后端在 ok、error、hint 以外另带的字段（portBusy、alreadyOnPlatform 这类）；needLogin：回的是 401。
 */
export class ApiError extends Error {
  constructor({ raw, hint = "", status = 0, fields = {}, offline = false, needLogin = false }) {
    super(raw);
    this.name = "ApiError";
    this.raw = raw;
    this.hint = hint;
    this.status = status;
    this.fields = fields;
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

async function request(method, path, { body, headers, signal, keepalive, full } = {}) {
  const form = typeof FormData !== "undefined" && body instanceof FormData;
  let res;
  try {
    res = await fetch(path, {
      method,
      headers: { "X-Token": token(), ...(body !== undefined && !form ? { "Content-Type": "application/json" } : {}), ...headers },
      body: body === undefined ? undefined : form ? body : JSON.stringify(body),
      signal,
      keepalive: !!keepalive, // 页面关掉时还要送到的（同旧界面工具箱草稿的 pagehide）
    });
  } catch (e) {
    if (isAbort(e)) throw e;
    throw new ApiError({ raw: (e && e.message) || String(e), offline: true }); // Failed to fetch 一类：连不上 MineDeck
  }
  return readBody(res.status, () => res.json(), full);
}

// 把响应体变成数据或 ApiError（fetch 和上传的 XHR 共用）
async function readBody(status, json, full) {
  let j;
  try { j = await json(); } catch (e) {
    if (isAbort(e)) throw e;
    throw new ApiError({ raw: `服务异常 (HTTP ${status})`, status });
  }
  if (status === 401) {
    hooks.login();
    throw new ApiError({ raw: (j && j.error) || "需要登录", status, needLogin: true });
  }
  if (!j || !j.ok) {
    const { ok, error, hint, ...fields } = j || {};
    throw new ApiError({ raw: error || "未知错误", hint: typeof hint === "string" ? hint : "", status, fields });
  }
  return full ? j : j.data;
}

// 上传要进度，用 XHR；回来的形状和别的请求一样。o.onProgress(已传, 总共)
function upload(path, form, o = {}) {
  return new Promise((resolve, reject) => {
    const xhr = new XMLHttpRequest();
    xhr.open(o.method || "POST", path);
    xhr.setRequestHeader("X-Token", token());
    if (o.onProgress) xhr.upload.onprogress = e => { if (e.lengthComputable) o.onProgress(e.loaded, e.total); };
    xhr.onload = () => readBody(xhr.status, () => JSON.parse(xhr.responseText), o.full).then(resolve, reject);
    xhr.onerror = () => reject(new ApiError({ raw: "Failed to fetch", offline: true }));
    xhr.onabort = () => reject(new DOMException("上传已取消", "AbortError"));
    xhr.send(form);
  });
}

/**
 * 外壳和共用件用的请求。都返回后端的 data（opts.full 时返回整个响应体），失败抛 ApiError。
 * opts：headers、keepalive、full，get 还收 signal。
 */
export const api = {
  get: (path, opts = {}) => request("GET", path, opts),
  post: (path, body, opts = {}) => request("POST", path, { ...opts, body }),
  put: (path, body, opts = {}) => request("PUT", path, { ...opts, body }),
  del: (path, opts = {}) => request("DELETE", path, opts),
  upload, // (path, FormData, { onProgress, full })
};

/**
 * 绑在一页（或页里的一块）上的请求，路由给每一页、ctx.child() 给每一块各做一份。signal 断了以后：
 * 没回来的一律在调用的地方抛 PageLeft；之后再调也是马上抛 PageLeft。
 * 读（GET）连网络一起断掉；写（POST、PUT、DELETE、上传）不断网络，只是结果不要了：
 * 用户点了保存马上换页，保存照样做完，不能因为换页悄悄取消（后端的请求随连接断开而取消）。
 */
export function bindApi(signal) {
  const left = new Promise((_, reject) => signal.addEventListener("abort", () => reject(new PageLeft()), { once: true }));
  left.catch(() => {}); // 只拿来和请求赛跑，自己不算没接住的报错
  const wrap = send => (...args) => {
    if (signal.aborted) return Promise.reject(new PageLeft());
    const p = send(...args).catch(e => { throw signal.aborted ? new PageLeft() : e; });
    return Promise.race([p, left]);
  };
  return {
    get: wrap((path, opts = {}) => request("GET", path, { ...opts, signal })),
    post: wrap((path, body, opts = {}) => request("POST", path, { ...opts, body })),
    put: wrap((path, body, opts = {}) => request("PUT", path, { ...opts, body })),
    del: wrap((path, opts = {}) => request("DELETE", path, opts)),
    upload: wrap((path, form, opts = {}) => upload(path, form, { ...opts, onProgress: opts.onProgress && ((a, b) => { if (!signal.aborted) opts.onProgress(a, b); }) })),
  };
}

/** 日志流（SSE）的地址：EventSource 带不了请求头，令牌放在 ?token= 里（API.md「认证」）。 */
export function streamURL(path) {
  const t = token();
  return t ? path + (path.includes("?") ? "&" : "?") + "token=" + encodeURIComponent(t) : path;
}
