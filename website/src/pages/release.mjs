// 版本详情：/releases/<tag>/。版本头（带跳到其他版本的下拉）、这一版的摘要、状态提示、文件表、发布说明全文和右侧目录、上一版/下一版、底部操作。
import { esc, fmt, zhAttr } from '../partials/util.mjs';
import { layout } from '../partials/layout.mjs';
import { crumbs, versionBadge, extLink, toc, go } from '../partials/ui.mjs';
import { fileTable, localBody } from '../partials/release.mjs';

/** 摘要是发布说明开头截下来的一段，截断时退到最后一个整句 */
const whole = (s) => (/(…|\.\.\.)$/.test(s) && s.includes('。') ? s.slice(0, s.lastIndexOf('。') + 1) : s);

export default function release(ctx) {
  const { L, data, cfg, page } = ctx;
  const R = L.release;
  const r = data.byTag[page.params.tag];
  const by = (t) => t && data.byTag[t];
  const channel = (x) => (x.prerelease ? L.log.betaF : L.log.stable);
  // 状态提示条：只出现一条
  const notice = r.newer_same
    ? `<p class="notice"><a href="${ctx.href('release', { tag: r.newer_same })}">${esc(fmt(R.newer, { channel: channel(r), tag: r.newer_same }))} →</a></p>`
    : r.prerelease ? `<p class="notice">${esc(R.betaNote)}</p>`
    : r.legacy ? `<p class="notice">${esc(R.legacyNote)}</p>` : '';
  const since = r.days_since_prev == null ? R.first : r.days_since_prev === 0 ? R.sameDay : r.days_since_prev === 1 ? R.sincePrev1 : fmt(R.sincePrev, { n: r.days_since_prev });
  const pagerItem = (t, label, cls) => {
    const x = by(t);
    return x ? `<a class="card ${cls}" href="${ctx.href('release', { tag: x.tag })}"><small>${esc(label)}</small><b>${esc(x.tag)}</b></a>` : '<span></span>';
  };
  const jump = `<form class="vjump js-only" action="${ctx.href('releases')}" data-jump><label><span>${esc(R.jump)}</span><select name="v">${data.releases.map((x) =>
    `<option value="${ctx.href('release', { tag: x.tag })}"${x.tag === r.tag ? ' selected' : ''}>${esc(x.tag)}${x.prerelease ? ' · ' + esc(L.log.betaF) : ''}</option>`).join('')}</select></label></form>`;
  const notesToc = r.toc.length > 3 ? toc(R.toc, r.toc) : '';
  const main = `${crumbs(ctx, [ctx.crumb('home', L.crumbHome), ctx.crumb('releases', L.log.h), ctx.crumb('release', r.tag, { tag: r.tag })])}
<article class="rel-main">
  <header class="rel-head">
   <h1 class="pix page-title">${esc(r.tag)}</h1>
   <div class="meta">${versionBadge(L, r)}<time datetime="${esc(r.published_at)}">${esc(r.date_local)} ${esc(L.tzLabel)}</time><span>${esc(since)}</span>${r.exe ? `<span>${esc(r.exe.name)} · ${esc(r.exe.size_label)}</span>` : ''}</div>
   ${jump}
   ${R.notesLang ? `<p class="rel-sum muted">${esc(R.notesLang)}</p>` : ''}${r.summary ? `<p class="rel-sum"${zhAttr(ctx)}>${esc(whole(r.summary))}</p>` : ''}
  </header>
  ${notice}
  <section class="sec-s" id="files"><h2 class="sub-h">${esc(R.files)}</h2>${L.home.start.uiZh ? `<p class="muted">${esc(L.home.start.uiZh)}</p>` : ''}${fileTable(ctx, r)}</section>
  <div class="rel-body${notesToc ? ' has-toc' : ''}">
  ${notesToc ? `<aside class="rel-toc">${notesToc}</aside>` : ''}
  <section class="sec-s" id="notes"><h2 class="sub-h">${esc(R.notes)}</h2>
   ${r.body_html ? `<div class="notes"${zhAttr(ctx)}>${localBody(ctx, r)}</div>` : `<p class="muted">${esc(L.log.noNotes)}</p>`}
  </section>
  </div>
  <nav class="pager" aria-label="${esc(R.versions)}">${pagerItem(r.prev, R.prev, 'prev')}${pagerItem(r.next, R.next, 'next')}</nav>
  ${r.prev_same && r.prev_same !== r.prev ? `<p class="more">${go(ctx.href('release', { tag: r.prev_same }), `${R.prevSame}${ctx.lang === 'zh' ? '：' : ': '}${r.prev_same}`)}</p>` : ''}
  <div class="rel-acts">
   <a class="btn" href="${ctx.href('feedback')}?version=${encodeURIComponent(r.tag)}${r.prerelease ? '&amp;kind=beta' : ''}"><span>${esc(R.feedback)} →</span></a>
   ${extLink(ctx, r.html_url, R.viewGithub)}
   ${r.compare_url ? extLink(ctx, r.compare_url, R.compare) : ''}
  </div>
</article>`;
  return layout(ctx, { title: fmt(R.title, { tag: r.tag }), desc: fmt(R.desc, { tag: r.tag }), main });
}
