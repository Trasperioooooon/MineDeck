// 连接 AI 服务商的弹窗（设置页「服务商」和 AI 助手共用一份，前端结构第五节：kit 只引用 core、lib 和别的 kit）。
// 流程照 docs/计划/2026-12-22-AI设置和助手-施工计划.md 的「连接流程」：
//   选服务商 → 填 API Key（点「连接」时 POST /api/ai/models 验证 Key 并取模型列表）→ 选模型
//   （PUT /api/ai/profiles 不带 activate → POST /api/ai/test {id} → 通过后 POST /api/ai/profiles/{id}/use；
//   从 ⋯ 菜单改一家没在用的，不调 use）。
// 测试没通过留在弹窗里就地报错，能改 Key 再试（带上刚存好的 id，不会再建一份）；通过才启用，不会顶掉正在用的那一家。
// 样式在 styles/kit.css 的 .aic-* 一段。弹窗建在共用 openModal 上，分段、输入框、滚动条、提示都用 kit 的。

import { isLeft } from "../core/api.js";
import { h } from "../core/dom.js";
import { SHARED, env } from "../core/env.js";
import { icon } from "../lib/icons.js";
import { openModal } from "./confirm.js";
import { createField } from "./field.js";
import { createSeg } from "./seg.js";
import { shake } from "./shake.js";
import { attachVScroll } from "./scroll.js";
import { errDetail, toast } from "./toast.js";

// 「获取 API Key」的地址（施工计划里逐个核对过的）
const KEY_URL = {
  deepseek: "https://platform.deepseek.com/api_keys",
  qwen: "https://bailian.console.aliyun.com/#/api-key",
  kimi: "https://platform.kimi.com/console/api-keys",
  zhipu: "https://open.bigmodel.cn",
  mimo: "https://platform.xiaomimimo.com/#/console/api-keys",
  openai: "https://platform.openai.com/api-keys",
  claude: "https://platform.claude.com/settings/keys",
};
// 弹窗标题里用的短名字、列表右边的提示（草图 ai-connect.js 定的文案）
const SHORT = { qwen: "通义千问", kimi: "Kimi", ollama: "Ollama" };
const NOTE = { openai: "国内通常无法直连", claude: "国内通常无法直连", ollama: "无需 API Key", custom: "OpenAI 兼容或 Claude 协议" };
const EP_DEFAULT = { qwen: "北京", kimi: "国内站", mimo: "按量付费" };
const PROTOS = [["openai", "OpenAI 兼容"], ["anthropic", "Claude"]];
const AUTHS = [["", "默认"], ["bearer", "仅 Bearer"], ["api-key", "仅 api-key"], ["both", "同时发送"]];
const ECHOS = [["auto", "自动"], ["on", "总是回传"], ["off", "不回传"]];
// Key 的说法分平台（同现在设置页）：Linux 无界面版说 secret.key，Windows 说换 Windows 用户
const keyTip = () => (env.isLinux
  ? "加密保存，换机器或 secret.key 丢失后需要重填"
  : "加密存储于本机，更换电脑或 Windows 用户后需重新填写");

