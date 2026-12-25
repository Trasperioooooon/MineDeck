// 文档中心首页（/docs/ 与 /en/docs/）：搜索 → 按要做的事找（四组文字链接）→ 八个分类的全部文章，每个分类一个图标方块（_meta.json 的 icon）。
import { esc } from '../partials/util.mjs';
import { layout } from '../partials/layout.mjs';
import { pageHead, secHead, go, band } from '../partials/ui.mjs';
import { docSearch } from '../partials/doc-search.mjs';
import { icon } from '../partials/svg.mjs';
import { STARTER, docsOf } from '../partials/doc-paths.mjs';

// 每一组放哪几篇。标题取文章自己的，文章不在时跳过
const BRING = ['server-setup/modpack-and-serverpack', 'management/map-import', 'server-setup/adopt-and-handover'];
const CLOUD = ['getting-started/linux-install'];
const FIX = ['troubleshooting/error-banner-index', 'troubleshooting/startup-and-java', 'troubleshooting/port-firewall-frpc', 'faq/general-faq', 'troubleshooting/diagnostics-and-feedback'];

export default function docsHome(ctx) {
  const { L, data, lang } = ctx;
  const D = L.docs;
  const raw = (d) => (d.untranslated ? ` <span class="doc-untr-tag">${esc(D.untranslatedBadge)}</span>` : '');
  const link = (d) => `<a href="${esc(ctx.link(d.url))}"${lang === 'en' && d.untranslated ? ' lang="zh-CN"' : ''}>${esc(d.title)}</a>${raw(d)}`;
  const group = (h, keys, { tag = 'ul', extra = [] } = {}) => {
    const items = [...docsOf(ctx, keys).map(link), ...extra];
    return items.length ? `<section><h3>${esc(h)}</h3><${tag}${tag === 'ol' ? ' class="is-steps"' : ''}>${items.map((x) => `<li>${x}</li>`).join('')}</${tag}></section>` : '';
  };

  const taskBand = band(`${secHead({ h: D.taskH })}
<div class="docs-tasks">
 <div>${group(D.taskFirst, STARTER, { tag: 'ol' })}${group(D.taskBring, BRING)}</div>
 <div>${group(D.taskCloud, CLOUD)}${group(D.taskFix, FIX, { extra: [`<a href="${ctx.href('help')}#start">${esc(D.helpQuickLink)}</a>`, `<a href="${ctx.href('feedback')}">${esc(L.nav.feedback)}</a>`] })}</div>
</div>`, { tone: 'base' });

  const cats = data.docs.treeByLang[lang].map((c, ci) => `<section id="cat-${esc(c.id)}">
  <h3><span class="ico" style="--c:var(--icon-${ci % 12})">${icon(c.icon || 'block')}</span>${esc(c.title)}</h3>
  <p>${esc(c.desc)}</p>
  <ul>${c.items.map((it) => `<li>${link(it)}${it.beta ? ` <span class="badge bt">${esc(L.log.betaF)}</span>` : ''}<p>${esc(it.description)}</p></li>`).join('')}</ul>
 </section>`).join('\n ');
  const catBand = band(`${secHead({ h: D.categoriesH })}
<div class="docs-cats">${cats}</div>
<p class="docs-end">${go(ctx.href('releases'), L.nav.releases)}${go(ctx.href('help') + '#start', D.helpQuickLink)}</p>`, { tone: 'surface' });

  const headBand = band(`${pageHead(ctx, { h: D.h, lead: esc(D.lead), crumbs: [ctx.crumb('home', L.crumbHome), ctx.crumb('docs', D.h)] })}
${docSearch(ctx, { variant: 'hero', idPrefix: 'doc-home-s' })}`, { tone: 'tint', cls: 'page-band-head' });

  return layout(ctx, { title: D.title, desc: D.desc, main: [headBand, taskBand, catBand].join('\n'), fullBleed: true });
}
