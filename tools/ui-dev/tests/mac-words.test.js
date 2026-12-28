// Mac 上的平台说法和四处显示方式，照 docs/计划/2026-12-27-Mac平台说法-对照表.md。
// Windows 和 Linux 的说法由各自页面的用例守着，这里只看 Mac 形态。
"use strict";

const FORGE = "机械动力整合包", SURV = "生存服 · 朋友";
const instUrl = (name, tail = "") => `#/inst/${encodeURIComponent(name)}${tail ? "/" + tail : ""}`;
const MAC = { platform: "darwin", base: "/Volumes/Games/MineDeck" };
const tip = (page, sel) => page.getAttribute(sel, "data-tip");

module.exports = {
  "Mac 窗口：各页的说法照对照表，不提 Windows": async t => {
    const now = Date.parse("2026-12-15T10:00:00+08:00");
    await t.state({ ...MAC, files: { tree: { [FORGE]: [{ n: "shared", d: true, t: now, link: "inside", c: [] }] } } });
    const open = async (hash, ready) => {
      const page = await t.open(hash, { host: "mac" });
      await page.waitForSelector(ready);
      return page;
    };

    let page = await open("#/settings/about", ".sab-tag");
    t.eq(await page.textContent(".sab-tag"), "Mac 本地 Minecraft 开服工具", "关于页的副标题");

    page = await open("#/settings/tunnels", ".stn-frpc");
    const frpc = await tip(page, ".stn-frpc");
    t.ok(frpc.includes("若文件无故消失，重新启动隧道时会重新下载。") && !frpc.includes("Windows"), "樱花 frpc 的说明：" + frpc);
    t.ok(frpc.includes("/Volumes/Games/MineDeck/runtimes/frpc/natfrp"), "frpc 的位置用正斜杠：" + frpc);

    page = await open(instUrl(FORGE, "files"), '.fm-row[data-n="shared"]');
    await page.click('.fm-row[data-n="shared"]', { button: "right" });
    await page.waitForSelector(".k-menu .k-menu-it");
    for (const label of ["重命名", "移动到…", "删除"])
      t.eq(await tip(page, `.k-menu .k-menu-it:has(.k-menu-lbl:text-is("${label}"))`), "链接请在访达里处理", "链接的「" + label + "」");

    page = await open(instUrl(SURV, "settings/jvm"), ".st-jv .st-path");
    const run = await tip(page, ".st-jv .st-path");
    t.ok(run.includes("./run.sh") && !run.includes("run.bat"), "启动脚本的悬停：" + run);

    page = await open(instUrl(FORGE, "world/map"), ".wd-prow input");
    t.eq(await page.getAttribute(".wd-prow input", "placeholder"), "或输入文件夹 / ZIP 路径，如 /Volumes/Games/SkyCity", "地图路径的例子");

    const said = await page.evaluate(async () => {
      const [{ words }, { MCP_HEAD_TIP, readTip }] = await Promise.all([import("/js/core/env.js"), import("/js/pages/settings/ai-shared.js")]);
      return { all: Object.values(words()), mcp: MCP_HEAD_TIP(), read: readTip() };
    });
    t.eq(said.all.filter(s => /Windows|资源管理器|\.bat|[A-Z]:\\/.test(s)), [], "词表里 Mac 的一份不提 Windows");
    t.ok(said.mcp.includes("路径中的用户名与程序文件夹") && !said.mcp.includes("Windows"), "外部 AI 的脱敏说明：" + said.mcp);
    t.ok(said.read.includes("替换用户名、局域网 IP") && !said.read.includes("Windows"), "读取本机文件的说明：" + said.read);
  },

  "Mac 窗口：关于页只留版本号，查到新版本也不出小点": async t => {
    await t.state({ ...MAC, startupUpdate: { tag: "v99.0.0", sizeBytes: 1000000 } });
    const page = await t.open("#/settings/about", { host: "mac" });
    await page.waitForSelector(".sab-v");
    await t.until(async () => (await page.textContent(".sab-v")).startsWith("v"), "版本号画出来");
    const got = await page.evaluate(() => {
      const grp = document.querySelector(".sab-up").closest(".sab-grp");
      const seen = el => !!el && el.getClientRects().length > 0;
      return {
        title: grp.querySelector(".sab-gt").textContent, label: grp.getAttribute("aria-label"), text: grp.innerText,
        btn: seen(grp.querySelector(".sab-act")), channel: seen(grp.querySelector(".k-seg")), silent: seen(grp.querySelector("[data-sab-sw=checkUpdateOnStart]")),
        dot: seen(document.querySelector(".st-nav-dot")),
      };
    });
    t.eq([got.title, got.label, got.btn, got.channel, got.silent, got.dot], ["版本", "版本", false, false, false, false], "只留版本号");
    t.ok(!got.text.includes("99.0.0") && !got.text.includes("更新"), "不提新版本：" + got.text);
  },

  "Mac 窗口：远程管理的防火墙只给一句说明，没有命令和复制键": async t => {
    await t.state(MAC);
    const page = await t.open("#/settings/remote", { host: "mac" });
    await page.waitForSelector(".sr-fw .sr-cmd");
    t.eq(await page.evaluate(() => {
      const fld = document.querySelector(".sr-fw"), lbl = fld.querySelector(".sr-lb span");
      return [lbl.textContent, lbl.dataset.tip || "", fld.querySelector(".sr-cmd").innerText.trim(), fld.querySelector("button").getClientRects().length];
    }), ["防火墙", "", "macOS 询问是否允许传入连接时，请选择「允许」", 0], "防火墙一栏");
  },

  "Mac 窗口：有采集能力时开放音乐共享，旧系统隐藏入口并拦住直接地址": async t => {
    await t.state(MAC);
    let page = await t.open(instUrl(FORGE, "ext/music"), { host: "mac" });
    await page.waitForSelector(".ex-mus .ex-src");
    t.eq(await page.locator(".in-snav .in-sub").evaluateAll(els => els.map(b => b.dataset.sub)), ["gameai", "companion", "music"], "支持按程序采集");
    await t.state({ music: { cap: "none" } });
    page = await t.open(instUrl(FORGE, "ext/gameai"), { host: "mac" });
    await page.waitForSelector(".in-snav .in-sub");
    t.eq(await page.evaluate(() => [...document.querySelectorAll(".in-snav .in-sub")].map(b => b.dataset.sub)), ["gameai", "companion"], "扩展的子页");
    await page.evaluate(h => { location.hash = h; }, instUrl(FORGE, "ext/music"));
    await t.until(() => page.evaluate(() => !location.hash.endsWith("/ext/music") && !document.querySelector(".ex-mus")), "回到别的子页");
  },

  "Mac 窗口：下载存好、没存成各弹一条提示": async t => {
    const page = await t.open("#/", { host: "mac" });
    await page.waitForSelector(".hm-strip");
    await page.evaluate(() => window.__mdDownloadDone({ folder: "文稿" }));
    await page.waitForSelector(".k-toast");
    t.eq([await page.textContent(".k-toast-msg"), await page.locator(".k-toast.is-err").count()], ["已保存到 文稿", 0], "存好了");
    await page.click(".k-toast");
    await page.waitForSelector(".k-toast", { state: "detached" });
    await page.evaluate(() => window.__mdDownloadDone({ folder: "文稿", error: "服务器返回 HTTP 404" }));
    await page.waitForSelector(".k-toast.is-err");
    t.eq(await page.textContent(".k-toast-msg"), "下载失败", "没存成先给结论");
    await page.click('.k-toast-acts button:has-text("详情")');
    await page.waitForSelector("#dialogs .k-dlg");
    t.ok((await page.textContent("#dialogs .k-dlg")).includes("服务器返回 HTTP 404"), "原文在详情里");
  },

  "从浏览器打开 Mac 上的 MineDeck：说法同窗口版，复制的快捷键看打开界面的这台电脑": async t => {
    await t.state(MAC);
    for (const [platform, keys] of [["MacIntel", "⌘C"], ["Win32", "Ctrl+C"], ["Linux x86_64", "Ctrl+C"]]) {
      const page = await t.open("#/settings/about", {
        setup: ctx => ctx.addInitScript(p => Object.defineProperty(Navigator.prototype, "platform", { get: () => p }), platform),
      });
      await t.until(async () => (await page.textContent(".sab-tag")) === "Mac 本地 Minecraft 开服工具", "程序信息到了以后换成 Mac 的说法");
      t.eq(await page.evaluate(() => document.querySelector(".sab-act").getClientRects().length), 0, "没有检查更新");
      const body = await page.evaluate(async () => {
        const { showCopyFallback } = await import("/js/kit/copy.js");
        showCopyFallback("abc");
        return document.querySelector("#dialogs .k-dlg").textContent;
      });
      t.ok(body.includes(`电脑上按 ${keys} 复制。`), platform + "：" + body);
    }
  },
};
