// 文档的阅读路线：第一次开服按顺序读的几篇。文档首页的「第一次开服」和这几篇文末的「下一篇」都取这一份。
export const STARTER = ['getting-started/download-install', 'server-setup/create-server', 'networking/lan-and-ports', 'networking/tunnels-and-accounts', 'networking/remote-and-friends'];

/** 按「分类/文章」取文章，不在的跳过 */
export const docsOf = (ctx, keys) => keys.map((k) => ctx.data.docs.articleByKey[ctx.lang].get(k)).filter(Boolean);
