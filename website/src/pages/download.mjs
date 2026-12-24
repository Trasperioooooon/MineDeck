// 下载页：通栏色带依次为首屏稳定版下载（无测试版时右列为系统要求与镜像说明）→ 首次打开三步与 SmartScreen 演示 → 伙伴模组与 SHA-256 校验
// → Linux 无界面版（展示的版本里带 Linux 压缩包时才有）→ 最近版本。
import { esc } from '../partials/util.mjs';
import { layout } from '../partials/layout.mjs';
import { pageHead, secHead, copyable, go, button, extLink, versionBadge, band, shotPlaceholder } from '../partials/ui.mjs';
import { dlButtons, releaseMeta, phoneNote } from '../partials/release.mjs';
import { illustration } from '../partials/svg.mjs';

export default function download(ctx) {
  const { L, data } = ctx;
  const D = L.download;
  const st = data.latest_stable, bt = data.latest_beta;
  const hasBeta = !!data.show_beta;
  // Linux 压缩包优先取正式版的，正式版没带时取正在展示的测试版的
  const lin = [st, hasBeta ? bt : null].find((r) => r && Object.keys(r.linux).length);
  const codeSpans = (s) => esc(s).replace(/`([^`]+)`/g, '<code>$1</code>');

  const relCard = (r, { title, cls, extra = '', quiet = false }) => `<div class="card dl-card ${cls}">
  <div class="dl-card-h"><h2 class="pix">${esc(title)}</h2>${releaseMeta(ctx, r)}</div>
  ${extra}
  ${quiet ? '' : phoneNote(ctx)}
  <div class="cta${quiet ? '' : ' has-phone-note'}">${dlButtons(ctx, r, { quiet })}</div>
  ${r.exe && r.exe.sha256 ? `<div class="sha-row"><small>SHA-256 · ${esc(r.exe.name)}</small>${copyable(ctx, r.exe.sha256, { label: L.release.copySha })}</div>` : ''}
  ${go(ctx.href('release', { tag: r.tag }), D.notesLink)}
  ${r === lin ? go('#linux', D.linux.jump) : ''}
 </div>`;

  const reqSideCard = `<div class="card dl-req-card" id="requirements">
  <h2 class="pix">${esc(D.reqH)}</h2>
  <ul class="dl-req-list">${D.req.map((s) => `<li>${esc(s)}</li>`).join('')}</ul>
  <div class="dl-mirror-note" id="mirror"><b>${esc(D.mirrorH)}</b><span>${esc(D.mirrorP)}${data.mirror_placeholder ? ` <em>${esc(D.mirrorPlaceholder)}</em>` : ''}</span></div>
 </div>`;

  const companions = st ? st.assets.filter((a) => a.kind.startsWith('companion')) : [];
  const smart = illustration('smartscreen', {
    label: D.smartAria, attrs: 'data-frames="3"',
    text: D.smart,
  });
  const hist = data.releases.slice(0, 5).map((r) => `<tr><td><a href="${ctx.href('release', { tag: r.tag })}">${esc(r.tag)}</a></td><td>${versionBadge(L, r)}</td><td>${esc(r.day_local)}</td><td>${r.exe ? esc(r.exe.size_label) : '—'}</td><td class="acts">${r.exe ? (r.exe.mirror_url ? `<a href="${esc(r.exe.mirror_url)}">${esc(L.log.mirror)}</a>` : '') + extLink(ctx, r.exe.github_url, 'GitHub', { cls: 'gh-alt' }) : ''}</td></tr>`).join('');

  const heroBand = band(`${pageHead(ctx, { h: D.h, lead: esc(D.lead), crumbs: [ctx.crumb('home', L.crumbHome), ctx.crumb('download', D.h)] })}
<div class="dl-grid${hasBeta ? ' has-beta' : ''}">
 ${st ? relCard(st, { title: D.recommended, cls: 'is-stable' }) : ''}
 ${hasBeta ? relCard(bt, { title: D.beta, cls: 'is-beta', quiet: true, extra: `<p>${esc(D.betaDiff)}</p><p class="notice">${esc(D.betaWarn)}</p>` }) : reqSideCard}
</div>`, { tone: 'hero', cls: 'page-band-hero' });

  const installBand = band(`${secHead({ h: D.installH })}
<div class="install">
 <ol class="steps">${D.install.map((s) => `<li>${esc(s)}</li>`).join('')}</ol>
 <figure class="card smart">${smart}<figcaption><button type="button" class="btn sm js-only" data-play=".anim-smart">${esc(D.demo)}</button></figcaption></figure>
