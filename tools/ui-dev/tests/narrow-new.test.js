// 窄屏（手机）下新建向导（#/new）与四条导入路（#/import/modpack | map | transfer | adopt）的用例。
// 每页两种手机都量（checkPage 连滚到底一起量）；向导选玩法、选核心、选版本后一路点「下一步」走到第四步并点
// 「创建服务器」，每一步都量一遍；四条导入路各走到有内容的步骤量一遍；局域网设备上做不了的看它灰着、点了说得出原因。
//
// 用例里放过的毛病（都在改动清单外的共用文件里，等主会话改，汇报里列着）：
//   - 外壳向导底栏的步骤小点 .wnav-dot 只有 8×8，窄屏里按不到（shell.css 归主会话）；
//   - 向导第二步 parts/mod-cart、第四步 parts/net-panel 内部的排法（parts/ 各自的样式表归别人改）：
//     checkPartStep 把 .mc-root / .np-root 里面的元素（以及被它们切掉、压住的）挑出来只记数不算失败。
"use strict";
const { PHONES, openNarrow, audit, checkPage } = require("./narrow");

const IGNORE_DOTS = /太小 button\.wnav-dot/;

const rects = (page, sel) => page.$$eval(sel, els => els.map(el => {
  const r = el.getBoundingClientRect();
  return [Math.round(r.left), Math.round(r.top), Math.round(r.width), Math.round(r.height)];
}));

// 两两一排：前两个同一行、后两个同一行且在下面，每行两个的左边缘不同
const twoPerRow = rows => rows.length === 4 &&
  rows[0][1] === rows[1][1] && rows[2][1] === rows[3][1] && rows[2][1] > rows[0][1] &&
  rows[0][0] < rows[1][0] && rows[2][0] < rows[3][0];

const tipText = page => page.evaluate(() => {
  const el = document.querySelector("#tips .k-tip.is-on");
  return el ? el.textContent : "";
});

// 量一个里面套着别人部件的步骤（向导第 2、4 步、导入的联机步）：照 audit 量、滚到底再量一遍，
// 但把部件内部的毛病挑出来只打 log 不算失败。判断分两路：元素自己在 .mc-root / .np-root 里面（按 audit 同款
// 名字精确匹配），或报的详情里点名了部件的类（被 .mc-… 切掉、被 .np-… 压住）。
async function checkPartStep(t, page, title) {
  const v = page.viewportSize();
  const where = `${title}（${v.width}×${v.height}）`;
  const PART_DETAIL = /\.(mc|np)-[\w-]/;
  const snap = async () => {
    const names = await page.evaluate(() => {
      const name = el => {
        const cls = typeof el.className === "string" && el.className.trim() ? "." + el.className.trim().split(/\s+/).join(".") : "";
        const txt = (el.getAttribute("aria-label") || el.textContent || "").replace(/\s+/g, " ").trim().slice(0, 24);
        return el.tagName.toLowerCase() + (el.id ? "#" + el.id : "") + cls + (txt ? `「${txt}」` : "");
      };
      const out = [];
      for (const root of document.querySelectorAll(".mc-root, .np-root")) {
        for (const el of root.querySelectorAll("*")) out.push(name(el));
      }
      return out;
    });
    const set = new Set(names);
    const mine = [], parts = [];
    for (const x of await audit(page)) {
      if (IGNORE_DOTS.test(`${x.kind} ${x.what}`)) continue;
      if (set.has(x.what) || PART_DETAIL.test(x.what) || PART_DETAIL.test(x.detail)) parts.push(x);
      else mine.push(x);
    }
    return { mine, parts };
  };
  const show = list => list.map(x => `  ${x.kind}  ${x.what}  ${x.detail}`).join("\n");
  const log = (when, parts) => {
    if (!parts.length) return;
    const head = parts.slice(0, 6).map(x => `${x.kind} ${x.what}`).join("；");
    console.log(`  ${where}${when}部件内部 ${parts.length} 处（归 parts 样式表，不算本页）：${head}${parts.length > 6 ? "；…" : ""}`);
  };
  const first = await snap();
  t.ok(!first.mine.length, `${where}有 ${first.mine.length} 处排不下：\n${show(first.mine)}`);
  log("", first.parts);
  await page.evaluate(() => { const pg = document.querySelector("#pages > .pg:not([inert])"); pg.scrollTop = pg.scrollHeight; });
  await page.waitForTimeout(80);
  const second = await snap();
  t.ok(!second.mine.length, `${where}滚到底以后有 ${second.mine.length} 处排不下：\n${show(second.mine)}`);
  log("滚到底后", second.parts);
}

