// 文档中心首页（/docs/ 与 /en/docs/）：搜索 → 「第一次开服」按顺序读、「出了问题」直接查 → 八个分类的文章目录。
// 文章标 featured 的进第一段：排错和常见问题归右边，其余按目录顺序排在左边。
import { esc, fmt } from '../partials/util.mjs';
import { layout } from '../partials/layout.mjs';
import { pageHead, secHead, go, band } from '../partials/ui.mjs';
import { icon } from '../partials/svg.mjs';
import { docSearch } from '../partials/doc-search.mjs';

const FIX = ['troubleshooting', 'faq'];

export default function docsHome(ctx) {
  const { L, data, lang } = ctx;
  const D = L.docs;
  const tree = data.docs.treeByLang[lang];
  const featured = data.docs.flatByLang[lang].filter((d) => d.featured && !d.untranslated);
  const isFix = (d) => FIX.includes(d.url.replace(/^(\/en)?\/docs\//, '').split('/')[0]);
  const item = (d) => `<li><a href="${esc(ctx.link(d.url))}">${esc(d.title)}</a><p>${esc(d.description)}</p></li>`;
  const list = (tag, h, items, more = '') => (items.length ? `<div><h2>${esc(h)}</h2><${tag} class="docs-list${tag === 'ol' ? ' is-steps' : ''}">${items.map(item).join('')}</${tag}>${more}</div>` : '');

  const startBand = band(`<div class="docs-start">
 ${list('ol', D.startH, featured.filter((d) => !isFix(d)))}
 ${list('ul', D.fixH, featured.filter(isFix), go(ctx.href('feedback'), D.fixMore))}
</div>`, { tone: 'base' });

  const cats = tree.map((c, i) => `<section id="cat-${esc(c.id)}">
  <h3><span class="ico" style="--c:var(--icon-${i % 12})">${icon(c.icon || 'block', { cls: 'feat-ico' })}</span>${esc(c.title)}</h3>
  <ul>${c.items.map((it) => `<li><a href="${esc(ctx.link(it.url))}" title="${esc(it.description)}">${esc(it.title)}</a>${it.beta ? ` <span class="badge bt">${esc(L.log.betaF)}</span>` : ''}${it.untranslated ? ` <span class="doc-untr-tag">${esc(D.untranslatedBadge)}</span>` : ''}</li>`).join('')}</ul>
 </section>`).join('\n ');
  const catBand = band(`${secHead({ h: D.categoriesH, more: go(ctx.href('releases'), D.relBandLink) })}
<div class="docs-cats">${cats}</div>`, { tone: 'surface' });

  const headBand = band(`${pageHead(ctx, { h: D.h, lead: esc(D.lead), crumbs: [ctx.crumb('home', L.crumbHome), ctx.crumb('docs', D.h)] })}
${docSearch(ctx, { variant: 'hero', idPrefix: 'doc-home-s' })}`, { tone: 'tint', cls: 'page-band-head' });

  return layout(ctx, { title: D.title, desc: D.desc, main: [headBand, startBand, catBand].join('\n'), fullBleed: true });
}
