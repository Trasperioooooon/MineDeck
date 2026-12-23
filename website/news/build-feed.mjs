// 把 items/ 里的条目编成 feed.json。字段、限制、正文写法、feed 的形状以同目录 README.md 为准。
//
// 用法：
//   node build-feed.mjs           核对 items/：有错把每条打到 stderr、退出码 1；没错重写同目录的 feed.json
//   node build-feed.mjs --check   只核对，不写文件；feed.json 不存在或与 items/ 对不上也以退出码 1 结束
//
// 环境变量 NEWS_DIR 可指定 items/ 和 feed.json 所在的目录——只给用例用，正式使用不要设置。
// 被 import 时只导出 buildFeed / serializeFeed / writeNewsFeed，不执行上面的命令行。

import { mkdirSync, readdirSync, readFileSync, writeFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath, pathToFileURL } from 'node:url';
import { parseFrontMatter } from '../lib/markdown.mjs';
import { isTrusted, parseLink } from '../../internal/web/ui/next/js/lib/news-sites.js';

const KINDS = ['topic', 'mod', 'plugin', 'modplugin', 'guide'];
const MOD_KINDS = ['mod', 'plugin', 'modplugin'];
const KIND_RANK = { topic: 0, mod: 1, plugin: 1, modplugin: 1, guide: 2 };
const LOADERS = ['fabric', 'neoforge', 'forge', 'quilt', 'paper', 'purpur', 'folia', 'spigot', 'bukkit', 'velocity', 'waterfall', 'bungeecord', 'sponge'];
const KNOWN_FIELDS = ['kind', 'title', 'summary', 'updated', 'order', 'modrinth', 'url', 'links', 'loaders', 'lang', 'fit', 'members', 'minVersion', 'by'];
// feed 里字段的先后，照 README 最后一节；order 只用来排序，不在这个表里，所以不会写进 feed
const FEED_FIELD_ORDER = ['id', 'kind', 'title', 'summary', 'updated', 'modrinth', 'url', 'links', 'loaders', 'lang', 'fit', 'members', 'minVersion', 'by', 'body'];

const MAX_TITLE = 60;
const MAX_SUMMARY = 60;
const MAX_LABEL = 40;
const MAX_FIT = 40;
const MAX_LINKS = 6;
const MAX_MEMBERS = 20;
const MAX_BODY = 8000;
const MAX_ITEMS = 300;
const MAX_URL = 500;
const MAX_BYTES = 512 * 1024;

const ID_RE = /^[a-z0-9][a-z0-9-]{0,63}$/;
const MODRINTH_RE = /^[0-9A-Za-z]{8}$/;
const DATE_RE = /^\d{4}-\d{2}-\d{2}$/;
const VERSION_RE = /^\d+\.\d+\.\d+(-[0-9A-Za-z.-]+)?$/;

// README 字段表「谁要写」一列：required 是该类别必填，forbidden 是写了就报错，oneOf 二选一。
// title/summary/updated 每个类别都必填，单独检查；表里没列的字段（order、links、minVersion、by 等）随意。
const FIELD_RULES = {
  topic: { required: ['fit', 'members'], forbidden: ['modrinth', 'url', 'loaders', 'lang'] },
  mod: { required: [], forbidden: ['lang', 'fit', 'members'], oneOf: ['modrinth', 'url'] },
  plugin: { required: [], forbidden: ['lang', 'fit', 'members'], oneOf: ['modrinth', 'url'] },
  modplugin: { required: [], forbidden: ['lang', 'fit', 'members'], oneOf: ['modrinth', 'url'] },
  guide: { required: ['url', 'lang'], forbidden: ['modrinth', 'loaders', 'fit', 'members'] },
};

const codePoints = (s) => [...s].length;

// 控制字符（含换行、制表符）和双向文字控制符，短文字与正文都不许有
function hasBadChar(s) {
  for (const ch of s) {
    const cp = ch.codePointAt(0);
    if (cp <= 0x1f || (cp >= 0x7f && cp <= 0x9f)) return true;
    if ((cp >= 0x202a && cp <= 0x202e) || (cp >= 0x2066 && cp <= 0x2069) || cp === 0x200e || cp === 0x200f) return true;
  }
  return false;
}

