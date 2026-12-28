// 新界面工具箱测试（阶段 6：#/toolbox、#/toolbox/skin、#/toolbox/mrpack 及旧地址兼容；#/toolbox/serverpack 整合包转服务端包）。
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

// 整合包转服务端包：去首页（等它真的换下了这一页）再回来，这一页是重新挂上的
async function spLeaveAndBack(t, page) {
  await page.evaluate(() => { location.hash = "#/"; });
  await page.waitForSelector(".hm-hd");
  await t.until(async () => (await page.locator(".tb-sphost").count()) === 0, "转换页应已换下");
  await page.evaluate(() => { location.hash = "#/toolbox/serverpack"; });
}

module.exports = {
  "工具箱入口三卡、旧地址别名与点胶囊回入口": async t => {
    const page = await t.open("#/toolbox");
    await t.until(() => page.locator(".tb-card").count().then(n => n === 3), "工具箱首页应渲染 3 张工具卡");
    t.eq(await page.locator(".tb-nav").count(), 0, "入口页不应出现上一步/下一步浮钮");
    t.ok(await page.locator('#dock [data-dock="toolbox"].on').isVisible(), "底部胶囊工具箱项应高亮");

    // 1. 整合包旧地址别名 #/toolbox/mrpack-export -> #/toolbox/mrpack 第 1 步
    await page.evaluate(() => { location.hash = "#/toolbox/mrpack-export"; });
    await t.until(async () => (await page.evaluate(() => location.hash)) === "#/toolbox/mrpack", "旧整合包地址应跳转到 #/toolbox/mrpack");
    await t.until(() => page.locator(".tb-mp1").isVisible(), "应渲染整合包第 1 步配置面板");
    t.eq((await page.locator("h1.tb-q").textContent() || "").trim(), "配置整合包信息", "第 1 步标题应为配置整合包信息");
    await page.click(".tb-nav .wbtn-back");
    await t.until(() => page.locator(".tb-card").count().then(n => n === 3), "点上一步应返回工具箱入口");

    // 2. 皮肤包旧地址别名 #/toolbox/skin-pack -> #/toolbox/skin，保留底部胶囊
    await page.evaluate(() => { location.hash = "#/toolbox/skin-pack"; });
    await t.until(async () => (await page.evaluate(() => location.hash)) === "#/toolbox/skin", "旧皮肤包地址应跳转到 #/toolbox/skin");
    await t.until(() => page.locator(".tb-skp").isVisible(), "应渲染离线皮肤包面板");
    t.ok(await page.locator("#dock:not(.dock-sunk)").isVisible(), "工具页应保留底部导航胶囊不下沉");
    t.ok(await page.locator(".tb-nav .wbtn-back").isVisible(), "左下应有上一步浮钮");
    t.ok(await page.locator(".tb-nav .wbtn-next").isVisible(), "右下应有生成皮肤包浮钮");

    // 3. 点击底部胶囊选中的「工具箱」回到入口页
    await page.click('#dock [data-dock="toolbox"]');
    await t.until(() => page.locator(".tb-card").count().then(n => n === 3), "点底部胶囊工具箱应回到入口页");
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

    // 换到 1.21.1
    await page.click('.tb-chip[data-mc="1.21.1"]');
    await t.until(async () => (await page.locator(".tb-aside").textContent() || "").includes("18 个默认槽位"), "换到 1.21.1 应恢复 18 槽");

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

  "皮肤包、导出整合包空闲时的底条：保存框靠左，报错贴着底条右边（草图 .ostrip 的空位是撑开的）": async t => {
    const at = page => page.evaluate(() => {
      const strip = document.querySelector(".tb-strip"), s = strip.getBoundingClientRect(), cs = getComputedStyle(strip);
      const box = strip.querySelector(".tb-pathf").getBoundingClientRect(), msg = strip.querySelector(".tb-msg").getBoundingClientRect();
      return { left: Math.round(box.left - s.left - parseFloat(cs.paddingLeft)), right: Math.round(s.right - parseFloat(cs.paddingRight) - msg.right), apart: msg.left - box.right > 100 };
    });
    const want = { left: 0, right: 0, apart: true };

    let page = await t.open("#/toolbox/skin");
    await page.locator('.tb-page input[type="file"][multiple]').setInputFiles([{ name: "hd128.png", mimeType: "image/png", buffer: PNG_128X128 }]);
    await t.until(() => page.locator(".tb-srow .tb-sth.is-bad").isVisible(), "尺寸不符的皮肤应标红");
    await page.locator(".tb-nav .wbtn-next").click({ force: true });
    await t.until(async () => ((await page.locator(".tb-msg").textContent()) || "").includes("PNG 文件无效"), "底条说明原因");
    t.eq(await at(page), want, "皮肤包的底条");

    await t.state({ inst: { name: "机械动力整合包", mods: [] } }); // 一个模组都没有：没有可打包的文件
    page = await t.open("#/toolbox/mrpack");
    await t.until(() => page.locator(".tb-mp1").isVisible(), "第 1 步");
    await page.click('.k-seg-opt[data-value="instance"]');
    await page.click('#mp-srv .tb-srow-srv[data-srv="机械动力整合包"]');
    await page.click(".tb-nav .wbtn-next");
    await t.until(() => page.locator('.tb-mp3 .tb-rnone:has-text("无在线下载项")').isVisible(), "确认清单那一步");
    await page.locator(".tb-nav .wbtn-next").click({ force: true });
    await t.until(async () => ((await page.locator(".tb-msg").textContent()) || "").includes("没有可打包的文件"), "底条说明原因");
    t.eq(await at(page), want, "导出整合包的底条");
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
    const dlRes = await fetch(t.url(`/api/toolbox/skin-pack/download/${dlIds[0]}`), { headers: { "X-Token": "mock" } });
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

  "快捷版本：两页各是哪几个，每一个都认得；打开时的版本不跟着快捷项换": async t => {
    const chips = page => page.$$eval(".tb-chip", els => els.map(e => e.dataset.mc));
    const on = page => page.$$eval(".tb-chip.is-on", els => els.map(e => e.dataset.mc));

    // 皮肤包：打开时仍是 1.21.4（写进包里的 pack_format 由它定），快捷项里没有它，所以一开始哪颗都不亮
    const skin = await t.open("#/toolbox/skin");
    const aside = () => skin.locator(".tb-aside");
    await t.until(async () => (await aside().textContent() || "").includes("个默认槽位"), "打开时已按默认版本预演");
    t.eq(await chips(skin), ["26.2", "1.21.1", "1.20.1", "1.12.2"], "皮肤包的快捷版本");
    t.eq([await skin.inputValue("#sp-mc"), await on(skin)], ["1.21.4", []], "打开时的版本和亮着的快捷项");
    t.ok((await aside().getAttribute("data-tip")).includes("pack_format 46"), "默认按 1.21.4 的资源包格式");
    for (const [mc, fmt, slots] of [["26.2", 88, 18], ["1.21.1", 34, 18], ["1.20.1", 15, 18], ["1.12.2", 3, 2]]) {
      await skin.click(`.tb-chip[data-mc="${mc}"]`);
      await t.until(async () => new RegExp(`pack_format ${fmt}(?!\\d)`).test(await aside().getAttribute("data-tip") || ""), `${mc} 的资源包格式应为 ${fmt}`);
      t.eq([await aside().textContent(), await on(skin), await skin.locator(".tb-fnote.is-bad").count()], [`${slots} 个默认槽位`, [mc], 0], `${mc} 认得`);
    }

    // 导出整合包：没存过草稿时的版本是后端给的 1.20.1，快捷项按项目数从多到少
    const pack = await t.open("#/toolbox/mrpack");
    await pack.waitForSelector("#mp-chips .tb-chip");
    t.eq(await chips(pack), ["1.21.1", "1.20.1", "1.21.11", "26.2"], "导出整合包的快捷版本");
    t.eq([await pack.inputValue("#mp-mc"), await on(pack)], ["1.20.1", ["1.20.1"]], "默认版本和亮着的快捷项");
    for (const mc of await chips(pack)) {
      await pack.click(`.tb-chip[data-mc="${mc}"]`);
      t.eq([await pack.inputValue("#mp-mc"), await on(pack), await pack.textContent("#mp-mcnote"), await pack.getAttribute(".tb-nav .wbtn-next", "aria-disabled")],
        [mc, [mc], "", null], `${mc} 认得、能往下走`);
    }
  },

  "导出整合包（自选模组 3 步）：草稿差量自动保存、模组与本地 jar 挑选、预览生成与下载": async t => {
    const page = await t.open("#/toolbox/mrpack");
    await t.until(() => page.locator(".tb-mp1").isVisible(), "应渲染第 1 步面板");
    const overflow = await page.evaluate(() => document.documentElement.scrollHeight > window.innerHeight);
    t.ok(!overflow, "1280×800 下导出整合包第 1 步不应出现页面竖向滚动条");

    // 1. 修改名称、版本预设与加载器 -> 触发带 X-Draft-Client / X-Draft-Seq 的差量自动保存
    await page.fill("#mp-name", "周末联机整合包");
    await page.click('.tb-chip[data-mc="1.21.1"]');
    await page.click('.k-seg-opt[data-value="neoforge"]');
    await t.until(() => t.mock.state.toolbox.draft.name === "周末联机整合包"
      && t.mock.state.toolbox.draft.core === "neoforge"
      && t.mock.state.toolbox.draft.mc === "1.21.1", "草稿修改应自动持久化到仿真后端");
    t.eq(Object.keys(t.mock.state.toolbox.draftSeq).length, 1, "草稿自动保存应携带 X-Draft-Client 与递增 X-Draft-Seq");

    // 非法游戏版本拦停下一步
    await page.fill("#mp-mc", "bad-ver");
    await t.until(() => page.locator("#mp-mcnote.is-bad").isVisible(), "非法游戏版本应标红提示");
    t.eq(await page.locator(".tb-nav .wbtn-next").getAttribute("aria-disabled"), "true", "版本非法时下一步应被 hold");
    await page.click('.tb-chip[data-mc="1.21.1"]');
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
    const dlRes = await fetch(t.url(`/api/toolbox/mrpack/download/${dlIds[0]}`), { headers: { "X-Token": "mock" } });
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

  "整合包转服务端包：上传分析、三栏改分类、EULA 拦开服验证、验证通过、生成后直接导入": async t => {
    const page = await t.open("#/toolbox");
    await t.until(() => page.locator('.tb-card[data-tool="serverpack"]').isVisible(), "首页应有整合包转服务端包的卡片");
    await page.click('.tb-card[data-tool="serverpack"]');
    await t.until(() => page.locator(".tb-sp1").isVisible(), "应进入第 1 步选择整合包");
    t.eq((await page.locator("h1.tb-q").textContent() || "").trim(), "选择要转换的整合包", "第 1 步标题");
    t.eq(await page.locator(".tb-nav .wbtn-next").getAttribute("aria-disabled"), "true", "还没选整合包时下一步应 hold");

    await page.locator('.tb-sp1 input[type="file"]').setInputFiles({ name: "测试包.mrpack", mimeType: "application/zip", buffer: Buffer.from("PK\x05\x06" + "\x00".repeat(18)) });
    await t.until(() => page.locator(".tb-spprog").isVisible(), "上传后应显示分析进度");
    await t.until(() => page.locator(".tb-sp2").isVisible(), "分析完成后应自动进入第 2 步", 15000);
    t.eq(await page.locator('[data-group="client"] .tb-sprow').count(), 3, "只给客户端的那栏应有 3 个");
    t.eq(await page.locator('[data-group="unsure"] .tb-sprow').count(), 2, "拿不准的那栏应有 2 个");
    t.ok(await page.locator('.tb-sprow[data-file="oculus-1.20.1-1.7.0.jar"].is-off').isVisible(), "客户端模组默认禁用");
    t.ok((await page.locator(".tb-spwarn").textContent() || "").includes("2 个文件未能下载"), "没下载到的文件应在底条提醒");

    // 下载地址不在内置名单里的站点：信任并重新下载，回到第 2 步时只剩作者不许下载的那个
    await page.click("#sp-trust");
    await t.until(() => page.locator(".tb-sp1 .tb-spprog").isVisible(), "信任以后应重新分析");
    t.eq(JSON.stringify(t.mock.state.toolbox.spLastTrust), JSON.stringify(["mediafilez.forgecdn.net"]), "应只信任没下载的文件所在的站点");
    await t.until(() => page.locator(".tb-sp2").isVisible(), "重新分析完应回到第 2 步", 15000);
    t.ok((await page.locator(".tb-spwarn").textContent() || "").includes("1 个文件未能下载"), "信任以后只剩 1 个没下载");
    t.eq(await page.locator("#sp-trust").count(), 0, "没有待信任的站点时不再显示信任按钮");

    // 把 JEI 改成禁用：这一行划掉、出现「已改」
    await page.click('.tb-sprow[data-file="jei-1.20.1-15.3.0.jar"] .k-sw');
    await t.until(() => page.locator('.tb-sprow[data-file="jei-1.20.1-15.3.0.jar"].is-off').isVisible(), "关掉开关后这一行应标禁用");
    t.ok(await page.locator('.tb-sprow[data-file="jei-1.20.1-15.3.0.jar"] .tb-ftag').isVisible(), "改过的行应标「已改」");

    await page.click(".tb-nav .wbtn-next");
    await t.until(() => page.locator(".tb-sp3").isVisible(), "应进入第 3 步开服验证");
    t.eq(await page.locator(".tb-nav .wbtn-next").getAttribute("aria-disabled"), "true", "没同意 EULA 时开始验证应 hold");
    await page.locator(".tb-nav .wbtn-next").click({ force: true });
    await t.until(() => page.locator("#sp-eula.is-bad").isVisible(), "点 hold 的开始验证应把 EULA 那一行标红");
    t.eq(t.mock.state.toolbox.spLastVerify, undefined, "没同意 EULA 时不应发出验证请求");

    await page.click("#sp-eula .k-sw");
    await t.until(async () => (await page.locator(".tb-nav .wbtn-next").getAttribute("aria-disabled")) === null, "同意 EULA 后开始验证应解锁");
    await page.click(".tb-nav .wbtn-next");
    await t.until(() => page.locator(".tb-sp3 .tb-spprog").isVisible(), "验证中应显示进度");
    await t.until(() => page.locator(".tb-spres.is-ok").isVisible(), "验证通过后应显示结果", 15000);
    const lv = t.mock.state.toolbox.spLastVerify;
    t.ok(lv.eula === true && lv.choices["jei-1.20.1-15.3.0.jar"] === true && lv.xmxMb === 4096, "验证请求应带同意、改过的处置和内存");
    t.ok((await page.locator(".tb-sp3 .tb-env").textContent() || "").includes("不影响启动"), "mixin 跳过引起的提示应单独列出");

    await page.click(".tb-nav .wbtn-next");
    await t.until(() => page.locator(".tb-sp4").isVisible(), "应进入第 4 步生成");
    await page.click(".tb-nav .wbtn-next");
    await t.until(async () => (await page.locator(".tb-sp4 .tb-res-fn").textContent() || "").includes("服务端.zip"), "生成后底条应显示文件名", 15000);
    t.ok((await page.locator(".tb-nav .wbtn-next").textContent() || "").includes("下载服务端包"), "生成后主键应变成下载");

    await page.click('.tb-sp4 .tb-spdrop:has-text("直接导入为服务器")');
    await t.until(async () => (await page.evaluate(() => location.hash)) === "#/import/modpack", "直接导入应进入导入页");
    await t.until(async () => (await page.locator("#imp-q").textContent() || "") === "配置服务器参数", "导入页应接住扫描结果、停在配置服务器参数");
    await t.until(async () => (await page.evaluate(() => {
      const st = document.querySelector("#imp-stage");
      return (st ? st.textContent : "") + [...document.querySelectorAll("#imp-stage input")].map(i => i.value).join(" ");
    })).includes("测试包-1.0-服务端"), async () => "导入页应带上服务端包的名字：" + (await page.locator("#imp-stage").innerHTML()).slice(0, 600));
    t.eq(t.mock.state.toolbox.spLastImport, Object.keys(t.mock.state.toolbox.sp.sessions)[0], "应经工具箱的导入接口复制产物");
  },

  "整合包转服务端包：仿真后端和真后端对齐（planKey、分析中的视图、存进文件夹不覆盖、信任站点做完才记全局）": async t => {
    await t.state({ stage5: { trustedHosts: [] }, toolbox: { spTrustFail: "连接被重置" } });
    const call = async (p, method = "GET", body) => {
      const r = await fetch(t.url(p), { method, headers: { "X-Token": "mock" }, body: body === undefined ? undefined : body instanceof FormData ? body : JSON.stringify(body) });
      return { status: r.status, body: await r.json() };
    };
    const until = async taskId => {
      let sn;
      await t.until(async () => (sn = (await call(`/api/tasks/${taskId}`)).body.data).ended, "仿真任务应结束", 5000);
      return sn;
    };
    const fd = new FormData();
    fd.append("file", new Blob([Buffer.from("PK")]), "对齐包.mrpack");
    const up = (await call("/api/toolbox/serverpack/upload", "POST", fd)).body.data;
    const sp = `/api/toolbox/serverpack/${up.session}`;
    const busyView = (await call(sp)).body.data;
    t.eq([busyView.stageBytes, busyView.verifyNeed, busyView.cacheFree, busyView.defaultKey], [0, 0, -1, ""], "分析中的会话不给产物大小和磁盘（同真后端）");
    await until(up.taskId);
    const v = (await call(sp)).body.data;
    t.ok(/^[0-9a-f]{16}$/.test(v.defaultKey) && v.verifyNeed > v.stageBytes, "分析完给 16 位的 defaultKey 和验证要留的空间");

    const b = (await call(`${sp}/build`, "POST", {})).body.data;
    await until(b.taskId);
    t.eq((await call(sp)).body.data.build.planKey, v.defaultKey, "默认处置下生成记录的 planKey 应等于 defaultKey");
    const vf = (await call(`${sp}/verify`, "POST", { eula: true, choices: { "jei-1.20.1-15.3.0.jar": true } })).body.data;
    t.eq((await call(sp)).body.data.verify, undefined, "新一次验证开始时上一次的结果作废");
    await until(vf.taskId);
    t.ok((await call(sp)).body.data.verify.planKey !== v.defaultKey, "改了处置，planKey 跟着变");

    t.eq((await call(`${sp}/save`, "POST", { destDir: "相对路径" })).status, 400, "保存文件夹不是完整路径应 400");
    t.eq((await call(`${sp}/save`, "POST", { destDir: "E:\\out" })).status, 200, "第一次存进去");
    t.eq((await call(`${sp}/save`, "POST", { destDir: "E:\\out\\" })).status, 409, "同名的不覆盖，应 409");

    const tr = (await call(`${sp}/trust`, "POST", { hosts: ["mediafilez.forgecdn.net"] })).body.data;
    t.eq(t.mock.state.stage5.trustedHosts.length, 0, "点了信任、还没做完时不该记进全局的信任站点");
    const sn = await until(tr.taskId);
    t.ok(sn.error.includes("上一次的分析结果原样保留"), "重新分析出错时任务应说退回上一次的结果：" + sn.error);
    const back = (await call(sp)).body.data;
    t.ok(back.state === "ready" && back.build && back.pendingHosts.length === 1 && t.mock.state.stage5.trustedHosts.length === 0, "出错时退回上一次的结果、不记全局");
    await t.state({ toolbox: { spTrustFail: "" } });
    await until((await call(`${sp}/trust`, "POST", { hosts: ["mediafilez.forgecdn.net"] })).body.data.taskId);
    const done = (await call(sp)).body.data;
    t.ok(!done.build && done.pendingHosts.length === 0 && t.mock.state.stage5.trustedHosts.some(x => x.host === "mediafilez.forgecdn.net"), "做完以后换成新结果、生成作废、站点记进全局");
  },

  "整合包转服务端包：报错只说一句结论、原文进「复制报错信息」，分析中来源按钮真的不可用": async t => {
    t.allowErrors = true; // 上传被拒是 400
    await t.state({ toolbox: { spRejectUpload: "无法打开整合包：C:\\Users\\me\\Downloads\\pack.zip: zip: not a valid zip file" } });
    const page = await t.open("#/toolbox/serverpack");
    await t.until(() => page.locator(".tb-sp1").isVisible(), "应进入第 1 步");
    await page.locator('.tb-sp1 input[type="file"]').setInputFiles({ name: "pack.zip", mimeType: "application/zip", buffer: Buffer.from("PK") });
    const row = page.locator(".tb-sp1 .tb-wrow.is-err");
    await t.until(() => row.isVisible(), "被拒时第 1 步应写出报错");
    const said = (await row.textContent()) || "";
    t.ok(said.includes("识别整合包失败") && !said.includes("C:\\") && !said.includes("zip:"), "页面上只写一句中文结论，不铺原始报错：" + said);
    t.eq(await row.getAttribute("data-tip"), null, "原始报错也不放进悬停");
    t.ok(await row.locator('[aria-label="复制报错信息"]').isVisible(), "原文收进「复制报错信息」");

    await t.state({ toolbox: { spRejectUpload: "" } });
    await page.locator('.tb-sp1 input[type="file"]').setInputFiles({ name: "pack.zip", mimeType: "application/zip", buffer: Buffer.from("PK") });
    await t.until(() => page.locator(".tb-sp1 .tb-spprog").isVisible(), "上传后应显示分析进度");
    const drops = page.locator(".tb-sp1 .tb-spdrop");
    t.ok(await drops.nth(0).isDisabled() && await drops.nth(1).isDisabled(), "分析中上传框和选文件夹按钮应真的不可用（Tab 不到）");
    await drops.nth(0).dispatchEvent("dragover");
    t.eq(await page.locator(".tb-sp1 .tb-spdrop.is-drag").count(), 0, "分析中拖文件进来不该亮");
    await t.until(() => page.locator(".tb-sp2").isVisible(), "分析完进第 2 步", 15000);
  },

  "整合包转服务端包：连着转第二个包时 EULA 和「已保存」不留着；新来源被拒时上一次的转换还在": async t => {
    t.allowErrors = true; // 被拒的上传是 400
    const page = await t.open("#/toolbox/serverpack");
    const upload = name => page.locator('.tb-sp1 input[type="file"]').setInputFiles({ name, mimeType: "application/zip", buffer: Buffer.from("PK") });
    const next = () => page.click(".tb-nav .wbtn-next");
    await t.until(() => page.locator(".tb-sp1").isVisible(), "应进入第 1 步");
    await upload("第一个.mrpack");
    await t.until(() => page.locator(".tb-sp2").isVisible(), "分析完进第 2 步", 15000);
    await next();
    await page.click("#sp-eula .k-sw");
    await next();
    await t.until(() => page.locator(".tb-spres.is-ok").isVisible(), "验证通过", 15000);
    await next();
    await next();
    await t.until(() => page.locator(".tb-sp4 .tb-res-fn").isVisible(), "生成后显示结果", 15000);
    await page.click('.tb-sp4 .tb-spdrop:has-text("存入本机文件夹")');
    await t.until(() => page.locator('.tb-sp4 .tb-env:has-text("已保存")').isVisible(), "存好以后显示已保存");
    const first = Object.keys(t.mock.state.toolbox.sp.sessions)[0];
    for (let i = 0; i < 3; i++) await page.click(".tb-nav .wbtn-back");
    await t.until(() => page.locator(".tb-sp1").isVisible(), "退回第 1 步");

    await t.state({ toolbox: { spRejectUpload: "这已经是服务端包了，不用转换，可以直接在「导入整合包」里导入" } });
    await upload("服务端包.zip");
    await t.until(() => page.locator(".tb-sp1 .tb-wrow.is-err").isVisible(), "新来源被拒时应说原因");
    t.ok(!!t.mock.state.toolbox.sp.sessions[first], "新来源被拒时上一次的转换不该先被删掉");
    t.ok(await page.locator('.tb-sp1 .tb-rnone:has-text("已分析完成")').isVisible(), "上一次的整合包还在右边，可以接着用");

    await t.state({ toolbox: { spRejectUpload: "" } });
    await upload("第二个.mrpack");
    await t.until(() => page.locator(".tb-sp2").isVisible(), "第二个包分析完进第 2 步", 15000);
    await t.until(() => !t.mock.state.toolbox.sp.sessions[first], "新的建好以后才丢掉上一次的");
    await next();
    await t.until(() => page.locator(".tb-sp3").isVisible(), "进第 3 步");
    t.eq(await page.locator("#sp-eula .k-sw").getAttribute("aria-checked"), "false", "第二个包的「同意 Minecraft EULA」应默认关着");
    t.eq(await page.locator(".tb-nav .wbtn-next").getAttribute("aria-disabled"), "true", "没同意 EULA 时开始验证应 hold");
    await page.click('.tb-sp3 .tb-tbtn:has-text("跳过验证")');
    await t.until(() => page.locator(".tb-sp4").isVisible(), "跳到第 4 步");
    t.eq(await page.locator('.tb-sp4 .tb-env:has-text("已保存")').count(), 0, "不该留着上一个包的「已保存」");
  },

  "整合包转服务端包：改过选择、验证或生成时去别的页再回来（含任务页的「返回工具箱」、刷新），结果都还对得上": async t => {
    const page = await t.open("#/toolbox/serverpack");
    const next = () => page.click(".tb-nav .wbtn-next");
    const go = hash => page.evaluate(h => { location.hash = h; }, hash);
    const sess = () => Object.values(t.mock.state.toolbox.sp.sessions)[0];
    await t.until(() => page.locator(".tb-sp1").isVisible(), "应进入第 1 步");
    await page.locator('.tb-sp1 input[type="file"]').setInputFiles({ name: "回来.mrpack", mimeType: "application/zip", buffer: Buffer.from("PK") });
    await t.until(() => page.locator(".tb-sp2").isVisible(), "分析完进第 2 步", 15000);
    await page.click('.tb-sprow[data-file="jei-1.20.1-15.3.0.jar"] .k-sw');
    await page.click('.tb-spopts .k-sw-row:has-text("去除光影") .k-sw');
    await next();
    await page.click("#sp-eula .k-sw");
    await next();
    await t.until(() => page.locator(".tb-sp3 .tb-spprog").isVisible(), "验证中");

    // 验证还在跑时去首页再回来：任务没人查就不往前走，回来接着看，跑完的结果对得上刚才的选择
    await spLeaveAndBack(t, page);
    await t.until(() => page.locator(".tb-sp3").isVisible(), "回来应接着看第 3 步的验证");
    await t.until(() => page.locator(".tb-spres.is-ok").isVisible(), "验证跑完显示结果", 15000);
    t.eq(await page.locator('.tb-sp3 .tb-wrow:has-text("验证结果不再对应")').count(), 0, "回来以后验证结果应仍对应刚才的选择");
    t.ok(((await page.locator(".tb-nav .wbtn-next").textContent()) || "").includes("下一步"), "验证有效，主键应是下一步");

    // 生成任务先卡住（仿真后端的 spHold）：任务每被查一次走一步，页面查得快时「生成中」一闪而过，用例赶不上（12-20 起本机上稳定地挂）
    await t.state({ toolbox: { spHold: true } });
    await next();
    await next();
    await t.until(() => page.locator(".tb-sp4 .tb-spprog").isVisible(), "生成中");
    // 生成时去任务页，在那里跑完，点「返回工具箱」回来：包还在，存文件夹、直接导入都能点
    await go("#/task/" + sess().taskId);
    await t.state({ toolbox: { spHold: false } }); // 到了任务页再放开，让它在这里跑完
    await t.until(() => page.locator("#t-go").isVisible(), "任务页跑完应出「返回工具箱」", 15000);
    t.eq(((await page.textContent("#t-go")) || "").trim(), "返回工具箱", "任务页的主按钮");
    await page.click("#t-go");
    await t.until(() => page.locator(".tb-sp4 .tb-res-fn").isVisible(), "回来应停在第 4 步、包还在");
    t.eq(await page.locator('.tb-sp4 .tb-spdrop:has-text("存入本机文件夹")').getAttribute("aria-disabled"), null, "存入文件夹应能点");
    t.eq(await page.locator('.tb-sp4 .tb-spdrop:has-text("直接导入为服务器")').getAttribute("aria-disabled"), null, "直接导入应能点");
    t.ok(((await page.locator(".tb-spfact:has-text('开服验证')").textContent()) || "").includes("已通过"), "验证结果也还对应");

    await page.reload();
    await t.until(() => page.locator(".tb-sp4 .tb-res-fn").isVisible(), "刷新以后也停在第 4 步、包还在");
    await page.click(".tb-nav .wbtn-back");
    await page.click(".tb-nav .wbtn-back");
    await t.until(() => page.locator(".tb-sp2").isVisible(), "退回第 2 步");
    t.ok(await page.locator('.tb-sprow[data-file="jei-1.20.1-15.3.0.jar"].is-off').isVisible(), "改过的模组开关还原了");
    t.eq(await page.locator('.tb-spopts .k-sw-row:has-text("去除光影") .k-sw').getAttribute("aria-checked"), "false", "改过的净化选项还原了");
  },

  "整合包转服务端包：回来按记录还原以后再跑任务、中途又离开，回来不被更早记下的选择盖掉": async t => {
    const page = await t.open("#/toolbox/serverpack");
    const next = () => page.click(".tb-nav .wbtn-next");
    const back = () => page.click(".tb-nav .wbtn-back");
    await t.until(() => page.locator(".tb-sp1").isVisible(), "应进入第 1 步");
    await page.locator('.tb-sp1 input[type="file"]').setInputFiles({ name: "两回.mrpack", mimeType: "application/zip", buffer: Buffer.from("PK") });
    await t.until(() => page.locator(".tb-sp2").isVisible(), "分析完进第 2 步", 15000);
    await page.click('.tb-sprow[data-file="jei-1.20.1-15.3.0.jar"] .k-sw'); // 选择 A
    await next();
    await page.click('.tb-sp3 .tb-tbtn:has-text("跳过验证")');
    await next();
    await t.until(() => page.locator(".tb-sp4 .tb-res-fn").isVisible(), "按 A 生成", 15000);
    await back();
    await back();
    await t.until(() => page.locator(".tb-sp2").isVisible(), "退回第 2 步");
    await page.click('.tb-sprow[data-file="tooltipfix-1.1.1.jar"] .k-sw'); // 改成 B，没再跑任务

    await spLeaveAndBack(t, page);
    await t.until(() => page.locator(".tb-sp4 .tb-res-fn").isVisible(), "回来按生成记录还原成 A、停在第 4 步");
    await back();
    await t.until(() => page.locator(".tb-sp3").isVisible(), "到第 3 步");
    await page.click("#sp-eula .k-sw");
    await next();
    await t.until(() => page.locator(".tb-sp3 .tb-spprog").isVisible(), "按 A 验证中");
    await spLeaveAndBack(t, page);
    await t.until(() => page.locator(".tb-spres.is-ok").isVisible(), "回来接着看、验证跑完", 15000);
    t.eq(await page.locator('.tb-sp3 .tb-wrow:has-text("验证结果不再对应")').count(), 0, "验证跑的是 A，回来以后的选择也该是 A");
  },

  "整合包转服务端包：先按 A 生成、再改成 B 验证，离开再回来按新的那条（B 的验证）还原、停在第 3 步": async t => {
    const page = await t.open("#/toolbox/serverpack");
    const next = () => page.click(".tb-nav .wbtn-next");
    const back = () => page.click(".tb-nav .wbtn-back");
    const jei = '.tb-sprow[data-file="jei-1.20.1-15.3.0.jar"]';
    const tip = '.tb-sprow[data-file="tooltipfix-1.1.1.jar"]';
    await t.until(() => page.locator(".tb-sp1").isVisible(), "应进入第 1 步");
    await page.locator('.tb-sp1 input[type="file"]').setInputFiles({ name: "新旧.mrpack", mimeType: "application/zip", buffer: Buffer.from("PK") });
    await t.until(() => page.locator(".tb-sp2").isVisible(), "分析完进第 2 步", 15000);
    await page.click(`${jei} .k-sw`); // A
    await next();
    await page.click('.tb-sp3 .tb-tbtn:has-text("跳过验证")');
    await next();
    await t.until(() => page.locator(".tb-sp4 .tb-res-fn").isVisible(), "按 A 生成", 15000);
    await back();
    await back();
    await t.until(() => page.locator(".tb-sp2").isVisible(), "退回第 2 步");
    await page.click(`${tip} .k-sw`); // B = A 再加开 tooltipfix
    await next();
    await page.click("#sp-eula .k-sw");
    await next();
    await t.until(() => page.locator(".tb-spres.is-ok").isVisible(), "按 B 验证通过", 15000);

    await spLeaveAndBack(t, page);
    await t.until(() => page.locator(".tb-sp3 .tb-spres.is-ok").isVisible(), "回来按较新的验证记录还原、停在第 3 步");
    t.eq(await page.locator('.tb-sp3 .tb-wrow:has-text("验证结果不再对应")').count(), 0, "B 的验证有效");
    t.ok(((await page.locator(".tb-nav .wbtn-next").textContent()) || "").includes("下一步"), "验证有效，主键是下一步");
    await next();
    await t.until(() => page.locator(".tb-sp4").isVisible(), "到第 4 步");
    t.eq(await page.locator(".tb-sp4 .tb-res-fn").count(), 0, "A 的包对不上现在的选择，不当成已生成");
    t.ok(((await page.locator(".tb-nav .wbtn-next").textContent()) || "").includes("生成服务端包"), "主键回到生成服务端包");
    await back();
    await back();
    await t.until(() => page.locator(".tb-sp2").isVisible(), "退回第 2 步");
    t.ok(await page.locator(`${jei}.is-off`).isVisible(), "还原的是 B：JEI 关着");
    t.ok(!(await page.locator(`${tip}.is-off`).count()) && await page.locator(`${tip} .tb-ftag`).isVisible(), "还原的是 B：tooltipfix 开着、标已改");
  },

  "整合包转服务端包：底条撑开的空位起作用（跳过验证、SHA-1 靠右），日志框和三栏的细滚动条挂在页面里": async t => {
    const page = await t.open("#/toolbox/serverpack");
    const next = () => page.click(".tb-nav .wbtn-next");
    const rightGap = async (sel, strip) => {
      const a = await page.locator(sel).boundingBox();
      const b = await page.locator(strip).boundingBox();
      return Math.round(b.x + b.width - (a.x + a.width));
    };
    await t.until(() => page.locator(".tb-sp1").isVisible(), "应进入第 1 步");
    await page.locator('.tb-sp1 input[type="file"]').setInputFiles({ name: "排版.mrpack", mimeType: "application/zip", buffer: Buffer.from("PK") });
    await t.until(() => page.locator(".tb-sp1 .tb-splogw").isVisible(), "分析中显示日志");
    t.eq(await page.locator(".tb-sp1 .tb-splogw > .k-scroll > .k-thumb").count(), 1, "分析日志的细滚动条挂在页面里");
    await t.until(() => page.locator(".tb-sp2").isVisible(), "分析完进第 2 步", 15000);
    t.eq(await page.locator(".tb-sp2 [data-group] > .k-scroll > .k-thumb").count(), 3, "三栏各有自己的细滚动条");
    const spacer = await page.locator(".tb-sp2 .tb-strip > .tb-sp").boundingBox();
    t.ok(spacer && spacer.width > 40, "第 2 步底条撑开的空位应占住中间：" + JSON.stringify(spacer));
    await next();
    await t.until(() => page.locator(".tb-sp3").isVisible(), "到第 3 步");
    const skipGap = await rightGap('.tb-sp3 .tb-tbtn:has-text("跳过验证")', ".tb-sp3 .tb-strip");
    t.ok(skipGap <= 24, "「跳过验证」应在底条右头（离右边 " + skipGap + "px）");
    await page.click('.tb-sp3 .tb-tbtn:has-text("跳过验证")');
    await next();
    await t.until(() => page.locator(".tb-sp4 .tb-res-fn").isVisible(), "生成后显示结果", 15000);
    const shaGap = await rightGap('.tb-sp4 .tb-strip [aria-label="复制 SHA-1"]', ".tb-sp4 .tb-strip");
    t.ok(shaGap <= 24, "SHA-1 和复制按钮应在底条右头（离右边 " + shaGap + "px）");
    await page.click(".tb-nav .wbtn-back");
    await page.click("#sp-eula .k-sw");
    await next();
    await t.until(() => page.locator(".tb-spres.is-ok").isVisible(), "验证通过", 15000);
    t.eq(await page.locator(".tb-sp3 .tb-splogw > .k-scroll > .k-thumb").count(), 1, "验证日志的细滚动条挂在页面里");
  },

  "整合包转服务端包：第 3 步磁盘余量和后端一个口径，剩的比 verifyNeed 少就标红": async t => {
    const need = 734003200 + 2147483648 + 268435456; // 仿真后端的 verifyNeed：产物 + 2 GiB + diskguard 的 256 MiB
    await t.state({ toolbox: { spCacheFree: need - 1 } });
    const page = await t.open("#/toolbox/serverpack");
    await t.until(() => page.locator(".tb-sp1").isVisible(), "应进入第 1 步");
    await page.locator('.tb-sp1 input[type="file"]').setInputFiles({ name: "余量.mrpack", mimeType: "application/zip", buffer: Buffer.from("PK") });
    await t.until(() => page.locator(".tb-sp2").isVisible(), "分析完进第 2 步", 15000);
    await page.click(".tb-nav .wbtn-next");
    await t.until(() => page.locator(".tb-sp3 .tb-spdisk.is-bad").isVisible(), "剩的比 verifyNeed 少一点也该标红");
    await t.state({ toolbox: { spCacheFree: need } });
    await page.reload(); // 余量是进页时读的
    await t.until(() => page.locator(".tb-sp2").isVisible(), "刷新以后回到第 2 步");
    await page.click(".tb-nav .wbtn-next");
    await t.until(() => page.locator(".tb-sp3 .tb-spdisk").isVisible(), "到第 3 步");
    t.eq(await page.locator(".tb-sp3 .tb-spdisk.is-bad").count(), 0, "剩的正好够时不标红");
  },

  "整合包转服务端包：开服验证没跑完时第 3 步说没能完成、原文进复制，旧结果不再显示，还能再验证": async t => {
    const page = await t.open("#/toolbox/serverpack");
    const next = () => page.click(".tb-nav .wbtn-next");
    const nextText = async () => (await page.locator(".tb-nav .wbtn-next").textContent()) || "";
    await t.until(() => page.locator(".tb-sp1").isVisible(), "应进入第 1 步");
    await page.locator('.tb-sp1 input[type="file"]').setInputFiles({ name: "装不上.mrpack", mimeType: "application/zip", buffer: Buffer.from("PK") });
    await t.until(() => page.locator(".tb-sp2").isVisible(), "分析完进第 2 步", 15000);
    await next();
    await page.click("#sp-eula .k-sw");
    await next();
    await t.until(() => page.locator(".tb-spres.is-ok").isVisible(), "第一次验证通过", 15000);

    await t.state({ toolbox: { spVerifyError: "下载 Forge 安装器失败：C:\\cache\\forge-installer.jar: connection reset by peer" } });
    await page.click(".tb-nav .wbtn-back");
    await page.click('.tb-sprow[data-file="tooltipfix-1.1.1.jar"] .k-sw');
    await next();
    await next();
    await t.until(() => page.locator(".tb-sp3 .tb-spprog").isVisible(), "第二次验证中");
    t.eq(await page.locator(".tb-spres.is-ok").count(), 0, "验证中不该还挂着上一次的结果");
    const head = page.locator(".tb-sp3 .tb-spres.is-bad");
    await t.until(() => head.isVisible(), "装核心出错时第 3 步应写出来", 15000);
    const said = (await head.textContent()) || "";
    t.ok(said.includes("开服验证没能完成") && !said.includes("C:\\") && !said.includes("connection"), "只写一句中文结论：" + said);
    t.ok(await head.locator('[aria-label="复制报错信息"]').isVisible(), "原文收进「复制报错信息」");
    t.eq(await page.locator(".tb-spres.is-ok").count(), 0, "不再显示上一次通过的结果");
    t.ok((await nextText()).includes("开始验证"), "没跑完不算验证过，主键还是开始验证");

    await spLeaveAndBack(t, page);
    await t.until(() => page.locator(".tb-sp3 .tb-spres.is-bad").isVisible(), "回来还在第 3 步、说没能完成");

    await t.state({ toolbox: { spVerifyError: "" } });
    t.eq(await page.locator("#sp-eula .k-sw").getAttribute("aria-checked"), "false", "回到这一页 EULA 要重新同意（不记）");
    await page.click("#sp-eula .k-sw");
    await next();
    await t.until(() => page.locator(".tb-spres.is-ok").isVisible(), "同样的选择再验证一次能通过", 15000);
  },

  "整合包转服务端包：信任站点后重新下载没做完时退回上一次的结果，选择还在、能再点一次": async t => {
    await t.state({ toolbox: { spTrustFail: "连接被重置" } });
    const page = await t.open("#/toolbox/serverpack");
    const jei = '.tb-sprow[data-file="jei-1.20.1-15.3.0.jar"]';
    await t.until(() => page.locator(".tb-sp1").isVisible(), "应进入第 1 步");
    await page.locator('.tb-sp1 input[type="file"]').setInputFiles({ name: "信任.zip", mimeType: "application/zip", buffer: Buffer.from("PK") });
    await t.until(() => page.locator(".tb-sp2").isVisible(), "分析完进第 2 步", 15000);
    await page.click(`${jei} .k-sw`);

    await page.click("#sp-trust");
    await t.until(() => page.locator(".tb-sp1 .tb-spprog").isVisible(), "信任以后重新分析");
    await t.until(() => page.locator(".tb-sp2").isVisible(), "没做完时应回到第 2 步、用上一次的结果", 15000);
    const msg = (await page.locator(".tb-sp2 .tb-msg").textContent()) || "";
    t.ok(msg.includes("已退回上一次的分析结果") && !msg.includes("连接被重置"), "底条应说清楚退回了上一次的结果：" + msg);
    t.ok(await page.locator('.tb-sp2 .tb-strip [aria-label="复制报错信息"]').isVisible(), "原文收进「复制报错信息」");
    t.ok(await page.locator(`${jei}.is-off`).isVisible() && await page.locator(`${jei} .tb-ftag`).isVisible(), "刚才改的模组开关还在");
    t.ok(await page.locator("#sp-trust").isVisible(), "还能再点一次信任并重新下载");
    t.eq(Object.keys(t.mock.state.toolbox.sp.sessions).length, 1, "会话不该被删掉");
    await page.click(".tb-nav .wbtn-next");
    await t.until(() => page.locator(".tb-sp3").isVisible(), "到第 3 步");
    t.eq(((await page.locator(".tb-sp3 .tb-msg").textContent()) || "").trim(), "", "换一步以后底条不再挂着那句报错");
    await page.click(".tb-nav .wbtn-back");
    await t.until(() => page.locator(".tb-sp2").isVisible(), "回到第 2 步");

    await page.click("#sp-trust");
    await t.until(() => page.locator(".tb-sp1 .tb-spprog").isVisible(), "再点一次又重新分析");
    await page.click('.tb-sp1 .tb-spprog [aria-label="取消"]');
    await t.until(() => page.locator(".tb-sp2").isVisible(), "取消以后也回到第 2 步", 15000);
    t.ok(t.mock.state.taskList.slice(-1)[0].error.includes("上一次的分析结果原样保留"), "取消的任务说上一次的结果留着");
    t.eq(((await page.locator(".tb-sp2 .tb-msg").textContent()) || "").trim(), "", "取消的不用报错");
    t.ok(await page.locator(`${jei}.is-off`).isVisible(), "取消以后刚才的选择也还在");

    await t.state({ toolbox: { spTrustFail: "" } });
    await page.click("#sp-trust");
    await t.until(() => page.locator(".tb-sp1 .tb-spprog").isVisible(), "第三次重新分析");
    await t.until(async () => (await page.locator(".tb-sp2").isVisible()) && (await page.locator("#sp-trust").count()) === 0, "做完以后没有待信任的站点了", 15000);
    t.eq(await page.locator(`${jei}.is-off`).count(), 0, "做完以后之前的处置作废、回到默认");
  },

  // 2026-12-06 Carbon 复核 R5-1：底条上净化开关、提醒、信任键都在，1280×800 下这句结论只剩一百多像素
  "整合包转服务端包：第 2 步底条的结论被省略号截掉时，悬停能看到全文，复制的照旧是原文": async t => {
    await t.state({ toolbox: { spTrustFail: "连接被重置" } });
    const page = await t.open("#/toolbox/serverpack");
    await t.until(() => page.locator(".tb-sp1").isVisible(), "应进入第 1 步");
    await page.locator('.tb-sp1 input[type="file"]').setInputFiles({ name: "截断.zip", mimeType: "application/zip", buffer: Buffer.from("PK") });
    await t.until(() => page.locator(".tb-sp2").isVisible(), "分析完进第 2 步", 15000);
    await page.click("#sp-trust");
    await t.until(() => page.locator(".tb-sp1 .tb-spprog").isVisible(), "信任以后重新分析");
    await t.until(() => page.locator(".tb-sp2").isVisible(), "没做完时回到第 2 步", 15000);
    const msg = page.locator(".tb-sp2 .tb-msg");
    await t.until(async () => ((await msg.textContent()) || "").includes("已退回上一次的分析结果"), "底条应说退回了上一次的结果");
    const full = (await msg.textContent()) || "";
    t.ok(await msg.evaluate(el => el.scrollWidth > el.clientWidth), "前提：1280×800 下这句结论在底条里放不下");
    t.eq(await msg.getAttribute("data-tip"), full, "悬停给的是全文");
    await msg.hover();
    await page.waitForSelector(".k-tip.is-on");
    await t.until(async () => (await page.textContent(".k-tip")) === full, async () => "悬停应是全文：" + await page.textContent(".k-tip"));
    await page.evaluate(() => {
      Object.defineProperty(navigator, "clipboard", { configurable: true, value: { writeText: async txt => { window.__copied = txt; } } });
    });
    await page.click('.tb-sp2 .tb-strip [aria-label="复制报错信息"]');
    await t.until(() => page.evaluate(() => String(window.__copied || "").includes("连接被重置")), "「复制报错信息」复制的照旧是任务的原始报错");
  },

  // R5-2：生成、存进文件夹以后，回第 2 步改了选择、或者「信任并重新下载」做完（后端删了旧产物），第 4 步不再挂着「已保存」；
  // 重新分析以后 EULA 也要重新同意（同连着转第二个包）
  "整合包转服务端包：产物作废以后第 4 步不再挂着「已保存」，重新分析以后 EULA 要重新同意": async t => {
    const page = await t.open("#/toolbox/serverpack");
    const next = () => page.click(".tb-nav .wbtn-next");
    const back = () => page.click(".tb-nav .wbtn-back");
    const skip = () => page.click('.tb-sp3 .tb-tbtn:has-text("跳过验证")');
    const saved = '.tb-sp4 .tb-env:has-text("已保存")';
    const jei = '.tb-sprow[data-file="jei-1.20.1-15.3.0.jar"]';
    await t.until(() => page.locator(".tb-sp1").isVisible(), "应进入第 1 步");
    await page.locator('.tb-sp1 input[type="file"]').setInputFiles({ name: "作废.zip", mimeType: "application/zip", buffer: Buffer.from("PK") });
    await t.until(() => page.locator(".tb-sp2").isVisible(), "分析完进第 2 步", 15000);
    await next();
    await t.until(() => page.locator(".tb-sp3").isVisible(), "到第 3 步");
    await page.click("#sp-eula .k-sw");
    await skip();
    await t.until(() => page.locator(".tb-sp4").isVisible(), "跳到第 4 步");
    await next();
    await t.until(() => page.locator(".tb-sp4 .tb-res-fn").isVisible(), "生成后显示结果", 15000);
    // 选完文件夹还要抄一份过去，包大时要好一会儿：键上转着
    const hold = t.hold();
    await page.route("**/serverpack/*/save", async r => { await hold.wait; await r.continue(); });
    await page.click('.tb-sp4 .tb-spdrop:has-text("存入本机文件夹")');
    await page.waitForTimeout(200);
    t.ok(await t.turned(page, ".tb-sp4 .tb-spdrop[aria-busy] .ico") > 10, "存着的时候键上转着");
    hold.open();
    await t.until(() => page.locator(saved).isVisible(), "存好以后显示已保存");
    t.eq(await page.locator(".tb-sp4 .tb-spdrop[aria-busy]").count(), 0, "存好以后收掉");

    // 一、回第 2 步改了模组开关：产物对不上现在的选择
    await back();
    await back();
    await t.until(() => page.locator(".tb-sp2").isVisible(), "退回第 2 步");
    await page.click(`${jei} .k-sw`);
    await next();
    await t.until(() => page.locator(".tb-sp3").isVisible(), "到第 3 步");
    await skip();
    await t.until(() => page.locator(".tb-sp4").isVisible(), "到第 4 步");
    t.ok(((await page.locator(".tb-nav .wbtn-next").textContent()) || "").includes("生成服务端包"), "主键回到生成服务端包");
    t.eq(await page.locator(saved).count(), 0, "改了选择以后不该还挂着上一次的「已保存」");

    // 二、改回去，再「信任并重新下载」做完：后端删了旧产物
    await back();
    await back();
    await t.until(() => page.locator(".tb-sp2").isVisible(), "退回第 2 步");
    await page.click(`${jei} .k-sw`);
    await page.click("#sp-trust");
    await t.until(() => page.locator(".tb-sp1 .tb-spprog").isVisible(), "信任以后重新分析");
    await t.until(async () => (await page.locator(".tb-sp2").isVisible()) && (await page.locator("#sp-trust").count()) === 0, "重新分析做完回到第 2 步", 15000);
    await next();
    await t.until(() => page.locator(".tb-sp3").isVisible(), "到第 3 步");
    t.eq(await page.locator("#sp-eula .k-sw").getAttribute("aria-checked"), "false", "重新分析以后「同意 Minecraft EULA」要重新同意");
    await skip();
    await t.until(() => page.locator(".tb-sp4").isVisible(), "到第 4 步");
    t.eq(await page.locator(saved).count(), 0, "重新分析以后产物作废，不该还挂着「已保存」");
  },

  // R5-3：日志框挂进页面之前就滚过一次（那时滚不动），还记了「看过」，挂上去以后停在第一行
  "整合包转服务端包：开服验证结束时日志框停在最底下，离开再回到第 3 步也是": async t => {
    const log = Array.from({ length: 80 }, (_, i) => `[12:00:${String(i % 60).padStart(2, "0")}] [main/INFO]: 第 ${i + 1} 行`)
      .concat(['[12:01:30] [Server thread/INFO]: Done (8.120s)! For help, type "help"']);
    await t.state({ toolbox: { spVerifyFields: { log, logLines: log.length } } });
    const page = await t.open("#/toolbox/serverpack");
    await t.until(() => page.locator(".tb-sp1").isVisible(), "应进入第 1 步");
    await page.locator('.tb-sp1 input[type="file"]').setInputFiles({ name: "日志.mrpack", mimeType: "application/zip", buffer: Buffer.from("PK") });
    await t.until(() => page.locator(".tb-sp2").isVisible(), "分析完进第 2 步", 15000);
    await page.click(".tb-nav .wbtn-next");
    await page.click("#sp-eula .k-sw");
    await page.click(".tb-nav .wbtn-next");
    await t.until(() => page.locator(".tb-spres.is-ok").isVisible(), "验证通过", 15000);
    const where = () => page.locator(".tb-sp3 .tb-splog").evaluate(el => ({ top: el.scrollTop, client: el.clientHeight, height: el.scrollHeight }));
    const atBottom = async () => { const w = await where(); return w.height > w.client + 20 && w.top + w.client >= w.height - 8; };
    await t.until(atBottom, async () => "验证结束后日志框应在最底下：" + JSON.stringify(await where()));
    await spLeaveAndBack(t, page);
    await t.until(() => page.locator(".tb-sp3 .tb-spres.is-ok").isVisible(), "回来停在第 3 步");
    await t.until(atBottom, async () => "回到第 3 步日志框也在最底下：" + JSON.stringify(await where()));
  },

  // R5-4：仿真后端照真后端，缓存盘不够时 trust、verify、build、import 回 507（spCheckDisk）；"C:" 这种盘符相对路径不是完整路径（filepath.IsAbs）
  "整合包转服务端包：仿真后端和真后端对齐（缓存盘不够时四个接口回 507，盘符后面没有斜杠的不算完整路径）": async t => {
    await t.startMock();
    const call = async (p, method = "GET", body) => {
      const r = await fetch(t.url(p), { method, headers: { "X-Token": "mock" }, body: body === undefined ? undefined : body instanceof FormData ? body : JSON.stringify(body) });
      return { status: r.status, body: await r.json() };
    };
    const until = async taskId => {
      await t.until(async () => (await call(`/api/tasks/${taskId}`)).body.data.ended, "仿真任务应结束", 5000);
    };
    const fd = new FormData();
    fd.append("file", new Blob([Buffer.from("PK")]), "余量.mrpack");
    const up = (await call("/api/toolbox/serverpack/upload", "POST", fd)).body.data;
    const sp = `/api/toolbox/serverpack/${up.session}`;
    await until(up.taskId);
    await until((await call(`${sp}/build`, "POST", {})).body.data.taskId);

    await t.state({ toolbox: { spCacheFree: 1024 } });
    for (const [act, body] of [["trust", { hosts: ["mediafilez.forgecdn.net"] }], ["verify", { eula: true }], ["build", {}], ["import", {}]]) {
      const r = await call(`${sp}/${act}`, "POST", body);
      t.ok(r.status === 507 && JSON.stringify(r.body).includes("磁盘空间不够"), `${act}：缓存盘不够时应 507：${r.status} ${JSON.stringify(r.body)}`);
    }
    t.eq(Object.values(t.mock.state.toolbox.sp.sessions)[0].busy, "", "507 的不占「正在做」");
    await t.state({ toolbox: { spCacheFree: 64424509440 } });
    t.eq((await call(`${sp}/save`, "POST", { destDir: "C:" })).status, 400, "\"C:\" 是盘符相对路径，不算完整路径，应 400");
    t.eq((await call(`${sp}/save`, "POST", { destDir: "C:\\" })).status, 200, "盘的根是完整路径");
    // \\server 只写了服务器名、没写到共享名：filepath.IsAbs 虽然过，真后端接着 os.Stat 必定失败，回「指定的保存文件夹不存在」；\\server\share 及更深的照旧能存
    const unc1 = await call(`${sp}/save`, "POST", { destDir: "\\\\server" });
    t.eq(unc1.status, 400, "\\\\server 没写到共享名，应 400");
    t.eq(unc1.body.error, "指定的保存文件夹不存在", "\\\\server 的报错同真后端");
    const unc2 = await call(`${sp}/save`, "POST", { destDir: "\\\\server\\" });
    t.eq(unc2.status, 400, "\\\\server\\\\ 没写到共享名，应 400");
    t.eq(unc2.body.error, "指定的保存文件夹不存在", "\\\\server\\\\ 的报错同真后端");
    t.eq((await call(`${sp}/save`, "POST", { destDir: "\\\\server\\share" })).status, 200, "\\\\server\\share 写到了共享名，照旧能存");
  },

  "整合包转服务端包：信任站点先看会话状态——重新分析中、或来源是游戏文件夹，都回 400「这次转换没有需要信任的站点」": async t => {
    await t.startMock();
    const call = async (p, method = "GET", body) => {
      const r = await fetch(t.url(p), { method, headers: { "X-Token": "mock" }, body: body === undefined ? undefined : body instanceof FormData ? body : JSON.stringify(body) });
      return { status: r.status, body: await r.json() };
    };
    const until = async taskId => {
      await t.until(async () => (await call(`/api/tasks/${taskId}`)).body.data.ended, "仿真任务应结束", 5000);
    };
    const NO_TRUST = "这次转换没有需要信任的站点";

    // 一、分析完以后把任务卡住（spHold），发一次 trust 进入重新分析；会话正在重新分析时再发一次，应回 400（同真后端在查 hosts 之前先看状态）
    const fd = new FormData();
    fd.append("file", new Blob([Buffer.from("PK")]), "信任门槛.mrpack");
    const up = (await call("/api/toolbox/serverpack/upload", "POST", fd)).body.data;
    const sp = `/api/toolbox/serverpack/${up.session}`;
    await until(up.taskId);
    t.eq((await call(sp)).body.data.canCheck, true, "标准整合包分析完成后可复查依赖");
    await t.state({ toolbox: { spHold: true } });
    const first = await call(`${sp}/trust`, "POST", { hosts: ["mediafilez.forgecdn.net"] });
    t.eq(first.status, 200, "分析完的会话第一次信任应 200，进入重新分析");
    t.eq((await call(sp)).body.data.canCheck, false, "重新分析期间不可复查依赖");
    const second = await call(`${sp}/trust`, "POST", { hosts: ["mediafilez.forgecdn.net"] });
    t.eq(second.status, 400, "正在重新分析时再信任应 400");
    t.eq(second.body.error, NO_TRUST, "重新分析中的报错同真后端");

    // 二、来源是游戏文件夹的会话没有压缩包可重新下载（同真后端 SourcePath 为空），分析完发 trust 也回 400 同一句
    // 等前一项结束，避免重置会话编号后轮询到之前的同名任务。
    await t.state({ toolbox: { spHold: false } });
    await until(first.body.data.taskId);
    const fa = await call("/api/toolbox/serverpack/analyze", "POST", { source: "folder", path: "D:\\Games\\pack" });
    t.eq(fa.status, 200, "本机分析游戏文件夹应 200");
    const fsp = `/api/toolbox/serverpack/${fa.body.data.session}`;
    await until(fa.body.data.taskId);
    t.eq((await call(fsp)).body.data.canCheck, true, "游戏文件夹分析完成后可复查依赖");
    const ft = await call(`${fsp}/trust`, "POST", { hosts: ["mediafilez.forgecdn.net"] });
    t.eq(ft.status, 400, "来源是游戏文件夹时信任应 400");
    t.eq(ft.body.error, NO_TRUST, "游戏文件夹来源的报错同真后端");
  },

  "整合包转服务端包：第 2 步说分类提醒，第 3 步说崩溃摘要和没删掉的临时文件夹，结论多时日志框不被挤没": async t => {
    const details = ["a 和 b 不兼容", "a 和 c 不兼容", "a 和 d 不兼容", "a 和 e 不兼容", "a 和 f 不兼容"];
    const finding = i => ({ rule: "r" + i, title: `第 ${i} 条本地规则认出的问题，原因写得比较长会折行`, summary: "s", files: [`mod-${i}-a.jar`, `mod-${i}-b.jar`, `mod-${i}-c.jar`], severity: "error" });
    await t.state({ toolbox: {
      spVerifyPass: false,
      spWarnings: [
        { severity: "medium", code: "missing-dependency", modId: "create", file: "create-1.20.1-0.5.1.jar", message: "留下的 create 必需的 flywheel 不在整合包里" },
        { severity: "high", code: "sidedness-risk", modId: "sophisticatedcore", file: "sophisticatedcore-0.6.4.jar", message: "sophisticatedcore 有服务端内容，也有没加保护的客户端引用" },
      ],
      spVerifyFields: {
        findings: [
          { rule: "incompatible-mods", title: "模组之间声明不兼容", summary: details.slice(0, 3).join("；") + " 等 5 处", details, fixes: ["两个里面留一个"], files: ["a.jar"] },
          ...Array.from({ length: 7 }, (_, i) => finding(i + 2)),
        ],
        crash: "---- Minecraft Crash Report ----\n// Oops.\n\nTime: 2026-12-06 10:21:33\nDescription: Exception in server tick loop\n\njava.lang.NoClassDefFoundError: net/minecraft/client/gui/screens/Screen\n\tat a.b.C.<clinit>(C.java:42)",
        leftover: "remove C:\\MineDeck\\cache\\toolbox\\serverpack\\verify\\abc\\world\\session.lock: The process cannot access the file",
      },
    } });
    const page = await t.open("#/toolbox/serverpack");
    await t.until(() => page.locator(".tb-sp1").isVisible(), "应进入第 1 步");
    await page.locator('.tb-sp1 input[type="file"]').setInputFiles({ name: "提醒.mrpack", mimeType: "application/zip", buffer: Buffer.from("PK") });
    await t.until(() => page.locator(".tb-sp2").isVisible(), "分析完进第 2 步", 15000);
    const warn = page.locator('.tb-sp2 .tb-spwarn:has-text("条提醒")');
    t.ok(await warn.isVisible() && ((await warn.textContent()) || "").includes("2"), "第 2 步底条应说有 2 条分类提醒");
    t.ok(((await warn.getAttribute("data-tip")) || "").includes("flywheel 不在整合包里"), "提醒的内容进悬停");

    await page.click(".tb-nav .wbtn-next");
    await page.click("#sp-eula .k-sw");
    await page.click(".tb-nav .wbtn-next");
    await t.until(() => page.locator(".tb-spres.is-bad").isVisible(), "验证不通过显示结果", 15000);
    const issues = page.locator('.tb-sp3 .tb-wrow:has-text("模组之间声明不兼容")');
    await issues.hover();
    await page.waitForSelector("#tips .k-tip.is-on");
    const tip = await page.textContent("#tips .k-tip");
    for (const item of [...details, "a.jar", "两个里面留一个"]) t.eq(tip.split(item).length, 2, item + " 在悬停提示中显示一次");
    const crash = page.locator('.tb-sp3 .tb-wrow:has-text("崩溃报告")');
    t.ok(((await crash.textContent()) || "").includes("Exception in server tick loop"), "崩溃报告只写一句摘要");
    t.ok(await crash.locator('[aria-label="复制崩溃报告摘要"]').count() === 1, "崩溃摘要能复制");
    const left = page.locator('.tb-sp3 .tb-wrow:has-text("临时文件夹没删干净")');
    t.ok(!((await left.textContent()) || "").includes("C:\\"), "没删掉的原因不铺在页面上");
    t.ok(await left.locator('[aria-label="复制报错信息"]').count() === 1, "没删掉的原因进「复制报错信息」");
    const logH = await page.locator(".tb-sp3 .tb-splogw").evaluate(el => el.getBoundingClientRect().height);
    t.ok(logH >= 100, "八条结论时日志框也不该被挤没（结论那一块自己滚）：" + logH);
    t.ok(!(await page.evaluate(() => document.documentElement.scrollHeight > window.innerHeight)), "1280×800 下不出页面竖向滚动条");
  },

  "整合包转服务端包：局域网灰掉本机操作，验证不通过显示原因，改分类后标已改动": async t => {
    await t.state({ local: false, toolbox: { spVerifyPass: false } });
    const page = await t.open("#/toolbox/serverpack");
    await t.until(() => page.locator(".tb-sp1").isVisible(), "应进入第 1 步");
    t.eq(await page.locator('.tb-spdrop:has-text("选择客户端游戏文件夹")').getAttribute("aria-disabled"), "true", "局域网下游戏文件夹应灰掉");
    const lanAnalyze = await fetch(t.url("/api/toolbox/serverpack/analyze"), { method: "POST", headers: { "X-Token": "mock" }, body: JSON.stringify({ source: "folder", path: "C:/x" }) });
    t.eq(lanAnalyze.status, 403, "局域网分析本机文件夹应 403");

    await page.locator('.tb-sp1 input[type="file"]').setInputFiles({ name: "pack.zip", mimeType: "application/zip", buffer: Buffer.from("PK") });
    await t.until(() => page.locator(".tb-sp2").isVisible(), "局域网也能上传分析", 15000);
    t.eq(await page.locator("#sp-trust").getAttribute("aria-disabled"), "true", "局域网下信任站点应灰掉");
    await page.click(".tb-nav .wbtn-next");
    await page.click("#sp-eula .k-sw");
    await page.click(".tb-nav .wbtn-next");
    await t.until(() => page.locator(".tb-spres.is-bad").isVisible(), "验证不通过应显示结果", 15000);
    t.ok((await page.locator(".tb-spres").textContent() || "").includes("客户端模组"), "不通过的原因应写出来");
    t.ok(await page.locator('.tb-sp3 .tb-wrow:has-text("tooltipfix-1.1.1.jar")').isVisible(), "本地规则的结论应列出相关文件");

    await page.click(".tb-nav .wbtn-back");
    await t.until(() => page.locator(".tb-sp2").isVisible(), "应能回到分类");
    await page.click('.tb-sprow[data-file="tooltipfix-1.1.1.jar"] .k-sw');
    await page.click(".tb-nav .wbtn-next");
    await t.until(() => page.locator('.tb-sp3 .tb-wrow:has-text("验证结果不再对应")').isVisible(), "改了分类后应标验证结果不再对应");
    t.ok((await page.locator(".tb-nav .wbtn-next").textContent() || "").includes("开始验证"), "改了分类后主键回到开始验证");

    await page.click('.tb-sp3 .tb-tbtn:has-text("跳过验证")');
    await t.until(() => page.locator(".tb-sp4").isVisible(), "跳过验证应进入生成");
    await page.click(".tb-nav .wbtn-next");
    await t.until(() => page.locator(".tb-sp4 .tb-res-fn").isVisible(), "生成后应显示结果", 15000);
    t.eq(await page.locator('.tb-spdrop:has-text("存入本机文件夹")').getAttribute("aria-disabled"), "true", "局域网下存入文件夹应灰掉");
    t.eq(await page.locator('.tb-spdrop:has-text("直接导入为服务器")').getAttribute("aria-disabled"), "true", "局域网下直接导入应灰掉");
    const sid = Object.keys(t.mock.state.toolbox.sp.sessions)[0];
    const lanImport = await fetch(t.url(`/api/toolbox/serverpack/${sid}/import`), { method: "POST", headers: { "X-Token": "mock" }, body: "{}" });
    t.eq(lanImport.status, 403, "局域网直接导入应 403");
  },

  "服务端包转换第 1 步看不见的文件框不占 Tab 位": async t => {
    const page = await t.open("#/toolbox/serverpack");
    await t.until(() => page.locator(".tb-sp1").isVisible(), "应进入第 1 步选择整合包");
    t.eq(await page.evaluate(() => document.querySelector('.tb-sp1 input[type="file"]').tabIndex), -1, "文件框 tabindex 应为 -1");
  },
};
