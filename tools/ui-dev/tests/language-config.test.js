"use strict";

const { scenes, visit, openScene, settle } = require("../scenes");
const { leaks } = require("./pseudo");
const { checkLayout } = require("./language-layout");

const config = scenes("^new/config$")[0];
const next = "#wnav .wbtn-next";

async function enterMemory(page, text) {
  const input = page.locator(".mg-step-wrap .k-step-in");
  await page.click(".mg-step-wrap .k-step-val");
  await input.fill(text);
  await input.press("Enter");
  await input.waitFor({ state: "detached" });
}

module.exports = {
  "配置和白名单的伪语言覆盖表单、提示、读屏、权限与旧版响应": async t => {
    for (const scene of scenes("^new/(config.*|invalid|access.*)$")) {
      await visit(t.browser, scene, { lang: "pseudo" }, async p => {
        t.eq(await leaks(p, ".s3-page, #wnav, #toasts .k-toast", scene.allow), [], scene.id);
        t.eq(await p.evaluate(() => window.__mdLanguageTest.misses), [], scene.id);
      });
    }
  },

  "外语桌面界面里，内存数值正在编辑时点加减键仍然生效": async t => {
    for (const lang of ["en", "de", "ja"]) {
      await visit(t.browser, config, { lang, width: 1280 }, async p => {
        const now = async () => +(await p.getAttribute(".mg-bar", "aria-valuenow"));
        for (const [sel, step] of [[".mg-step-wrap .k-btn-ico:first-child", -512], [".mg-step-wrap .k-btn-ico:last-child", 512]]) {
          await p.click('[data-val="4096"]');
          await p.click(".mg-step-wrap .k-step-val");
          await p.waitForSelector(".mg-step-wrap .k-step-in");
          const idle = await p.locator(".mg-step-wrap").boundingBox();
          // 用真鼠标按下再松开：按下时编辑框失焦，按钮不能因此从指针下面移走。
          const box = await p.locator(sel).boundingBox();
          await p.mouse.move(box.x + box.width / 2, box.y + box.height / 2);
          await p.mouse.down();
          await p.mouse.up();
          await t.until(async () => await now() === 4096 + step, `${lang}：${step < 0 ? "减号" : "加号"}应生效，现为 ${await now()}`);
          t.eq((await p.locator(".mg-step-wrap").boundingBox()).width, idle.width, `${lang}：编辑前后步进框同宽`);
          await p.mouse.move(5, 5);
        }
      });
    }
  },

  "内存填错时提示里的上限不带分组符，原样输入可以提交": async t => {
    const scene = { ...config, state: { stage3: { availMb: 14500 } } };
    for (const lang of ["en", "de", "fr"]) {
      await visit(t.browser, scene, { lang }, async p => {
        await p.click(".mg-step-wrap .k-step-val");
        // 输入框替换数值键后，下一帧才派发指针移出，会收起已经弹出的提示。先移开指针，等它过去再提交。
        await p.mouse.move(5, 5);
        const edit = p.locator(".mg-step-wrap .k-step-in");
        await edit.fill("0");
        await settle(p);
        await edit.press("Enter");
        await p.waitForSelector(".mg-step-wrap .k-step.is-bad");
        const hint = await p.locator("#tips .k-tip.is-on").textContent();
        // 提示里最后一个带 MB 或 Mo 的数值就是上限，连同单位照抄。
        const limit = hint.match(/\d[\d.,\s]*(?:MB|Mo)/g).at(-1);
        t.eq(limit.replace(/\s/g, " "), lang === "fr" ? "14336 Mo" : "14336 MB", hint);
        await edit.fill(limit);
        await edit.press("Enter");
        await edit.waitFor({ state: "detached" });
        t.eq(await p.getAttribute(".mg-bar", "aria-valuenow"), "14336", lang);
        t.eq(await p.evaluate(() => window.__mdLanguageTest.misses), [], lang);
      });
    }
  },

  "法文内存接受本地单位和小数逗号，传给服务器的仍是原始字段和 MB 数值": async t => {
    const p = await openScene(t, config, { lang: "fr", width: 360 });
    t.eq(await p.inputValue(".s3-ie.is-title"), "Mon serveur Vanilla");
    t.eq(await p.inputValue(".s3-ie.is-sub"), "Serveur MineDeck · Venez jouer");
    t.ok((await p.textContent(".s3-path-tl")).endsWith("Mon-serveur-Vanilla"), "文件夹仍用原来的转换规则");
    await enterMemory(p, "3000 Mo");
    const value = p.locator(".mg-step-wrap .k-step-val");
    t.eq(await value.textContent(), "3 000 Mo");
    await value.click();
    const edit = p.locator(".k-step-in");
    t.eq(await edit.inputValue(), "3000 Mo", "编辑值不含分组符");
    await edit.fill("0,1 Go");
    // 输入框替换数值键后，下一帧才会派发指针移出。等这次切换完成再提交，
    // 并在绘制后检查提示，避免只读到随即被移出事件收起的那一帧。
    await settle(p);
    await edit.press("Enter");
    await p.waitForSelector(".k-step.is-bad");
    await settle(p);
    const hint = p.locator("#tips .k-tip.is-on").filter({ hasText: "512" });
    t.ok((await hint.textContent()).includes("0,5") && (await hint.textContent()).includes("Mo"), "错误范围按法语显示");
    await edit.fill("4,5 Go");
    await edit.press("Enter");
    t.eq(await value.textContent(), "4,5 Go");
    t.eq(await p.getAttribute(".mg-bar", "aria-valuenow"), "4608");
    t.eq(await p.getAttribute(".mg-bar", "aria-valuetext"), "4,5 Go");
    await p.click('[data-value="creative"]');
    await p.click("#nw-eula .k-sw");
    await p.click(next);
    await p.click(".s3-wt-wl .k-sw");
    await p.fill(".s3-wlin", "Alex Steve");
    await p.press(".s3-wlin", "Enter");
    await p.click('.s3-nchip[data-player="Alex"] button');
    t.eq(await p.evaluate(() => window.__mdLanguageTest.misses), []);
    await p.click(next);
    await p.waitForURL(/#\/task\//);
    const b = t.mock.state.lastCreate;
    t.eq([b.name, b.motd, b.gamemode, b.difficulty, b.xmxMb, b.whitelist, b.whitelistPlayers, b.eula],
      ["Mon serveur Vanilla", "Serveur MineDeck · Venez jouer", "creative", "easy", 4608, true, ["Steve"], true]);
  },

  "重新加载已提交的草稿时只更新未改动的默认值": async t => {
    for (const manual of [true, false]) {
      const p = await openScene(t, config, { lang: "de" });
      t.eq(await p.inputValue(".s3-ie.is-title"), "Mein Vanilla-Server");
      const name = "玩家 {core} & MineDeck";
      if (manual) {
        await p.fill(".s3-ie.is-title", name);
        await p.fill(".s3-ie.is-sub", "");
      }
      await p.click("#nw-eula .k-sw");
      await p.click(next);
      await p.waitForSelector(".s3-who");
      await p.click(next);
      await p.waitForURL(/#\/task\//);
      const saved = t.mock.state.lastCreate;
      const route = await p.evaluate(async () => {
        const { activateFormDraft } = await import("./js/parts/create/handoff.js");
        localStorage.amh_lang = "en";
        return activateFormDraft(decodeURIComponent(location.hash.split("/").pop()));
      });
      t.eq(route, "/new");
      await p.goto(t.url("/?i18n=1#/new"));
      await p.waitForSelector(".s3-who");
      await p.click("#wnav .wbtn-back");
      t.eq(await p.inputValue(".s3-ie.is-title"), manual ? name : "My Vanilla server");
      t.eq(await p.inputValue(".s3-ie.is-sub"), manual ? "" : "MineDeck server · Join us!");
      t.eq(saved.name, manual ? name : "Mein Vanilla-Server");
      t.eq(saved.motd, manual ? "MineDeck-Server" : "MineDeck-Server · Spiel mit!");
      t.eq(t.mock.state.lastCreate, saved, "没有重放提交");
    }
  },

  "旧草稿没有记录简介是否改过时保留当时的内容，没有简介才填当前语言的默认值": async t => {
    for (const [motd, want] of [["旧服务器，欢迎回来", "旧服务器，欢迎回来"], ["", ""], [undefined, "MineDeck server · Join us!"]]) {
      const state = { stepId: "config", core: "vanilla", mc: "1.21.4", name: "旧服务器", motd };
      const p = await t.open("#/new", { lang: "en", reducedMotion: "reduce", setup: ctx => ctx.addInitScript(draft => {
        sessionStorage.setItem("md_s3_handoff", draft);
      }, JSON.stringify({ pending: { route: "/new", state } })) });
      await p.waitForSelector(".s3-ie.is-sub");
      t.eq(await p.inputValue(".s3-ie.is-sub"), want, "简介");
      t.eq(await p.inputValue(".s3-ie.is-title"), "旧服务器", "名称");
    }
  },

  "端口冲突回到字段，使用后端消息中的进程和建议端口，旧响应仍显示原文": async t => {
    for (const scene of scenes("^new/config-(busy|reserved|legacy)$")) {
      await visit(t.browser, scene, { lang: "en", width: 320 }, async (p, c) => {
        const text = await p.textContent(".s3-g-port .s3-fld-note");
        t.ok(await p.locator("#nw-port:focus.is-bad").count(), "标红且聚焦");
        t.ok(text.includes("25676"), text);
        if (scene.name === "config-legacy") t.ok(text.includes("现在被别的程序占着"), text);
        else {
          t.ok(text.includes("such as 25") && !text.includes("25,"), text);
          t.ok(text.includes(scene.name === "config-busy" ? "java" : "system-reserved"), text);
        }
        t.eq(await p.evaluate(() => window.__mdLanguageTest.misses), [], scene.id);
        await p.fill("#nw-port", "25677");
        t.eq(await p.textContent(".s3-g-port .s3-fld-note"), "", "修改端口清掉过时的消息");
        t.ok(!c.mock.state.lastCreate, "没有创建服务器");
      });
    }
  },

  "外语桌面改端口时，没有提示就不改变端口框的宽度": async t => {
    const scene = { ...config, state: { otherPorts: { 25570: "java" } } };
    for (const lang of ["ja", "de"]) {
      await visit(t.browser, scene, { lang, width: 1280 }, async p => {
        const width = async selector => (await p.locator(selector).boundingBox()).width;
        const port = await width("#nw-port");
        await p.click("#nw-port");
        for (const value of ["", "2", "25571", "255710", "0"]) {
          await p.fill("#nw-port", value);
          t.eq(await width("#nw-port"), port, `${lang}：填「${value}」`);
          t.eq(await checkLayout(p, ".s3-lgrid"), [], `${lang}：填「${value}」`);
        }
        await p.fill("#nw-port", "25570");
        await p.locator("#nw-port").blur();
        await p.waitForSelector(".s3-g-port .s3-fld-note:not(:empty)");
        t.eq(await width("#nw-port"), await width(".s3-pathf"), lang + "：有提示时与路径平分一行");
      });
    }
  },

  "配置界面加载了表单校验、文件夹、端口和安装错误所需的词包": async t => {
    const p = await openScene(t, config, { lang: "en" });
    const actual = await p.evaluate(async () => {
      const { msgText } = await import("./js/core/dom.js");
      const port = "25676", owner = "Test {port}", process = "java";
      const suggestion = { id: "start.port.suggest", args: { port: "25570" } };
      const name = "Server {name}";
      const cases = [
        ["create.dialog.busy"], ["create.dialog.unavailable"], ["create.server.missingTask"],
        ["create.server.memoryLimit", { cap: { bytes: 1536 * 1048576 } }],
        ["create.server.range", { port }], ["create.server.webPort", { port }],
        ["create.server.localPort", { port }], ["create.server.reserved", { port }], ["create.server.inUse"],
        ["create.name.length"], ["create.name.control"], ["create.name.forbidden", { chars: "*" }], ["create.name.invalid"],
        ["create.icon.server.dimensions", { width: 20, height: 30 }],
        ...["size", "png", "corrupt", "type", "format", "empty", "limit", "encoding"].map(key => ["create.icon.server." + key]),
        ["create.server.tunnelAdmin"], ["create.server.tunnelLocal"],
        ["install.duplicate", { name }], ["install.nameTaken", { name }], ["install.creating", { name }],
        ["install.noVersion"], ["install.eula"], ["install.folderBusy"], ["install.folderCollision"],
        ["install.path", { error: "Error" }], ["versions.hybridPath", { path: "Servers" }],
        ["start.port.ownerOnly", { port, owner }], ["start.port.ownerCreate", { port, owner, suggestion }],
        ["start.port.occupiedProcess", { port, process }], ["start.port.occupiedNamed", { port, process, suggestion }],
        ["start.port.occupiedOnly", { port }], ["start.port.occupiedSuggestion", { port, suggestion }],
        ["start.port.reservedOnly", { port }], ["start.port.reservedCreate", { port, suggestion }],
      ];
      const messages = cases.map(([id, args]) => msgText({ id, args }, "fallback"));
      return [messages.every(v => v && v !== "fallback"), messages.some(v => v.includes("1.50 GB")),
        messages.some(v => v.includes(owner) && v.includes("25570")), window.__mdLanguageTest.misses];
    });
    t.eq(actual, [true, true, true, []]);
    await p.click("#nw-eula .k-sw");
    await p.click(next);
    await p.waitForSelector(".s3-who");
    // 用户确认时其他程序可能已经占用了部分内存。
    t.allowStatus(400);
    await t.state({ stage3: { capMb: 1536 } });
    await p.click(next);
    await p.waitForSelector(".k-toast.is-err");
    t.ok((await p.textContent(".k-toast-msg")).includes("1.50 GB"), "后端按字节给出上限");
    t.eq(await p.evaluate(() => window.__mdLanguageTest.misses), []);
  },

  "协议链接在日文整句中可前置，图标和文件夹报错均可恢复": async t => {
    const p = await openScene(t, config, { lang: "ja", width: 320 });
    const license = p.locator("#nw-eula a");
    t.eq(await license.getAttribute("href"), "https://aka.ms/MinecraftEULA");
    t.ok(await license.evaluate(el => el.parentElement.textContent.startsWith(el.textContent)), "日文协议在句首");
    await p.setInputFiles(".s3-cov input[type=file]", {
      name: "not-an-image.txt", mimeType: "text/plain", buffer: Buffer.from("test"),
    });
    await p.waitForSelector(".k-toast.is-err");
    t.ok((await p.textContent(".k-toast-msg")).includes("PNG"), "显示格式限制");
    await p.click(".k-toast-x");
    t.allowStatus(409);
    await t.state({ stage3: { pickDirError: "busy" } });
    const body = p.waitForRequest(r => r.url().endsWith("/api/pickdir"));
    await p.click(".s3-pathf");
    t.ok((await body).postDataJSON().title.includes("フォルダー"), "选择文件夹时传入本页语言的标题");
    await p.waitForSelector(".k-toast.is-err");
    t.ok(!(await p.textContent(".k-toast-msg")).includes("选择文件夹"), "系统对话框忙时显示译文");
    await p.click(".k-toast-x");
    await t.state({ stage3: { pickDirError: "" }, pickDir: "Games/Servers" });
    await p.click(".s3-pathf");
    await t.until(async () => (await p.textContent(".s3-path-hd")) === "Games/Servers", "重新选择文件夹");
    t.eq(await p.evaluate(() => window.__mdLanguageTest.misses), []);
  },

  "图标的本地校验错误都标明可以进入摘要，原因用本页语言显示在提示里": async t => {
    for (const lang of ["en", "de"]) {
      await visit(t.browser, config, { lang }, async p => {
        // 依次为解码失败、格式不对（有类型）、格式不对（只有扩展名）、没有选中文件。
        const errors = await p.evaluate(async () => {
          const { cropIconTo64Png } = await import("./js/parts/create/icon-crop.js");
          const files = [new File(["text"], "icon.png", { type: "image/png" }), new File(["text"], "icon.txt", { type: "text/plain" }), new File(["text"], "icon.txt"), null];
          return Promise.all(files.map(file => cropIconTo64Png(file).then(() => null, e => ({ reason: e.message, safe: e.safeSummary }))));
        });
        for (const e of errors) {
          t.ok(e?.reason && !/[\p{Script=Han}\n]/u.test(e.reason), `${lang}：${e?.reason}`);
          t.eq(e.safe, true, e.reason);
        }
        await p.setInputFiles(".s3-cov input[type=file]", { name: "icon.txt", mimeType: "text/plain", buffer: Buffer.from("text") });
        await p.waitForSelector(".k-toast.is-err");
        const text = await p.textContent(".k-toast-msg");
        t.ok(text.includes(errors[1].reason), `${lang}：提示里没有原因，只有「${text}」`);
        // 解码失败的那句较长，摘要按文字种类限长以后同样放得下。
        await p.click(".k-toast .k-toast-x");
        await p.waitForSelector(".k-toast", { state: "detached" });
        await p.setInputFiles(".s3-cov input[type=file]", { name: "icon.png", mimeType: "image/png", buffer: Buffer.from("text") });
        await p.waitForSelector(".k-toast.is-err");
        t.ok((await p.textContent(".k-toast-msg")).includes(errors[0].reason), lang + "：解码失败的原因");
        t.eq(await p.evaluate(() => window.__mdLanguageTest.misses), [], lang);
      });
    }
  },

  "正常动效下进出最后一步及提交，主键始终一行，也不遮挡步骤点": async t => {
    // 原版三步，Paper 四步。四步的步骤点占得更宽，单行时留给主键的宽度另有一条限制。
    for (const [lang, width, core] of [["de", 320, "vanilla"], ["fr", 360, "vanilla"], ["ja", 320, "vanilla"], ["de", 360, "paper"], ["ja", 320, "paper"]]) {
      const p = await t.open("#/new", { lang, mobile: true, viewport: { width, height: 800 }, reducedMotion: "no-preference" });
      if (core === "vanilla") await p.click('[data-play="vanilla"]');
      await p.waitForSelector((core === "vanilla" ? ".s3-pick.is-two " : "") + ".s3-vrow.is-on");
      await p.click(next);
      if (core === "paper") {
        await p.waitForSelector(".s3-cart-panel");
        await p.click(next);
      }
      await p.click("#nw-eula .k-sw");
      await p.route("**/api/instances", route => {
        if (route.request().method() !== "POST") return route.continue();
      });
      const failures = await p.evaluate(async () => {
        await document.fonts.ready;
        const bar = document.querySelector(".wnav-in");
        const button = bar.querySelector(".wbtn-next");
        const range = document.createRange();
        const errors = new Set();
        for (const action of ["next", "back", "next", "next"]) {
          bar.querySelector(".wbtn-" + action).click();
          for (const end = performance.now() + 650; performance.now() < end;) {
            await new Promise(requestAnimationFrame);
            const dot = bar.querySelector(".wnav-dots").lastElementChild;
            const hit = getComputedStyle(dot, "::before");
            const d = dot.getBoundingClientRect(), b = button.getBoundingClientRect();
            if (d.bottom - parseFloat(hit.bottom) > b.top + 1 && d.right - parseFloat(hit.right) > b.left + 1) {
              errors.add([action, button.textContent, "遮挡步骤点"].join(" "));
            }
            const text = [...button.querySelector(".wbtn-lbl").childNodes].find(n => n.nodeType === Node.TEXT_NODE);
            range.selectNodeContents(text);
            const lines = new Set([...range.getClientRects()].map(r => Math.round(r.top))).size;
            if (lines > 1) errors.add([action, button.textContent, "折成", lines, "行"].join(" "));
          }
        }
        return [...errors];
      });
      t.eq(failures, [], [lang, width, core].join(" "));
      t.eq(await p.getAttribute("#wnav .wbtn-back", "aria-disabled"), "true", "已到提交中");
    }
  },
};