// 2026-02-30 这种看着像日期其实不存在的，Date 会进位到下个月，往返比较一下就能拦住
function isRealDate(s) {
  if (!DATE_RE.test(s)) return false;
  const t = new Date(`${s}T00:00:00Z`);
  return !Number.isNaN(t.getTime()) && t.toISOString().slice(0, 10) === s;
}

// 下一行是不是表格的分隔行，认法同程序的渲染器（next/js/lib/md.js）
function isTableHead(line, next) {
  return line.includes('|') && /^[\s|:-]+$/.test(next) && /-{2,}/.test(next);
}

// 外链先过字面检查，再交给程序自己的 parseLink/isTrusted：名单外的不算错，只警告会弹确认框
function checkLink(errAt, warnAt, line, href, where) {
  if (/["'\\<> ]/.test(href)) { errAt(line, `${where}：地址不能有空格、引号、反斜杠和尖括号`); return; }
  if (/[^\x21-\x7e]/.test(href)) { errAt(line, `${where}：地址只能用可打印的 ASCII 字符`); return; }
  if (codePoints(href) > MAX_URL) { errAt(line, `${where}：地址最长 ${MAX_URL} 个字符`); return; }
  if (!/^https:\/\/[^/]/i.test(href)) { errAt(line, `${where}：只写 https:// 开头的地址`); return; }
  const u = parseLink(href);
  if (!u) { errAt(line, `${where}：地址写坏了，或者带有账号密码`); return; }
  if (!isTrusted(href)) warnAt(line, `不在程序的网站名单里，点开前会先弹确认框：${u.hostname}`);
}

// 正文按行检查，行号 = bodyStartLine + 行内序号，直接对应文件里的行号
function checkBody(errAt, warnAt, fm, item) {
  const lines = fm.body.split('\n');
  const start = fm.bodyStartLine;
  lines.forEach((line, i) => {
    const at = start + i;
    if (hasBadChar(line)) errAt(at, '正文不能有控制字符或双向文字控制符');
    if (/^ {0,3}(```|~~~)/.test(line)) errAt(at, '不能用代码块');
    const h = line.match(/^ {0,3}(#+)(\s|$)/);
    if (h) {
      if (h[1].length <= 2) errAt(at, '不能用 # 和 ## 标题，用 ### 或 ####');
      else if (h[1].length >= 5) errAt(at, '不能用五级以上的标题');
    }
    if (/^ {0,3}((\*[ \t]*){3,}|(-[ \t]*){3,}|(_[ \t]*){3,})$/.test(line)) errAt(at, '不能用分隔线');
    if (/^\s*[-*+][ \t]+\[[ xX]\]/.test(line)) errAt(at, '不能用任务列表');
    if (i + 1 < lines.length && isTableHead(line, lines[i + 1])) errAt(at, '不能用表格');
    // 行内代码里的内容不算链接、不算 HTML 和图片，先整段摘掉再查
    const s = line.replace(/(`+)(.*?)\1/g, '');
    if (/<[A-Za-z/!]/.test(s)) errAt(at, '不能用 HTML 标签');
    if (/!\[/.test(s)) errAt(at, '不能用图片');
    for (const m of s.matchAll(/\[([^\]]*)\]\(([^)\s]+)\)/g)) {
      if (m.index > 0 && s[m.index - 1] === '!') continue; // 图片已经报过错，不再按链接查
      checkLink(errAt, warnAt, at, m[2], '正文里的链接');
    }
    // 程序不认的写法（地址里有空格、带标题……）会把方括号和地址原样显示出来
    if (/\]\(/.test(s.replace(/\[([^\]]*)\]\(([^)\s]+)\)/g, ''))) errAt(at, '链接应写成 [文字](地址)，地址里不能有空格');
  });
  // 存进 feed 的正文：parseFrontMatter 已把 \r\n 归一成 \n，这里再去行尾空格和首尾空行
  const norm = lines.map((l) => l.replace(/[ \t]+$/, ''));
  while (norm.length && norm[0] === '') norm.shift();
  while (norm.length && norm[norm.length - 1] === '') norm.pop();
  const body = norm.join('\n');
  if (!body.trim()) errAt(start, '正文不能为空');
  else if (codePoints(body) > MAX_BODY) errAt(start, `正文最长 ${MAX_BODY} 字，现在 ${codePoints(body)} 字`);
  else item.body = body;
}

