// 功能页：通栏页头带 + 左粘性目录（独立滚动）+ 18 组功能卡片（先结论后要点，技术细节与截图/占位块折叠）。
import { esc, fmt } from '../partials/util.mjs';
import { layout } from '../partials/layout.mjs';
import { pageHead, toc, go, button, band, shotPlaceholder } from '../partials/ui.mjs';
import { icon } from '../partials/svg.mjs';

const SHOTS = {
  cores: ['01-servers.png'],
  diag: ['02-console-banner.png'],
  ai: ['03-assistant.png', '04-gameai-log.png', '05-companion.png', '07-settings-ai.png'],
  music: ['06-music.png'],
};

const DOC_MAP = {
  cores: ['server-setup', 'cores-and-versions'],
  java: ['server-setup', 'java-and-jvm'],
  create: ['server-setup', 'create-server'],
  modpack: ['server-setup', 'modpack-and-serverpack'],
  takeover: ['server-setup', 'adopt-and-handover'],
  handover: ['server-setup', 'adopt-and-handover'],
  world: ['management', 'map-import'],
  mods: ['management', 'mods-and-modcart'],
  console: ['management', 'console-and-tasks'],
  players: ['management', 'players-whitelist-ban'],
  backup: ['management', 'backups-and-storage'],
  tunnel: ['networking', 'tunnels-and-accounts'],
  window: ['getting-started', 'first-launch-tour'],
  lan: ['networking', 'remote-and-friends'],
  toolbox: ['management', 'toolbox'],
  ai: ['ai-and-mcp', 'ai-assistant'],
  music: ['in-game', 'music-sharing'],
  diag: ['troubleshooting', 'error-banner-index'],
};

export default function features(ctx) {
  const { L, C, data } = ctx;
  const F = C.features;
  const st = data.latest_stable;
  const badge = `<span class="badge bt">${esc(L.log.betaF)}</span>`;
  const shotOf = (f) => L.shots.items.find((s) => s.f === f);
  const li = (it) => (typeof it === 'string' ? `<li>${esc(it)}</li>` : `<li class="is-beta">${badge} ${esc(it.t)}</li>`);
  const renderPlaceholders = (ph) => {
    if (!ph) return '';
    const list = Array.isArray(ph) ? ph : [ph];
    return list.filter((x) => x && x.what).map((x) => shotPlaceholder(ctx, x)).join('');
  };

  const groups = F.groups.map((g, gi) => {
    const shots = (SHOTS[g.id] || []).map(shotOf).filter(Boolean);
    const phHtml = renderPlaceholders(g.placeholder || g.placeholders);
    const hasMore = (g.details && g.details.length) || shots.length || phHtml;
    const more = hasMore
      ? `<details class="fmore">
   <summary>${esc(F.moreDetails)}</summary>
   ${g.details && g.details.length ? `<ul class="flist">${g.details.map(li).join('')}</ul>` : ''}
   ${shots.length ? `<p class="fshots-h">${esc(F.shotsLabel)}</p><div class="fshots">${shots.map((s) => `<figure><a href="${ctx.a(s.f)}"><img src="${ctx.a(s.f)}" alt="${esc(s.alt)}" width="1440" height="900" loading="lazy"></a><figcaption>${esc(s.c)}</figcaption></figure>`).join('')}</div>` : ''}
   ${phHtml}
  </details>`
      : '';
    const docTarget = DOC_MAP[g.id];
    const docLink = docTarget && ctx.hasDoc(docTarget[0], docTarget[1])
      ? `<p class="feat-doc-link">${go(ctx.docHref(docTarget[0], docTarget[1]), L.docs.featureMoreLink)}</p>`
      : '';
    return `<section class="fgroup card" id="${esc(g.id)}">
  <h2 class="fgroup-h"><span class="ico" style="--c:var(--icon-${gi % 12})">${icon(g.icon || 'block', { cls: 'feat-ico' })}</span><span class="pix">${esc(g.h)}</span>${g.channel === 'beta' ? ' ' + badge : ''}</h2>
  <p class="fgroup-lead">${esc(g.lead)}</p>
  <ul class="flist">${g.points.map(li).join('')}</ul>
  ${docLink}
  ${more}
 </section>`;
  }).join('\n');

  const lead = esc(fmt(F.lead, { stable: st ? st.tag : '', beta: data.latest_beta ? data.latest_beta.tag : '' }));
  const dlBtnLabel = st ? fmt(L.nav.downloadBtn, { version: st.tag }) : L.nav.download;
  const headExtra = `<div class="head-acts">${button({ href: ctx.href('download'), label: dlBtnLabel, primary: true, size: 'sm', icon: 'arrow' })}${go(ctx.href('docs'), L.docs.h)}</div>`;

  const headBand = band(`${pageHead(ctx, { h: F.title, lead, crumbs: [ctx.crumb('home', L.crumbHome), ctx.crumb('features', F.title)], extra: headExtra })}`, { tone: 'tint', cls: 'page-band-head' });

  const bodyBand = band(`<div class="with-toc">
 <aside class="toc-col">${toc(F.toc || L.tocTitle, F.groups.map((g) => ({ id: g.id, text: g.h })))}</aside>
 <div class="toc-main">
 ${groups}
 <div class="card more-box"><b>${esc(F.more.h)}</b><div class="more-box-acts">${button({ href: ctx.href('download'), label: dlBtnLabel, primary: true, size: 'sm', icon: 'arrow' })}${go(ctx.href('docs'), L.docs.h)}${go(ctx.href('help'), F.more.help)}</div></div>
 <p class="note">${esc(L.shots.sub)}</p>
 </div>
</div>`, { tone: 'base' });

  return layout(ctx, { title: L.features.title, desc: F.desc, main: [headBand, bodyBand].join('\n'), fullBleed: true });
}
