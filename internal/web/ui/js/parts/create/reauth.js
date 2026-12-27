// 向导保留原页面时，收到 401 的部件没有重新挂载的机会。让它们在原步骤内补取一次数据。
// 每次请求记下发出时的等待对象，重新登录以后才到的旧 401 也能跟上这一次，不用等下一次登录。
function nextLogin() {
  let resume;
  const ready = new Promise(r => { resume = r; });
  return { ready, resume };
}

export function wizardContext(ctx, hasDraft) {
  let next = nextLogin();
  ctx.guard({
    keepOnReload: hasDraft,
    onReload() {
      next.resume();
      next = nextLogin();
    },
  });

  function bind(part) {
    const api = part.api;
    const read = async send => {
      const { ready } = next;
      try { return await send(); }
      catch (e) {
        if (!e?.needLogin || !hasDraft()) throw e;
        await part.wait(ready);
        return send();
      }
    };
    // 地图核对按当前扫描结果生成计划，不创建服务器。上传、扫描、创建等写入不重发。
    return Object.assign(Object.create(part), {
      api: { ...api, get: (...args) => read(() => api.get(...args)) },
      worldPlan: body => read(() => api.post("/api/world/plan", body)),
      child: el => bind(part.child(el)),
    });
  }
  return bind(ctx);
}