module.exports = {
  "窄屏·新建向导：两种手机上四步都排得下，选玩法、选核心、选版本后一路点到「创建服务器」": async t => {
    for (const v of PHONES) {
      const where = `（${v.width}×${v.height}）`;
      const page = await openNarrow(t, "#/new", { viewport: v });
      await page.waitForSelector(".s3-vrow.is-on");

      // 第一步的排法：四类玩法两两一排；核心列表、版本列表依次往下，核心介绍在列表下面；四颗导入入口两两一排
      const plays = await rects(page, ".s3-play");
      t.ok(twoPerRow(plays), "四类玩法两两一排" + where + JSON.stringify(plays));
      const tops = await page.evaluate(() => [".s3-corecol", ".s3-vercol", ".s3-intro"]
        .map(s => Math.round(document.querySelector(s).getBoundingClientRect().top)));
      t.ok(tops[0] < tops[1] && tops[1] < tops[2], "核心、版本依次往下，核心介绍在最后" + where + JSON.stringify(tops));
      const alts = await rects(page, ".s3-alt-link");
      t.ok(twoPerRow(alts), "四颗导入入口两两一排" + where + JSON.stringify(alts));
      await checkPage(t, page, "新建第1步" + where, { ignore: IGNORE_DOTS });

      // 选玩法（模组）、选核心（Fabric）、选版本（点另一行）
      await page.tap('.s3-play[data-play="mod"]');
      await page.waitForSelector('[data-core-pick="fabric"]');
      await page.tap('[data-core-pick="fabric"]');
      await page.waitForSelector(".s3-vrow.is-on");
      await page.tap(".s3-vrow:not(.is-on):not(.is-dis) >> nth=0");
      await page.waitForTimeout(150);
      t.eq(await page.$$eval(".s3-vrow.is-on", els => els.length), 1, "选了版本以后只有一行选中" + where);
      await checkPage(t, page, "新建第1步（选过玩法核心版本）" + where, { ignore: IGNORE_DOTS });

      // 第 2 步：待装清单（parts/mod-cart 内部归别人改，这里只量外框）
      await page.tap("#wnav .wbtn-next");
      await page.waitForSelector(".mc-card");
      await page.waitForTimeout(600);
      await checkPartStep(t, page, "新建第2步（待装清单）");

      // 第 3 步：配置服务器参数（名字按屏宽取一个，两种手机跑在同一个仿真后端上，避免重名拦下一步）
      await page.tap("#wnav .wbtn-next");
      await page.waitForSelector(".s3-cov");
      await page.fill(".s3-ie.is-title", `窄屏向导服${v.width}`);
      await page.waitForTimeout(300);
      await checkPage(t, page, "新建第3步（配置参数）" + where, { ignore: IGNORE_DOTS });
      await page.tap("#nw-eula .k-sw");

      // 第 4 步：配置联机与访问（parts/net-panel 内部归别人改）
      await page.tap("#wnav .wbtn-next");
      await page.waitForSelector(".np-root");
      await page.waitForTimeout(600);
      await checkPartStep(t, page, "新建第4步（联机与访问）");

      // 点「创建服务器」走到任务页
      await page.tap("#wnav .wbtn-next");
      await t.until(() => page.evaluate(() => location.hash.startsWith("#/task/")), "点「创建服务器」进任务页" + where);
    }
  },

  "窄屏·四条导入路第一步：两种手机上都排得下": async t => {
    for (const v of PHONES) {
      const where = `（${v.width}×${v.height}）`;
      for (const [hash, name, sel] of [
        ["#/import/modpack", "导入整合包", ".imp-dz"],
        ["#/import/map", "导入地图", ".imp-dz"],
        ["#/import/transfer", "导入交接包", ".imp-dz"],
        ["#/import/adopt", "接管本地服", "#imp-adopt-path"],
      ]) {
        const page = await openNarrow(t, hash, { viewport: v });
        await page.waitForSelector(sel);
        await page.waitForTimeout(200);
        await checkPage(t, page, name + "第1步" + where, { ignore: IGNORE_DOTS });
      }
    }
  },

  "窄屏·导入整合包：远程管理员上传后，识别结果、配置参数、联机与访问三步都排得下": async t => {
    for (const v of PHONES) {
      const where = `（${v.width}×${v.height}）`;
      const page = await openNarrow(t, "#/import/modpack", { viewport: v, state: { headless: true } });
      await page.waitForSelector(".imp-dz");
      await page.setInputFiles('input[type="file"]', {
        name: "ready-server.zip", mimeType: "application/zip", buffer: Buffer.from("PK\x03\x04srv"),
      });
      await page.waitForSelector(".imp-cov");
      await page.waitForTimeout(300);
      await checkPage(t, page, "整合包第1步（识别完）" + where, { ignore: IGNORE_DOTS });

      await page.tap("#wnav .wbtn-next");
      await page.waitForSelector(".s3-cov");
      await page.waitForTimeout(300);
      await checkPage(t, page, "整合包第2步（配置参数）" + where, { ignore: IGNORE_DOTS });

      await page.tap("#wnav .wbtn-next");
      await page.waitForSelector(".np-root");
      await page.waitForTimeout(600);
      await checkPartStep(t, page, "整合包第3步（联机与访问）");
    }
  },

  "窄屏·导入地图：上传压缩包后识别结果与选核心两步排得下；本机打开的启动器存档列表排得下": async t => {
    for (const v of PHONES) {
      const where = `（${v.width}×${v.height}）`;
      const page = await openNarrow(t, "#/import/map", { viewport: v });
      await page.waitForSelector(".imp-dz");
      await page.setInputFiles('input[type="file"]', {
        name: "SkyCity.zip", mimeType: "application/zip", buffer: Buffer.from("PK\x03\x04map"),
      });
      await page.waitForSelector(".imp-cov");
      await page.waitForTimeout(300);
      await checkPage(t, page, "地图第1步（识别完）" + where, { ignore: IGNORE_DOTS });

      await page.tap("#wnav .wbtn-next");
      await page.waitForSelector(".s3-vrow.is-on");
      // 等核对条出结果（版本完全匹配那句、要确认的开关，或核对失败的重试）
      await page.waitForSelector("#imp-map-chk .imp-nt, #imp-map-chk .k-sw-row, #imp-map-chk .imp-mchk-bad");
      await page.waitForTimeout(300);
      await checkPage(t, page, "地图第2步（选核心）" + where, { ignore: IGNORE_DOTS });
    }

    // 启动器存档列表只有本机打开得了（local: true），列表行是一行四列改成两行的那处
    for (const v of PHONES) {
      const where = `（${v.width}×${v.height}）`;
      const page = await openNarrow(t, "#/import/map", { viewport: v, local: true });
      await page.waitForSelector("#imp-map-launchers");
      await page.tap("#imp-map-launchers");
      await page.waitForSelector("#imp-launcher-list .imp-svr");
      await page.waitForTimeout(300);
      await checkPage(t, page, "地图启动器存档列表" + where, { ignore: IGNORE_DOTS });
    }
  },

  "窄屏·导入交接包：识别结果与配置参数（Java 列表）两步都排得下": async t => {
    for (const v of PHONES) {
      const where = `（${v.width}×${v.height}）`;
      const page = await openNarrow(t, "#/import/transfer", { viewport: v });
      await page.waitForSelector(".imp-dz");
      await page.setInputFiles('input[type="file"]', {
        name: "handover.mdpack", mimeType: "application/zip", buffer: Buffer.from("PK\x03\x04tr"),
      });
      await page.waitForSelector("#imp-tr-addons");
      await page.waitForTimeout(300);
      await checkPage(t, page, "交接包第1步（识别完）" + where, { ignore: IGNORE_DOTS });

      await page.tap("#wnav .wbtn-next");
      await page.waitForSelector(".imp-jrow");
      await page.waitForTimeout(300);
      await checkPage(t, page, "交接包第2步（配置参数）" + where, { ignore: IGNORE_DOTS });
    }
  },

  "窄屏·接管本地服：远程管理员扫描 imports 下的文件夹后两步排得下，展开「识别有误？更改」与版本下拉也排得下": async t => {
    for (const v of PHONES) {
      const where = `（${v.width}×${v.height}）`;
      const page = await openNarrow(t, "#/import/adopt", { viewport: v, state: { headless: true } });
      await page.waitForSelector("#imp-adopt-path");
      await page.fill("#imp-adopt-path", "imports/MyServer");
      await page.tap("#imp-adopt-scan-btn");
      await page.waitForSelector(".imp-cov");
      await page.waitForTimeout(300);
      await checkPage(t, page, "接管第1步（识别完）" + where, { ignore: IGNORE_DOTS });

      // 展开紧凑核心编辑器（芯片 + 版本组合框）
      await page.tap("#imp-adopt-edit-core");
      await page.waitForSelector(".s3-cchip");
      await page.waitForTimeout(200);
      await checkPage(t, page, "接管第1步（展开改核心）" + where, { ignore: IGNORE_DOTS });

      // 版本下拉菜单：弹层在屏幕里；列表自己滚，只量当前看得见的项（被列表裁掉的滚一下就出来，不算压住）
      await page.tap(".s3-vcb-btn");
      await page.waitForSelector(".s3-vdm");
      await page.waitForTimeout(250);
      const menu = await page.evaluate(() => {
        const el = document.querySelector(".s3-vdm");
        if (!el) return { err: "菜单没打开" };
        const W = document.documentElement.clientWidth, H = document.documentElement.clientHeight;
        const mr = el.getBoundingClientRect();
        const out = [];
        if (mr.left < -1 || mr.right > W + 1 || mr.top < -1 || mr.bottom > H + 1) {
          out.push(`菜单越界 [${Math.round(mr.left)},${Math.round(mr.top)},${Math.round(mr.right)},${Math.round(mr.bottom)}]，屏 ${W}×${H}`);
        }
        const list = el.querySelector(".s3-vdm-list");
        const lr = list.getBoundingClientRect();
        let n = 0;
        for (const item of list.querySelectorAll(".s3-vit")) {
          n++;
          const r = item.getBoundingClientRect();
          const x = r.left + r.width / 2, y = r.top + r.height / 2;
          if (y < lr.top || y > lr.bottom) continue; // 被列表自己裁掉的，滚一下就出来
          if (r.height < 29.5) out.push(`项太小「${item.textContent}」${Math.round(r.height)} 高`);
          const hit = document.elementFromPoint(x, y);
          if (hit && hit !== item && !item.contains(hit) && !hit.contains(item)) {
            out.push(`压住「${item.textContent}」：正中间点到的是 ${hit.tagName}.${typeof hit.className === "string" ? hit.className : ""}`);
          }
        }
        return { out, n };
      });
      t.eq(menu.err, undefined, "版本下拉菜单" + where);
      t.ok(menu.n > 5, "版本下拉菜单有内容" + where);
      t.eq(menu.out, [], "版本下拉菜单" + where);
      await page.keyboard.press("Escape");

      await page.tap("#wnav .wbtn-next");
      await page.waitForSelector("#imp-port");
      await page.waitForTimeout(300);
      await checkPage(t, page, "接管第2步（配置参数）" + where, { ignore: IGNORE_DOTS });
    }
  },

  "窄屏·局域网设备上做不了的几条：灰着、点了说得出原因": async t => {
    // 整合包：拖放区被「仅本机」拦着（aria-disabled，点不动照样要点出原因，所以 force）
    let page = await openNarrow(t, "#/import/modpack");
    await page.waitForSelector(".imp-dz");
    t.eq(await page.getAttribute(".imp-dz", "aria-disabled"), "true", "整合包拖放区在局域网设备上应灰着");
    await page.tap(".imp-dz", { force: true });
    await t.until(async () => (await tipText(page)).includes("仅支持在本机操作"), "点拖放区弹出「仅支持在本机操作」");

    // 地图：路径框禁用，「从启动器中查找」灰着，点它弹出原因
    page = await openNarrow(t, "#/import/map");
    await page.waitForSelector("#imp-map-launchers");
    t.ok(await page.$eval("#imp-map-path", el => el.disabled), "地图路径框在局域网设备上应禁用");
    t.eq(await page.getAttribute("#imp-map-launchers", "aria-disabled"), "true", "「从启动器中查找」应灰着");
    await page.tap("#imp-map-launchers", { force: true });
    await t.until(async () => (await tipText(page)).includes("仅支持在本机操作"), "点「从启动器中查找」弹出原因");

    // 接管：路径框与「识别」键禁用；点选文件夹的大块弹出 toast 说原因
    page = await openNarrow(t, "#/import/adopt");
    await page.waitForSelector("#imp-adopt-path");
    t.ok(await page.$eval("#imp-adopt-path", el => el.disabled), "接管路径框在局域网设备上应禁用");
    t.ok(await page.$eval("#imp-adopt-scan-btn", el => el.disabled), "「识别」键应禁用");
    await page.tap("#imp-adopt-pick");
    await t.until(() => page.evaluate(() => {
      const box = document.querySelector("#toasts");
      return !!box && box.textContent.includes("仅支持在本机操作");
    }), "点选文件夹的大块弹出「仅支持在本机操作」");
  },
};
