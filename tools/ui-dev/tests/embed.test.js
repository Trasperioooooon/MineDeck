// 嵌入模式（远端 MineDeck 装进本机窗口 1280×760 的框里，地址带 ?embed=cloud，见 docs/计划/2026-12-15-云服务器连接-草图说明.md 第四节）：
// 判断「是窗口」还得是顶层页面；embed=cloud 且不是顶层才进嵌入模式——不画自己的标题栏、整页按 1280×760 排、
// 外链经 postMessage 交给外层页面开。顶层页面（含窗口版）带 ?embed=cloud 不进嵌入模式，行为照旧。
// 「不是顶层」用仿真后端 /__test/frame 套一层 iframe 模拟（server.js 里只在测试里用的路由）。
"use strict";

const ready = page => page.waitForSelector("#pages > .pg", { state: "attached" });

// 开一页「外层页面套 iframe」：外层是 /__test/frame，框里是 src 指定的地址（默认正好 1280×760）。
// 返回 { page, frame }：page 是外层页面（收 postMessage、改框大小都在这边），frame 是框里的页面。
async function openFramed(t, src, o = {}) {
  const page = await t.open("", { path: "/__test/frame", query: "?src=" + encodeURIComponent(src), ...o });
  let frame = null;
  await t.until(() => {
    frame = page.frames().find(f => f !== page.mainFrame() && /^https?:/.test(f.url()));
    return !!frame;
  }, "框里的页面出现");
  return { page, frame };
}

// 框里读运行环境（和页面同一个模块实例）
const envOf = frame => frame.evaluate(async () => {
  const { env } = await import("./js/core/env.js");
  return { isWindow: env.isWindow, isEmbed: env.isEmbed };
});

