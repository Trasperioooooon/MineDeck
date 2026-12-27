// 404：缺了一角的方块和几个去处。整站共用一份，中英文都写在页面里，
// core.js 按地址和浏览器语言只留一种；没有脚本时两种都显示。链接用绝对路径。
import { esc } from '../partials/util.mjs';
import { layout } from '../partials/layout.mjs';
import { nav } from '../partials/nav.mjs';
import { footer } from '../partials/footer.mjs';
import { button, go } from '../partials/ui.mjs';
import { illustration } from '../partials/svg.mjs';

export default function notFound(ctx) {
  const { L, L2 } = ctx;
  // 静态托管只提供一个错误页。英文导航、菜单、页脚复用正常页面的译文和路由。
  const en = {
    ...ctx, lang: 'en', L: L2, L2: L, page: { ...ctx.page, lang: 'en' },
    href: (id, params, lang = 'en') => ctx.href(id, params, lang),
  };
  const block = (l, { notFound: T }) => `<section data-nf="${l}" lang="${l === 'zh' ? 'zh-CN' : 'en'}">
 <p>${esc(T.p)}</p>
 <p class="cta nf-links">${button({ href: ctx.href('home', {}, l), label: T.back, primary: true })}${['docs', 'download', 'releases'].map((id) => go(ctx.href(id, {}, l), T[id])).join('')}</p>
</section>`;
  const main = `${illustration('broken-block', { label: L.notFound.aria })}
 <h1>404</h1>
 ${block('zh', L)}
 ${block('en', L2)}
 <template data-nf-en data-title="${esc(L2.notFound.title)} · MineDeck" data-desc="${esc(L2.site.description)}"
  data-skip="${esc(L2.skip)}" data-art="${esc(L2.notFound.aria)}"
  data-ok="${esc(L2.copied)}" data-fail="${esc(L2.copyFail)}">
  ${nav(en)}${footer(en)}
 </template>`;
  return layout(ctx, { title: L.notFound.title + ' · MineDeck', desc: L.site.description, main, mainClass: 'nf' });
}
