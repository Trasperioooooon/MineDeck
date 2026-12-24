// 下载页：先选 Windows 或 Linux，再一路走到朋友进来。两个系统的面板同一个排法：上面是文件和要注意的事，草皮下是接着做的四步。
// 有脚本时两个面板用单选按钮切换（core.js 按网址里的锚点选好）；没有脚本时两个面板依次排开。
// 旧锚点 #install、#verify、#requirements、#mirror、#linux、#companion、#history 都保留，指到折叠里的会自动展开。
import { esc, fmt } from '../partials/util.mjs';
import { layout } from '../partials/layout.mjs';
import { pageHead, secHead, copyable, cmdBlock, go, button, extLink, versionBadge, band, shotPlaceholder } from '../partials/ui.mjs';
import { linuxInstall, phoneNote, releaseMeta } from '../partials/release.mjs';
import { illustration } from '../partials/svg.mjs';
import { ground } from '../partials/pixel.mjs';
import { stepList } from '../partials/starts.mjs';

const codeSpans = (s) => esc(s).replace(/`([^`]+)`/g, '<code>$1</code>');

export default function download(ctx) {
  const { L, data } = ctx;
  const D = L.download;
  const st = data.latest_stable, bt = data.show_beta ? data.latest_beta : null;
  const exe = st && st.exe;
  // Linux 压缩包优先取正式版的，正式版没带时取正在展示的测试版的
  const lin = [st, bt].find((r) => r && Object.keys(r.linux).length);
  const zh = ctx.lang === 'zh';
  // 中文站先给镜像，英文站先给 GitHub；另一个来源放在按钮下面一行
  const sources = (f) => {
    const mirror = f.mirror_url && { href: f.mirror_url, name: D.mirrorName }, gh = { href: f.github_url, name: 'GitHub', ext: true };
    return zh ? [mirror || gh, mirror && gh] : [gh, mirror];
  };
  const altLink = (s) => (!s ? '' : `<p class="dl-alt">${s.ext ? extLink(ctx, s.href, fmt(D.altFrom, { source: s.name })) : `<a href="${esc(s.href)}">${esc(fmt(D.altFrom, { source: s.name }))}</a>`}</p>`);
  const fold = (id, h, body) => `<details class="fold"${id ? ` id="${id}"` : ''}><summary>${esc(h)}</summary><div class="fold-body">${body}</div></details>`;

  // ---------- Windows ----------
  const [main, alt] = exe ? sources(exe) : [];
  const win = !exe ? '' : `<section class="os-panel" data-os="windows" aria-label="Windows">
 <div class="wrap dl-top">
  <div class="card dl-main">
   <h2>MineDeck.exe</h2>
   <p class="dl-meta">${esc(st.tag)} · ${esc(exe.size_label)} · ${esc(st.day_local)}　${go(ctx.href('release', { tag: st.tag }), D.notesLink)}</p>
   ${phoneNote(ctx)}
   <div class="cta has-phone-note">${button({ href: main.href, label: D.winBtn, sub: fmt(D.from, { source: main.name }), primary: true, icon: 'arrow', ext: main.ext, ctx, attrs: { 'data-dl': true } })}</div>
   ${altLink(alt)}
   <p class="dl-need">${esc(D.winNeed)}</p>
   <div class="folds">
    ${fold('verify', D.verifyH, `<p>${esc(D.verifyP)}</p>${exe.sha256 ? `<p class="sha-row"><small>SHA-256</small>${copyable(ctx, exe.sha256, { label: L.release.copySha })}</p>` : ''}${cmdBlock(ctx, `Get-FileHash .\\${exe.name} -Algorithm SHA256`)}`)}
    ${fold('requirements', D.reqH, `<ul>${D.req.map((s) => `<li>${codeSpans(s)}</li>`).join('')}</ul>`)}
    ${zh ? fold('mirror', D.mirrorH, `<p>${esc(D.mirrorP)}</p>`) : '<span id="mirror"></span>'}
   </div>
  </div>
  <div class="dl-guard" id="install">
   <h2>${esc(D.guardH)}</h2>
   <p>${esc(D.guardP)}</p>
   <figure class="smart">${illustration('smartscreen', { label: D.smartAria, text: D.smart })}<figcaption>${esc(D.smartCap)}</figcaption></figure>
   <div class="folds">
    ${fold('', D.unsignedH, `<p>${esc(D.unsignedP)}</p>`)}
    ${fold('', D.avH, `<p>${codeSpans(D.avP)}</p>`)}
   </div>
  </div>
 </div>
 ${ground('ground-win')}
 <div class="under"><div class="wrap"><p class="dl-started" role="status" data-dl-note hidden>${esc(D.started)}</p>${stepList(ctx, D.winSteps)}</div></div>
