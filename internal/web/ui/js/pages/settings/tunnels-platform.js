// 概览和平台列表同时取，分别显示。每家平台独立记录请求次序与账户标记。
import { isLeft } from "../../core/api.js";
import { ms } from "../../core/motion.js";
import { toastErr } from "../../kit/toast.js";

export const PLAT = { openfrp: "OpenFrp", natfrp: "樱花穿透", custom: "自建 frps" };
export const providers = ["openfrp", "natfrp"];
export const platIn = (k, l = " ", r = " ") =>
  (/^[A-Za-z0-9]/.test(PLAT[k] || "") ? l : "") + (PLAT[k] || k) + (/[A-Za-z0-9]$/.test(PLAT[k] || "") ? r : "");

// 不转成 Number，避免大编号丢失精度。只去掉数字前的零和首尾空白。
const proxyID = id => String(id ?? "").trim().replace(/^0+(?=\d)/, "");
export const proxyKey = t => `${t.provider}:${proxyID(t.proxyId)}`;

function empty() {
  return { account: "", rows: null, missing: new Set(), error: "", slow: false, last: 0, read: 0, status: 0 };
}

// 两家平台的凭据可能在同一轮读取中同时失效。重新获取账户状态都失败时只提示一次。
function statusReporter() {
  let reported = false;
  return e => {
    if (!reported) toastErr("读取穿透平台账户状态失败", e);
    reported = true;
  };
}

