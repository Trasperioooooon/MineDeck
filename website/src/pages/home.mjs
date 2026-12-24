// 首页：四个起点和四步（partials/starts.mjs）→ 朋友进服要核对的四项 → 启动失败时的诊断 → 已经在开服的人 → 收尾。
// 旧锚点 #features、#highlights、#activity、#help 和 #sc-* 仍在对应的位置，或由 core.js 带去功能页。
import { esc, fmt } from '../partials/util.mjs';
import { layout } from '../partials/layout.mjs';
import { band, button, extLink, go, legacyAnchors, picture } from '../partials/ui.mjs';
import { starts } from '../partials/starts.mjs';
import { repo } from '../routes.mjs';

// 原来首页九个演示的锚点，对应到功能页的哪一组
const DEMOS = { banner: 'diag', gameai: 'ai', music: 'music', handover: 'handover', cart: 'mods', pending: 'modpack', adopt: 'takeover', world: 'world', account: 'tunnel' };

/** 朋友进服要核对的四项。联机地址那一行选「同一局域网 / 不同网络」，说明和左边的实图一起换，同样只用单选按钮和 CSS */
function checklist(ctx, C) {
  const doc = (d) => (d && ctx.hasDoc(d[0], d[1]) ? ctx.docHref(d[0], d[1]) + (d[2] ? `#${d[2]}` : '') : ctx.href('docs'));
  const row = (r) => `<div class="ck-row"><dt>${esc(r.t)}</dt><dd><p>${esc(r.d)}</p>${r.more ? go(doc(r.doc), r.more) : ''}</dd></div>`;
  const A = C.address;
  const addr = `<div class="ck-row ck-addr"><dt>${esc(A.t)}</dt><dd>
   <fieldset class="seg"><legend class="sr">${esc(A.legend)}</legend>${A.options.map((o, i) => `<label class="chip-r"><input type="radio" name="net" value="${esc(o.id)}"${i ? '' : ' checked'}><span>${esc(o.t)}</span></label>`).join('')}</fieldset>
   ${A.options.map((o) => `<div class="net net-${esc(o.id)}"><p>${esc(o.d)}</p>${go(doc(o.doc), o.more)}</div>`).join('\n   ')}
  </dd></div>`;
  const [version, ...rest] = C.rows;
  return `<dl class="checklist">${row(version)}${addr}${rest.map(row).join('')}</dl>`;
}

export default function home(ctx) {
  const { L, data, cfg } = ctx;
  const H = L.home;
  const last = data.releases[0];

  const startBand = `<section class="home-hero" id="start"><div class="wrap">
 <h1 class="pix">${esc(H.start.h1).replace(/\|/g, '<wbr>')}</h1>
 <p class="lead">${esc(H.start.lead)}</p>
 ${starts(ctx)}
</div></section>`;

  const friendsBand = band(`<div class="split friends">
 <div class="split-h"><h2>${esc(H.friends.h)}</h2><p>${esc(H.friends.p)}</p>
  ${H.friends.address.options.map((o) => `<figure class="ui-shot net net-${esc(o.id)}">${picture(ctx, o.img, { alt: o.alt, sizes: '(max-width: 560px) 92vw, 440px' })}</figure>`).join('\n  ')}
 </div>
 ${checklist(ctx, H.friends)}
</div>`, { tone: 'base', id: 'friends' });

  const diagBand = band(`<div class="split is-media">
 <div class="split-h"><h2>${esc(H.diag.h)}</h2><p>${esc(H.diag.p)}</p>${ctx.hasDoc('troubleshooting', 'error-banner-index') ? go(ctx.docHref('troubleshooting', 'error-banner-index'), H.diag.more) : ''}</div>
 <figure class="ui-shot">${picture(ctx, 'diagnosis.png', { alt: H.diag.alt, sizes: '(max-width: 900px) 92vw, 700px' })}</figure>
</div>`, { tone: 'surface', id: 'highlights' });

  const veteranBand = band(`<div class="split">
 <div class="split-h"><h2>${esc(H.veteran.h)}</h2><p>${esc(H.veteran.p)}</p>${go(ctx.href('features'), H.allFeatures)}</div>
 <ul class="veteran">${H.veteran.items.map((it) => `<li><a href="${esc(ctx.hasDoc(it.doc[0], it.doc[1]) ? ctx.docHref(it.doc[0], it.doc[1]) : ctx.href('features'))}">${esc(it.t)}</a><p>${esc(it.d)}</p></li>`).join('')}</ul>
</div>`, { tone: 'base', id: 'features' });

  const endBand = band(`<div class="home-end">
 <div><h2>${esc(H.end.h)}</h2><p>${esc(H.end.p)}</p></div>
 <div class="cta">${button({ href: ctx.href('download'), label: H.end.download, primary: true, icon: 'arrow' })}${ctx.hasDoc('server-setup', 'create-server') ? button({ href: ctx.docHref('server-setup', 'create-server'), label: H.end.guide }) : ''}</div>
 <p class="home-meta" id="activity">${esc(H.end.license)} ${extLink(ctx, repo(cfg), H.end.source)}${last ? ` · <a href="${ctx.href('release', { tag: last.tag })}">${esc(fmt(H.end.latest, { tag: last.tag }))}</a> <span data-ago="${esc(last.published_at)}" data-tpl="${esc(L.log.daysAgo)}" data-one="${esc(L.log.dayAgo)}" data-today="${esc(L.log.today)}">${esc(last.day_local)}</span>` : ''}</p>
</div>`, { tone: 'tint', id: 'help' });

  const legacy = legacyAnchors(Object.fromEntries(Object.entries(DEMOS).map(([k, g]) => [`sc-${k}`, `${ctx.href('features')}#${g}`])));

  return layout(ctx, { title: L.site.title, desc: L.site.description, main: [startBand, friendsBand, diagBand, veteranBand, endBand, legacy].join('\n'), fullBleed: true });
}
