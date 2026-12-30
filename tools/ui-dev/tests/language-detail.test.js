"use strict";
const { scenes, visit } = require("../scenes");
const { checkLanguage, tapReach } = require("./language-layout");

const instance = { name: "Origin", status: "stopped", core: "vanilla", kind: "game", port: 25565, mc: "1.21.4" };
const other = { ...instance, name: "Second", port: 25570 };

module.exports = {
  "详情页头、菜单与联机页自有操作在伪语言下没有漏译": async t => {
    const cases = "^detail/(loading|retry|menu|notice|proxy|starting)$|^detail-net/(bound|remote|disable|standalone|legacy-error|moved|moved-legacy|retry)$";
    for (const scene of scenes(cases)) {
      await visit(t.browser, scene, { width: 360, lang: "pseudo" }, async page => {
        t.eq(await checkLanguage(page, scene, "pseudo"), [], scene.id);
      });
    }
  },

  "启动报错的摘要和全文均翻译，复制保留原文，旧记录不丢失": async t => {
    for (const scene of scenes("^detail/(notice|legacy)$")) {
      await visit(t.browser, scene, { width: 320, lang: "en" }, async p => {
        const raw = scene.state.instances[0].lastStartError;
        const summary = await p.textContent(".in-ntc-t");
        t.eq(await p.textContent(".in-ntp-txt"), summary, "同一条错误");
        if (scene.name === "notice") {
          t.ok(summary.includes("Port 25565") && !/\p{Script=Han}/u.test(summary), summary);
          t.eq(await p.textContent(".in-ntp-acts .k-btn"), "Use 25568 and start", "端口不分组");
          t.ok((await p.locator(".in-ntp-txt").last().textContent()).includes("(runtime/bin/java)"), "路径保持原样");
        } else t.ok(summary.includes(raw), "缺少消息时原文可读");
        await p.evaluate(() => Object.defineProperty(navigator, "clipboard", { value: { writeText: async v => { window.copied = v; } } }));
        await p.click(".in-ntp-acts .k-btn-ico");
        t.eq(await p.evaluate(() => window.copied), raw, "复制原始报错");
        t.eq(await checkLanguage(p, scene, "en"), [], "操作不会互相遮挡");
      });
    }
  },

  "切换语言不会改写隧道名、节点名、地址或复制值，轮询按状态更新": async t => {
    const [scene] = scenes("^detail-net/bound$");
    const game = { ...scene.state.tunnels[0], platformName: "Alpha {port}", nodeName: "East {node}" };
    await t.state({ ...scene.state, tunnels: [game] });
    const packs = [];
    const page = await t.open(scene.hash, { lang: "en", reducedMotion: "reduce", setup: async ctx => {
      ctx.on("request", req => {
        const path = new URL(req.url()).pathname;
        if (path.includes("/locales/en/")) packs.push(path.split("/").pop());
      });
      await ctx.clock.install();
    } });
    await page.waitForSelector(".nt-card");
    t.eq(await page.textContent(".nt-meta-name"), game.platformName, "平台隧道名不取词");
    t.eq(await page.textContent(".nt-node-tag"), "#12345 East {node}", "节点编号原样显示");
    t.eq(await page.textContent(".nt-addr-val"), game.publicAddr, "地址原值");
    await page.evaluate(() => Object.defineProperty(navigator, "clipboard", { value: { writeText: async v => { window.copied = v; } } }));
    await page.click(".nt-copy-slot button");
    t.eq(await page.evaluate(() => window.copied), game.publicAddr, "整串复制");
    await t.state({ tunnels: [{ ...game, online: false, running: false, lastError: "timeout" }] });
    await page.clock.fastForward(3100);
    await page.waitForSelector(".nt-err-bar:not([hidden])");
    t.eq(await page.textContent(".nt-err-txt"), "timeout", "旧错误回退原文");
    t.eq(await page.locator(".nt-copy-slot button").count(), 0, "无可用地址不能复制");
    t.eq((await page.textContent(".nt-card-foot .k-btn")).trim(), "Start tunnel", "启动入口跟随状态");
    t.eq(await page.evaluate(() => window.__mdLanguageTest.misses), [], "轮询后词包完整");
    t.eq([...new Set(packs)].sort(), ["create.js", "detail.js", "home.js", "install.js", "network.js", "shell.js"], "只请求这一页用得到的词包");
  },

  "详情页侧栏、启动步骤和 IPv6 地址完整可读": async t => {
    for (const scene of scenes("^detail/(starting|settings|ipv6|port)$")) {
      const width = scene.name === "settings" ? 1280 : 320;
      await visit(t.browser, scene, { width, lang: "fr" }, async page => {
        t.eq(await checkLanguage(page, scene, "fr"), [], scene.name);
        t.eq(await page.textContent('.in-tab[data-tab="net"]'), "En ligne", "使用真实联机页标签");
        if (scene.name === "settings") {
          t.eq(await page.locator(".in-snav").evaluate(el => el.offsetWidth), 200, "侧栏宽度不变");
          const aligned = await page.locator(".in-snav").evaluate(el => {
            const selected = el.querySelector(".in-tab.is-on").getBoundingClientRect();
            const slider = el.querySelector(".k-slide-hl").getBoundingClientRect();
            return Math.abs(selected.top - slider.top) <= 1 && Math.abs(selected.height - slider.height) <= 1;
          });
          t.ok(aligned, "上方分类折行后选中框仍对齐");
          const lines = await page.locator(".in-sub.is-on").evaluate(el => el.offsetHeight > parseFloat(getComputedStyle(el).minHeight));
          t.ok(lines, "启动与内存换行后增高");
        } else if (scene.name === "ipv6") {
          const addr = page.locator(".in-addr-v");
          t.eq(await addr.textContent(), scene.state.tunnels[0].publicAddr, "地址和端口不变");
          t.eq(await addr.locator("span").last().textContent(), "1234]:25565", "端口与最后一组地址相连");
          t.ok(await addr.evaluate(el => el.scrollWidth <= el.clientWidth + 1), "地址在复制键旁完整显示");
        } else if (scene.name === "starting") {
          t.ok(await page.locator(".in-boot-steps").evaluate(el => el.clientHeight > parseFloat(getComputedStyle(el).lineHeight)),
            "启动步骤放不下时换行");
        }
      });
    }
  },

  "窄屏浮层里的图标键：中文四边照旧各伸出 4 px，外语挨得近的两侧收窄": async t => {
    for (const [id, target] of [["detail/notice", ".in-ntp-acts .k-btn-ico:last-child"], ["console/font", ".in-cpop .k-step .k-btn-ico"]]) {
      const [scene] = scenes("^" + id + "$");
      for (const lang of [undefined, "de"]) await visit(t.browser, scene, { width: 768, lang }, async page => {
        const reach = await tapReach(page.locator(target));
        t.ok(reach.length > 0, id);
        const side = lang ? 2 : 4;
        t.eq(reach.filter(r => [[r.left, side], [r.right, side], [r.top, 4], [r.bottom, 4]].some(([got, want]) => Math.abs(got - want) > 1)), [], `${id} ${lang || "中文"}`);
        if (lang) t.eq(await checkLanguage(page, scene, lang), [], id + " 没有重叠");
      });
    }
  },

  "窄屏「更多」菜单的操作名放不下时折行显示全文，中文仍排一行": async t => {
    const [scene] = scenes("^detail/menu$");
    for (const lang of ["fr", "ja", undefined]) await visit(t.browser, scene, { width: 320, lang }, async page => {
      const rows = await page.locator(".k-menu-it").evaluateAll(els => els.map(el => {
        const label = el.querySelector(".k-menu-lbl");
        return { text: label.textContent, cut: label.scrollWidth > label.clientWidth + 1, height: el.offsetHeight };
      }));
      t.eq(rows.filter(r => r.cut), [], (lang || "中文") + " 没有省略号");
      const heights = [...new Set(rows.map(r => r.height))].sort((a, b) => a - b);
      if (lang) {
        t.eq(heights[0], 42, lang + " 放得下的项不增高");
        t.eq(await checkLanguage(page, scene, lang), [], lang);
        // 译文放不放得下随系统的字体而变。把第一项换成一定放不下的长度，核对它折行、增高，没有省略号。
        const long = await page.locator(".k-menu-it").first().evaluate(el => {
          const label = el.querySelector(".k-menu-lbl");
          label.textContent = Array(6).fill(label.textContent).join(" ");
          return { cut: label.scrollWidth > label.clientWidth + 1, height: el.offsetHeight };
        });
        t.ok(!long.cut && long.height > 42, lang + " 放不下的一项折行增高 " + JSON.stringify(long));
        // 排版检查自己能认出省略号：换回单行再查一次。
        await page.addStyleTag({ content: ".k-menu .k-menu-lbl { white-space: nowrap !important; }" });
        const kinds = (await checkLanguage(page, scene, lang)).map(x => x.kind);
        t.ok(kinds.length > 0 && kinds.every(kind => kind === "省略号"), lang + " 单行时应当报出省略号 " + kinds);
      } else t.eq(heights, [42], "中文每项一样高");
    });
  },

  "停用自建隧道仅在使用同一全局配置时提示语音联动": async t => {
    const name = "生存服 · 朋友";
    for (const same of [true, false]) {
      const game = { id: "game", provider: "custom", purpose: "game", boundInstance: name, autoStart: true, remotePort: 25565 };
      const voice = { ...game, id: "voice", purpose: "voice", serverAddr: same ? "" : "voice.example.invalid" };
      await t.state({ stage3: { frps: { addr: "game.example.invalid", port: 7000, tokenSet: true } }, tunnels: [game, voice] });
      const page = await t.open("#/inst/" + encodeURIComponent(name) + "/net", { reducedMotion: "reduce" });
      await page.click(".np-frpp .k-sw");
      const tip = await page.getAttribute(".np-frps-foot button", "data-tip");
      t.eq(tip.includes("语音隧道"), same, "语音隧道是否联动");
      t.ok(tip.includes("跟随") && tip.includes("游戏隧道"), "说明影响对象及跟随启动设置");
    }
  },

  "改端口并启动时切到另一台，成功、写入失败和启动失败均写清原服务器": async t => {
    for (const [lang, fail] of [[undefined, ""], ["de", "write"], ["en", "start"]]) {
      const origin = { ...instance, lastStartError: "端口被占用", startPortBusy: { port: 25565, suggest: 25568 } };
      await t.state({ instances: [origin, other], starts: [], tunnels: [] });
      const page = await t.open("#/inst/Origin/console", { lang, reducedMotion: "reduce" });
      await page.waitForSelector(".in-ntc .k-btn");
      t.allowStatus(409);
      const calls = [];
      const hold = t.hold();
      const reject = r => r.fulfill({ status: 409, json: {
        ok: false, error: "服务器已经在运行了", errorMsg: { id: "start.running" }, safeSummary: true,
      } });
      await page.route("**/instances/*/properties", async r => {
        calls.push(new URL(r.request().url()).pathname);
        await hold.wait;
        return fail === "write" ? reject(r) : r.continue();
      });
      await page.route("**/instances/*/start", r => {
        calls.push(new URL(r.request().url()).pathname);
        return fail === "start" ? reject(r) : r.continue();
      });
      await page.click(".in-ntc .k-btn");
      await t.until(() => calls.length === 1, "发出修改端口请求");
      await page.evaluate(() => { location.hash = "#/inst/Second/console"; });
      await page.waitForSelector('.in-nm:text-is("Second")');
      hold.open();
      const text = await page.textContent(".k-toast-msg");
      t.ok(text.includes("Origin") && !text.includes("Second"), text);
      t.eq(text.includes("25568"), fail !== "write", "只在端口已改好时给出新端口");
      t.eq(calls, fail === "write" ? ["/api/instances/Origin/properties"] :
        ["/api/instances/Origin/properties", "/api/instances/Origin/start"], "所有操作只针对发起时的服务器");
      if (lang) {
        t.ok(!/\p{Script=Han}/u.test(text), text);
        t.eq(await page.evaluate(() => window.__mdLanguageTest.misses), [], "切换服务器后仍能取词");
      }
    }
  },

  "换节点的步骤和告警按消息显示，没有可用的消息时告警用类别的译文，中文照后端原句": async t => {
    const [scene] = scenes("^detail-net/moved$");
    // 用已有的消息代替步骤和告警自己的消息，核对显示的是消息，不是按类别准备的那一句。
    const step = { id: "install.download" }, titleMsg = { id: "start.running" }, noteMsg = { id: "start.port.occupied", args: { port: "25565" } };
    const raw = { title: "后端标题", note: "后端说明" };
    const warnings = [
      { ...raw, kind: "old-local-kept", titleMsg, noteMsg },
      { ...raw, kind: "old-platform-kept", titleMsg: { id: "future.unknown" }, noteMsg },
      { ...raw, kind: "voice-move-failed" },
      { ...raw, kind: "future" },
    ];
    for (const lang of ["en", undefined]) {
      const hold = t.hold();
      let polls = 0;
      const setup = ctx => ctx.route("**/api/tasks/task-tunnel-move-*", async r => {
        const res = await r.fetch(), body = await res.json(), task = body.data;
        if (lang) task.warnings = warnings;
        if (++polls === 1) {
          task.ended = false;
          Object.assign(task.steps[0], { status: "running", nameMsg: step });
        } else await hold.wait;
        await r.fulfill({ response: res, json: body });
      });
      await visit(t.browser, { ...scene, options: { setup }, act: null }, { lang }, async (page, c) => {
        const text = (msg, original) => page.evaluate(async args => (await import("./js/core/dom.js")).msgText(...args), [msg, original]);
        await page.click(".nt-card-acts .k-btn");
        await page.locator(".np-nd[data-node]:not([aria-disabled=true])").first().click();
        await page.click(".nt-act-btn");
        const doing = await text(step, "创建新隧道");
        await t.until(async () => (await page.textContent(".nt-act-btn")).trim() === doing + "…", "主键写正在做的步骤 " + doing);
        hold.open();
        const got = await page.textContent(".nt-warn-txt");
        const [kept] = c.mock.state.taskList.at(-1).warnings;
        t.eq(got, lang ? [
          await text(titleMsg) + ": " + await text(noteMsg),
          await text({ id: "detail.address.platformKept" }),
          await text({ id: "detail.address.voiceFailed" }),
          raw.title + ": " + raw.note,
        ].join(" ") : kept.title + "：" + kept.note, lang || "中文");
      });
    }
  },

  "修改隧道失败、撤回失败、离开以后才失败，外语界面里的提示没有中文": async t => {
    t.allowStatus(409);
    const reject = r => r.fulfill({ status: 409, json: { ok: false, error: "服务器已经在运行了", errorMsg: { id: "start.running" }, safeSummary: true } });
    const [bound] = scenes("^detail-net/new$"), [custom] = scenes("^detail-net/custom$");
    const open = async scene => {
      await t.state(scene.state);
      const page = await t.open(scene.hash, { lang: "de", reducedMotion: "reduce" });
      await page.waitForSelector(scene.ready);
      return page;
    };
    // 每条提示由结论和原因两个编号组成，按词包里的译文核对。
    const toasts = async (page, ids) => {
      const read = () => page.locator(".k-toast-msg").allTextContents();
      await t.until(async () => (await read()).length >= ids.length, async () => "提示 " + JSON.stringify(await read()));
      const want = await page.evaluate(async ids => {
        const { tr } = await import("./js/core/i18n.js");
        return ids.map(([what, reason]) => tr("toast.reason", "", { what: tr(what, ""), reason: tr(reason, "") }));
      }, ids);
      t.eq(await read(), want, "提示");
      t.ok(!/\p{Script=Han}/u.test(want.join("")), want.join(" "));
      t.eq(await page.evaluate(() => window.__mdLanguageTest.misses), [], "没有缺译");
    };

    // 平台回了成功却没有给出隧道。
    const first = await open({ ...bound, state: { ...bound.state, accounts: { openfrp: { state: "connected" } } } });
    await first.click('.np-vcard[data-via="openfrp"]');
    await first.route("**/api/accounts/openfrp/tunnels", r => r.request().method() === "POST" ? r.fulfill({ json: { ok: true, data: {} } }) : r.continue());
    await first.locator(".np-nd[data-node]:not([aria-disabled=true])").first().click();
    await first.click(".nt-act-btn");
    await toasts(first, [["request.failed", "detail.address.tunnelMissing"]]);

    // 停用时第二步失败，第一步也撤不回去；连现状都读不到时整个撤回失败。
    for (const paths of [["**/api/tunnels/self/autostart", "**/api/tunnels/self/start"], ["**/api/tunnels/self/autostart", "**/api/tunnels"]]) {
      const page = await open(custom);
      await page.click(".np-frpp .k-sw");
      let stopped = false; // 先读到一次现状、停下来以后再失败
      page.on("request", r => { if (r.url().endsWith("/self/stop")) stopped = true; });
      for (const path of paths) await page.route(path, r => stopped ? reject(r) : r.continue());
      await page.click(".np-frps-foot button");
      await toasts(page, [["request.failed", "start.running"], ["detail.address.saveFailed", "start.running"]]);
    }

    // 已经换到别的页面，剩下的几步才失败。
    const page = await open(custom);
    await page.click(".np-frpp .k-sw");
    const hold = t.hold();
    let asked = false;
    await page.route("**/api/tunnels/self/autostart", async r => { asked = true; await hold.wait; await reject(r); });
    await page.click(".np-frps-foot button");
    await t.until(() => asked, "已发出第二步");
    await page.evaluate(() => { location.hash = "#/"; });
    await page.waitForSelector(".hm-page .hm-lc");
    hold.open();
    await toasts(page, [["request.failed", "start.running"]]);
  },

  "停止自建隧道的结果按实际关联关系说明游戏与语音，不关闭其他服务器": async t => {
    for (const linked of [false, true]) {
      const game = { id: "game", provider: "custom", purpose: "game", autoStart: true, running: true, online: true,
        boundInstance: instance.name, remotePort: 25565, localPort: 25565 };
      const voice = { ...game, id: "voice", purpose: "voice", serverAddr: linked ? "" : "voice.example.invalid" };
      const spare = { ...game, id: "other", boundInstance: other.name, remotePort: 25570 };
      await t.state({ instances: [instance, other], tunnels: [game, voice, spare],
        stage3: { frps: { addr: "game.example.invalid", port: 7000, tokenSet: true } } });
      const page = await t.open("#/inst/Origin/net", { reducedMotion: "reduce" });
      await page.click(".np-frpp .k-sw");
      await page.click(".np-frps-foot button");
      const text = await page.textContent(".k-toast-msg");
      t.ok(text.includes("这台服务器") && text.includes("游戏隧道") && text.includes("取消") && text.includes("跟随"), text);
      t.eq(text.includes("语音隧道"), linked, "只说明实际联动的隧道");
      for (const item of t.mock.state.tunnels) {
        const stopped = item.id === "game" || (linked && item.id === "voice");
        t.eq([item.running, item.autoStart], [!stopped, !stopped], item.id);
      }
    }
  },
};
