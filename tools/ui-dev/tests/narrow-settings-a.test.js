// 窄屏（手机）下全局设置四类的排法：内网穿透、下载与网络、Java 运行时、存储位置。
// 每页一条「两种手机上排得下」（PHONES 两种都量，checkFit 连滚到底一起量，见下面的说明），再加这一页要紧的一两件事走得通。
// 样式规则在 internal/web/ui/next/styles/pages/settings.css 末尾「窄屏」一段。
"use strict";
const { PHONES, openNarrow, audit, checkPage } = require("./narrow");

// checkPage 滚到底那一下，会把吸在顶上的分类条（kit.css 的 .k-side）盖住的键记成「压住」：narrow.js 里"压住"的
// 例外清单只认底部胶囊、保存条这些贴底的东西（"滚一下就出来"），没算吸顶条——而吸顶条盖住的内容往回滚一下同样
// 就出来了，是同一类正常情况。主会话把 .k-side 加进 narrow.js 的例外清单以后，下面照 checkPage 原样调、
// 这个放行就能删掉；除此之外的毛病照样报。
const navCover = x => x.kind === "压住" && /(\.st-nav|k-slide-hl)/.test(x.detail);
// 审计都走这里：除了上面那类误报，其余毛病照报
const auditFit = async (page, opts) => (await audit(page, opts)).filter(x => !navCover(x));
async function checkFit(t, page, title) {
  await checkPage(t, page, title, { scroll: false });
  const end = await page.evaluate(() => {
    const pg = document.querySelector("#pages > .pg:not([inert])");
    if (pg.scrollLeft !== 0) return "页面被横着滚开了";
    pg.scrollTop = pg.scrollHeight;
    return "";
  });
  t.ok(!end, title + end);
  await page.waitForTimeout(80);
  const bad = await auditFit(page);
  t.ok(!bad.length, `${title}滚到底以后有 ${bad.length} 处排不下：\n` + bad.map(x => `  ${x.kind}  ${x.what}  ${x.detail}`).join("\n"));
}

// 五条隧道：已绑定运行中、未绑定已停止（樱花）、自建报错、连接中、凭据解不开
const TUNNELS_MANY = [
  { id: "t1", name: "朋友联机", provider: "openfrp", proxyId: "246810", nodeName: "宿迁电信", running: true, online: true, boundInstance: "生存服 · 朋友", autoStart: true, publicAddr: "cn-sq-ct-1.openfrp.top:23456", purpose: "game", hasCredential: true },
  { id: "t2", name: "樱花免费线", provider: "natfrp", proxyId: "700001", nodeName: "浙江移动PLUS1", running: false, boundInstance: "", publicAddr: "frp-node5.natfrp.cloud:40001", purpose: "game", hasCredential: true },
  { id: "t3", name: "自建备用线", provider: "custom", serverAddr: "frp.example.com", serverPort: 7000, remotePort: 25566, localPort: 25565, running: false, lastError: "login to server failed", boundInstance: "", purpose: "game", hasCredential: true },
  { id: "t4", name: "语音聊天", provider: "openfrp", proxyId: "246811", nodeName: "镇江多线", running: true, online: false, boundInstance: "", publicAddr: "", purpose: "voice", hasCredential: true },
  { id: "t5", name: "换电脑前的旧线", provider: "natfrp", proxyId: "700002", nodeName: "浙江电信", running: false, boundInstance: "", publicAddr: "frp-node9.natfrp.cloud:40002", purpose: "game", hasCredential: true },
];
const CONNECTED = {
  accounts: { reset: true, openfrp: { state: "connected" }, natfrp: { state: "connected" } },
  tunnels: TUNNELS_MANY,
  credBroken: "t5",
};

const pillText = (page, id) => page.evaluate(i => document.querySelector(`.stn-row[data-t="${i}"] .stn-pill`)?.textContent.trim(), id);

