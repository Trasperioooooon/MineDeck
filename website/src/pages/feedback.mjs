// 反馈页：先写明报告怎么送出去，再填表（保留全部脱敏与提交通道逻辑）；右侧是提交前先看的几处和日志位置。
import { esc, fmt } from '../partials/util.mjs';
import { layout } from '../partials/layout.mjs';
import { pageHead, band, go } from '../partials/ui.mjs';
import { feedbackForm, publicChannels } from '../partials/feedback-form.mjs';

export default function feedback(ctx) {
  const { L, data, cfg } = ctx;
  const F = L.feedback;
  const latest = data.releases[0];
  const faqHref = ctx.hasDoc('faq', 'general-faq') ? ctx.docHref('faq', 'general-faq') : `${ctx.href('help')}#faq`;
  const limitsHref = ctx.hasDoc('getting-started', 'requirements-limits') ? ctx.docHref('getting-started', 'requirements-limits') : `${ctx.href('help')}#limits`;
  const direct = publicChannels(cfg).some((ch) => ch.type === 'endpoint');
  const appDoc = ctx.hasDoc('troubleshooting', 'diagnostics-and-feedback') ? `${ctx.docHref('troubleshooting', 'diagnostics-and-feedback')}#in-app-report` : '';

  const headBand = band(pageHead(ctx, { h: F.h, lead: esc(F.lead), crumbs: [ctx.crumb('home', L.crumbHome), ctx.crumb('feedback', L.nav.feedback)] }), { tone: 'tint', cls: 'page-band-head' });

  // 先写明报告怎么送出去，免得填完才发现走不通
  const [gh, app, form] = F.ways;
  const way = (w, p, more = '') => `<div><h2>${esc(w.h)}</h2><p>${esc(p)}</p>${more}</div>`;
  const ways = `<div class="ways">${way(gh, gh.p)}${direct ? way(app, F.wayDirect) : way(app, app.p, appDoc ? go(appDoc, app.more) : '')}${way(form, form.p)}</div>`;
  const bodyBand = band(`${ways}
<div class="fb-layout">
 <div>${feedbackForm(ctx)}</div>
 <aside class="fb-side">
  <section><h2>${esc(F.before)}</h2><ul><li><a href="${esc(faqHref)}">${esc(F.beforeFaq)}</a></li><li><a href="${esc(limitsHref)}">${esc(F.beforeLimits)}</a></li>${latest ? `<li><a href="${ctx.href('release', { tag: latest.tag })}">${esc(fmt(F.beforeLatest, { tag: latest.tag }))}</a></li>` : ''}</ul></section>
  <section><h2>${esc(F.logsH)}</h2><ul>${F.logsItems.map((s) => `<li>${esc(s)}</li>`).join('')}</ul></section>
 </aside>
</div>`, { tone: 'base' });

  return layout(ctx, { title: F.title, desc: F.desc, main: [headBand, bodyBand].join('\n'), fullBleed: true });
}
