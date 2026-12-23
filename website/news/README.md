# 资讯内容

程序「资讯」页显示的内容：模组和插件的介绍、专题、开服教程的链接。一条一个 Markdown 文件，放在 `items/`，文件名就是这一条的编号。

`build-feed.mjs` 把 `items/` 编成 `feed.json`，两者一起提交。官网构建时把 `feed.json` 放到 `/data/news.json`；程序先取官网那一份，官网连不上时直连 GitHub 取仓库里的 `website/news/feed.json`，都取不到时用本机缓存。

```bash
cd website/news
node build-feed.mjs           # 核对 items/ 并重新生成 feed.json
node build-feed.mjs --check   # 只核对：items/ 有错，或者 feed.json 和 items/ 对不上，退出码为 1
```

## 一条的写法

```markdown
---
kind: modplugin
title: Chunky
summary: 开服前预生成地图区块
updated: 2026-12-23
order: 30
modrinth: fALzjamp
links: ["使用说明（英文） https://github.com/pop4959/Chunky/wiki"]
---

预先生成指定范围内的地图区块，减少玩家跑图时的卡顿。模组版和插件版都有。

### 用法
1. 设定中心和半径：`chunky center 0 0`、`chunky radius 5000`
2. 开始生成：`chunky start`，中途可用 `chunky pause` 暂停
```

编号（文件名）用小写英文、数字和连字符，以字母或数字开头，最长 64 个字符，定了以后不改：程序按编号记哪些看过。

| 字段 | 谁要写 | 说明 |
| --- | --- | --- |
| `kind` | 必填 | `topic` 专题、`mod` 模组、`plugin` 插件、`modplugin` 模组和插件两种版本都有、`guide` 教程。Modrinth 的接口给插件返回的类型也是 `mod`，这一项要自己判断 |
| `title` | 必填 | 名称，最长 60 字。模组和插件用它在 Modrinth 上的名称 |
| `summary` | 必填 | 一句话说明，最长 60 字。列表里只显示一行，约 20 字以后会被省略 |
| `updated` | 必填 | 最近一次修改内容的日期，`YYYY-MM-DD` |
| `order` | 可选 | 整数，小的在前，不写按 100 算。先按类别排（专题、模组和插件、教程），再按这个数，最后按编号 |
| `modrinth` | 模组、插件 | Modrinth 的项目 ID（8 位，在项目页的「Copy ID」里），不写 slug。有它的可以加入待装清单，图标、加载器、下载量和更新日期由程序向 Modrinth 现取，不写在这里 |
| `url` | 教程；不在 Modrinth 上的模组、插件 | 主链接，按钮「打开教程」「打开项目页」打开的就是它。和 `modrinth` 二选一 |
| `links` | 可选 | 其余外链，最多 6 条，每条写成「说明 地址」，中间一个空格。说明最长 40 字 |
| `loaders` | 用 `url` 的模组、插件 | 支持的加载器，用 Modrinth 的写法：`fabric`、`neoforge`、`forge`、`quilt`、`paper`、`purpur`、`folia`、`spigot`、`bukkit`、`velocity`、`waterfall`、`bungeecord`、`sponge` |
| `lang` | 教程必填 | 教程的语言：`zh` 或 `en` |
| `fit` | 专题必填 | 适用于哪些核心，例如 `Paper、Purpur`，最长 40 字 |
| `members` | 专题必填 | 成员的编号，按显示的先后，最多 20 个。只能是有 `modrinth` 的模组或插件 |
| `minVersion` | 可选 | 能显示这一条的最低程序版本，例如 `3.6.0`。新增了类别或字段、旧版本显示不了时才写 |
| `by` | 可选 | 推荐人。给以后的投稿留的，现在的程序不显示 |

不认识的字段、写给别的类别的字段，构建时报错。

## 正文

一到三段，最长 8000 字。能用的写法：段落、`###` 和 `####` 小标题、有序和无序列表、行内代码、加粗、斜体、引用、链接。

不能用 HTML、图片、表格、代码块、任务列表、分隔线、`#` 和 `##` 标题：资讯页没有给它们留样式，构建时报错。

链接只写 `https://`。程序有一份网站名单（`internal/web/ui/next/js/lib/news-sites.js`），名单里的点了直接打开，名单外的先弹确认框。构建时遇到名单外的链接给一条警告，不算错；需要加进名单的，跟着程序的版本走。

## 内容要求

- 介绍自己写：它解决什么问题、适合什么样的服务器、要注意什么。不抄 Modrinth、CurseForge、MC 百科上的简介，不搬截图，原页面只放链接。
- 支持哪些加载器、到哪个游戏版本，以 Modrinth 接口给的为准，收录前核对一次。按项目 ID 认，不按名字猜。
- 教程只链官方或作者本人的页面，不链转载。写一两句它讲什么、是中文还是英文，不摘录原文。
- 不写本机路径、用户名、服务器地址和任何密钥。

内容以 CC BY-NC-SA 4.0 许可发布。模组和插件的名称、图标属于各自的作者，这里只作指称。

## `feed.json` 的形状

程序和仿真后端都照这个形状。`schema` 只在不兼容的改动时加一。

```json
{
 "schema": 1,
 "updated": "2026-12-23",
 "items": [
  {
   "id": "chunky",
   "kind": "modplugin",
   "title": "Chunky",
   "summary": "开服前预生成地图区块",
   "updated": "2026-12-23",
   "modrinth": "fALzjamp",
   "links": [{ "label": "使用说明（英文）", "url": "https://github.com/pop4959/Chunky/wiki" }],
   "body": "预先生成指定范围内的地图区块……"
  }
 ]
}
```

- `updated` 是各条 `updated` 里最晚的一天，不写生成时间：内容没变，重新生成出来的文件就一字不差。
- 条目里没有写的字段不出现，不写空串或空数组。`order` 只用来排序，不写进去。
- 字段的先后：`id`、`kind`、`title`、`summary`、`updated`、`modrinth`、`url`、`links`、`loaders`、`lang`、`fit`、`members`、`minVersion`、`by`、`body`。
- 上限：整份 512 KB，最多 300 条，单条正文 8000 字。超过时程序整份不用，继续用上一次的缓存，所以构建时按错误处理。