function validateItem(file, id, rawSrc, errors, warnings) {
  const errAt = (line, msg) => errors.push(`${file}:${line}: ${msg}`);
  const warnAt = (line, msg) => warnings.push(`${file}:${line}: ${msg}`);
  const fm = parseFrontMatter(rawSrc);
  if (fm.errors.length) {
    // front matter 都没解析成，字段行号和取值都不可信，只报解析错误，避免级联
    for (const e of fm.errors) errAt(e.line, e.message);
    return null;
  }
  const { data, fmLines } = fm;
  const ln = (k) => fmLines[k] ?? 1;
  const has = (k) => data[k] !== undefined;
  const item = { id, file, lines: fmLines, bodyStartLine: fm.bodyStartLine };
  const errBefore = errors.length;

  for (const k of Object.keys(data)) {
    if (!KNOWN_FIELDS.includes(k)) errAt(ln(k), `不认识的字段「${k}」`);
  }

  let kind = null;
  if (!has('kind')) errAt(1, '缺少必填字段 kind');
  else if (typeof data.kind !== 'string' || !KINDS.includes(data.kind)) errAt(ln('kind'), `kind 应为 ${KINDS.join('、')} 之一`);
  else { kind = data.kind; item.kind = kind; }

  for (const k of ['title', 'summary', 'updated']) {
    if (!has(k)) errAt(1, `缺少必填字段 ${k}`);
  }

  const forbidden = new Set(kind ? FIELD_RULES[kind].forbidden : []);
  if (kind) {
    const rules = FIELD_RULES[kind];
    for (const k of rules.required) {
      if (!has(k)) errAt(1, `缺少必填字段 ${k}`);
    }
    for (const k of rules.forbidden) {
      if (has(k)) errAt(ln(k), `kind 为 ${kind} 时不能写 ${k}`);
    }
    if (rules.oneOf) {
      const [a, b] = rules.oneOf;
      if (has(a) && has(b)) errAt(Math.max(ln(a), ln(b)), `${a} 和 ${b} 二选一，不能都写`);
      else if (!has(a) && !has(b)) errAt(1, `${a} 和 ${b} 二选一，必写一个`);
    }
  }
  // 写给别的类别的字段只报「不能写」这一条，不再查它的类型格式
  const applicable = (k) => has(k) && !forbidden.has(k);

  // 短文字。front-matter 会把纯数字解析成 Number、空值解析成空数组，这里一律报「应为文字」；
  // 想写纯数字的值（比如全数字的项目 ID）就加引号。
  const text = (k, { max, chars = true } = {}) => {
    if (!applicable(k)) return;
    const v = data[k];
    if (Array.isArray(v)) { errAt(ln(k), v.length ? `${k} 应为文字` : `${k} 不能为空`); return; }
    if (typeof v !== 'string') { errAt(ln(k), `${k} 应为文字`); return; }
    if (!v.trim()) { errAt(ln(k), `${k} 不能为空`); return; }
    if (chars && hasBadChar(v)) { errAt(ln(k), `${k} 不能有控制字符或双向文字控制符`); return; }
    if (max && codePoints(v) > max) { errAt(ln(k), `${k} 最长 ${max} 字，现在 ${codePoints(v)} 字`); return; }
    item[k] = v;
  };
  text('title', { max: MAX_TITLE });
  text('summary', { max: MAX_SUMMARY });
  text('fit', { max: MAX_FIT });
  text('by');
  text('minVersion');
  // 程序比版本时不认识的写法当 0，写错了等于没写
  if (item.minVersion && !VERSION_RE.test(item.minVersion)) errAt(ln('minVersion'), 'minVersion 应写成 3.6.0 或 3.6.0-beta.1');

  if (applicable('updated')) {
    const v = data.updated;
    if (typeof v !== 'string' || !DATE_RE.test(v)) errAt(ln('updated'), 'updated 应为 YYYY-MM-DD 的日期');
    else if (!isRealDate(v)) errAt(ln('updated'), 'updated 不是真实存在的日期');
    else item.updated = v;
  }

  if (applicable('order')) {
    const v = data.order;
    if (typeof v !== 'number' || !Number.isInteger(v)) errAt(ln('order'), 'order 应为整数');
    else item.order = v;
  }

  if (applicable('modrinth')) {
    const v = data.modrinth;
    if (typeof v !== 'string') errAt(ln('modrinth'), 'modrinth 应为文字');
    else if (!MODRINTH_RE.test(v)) errAt(ln('modrinth'), 'modrinth 应为 8 位字母数字的项目 ID');
    else item.modrinth = v;
  }

  if (applicable('url')) {
    const v = data.url;
    if (Array.isArray(v)) errAt(ln('url'), v.length ? 'url 应为文字' : 'url 不能为空');
    else if (typeof v !== 'string') errAt(ln('url'), 'url 应为文字');
    else if (v === '') errAt(ln('url'), 'url 不能为空');
    else { checkLink(errAt, warnAt, ln('url'), v, 'url'); item.url = v; }
  }

  if (applicable('links')) {
    const v = data.links;
    if (!Array.isArray(v)) errAt(ln('links'), 'links 应为数组');
    else if (v.length) {
      if (v.length > MAX_LINKS) errAt(ln('links'), `links 最多 ${MAX_LINKS} 条，现在 ${v.length} 条`);
      const out = [];
      v.forEach((entry, i) => {
        const where = `links 第 ${i + 1} 条`;
        if (typeof entry !== 'string') { errAt(ln('links'), `${where}应为文字`); return; }
        // 按最后一个空格分成「说明 地址」，分完地址里就不许再有空格
        const sp = entry.lastIndexOf(' ');
        if (sp < 0) { errAt(ln('links'), `${where}应写成「说明 地址」，中间用空格分开`); return; }
        const label = entry.slice(0, sp);
        const href = entry.slice(sp + 1);
        if (!label.trim()) errAt(ln('links'), `${where}的说明不能为空`);
        else if (hasBadChar(label)) errAt(ln('links'), `${where}的说明不能有控制字符或双向文字控制符`);
        else if (codePoints(label) > MAX_LABEL) errAt(ln('links'), `${where}的说明最长 ${MAX_LABEL} 字`);
        if (!href) errAt(ln('links'), `${where}的地址不能为空`);
        else checkLink(errAt, warnAt, ln('links'), href, where);
        out.push({ label, url: href });
      });
      item.links = out;
    }
  }

  if (applicable('loaders')) {
    const v = data.loaders;
    if (!Array.isArray(v)) errAt(ln('loaders'), 'loaders 应为数组');
    else if (v.length) {
      v.forEach((l, i) => {
        if (!LOADERS.includes(l)) errAt(ln('loaders'), `loaders 第 ${i + 1} 项「${l}」不是已知的加载器`);
      });
      item.loaders = v;
    }
  }
  // 有 modrinth 的条目，加载器由程序向 Modrinth 现取，README 明确说不写在这里
  if (kind && MOD_KINDS.includes(kind) && has('modrinth') && applicable('loaders') && Array.isArray(data.loaders) && data.loaders.length) {
    errAt(ln('loaders'), '有 modrinth 时加载器由程序向 Modrinth 现取，不要写 loaders');
  }

  if (applicable('lang')) {
    const v = data.lang;
    if (typeof v !== 'string') errAt(ln('lang'), 'lang 应为文字');
    else if (v !== 'zh' && v !== 'en') errAt(ln('lang'), 'lang 只能是 zh 或 en');
    else item.lang = v;
  }

  if (applicable('members')) {
    const v = data.members;
    if (!Array.isArray(v)) errAt(ln('members'), 'members 应为数组');
    else if (v.length === 0) { if (kind === 'topic') errAt(ln('members'), 'members 不能为空'); }
    else {
      if (v.length > MAX_MEMBERS) errAt(ln('members'), `members 最多 ${MAX_MEMBERS} 个，现在 ${v.length} 个`);
      const seen = new Set();
      for (const m of v) {
        if (seen.has(m)) errAt(ln('members'), `members 里「${m}」重复了`);
        seen.add(m);
      }
      item.members = v;
    }
  }

  checkBody(errAt, warnAt, fm, item);
  return errors.length === errBefore ? item : null;
}

