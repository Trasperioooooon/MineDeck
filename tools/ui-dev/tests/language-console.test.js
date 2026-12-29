"use strict";

const { scenes, visit } = require("../scenes");
const { checkLanguage } = require("./language-layout");
const source = "[MineDeck] 服务器已正常关闭";
const closed = { line: source, msg: { id: "start.closed" } };
const translated = "[MineDeck] Server stopped cleanly";
const url = "#/inst/Demo/console";

function state(lines) {
  const [s] = scenes("^console/replay$");
  return { ...s.state, stage4: { ...s.state.stage4, consoleLines: { Demo: lines } } };
}

module.exports = {
  "单行命令提示放不下时使用短版，恢复宽度后显示完整示例": async t => {
    for (const scene of scenes("^console/(replay|empty)$")) {
      for (const lang of ["en", "ja", "ko", "de", "fr"]) {
        await visit(t.browser, scene, { width: 320, lang }, async page => {
          const cmd = page.locator(".in-cin input");
          const short = await cmd.getAttribute("placeholder");
          const [needed, space] = await cmd.evaluate(el => {
            const ctx = document.createElement("canvas").getContext("2d");
            const style = getComputedStyle(el);
            ctx.font = style.fontWeight + " " + style.fontSize + " " + style.fontFamily;
            return [ctx.measureText(el.placeholder).width, el.clientWidth];
          });
          t.ok(needed <= space, `${lang} · ${short} 需 ${needed}px，输入框可用 ${space}px`);
          if (lang !== "fr" || scene.name !== "replay") return;
          await cmd.fill("say Test");
          await page.setViewportSize({ width: 768, height: 1024 });
          await t.until(async () => (await cmd.getAttribute("placeholder")).includes("op "), "换回完整示例");
          await page.setViewportSize({ width: 320, height: 800 });
          await t.until(async () => await cmd.getAttribute("placeholder") === short, "窄屏恢复短版");
          t.eq(await cmd.inputValue(), "say Test", "没有改动命令草稿");
        });
      }
    }
  },

  "控制台伪语言覆盖过滤、字号、权限、故障横幅与旧诊断": async t => {
    for (const scene of scenes("^console/(filter|font|remote|details|recovered|previous|legacy|reconnect)$")) {
      await visit(t.browser, scene, { width: 390, lang: "pseudo" }, async p => {
        t.eq(await checkLanguage(p, scene, "pseudo"), [], scene.id);
      });
    }
  },

  "控制台三击一行只复制这一行的原文，中文界面不接管复制": async t => {
    // 记下加在日志区上的复制监听，以及每次复制实际得到的文字。
    const setup = ctx => ctx.addInitScript(() => {
      const add = EventTarget.prototype.addEventListener;
      window.copyListeners = 0;
      EventTarget.prototype.addEventListener = function (type, ...rest) {
        if (type === "copy" && this.classList?.contains("in-out")) window.copyListeners++;
        return add.call(this, type, ...rest);
      };
      document.addEventListener("copy", e => {
        window.copied = e.defaultPrevented ? e.clipboardData.getData("text/plain") : String(getSelection());
      });
    });
    const tripleCopy = async (page, n) => {
      await page.locator(".in-ln").nth(n).click({ clickCount: 3, position: { x: 30, y: 6 } });
      await page.keyboard.press("ControlOrMeta+c");
      return (await page.evaluate(() => window.copied)).replace(/\n$/, "");
    };
    await t.state(state(["first", closed, "between", closed]));
    const page = await t.open(url, { lang: "en", setup });
    const log = page.locator(".in-ln");
    await t.until(async () => (await log.allTextContents()).join("|") === ["first", translated, "between", translated].join("|"), "两行都换成译文");
    t.eq(await tripleCopy(page, 3), source, "最后一行是译文");
    t.eq(await tripleCopy(page, 1), source, "中间的译文行不多带下一行");
    t.eq(await tripleCopy(page, 0), "first", "普通行的下一行是译文");
    t.eq(await tripleCopy(page, 2), "between", "普通行夹在两条译文之间");
    await page.context().close();

    const zh = await t.open(url, { setup });
    await t.until(async () => await zh.locator(".in-ln").count() === 4, "中文界面的四行");
    t.eq(await zh.evaluate(() => window.copyListeners), 0, "中文界面不在日志区上挂复制处理");
    t.eq(await tripleCopy(zh, 1), source, "中文界面照浏览器原样复制");
  },

  "回放、实时行与重新连接独立编号，复制、导出和过滤只取原文": async t => {
    const tail = ["\tat app.A", "\tat app.B", "Caused by: server", "\t... 2 more"];
    const raw = [source, ...tail, closed, "player"];
    await t.state(state(raw));
    const page = await t.open(url, { lang: "en" });
    const log = page.locator(".in-ln");
    const visible = page.locator(".in-ln:not([hidden])");
    await t.until(async () => (await log.allTextContents()).includes(translated), "展开堆栈以后的消息应对准原行");
    t.eq(await log.allTextContents(), [source, ...tail.slice(0, 3), ...tail.slice(0, 2), translated, "player"], "同文的进程输出不翻译");
    await t.state({ stage4: { consolePush: { Demo: [closed, source] } } });
    await t.until(async () => await log.count() === 10, "实时行");
    await t.until(async () => await log.nth(8).textContent() === translated, "实时消息");
    await page.fill(".in-cs input", "正常关闭");
    t.eq(await visible.allTextContents(), [source, translated, translated, source], "过滤查原文");
    const selected = await page.locator(".in-out").evaluate(el => {
      const visible = el.querySelectorAll(".in-ln:not([hidden])");
      const range = document.createRange();
      range.setStart(visible[0].firstChild, 0);
      range.setEnd(visible[2].firstChild, 3);
      const sel = getSelection();
      sel.removeAllRanges();
      sel.addRange(range);
      let text;
      const event = new Event("copy", { bubbles: true, cancelable: true });
      Object.defineProperty(event, "clipboardData", { value: { setData(type, data) { if (type === "text/plain") text = data; } } });
      visible[0].dispatchEvent(event);
      sel.removeAllRanges();
      return text;
    });
    t.eq(selected, [source, source, source].join("\n"), "选取译文按整条原文复制，跳过隐藏行");
    await page.fill(".in-cs input", "cleanly");
    t.eq(await visible.count(), 0, "不按译文过滤");
    t.ok((await page.innerText(".in-nomatch")).includes("cleanly"), "无匹配时显示关键词");
    await page.evaluate(() => Object.defineProperty(navigator, "clipboard", { value: { writeText: async v => { window.copied = v; } } }));
    await page.click(".in-ctb > button:nth-child(2)");
    const original = [source, ...tail.slice(0, 3), ...tail.slice(0, 2), source, "player", source, source].join("\n");
    t.eq(await page.evaluate(() => window.copied), original, "复制全部不受过滤影响");
    const exported = await page.evaluate(async () => {
      const { streamURL } = await import("./js/core/api.js");
      return (await fetch(streamURL("/api/instances/Demo/console/text?download=1"))).text();
    });
    t.eq(exported, original + "\n", "TXT 是原文，不包含命名事件和展开标记");
    await page.click(".in-cs .k-search-clear");
    await t.state({ stage4: { consoleLines: { Demo: [closed, "second"] }, consoleDisconnect: "Demo" } });
    await t.until(async () => (await log.allTextContents()).includes("second"), "已收到第二份历史");
    await t.until(async () => await log.first().textContent() === translated, "重连从下标零开始");
    await t.state({ stage4: { consolePush: { Demo: [source, closed] } } });
    await t.until(async () => await log.count() === 4 && await log.last().textContent() === translated, "重连后的实时行");
    t.eq(await log.allTextContents(), [translated, "second", source, translated], "重连替换历史");
    await t.state({ stage4: { consolePush: { Demo: [...tail, closed] } } });
    await t.until(async () => await log.count() === 10 && await log.last().textContent() === translated, "实时堆栈展开也占行号");
    t.eq(await page.evaluate(() => window.__mdLanguageTest.misses), [], "事件词包已加载");
  },

  "原文和消息跨帧时保留视口、选区、自动滚动和行顺序": async t => {
    const raw = "[MineDeck] 正在保存存档并停止服务器…";
    const lines = Array.from({ length: 200 }, (_, i) => i < 50 ? raw : "line-" + i);
    await t.state(state(lines));
    const p = await t.open(url, { lang: "de", viewport: { width: 320, height: 800 }, mobile: true, reducedMotion: "reduce" });
    const out = p.locator(".in-out");
    await p.waitForSelector('.in-ln:text-is("line-199")');
    await out.scrollIntoViewIfNeeded();
    const auto = () => p.getAttribute(".in-ctb .k-sw", "aria-checked");
    await out.evaluate(el => {
      el.style.overflowAnchor = "none";
      window.marker = el.querySelectorAll(".in-ln")[104];
      el.scrollTop += marker.getBoundingClientRect().top - el.getBoundingClientRect().top - 60;
      window.startY = marker.getBoundingClientRect().top;
      const range = document.createRange();
      range.selectNodeContents(marker);
      getSelection().removeAllRanges();
      getSelection().addRange(range);
    });
    t.ok(await p.evaluate(() => startY > 0 && startY < innerHeight && getSelection().toString() === "line-104"), "选中一条可见的日志");
    await t.until(async () => await auto() === "false", "上滚后暂停");
    const msgs = Array.from({ length: 50 }, (_, index) => ({ index, msg: { id: "start.stopRequested" } }));
    await t.state({ stage4: { consoleMessages: { Demo: msgs.reverse() } } });
    await p.waitForFunction(() => !/\p{Script=Han}/u.test(document.querySelector(".in-ln").textContent));
    t.ok(await out.evaluate(el => marker.isConnected &&
      Math.abs(marker.getBoundingClientRect().top - startY) <= 1 && getSelection().toString() === "line-104" &&
      el.querySelectorAll(".in-ln")[104] === marker), "仍在阅读同一行，选区保留");
    t.eq(await auto(), "false", "保持暂停");
    await out.evaluate(el => { el.scrollTop = el.scrollHeight; });
    await t.until(async () => await auto() === "true", "手动滚到底部可以恢复跟随");
    await t.state({ stage4: { consolePush: { Demo: raw } } });
    await t.until(async () => await out.locator(".in-ln").last().textContent() === raw, "先到原文");
    await t.state({ stage4: { consoleMessages: { Demo: [{ index: 200, msg: { id: "start.stopRequested" } }] } } });
    await t.until(async () => await out.locator(".in-ln").last().textContent() !== raw, "随后出现译文");
    t.ok(await out.evaluate(el => el.scrollHeight - el.scrollTop - el.clientHeight <= 1), "仍贴底");
  },

  "诊断的空位不会错配，证据与未提供消息的位置保持原样": async t => {
    const [scene] = scenes("^console/details$");
    await visit(t.browser, scene, { lang: "en", width: 320 }, async page => {
      t.eq(await page.textContent(".in-dgt b"), "Port already in use", "诊断标题");
      const first = page.locator(".in-dgf").first();
      t.eq(await first.locator("ul li").allTextContents(), ["server-port=25565", "Find and close the program using this port."], "详情下标");
      t.eq(await first.locator("ol li").allTextContents(), ["Find and close the program using this port.", "server.properties"], "修复步骤下标");
      t.eq(await first.locator("pre").textContent(), "[server] 端口 25565\nBindException", "证据");
      t.ok((await first.innerText()).includes("25565") && (await page.textContent(".in-dgf:last-child ol")).includes("2,048"), "端口不分组，内存按数量分组");
      t.eq(await checkLanguage(page, scene, "en"), [], "展开后的操作区");
    });
  },

  "Java 检查保留原因原文，前端自己追加的日志不占 SSE 序号": async t => {
    const [s] = scenes("^console/java$");
    await visit(t.browser, s, { lang: "en" }, async (page, c) => {
      const path = c.mock.state.portableJavas[0].path;
      const reason = "运行 java -version 未输出可识别的版本号";
      await c.state({ stage5: { javaBrokenPaths: { [path]: { reason, reasonMsg: { id: "start.java.exec" } } } } });
      const pair = await page.evaluate(async path => {
        const { api } = await import("./js/core/api.js");
        const { msgText } = await import("./js/core/dom.js");
        const res = await api.post("/api/javas/check", { path });
        return [res.reason, msgText(res.reasonMsg, res.reason)];
      }, path);
      t.ok(pair[0] === reason && !/\p{Script=Han}/u.test(pair[1]) && pair[1].includes("java -version"), "检查结果使用 reasonMsg");
      await page.click(".in-dgj");
      await page.waitForSelector('.in-ln:has-text("has been re-downloaded")');
      await c.state({ stage4: { consolePush: { Demo: closed } } });
      await t.until(async () => await page.locator(".in-ln").last().textContent() === translated, "新日志仍能对齐");
      t.ok((await page.locator(".in-ln").nth(-2).innerText()).includes("Java 21"), "本地消息没有被覆盖");
    });
  },
};
