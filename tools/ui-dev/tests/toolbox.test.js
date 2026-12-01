// 新界面工具箱测试（阶段 6：#/toolbox、#/toolbox/skin、#/toolbox/mrpack 及旧地址兼容）。
"use strict";
const zlib = require("node:zlib");

// 生成任意尺寸的有效 RGBA PNG 缓冲区（纯 Node，零外部依赖）
const CRC_TABLE = (() => {
  const tbl = new Uint32Array(256);
  for (let n = 0; n < 256; n++) {
    let c = n;
    for (let k = 0; k < 8; k++) c = (c & 1) ? (0xedb88320 ^ (c >>> 1)) : (c >>> 1);
    tbl[n] = c >>> 0;
  }
  return tbl;
})();
function crc32(buf) {
  let c = 0xffffffff;
  for (let i = 0; i < buf.length; i++) c = CRC_TABLE[(c ^ buf[i]) & 0xff] ^ (c >>> 8);
  return (c ^ 0xffffffff) >>> 0;
}
function pngChunk(type, data) {
  const len = Buffer.alloc(4);
  len.writeUInt32BE(data.length, 0);
  const t = Buffer.from(type, "ascii");
  const crc = Buffer.alloc(4);
  crc.writeUInt32BE(crc32(Buffer.concat([t, data])), 0);
  return Buffer.concat([len, t, data, crc]);
}
function makePNG(w, h) {
  const sig = Buffer.from([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a]);
  const ihdr = Buffer.alloc(13);
  ihdr.writeUInt32BE(w, 0);
  ihdr.writeUInt32BE(h, 4);
  ihdr[8] = 8; // 8-bit
  ihdr[9] = 6; // RGBA
  const rowBytes = 1 + w * 4;
  const raw = Buffer.alloc(rowBytes * h);
  for (let y = 0; y < h; y++) {
    const off = y * rowBytes;
    raw[off] = 0; // filter None
    for (let x = 0; x < w; x++) {
      const p = off + 1 + x * 4;
      raw[p] = 200;
      raw[p + 1] = 150;
      raw[p + 2] = 110;
      raw[p + 3] = x < 32 ? 255 : 0; // 让帽子区含透明像素，验证脸部裁切与叠加
    }
  }
  const idat = zlib.deflateSync(raw);
  return Buffer.concat([sig, pngChunk("IHDR", ihdr), pngChunk("IDAT", idat), pngChunk("IEND", Buffer.alloc(0))]);
}

const PNG_64X64 = makePNG(64, 64);
const PNG_64X32 = makePNG(64, 32);
const PNG_128X128 = makePNG(128, 128);

