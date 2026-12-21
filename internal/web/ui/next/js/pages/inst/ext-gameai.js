// 服务器详情页 →「扩展 → 游戏内 AI」（B4-23，对应 design-system/redesign/detail-ext.js 游戏内 AI 段）。
// 总开关即时生效（关时「设置」区蒙层 --pane-dim + inert）；触发前缀、别名、四项限流、命令模板、授权名单、
// 高级识别（放宽名字/不看线程/自定义正则）全部进草稿，由底部 savebar 统一保存并登记 ctx.guard。

import { isLeft } from "../../core/api.js";
import { h } from "../../core/dom.js";
import { localOnly } from "../../core/env.js";
import * as router from "../../core/router.js";
import { openModal } from "../../kit/confirm.js";
import { createSavebar, keepEdits, keepListEdits } from "../../kit/savebar.js";
import { attachVScroll } from "../../kit/scroll.js";
import { createSeg } from "../../kit/seg.js";
import { shake } from "../../kit/shake.js";
import { errorState, skeletonRows } from "../../kit/states.js";
import { createStepper } from "../../kit/stepper.js";
import { createSwitch } from "../../kit/switch.js";
import { hideTip, setTip } from "../../kit/tip.js";
import { toast, toastErr } from "../../kit/toast.js";
import { icon } from "../../lib/icons.js";

export const styles = ["pages/inst-ext.css"];

const sameCI = (a, b) => String(a || "").toLowerCase() === String(b || "").toLowerCase();
const hasCI = (arr, n) => arr.some(x => sameCI(x, n));
const fmtTokens = n => {
  const v = Number(n) || 0;
  return v >= 10000 ? `${Math.round(v / 1000) / 10} 万` : v.toLocaleString("en-US");
};
const aliasList = t => String(t || "").split(/[,，、;；\s]+/).map(x => x.trim()).filter(Boolean);

const LIMS = [
  { k: "cooldown", title: "每人冷却", unit: "秒", max: 3600, steps: [0, 3, 5, 8, 10, 15, 20, 30, 60, 120], tip: "同一玩家两次提问的最小间隔（游戏内 AI 与 AI 伙伴共用），默认 8 秒" },
  { k: "perPlayer", title: "每人每天", unit: "次", max: 1e5, steps: [10, 20, 30, 60, 100, 200, 500, 0], tip: "每位玩家每日最多提问次数，0 或不限表示不设上限，默认 60 次" },
  { k: "perServer", title: "全服每天", unit: "次", max: 1e6, steps: [50, 100, 200, 300, 500, 1000, 2000, 0], tip: "本服务器所有玩家每日合计最多提问次数，默认 300 次" },
  { k: "budget", title: "全服每天 token", unit: "万 token", max: 1e11, scale: 1e4, steps: [5e4, 1e5, 2e5, 5e5, 1e6, 2e6, 5e6, 0], tip: "本服务器每日 token 消耗上限（含输入与输出），默认 50 万" },
];

const SAMPLE_LINE = "[20:15:31] [Server thread/INFO] [minecraft/MinecraftServer]: [Not Secure] <Steve> @AI /私 今晚怎么打末影龙";
const PATTERN_EXAMPLE = "^\\[\\d{2}:\\d{2}:\\d{2} INFO\\]: \\[\\w+\\] (?P<name>\\w+): (?P<msg>.*)$";
const FORMAT_NAME = { forge: "Forge / NeoForge", vanilla: "原版 / Fabric / Quilt", paper: "Paper / Purpur", custom: "自定义正则", "": "无法识别" };
const KIND_NAME = {
  ask: "提问", help: "帮助", quota: "额度", unknown: "未知选项", nospace: "选项后缺空格",
  misplaced: "选项位置有误", cooldown: "冷却中", limit: "次数或额度已用完", busy: "队列已满",
  silenced: "刷屏静默", disabled: "AI 未配置", failed: "回复失败",
};

