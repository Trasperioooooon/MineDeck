// 连接 AI 服务商的弹窗（设置页「服务商」和 AI 助手共用一份，前端结构第五节：kit 只引用 core、lib 和别的 kit）。
// 流程照 docs/计划/2026-12-22-AI设置和助手-施工计划.md 的「连接流程」：
//   选服务商 → 填 API Key（点「连接」时 POST /api/ai/models 验证 Key 并取模型列表）→ 选模型
//   （PUT /api/ai/profiles 不带 activate → POST /api/ai/test {id} → 通过后 POST /api/ai/profiles/{id}/use；
//   从 ⋯ 菜单改一家没在用的，不调 use）。
// 测试最长要等一两分钟：点选的那一行写着「正在测试…」，返回键可用，点了取消测试、回到填 Key 那一步（配置已经存下，再试还是同一份）。
// 测试没通过留在弹窗里就地报错，写明配置已经存下、有没有启用，给「重试」；也能改 Key 再试（带上刚存好的 id，不会再建一份）。
// 通过才启用，不会顶掉正在用的那一家。
// 样式在 styles/kit.css 的 .aic-* 一段。弹窗建在共用 openModal 上，分段、输入框、滚动条、提示都用 kit 的。

import { isLeft } from "../core/api.js";
import { h } from "../core/dom.js";
import { SHARED, words } from "../core/env.js";
import { icon } from "../lib/icons.js";
import { buildModelStep, modelAbility, normalizeModels } from "./ai-connect-model.js";
import { openModal } from "./confirm.js";
import { createField } from "./field.js";
import { createSeg } from "./seg.js";
import { shake } from "./shake.js";
import { attachVScroll } from "./scroll.js";
import { errDetail, toast } from "./toast.js";

export { modelAbility };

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
const keyTip = () => words().aiKey;

