// 首页首屏：四个起点站在草皮线上，选哪个，草皮下的前三步跟着换；第四步「朋友进来」四条路共用一格。
// 切换靠单选按钮加 CSS 的 :has()，关掉脚本也能换；不支持 :has() 的浏览器里四条路依次排开（pages.css）。
// 文案和步骤在 content/ui.*.json 的 home.start，配图是真界面的局部（scripts/shoot.mjs）。
import { esc } from './util.mjs';
import { arrow, button, go, picture, rich, uiCaption } from './ui.mjs';
import { phoneCopy } from './release.mjs';
import { ground, pixelArt } from './pixel.mjs';

// 起点标题里的 | 是允许断行的位置，窄屏上不把「服务器」拆开
const soft = (s) => esc(s).replace(/\|/g, '<wbr>');
const flat = (s) => esc(s).replace(/\|/g, '');

/** 带 Linux 压缩包的版本：先稳定版，再正在显示的测试版；都没有时返回 undefined */
export const linuxRelease = (data) => [data.latest_stable, data.show_beta ? data.latest_beta : null].find((r) => r && Object.keys(r.linux).length);

/** 每条路第一步里的动作。都去下载页，不直接下文件：未签名的处理和首次运行的步骤在那一页 */
function action(ctx, item, S) {
  const dl = ctx.href('download');
  const tour = ctx.hasDoc('getting-started', 'first-launch-tour') ? go(ctx.docHref('getting-started', 'first-launch-tour'), S.tour) : '';
  const zhOnly = S.uiZh ? `<p class="step-note">${esc(S.uiZh)}</p><p class="step-note step-links">${tour}${go(`${ctx.root}feed.xml`, S.follow)}</p>` : '';
  if (item.id === 'cloud') return `<div class="cta">${button({ href: `${dl}#linux`, label: S.linuxBtn, primary: true })}</div>${zhOnly}`;
  const st = ctx.data.latest_stable;
  return `<div class="off-phone"><div class="cta">${button({ href: dl, label: S.dlBtn, primary: true })}</div>
    <p class="step-note">${st ? `${esc(st.tag)}<br>` : ''}${esc(S.sign).replace(/\[([^\]]+)\]/, `<a href="${dl}#install">$1</a>`)}</p></div>
   <div class="on-phone">${phoneCopy(ctx, S.phoneCopy, go(dl, S.phoneGo))}</div>${zhOnly}`;
}

/** 带配图的步骤，首页和下载页共用。extra(i) 可以在某一步后面插入按钮之类的内容 */
export function stepList(ctx, steps, { extra = () => '', lead = false, level = 2 } = {}) {
  const more = (s) => (s.more && ctx.hasDoc(s.doc[0], s.doc[1]) ? go(ctx.docHref(s.doc[0], s.doc[1]) + (s.doc[2] ? `#${s.doc[2]}` : ''), s.more) : '');
  // 本来就宽的图在手机上占满一栏，不然字缩得看不清
  const wide = (img) => (ctx.data.images[`${img}.png`] || {}).width > 320;
  return `<ol class="path-steps">${steps.map((s, i) => `
   <li style="--i:${i}"><h${level}>${esc(s.t)}</h${level}><p>${rich(ctx, s.d)}</p>${extra(i)}${s.img ? `<figure${wide(s.img) ? ' class="is-wide"' : ''}>${picture(ctx, `${s.img}.png`, { alt: s.alt || '', sizes: '(max-width: 560px) 260px, (max-width: 900px) 44vw, 296px', lead })}${uiCaption(ctx, s.cap)}</figure>` : ''}${more(s)}</li>`).join('')}
  </ol>`;
}

export function starts(ctx) {
  const S = ctx.L.home.start;
  const lin = linuxRelease(ctx.data);
  const items = S.items.filter((it) => it.id !== 'cloud' || lin);
  const beta = (it) => (it.id === 'cloud' && lin.prerelease ? `<span class="badge bt">${esc(ctx.L.log.betaF)}</span>` : '');
  const options = items.map((it, i) => `<label class="start" style="--i:${i}"><input type="radio" name="start" value="${esc(it.id)}"${i ? '' : ' checked'}><span class="start-art">${pixelArt(it.art)}</span><span class="start-txt"><b>${soft(it.t)}</b><small>${esc(it.d)}</small>${beta(it)}</span></label>`).join('\n  ');
  // Linux 包只在测试版里有时，Windows 端的说法也按测试版写
  const step = (s) => (s.dBeta && lin.prerelease ? { ...s, d: s.dBeta } : s);
  const paths = items.map((it) => `<section class="path path-${esc(it.id)}"><h2 class="path-t">${flat(it.t)}</h2>
  ${stepList(ctx, [it.first || S.get, ...it.steps.map(step)], { extra: (i) => (i === 0 ? action(ctx, it, S) : ''), lead: it.id === 'new', level: 3 })}
 </section>`).join('\n ');
  // 控制台上沿探出头的两个人：日志里 Steve、Alex 进来的那两行出现时各冒出来一个
  const pals = `<span class="log-pals" aria-hidden="true">${pixelArt('pal1', { cls: 'pal' })}${pixelArt('pal2', { cls: 'pal' })}</span>`;
  const join = `<div class="path-end"><ol class="path-steps" start="4"><li style="--i:3"><h2>${esc(S.joinT)}</h2>
   ${items.map((it) => `<p class="say say-${esc(it.id)}">${esc(it.join)}</p>`).join('')}
   <figure class="log" data-anim="log"><span class="log-shot">${pals}${picture(ctx, 'done.png', { alt: S.logAlt, sizes: '(max-width: 560px) 92vw, 416px', lead: true })}</span>${uiCaption(ctx, S.logCap, { part: false })}</figure>
   <a class="read-more" href="#friends">${esc(S.joinMore)} ${arrow('↓')}</a></li></ol></div>`;
  return `<fieldset class="starts"><legend class="sr">${esc(S.legend)}</legend>
  ${options}
 </fieldset>
 <span id="sc-pending"></span><span id="sc-world"></span>
</div>
${ground()}
<div class="under"><div class="wrap paths">
 <div>${paths}</div>
 ${join}
</div>`;
}