module.exports = {
  "嵌入·顶层页面带 ?embed=cloud 不进嵌入模式：标题栏照常画，整页仍按 1280×800 的基准缩": async t => {
    let page = await t.open("#/", { query: "?embed=cloud" });
    await ready(page);
    let r = await page.evaluate(async () => {
      const { env } = await import("./js/core/env.js");
      const tb = document.getElementById("titlebar");
      return {
        isWindow: env.isWindow, isEmbed: env.isEmbed,
        tb: !!tb, logo: !!tb && !!tb.querySelector(".tb-logo"),
        h: tb ? Math.round(tb.getBoundingClientRect().height) : 0,
        hVar: getComputedStyle(document.documentElement).getPropertyValue("--h-titlebar").trim(),
        keys: document.querySelectorAll(".tb-wc").length,
        zoom: document.documentElement.style.zoom,
      };
    });
    t.eq([r.isWindow, r.isEmbed], [false, false], "顶层页面带 ?embed=cloud 不进嵌入模式，也不是窗口版");
    t.eq([r.tb, r.logo, r.h, r.hVar], [true, true, 40, "40px"], "标题栏照常画（40 高，左边小图标）");
    t.eq(r.keys, 0, "浏览器里照旧不画窗口三键");
    t.eq(r.zoom, "", "1280×800 不缩放");

    // 压到 1280×760：顶层仍按 800 的基准缩（760/800 = 0.95），不是嵌入模式的 760 基准
    page = await t.open("#/", { query: "?embed=cloud", viewport: { width: 1280, height: 760 } });
    await ready(page);
    await t.until(() => page.evaluate(() => document.documentElement.style.zoom === "0.95"), "顶层页面按 800 的基准缩到 0.95");
  },

  "嵌入·iframe 里带 ?embed=cloud 进嵌入模式：不画标题栏，1280×760 下比例为 1，压小按 760 的基准缩": async t => {
    const { page, frame } = await openFramed(t, "/?embed=cloud#/");
    await ready(frame);
    await t.until(() => frame.evaluate(() => document.documentElement.style.zoom === ""), "框正好 1280×760 时不缩放");
    const r = await frame.evaluate(async () => {
      const { env } = await import("./js/core/env.js");
      const { currentScale } = await import("./js/shell/scale.js");
      return {
        isWindow: env.isWindow, isEmbed: env.isEmbed,
        w: window.innerWidth, h: window.innerHeight,
        tb: !!document.getElementById("titlebar"),
        hVar: getComputedStyle(document.documentElement).getPropertyValue("--h-titlebar").trim(),
        keys: document.querySelectorAll(".tb-wc").length,
        zoom: document.documentElement.style.zoom,
        scale: document.documentElement.dataset.scale,
        current: currentScale(),
      };
    });
    t.eq([r.isWindow, r.isEmbed], [false, true], "框里进嵌入模式，不算窗口版");
    t.eq([r.w, r.h], [1280, 760], "框正好 1280×760");
    t.eq([r.tb, r.hVar, r.keys], [false, "0px", 0], "不画标题栏，它占的高度也让掉，没有窗口三键");
    t.eq([r.zoom, r.scale, r.current], ["", undefined, 1], "1280×760 下缩放比例为 1");

    // 把框压到 1024×608：按 min(1024/1280, 608/760) = 0.8 缩；拉回 1280×760 清空
    await page.evaluate(() => { const f = document.getElementById("f"); f.style.width = "1024px"; f.style.height = "608px"; });
    await t.until(() => frame.evaluate(() => document.documentElement.style.zoom === "0.8"), "框压小后按 760 的基准缩到 0.8");
    t.eq(await frame.evaluate(() => document.documentElement.dataset.scale), "0.8", "data-scale 记下比例");
    await page.evaluate(() => { const f = document.getElementById("f"); f.style.width = "1280px"; f.style.height = "760px"; });
    await t.until(() => frame.evaluate(() => document.documentElement.style.zoom === ""), "拉回 1280×760 清空缩放");
  },

  "嵌入·iframe 里注入宿主函数（模拟 WebView2 把包装注入进框）仍不算窗口版：isWindow 为 false，不画三键、照常缩放、不报窗口底色": async t => {
    const { page, frame } = await openFramed(t, "/?embed=cloud#/", { host: true, boot: "embed-boot-1" });
    await ready(frame);
    const r = await frame.evaluate(async () => {
      const { env } = await import("./js/core/env.js");
      return {
        hostFn: typeof window.hostWinClose === "function",
        boot: window.__MD_BOOT || "",
        isWindow: env.isWindow, isEmbed: env.isEmbed,
        tb: !!document.getElementById("titlebar"),
        keys: document.querySelectorAll(".tb-wc").length,
        splashHidden: document.getElementById("splash").hidden,
        splashAttr: document.documentElement.dataset.splash || "",
        bootSeen: sessionStorage.getItem("md_boot"),
      };
    });
    t.eq(r.hostFn, true, "宿主函数确实注入进了框里");
    t.eq(r.boot, "embed-boot-1", "冷启动编号确实注入进了框里");
    t.eq([r.isWindow, r.isEmbed], [false, true], "框里不算窗口版，进嵌入模式");
    t.eq([r.tb, r.keys], [false, 0], "不画标题栏和窗口三键（不画第二套窗口按钮）");
    t.eq([r.splashHidden, r.splashAttr, r.bootSeen], [true, "", null], "即使注入了启动编号也不播窗口版冷启动画面");

    // 缩放照做（不会再以为自己是窗口而跳过整页缩放）：压小框按 760 的基准缩
    await page.evaluate(() => { const f = document.getElementById("f"); f.style.width = "1024px"; f.style.height = "608px"; });
    await t.until(() => frame.evaluate(() => document.documentElement.style.zoom === "0.8"), "注入了宿主函数也照常整页缩放");

    // 不上报窗口底色（remote 的页面没有自己的窗口），也不调用 hostReady 等宿主函数
    await frame.waitForTimeout(700); // 上报有 400 毫秒的合并，同时也远超两帧 rAF
    t.eq(t.mock.state.config.chromeColor, "", "嵌入模式不上报窗口底色");
    t.eq(await frame.evaluate(() => window.__host), [], "嵌入模式不调用 hostReady 等宿主函数");
  },

  "嵌入·有几项没保存的修改只报给外层：一加载先说没有，改了、放弃了各说一次，没变不再说": async t => {
    const { page, frame } = await openFramed(t, `/?embed=cloud#/inst/${encodeURIComponent("机械动力整合包")}/files`);
    await frame.waitForSelector(".fm-list .fm-row[data-n]", { timeout: 8000 });
    const saw = async (count, msg) => {
      await t.until(() => page.evaluate(() => window.__unsavedMsgs.length > 0), msg);
      t.eq(await page.evaluate(() => window.__unsavedMsgs.splice(0)), [{ type: "minedeck:unsaved", count }], msg);
    };
    await saw(0, "一加载先说没有");
    await frame.click('.fm-row[data-n="eula.txt"] .fm-nm');
    await frame.waitForSelector(".fm-ed .px-ed");
    await frame.fill(".px-ed", "eula=true\n# 改了\n");
    await saw(1, "改了：说有一项");
    await page.waitForTimeout(1300);
    t.eq(await page.evaluate(() => window.__unsavedMsgs), [], "没变就不再说");
    await frame.click(".k-sbar-discard");
    await saw(0, "放弃了：说没有了");
    // 一改就说，不等每秒看的那一次：量十次里从打字到说出去最久的一次，靠每秒看的话总有几次要等大半秒
    let worst = 0;
    for (let k = 0; k < 10; k++) {
      const at = page.evaluate(() => new Promise(done => addEventListener("message", function on(e) { if (e.data.type === "minedeck:unsaved") { removeEventListener("message", on); done(Date.now()); } })));
      const typed = await frame.evaluate(n => { const el = document.querySelector(".px-ed"), now = Date.now(); el.value += "# " + n + "\n"; el.dispatchEvent(new Event("input", { bubbles: true })); return now; }, k);
      worst = Math.max(worst, await at - typed);
      await frame.click(".k-sbar-discard");
      await t.until(() => page.evaluate(() => window.__unsavedMsgs.at(-1)?.count === 0), "又放弃了");
      await page.waitForTimeout(110);
    }
    t.ok(worst < 400, `最久的一次隔了 ${worst} 毫秒`);
  },

  "嵌入·旧外层未声明支持刷新时，框内刷新键仍询问本页修改": async t => {
    const { page, frame } = await openFramed(t, "/?embed=cloud#/inst/" + encodeURIComponent("机械动力整合包") + "/files");
    await frame.click('.fm-row[data-n="eula.txt"] .fm-nm');
    await frame.fill(".px-ed", "eula=true\n# 修改\n");
    await frame.focus(".px-ed");
    await page.keyboard.press("F5");
    await t.until(async () => await frame.locator('.k-dlg [data-key="cancel"]').count() === 1, "在框内询问");
    await frame.click('.k-dlg [data-key="cancel"]');
    t.ok((await frame.inputValue(".px-ed")).includes("修改"), "取消仍保留草稿");
  },

  "嵌入·有没有在上传只报给外层（有、没有各一次，不带别的），框里自己不为外层弹框，外层发来的消息不理": async t => {
    const NAME = "机械动力整合包";
    const { page, frame } = await openFramed(t, `/?embed=cloud#/inst/${encodeURIComponent(NAME)}/files`);
    await frame.waitForSelector(".fm-list .fm-row[data-n]", { timeout: 8000 });
    const said = () => page.evaluate(() => window.__heldMsgs.splice(0));
    const saw = async (want, msg) => { await t.until(() => page.evaluate(() => window.__heldMsgs.length > 0), msg); t.eq(await said(), want, msg); };
    await saw([{ type: "minedeck:held", on: false, refresh: true }], "一加载先说没有，并声明可以转发刷新键");
    await page.waitForTimeout(400);
    for (const end of ["传完", "取消"]) {
      await t.state({ files: { uploadHold: 1 } });
      await frame.setInputFiles(".fm > input[type=file]:not([webkitdirectory])", ["a.txt", "b.txt"].map(n => ({ name: n, mimeType: "text/plain", buffer: Buffer.from(n) })));
      await frame.click('#dialogs [data-key="ok"]');
      await t.until(() => !!t.mock.state.files.uploadGo, "上传停在半路");
      await saw([{ type: "minedeck:held", on: true }], "开始传：说有");
      await page.evaluate(() => { for (const type of ["minedeck:other", "minedeck:held", "minedeck:leave"]) document.getElementById("f").contentWindow.postMessage({ type, id: 1, on: false }, "*"); });
      await page.waitForTimeout(200);
      t.eq([await said(), await page.evaluate(() => window.__msgs), await frame.evaluate(() => document.querySelectorAll("#dialogs .k-dlg").length)], [[], [], 0], "外层发什么都不理、不答、不弹框");
      if (end === "传完") await t.state({ files: { uploadHold: 0 } });
      else await frame.click('.fm-foot [aria-label="取消上传"]');
      await saw([{ type: "minedeck:held", on: false, failed: false }], `${end}：说没有了`);
      await frame.waitForFunction(() => !(document.querySelector('.fm-acts [aria-label="上传…"]') || {}).dataset?.hold);
      await page.waitForTimeout(400);
    }
  },

  "嵌入·框里点外部链接：外层页面收到 minedeck:open-url 且不开新窗口，非 http/https 的地址不发": async t => {
    const { page, frame } = await openFramed(t, "/?embed=cloud#/");
    await ready(frame);
    const popups = [];
    t.ctx.on("page", p => popups.push(p.url()));
    // 框里摆一个外链（固定定位，真鼠标点得到）
    await frame.evaluate(() => {
      const a = document.createElement("a");
      a.id = "lnk-ext";
      a.href = "https://example.com/path?q=1";
      a.textContent = "外链";
      a.style.cssText = "position:fixed;left:20px;top:20px;z-index:99;";
      document.body.append(a);
    });
    const before = frame.url();
    await frame.click("#lnk-ext");
    await t.until(() => page.evaluate(() => window.__msgs.length === 1), "外层页面收到一条消息");
    t.eq(await page.evaluate(() => window.__msgs), [{ type: "minedeck:open-url", url: "https://example.com/path?q=1" }], "外层收到外链消息");
    t.eq(frame.url(), before, "框里的页面没有被带到别的网站去");
    t.eq(popups, [], "没有开新窗口");

    // openURL 和 window.open 走同样的规矩：只有 http/https 的外站地址发出去
    const r = await frame.evaluate(async () => {
      const host = await import("./js/core/host.js");
      host.openURL("ftp://example.com/x");          // 别的协议：不发
      host.openURL("mailto:a@example.com");         // 别的协议：不发
      host.openURL("/?embed=cloud#/settings"); // 同源：不发
      host.openURL("https://example.com/two");      // 发
      const w = window.open("https://example.com/three"); // 发，且没有窗口对象可给
      return { winOpenNull: w === null };
    });
    t.eq(r.winOpenNull, true, "window.open 被拦下，不返回窗口对象");
    await t.until(() => page.evaluate(() => window.__msgs.length === 3), "外层再收到两条消息");
    t.eq(await page.evaluate(() => window.__msgs.slice(1)), [
      { type: "minedeck:open-url", url: "https://example.com/two" },
      { type: "minedeck:open-url", url: "https://example.com/three" },
    ], "只有 http/https 的外站地址发出去");
    t.eq(popups, [], "仍然没有开新窗口");
  },

  "嵌入·点击新建页 EULA 外链只发一条消息": async t => {
    const { page, frame } = await openFramed(t, "/?embed=cloud#/new");
    await ready(frame);
    const popups = [];
    t.ctx.on("page", p => popups.push(p.url()));

    // 真实入口：新建服务器选择原版并走到配置步骤，点 EULA 链接（自身 onclick 调 openLink）
    await frame.click('[data-core="vanilla"]');
    await frame.waitForSelector("#wnav .wbtn-next");
    for (let i = 0; i < 4; i++) {
      if (await frame.$("#nw-eula a")) break;
      await frame.click("#wnav .wbtn-next");
      await frame.waitForTimeout(150);
    }
    await frame.waitForSelector("#nw-eula a");
    await frame.click("#nw-eula a");
    await page.waitForTimeout(150);
    t.eq(await page.evaluate(() => window.__msgs), [
      { type: "minedeck:open-url", url: "https://aka.ms/MinecraftEULA" },
    ], "点击真实 EULA 链接只应发送一条消息");
    t.eq(popups, [], "没有开新窗口");
  },

  "嵌入·点插件卡片外链只发一条消息，不加入清单": async t => {
    const { page, frame } = await openFramed(t, "/?embed=cloud#/new");
    const writes = [], popups = [];
    t.ctx.on("page", p => popups.push(p.url()));
    page.on("request", r => {
      if (r.method() === "POST" && new URL(r.url()).pathname === "/api/modcart") writes.push(r.postDataJSON().projectIds);
    });
    await frame.waitForSelector(".s3-vrow.is-on");
    await frame.click("#wnav .wbtn-next");
    const link = frame.locator('.mc-card[data-pid="essentialsx"] .mc-ext');
    const url = await link.evaluate(a => a.href);
    await link.click();
    await t.until(() => page.evaluate(() => window.__msgs.length > 0), "外层收到链接");
    await frame.click('.mc-card[data-pid="luckperms"]');
    await frame.waitForSelector('.mc-crow[data-rk="mr:luckperms"]');
    t.eq(writes, [["luckperms"]], "只加入直接点击的卡片");
    t.eq(await page.evaluate(() => window.__msgs), [{ type: "minedeck:open-url", url }], "卡片外链只打开一次");
    t.eq(popups, [], "没有开新窗口");
  },

  "嵌入·点助手回答里的外链收起控制台和页头浮层，每次只交给外层一次": async t => {
    const name = "机械动力整合包";
    await t.state({ ai: { preset: "custom", model: "mock", baseUrl: "https://example.invalid" }, asst: { reset: true } });
    const { page, frame } = await openFramed(t, "/?embed=cloud#/inst/" + encodeURIComponent(name) + "/console");
    await frame.waitForSelector("#assistant-root", { state: "attached" });
    await frame.click('[data-dock="ai"]');
    await frame.fill(".as-ta", "端口连不上怎么办");
    await frame.press(".as-ta", "Enter");
    const link = frame.locator(".as-md a[href]").last();
    await link.waitFor();
    await frame.waitForSelector(".as-snd:not(.is-stop)");
    const url = await link.evaluate(a => a.href);
    const expected = [];
    for (const [button, pop] of [['[aria-label="字号和编码"]', ".in-cpop"], [".in-ntc-t", ".in-ntp"]]) {
      await frame.click(button);
      await frame.waitForSelector(pop);
      await link.click();
      await t.until(async () => await frame.locator(pop).count() === 0, "点击外链收起 " + pop);
      expected.push({ type: "minedeck:open-url", url });
      await t.until(() => page.evaluate(n => window.__msgs.length >= n, expected.length), "外层收到链接");
      t.eq(await page.evaluate(() => window.__msgs), expected, "每次点击只打开一次");
    }
  },

  "嵌入·框内保留拖放保护：拦截空白处和输入框文件拖放，放行局部拖放区和输入框文字拖入": async t => {
    const { frame } = await openFramed(t, "/?embed=cloud#/", { host: true });
    await ready(frame);
    const res = await frame.evaluate(() => {
      const box = document.createElement("div");
      const inp = document.createElement("input");
      const zone = document.createElement("div");
      zone.addEventListener("dragover", e => { e.preventDefault(); e.dataTransfer.dropEffect = "copy"; });
      box.append(inp, zone);
      document.body.append(box);

      const fire = (target, type, types) => {
        const dt = { types, dropEffect: "move" };
        const ev = new Event(type, { bubbles: true, cancelable: true });
        Object.defineProperty(ev, "dataTransfer", { value: dt });
        target.dispatchEvent(ev);
        return { prevented: ev.defaultPrevented, effect: dt.dropEffect };
      };
      return {
        bodyFileOver: fire(document.body, "dragover", ["Files"]),
        bodyFileDrop: fire(document.body, "drop", ["Files"]),
        bodyTextOver: fire(document.body, "dragover", ["text/plain"]),
        inpFileOver: fire(inp, "dragover", ["Files"]),
        inpTextOver: fire(inp, "dragover", ["text/plain"]),
        zoneOver: fire(zone, "dragover", ["Files"]),
      };
    });
    t.eq(res.bodyFileOver, { prevented: true, effect: "none" }, "空白处拖文件应拦截");
    t.eq(res.bodyFileDrop, { prevented: true, effect: "none" }, "空白处放文件应拦截");
    t.eq(res.bodyTextOver, { prevented: true, effect: "none" }, "空白处拖文字或链接应拦截");
    t.eq(res.inpFileOver, { prevented: true, effect: "none" }, "文件拖入输入框应拦截");
    t.eq(res.inpTextOver.prevented, false, "非文件文字拖入输入框应放行");
    t.eq(res.zoneOver, { prevented: true, effect: "copy" }, "局部已接管的拖放区应放行且保留 dropEffect");
  },

  "嵌入·两个入口（根地址和旧地址 /next/）顶层带 ?embed=cloud 打开：不跳走，查询串和 # 后面的地址原样留着": async t => {
    for (const path of ["/", "/next/"]) {
      for (const query of ["?embed=cloud", "?embed=cloud&theme=light", "?theme=light"]) {
        const page = await t.open("#/settings/about", { path, query });
        await ready(page);
        const u = new URL(page.url());
        t.eq([u.pathname, u.search, u.hash], [path, query, "#/settings/about"], `${path}${query}：地址原样留着`);
      }
    }
  },

  "嵌入·框里换页只改 #，?embed=cloud 一直留在地址上，刷新以后仍是嵌入模式": async t => {
    const { frame } = await openFramed(t, "/?embed=cloud#/");
    await ready(frame);
    // 经底部胶囊换页（路由只改 # 后面的）
    await frame.click('#dock [data-dock="settings"]');
    await frame.waitForFunction(() => location.hash === "#/settings/tunnels");
    let u = new URL(frame.url());
    t.eq([u.pathname, u.search, u.hash], ["/", "?embed=cloud", "#/settings/tunnels"], "换页只改 #，查询串留着");

    // 真正刷新框里的页面（用 location.reload 并确认旧文档已被替换）：参数还在，仍是嵌入模式
    await frame.evaluate(() => { window.__beforeReload = true; });
    const reloaded = frame.waitForNavigation({ waitUntil: "load" });
    await frame.evaluate(() => { setTimeout(() => location.reload(), 0); });
    await reloaded;
    await ready(frame);
    const r = await frame.evaluate(async () => {
      const { env } = await import("./js/core/env.js");
      return {
        reloaded: !window.__beforeReload,
        isEmbed: env.isEmbed,
        search: location.search,
        hash: location.hash,
        tb: !!document.getElementById("titlebar"),
      };
    });
    t.eq([r.reloaded, r.isEmbed, r.search, r.hash, r.tb], [true, true, "?embed=cloud", "#/settings/tunnels", false], "真正刷新以后文档已重建、仍是嵌入模式，地址上的参数和 # 没丢");
  },

  "嵌入·顶层窗口版行为不变：host: true 标题栏和三键照旧，带 ?embed=cloud 也仍是窗口版": async t => {
    let page = await t.open("#/", { host: true });
    await ready(page);
    await t.until(() => page.evaluate(() => window.__host.includes("hostReady")), "hostReady");
    let r = await page.evaluate(async () => {
      const { env } = await import("./js/core/env.js");
      return {
        isWindow: env.isWindow, isEmbed: env.isEmbed,
        keys: [...document.querySelectorAll("#titlebar .tb-wc")].map(b => b.getAttribute("aria-label")),
        hVar: getComputedStyle(document.documentElement).getPropertyValue("--h-titlebar").trim(),
      };
    });
    t.eq([r.isWindow, r.isEmbed], [true, false], "顶层窗口版照常是窗口版，不进嵌入模式");
    t.eq(r.keys, ["最小化", "最大化", "关闭"], "窗口三键照旧");
    t.eq(r.hVar, "40px", "标题栏高度照旧");

    // 顶层窗口版地址带 ?embed=cloud：参数只管版面，顶层不进嵌入模式，仍是窗口版
    page = await t.open("#/", { host: true, query: "?embed=cloud" });
    await ready(page);
    r = await page.evaluate(async () => {
      const { env } = await import("./js/core/env.js");
      return { isWindow: env.isWindow, isEmbed: env.isEmbed, keys: document.querySelectorAll("#titlebar .tb-wc").length };
    });
    t.eq([r.isWindow, r.isEmbed, r.keys], [true, false, 3], "顶层带 ?embed=cloud 仍是窗口版，三键照旧");
  },

  "嵌入·更换公网地址或回到入口地址时，编辑中的自建端口不失焦": async t => {
    await t.state({
      platform: "linux", headless: true,
      stage3: { frps: { addr: "frp.example.com", port: 7000, tokenSet: true } },
    });
    const { page, frame } = await openFramed(t, "/?embed=cloud&addr=mc.example.com#/inst/" + encodeURIComponent("机械动力整合包") + "/net");
    await frame.click(".np-frpp .k-sw");
    const input = await frame.waitForSelector(".np-frps-sec .np-inp");
    await input.fill("3000");
    await input.evaluate(el => { el.focus(); el.setSelectionRange(2, 2); });
    for (const publicHost of ["new.example.com", ""]) {
      await t.state({ publicHost });
      await frame.evaluate(async () => (await import("./js/core/data.js")).appInfo.refresh());
      const addr = (publicHost || "mc.example.com") + ":25566";
      await t.until(async () => await frame.textContent(".np-direct .np-bigaddr-mono") === addr, "更新左侧直连地址");
      t.eq(await input.evaluate(el => [document.activeElement === el, el.value, el.selectionStart, el.selectionEnd]),
        [true, "3000", 2, 2], "编辑节点、焦点和光标保持不变");
    }
    await page.keyboard.type("1");
    t.eq(await input.inputValue(), "30100", "下一次按键仍写入原光标位置");
  },

  "嵌入·带 addr 时联机页取本机给的地址：是「直连」且地址就是它；addr 不合格当没有；刷新后地址栏没了也还在": async t => {
    await t.state({ platform: "linux", headless: true, base: "/var/lib/minedeck" });
    const inst = encodeURIComponent("机械动力整合包");
    // 从根地址进（中转口的一次性入口最后跳的就是「/?embed=cloud&addr=…」）：界面就在根地址，addr 原样留在地址里
    const { frame } = await openFramed(t, `/?embed=cloud&addr=mc.example.com#/inst/${inst}/net`);
    await t.until(() => frame.evaluate(() => location.pathname === "/" && !!document.querySelector('script[src="js/main.js"]')).catch(() => false), "根地址就是界面，不再跳走", 8000);
    t.eq(await frame.evaluate(() => location.search), "?embed=cloud&addr=mc.example.com", "embed 和 addr 都还在地址里");
    await frame.waitForSelector(".nt-page .np-lan-split");
    t.eq(await frame.locator(".np-direct").count(), 1, "带 addr 时联机页是「直连」");
    t.eq(await frame.textContent(".np-direct .np-bigaddr-mono"), "mc.example.com:25566", "地址就是本机给的 addr");
    t.eq(await frame.textContent('.np-vcard[data-via="lan"] .np-vcard-name'), "直连 / 自建 frps", "卡片名字跟着换");
    t.eq(await frame.evaluate(() => sessionStorage.getItem("md_embed_addr")), "mc.example.com", "读到的存进了 sessionStorage");

    // 整页刷新、地址栏里没有 addr 了：sessionStorage 里还在，仍然是「直连」
    await frame.evaluate(() => {
      window.__beforeReload = 1;
      history.replaceState(null, "", "/?embed=cloud#/inst/" + encodeURIComponent("机械动力整合包") + "/net");
      location.reload();
    }).catch(() => {}); // 刷新会毁掉执行上下文，reject 是预期的
    await t.until(() => frame.evaluate(() => !window.__beforeReload).catch(() => false), "框应整页刷新", 8000);
    await frame.waitForSelector(".nt-page .np-lan-split");
    t.eq(await frame.locator(".np-direct").count(), 1, "刷新后地址栏没了 addr 也还在（sessionStorage）");
    t.eq(await frame.textContent(".np-direct .np-bigaddr-mono"), "mc.example.com:25566", "地址还在");

    // 判断函数的几处边界（Codex 12-19 复审）：末尾带根域点的本机名、IPv6 回环的别种写法不算公网；半截 IPv6 不算合法
    const edge = await frame.evaluate(async () => {
      const { isPublicHost } = await import("./js/core/public-host.js");
      const { isIPv6 } = await import("./js/core/host.js");
      return [isPublicHost("nas.local."), isPublicHost("localhost."), isPublicHost("::01"), isPublicHost("mc.example.com."), isIPv6("192.168.1.1::"), isIPv6("2001:db8::1")];
    });
    t.eq(edge, [false, false, false, true, false, true], "末尾带点、IPv6 回环别写法、半截 IPv6 的判断");

    // addr 不合格（带端口、带空格和 <、前后带空白、半截 IPv6）：当没有（每次开页都是全新上下文，sessionStorage 是空的）
    for (const bad of ["mc.example.com:25565", "a b<c", " mc.example.com", "192.168.1.1::"]) {
      const w = await openFramed(t, `/?embed=cloud&addr=${encodeURIComponent(bad)}#/inst/${inst}/net`);
      await w.frame.waitForSelector(".nt-page .np-lan-split");
      t.eq(await w.frame.locator(".np-direct").count(), 0, `addr=${JSON.stringify(bad)} 不合格，当没有`);
      t.eq(await w.frame.textContent('.np-vcard[data-via="lan"] .np-vcard-name'), "局域网 / 自建 frps", "卡片名字照旧");
      t.eq(await w.frame.locator(".np-pubhint").count(), 1, "没取到地址时照旧局域网那块加淡字");
    }
  },

  "嵌入·权限报错就地显示时也使用云端说法，原文仍可用于详情": async t => {
    await t.state({ platform: "linux", headless: true });
    const { frame } = await openFramed(t, "/?embed=cloud#/");
    await ready(frame);
    const inputs = [
      "AI 设置仅支持在经 SSH 转发打开的管理页里修改（含 Key 和接口地址）",
      "保存到本机文件夹仅支持在经 SSH 转发打开的管理页里操作（远程管理时请直接下载）",
      "公网地址设置仅支持在本机或由远程管理员修改",
      "配置内网穿透隧道仅支持在本机或由远程管理员操作",
    ];
    const errors = await frame.evaluate(async texts => {
      const { ApiError } = await import("./js/core/api.js");
      return texts.map(raw => {
        const e = new ApiError({ raw, status: 403 });
        return [e.hint || e.message, e.message, e.raw];
      });
    }, inputs);
    t.eq(errors[3][0], "配置内网穿透隧道仅支持用 SSH 方式连接这台云服务器时操作，或由远程管理员操作", "保留两种操作条件");
    for (const [i, [display, message, raw]] of errors.entries()) {
      t.eq([raw, message], [inputs[i], inputs[i]], "详情和原文保持不变");
      t.ok(display.includes("用 SSH 方式连接这台云服务器时"), "就地错误使用云端表述：" + display);
      t.eq(display.includes("远程管理员"), inputs[i].includes("远程管理员"), "保留管理员条件");
    }
  },

  "嵌入·仅本机的 403 在摘要和表单中沿用云服务器说法，详情保留原文": async t => {
    await t.state({ platform: "linux", headless: true });
    const raw = "存放文件夹仅支持在经 SSH 转发打开的管理页里修改";
    const display = "存放文件夹仅支持用 SSH 方式连接这台云服务器时修改";
    const check = at => at.evaluate(async raw => {
      const { ApiError } = await import("./js/core/api.js");
      const { errSummary } = await import("./js/kit/toast.js");
      const { formDialog } = await import("./js/kit/form-dialog.js");
      const err = new ApiError({ status: 403, raw });
      formDialog({ title: "提交", onSubmit() { throw err; }, onErrorDetail: s => { window.detail = s; } });
      return [
        errSummary("修改失败", err),
        errSummary("修改失败", new ApiError({ status: 403, raw, fields: { safeSummary: false } })),
        errSummary("修改失败", new ApiError({ status: 500, raw })),
        errSummary("修改失败", new ApiError({ status: 403, raw, hint: "更换背景图仅支持在经 SSH 转发打开的管理页里或远程管理员会话下操作" })),
      ];
    }, raw);
    const { frame } = await openFramed(t, "/?embed=cloud#/");
    await ready(frame);
    const result = await check(frame);
    await frame.click('.k-dlg [data-key="ok"]');
    await frame.click(".k-dlg-err button");
    t.eq([await frame.textContent(".k-dlg-err span"), await frame.evaluate(() => window.detail)], [display, raw], "表单提示与详情");
    t.eq(result, [
      { text: "修改失败：" + display, raw }, { text: "修改失败", raw },
      { text: "修改失败：" + raw, raw },
      { text: "修改失败：更换背景图仅支持用 SSH 方式连接这台云服务器时或在远程管理员会话下操作", raw },
    ], "摘要保留权限条件和原文，尊重摘要标志和状态码");
    const page = await t.open("#/", { query: "?embed=cloud" });
    await ready(page);
    t.eq((await check(page))[0], { text: "修改失败：" + raw, raw }, "顶层浏览器保持原文");
  },

  "嵌入·Linux 上「仅本机」的说法换成「用 SSH 方式连接这台云服务器」（localOnly 只改说法）": async t => {
    await t.state({ platform: "linux", headless: true, base: "/var/lib/minedeck" });
    const { frame } = await openFramed(t, "/?embed=cloud#/");
    await ready(frame);
    const r = await frame.evaluate(async () => {
      const { env, localOnly } = await import("./js/core/env.js");
      return {
        isEmbed: env.isEmbed, isLinux: env.isLinux,
        a: localOnly("changePath"),
        old: localOnly("公网地址仅支持在本机修改，或由远程管理员修改"),
        b: localOnly("host"),
        c: localOnly("pending"),
        d: localOnly("storage"),
      };
    });
    t.eq([r.isEmbed, r.isLinux], [true, true], "框里是嵌入模式且是 Linux");
    t.eq(r.old, "公网地址仅支持用 SSH 方式连接这台云服务器时修改，或由远程管理员修改", "兼容穿透设置页");
    t.eq(r.a, "更改存放路径仅支持用 SSH 方式连接这台云服务器时操作", "「仅支持在本机」换说法");
    t.eq(r.b, "仅支持用 SSH 方式连接这台云服务器时操作", "「仅支持在运行 MineDeck 的电脑上」换说法");
    t.eq(r.c, "远程管理仅可查看清单；处理文件请用 SSH 方式连接这台云服务器后操作。", "「请在运行 MineDeck 的电脑上」换说法");
    t.eq(r.d, "仅支持用 SSH 方式连接这台云服务器时操作", "整句换掉");
  },
};
