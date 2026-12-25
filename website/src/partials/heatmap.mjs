// 活动热力图：每天提交数分 5 级，发布日加描边。数据来自构建时的 data/activity.json，浏览器不请求 GitHub。
import { esc, fmt } from './util.mjs';

/**
 * @param ctx
 * @param {{weeks?:number}} o weeks 显示最近多少周。发布日不逐格加链接：格子只有十几像素，点不准，逐格进 Tab 序列也只会拖慢键盘用户
 */
export function heatmap(ctx, { weeks = 52 } = {}) {
  const { data, L } = ctx;
  const { days, releases } = data.activity;
  const buildT = Date.parse(data.generated_at);
  const end = new Date(data.localDay(buildT) + 'T00:00:00Z');
  let d = new Date(end.getTime() - (weeks * 7 - 1) * 86400e3);
  d = new Date(d.getTime() - d.getUTCDay() * 86400e3);
  const endWeek = new Date(end.getTime() + (6 - end.getUTCDay()) * 86400e3);
  const counts = Object.values(days).filter(Boolean).sort((a, b) => a - b);
  // 分级阈值按非零天数的四分位，避免一天几十次把其他天都压成最浅
  const q = (p) => counts.length ? counts[Math.min(counts.length - 1, Math.floor(p * counts.length))] : 1;
  const th = [q(0.25), q(0.5), q(0.75)];
  const level = (n) => (!n ? 0 : n <= th[0] ? 1 : n <= th[1] ? 2 : n <= th[2] ? 3 : 4);
  const cells = [];
  for (let n = 0; d <= endWeek; d = new Date(d.getTime() + 86400e3), n++) {
    const wk = ` style="--i:${Math.floor(n / 7)}"`;
    const k = d.toISOString().slice(0, 10);
    if (d > end) { cells.push('<span class="x"></span>'); continue; }
    const c = days[k] || 0;
    const rel = releases[k];
    const joiner = ctx.lang === 'zh' ? '、' : ', ';
    const t = rel ? fmt(L.heat.cellRel, { date: k, n: c, tags: rel.join(joiner) }) : fmt(L.heat.cell, { date: k, n: c });
    const cls = `h${level(c)}${rel ? ' r' : ''}`;
    cells.push(`<span class="${cls}" title="${esc(t)}"${wk}></span>`);
  }
  const src = data.activity.source ? fmt(L.heat.source, { source: data.activity.source.replace(/ origin\/\S+| HEAD/, ''), date: ctx.fmtDate(data.activity.fetched_at || data.generated_at) }) : '';
  return `<div class="heat${weeks > 26 ? ' is-year' : ''}" data-anim>
 <div class="cal-scroll"><div class="cal-grid heat-grid" role="img" aria-label="${esc(fmt(L.heat.aria, { weeks }))}">${cells.join('')}</div></div>
 <div class="legend"><span>${esc(L.heat.less)}</span><span class="scale"><i class="h0"></i><i class="h1"></i><i class="h2"></i><i class="h3"></i><i class="h4"></i></span><span>${esc(L.heat.more)}</span><span><i class="h2 r"></i>${esc(L.heat.release)}</span>${src ? `<span class="heat-src">${esc(src)}</span>` : ''}</div>
</div>`;
}

/** 每月发布数小柱图（关于页） */
export function monthlyBars(ctx) {
  const { data, L } = ctx;
  const m = {};
  for (const r of data.releases) m[r.day_local.slice(0, 7)] = (m[r.day_local.slice(0, 7)] || 0) + 1;
  const keys = Object.keys(m).sort();
  if (!keys.length) return '';
  // 补齐中间没有发布的月份
  const all = [];
  for (let [y, mo] = keys[0].split('-').map(Number); `${y}-${String(mo).padStart(2, '0')}` <= keys[keys.length - 1]; mo === 12 ? (y++, mo = 1) : mo++) all.push(`${y}-${String(mo).padStart(2, '0')}`);
  const max = Math.max(...Object.values(m));
  return `<div class="bars" role="img" aria-label="${esc(L.about.monthlyAria)}" data-anim>${all.map((k, i) => `<div class="bar" style="--i:${i}"><b>${m[k] || ''}</b><span style="--h:${((m[k] || 0) / max).toFixed(3)}"></span><small>${k.slice(2)}</small></div>`).join('')}</div>`;
}
