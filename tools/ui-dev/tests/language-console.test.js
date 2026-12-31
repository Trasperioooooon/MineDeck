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
            // Linux 上的 Chromium 不做亚像素定位，等宽字体 9.6 px 的字宽按 10 px 排。逐字向上取整，各系统上的结论一致。
            const width = [...el.placeholder].reduce((sum, ch) => sum + Math.ceil(ctx.measureText(ch).width - 0.01), 0);
            return [width, el.clientWidth];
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
    for (const scene of scenes("^console/(filter|font|java-failed|remote|details|recovered|previous|legacy|reconnect)$")) {
      await visit(t.browser, scene, { width: 390, lang: "pseudo" }, async p => {
        const issues = await checkLanguage(p, scene, "pseudo");
        t.eq(issues, [], scene.id);
      });
    }
  },

  "故障已解决的横幅用标点连接问题和处理办法，不当成并列的几项": async t => {
    const [scene] = scenes("^console/recovered$");
    const [{ title, change }] = scene.state.cases.list.Demo;
    for (const lang of [undefined, "en", "ko", "de", "fr"]) {
      await visit(t.browser, scene, { lang }, async page => {
        const text = await page.textContent(".in-dgt span");
        t.eq(await page.getAttribute(".in-dgt", "data-tip"), text, "悬停是同一句");
        if (!lang) t.eq(text, title + "，" + change, "中文原句");
        else t.ok(text.startsWith(title) && text.endsWith(change) && /^[\p{P}\s]+$/u.test(text.slice(title.length, -change.length)), lang + " " + text);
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

  "超过保留上限时，留得住的行仍在视口里，被淘汰的行不再占着消息表": async t => {
    const line = i => i % 25 === 0 ? closed : "line-" + i + " end";
    const range = (from, to) => Array.from({ length: to - from }, (_, i) => line(from + i));
    await t.state(state(range(0, 50000)));
    // 记下按行号查消息的那张表。漏清不影响显示，只会越积越多，从页面上看不出来。
    const p = await t.open(url, { lang: "en", reducedMotion: "reduce", setup: ctx => ctx.addInitScript(() => {
      const set = Map.prototype.set;
      Map.prototype.set = function (key, value) {
        if (typeof key === "number" && value && typeof value === "object" && "live" in value) window.byIndex = this;
        return set.call(this, key, value);
      };
    }) });
    const total = async n => {
      await p.waitForFunction(text => document.querySelector(".in-out")?.lastElementChild?.textContent === text, line(n - 1), { timeout: 30000 });
      t.eq(await p.evaluate(() => [document.querySelectorAll(".in-ln").length, byIndex.size]), [50000, 50000], `第 ${n} 行以后的行数和消息表`);
    };
    await total(50000);
    await p.evaluate(() => { document.querySelector(".in-out").style.overflowAnchor = "none"; });
    // 把 top 这一行挪到视口顶上再收 count 行，核对原来看得见、又留得住的行。它们上面没有别的行时只会移到顶上，不会移出去。
    let n = 50000;
    const keepReading = async (top, count) => {
      await p.evaluate(top => {
        const el = document.querySelector(".in-out"), rows = [...el.querySelectorAll(".in-ln:not([hidden])")];
        const y = () => el.getBoundingClientRect();
        el.scrollTop += rows.find(x => x.textContent === top).getBoundingClientRect().top - y().top + 4;
        window.reading = rows.filter(x => x.getBoundingClientRect().top >= y().top && x.getBoundingClientRect().bottom <= y().bottom).map(x => [x, x.getBoundingClientRect().top]);
      }, line(top));
      await t.until(async () => await p.getAttribute(".in-ctb .k-sw", "aria-checked") === "false", "上滚后暂停自动滚动");
      await t.state({ stage4: { consolePush: { Demo: range(n, n + count) } } });
      await total(n += count);
      return p.evaluate(() => {
        const el = document.querySelector(".in-out"), top = el.getBoundingClientRect().top;
        const left = reading.filter(([x]) => x.isConnected);
        return { gone: reading.length - left.length, left: left.length, hidden: left.filter(([x]) => x.getBoundingClientRect().top < top - 1).length,
          moved: Math.max(...left.map(([x, y]) => Math.abs(Math.round(x.getBoundingClientRect().top - y)))) };
      });
    };
    const middle = await keepReading(3001, 21);
    t.eq([middle.gone, middle.moved], [0, 0], "停在中间阅读时不移动");
    const oldest = await keepReading(24, 9);
    t.ok(oldest.gone >= 5 && oldest.left >= 5, "视口首行在内的几行已淘汰，下面几行还在 " + JSON.stringify(oldest));
    t.eq(oldest.hidden, 0, "留得住的行没有移出视口");
    await p.fill(".in-cs input", "0 end");
    const filtered = await keepReading(60, 102);
    t.ok(filtered.gone >= 5 && filtered.left >= 5, "过滤后同样淘汰了视口首行 " + JSON.stringify(filtered));
    t.eq(filtered.hidden, 0, "过滤后留得住的行没有移出视口");
  },

  "诊断的空位不会错配，证据与未提供消息的位置保持原样": async t => {
    const [scene] = scenes("^console/details$");
    await visit(t.browser, scene, { lang: "en", width: 320 }, async page => {
      t.eq(await page.textContent(".in-dgt b"), "Port already in use", "诊断标题");
      const first = page.locator(".in-dgf").first();
      t.eq(await first.locator("ul li").allTextContents(), ["server-port=25565", "Find and close the program using this port."], "详情下标");
      t.eq(await first.locator("ol li").allTextContents(), ["Find and close the program using this port.", "server.properties",
        "Or change server-port in server.properties to another port (such as 25566). Friends will need to use the new port to connect."], "修复步骤下标");
      t.eq(await first.locator("pre").textContent(), "[server] 端口 25565\nBindException", "证据");
      t.ok((await first.innerText()).includes("25565") && (await page.textContent(".in-dgf:last-child ol")).includes("2,048"), "端口不分组，内存按数量分组");
      t.eq(await checkLanguage(page, scene, "en"), [], "展开后的操作区");
    });
  },

  "打开动画时，诊断横幅展开只增高、收起只变矮，中文标题栏高度不变": async t => {
    const [scene] = scenes("^console/details$");
    for (const [lang, width] of [[undefined, 1280], ["de", 1280], ["de", 360]]) {
      await visit(t.browser, { ...scene, act: null, options: { reducedMotion: "no-preference" } }, { width, lang }, async page => {
        // 点下去以后同步量一次，再逐帧量到动画结束。
        const toggle = () => page.evaluate(async () => {
          const banner = document.querySelector(".in-dg"), head = banner.querySelector(".in-dgh"), rows = [];
          const measure = () => rows.push([banner, head].map(el => Math.round(el.getBoundingClientRect().height * 10) / 10));
          measure();
          banner.querySelector(".in-dgm").click();
          measure();
          const start = performance.now();
          while (performance.now() - start < 500) {
            await new Promise(requestAnimationFrame);
            measure();
          }
          return rows;
        });
        const where = (lang || "中文") + " " + width;
        const [open, close] = [await toggle(), await toggle()];
        const heights = rows => rows.map(r => r[0]);
        const back = (rows, sign) => Math.max(0, ...heights(rows).slice(1).map((h, i) => sign * (heights(rows)[i] - h)));
        t.ok(back(open, 1) <= 1, `${where} 展开途中没有变矮 ${heights(open)}`);
        t.ok(back(close, -1) <= 1, `${where} 收起途中没有增高 ${heights(close)}`);
        t.eq([open[0], close.at(-1)], [open[0], open[0]], where + " 收起后恢复原样");
        if (!lang) {
          t.eq([heights(open)[0], heights(open).at(-1)], [44, 280], "中文收起和展开的高度");
          t.eq([...open, ...close].filter(r => r[1] !== 44), [], "中文标题栏一直是一行");
        } else t.ok(open[0][1] > open.at(-1)[1] && open.at(-1)[0] > open[0][0], where + " 摘要收起、详情展开");
      });
    }
  },

  "窄屏中文展开诊断时摘要不占位，图标与标题对齐且横幅留在终端内": async t => {
    const [scene] = scenes("^console/details$");
    const long = "oculus-1.20.1-1.7.0.jar 只能装在客户端（小地图、界面美化、光影一类），服务端加载它时用到了客户端才有的类 net.minecraft.client.renderer.ShaderInstance";
    const state = {
      ...scene.state,
      local: false,
      stage4: {
        ...(scene.state.stage4 || {}),
        active: true,
        diag: {
          Demo: {
            crashed: true,
            lines: 6,
            findings: [{
              rule: "client-only",
              severity: "error",
              title: "客户端模组放进了服务端",
              summary: long,
              fixes: ["把这个模组从服务端禁用（mods 文件夹里改名成 .jar.disabled），客户端照常装着就行"],
            }],
          },
        },
      },
    };
    await visit(t.browser, { ...scene, state, act: null }, { width: 390, height: 844 }, async page => {
      await page.click(".in-dgm");
      await t.until(async () => page.locator(".in-dg.is-open").count().then(n => n > 0), "展开诊断");
      const layout = await page.evaluate(() => {
        const banner = document.querySelector(".in-dg");
        const head = banner.querySelector(".in-dgh");
        const icon = banner.querySelector(".in-dgi");
        const title = banner.querySelector(".in-dgt b");
        const span = banner.querySelector(".in-dgt span");
        const term = document.querySelector(".in-term");
        const br = banner.getBoundingClientRect();
        const tr = term.getBoundingClientRect();
        const ir = icon.getBoundingClientRect();
        const tt = title.getBoundingClientRect();
        return {
          spanDisplay: getComputedStyle(span).display,
          headHeight: Math.round(head.getBoundingClientRect().height),
          iconMid: (ir.top + ir.bottom) / 2,
          titleMid: (tt.top + tt.bottom) / 2,
          bannerBottom: br.bottom,
          termBottom: tr.bottom,
        };
      });
      t.eq(layout.spanDisplay, "none", "展开后窄屏摘要不再占位 " + JSON.stringify(layout));
      t.ok(Math.abs(layout.iconMid - layout.titleMid) <= 2, "图标和标题垂直对齐 " + JSON.stringify(layout));
      t.ok(layout.bannerBottom <= layout.termBottom + 1, "横幅底边不超出终端 " + JSON.stringify(layout));
      t.ok(layout.headHeight <= 96, "标题栏保持紧凑（窄屏可折行） " + layout.headHeight);
    });
  },

  "启动前检查 Java 没通过时，页头和控制台都显示原因的译文，前端自己追加的日志不占 SSE 序号": async t => {
    const [s] = scenes("^console/java$");
    const reason = "运行 java -version 未输出可识别的版本号", reasonMsg = { id: "start.java.exec" };
    const startFail = `这台服务器配置的 Java 无法正常启动（${reason}），请到「设置 → Java 运行时」或「设置 → 启动与内存」检查或重新下载 Java。`;
    await visit(t.browser, s, { lang: "en" }, async (page, c) => {
      c.allowStatus(400);
      await c.state({ inst: { name: "Demo", startFail, startFailMsg: { id: "start.javaFailed", args: { reason: reasonMsg } } } });
      const why = await page.evaluate(async msg => (await import("./js/core/dom.js")).msgText(msg, ""), reasonMsg);
      const shown = text => text.includes(why) && !/\p{Script=Han}/u.test(text);
      await page.click(".in-btn-go");
      const notice = await page.textContent(".in-ntc-t");
      t.ok(why && shown(notice), "页头的启动失败提示 " + notice);
      await c.state({ stage4: { consolePush: { Demo: { line: "[MineDeck] Java 启动检查失败：" + reason, msg: { id: "start.javaCheck", args: { reason: reasonMsg } } } } } });
      await t.until(async () => shown(await page.locator(".in-ln").last().textContent()), "控制台的检查失败一行");
      await page.click(".in-dgj");
      await page.waitForSelector('.in-ln:has-text("has been re-downloaded")');
      await c.state({ stage4: { consolePush: { Demo: closed } } });
      await t.until(async () => await page.locator(".in-ln").last().textContent() === translated, "新日志仍能对齐");
      t.ok((await page.locator(".in-ln").nth(-2).innerText()).includes("Java 21"), "本地消息没有被覆盖");
    });
  },

  "重新下载 Java 失败时，提示里写明是哪个版本和失败原因，按键恢复可点": async t => {
    const [s] = scenes("^console/java-failed$");
    const { error } = s.state.stage5.javaRedlFail;
    for (const lang of ["en", undefined]) await visit(t.browser, s, { lang }, async page => {
      const text = await page.textContent(".k-toast-msg");
      if (!lang) t.eq(text, "重新下载 Java 21 失败：" + error, "中文原句");
      else t.ok(text.includes("Java 21") && text.includes("linux/riscv64") && !/\p{Script=Han}/u.test(text), text);
      t.ok(await page.locator(".in-dgj").isEnabled(), "可以再试一次");
    });
  },
};
