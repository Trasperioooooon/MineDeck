// 服务器详情页 →「扩展 → AI 伙伴」（B4-23，对应 design-system/redesign/detail-ext.js AI 伙伴段）。
// 仅 Forge / NeoForge 可见。总开关、安装模组、刷出/停止/移除伙伴即时生效；
// 伙伴上限、禁止攻击的生物、禁挖区域进草稿，由底部 savebar 统一保存并登记 ctx.guard。

import { isLeft } from "../../core/api.js";
import { h } from "../../core/dom.js";
import { env } from "../../core/env.js";
import * as router from "../../core/router.js";
import { openModal } from "../../kit/confirm.js";
import { copyText } from "../../kit/copy.js";
import { setHold } from "../../kit/hold.js";
import { closeMenu, createSelect } from "../../kit/menu.js";
import { createSavebar, keepEdits, keepListEdits } from "../../kit/savebar.js";
import { attachVScroll } from "../../kit/scroll.js";
import { createSeg } from "../../kit/seg.js";
import { shake } from "../../kit/shake.js";
import { emptyState, errorState, skeletonRows } from "../../kit/states.js";
import { createStepper } from "../../kit/stepper.js";
import { createSwitch } from "../../kit/switch.js";
import { hideTip, setTip } from "../../kit/tip.js";
import { toast, toastErr } from "../../kit/toast.js";
import { icon } from "../../lib/icons.js";

export const styles = ["pages/inst-ext.css"];

const sameCI = (a, b) => String(a || "").toLowerCase() === String(b || "").toLowerCase();
const shortID = id => String(id || "").replace(/^minecraft:/, "");
const fmtTokens = n => {
  const v = Number(n) || 0;
  return v >= 10000 ? `${Math.round(v / 1000) / 10} 万` : v.toLocaleString("en-US");
};
const fmtMB = n => `${((Number(n) || 0) / 1048576).toFixed(1)} MB`;
const fmtNum1 = x => (Number.isInteger(Number(x)) ? String(Number(x)) : Number(x).toFixed(1));
const fmtTime = iso => {
  if (!iso) return "";
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return String(iso);
  return `${String(d.getHours()).padStart(2, "0")}:${String(d.getMinutes()).padStart(2, "0")}`;
};

const DIMS = [
  ["minecraft:overworld", "主世界"],
  ["minecraft:the_nether", "下界"],
  ["minecraft:the_end", "末地"],
];
const dimName = d => (DIMS.find(x => x[0] === d) || [d, shortID(d)])[1];
const MOD_STATE = {
  ok: ["is-ok", "已安装"],
  inrange: ["", "可用（非实测版本）"],
  outdated: ["is-warn", "需更新"],
  missing: ["is-warn", "未安装"],
};
const COMP_STATE = {
  starting: ["is-warm", "准备中"],
  idle: ["is-ok", "空闲"],
  busy: ["is-warm", "执行中"],
};
const RESULT_TEXT = {
  done: "已完成",
  incomplete: "未达目标",
  failed: "失败",
  cancelled: "已停止",
  superseded: "已替换为新任务",
  timeout: "已超时",
};

function taskTitle(t) {
  if (!t) return "任务";
  if (t.op === "collect") {
    const it = shortID((t.args && t.args.item) || t.item || "");
    const cnt = (t.args && t.args.count) ?? t.count;
    return `采集 ${it}${cnt != null ? ` ×${cnt}` : ""}`;
  }
  if (t.op === "follow") return (t.args && t.args.player) ? `跟随 ${t.args.player}` : "跟随主人";
  return t.op || "任务";
}

function entityOK(id) {
  return id.length <= 100 && /^(?:[a-z0-9_.-]+:)?[a-z0-9_./-]+$/.test(id);
}

