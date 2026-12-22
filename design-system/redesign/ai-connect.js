// 连接 AI 服务商（2026-12-22，设置页和 AI 助手共用的一份弹窗）。样式在 ai-connect.css，前缀 aic-。
// 流程照搬 cc-switch 和 opencode（都是 MIT）：选服务商 → 粘贴 API Key → 选模型，三步做完。
//   · 选服务商：opencode 的「连接」列表，一家一行带图标；有前提的（国内连不上、本机运行）写在右边。
//   · 填 Key：cc-switch 的「只需要填这里」，旁边「获取 API Key」直接打开那一家的 Key 页面；地址、协议、鉴权收进「高级选项」。
//     同一家的国内站、海外站、套餐合成一项「接入点」（cc-switch 的做法），粘贴 Key 时按前缀自动选好。
//   · 点「连接」时自动测一次，能不能调用工具在这一步就知道；不对就地报错，不用另外点「测试连接」。
//   · 选模型：opencode 的「选择一个模型开始使用」，点一下就完成；之后在 AI 助手的输入框里随时能换。
// 服务商的地址、可选地址、Key 前缀读 settings-ai.js 的 PRESETS（照 presets.go），图标在 img/providers（取自 opencode）。
// 草图演示：Key 填 bad 开头的看「API Key 无效」。模型的能力和单价取自 LiteLLM 2026-12-22 的数据，查不到的写「未知」；本机模型是示例。
(() => {
  const esc = s => String(s).replace(/[&<>"]/g, c => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" })[c]);
  const M = (id, tools, img, price) => ({ id, tools, img, price });
  const MODELS = {
    deepseek: [M("deepseek-v4-flash", 1, 1, "$0.30 / $1.20"), M("deepseek-v4-pro", 1, 0, "$1.32 / $3.96")],
    qwen: [M("qwen-plus", 1, null, "")],
    mimo: [M("mimo-v2.6-pro", 1, 1, "$0.44 / $0.87"), M("mimo-v2.6-flash", 1, 1, "$0.14 / $0.28"), M("mimo-v2.6-pro-ultraspeed", null, null, "")],
    claude: [M("claude-opus-5-6", 1, 1, "$4.00 / $20.00"), M("claude-sonnet-5-6", 1, 1, "$2.00 / $10.00"), M("claude-haiku-5-5", 1, 1, "$0.10 / $0.50"), M("claude-fable-5-2", 1, 1, "$8.00 / $40.00")],
    ollama: [M("qwen3:8b", null, null, "本机"), M("gemma3:4b", 0, null, "本机")],
  };
  // 获取 Key 的页面：取自 cc-switch 的预设，去掉了推广参数，做之前逐个点开核对
  const KEYURL = { deepseek: "https://platform.deepseek.com/api_keys", qwen: "https://bailian.console.aliyun.com/#/api-key", kimi: "https://platform.kimi.com/console/api-keys", zhipu: "https://open.bigmodel.cn",
    mimo: "https://platform.xiaomimimo.com/#/console/api-keys", openai: "https://platform.openai.com/api-keys", claude: "https://platform.claude.com/settings/keys" };
  const NOTE = { openai: "国内通常无法直连", claude: "国内通常无法直连", ollama: "本机运行，无需 Key", custom: "OpenAI 兼容或 Claude 协议" };
  const SHORT = { qwen: "通义千问", kimi: "Kimi", ollama: "Ollama" };
  const PROV = window.SAI_PRESETS.map(p => ({ ...p, short: SHORT[p.id] || p.name, note1: NOTE[p.id] || "", key: KEYURL[p.id], models: MODELS[p.id] || [] }));
  const prov = id => PROV.find(p => p.id === id);
  const logo = (id, cls = "") => id === "custom" ? `<span class="aic-lg ${cls}"><i data-ic="pencil"></i></span>` : `<span class="aic-lg ${cls}"><span class="im" style="--u:url(img/providers/${id}.svg)"></span></span>`;
  const abil = m => (m.tools === null ? `<em>能力未知</em>` : (m.tools ? `<i data-ic="server" title="可管理服务器"></i>` : `<em class="w">只能提供建议</em>`)) + (m.img ? `<i data-ic="image" title="可查看图片"></i>` : "");
  const modelRow = (m, on) => `<button type="button" class="aic-r mono${on ? " on" : ""}" data-model="${esc(m.id)}"><span class="nm">${esc(m.id)}</span><span class="ab">${abil(m)}</span><span class="pr" title="每百万 token，输入 / 输出">${m.price || "单价未知"}</span></button>`;

  // 已经连接的几家（草图的示例）：同时能存几家、点一下切换，是从 cc-switch 搬来的；程序现在只存得下一家
  const S = { list: [{ id: "deepseek", model: "deepseek-v4-flash", cost: "¥0.42" }, { id: "claude", model: "claude-opus-5-6" }, { id: "ollama", model: "gemma3:4b", advice: true }], active: "deepseek" };
  const subs = new Set(), changed = () => subs.forEach(f => f());

  let mk = null;
  function close() { if (!mk) return; const m = mk; mk = null; m.classList.remove("enter"); m.classList.add("leave"); setTimeout(() => m.remove(), 140); }
  // open({ id, step }) 不给 id 从选服务商开始；step: "key" 换 Key，"model" 换模型
  function open(o = {}) {
    close(); const m = mk = Object.assign(document.createElement("div"), { className: "aic-mask enter" });
    m.innerHTML = `<div class="aic" role="dialog" aria-modal="true"><div class="aic-h"></div><div class="aic-b"></div></div>`; document.body.appendChild(m);
    const h = m.querySelector(".aic-h"), b = m.querySelector(".aic-b"), $ = s => m.querySelector(s);
    const head = (t, back) => { h.innerHTML = (back ? `<button type="button" class="aic-ib" data-back aria-label="返回" title="返回"><i data-ic="arrowLeft"></i></button>` : "") + `<h3>${t}</h3><button type="button" class="aic-ib" data-x aria-label="关闭" title="关闭"><i data-ic="x"></i></button>`; };
    const show = html => { b.innerHTML = html; KIT.hydrate(m); [...b.children].forEach((x, i) => x.animate([{ opacity: 0, transform: "translateX(5px)" }, { opacity: 1, transform: "none" }], { duration: 220, delay: i * 22, easing: "cubic-bezier(.2,.7,.2,1)", fill: "backwards" })); };

    function pick() {
      head("连接服务商"); const has = new Set(S.list.map(x => x.id));
      show(`<div class="aic-l">${PROV.map(p => `<button type="button" class="aic-r" data-prov="${p.id}">${logo(p.id)}<span class="nm">${esc(p.id === "custom" ? "自定义接口" : p.name)}</span><span class="nt">${has.has(p.id) ? `<i data-ic="check"></i>已连接` : p.note1}</span></button>`).join("")}</div>`);
    }
    function key(id, only) {
      const p = prov(id), cu = id === "custom", eps = p.alts ? [{ l: { qwen: "北京", kimi: "国内站", mimo: "按量付费" }[id] || "默认", u: p.url }, ...p.alts.filter(x => !x.p)] : null, two = p.alts?.some(x => x.p); let url = p.url; // two：走 Claude 协议的那几个地址不单列，合进「高级选项」里的协议
      head(`${logo(id, "s")}连接 ${esc(cu ? "自定义接口" : p.short)}`, !only);
      const adv = `<button type="button" class="aic-adv" data-adv aria-expanded="false"><i data-ic="chevronRight"></i>高级选项</button><div class="aic-av" hidden>`
        + (cu ? "" : `<div class="aic-f"><div class="lb">接口地址</div><label class="aic-in mono"><input data-u value="${esc(url)}" spellcheck="false"></label></div>`)
        + (two ? `<div class="aic-f"><div class="lb">协议</div>${seg("proto", ["OpenAI 兼容", "Claude"])}</div>` : "") + (cu ? `<div class="aic-f"><div class="lb">鉴权</div>${seg("auth", ["默认", "仅 Bearer", "仅 api-key", "同时发送"])}</div><div class="aic-f"><div class="lb">思考回传</div>${seg("echo", ["自动", "总是回传", "不回传"])}</div>` : "") + `</div>`;
      show((cu ? `<div class="aic-f"><div class="lb">接口地址</div><label class="aic-in mono"><input data-u placeholder="https://" spellcheck="false"></label></div><div class="aic-f"><div class="lb">协议</div>${seg("proto", ["OpenAI 兼容", "Claude"])}</div>` : "")
        + (p.noKey ? "" : `<div class="aic-f"><div class="lb">API Key${p.key ? `<a href="${p.key}" target="_blank" rel="noreferrer">获取 API Key<i data-ic="share"></i></a>` : ""}</div><label class="aic-in"><input data-k type="password" autocomplete="off" placeholder="粘贴 API Key"></label><div class="er" hidden></div></div>`)
        + (eps ? `<div class="aic-f"><div class="lb">接入点</div><div class="aic-ep">${eps.map((e, i) => `<button type="button" class="${i ? "" : "on"}" data-ep="${esc(e.u)}">${esc(e.l)}</button>`).join("")}</div></div>` : "")
        + (p.noKey ? `<div class="aic-f"><div class="lb">接口地址</div><label class="aic-in mono"><input data-u value="${esc(url)}" spellcheck="false"></label></div>` : adv)
        + `<div class="aic-ft"><button type="button" class="aic-go" data-go>连接</button></div>`);
      const ki = $("[data-k]"), go = $("[data-go]"), er = $(".er"); (ki || $("[data-u]")).focus();
      const setEp = u => { url = u; m.querySelectorAll("[data-ep]").forEach(x => x.classList.toggle("on", x.dataset.ep === u)); const ui = $("[data-u]"); if (ui) ui.value = u; };
      ki?.addEventListener("input", () => { er.hidden = true; ki.parentElement.classList.remove("bad");
        const hint = p.hints?.find(x => x.px.some(y => ki.value.trim().startsWith(y))); if (hint && !hint.hosts.includes(new URL(url).host)) { const e = eps.find(x => hint.hosts.includes(new URL(x.u).host)); if (e) setEp(e.u); } });
      b.onclick = e => { const t = e.target.closest("button"); if (!t) return;
        if (t.dataset.ep) setEp(t.dataset.ep);
        else if (t.closest(".aic-sg")) t.parentElement.querySelectorAll("button").forEach(x => x.classList.toggle("on", x === t));
        else if ("adv" in t.dataset) { const a = $(".aic-av"); a.hidden = !a.hidden; t.setAttribute("aria-expanded", !a.hidden); }
        else if ("go" in t.dataset && !go.disabled) {
          const bad = (el, s) => { el.classList.add("bad"); if (s) { er.textContent = s; er.hidden = false; } KIT.shake(el); el.querySelector("input").focus(); };
          if (ki && !ki.value.trim()) return bad(ki.parentElement); if (cu && !$("[data-u]").value.trim()) return bad($("[data-u]").parentElement);
          go.disabled = true; go.innerHTML = KIT.icon("spinner", "aic-spin") + "正在连接";
          setTimeout(() => { if (mk !== m) return; go.disabled = false; go.textContent = "连接"; if (ki?.value.startsWith("bad")) return bad(ki.parentElement, "API Key 无效，请检查后重新粘贴"); if (only) { close(); changed(); } else model(id); }, 900);
        } };
      b.onkeydown = e => { if (e.key === "Enter" && e.target.matches("input")) { e.preventDefault(); go.click(); } };
    }
    function model(id, only) {
      const p = prov(id), cur = S.list.find(x => x.id === id)?.model; head(`${logo(id, "s")}${only ? esc(p.short) + " 的模型" : "已连接，选择一个模型"}`); b.onkeydown = null;
      show(p.models.length ? `<div class="aic-l">${p.models.map(x => modelRow(x, only && x.id === cur)).join("")}</div>` : `<div class="aic-f"><div class="lb">未获取到模型列表，请填写模型名</div><label class="aic-in mono"><input data-mn spellcheck="false" placeholder="模型名"></label></div><div class="aic-ft"><button type="button" class="aic-go" data-done>完成</button></div>`);
      const fin = v => { const it = S.list.find(x => x.id === id), mo = p.models.find(x => x.id === v), n = { id, model: v, advice: mo?.tools === 0 }; if (it) Object.assign(it, n); else S.list.push(n); if (!only) S.active = id; close(); changed(); };
      b.onclick = e => { const r = e.target.closest("[data-model]"); if (r) return fin(r.dataset.model); if (e.target.closest("[data-done]")) { const i = $("[data-mn]"); i.value.trim() ? fin(i.value.trim()) : KIT.shake(i.parentElement); } };
    }
    const seg = (k, opts) => `<div class="aic-sg" data-sg="${k}">${opts.map((x, i) => `<button type="button" class="${i ? "" : "on"}">${x}</button>`).join("")}</div>`;
    h.onclick = e => { if (e.target.closest("[data-x]")) close(); else if (e.target.closest("[data-back]")) { pick(); wire(); } };
    const wire = () => { b.onkeydown = null; b.onclick = e => { const r = e.target.closest("[data-prov]"); if (r) key(r.dataset.prov); }; };
    m.addEventListener("pointerdown", e => { if (e.target === m) close(); });
    if (o.step === "model") model(o.id, true); else if (o.id) key(o.id, o.step === "key"); else { pick(); wire(); }
  }
  document.addEventListener("keydown", e => { if (e.key === "Escape" && mk) { e.stopPropagation(); close(); } }, true);
  window.AIC = { PROV, prov, logo, abil, modelRow, S, open, onChange: f => subs.add(f), changed };
})();
