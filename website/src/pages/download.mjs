// 下载页：先选 Windows 或 Linux，再一路走到朋友进来。两个系统的面板同一个排法：上面是文件和要注意的事，草皮下是接着做的四步。
// 有脚本时两个面板用单选按钮切换（core.js 按网址里的锚点选好）；没有脚本时两个面板依次排开。
// 旧锚点 #install、#verify、#requirements、#mirror、#linux、#companion、#history 都保留，指到折叠里的会自动展开。
import { esc, fmt } from '../partials/util.mjs';
import { layout } from '../partials/layout.mjs';
import { pageHead, secHead, copyable, cmdBlock, go, button, extLink, rich, versionBadge, band, shotPlaceholder } from '../partials/ui.mjs';
import { linuxInstall, phoneCopy, sources } from '../partials/release.mjs';
import { ground } from '../partials/pixel.mjs';
import { linuxRelease, stepList } from '../partials/starts.mjs';
import { repo } from '../routes.mjs';

export default function download(ctx) {
  const { L, data, cfg } = ctx;
  const D = L.download;
  const st = data.latest_stable, bt = data.show_beta ? data.latest_beta : null;
  const exe = st && st.exe;
  const lin = linuxRelease(data);
  const doc = (cat, slug, hash) => (ctx.hasDoc(cat, slug) ? ctx.docHref(cat, slug) + (hash ? `#${hash}` : '') : ctx.href('docs'));
  const altLabel = (s) => (s.ext ? D.altGithub : D.altMirror);
  // data-dl 写明点的是哪个来源，core.js 据此给出另一个
  const key = (s) => (s.ext ? 'github' : 'mirror');
  const altLink = (s) => (s.ext ? extLink(ctx, s.href, altLabel(s), { attrs: { 'data-dl': key(s) } }) : `<a href="${esc(s.href)}" data-dl="${key(s)}">${esc(altLabel(s))}</a>`);
  // 一个文件的几个来源，写成一行文字链接
  const srcLine = (f) => sources(ctx, f).map((s) => (s.ext ? extLink(ctx, s.href, s.name) : `<a href="${esc(s.href)}">${esc(s.name)}</a>`)).join(' · ');
  const fold = (id, h, body) => `<details class="fold"${id ? ` id="${id}"` : ''}><summary>${esc(h)}</summary><div class="fold-body">${body}</div></details>`;
  const p = (s, links) => `<p>${rich(ctx, s, links)}</p>`;

  // ---------- Windows ----------
  const [main, alt] = exe ? sources(ctx, exe) : [];
  const notes = st ? ctx.href('release', { tag: st.tag }) : '';
  const winFile = !exe ? `<p>${esc(D.noExe)}</p><p>${go(notes, D.notesLink)}</p>` : `
   <div class="off-phone"><div class="cta">${button({ href: main.href, label: D.winBtn, sub: main.name, primary: true, icon: 'arrow', ext: main.ext, ctx, attrs: { 'data-dl': key(main) } })}</div>
    ${alt ? `<p class="dl-alt">${altLink(alt)}</p>` : ''}</div>
   <div class="on-phone">${phoneCopy(ctx, D.phoneCopy)}
    ${fold('', D.phoneMore, `<p class="dl-alt dl-both">${[main, alt].filter(Boolean).map((s) => `<span>${altLink(s)}</span>`).join('')}</p>`)}</div>
   ${alt ? `<p class="dl-started" role="status">${[[main, alt], [alt, main]].map(([from, to]) => `<span data-dl-note="${key(from)}" hidden>${rich(ctx, D.started[key(from)], { alt: { ...to, attrs: { 'data-dl': key(to) } } })}</span>`).join('')}</p>` : ''}
   <p class="dl-need">${esc(D.winNeed)}${D.uiZh ? `<br>${esc(D.uiZh)}` : ''}</p>`;
  const win = !st ? '' : `<section class="os-panel" data-os="windows" aria-label="${esc(D.osWin)}">
 <div class="wrap dl-top">
  <div class="card dl-main">
   <h2>MineDeck.exe</h2>
   <p class="dl-meta">${[st.tag, exe && exe.size_label, st.day_local].filter(Boolean).map((x) => `<span>${esc(x)}</span>`).join(' · ')} ${go(notes, D.notesLink)}</p>${winFile}
   <div class="folds">
    ${fold('verify', D.verifyH, `${exe && exe.sha256 ? `<p class="sha-row"><small>SHA-256</small>${copyable(ctx, exe.sha256, { label: L.release.copySha })}</p>${p(D.verifyP)}${cmdBlock(ctx, `Get-FileHash .\\${exe.name} -Algorithm SHA256`, { label: D.verifyH })}` : ''}${p(D.verifyMore, { release: notes })}`)}
    ${fold('requirements', D.reqH, `<ul>${D.req.map((s) => `<li>${rich(ctx, s, { install: doc('getting-started', 'download-install') })}</li>`).join('')}</ul>`)}
    ${fold('mirror', D.mirrorH, p(D.mirrorP))}
   </div>
  </div>
  <div class="dl-guard" id="install">
   <h2>${esc(D.guardH)}</h2>
   ${p(D.guardP)}
   <ol>${D.guardSteps.map((s) => `<li>${esc(s)}</li>`).join('')}</ol>
   ${p(D.guardFirewall)}
   <div class="folds">
    ${fold('', D.unsignedH, p(D.unsignedP, { verify: '#verify', source: repo(cfg) }))}
    ${fold('', D.avH, p(D.avP, { verify: '#verify', frpc: doc('troubleshooting', 'port-firewall-frpc', 'frpc-blocked') }))}
   </div>
  </div>
 </div>
 ${ground('ground-win')}
 <div class="under"><div class="wrap">${stepList(ctx, D.winSteps)}<p class="under-more">${go(ctx.href('home') + '#friends', D.friendsMore)}</p></div></div>
</section>`;

  // ---------- Linux ----------
  const archs = lin ? Object.entries(lin.linux) : [];
  const linux = !lin ? '' : `<section class="os-panel" data-os="linux" id="linux" aria-label="${esc(D.osLinux)}">
 <div class="wrap dl-top">
  <div class="card dl-main">
   <h2>${esc(D.linux.h)}</h2>
   <p class="dl-meta"><span>${esc(lin.tag)}</span>${lin.prerelease ? ' ' + versionBadge(L, lin) : ''} · <span>${esc(lin.day_local)}</span> ${go(ctx.href('release', { tag: lin.tag }), D.notesLink)}</p>
   <p class="dl-need">${lin.prerelease ? esc(fmt(D.linux.beta, { tag: lin.tag })) + (ctx.lang === 'en' ? ' ' : '') : ''}${esc(D.linux.p)}${D.uiZh ? ` ${esc(D.uiZh)}` : ''}</p>
   <fieldset class="seg"><legend>${esc(D.linux.archH)}</legend>${archs.map(([a], i) => `<label class="chip-r"><input type="radio" name="arch" value="${esc(a)}"${i ? '' : ' checked'}><span>${esc(D.linux.arch[a] || a)}</span></label>`).join('')}</fieldset>
   <p class="dl-hint">${rich(ctx, D.linux.archHint)}</p>
   ${archs.map(([a, f]) => `<div class="arch arch-${esc(a)}">${cmdBlock(ctx, linuxInstall(ctx, f), { label: D.linux.cmdAria })}
    <p class="dl-file"><span>${esc(f.name)}</span><span>${esc(f.size_label)}</span><span>${srcLine(f)}</span>${f.sha256 ? `<span>SHA-256 ${copyable(ctx, f.sha256, { short: true, label: L.release.copySha })}</span>` : ''}</p></div>`).join('\n   ')}
  </div>
  <div class="dl-guard">
   <h2>${esc(D.linux.nextH)}</h2>
   ${[...D.linux.next, lin.prerelease ? fmt(D.linux.appBeta, { tag: lin.tag }) : D.linux.app].map((x) => p(x)).join('\n   ')}
   <p>${go(doc('getting-started', 'linux-install'), D.linux.doc)}</p>
  </div>
 </div>
 ${ground('ground-linux')}
 <div class="under"><div class="wrap">${stepList(ctx, D.linuxSteps, { extra: (i) => (D.linuxSteps[i].cmds || []).map((c) => `<p>${copyable(ctx, c, { label: `${L.copy} ${c}` })}</p>`).join('') })}<p class="under-more">${go(ctx.href('home') + '#friends', D.friendsMore)}</p></div></div>
</section>`;

  const head = `<div class="wrap">${pageHead(ctx, { h: D.h, crumbs: [ctx.crumb('home', L.crumbHome), ctx.crumb('download', D.h)] })}
${linux && win ? `<fieldset class="os-tabs js-only"><legend class="sr">${esc(D.osLegend)}</legend>${[['windows', D.osWin], ['linux', D.osLinux]].map(([v, t], i) => `<label class="os-tab"><input type="radio" name="os" value="${v}"${i ? '' : ' checked'}><span>${esc(t)}</span></label>`).join('')}</fieldset>` : ''}</div>`;

  // ---------- 其他下载：测试版（比稳定版新时才有）和伙伴模组 ----------
  const companions = st ? st.assets.filter((a) => a.kind.startsWith('companion')) : [];
  const beta = !bt ? '' : `<div id="beta"><h3>${esc(fmt(D.betaT, { tag: bt.tag }))}</h3>${p(D.betaP)}<p class="dl-src">${bt.exe ? `${srcLine(bt.exe)} ` : ''}${go(ctx.href('release', { tag: bt.tag }), D.notesLink)}</p></div>`;
  const mods = !companions.length ? '' : `<div id="companion"><h3>${esc(D.companionH)}</h3>${p(D.companionP)}<ul class="dl-src">${companions.map((f) => `<li><b>${esc(f.kind === 'companion-neoforge' ? D.companionNeo : D.companionForge)}</b> ${srcLine(f)} <small>${esc(f.size_label)}</small></li>`).join('')}</ul>${D.companionShot ? shotPlaceholder(ctx, D.companionShot) : ''}</div>`;
  const other = band(`${secHead({ h: D.otherH, more: go(ctx.href('releases'), D.allVersions) })}
<div class="dl-other">${beta}${mods}</div>`, { tone: 'base', id: 'history' });

  return layout(ctx, { title: D.title, desc: D.desc, main: `<div class="dl-page">${head}\n${win}\n${linux}</div>\n${other}`, fullBleed: true });
}
