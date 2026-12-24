// 更新日志列表：标题下一行写明现在的稳定版和测试版，再按大版本列出全部，不折叠——旧的版本锚点（#v3.2.0）没有脚本也能落到位。
import { esc, fmt } from '../partials/util.mjs';
import { layout } from '../partials/layout.mjs';
import { pageHead, extLink, band } from '../partials/ui.mjs';
import { entry } from '../partials/release.mjs';
import { icon } from '../partials/svg.mjs';

export default function releases(ctx) {
  const { L, data, cfg } = ctx;
  const G = L.log;
  const now = [data.latest_stable, data.show_beta ? data.latest_beta : null].filter(Boolean)
    .map((r) => `<a href="${ctx.href('release', { tag: r.tag })}">${esc(fmt(r.prerelease ? G.nowBeta : G.nowStable, { tag: r.tag, date: r.day_local }))}</a>`).join(' · ');
  const id = (g) => `series-${g.legacy ? '2' : g.key.replace(/\W/g, '-')}`;
  const name = (g) => (g.legacy ? G.groupLegacy : fmt(G.groupMajor, { v: g.key }));

  const lead = `${now}<br>${esc(fmt(G.sub, { n: data.releases.length }))}${G.notesLang ? ' ' + esc(G.notesLang) : ''} <a class="feed-link" href="${ctx.root}feed.xml">${icon('feed')}${esc(G.feed)}</a>`;
  const headBand = band(pageHead(ctx, { h: G.h, lead, crumbs: [ctx.crumb('home', L.crumbHome), ctx.crumb('releases', G.h)] }), { tone: 'tint', cls: 'page-band-head' });

  const chips = [['all', G.all], ['stable', G.stable], ['beta', G.betaF]].map(([v, t], i) => `<button type="button" class="chip" data-type="${v}" aria-pressed="${!i}">${esc(t)}</button>`).join('\n ');
  const groups = data.groups.map((g) => `<section class="rel-group" data-group id="${id(g)}">
  <h2>${esc(name(g))}</h2>
  ${g.legacy ? `<p class="group-note">${esc(G.legacyNote)}</p>` : ''}
  <div class="log">${g.releases.map((r) => entry(ctx, r)).join('\n')}</div></section>`).join('\n');
  const bodyBand = band(`<div class="filters" role="group" aria-label="${esc(G.filterAria)}">
 ${chips}
</div>
<nav class="series" aria-label="${esc(G.seriesAria)}">${data.groups.map((g) => `<a href="#${id(g)}">${esc(g.legacy ? '2.x' : name(g))}</a>`).join('')}</nav>
<div id="releases">${groups}</div>
<p id="no-releases" hidden>${esc(G.none)} <button type="button" class="linkish" data-type="all">${esc(G.showAll)}</button></p>
<p class="more">${extLink(ctx, `https://github.com/${cfg.repo}/releases`, G.allOnGithub)}</p>`, { tone: 'base' });

  return layout(ctx, { title: G.title, desc: G.desc, main: [headBand, bodyBand].join('\n'), fullBleed: true });
}
