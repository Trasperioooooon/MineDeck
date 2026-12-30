// 服务器详情页 · 玩家标签（design-system/redesign/detail-players.js、B4-05 / B4-06）。
// 四栏并排（在线玩家、管理员 OP、封禁名单、白名单），对接 GET/POST /api/instances/{name}/players、
// PUT .../properties（white-list）与运行中 POST .../command（whitelist on/off）。

import { isLeft } from "../../core/api.js";
import { h } from "../../core/dom.js";
import { curve, ms, reduced } from "../../core/motion.js";
import { busyWhile, spinWhile } from "../../kit/busy.js";
import { confirm } from "../../kit/confirm.js";
import { setHold } from "../../kit/hold.js";
import { attachVScroll } from "../../kit/scroll.js";
import { shake } from "../../kit/shake.js";
import { errorState, skeletonRows } from "../../kit/states.js";
import { removeRow } from "../../kit/swap.js";
import { createSwitch } from "../../kit/switch.js";
import { setTip } from "../../kit/tip.js";
import { toastErr } from "../../kit/toast.js";
import { icon } from "../../lib/icons.js";

export const styles = ["pages/inst-players.css"];

const NAME_OK = /^[A-Za-z0-9_]{1,16}$/;
const NAME_NEED = "请输入玩家名";
const NAME_BAD = "玩家名需为 1～16 位字母、数字或下划线";
const WL_TIP = "开启后仅白名单内的玩家可进入（管理员不受限制）；关闭后任何知道地址的玩家均可进入";

const COLS = {
  ops: { title: "管理员 OP", add: "设为管理员", rm: "取消管理员", addAct: "op", rmAct: "deop", rmLabel: n => `取消 ${n} 的管理员权限` },
  ban: { title: "封禁名单", add: "封禁玩家", rm: "解除封禁", addAct: "ban", rmAct: "pardon", rmLabel: n => `解除 ${n} 的封禁` },
  wl: { title: "白名单", add: "加入白名单", rm: "移出白名单", addAct: "whitelist-add", rmAct: "whitelist-remove", rmLabel: n => `将 ${n} 移出白名单` },
};

const same = (a, b) => String(a || "").toLowerCase() === String(b || "").toLowerCase();
const hasName = (arr, n) => arr.some(x => same(x, n));
const nameOf = x => (typeof x === "string" ? x : (x && x.name) || "").trim();
const nameWhy = v => (!v ? NAME_NEED : NAME_OK.test(v) ? "" : NAME_BAD);

/** MC 26.3 起服务端未写 white-list 时默认开启白名单，此前默认关闭（匹配 inst.DefaultWhitelistOn）。 */
function defaultWhitelistOn(mc) {
  const m = String(mc || "").match(/^(\d+)\.(\d+)/);
  if (!m) return false;
  const maj = Number(m[1]), min = Number(m[2]);
  return maj > 26 || (maj === 26 && min >= 3);
}