const NAME_OK = /^[A-Za-z0-9_]{1,16}$/;
function checkPlayerName(n) {
  if (!n) return ["请输入玩家名", "请输入玩家名"];
  if ([...n].length > 16) return ["最多 16 个字符", "玩家名最多 16 个字符"];
  if (n.startsWith("@")) return ["不可 @ 开头", "玩家名不可使用 @ 开头"];
  if (/["\\]/.test(n)) return ["含非法字符", "玩家名不可包含 \" 或 \\"];
  if (/[^\x21-\x7e]|[<>]/.test(n)) return ["格式无效", "玩家名仅支持 ASCII 可见字符（不含空格与 < >）"];
  return null;
}

function checkPrefix(v) {
  const s = String(v || "").trim();
  if (!s) return ["不可为空", "触发前缀不可为空"];
  if ([...s].length > 16) return ["最多 16 字", "触发前缀最多 16 个字符"];
  if (/\s/.test(s)) return ["不可含空格", "触发前缀不可包含空格"];
  return null;
}

function checkAlias(aliasStr, prefixStr) {
  const p = String(prefixStr || "").trim();
  if (p && aliasList(aliasStr).some(x => sameCI(x, p))) {
    return ["与前缀重复", `别名「${p}」与触发前缀重复`];
  }
  return null;
}

function checkPattern(v) {
  const s = String(v || "").trim();
  if (!s) return null;
  try {
    new RegExp(s.replace(/\(\?P</g, "(?<"));
  } catch (err) {
    return ["语法有误", "自定义正则语法有误：" + err.message];
  }
  if (!/\(\?P?<name>/.test(s) || !/\(\?P?<msg>/.test(s)) {
    return ["缺少命名分组", "自定义正则需包含 (?P<name>…) 与 (?P<msg>…)"];
  }
  return null;
}

function fmtLogTime(iso) {
  if (!iso) return "";
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return String(iso);
  return `${String(d.getHours()).padStart(2, "0")}:${String(d.getMinutes()).padStart(2, "0")}`;
}

export function mount(ctx, shell) {
  let inst = shell.getInst();
  let loaded = false;
  let view = null;
  let logs = [];
  let seg = "set"; // set | log | test
  let testLine = "";
  let testRes = null;

  // 草稿与基线
  let base = null;
  let draft = null;
  let extraPlayers = []; // 本次会话中按名称新增但尚未保存的玩家

  let root = null;
  let paneEl = null;
  let masterSw = null;
  let segCtl = null;
  let savebar = null;
  const scrolls = [];

  function makeDraftFromSettings(s) {
    const tpls = {};
    for (const t of (view && view.templates) || []) {
      tpls[t.id] = s.templates && t.id in s.templates ? !!s.templates[t.id] : !!t.default;
    }
    return {
      prefix: s.prefix || "@AI",
      alias: Array.isArray(s.aliases) ? s.aliases.join("，") : "",
      cooldown: Number(s.cooldown) || 0,
      perPlayer: Number(s.perPlayer) || 0,
      perServer: Number(s.perServer) || 0,
      budget: Number(s.budget) || 0,
      templates: tpls,
      allowed: Array.isArray(s.allowed) ? [...s.allowed] : [],
      looseNames: !!s.looseNames,
      anyThread: !!s.anyThread,
      pattern: s.pattern || "",
    };
  }

  function flatten(d) {
    if (!d) return {};
    const out = {
      prefix: d.prefix.trim(),
      alias: aliasList(d.alias).join(","),
      cooldown: d.cooldown,
      perPlayer: d.perPlayer,
      perServer: d.perServer,
      budget: d.budget,
      looseNames: !!d.looseNames,
      anyThread: !!d.anyThread,
      pattern: d.pattern.trim(),
    };
    for (const [k, v] of Object.entries(d.templates)) out["tpl:" + k] = !!v;
    for (const n of d.allowed) out["allow:" + n.toLowerCase()] = true;
    return out;
  }

  function dirtyKeys() {
    if (!loaded || !base || !draft) return [];
    const a = flatten(base);
    const b = flatten(draft);
    const all = new Set([...Object.keys(a), ...Object.keys(b)]);
    return [...all].filter(k => a[k] !== b[k]);
  }

  function firstInvalid() {
    if (!draft) return null;
    const e1 = checkPrefix(draft.prefix);
    if (e1) return { key: "prefix", seg: "set", err: e1 };
    const e2 = checkAlias(draft.alias, draft.prefix);
    if (e2) return { key: "alias", seg: "set", err: e2 };
    const e3 = checkPattern(draft.pattern);
    if (e3) return { key: "pattern", seg: "test", err: e3 };
    return null;
  }

  function whyInvalid() {
    const bad = firstInvalid();
    return bad ? bad.err[1] : "";
  }

  function applyOffOverlay() {
    if (!paneEl || !view) return;
    const off = !view.settings.enabled && seg === "set";
    paneEl.classList.toggle("is-off", off);
    setTip(paneEl, off ? "游戏内 AI 未开启，开启后才能修改" : "");
    paneEl.querySelectorAll("button, input, textarea, [tabindex]").forEach(el => {
      el.inert = off;
    });
  }

  const canEditHost = () => {
    if (view && typeof view.canManage === "boolean") return view.canManage;
    if (view && typeof view.local === "boolean") return view.local;
    return typeof shell.canManage === "function" ? shell.canManage() : shell.isLocal();
  };

  function paintDraftIndicators() {
    if (!root) return;
    const dk = new Set(dirtyKeys());
    root.querySelectorAll("[data-dk]").forEach(el => {
      el.classList.toggle("is-mod", dk.has(el.dataset.dk));
    });
    if (savebar) savebar.update();
  }

  function clearScrolls() {
    for (const sc of scrolls.splice(0)) sc.destroy();
  }

  // ---- 三个分段渲染 ----
  function renderSetPane() {
    const s = view.settings;
    const canEdit = canEditHost();

    // 左栏：提问 + 限流和额度
    const prefInp = h("input", {
      type: "text",
      value: draft.prefix,
      maxlength: "16",
      spellcheck: "false",
      autocomplete: "off",
      "aria-label": "触发前缀",
    });
    const prefMsg = h("span", { class: "ex-msg" });
    const prefWrap = h("label", { class: "ex-in", "data-ex-in": "prefix" }, prefInp, prefMsg);
    prefInp.addEventListener("input", () => {
      draft.prefix = prefInp.value;
      prefWrap.classList.remove("is-bad");
      paintDraftIndicators();
    });

    const aliasInp = h("input", {
      type: "text",
      value: draft.alias,
      maxlength: "200",
      placeholder: "如 @小助手",
      spellcheck: "false",
      autocomplete: "off",
      "aria-label": "别名",
    });
    const aliasMsg = h("span", { class: "ex-msg" });
    const aliasWrap = h("label", { class: "ex-in", "data-ex-in": "alias" }, aliasInp, aliasMsg);
    aliasInp.addEventListener("input", () => {
      draft.alias = aliasInp.value;
      aliasWrap.classList.remove("is-bad");
      paintDraftIndicators();
    });

    const aiLabel = view.ai && view.ai.enabled
      ? `${view.ai.provider || "AI"}${view.ai.model ? `（${view.ai.model}）` : ""}`
      : "未配置";
    const providerBtn = h("button", { type: "button", class: "ex-box" },
      h("span", { class: view.ai && view.ai.enabled ? "" : "ex-faint", text: aiLabel }),
      h("span", { html: icon("chevronRight") }).firstElementChild,
    );
    providerBtn.addEventListener("click", () => router.go("/settings/ai"));

    const limNodes = LIMS.map(l => {
      const isCooldown = l.k === "cooldown";
      const scale = l.scale || 1;
      // 步进使用逻辑索引/值：对于 0=不限的项，用 max+1 代表不限档位以便步进增减
      const INF_SENTINEL = l.max + 1;
      const toStepVal = v => (!isCooldown && v === 0 ? INF_SENTINEL : v);
      const fromStepVal = sv => (!isCooldown && sv >= INF_SENTINEL ? 0 : sv);
      const stepList = l.steps.map(v => (!isCooldown && v === 0 ? INF_SENTINEL : v));
      const stp = createStepper({
        value: toStepVal(draft[l.k]),
        steps: stepList,
        min: 0,
        max: isCooldown ? l.max : INF_SENTINEL,
        int: true,
        disabled: !canEdit,
        label: l.title,
        format: sv => {
          const real = fromStepVal(sv);
          if (isCooldown) return `${real} 秒`;
          if (real === 0) return "不限";
          return l.k === "budget" ? fmtTokens(real) : `${real} 次`;
        },
        editText: sv => {
          const real = fromStepVal(sv);
          if (!isCooldown && real === 0) return "不限";
          return String(real / scale);
        },
        parse: raw => {
          const t = String(raw).replace(/\s/g, "");
          if (!isCooldown && /^(不限|无限|0)$/.test(t)) return INF_SENTINEL;
          const m = t.replace(/(万token|token|秒|次)$/i, "").match(/^\d+(?:\.\d+)?$/);
          if (!m) return NaN;
          const num = scale > 1 ? Math.round(Number(m[0]) * scale) : Number(m[0]);
          if (num < 0 || num > l.max) return NaN;
          return !isCooldown && num === 0 ? INF_SENTINEL : num;
        },
        onChange: sv => {
          draft[l.k] = fromStepVal(sv);
          paintDraftIndicators();
        },
      });
      const todayEl = l.k === "perServer" && view.today
        ? h("small", { text: `今日 ${view.today.count || 0} 次` })
        : l.k === "budget" && view.today
          ? h("small", { text: `今日 ${fmtTokens(view.today.tokens || 0)}` })
          : null;
      return h("div", { class: "ex-lim", "data-dk": l.k },
        h("span", { class: "ex-ll" },
          h("b", { "data-tip": l.tip }, h("span", { text: l.title }), h("i", { class: "ex-dot" })),
          todayEl,
        ),
        stp.el,
      );
    });

    const quotaRow = h("div", { class: "ex-lim" },
      h("span", { class: "ex-ll" },
        h("b", { text: "每日总额度", "data-tip": "所有服务器合计的每日游戏内 AI 额度，可在「设置 → AI」修改。" }),
        h("small", { text: "所有服务器合计" }),
      ),
      h("span", {
        class: "ex-val",
        text: `${fmtTokens((view.ai && view.ai.quotaUsed) || 0)} / ${view.ai && view.ai.quotaLimit ? fmtTokens(view.ai.quotaLimit) : "不限"}`,
      }),
      (() => {
        const b = h("button", { type: "button", class: "k-btn-ico", "data-tip": "前往「设置 → AI」", "aria-label": "前往 AI 设置", html: icon("chevronRight") });
        b.addEventListener("click", () => router.go("/settings/ai"));
        return b;
      })(),
    );

    const askForm = h("div", { class: "ex-form" },
      h("div", { class: "ex-hd" }, h("span", { class: "ex-t", text: "提问" })),
      h("div", { class: "ex-pair" },
        h("div", { class: "ex-fld", "data-dk": "prefix" },
          h("span", { class: "ex-lb", "data-tip": "聊天消息以此开头时触发（不区分大小写）" }, h("span", { text: "触发前缀" }), h("i", { class: "ex-dot" })),
          prefWrap,
        ),
        h("div", { class: "ex-fld", "data-dk": "alias" },
          h("span", { class: "ex-lb", "data-tip": "与触发前缀等效，多项以逗号分隔" }, h("span", { text: "别名" }), h("i", { class: "ex-dot" })),
          aliasWrap,
        ),
      ),
      h("div", { class: "ex-fld" },
        h("span", { class: "ex-lb", text: "提问会发给" }),
        providerBtn,
      ),
      h("div", { class: "ex-hd ex-hd2" }, h("span", { class: "ex-t", text: "限流和额度" })),
      ...limNodes,
      quotaRow,
    );
    const askScroll = h("div", { class: "ex-scroll" }, askForm);
    const askCol = h("section", { class: "ex-col" }, askScroll);
    scrolls.push(attachVScroll({ wrap: askScroll, list: askForm }));

    // 中栏：能执行命令的玩家
    const mergedPlayers = [];
    const seenKeys = new Set();
    for (const p of [...(view.players || []), ...extraPlayers]) {
      const k = p.name.toLowerCase();
      if (seenKeys.has(k)) continue;
      seenKeys.add(k);
      mergedPlayers.push(p);
    }
    for (const n of draft.allowed) {
      const k = n.toLowerCase();
      if (!seenKeys.has(k)) {
        seenKeys.add(k);
        mergedPlayers.push({ name: n, online: false, whitelist: false, op: false, seen: false });
      }
    }

    const authCountEl = h("span", { class: "ex-n", text: String(draft.allowed.length || "") });
    const wlSlot = h("div", {});
    const renderWlWarn = () => {
      if (view.whitelistOn || !draft.allowed.length) {
        wlSlot.replaceChildren();
        return;
      }
      const btn = h("button", { type: "button", class: "ex-gbtn", text: "开启白名单" });
      btn.addEventListener("click", () => ctx.run(() => openWhitelistDialog()));
      wlSlot.replaceChildren(h("div", { class: "ex-warn" },
        h("span", { html: icon("warn") }).firstElementChild,
        h("span", { text: "未开启白名单" }),
        btn,
      ));
    };
    renderWlWarn();

    const authList = h("div", { class: "ex-list" });
    const makeAuthRow = p => {
      const sw = createSwitch({
        label: p.name,
        checked: hasCI(draft.allowed, p.name),
        disabled: !canEdit,
        tip: `允许 ${p.name} 让 AI 执行命令`,
        onChange: on => {
          if (on) {
            if (!hasCI(draft.allowed, p.name)) draft.allowed.push(p.name);
          } else {
            draft.allowed = draft.allowed.filter(x => !sameCI(x, p.name));
          }
          authCountEl.textContent = String(draft.allowed.length || "");
          renderWlWarn();
          paintDraftIndicators();
        },
      });
      return h("div", { class: "ex-pr", "data-name": p.name, "data-dk": "allow:" + p.name.toLowerCase() },
        sw.el,
        p.online ? h("i", { class: "ex-dotok", "data-tip": "在线" }) : null,
        p.op ? h("span", { class: "ex-op", "data-tip": "管理员", html: icon("crownOn") }) : null,
        h("span", { class: "ex-sp" }),
        h("span", { class: "ex-tags" },
          !p.whitelist ? h("span", { class: "ex-tag", text: "非白名单" }) : null,
          !p.online && p.seen ? h("span", { class: "ex-tag is-faint", text: "最近来过" }) : null,
        ),
        h("i", { class: "ex-dot" }),
      );
    };
    mergedPlayers.forEach(p => authList.appendChild(makeAuthRow(p)));

    const authScroll = h("div", { class: "ex-scroll" }, authList);
    const authScrollBox = h("div", { class: "ex-scroll-box" + (mergedPlayers.length ? "" : " is-none") },
      authScroll,
      h("div", { class: "ex-none", text: "暂无可授权的玩家" }),
    );
    scrolls.push(attachVScroll({ wrap: authScroll, list: authList }));

    // 底部按名称授权输入框
    const addInp = h("input", {
      type: "text",
      maxlength: "16",
      placeholder: "玩家名，如 Steve",
      spellcheck: "false",
      autocomplete: "off",
      "aria-label": "按名称授权",
    });
    const addMsg = h("span", { class: "ex-msg" });
    const addBtn = h("button", { type: "button", class: "k-btn-ico", "aria-label": "授权", "data-tip": "授权", html: icon("plus") });
    const addBox = h("label", { class: "ex-in" }, addInp, addMsg, addBtn);
    const doAddPlayer = () => {
      const n = addInp.value.trim();
      const err = checkPlayerName(n);
      if (err) {
        addBox.classList.add("is-bad");
        addMsg.textContent = err[0];
        setTip(addMsg, err[1]);
        shake(addBox);
        addInp.focus();
        return;
      }
      addInp.value = "";
      addBox.classList.remove("is-bad");
      if (!hasCI(draft.allowed, n)) {
        draft.allowed.push(n);
        if (!mergedPlayers.some(p => sameCI(p.name, n))) {
          const np = { name: n, online: false, whitelist: false, op: false, seen: false };
          extraPlayers.push(np);
          mergedPlayers.push(np);
          authList.appendChild(makeAuthRow(np));
          authScrollBox.classList.remove("is-none");
        } else {
          // 刷新已有行
          renderPane();
          return;
        }
        authCountEl.textContent = String(draft.allowed.length || "");
        renderWlWarn();
        paintDraftIndicators();
      }
    };
    addInp.addEventListener("input", () => addBox.classList.remove("is-bad"));
    addInp.addEventListener("keydown", e => { if (e.key === "Enter") { e.preventDefault(); doAddPlayer(); } });
    addBtn.addEventListener("click", e => { e.preventDefault(); doAddPlayer(); });

    const authCol = h("section", { class: "ex-col" },
      h("div", { class: "ex-hd" }, h("span", { class: "ex-t", text: "能执行命令的玩家" }), authCountEl),
      wlSlot,
      authScrollBox,
      canEdit ? addBox : null,
    );

    // 右栏：命令模板
    const tpls = view.templates || [];
    const tplCountEl = h("span", { class: "ex-n", text: `${tpls.filter(t => draft.templates[t.id]).length} / ${tpls.length}` });
    const tplList = h("div", { class: "ex-list" });
    for (const t of tpls) {
      const sw = createSwitch({
        ariaLabel: t.title,
        checked: !!draft.templates[t.id],
        disabled: !canEdit,
        tip: `${t.usage}\n限制：${t.limit}`,
        onChange: on => {
          draft.templates[t.id] = on;
          tplCountEl.textContent = `${tpls.filter(x => draft.templates[x.id]).length} / ${tpls.length}`;
          paintDraftIndicators();
        },
      });
      tplList.appendChild(h("div", { class: "ex-tr", "data-dk": "tpl:" + t.id, "data-tpl": t.id },
        sw.el,
        h("div", { class: "ex-tx", "data-tip": `${t.usage}\n限制：${t.limit}` },
          h("b", {}, h("span", { text: t.title }), h("i", { class: "ex-dot" })),
          h("span", { text: t.usage }),
        ),
      ));
    }
    const tplScroll = h("div", { class: "ex-scroll" }, tplList);
    const tplCol = h("section", { class: "ex-col" },
      h("div", { class: "ex-hd" }, h("span", { class: "ex-t", text: "命令模板" }), tplCountEl),
      tplScroll,
    );
    scrolls.push(attachVScroll({ wrap: tplScroll, list: tplList }));

    paneEl.className = "ex-pane is-g3";
    paneEl.replaceChildren(askCol, authCol, tplCol);
    if (!canEdit && s) {
      paneEl.querySelectorAll("button, input, textarea").forEach(el => {
        el.disabled = true;
        if (el.getAttribute("role") === "switch") el.setAttribute("aria-disabled", "true");
      });
    }
    applyOffOverlay();
    paintDraftIndicators();
  }

  function renderLogPane() {
    const recList = h("div", { class: "ex-list" });
    for (const r of logs) {
      const tone = r.kind === "failed" || r.kind === "silenced" ? "is-warn" : r.kind === "ask" ? "is-acc" : "";
      const tok = r.usage ? (Number(r.usage.input) || 0) + (Number(r.usage.output) || 0) : 0;
      const head = h("div", { class: "ex-rh" },
        h("b", { class: "ex-who", text: r.player || "" }),
        h("span", { class: "ex-tag " + tone, text: KIND_NAME[r.kind] || r.kind || "" }),
        ...(r.opts || []).map(o => h("span", { class: "ex-tag is-mono", text: "/" + o })),
        r.exec ? h("span", { class: "ex-tag", text: "可执行命令" }) : null,
        h("span", { class: "ex-sp" }),
        tok ? h("span", { class: "ex-use", text: `消耗 ${fmtTokens(tok)} token` }) : null,
        h("span", { class: "ex-when", text: fmtLogTime(r.t) }),
      );
      const bodyNodes = [head];
      if (r.question) {
        bodyNodes.push(h("p", {}, h("b", { text: "问" }), h("span", { text: r.question })));
      }
      if (r.reply) {
        bodyNodes.push(h("p", {},
          h("b", { text: r.kind === "ask" ? "答" : "回" }),
          h("span", {},
            document.createTextNode(r.reply),
            r.private ? h("em", { text: `（仅私聊 ${r.player || ""}）` }) : null,
          ),
        ));
      }
      for (const c of r.commands || []) {
        bodyNodes.push(h("div", { class: "ex-cmd " + (c.ok ? "is-ok" : "is-bad") },
          h("span", { html: icon(c.ok ? "check" : "x") }).firstElementChild,
          h("code", { text: "/" + (c.run || c.command || "") }),
          !c.ok && c.reason ? h("span", { text: `未执行：${c.reason}` }) : null,
        ));
        if (c.ok && c.output) bodyNodes.push(h("pre", { class: "ex-cout", text: c.output }));
      }
      if (r.err) {
        bodyNodes.push(h("div", { class: "ex-err" },
          h("span", { html: icon("warn") }).firstElementChild,
          h("span", { text: r.err }),
        ));
      }
      recList.appendChild(h("div", { class: "ex-rec" }, ...bodyNodes));
    }

    const logScroll = h("div", { class: "ex-scroll" }, recList);
    const logBox = h("div", { class: "ex-scroll-box" + (logs.length ? "" : " is-none") },
      logScroll,
      h("div", { class: "ex-none", text: "暂无问答记录" }),
    );
    scrolls.push(attachVScroll({ wrap: logScroll, list: recList }));

    const col = h("section", { class: "ex-col" },
      h("div", { class: "ex-hd" },
        h("span", { class: "ex-t", text: "问答与执行记录" }),
        h("span", { class: "ex-n", text: String(logs.length || "") }),
      ),
      logBox,
    );
    paneEl.className = "ex-pane is-one";
    paneEl.replaceChildren(col);
    applyOffOverlay();
  }

  function renderTestPane() {
    const lineInp = h("input", {
      type: "text",
      value: testLine,
      placeholder: SAMPLE_LINE,
      spellcheck: "false",
      autocomplete: "off",
      "aria-label": "一行服务器日志",
    });
    const lineMsg = h("span", { class: "ex-msg" });
    const lineWrap = h("label", { class: "ex-in is-mono", "data-ex-in": "line" }, lineInp, lineMsg);

    const resList = h("div", { class: "ex-list", "data-k": "res" });
    const paintRes = () => {
      if (!testRes) {
        resList.replaceChildren();
        return;
      }
      const r = testRes;
      const dl = h("dl", { class: "ex-kv" },
        h("dt", { text: "日志格式" }),
        h("dd", { text: FORMAT_NAME[r.format] ?? (r.format || "无法识别") }),
      );
      if (r.thread) {
        dl.append(h("dt", { text: "线程" }), h("dd", { text: r.thread }));
      }
      if (r.chat) {
        dl.append(
          h("dt", { text: "玩家" }),
          h("dd", {},
            h("span", { class: "ex-mono", text: r.player || "" }),
            h("span", { class: "ex-tag" + (r.online ? " is-ok" : ""), text: r.online ? "在线" : "离线" }),
            r.authorized ? h("span", { class: "ex-tag", text: "可执行命令" }) : null,
          ),
          h("dt", { text: "正文" }),
          h("dd", { text: r.message || "" }),
        );
      }
      if (r.ask) {
        dl.append(
          h("dt", { text: "前缀" }),
          h("dd", {}, h("span", { class: "ex-mono", text: r.ask.prefix || "" })),
          h("dt", { text: "选项" }),
          h("dd", { text: (r.ask.opts || []).length ? r.ask.opts.map(o => "/" + o).join(" ") : "无" }),
        );
        if (r.ask.question) dl.append(h("dt", { text: "问题" }), h("dd", { text: r.ask.question }));
      }
      const verdict = h("div", { class: "ex-verdict " + (r.ask ? "is-hit" : "is-miss") },
        h("span", { html: icon(r.ask ? "check" : "info") }).firstElementChild,
        h("span", { text: r.result || "" }),
      );
      resList.replaceChildren(dl, verdict);
    };
    paintRes();

    const runTest = async () => {
      testLine = lineInp.value;
      if (!testLine.trim()) {
        lineWrap.classList.add("is-bad");
        lineMsg.textContent = "请粘贴一行日志";
        shake(lineWrap);
        lineInp.focus();
        return;
      }
      const patErr = checkPattern(draft.pattern);
      if (patErr) {
        patWrap.classList.add("is-bad");
        patMsg.textContent = patErr[0];
        setTip(patMsg, patErr[1]);
        shake(patWrap);
        patInp.focus();
        return;
      }
      try {
        // B4-23：识别测试携带未保存草稿（prefix / aliases / looseNames / anyThread / pattern / allowed）
        const body = {
          line: testLine.trim(),
          prefix: draft.prefix.trim(),
          aliases: aliasList(draft.alias),
          allowed: draft.allowed,
          looseNames: draft.looseNames,
          anyThread: draft.anyThread,
          pattern: draft.pattern.trim(),
        };
        testRes = await ctx.api.post(`/api/instances/${encodeURIComponent(inst.name)}/gameai/test`, body);
        paintRes();
      } catch (e) {
        if (isLeft(e)) throw e;
        toastErr("识别测试失败", e);
      }
    };

    lineInp.addEventListener("input", () => {
      testLine = lineInp.value;
      lineWrap.classList.remove("is-bad");
    });
    lineInp.addEventListener("keydown", e => {
      if (e.key === "Enter") { e.preventDefault(); ctx.run(runTest); }
    });

    const sampleBtn = h("button", { type: "button", class: "k-btn ex-btn-big", text: "填入示例" });
    sampleBtn.addEventListener("click", () => {
      lineInp.value = SAMPLE_LINE;
      testLine = SAMPLE_LINE;
      lineWrap.classList.remove("is-bad");
      lineInp.focus();
    });
    const runBtn = h("button", { type: "button", class: "k-btn k-btn-pri ex-btn-big", "data-act": "run-test" },
      h("span", { html: icon("search") }).firstElementChild,
      h("span", { text: "识别" }),
    );
    runBtn.addEventListener("click", () => ctx.run(runTest));

    const resScroll = h("div", { class: "ex-scroll" }, resList);
    scrolls.push(attachVScroll({ wrap: resScroll, list: resList }));

    const testCol = h("section", { class: "ex-col ex-testc" },
      h("div", { class: "ex-hd" }, h("span", { class: "ex-t", text: "识别测试" })),
      h("div", { class: "ex-trow" }, lineWrap, sampleBtn, runBtn),
      resScroll,
    );

    // 下方：高级识别（进草稿；三.8 局域网只读时禁用编辑，保持上方识别测试可用）
    const canEdit = canEditHost();
    const looseSw = createSwitch({
      label: "放宽名字规则",
      checked: draft.looseNames,
      disabled: !canEdit,
      reason: !canEdit ? localOnly("仅支持在本机修改游戏内 AI 设置") : "",
      tip: "允许离线服玩家名包含 - 或 . 等 ASCII 字符",
      onChange: on => ctx.run(async () => {
        draft.looseNames = on;
        paintDraftIndicators();
        if (testRes && testLine.trim()) await runTest();
      }),
    });
    const threadSw = createSwitch({
      label: "忽略线程名",
      checked: draft.anyThread,
      disabled: !canEdit,
      reason: !canEdit ? localOnly("仅支持在本机修改游戏内 AI 设置") : "",
      tip: "模组修改了主线程名导致无法识别时可开启",
      onChange: on => ctx.run(async () => {
        draft.anyThread = on;
        paintDraftIndicators();
        if (testRes && testLine.trim()) await runTest();
      }),
    });

    const patInp = h("input", {
      type: "text",
      value: draft.pattern,
      maxlength: "500",
      placeholder: "如 " + PATTERN_EXAMPLE,
      spellcheck: "false",
      autocomplete: "off",
      disabled: !canEdit || undefined,
      "aria-label": "自定义正则",
    });
    const patMsg = h("span", { class: "ex-msg" });
    const patWrap = h("label", { class: "ex-in is-mono", "data-ex-in": "pattern" }, patInp, patMsg);
    patInp.addEventListener("input", () => {
      draft.pattern = patInp.value;
      patWrap.classList.remove("is-bad");
      paintDraftIndicators();
    });

    const advCol = h("section", { class: "ex-col ex-advc" },
      h("div", { class: "ex-hd" },
        h("span", { class: "ex-t", text: "高级识别" }),
        h("span", { class: "ex-sp" }),
        h("div", { class: "ex-advrow" },
          h("span", { "data-dk": "looseNames" }, looseSw.el),
          h("span", { "data-dk": "anyThread" }, threadSw.el),
        ),
      ),
      h("div", { class: "ex-fld", "data-dk": "pattern" },
        h("span", { class: "ex-lb" }, h("span", { text: "自定义正则" }), h("i", { class: "ex-dot" })),
        patWrap,
      ),
    );

    paneEl.className = "ex-pane is-stack";
    paneEl.replaceChildren(testCol, advCol);
    applyOffOverlay();
    paintDraftIndicators();
  }

  function renderPane() {
    clearScrolls();
    if (seg === "log") renderLogPane();
    else if (seg === "test") renderTestPane();
    else renderSetPane();
  }

  async function openWhitelistDialog() {
    const players = view.players || [];
    const cands = players.filter(p => !p.whitelist && (p.online || p.seen || hasCI(draft.allowed, p.name)) && NAME_OK.test(p.name));
    const picked = new Set(cands.map(p => p.name));
    const checks = h("div", { class: "ex-cks" },
      ...cands.map(p => {
        const sw = createSwitch({
          label: p.name,
          checked: true,
          onChange: on => { if (on) picked.add(p.name); else picked.delete(p.name); },
        });
        return sw.el;
      }),
    );
    const body = h("div", { class: "ex-fgrid" },
      h("div", { class: "k-dlg-body", text: "将先把已勾选玩家加入白名单，再开启白名单，避免已有玩家无法进入。" }),
      cands.length ? checks : h("div", { class: "k-dlg-body", text: "所有在线、最近来过及已授权玩家均已在白名单中。" }),
    );
    const res = await ctx.wait(openModal({
      icon: "shield",
      title: "开启白名单",
      body,
      width: 420,
      buttons: [
        { key: "cancel", label: "取消" },
        { key: "ok", label: "加入白名单并开启", tone: "primary" },
      ],
    }).promise);
    if (res !== "ok") return;
    try {
      adoptView(await ctx.api.post(`/api/instances/${encodeURIComponent(inst.name)}/gameai/whitelist`, { players: [...picked] }));
      toast("已开启白名单");
      renderPane();
    } catch (e) {
      if (isLeft(e)) throw e;
      toastErr("开启白名单失败", e);
    }
  }

  // 拨总开关、开白名单，后端回的也是整份最新的设置：这一页没有没存的改动就跟着换成新的，别处刚改的、刚收回的授权不再显示旧的
  function adoptView(v) {
    const clean = !savebar || savebar.dirty() === 0;
    view = v;
    if (!clean) return;
    base = makeDraftFromSettings(view.settings);
    draft = structuredClone(base);
    extraPlayers = [];
  }

  function checkBeforeSave() {
    const bad = firstInvalid();
    if (!bad) return true;
    const focusBad = () => {
      const box = root && root.querySelector(`[data-ex-in="${bad.key}"]`);
      if (box) {
        box.classList.add("is-bad");
        const msg = box.querySelector(".ex-msg");
        if (msg) {
          msg.textContent = bad.err[0];
          setTip(msg, bad.err[1]);
        }
        shake(box);
        const inp = box.querySelector("input");
        if (inp) inp.focus();
      }
    };
    if (seg !== bad.seg) {
      seg = bad.seg;
      if (segCtl) segCtl.setValue(seg, { animate: true, silent: true });
      renderPane();
    }
    focusBad();
    return false;
  }

  // 只发改过的项，授权名单按名字加删：没改的照旧值发过去，会把别的窗口刚收回的授权、刚改的额度又存回去
  function changedFields(keys) {
    const p = {};
    for (const k of keys) {
      if (k === "alias") p.aliases = aliasList(draft.alias);
      else if (k.startsWith("tpl:")) (p.templates ||= {})[k.slice(4)] = !!draft.templates[k.slice(4)];
      else if (k === "prefix" || k === "pattern") p[k] = draft[k].trim();
      else if (!k.startsWith("allow:")) p[k] = draft[k];
    }
    const add = draft.allowed.filter(n => !hasCI(base.allowed, n));
    const gone = base.allowed.filter(n => !hasCI(draft.allowed, n));
    if (add.length) p.addAllowed = add;
    if (gone.length) p.removeAllowed = gone;
    return p;
  }

  async function saveDraft() {
    const keys = dirtyKeys();
    if (!keys.length) return true;
    const payload = changedFields(keys);
    const sent = structuredClone(draft);
    try {
      view = await ctx.api.put(`/api/instances/${encodeURIComponent(inst.name)}/gameai`, payload);
      base = makeDraftFromSettings(view.settings);
      const now = draft;
      draft = {
        ...keepEdits(now, sent, base),
        templates: keepEdits(now.templates, sent.templates, base.templates),
        allowed: keepListEdits(now.allowed, sent.allowed, base.allowed, n => n.toLowerCase()),
      };
      if (!dirtyKeys().length) extraPlayers = []; // 途中又加了玩家的，那几行还得画出来
      // 正在这一块的框里打字、存回来的又和页面上一样：不重画，免得把光标和还没添加的那几个字弄没
      if (paneEl.contains(document.activeElement) && document.activeElement.matches("input, textarea") && JSON.stringify(draft) === JSON.stringify(now)) paintDraftIndicators();
      else renderPane();
      toast("已保存游戏内 AI 设置");
      return true;
    } catch (e) {
      if (isLeft(e)) throw e;
      toastErr("保存游戏内 AI 设置失败", e);
      return false;
    }
  }

  function discardDraft() {
    if (!dirtyKeys().length) return;
    extraPlayers = [];
    draft = JSON.parse(JSON.stringify(base));
    renderPane();
  }

  function renderPage() {
    const canEdit = canEditHost();
    masterSw = createSwitch({
      label: "游戏内 AI",
      checked: !!view.settings.enabled,
      disabled: !canEdit,
      reason: !canEdit ? localOnly("仅支持在本机修改游戏内 AI 设置") : "",
      tip: `玩家在聊天中使用「${view.settings.prefix || "@AI"} 问题」提问；关闭后不监听聊天。`,
      onChange: on => ctx.run(async () => {
        try {
          const shown = JSON.stringify(draft);
          adoptView(await ctx.api.put(`/api/instances/${encodeURIComponent(inst.name)}/gameai`, { enabled: on }));
          if (JSON.stringify(draft) !== shown) renderPane();
          applyOffOverlay();
        } catch (e) {
          masterSw.setChecked(!on, { silent: true });
          if (isLeft(e)) throw e;
          toastErr("切换游戏内 AI 失败", e);
        }
      }),
    });

    let gateEl = null;
    if (!view.ai || !view.ai.enabled) {
      const goBtn = h("button", { type: "button", class: "ex-gbtn", text: "去设置" });
      goBtn.addEventListener("click", () => router.go("/settings/ai"));
      gateEl = h("span", { class: "ex-gate", "data-tip": "请先前往「设置 → AI」配置服务商、API Key 与模型" },
        h("span", { html: icon("warn") }).firstElementChild,
        h("span", { text: "AI 未配置" }),
        goBtn,
      );
    }

    const roGateEl = !canEdit
      ? h("span", {
        class: "ex-gate is-info",
        "data-ro": "lan",
        "data-tip": "局域网设备仅可查看设置、问答记录与运行识别测试，修改请在运行 MineDeck 的本机进行。",
      },
        h("span", { html: icon("info") }).firstElementChild,
        h("span", { text: "仅本机可修改（局域网只读）" }),
      )
      : null;

    segCtl = createSeg({
      size: "pill",
      label: "游戏内 AI 视图",
      value: seg,
      options: [
        { value: "set", label: "设置" },
        { value: "log", label: "问答记录" },
        { value: "test", label: "识别测试" },
      ],
      onChange: v => ctx.run(async () => {
        seg = v;
        if (v === "log") {
          try {
            logs = await ctx.api.get(`/api/instances/${encodeURIComponent(inst.name)}/gameai/log?limit=50`);
          } catch (e) {
            if (isLeft(e)) throw e;
          }
        }
        renderPane();
      }),
    });

    const topBar = h("div", { class: "ex-top" },
      masterSw.el,
      gateEl,
      roGateEl,
      h("span", { class: "ex-sp" }),
      segCtl.el,
    );

    paneEl = h("div", { class: "ex-pane" });
    savebar = createSavebar({
      ctx,
      dirty: () => (canEdit ? dirtyKeys().length : 0),
      why: whyInvalid,
      check: checkBeforeSave,
      save: saveDraft,
      discard: discardDraft,
    });
    if (!canEdit) savebar.el.hidden = true;

    root = h("div", { class: "ex ex-gai" }, topBar, paneEl, savebar.el);
    ctx.el.replaceChildren(root);
    renderPane();
  }

  function renderLoading() {
    ctx.el.replaceChildren(h("div", { class: "ex-state" }, skeletonRows({ count: 5, widths: [64, 58, 72, 48, 60] })));
  }

  function renderError(err) {
    const node = errorState("无法加载游戏内 AI", err, { onRetry: () => ctx.run(load) });
    if (node) ctx.el.replaceChildren(h("div", { class: "ex-state" }, node));
  }

  async function load() {
    renderLoading();
    try {
      const [v, logData] = await Promise.all([
        ctx.api.get(`/api/instances/${encodeURIComponent(inst.name)}/gameai`),
        ctx.api.get(`/api/instances/${encodeURIComponent(inst.name)}/gameai/log?limit=50`).catch(() => []),
      ]);
      view = v;
      logs = Array.isArray(logData) ? logData : [];
      draft = makeDraftFromSettings(view.settings || {});
      base = JSON.parse(JSON.stringify(draft));
      loaded = true;
      renderPage();
    } catch (e) {
      if (isLeft(e)) return;
      renderError(e);
    }
  }

  ctx.run(load);

  return {
    onInstUpdate(nextInst) {
      inst = nextInst;
    },
    destroy() {
      clearScrolls();
      hideTip();
      if (segCtl) { segCtl.destroy(); segCtl = null; }
      if (savebar) { savebar.destroy(); savebar = null; }
    },
  };
}
