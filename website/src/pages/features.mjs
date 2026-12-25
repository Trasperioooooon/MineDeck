// 功能页：18 组功能归进五件事（content/features.*.json 的 cats），每件事一张真界面，下面每组一行，点开看细节。
// 每组的 id 就是旧锚点，网址里带着它时 core.js 会把那一组展开；没有脚本时落在那一行的标题上。
import { esc, fmt } from '../partials/util.mjs';
import { layout } from '../partials/layout.mjs';
import { pageHead, go, band, picture, shotPlaceholder, uiCaption } from '../partials/ui.mjs';
import { illustration } from '../partials/svg.mjs';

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
  // 真界面：每类一张（cats），个别组展开后还有一张（shots）
  const shot = (s) => (s ? `<figure class="feat-shot">${picture(ctx, s.img, { alt: s.alt, phone: s.phone, phoneAt: s.phoneAt, sizes: `(max-width: 900px) 92vw, ${Math.min(data.images[s.img].width, 930)}px` })}${uiCaption(ctx, s.cap)}</figure>` : '');
  // 画的是程序界面以外的事（两台电脑之间、声音、游戏里的聊天），拍不到，所以用示意图
  const art = (a) => (a ? `<figure class="art-fig">${illustration(a.svg, { label: a.alt, text: a.text })}<figcaption>${esc(a.cap)}</figcaption></figure>` : '');

  const known = F.cats.flatMap((c) => c.groups);
  const wrong = [...known.filter((id) => !byId[id]), ...F.groups.map((g) => g.id).filter((id) => !known.includes(id))];
  if (wrong.length) throw new Error(`features 的 cats 和 groups 对不上：${wrong.join('、')}`);

  const group = (id) => {
    const g = byId[id];
    const [cat, slug] = DOC_MAP[id] || [];
    return `<details class="fold feat-row" id="${esc(g.id)}">
   <summary><span><b>${esc(g.h)}</b>${g.channel === 'beta' ? ' ' + badge : ''}<small>${esc(g.lead)}</small></span></summary>
   <div class="fold-body">${art(F.arts[id])}${shot(F.shots[id])}<ul class="flist">${[...g.points, ...(g.details || [])].map(li).join('')}</ul>${pending(g.placeholder || g.placeholders)}${cat && ctx.hasDoc(cat, slug) ? go(ctx.docHref(cat, slug), L.docs.featureMoreLink) : ''}</div>
  </details>`;
  };

  const cats = F.cats.map((c) => `<section class="feat-cat" id="cat-${esc(c.id)}">
  <h2>${esc(c.h)}</h2>
  <p>${esc(c.lead)}</p>
  ${shot(c)}
  <div class="folds">${c.groups.map(group).join('\n  ')}</div>
 </section>`).join('\n ');

  // 目录按五件事分层；窄屏收成一个折叠
  const tocTitle = F.toc || L.tocTitle;
  const list = `<ol>${F.cats.map((c) => `<li><a href="#cat-${esc(c.id)}">${esc(c.h)}</a><ol>${c.groups.map((id) => `<li><a href="#${esc(id)}">${esc(byId[id].h)}</a></li>`).join('')}</ol></li>`).join('')}</ol>`;
  const body = band(`<div class="with-toc">
 <aside class="toc-col"><nav class="toc is-tree" aria-label="${esc(tocTitle)}"><b>${esc(tocTitle)}</b>${list}</nav></aside>
 <div class="toc-main">
 <details class="fold toc-fold"><summary>${esc(tocTitle)}</summary><div class="fold-body toc is-tree">${list}</div></details>
 ${cats}
 <p class="feat-end">${go(ctx.href('download'), L.nav.download)}${go(ctx.href('docs'), L.nav.docs)}${go(ctx.href('help'), L.nav.help)}</p>
 </div>
</div>`, { tone: 'base' });

  const lead = esc(fmt(F.lead, { stable: st ? st.tag : '', beta: data.latest_beta ? data.latest_beta.tag : '' }));
  const head = band(pageHead(ctx, { h: F.title, lead, crumbs: [ctx.crumb('home', L.crumbHome), ctx.crumb('features', F.title)] }), { tone: 'tint', cls: 'page-band-head' });
  return layout(ctx, { title: L.features.title, desc: F.desc, main: `${head}\n${body}`, fullBleed: true });
}
