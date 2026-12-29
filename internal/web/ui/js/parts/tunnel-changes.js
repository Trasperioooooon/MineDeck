// ctx.api 的写请求在离开后仍会送达，但调用处会立即收到 PageLeft。
// 等写请求确实成功、记下逆操作后再检查页面是否还在。读取、等待映射仍由页面负责。
import { api, isLeft } from "../core/api.js";
import { tr } from "../core/dom.js";
import { toastErr } from "../kit/toast.js";

const path = t => "/api/tunnels/" + encodeURIComponent(t.id);

// 另一窗口可能已经重绑、改了端口或自己启动了这条隧道，不能拿旧值覆盖。
// 本次启动的进程也可能自己退出了，此时只跳过停进程，仍要恢复端口或绑定。
function unchanged(t, now) {
  return !!now && (!now.running || t.running) && now.provider === t.provider && now.proxyId === t.proxyId &&
    now.serverAddr === t.serverAddr && now.serverPort === t.serverPort && now.purpose === t.purpose &&
    (now.boundInstance || "") === (t.boundInstance || "") && now.autoStart === t.autoStart &&
    now.remotePort === t.remotePort && now.localPort === t.localPort;
}

async function rollback(undo) {
  if (!undo.length) return;
  const current = new Map((await api.get("/api/tunnels") || []).map(t => [t.id, t]));
  for (const { t, restore } of undo.reverse()) {
    const now = current.get(t.id);
    if (!unchanged(t, now)) continue;
    try {
      await restore(now);
    } catch (e) {
      // 端口或绑定没能恢复，不能用错误的配置启动。其他隧道照常处理。
      current.delete(t.id);
      toastErr(tr("request.failed", "操作失败"), e);
    }
  }
}

// 服务器名 → 正在做的那一组。离开页面以后剩下的几步还在后台继续，回到这一页要等它做完才能再改，否则两组会互相撤销。
const pending = new Map();
export const pendingTunnelChanges = name => pending.get(name);

export async function withTunnelChanges(ctx, name, action) {
  // 只修改本次取到的副本，不改动页头轮询和其他标签正在用的列表。
  const list = await ctx.api.get("/api/tunnels") || [];
  const undo = [];
  const record = (t, fields, restore) => {
    Object.assign(t, fields);
    undo.push({ t, restore });
  };
  const changes = {
    current(t, list) {
      const now = list.find(x => x.id === t.id);
      return unchanged(t, now) && !!now.running === !!t.running;
    },
    async start(t) {
      if (t.running) return;
      await api.post(path(t) + "/start");
      await record(t, { running: true }, now => now.running && api.post(path(t) + "/stop"));
    },
    async stop(t) {
      if (!t.running) return;
      await api.post(path(t) + "/stop");
      await record(t, { running: false }, () => api.post(path(t) + "/start"));
    },
    async patch(t, fields) {
      const before = {};
      for (const k of Object.keys(fields)) before[k] = t[k] ?? "";
      await api.put(path(t), fields);
      await record(t, fields, () => api.put(path(t), before));
    },
    async auto(t, autoStart) {
      if (autoStart === t.autoStart) return;
      const url = path(t) + "/autostart";
      await api.put(url, { autoStart });
      await record(t, { autoStart }, () => api.put(url, { autoStart: !autoStart }));
    },
    async platform(url, body) {
      const { tunnel } = await api.post(url, body);
      if (!tunnel?.id) throw Object.assign(new Error(tr("detail.address.tunnelMissing", "隧道不存在")), { safeSummary: true });
      // 不记逆操作：平台上已经建好了，解绑以后这一页选不到它，重试只能再建一条。留在卡片上，点「启动隧道」重试。
      return tunnel;
    },
    // 这一段没成时只撤这一段，前面做完的不动。
    async part(fn) {
      const from = undo.length;
      try {
        return await fn();
      } catch (e) {
        await rollback(undo.splice(from));
        throw e;
      }
    },
  };
  const work = (async () => {
    try {
      return await action(changes, list);
    } catch (error) {
      try { await rollback(undo); }
      catch (e) { toastErr(tr("request.failed", "操作失败"), e); }
      throw error;
    }
  })();
  const done = work.catch(() => {}).finally(() => pending.delete(name));
  pending.set(name, done);
  try {
    return await ctx.wait(work);
  } catch (e) {
    if (isLeft(e)) {
      work.catch(err => {
        if (!isLeft(err) && !err?.needLogin) toastErr(tr("request.failed", "操作失败"), err);
      });
    }
    throw e;
  }
}
