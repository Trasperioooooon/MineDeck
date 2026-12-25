// 关于页：简介、贡献者、开发活动、参与贡献、许可证、致谢、声明。一段一行，左边标题，右边内容。
import { esc, fmt } from '../partials/util.mjs';
import { layout } from '../partials/layout.mjs';
import { pageHead, extLink, go, band } from '../partials/ui.mjs';
import { heatmap, monthlyBars } from '../partials/heatmap.mjs';
import { peopleSplit } from '../partials/people.mjs';
import { openfrpCredit } from '../partials/footer.mjs';
import { repo } from '../routes.mjs';

export default function about(ctx) {
  const { L, data, cfg } = ctx;
  const A = L.about;
  const row = (id, h, body, sub) => `<section class="about-row" id="${id}"><div><h2>${esc(h)}</h2>${sub ? `<p>${esc(sub)}</p>` : ''}</div><div class="about-body">${body}</div></section>`;
  const p = (s) => `<p>${esc(s)}</p>`;
  const asOf = data.contributors.fetched_at ? fmt(A.contribAsOf, { date: ctx.fmtDate(data.contributors.fetched_at) }) : '';
  const stars = cfg.stats.showStars && data.repoInfo
    ? p(fmt(A.starP, { n: data.repoInfo.stargazers_count, date: ctx.fmtDate(data.repoInfo.fetched_at) })) : '';

  const rows = [
    row('intro', A.introH, A.intro.map((s) => p(fmt(s, { renamed: data.renamed_in || '' }))).join('')),
    row('contributors', A.contribH, peopleSplit(ctx, { max: 100, showCount: true }) + (data.contributors.hidden && cfg.contributors.showHiddenNote ? p(A.hiddenNote) : ''), asOf),
    row('activity', A.activityH, `${heatmap(ctx, { weeks: 52 })}<h3>${esc(A.monthly)}</h3>${monthlyBars(ctx)}`, A.activitySub),
    row('contribute', A.joinH, `<ul class="about-join">${A.join.map((j) => `<li>${j.ext ? extLink(ctx, repo(cfg) + '/pulls', j.t) : `<a href="${ctx.href(j.to)}${j.q || ''}">${esc(j.t)}</a>`}<span>${esc(j.d)}</span></li>`).join('')}</ul>${stars}`),
    row('license', A.licenseH, `${p(A.licenseP)}<details class="fold license-box"><summary>${esc(A.licenseToggle)}</summary><pre class="license" tabindex="0">${esc(data.license)}</pre></details>`),
    row('thanks', A.thanksH, `<ul>${A.thanks.map((t) => `<li>${esc(t)}</li>`).join('')}<li>${openfrpCredit(ctx)}</li><li><a href="${ctx.link('/assets/licenses/')}">${esc(L.footer.fontLicenses)}</a></li></ul>`),
    row('disclaimer', A.disclaimerH, p(L.footer.disclaimer)),
  ].join('\n');

  const headBand = band(pageHead(ctx, { h: A.h, crumbs: [ctx.crumb('home', L.crumbHome), ctx.crumb('about', L.nav.about)] }), { tone: 'tint', cls: 'page-band-head' });
  return layout(ctx, { title: A.title, desc: A.desc, main: [headBand, band(rows, { tone: 'base' })].join('\n'), fullBleed: true });
}