export function createPlatforms(ctx, st, { paintCard, paintTunnels, scheduleAuthPoll, fallbackLinks, deleting }) {
  const by = { openfrp: empty(), natfrp: empty() };
  const connected = p => st.canManage && providers.includes(p) && st.accounts[p]?.state === "connected";

  // 断开、更换密钥和权限变化时，原来的读和随后才回来的连接状态都作废。
  function reset(p) {
    by[p] = empty();
    st.ov[p] = { loading: false, data: null, err: "" };
  }

  function connection(p, status) {
    reset(p);
    st.accounts[p] = status || { state: "none" };
    st.acctFirst = false;
    paintCard(p);
    paintTunnels(false);
    // 新连接在后端已清空这家平台的缓存。
    if (connected(p)) return pull(p);
    if (p === "openfrp") scheduleAuthPoll();
  }

  // 两家共用一个状态接口。只应用这一次要核对的那几家，避免轮询授权时覆盖另一张卡的编辑。
  async function loadAccounts(which = providers, {
    refresh = false, manual = false, poll = false, recover = false, reportStatus = statusReporter(),
  } = {}) {
    const requests = which.map(p => ({ p, slot: by[p], id: ++by[p].status }));
    const current = ({ p, slot, id }) => slot === by[p] && slot.status === id;
    let res;
    try {
      res = await ctx.api.get("/api/accounts");
    } catch (e) {
      if (isLeft(e)) return;
      const valid = requests.filter(current);
      if (!valid.length) return;
      if (poll) {
        scheduleAuthPoll();
        return;
      }
      if (st.acctFirst || manual || recover) reportStatus(e);
      st.acctFirst = false;
      for (const { p, slot } of valid) {
        slot.slow = false;
        if (st.canManage && !slot.rows) slot.error = e.hint || e.raw || "获取失败";
        st.ov[p].loading = false;
        st.ov[p].err = slot.error;
        paintCard(p);
      }
      paintTunnels(false);
      return;
    }
    const valid = requests.filter(current);
    if (!valid.length) return;
    const first = st.acctFirst;
    st.acctFirst = false;
    st.accounts.links = res.links || fallbackLinks;
    await Promise.all(valid.map(({ p }) => {
      const status = res[p] || { state: "none" };
      const changed = st.accounts[p]?.state !== status.state;
      if (changed || !st.canManage || status.state !== "connected") reset(p);
      by[p].last = Date.now();
      st.accounts[p] = status;
      if (changed || first || recover) paintCard(p);
      if (p === "openfrp") scheduleAuthPoll();
      paintTunnels(false);
      if (connected(p)) return pull(p, refresh, manual, { retry: !recover, reportStatus });
    }));
  }

  function recoverAccount(p, { expired, changed, reportStatus }) {
    // 409 也可能是隧道已在本机使用。先作废在途的读，只有凭据失效或标记不同才撤下原账户数据。
    if (expired || changed) {
      reset(p);
      if (expired) st.accounts[p] = { state: "none", reason: "expired" };
      else st.ov[p].loading = true;
      paintCard(p);
      paintTunnels(false);
    } else {
      by[p].read++;
    }
    return loadAccounts([p], { refresh: true, recover: true, reportStatus });
  }

  async function pull(p, refresh = false, manual = false, { retry = true, reportStatus } = {}) {
    if (!connected(p)) return;
    const slot = by[p];
    slot.status++;
    const id = ++slot.read;
    const current = () => by[p] === slot && slot.read === id && connected(p);
    const url = part => `/api/accounts/${p}/${part}${refresh ? "?refresh=1" : ""}`;
    slot.last = Date.now();
    st.ov[p].loading = true;
    if (!st.ov[p].data && !st.ov[p].err) paintCard(p);
    const stop = ctx.timer(() => {
      if (current() && !slot.rows && !slot.error) {
        slot.slow = true;
        paintTunnels(false);
      }
    }, ms("--dur-refresh"));

    let mark = "", listError = "", overviewError = "";
    async function read(part) {
      const list = part === "tunnels";
      let data;
      try {
        data = await ctx.api.get(url(part));
      } catch (e) {
        if (!current() || isLeft(e)) return e;
        if (e.status === 409 && retry) return recoverAccount(p, { expired: e.fields?.reason === "expired", reportStatus });
        if (e.status === 409 && e.fields?.reason === "expired") {
          reset(p);
          st.accounts[p] = { state: "none", reason: "expired" };
        }
        const why = e.hint || e.raw || "获取失败";
        if (list) {
          listError = why;
          slot.slow = false;
          if (!slot.rows) by[p].error = why;
        } else {
          overviewError = why;
          st.ov[p].loading = false;
          st.ov[p].err = why;
        }
        paintCard(p);
        paintTunnels(false);
        return e;
      } finally {
        if (list) stop();
        if (current()) slot.last = Date.now();
      }
      if (!current()) return;
      // 同一轮的两次请求也可能横跨一次换号，不能把两个账户拼在一起。
      if (mark && data.account && mark !== data.account) {
        if (retry) return recoverAccount(p, { changed: true, reportStatus });
        slot.read++;
        slot.slow = false;
        slot.error = "读取期间账户已断开连接或更换，请重试";
        slot.rows = null;
        slot.missing.clear();
        st.ov[p] = { loading: false, data: null, err: slot.error };
      } else {
        mark = data.account || mark;
        if (mark && slot.account && slot.account !== mark) {
          // 另一项可能已先失败。清除旧账户数据后要保留本轮失败原因和重试入口。
          slot.rows = null;
          slot.missing.clear();
          slot.error = listError;
          st.ov[p] = { loading: !overviewError, data: null, err: overviewError };
        }
        slot.account = mark;
        if (list) {
          slot.slow = false;
          slot.error = "";
          const rows = (data.tunnels || []).map(t => ({
            ...t, provider: p, account: data.account || "", proxyId: proxyID(t.proxyId),
            purpose: String(t.type).toLowerCase() === "udp" ? "voice" : "game",
          }));
          // 刷新可能先看见删除结果。让发起删除的请求负责收起对应的行，保留操作反馈。
          slot.rows?.forEach((t, i) => {
            if (deleting(t) && !rows.some(x => x.proxyId === t.proxyId)) rows.splice(i, 0, t);
          });
          slot.rows = rows;
          slot.missing = new Set(data.missing || []);
          if (st.ov[p].data) st.ov[p].data.tunnelsOnPlatform = slot.rows.length;
        } else {
          // 概览使用的缓存时间较长，不能覆盖同一账户已经取到的列表条数。
          if (slot.rows) data.tunnelsOnPlatform = slot.rows.length;
          st.ov[p] = { loading: false, data, err: "" };
        }
      }
      paintCard(p);
      paintTunnels(false);
    }
    // 两项各自到达时就更新界面。手动刷新只在两项都结束后报一次，优先显示隧道的失败原因。
    const [ovErr, tunErr] = await Promise.all([read("overview"), read("tunnels")]);
    if (!manual || !current() || isLeft(ovErr) || isLeft(tunErr) || (!ovErr && !tunErr)) return;
    const what = ovErr && tunErr ? `无法刷新${platIn(p)}账户和隧道`
      : tunErr ? `无法刷新${platIn(p)}上的隧道` : `无法刷新${platIn(p)}账户概览`;
    toastErr(what, tunErr || ovErr);
  }

  ctx.on(window, "focus", () => {
    if (!st.canManage || st.acctFirst) return;
    const due = providers.filter(p => Date.now() - by[p].last >= 5000);
    if (due.length) loadAccounts(due, { refresh: true });
  });

  // 写成功就停止采用发出过的读。先用确认过的结果调整列表，再向平台核对。
  function changed(t, removed) {
    const p = t.provider;
    if (!connected(p)) return;
    const slot = by[p];
    if (removed && slot.rows && (!t.account || slot.account === t.account)) {
      slot.rows = slot.rows.filter(x => proxyKey(x) !== proxyKey(t));
      if (st.ov[p].data) st.ov[p].data.tunnelsOnPlatform = slot.rows.length;
      paintCard(p);
    }
    if (t.id && !st.tuns.some(x => x.id === t.id)) slot.missing.delete(t.id);
    pull(p, true);
  }

  function failed(t, e) {
    const p = t.provider;
    if (!connected(p)) return;
    if (e.status === 409) {
      const expired = e.fields?.reason === "expired" && (!t.account || by[p].account === t.account);
      return recoverAccount(p, { expired });
    }
    return pull(p, true);
  }

  function others() {
    const used = new Set(st.tuns.map(proxyKey));
    return providers.flatMap(p => connected(p) ? (by[p].rows || []).filter(t => !used.has(proxyKey(t))) : []);
  }
  function lookup(t) {
    return connected(t.provider) && by[t.provider].rows?.find(x => proxyKey(x) === proxyKey(t));
  }
  return {
    by, connected, connection, loadAccounts, pull, changed, failed, others, lookup,
    missing: t => connected(t.provider) && by[t.provider].missing.has(t.id),
    retry: p => loadAccounts([p], { refresh: true, manual: true }),
    permissions() {
      for (const p of providers) reset(p);
      paintTunnels(false);
      if (st.canManage) loadAccounts();
    },
  };
}
