// 资讯的正文和外链。内容从网上取，一律当不可信的画。
//
// 正文只经 lib/md.js 渲染：它先把整段转义成文本再认写法，链接只认 http(s)，不出图片。标题、说明、标签这些不经这里，一律用 text。
// 外链分两种，名单在 lib/news-sites.js：
//   - 名单里的是普通链接，和别处一样：窗口版交给宿主、嵌入模式交给外层页面、浏览器里开新标签页；
//   - 名单外的不给 href，点了先弹确认框写出完整的域名，点「打开」才开。不给 href 是因为 core/host.js 在捕获阶段就把带 href 的
//     外链交出去了，页面自己的处理排在它后面、拦不住；中键点、Ctrl 加点、拖到标签栏这几种绕过点击的走法，没有 href 也走不通。

import { h } from "../../core/dom.js";
import { openURL } from "../../core/host.js";
import { confirm } from "../../kit/confirm.js";
import { render } from "../../lib/md.js";
import { isTrusted, parseLink } from "../../lib/news-sites.js";

/** 给人看的网站：主机名，端口不是默认的、协议是 http 的也写出来。中文域名是 xn-- 开头的转码写法，拿形近字冒充的看得出来。 */
export function siteOf(href) {
  const u = parseLink(href);
  if (!u) return "";
  return u.protocol === "https:" ? u.host : u.origin;
}

/** 把 a 接成指向 href 的外链。地址不合格时只剩字，点不了。返回 a。 */
export function wireLink(ctx, a, href) {
  const u = parseLink(href);
  for (const k of ["href", "target", "rel"]) a.removeAttribute(k);
  if (!u) return a;
  if (isTrusted(u.href)) {
    a.href = u.href;
    a.target = "_blank";
    a.rel = "noopener noreferrer";
    return a;
  }
  a.setAttribute("role", "link");
  a.tabIndex = 0;
  let asking = false;
  const go = () => ctx.run(async () => {
    if (asking) return;
    asking = true;
    try {
      const r = await ctx.wait(confirm({
        title: "打开外部网站",
        body: h("span", { class: "nw-site-ask", text: siteOf(u.href) }),
        okText: "打开",
      }));
      if (r === "ok") openURL(u.href);
    } finally { asking = false; }
  });
  a.addEventListener("click", e => { e.preventDefault(); go(); });
  a.addEventListener("keydown", e => {
    if (e.key !== "Enter" || e.repeat) return;
    e.preventDefault();
    go();
  });
  return a;
}

/** 正文（Markdown 原文）→ 节点。 */
export function bodyEl(ctx, src) {
  const box = h("div", { class: "nw-md", html: render(src) });
  // 内容的写法里没有代码块和任务列表（website/news/README.md）。真出现了只留字，不画渲染器给的「复制」键和勾选框：这一页没有接它们
  for (const el of box.querySelectorAll(".md-code-bar, input")) el.remove();
  for (const a of box.querySelectorAll("a")) wireLink(ctx, a, a.href);
  return box;
}
