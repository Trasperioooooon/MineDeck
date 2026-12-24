// 吸顶顶栏：品牌、主导航、GitHub 图标（外链）、语言切换、外观深浅切换、「下载 v{稳定版}」按钮。
// 窄屏把导航收进 <details> 菜单，无 JS 也能展开。当前栏目加 aria-current="page"。
import { esc, fmt } from './util.mjs';
import { icon } from './svg.mjs';
import { extLink } from './ui.mjs';
import { repo } from '../routes.mjs';

export function nav(ctx) {
  const { L, page, data } = ctx;
  const links = ctx.nav.map((id) => `<a href="${ctx.href(id)}"${page.section === id ? ' aria-current="page"' : ''}>${esc(L.nav[id])}</a>`).join('');
  const gh = extLink(ctx, repo(ctx.cfg), '', {
    cls: 'gh-ico',
    aria: L.nav.githubAria,
    title: L.nav.githubAria,
    html: `${icon('code')}<span class="gh-txt">${esc(L.nav.github)}</span>`,
  });
  const other = page.lang === 'zh' ? 'en' : 'zh';
  const lang = page.noAlt ? '' : `<span class="lang" role="group" aria-label="${esc(L.langSwitchAria)}">${page.lang === 'zh'
    ? `<span aria-current="true">中</span><a href="${ctx.link(page.urls[other])}" hreflang="en" lang="en" data-set-lang="en">EN</a>`
    : `<a href="${ctx.link(page.urls[other])}" hreflang="zh-CN" lang="zh-CN" data-set-lang="zh">中</a><span aria-current="true">EN</span>`}</span>`;
  const T = L.theme || { label: '外观', auto: '跟随系统', light: '浅色', dark: '深色' };
  const themeSep = page.lang === 'zh' ? '：' : ': ';
  const themeInit = `${T.label}${themeSep}${T.auto}`;
  const themeBtn = `<button type="button" class="theme-btn js-only" data-theme-toggle data-mode="auto" data-label="${esc(T.label)}" data-auto="${esc(T.auto)}" data-light="${esc(T.light)}" data-dark="${esc(T.dark)}" aria-label="${esc(themeInit)}" title="${esc(themeInit)}">${icon('theme-auto', { cls: 'th-ico th-auto' })}${icon('sun', { cls: 'th-ico th-light' })}${icon('moon', { cls: 'th-ico th-dark' })}<span class="sr" data-theme-text>${esc(T.auto)}</span></button>`;
  const st = data.latest_stable;
  const dlLabel = esc(st ? fmt(L.nav.downloadBtn, { version: st.tag }) : L.nav.download);
  const dlCur = page.section === 'download' ? ' aria-current="page"' : '';
  const dl = `<a class="btn sm primary nav-dl" href="${ctx.href('download')}"${dlCur}>${dlLabel}</a>`;
  const menuDl = `<a class="btn sm primary menu-dl" href="${ctx.href('download')}"${dlCur}>${dlLabel}</a>`;
  return `<header class="site-header"><div class="wrap top">
 <a class="brand" href="${ctx.href('home')}"><img src="${ctx.a('logo-144.png')}" alt="" width="32" height="32"><span>MineDeck</span></a>
 <nav class="nav nav-main" aria-label="MineDeck">${links}</nav>
 <div class="top-r">${gh}${lang}${themeBtn}${dl}</div>
 <details class="menu">
  <summary aria-label="${esc(L.menu)}">${icon('menu')}<span>${esc(L.menu)}</span></summary>
  <div class="menu-panel card">${menuDl}<nav class="nav nav-menu" aria-label="MineDeck">${links}</nav><div class="menu-row">${gh}<span class="menu-tools">${lang}${themeBtn}</span></div></div>
 </details>
</div></header>${langHint(ctx)}`;
}

/** 给浏览器不是中文的访客：中文页顶部一条英文提示，点叉以后不再出现（只记「不再提示」，不当成选了中文）。默认藏着，由 layout.mjs 行内脚本加的 ask-en 显示，不会先出现再跳动 */
function langHint(ctx) {
  const { page, L2 } = ctx;
  if (page.lang !== 'zh' || page.noAlt) return '';
  const H = L2.langHint;
  return `<div class="lang-hint" lang="en"><div class="wrap"><p>${esc(H.p)}</p><a href="${ctx.link(page.urls.en)}" hreflang="en" data-set-lang="en">${esc(H.go)}</a><button type="button" data-hint-off aria-label="${esc(H.close)}">${icon('close')}</button></div></div>`;
}
