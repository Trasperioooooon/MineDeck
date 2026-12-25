// 首页：四个起点和四步（partials/starts.mjs）→ 朋友进服要核对的四项 → 启动失败时的诊断 → 已经在开服的人 → 收尾。
// 旧锚点 #features、#highlights、#activity、#help 和 #sc-* 仍在对应的位置，或由 core.js 带去功能页。
import { esc, fmt } from '../partials/util.mjs';
import { layout } from '../partials/layout.mjs';
import { band, button, extLink, go, legacyAnchors, picture, uiCaption } from '../partials/ui.mjs';
import { starts } from '../partials/starts.mjs';
import { icon } from '../partials/svg.mjs';
import { repo } from '../routes.mjs';

// 原来首页九个演示的锚点，对应到功能页的哪一组
const DEMOS = { banner: 'diag', gameai: 'ai', music: 'music', handover: 'handover', cart: 'mods', pending: 'modpack', adopt: 'takeover', world: 'world', account: 'tunnel' };

// 「已经在开服」四张卡片图标方块的底色，取 tokens.json 的 icon 色板
const VET_TINT = [3, 2, 0, 7];

export default function home(ctx) {
  const { L, data, cfg } = ctx;
  const H = L.home, F = H.friends, E = H.end;
  const doc = (d) => (ctx.hasDoc(d[0], d[1]) ? ctx.docHref(d[0], d[1]) + (d[2] ? `#${d[2]}` : '') : ctx.href('docs'));
  const st = data.latest_stable, bt = data.show_beta ? data.latest_beta : null;

  const startBand = `<section class="home-hero" id="start"><div class="wrap">
 <h1 class="pix">${H.start.h1.map((x) => `<span>${esc(x)}</span>`).join(ctx.lang === 'en' ? ' ' : '<wbr>')}</h1>
 <p class="lead">${esc(H.start.lead)}</p>
 ${starts(ctx)}
</div></section>`;

  // 朋友进服前核对四项：左边选网络，联机地址那一行和左边的实图一起换，只用单选按钮和 CSS
  const line = (r) => `<p>${esc(r.d)}</p>${r.more ? go(doc(r.doc), r.more) : ''}`;
  const rows = F.rows.map((r, i) => `<div class="ck-row${r.lan ? ' ck-net' : ''}"${r.lan ? ' id="sc-account"' : ''} style="--i:${i}"><dt><span class="ck-box" aria-hidden="true">${icon('check')}</span>${esc(r.t)}</dt><dd>${r.lan ? ['lan', 'wan'].map((k) => `<div class="net net-${k}"><b class="net-t">${esc(F[k])}</b>${line(r[k])}</div>`).join('') : line(r)}</dd></div>`).join('');
  const shot = (k, alt) => (alt ? `<figure class="ui-shot net net-${k}">${picture(ctx, `address-${k}.png`, { alt, sizes: '(max-width: 560px) 92vw, 420px' })}${uiCaption(ctx)}</figure>` : '');
  const friendsBand = band(`<div class="split friends">
 <div class="split-h"><h2>${esc(F.h)}</h2><p>${esc(F.p)}</p>
  <fieldset class="seg"><legend class="sr">${esc(F.legend)}</legend>${['lan', 'wan'].map((k, i) => `<label class="chip-r"><input type="radio" name="net" value="${k}"${i ? '' : ' checked'}><span>${esc(F[k])}</span></label>`).join('')}</fieldset>
  ${shot('lan', F.lanAlt)}${shot('wan', F.wanAlt)}
 </div>
 <div><dl class="checklist" data-anim>${rows}</dl><p class="ck-more">${go(doc(['networking', 'remote-and-friends', 'friends-checklist']), F.all)}${go(doc(['troubleshooting', 'port-firewall-frpc']), F.trouble)}</p></div>
</div>`, { tone: 'base', id: 'friends' });

  const diagBand = band(`<div class="split is-media" id="sc-banner">
 <div class="split-h"><h2>${esc(H.diag.h)}</h2><p>${esc(H.diag.p)}</p>${go(doc(['troubleshooting', 'error-banner-index']), H.diag.more)}</div>
 <figure class="ui-shot" data-anim>${picture(ctx, 'diagnosis.png', { phone: 'diagnosis-phone.png', alt: H.diag.alt, sizes: '(max-width: 900px) 92vw, 695px' })}${uiCaption(ctx, H.diag.cap)}</figure>
</div>`, { tone: 'surface', id: 'highlights' });

  const veteranBand = band(`<div class="split">
 <div class="split-h"><h2>${esc(H.veteran.h)}</h2><p>${esc(H.veteran.p)}</p><span id="sc-handover"></span><span id="sc-cart"></span><span id="sc-music"></span><span id="sc-gameai"></span>${go(ctx.href('features'), H.veteran.all)}</div>
 <ul class="veteran" data-anim>${H.veteran.items.map((it, i) => `<li class="vet"${i ? '' : ' id="sc-adopt"'} style="--i:${i}"><span class="ico" style="--c:var(--icon-${VET_TINT[i % VET_TINT.length]})">${icon(it.icon || 'block')}</span><div><a href="${esc(doc(it.doc))}">${esc(it.t)}</a><p>${esc(it.d)}</p></div></li>`).join('')}</ul>
</div>`, { tone: 'base', id: 'features' });

  const rel = (r, text, more) => (r ? `<span>${esc(fmt(text, { tag: r.tag, date: r.day_local }))} ${go(ctx.href('release', { tag: r.tag }), more)}</span>` : '');
  const endBand = band(`<div class="home-end">
 <div><h2>${esc(E.h)}</h2><p>${esc(E.p)}</p></div>
 <div class="cta">${button({ href: ctx.href('download'), label: E.download, primary: true })}${button({ href: doc(['server-setup', 'create-server']), label: E.guide })}</div>
 <div class="home-meta"><p>${esc(E.helpLead)}${ctx.lang === 'en' ? ': ' : '：'}<a href="${ctx.href('docs')}">${esc(E.docs)}</a> · <a href="${esc(doc(['faq', 'general-faq']))}">${esc(E.faq)}</a> · <a href="${ctx.href('feedback')}">${esc(E.feedback)}</a></p>
  <p id="activity">${rel(st, E.stable, E.stableMore)} ${rel(bt, E.beta, E.betaMore)}</p>
  <p>${esc(E.license)} ${extLink(ctx, repo(cfg), E.source)} ${go(ctx.href('about'), E.about)}</p></div>
</div>`, { tone: 'tint', id: 'help' });

  const legacy = legacyAnchors(Object.fromEntries(Object.entries(DEMOS).map(([k, g]) => [`sc-${k}`, `${ctx.href('features')}#${g}`])));

  return layout(ctx, { title: L.site.title, desc: L.site.description, main: [legacy, startBand, friendsBand, diagBand, veteranBand, endBand].join('\n'), fullBleed: true });
}
