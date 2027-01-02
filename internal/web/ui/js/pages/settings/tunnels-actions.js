// 绑定、撤销和删除由发起操作的一方负责收尾。离开页面只取消订阅，已确认的写请求仍须按顺序做完。
import { api } from "../../core/api.js";
import { h } from "../../core/dom.js";
import { confirm } from "../../kit/confirm.js";
import { setHold } from "../../kit/hold.js";
import { openMenu } from "../../kit/menu.js";
import { createSwitch } from "../../kit/switch.js";
import { setTip, showTip } from "../../kit/tip.js";
import { toast, toastErr } from "../../kit/toast.js";
import { icon } from "../../lib/icons.js";
import { platformTunnelBlock } from "../../parts/platform-tunnel.js";
import { platIn, providers, proxyKey } from "./tunnels-platform.js";

const pending = new Map();
const listeners = new Set();
const changes = {
  subscribe(fn) {
    listeners.add(fn);
    return () => listeners.delete(fn);
  },
};
// 页面更新出错也不能打断已确认的整组删除。
const publish = change => listeners.forEach(fn => {
  try { fn(change); } catch (e) { reportError(e); }
});
const key = t => t.id ? "local:" + t.id : proxyKey(t);
const path = t => "/api/tunnels/" + encodeURIComponent(t.id);
const kind = t => t.purpose === "voice" ? "voice" : "game";
const label = t => kind(t) === "voice" ? "语音" : "游戏";
const busyBind = "正在绑定另一条隧道，请稍候";

function occupy(group, job) {
  if (group.some(t => pending.has(key(t)))) return null;
  for (const t of group) pending.set(key(t), job);
  publish();
  return () => {
    for (const t of group) {
      if (pending.get(key(t)) === job) pending.delete(key(t));
    }
    publish();
  };
}

async function undoBinding(t, imported) {
  const release = occupy([t], { action: "undo" });
  if (!release) {
    toastErr("撤销绑定失败", "该隧道正在进行其他操作，本次未撤销");
    return;
  }
  try {
    // 提示可能还在，另一页却已经给这条隧道换了服务器或用途，不能撤销别人的修改。
    const now = (await api.get("/api/tunnels") || []).find(x => x.id === t.id);
    if (!now || now.boundInstance !== t.boundInstance || keyOfTarget(now) !== keyOfTarget(t)) {
      toastErr("撤销绑定失败", "该隧道已变更或删除，请刷新后查看");
      return;
    }
    const fields = { boundInstance: "", autoStart: false };
    if (imported) await api.del(path(t));
    else await api.put(path(t), fields);
    publish({ t, local: imported ? null : { ...now, ...fields } });
  } catch (e) {
    toastErr("撤销绑定失败", e);
  } finally {
    release();
  }
}

const keyOfTarget = t => `${proxyKey(t)}:${kind(t)}`;

async function bind(t, server) {
  const release = occupy([t], { action: "bind", server: server.name, kind: kind(t) });
  if (!release) return;
  try {
    const boundInstance = server.name;
    let local;
    if (t.id) {
      const fields = { boundInstance, autoStart: false };
      await api.put(path(t), fields);
      local = { ...t, ...fields };
    } else {
      const res = await api.post(`/api/accounts/${t.provider}/tunnels/import`, {
        account: t.account, proxyId: t.proxyId, purpose: kind(t), boundInstance,
        localPort: kind(t) === "voice" ? 0 : Number(server.port) || 0,
      });
      local = res.tunnel;
    }
    publish({ t, local });
    toast(`已绑定到「${boundInstance}」`, {
      actions: [{
        label: "撤销", aria: `撤销将「${t.name}」绑定到「${boundInstance}」`, close: true,
        onClick: () => undoBinding(local, !t.id),
      }],
    });
  } catch (e) {
    toastErr("绑定隧道失败", e);
    publish({ t, error: e });
  } finally {
    release();
  }
}

async function remove(plan) {
  const release = occupy(plan.map(x => x.t), { action: "del" });
  if (!release) return;
  try {
    for (const { t, url, remote } of plan) {
      try {
        await api.del(url);
      } catch (e) {
        toastErr("删除隧道失败", e);
        publish({ t, error: e });
        break;
      }
      // 每一步确认后立即收起该行。下一条失败时，前面的结果仍然有效。
      publish({ t, local: null, removed: remote });
    }
  } finally {
    release();
  }
}

