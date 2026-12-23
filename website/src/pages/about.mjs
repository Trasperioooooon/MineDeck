// 关于页：简介、贡献者、52 周活动与月发布柱图、参与贡献、折叠+限高滚动许可证全文、致谢、声明。
import { esc, fmt } from '../partials/util.mjs';
import { layout } from '../partials/layout.mjs';
import { pageHead, secHead, extLink, button, toc, band } from '../partials/ui.mjs';
import { heatmap, monthlyBars } from '../partials/heatmap.mjs';
import { peopleSplit } from '../partials/people.mjs';
import { repo } from '../routes.mjs';

export default function about(ctx) {
  const { L, data, cfg } = ctx;
  const A = L.about;
  const asOf = (iso) => (iso ? fmt(A.contribAsOf, { date: ctx.fmtDate(iso) }) : '');
  const join = A.join.map((j) => j.ext
    ? `<div class="card join">${extLink(ctx, repo(cfg) + '/pulls', j.t)}<p>${esc(j.d)}</p></div>`
    : `<a class="card join" href="${ctx.href(j.to)}${j.q || ''}"><b>${esc(j.t)} →</b><p>${esc(j.d)}</p></a>`).join('');
  const licenseSummary = A.licenseToggle || (ctx.lang === 'en' ? 'View full GNU AGPL-3.0 license text' : '展开查看完整许可证全文（GNU AGPL-3.0）');
  const sections = [
    { id: 'intro', h: A.introH, body: `<div class="about-prose">${A.intro.map((p) => `<p>${esc(fmt(p, { renamed: data.renamed_in || '' }))}</p>`).join('')}</div>` },
    { id: 'contributors', h: A.contribH, p: esc(asOf(data.contributors.fetched_at)), body: peopleSplit(ctx, { max: 100, showCount: true }) + (data.contributors.hidden && cfg.contributors.showHiddenNote ? `<p class="note">${esc(A.hiddenNote)}</p>` : '') },
    { id: 'activity', h: A.activityH, p: esc(A.activitySub), body: heatmap(ctx, { weeks: 52 }) + `<h3 class="sub-h">${esc(A.monthly)}</h3>` + monthlyBars(ctx) },
    { id: 'contribute', h: A.joinH, body: `<div class="grid cols-3">${join}</div>` + (cfg.stats.showStars && data.repoInfo ? `<p class="star-line">${esc(fmt(A.starP, { n: data.repoInfo.stargazers_count, date: ctx.fmtDate(data.repoInfo.fetched_at) }))} ${button({ href: repo(cfg), label: L.home.star, size: 'sm', ext: true, ctx })}</p>` : '') },
    { id: 'license', h: A.licenseH, body: `<p class="about-lead">${esc(A.licenseP)}</p><details class="card license-box"><summary>${esc(licenseSummary)}</summary><pre class="license">${esc(data.license)}</pre></details>` },
    { id: 'thanks', h: A.thanksH, body: `<ul class="card list">${A.thanks.map((t) => `<li>${esc(t)}</li>`).join('')}<li><a href="${ctx.link('/assets/licenses/')}">${esc(L.footer.fontLicenses)}</a></li></ul>` },
    { id: 'disclaimer', h: A.disclaimerH, body: `<p class="card list">${esc(L.footer.disclaimer)}</p>` },
  ];

  const headBand = band(`${pageHead(ctx, { h: A.h, crumbs: [ctx.crumb('home', L.crumbHome), ctx.crumb('about', L.nav.about)] })}`, { tone: 'tint', cls: 'page-band-head' });

  const bodyBand = band(`<div class="with-toc">
 <aside class="toc-col">${toc(L.tocTitle || ctx.C.help.toc, sections.map((s) => ({ id: s.id, text: s.h })))}</aside>
 <div class="toc-main">${sections.map((s) => `<section class="sec-s" id="${s.id}">${secHead({ h: s.h, p: s.p })}${s.body}</section>`).join('\n')}</div>
</div>`, { tone: 'base' });

  return layout(ctx, { title: A.title, desc: A.desc, main: [headBand, bodyBand].join('\n'), fullBleed: true });
}