// 条目之间的关系：专题成员必须存在、是模组或插件且有 modrinth；同一个项目不能收两次。
// 只在每条自身都没问题时才查，避免级联报错。
function crossCheck(items, errors) {
  const byId = new Map(items.map((it) => [it.id, it]));
  for (const it of items) {
    if (it.kind !== 'topic' || !it.members) continue;
    const at = it.lines.members ?? 1;
    for (const m of it.members) {
      const t = byId.get(m);
      if (!t) errors.push(`${it.file}:${at}: members 里的「${m}」不存在`);
      else if (!MOD_KINDS.includes(t.kind)) errors.push(`${it.file}:${at}: members 里的「${m}」不是模组或插件`);
      else if (!t.modrinth) errors.push(`${it.file}:${at}: members 里的「${m}」没有 modrinth，不能加入专题`);
    }
  }
  const seen = new Map();
  for (const it of items) {
    if (!it.modrinth) continue;
    const prev = seen.get(it.modrinth);
    if (prev) errors.push(`${it.file}:${it.lines.modrinth ?? 1}: modrinth 与「${prev}」重复，同一个项目不要收两次`);
    else seen.set(it.modrinth, it.id);
  }
}

// 先类别（专题、模组和插件、教程），再 order（不写按 100），最后按编号比字符串，不用 localeCompare 免得随机器变
function compareItems(a, b) {
  return KIND_RANK[a.kind] - KIND_RANK[b.kind]
    || (a.order ?? 100) - (b.order ?? 100)
    || (a.id < b.id ? -1 : a.id > b.id ? 1 : 0);
}