export function mount(ctx, shell) {
  const instName = shell.name;
  const encName = encodeURIComponent(instName);
  let inst = shell.getInst();

  let state = { online: [], ops: [], ban: [], wl: [], wlOn: false, wlSet: true };
  let firstLoaded = false;
  const busyOps = new Set(); // 按操作键防连点（二.14）
  let wlBusy = false;
  let wlSaving = false; // 正在保存的白名单开关值，wlBusy 为真时有效
  const vscrolls = new Map();
  let grid = null;
  let wlCol = null;
  let wlSwitch = null;

  const isRunning = () => !!(inst && inst.status === "running");
  const wlTipText = () => WL_TIP + (state.wlSet ? "" : "\nserver.properties 尚未写入此项，当前显示服务端默认值");

  function destroyScrolls() {
    for (const s of vscrolls.values()) s.destroy();
    vscrolls.clear();
  }

  function listElOf(k) { return grid ? grid.querySelector(`[data-pl-lw="${k}"] .pl-list`) : null; }
  function lwElOf(k) { return grid ? grid.querySelector(`[data-pl-lw="${k}"]`) : null; }
  function rowElOf(k, name) {
    const l = listElOf(k);
    if (!l) return null;
    return [...l.querySelectorAll(".pl-row")].find(r => same(r.dataset.plName, name)) || null;
  }

  function updateCount(k) {
    if (!grid) return;
    const c = grid.querySelector(`[data-pl-col="${k}"] .pl-n`);
    if (c) c.textContent = state[k].length ? String(state[k].length) : "";
    const lw = lwElOf(k);
    if (lw) lw.classList.toggle("is-none", state[k].length === 0);
  }

  function syncOpCrown(name) {
    const row = rowElOf("online", name);
    if (!row) return;
    const btn = row.querySelector(".pl-op");
    if (!btn) return;
    const op = hasName(state.ops, name);
    btn.classList.toggle("is-on", op);
    btn.setAttribute("aria-pressed", String(op));
    setTip(btn, op ? "取消管理员" : "设为管理员");
    btn.innerHTML = icon(op ? "crownOn" : "crown");
  }

  function flashRow(k, name) {
    const row = rowElOf(k, name);
    if (!row) return;
    row.scrollIntoView({ block: "nearest", behavior: reduced() ? "instant" : "smooth" });
    row.classList.remove("is-flash");
    void row.offsetWidth;
    row.classList.add("is-flash");
  }

  function buildOnlineRow(name) {
    const op = hasName(state.ops, name);
    const run = isRunning();
    const opBtn = h("button", {
      type: "button",
      class: "pl-ib pl-op" + (op ? " is-on" : ""),
      "aria-pressed": String(op),
      "aria-label": `${name} 是管理员`,
      "data-tip": op ? "取消管理员" : "设为管理员",
      html: icon(op ? "crownOn" : "crown"),
      onclick: () => ctx.run(() => runPlayerOp(hasName(state.ops, name) ? "deop" : "op", name)),
    });
    const banBtn = h("button", {
      type: "button",
      class: "pl-ib pl-ban",
      "aria-label": `封禁 ${name}`,
      "data-tip": "封禁玩家",
      html: icon("ban"),
      onclick: () => ctx.run(() => confirmAction("ban", name)),
    });
    const kickBtn = h("button", {
      type: "button",
      class: "pl-ib pl-kick",
      "aria-label": `踢出 ${name}`,
      "data-tip": run ? "踢出玩家" : "仅服务器运行中可踢出玩家",
      html: icon("kick"),
      onclick: () => ctx.run(() => confirmAction("kick", name)),
    });
    if (!run) setHold(kickBtn, "仅服务器运行中可踢出玩家");
    return h("div", { class: "pl-row", "data-pl-name": name },
      h("span", { class: "pl-nm", text: name }),
      opBtn,
      banBtn,
      kickBtn,
    );
  }

  function buildListRow(k, name) {
    const cfg = COLS[k];
    return h("div", { class: "pl-row", "data-pl-name": name },
      h("span", { class: "pl-nm", text: name }),
      h("button", {
        type: "button",
        class: "pl-ib pl-x",
        "aria-label": cfg.rmLabel(name),
        "data-tip": cfg.rm,
        html: icon("x"),
        onclick: () => ctx.run(() => runPlayerOp(cfg.rmAct, name)),
      }),
    );
  }

  async function confirmAction(action, name, run = runPlayerOp) {
    const isKick = action === "kick";
    const on = isRunning() && hasName(state.online, name);
    const body = isKick
      ? `${name} 将被断开连接，之后仍可重新进入服务器。`
      : on
        ? `${name} 将被踢出服务器并加入封禁名单，解除封禁前无法进入。`
        : `${name} 将加入封禁名单，解除封禁前无法进入服务器。`;
    const choice = await ctx.wait(confirm({
      title: `${isKick ? "踢出" : "封禁"} ${name}？`,
      body,
      icon: isKick ? "kick" : "ban",
      danger: true,
      width: 400,
      okText: isKick ? "踢出" : "封禁",
      cancelText: "取消",
    }));
    if (choice === "ok") await run(action, name);
  }

  async function runPlayerOp(action, name) {
    const key = `${action}:${String(name || "").toLowerCase()}`;
    if (busyOps.has(key)) return;
    busyOps.add(key);
    try {
      await ctx.api.post(`/api/instances/${encName}/players`, { action, player: name });
      await applyOptimistic(action, name);
      shell.refreshNoWait();
    } catch (e) {
      if (isLeft(e)) throw e;
      toastErr("玩家操作失败", e);
    } finally {
      busyOps.delete(key);
    }
  }

  async function applyOptimistic(action, name) {
    const put = k => {
      if (hasName(state[k], name)) { flashRow(k, name); return false; }
      state[k].push(name);
      const l = listElOf(k);
      if (l) {
        const row = buildListRow(k, name);
        l.appendChild(row);
        if (!reduced() && typeof row.animate === "function") {
          row.animate(
            [{ opacity: 0, transform: "translateY(5px)" }, { opacity: 1, transform: "none" }],
            { duration: ms("--dur-in") || 220, easing: curve("--ease-out"), fill: "backwards" },
          );
        }
        l.scrollTo({ top: l.scrollHeight, behavior: reduced() ? "instant" : "smooth" });
      }
      updateCount(k);
      const s = vscrolls.get(k);
      if (s) s.paint();
      return true;
    };
    const pull = async k => {
      state[k] = state[k].filter(x => !same(x, name));
      const row = rowElOf(k, name);
      updateCount(k);
      if (row) await removeRow(row, { slide: 32, gap: 2 });
      const s = vscrolls.get(k);
      if (s) s.paint();
    };

    if (action === "whitelist-add") put("wl");
    else if (action === "whitelist-remove") await pull("wl");
    else if (action === "op") { put("ops"); syncOpCrown(name); }
    else if (action === "deop") { await pull("ops"); syncOpCrown(name); }
    else if (action === "ban") {
      put("ban");
      if (hasName(state.online, name)) await pull("online");
    } else if (action === "pardon") await pull("ban");
    else if (action === "kick") {
      if (hasName(state.online, name)) await pull("online");
    }
  }

  async function toggleWhitelist(nextOn) {
    // 上一次还没存完：这一次不存。开关自己已经切换了显示，拨回正在保存的那个值，否则界面停在没有保存的状态上。
    // 不照 state.wlOn 拨：保存途中重读名单可能把它改成保存以前的旧值
    if (wlBusy) {
      if (wlSwitch) wlSwitch.setChecked(wlSaving, { silent: true });
      return;
    }
    wlBusy = true;
    wlSaving = nextOn;
    const prev = state.wlOn;
    state.wlOn = nextOn;
    state.wlSet = true;
    if (wlCol) wlCol.classList.toggle("is-wl-off", !nextOn);
    if (wlSwitch) setTip(wlSwitch.el, wlTipText());
    try {
      await ctx.api.put(`/api/instances/${encName}/properties`, {
        pairs: [{ key: "white-list", value: nextOn ? "true" : "false" }],
      });
      if (isRunning()) {
        await ctx.api.post(`/api/instances/${encName}/command`, { cmd: nextOn ? "whitelist on" : "whitelist off" });
      }
      shell.refreshNoWait();
    } catch (e) {
      if (isLeft(e)) throw e;
      state.wlOn = prev;
      if (wlSwitch) wlSwitch.setChecked(prev, { silent: true });
      if (wlCol) wlCol.classList.toggle("is-wl-off", !prev);
      toastErr("无法切换白名单开关", e);
    } finally {
      wlBusy = false;
    }
  }

  function buildAddBox(k) {
    const cfg = COLS[k];
    const inp = h("input", {
      type: "text",
      maxlength: "16",
      placeholder: "输入玩家名，回车添加",
      autocomplete: "off",
      spellcheck: "false",
      "aria-label": `${cfg.add}（输入玩家名）`,
    });
    const msg = h("span", { class: "pl-msg", text: "玩家名不合法", "data-tip": "1～16 位字母、数字或下划线" });
    const plus = h("button", {
      type: "button",
      class: "pl-ib pl-plus",
      "aria-label": cfg.add,
      "aria-disabled": "true",
      "data-tip": NAME_NEED,
      html: icon("plus"),
    });
    const box = h("label", { class: "pl-add", "data-pl-add": k }, inp, msg, plus);

    const paintPlus = () => {
      const why = nameWhy(inp.value.trim());
      if (why) plus.setAttribute("aria-disabled", "true");
      else plus.removeAttribute("aria-disabled");
      setTip(plus, why || cfg.add);
    };

    // 服务器停着、开着正版验证时，后端要先向 Mojang 查这个人的 UUID（最多 15 秒）才回话，加号转着。
    // 接着加下一个名字的不用等，照样发，最后一个查完才停
    const adding = new Set();
    const add = (action, name) => {
      const job = runPlayerOp(action, name).finally(() => adding.delete(job));
      adding.add(job);
      busyWhile(plus, async () => { while (adding.size) await Promise.allSettled(adding); }); // 已经转着的直接返回
      return job;
    };
    const submit = () => {
      const v = inp.value.trim();
      const why = nameWhy(v);
      inp.focus();
      if (why) {
        msg.textContent = v ? "玩家名不合法" : NAME_NEED;
        setTip(msg, v ? "1～16 位字母、数字或下划线" : "");
        box.classList.add("is-bad");
        shake(box);
        return;
      }
      inp.value = "";
      box.classList.remove("has-val", "is-bad");
      paintPlus();
      if (hasName(state[k], v)) {
        flashRow(k, v);
        return;
      }
      if (k === "ban") ctx.run(() => confirmAction("ban", v, add));
      else ctx.run(() => add(cfg.addAct, v));
    };

    inp.addEventListener("input", () => {
      box.classList.remove("is-bad");
      box.classList.toggle("has-val", !!inp.value.trim());
      paintPlus();
    });
    inp.addEventListener("keydown", e => {
      if (e.isComposing || e.keyCode === 229) return;
      if (e.key === "Enter") { e.preventDefault(); submit(); }
    });
    plus.addEventListener("click", e => {
      e.preventDefault();
      submit();
    });
    return box;
  }

  function renderGrid() {
    destroyScrolls();
    const makeCol = (k, headChildren, emptyText, withAdd) => {
      const list = h("div", { class: "pl-list" }, ...state[k].map(n => (k === "online" ? buildOnlineRow(n) : buildListRow(k, n))));
      const lw = h("div", { class: "pl-lw" + (state[k].length ? "" : " is-none"), "data-pl-lw": k },
        list,
        h("div", { class: "pl-none", text: emptyText }),
      );
      const col = h("section", {
        class: "pl-col" + (k === "wl" && !state.wlOn ? " is-wl-off" : ""),
        "data-pl-col": k,
      },
        h("div", { class: "pl-hd" }, ...headChildren),
        lw,
        withAdd ? buildAddBox(k) : null,
      );
      vscrolls.set(k, attachVScroll({ wrap: lw, list }));
      return col;
    };

    const rfBtn = h("button", {
      type: "button",
      class: "pl-ib pl-rf",
      "aria-label": "刷新玩家列表",
      "data-tip": "刷新",
      html: icon("refresh"),
      onclick: () => ctx.run(() => spinWhile(rfBtn, loadPlayers)),
    });

    wlSwitch = createSwitch({
      label: "白名单",
      checked: state.wlOn,
      tip: wlTipText(),
      onChange: on => ctx.run(() => toggleWhitelist(on)),
    });

    const onlineCol = makeCol("online", [h("span", { class: "pl-t", text: "在线玩家" }), rfBtn], "暂无玩家在线", false);
    const opsCol = makeCol("ops", [h("span", { class: "pl-t", text: COLS.ops.title }), h("span", { class: "pl-n", text: state.ops.length ? String(state.ops.length) : "" })], "空", true);
    const banCol = makeCol("ban", [h("span", { class: "pl-t", text: COLS.ban.title }), h("span", { class: "pl-n", text: state.ban.length ? String(state.ban.length) : "" })], "空", true);
    wlCol = makeCol("wl", [wlSwitch.el, h("span", { class: "pl-n", text: state.wl.length ? String(state.wl.length) : "" })], "空", true);

    // 顺序（作者 11-28 定）：在线玩家、管理员 OP、封禁名单、白名单
    grid = h("div", { class: "pl" }, onlineCol, opsCol, banCol, wlCol);
    ctx.el.replaceChildren(grid);
  }

  function patchGrid() {
    if (!grid || !grid.isConnected) {
      renderGrid();
      return;
    }
    for (const k of ["online", "ops", "ban", "wl"]) {
      const list = listElOf(k);
      if (list) {
        list.replaceChildren(...state[k].map(n => (k === "online" ? buildOnlineRow(n) : buildListRow(k, n))));
      }
      updateCount(k);
      const s = vscrolls.get(k);
      if (s) s.paint();
    }
    if (wlCol) wlCol.classList.toggle("is-wl-off", !state.wlOn);
    if (wlSwitch) {
      wlSwitch.setChecked(state.wlOn, { silent: true });
      setTip(wlSwitch.el, wlTipText());
    }
  }

  async function loadPlayers() {
    try {
      const data = await ctx.api.get(`/api/instances/${encName}/players`);
      const wlRaw = data ? data.whitelistOn : null;
      const wlSet = typeof wlRaw === "boolean";
      const wlOn = wlSet ? wlRaw : defaultWhitelistOn(inst && inst.mc);
      state = {
        online: (Array.isArray(data && data.online) ? data.online : []).map(nameOf).filter(Boolean).sort((a, b) => a.localeCompare(b)),
        ops: (Array.isArray(data && data.ops) ? data.ops : []).map(nameOf).filter(Boolean),
        ban: (Array.isArray(data && data.banned) ? data.banned : []).map(nameOf).filter(Boolean),
        wl: (Array.isArray(data && data.whitelist) ? data.whitelist : []).map(nameOf).filter(Boolean),
        wlOn,
        wlSet,
      };
      firstLoaded = true;
      if (grid && grid.isConnected) patchGrid();
      else renderGrid();
    } catch (e) {
      if (isLeft(e)) return;
      if (!firstLoaded) {
        const node = errorState("无法加载玩家名单", e, { onRetry: loadPlayers });
        if (node) ctx.el.replaceChildren(node);
      } else {
        toastErr("无法刷新玩家名单", e);
      }
    }
  }

  ctx.el.replaceChildren(skeletonRows({ count: 6, widths: [60, 48, 52, 44, 58, 42] }));
  ctx.run(loadPlayers);

  return {
    onInstUpdate(nextInst) {
      const prevStatus = inst ? inst.status : "";
      inst = nextInst;
      if ((inst && inst.status) !== prevStatus && firstLoaded) {
        ctx.run(loadPlayers);
      }
    },
    destroy() {
      destroyScrolls();
    },
  };
}