export function createTunnelActions(ctx, st, platform, onChange) {
  ctx.sub(changes, onChange);
  let menu = null;

  function current(t) {
    if (t.id) return st.tuns.find(x => x.id === t.id);
    const row = platform.lookup(t);
    if (!row || t.account !== row.account || st.tuns.some(x => proxyKey(x) === proxyKey(t))) return null;
    return row;
  }

  function groupFor(t) {
    if (!t.id || !t.boundInstance || kind(t) === "voice") return [t];
    const voice = st.tuns.find(x => x.provider === t.provider && x.boundInstance === t.boundInstance && kind(x) === "voice");
    return voice ? [voice, t] : [t];
  }

  const running = t => t.running || t.starting || st.runPending.has(t.id);
  function deleteReason(t) {
    const group = groupFor(t);
    if (group.some(running)) return "请先停止隧道，再删除";
    if (group.length > 1 && pending.get(key(group[0]))?.action === "del") return "正在删除关联的语音隧道，请稍候";
    if (group.some(x => pending.has(key(x)))) return "正在处理该隧道，请稍候";
    return "";
  }

  function bindReason(t) {
    if (!t) return "该隧道已变更或删除，请刷新后查看";
    if (running(t)) return "请先停止隧道，再绑定到服务器";
    if (t.boundInstance) return "该隧道已绑定服务器，请刷新后查看";
    if (pending.has(key(t))) return "正在处理该隧道，请稍候";
    const row = t.id ? platform.lookup(t) : t;
    return row ? platformTunnelBlock(row, true) : "";
  }

  function serverReason(t, server) {
    const reason = bindReason(t);
    if (reason) return reason;
    if (!server) return "服务器不存在";
    if (st.tuns.some(x => x.boundInstance === server.name && kind(x) === kind(t))) {
      return `该服务器已绑定${label(t)}隧道（每台服务器最多绑定游戏、语音隧道各一条）`;
    }
    for (const job of pending.values()) {
      if (job.server === server.name && job.kind === kind(t)) return busyBind;
    }
    const port = platform.lookup(t)?.localPort;
    if (kind(t) === "game" && port && server.port && Number(port) !== Number(server.port)) {
      return `服务器端口为 ${server.port}，与隧道的本地端口 ${port} 不一致；请先在平台将本地端口改为 ${server.port}`;
    }
    return "";
  }

  function openBind(t, anchor) {
    const names = st.serversList.map(s => s.name);
    const server = name => st.serversList.find(s => s.name === name);
    const state = name => {
      const reason = serverReason(current(t), server(name));
      return { disabled: !!reason, reason };
    };
    const items = names.map(name => ({
      label: name, sub: String(server(name).port || ""), ...state(name),
      onSelect: () => {
        const item = current(t), target = server(name);
        const why = serverReason(item, target);
        if (why) showTip(anchor, why);
        else bind(item, target);
      },
    }));
    if (!items.length) items.push({ label: "暂无服务器", disabled: true });
    const popup = openMenu(anchor, [{ header: "绑定到" }, ...items], {
      align: "right", minWidth: 208, onClose: () => { menu = null; },
    });
    if (popup) menu = () => {
      if (!anchor.isConnected || !current(t)) popup.close();
      else names.forEach((name, i) => popup.setItem(i, state(name)));
    };
  }

  async function askDelete(t) {
    if (!t || deleteReason(t)) return;
    const p = t.provider;
    if (!t.id) {
      const choice = await ctx.wait(confirm({
        title: `删除${platIn(p)}上的隧道「${t.name}」？`,
        body: "此隧道将从平台删除，且无法恢复。如有其他设备或官方客户端正在使用，连接将会断开。",
        okText: "删除隧道", danger: true, icon: "trash",
      }));
      if (choice !== "ok") return;
      // 确认框打开后账户可能已换过，始终带列出这一行时的标记。
      const url = `/api/accounts/${p}/tunnels/${encodeURIComponent(t.proxyId)}?account=${encodeURIComponent(t.account)}`;
      return remove([{ t, url, remote: true }]);
    }

    const group = groupFor(t);
    const voice = group.length > 1 ? group[0] : null;
    const account = platform.by[p]?.account;
    let sw = null;
    let body = voice ? `关联的语音隧道「${voice.name}」也将一并删除。` : "";
    if (platform.missing(t)) {
      body += `当前连接的${platIn(p)}账户下没有这条隧道，此次删除仅移除本地记录。`;
    } else if (platform.connected(p)) {
      sw = createSwitch({
        label: `同时删除${platIn(p)}上的这${voice && !platform.missing(voice) ? "两" : ""}条隧道`,
        checked: true,
        tip: `关闭时仅移除本地记录，${platIn(p, "")}上的隧道将保留，并列入「平台上的其他隧道」。`,
      });
    } else if (providers.includes(p)) {
      body += st.accounts[p]?.state !== "connected"
        ? `${platIn(p, "")}账户未连接，此次删除仅移除本地的隧道记录；平台上的这条隧道需登录官网自行删除。`
        : `局域网访问时仅移除本地的隧道记录；${platIn(p, "")}上的这条隧道需在本机或登录官网自行删除。`;
    }
    const missing = group.map(platform.missing);
    const choice = await ctx.wait(confirm({
      title: `删除${label(t)}隧道「${t.name}」？`, body, extra: sw?.el,
      okText: "删除隧道", danger: true, icon: "trash",
    }));
    if (choice !== "ok") return;
    const now = current(t), latest = now ? groupFor(now) : [];
    if (latest.length !== group.length || latest.some((x, i) => x.id !== group[i].id ||
        x.boundInstance !== group[i].boundInstance || keyOfTarget(x) !== keyOfTarget(group[i])) ||
        (sw?.checked && account && account !== platform.by[p]?.account)) {
      toastErr("删除隧道失败", "隧道或账户状态已变更，本次未删除，请刷新后查看");
      return;
    }
    const why = deleteReason(now);
    if (why) {
      toastErr("删除隧道失败", why);
      return;
    }
    const both = sw?.checked && platform.connected(p) && !platform.missing(now);
    return remove(latest.map((x, i) => {
      const remote = both && !missing[i] && !platform.missing(x);
      // 本机删除接口使用本机编号。保留发出时的标记，仅用于核对返回时正在显示的列表。
      return { t: { ...x, account: platform.by[p]?.account }, url: path(x) + (remote ? "/with-platform" : ""), remote };
    }));
  }

  // 按钮和菜单锚点保留在原处。即使筛选切走后又切回来，也能按正在执行的操作恢复图标。
  function makeButton(action, t) {
    const del = action === "del";
    const btn = h("button", {
      type: "button", class: del ? "k-btn-ico" : "k-btn k-btn-sm", "data-a": action,
      "aria-haspopup": del ? undefined : "menu", "aria-expanded": del ? undefined : "false",
      onclick: () => {
        const item = current(btn._tunnel);
        if (!item || pending.has(key(item))) return;
        if (del) ctx.run(() => askDelete(item));
        else openBind(item, btn);
      },
    });
    updateButton(btn, t);
    return btn;
  }

  function updateButton(btn, t) {
    btn._tunnel = t;
    const del = btn.dataset.a === "del";
    const busy = pending.get(key(t))?.action === btn.dataset.a;
    const why = busy ? "" : del ? deleteReason(t) : bindReason(t);
    const sig = JSON.stringify([busy, why, t.name]);
    if (btn._state === sig) return;
    btn._state = sig;
    if (busy !== btn.hasAttribute("aria-busy") || !btn.childNodes.length) {
      if (busy) btn.setAttribute("aria-busy", "true");
      else btn.removeAttribute("aria-busy");
      if (busy || del) btn.innerHTML = busy ? icon("spinner", "k-spin") : icon("trash");
      else btn.textContent = "绑定到…";
    }
    btn.setAttribute("aria-label", (del ? "删除隧道 " : "绑定隧道 ") + t.name);
    setHold(btn, why);
    if (!why) setTip(btn, busy ? (del ? "正在删除…" : "正在绑定…") : del ? "删除" : "");
  }

  return {
    makeButton,
    update(row, t) {
      for (const btn of row.querySelectorAll('[data-a="bind"],[data-a="del"]')) updateButton(btn, t);
    },
    updateMenu: () => menu?.(),
    deleting: t => pending.get(key(t))?.action === "del",
  };
}
