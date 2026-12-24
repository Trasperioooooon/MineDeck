// 功能页：18 组功能归进几件事（content/features.*.json 的 cats），每件事一张真界面，下面每组一行，点开看细节。
// 每组的 id 就是旧锚点，网址里带着它时 core.js 会把那一组展开。
import { esc, fmt } from '../partials/util.mjs';
import { layout } from '../partials/layout.mjs';
import { pageHead, go, button, band, picture, shotPlaceholder } from '../partials/ui.mjs';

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
  toolbox: ['management', 'toolbox'],
  tunnel: ['networking', 'tunnels-and-accounts'],
  window: ['getting-started', 'first-launch-tour'],
  lan: ['networking', 'remote-and-friends'],
  ai: ['ai-and-mcp', 'ai-assistant'],
  music: ['in-game', 'music-sharing'],
  diag: ['troubleshooting', 'error-banner-index'],
};

export default function features(ctx) {
  const { L, C, data } = ctx;
  const F = C.features;
  const st = data.latest_stable;
  const badge = `<span class="badge bt">${esc(L.log.betaF)}</span>`;
  const byId = Object.fromEntries(F.groups.map((g) => [g.id, g]));
  const li = (it) => (typeof it === 'string' ? `<li>${esc(it)}</li>` : `<li class="is-beta">${badge} ${esc(it.t)}</li>`);
  const pending = (ph) => [ph].flat().filter((x) => x && x.what).map((x) => shotPlaceholder(ctx, x)).join('');

  const group = (id) => {
    const g = byId[id];
    if (!g) throw new Error(`features 的 cats 里写了没有的组：${id}`);
    const [cat, slug] = DOC_MAP[id] || [];
    return `<details class="fold feat-row" id="${esc(g.id)}">
   <summary><span><b>${esc(g.h)}</b>${g.channel === 'beta' ? ' ' + badge : ''}<small>${esc(g.lead)}</small></span></summary>
   <div class="fold-body"><ul class="flist">${[...g.points, ...(g.details || [])].map(li).join('')}</ul>${pending(g.placeholder || g.placeholders)}${cat && ctx.hasDoc(cat, slug) ? go(ctx.docHref(cat, slug), L.docs.featureMoreLink) : ''}</div>
  </details>`;
  };
  const left = F.groups.filter((g) => !F.cats.some((c) => c.groups.includes(g.id)));
  if (left.length) throw new Error(`features 里有组没归类：${left.map((g) => g.id).join('、')}`);

  const cats = F.cats.map((c, i) => band(`<div class="split feat-cat">
 <div class="split-h"><h2>${esc(c.h)}</h2><p>${esc(c.lead)}</p>
  ${c.img ? `<figure class="ui-shot">${picture(ctx, c.img, { alt: c.alt, sizes: '(max-width: 900px) 92vw, 480px' })}</figure>` : ''}
 </div>
 <div class="folds">${c.groups.map(group).join('\n  ')}</div>
</div>`, { tone: i % 2 ? 'surface' : 'base', id: `cat-${c.id}` })).join('\n');

  const lead = esc(fmt(F.lead, { stable: st ? st.tag : '', beta: data.latest_beta ? data.latest_beta.tag : '' }));
  const jump = `<nav class="jump" aria-label="${esc(F.toc || L.tocTitle)}">${F.cats.map((c) => `<a href="#cat-${esc(c.id)}">${esc(c.h)}</a>`).join('')}</nav>`;
  const headBand = band(pageHead(ctx, { h: F.title, lead, crumbs: [ctx.crumb('home', L.crumbHome), ctx.crumb('features', F.title)], extra: jump }), { tone: 'tint', cls: 'page-band-head' });

  const endBand = band(`<div class="home-end"><div><h2>${esc(F.more.h)}</h2><p>${esc(F.more.p)}</p></div>
 <div class="cta">${button({ href: ctx.href('download'), label: F.more.download, primary: true, icon: 'arrow' })}${button({ href: ctx.href('docs'), label: L.docs.h })}</div></div>`, { tone: 'tint' });

  return layout(ctx, { title: L.features.title, desc: F.desc, main: [headBand, cats, endBand].join('\n'), fullBleed: true });
}
