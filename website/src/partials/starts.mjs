// 首页首屏：四个起点站在草皮线上，选哪个，草皮下的四步跟着换。每条路的第一步都是装上 MineDeck，最后一步都是朋友进来。
// 切换靠单选按钮加 CSS 的 :has()，关掉脚本也能换；不支持 :has() 的浏览器里四条路依次排开（pages.css）。
// 文案和步骤在 content/ui.*.json 的 home.start，配图是真界面的局部（scripts/shoot.mjs）。
import { esc, fmt } from './util.mjs';
import { button, extLink, go, picture } from './ui.mjs';
import { phoneNote } from './release.mjs';
import { ground, pixelArt } from './pixel.mjs';

const codeSpans = (s) => esc(s).replace(/`([^`]+)`/g, '<code>$1</code>');

/** 每条路第一步里的动作：下载 Windows 版，或去看 Linux 安装命令 */
function action(ctx, item, S) {
  const st = ctx.data.latest_stable;
  if (item.id === 'cloud') return `<div class="cta">${button({ href: ctx.href('download') + '#linux', label: S.linuxBtn, primary: true })}</div>`;
  if (!st || !st.exe) return `<div class="cta">${button({ href: ctx.href('download'), label: ctx.L.nav.download, primary: true })}</div>`;
  const url = st.exe.mirror_url || st.exe.github_url;
  return `${phoneNote(ctx)}<div class="cta has-phone-note">${button({ href: url, label: S.dlBtn, sub: fmt(S.dlSub, { version: st.tag, size: st.exe.size_label }), primary: true, icon: 'arrow' })}</div>`;
}

/** 带配图的步骤，首页四条路和下载页共用。extra(i) 可以在某一步后面插入按钮之类的内容 */
export function stepList(ctx, steps, { extra = () => '', lead = false, level = 2 } = {}) {
  return `<ol class="path-steps">${steps.map((s, i) => `
   <li><h${level}>${esc(s.t)}</h${level}><p>${codeSpans(s.d)}</p>${extra(i)}${s.img ? `<figure>${picture(ctx, s.img, { alt: s.alt || '', sizes: '(max-width: 560px) 300px, (max-width: 900px) 44vw, 280px', lead })}</figure>` : ''}${s.log ? `<figure class="step-log" style="--lines:${Number(s.logLines)}">${picture(ctx, s.log, { alt: s.logAlt, sizes: '(max-width: 560px) 300px, (max-width: 900px) 44vw, 280px', lead })}</figure>` : ''}${s.doc && ctx.hasDoc(...s.doc) ? go(ctx.docHref(...s.doc) + (s.hash ? `#${s.hash}` : ''), s.more) : ''}</li>`).join('')}
  </ol>`;
}

export function starts(ctx) {
  const S = ctx.L.home.start;
  const options = S.items.map((it, i) => `<label class="start"><input type="radio" name="start" value="${esc(it.id)}"${i ? '' : ' checked'}><span class="start-art">${pixelArt(it.art)}</span><span class="start-txt"><b>${esc(it.t)}</b><small>${esc(it.d)}</small></span></label>`).join('\n  ');
  const paths = S.items.map((it) => `<section class="path path-${esc(it.id)}" aria-label="${esc(it.t)}">
  ${stepList(ctx, it.steps, { extra: (i) => (i === 0 ? action(ctx, it, S) : ''), lead: it.id === 'new' })}
 </section>`).join('\n ');
  return `<fieldset class="starts"><legend class="sr">${esc(S.legend)}</legend>
  ${options}
 </fieldset>
</div>
${ground()}
<div class="under"><div class="wrap">
 ${paths}
</div>`;
}
