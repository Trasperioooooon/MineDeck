// ctx.api 的写请求在离开后仍会送达，但调用处会立即收到 PageLeft。
// 试连要等到 /start 确实成功才有权停它，因此写请求和失败后的收尾不绑页面。
import { api, isLeft } from "../core/api.js";
import { toastErr } from "../kit/toast.js";

const path = t => "/api/tunnels/" + encodeURIComponent(t.id);

export async function withTunnelChanges(ctx, action) {
  const undo = [];
  const changes = {
    async start(t) {
      await api.post(path(t) + "/start");
      undo.push(async () => {
        // 等待端口映射时，另一窗口可能已将这条记录改绑或改了端口。
        const list = await api.get("/api/tunnels");
        const now = (list || []).find(x => x.id === t.id);
        if (now?.running && now.provider === t.provider && now.boundInstance === t.boundInstance &&
            now.remotePort === t.remotePort && now.localPort === t.localPort && now.autoStart === t.autoStart) {
          await api.post(path(t) + "/stop");
        }
      });
      await ctx.wait(Promise.resolve());
    },
  };
  const work = (async () => {
    try {
      return await action(changes);
    } catch (error) {
      for (const restore of undo.reverse()) {
        try { await restore(); }
        catch (e) { toastErr("停止隧道失败", e); }
      }
      throw error;
    }
  })();
  try {
    return await ctx.wait(work);
  } catch (e) {
    if (isLeft(e)) {
      work.catch(err => {
        if (!isLeft(err) && !err?.needLogin) toastErr("保存自建 frps 失败", err);
      });
    }
    throw e;
  }
}