function compNameErr(n) {
  if (!n || [...n].length > 16) return "伙伴名称长度需为 1～16 个字符";
  if (/[\s@＠/／、:：,，<>"\\§]/.test(n) || /[\u0000-\u001f]/.test(n)) {
    return "名称不可包含空格、@、/、冒号、逗号等特殊字符";
  }
  return "";
}

function coordErr(axis, raw) {
  const s = String(raw || "").trim();
  if (!/^-?\d+$/.test(s)) return "坐标需为整数";
  const n = Number(s);
  if (axis === "y") return n < -2048 || n > 2048 ? "y 坐标范围为 -2048 至 2048" : "";
  return Math.abs(n) > 30000000 ? "x、z 坐标需在 ±30000000 以内" : "";
}

export function mount(ctx, shell) {
  let inst = shell.getInst();
  let local = shell.isLocal();
  let loaded = false;
  let view = null;
  let seg = "comp"; // comp | set | inst
  let installing = false;
  let stopStatusPoll = null;

  let base = null;
  let draft = null;
  let writes = 0; // 设置写进去过几次：轮询是在写之前发的，回来的还是旧设置，不能拿它盖
  let paneStale = false; // 别处改了设置、draft 已经换成新的，但正在框里打字没有重画：等手离开了再画

  let root = null;
  let paneEl = null;
  let masterSw = null;
  let linkSlot = null;
  let gateSlot = null;
  let segCtl = null;
  let savebar = null;
  let compRefs = null;
  const scrolls = [];

  const isLocalHost = () => local && !(view && view.local === false);
  const isLive = () => !!(view && view.link && view.link.state === "live");
  const modMissing = () => {
    const mods = (view && view.install && view.install.mods) || [];
    const ours = mods.find(m => m.kind === "companion") || mods[0];
    return !ours || ours.state === "missing";
  };

  function makeDraftFromView(v) {
    const s = (v && v.settings) || {};
    return {
      maxCompanions: Number(s.maxCompanions) || 4,
      attackDeny: Array.isArray(s.attackDeny) ? [...s.attackDeny] : [],
      zones: Array.isArray(s.zones) ? s.zones.map(z => ({ name: z.name, dim: z.dim, min: [...z.min], max: [...z.max] })) : [],
    };
  }

  function flatten(d) {
    if (!d) return {};
    const out = { max: d.maxCompanions };
    for (const id of d.attackDeny) out["deny:" + id] = true;
    for (const z of d.zones) out["zone:" + z.name.toLowerCase()] = JSON.stringify([z.name, z.dim, z.min, z.max]);
    return out;
  }

  function dirtyKeys() {
    if (!loaded || !base || !draft) return [];
    const a = flatten(base);
    const b = flatten(draft);
    const all = new Set([...Object.keys(a), ...Object.keys(b)]);
    return [...all].filter(k => a[k] !== b[k]);
  }

  function clearScrolls() {
    for (const sc of scrolls.splice(0)) sc.destroy();
  }

  function applyOffOverlay() {
    if (!paneEl || !view) return;
    const off = !(view.settings && view.settings.enabled) && seg === "set";
    paneEl.classList.toggle("is-off", off);
    setTip(paneEl, off ? (modMissing() ? "需先安装伙伴模组并开启 AI 伙伴后才能修改" : "AI 伙伴未开启，开启后才能修改") : "");
    paneEl.querySelectorAll("button, input, textarea, [tabindex]").forEach(el => {
      el.inert = off;
    });
  }

  function paintDraftIndicators() {
    if (!root) return;
    const dk = dirtyKeys();
    const set = new Set(dk);
    root.querySelectorAll("[data-dk]").forEach(el => {
      el.classList.toggle("is-mod", set.has(el.dataset.dk));
    });
    root.querySelectorAll("[data-dkp]").forEach(el => {
      el.classList.toggle("is-mod", dk.some(k => k.startsWith(el.dataset.dkp)));
    });
    if (savebar) savebar.update();
  }

  function paintTopStatus() {
    if (!view) return;
    if (masterSw) {
      const dis = modMissing() && !(view.settings && view.settings.enabled);
      masterSw.setChecked(!!(view.settings && view.settings.enabled), { silent: true });
      masterSw.setDisabled(dis, dis ? "请先安装伙伴模组后再开启。" : "");
    }
    if (linkSlot) {
      // 二.8：严格对齐 Go internal/companion/view.go 六种状态（off/waiting/connecting/retrying/failed/live）
      const st = (view.link && view.link.state) || "off";
      let cls = "";
      let label = "未开启";
      let tip = "关闭时伙伴模组不开放控制端口，MineDeck 无法指挥伙伴。";
      if (st === "live") {
        cls = "is-ok";
        label = "已连接";
        const pe = view.link.playerEngine ? ` · PlayerEngine ${view.link.playerEngine}` : "";
        tip = `伙伴模组 ${view.link.mod || ""}${pe} · 心跳 ${view.link.rttMs ?? 0} ms`;
      } else if (st === "waiting") {
        cls = "";
        label = "等待启动";
        tip = "服务器启动完成后伙伴模组将自动连接。";
      } else if (st === "connecting") {
        cls = "is-warm";
        label = "连接中";
        tip = "正在连接伙伴模组…";
      } else if (st === "retrying") {
        cls = "is-warm";
        label = "重连中";
        tip = (view.link && view.link.error) || "与伙伴模组的连接中断，正在重连…";
      } else if (st === "failed") {
        cls = "is-bad";
        label = "连接失败";
        tip = (view.link && view.link.error) || "无法连接伙伴模组";
      }
      linkSlot.replaceChildren(h("span", { class: "ex-pill " + cls, "data-tip": tip }, h("i"), document.createTextNode(label)));
    }
    if (gateSlot) {
      if (view.ai && !view.ai.enabled) {
        const b = h("button", { type: "button", class: "ex-gbtn", text: "去设置" });
        b.addEventListener("click", () => router.go("/settings/ai"));
        gateSlot.replaceChildren(h("span", { class: "ex-gate" },
          h("span", { html: icon("warn") }).firstElementChild,
          h("span", { text: "AI 未配置" }),
          b,
        ));
      } else if (view.settings && view.settings.enabled && view.gameai && !view.gameai.enabled) {
        const b = h("button", { type: "button", class: "ex-gbtn", text: "去开启" });
        b.addEventListener("click", () => router.go(`/inst/${encodeURIComponent(inst.name)}/ext/gameai`));
        gateSlot.replaceChildren(h("span", { class: "ex-gate is-info" },
          h("span", { html: icon("info") }).firstElementChild,
          h("span", { text: "游戏内 AI 未开启" }),
          b,
        ));
      } else {
        gateSlot.replaceChildren();
      }
    }
  }

  function clientGuideText() {
    const clientMods = (view && view.client) || [];
    const req = clientMods.filter(m => m.required);
    const lines = [`服务器「${inst.name}」已开启 MineDeck AI 伙伴，客户端需安装以下同版本模组至 mods 文件夹：`];
    req.forEach((m, idx) => {
      lines.push(`${idx + 1}. ${m.name} ${m.version}：${m.file}`);
    });
    lines.push("若服务器使用整合包，请先安装同一版本的整合包，再放入上述模组。");
    return lines.join("\n");
  }

  // ---- 弹窗：刷出伙伴 / 移除伙伴 / 禁挖区域 ----
  async function openSpawnDialog() {
    const online = (view && view.online) || [];
    let near = "";

    const nameIn = h("input", { type: "text", maxlength: "16", placeholder: "如 小方", spellcheck: "false", autocomplete: "off", "aria-label": "名字" });
    const nameWrap = h("label", { class: "ex-in" }, nameIn);
    const ownerIn = h("input", { type: "text", maxlength: "20", value: online.length === 1 ? online[0] : "", placeholder: "玩家名（选填）", spellcheck: "false", autocomplete: "off", "aria-label": "主人" });
    const ownerWrap = h("label", { class: "ex-in" }, ownerIn);
    const nearSel = createSelect({
      label: "出生位置",
      value: "",
      options: [{ value: "", label: "主人身旁" }, ...online.map(n => ({ value: n, label: `${n} 身旁` }))],
      onChange: v => { near = v; },
    });

    const errEl = h("div", { class: "k-dlg-err", hidden: true });
    const picks = online.length
      ? h("div", { class: "ex-picks" }, ...online.map(n => {
        const b = h("button", { type: "button", class: "k-btn k-btn-sm", text: n });
        b.addEventListener("click", () => { ownerIn.value = n; ownerIn.focus(); });
        return b;
      }))
      : null;

    const body = h("div", { class: "ex-fgrid" },
      h("div", { class: "ex-fld" }, h("span", { class: "ex-lb", text: "名字" }), nameWrap),
      h("div", { class: "ex-fld" }, h("span", { class: "ex-lb", text: "主人" }), ownerWrap, picks),
      h("div", { class: "ex-fld" }, h("span", { class: "ex-lb", text: "出生位置" }), nearSel.el),
      errEl,
    );

    const res = await ctx.wait(openModal({
      icon: "bot",
      title: "刷出伙伴",
      body,
      width: 420,
      focusEl: nameIn,
      buttons: [
        { key: "cancel", label: "取消" },
        {
          key: "ok",
          label: "刷出",
          tone: "primary",
          onClick: async () => {
            const name = nameIn.value.trim();
            const owner = ownerIn.value.trim();
            const err = compNameErr(name);
            if (err) {
              errEl.textContent = err;
              errEl.hidden = false;
              nameWrap.classList.add("is-bad");
              shake(nameWrap);
              nameIn.focus();
              return false;
            }
            if (owner && !/^[A-Za-z0-9_.]{1,20}$/.test(owner)) {
              errEl.textContent = "主人游戏名仅支持 1～20 个字母、数字、_ 及 .";
              errEl.hidden = false;
              ownerWrap.classList.add("is-bad");
              shake(ownerWrap);
              ownerIn.focus();
              return false;
            }
            try {
              await ctx.api.post(`/api/instances/${encodeURIComponent(inst.name)}/companion/spawn`, { name, owner, near });
              return true;
            } catch (e) {
              if (isLeft(e)) throw e;
              errEl.textContent = e.message || String(e);
              errEl.hidden = false;
              return false;
            }
          },
        },
      ],
    }).promise);
    nearSel.close();
    if (res === "ok") {
      toast("已刷出伙伴");
      await refreshView();
    }
  }

  async function openDespawnDialog(comp) {
    let drop = false;
    const dropSw = createSwitch({
      label: "将背包物品掉落至原地",
      checked: false,
      tip: "关闭时背包物品将随伙伴一同清除",
      onChange: on => { drop = on; },
    });
    const body = h("div", { class: "ex-fgrid" },
      h("div", { class: "k-dlg-body", text: "伙伴将从当前存档中移除。" }),
      dropSw.el,
    );
    const res = await ctx.wait(openModal({
      icon: "trash",
      danger: true,
      title: `移除伙伴「${comp.name}」？`,
      body,
      width: 380,
      buttons: [
        { key: "cancel", label: "取消" },
        { key: "ok", label: "移除伙伴", tone: "danger" },
      ],
    }).promise);
    if (res !== "ok") return;
    try {
      await ctx.api.post(`/api/instances/${encodeURIComponent(inst.name)}/companion/despawn`, { companion: comp.id, drop });
      toast(`已移除伙伴「${comp.name}」`);
      await refreshView();
    } catch (e) {
      if (isLeft(e)) throw e;
      toastErr("移除伙伴失败", e);
    }
  }

  async function openZoneDialog(existing = null) {
    const cur = existing || { name: "", dim: "minecraft:overworld", min: ["", "", ""], max: ["", "", ""] };
    let dimVal = DIMS.some(d => d[0] === cur.dim) ? cur.dim : "";

    const nameIn = h("input", { type: "text", maxlength: "32", value: cur.name, placeholder: "如 base、farm", spellcheck: "false", autocomplete: "off", "aria-label": "区域名称" });
    const nameWrap = h("label", { class: "ex-in" }, nameIn);

    const customDimIn = h("input", { type: "text", value: dimVal ? "" : cur.dim, placeholder: "如 twilightforest:twilight_forest", spellcheck: "false", autocomplete: "off", "aria-label": "维度 ID" });
    const customDimFld = h("div", { class: "ex-fld", hidden: !!dimVal },
      h("span", { class: "ex-lb", text: "维度 ID" }),
      h("label", { class: "ex-in is-mono" }, customDimIn),
    );
    const dimSel = createSelect({
      label: "维度",
      value: dimVal,
      options: [...DIMS.map(([v, l]) => ({ value: v, label: `${l}（${v}）` })), { value: "", label: "其他（模组维度）" }],
      onChange: v => {
        dimVal = v;
        customDimFld.hidden = !!v;
      },
    });

    const makeXYZ = (prefix, arr) => {
      const inputs = {};
      const row = h("div", { class: "ex-xyz" },
        ...["x", "y", "z"].map((axis, idx) => {
          const inp = h("input", { type: "text", inputmode: "numeric", value: String(arr[idx] ?? ""), spellcheck: "false", autocomplete: "off", "aria-label": `${prefix} ${axis}` });
          inputs[axis] = inp;
          return h("label", { class: "ex-in is-mono" }, h("span", { class: "ex-ax", text: axis }), inp);
        }),
      );
      return { row, inputs };
    };
    const p1 = makeXYZ("角 1", cur.min);
    const p2 = makeXYZ("角 2", cur.max);
    const errEl = h("div", { class: "k-dlg-err", hidden: true });

    const body = h("div", { class: "ex-fgrid" },
      h("div", { class: "ex-fgrid-2" },
        h("div", { class: "ex-fld" }, h("span", { class: "ex-lb", text: "名字" }), nameWrap),
        h("div", { class: "ex-fld" }, h("span", { class: "ex-lb", text: "维度" }), dimSel.el),
      ),
      customDimFld,
      h("div", { class: "ex-fld" }, h("span", { class: "ex-lb", text: "角 1" }), p1.row),
      h("div", { class: "ex-fld" }, h("span", { class: "ex-lb", text: "角 2" }), p2.row),
      errEl,
    );

    const res = await ctx.wait(openModal({
      icon: "pick",
      title: existing ? `编辑禁挖区域「${existing.name}」` : "添加禁挖区域",
      body,
      width: 460,
      focusEl: nameIn,
      buttons: [
        { key: "cancel", label: "取消" },
        {
          key: "ok",
          label: existing ? "确定" : "添加",
          tone: "primary",
          onClick: () => {
            const zName = nameIn.value.trim();
            if (!/^[A-Za-z0-9_-]{1,32}$/.test(zName)) {
              errEl.textContent = "名称仅支持 1～32 个字母、数字、_ 及 -";
              errEl.hidden = false;
              shake(nameWrap);
              nameIn.focus();
              return false;
            }
            // 状态轮询会把 draft.zones 换成新的一批对象，弹窗开着的时候也会，所以认名字、不认引用
            const isSelf = z => !!existing && sameCI(z.name, existing.name);
            if (draft.zones.some(z => sameCI(z.name, zName) && !isSelf(z))) {
              errEl.textContent = `已存在名为「${zName}」的区域`;
              errEl.hidden = false;
              shake(nameWrap);
              nameIn.focus();
              return false;
            }
            const d = dimVal || customDimIn.value.trim();
            if (!d || d.length > 100 || !/^[a-z0-9_.-]+:[a-z0-9_./-]+$/.test(d)) {
              errEl.textContent = "维度需填写完整 ID，如 minecraft:overworld";
              errEl.hidden = false;
              return false;
            }
            const min = [];
            const max = [];
            for (const axis of ["x", "y", "z"]) {
              const e1 = coordErr(axis, p1.inputs[axis].value);
              if (e1) { errEl.textContent = `角 1 的 ${axis}：${e1}`; errEl.hidden = false; return false; }
              const e2 = coordErr(axis, p2.inputs[axis].value);
              if (e2) { errEl.textContent = `角 2 的 ${axis}：${e2}`; errEl.hidden = false; return false; }
              min.push(Number(p1.inputs[axis].value.trim()));
              max.push(Number(p2.inputs[axis].value.trim()));
            }
            const nextZone = { name: zName, dim: d, min, max };
            if (draft.zones.some(isSelf)) draft.zones = draft.zones.map(z => (isSelf(z) ? nextZone : z));
            else draft.zones.push(nextZone);
            return true;
          },
        },
      ],
    }).promise);
    dimSel.close();
    if (res === "ok") {
      renderPane();
    }
  }

  // ---- 三个分段渲染 ----
  function buildCompRow(c) {
    const [tone, stLabel] = COMP_STATE[c.state] || COMP_STATE.busy;
    const line3 = c.task
      ? h("div", { class: "ex-c3" }, h("span", { text: `正在${taskTitle(c.task)}` }), h("em", { text: `（任务 ${c.task.id}）` }))
      : c.lastResult
        ? h("div", { class: "ex-c3" }, h("em", { text: `上次：${taskTitle(c.lastResult.task)} ${RESULT_TEXT[c.lastResult.result] || ""}` }))
        : h("div", { class: "ex-c3" }, h("em", { text: "尚无任务记录" }));
    const stopBtn = c.task
      ? (() => {
        const b = h("button", { type: "button", class: "k-btn k-btn-sm" },
          h("span", { html: icon("stop") }).firstElementChild,
          h("span", { text: "停止" }),
        );
        b.addEventListener("click", () => ctx.run(async () => {
          try {
            await ctx.api.post(`/api/instances/${encodeURIComponent(inst.name)}/companion/stop`, { companion: c.id });
            await refreshView();
          } catch (e) {
            if (isLeft(e)) throw e;
            toastErr("停止任务失败", e);
          }
        }));
        return b;
      })()
      : null;
    const delBtn = h("button", { type: "button", class: "k-btn-ico", "data-tip": "移除伙伴", "aria-label": `移除伙伴 ${c.name}`, html: icon("trash") });
    delBtn.addEventListener("click", () => ctx.run(() => openDespawnDialog(c)));

    return h("div", { class: "ex-cr", "data-id": String(c.id) },
      h("span", { class: "ex-av", html: icon("bot") }),
      h("div", { class: "ex-cm" },
        h("div", { class: "ex-c1" },
          h("b", { text: c.name }),
          h("span", { class: "ex-pill is-sm " + tone }, h("i"), document.createTextNode(stLabel)),
          c.owner ? h("span", { class: "ex-own", text: `主人 ${c.owner}` }) : null,
        ),
        h("div", { class: "ex-c2" },
          h("span", { html: icon("heart") }).firstElementChild,
          h("span", { text: `${fmtNum1(c.health)}/${fmtNum1(c.maxHealth)}` }),
          h("span", { text: "·" }),
          h("span", { text: dimName(c.dim) }),
          h("span", { class: "ex-mono", text: `${Math.round(c.x)}, ${Math.round(c.y)}, ${Math.round(c.z)}` }),
        ),
        line3,
      ),
      h("div", { class: "ex-ca" }, stopBtn, delBtn),
    );
  }

  function patchCompsPane() {
    if (!compRefs || seg !== "comp" || !view) return;
    const live = isLive();
    const comps = live ? (view.companions || []) : [];
    const maxLimit = (view.settings && view.settings.maxCompanions) || 4;
    const full = comps.length >= maxLimit;

    compRefs.nCompEl.textContent = live ? `${comps.length} / ${maxLimit}` : "";
    compRefs.compList.replaceChildren(...comps.map(buildCompRow));
    compRefs.compBox.classList.toggle("is-none", comps.length === 0);
    compRefs.compNoneEl.textContent = live ? "暂无伙伴" : "连接伙伴模组后将在此显示伙伴列表";
    if (!live) {
      setHold(compRefs.spawnBtn, "请先启动服务器、开启 AI 伙伴并等待连接模组。");
    } else if (full) {
      setHold(compRefs.spawnBtn, `已达伙伴上限（${maxLimit} 个），请先移除现有伙伴或在「设置」中调高上限。`);
    } else {
      setHold(compRefs.spawnBtn, "");
    }
    compRefs.stopAllBtn.disabled = !(live && comps.some(c => c.task));

    const events = (view && view.events) || [];
    compRefs.evList.replaceChildren(
      ...events.map(ev => h("div", { class: "ex-ev" + (ev.level === "warn" ? " is-warn" : "") },
        h("span", { html: icon(ev.level === "warn" ? "warn" : "info") }).firstElementChild,
        h("span", { text: ev.text || "" }),
        h("span", { class: "ex-when", text: fmtTime(ev.t) }),
      )),
    );
    compRefs.evBox.classList.toggle("is-none", events.length === 0);
    compRefs.compScroll.paint();
    compRefs.evScroll.paint();
  }

  function renderCompsPane() {
    const nCompEl = h("span", { class: "ex-n" });
    const compList = h("div", { class: "ex-list" });
    const compNoneEl = h("div", { class: "ex-none" });
    const compScrollWrap = h("div", { class: "ex-scroll" }, compList);
    const compBox = h("div", { class: "ex-scroll-box" }, compScrollWrap, compNoneEl);

    const spawnBtn = h("button", { type: "button", class: "k-btn k-btn-pri ex-btn-big", "data-act": "spawn" },
      h("span", { html: icon("plus") }).firstElementChild,
      h("span", { text: "刷出伙伴" }),
    );
    spawnBtn.addEventListener("click", () => ctx.run(async () => {
      if (!isLive()) return;
      const comps = (view && view.companions) || [];
      const maxLimit = (view && view.settings && view.settings.maxCompanions) || 4;
      if (comps.length >= maxLimit) return;
      await openSpawnDialog();
    }));

    const stopAllBtn = h("button", { type: "button", class: "k-btn ex-btn-big" },
      h("span", { html: icon("stop") }).firstElementChild,
      h("span", { text: "全部停止" }),
    );
    stopAllBtn.addEventListener("click", () => ctx.run(async () => {
      try {
        await ctx.api.post(`/api/instances/${encodeURIComponent(inst.name)}/companion/stop`, { all: true });
        await refreshView();
      } catch (e) {
        if (isLeft(e)) throw e;
        toastErr("停止全部伙伴失败", e);
      }
    }));

    const compsCol = h("section", { class: "ex-col" },
      h("div", { class: "ex-hd" },
        h("span", { class: "ex-t", text: "伙伴" }),
        nCompEl,
      ),
      compBox,
      h("div", { class: "ex-acts" }, spawnBtn, stopAllBtn),
    );

    const evList = h("div", { class: "ex-list" });
    const evScrollWrap = h("div", { class: "ex-scroll" }, evList);
    const evBox = h("div", { class: "ex-scroll-box" },
      evScrollWrap,
      h("div", { class: "ex-none", text: "暂无事件" }),
    );

    const evCol = h("section", { class: "ex-col" },
      h("div", { class: "ex-hd" }, h("span", { class: "ex-t", text: "事件记录" })),
      evBox,
    );

    paneEl.className = "ex-pane is-g2 is-wide";
    paneEl.replaceChildren(compsCol, evCol);
    const compScroll = attachVScroll({ wrap: compScrollWrap, list: compList });
    const evScroll = attachVScroll({ wrap: evScrollWrap, list: evList });
    scrolls.push(compScroll, evScroll);
    compRefs = { nCompEl, compList, compBox, compNoneEl, spawnBtn, stopAllBtn, evList, evBox, compScroll, evScroll };
    patchCompsPane();
    applyOffOverlay();
  }

  function renderSetPane() {
    const defDeny = (view.settings && view.settings.defaultDeny) || [];
    const maxStp = createStepper({
      value: draft.maxCompanions,
      min: 1,
      max: (view.settings && view.settings.maxLimit) || 16,
      step: 1,
      int: true,
      label: "伙伴上限",
      format: v => `${v} 个`,
      editText: v => String(v),
      onChange: v => {
        draft.maxCompanions = v;
        paintDraftIndicators();
      },
    });

    const resetBtn = h("button", { type: "button", class: "k-btn-ico", "data-tip": "恢复默认禁打生物", "aria-label": "恢复默认", html: icon("restore") });
    resetBtn.addEventListener("click", () => {
      draft.attackDeny = [...defDeny];
      renderPane();
    });

    const chipList = h("div", { class: "ex-chips" });
    for (const id of draft.attackDeny) {
      const rmBtn = h("button", { type: "button", class: "ex-cx", "aria-label": `移除 ${id}`, html: icon("x") });
      rmBtn.addEventListener("click", () => {
        draft.attackDeny = draft.attackDeny.filter(x => x !== id);
        renderPane();
      });
      chipList.appendChild(h("span", { class: "ex-chip", "data-id": id, "data-tip": id }, document.createTextNode(shortID(id)), rmBtn));
    }
    const chipScroll = h("div", { class: "ex-scroll" }, chipList);
    const chipBox = h("div", { class: "ex-scroll-box" + (draft.attackDeny.length ? "" : " is-none") },
      chipScroll,
      h("div", { class: "ex-none", text: "暂无额外限制" }),
    );
    scrolls.push(attachVScroll({ wrap: chipScroll, list: chipList }));

    const denyInp = h("input", { type: "text", maxlength: "100", placeholder: "生物 ID，如 minecraft:villager", spellcheck: "false", autocomplete: "off", "aria-label": "添加禁止攻击的生物" });
    const denyMsg = h("span", { class: "ex-msg" });
    const denyAddBtn = h("button", { type: "button", class: "k-btn-ico", "aria-label": "添加", "data-tip": "添加", html: icon("plus") });
    const denyBox = h("label", { class: "ex-in" }, denyInp, denyMsg, denyAddBtn);
    const doAddDeny = () => {
      const raw = denyInp.value.trim();
      if (!raw || !entityOK(raw)) {
        denyBox.classList.add("is-bad");
        denyMsg.textContent = !raw ? "请填写生物 ID" : "格式无效";
        shake(denyBox);
        denyInp.focus();
        return;
      }
      const id = raw.includes(":") ? raw : "minecraft:" + raw;
      denyInp.value = "";
      if (!draft.attackDeny.includes(id)) {
        draft.attackDeny.push(id);
        renderPane();
      }
    };
    denyInp.addEventListener("input", () => denyBox.classList.remove("is-bad"));
    denyInp.addEventListener("keydown", e => { if (e.key === "Enter") { e.preventDefault(); doAddDeny(); } });
    denyAddBtn.addEventListener("click", e => { e.preventDefault(); doAddDeny(); });

    const quotaRow = h("div", { class: "ex-lim" },
      h("span", { class: "ex-ll" },
        h("b", { text: "AI 伙伴每日额度" }),
        h("small", { text: "今日已用 / 每日上限" }),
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

    const setCol = h("section", { class: "ex-col" },
      h("div", { class: "ex-hd" }, h("span", { class: "ex-t", text: "设置" })),
      h("div", { class: "ex-lim", "data-dk": "max" },
        h("span", { class: "ex-ll" }, h("b", {}, h("span", { text: "伙伴上限" }), h("i", { class: "ex-dot" }))),
        maxStp.el,
      ),
      h("div", { class: "ex-fld ex-denyf", "data-dkp": "deny:" },
        h("span", { class: "ex-lb" },
          h("span", {}, h("span", { text: "禁止攻击的生物" }), h("i", { class: "ex-dot" })),
          resetBtn,
        ),
        chipBox,
        denyBox,
      ),
      quotaRow,
    );

    // 右栏：禁挖区域
    const addZoneBtn = h("button", { type: "button", class: "k-btn-ico ex-corner", "data-act": "zone-add", "data-tip": "添加禁挖区域", "aria-label": "添加禁挖区域", html: icon("plus") });
    addZoneBtn.addEventListener("click", () => ctx.run(() => openZoneDialog(null)));

    const zoneList = h("div", { class: "ex-list" });
    for (const z of draft.zones) {
      const delBtn = h("button", { type: "button", class: "k-btn-ico ex-rx", "data-tip": "删除区域", "aria-label": `删除禁挖区域 ${z.name}`, html: icon("trash") });
      delBtn.addEventListener("click", e => {
        e.stopPropagation();
        ctx.run(async () => {
          const ch = await ctx.wait(openModal({
            icon: "trash",
            danger: true,
            title: `删除禁挖区域「${z.name}」？`,
            body: h("div", { class: "k-dlg-body", text: "保存后，伙伴将可以在该区域内破坏或放置方块。" }),
            width: 380,
            buttons: [
              { key: "cancel", label: "取消" },
              { key: "ok", label: "删除区域", tone: "danger" },
            ],
          }).promise);
          if (ch !== "ok") return;
          draft.zones = draft.zones.filter(x => !sameCI(x.name, z.name));
          renderPane();
        });
      });
      const row = h("div", { class: "ex-zr", "data-zone": z.name, "data-dk": "zone:" + z.name.toLowerCase(), role: "button", tabindex: "0" },
        h("span", { class: "ex-av is-sm", html: icon("pick") }),
        h("div", { class: "ex-cm" },
          h("div", { class: "ex-c1" }, h("b", { class: "ex-mono", text: z.name }), h("span", { class: "ex-dim", text: dimName(z.dim) })),
          h("div", { class: "ex-c2 ex-mono", text: `(${z.min.join(", ")}) -> (${z.max.join(", ")})` }),
        ),
        h("i", { class: "ex-dot" }),
        delBtn,
      );
      row.addEventListener("click", () => ctx.run(() => openZoneDialog(z)));
      zoneList.appendChild(row);
    }
    const zoneScroll = h("div", { class: "ex-scroll" }, zoneList);
    const zoneBox = h("div", { class: "ex-scroll-box" + (draft.zones.length ? "" : " is-none") },
      zoneScroll,
      h("div", { class: "ex-none", text: "暂无禁挖区域" }),
    );
    scrolls.push(attachVScroll({ wrap: zoneScroll, list: zoneList }));

    const zoneCol = h("section", { class: "ex-col" },
      h("div", { class: "ex-hd", "data-dkp": "zone:" },
        h("span", { class: "ex-t", text: "禁挖区域" }),
        h("i", { class: "ex-dot" }),
        h("span", { class: "ex-n", text: String(draft.zones.length || "") }),
        addZoneBtn,
      ),
      zoneBox,
    );

    paneEl.className = "ex-pane is-g2";
    paneEl.replaceChildren(setCol, zoneCol);
    applyOffOverlay();
    paintDraftIndicators();
  }

  function renderInstPane() {
    const instInfo = view.install || {};
    const mods = instInfo.mods || [];
    const modRows = mods.map(m => {
      const [tone, lbl] = MOD_STATE[m.state] || MOD_STATE.missing;
      const line = m.version ? `已安装 ${m.version}` : (m.kind === "companion" ? `MineDeck 内置 ${m.want}` : `验证版本 ${m.want}`);
      return h("div", { class: "ex-mr", "data-mod": m.id },
        h("span", { class: "ex-av", html: icon(m.kind === "companion" ? "bot" : "package") }),
        h("div", { class: "ex-cm" },
          h("div", { class: "ex-c1" }, h("b", { text: m.name }), h("span", { class: "ex-tag " + tone, text: lbl })),
          h("div", { class: "ex-c2 ex-mono", text: line }),
        ),
      );
    });

    const replace = mods.some(m => (m.files || []).some(f => !f.keep));
    let strip = null;
    if (installing) {
      strip = h("div", { class: "ex-strip" },
        h("span", { class: "ex-si", html: icon("spinner", "k-spin") }),
        h("div", { class: "ex-stx" }, h("b", { text: "正在安装…" }), h("small", { text: "正在写入 mods 文件夹，请稍候" })),
      );
    } else if (!instInfo.needed) {
      strip = view.restart
        ? h("div", { class: "ex-strip is-warn" },
          h("span", { class: "ex-si", html: icon("warn") }),
          h("div", { class: "ex-stx" }, h("b", { text: "安装完成，重启服务器后生效" })),
        )
        : h("div", { class: "ex-strip is-ok" },
          h("span", { class: "ex-si", html: icon("check") }),
          h("div", { class: "ex-stx" }, h("b", { text: "所需模组均已安装" })),
        );
    } else {
      const btn = h("button", { type: "button", class: "k-btn k-btn-pri ex-btn-big", "data-act": "cp-install" },
        h("span", { html: icon("download") }).firstElementChild,
        h("span", { text: replace ? "更新" : "安装" }),
      );
      if (inst.status !== "stopped" && replace) {
        setHold(btn, "服务器运行中无法替换已占用的旧版文件，请先停止服务器。");
      } else {
        btn.addEventListener("click", () => ctx.run(async () => {
          installing = true;
          renderPane();
          try {
            await ctx.api.post(`/api/instances/${encodeURIComponent(inst.name)}/companion/install`);
            toast("伙伴模组已安装");
            await refreshView();
          } catch (e) {
            if (isLeft(e)) throw e;
            toastErr("安装伙伴模组失败", e);
          } finally {
            installing = false;
            if (root && root.isConnected) renderPane();
          }
        }));
      }
      strip = h("div", { class: "ex-strip" },
        h("span", { class: "ex-si", html: icon("download") }),
        h("div", { class: "ex-stx" },
          h("b", { text: "安装缺少的模组" }),
          h("small", { text: instInfo.download ? `需从 Modrinth 下载约 ${fmtMB(instInfo.download)}` : "无需下载" }),
        ),
        btn,
      );
    }

    const leftCol = h("section", { class: "ex-col" },
      h("div", { class: "ex-hd" }, h("span", { class: "ex-t", text: "安装" })),
      h("div", { class: "ex-mods" }, ...modRows),
      h("span", { class: "ex-grow" }),
      strip,
    );

    const copyBtn = h("button", { type: "button", class: "k-btn-ico ex-corner", "data-tip": "复制发给好友的说明", "aria-label": "复制给好友的说明", html: icon("copy") });
    copyBtn.addEventListener("click", () => ctx.run(async () => {
      if (await copyText(clientGuideText(), { trigger: copyBtn })) toast("已复制好友说明");
    }));

    const localHost = isLocalHost();
    const clientRows = (view.client || []).map(m => {
      const openDirBtn = m.required && !env.isLinux // Linux 上打不开服务器上的文件夹：不出这一颗（作者 12-16 定）
        ? (() => {
          const b = h("button", { type: "button", class: "k-btn-ico", "data-act": "cp-opendir", "aria-label": "打开 mods 文件夹", html: icon("folder") });
          if (!localHost) {
            setHold(b, "仅支持在运行 MineDeck 的电脑上打开文件夹");
          } else {
            setTip(b, "打开 mods 文件夹");
            b.addEventListener("click", () => ctx.run(async () => {
              try {
                await ctx.api.post(`/api/instances/${encodeURIComponent(inst.name)}/opendir?sub=mods`);
              } catch (e) {
                if (!isLeft(e)) toastErr("无法打开 mods 文件夹", e);
              }
            }));
          }
          return b;
        })()
        : null;
      return h("div", { class: "ex-mr is-sm" },
        h("div", { class: "ex-cm" },
          h("div", { class: "ex-c1" },
            h("b", { text: m.name }),
            h("span", { class: "ex-mono ex-ver", text: m.version }),
            h("span", { class: "ex-tag " + (m.required ? "is-acc" : ""), text: m.required ? "必需" : "无需安装" }),
          ),
        ),
        openDirBtn,
      );
    });

    const rightCol = h("section", { class: "ex-col" },
      h("div", { class: "ex-hd" }, h("span", { class: "ex-t", text: "好友的客户端" }), copyBtn),
      h("div", { class: "ex-mods" }, ...clientRows),
      h("span", { class: "ex-grow" }),
      h("div", { class: "ex-note" },
        h("span", { html: icon("info") }).firstElementChild,
        h("span", { text: "若服务器使用整合包，好友客户端需安装同一版本的整合包，仅安装上述模组无法进入。" }),
      ),
    );

    paneEl.className = "ex-pane is-g2";
    paneEl.replaceChildren(leftCol, rightCol);
    applyOffOverlay();
  }

  function renderPane() {
    clearScrolls();
    compRefs = null;
    paneStale = false;
    if (seg === "set") renderSetPane();
    else if (seg === "inst") renderInstPane();
    else renderCompsPane();
  }

  // 只发改过的项，禁打名单和禁挖区域按条加删：整份发过去会把别的窗口刚加的区域删掉、刚删的又存回来
  function changedFields(keys) {
    const p = {};
    if (keys.includes("max")) p.maxCompanions = draft.maxCompanions;
    const denyTouched = id => keys.includes("deny:" + id);
    const removeDeny = base.attackDeny.filter(denyTouched), addDeny = draft.attackDeny.filter(denyTouched);
    if (removeDeny.length) p.removeAttackDeny = removeDeny;
    if (addDeny.length) p.addAttackDeny = addDeny;
    const touched = z => keys.includes("zone:" + z.name.toLowerCase());
    const gone = base.zones.filter(touched), add = draft.zones.filter(touched); // 改过的一条是先删旧的、再加新的
    if (gone.length) p.removeZones = gone.map(z => z.name);
    if (add.length) p.addZones = add;
    return p;
  }

  async function saveDraft() {
    const keys = dirtyKeys();
    if (!keys.length) return true;
    const payload = changedFields(keys);
    const sent = structuredClone(draft);
    try {
      view = await ctx.api.put(`/api/instances/${encodeURIComponent(inst.name)}/companion/settings`, payload);
      writes++;
      base = makeDraftFromView(view);
      const now = draft;
      draft = {
        ...keepEdits(now, sent, base),
        attackDeny: keepListEdits(now.attackDeny, sent.attackDeny, base.attackDeny, id => id),
        zones: keepListEdits(now.zones, sent.zones, base.zones, z => z.name.toLowerCase()),
      };
      paintTopStatus();
      // 正在这一块的框里打字、存回来的又和页面上一样：不重画，免得把光标和还没添加的那几个字弄没
      if (paneEl.contains(document.activeElement) && document.activeElement.matches("input, textarea") && JSON.stringify(draft) === JSON.stringify(now)) paintDraftIndicators();
      else renderPane();
      toast("已保存 AI 伙伴设置");
      return true;
    } catch (e) {
      if (isLeft(e)) throw e;
      toastErr("保存 AI 伙伴设置失败", e);
      return false;
    }
  }

  function discardDraft() {
    if (!dirtyKeys().length) return;
    draft = JSON.parse(JSON.stringify(base));
    renderPane();
  }

  async function refreshView({ inPlace = false } = {}) {
    const at = writes;
    const v = await ctx.api.get(`/api/instances/${encodeURIComponent(inst.name)}/companion`);
    if (at !== writes) v.settings = view.settings;
    const wasClean = !savebar || savebar.dirty() === 0; // 正在存的时候也算有改动
    const shown = JSON.stringify(draft);
    view = v;
    if (wasClean && view.install && view.install.supported) {
      draft = makeDraftFromView(view);
      base = JSON.parse(JSON.stringify(draft));
    }
    paintTopStatus();
    if (inPlace) {
      if (seg === "comp" && compRefs) patchCompsPane();
      else if (seg === "set") {
        // 别处改了设置：设置页跟着重画。正在框里打字时先不画，免得把光标和没添加的那几个字弄没，下一次轮询再看
        if (JSON.stringify(draft) !== shown) paneStale = true;
        if (paneStale && !(paneEl.contains(document.activeElement) && document.activeElement.matches("input, textarea"))) renderPane();
      }
      return;
    }
    renderPane();
  }

  function ensureStatusPoll() {
    if (stopStatusPoll) { stopStatusPoll(); stopStatusPoll = null; }
    if (!view || !view.install || !view.install.supported) return;
    let skipFirst = true;
    stopStatusPoll = ctx.poll(async () => {
      if (skipFirst) {
        skipFirst = false;
        return;
      }
      try {
        await refreshView({ inPlace: true });
      } catch (e) {
        if (isLeft(e)) return;
      }
    }, 3000);
  }

  function renderPage() {
    if (!view.install || !view.install.supported) {
      if (stopStatusPoll) { stopStatusPoll(); stopStatusPoll = null; }
      ctx.el.replaceChildren(h("div", { class: "ex-state" },
        emptyState({
          icon: "bot",
          title: "暂不支持当前版本",
          subtitle: (view.install && view.install.reason) || "AI 伙伴仅支持 NeoForge 1.21.1 与 Forge 1.20.1",
        }),
      ));
      return;
    }

    masterSw = createSwitch({
      label: "AI 伙伴",
      checked: !!(view.settings && view.settings.enabled),
      disabled: modMissing() && !(view.settings && view.settings.enabled),
      reason: "请先安装伙伴模组后再开启。",
      tip: "开启后玩家可在聊天中使用「@伙伴名 指令」指挥伙伴",
      onChange: on => ctx.run(async () => {
        try {
          view = await ctx.api.put(`/api/instances/${encodeURIComponent(inst.name)}/companion/settings`, { enabled: on });
          writes++;
          paintTopStatus();
          applyOffOverlay();
          if (seg === "comp") patchCompsPane();
        } catch (e) {
          masterSw.setChecked(!on, { silent: true });
          if (isLeft(e)) throw e;
          toastErr("切换 AI 伙伴失败", e);
        }
      }),
    });

    linkSlot = h("span", {});
    gateSlot = h("span", {});

    segCtl = createSeg({
      size: "pill",
      label: "AI 伙伴视图",
      value: seg,
      options: [
        { value: "comp", label: "伙伴" },
        { value: "set", label: "设置" },
        { value: "inst", label: "安装" },
      ],
      onChange: v => ctx.run(() => {
        seg = v;
        renderPane();
      }),
    });

    const topBar = h("div", { class: "ex-top" },
      masterSw.el,
      linkSlot,
      gateSlot,
      h("span", { class: "ex-sp" }),
      segCtl.el,
    );

    paneEl = h("div", { class: "ex-pane" });
    savebar = createSavebar({
      ctx,
      dirty: () => dirtyKeys().length,
      save: saveDraft,
      discard: discardDraft,
    });

    root = h("div", { class: "ex ex-cpn" }, topBar, paneEl, savebar.el);
    ctx.el.replaceChildren(root);
    paintTopStatus();
    renderPane();
    ensureStatusPoll();
  }

  function renderLoading() {
    ctx.el.replaceChildren(h("div", { class: "ex-state" }, skeletonRows({ count: 5, widths: [64, 58, 72, 48, 60] })));
  }

  function renderError(err) {
    const node = errorState("无法加载 AI 伙伴", err, { onRetry: () => ctx.run(load) });
    if (node) ctx.el.replaceChildren(h("div", { class: "ex-state" }, node));
  }

  async function load() {
    renderLoading();
    try {
      view = await ctx.api.get(`/api/instances/${encodeURIComponent(inst.name)}/companion`);
      if (view.install && view.install.supported) {
        seg = view.install.needed ? "inst" : "comp";
        draft = makeDraftFromView(view);
        base = JSON.parse(JSON.stringify(draft));
      }
      loaded = true;
      renderPage();
    } catch (e) {
      if (isLeft(e)) return;
      renderError(e);
    }
  }

  ctx.run(load);

  return {
    onInstUpdate(nextInst, nextLocal) {
      const prev = inst && inst.status;
      const prevLocal = local;
      inst = nextInst;
      if (typeof nextLocal === "boolean") local = nextLocal;
      if (loaded && (prev !== (inst && inst.status) || prevLocal !== local)) {
        ctx.run(() => refreshView({ inPlace: prevLocal === local }));
      }
    },
    destroy() {
      if (stopStatusPoll) { stopStatusPoll(); stopStatusPoll = null; }
      clearScrolls();
      closeMenu({ instant: true });
      hideTip();
      if (segCtl) { segCtl.destroy(); segCtl = null; }
      if (savebar) { savebar.destroy(); savebar = null; }
    },
  };
}
