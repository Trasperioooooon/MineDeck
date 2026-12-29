// 窄屏（手机）下后台任务进度页（#/task/:id）、工具箱（#/toolbox 入口与皮肤包、导出整合包、整合包转服务端包）、
// 第一次打开的引导页的用例。每页两种手机都量（checkPage 连滚到底一起量）；任务页进行中、失败（报错与重试）、
// 完成、有待处理文件几种样子都量（照 task.test.js 摆仿真后端）；工具箱走皮肤包填名字生成、导出整合包走两步、
// 转服务端包局域网能用的部分（上传分析、改分类、开服验证、生成下载）；引导页走同意协议、长协议滚到底看完
// （照 welcome.test.js 摆，local: true 开——局域网设备不会进引导页）。
"use strict";
const zlib = require("node:zlib");
const { waitForMotion } = require("./motion");
const { PHONES, LANDSCAPE, openNarrow, audit, checkPage } = require("./narrow");

// 生成 64×64 有效 RGBA PNG（纯 Node，零外部依赖，同 toolbox.test.js）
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
  ihdr[8] = 8; ihdr[9] = 6; // 8-bit RGBA
  const rowBytes = 1 + w * 4;
  const raw = Buffer.alloc(rowBytes * h);
  for (let y = 0; y < h; y++) {
    const off = y * rowBytes;
    for (let x = 0; x < w; x++) {
      const p = off + 1 + x * 4;
      raw[p] = 200; raw[p + 1] = 150; raw[p + 2] = 110; raw[p + 3] = 255;
    }
  }
  const idat = zlib.deflateSync(raw);
  return Buffer.concat([sig, pngChunk("IHDR", ihdr), pngChunk("IDAT", idat), pngChunk("IEND", Buffer.alloc(0))]);
}
const PNG_64 = makePNG(64, 64);

// 任务页四种样子：进行中（带重试黄条与超长日志行）、失败（报错、建议、未清理提示、可重试）、
// 完成、整合包导入完但有待处理文件（带一条提示告警）
const PEND_INST = "机械动力整合包";
const taskState = () => ({
  stage3: {
    tasks: {
      "t-run": {
        id: "t-run",
        title: "创建服务器 测试服（paper 1.21.4）",
        kind: "",
        steps: [
          { name: "解析版本信息（官方清单）", status: "done" },
          { name: "下载服务端核心（Paper 232）", status: "running" },
          { name: "写入配置文件", status: "pending" },
        ],
        label: "下载 paper-1.21.4-232.jar",
        done: 25 * 1024 * 1024,
        total: 50 * 1024 * 1024,
        ended: false,
        canCancel: true,
        canRetry: false,
        net: { host: "api.papermc.io", what: "下载失败", count: 2, ago: 5 },
        log: [
          "MC 1.21.4 需要 Java 21",
          "超长日志验证_" + "A".repeat(220),
          "api.papermc.io 下载失败，已重试 2 次",
        ],
      },
      "t-fail": {
        id: "t-fail",
        title: "创建服务器 失败服（paper 1.21.4）",
        kind: "",
        steps: [{ name: "下载服务端核心", status: "error" }],
        ended: true,
        error: "下载 paper.jar 失败（超时）",
        errHint: "请检查网络或代理后重试",
        cleanupFailed: true,
        canRetry: true,
        log: ["❌ 下载 paper.jar 失败（超时）"],
      },
      "t-done": {
        id: "t-done",
        title: "创建服务器 生存服 · 朋友（paper 1.21.4）",
        kind: "",
        steps: [{ name: "写入配置文件", status: "done" }],
        ended: true,
        result: "生存服 · 朋友",
        log: ["服务器创建完成 ✔"],
      },
      // 导出交接包完成：副标题是一长串路径加复制键（本机还有打开文件夹键），最考验副标题折行
      "t-export": {
        id: "t-export",
        title: "导出交接包 生存服 · 朋友",
        kind: "transfer-out",
        inst: "生存服 · 朋友",
        steps: [{ name: "打包交接包", status: "done" }],
        ended: true,
        result: "D:\\MineDeck\\exports\\生存服 · 朋友-20261221-153012.mdpack",
        log: ["交接包已生成"],
      },
      "t-pend": {
        id: "t-pend",
        title: "导入整合包 机械动力整合包（forge 1.20.1）",
        kind: "modpack",
        steps: [
          { name: "解析版本信息", status: "done" },
          { name: "下载整合包文件", status: "done" },
        ],
        ended: true,
        result: PEND_INST,
        warnings: [
          { kind: "import-pending", title: "2 个文件待处理", note: "合并到待决页" },
          { kind: "java-req", title: "有模组要求 Java 25，这台服务器现在是 Java 17", note: "这只是提醒，不影响导入结果。", items: [{ name: "modded-forge.jar（要 Java 25）" }] },
        ],
        log: ["整合包导入完成 ✔"],
      },
    },
    instPending: {
      [PEND_INST]: {
        pending: [
          { id: "p1", path: "mods/a.jar", reason: "cf", note: "缺少 CurseForge API Key，无法解析下载地址", options: ["skip", "local"] },
          {
            id: "p2", path: "mods/b.jar", reason: "host", host: "files.example.org",
            note: "来源站点不在允许列表中，需确认风险后下载",
            urls: ["https://files.example.org/b.jar"],
            sha1: "da39a3ee5e6b4b0d3255bfef95601890afd80709",
            options: ["skip", "local", "trust"],
          },
          // 凑够一屏以上的清单，量 Unlimited 高度下整页滚到底
          ...Array.from({ length: 8 }, (_, i) => ({
            id: "p" + (10 + i), path: `mods/some-very-long-mod-name-number-${i}.jar`, reason: "nohash",
            note: "整合包未提供校验值", options: ["skip", "local"],
          })),
        ],
        skipped: [
          { id: "p3", path: "mods/c.jar", reason: "nohash", options: ["skip", "local"] },
          { id: "p4", path: "config/一些配置文件.cfg", reason: "badurl", options: ["skip", "local"] },
        ],
      },
    },
  },
});