module.exports = {
  "窄屏·内网穿透：两种手机上排得下（平台都没连）": async t => {
    for (const v of PHONES) {
      const page = await openNarrow(t, "#/settings/tunnels", { viewport: v });
      await page.waitForSelector(".stn-row");
      await checkFit(t, page, "内网穿透（没连）");
    }
  },

  "窄屏·内网穿透：平台连上、隧道多条时排得下；筛选片、启停、绑定菜单、日志都走得通": async t => {
    for (const v of PHONES) {
      const page = await openNarrow(t, "#/settings/tunnels", { viewport: v, local: true, state: CONNECTED });
      await page.waitForSelector(".stn-row");
      await t.until(() => page.evaluate(() => {
        const a = document.querySelector('[data-acc="openfrp"]'), n = document.querySelector('[data-acc="natfrp"]');
        return a && n && a.textContent.includes("已用") && n.textContent.includes("已用");
      }), "两家平台的账户概览都回来");
      await checkFit(t, page, "内网穿透（连上）");
    }

    // 交互放在最紧的 320 宽上走一遍
    const page = await openNarrow(t, "#/settings/tunnels", { viewport: { width: 320, height: 640 }, local: true, state: CONNECTED });
    await page.waitForSelector(".stn-row");
    await t.until(() => page.evaluate(() => document.querySelectorAll(".stn-row").length === 5), "五条隧道都渲染出来");

    // 筛选片：点「樱花穿透」只剩两条，横条里的片点得到；再点回来
    await page.tap('.stn-f[data-pf="natfrp"]');
    await t.until(() => page.evaluate(() => document.querySelectorAll(".stn-row").length === 2), "筛樱花只剩 2 条");
    t.eq(await auditFit(page, { root: ".stn-tl" }), [], "筛选以后隧道面板");
    await page.tap('.stn-f[data-pf="natfrp"]');
    await t.until(() => page.evaluate(() => document.querySelectorAll(".stn-row").length === 5), "再点回到全部");

    // 绑定菜单打得开（未绑定且已停止的隧道 t2）
    await page.tap('.stn-row[data-t="t2"] [data-a="bind"]');
    await page.waitForSelector(".k-menu .k-menu-it");
    t.eq(await auditFit(page, { root: ".k-menu", minTap: 40 }), [], "绑定菜单");
    await page.keyboard.press("Escape");
    await t.until(() => page.evaluate(() => !document.querySelector(".k-menu")), "菜单收起");

    // 启停：t2 从已停止启动（变连接中），再点一次停回已停止
    t.eq(await pillText(page, "t2"), "已停止", "t2 初始已停止");
    await page.tap('.stn-row[data-t="t2"] [data-a="run"]');
    await t.until(async () => (await pillText(page, "t2")) === "连接中", "点启动后变连接中");
    await page.tap('.stn-row[data-t="t2"] [data-a="run"]');
    await t.until(async () => (await pillText(page, "t2")) === "已停止", "再点停止变回已停止");
    t.eq(await auditFit(page, { root: ".stn-tl" }), [], "启停以后隧道面板");

    // 日志：t3 的日志整块打开，日志在自己里面滚，返回键收回列表
    await page.tap('.stn-row[data-t="t3"] [data-a="log"]');
    await page.waitForSelector(".stn-lg");
    await t.until(() => page.evaluate(() => document.querySelector(".stn-log")?.textContent.includes("start proxy success")), "日志收到 frpc 输出");
    t.eq(await auditFit(page, { root: ".stn-tl" }), [], "日志打开时");
    await page.tap('.stn-lg [data-a="back"]');
    await t.until(() => page.evaluate(() => !document.querySelector(".stn-lg")), "返回后日志收起、列表回来");
    t.eq(await page.evaluate(() => document.querySelectorAll(".stn-row").length), 5, "回来以后五条还在");
  },

  "窄屏·内网穿透：列表读错时排得下，清掉故障再点重试能回来": async t => {
    t.allowErrors = true; // 503 会在控制台留一条
    const page = await openNarrow(t, "#/settings/tunnels", { state: { tunnelsLoadFail: "locked" } });
    await page.waitForSelector(".stn-err");
    t.eq(await auditFit(page, { root: ".stn" }), [], "读错时");
    await t.state({ tunnelsLoadFail: "" });
    await page.tap('.stn-err [data-a="retry"]');
    await t.until(() => page.evaluate(() => document.querySelectorAll(".stn-row").length >= 1), "点重试后列表回来");
    t.eq(await auditFit(page, { root: ".stn" }), [], "恢复以后");
  },

  "窄屏·空态也排得下（隧道一条没有、Java 两边都空、信任站点为空）": async t => {
    const tun = await openNarrow(t, "#/settings/tunnels", { state: { tunnels: [] } });
    await tun.waitForSelector(".stn-empty");
    t.eq(await tun.evaluate(() => document.querySelector(".stn-empty")?.textContent), "暂无隧道", "隧道空态");
    t.eq(await auditFit(tun, { root: ".stn" }), [], "隧道空态");

    const java = await openNarrow(t, "#/settings/java", { state: { portableJavas: [], stage5: { scannedJavas: [] } } });
    await java.waitForSelector(".sj-none:not([hidden])");
    t.eq(await java.evaluate(() => document.querySelectorAll(".sj-none:not([hidden])").length), 2, "两边的空态都在");
    t.eq(await auditFit(java, { root: ".sj" }), [], "Java 空态");

    const dl = await openNarrow(t, "#/settings/download", { state: { stage5: { trustedHosts: [] } } });
    await dl.waitForSelector(".sd-te");
    t.eq(await auditFit(dl, { root: ".sd" }), [], "信任站点空态");
  },

  "窄屏·下载与网络：两种手机上排得下（Key 损坏警告、信任站点、缓存都在）": async t => {
    for (const v of PHONES) {
      const page = await openNarrow(t, "#/settings/download", { viewport: v, state: { cfKeyBroken: true } });
      await page.waitForSelector(".sd");
      await t.until(() => page.evaluate(() => document.querySelector(".sd-ct")?.textContent.includes("GB")), "缓存占用读回来");
      await checkFit(t, page, "下载与网络");
    }
  },

  "窄屏·下载与网络：换一条线路即时生效，换完还排得下": async t => {
    const page = await openNarrow(t, "#/settings/download", { local: true });
    await page.waitForSelector(".sd");
    await page.tap('[data-line="source"] [data-value="mirror"]');
    await t.until(async () => (await t.state()).config.source === "mirror", "服务端核心线路切成仅国内镜像");
    await page.tap('[data-line="modSource"] [data-value="official"]');
    await t.until(async () => (await t.state()).config.modSource === "official", "模组线路切成仅官方源");
    t.eq(await auditFit(page, { root: ".sd" }), [], "换完线路以后");
  },

  "窄屏·Java 运行时：两种手机上排得下（含残留行）": async t => {
    for (const v of PHONES) {
      const page = await openNarrow(t, "#/settings/java", { viewport: v, state: { incompleteJavas: [11] } });
      await page.waitForSelector(".sj-row");
      await checkFit(t, page, "Java 运行时");
    }
  },

  "窄屏·Java 运行时：两块上下排、拖栏手柄不画，下载 Java 的菜单打得开": async t => {
    const page = await openNarrow(t, "#/settings/java", { local: true });
    await page.waitForSelector(".sj-row");
    const cols = await page.$$eval(".sj-col", els => els.map(el => { const r = el.getBoundingClientRect(); return { t: r.top, b: r.bottom }; }));
    t.eq(cols.length, 2, "两块都在");
    t.ok(cols[0].b <= cols[1].t + 1, `「MineDeck 下载的」在上、「本机装的」在下：${JSON.stringify(cols)}`);
    t.ok(await page.evaluate(() => !document.querySelector(".sj-split")?.checkVisibility()), "拖栏宽的手柄窄屏里不画");
    await page.tap('[data-sj-act="dl"]');
    await page.waitForSelector(".k-menu .k-menu-it");
    t.eq(await auditFit(page, { root: ".k-menu", minTap: 40 }), [], "下载 Java 的菜单");
    await page.keyboard.press("Escape");
    await t.until(() => page.evaluate(() => !document.querySelector(".k-menu")), "菜单收起");
  },

  "窄屏·存储位置：两种手机上排得下（含服务器与备份共用文件夹的提醒）": async t => {
    for (const v of PHONES) {
      // serversRoot 摆成和 backupsRoot 一样 → 出「共用同一文件夹」提醒
      const page = await openNarrow(t, "#/settings/storage", { viewport: v, state: { stage3: { serversRoot: "D:\\MineDeck\\backups" } } });
      await page.waitForSelector(".ss");
      await t.until(() => page.evaluate(() => document.querySelector(".ss-same")?.hidden === false), "共用文件夹提醒出现");
      await checkFit(t, page, "存储位置");
    }
  },

  "窄屏·存储位置：改保留份数走得通，改完还排得下": async t => {
    const page = await openNarrow(t, "#/settings/storage", { local: true });
    await page.waitForSelector(".ss");
    await page.tap('[data-keep="m"][data-n="24"]');
    await t.until(() => page.evaluate(() => document.querySelector('[data-ss="save"][data-k="m"]')?.getAttribute("aria-disabled") !== "true"), "改过以后保存键亮起");
    await page.tap('[data-ss="save"][data-k="m"]');
    await t.until(async () => (await t.state()).config.backupKeep === 24, "手动备份保留份数存成 24");
    t.eq(await auditFit(page, { root: ".ss" }), [], "存完以后");
  },
};
