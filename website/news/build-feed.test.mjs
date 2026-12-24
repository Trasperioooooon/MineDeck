// build-feed.mjs 的用例。node website/news/build-feed.test.mjs 直接跑。
// 所有用例都在系统临时目录里建自己的 items/，用完删掉，不碰仓库里的 items/。

import { test } from 'node:test';
import assert from 'node:assert/strict';
import { spawnSync } from 'node:child_process';
import { existsSync, mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { fileURLToPath, pathToFileURL } from 'node:url';
import { buildFeed, serializeFeed, writeNewsFeed } from './build-feed.mjs';

const BUILD_FEED = fileURLToPath(new URL('./build-feed.mjs', import.meta.url));

// 在临时目录里建 newsDir/items/，files 的值是文件内容，null 表示建子文件夹；用例结束自动删掉
function makeNewsDir(t, files) {
  const dir = mkdtempSync(join(tmpdir(), 'news-feed-test-'));
  t.after(() => rmSync(dir, { recursive: true, force: true }));
  const itemsDir = join(dir, 'items');
  mkdirSync(itemsDir, { recursive: true });
  for (const [name, content] of Object.entries(files)) {
    const p = join(itemsDir, name);
    if (content === null) mkdirSync(p, { recursive: true });
    else writeFileSync(p, content);
  }
  return dir;
}

// 拼一条 markdown：front-matter 行 + 正文。N 行 front-matter 时 bodyStartLine 是第 N+3 行，正文第一行是第 N+4 行
function md(fmLines, body = '正文。') {
  return ['---', ...fmLines, '---', '', body].join('\n') + '\n';
}

// 一条合格的 mod：kind=2、title=3、summary=4、updated=5、modrinth=6，extra 从第 7 行起，正文从第 9 行起
function modFile(extra = [], body = '正文。', modrinth = 'fALzjamp') {
  return md(['kind: mod', 'title: Chunky', 'summary: 预生成区块', 'updated: 2026-12-23', `modrinth: ${modrinth}`, ...extra], body);
}

function runCli(newsDir, args) {
  return spawnSync(process.execPath, [BUILD_FEED, ...args], {
    env: { ...process.env, NEWS_DIR: newsDir },
    encoding: 'utf8',
  });
}

// 把当前 items/ 编出来的 feed 写成 newsDir/feed.json，lineEnding 可指定 CRLF
function writeFeedFile(dir, lineEnding = '\n') {
  const { feed, errors } = buildFeed(join(dir, 'items'));
  assert.deepEqual(errors, []);
  const text = serializeFeed(feed).replace(/\n/g, lineEnding);
  writeFileSync(join(dir, 'feed.json'), text);
  return text;
}

test('serializeFeed：缩进一个空格、末尾一个换行', () => {
  assert.equal(serializeFeed({ schema: 1, items: [] }), '{\n "schema": 1,\n "items": []\n}\n');
});

test('每个类别各一条合格的，编出来的形状逐字对', (t) => {
  const dir = makeNewsDir(t, {
    'weekly.md': md([
      'kind: topic',
      'title: 本周精选',
      'summary: 三个开服必备项目',
      'updated: 2026-12-20',
      'fit: Paper、Purpur',
      'members: [chunky, geyser]',
    ], '本周挑了三个项目。'),
    'chunky.md': md([
      'kind: mod',
      'title: Chunky',
      'summary: 开服前预生成地图区块',
      'updated: 2026-12-23',
      'order: 30',
      'modrinth: fALzjamp',
      'links: ["使用说明 https://github.com/pop4959/Chunky/wiki"]',
    ], '预生成区块，减少跑图卡顿。'),
    'luckperms.md': md([
      'kind: plugin',
      'title: LuckPerms',
      'summary: 权限管理插件',
      'updated: 2026-12-21',
      'url: https://luckperms.net/',
      'loaders: [paper, velocity]',
    ], '权限管理。'),
    'geyser.md': md([
      'kind: modplugin',
      'title: Geyser',
      'summary: 基岩版互通',
      'updated: 2026-12-22',
      'order: 10',
      'modrinth: GeyserMC',
      'by: 小明',
    ], '让基岩版玩家进服。'),
    'port.md': md([
      'kind: guide',
      'title: 端口映射',
      'summary: 把家里的服映射到公网',
      'updated: 2026-12-19',
      'url: https://minecraft.net/zh-hans/article/port-forwarding',
      'lang: zh',
      'links: ["官方文档 https://minecraft.net/zh-hans"]',
    ], '先开公网。'),
  });
  const { feed, errors, warnings } = buildFeed(join(dir, 'items'));
  assert.deepEqual(errors, []);
  assert.deepEqual(warnings, []);
  // 字段先后、没写的字段不出现、order 不写进 feed、链接形状、缩进，一次钉死
  assert.equal(serializeFeed(feed), `{
 "schema": 1,
 "updated": "2026-12-23",
 "items": [
  {
   "id": "weekly",
   "kind": "topic",
   "title": "本周精选",
   "summary": "三个开服必备项目",
   "updated": "2026-12-20",
   "fit": "Paper、Purpur",
   "members": [
    "chunky",
    "geyser"
   ],
   "body": "本周挑了三个项目。"
  },
  {
   "id": "geyser",
   "kind": "modplugin",
   "title": "Geyser",
   "summary": "基岩版互通",
   "updated": "2026-12-22",
   "modrinth": "GeyserMC",
   "by": "小明",
   "body": "让基岩版玩家进服。"
  },
  {
   "id": "chunky",
   "kind": "mod",
   "title": "Chunky",
   "summary": "开服前预生成地图区块",
   "updated": "2026-12-23",
   "modrinth": "fALzjamp",
   "links": [
    {
     "label": "使用说明",
     "url": "https://github.com/pop4959/Chunky/wiki"
    }
   ],
   "body": "预生成区块，减少跑图卡顿。"
  },
  {
   "id": "luckperms",
   "kind": "plugin",
   "title": "LuckPerms",
   "summary": "权限管理插件",
   "updated": "2026-12-21",
   "url": "https://luckperms.net/",
   "loaders": [
    "paper",
    "velocity"
   ],
   "body": "权限管理。"
  },
  {
   "id": "port",
   "kind": "guide",
   "title": "端口映射",
   "summary": "把家里的服映射到公网",
   "updated": "2026-12-19",
   "url": "https://minecraft.net/zh-hans/article/port-forwarding",
   "links": [
    {
     "label": "官方文档",
     "url": "https://minecraft.net/zh-hans"
    }
   ],
   "lang": "zh",
   "body": "先开公网。"
  }
 ]
}
`);
});

test('排序：先类别，再 order（不写按 100），最后按编号；updated 取最晚一天', (t) => {
  const dir = makeNewsDir(t, {
    'a.md': md(['kind: mod', 'title: A', 'summary: S', 'updated: 2026-12-01', 'order: 5', 'modrinth: aaaaaaaa']),
    'b.md': md(['kind: mod', 'title: B', 'summary: S', 'updated: 2026-12-05', 'order: 5', 'modrinth: bbbbbbbb']),
    'c.md': md(['kind: mod', 'title: C', 'summary: S', 'updated: 2026-12-03', 'modrinth: cccccccc']),
    'd.md': md(['kind: topic', 'title: D', 'summary: S', 'updated: 2026-12-02', 'fit: Paper', 'members: [a]']),
    'e.md': md(['kind: guide', 'title: E', 'summary: S', 'updated: 2026-12-04', 'url: https://github.com/x', 'lang: zh']),
    'f.md': md(['kind: plugin', 'title: F', 'summary: S', 'updated: 2026-12-06', 'order: 1', 'modrinth: ffffffff']),
  });
  const { feed, errors, warnings } = buildFeed(join(dir, 'items'));
  assert.deepEqual(errors, []);
  assert.deepEqual(warnings, []);
  assert.deepEqual(feed.items.map((it) => it.id), ['d', 'f', 'a', 'b', 'c', 'e']);
  assert.equal(feed.updated, '2026-12-06');
  for (const it of feed.items) assert.ok(!('order' in it), 'order 不写进 feed');
  // 没写的字段不出现
  assert.deepEqual(Object.keys(feed.items[2]), ['id', 'kind', 'title', 'summary', 'updated', 'modrinth', 'body']);
});

test('minVersion 原样进 feed', (t) => {
  const dir = makeNewsDir(t, { 'a.md': modFile(['minVersion: 3.6.0']) });
  const { feed, errors } = buildFeed(join(dir, 'items'));
  assert.deepEqual(errors, []);
  assert.deepEqual(Object.keys(feed.items[0]), ['id', 'kind', 'title', 'summary', 'updated', 'modrinth', 'minVersion', 'body']);
  assert.equal(feed.items[0].minVersion, '3.6.0');
});

test('minVersion 写得不像版本号报错：程序会当成 0，等于没写', (t) => {
  const dir = makeNewsDir(t, {
    'a.md': modFile(['minVersion: v3.6.0'], '正文。', 'aaaaaaaa'),
    'b.md': modFile(['minVersion: 3.6'], '正文。', 'bbbbbbbb'),
    'c.md': modFile(['minVersion: 3.6.0-beta.1'], '正文。', 'cccccccc'),
  });
  const { errors } = buildFeed(join(dir, 'items'));
  assert.deepEqual(errors, [
    'a.md:7: minVersion 应写成 3.6.0 或 3.6.0-beta.1',
    'b.md:7: minVersion 应为文字',
  ]);
});

test('正文为空报错：程序会丢掉没有正文的条目', (t) => {
  const dir = makeNewsDir(t, { 'a.md': modFile([], '  \n\n'), 'b.md': modFile([], '\u3000\u3000', 'bbbbbbbb') });
  const { feed, errors } = buildFeed(join(dir, 'items'));
  assert.equal(feed, null);
  assert.deepEqual(errors, ['a.md:8: 正文不能为空', 'b.md:8: 正文不能为空']);
});

test('点开头的文件不算条目；一条都没有时报错：程序不收空的一份', (t) => {
  const dir = makeNewsDir(t, { '.draft.md': '不是条目', '.note': 'x' });
  const { feed, errors } = buildFeed(join(dir, 'items'));
  assert.equal(feed, null);
  assert.deepEqual(errors, ['items:1: 一条内容都没有']);
});

test('items/ 目录不存在报错', (t) => {
  const dir = mkdtempSync(join(tmpdir(), 'news-feed-test-'));
  t.after(() => rmSync(dir, { recursive: true, force: true }));
  const { feed, errors } = buildFeed(join(dir, 'nope'));
  assert.equal(feed, null);
  assert.deepEqual(errors, ['items:1: 读不到 items/ 目录，无法编译']);
});

test('编号非法、非 .md 文件、子文件夹都报错', (t) => {
  const dir = makeNewsDir(t, {
    '-x.md': 'x',
    'Bad.md': 'x',
    [`${'a'.repeat(65)}.md`]: 'x',
    'notes.txt': 'x',
    sub: null,
  });
  const { feed, errors } = buildFeed(join(dir, 'items'));
  assert.equal(feed, null);
  assert.deepEqual(errors, [
    '-x.md:1: 编号应为小写英文、数字和连字符，以字母或数字开头，最长 64 个字符',
    'Bad.md:1: 编号应为小写英文、数字和连字符，以字母或数字开头，最长 64 个字符',
    `${'a'.repeat(65)}.md:1: 编号应为小写英文、数字和连字符，以字母或数字开头，最长 64 个字符`,
    'notes.txt:1: 不是 .md 文件，items/ 里只放条目',
    'sub:1: 子文件夹不算条目，删掉或移出去',
  ]);
});

test('front-matter 解析错误并进错误里，不再级联报后面的字段', (t) => {
  const dir = makeNewsDir(t, { 'a.md': 'kind: mod\ntitle: C\n' });
  const { feed, errors } = buildFeed(join(dir, 'items'));
  assert.equal(feed, null);
  assert.deepEqual(errors, ['a.md:1: 文档开头缺少 --- front-matter 分隔线']);
});

test('不认识的字段报错', (t) => {
  const dir = makeNewsDir(t, { 'a.md': modFile(['foo: bar']) });
  const { feed, errors } = buildFeed(join(dir, 'items'));
  assert.equal(feed, null);
  assert.deepEqual(errors, ['a.md:7: 不认识的字段「foo」']);
});

test('kind 缺失或不在五个类别里报错', (t) => {
  const dir = makeNewsDir(t, {
    'a.md': md(['title: C', 'summary: S', 'updated: 2026-12-23', 'modrinth: fALzjamp']),
    'b.md': md(['kind: wiki', 'title: C', 'summary: S', 'updated: 2026-12-23', 'modrinth: bbbbbbbb']),
  });
  const { feed, errors } = buildFeed(join(dir, 'items'));
  assert.equal(feed, null);
  assert.deepEqual(errors, [
    'a.md:1: 缺少必填字段 kind',
    'b.md:2: kind 应为 topic、mod、plugin、modplugin、guide 之一',
  ]);
});

test('必填字段缺失报错，指不到具体行时行号用 1', (t) => {
  const dir = makeNewsDir(t, {
    'a.md': md(['kind: mod', 'summary: S', 'updated: 2026-12-23', 'modrinth: fALzjamp']),
    'b.md': md(['kind: guide', 'title: G', 'summary: S', 'updated: 2026-12-23', 'lang: zh']),
    'c.md': md(['kind: guide', 'title: G', 'summary: S', 'updated: 2026-12-23', 'url: https://github.com/x']),
  });
  const { feed, errors } = buildFeed(join(dir, 'items'));
  assert.equal(feed, null);
  assert.deepEqual(errors, [
    'a.md:1: 缺少必填字段 title',
    'b.md:1: 缺少必填字段 url',
    'c.md:1: 缺少必填字段 lang',
  ]);
});

test('只有空白的短文字算没写', (t) => {
  const dir = makeNewsDir(t, { 'a.md': md(['kind: topic', 'title: " "', 'summary: "\u3000"', 'updated: 2026-12-23', 'fit: "  "', 'members: [b]']) });
  const { errors } = buildFeed(join(dir, 'items'));
  assert.deepEqual(errors, ['a.md:3: title 不能为空', 'a.md:4: summary 不能为空', 'a.md:6: fit 不能为空']);
});

test('title 写成纯数字拿到的是 Number，报「应为文字」', (t) => {
  const dir = makeNewsDir(t, { 'a.md': md(['kind: mod', 'title: 2048', 'summary: S', 'updated: 2026-12-23', 'modrinth: fALzjamp']) });
  const { feed, errors } = buildFeed(join(dir, 'items'));
  assert.equal(feed, null);
  assert.deepEqual(errors, ['a.md:3: title 应为文字']);
});

test('modrinth 写成纯数字同样报「应为文字」', (t) => {
  const dir = makeNewsDir(t, { 'a.md': md(['kind: mod', 'title: C', 'summary: S', 'updated: 2026-12-23', 'modrinth: 12345678']) });
  const { feed, errors } = buildFeed(join(dir, 'items'));
  assert.equal(feed, null);
  assert.deepEqual(errors, ['a.md:6: modrinth 应为文字']);
});

test('写给别的类别的字段报错', (t) => {
  const dir = makeNewsDir(t, {
    'a.md': modFile(['lang: zh']),
    'b.md': md(['kind: guide', 'title: G', 'summary: S', 'updated: 2026-12-23', 'url: https://github.com/x', 'lang: zh', 'loaders: [paper]']),
    'c.md': md(['kind: topic', 'title: T', 'summary: S', 'updated: 2026-12-23', 'fit: Paper', 'members: [a]', 'url: https://github.com/x']),
  });
  const { feed, errors } = buildFeed(join(dir, 'items'));
  assert.equal(feed, null);
  assert.deepEqual(errors, [
    'a.md:7: kind 为 mod 时不能写 lang',
    'b.md:8: kind 为 guide 时不能写 loaders',
    'c.md:8: kind 为 topic 时不能写 url',
  ]);
});

test('modrinth 和 url 二选一：都写或都不写都报错', (t) => {
  const dir = makeNewsDir(t, {
    'a.md': modFile(['url: https://github.com/x']),
    'b.md': md(['kind: mod', 'title: B', 'summary: S', 'updated: 2026-12-23']),
  });
  const { feed, errors, warnings } = buildFeed(join(dir, 'items'));
  assert.equal(feed, null);
  assert.deepEqual(warnings, []);
  assert.deepEqual(errors, [
    'a.md:7: modrinth 和 url 二选一，不能都写',
    'b.md:1: modrinth 和 url 二选一，必写一个',
  ]);
});

test('updated 要是 YYYY-MM-DD 而且是真实存在的日期', (t) => {
  const dir = makeNewsDir(t, {
    'a.md': md(['kind: mod', 'title: A', 'summary: S', 'updated: 2026/12/23', 'modrinth: aaaaaaaa']),
    'b.md': md(['kind: mod', 'title: B', 'summary: S', 'updated: 2026-02-30', 'modrinth: bbbbbbbb']),
  });
  const { feed, errors } = buildFeed(join(dir, 'items'));
  assert.equal(feed, null);
  assert.deepEqual(errors, [
    'a.md:5: updated 应为 YYYY-MM-DD 的日期',
    'b.md:5: updated 不是真实存在的日期',
  ]);
});

test('order 应为整数', (t) => {
  const dir = makeNewsDir(t, { 'a.md': modFile(['order: 3.5']) });
  const { feed, errors } = buildFeed(join(dir, 'items'));
  assert.equal(feed, null);
  assert.deepEqual(errors, ['a.md:7: order 应为整数']);
});

test('title、summary 超长报错，按码点数算', (t) => {
  const dir = makeNewsDir(t, {
    'a.md': md(['kind: mod', `title: ${'字'.repeat(61)}`, 'summary: S', 'updated: 2026-12-23', 'modrinth: aaaaaaaa']),
    'b.md': md(['kind: mod', 'title: B', `summary: ${'字'.repeat(61)}`, 'updated: 2026-12-23', 'modrinth: bbbbbbbb']),
  });
  const { feed, errors } = buildFeed(join(dir, 'items'));
  assert.equal(feed, null);
  assert.deepEqual(errors, [
    'a.md:3: title 最长 60 字，现在 61 字',
    'b.md:4: summary 最长 60 字，现在 61 字',
  ]);
});

test('短文字里不许有控制字符和双向文字控制符', (t) => {
  const dir = makeNewsDir(t, {
    'a.md': md(['kind: mod', 'title: A\tB', 'summary: S', 'updated: 2026-12-23', 'modrinth: aaaaaaaa']),
    'b.md': md(['kind: mod', 'title: B', 'summary: A' + String.fromCharCode(0x200E) + 'B', 'updated: 2026-12-23', 'modrinth: bbbbbbbb']),
  });
  const { feed, errors } = buildFeed(join(dir, 'items'));
  assert.equal(feed, null);
  assert.deepEqual(errors, [
    'a.md:3: title 不能有控制字符或双向文字控制符',
    'b.md:4: summary 不能有控制字符或双向文字控制符',
  ]);
});

test('modrinth 应为 8 位字母数字的项目 ID', (t) => {
  const dir = makeNewsDir(t, { 'a.md': md(['kind: mod', 'title: C', 'summary: S', 'updated: 2026-12-23', 'modrinth: short']) });
  const { feed, errors } = buildFeed(join(dir, 'items'));
  assert.equal(feed, null);
  assert.deepEqual(errors, ['a.md:6: modrinth 应为 8 位字母数字的项目 ID']);
});

test('links 不是数组、超过 6 条、条目格式不对都报错', (t) => {
  const seven = ['a', 'b', 'c', 'd', 'e', 'f', 'g'].map((l, i) => `"${l} https://github.com/${i}"`).join(', ');
  const dir = makeNewsDir(t, {
    'a.md': modFile(['links: 说明 https://github.com/x'], '正文。', 'aaaaaaaa'),
    'b.md': modFile([`links: [${seven}]`], '正文。', 'bbbbbbbb'),
    'c.md': modFile(['links: ["说明https://github.com/x"]'], '正文。', 'cccccccc'),
    'd.md': modFile(['links: [" https://github.com/x"]'], '正文。', 'dddddddd'),
    'e.md': modFile(['links: ["说明 "]'], '正文。', 'eeeeeeee'),
    'f.md': modFile([`links: ["${'字'.repeat(41)} https://github.com/x"]`], '正文。', 'ffffffff'),
  });
  const { feed, errors } = buildFeed(join(dir, 'items'));
  assert.equal(feed, null);
  assert.deepEqual(errors, [
    'a.md:7: links 应为数组',
    'b.md:7: links 最多 6 条，现在 7 条',
    'c.md:7: links 第 1 条应写成「说明 地址」，中间用空格分开',
    'd.md:7: links 第 1 条的说明不能为空',
    'e.md:7: links 第 1 条的地址不能为空',
    'f.md:7: links 第 1 条的说明最长 40 字',
  ]);
});

test('loaders 只认名单里的写法，有 modrinth 时不要写', (t) => {
  const dir = makeNewsDir(t, {
    'a.md': md(['kind: plugin', 'title: P', 'summary: S', 'updated: 2026-12-23', 'url: https://luckperms.net/', 'loaders: [paper, nosuch]']),
    'b.md': modFile(['loaders: [fabric]']),
  });
  const { feed, errors } = buildFeed(join(dir, 'items'));
  assert.equal(feed, null);
  assert.deepEqual(errors, [
    'a.md:7: loaders 第 2 项「nosuch」不是已知的加载器',
    'b.md:7: 有 modrinth 时加载器由程序向 Modrinth 现取，不要写 loaders',
  ]);
});

test('lang 只能是 zh 或 en', (t) => {
  const dir = makeNewsDir(t, { 'a.md': md(['kind: guide', 'title: G', 'summary: S', 'updated: 2026-12-23', 'url: https://github.com/x', 'lang: jp']) });
  const { feed, errors } = buildFeed(join(dir, 'items'));
  assert.equal(feed, null);
  assert.deepEqual(errors, ['a.md:7: lang 只能是 zh 或 en']);
});

test('专题的 fit、members 必填，fit 超长、members 重复或超过 20 个都报错', (t) => {
  const many = Array.from({ length: 21 }, (_, i) => `m${i}`).join(', ');
  const dir = makeNewsDir(t, {
    'a.md': md(['kind: topic', 'title: A', 'summary: S', 'updated: 2026-12-23', 'members: [chunky]']),
    'b.md': md(['kind: topic', 'title: B', 'summary: S', 'updated: 2026-12-23', `fit: ${'字'.repeat(41)}`, 'members: [chunky]']),
    'c.md': md(['kind: topic', 'title: C', 'summary: S', 'updated: 2026-12-23', 'fit: Paper', 'members: [chunky, chunky]']),
    'd.md': md(['kind: topic', 'title: D', 'summary: S', 'updated: 2026-12-23', 'fit: Paper', `members: [${many}]`]),
    'chunky.md': modFile(),
  });
  const { feed, errors } = buildFeed(join(dir, 'items'));
  assert.equal(feed, null);
  assert.deepEqual(errors, [
    'a.md:1: 缺少必填字段 fit',
    'b.md:6: fit 最长 40 字，现在 41 字',
    'c.md:7: members 里「chunky」重复了',
    'd.md:7: members 最多 20 个，现在 21 个',
  ]);
});

test('members 指向的条目必须存在、是模组或插件而且有 modrinth', (t) => {
  const dir = makeNewsDir(t, {
    't1.md': md(['kind: topic', 'title: T', 'summary: S', 'updated: 2026-12-23', 'fit: Paper', 'members: [ghost]']),
    't2.md': md(['kind: topic', 'title: T', 'summary: S', 'updated: 2026-12-23', 'fit: Paper', 'members: [g]']),
    't3.md': md(['kind: topic', 'title: T', 'summary: S', 'updated: 2026-12-23', 'fit: Paper', 'members: [m]']),
    'g.md': md(['kind: guide', 'title: G', 'summary: S', 'updated: 2026-12-23', 'url: https://github.com/x', 'lang: zh']),
    'm.md': md(['kind: mod', 'title: M', 'summary: S', 'updated: 2026-12-23', 'url: https://github.com/x']),
  });
  const { feed, errors } = buildFeed(join(dir, 'items'));
  assert.equal(feed, null);
  assert.deepEqual(errors, [
    't1.md:7: members 里的「ghost」不存在',
    't2.md:7: members 里的「g」不是模组或插件',
    't3.md:7: members 里的「m」没有 modrinth，不能加入专题',
  ]);
});

test('两条的 modrinth 相同报错', (t) => {
  const dir = makeNewsDir(t, { 'a.md': modFile(), 'b.md': modFile() });
  const { feed, errors } = buildFeed(join(dir, 'items'));
  assert.equal(feed, null);
  assert.deepEqual(errors, ['b.md:6: modrinth 与「a」重复，同一个项目不要收两次']);
});

test('名单外的链接只警告不报错', (t) => {
  const dir = makeNewsDir(t, {
    'a.md': md(['kind: mod', 'title: A', 'summary: S', 'updated: 2026-12-23', 'url: https://example.com/x']),
    'b.md': modFile(['links: ["镜像 https://example.com/m"]'], '正文。', 'bbbbbbbb'),
  });
  const { feed, errors, warnings } = buildFeed(join(dir, 'items'));
  assert.deepEqual(errors, []);
  assert.deepEqual(warnings, [
    'a.md:6: 不在程序的网站名单里，点开前会先弹确认框：example.com',
    'b.md:7: 不在程序的网站名单里，点开前会先弹确认框：example.com',
  ]);
  assert.equal(feed.items[0].url, 'https://example.com/x');
  assert.equal(feed.items[1].links[0].url, 'https://example.com/m');
});

test('http://、带账号、javascript: 的链接报错', (t) => {
  const dir = makeNewsDir(t, {
    'c.md': md(['kind: mod', 'title: C', 'summary: S', 'updated: 2026-12-23', 'url: http://github.com/x']),
    'd.md': md(['kind: mod', 'title: D', 'summary: S', 'updated: 2026-12-23', 'url: https://user@github.com/x']),
    'e.md': modFile([], '见 [a](javascript:x)', 'eeeeeeee'),
    'f.md': md(['kind: mod', 'title: F', 'summary: S', 'updated: 2026-12-23', 'url: https:github.com/x']), // 浏览器认，Go 不认
    'g.md': md(['kind: mod', 'title: G', 'summary: S', 'updated: 2026-12-23', 'url: https://github.com/%zz']),
  });
  const { feed, errors, warnings } = buildFeed(join(dir, 'items'));
  assert.equal(feed, null);
  assert.deepEqual(warnings, []);
  assert.deepEqual(errors, [
    'c.md:6: url：只写 https:// 开头的地址',
    'd.md:6: url：地址写坏了，或者带有账号密码',
    'e.md:9: 正文里的链接：只写 https:// 开头的地址',
    'f.md:6: url：只写 https:// 开头的地址',
    'g.md:6: url：地址写坏了，或者带有账号密码',
  ]);
});

test('地址只收可打印 ASCII、最长 500 个字符，不许有空格引号反斜杠尖括号', (t) => {
  const dir = makeNewsDir(t, {
    'a.md': md(['kind: mod', 'title: A', 'summary: S', 'updated: 2026-12-23', 'url: https://git hub.com/x']),
    'b.md': md(['kind: mod', 'title: B', 'summary: S', 'updated: 2026-12-23', 'url: https://example.com/路径']),
    'c.md': md(['kind: mod', 'title: C', 'summary: S', 'updated: 2026-12-23', `url: https://github.com/${'a'.repeat(490)}`]),
  });
  const { feed, errors } = buildFeed(join(dir, 'items'));
  assert.equal(feed, null);
  assert.deepEqual(errors, [
    'a.md:6: url：地址不能有空格、引号、反斜杠和尖括号',
    'b.md:6: url：地址只能用可打印的 ASCII 字符',
    'c.md:6: url：地址最长 500 个字符',
  ]);
});

test('正文里的 HTML、图片、代码块、表格、任务列表、分隔线、标题都报错且行号准', (t) => {
  const dir = makeNewsDir(t, {
    'a.md': modFile([], '甲\n\n乙 <b>粗</b> 丙', 'aaaaaaaa'),
    'b.md': modFile([], '看 ![alt](https://example.com/i.png)', 'bbbbbbbb'),
    'c.md': modFile([], '甲\n```\n乙\n```\n丙', 'cccccccc'),
    'd.md': modFile([], '| 甲 | 乙 |\n| --- | --- |\n| 1 | 2 |', 'dddddddd'),
    'e.md': modFile([], '- [ ] 甲\n- [x] 乙', 'eeeeeeee'),
    'f.md': modFile([], '---\n***\n___', 'ffffffff'),
    'g.md': modFile([], '# 甲\n## 乙\n##### 丙\n###### 丁', 'gggggggg'),
  });
  const { feed, errors, warnings } = buildFeed(join(dir, 'items'));
  assert.equal(feed, null);
  assert.deepEqual(warnings, []);
  assert.deepEqual(errors, [
    'a.md:11: 不能用 HTML 标签',
    'b.md:9: 不能用图片',
    'c.md:10: 不能用代码块',
    'c.md:12: 不能用代码块',
    'd.md:9: 不能用表格',
    'e.md:9: 不能用任务列表',
    'e.md:10: 不能用任务列表',
    'f.md:9: 不能用分隔线',
    'f.md:10: 不能用分隔线',
    'f.md:11: 不能用分隔线',
    'g.md:9: 不能用 # 和 ## 标题，用 ### 或 ####',
    'g.md:10: 不能用 # 和 ## 标题，用 ### 或 ####',
    'g.md:11: 不能用五级以上的标题',
    'g.md:12: 不能用五级以上的标题',
  ]);
});

test('正文允许的写法（###、####、列表、引用、加粗斜体行内代码）不报错', (t) => {
  const dir = makeNewsDir(t, {
    'a.md': modFile([], '### 甲\n\n#### 乙\n\n- 丙\n- 丁\n\n1. 戊\n\n> 己\n\n**庚** 与 *辛* 和 `壬`'),
  });
  const { feed, errors, warnings } = buildFeed(join(dir, 'items'));
  assert.deepEqual(errors, []);
  assert.deepEqual(warnings, []);
  assert.ok(feed.items[0].body.includes('### 甲'));
});

test('行内代码里的 <b>、![x]、[a](javascript:x) 都不算数', (t) => {
  const dir = makeNewsDir(t, {
    'a.md': modFile([], '`<b>` 与 `![x]` 与 `[a](javascript:x)`'),
  });
  const { feed, errors, warnings } = buildFeed(join(dir, 'items'));
  assert.deepEqual(errors, []);
  assert.deepEqual(warnings, []);
  assert.ok(feed);
});

test('正文里的链接按外链规则查，名单外只警告', (t) => {
  const dir = makeNewsDir(t, {
    'a.md': modFile([], '见 [说明](https://example.com/x)'),
  });
  const { feed, errors, warnings } = buildFeed(join(dir, 'items'));
  assert.deepEqual(errors, []);
  assert.deepEqual(warnings, ['a.md:9: 不在程序的网站名单里，点开前会先弹确认框：example.com']);
  assert.ok(feed);
});

test('程序认不出的链接写法报错，缩进的任务列表和两个短横的表格也认得出', (t) => {
  const dir = makeNewsDir(t, {
    'a.md': modFile([], '见 [说明](https://github.com/x "标题")', 'aaaaaaaa'),
    'b.md': modFile([], '见 [说明]( https://github.com/x) 和 [好的](https://github.com/x)', 'bbbbbbbb'),
    'c.md': modFile([], '- 甲\n    - [ ] 乙', 'cccccccc'),
    'd.md': modFile([], '甲 | 乙\n-- | --\n1 | 2', 'dddddddd'),
  });
  const { errors, warnings } = buildFeed(join(dir, 'items'));
  assert.deepEqual(warnings, []);
  assert.deepEqual(errors, [
    'a.md:9: 链接应写成 [文字](地址)，地址里不能有空格',
    'b.md:9: 链接应写成 [文字](地址)，地址里不能有空格',
    'c.md:10: 不能用任务列表',
    'd.md:9: 不能用表格',
  ]);
});

test('正文不许有控制字符和双向文字控制符', (t) => {
  const dir = makeNewsDir(t, {
    'a.md': modFile([], '甲\t乙\n丙' + String.fromCharCode(0x202E) + '丁'),
  });
  const { feed, errors } = buildFeed(join(dir, 'items'));
  assert.equal(feed, null);
  assert.deepEqual(errors, [
    'a.md:9: 正文不能有控制字符或双向文字控制符',
    'a.md:10: 正文不能有控制字符或双向文字控制符',
  ]);
});

test('正文最长 8000 字，8001 字报错、8000 字刚好不报', (t) => {
  const dir = makeNewsDir(t, {
    'a.md': modFile([], 'x'.repeat(8001)),
    'b.md': md(['kind: guide', 'title: G', 'summary: S', 'updated: 2026-12-23', 'url: https://github.com/x', 'lang: zh'], 'y'.repeat(8000)),
  });
  const { feed, errors } = buildFeed(join(dir, 'items'));
  assert.equal(feed, null);
  assert.deepEqual(errors, ['a.md:8: 正文最长 8000 字，现在 8001 字']);
});

test('正文存进 feed 前去掉行尾空格和首尾空行', (t) => {
  const dir = makeNewsDir(t, {
    'a.md': md(['kind: mod', 'title: C', 'summary: S', 'updated: 2026-12-23', 'modrinth: fALzjamp'], '\n\n第一段。  \n\n第二段。\n\n'),
  });
  const { feed, errors } = buildFeed(join(dir, 'items'));
  assert.deepEqual(errors, []);
  assert.equal(feed.items[0].body, '第一段。\n\n第二段。');
});

test('超过 300 条报错', (t) => {
  const files = {};
  for (let i = 0; i < 301; i++) {
    files[`item-${i}.md`] = md(['kind: mod', 'title: T', 'summary: S', 'updated: 2026-12-23', `modrinth: m${String(i).padStart(7, '0')}`]);
  }
  const dir = makeNewsDir(t, files);
  const { feed, errors } = buildFeed(join(dir, 'items'));
  assert.equal(feed, null);
  assert.deepEqual(errors, ['items:1: 最多 300 条，现在 301 条']);
});

test('整份超过 512 KB 报错', (t) => {
  const files = {};
  for (let i = 0; i < 80; i++) {
    files[`big-${i}.md`] = md(['kind: mod', 'title: T', 'summary: S', 'updated: 2026-12-23', `modrinth: b${String(i).padStart(7, '0')}`], 'x'.repeat(8000));
  }
  const dir = makeNewsDir(t, files);
  const { feed, errors, warnings } = buildFeed(join(dir, 'items'));
  assert.equal(feed, null);
  assert.deepEqual(warnings, []);
  assert.equal(errors.length, 1);
  assert.match(errors[0], /^feed\.json:1: 编出的 feed\.json 有 \d+ 字节，超过 512 KB 上限$/);
});

test('命令行：--check 对得上退出码 0', (t) => {
  const dir = makeNewsDir(t, { 'a.md': modFile() });
  writeFeedFile(dir);
  const r = runCli(dir, ['--check']);
  assert.equal(r.status, 0, r.stderr);
  assert.equal(r.stderr, '');
});

test('命令行：--check 时 feed.json 是 CRLF 也算对得上', (t) => {
  const dir = makeNewsDir(t, { 'a.md': modFile() });
  writeFeedFile(dir, '\r\n');
  const r = runCli(dir, ['--check']);
  assert.equal(r.status, 0, r.stderr);
});

test('命令行：--check 时改了 items 没重新生成，退出码 1 且不写文件', (t) => {
  const dir = makeNewsDir(t, { 'a.md': modFile() });
  writeFeedFile(dir);
  const feedFile = join(dir, 'feed.json');
  const before = readFileSync(feedFile, 'utf8');
  writeFileSync(join(dir, 'items', 'a.md'), modFile([], '改过的正文。'));
  const r = runCli(dir, ['--check']);
  assert.equal(r.status, 1);
  assert.ok(r.stderr.includes('feed.json 和 items/ 对不上，运行 node build-feed.mjs 重新生成'), r.stderr);
  assert.equal(readFileSync(feedFile, 'utf8'), before);
});

test('命令行：--check 时 feed.json 不存在，退出码 1', (t) => {
  const dir = makeNewsDir(t, { 'a.md': modFile() });
  const r = runCli(dir, ['--check']);
  assert.equal(r.status, 1);
  assert.ok(r.stderr.includes('feed.json 和 items/ 对不上，运行 node build-feed.mjs 重新生成'), r.stderr);
  assert.equal(existsSync(join(dir, 'feed.json')), false);
});

test('命令行：不带参数重新生成 feed.json', (t) => {
  const dir = makeNewsDir(t, { 'a.md': modFile() });
  const r = runCli(dir, []);
  assert.equal(r.status, 0, r.stderr);
  const { feed, errors } = buildFeed(join(dir, 'items'));
  assert.deepEqual(errors, []);
  assert.equal(readFileSync(join(dir, 'feed.json'), 'utf8'), serializeFeed(feed));
});

test('命令行：items 有错时退出码 1，错误打到 stderr，不写 feed.json', (t) => {
  const dir = makeNewsDir(t, { 'a.md': md(['kind: mod', 'title: 2048', 'summary: S', 'updated: 2026-12-23', 'modrinth: fALzjamp']) });
  const r = runCli(dir, []);
  assert.equal(r.status, 1);
  assert.ok(r.stderr.includes('a.md:3: title 应为文字'), r.stderr);
  assert.equal(existsSync(join(dir, 'feed.json')), false);
});

test('命令行：警告不影响退出码', (t) => {
  const dir = makeNewsDir(t, { 'a.md': md(['kind: mod', 'title: A', 'summary: S', 'updated: 2026-12-23', 'url: https://example.com/x']) });
  const r = runCli(dir, []);
  assert.equal(r.status, 0, r.stderr);
  assert.ok(r.stdout.includes('不在程序的网站名单里，点开前会先弹确认框：example.com'), r.stdout);
  assert.equal(existsSync(join(dir, 'feed.json')), true);
});

test('命令行：不认识的参数报用法，退出码 2', (t) => {
  const dir = makeNewsDir(t, { 'a.md': modFile() });
  for (const args of [['--bogus'], ['--check', 'extra']]) {
    const r = runCli(dir, args);
    assert.equal(r.status, 2, JSON.stringify(args));
    assert.ok(r.stderr.includes('用法：node build-feed.mjs'), r.stderr);
  }
  assert.equal(existsSync(join(dir, 'feed.json')), false);
});

test('import 时不执行命令行', (t) => {
  const dir = makeNewsDir(t, { 'a.md': modFile() });
  const href = pathToFileURL(BUILD_FEED).href;
  const r = spawnSync(process.execPath, [
    '--input-type=module',
    '-e',
    `import('${href}').then((m) => console.log('ok', typeof m.buildFeed, typeof m.serializeFeed, typeof m.writeNewsFeed))`,
  ], { env: { ...process.env, NEWS_DIR: dir }, encoding: 'utf8' });
  assert.equal(r.status, 0, r.stderr);
  assert.match(r.stdout, /ok function function function/);
  assert.equal(existsSync(join(dir, 'feed.json')), false);
});

test('writeNewsFeed：对得上时写到 outFile，目录不存在先建；feed.json 检出成 CRLF 也写 LF 的', (t) => {
  const dir = makeNewsDir(t, { 'a.md': modFile() });
  const crlf = writeFeedFile(dir, '\r\n');
  const outFile = join(dir, 'out', 'deep', 'news.json');
  const ret = writeNewsFeed({ newsDir: dir, outFile });
  assert.deepEqual(ret, { count: 1, warnings: [] });
  assert.equal(readFileSync(outFile, 'utf8'), crlf.replace(/\r\n/g, '\n'));
});

test('writeNewsFeed：对不上时抛错，不写 outFile', (t) => {
  const dir = makeNewsDir(t, { 'a.md': modFile() });
  writeFeedFile(dir);
  writeFileSync(join(dir, 'items', 'a.md'), modFile([], '改过的正文。'));
  const outFile = join(dir, 'out.json');
  assert.throws(
    () => writeNewsFeed({ newsDir: dir, outFile }),
    (e) => e instanceof Error && e.message.includes('feed.json 和 items/ 对不上，运行 node build-feed.mjs 重新生成'),
  );
  assert.equal(existsSync(outFile), false);
});

test('writeNewsFeed：feed.json 不存在时抛错', (t) => {
  const dir = makeNewsDir(t, { 'a.md': modFile() });
  const outFile = join(dir, 'out.json');
  assert.throws(() => writeNewsFeed({ newsDir: dir, outFile }), /对不上/);
  assert.equal(existsSync(outFile), false);
});

test('writeNewsFeed：items 有错时抛错，message 里带上全部错误，不写 outFile', (t) => {
  const dir = makeNewsDir(t, {
    'a.md': md(['kind: mod', 'title: 2048', 'summary: S', 'updated: 2026-12-23', 'modrinth: fALzjamp']),
    'b.md': md(['kind: mod', 'title: B', 'summary: S', 'updated: 2026-02-30', 'modrinth: bbbbbbbb']),
  });
  const outFile = join(dir, 'out.json');
  assert.throws(
    () => writeNewsFeed({ newsDir: dir, outFile }),
    (e) => e.message.includes('a.md:3: title 应为文字') && e.message.includes('b.md:5: updated 不是真实存在的日期'),
  );
  assert.equal(existsSync(outFile), false);
});
