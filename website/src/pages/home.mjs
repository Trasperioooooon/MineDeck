// 首页：五段通栏色带（首屏下载 → 核心能力 4 格 → 功能演示台 → 最近在更新 → 开源与问题入口）。
import { esc, fmt } from '../partials/util.mjs';
import { layout } from '../partials/layout.mjs';
import { featCard, secHead, stat, go, button, band, picture } from '../partials/ui.mjs';
import { dlButtons, miniRelease, phoneNote } from '../partials/release.mjs';
import { heatmap } from '../partials/heatmap.mjs';
import { peopleSplit } from '../partials/people.mjs';
import { icon } from '../partials/svg.mjs';
import { showcase } from '../partials/showcase.mjs';
import { repo } from '../routes.mjs';

export default function home(ctx) {
  const { L, data, cfg } = ctx;
  const H = L.home;
  const st = data.latest_stable, bt = data.latest_beta, last = data.releases[0];
  const stars = cfg.stats.showStars && data.repoInfo;
  const stats = [
    st && stat({ label: L.log.latestStable, value: st.tag, href: ctx.href('release', { tag: st.tag }), cls: 's1' }),
    data.show_beta && stat({ label: L.log.latestBeta, value: bt.tag, href: ctx.href('release', { tag: bt.tag }), cls: 's2' }),
    stat({ label: L.log.total, value: String(data.releases.length), href: ctx.href('releases'), cls: 's3' }),
    last && `<div class="card stat s4"><small>${esc(L.log.lastRelease)}</small><b data-ago="${esc(last.published_at)}" data-tpl="${esc(L.log.daysAgo)}" data-one="${esc(L.log.dayAgo)}" data-today="${esc(L.log.today)}">${esc(last.day_local)}</b></div>`,
    stars && stat({ label: H.stars, value: String(data.repoInfo.stargazers_count), cls: 's5', note: fmt(H.starsAsOf, { date: ctx.fmtDate(data.repoInfo.fetched_at) }) }),
  ].filter(Boolean);

  const shotCaption = H.shotCaption || L.shots.sub;
  const heroBand = band(`<div class="hero">
 <div class="hero-copy">
  <span class="eyebrow">${esc(H.eyebrow)}</span>
  <h1>${H.h1}</h1>
  <p class="lead">${esc(H.lead)}</p>
  ${st ? phoneNote(ctx) : ''}
  <div class="cta has-phone-note">${st ? dlButtons(ctx, st, { big: true }) : ''}</div>
  <div class="sub-links">${go(ctx.href('download'), H.otherWays)}</div>
  ${H.tagline ? `<p class="note">${esc(H.tagline)}</p>` : ''}
 </div>
 <figure class="card shot">
  <div class="grass-strip" aria-hidden="true"></div>
  ${picture(ctx, '01-servers.png', { alt: H.shotAlt, sizes: '(max-width: 900px) 92vw, 560px', lead: true })}
  ${shotCaption ? `<figcaption>${esc(shotCaption)}</figcaption>` : ''}
 </figure>
</div>`, { tone: 'hero' });

  const coreBand = band(`${secHead({ h: H.coreH, p: esc(H.coreSub), more: go(ctx.href('features'), H.allFeatures) })}
<div class="grid cols-4">${H.core.map((it, i) => featCard(it, { i: [0, 6, 3, 2][i] })).join('\n')}</div>`, { tone: 'surface', id: 'features' });

  const showBand = band(`${secHead({ h: H.show.h, p: H.show.sub ? esc(H.show.sub) : '' })}
${showcase(ctx)}`, { tone: 'base', id: 'highlights' });

  const activityBand = band(`${secHead({ h: H.activityH, p: esc(H.activitySub), more: go(ctx.href('releases'), H.allReleases) })}
<div class="stats" role="group" aria-label="${esc(H.statsAria)}">${stats.join('')}</div>
<div class="act">
 ${heatmap(ctx, { weeks: cfg.homeHeatWeeks || 26, summary: true })}
 <div class="act-r">${st ? miniRelease(ctx, st, L.log.latestStable) : ''}${data.show_beta ? miniRelease(ctx, bt, L.log.latestBeta) : ''}</div>
</div>`, { tone: 'tint', id: 'activity' });

  const communityBand = band(`<div class="card oss">
 <div><h2>${esc(H.ossH)}</h2><p>${esc(H.ossP)}</p>${peopleSplit(ctx, { max: cfg.contributors.max || 12 })}</div>
 <div class="row">${button({ href: repo(cfg), label: H.star, primary: true, ext: true, ctx })}${button({ href: ctx.href('about') + '#contribute', label: H.contribute })}</div>
</div>
<div class="home-help" id="help">
 ${secHead({ h: H.helpH })}
 <div class="grid cols-2">
  <a class="card help-card" href="${ctx.href('feedback')}">${icon('alert', { cls: 'feat-ico' })}<span><b>${esc(H.reportT)} →</b><small>${esc(H.reportD)}</small></span></a>
  <a class="card help-card" href="${esc(ctx.hasDoc('faq', 'general-faq') ? ctx.docHref('faq', 'general-faq') : ctx.href('help') + '#faq')}">${icon('terminal', { cls: 'feat-ico' })}<span><b>${esc(H.faqT)} →</b><small>${esc(H.faqD)}</small></span></a>
 </div>
 ${H.sensitive ? `<p class="note">${esc(H.sensitive)}</p>` : ''}
</div>`, { tone: 'surface' });

  const main = [heroBand, coreBand, showBand, activityBand, communityBand].join('\n');
  return layout(ctx, { title: L.site.title, desc: L.site.description, main, fullBleed: true });
}
