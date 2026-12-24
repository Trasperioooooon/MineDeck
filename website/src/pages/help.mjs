// 帮助页：快速开始、常用入口、文档直达卡（保留旧 #faq-* 书签）与精简已知边界（#limits 直接可读）。
import { esc } from '../partials/util.mjs';
import { layout } from '../partials/layout.mjs';
import { pageHead, toc, secHead, go, band, shotPlaceholder } from '../partials/ui.mjs';

export default function help(ctx) {
  const { L, C } = ctx;
  const H = C.help;
  const D = L.docs;
  const moveCard = (msg, cta, href) => `<div class="card more-box"><span>${esc(msg)}</span><div class="help-doc-more">${go(href, cta)}</div></div>`;
  const FAQ_TARGET = {
    'faq-java': { cat: 'faq', slug: 'general-faq', zh: 'java', en: 'java' },
    'faq-remote': { cat: 'faq', slug: 'general-faq', zh: 'remote', en: 'remote-play' },
    'faq-versions': { cat: 'faq', slug: 'general-faq', zh: 'versions', en: 'cores' },
    'faq-crash': { cat: 'faq', slug: 'general-faq', zh: 'crash', en: 'crashes' },
    'faq-ai': { cat: 'faq', slug: 'general-faq', zh: 'ai', en: 'ai-cost' },
    'faq-friends': { cat: 'faq', slug: 'general-faq', zh: 'friends', en: 'friends-mods' },
    'faq-beta': { cat: 'faq', slug: 'general-faq', zh: 'beta', en: 'channels' },
    'faq-smartscreen': { cat: 'getting-started', slug: 'download-install', zh: 'smartscreen', en: 'smartscreen' },
    'faq-firewall': { cat: 'faq', slug: 'general-faq', zh: 'firewall', en: 'firewall' },
  };
  const faqLegacy = (items) => {
    const lang = ctx.lang === 'en' ? 'en' : 'zh';
    const lis = items.map((f) => {
      const t = FAQ_TARGET[f.id];
      if (!t) return '';
      const href = ctx.docHref(t.cat, t.slug) + (t[lang] ? `#${t[lang]}` : '');
      return `<li><a id="${esc(f.id)}" href="${esc(href)}">${esc(f.q)}</a></li>`;
    }).join('');
    return `<ul class="card list help-faq-legacy">${lis}</ul>`;
  };
  const faqBody = ctx.hasDoc('faq', 'general-faq')
    ? moveCard(D.helpFaqMoved, D.helpFaqCta, ctx.docHref('faq', 'general-faq')) + faqLegacy(H.faq.items)
    : `<div class="faq">${H.faq.items.map((f) => `<details class="card" id="${esc(f.id)}"><summary>${esc(f.q)}</summary><p>${esc(f.a)}</p><a class="anchor" href="#${esc(f.id)}" aria-label="#">#</a></details>`).join('')}</div>`;
  const dataBody = ctx.hasDoc('getting-started', 'data-migration-uninstall')
    ? moveCard(D.helpDataMoved, D.helpDataCta, ctx.docHref('getting-started', 'data-migration-uninstall'))
    : `<ul class="card list">${H.data.items.map((s) => `<li>${s}</li>`).join('')}</ul>`;
  // #limits 直接展示精简边界列表，让页脚链接一次直达内容，下方再附完整文档入口
  const limitsList = `<ul class="card list">${H.limits.items.map((s) => `<li>${esc(s)}</li>`).join('')}</ul>`;
  const limitsBody = ctx.hasDoc('getting-started', 'requirements-limits')
    ? limitsList + moveCard(D.helpLimitsMoved, D.helpLimitsCta, ctx.docHref('getting-started', 'requirements-limits'))
    : limitsList;
  const startShotCaption = (L.shots.items.find((s) => s.f === '01-servers.png') || {}).c || L.shots.sub;
  const sections = [
    {
      id: 'start',
      h: H.start.h,
      body: `<ol class="steps">${H.start.steps.map((s) => `<li><span>${s}</span></li>`).join('')}</ol><figure class="card help-shot"><img src="${ctx.a('01-servers.png')}" alt="${esc(L.home.shotAlt)}" width="1440" height="900" loading="lazy"><figcaption>${esc(startShotCaption)}</figcaption></figure>${(H.start.shot || H.start.placeholder) ? shotPlaceholder(ctx, H.start.shot || H.start.placeholder) : ''}`,
    },
    { id: 'entries', h: H.entries.h, body: `<ul class="card list">${H.entries.items.map((s) => `<li>${s}</li>`).join('')}</ul>` },
    { id: 'faq', h: H.faq.h, body: faqBody },
    { id: 'data', h: H.data.h, body: dataBody },
    { id: 'limits', h: H.limits.h, body: limitsBody },
  ];

  const headBand = band(`${pageHead(ctx, { h: H.title, lead: esc(H.lead), crumbs: [ctx.crumb('home', L.crumbHome), ctx.crumb('help', H.title)] })}`, { tone: 'tint', cls: 'page-band-head' });

  const bodyBand = band(`<div class="with-toc">
 <aside class="toc-col">${toc(H.toc || L.tocTitle, sections.map((s) => ({ id: s.id, text: s.h })))}</aside>
 <div class="toc-main">
 ${sections.map((s) => `<section class="sec-s" id="${s.id}">${secHead({ h: s.h })}${s.body}</section>`).join('\n')}
 <div class="card more-box"><b>${esc(H.more.h)}</b><div class="more-box-acts">${go(ctx.href('docs'), D.h)}${go(ctx.href('feedback'), H.more.feedback)}</div></div>
 </div>
</div>`, { tone: 'base' });

  return layout(ctx, { title: L.help.title, desc: H.desc, main: [headBand, bodyBand].join('\n'), fullBleed: true });
}
