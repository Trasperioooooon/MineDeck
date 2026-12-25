// 旧地址跳转页：meta refresh + canonical，没有脚本也能跳。
import { esc } from '../partials/util.mjs';

export default (to) => (ctx) => {
  const target = ctx.href(to);
  const crumb = ctx.crumb(to, ctx.L.nav[to]);
  const abs = ctx.cfg.siteUrl.replace(/\/$/, '') + crumb.url;
  return `<!DOCTYPE html><html lang="${ctx.L.lang}"><head><meta charset="utf-8"><meta name="robots" content="noindex"><meta http-equiv="refresh" content="0; url=${esc(target)}"><link rel="canonical" href="${esc(abs)}"><title>MineDeck</title></head><body><p><a href="${esc(target)}">${esc(crumb.label)}</a></p></body></html>\n`;
};