module.exports = {
  "工具箱入口双卡、旧地址别名与点胶囊回入口": async t => {
    const page = await t.open("#/toolbox");
    await t.until(() => page.locator(".tb-card").count().then(n => n === 2), "工具箱首页应渲染 2 张工具卡");
    t.eq(await page.locator(".tb-nav").count(), 0, "入口页不应出现上一步/下一步浮钮");
    t.ok(await page.locator('#dock [data-dock="toolbox"].on').isVisible(), "底部胶囊工具箱项应高亮");

    // 1. 整合包旧地址别名 #/toolbox/mrpack-export -> #/toolbox/mrpack 第 1 步
    await page.evaluate(() => { location.hash = "#/toolbox/mrpack-export"; });
    await t.until(async () => (await page.evaluate(() => location.hash)) === "#/toolbox/mrpack", "旧整合包地址应跳转到 #/toolbox/mrpack");
    await t.until(() => page.locator(".tb-mp1").isVisible(), "应渲染整合包第 1 步配置面板");
    t.eq((await page.locator("h1.tb-q").textContent() || "").trim(), "配置整合包信息", "第 1 步标题应为配置整合包信息");
    await page.click(".tb-nav .wbtn-back");
    await t.until(() => page.locator(".tb-card").count().then(n => n === 2), "点上一步应返回工具箱入口");

    // 2. 皮肤包旧地址别名 #/toolbox/skin-pack -> #/toolbox/skin，保留底部胶囊
    await page.evaluate(() => { location.hash = "#/toolbox/skin-pack"; });
    await t.until(async () => (await page.evaluate(() => location.hash)) === "#/toolbox/skin", "旧皮肤包地址应跳转到 #/toolbox/skin");
    await t.until(() => page.locator(".tb-skp").isVisible(), "应渲染离线皮肤包面板");
    t.ok(await page.locator("#dock:not(.dock-sunk)").isVisible(), "工具页应保留底部导航胶囊不下沉");
    t.ok(await page.locator(".tb-nav .wbtn-back").isVisible(), "左下应有上一步浮钮");
    t.ok(await page.locator(".tb-nav .wbtn-next").isVisible(), "右下应有生成皮肤包浮钮");

    // 3. 点击底部胶囊选中的「工具箱」回到入口页
    await page.click('#dock [data-dock="toolbox"]');
    await t.until(() => page.locator(".tb-card").count().then(n => n === 2), "点底部胶囊工具箱应回到入口页");
  },

  "版本预设切换（18 槽 / 2 槽）、非法版本拦截与 PNG 尺寸校验（64×64、64×32、128×128）": async t => {
    const page = await t.open("#/toolbox/skin");
    await t.until(async () => (await page.locator(".tb-aside").textContent() || "").includes("18 个默认槽位"), "默认 1.21.4 应显示 18 个默认槽位");

    // 切到老版本 1.12.2 -> 2 个默认槽位
    await page.click('.tb-chip[data-mc="1.12.2"]');
    await t.until(async () => (await page.locator(".tb-aside").textContent() || "").includes("2 个默认槽位"), "1.12.2 应显示 2 个默认槽位");

    // 填非法版本号 -> 报错并 hold 生成键
    await page.fill("#sp-mc", "not-a-ver");
    await t.until(() => page.locator(".tb-fnote.is-bad").isVisible(), "非法版本号应显示错误提示");
    t.eq(await page.locator(".tb-nav .wbtn-next").getAttribute("aria-disabled"), "true", "版本错误时生成键应被 hold");

    // 切回 1.21.4
    await page.click('.tb-chip[data-mc="1.21.4"]');
    await t.until(async () => (await page.locator(".tb-aside").textContent() || "").includes("18 个默认槽位"), "切回 1.21.4 应恢复 18 槽");

    // 经多图上传输入一次塞入 64×64、64×32、128×128
    const multiIn = page.locator('.tb-page input[type="file"][multiple]');
    await multiIn.setInputFiles([
      { name: "ok64.png", mimeType: "image/png", buffer: PNG_64X64 },
      { name: "old32.png", mimeType: "image/png", buffer: PNG_64X32 },
      { name: "hd128.png", mimeType: "image/png", buffer: PNG_128X128 },
    ]);

    await t.until(async () => (await page.locator(".tb-srow").count()) === 3, "上传 3 张 PNG 应自动建 3 行");
    await t.until(() => page.locator(".tb-srow").nth(0).locator(".tb-sth canvas").isVisible(), "合法 64×64 应画 8×8 脸部 canvas");
    t.ok((await page.locator(".tb-srow").nth(1).locator(".tb-fm").textContent() || "").includes("自动扩展为 64×64"), "64×32 应标自动扩展为 64×64");
    t.ok(await page.locator(".tb-srow").nth(2).locator(".tb-sth.is-bad").isVisible(), "128×128 应标红提示尺寸不符");
    t.eq(await page.locator(".tb-nav .wbtn-next").getAttribute("aria-disabled"), "true", "存在非法 PNG 时生成键应被 hold");

    // 点被 hold 的生成键，底条应显示报错原因
    await page.locator(".tb-nav .wbtn-next").click({ force: true });
    await t.until(async () => (await page.locator(".tb-msg").textContent() || "").includes("第 3 行的 PNG 文件无效"), "点 hold 生成键应在底条说明原因");
  },

  "按玩家名撞槽（lisi/xiaohong）点保留解冲突、生成皮肤包、SHA-1 复制与下载": async t => {
    const page = await t.open("#/toolbox/skin");
    await t.until(() => page.locator(".tb-srow").count().then(n => n === 1), "初始应有 1 行");

    // 一次放 2 张 64×64 PNG
    const multiIn = page.locator('.tb-page input[type="file"][multiple]');
    await multiIn.setInputFiles([
      { name: "lisi.png", mimeType: "image/png", buffer: PNG_64X64 },
      { name: "xiaohong.png", mimeType: "image/png", buffer: PNG_64X64 },
    ]);
    await t.until(() => page.locator(".tb-srow").count().then(n => n === 2), "应有 2 行");

    // 填入真实撞进同一默认槽位（wide/makena）的玩家名 lisi 与 xiaohong
    await page.locator(".tb-srow").nth(0).locator(".tb-pn").fill("lisi");
    await page.locator(".tb-srow").nth(1).locator(".tb-pn").fill("xiaohong");

    await t.until(async () => (await page.locator(".tb-slot.is-clash").count()) === 2, "lisi 与 xiaohong 应真实触发撞槽红标");
    await t.until(async () => (await page.locator(".tb-keep").count()) === 2, "两条撞槽行都应出现保留按钮");
    t.eq(await page.locator(".tb-nav .wbtn-next").getAttribute("aria-disabled"), "true", "未解撞槽时生成键应被 hold");

    // 点第一行的「保留」-> 第二行变为「已跳过」，冲突解除，生成键解锁
    await page.locator(".tb-srow").nth(0).locator(".tb-keep").click();
    await t.until(() => page.locator(".tb-srow").nth(1).locator(".tb-slot.is-skipped").isVisible(), "未保留的一行应变为已跳过");
    await t.until(async () => (await page.locator(".tb-slot.is-clash").count()) === 0, "冲突标记应清零");
    await t.until(async () => (await page.locator(".tb-nav .wbtn-next").getAttribute("aria-disabled")) === null, "解完冲突后生成皮肤包应解锁");

    // 点击生成皮肤包
    await page.click(".tb-nav .wbtn-next");
    await t.until(() => page.locator(".tb-res").isVisible(), "生成成功后底条应显示结果与 SHA-1");
    const sha = (await page.locator(".tb-res-hv").textContent() || "").trim();
    t.eq(sha.length, 40, "resource-pack-sha1 应为 40 位十六进制");
    t.ok((await page.locator(".tb-nav .wbtn-next").textContent() || "").includes("下载皮肤包"), "右下主键应切换为下载皮肤包");

    // 验证后端下载接口可用（200 且以 PK 开头）
    const dlIds = Object.keys(t.mock.state.toolbox.downloads || {});
    t.eq(dlIds.length, 1, "仿真后端应生成一份可下载的 zip");
    const dlRes = await fetch(t.url(`/api/toolbox/skin-pack/download/${dlIds[0]}?token=mock`));
    t.eq(dlRes.status, 200, "下载接口应返回 200");
    const dlBuf = Buffer.from(await dlRes.arrayBuffer());
    t.eq(dlBuf.subarray(0, 2).toString("ascii"), "PK", "下载内容应为 zip 文件");

    // 修改名称后结果作废，回到生成皮肤包
    await page.fill("#sp-name", "新版皮肤包");
    await t.until(() => page.locator(".tb-pathf").isVisible(), "修改配置后底条应回到保存路径栏");
    t.ok((await page.locator(".tb-nav .wbtn-next").textContent() || "").includes("生成皮肤包"), "右下主键应切回生成皮肤包");
  },

  "按顺序模式 2×9 槽位选择器、从服务器读取玩家并同步版本、远程访问禁用本机目录": async t => {
    const page = await t.open("#/toolbox/skin");
    await t.until(async () => (await page.locator(".tb-aside").textContent() || "").includes("18 个默认槽位"), "初始预览完成");

    // 1. 从服务器读取「机械动力整合包」（Forge 1.20.1）
    await page.click('.tb-tbtn:has-text("从服务器读取")');
    await t.until(() => page.locator('#menus .tb-pop .tb-prow:has-text("机械动力整合包")').isVisible(), "服务器列表弹出应列出机械动力整合包");
    await page.click('#menus .tb-pop .tb-prow:has-text("机械动力整合包")');
    await t.until(async () => (await page.locator("#sp-mc").inputValue()) === "1.20.1", "读取后游戏版本应同步为 1.20.1");
    await t.until(async () => (await page.locator(".tb-fnote").textContent() || "").includes("已同步为「机械动力整合包」的版本"), "版本下方应提示同步来源");
    await t.until(async () => (await page.locator(".tb-srow").count()) >= 2, "应填入服务器白名单与管理员玩家");

    // 2. 切到「按顺序」模式并弹出 2×9 槽位格子指定 Steve
    await page.click('.k-seg-opt[data-value="sequential"]');
    await t.until(() => page.locator(".tb-srow").first().locator(".tb-slot.is-pick").isVisible(), "按顺序模式右侧应为可点击槽位选择按钮");
    await page.locator(".tb-srow").first().locator(".tb-slot.is-pick").click();
    await t.until(() => page.locator('#menus .tb-pop .tb-sgrid .tb-sc:has-text("Steve")').last().isVisible(), "应弹出 2×9 槽位选择网格");
    await page.locator('#menus .tb-pop .tb-sgrid .tb-sc:has-text("Steve")').last().click();
    await t.until(async () => (await page.locator(".tb-srow").first().locator(".tb-slot.is-pick").textContent() || "").includes("Steve"), "选中后该行槽位应更新为 Steve");

    // 3. 远程访问（local: false）时「同时保存至本机文件夹」置灰不可选
    await t.state({ local: false });
    const page2 = await t.open("#/toolbox/skin");
    await t.until(() => page2.locator(".tb-pathf.is-off").isVisible(), "远程访问时本机文件夹框应置灰（is-off）");
  },

  "导出整合包（自选模组 3 步）：草稿差量自动保存、模组与本地 jar 挑选、预览生成与下载": async t => {
    const page = await t.open("#/toolbox/mrpack");
    await t.until(() => page.locator(".tb-mp1").isVisible(), "应渲染第 1 步面板");
    const overflow = await page.evaluate(() => document.documentElement.scrollHeight > window.innerHeight);
    t.ok(!overflow, "1280×800 下导出整合包第 1 步不应出现页面竖向滚动条");

    // 1. 修改名称、版本预设与加载器 -> 触发带 X-Draft-Client / X-Draft-Seq 的差量自动保存
    await page.fill("#mp-name", "周末联机整合包");
    await page.click('.tb-chip[data-mc="1.21.4"]');
    await page.click('.k-seg-opt[data-value="neoforge"]');
    await t.until(() => t.mock.state.toolbox.draft.name === "周末联机整合包"
      && t.mock.state.toolbox.draft.core === "neoforge"
      && t.mock.state.toolbox.draft.mc === "1.21.4", "草稿修改应自动持久化到仿真后端");
    t.eq(Object.keys(t.mock.state.toolbox.draftSeq).length, 1, "草稿自动保存应携带 X-Draft-Client 与递增 X-Draft-Seq");

    // 非法游戏版本拦停下一步
    await page.fill("#mp-mc", "bad-ver");
    await t.until(() => page.locator("#mp-mcnote.is-bad").isVisible(), "非法游戏版本应标红提示");
    t.eq(await page.locator(".tb-nav .wbtn-next").getAttribute("aria-disabled"), "true", "版本非法时下一步应被 hold");
    await page.click('.tb-chip[data-mc="1.21.4"]');
    await t.until(async () => (await page.locator(".tb-nav .wbtn-next").getAttribute("aria-disabled")) === null, "恢复合法版本后下一步应解锁");

    // 2. 进入第 2 步：复用 parts/mod-cart.js（mode: "toolbox"）
    await page.click(".tb-nav .wbtn-next");
    await t.until(() => page.locator(".tb-addon").isVisible(), "应进入第 2 步选择整合包模组");
    t.eq((await page.locator("h1.tb-q").textContent() || "").trim(), "选择整合包模组", "第 2 步标题应为选择整合包模组");

    // 工具箱模式下应列出仅客户端模组 Sodium 并标「仅客户端」
    await t.until(() => page.locator('.mc-card[data-pid="sodium"]').isVisible(), "应加载仅客户端模组 Sodium");
    t.ok((await page.locator('.mc-card[data-pid="sodium"] .mc-meta').textContent() || "").includes("仅客户端"), "Sodium 应标「仅客户端」");

    // 清单为空时下一步被 hold，点击后显示提示
    t.eq(await page.locator(".tb-nav .wbtn-next").getAttribute("aria-disabled"), "true", "清单为空时下一步应被 hold");
    await page.locator(".tb-nav .wbtn-next").click({ force: true });
    await t.until(async () => (await page.locator("#mp-cmsg").textContent() || "").includes("请至少选择一个模组"), "点 hold 下一步应提示请至少选择一个模组");

    // 选 JEI（带自动前置 architectury）并测试「自动添加必装前置」开关
    await page.click('.mc-card[data-pid="jei"]');
    await t.until(() => page.locator('.mc-crow[data-rk="mr:jei"]').isVisible(), "JEI 应加入待装清单");
    await t.until(() => page.locator('.mc-crow[data-rk="dep:architectury"]').isVisible(), "JEI 的必装前置 Architectury 应自动列出");
    await page.click(".tb-cdeps .k-sw");
    await t.until(() => page.locator(".tb-addon.is-no-deps").isVisible(), "关闭自动添加必装前置后应加上 is-no-deps");
    t.ok(await page.locator('.mc-crow[data-rk="dep:architectury"]').isHidden(), "关闭开关后自动前置行应隐藏");
    await page.click(".tb-cdeps .k-sw");
    await t.until(() => page.locator('.mc-crow[data-rk="dep:architectury"]').isVisible(), "重新开启后前置行应恢复可见");

    // 上传本地 .jar 到 overrides/mods
    await page.locator('.mc-cart input[type="file"]').setInputFiles({
      name: "custom-addon.jar",
      mimeType: "application/java-archive",
      buffer: Buffer.from("PK\x03\x04mock-jar-bytes"),
    });
    await t.until(() => page.locator('.mc-crow:has-text("custom-addon.jar")').isVisible(), "本地 jar 应加入待装清单");
    await t.until(async () => (await page.locator(".tb-nav .wbtn-next").getAttribute("aria-disabled")) === null, "加入模组后下一步应解锁");

    // 3. 进入第 3 步：确认导出清单、自动预演、生成整合包、SHA-1 与下载
    await page.click(".tb-nav .wbtn-next");
    await t.until(() => page.locator(".tb-mp3").isVisible(), "应进入第 3 步确认导出清单");
    t.eq((await page.locator("h1.tb-q").textContent() || "").trim(), "确认导出清单", "第 3 步标题应为确认导出清单");
    await t.until(() => page.locator('#mp-flist .tb-frow:not(.is-skel):has-text("JEI")').isVisible(), "在线下载栏应列出 JEI");
    t.ok(await page.locator('#mp-flist .tb-env.is-co:has-text("仅客户端")').isVisible(), "JEI 应高亮标注「仅客户端」");
    await t.until(() => page.locator('#mp-olist .tb-frow:not(.is-skel):has-text("custom-addon.jar")').isVisible(), "overrides 栏应列出本地 custom-addon.jar");

    await page.click(".tb-nav .wbtn-next");
    await t.until(() => page.locator(".tb-res").isVisible(), "生成成功后底条应展示结果与 SHA-1");
    const sha = (await page.locator(".tb-res-hv").textContent() || "").trim();
    t.eq(sha.length, 40, ".mrpack SHA-1 应为 40 位十六进制");
    t.ok((await page.locator(".tb-nav .wbtn-next").textContent() || "").includes("下载整合包"), "主按钮应切换为下载整合包");

    const dlIds = Object.keys(t.mock.state.toolbox.downloads || {});
    t.eq(dlIds.length, 1, "仿真后端应生成 1 份可下载的 .mrpack");
    const dlRes = await fetch(t.url(`/api/toolbox/mrpack/download/${dlIds[0]}?token=mock`));
    t.eq(dlRes.status, 200, "下载接口应返回 200");
    const dlBuf = Buffer.from(await dlRes.arrayBuffer());
    t.eq(dlBuf.subarray(0, 2).toString("ascii"), "PK", "下载的 .mrpack 应为有效 zip 头");
  },

  "导出整合包（已有服务器 2 步、混合端提示、草稿读取失败重试与边界态）": async t => {
    await t.state({});
    // 往仿真后端追加一台 Mohist 混合端与一台 other 核心（验证 other 被过滤，Mohist 提示按 Forge 导出）
    t.mock.state.instances.push(
      { name: "混合服测试", core: "mohist", kind: "hybrid", mc: "1.20.1", build: "792", javaMajor: 17, xmxMb: 4096, xmsMb: 0, port: 25568, status: "stopped", motd: "", dir: "D:\\MineDeck\\servers\\mohist-test", createdAt: "2026-11-01T10:00:00+08:00", consoleEncoding: "auto", onlineCount: 0, uptimeSec: 0, maxPlayers: 20, extraJvm: [] },
      { name: "其他核心服", core: "other", kind: "game", mc: "1.20.1", build: "", javaMajor: 17, xmxMb: 2048, xmsMb: 0, port: 25569, status: "stopped", motd: "", dir: "D:\\MineDeck\\servers\\other-test", createdAt: "2026-11-01T10:00:00+08:00", consoleEncoding: "auto", onlineCount: 0, uptimeSec: 0, maxPlayers: 20, extraJvm: [] },
    );

    const page = await t.open("#/toolbox/mrpack");
    await t.until(() => page.locator(".tb-mp1").isVisible(), "应渲染第 1 步面板");

    // 切换到「从已有服务器导出」（2 步流程）
    await page.click('.k-seg-opt[data-value="instance"]');
    await t.until(() => page.locator('#mp-srv .tb-srow-srv[data-srv="机械动力整合包"]').isVisible(), "应列出模组服「机械动力整合包」");
    t.eq(await page.locator('#mp-srv .tb-srow-srv[data-srv="其他核心服"]').count(), 0, "other 核心不得出现在可导出模组服列表中");
    t.eq(await page.locator("#mp-name").inputValue(), "机械动力整合包", "未手改名称时应自动随选中服务器同步");

    // 选中 Mohist 混合服 -> 显示「按 Forge 导出，不含插件」
    await page.click('#mp-srv .tb-srow-srv[data-srv="混合服测试"]');
    await t.until(async () => (await page.locator("#mp-cnote").textContent() || "").includes("按 Forge 导出，不含插件"), "Mohist 混合端应提示按 Forge 导出、不含插件");

    // 切回「机械动力整合包」并打开「一并打包 config/」
    await page.click('#mp-srv .tb-srow-srv[data-srv="机械动力整合包"]');
    await page.click("#mp-det .k-sw");

    // 点下一步 -> 直接进入确认导出清单（2 步跳过选模组）
    await page.click(".tb-nav .wbtn-next");
    await t.until(() => page.locator(".tb-mp3").isVisible(), "实例模式点下一步应直接进入确认导出清单");
    await t.until(() => page.locator('#mp-olist .tb-frow:not(.is-skel):has-text("create-common.toml")').isVisible(), "开启打包 config/ 后 overrides 应列出 create-common.toml");
    await page.click(".tb-nav .wbtn-next");
    await t.until(() => page.locator(".tb-res").isVisible(), "实例模式应正常生成 .mrpack 结果条");

    // 远程访问（local: false）：保存至本机文件夹框应置灰
    await t.state({ local: false });
    const pageRemote = await t.open("#/toolbox/mrpack");
    await t.until(() => pageRemote.locator(".tb-mp1").isVisible(), "远程访问打开第 1 步");
    await pageRemote.click('.k-seg-opt[data-value="instance"]');
    await pageRemote.click(".tb-nav .wbtn-next");
    await t.until(() => pageRemote.locator(".tb-mp3 .tb-pathf.is-off").isVisible(), "远程访问时整合包本机保存目录框应置灰");

    // 草稿读不出（GET /draft 返回 500）-> 显示提醒条且可点击重新读取恢复
    t.allowErrors = true;
    await t.state({ local: true, stage6: { draftFail: "草稿文件被占用" }, toolbox: { draft: { name: "恢复的草稿包", versionId: "2.1.0" } } });
    const pageErr = await t.open("#/toolbox/mrpack");
    await t.until(() => pageErr.locator(".tb-dnote").isVisible(), "草稿读取失败应显示不可自动保存提醒条");
    await t.state({ stage6: { draftFail: "" } });
    await pageErr.click('[data-act="retry-draft"]');
    await t.until(() => pageErr.locator(".tb-dnote").isHidden(), "重新读取成功后提醒条应消失");
    t.eq(await pageErr.locator("#mp-name").inputValue(), "恢复的草稿包", "重新读取成功后应恢复已保存草稿名称");
    t.ok(t.errors.every(e => e.includes("500")), "不应出现 500 以外的页面报错：" + t.errors.join("; "));

    // 没有任何模组服（empty: true）-> 「从已有服务器导出」置灰并 hold
    await t.state({ empty: true });
    const pageEmpty = await t.open("#/toolbox/mrpack");
    await t.until(() => pageEmpty.locator(".tb-mp1").isVisible(), "空服务器列表应正常打开第 1 步");
    t.eq(await pageEmpty.locator('.k-seg-opt[data-value="instance"]').getAttribute("aria-disabled"), "true", "无模组服时「从已有服务器导出」应被 hold 禁用");
  },
};