// ---- 地址的小工具（设置各子页也从这里取，不另写一份）----
export function hostOf(u) {
  try { return new URL(String(u || "").trim()).hostname.toLowerCase(); } catch { return ""; }
}
export function siteOf(u) {
  try {
    const x = new URL(String(u || "").trim());
    return /^https?:$/.test(x.protocol) ? x.origin : "";
  } catch { return ""; }
}
export function sameUrl(a, b) {
  return String(a || "").trim().replace(/\/+$/, "") === String(b || "").trim().replace(/\/+$/, "");
}
// 同后端 ai.ParseBaseURL：只认 http/https，不带账号密码、问号和井号，端口不超过 65535
export function badUrl(u) {
  const s = String(u || "").trim();
  const m = /^https?:\/\/([^/?#]*)/i.exec(s);
  if (!m || !m[1]) return "接口地址需以 http:// 或 https:// 开头";
  if (m[1].includes("@")) return "接口地址不能包含账号密码、问号或井号";
  const pm = /:(\d+)$/.exec(m[1]);
  if (pm && Number(pm[1]) > 65535) return "接口地址端口无效";
  try {
    const x = new URL(s);
    if (!/^https?:$/.test(x.protocol) || !x.host) return "接口地址需以 http:// 或 https:// 开头";
    if (x.username || x.password || x.search || x.hash) return "接口地址不能包含账号密码、问号或井号";
  } catch {
    return "接口地址需以 http:// 或 https:// 开头";
  }
  return "";
}

function iconEl(name, cls = "") {
  return h("span", { html: icon(name, cls) }).firstElementChild;
}

/** 服务商图标：内置的用 img/providers 里的 SVG 做 mask，跟随文字颜色；自定义接口用笔形图标。size：「s」小「l」大。 */
export function providerLogo(presetId, size = "") {
  const cls = "aic-lg" + (size ? " aic-lg-" + size : "");
  if (!presetId || presetId === "custom") {
    return h("span", { class: cls, "aria-hidden": "true" }, iconEl("pencil"));
  }
  const im = h("span", { class: "im" });
  im.style.setProperty("--u", `url("${SHARED}img/providers/${encodeURIComponent(presetId)}.svg")`);
  return h("span", { class: cls, "aria-hidden": "true" }, im);
}

/** 列表和助手里显示的这一家名字：自定义接口固定叫「自定义接口」，内置的取预设名。 */
export function providerName(profile, presets) {
  const pid = profile && profile.preset;
  if (!pid) return "";
  if (pid === "custom") return "自定义接口";
  const p = (Array.isArray(presets) ? presets : []).find(x => x.id === pid);
  return p ? p.name : pid;
}

/** 模型的能力一行：能调用工具（可管理服务器）、只能提供建议、能力未知，外加能不能看图。model 是 /api/ai/models 里的一条。 */
export function modelAbility(model) {
  const m = model || {};
  const ab = h("span", { class: "aic-ab" });
  if (m.tools === true) ab.append(h("span", { class: "aic-ab-ico", "data-tip": "可管理服务器", html: icon("server") }));
  else if (m.tools === false) ab.append(h("em", { class: "w", text: "只能提供建议" }));
  else ab.append(h("em", { text: "能力未知" }));
  if (m.vision === true) ab.append(h("span", { class: "aic-ab-ico", "data-tip": "可查看图片", html: icon("image") }));
  return ab;
}

let openSeq = 0; // 每次打开递增：关掉、换服务商、重新点「连接」以后，前一次请求回来的一律作废

/**
 * 打开连接弹窗。
 *   api      ctx.api（绑在调用页面上的请求函数）
 *   settings GET /api/ai/settings 的结果（取 presets 与 profiles）
 *   id       不给从「选服务商」开始；给了就是更换这一家
 *   step     "key" 更换这一家的 Key 和地址；"model" 更换模型
 *   onDone(view) 保存并启用成功以后调用，view 是后端返回的设置视图；取消不调用
 */
export function openAiConnect({ api, settings, id = "", step = "", onDone = null } = {}) {
  const myOpen = ++openSeq;
  let presets = Array.isArray(settings && settings.presets) ? settings.presets : [];
  let profiles = Array.isArray(settings && settings.profiles) ? settings.profiles : [];
  const presetOf = pid => presets.find(p => p.id === pid) || null;
  const profileOf = pid => profiles.find(p => p.id === pid) || null;

  // 这一次要连的这一家：更换时是已有的 profile；新建时存完以后 profileId 才有值（重试不能再建一份）
  let profile = id ? profileOf(id) : null;
  let preset = profile ? presetOf(profile.preset) : null;
  let profileId = profile ? profile.id : "";
  let rev = (profile && profile.rev) || "";
  let lastUrl = (profile && profile.baseUrl) || ""; // 最近一次存上的地址，换网站的判断以它为准

  // 从 ⋯ 菜单来改一家没在用的，改完不替换正在用的那一家；从「连接服务商」来的，连上就启用
  const activeId = (settings && settings.active) || "";
  const useAfter = !profile || !activeId || activeId === profile.id;
  const directModel = step === "model" && !!profile; // 打开方式就是「更换模型」：直接到选模型那一步
  let cameFromKey = false; // 选模型这步是不是从填 Key 那步走过来的（决定有没有返回键、存的时候带不带地址与 Key）

  // 填 Key 那一步的草稿
  const draft = { url: "", key: "", protocol: "openai", auth: "", echo: "auto" };
  let models = [];
  let modelsMsg = "";
  let stepNow = "pick";
  let reqSeq = 0;
  let busy = false;
  let vscroll = null;
  let searchField = null;
  let manualField = null;
  let syncEp = () => {};
  let keySubmit = null;
  let errRaw = ""; // 最近一次请求报错的原文（「复制报错信息」用）

  const alive = () => myOpen === openSeq && !dlgApi.closed;
  const isCustom = () => !!preset && preset.id === "custom";
  const shortName = () => (preset ? (SHORT[preset.id] || preset.name) : "");

  // ---- 弹窗骨架（共用 openModal：Esc、焦点循环、层叠都由它管）----
  const backBtn = h("button", {
    type: "button", class: "k-btn-ico aic-back", "aria-label": "返回", "data-tip": "返回", html: icon("arrowLeft"),
    onclick: () => onBack(),
  });
  const closeBtn = h("button", {
    type: "button", class: "k-btn-ico", "aria-label": "关闭", "data-tip": "关闭", html: icon("x"),
    onclick: () => dlgApi.close(),
  });
  const goBtn = h("button", { type: "button", class: "k-btn k-btn-pri aic-go", "data-key": "go" }, h("span", { class: "k-btn-lbl", text: "连接" }));
  const { api: dlgApi } = openModal({
    title: "",
    width: 440,
    headAction: closeBtn,
    extra: h("div"), // 占位：openModal 在 extra 空着时会把容器从 DOM 拿掉，内容区要留着逐步骤换
    buttons: [{ key: "go", label: "连接", tone: "primary", onClick: () => { onGo(); return false; } }],
    onMount: a => { a.dlg.classList.add("aic-dlg"); },
  });
  // 底部主键自己管（显隐与文案跟着步骤变），换掉 openModal 建的那颗
  dlgApi.acts.replaceChildren(goBtn);
  goBtn.addEventListener("click", () => { if (!busy) onGo(); });

  function setBusy(on) {
    busy = !!on;
    dlgApi.setBusy(busy);
    goBtn.disabled = busy;
    const lbl = goBtn.querySelector(".k-btn-lbl");
    if (lbl) lbl.textContent = busy ? "正在连接…" : (stepNow === "model" && !models.length ? "完成" : "连接");
  }

  function setHead(nodes, { back = false } = {}) {
    dlgApi.setTitle(h("span", { class: "aic-title" }, back ? backBtn : null, nodes), false);
  }

  function setBody(contentEl) {
    if (vscroll) { vscroll.destroy(); vscroll = null; }
    dlgApi.extra.replaceChildren(contentEl);
    vscroll = attachVScroll(contentEl, { fade: true });
    vscroll.paint();
  }

  // 就地报错：正文用后端给的 hint，没有用 error；原文收进「复制报错信息」
  function errBlock(text, raw) {
    errRaw = raw || text || "";
    return h("div", { class: "aic-err", role: "alert" },
      iconEl("warn"),
      h("span", { class: "aic-err-tx", text: text || "连接失败" }),
      h("button", {
        type: "button", class: "k-btn k-btn-sm k-btn-ghost aic-err-copy", text: "复制报错信息",
        onclick: () => { errDetail(errRaw); },
      }),
    );
  }
  const errTextOf = e => (e && (e.hint || e.message)) || "连接失败";
  const errRawOf = e => (e && (e.raw || e.message)) || String(e || "");

  function setGo(show, label) {
    goBtn.hidden = !show;
    const lbl = goBtn.querySelector(".k-btn-lbl");
    if (lbl && label) lbl.textContent = label;
  }

  // =========================================================================
  // 第一步：选服务商
  // =========================================================================
  function renderPick() {
    stepNow = "pick";
    searchField = null;
    manualField = null;
    setGo(false);
    setHead([h("span", { class: "aic-title-tx", text: "连接服务商" })]);
    const rows = presets.map(p => {
      // 内置服务商连过的标「已连接」，点了进入更换 Key 那一步；自定义接口每次都是新建一份
      const existing = p.id === "custom" ? null : profiles.find(x => x.preset === p.id);
      const note = existing
        ? h("span", { class: "nt" }, iconEl("check", "aic-ok"), h("span", { text: "已连接" }))
        : h("span", { class: "nt", text: NOTE[p.id] || "" });
      return h("button", {
        type: "button", class: "aic-r",
        onclick: () => openKey(existing, existing ? presetOf(existing.preset) : p, { fromPick: true }),
      },
        providerLogo(p.id),
        h("span", { class: "nm", text: p.id === "custom" ? "自定义接口" : p.name }),
        note,
      );
    });
    setBody(h("div", { class: "aic-list" }, rows));
    const first = dlgApi.extra.querySelector(".aic-r");
    if (first) first.focus({ preventScroll: true });
    else dlgApi.dlg.focus({ preventScroll: true });
  }

  // =========================================================================
  // 第二步：填 API Key（含接口地址、接入点、高级选项）
  // =========================================================================
  function openKey(existing, p, { fromPick = false } = {}) {
    profile = existing || null;
    preset = p;
    // 返回以后可能换了另一家：上一家的 id 不清掉，新填的 Key 和地址会存到上一家头上
    profileId = existing ? existing.id : "";
    rev = (existing && existing.rev) || "";
    lastUrl = (existing && existing.baseUrl) || "";
    cameFromKey = true;
    // 草稿初值：更换时用存着的；新建时用预设的
    draft.url = existing ? existing.baseUrl || p.baseUrl || "" : (p.baseUrl || "");
    draft.key = "";
    draft.protocol = existing ? (existing.protocol || "openai") : (p.id === "custom" ? "openai" : protocolOfUrl(p, draft.url));
    draft.auth = existing ? (existing.auth || "") : "";
    draft.echo = existing ? (existing.echo || "auto") : (p.echo || "auto");
    renderKey({ fromPick });
  }

  // 地址对应的协议：预设的可选地址里声明了 protocol 的按声明，否则用预设自己的
  function protocolOfUrl(p, url) {
    const alt = (p.altUrls || []).find(a => sameUrl(a.url, url));
    return (alt && alt.protocol) || p.protocol || "openai";
  }

  // 接入点：默认地址 + 不带协议声明的可选地址（走 Claude 协议的那些合进「高级选项」里的协议分段）
  function endpointsOf(p) {
    if (!Array.isArray(p.altUrls) || !p.altUrls.length) return [];
    return [{ label: EP_DEFAULT[p.id] || "默认", url: p.baseUrl }, ...p.altUrls.filter(a => !a.protocol).map(a => ({ label: a.label, url: a.url }))];
  }

  // 同一接入点换协议时对应的地址（MiMo 选「Claude」→ 同一接入点 altUrls 里 protocol 为 anthropic 的那条）
  function urlForProtocol(p, proto, curUrl) {
    if (!Array.isArray(p.altUrls) || !p.altUrls.length) return curUrl; // 没有可选地址（自定义接口）：协议切换不动地址
    const host = hostOf(curUrl);
    const alt = (p.altUrls || []).find(a => hostOf(a.url) === host && (proto === "anthropic" ? a.protocol === "anthropic" : !a.protocol));
    if (alt) return alt.url;
    if (proto === "anthropic") {
      const any = (p.altUrls || []).find(a => a.protocol === "anthropic");
      if (any) return any.url;
    }
    return p.baseUrl || "";
  }

  function renderKey({ fromPick = false, error = null } = {}) {
    stepNow = "key";
    searchField = null;
    manualField = null;
    const p = preset;
    const cu = isCustom();
    const eps = cu ? [] : endpointsOf(p);
    const two = !cu && (p.altUrls || []).some(a => a.protocol); // 有走另一种协议的地址：协议分段收进高级选项
    setGo(true, "连接");
    setHead([
      providerLogo(p.id, "s"),
      h("span", { class: "aic-title-tx", text: `连接 ${cu ? "自定义接口" : shortName()}` }),
    ], { back: fromPick });

    const nodes = [];
    let urlField = null;
    let keyField = null;
    let protoSeg = null;

    const mkUrlField = () => {
      const f = createField({
        label: "接口地址",
        value: draft.url,
        placeholder: "https://",
        mono: true,
        ariaLabel: "接口地址",
        onInput: v => { draft.url = v; syncEp(); },
        onEnter: () => onGo(),
      });
      f.input.setAttribute("aria-label", "接口地址"); // createField 有可见标签时不设 aria-label，这里补上读屏名称
      return f;
    };

    // 自定义接口：地址与协议摊在外面；内置的地址收进「高级选项」（Ollama 直接摆出来）
    if (cu || p.noKey) {
      urlField = mkUrlField();
      nodes.push(urlField.el);
    }
    if (cu) {
      protoSeg = createSeg({
        options: PROTOS, value: draft.protocol, label: "协议",
        onChange: v => {
          draft.protocol = v;
          draft.url = urlForProtocol(p, v, draft.url);
          if (urlField) urlField.setValue(draft.url);
          syncEp();
        },
      });
      nodes.push(h("div", { class: "aic-f" }, h("div", { class: "aic-lb", text: "协议" }), protoSeg.el));
    }

    if (!p.noKey) {
      // Key 框的占位：连过的「已设置（留空不修改）」，解不开的「旧 Key 无法解密，请重新填写」
      const ph = profile && profile.keyBroken ? "旧 Key 无法解密，请重新填写"
        : (profile && profile.keySet) || (profileId && lastUrl) ? "已设置（留空不修改）" : "粘贴 API Key";
      keyField = createField({
        label: "API Key",
        type: "password",
        value: draft.key,
        placeholder: ph,
        ariaLabel: "API Key",
        onInput: v => { draft.key = v; autoEp(v); },
        onEnter: () => onGo(),
      });
      keyField.input.setAttribute("aria-label", "API Key");
      // 标签行右边：锁形图标（平台相关的说法放悬停）+「获取 API Key」外链
      const lb = keyField.el.querySelector(".k-field-lb");
      if (lb) {
        lb.append(h("span", { class: "aic-lb-act", "data-tip": keyTip(), html: icon("lock") }));
        if (KEY_URL[p.id]) {
          lb.append(h("a", {
            class: "aic-lb-link", href: KEY_URL[p.id], target: "_blank", rel: "noreferrer",
          }, h("span", { text: "获取 API Key" }), iconEl("share")));
        }
      }
      nodes.push(keyField.el);
    }

    // 接入点：同一家的国内站、海外站、套餐合成一项，粘 Key 时按前缀自动选
    if (eps.length) {
      const epBox = h("div", { class: "aic-ep" });
      const paintEp = () => {
        epBox.replaceChildren(...eps.map(e => h("button", {
          type: "button",
          class: sameUrl(e.url, draft.url) ? "on" : "",
          text: e.label,
          onclick: () => {
            draft.url = e.url;
            draft.protocol = protocolOfUrl(p, e.url);
            if (urlField) urlField.setValue(draft.url);
            if (protoSeg) protoSeg.setValue(draft.protocol, { silent: true });
            paintEp();
          },
        })));
      };
      paintEp();
      syncEp = paintEp;
      nodes.push(h("div", { class: "aic-f" }, h("div", { class: "aic-lb", text: "接入点" }), epBox));
    } else {
      syncEp = () => {};
    }

    // 高级选项：内置的接口地址（与协议分段），自定义的鉴权与思考回传
    const advBody = h("div", { class: "aic-av", hidden: true });
    if (!cu && !p.noKey) {
      if (!urlField) urlField = mkUrlField();
      advBody.append(urlField.el);
      if (two) {
        protoSeg = createSeg({
          options: PROTOS, value: draft.protocol, label: "协议",
          onChange: v => {
            draft.protocol = v;
            draft.url = urlForProtocol(p, v, draft.url);
            if (urlField) urlField.setValue(draft.url);
            syncEp();
          },
        });
        advBody.append(h("div", { class: "aic-f" }, h("div", { class: "aic-lb", text: "协议" }), protoSeg.el));
      }
    } else if (cu) {
      const authSeg = createSeg({ options: AUTHS, value: draft.auth, label: "鉴权", onChange: v => { draft.auth = v; } });
      const echoSeg = createSeg({ options: ECHOS, value: draft.echo, label: "思考回传", onChange: v => { draft.echo = v; } });
      advBody.append(
        h("div", { class: "aic-f" }, h("div", { class: "aic-lb", text: "鉴权" }), authSeg.el),
        h("div", { class: "aic-f" }, h("div", { class: "aic-lb", text: "思考回传" }), echoSeg.el),
      );
    }
    if (advBody.childNodes.length) {
      const advBtn = h("button", {
        type: "button", class: "aic-adv", "aria-expanded": "false",
        onclick: () => {
          const open = advBody.hidden;
          advBody.hidden = !open;
          advBtn.setAttribute("aria-expanded", String(open));
        },
      }, iconEl("chevronRight"), h("span", { text: "高级选项" }));
      nodes.push(advBtn, advBody);
    }

    if (error) nodes.push(errBlock(error.text, error.raw));

    setBody(h("div", { class: "aic-form" }, nodes));
    const focusEl = keyField || urlField;
    if (focusEl) focusEl.focus();

    // 粘 Key 时按前缀自动选接入点（keyHints 的 urls 与旧草图的 hosts 两种字段都认）
    function autoEp(v) {
      const hints = Array.isArray(p.keyHints) ? p.keyHints : [];
      const hint = hints.find(x => (x.prefixes || []).some(px => v.trim().startsWith(px)));
      if (!hint) return;
      const hosts = (hint.urls || hint.hosts || []).map(u => hostOf(u));
      if (!hosts.length || hosts.includes(hostOf(draft.url))) return;
      const ep = eps.find(e => hosts.includes(hostOf(e.url)));
      if (ep) {
        draft.url = ep.url;
        draft.protocol = protocolOfUrl(p, ep.url);
        if (urlField) urlField.setValue(draft.url);
        if (protoSeg) protoSeg.setValue(draft.protocol, { silent: true });
        syncEp();
      }
    }

    // 点「连接」：先就地校验，再发 POST /api/ai/models 验证 Key 并取模型
    keySubmit = async () => {
      const url = draft.url.trim();
      if (cu && !url) {
        urlField.setError("请填写接口地址");
        shake(urlField.box);
        urlField.focus();
        return;
      }
      const bad = url ? badUrl(url) : "";
      if (bad) {
        const av = urlField.el.closest(".aic-av");
        if (av && av.hidden) { // 地址收在高级选项里：先展开再说
          av.hidden = false;
          const btn = av.previousElementSibling;
          if (btn) btn.setAttribute("aria-expanded", "true");
        }
        urlField.setError(bad);
        shake(urlField.box);
        urlField.focus();
        return;
      }
      if (urlField) urlField.setError("");
      const typedKey = draft.key.trim();
      if (!p.noKey) {
        if (!profileId && !typedKey) {
          keyField.setError("请填写 API Key");
          shake(keyField.box);
          keyField.focus();
          return;
        }
        // 地址换到别的网站又没填新 Key：拦下、标红 Key 框（同一网站只改路径可以直接存）
        const ref = lastUrl || (profile && profile.baseUrl) || "";
        if (profileId && !typedKey && siteOf(url) && ref && siteOf(url) !== siteOf(ref)) {
          keyField.setError("接口地址已更换，请填写新的 API Key");
          shake(keyField.box);
          keyField.focus();
          return;
        }
        keyField.setError("");
      }
      const seq = ++reqSeq;
      setBusy(true);
      try {
        const body = { baseUrl: url };
        if (profileId) body.id = profileId; else body.preset = p.id;
        if (typedKey) body.key = typedKey;
        if (cu) { body.protocol = draft.protocol; body.auth = draft.auth; body.echo = draft.echo; }
        const res = await api.post("/api/ai/models", body);
        if (!alive() || seq !== reqSeq) return;
        models = normalizeModels(res && res.models);
        modelsMsg = (res && res.warning) || "";
        renderModel();
      } catch (e) {
        if (!alive() || seq !== reqSeq || isLeft(e)) return;
        renderKey({ fromPick, error: { text: errTextOf(e), raw: errRawOf(e) } });
      } finally {
        if (alive() && seq === reqSeq) setBusy(false);
      }
    };
  }

  // =========================================================================
  // 第三步：选模型
  // =========================================================================
  function normalizeModels(list) {
    return (Array.isArray(list) ? list : []).map(x => (typeof x === "string" ? { id: x } : x)).filter(m => m && m.id);
  }

  function priceText(m) {
    const pr = m.price;
    if (pr && (pr.input != null || pr.output != null)) {
      const sym = pr.currency === "CNY" ? "¥" : "$";
      const fmt = x => String(Math.round((Number(x) || 0) * 10000) / 10000);
      return `${sym}${fmt(pr.input)} / ${sym}${fmt(pr.output)}`;
    }
    return preset && preset.local ? "本机" : "单价未知";
  }

  function renderModel() {
    stepNow = "model";
    searchField = null;
    manualField = null;
    const cur = profile ? profile.model || "" : "";
    setHead([
      providerLogo(preset.id, "s"),
      h("span", { class: "aic-title-tx", text: directModel ? "更换模型" : "已连接，选择模型" }),
    ], { back: cameFromKey && !directModel });

    if (models.length) {
      setGo(false);
      const list = h("div", { class: "aic-list" });
      const paint = () => {
        const q = searchField ? searchField.value.trim().toLowerCase() : "";
        const rows = models
          .filter(m => !q || String(m.id).toLowerCase().includes(q))
          .map(m => h("button", {
            type: "button",
            class: "aic-r aic-r-mono" + (m.id === cur ? " on" : ""),
            onclick: () => finish(m.id),
          },
            h("span", { class: "nm", text: m.id }),
            modelAbility(m),
            h("span", { class: "pr", "data-tip": "每百万 token，输入 / 输出", text: priceText(m) }),
          ));
        list.replaceChildren(...rows);
        if (vscroll) vscroll.paint();
      };
      const nodes = [];
      // 模型多于 8 个，列表上面加搜索框
      if (models.length > 8) {
        searchField = createField({
          variant: "search", placeholder: "搜索模型", ariaLabel: "搜索模型", debounce: 0,
          onInput: () => paint(),
        });
        nodes.push(searchField.el);
      }
      nodes.push(list);
      if (modelsMsg) nodes.push(h("div", { class: "aic-note", text: modelsMsg }));
      setBody(h("div", { class: "aic-form" }, nodes));
      paint();
    } else {
      // 服务商没有返回模型列表：一个输入框手填
      setGo(true, "完成");
      manualField = createField({
        label: "未获取到模型列表，请填写模型名",
        value: cur,
        placeholder: "模型名",
        mono: true,
        ariaLabel: "模型名",
        onEnter: () => onGo(),
      });
      manualField.input.setAttribute("aria-label", "模型名");
      const nodes = [manualField.el];
      if (modelsMsg) nodes.push(h("div", { class: "aic-note", text: modelsMsg }));
      setBody(h("div", { class: "aic-form" }, nodes));
      manualField.focus();
    }
  }

  // =========================================================================
  // 存 → 测 → 启用
  // =========================================================================
  async function finish(modelId) {
    const seq = ++reqSeq;
    setBusy(true);
    try {
      const body = { model: modelId };
      if (profileId) {
        body.id = profileId;
        if (rev) body.rev = rev;
        if (cameFromKey) { // 更换 Key / 地址的流程：地址与 Key 一起存
          body.baseUrl = draft.url.trim();
          if (draft.key.trim()) body.key = draft.key.trim();
          if (isCustom()) { body.protocol = draft.protocol; body.auth = draft.auth; body.echo = draft.echo; }
        }
      } else {
        body.preset = preset.id;
        body.baseUrl = draft.url.trim();
        if (draft.key.trim()) body.key = draft.key.trim();
        if (isCustom()) { body.protocol = draft.protocol; body.auth = draft.auth; body.echo = draft.echo; }
      }
      const view = await api.put("/api/ai/profiles", body);
      if (!alive() || seq !== reqSeq) return;
      absorbView(view);
      if (!profileId) {
        // 新建的这一家：从回来的视图里找到它的 id（内置按预设，自定义按预设 + 地址）
        const list = Array.isArray(view && view.profiles) ? view.profiles : [];
        const hits = list.filter(x => x.preset === preset.id && (preset.id !== "custom" || sameUrl(x.baseUrl, draft.url.trim())));
        const hit = hits[hits.length - 1];
        if (hit) profileId = hit.id;
      }
      profile = profileOf(profileId) || profile;
      rev = (profile && profile.rev) || rev;
      lastUrl = (profile && profile.baseUrl) || lastUrl;
      if (!profileId) throw new Error("保存成功，但返回的设置里找不到这一家");
      const t = await api.post("/api/ai/test", { id: profileId });
      if (!alive() || seq !== reqSeq) return;
      if (!t || t.ok === false) {
        // 测试没通过：留在弹窗里就地报错，回到填 Key 那一步能改了再试（带上刚存好的 id，不会再建一份）
        cameFromKey = true;
        renderKey({ fromPick: false, error: { text: (t && (t.hint || t.error)) || "连接测试失败", raw: (t && (t.error || t.hint)) || "连接测试失败" } });
        return;
      }
      const view2 = useAfter
        ? await api.post(`/api/ai/profiles/${encodeURIComponent(profileId)}/use`, {})
        : await api.get("/api/ai/settings"); // 测试刚记下这个模型的能力，重读一次
      if (!alive() || seq !== reqSeq) return;
      const cap = t.toolCapability || "";
      dlgApi.close("done");
      if (typeof onDone === "function") onDone(view2 || view);
      // 能调用工具但第二轮失败（single）或不支持工具（none）都算连接成功；none 的说一句
      if (cap === "none") toast("已连接，该模型不支持工具调用，只能提供建议");
    } catch (e) {
      if (!alive() || seq !== reqSeq || isLeft(e)) return;
      if (e && e.status === 409) await reloadSettings(seq);
      if (!alive() || seq !== reqSeq) return;
      if (stepNow === "model") renderModel();
      else renderKey({ fromPick: false });
      const form = dlgApi.extra.querySelector(".aic-form");
      if (form) form.append(errBlock(errTextOf(e), errRawOf(e)));
    } finally {
      if (alive() && seq === reqSeq) setBusy(false);
    }
  }

  // 别的窗口存过：重读设置，rev 更新，报错留在弹窗里，再点一次就按新的存
  async function reloadSettings(seq) {
    try {
      const fresh = await api.get("/api/ai/settings");
      if (!alive() || seq !== reqSeq) return;
      absorbView(fresh);
      if (profileId) {
        profile = profileOf(profileId);
        rev = (profile && profile.rev) || "";
      }
    } catch { /* 重读失败就留着旧的，报错照样显示 */ }
  }

  function absorbView(view) {
    if (!view || typeof view !== "object") return;
    if (Array.isArray(view.presets) && view.presets.length) presets = view.presets;
    if (Array.isArray(view.profiles)) profiles = view.profiles;
  }

  // =========================================================================
  // 按钮与返回
  // =========================================================================
  function onGo() {
    if (busy) return;
    if (stepNow === "key" && keySubmit) return keySubmit();
    if (stepNow === "model" && !models.length && manualField) {
      const v = manualField.value.trim();
      if (!v) {
        manualField.setError("请填写模型名");
        shake(manualField.box);
        manualField.focus();
        return;
      }
      manualField.setError("");
      return finish(v);
    }
  }

  function onBack() {
    if (busy) return;
    if (stepNow === "model" && cameFromKey) { renderKey({ fromPick: false }); return; }
    if (stepNow === "key") { renderPick(); return; }
  }

  // ---- 起步 ----
  if (directModel) {
    // 「更换模型」直接到选模型那一步：先用存着的 Key 拉模型列表
    cameFromKey = false;
    draft.url = profile.baseUrl || "";
    stepNow = "model";
    setHead([providerLogo(preset.id, "s"), h("span", { class: "aic-title-tx", text: "更换模型" })]);
    setGo(false);
    setBody(h("div", { class: "aic-form" }, h("div", { class: "aic-note", text: "正在获取模型列表…" })));
    const seq = ++reqSeq;
    setBusy(true);
    api.post("/api/ai/models", { id: profile.id })
      .then(res => {
        if (!alive() || seq !== reqSeq) return;
        models = normalizeModels(res && res.models);
        modelsMsg = (res && res.warning) || "";
        renderModel();
      })
      .catch(e => {
        if (!alive() || seq !== reqSeq || isLeft(e)) return;
        models = [];
        modelsMsg = "";
        renderModel();
        const form = dlgApi.extra.querySelector(".aic-form");
        if (form) form.append(errBlock(errTextOf(e), errRawOf(e)));
      })
      .finally(() => { if (alive() && seq === reqSeq) setBusy(false); });
  } else if (profile) {
    openKey(profile, preset, { fromPick: false });
  } else {
    renderPick();
  }

  return { close: () => dlgApi.close() };
}