</section>`;

  // ---------- Linux ----------
  const archs = lin ? Object.entries(lin.linux) : [];
  const linux = !lin ? '' : `<section class="os-panel" data-os="linux" id="linux" aria-label="Linux">
 <div class="wrap dl-top">
  <div class="card dl-main">
   <h2>${esc(D.linux.h)}</h2>
   <p class="dl-meta">${esc(lin.tag)}${lin.prerelease ? ' ' + versionBadge(L, lin) : ''} · ${esc(lin.day_local)}　${go(ctx.href('release', { tag: lin.tag }), D.notesLink)}</p>
   <p class="dl-need">${esc(lin.prerelease ? D.linux.pBeta : D.linux.p)}</p>
   <fieldset class="seg"><legend>${esc(D.linux.archH)}</legend>${archs.map(([a], i) => `<label class="chip-r"><input type="radio" name="arch" value="${esc(a)}"${i ? '' : ' checked'}><span>${esc(D.linux.arch[a] || a)}</span></label>`).join('')}</fieldset>
   ${archs.map(([a, f]) => `<div class="arch arch-${esc(a)}">${cmdBlock(ctx, linuxInstall(ctx, f), { label: D.linux.cmdAria })}
    <p class="dl-alt">${extLink(ctx, f.github_url, `${f.name}`)} ${esc(f.size_label)}</p></div>`).join('\n   ')}
  </div>
  <div class="dl-guard">
   <h2>${esc(D.linux.nextH)}</h2>
   ${D.linux.next.map((s) => `<p>${codeSpans(s)}</p>`).join('\n   ')}
   ${ctx.hasDoc('getting-started', 'linux-install') ? `<p>${go(ctx.docHref('getting-started', 'linux-install'), D.linux.doc)}</p>` : ''}
  </div>
 </div>
 ${ground('ground-linux')}
 <div class="under"><div class="wrap">${stepList(ctx, D.linuxSteps)}</div></div>
</section>`;

  const head = `<div class="wrap">${pageHead(ctx, { h: D.h, lead: esc(D.lead), crumbs: [ctx.crumb('home', L.crumbHome), ctx.crumb('download', D.h)] })}
${linux && win ? `<fieldset class="os-tabs js-only"><legend class="sr">${esc(D.osLegend)}</legend>${[['windows', D.osWin], ['linux', D.osLinux]].map(([v, t], i) => `<label class="os-tab"><input type="radio" name="os" value="${v}"${i ? '' : ' checked'}><span>${esc(t)}</span></label>`).join('')}</fieldset>` : ''}</div>`;

  // ---------- 其他版本、伙伴模组 ----------
  const companions = st ? st.assets.filter((a) => a.kind.startsWith('companion')) : [];
  const beta = bt && bt.exe ? `<div class="dl-beta"><h3>${esc(D.beta)}</h3>${releaseMeta(ctx, bt)}<p>${esc(D.betaWarn)}</p><div class="cta">${sources(bt.exe).filter(Boolean).map((s) => button({ href: s.href, label: fmt(D.from, { source: s.name }), size: 'sm', ext: s.ext, ctx })).join('')}</div>${go(ctx.href('release', { tag: bt.tag }), D.notesLink)}</div>` : '';
  const mods = companions.length ? `<div class="dl-mods" id="companion"><h3>${esc(D.companionH)}</h3><p>${esc(D.companionP)}</p><ul>${companions.map((f) => `<li><b>${esc(f.kind === 'companion-neoforge' ? D.companionNeo : D.companionForge)}</b> ${sources(f).filter(Boolean).map((s) => (s.ext ? extLink(ctx, s.href, s.name) : `<a href="${esc(s.href)}">${esc(s.name)}</a>`)).join(' · ')} <small>${esc(f.size_label)}</small></li>`).join('')}</ul>${D.companionShot ? shotPlaceholder(ctx, D.companionShot) : ''}</div>` : '';
  const other = band(`${secHead({ h: D.otherH, more: go(ctx.href('releases'), D.allVersions) })}
<div class="dl-other">${beta}${mods}</div>`, { tone: 'base', id: 'history' });

  return layout(ctx, { title: D.title, desc: D.desc, main: `<div class="dl-page">${head}\n${win}\n${linux}</div>\n${other}`, fullBleed: true });
}
