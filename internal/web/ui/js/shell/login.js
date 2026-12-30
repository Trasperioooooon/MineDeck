// 局域网登录框（前端结构第二节与第七节）：请求返回 401 时弹出，并发 401 复用同一个弹窗。
// 样子照草图 commons.html 的登录框：宽 360，没有标题，栏里第一行是 48 的应用图标加「MineDeck 手机远程管理」，
// 下面「访问密码」和输入框，输入框下一行淡字说在哪设置；只有「登录」一颗键，Esc、点遮罩都关不掉。

import { getAuthMeta, markLoggedIn, setCSRFToken, setToken, syncAuthMeta } from "../core/api.js";
import { h, language, languagePicker, msgText, tr } from "../core/dom.js";
import { SHARED } from "../core/env.js";
import { createField } from "../kit/field.js";
import { formDialog } from "../kit/form-dialog.js";
import { shake } from "../kit/shake.js";

let pending = null;
let dlg = null; // 开着的那个登录框（formDialog 的 api）

function loginFailure(res, body) {
  const own = body?.hint && !body.hintMsg ? language?.fixedText(body.errorMsg) : "";
  const reason = own || msgText(body?.hintMsg, body?.hint) || msgText(body?.errorMsg, body?.error);
  if (reason) return reason;
  if (res.status !== 429) return tr("login.failed", "登录失败（HTTP {status}）", { status: String(res.status) });
  const raw = res.headers?.get("Retry-After");
  if (!raw) return tr("login.rateLimited", "请求太频繁，稍等几秒再试");
  // 保留旧响应的原值。只有表示整秒的值才参与复数选择。
  const seconds = /^(0|[1-9]\d*)$/.test(raw) && Number.isSafeInteger(Number(raw)) ? Number(raw) : raw;
  return tr("login.retryAfter", "尝试次数过多，请 {seconds} 秒后再试", { seconds });
}

function isHeadlessEnv() {
  if (getAuthMeta().headless) return true;
  try {
    return localStorage.getItem("amh_headless") === "1";
  } catch {
    return false;
  }
}

/**
 * 打开局域网访问密码登录框。已打开时复用同一 Promise，不叠第二个。
 * onSuccess：登录成功并关窗后调用。返回 Promise<boolean>（true 表示登录成功）。
 */
export function openLogin({ onSuccess } = {}) {
  if (pending) return pending;

  const headless = isHeadlessEnv();
  const note = headless
    ? tr("login.terminalHint", "可在服务器终端执行 sudo minedeck passwd 设置或重置密码")
    : tr("login.hostHint", "在主机的「设置 → 手机远程管理」里设置");
  let passwordLogin = getAuthMeta().passwordLogin !== false;
  const pwField = createField({
    label: tr("login.password", "访问密码"),
    type: "password",
    autocomplete: "current-password",
    note: headless && !passwordLogin ? "" : note,
    validate: v => (v ? "" : tr("login.placeholder", "请输入访问密码")),
  });

  // 品牌行当弹窗的标题（读屏念「MineDeck 手机远程管理」），图标是装饰
  const brand = h("span", { class: "lg-brand" },
    h("img", { class: "lg-brand-logo", src: `${SHARED}img/logo-48.png`, alt: "", width: 48, height: 48, draggable: "false" }),
    h("span", { text: tr("login.title", "MineDeck 手机远程管理") }),
  );

  const form = formDialog({
    width: 360,
    title: brand,
    content: pwField.el,
    fields: [pwField],
    okText: tr("login.submit", "登录"),
    busyText: tr("login.submitting", "提交中…"),
    cancelText: "",
    backdropClose: false,
    focusEl: pwField.input,
    async onSubmit(formApi) {
      let res, j = null;
      try {
        res = await fetch("/api/login", {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ password: pwField.value }),
        });
        try { j = await res.json(); } catch { j = null; }
      } catch {
        formApi.setError(tr("login.offline", "无法连接到 MineDeck，请检查网络或确认主机已启动。"));
        const errEl = formApi.dlg && formApi.dlg.querySelector(".k-dlg-err");
        if (errEl) shake(errEl);
        return false;
      }

      // 登录框打开后主机也可能更改设置。403 的处理办法在报错里，密码错误时再提示重置命令。
      if (headless) {
        if (res.status === 403) passwordLogin = false;
        if (res.status === 401) passwordLogin = j?.passwordLogin !== false;
        pwField.setNote(passwordLogin ? note : "");
      }

      if (res.status === 401) {
        pwField.setError(msgText(j?.errorMsg, j?.error) || tr("login.incorrect", "密码错误"));
        pwField.focus();
        pwField.shake();
        return false;
      }

      if (!res.ok || !j || !j.ok) {
        formApi.setError(loginFailure(res, j));
        const errEl = formApi.dlg && formApi.dlg.querySelector(".k-dlg-err");
        if (errEl) shake(errEl);
        return false;
      }

      markLoggedIn();
      const data = j && j.data && typeof j.data === "object" ? j.data : null;
      if (data) syncAuthMeta(data);
      const mode = (data && data.authMode) || (j && j.authMode) || "";
      if (mode === "session") {
        setToken("");
        if (data && data.csrfToken) setCSRFToken(data.csrfToken);
      } else {
        const tok = (j && j.token) || (data ? data.token : "");
        if (tok) setToken(tok);
      }
      return true;
    },
  });
  dlg = form.api;
  if (languagePicker) {
    const box = dlg.dlg;
    box.classList.add("lang-login");
    box.querySelector(".k-dlg-col").prepend(languagePicker({
      editing: () => !!pwField.value,
      busy: () => box.getAttribute("aria-busy") === "true" || form.api.button("ok").disabled,
    }));
  }
  const p = form.then(
    ok => {
      pending = dlg = null;
      if (ok && typeof onSuccess === "function") onSuccess();
      return !!ok;
    },
    e => {
      pending = dlg = null;
      throw e;
    },
  );

  pending = p;
  return p;
}

/** 没用密码也登录上了（从地址里拿到了令牌）：登录框开着就关掉，照登录成功往下走（onSuccess 照调），返回 true；没开着返回 false。 */
export function finishLogin() {
  if (!dlg) return false;
  dlg.close(true);
  return true;
}