function toFeedItem(it) {
  const out = {};
  for (const k of FEED_FIELD_ORDER) {
    const v = it[k];
    if (v === undefined || v === '' || (Array.isArray(v) && v.length === 0)) continue;
    out[k] = k === 'links' ? v.map((l) => ({ label: l.label, url: l.url })) : v;
  }
  return out;
}

export function buildFeed(itemsDir) {
  const errors = [];
  const warnings = [];
  let entries;
  try {
    entries = readdirSync(itemsDir, { withFileTypes: true });
  } catch {
    errors.push('items:1: 读不到 items/ 目录，无法编译');
    return { feed: null, errors, warnings };
  }
  entries.sort((a, b) => (a.name < b.name ? -1 : a.name > b.name ? 1 : 0));
  const items = [];
  for (const e of entries) {
    if (e.name.startsWith('.')) continue;
    if (e.isDirectory()) { errors.push(`${e.name}:1: 子文件夹不算条目，删掉或移出去`); continue; }
    if (!e.name.endsWith('.md')) { errors.push(`${e.name}:1: 不是 .md 文件，items/ 里只放条目`); continue; }
    const id = e.name.slice(0, -'.md'.length);
    if (!ID_RE.test(id)) { errors.push(`${e.name}:1: 编号应为小写英文、数字和连字符，以字母或数字开头，最长 64 个字符`); continue; }
    let raw;
    try { raw = readFileSync(join(itemsDir, e.name), 'utf8'); } catch { errors.push(`${e.name}:1: 读取失败`); continue; }
    const item = validateItem(e.name, id, raw, errors, warnings);
    if (item) items.push(item);
  }
  if (!errors.length && !items.length) errors.push('items:1: 一条内容都没有'); // 程序不收空的一份
  if (errors.length) return { feed: null, errors, warnings };
  if (items.length > MAX_ITEMS) {
    errors.push(`items:1: 最多 ${MAX_ITEMS} 条，现在 ${items.length} 条`);
    return { feed: null, errors, warnings };
  }
  crossCheck(items, errors);
  if (errors.length) return { feed: null, errors, warnings };
  items.sort(compareItems);
  // updated 取各条里最晚的一天
  const feed = { schema: 1, updated: items.reduce((max, it) => (it.updated > max ? it.updated : max), ''), items: items.map(toFeedItem) };
  const bytes = Buffer.byteLength(serializeFeed(feed));
  if (bytes > MAX_BYTES) {
    errors.push(`feed.json:1: 编出的 feed.json 有 ${bytes} 字节，超过 ${MAX_BYTES / 1024} KB 上限`);
    return { feed: null, errors, warnings };
  }
  return { feed, errors, warnings };
}

