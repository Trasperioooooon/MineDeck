// 404（ARCH 4.9）：缺了一块的方块（A9）+ 几个去处。整站共用一份，中英文都写在页面里，
// core.js 按地址和浏览器语言只留一种；没有脚本时两种都显示。链接用绝对路径。
import { esc } from '../partials/util.mjs';
import { layout } from '../partials/layout.mjs';
import { button, go } from '../partials/ui.mjs';
import { illustration } from '../partials/svg.mjs';

export default function notFound(ctx) {
  const { L, L2 } = ctx;
  const block = (l, { notFound: T }) => `<section data-nf="${l}" lang="${l === 'zh' ? 'zh-CN' : 'en'}">
 <p>${esc(T.p)}</p>
 <p class="cta nf-links">${button({ href: ctx.href('home', {}, l), label: T.back, primary: true })}${['docs', 'download', 'releases'].map((id) => go(ctx.href(id, {}, l), T[id])).join('')}</p>
</section>`;
  const main = `${illustration('broken-block', { label: L.notFound.aria })}
 <h1>404</h1>
 ${block('zh', L)}
 ${block('en', L2)}`;
  return layout(ctx, { title: L.notFound.title + ' · MineDeck', desc: L.site.description, main, mainClass: 'nf' });
}