</div>`, { tone: 'surface', id: 'install' });

  const verifyBlock = `<div class="dl-aux-col" id="verify">
 ${secHead({ h: D.verifyH, p: esc(D.verifyP) })}
 <div class="card cmd">${copyable(ctx, `Get-FileHash .\\${st && st.exe ? st.exe.name : 'MineDeck.exe'} -Algorithm SHA256`)}</div>
 <p class="note">${esc(D.verifyNote)}</p>
</div>`;

  const companionBlock = companions.length ? `<div class="dl-aux-col" id="companion">
 ${secHead({ h: D.companionH, p: esc(D.companionP) })}
 <div class="dl-comp-list">${companions.map((f) => `<div class="card comp"><b>${esc(f.kind === 'companion-neoforge' ? D.companionNeo : D.companionForge)}</b><code>${esc(f.name)}</code><small>${esc(f.size_label)}</small><div class="cta">${f.mirror_url ? button({ href: f.mirror_url, label: D.mirrorBtn, size: 'sm', primary: true, icon: 'arrow' }) : ''}${extLink(ctx, f.github_url, 'GitHub', { cls: 'gh-alt', fallback: !!f.mirror_url })}</div></div>`).join('')}</div>
 ${D.companionShot ? shotPlaceholder(ctx, D.companionShot) : ''}
</div>` : '';

  const betaExtraReq = hasBeta ? `<div class="dl-beta-req" id="requirements">
 ${secHead({ h: D.reqH })}
 <ul class="card list">${D.req.map((s) => `<li>${esc(s)}</li>`).join('')}</ul>
 <div class="card notice ok dl-beta-mirror" id="mirror"><b>${esc(D.mirrorH)}</b> ${esc(D.mirrorP)}${data.mirror_placeholder ? ` <em>${esc(D.mirrorPlaceholder)}</em>` : ''}</div>
</div>` : '';

  const auxBand = band(`<div class="dl-aux${companions.length ? ' has-comp' : ''}">
 ${companionBlock}
 ${verifyBlock}
</div>
${betaExtraReq}`, { tone: 'base' });

  const linuxCard = ([arch, f]) => `<div class="card comp"><b>${esc(D.linux.arch[arch] || arch)}</b><code>${esc(f.name)}</code><small>${esc(f.size_label)}</small><div class="cta">${f.mirror_url ? button({ href: f.mirror_url, label: D.mirrorBtn, size: 'sm', primary: !lin.prerelease, icon: 'arrow' }) : ''}${extLink(ctx, f.github_url, 'GitHub', { cls: 'gh-alt', fallback: !!f.mirror_url })}</div>${f.sha256 ? `<div class="sha-row"><small>SHA-256</small>${copyable(ctx, f.sha256, { label: L.release.copySha })}</div>` : ''}</div>`;
  const linuxBand = lin ? band(`${secHead({ h: D.linux.h, p: esc(lin.prerelease ? D.linux.pBeta : D.linux.p) })}
<div class="install">
 <div>
  <ol class="steps">${D.linux.steps.map((s) => `<li><span>${codeSpans(s)}</span></li>`).join('')}</ol>
  ${ctx.hasDoc('getting-started', 'linux-install') ? `<p class="feat-doc-link">${go(ctx.docHref('getting-started', 'linux-install'), D.linux.doc)}</p>` : ''}
 </div>
 <div class="dl-comp-list">${releaseMeta(ctx, { ...lin, exe: null /* 不带 exe 的体积，免得看成 Linux 包的 */ })}${Object.entries(lin.linux).map(linuxCard).join('')}</div>
</div>`, { tone: 'surface', id: 'linux' }) : '';

  const historyBand = band(`${secHead({ h: D.historyH, more: go(ctx.href('releases'), D.allVersions) })}
<div class="tbl-wrap card"><table class="files-table"><thead><tr><th>${esc(D.version)}</th><th>${esc(D.channel)}</th><th>${esc(D.date)}</th><th>${esc(L.release.size)}</th><th>${esc(L.release.actions)}</th></tr></thead><tbody>${hist}</tbody></table></div>`, { tone: 'tint', id: 'history' });

  return layout(ctx, { title: D.title, desc: D.desc, main: [heroBand, installBand, auxBand, linuxBand, historyBand].filter(Boolean).join('\n'), fullBleed: true });
}
