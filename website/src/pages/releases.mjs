// 更新日志列表：先写明现在用哪个版本，再按大版本列出全部。最近的几个系列展开，更早的收起；
// 锚点或筛选落到收起的系列里时由脚本展开（core.js、releases.js）。没有脚本时系列标题照样能点开。
import { esc, fmt } from '../partials/util.mjs';
import { layout } from '../partials/layout.mjs';
import { pageHead, extLink, go, band } from '../partials/ui.mjs';
import { entry } from '../partials/release.mjs';
import { icon } from '../partials/svg.mjs';

const OPEN = 10; // 最近多少个版本所在的系列默认展开

export default function releases(ctx) {
  const { L, data, cfg } = ctx;
  const G = L.log;
  const st = data.latest_stable, bt = data.show_beta ? data.latest_beta : null, last = data.releases[0];
  const recent = new Set(data.releases.slice(0, OPEN).map((r) => r.tag));

  const now = (r, h, p) => `<div class="now"><h2>${esc(h)}</h2><p class="now-ver"><a class="ver" href="${ctx.href('release', { tag: r.tag })}">${esc(r.tag)}</a> <time datetime="${esc(r.published_at)}">${esc(r.day_local)}</time></p><p>${esc(p)}</p>${go(ctx.href('release', { tag: r.tag }), G.nowMore)}</div>`;
  const groups = data.groups.map((g) => `<details class="rel-group" data-group${g.releases.some((r) => recent.has(r.tag)) ? ' open' : ''}>
  <summary><h2>${esc(g.legacy ? G.groupLegacy : fmt(G.groupMajor, { v: g.key }))}</h2><span>${esc(fmt(G.groupCount, { n: g.releases.length }))}</span></summary>
  ${g.legacy ? `<p class="group-note">${esc(G.legacyNote)}</p>` : ''}
  <div class="log">${g.releases.map((r) => entry(ctx, r)).join('\n')}</div></details>`).join('\n');
  const lead = esc(fmt(G.sub, { n: data.releases.length, date: last ? last.day_local : '' })) + (G.notesLang ? ' ' + esc(G.notesLang) : '') +
    ` <a class="feed-link" href="${ctx.root}feed.xml">${icon('feed')}${esc(G.feed)}</a>`;

  const headBand = band(pageHead(ctx, { h: G.h, lead, crumbs: [ctx.crumb('home', L.crumbHome), ctx.crumb('releases', G.h)] }), { tone: 'tint', cls: 'page-band-head' });

  const bodyBand = band(`<div class="nows">${st ? now(st, G.latestStable, G.nowStable) : ''}${bt ? now(bt, G.latestBeta, G.nowBeta) : ''}</div>
<div class="filters" role="group" aria-label="${esc(G.filterAria)}">
 <button type="button" class="chip" data-type="all" aria-pressed="true">${esc(G.all)}</button>
 <button type="button" class="chip" data-type="stable" aria-pressed="false">${esc(G.stable)}</button>
 <button type="button" class="chip" data-type="beta" aria-pressed="false">${esc(G.betaF)}</button>
</div>
<div id="releases">${groups}</div>
<p class="more">${extLink(ctx, `https://github.com/${cfg.repo}/releases`, G.allOnGithub)}</p>`, { tone: 'base' });

  return layout(ctx, { title: G.title, desc: G.desc, main: [headBand, bodyBand].join('\n'), fullBleed: true });
}
