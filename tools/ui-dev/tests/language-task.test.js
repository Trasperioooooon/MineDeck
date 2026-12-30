"use strict";

const { scenes, visit } = require("../scenes");
const { checkLanguage } = require("./language-layout");

module.exports = {
  "仿真新建的原版任务在列表和详情共用消息，失败时仍可回看原始日志": async t => {
    await t.state({ taskStage: 1, instances: [] });
    const r = await fetch(t.url("/api/instances"), {
      method: "POST", headers: { "Content-Type": "application/json", "X-Token": "mock" },
      body: JSON.stringify({ name: "Demo", core: "vanilla", mc: "1.21.4", xmxMb: 1024, port: 25570, eula: true }),
    });
    const answer = await r.json();
    t.ok(answer.ok, JSON.stringify(answer));
    const page = await t.open("#/task/" + answer.data.taskId, { lang: "en" });
    await page.waitForSelector(".tk-step.is-running");
    t.eq(await page.textContent(".tk-lbl"), "Downloading server.jar", "原版文件标签");
    const summary = await page.evaluate(async () => {
      const { api } = await import("./js/core/api.js");
      return (await api.get("/api/tasks"))[0];
    });
    t.eq([summary.titleMsg.id, summary.labelMsg.id, summary.stepMsg.id],
      ["install.title", "install.downloading", "install.download"], "任务列表消息");
    await t.state({ taskStage: "error" });
    await page.waitForSelector(".tk-fail");
    t.ok((await page.textContent(".tk-fail")).includes("Download failed"), "下载报错");
    t.eq(await page.evaluate(() => window.__mdLanguageTest.misses), [], "错误、提示和日志的消息完整");
  },

  "轮询断开时翻译悬停而复制原文，恢复后不保留上次错误": async t => {
    const [scene] = scenes("^task/download$");
    await visit(t.browser, scene, { lang: "de" }, async (page, c) => {
      c.allowStatus(403);
      await page.route("**/api/tasks/progress", r => r.fulfill({ status: 403, json: {
        ok: false, error: "当前仅允许本机访问", errorMsg: { id: "request.server.localOnly" },
      } }));
      await page.waitForSelector(".tk-warn");
      const tip = await page.getAttribute(".tk-warn", "data-tip");
      t.ok(tip && !/\p{Script=Han}/u.test(tip), tip);
      await page.evaluate(() => Object.defineProperty(navigator, "clipboard", { value: { writeText: async value => { window.copied = value; } } }));
      await page.click("#t-sub button");
      t.eq(await page.evaluate(() => window.copied), "当前仅允许本机访问", "复制上次响应的原文");
      await page.unroute("**/api/tasks/progress");
      await page.waitForSelector("#t-cancel");
      t.eq(await page.locator(".tk-warn").count(), 0, "已恢复");
    });
  },

  "建服任务伪语言检查，失败、取消、重试、旧后端分别核对": async t => {
    for (const scene of scenes("^task/(loading|offline|missing|retry|configure|draft|confirm|cancelled|retry-empty|warning|legacy)$")) {
      await visit(t.browser, scene, { width: 360, lang: "pseudo" }, async p => {
        t.eq(await checkLanguage(p, scene, "pseudo"), [], scene.id);
      });
    }
  },

  "三击日志的一行只复制这一行的原文，长日志里复制不逐行比较，中文界面不接管复制": async t => {
    const raw = "该核心无需安装步骤，跳过", failed = "❌ 下载失败";
    const task = (log, logMeta) => t.state({ stage3: { tasks: { copy: {
      id: "copy", inst: "Demo", core: "vanilla", steps: [], log, logMeta,
    } } } });
    const skip = index => ({ index, kind: "message", msg: { id: "install.skip" } });
    const failure = index => ({ index, kind: "message", msg: { id: "install.retry.failure", args: { error: { id: "install.failed" } } } });
    // 记下加在日志列表上的复制监听，以及每次复制实际得到的文字。
    const setup = ctx => ctx.addInitScript(() => {
      const add = EventTarget.prototype.addEventListener;
      window.copyListeners = 0;
      EventTarget.prototype.addEventListener = function (type, ...rest) {
        if (type === "copy" && this.id === "t-log") window.copyListeners++;
        return add.call(this, type, ...rest);
      };
      document.addEventListener("copy", e => {
        window.copied = e.defaultPrevented ? e.clipboardData.getData("text/plain") : String(getSelection());
      });
    });
    const tripleCopy = async (p, n) => {
      await p.locator("#t-log > div").nth(n).click({ clickCount: 3, position: { x: 30, y: 8 } });
      await p.keyboard.press("ControlOrMeta+c");
      return (await p.evaluate(() => window.copied)).replace(/\n$/, "");
    };

    await task(["[0] external", raw, "[2] external", failed], [skip(1), failure(3)]);
    const p = await t.open("#/task/copy", { lang: "de", reducedMotion: "reduce", setup });
    await p.waitForFunction(() => document.querySelector("#t-log")?.children.length === 4 && !/[\u4e00-\u9fff]/.test(document.querySelector("#t-log").textContent));
    t.eq(await tripleCopy(p, 3), failed, "最后一行是译文：选区终点落在列表以外，仍复制原文");
    t.eq(await tripleCopy(p, 1), raw, "中间的译文行：不多带下一行");
    t.eq(await tripleCopy(p, 0), "[0] external", "普通行的下一行是译文：不多带下一行");
    t.eq(await tripleCopy(p, 2), "[2] external", "普通行夹在两条译文之间");

    // 一万行里选中间三行。逐行与选区比较时，这一步在本机要几百毫秒。
    const long = Array.from({ length: 10000 }, (_, i) => i === 5001 ? raw : "external " + i);
    await task(long, [skip(5001)]);
    await p.reload();
    await p.waitForFunction(() => document.querySelector("#t-log")?.children.length === 10000 && document.querySelector("#t-log").children[5001].textContent !== "该核心无需安装步骤，跳过");
    const [text, ms] = await p.evaluate(() => {
      const list = document.querySelector("#t-log"), range = document.createRange();
      range.setStart(list.children[5000].firstChild, 3);
      range.setEnd(list.children[5002].firstChild, 8);
      getSelection().removeAllRanges();
      getSelection().addRange(range);
      let copied = "", best = Infinity;
      for (let i = 0; i < 3; i++) {
        const event = new Event("copy", { bubbles: true, cancelable: true });
        Object.defineProperty(event, "clipboardData", { value: { setData(type, value) { copied = value; }, getData: () => copied } });
        const start = performance.now();
        list.children[5000].dispatchEvent(event);
        best = Math.min(best, performance.now() - start);
      }
      return [copied, best];
    });
    t.eq(text, ["ernal 5000", raw, "external"].join("\n"), "长日志的选区内容");
    t.ok(ms < 100, `一万行里复制三行用了 ${ms.toFixed(1)} ms`);
    await p.context().close();

    await task(["[0] external", raw, failed], [skip(1), failure(2)]);
    const zh = await t.open("#/task/copy", { reducedMotion: "reduce", setup });
    await zh.waitForFunction(() => document.querySelector("#t-log")?.children.length === 3);
    t.eq(await zh.evaluate(() => window.copyListeners), 0, "中文界面不在日志列表上挂复制处理");
    t.eq(await tripleCopy(zh, 1), raw, "中文界面照浏览器原样复制");
  },

  "任务日志按下标换行和复制，保留阅读位置与未翻译的相同行": async t => {
    const raw = "该核心无需安装步骤，跳过";
    const log = Array.from({ length: 160 }, (_, i) => i % 2 === 0 ? raw : "external " + i);
    const send = (lines, logMeta) => t.state({ stage3: { tasks: { rolling: {
      id: "rolling", inst: "Demo", core: "vanilla", steps: [], log: lines, logMeta,
    } } } });
    await send(log, []);
    const p = await t.open("#/task/rolling", { lang: "en", viewport: { width: 360, height: 800 }, mobile: true, reducedMotion: "reduce" });
    const list = p.locator("#t-log");
    await p.waitForSelector("#t-log > :last-child");
    await list.scrollIntoViewIfNeeded();
    await list.evaluate(el => {
      el.style.overflowAnchor = "none"; // 不依赖浏览器自带的滚动锚定。
      el.scrollTop = el.scrollHeight / 2 + 3;
      window.reading = el.children[85];
      window.textBefore = window.reading.textContent;
      window.topBefore = window.reading.getBoundingClientRect().top;
    });
    // 节点留在原处还不够：首次截断时如果就地改写，同一个节点会换成后面另一行的文字。
    const sameLine = () => list.evaluate(el => topBefore > 0 && topBefore < innerHeight && reading.parentNode === el &&
      reading.textContent === textBefore && Math.abs(reading.getBoundingClientRect().top - topBefore) <= 1);
    const entries = Array.from({ length: 20 }, (_, n) => ({ index: n * 2, kind: "message", msg: { id: "install.skip" } })).reverse();
    await send(log, entries);
    await p.waitForFunction(() => document.querySelector("#t-log")?.firstChild.textContent.includes("skipping"));
    t.ok(await sameLine(), "上方二十行译文折行后保持原位置");
    t.eq(await list.locator("> div").nth(40).textContent(), raw, "相同的第三方输出不翻译");
    const copy = await list.evaluate(el => {
      const range = document.createRange();
      range.setStart(el.children[1].firstChild, 2);
      range.setEnd(el.children[3].firstChild, 4);
      const sel = getSelection();
      sel.removeAllRanges();
      sel.addRange(range);
      const event = new Event("copy", { bubbles: true, cancelable: true });
      let copied = "";
      Object.defineProperty(event, "clipboardData", { value: { setData(type, text) { if (type === "text/plain") copied = text; } } });
      el.children[1].dispatchEvent(event);
      sel.removeAllRanges();
      return [event.defaultPrevented, copied];
    });
    t.eq(copy, [true, ["ternal 1", raw, "exte"].join("\n")], "选区两端按原样截取，译文取原始记录");
    const cut = { index: 4, kind: "cut", omittedCount: 17, msg: { id: "progress.log.omitted", args: { count: 17 } } };
    const shifted = [...log.slice(0, 4), "……（中间的 17 行太多，没有保留）……", ...log.slice(21), "end"];
    await send(shifted, [cut, { ...entries[0], index: 6 }]);
    await p.waitForSelector("#t-log .is-cut");
    t.ok(await sameLine(), "第一次截断时仍在相同的位置");
    t.ok((await list.locator(".is-cut").innerText()).includes("17 lines"), "省略行也带消息");
    await list.evaluate(el => { el.scrollTop = el.scrollHeight; });
    await send([...shifted, "next"], [cut]);
    await p.waitForSelector('#t-log > :last-child:text-is("next")');
    t.ok(await list.evaluate(el => el.scrollHeight - el.scrollTop - el.clientHeight < 2), "底部仍跟随");
    t.eq(await p.evaluate(() => window.__mdLanguageTest.misses), [], "日志与省略消息均有译文");
  },

  "日志淘汰到视口首行时，下面留得住的几行不动，中文和外语相同": async t => {
    // 开头 40 行一直保留，第 41 个位置是省略提示，之后只留末尾的行。
    const row = i => "[" + i + "] output";
    const send = (count, total) => {
      const rows = Array.from({ length: total }, (_, i) => row(i));
      const cut = { index: 40, kind: "cut", omittedCount: count, msg: { id: "progress.log.omitted", args: { count } } };
      return t.state({ stage3: { tasks: { evict: { id: "evict", inst: "Demo", core: "vanilla", steps: [],
        log: count ? [...rows.slice(0, 40), `……（中间的 ${count} 行太多，没有保留）……`, ...rows.slice(40 + count)] : rows, logMeta: count ? [cut] : [],
      } } } });
    };
    // 视口首行 top 这一批就被淘汰，keep 以后的行还在。第一次截断时，首行可能正好是改成省略提示的那一条。
    for (const [lang, before, after, top, keep] of [[undefined, 100, 105, 142, 146], ["de", 100, 105, 142, 146], [undefined, 0, 5, 40, 46], ["de", 0, 5, 42, 46]]) {
      const where = `${lang || "中文"}，省略 ${before} 到 ${after} 行`;
      await send(before, 300 + before);
      const p = await t.open("#/task/evict", { lang, reducedMotion: "reduce" });
      const last = n => p.waitForFunction(text => document.querySelector("#t-log")?.lastElementChild?.textContent === text, row(n - 1));
      await last(300 + before);
      await p.evaluate(([top, keep]) => {
        const el = document.querySelector("#t-log"), find = text => [...el.children].find(x => x.textContent === text);
        el.style.overflowAnchor = "none"; // 不依赖浏览器自带的滚动锚定。
        el.scrollTop += find(top).getBoundingClientRect().top - el.getBoundingClientRect().top + 4;
        const edge = el.getBoundingClientRect();
        window.reading = [...el.children].slice([...el.children].indexOf(find(keep))).filter(x => x.getBoundingClientRect().bottom <= edge.bottom)
          .map(x => [x, x.textContent, x.getBoundingClientRect().top]);
      }, [row(top), row(keep)]);
      await send(after, 300 + after);
      await last(300 + after);
      const moved = await p.evaluate(() => reading.map(([el, text, y]) => [el.isConnected && el.textContent === text, Math.round(el.getBoundingClientRect().top - y)]));
      t.ok(moved.length > 5, where + "：视口里还有留得住的行 " + moved.length);
      t.eq(moved.filter(([same, dy]) => !same || dy), [], where);
    }
  },

  "提示和进度只译展示值，错误复制原文，重试原因不多出分隔符": async t => {
    const [failed] = scenes("^task/failed$");
    await visit(t.browser, failed, { lang: "en" }, async page => {
      const text = await page.textContent(".tk-fail");
      t.ok(text.includes("Download failed") && text.includes("Check your network"), text);
      t.ok((await page.textContent(".tk-log-line.is-err")).includes("Download failed"), "嵌套的失败消息");
      await page.evaluate(() => Object.defineProperty(navigator, "clipboard", { value: { writeText: async value => { window.copied = value; } } }));
      await page.click(".tk-fail button");
      t.eq(await page.evaluate(() => window.copied), "下载失败", "原始错误");
    });
    const [retry] = scenes("^task/retry-empty$");
    await visit(t.browser, retry, { lang: "en" }, async page => {
      const msg = await page.innerText(".tk-slow");
      t.ok(msg.includes("2") && !/^\s*[:：]/.test(msg), msg);
    });
    const [long] = scenes("^task/long$");
    await visit(t.browser, long, { lang: "fr", width: 320 }, async page => {
      t.eq(await page.textContent(".tk-bytes"), "1,00 Go / 2,00 Go", "容量和小数点");
      t.eq(await page.textContent(".tk-pct"), "50 %", "百分比");
      t.eq(await page.getAttribute(".tk-xp", "aria-valuenow"), "50", "读屏数值保留原格式");
      t.ok(await page.locator(".tk-lbl").evaluate(el => el.clientWidth >= el.scrollWidth - 1), "标签未被裁切");
    });
  },

  "任务步骤与长名称完整可读，收起名称时保留悬停全文": async t => {
    const [download] = scenes("^task/download$");
    await visit(t.browser, download, { width: 1280, lang: "ja" }, async page => {
      t.eq(await checkLanguage(page, download, "ja"), [], "日文下载步骤");
      t.ok((await page.textContent(".tk-step.is-running")).includes("ダウンロード"), "步骤使用真实词包");
      const step = page.locator(".tk-step.is-running");
      // 各系统的日文字体宽度不同，Windows 的 Yu Gothic UI 一行就能放下原文，因此把文字重复一遍再核对折行。
      t.ok(await step.evaluate(el => {
        const label = el.lastElementChild;
        label.textContent += label.textContent;
        return el.offsetHeight > parseFloat(getComputedStyle(el).minHeight) &&
          el.scrollHeight <= el.clientHeight && label.scrollWidth <= label.clientWidth;
      }), "步骤文字折行时随内容增高，不裁切");
      t.eq(await page.locator(".tk-steps").evaluate(el => el.offsetWidth), 220, "步骤栏保留原宽度");
    });
    const [long] = scenes("^task/long$");
    await visit(t.browser, long, { width: 320 }, async page => {
      // 悬停全文由 ResizeObserver 在布局以后写入，等它写完再核对。
      await page.waitForFunction(() => document.querySelector(".tk-cn")?.dataset.tip);
      t.ok(await page.locator(".tk-cn").evaluate(el => el.clientHeight === parseFloat(getComputedStyle(el).lineHeight) * 2 &&
        el.dataset.tip === el.textContent), "最多两行，提示保留完整名称");
    });
  },
};
