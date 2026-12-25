// 版本相关组件：下载来源、手机上的复制地址、版本元信息、更新日志的一行、文件表、Linux 安装命令。
import { esc, fmt, zhAttr } from './util.mjs';
import { versionBadge, button, copyIcon, extLink, copyable, go } from './ui.mjs';

/** 正文里的站内占位链接 md-release:<tag> 换成当前页面的相对地址，外链统一经由 extLink() */
export const localBody = (ctx, r) => r.body_html
  .replace(/href="md-release:([^"]+)"/g, (m, t) => `href="${ctx.href('release', { tag: t })}"`)
  .replace(/<a href="(https?:\/\/[^"]*)"[^>]*>([\s\S]*?)<\/a>/g, (m, href, inner) =>
    extLink(ctx, href.replace(/&amp;/g, '&'), '', { html: inner }));

/** 一个文件的下载来源，排在前面的是主来源。先后由 site.config.json 的 download.primary 按语言决定，镜像没有这个文件时只剩 GitHub */
export function sources(ctx, f) {
  const mirror = f.mirror_url && { href: f.mirror_url, name: ctx.L.download.mirrorName };
  const gh = { href: f.github_url, name: 'GitHub', ext: true };
  return (ctx.cfg.download.primary[ctx.lang] === 'github' ? [gh, mirror] : [mirror, gh]).filter(Boolean);
}

/** 手机装不了 exe：一句说明、复制下载页地址的按钮和地址本身。放在 .on-phone 里，只在窄屏的触屏设备上显示 */
export function phoneCopy(ctx, label, after = '') {
  const url = ctx.cfg.siteUrl.replace(/\/$/, '') + ctx.crumb('download', '').url;
  return `<p>${esc(ctx.L.phone.p)}</p><button type="button" class="btn primary js-only" data-copy="${esc(url)}">${copyIcon()}<span>${esc(label)}</span></button><p class="phone-url"><code>${esc(url.replace(/^https?:\/\//, ''))}</code>${after}</p>`;
}

/** 版本元信息行：版本号、徽章、发布时间、体积 */
export function releaseMeta(ctx, r, { link = true } = {}) {
  const ver = link ? `<a class="ver" href="${ctx.href('release', { tag: r.tag })}">${esc(r.tag)}</a>` : `<span class="ver">${esc(r.tag)}</span>`;
  return `<div class="meta">${ver}${versionBadge(ctx.L, r)}<time datetime="${esc(r.published_at)}">${esc(r.date_local)} ${esc(ctx.L.tzLabel)}</time>${r.exe ? `<span>${esc(r.exe.size_label)}</span>` : ''}</div>`;
}

/** 更新日志列表里的一行：左边版本号、渠道、日期和大小，右边一句摘要 */
export function entry(ctx, r) {
  const { L } = ctx;
  const href = ctx.href('release', { tag: r.tag });
  return `<article class="entry" id="${esc(r.tag)}" data-type="${r.channel}">
 <h3><a class="ver" href="${href}">${esc(r.tag)}</a></h3>
 <p class="entry-meta">${versionBadge(L, r)}<time datetime="${esc(r.published_at)}">${esc(r.day_local)}</time>${r.exe ? `<span>${esc(r.exe.size_label)}</span>` : ''}</p>
 <p class="summary"><span${zhAttr(ctx, !!r.summary)}>${esc(r.summary || L.log.noNotes)}</span> ${go(href, L.log.details)}</p>
</article>`;
}

/** 文件表：每个文件一行，文件名、说明、大小、SHA-256（短显示，可复制）、两个来源 */
export function fileTable(ctx, r) {
  const { L } = ctx;
  if (!r.assets.length) return `<p class="muted">${esc(L.release.noFiles)}</p>`;
  // 程序本体的主来源是全页唯一的实底按钮，其余都是文字链接
  const act = (f) => sources(ctx, f).map((s, i) => (f.kind === 'exe' && !i ? button({ href: s.href, label: s.name, size: 'sm', primary: true, icon: 'arrow', ext: s.ext, ctx })
    : s.ext ? extLink(ctx, s.href, s.name, { cls: i ? 'gh-alt' : 'dl-text' }) : `<a class="${i ? 'gh-alt' : 'dl-text'}" href="${esc(s.href)}">${esc(s.name)}</a>`)).join('');
  const rows = r.assets.map((f) => `<tr>
  <td><b class="fname">${esc(f.name)}</b><small>${esc(L.release.fileDesc[f.kind] || '')}</small></td>
  <td>${esc(f.size_label)}</td>
  <td>${f.sha256 ? copyable(ctx, f.sha256, { short: true, label: L.release.copySha }) : '—'}</td>
  <td class="acts">${act(f)}</td>
 </tr>`).join('');
  return `<div class="tbl-wrap"><table class="files-table"><thead><tr><th>${esc(L.release.file)}</th><th>${esc(L.release.size)}</th><th>${esc(L.release.sha)}</th><th>${esc(L.release.actions)}</th></tr></thead><tbody>${rows}</tbody></table></div>`;
}

/**
 * Linux 安装命令。与文档「在 Linux 服务器上安装」同一套步骤，用 && 串起来：校验值对不上时停在解压之前。
 * 从哪里下载见 sources()。
 * @param {{name:string, sha256?:string, mirror_url?:string, github_url:string}} f 某一架构的压缩包
 */
export function linuxInstall(ctx, f) {
  return [
    `curl -fLO ${sources(ctx, f)[0].href}`,
    f.sha256 && `echo "${f.sha256}  ${f.name}" | sha256sum -c -`,
    `mkdir -p minedeck-linux`,
    `tar -xzf ${f.name} -C minedeck-linux`,
    `sudo bash minedeck-linux/install.sh`,
  ].filter(Boolean).join(' &&\n');
}