module.exports = {
  "窄屏·任务页：进行中、失败、完成、有待处理文件四种样子，两种手机上都排得下，取消确认框与重试走得通": async t => {
    for (const v of PHONES) {
      const where = `（${v.width}×${v.height}）`;
      const page = await openNarrow(t, "#/task/t-run", { viewport: v, state: taskState(), query: "?slowMs=60000" });
      await page.waitForSelector(".tk-col");
      await page.waitForSelector(".tk-slow");
      await checkPage(t, page, "任务页·进行中" + where);

      // 取消确认框：点取消弹出来，框里排得下，Esc 关掉（不真的取消）
      await page.tap("#t-cancel");
      await page.waitForSelector("#dialogs .k-dlg");
      const bad = await audit(page, { root: "#dialogs" });
      t.ok(!bad.length, "取消确认框" + where + "有 " + bad.length + " 处排不下：\n" + bad.map(x => `  ${x.kind}  ${x.what}  ${x.detail}`).join("\n"));
      await page.keyboard.press("Escape");
      await page.waitForSelector("#dialogs .k-dlg", { state: "detached" });

      // 失败：报错块、建议、未清理提示、重试键都量一遍；点重试跳新任务
      await page.evaluate(() => { location.hash = "#/task/t-fail"; });
      await page.waitForSelector(".tk-fail");
      await page.waitForSelector("#t-retry");
      await checkPage(t, page, "任务页·失败" + where);
      await page.tap("#t-retry");
      await page.waitForFunction(() => location.hash.startsWith("#/task/task-retry-"), null, { timeout: 5000 });

      // 完成：主按钮「完成，进入控制台」
      await page.evaluate(() => { location.hash = "#/task/t-done"; });
      await page.waitForFunction(() => document.querySelector("#t-title")?.textContent.includes("服务器已建好"));
      await page.waitForSelector("#t-go");
      await checkPage(t, page, "任务页·完成" + where);

      // 导出交接包完成：副标题是长路径加复制键，折行量一遍
      await page.evaluate(() => { location.hash = "#/task/t-export"; });
      await page.waitForFunction(() => document.querySelector("#t-title")?.textContent.includes("交接包已导出"));
      await page.waitForSelector("#t-sub .tk-mono");
      await checkPage(t, page, "任务页·导出完成（长路径副标题）" + where);

      // 有待处理文件：完成后展开分段，局域网上是只读清单（手机上来的人都是远程）
      await page.evaluate(() => { location.hash = "#/task/t-pend"; });
      await page.waitForSelector("#t-tabs.is-open .k-seg-opt");
      await page.waitForSelector(".tk-pro");
      await checkPage(t, page, "任务页·待处理文件（局域网只读）" + where);
      // 切到「提示」与「日志」两个分段也量一遍
      await page.tap('#t-tabs .k-seg-opt[data-value="warn"]');
      await page.waitForSelector('.tk-wb[data-warn-kind="java-req"]');
      await checkPage(t, page, "任务页·提示分段" + where);
      await page.tap('#t-tabs .k-seg-opt[data-value="log"]');
      await page.waitForSelector(".tk-log-line");
      await checkPage(t, page, "任务页·日志分段" + where);
    }
  },

  "窄屏·任务页·待处理文件（本机可操作）：处理方式分段、填本地路径、应用键都排得下": async t => {
    const page = await openNarrow(t, "#/task/t-pend", { local: true, state: taskState() });
    await page.waitForSelector("#t-tabs.is-open .k-seg-opt");
    await page.waitForSelector('.tk-pnd[data-pid="p1"] .k-seg-opt');
    await checkPage(t, page, "任务页·待处理文件（可操作）");

    // 第一行选「用本地文件代替」-> 路径输入框展开；第二行选「信任站点并下载」-> 勾选框展开
    await page.tap('.tk-pnd[data-pid="p1"] .k-seg-opt[data-value="local"]');
    await page.waitForSelector('.tk-pnd[data-pid="p1"] .tk-pinp');
    await page.tap('.tk-pnd[data-pid="p2"] .k-seg-opt[data-value="trust"]');
    await page.waitForSelector('.tk-pnd[data-pid="p2"] .tk-ck');
    await checkPage(t, page, "任务页·待处理文件（展开处理方式）");

    // 展开「已跳过」那一折
    await page.tap(".tk-pfold");
    await page.waitForSelector('.tk-pnd[data-pid="p3"]');
    await checkPage(t, page, "任务页·待处理文件（展开已跳过）");
  },

  "窄屏·工具箱：入口与三条工具首页，两种手机上都排得下": async t => {
    for (const v of PHONES) {
      const where = `（${v.width}×${v.height}）`;
      const page = await openNarrow(t, "#/toolbox", { viewport: v });
      await page.waitForSelector(".tb-card");
      await checkPage(t, page, "工具箱入口" + where);

      await page.evaluate(() => { location.hash = "#/toolbox/skin"; });
      await page.waitForSelector(".tb-skp");
      await checkPage(t, page, "皮肤包" + where);

      await page.evaluate(() => { location.hash = "#/toolbox/mrpack"; });
      await page.waitForSelector(".tb-mp1");
      await checkPage(t, page, "导出整合包第1步" + where);

      await page.evaluate(() => { location.hash = "#/toolbox/serverpack"; });
      await page.waitForSelector(".tb-sp1");
      await checkPage(t, page, "转服务端包第1步" + where);
    }
  },

  "窄屏·工具箱·皮肤包：填名字、传 PNG、填玩家名后生成走得通，结果条排得下": async t => {
    const page = await openNarrow(t, "#/toolbox/skin");
    await page.waitForSelector(".tb-skp");
    await page.locator('.tb-page input[type="file"][multiple]').setInputFiles({ name: "steve.png", mimeType: "image/png", buffer: PNG_64 });
    await page.waitForSelector(".tb-srow .tb-sth canvas");
    await page.fill(".tb-srow .tb-pn", "Steve");
    await page.fill("#sp-name", "窄屏皮肤包");
    await t.until(async () => (await page.getAttribute(".tb-nav .wbtn-next", "aria-disabled")) !== "true", "生成键解锁");
    await checkPage(t, page, "皮肤包（填好）");

    await page.tap(".tb-nav .wbtn-next");
    await page.waitForSelector(".tb-res", { timeout: 15000 });
    t.eq((await page.textContent(".tb-res-hv")).trim().length, 40, "生成后结果条应有 40 位 SHA-1");
    await checkPage(t, page, "皮肤包（生成结果）");

    // 弹出小面板：从服务器读取的列表、按顺序模式的 2×9 槽位选格，都不出屏幕、按得到
    await page.tap('.tb-tbtn:has-text("从服务器读取")');
    await page.waitForSelector("#menus .tb-pop .tb-prow");
    let bad = await audit(page, { root: "#menus" });
    t.ok(!bad.length, "皮肤包·服务器列表浮层有 " + bad.length + " 处排不下：\n" + bad.map(x => `  ${x.kind}  ${x.what}  ${x.detail}`).join("\n"));
    await page.tap("#menus .tb-pop .tb-prow >> nth=0");
    await page.waitForSelector("#menus .tb-pop", { state: "detached" });

    await page.tap('.k-seg-opt[data-value="sequential"]');
    await page.waitForSelector(".tb-srow .tb-slot.is-pick");
    await page.tap(".tb-srow .tb-slot.is-pick >> nth=0");
    await page.waitForSelector("#menus .tb-pop .tb-sgrid .tb-sc");
    bad = await audit(page, { root: "#menus" });
    t.ok(!bad.length, "皮肤包·槽位选格浮层有 " + bad.length + " 处排不下：\n" + bad.map(x => `  ${x.kind}  ${x.what}  ${x.detail}`).join("\n"));
    await page.keyboard.press("Escape");
    await page.waitForSelector("#menus .tb-pop", { state: "detached" });
  },

  "窄屏·工具箱·导出整合包：从第 1 步走到第 3 步，每步都排得下": async t => {
    const page = await openNarrow(t, "#/toolbox/mrpack");
    await page.waitForSelector(".tb-mp1");
    await page.fill("#mp-name", "窄屏整合包");
    await t.until(async () => (await page.getAttribute(".tb-nav .wbtn-next", "aria-disabled")) !== "true", "第1步下一步解锁");

    await page.tap(".tb-nav .wbtn-next");
    await page.waitForSelector(".tb-addon");
    await page.waitForSelector('.mc-card[data-pid="jei"]');
    await checkPage(t, page, "导出整合包第2步（选模组）");

    await page.tap('.mc-card[data-pid="jei"]');
    await page.waitForSelector('.mc-crow[data-rk="mr:jei"]');
    await t.until(async () => (await page.getAttribute(".tb-nav .wbtn-next", "aria-disabled")) !== "true", "选了模组后下一步解锁");
    await checkPage(t, page, "导出整合包第2步（已选 JEI）");

    await page.tap(".tb-nav .wbtn-next");
    await page.waitForSelector(".tb-mp3");
    await page.waitForSelector('#mp-flist .tb-frow:not(.is-skel)');
    await checkPage(t, page, "导出整合包第3步（确认清单）");
  },

  "窄屏·工具箱·转服务端包：局域网能用的部分（上传分析、改分类、开服验证、生成下载）走得通，每步都排得下": async t => {
    const page = await openNarrow(t, "#/toolbox/serverpack");
    await page.waitForSelector(".tb-sp1");
    await page.locator('.tb-sp1 input[type="file"]').setInputFiles({ name: "窄屏包.mrpack", mimeType: "application/zip", buffer: Buffer.from("PK\x05\x06" + "\x00".repeat(18)) });
    await page.waitForSelector(".tb-sp2", { timeout: 15000 });
    await checkPage(t, page, "转服务端包第2步（三栏分类）");

    // 把 JEI 改成禁用，再走下一步
    await page.tap('.tb-sprow[data-file="jei-1.20.1-15.3.0.jar"] .k-sw');
    await page.waitForSelector('.tb-sprow[data-file="jei-1.20.1-15.3.0.jar"].is-off');
    await page.tap(".tb-nav .wbtn-next");
    await page.waitForSelector(".tb-sp3");
    await checkPage(t, page, "转服务端包第3步（验证设置）");

    // 同意 EULA 开始验证，等出结果
    await page.tap("#sp-eula .k-sw");
    await t.until(async () => (await page.getAttribute(".tb-nav .wbtn-next", "aria-disabled")) !== "true", "同意 EULA 后开始验证解锁");
    await page.tap(".tb-nav .wbtn-next");
    await page.waitForSelector(".tb-spres.is-ok", { timeout: 15000 });
    await checkPage(t, page, "转服务端包第3步（验证通过）");

    // 第 4 步：生成并下载（局域网上存文件夹与直接导入是灰的，照样量一遍）
    await page.tap(".tb-nav .wbtn-next");
    await page.waitForSelector(".tb-sp4");
    await checkPage(t, page, "转服务端包第4步");
    await page.tap(".tb-nav .wbtn-next");
    await page.waitForSelector(".tb-sp4 .tb-res-fn", { timeout: 15000 });
    await checkPage(t, page, "转服务端包第4步（生成结果）");
  },

  "窄屏·引导页：长协议能滚到底看完，同意协议那一步走得通，两种手机上都排得下": async t => {
    for (const v of PHONES) {
      const where = `（${v.width}×${v.height}）`;
      const page = await openNarrow(t, "#/", {
        viewport: v,
        local: true,
        state: { onboarded: false, stage5: { tosVersion: 0 } },
      });
      // 引导页挂上节点两帧后才开始浮入。提前查动画可能一条都没有。
      await page.waitForSelector(".wl-pg:not(.is-hide) .wl-tx");
      await waitForMotion(page, ".wl-nav");
      const nav = page.locator(".wl-nav");
      const buttons = await nav.boundingBox();
      t.ok(buttons.y >= 0 && buttons.y + buttons.height <= v.height + 1, "打开时可以直接拒绝" + where);
      await checkPage(t, page, "引导页（协议与下载源）" + where);
      const atEnd = await page.evaluate(() => {
        const pg = document.querySelector(".wl-page");
        pg.scrollTop = pg.scrollHeight;
        const tx = document.querySelector(".wl-tx");
        const pr = pg.getBoundingClientRect(), tr = tx.getBoundingClientRect();
        return { scrolled: pg.scrollTop > 0, txBottomVisible: tr.bottom <= pr.bottom + 1 && tr.top < pr.bottom };
      });
      t.eq(await nav.boundingBox(), buttons, "协议滚动时操作区不移动" + where);
      t.ok(atEnd.scrolled && atEnd.txBottomVisible, "协议正文滚到底后能看到最后一行" + where + JSON.stringify(atEnd));

      // 同意协议那一步：勾上同意，主键亮起，点完进首页
      await page.tap(".wl-agree .k-sw");
      t.eq(await page.getAttribute('[data-wl="next"]', "aria-disabled"), "false", "同意后主键可用" + where);
      await checkPage(t, page, "引导页（已同意）" + where);
      await page.tap('[data-wl="next"]');
      await page.waitForSelector("#dock:not([hidden])", { timeout: 8000 });
      t.ok(true, "点「同意并开始使用」进了首页" + where);
    }
  },

  "窄屏·引导页·搬家建议卡：当前位置与移动到上下排、三步与底下键都排得下": async t => {
    const page = await openNarrow(t, "#/", {
      local: true,
      state: {
        onboarded: false,
        stage5: {
          tosVersion: 0,
          relocate: {
            shouldSuggest: true, loc: "downloads",
            currentDir: "C:\\Users\\demo\\Downloads\\MineDeck", destDir: "C:\\MineDeck",
            dd: "low", dFreeBytes: 6 * 1024 * 1024 * 1024,
          },
        },
      },
    });
    await page.waitForSelector(".wl-agree");
    await page.tap(".wl-agree .k-sw");
    await page.tap('[data-wl="next"]');
    await page.waitForSelector(".wl-mvc");
    await checkPage(t, page, "引导页·搬家建议卡");
    // 一栏往下读得通：现在在哪、为什么不好，箭头，移到哪
    const order = await page.$eval(".wl-mvc", box => [...box.children].filter(el => el.getClientRects().length)
      .sort((a, b) => a.getBoundingClientRect().top - b.getBoundingClientRect().top)
      .map(el => el.classList.contains("wl-arr") ? "↓" : el.textContent.replace(/\s+/g, "").slice(0, 32)));
    t.eq([order[0], order[1].includes("Downloads"), order[3], order[4], order[5].includes("Downloads")], ["当前位置", true, "↓", "移动到", false], "从上到下：" + order.join(" | "));
    t.ok(order[2].includes("下载"), "提醒跟在当前位置下面：" + order[2]);
    // 「留在这里」走得通：写配置进首页
    await page.waitForSelector('[data-wl="stay"]:not(.is-off)');
    await page.tap('[data-wl="stay"]');
    await page.waitForSelector("#dock:not([hidden])", { timeout: 8000 });
    t.eq(await page.evaluate(() => location.hash), "#/", "点「留在这里」进了首页");
  },

  "窄屏·工具箱·皮肤包：手机横过来，「从服务器读取」和选槽位的浮层都在屏幕里、能滚到最后一项": async t => {
    const page = await openNarrow(t, "#/toolbox/skin", { viewport: LANDSCAPE });
    await page.waitForSelector(".tb-skp");
    await page.locator(".tb-set .k-seg-opt", { hasText: "按顺序" }).tap();
    await page.waitForSelector(".tb-slotw button");
    for (const anchor of [".tb-slotw button", 'button:has-text("从服务器读取")']) {
      for (const block of ["center", "start", "end"]) {
        await page.locator(anchor).first().evaluate((el, b) => el.scrollIntoView({ block: b }), block);
        await page.waitForTimeout(120);
        await page.locator(anchor).first().evaluate(el => el.click());
        await page.waitForSelector(".tb-pop");
        await page.waitForTimeout(250);
        const r = await page.$eval(".tb-pop", el => { const b = el.getBoundingClientRect(); return [Math.round(b.top), Math.round(b.bottom), innerHeight]; });
        t.ok(r[0] >= 0 && r[1] <= r[2], `${anchor} 滚到 ${block}：整块在屏幕里 ${r}`);
        const last = page.locator(".tb-pop button").last();
        await last.scrollIntoViewIfNeeded();
        const b = await last.boundingBox();
        t.ok(b.y >= r[0] - 1 && b.y + b.height <= r[1] + 1, `${anchor} 滚得到最后一项：${JSON.stringify(b)}`);
        await page.keyboard.press("Escape");
        await page.waitForSelector(".tb-pop", { state: "detached" });
      }
    }
  },
};
