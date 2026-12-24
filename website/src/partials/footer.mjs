// 页脚（ARCH 3.3）：四组链接 + 备案号占位、免责声明、字体许可、数据更新时间。
import { esc, fmt } from './util.mjs';
import { extLink } from './ui.mjs';

const get = (L, path) => path.split('.').reduce((o, k) => o && o[k], L);

/** OpenFrp 致谢，页脚和关于页共用。原文同 README，方括号里是链接 */
export const openfrpCredit = (ctx) => esc(ctx.L.footer.openfrp).replace(/\[([^\]]+)\]/, (m, t) => extLink(ctx, 'https://github.com/ZGIT-Network/OPENFRP-APIDOC', '', { html: t }));

export function footer(ctx) {
  const { L, cfg, page, data } = ctx;
  const icp = cfg.beian.icp ? extLink(ctx, 'https://beian.miit.gov.cn/', cfg.beian.icp) : esc(L.footer.pending);
  const psb = cfg.beian.psb
    ? extLink(ctx, `https://beian.mps.gov.cn/#/query/webSearch?code=${cfg.beian.psbCode}`, cfg.beian.psb)
    : esc(L.footer.psbPending || L.footer.pending);
  const link = (n) => n.ext ? extLink(ctx, n.ext(cfg), get(L, n.label))
    : n.file ? `<a href="${ctx.root}${n.file}">${esc(get(L, n.label))}</a>`
    : `<a href="${ctx.href(n.route)}${n.hash ? '#' + n.hash : ''}">${esc(get(L, n.label))}</a>`;
  const groups = ctx.footer.map((g) => `<div class="foot-col"><b>${esc(L.footer[g.h])}</b>${g.links.map(link).join('')}</div>`).join('');
  const langCol = page.noAlt ? '' : `<div class="foot-col"><b>${esc(L.footer.language)}</b><a href="${ctx.link(page.urls.zh)}" lang="zh-CN" hreflang="zh-CN" data-set-lang="zh">中文</a><a href="${ctx.link(page.urls.en)}" lang="en" hreflang="en" data-set-lang="en">English</a></div>`;
  const asOf = fmt(L.footer.dataAsOf, { date: new Date(Date.parse(data.generated_at) + cfg.timezoneOffsetHours * 3600e3).toISOString().slice(0, 16).replace('T', ' ') });
  return `<div class="dirt" aria-hidden="true"></div>
<footer><div class="wrap">
 <div class="foot-nav">${groups}${langCol}</div>
 <div class="row"><span>${esc(L.footer.copyright)}</span><span>${fmt(esc(L.footer.icp), { v: icp })}</span>${cfg.beian.psb || ctx.lang === 'zh' ? `<span>${fmt(esc(L.footer.psb), { v: psb })}</span>` : ''}</div>
 <p>${esc(L.footer.disclaimer)}</p>
 <p>${openfrpCredit(ctx)}</p>
 <p>${esc(L.footer.fonts)} <a href="${ctx.link('/assets/licenses/')}">${esc(L.footer.fontLicenses)}</a> · ${esc(asOf)}</p>
</div></footer>
</body></html>
`;
}
