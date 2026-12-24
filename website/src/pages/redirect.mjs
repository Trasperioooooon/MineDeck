// 旧地址跳转页：meta refresh + canonical，没有脚本也能跳。
// anchors(ctx) 返回 { 旧锚点: 新地址 }：有脚本时按网址里的锚点去到对应的位置，没有脚本时一律到新页面。
import { esc } from '../partials/util.mjs';

export default (to, { anchors } = {}) => (ctx) => {
  const target = ctx.href(to);
  const crumb = ctx.crumb(to, ctx.L.nav[to]);
  const abs = ctx.cfg.siteUrl.replace(/\/$/, '') + crumb.url;
  const map = anchors ? JSON.stringify(anchors(ctx)).replace(/</g, '\\u003c') : '';
  const script = map ? `<script>(function(){var m=${map},h='';try{h=decodeURIComponent(location.hash.slice(1))}catch(e){}location.replace(m[h]||${JSON.stringify(target)})})()</script>` : '';
  return `<!DOCTYPE html><html lang="${ctx.L.lang}"><head><meta charset="utf-8"><meta name="robots" content="noindex">${script}<meta http-equiv="refresh" content="0; url=${esc(target)}"><link rel="canonical" href="${esc(abs)}"><title>MineDeck</title></head><body><p><a href="${esc(target)}">${esc(crumb.label)}</a></p></body></html>\n`;
};

/** 帮助页并进文档以后，原来的锚点各自去哪。常见问题在中英文文档里的锚点名不同 */
export function helpAnchors(ctx) {
  const i = ctx.lang === 'en' ? 1 : 0;
  const doc = (cat, slug, hash) => ctx.docHref(cat, slug) + (hash ? `#${hash}` : '');
  const faq = { java: ['java', 'java'], remote: ['remote', 'remote-play'], versions: ['versions', 'cores'], crash: ['crash', 'crashes'], ai: ['ai', 'ai-cost'], friends: ['friends', 'friends-mods'], beta: ['beta', 'channels'], firewall: ['firewall', 'firewall'] };
  return {
    start: ctx.href('download'),
    entries: doc('getting-started', 'first-launch-tour'),
    faq: doc('faq', 'general-faq'),
    ...Object.fromEntries(Object.entries(faq).map(([k, v]) => [`faq-${k}`, doc('faq', 'general-faq', v[i])])),
    'faq-smartscreen': doc('getting-started', 'download-install', 'smartscreen'),
    data: doc('getting-started', 'data-migration-uninstall'),
    limits: doc('getting-started', 'requirements-limits'),
  };
}