// ---- 地址的小工具 ----
export function hostOf(u) {
  try { return new URL(String(u || "").trim()).hostname.toLowerCase(); } catch { return ""; }
}
function siteOf(u) {
  try {
    const x = new URL(String(u || "").trim());
    return /^https?:$/.test(x.protocol) ? x.origin : "";
  } catch { return ""; }
}
function sameUrl(a, b) {
  return String(a || "").trim().replace(/\/+$/, "") === String(b || "").trim().replace(/\/+$/, "");
}
// 同后端 ai.ParseBaseURL：只认 http/https，不带账号密码、问号和井号，端口不超过 65535
function badUrl(u) {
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

// 地址对应的协议：预设的可选地址里声明了 protocol 的按声明，否则用预设自己的
function protocolOfUrl(p, url) {
  const alt = ((p && p.altUrls) || []).find(a => sameUrl(a.url, url));
  return (alt && alt.protocol) || (p && p.protocol) || "openai";
}

// 接入点：默认地址 + 不带协议声明的可选地址（走 Claude 协议的那些合进「高级选项」里的协议分段）
function endpointsOf(p) {
  if (!p || !Array.isArray(p.altUrls) || !p.altUrls.length) return [];
  return [{ label: EP_DEFAULT[p.id] || "默认", url: p.baseUrl }, ...p.altUrls.filter(a => !a.protocol).map(a => ({ label: a.label, url: a.url }))];
}

// 同一接入点换协议时对应的地址（MiMo 选「Claude」→ 同一接入点 altUrls 里 protocol 为 anthropic 的那条）
function urlForProtocol(p, proto, curUrl) {
  if (!p || !Array.isArray(p.altUrls) || !p.altUrls.length) return curUrl;
  const host = hostOf(curUrl);
  const alt = p.altUrls.find(a => hostOf(a.url) === host && (proto === "anthropic" ? a.protocol === "anthropic" : !a.protocol));
  if (alt) return alt.url;
  if (proto === "anthropic") {
    const any = p.altUrls.find(a => a.protocol === "anthropic");
    if (any) return any.url;
  }
  return p.baseUrl || "";
}

// 根据已有配置或预设生成一份全新草稿（更换 Key 和直接进「更换模型」都走这里，不留旧值）
function draftFrom(existing, p) {
  const url = existing ? (existing.baseUrl || (p && p.baseUrl) || "") : ((p && p.baseUrl) || "");
  return {
    url,
    key: "",
    protocol: existing ? (existing.protocol || "openai") : (p && p.id === "custom" ? "openai" : protocolOfUrl(p, url)),
    auth: existing ? (existing.auth || "") : "",
    echo: existing ? (existing.echo || "auto") : ((p && p.echo) || "auto"),
  };
}

let openSeq = 0; // 每次打开递增：关掉、换服务商、重新点「连接」以后，前一次请求回来的一律作废

/**
 * 打开连接弹窗。
 *   api           ctx.api（绑在调用页面上的请求函数）
 *   settings      GET /api/ai/settings 的结果（取 presets 与 profiles）
 *   id            不给从「选服务商」开始；给了就是更换这一家
 *   step          "key" 更换这一家的 Key 和地址；"model" 更换模型
 *   onChange(view) 每次 PUT 保存成功时调用（弹窗已关也会调，用于同步外层列表）
 *   onDone(view)   保存并启用成功以后调用，view 是后端返回的设置视图；取消不调用
 */
export function openAiConnect({ api, settings, id = "", step = "", onChange = null, onDone = null } = {}) {
  const myOpen = ++openSeq;
  let presets = Array.isArray(settings && settings.presets) ? settings.presets : [];
  let profiles = Array.isArray(settings && settings.profiles) ? settings.profiles : [];
  // 平台隐藏了某个预设时仍能继续操作，不因找不到预设报错
  const presetOf = pid => (pid ? (presets.find(p => p.id === pid) || { id: pid, name: pid }) : null);
  const profileOf = pid => profiles.find(p => p.id === pid) || null;

  // 这一次要连的这一家：更换时是已有的 profile；新建时存完以后 profileId 才有值（重试不能再建一份）
  let profile = id ? profileOf(id) : null;
  let preset = profile ? presetOf(profile.preset) : null;
  let profileId = profile ? profile.id : "";
  let rev = (profile && profile.rev) || "";
  let lastUrl = (profile && profile.baseUrl) || ""; // 最近一次存上的地址，换网站的判断以它为准

  // 从 ⋯ 菜单来改一家没在用的，改完不替换正在用的那一家；从「连接服务商」来的，连上就启用
  const activeId = (settings && settings.active) || "";
  let activeNow = activeId; // 最近一次读到的使用中那一家
  let useAfter = !profile || !activeId || activeId === profile.id;
  let directModel = step === "model" && !!profile; // 打开方式就是「更换模型」：直接到选模型那一步
  let cameFromKey = false; // 选模型这步是不是从填 Key 那步走过来的
  let canBackToPick = false; // 填 Key 那一步返回时能否回到选服务商

  const draft = { url: "", key: "", protocol: "openai", auth: "", echo: "auto" };
  let models = [];
  let modelsSource = "live";
  let modelsMsg = "";
  let stepNow = "pick";
  let reqSeq = 0;
  let busy = false;
  let testAbort = null; // 测试请求在途时是它的 AbortController，其余时候是 null
  let markTesting = markGo; // 写出正在测试哪个模型：选模型一步写在点选的那一行，没有列表可写时写在主键上
  let vscroll = null;
  let stepSegs = [];
  let stepFields = [];
  let searchField = null;
  let manualField = null;
  let keyFocusEl = null;
  let keySubmit = null;
  let keyValid = null;
  let errRaw = "";

  const alive = () => myOpen === openSeq && !dlgApi.closed;
  const isCustom = () => !!preset && preset.id === "custom";
  const shortName = () => (preset ? (SHORT[preset.id] || preset.name) : "");
  const notifyChange = view => { if (view && typeof onChange === "function") onChange(view); };
  // 内置服务商清空接口地址时按预设默认地址算，取模型、换网站判断与保存保持一致
  const effectiveUrl = () => {
    const u = draft.url.trim();
    return u || (!isCustom() && preset ? (preset.baseUrl || "") : "");
  };
  const setDraft = (existing, p) => { Object.assign(draft, draftFrom(existing, p)); };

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
  const { promise: dlgPromise, api: dlgApi } = openModal({
    title: "",
    width: 440,
    headAction: closeBtn,
    extra: h("div"), // 占位：openModal 在 extra 空着时会把容器从 DOM 拿掉，内容区要留着逐步骤换
    buttons: [{ key: "go", label: "连接", tone: "primary", onClick: () => { onGo(); return false; } }],
    onMount: a => { a.dlg.classList.add("aic-dlg"); },
  });
  dlgApi.acts.replaceChildren(goBtn);
  goBtn.addEventListener("click", () => { if (!busy) onGo(); });

  function clearStepControls() {
    for (const s of stepSegs) s.destroy();
    stepSegs = [];
    for (const f of stepFields) f.destroy();
    stepFields = [];
  }

  dlgPromise.then(() => {
    if (vscroll) { vscroll.destroy(); vscroll = null; }
    clearStepControls();
    draft.key = "";
  });

  function trackSeg(seg) { stepSegs.push(seg); return seg; }
  function trackField(f) { stepFields.push(f); return f; }

  function focusCurrent() {
    if (dlgApi.closed || dlgApi.extra.inert) return;
    if (stepNow === "key") {
      if (keyFocusEl) keyFocusEl.focus();
      else dlgApi.dlg.focus({ preventScroll: true });
    } else if (stepNow === "model") {
      if (manualField) manualField.focus();
      else if (searchField) searchField.focus();
      else {
        const hit = dlgApi.extra.querySelector(".aic-r-mono.on, .aic-r-mono");
        if (hit) hit.focus({ preventScroll: true });
        else dlgApi.dlg.focus({ preventScroll: true });
      }
    } else {
      const first = dlgApi.extra.querySelector(".aic-r");
      if (first) first.focus({ preventScroll: true });
      else dlgApi.dlg.focus({ preventScroll: true });
    }
  }

  function setBusy(on) {
    busy = !!on;
    dlgApi.setBusy(busy);
    // 请求期间锁住内容区与返回键，防止在途修改或重复点选；关闭键留在头部外侧照常可用。测试那一段返回键另外放开，见 testSaved
    dlgApi.extra.inert = busy;
    backBtn.disabled = busy;
    goBtn.disabled = busy;
    const lbl = goBtn.querySelector(".k-btn-lbl");
    if (lbl) lbl.textContent = busy ? "正在连接…" : (stepNow === "model" && !models.length ? "完成" : "连接");
    if (!busy) focusCurrent();
  }

  // 主键换成转圈的「正在测试 <模型>…」。测完由 setBusy(false) 换回原来的字
  function markGo(modelId) {
    goBtn.querySelector(".k-btn-lbl").replaceChildren(
      iconEl("spinner", "k-spin"),
      h("span", { class: "aic-go-tx", text: `正在测试 ${modelId}…` }),
    );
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

  // saved：配置已经存下、没有连上的那个模型名。给了就多写一行存没存、用没用，并给「重试」
  function errBlock({ text, raw, saved = "" }) {
    errRaw = raw || text || "";
    const msg = h("span", { class: "aic-err-tx", text: text || "连接失败" });
    const copy = h("button", {
      type: "button", class: "k-btn k-btn-sm aic-err-copy" + (saved ? "" : " k-btn-ghost"), text: "复制报错信息",
      onclick: () => { errDetail(errRaw); },
    });
    if (!saved) return h("div", { class: "aic-err", role: "alert" }, iconEl("warn"), msg, copy);
    msg.append(h("span", { class: "aic-err-st", text: activeNow === profileId ? "配置已保存，仍在使用中" : "配置已保存，尚未启用" }));
    const retry = h("button", { type: "button", class: "k-btn k-btn-sm aic-err-retry", onclick: () => retryTest(saved) },
      iconEl("refresh"), "重试");
    return h("div", { class: "aic-err aic-err-saved", role: "alert" }, iconEl("warn"), msg,
      h("div", { class: "aic-err-acts" }, retry, copy));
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
  function renderPick({ error = null } = {}) {
    clearStepControls();
    stepNow = "pick";
    searchField = manualField = keyFocusEl = null;
    setGo(false);
    setHead([h("span", { class: "aic-title-tx", text: "连接服务商" })]);
    const rows = presets.map(p => {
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
    const list = h("div", { class: "aic-list" }, rows);
    setBody(error ? h("div", { class: "aic-form" }, list, errBlock(error)) : list);
    focusCurrent();
  }

  // =========================================================================
  // 第二步：填 API Key（拆为地址和协议、Key、接入点、高级选项、提交校验）
  // =========================================================================
  function openKey(existing, p, { fromPick = false, error = null } = {}) {
    profile = existing || null;
    preset = p;
    profileId = existing ? existing.id : "";
    rev = (existing && existing.rev) || "";
    lastUrl = (existing && existing.baseUrl) || "";
    directModel = false;
    cameFromKey = true;
    canBackToPick = !!fromPick;
    setDraft(existing, p);
    renderKey({ error });
  }

  function makeUrlField(onChanged) {
    const f = trackField(createField({
      label: "接口地址", value: draft.url, placeholder: "https://", mono: true, ariaLabel: "接口地址",
      onInput: v => { draft.url = v; onChanged(); }, onEnter: () => onGo(),
    }));
    f.input.setAttribute("aria-label", "接口地址"); // createField 有可见标签时不设 aria-label，这里补上读屏名称
    return f;
  }

  function makeProtoSeg(p, refs) {
    return trackSeg(createSeg({
      options: PROTOS, value: draft.protocol, label: "协议",
      onChange: v => {
        draft.protocol = v;
        draft.url = urlForProtocol(p, v, draft.url);
        if (refs.urlField) refs.urlField.setValue(draft.url);
        refs.syncEp();
      },
    }));
  }

  function buildUrlProto(p, cu, refs) {
    const nodes = [];
    if (cu || p.noKey) {
      refs.urlField = makeUrlField(() => refs.syncEp());
      nodes.push(refs.urlField.el);
    }
    if (cu) {
      refs.protoSeg = makeProtoSeg(p, refs);
      nodes.push(h("div", { class: "aic-f" }, h("div", { class: "aic-lb", text: "协议" }), refs.protoSeg.el));
    }
    return nodes;
  }

  function buildKeyInput(p, cu, onKeyInput) {
    if (p.noKey) return null;
    const ph = profile && profile.keyBroken ? "旧 Key 无法解密，请重新填写"
      : profile && profile.keySet ? "已设置（留空不修改）"
      : cu ? "选填" : "粘贴 API Key";
    const f = trackField(createField({
      label: "API Key", type: "password", value: draft.key, placeholder: ph, ariaLabel: "API Key",
      onInput: v => { draft.key = v; onKeyInput(v); }, onEnter: () => onGo(),
    }));
    f.input.setAttribute("aria-label", "API Key");
    const lb = f.el.querySelector(".k-field-lb");
    if (lb) {
      lb.append(h("span", { class: "aic-lb-act", "data-tip": keyTip(), html: icon("lock") }));
      if (KEY_URL[p.id]) {
        lb.append(h("a", { class: "aic-lb-link", href: KEY_URL[p.id], target: "_blank", rel: "noreferrer" },
          h("span", { text: "获取 API Key" }), iconEl("share")));
      }
    }
    return f;
  }

  function buildEndpoints(p, eps, refs) {
    if (!eps.length) return { node: null, autoEp: () => {} };
    const epBox = h("div", { class: "aic-ep" });
    const paintEp = () => {
      const curUrl = effectiveUrl();
      epBox.replaceChildren(...eps.map(e => h("button", {
        type: "button",
        class: sameUrl(e.url, curUrl) ? "on" : "",
        text: e.label,
        onclick: () => {
          draft.url = e.url;
          draft.protocol = protocolOfUrl(p, e.url);
          if (refs.urlField) refs.urlField.setValue(draft.url);
          if (refs.protoSeg) refs.protoSeg.setValue(draft.protocol, { silent: true });
          paintEp();
        },
      })));
    };
    refs.syncEp = paintEp;
    paintEp();
    const autoEp = v => {
      const hints = Array.isArray(p.keyHints) ? p.keyHints : [];
      const hint = hints.find(x => (x.prefixes || []).some(px => v.trim().startsWith(px)));
      if (!hint) return;
      const hosts = (hint.urls || hint.hosts || []).map(u => hostOf(u));
      if (!hosts.length || hosts.includes(hostOf(effectiveUrl()))) return;
      const ep = eps.find(e => hosts.includes(hostOf(e.url)));
      if (!ep) return;
      draft.url = ep.url;
      draft.protocol = protocolOfUrl(p, ep.url);
      if (refs.urlField) refs.urlField.setValue(draft.url);
      if (refs.protoSeg) refs.protoSeg.setValue(draft.protocol, { silent: true });
      paintEp();
    };
    return { node: h("div", { class: "aic-f" }, h("div", { class: "aic-lb", text: "接入点" }), epBox), autoEp };
  }

  function buildAdvanced(p, cu, two, refs) {
    const advBody = h("div", { class: "aic-av", hidden: true });
    if (!cu && !p.noKey) {
      if (!refs.urlField) refs.urlField = makeUrlField(() => refs.syncEp());
      advBody.append(refs.urlField.el);
      if (two) {
        refs.protoSeg = makeProtoSeg(p, refs);
        advBody.append(h("div", { class: "aic-f" }, h("div", { class: "aic-lb", text: "协议" }), refs.protoSeg.el));
      }
    } else if (cu) {
      const authSeg = trackSeg(createSeg({ options: AUTHS, value: draft.auth, label: "鉴权", onChange: v => { draft.auth = v; } }));
      const echoSeg = trackSeg(createSeg({ options: ECHOS, value: draft.echo, label: "思考回传", onChange: v => { draft.echo = v; } }));
      advBody.append(
        h("div", { class: "aic-f" }, h("div", { class: "aic-lb", text: "鉴权" }), authSeg.el),
        h("div", { class: "aic-f" }, h("div", { class: "aic-lb", text: "思考回传" }), echoSeg.el),
      );
    }
    if (!advBody.childNodes.length) return [];
    const advBtn = h("button", {
      type: "button", class: "aic-adv", "aria-expanded": "false",
      onclick: () => {
        const open = advBody.hidden;
        advBody.hidden = !open;
        advBtn.setAttribute("aria-expanded", String(open));
      },
    }, iconEl("chevronRight"), h("span", { text: "高级选项" }));
    return [advBtn, advBody];
  }

  // 填 Key 一步的检查，不通过就地标出来、返回 null
  function validateKeyForm(p, cu, refs) {
    const url = effectiveUrl();
    if (cu && !url) {
      refs.urlField.setError("请填写接口地址");
      shake(refs.urlField.box);
      refs.urlField.focus();
      return null;
    }
    const bad = url ? badUrl(url) : "";
    if (bad) {
      const av = refs.urlField.el.closest(".aic-av");
      if (av && av.hidden) {
        av.hidden = false;
        const btn = av.previousElementSibling;
        if (btn) btn.setAttribute("aria-expanded", "true");
      }
      refs.urlField.setError(bad);
      shake(refs.urlField.box);
      refs.urlField.focus();
      return null;
    }
    if (refs.urlField) refs.urlField.setError("");
    const typedKey = draft.key.trim();
    if (!p.noKey) {
      // 自定义接口新建允许留空 Key；内置服务商新建必填
      if (!cu && !profileId && !typedKey) {
        refs.keyField.setError("请填写 API Key");
        shake(refs.keyField.box);
        refs.keyField.focus();
        return null;
      }
      // 换了网站又没填新 Key：内置服务商或原来存有 Key 的自定义接口必须重填，避免把旧 Key 清空后静默失效
      const ref = lastUrl || (profile && profile.baseUrl) || "";
      const hasOldKey = !!(profile && (profile.keySet || profile.keyBroken));
      if (profileId && !typedKey && siteOf(url) && ref && siteOf(url) !== siteOf(ref) && (!cu || hasOldKey)) {
        refs.keyField.setError("接口地址已更换，请填写新的 API Key");
        shake(refs.keyField.box);
        refs.keyField.focus();
        return null;
      }
      refs.keyField.setError("");
    }
    return { url, typedKey };
  }

  async function submitKeyForm(p, cu, refs) {
    const valid = validateKeyForm(p, cu, refs);
    if (!valid) return;
    const seq = ++reqSeq;
    setBusy(true);
    try {
      const body = { baseUrl: valid.url };
      if (profileId) body.id = profileId; else body.preset = p.id;
      if (valid.typedKey) body.key = valid.typedKey;
      if (cu) { body.protocol = draft.protocol; body.auth = draft.auth; body.echo = draft.echo; }
      const res = await api.post("/api/ai/models", body);
      if (!alive() || seq !== reqSeq) return;
      models = normalizeModels(res && res.models);
      modelsSource = (res && res.source) || "live";
      modelsMsg = (res && res.warning) || "";
      renderModel();
    } catch (e) {
      if (!alive() || seq !== reqSeq || isLeft(e)) return;
      renderKey({ error: { text: errTextOf(e), raw: errRawOf(e) } });
    } finally {
      if (alive() && seq === reqSeq) setBusy(false);
    }
  }

  // testing：点了「重试」，报错收起，左上角给出返回键用来取消
  function renderKey({ error = null, testing = false } = {}) {
    clearStepControls();
    stepNow = "key";
    markTesting = markGo;
    searchField = null;
    manualField = null;
    const p = preset;
    const cu = isCustom();
    const eps = cu ? [] : endpointsOf(p);
    const two = !cu && (p.altUrls || []).some(a => a.protocol);
    setGo(true, "连接");
    setHead([
      providerLogo(p.id, "s"),
      h("span", { class: "aic-title-tx", text: `连接 ${cu ? "自定义接口" : shortName()}` }),
    ], { back: canBackToPick || testing });

    const refs = { urlField: null, keyField: null, protoSeg: null, syncEp: () => {} };
    const nodes = [...buildUrlProto(p, cu, refs)];
    const { node: epNode, autoEp } = buildEndpoints(p, eps, refs);
    refs.keyField = buildKeyInput(p, cu, autoEp);
    if (refs.keyField) nodes.push(refs.keyField.el);
    if (epNode) nodes.push(epNode);
    nodes.push(...buildAdvanced(p, cu, two, refs));
    if (error) nodes.push(errBlock(error));

    keyFocusEl = (cu && !draft.url && refs.urlField) || refs.keyField || refs.urlField;
    keySubmit = () => submitKeyForm(p, cu, refs);
    keyValid = () => !!validateKeyForm(p, cu, refs);
    setBody(h("div", { class: "aic-form" }, nodes));
    if (!testing) focusCurrent();
  }

  // =========================================================================
  // 第三步：选模型
  // =========================================================================
  function renderModel({ error = null } = {}) {
    clearStepControls();
    stepNow = "model";
    keyFocusEl = null;
    const cur = profile ? profile.model || "" : "";
    setHead([
      providerLogo(preset.id, "s"),
      h("span", { class: "aic-title-tx", text: directModel ? "更换模型" : "已连接，选择模型" }),
    ], { back: cameFromKey && !directModel });
    setGo(!models.length, models.length ? undefined : "完成");

    const built = buildModelStep({
      models,
      source: modelsSource,
      curModel: cur,
      preset,
      msg: modelsMsg,
      errNode: error ? errBlock(error) : null,
      onPick: m => finish(m),
      onManualEnter: () => onGo(),
      onPaint: () => { if (vscroll) vscroll.paint(); },
    });
    searchField = built.searchField ? trackField(built.searchField) : null;
    manualField = built.manualField ? trackField(built.manualField) : null;
    markTesting = built.markTesting || markGo;
    setBody(built.contentEl);
    focusCurrent();
  }

  // =========================================================================
  // 存 → 测 → 启用（含更换模型失败回滚与 409 重读重置）
  // =========================================================================
  // 测试刚存下的这一家。只有这一段能用返回键取消：保存途中取消的话还不知道新建出来的 id，再试会多建一份
  async function testSaved() {
    const ac = testAbort = new AbortController();
    backBtn.disabled = false;
    try {
      return await api.post("/api/ai/test", { id: profileId }, { signal: ac.signal });
    } finally {
      if (testAbort === ac) { testAbort = null; backBtn.disabled = busy; }
    }
  }

  function cancelTest() {
    const ac = testAbort;
    testAbort = null;
    reqSeq++; // finish 里等着的那一次作废，不再报错
    ac.abort(); // 后端随连接断开停止请求服务商
    renderKey();
    setBusy(false);
  }

  // 已经存下、测试或启用没有成功：回到填 Key 一步，写明存没存、用没用，给「重试」
  function renderSaved(error, modelId) {
    cameFromKey = true;
    renderKey({ error: { ...error, saved: modelId } });
  }

  // 「重试」：照表单里现在填的再存、再测同一个模型，不用重新取列表。改的还是刚才存下的那一份
  function retryTest(modelId) {
    if (busy || !keyValid()) return;
    renderKey({ testing: true });
    finish(modelId);
  }

  async function rollbackModel(prevModel) {
    if (!profileId) return;
    try {
      const rbBody = { id: profileId, model: prevModel };
      if (rev) rbBody.rev = rev;
      const rbView = await api.put("/api/ai/profiles", rbBody);
      notifyChange(rbView);
      if (!alive()) return;
      absorbView(rbView);
      profile = profileOf(profileId) || profile;
      rev = (profile && profile.rev) || rev;
      lastUrl = (profile && profile.baseUrl) || lastUrl;
      if (profile) setDraft(profile, preset);
    } catch { /* 改回也失败时不再另外报错，保留最初的测试失败提示 */ }
  }

  async function handleConflict(e, seq) {
    const errObj = { text: errTextOf(e), raw: errRawOf(e) };
    const fresh = await reloadSettings(seq);
    if (!alive() || seq !== reqSeq) return;
    if (!fresh) {
      if (stepNow === "model") renderModel({ error: errObj });
      else renderKey({ error: errObj });
      return;
    }
    if (profileId) {
      const latest = profileOf(profileId);
      if (!latest) {
        profile = preset = null;
        profileId = rev = lastUrl = "";
        directModel = cameFromKey = canBackToPick = false;
        useAfter = true;
        renderPick({ error: errObj });
        return;
      }
      if (directModel) {
        profile = latest;
        preset = presetOf(latest.preset);
        rev = latest.rev || "";
        lastUrl = latest.baseUrl || "";
        setDraft(latest, preset);
        renderModel({ error: errObj });
        return;
      }
      openKey(latest, presetOf(latest.preset), { fromPick: canBackToPick, error: errObj });
      return;
    }
    const existing = preset && preset.id !== "custom" ? profiles.find(x => x.preset === preset.id) : null;
    if (existing) { openKey(existing, presetOf(existing.preset), { fromPick: canBackToPick, error: errObj }); return; }
    if (stepNow === "model") renderModel({ error: errObj });
    else renderKey({ error: errObj });
  }

  async function finish(modelId) {
    if (busy) return;
    const seq = ++reqSeq;
    const prevModel = (profile && profile.model) || "";
    const url = effectiveUrl();
    let putDone = false;
    setBusy(true);
    markTesting(modelId);
    try {
      const body = { model: modelId };
      if (profileId) { body.id = profileId; if (rev) body.rev = rev; }
      else body.preset = preset.id;
      if (!profileId || cameFromKey) {
        body.baseUrl = url;
        if (draft.key.trim()) body.key = draft.key.trim();
        if (isCustom()) { body.protocol = draft.protocol; body.auth = draft.auth; body.echo = draft.echo; }
      }
      const view = await api.put("/api/ai/profiles", body);
      putDone = true;
      notifyChange(view);
      if (!alive() || seq !== reqSeq) return;
      absorbView(view);
      if (!profileId) {
        const list = Array.isArray(view && view.profiles) ? view.profiles : [];
        const hits = list.filter(x => x.preset === preset.id && (preset.id !== "custom" || sameUrl(x.baseUrl, url)));
        const hit = hits[hits.length - 1];
        if (hit) profileId = hit.id;
      }
      profile = profileOf(profileId) || profile;
      rev = (profile && profile.rev) || rev;
      lastUrl = (profile && profile.baseUrl) || lastUrl;
      if (!profileId) throw new Error("保存成功，但返回的设置里找不到这一家");
      const t = await testSaved();
      if (!alive() || seq !== reqSeq) return;
      if (!t || t.ok === false) {
        const testErr = { text: (t && (t.hint || t.error)) || "连接测试失败", raw: (t && (t.error || t.hint)) || "连接测试失败" };
        if (directModel) {
          if (prevModel !== modelId) await rollbackModel(prevModel);
          if (!alive() || seq !== reqSeq) return;
          renderModel({ error: testErr });
        } else {
          renderSaved(testErr, modelId);
        }
        return;
      }
      const view2 = useAfter
        ? await api.post(`/api/ai/profiles/${encodeURIComponent(profileId)}/use`, {})
        : await api.get("/api/ai/settings");
      if (!alive() || seq !== reqSeq) return;
      const cap = t.toolCapability || "";
      dlgApi.close("done");
      if (typeof onDone === "function") onDone(view2 || view);
      // 不支持工具调用（none）仍算连接成功，提示只能提供建议；第二轮失败（single）后端返回 ok: false，不会走到这里
      if (cap === "none") toast("已连接，该模型不支持工具调用，只能提供建议");
    } catch (e) {
      if (!alive() || seq !== reqSeq || isLeft(e)) return;
      if (putDone && directModel && prevModel !== modelId) {
        await rollbackModel(prevModel);
        if (!alive() || seq !== reqSeq) return;
        renderModel({ error: { text: errTextOf(e), raw: errRawOf(e) } });
        return;
      }
      if (e && e.status === 409) { await handleConflict(e, seq); return; }
      const errObj = { text: errTextOf(e), raw: errRawOf(e) };
      if (putDone && profileId && !directModel) renderSaved(errObj, modelId); // 测试或启用的请求本身没有成功
      else if (stepNow === "model") renderModel({ error: errObj });
      else renderKey({ error: errObj });
    } finally {
      if (alive() && seq === reqSeq) setBusy(false);
    }
  }

  async function reloadSettings(seq) {
    try {
      const fresh = await api.get("/api/ai/settings");
      if (!alive() || seq !== reqSeq) return null;
      absorbView(fresh);
      notifyChange(fresh);
      return fresh;
    } catch { return null; }
  }

  function absorbView(view) {
    if (!view || typeof view !== "object") return;
    if (Array.isArray(view.presets) && view.presets.length) presets = view.presets;
    if (Array.isArray(view.profiles)) profiles = view.profiles;
    if (typeof view.active === "string") activeNow = view.active;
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
    if (testAbort) { cancelTest(); return; }
    if (busy) return;
    if (stepNow === "model" && cameFromKey) { renderKey(); return; }
    if (stepNow === "key" && canBackToPick) { renderPick(); return; }
  }

  // ---- 起步 ----
  if (directModel) {
    cameFromKey = false;
    setDraft(profile, preset);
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
        modelsSource = (res && res.source) || "live";
        modelsMsg = (res && res.warning) || "";
        renderModel();
      })
      .catch(e => {
        if (!alive() || seq !== reqSeq || isLeft(e)) return;
        models = [];
        modelsSource = "live";
        modelsMsg = "";
        renderModel({ error: { text: errTextOf(e), raw: errRawOf(e) } });
      })
      .finally(() => { if (alive() && seq === reqSeq) setBusy(false); });
  } else if (profile) {
    openKey(profile, preset, { fromPick: false });
  } else {
    renderPick();
  }

  return { close: () => dlgApi.close() };
}
