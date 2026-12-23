// 资讯：取内容，和「看过没有」。资讯页和底部胶囊的新内容小点共用，所以放在 core。
// 内容由后端从网上取、校验、缓存（internal/news），这里只问同源的 /api/news。看过没有记在这台设备上，和收藏、外观一样。

import { api } from "./api.js";
import { news } from "./data.js";

/**
 * 取一次，内容进 core/data.js 的 news。后端先给手上有的；它正在后台取时（fetching），再等那一轮结束换上结果。
 * 胶囊和页面同时要时只发一份请求。
 */
export async function loadNews() {
  const v = await news.refresh();
  return v?.fetching ? settled() : v;
}

let waiting = null;
function settled() {
  waiting ||= api.get("/api/news?wait=1").then(put).finally(() => { waiting = null; });
  return waiting;
}

/** 人点了「刷新」「重试」：让后端马上去取，等到结果。没取到不抛错，原因在 failed 里。 */
export const refreshNews = () => api.post("/api/news/refresh", {}).then(put);

const put = v => { news.set(v); return v; };

// ---- 看过没有 ----

const KEY = "amh_news_seen";
const MAX = 1000; // 只留最近的这么多个编号

const read = () => {
  try {
    const v = JSON.parse(localStorage.getItem(KEY));
    return Array.isArray(v) ? v.filter(x => typeof x === "string") : null;
  } catch { return null; }
};

let seen = null; // 看过的编号；null 是这台设备上还没见过资讯
{ const v = read(); if (v) seen = new Set(v); }

function remember(ids) {
  // 别的窗口也可能记过：先并进来，不互相盖掉
  seen = new Set([...(read() || []), ...(seen || []), ...ids]);
  try { localStorage.setItem(KEY, JSON.stringify([...seen].slice(-MAX))); } catch { /* 存不下就只管这一次打开 */ }
  tell();
}

/** 这一条是不是没看过的新内容。 */
export const isUnread = id => !!seen && !seen.has(id);

/** 记下看过这一条。 */
export function markSeen(id) {
  if (isUnread(id)) remember([id]);
}

const subs = new Set();
const tell = () => { for (const fn of [...subs]) fn(hasUnread()); };
const hasUnread = () => (news.value?.items || []).some(x => isUnread(x.id));

/** 有没有没看过的内容变了就调 fn(有没有)，登记时先调一次。返回退订的函数。 */
export function watchUnread(fn) {
  subs.add(fn);
  fn(hasUnread());
  return () => { subs.delete(fn); };
}

news.subscribe(v => {
  const items = v?.items || [];
  // 这台设备第一次见到资讯：当时有的全部算看过。几十条一起标成新的，等于没有标，小点也要一条条点开才消得掉
  if (items.length && !seen) remember(items.map(x => x.id));
  else tell();
});
