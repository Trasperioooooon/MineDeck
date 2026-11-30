// 新界面工具箱首页与离线皮肤包生成测试（阶段 6 第一批：#/toolbox、#/toolbox/skin、#/toolbox/mrpack 占位及旧地址兼容）。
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
  "工具箱入口双卡、旧地址别名、整合包占位与点胶囊回入口": async t => {
    const page = await t.open("#/toolbox");
    await t.until(() => page.locator(".tb-card").count().then(n => n === 2), "工具箱首页应渲染 2 张工具卡");
    t.eq(await page.locator(".tb-nav").count(), 0, "入口页不应出现上一步/下一步浮钮");
    t.ok(await page.locator('#dock [data-dock="toolbox"].on').isVisible(), "底部胶囊工具箱项应高亮");

    // 1. 整合包旧地址别名 #/toolbox/mrpack-export -> #/toolbox/mrpack 占位页
    await page.evaluate(() => { location.hash = "#/toolbox/mrpack-export"; });
    await t.until(async () => (await page.evaluate(() => location.hash)) === "#/toolbox/mrpack", "旧整合包地址应跳转到 #/toolbox/mrpack");
    await t.until(() => page.locator('.k-state:has-text("导出 Modrinth 整合包")').isVisible(), "应显示第二批占位说明");
    await page.click('.tb-nav .wbtn-back');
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
};