export function serializeFeed(feed) {
  return JSON.stringify(feed, null, 1) + '\n';
}

// 官网构建调用：核对 newsDir 里的 items/ 和已提交的 feed.json 一致，才写到 outFile。写的是编出来的那一份，不照抄文件：
// 检出时换行变成 \r\n 的话字节数会变多，可能超过程序的上限
export function writeNewsFeed({ newsDir, outFile }) {
  const feedFile = join(newsDir, 'feed.json');
  const { feed, errors, warnings } = buildFeed(join(newsDir, 'items'));
  if (errors.length) throw new Error(errors.join('\n'));
  let committed = null;
  try { committed = readFileSync(feedFile, 'utf8'); } catch { /* 不存在，按对不上处理 */ }
  // 比较时把 \r\n 当成 \n：Windows 检出可能带 CRLF
  if (committed === null || committed.replace(/\r\n/g, '\n') !== serializeFeed(feed)) {
    throw new Error('feed.json:1: feed.json 和 items/ 对不上，运行 node build-feed.mjs 重新生成');
  }
  mkdirSync(dirname(outFile), { recursive: true });
  writeFileSync(outFile, serializeFeed(feed));
  return { count: feed.items.length, warnings };
}

const USAGE = [
  '用法：node build-feed.mjs [--check]',
  '  核对 items/ 里的条目并重新生成同目录的 feed.json；--check 只核对，不写文件。',
  '  有错把每条打到 stderr，退出码 1；参数不认识报用法，退出码 2。',
  '  环境变量 NEWS_DIR 可指定 items/ 和 feed.json 所在目录——只给用例用，正式使用不要设置。',
].join('\n');

function main(argv) {
  let check = false;
  if (argv.length === 1 && argv[0] === '--check') check = true;
  else if (argv.length !== 0) {
    console.error(USAGE);
    process.exitCode = 2;
    return;
  }
  const newsDir = process.env.NEWS_DIR || dirname(fileURLToPath(import.meta.url));
  const feedFile = join(newsDir, 'feed.json');
  const { feed, errors, warnings } = buildFeed(join(newsDir, 'items'));
  for (const e of errors) console.error(e);
  for (const w of warnings) console.log(w);
  if (errors.length) { process.exitCode = 1; return; }
  const serialized = serializeFeed(feed);
  if (check) {
    let committed = null;
    try { committed = readFileSync(feedFile, 'utf8'); } catch { /* 不存在，按对不上处理 */ }
    if (committed === null || committed.replace(/\r\n/g, '\n') !== serialized) {
      console.error('feed.json:1: feed.json 和 items/ 对不上，运行 node build-feed.mjs 重新生成');
      process.exitCode = 1;
      return;
    }
    console.log(`feed.json 与 items/ 一致，共 ${feed.items.length} 条`);
    return;
  }
  writeFileSync(feedFile, serialized);
  console.log(`feed.json 已生成，共 ${feed.items.length} 条`);
}

// 被 import 时不执行命令行；Windows 下用 pathToFileURL 把 argv[1] 归一成和 import.meta.url 同样的形式再比较
if (process.argv[1] && pathToFileURL(process.argv[1]).href === import.meta.url) {
  main(process.argv.slice(2));
}
