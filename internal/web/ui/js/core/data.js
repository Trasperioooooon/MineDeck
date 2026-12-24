// 几个页面共用的数据（前端结构第二节）：程序信息、服务器列表，带订阅。
// 数据没变就不通知（MASTER 第 8 节：轮询数据无变化不重画）。页面经 ctx.sub 订阅、经 ctx.wait 等刷新，离开时路由收掉。

import { api } from "./api.js";

const tell = (fn, v) => { try { fn(v); } catch (e) { reportError(e); } };

/**
 * 一份共用数据。load 是取数据的函数。
 * value：现在的值（还没取过是 undefined）；refresh(fresh)：重新取一次（同时只发一个请求；fresh 为 true 时不搭正在路上的那一个，
 * 另发新的，旧的回来也不写——登录以后用，登录前发出去的会回 401），返回新值；
 * load()：有值就用现成的，没有才取；set(v)：直接放进一份（比如改完以后后端回了新的）；
 * subscribe(fn)：值变了调 fn(新值)，已经有值时马上先调一次；返回退订的函数。fn 抛的错报出来，不影响别的订阅。
 * set 以后，之前发出去、还没回来的请求作废（回来也不写，免得旧数据盖掉新的）；set 以后的 refresh() 一定发新请求。
 */
function store(load) {
  let value, json, pending = null, ver = 0;
  const subs = new Set();
  const apply = v => {
    const j = JSON.stringify(v);
    if (j === json) return;
    json = j;
    value = v;
    for (const fn of [...subs]) tell(fn, v);
  };
  const s = {
    get value() { return value; },
    refresh(fresh = false) {
      if (!pending || fresh) {
        const mine = ++ver;
        const p = load().then(v => {
          if (pending === p) pending = null;
          if (mine === ver) apply(v);
          return value;
        }, e => {
          if (pending === p) pending = null;
          throw e;
        });
        pending = p;
      }
      return pending;
    },
    load() { return value !== undefined ? Promise.resolve(value) : s.refresh(); },
    set(v) {
      ver++;
      pending = null;
      apply(v);
    },
    subscribe(fn) {
      subs.add(fn);
      if (value !== undefined) tell(fn, value);
      return () => { subs.delete(fn); };
    },
  };
  return s;
}

/** GET /api/app：版本、配置、是不是本机（local）等。 */
export const appInfo = store(() => api.get("/api/app"));
/** GET /api/instances：服务器列表。 */
export const servers = store(() => api.get("/api/instances"));
/** GET /api/news：资讯。取和刷新经 core/news.js 的 loadNews、refreshNews，它们会等后端正在取的那一轮。 */
export const news = store(() => api.get("/api/news"));
