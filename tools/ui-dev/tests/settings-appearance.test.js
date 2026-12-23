// 全局设置外壳（分类、别名、新版本小点）与「外观」页（主题/方案/强调色、壁纸上传与移除、卡片透明度、三个界面开关）。
"use strict";

// 合法的 1×1 PNG 像素字节（通过后端魔数校验）
const PNG_1X1 = Buffer.from(
  "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+X2dIAAAAASUVORK5CYII=",
  "base64",
);

module.exports = {
  "设置外壳：分类（本机窗口九类）、旧地址别名、新版本小点与外观页主题/方案/强调色即时切换": async t => {
    await t.state({ startupUpdate: { tag: "v3.4.0", notes: "修复与改进", channel: "stable" } });
    const page = await t.open("#/tunnels", { host: true, theme: "dark" });
    await page.waitForSelector(".st-nav");

    t.eq(await page.evaluate(() => location.hash), "#/settings/tunnels", "#/tunnels 别名应落到 #/settings/tunnels");
    const nav = await page.evaluate(() => ({
      ids: [...document.querySelectorAll(".st-nav-item")].map(b => b.dataset.sec),
      labels: [...document.querySelectorAll(".st-nav-item")].map(b => b.textContent.trim()),
      dotVisible: !document.querySelector(".st-nav-dot")?.hidden,
    }));
    // 本机 Windows 窗口里多一类「云服务器」，排在「手机远程管理」后面（12-19；Linux 和局域网设备上仍是八类，见 settings-cloud.test.js）
    t.eq(nav.ids, ["tunnels", "download", "java", "storage", "ai", "remote", "cloud", "appearance", "about"], "分类顺序");
    t.eq(nav.labels, ["内网穿透", "下载与网络", "Java 运行时", "存储位置", "AI（可选）", "手机远程管理", "云服务器", "外观", "关于与其他"], "分类名称");
    t.eq(nav.dotVisible, true, "有新版本提示时「关于与其他」应亮小点");

    // 老别名 startup / notify 落到 about
    await page.evaluate(() => { location.hash = "#/settings/startup"; });
    await t.until(() => page.evaluate(() => location.hash === "#/settings/about"), "startup 别名应转到 about");
    await page.evaluate(() => { location.hash = "#/settings/notify"; });
    await t.until(() => page.evaluate(() => location.hash === "#/settings/about"), "notify 别名应转到 about");

    // 缺少分类、无效分类与 downloads 别名：原地规范且不白屏、无页面报错
    for (const [raw, wantSec] of [["#/settings", "tunnels"], ["#/settings/xxx", "tunnels"], ["#/settings/downloads", "download"]]) {
      await page.goto(t.url("/next/" + raw));
      await t.until(() => page.evaluate(sec => {
        const on = document.querySelector(".st-nav-item.is-on");
        const cp = document.querySelector(".st-cp");
        return location.hash === "#/settings/" + sec && on?.dataset.sec === sec && cp && cp.children.length > 0;
      }, wantSec), `${raw} 应正常落到 #/settings/${wantSec} 并渲染内容`);
    }

    // 切到外观页
    await page.click('.st-nav-item[data-sec="appearance"]');
    await page.waitForSelector(".sa");
    t.eq(await page.$$eval(".sa-sc", els => els.length), 7, "应渲染全部 7 套配色方案卡");
    t.eq(await page.$$eval(".sa-sw", els => els.length), 8, "应渲染全部 8 个强调色色块");

    // 切换浅色、nord 方案、blue 强调色
    await page.click('.sa [data-mode="light"]');
    await page.click('.sa [data-pick="nord"]');
    await page.click('.sa [data-acc="blue"]');
    const ap = await page.evaluate(() => ({
      theme: document.documentElement.dataset.theme,
      pref: document.documentElement.dataset.themePref,
      scheme: document.documentElement.dataset.scheme,
      accent: document.documentElement.dataset.accent,
      ls: [localStorage.getItem("amh_theme"), localStorage.getItem("amh_scheme"), localStorage.getItem("amh_accent")],
      pvTheme: document.querySelector(".sa-pv")?.dataset.theme,
      pvAccent: document.querySelector(".sa-pv")?.dataset.accent,
    }));
    t.eq(ap, {
      theme: "light",
      pref: "light",
      scheme: "nord",
      accent: "blue",
      ls: ["light", "nord", "blue"],
      pvTheme: "light",
      pvAccent: "blue",
    }, "外观选项应立即生效并同步缩略卡与 localStorage");
  },

  "外观页壁纸上传与移除（B5-17）、卡片透明度（弹窗实底）与局域网只读拦停": async t => {
    const page = await t.open("#/settings/appearance", { theme: "dark" });
    await page.waitForSelector(".sa");

    // 未选背景图时，点卡片透明度应触发条件未满足反馈（背景图框标红 + 弹出原因）
    await page.click(".sa-cardf .sa-seg", { force: true });
    await t.until(() => page.evaluate(() => document.querySelector(".sa-bg")?.classList.contains("k-held-bad")), "未选背景图时点卡片透明度应标红背景图框");

    // 通过隐藏的 <input type="file"> 上传真实 PNG
    await page.setInputFiles('.sa input[type="file"]', {
      name: "sunset.png",
      mimeType: "image/png",
      buffer: PNG_1X1,
    });
    await t.until(() => page.evaluate(() => document.body.classList.contains("has-bg")), "上传壁纸后 body 应立即铺上 has-bg");
    const upName = await page.evaluate(() => localStorage.getItem("amh_bg"));
    t.ok(!!upName && upName.endsWith(".png"), "localStorage 应记住上传的壁纸文件名：" + upName);

    // 切到 30% 透明：body 挂 data-card-alpha="30"，且 #dialogs 的 --surface 仍为不透明
    await page.click('.sa [data-card="30"]');
    const alphaState = await page.evaluate(() => ({
      attr: document.body.dataset.cardAlpha,
      ls: localStorage.getItem("amh_card_alpha"),
      bodySurf: getComputedStyle(document.body).getPropertyValue("--surface").trim(),
      dlgSurf: getComputedStyle(document.getElementById("dialogs")).getPropertyValue("--surface").trim(),
      rootSurfO: getComputedStyle(document.documentElement).getPropertyValue("--surface-o").trim(),
    }));
    t.eq([alphaState.attr, alphaState.ls], ["30", "30"], "卡片透明度应落到 body 与 localStorage");
    t.ok(alphaState.bodySurf !== alphaState.dlgSurf, "铺着壁纸时 body 面板底色应与实底弹窗区分");
    t.eq(alphaState.dlgSurf, alphaState.rootSurfO, "弹窗容器应还原为不透明底色");

    // 点右上角 × 移除背景图并调用 DELETE /api/bg/{name}
    let deletedPath = "";
    await page.route("**/api/bg/*", r => {
      if (r.request().method() === "DELETE") deletedPath = new URL(r.request().url()).pathname;
      return r.continue();
    });
    await page.click('[data-sa="bgx"]');
    await t.until(() => page.evaluate(() => !document.body.classList.contains("has-bg")), "点 × 应立即撤掉壁纸");
    await t.until(() => deletedPath.startsWith("/api/bg/"), "移除上传的壁纸应调用 DELETE /api/bg/{name}");
    t.eq(await page.evaluate(() => localStorage.getItem("amh_bg")), null, "移除后清空 amh_bg");

    // 局域网浏览时背景图框置灰不可上传
    await t.state({ local: false });
    await page.reload();
    await page.waitForSelector(".sa");
    t.eq(await page.getAttribute(".sa-bg", "aria-disabled"), "true", "局域网下背景图选择应禁用");
  },

  "外观页换背景图：再上传新图自动删除上一张自己上传的，手动放入 bg/ 的旧图不删": async t => {
    await t.state({ stage5: { bgImages: ["manual.png"] } });
    const page = await t.open("#/settings/appearance", { theme: "dark" });
    await page.waitForSelector(".sa");

    // 先手动标记当前用的是手动放入的图（amh_bg_uploaded 未设），再上传 first.png：manual.png 不应被删
    await page.evaluate(() => {
      localStorage.setItem("amh_bg", "manual.png");
      localStorage.removeItem("amh_bg_uploaded");
    });
    await page.reload();
    await page.waitForSelector(".sa");

    await page.setInputFiles('.sa input[type="file"]', {
      name: "first.png",
      mimeType: "image/png",
      buffer: PNG_1X1,
    });
    await t.until(() => page.evaluate(() => localStorage.getItem("amh_bg") === "first.png"), "第一次上传应切换为 first.png");
    await page.waitForTimeout(150);
    t.ok(t.mock.state.stage5.bgImages.includes("manual.png"), "手动放入的 manual.png 不应被删除");

    // 再上传 second.png：上一张自己上传的 first.png 应被自动删除，manual.png 仍保留
    await page.setInputFiles('.sa input[type="file"]', {
      name: "second.png",
      mimeType: "image/png",
      buffer: PNG_1X1,
    });
    await t.until(() => page.evaluate(() => localStorage.getItem("amh_bg") === "second.png"), "第二次上传应切换为 second.png");
    await t.until(() => !t.mock.state.stage5.bgImages.includes("first.png"), "再上传新图后应自动删除上一张自己上传的 first.png");
    t.ok(t.mock.state.stage5.bgImages.includes("second.png") && t.mock.state.stage5.bgImages.includes("manual.png"), "bgImages 应保留 second.png 与手动放入的 manual.png");
  },

  "外观页三个开关：爱心跳动、赞赏标签与底部导航 AI 助手即时联动": async t => {
    const page = await t.open("#/settings/appearance", { theme: "dark" });
    await page.waitForSelector(".sa");
    t.eq(await page.evaluate(() => document.querySelector('#dock [data-dock="ai"]').hidden), false, "默认显示 AI 助手按钮");

    await page.click('[data-tg="heart"]');
    await page.click('[data-tg="label"]');
    await page.click('[data-tg="ai"]');
    const res = await page.evaluate(() => ({
      heart: localStorage.getItem("amh_heart_hop"),
      label: localStorage.getItem("amh_donate_tip_off"),
      ai: localStorage.getItem("amh_dock_ai"),
      dockAiHidden: document.querySelector('#dock [data-dock="ai"]').hidden,
    }));
    t.eq(res, { heart: "0", label: "1", ai: "0", dockAiHidden: true }, "关闭三项开关应写入对应键并立即隐藏胶囊 AI 入口");

    // 重新开启 AI 开关 -> 胶囊 AI 入口恢复
    await page.click('[data-tg="ai"]');
    t.eq(await page.evaluate(() => document.querySelector('#dock [data-dock="ai"]').hidden), false, "重新开启应恢复胶囊 AI 入口");
  },
};
