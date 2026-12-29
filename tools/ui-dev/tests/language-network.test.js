"use strict";

const { scenes, visit, openScene } = require("../scenes");
const { leaks } = require("./pseudo");
const { audit } = require("./narrow");

const scene = name => scenes("^network/" + name + "$")[0];
const misses = page => page.evaluate(() => [...window.__mdLanguageTest.misses, ...window.__mdLanguageTest.failed]);
const use = '.np-nbar [data-value="use"]';
const create = '.np-nbar [data-value="new"]';

module.exports = {
  "联机面板的伪语言覆盖地址、平台、权限、重试和旧响应": async t => {
    for (const sample of scenes("^network/")) {
      await visit(t.browser, sample, { lang: "pseudo" }, async p => {
        t.eq(await leaks(p, sample.root, sample.allow), [], sample.id);
        if (sample.root === ".s3-page") t.eq(await leaks(p, "#wnav"), [], sample.id + " 底栏");
        t.eq(await misses(p), [], sample.id);
      });
    }
  },

  "五种外语保留节点标签、带宽倍率、端口与编号": async t => {
    for (const lang of ["en", "ja", "ko", "de", "fr"]) {
      await visit(t.browser, scene("tags"), { width: 320, lang }, async p => {
        const first = p.locator('[data-node="11"]');
        t.eq(await audit(p, { root: ".np-root" }), [], lang);
        const tags = await first.locator(".np-tag").allTextContents();
        t.ok(tags.includes("UDP") && tags.includes("HTTPS"), tags);
        t.ok(tags.includes(["de", "fr"].includes(lang) ? "100 Mbps × 1,5" : "100 Mbps × 1.5"), tags);
        t.ok((await p.getAttribute(create, "data-tip")).includes("25565"), "端口不分组");
        await first.click();
        t.eq(await p.getAttribute(".wbtn-next", "aria-disabled"), null, "选择可用节点");
        await p.fill(".np-nsearch input", "#11");
        await p.waitForSelector(".np-nd:only-child");
        t.ok((await p.textContent(".np-ngh-cnt")).includes("1"), "按筛选后的列表计数");
        t.eq(await misses(p), [], lang);
      });
    }
  },

  "切换列表同步读屏与刷新提示，封禁结论与平台原话分别处理": async t => {
    const p = await openScene(t, scene("banned"), { lang: "en" });
    const search = p.locator(".np-nsearch input");
    const refresh = p.locator(".np-nbar > .k-btn-ico");
    const labels = async (name, reload) => {
      t.eq(await search.getAttribute("placeholder"), name);
      t.eq(await search.getAttribute("aria-label"), name);
      t.eq(await refresh.getAttribute("aria-label"), reload);
      t.eq(await refresh.getAttribute("data-tip"), reload);
    };
    await labels("Search tunnels", "Refresh tunnel list");
    const tips = await p.locator(".np-trow").evaluateAll(list => list.map(el => el.dataset.tip));
    t.eq(tips[1], "Banned by the platform", "无原因时只显示一次");
    t.ok(tips[2].includes("来自平台 {port}") && tips[2].includes("banned"), tips[2]);
    t.ok(tips[3].includes("See (URL omitted)") && !tips[3].includes("网址"), tips[3]);
    t.ok(tips[4].includes("UDP") && tips[6].includes("HTTP") && !tips[6].includes("UDP"), "按实际协议提示");
    t.ok(tips[5].includes("25565") && tips[5].includes("25566"), "端口不分组");
    t.eq(await p.textContent('[data-proxy="76"] .np-trow-meta'), "Node #12345 · Local port 25566");
    t.eq(await p.textContent('[data-proxy="71"] .np-trow-name'), "游戏");
    t.eq(await p.textContent('[data-proxy="71"] .np-trow-meta'), "节点甲 · Local port 25565");
    await p.click(create);
    await p.waitForSelector(".np-nd");
    await labels("Search nodes", "Refresh node list");
    await p.click(use);
    await p.waitForSelector(".np-trow");
    await labels("Search tunnels", "Refresh tunnel list");
    await p.click('[data-proxy="71"]');
    t.eq(await misses(p), []);
    await p.click(".wbtn-next");
    await p.waitForURL(/#\/task\//);
    t.eq(t.mock.state.lastCreate.tunnel, { provider: "natfrp", proxyId: "71" });
  },

  "授权、网络失败与连接状态按消息取词，局域网不返回原文或参数": async t => {
    for (const [key, selector, contains] of [
      ["timeout", ".np-auth-err", "Authorization timed out"],
      ["legacy", ".np-auth-err", "原平台返回的说明"],
      ["unreadable", ".np-auth-err", "SakuraFrp access key"],
      ["failed", ".np-nlist .k-state-t1", "Can’t connect to OpenFrp"],
      ["tunnel-error", ".np-nlist .k-state-t1", "The platform isn’t responding"],
    ]) {
      await visit(t.browser, scene(key), { lang: "en" }, async p => {
        const text = await p.textContent(selector);
        t.ok(text.includes(contains), text);
        t.eq(await misses(p), [], key);
      });
    }
    const p = await openScene(t, scene("timeout"), { lang: "en" });
    const status = () => p.evaluate(async () => (await (await fetch("/api/accounts")).json()).data.openfrp);
    t.eq((await status()).lastErrorMsg?.id, "network.open.timeout");
    await t.state({ local: false });
    const remote = await status();
    t.eq(["lastError" in remote, "lastErrorMsg" in remote, remote.reason], [false, false, "authTimeout"]);
  },

  "按系统说明密钥保存方式，连接失败显示平台错误，取消授权不打开外部页面": async t => {
    for (const [key, phrase] of [["key", "Windows"], ["key-linux", "secret.key"], ["key-mac", "Keychain"]]) {
      await visit(t.browser, scene(key), { lang: "en" }, async (p, c) => {
        const tip = await p.getAttribute(".np-keyb .k-sw", "data-tip");
        t.ok(tip.includes(phrase) && tip.includes("restarting"), tip);
        if (key === "key") {
          c.allowStatus(400);
          await c.state({ accounts: { natfrp: { keyReject: true } } });
          await p.fill(".np-keyrow input", "mock");
          await p.click(".np-keyrow .np-kbtn");
          await p.waitForSelector(".np-auth-err:not(:empty)");
          t.ok((await p.textContent(".np-auth-err")).includes("SakuraFrp"), "平台拒绝");
        }
        t.eq(await misses(p), [], key);
      });
    }
    const p = await openScene(t, scene("pending"), { lang: "en" });
    await p.click(".np-auth-row .k-btn");
    await p.waitForSelector(".np-auth-row .np-kbtn:enabled");
    t.eq(t.mock.state.accounts.openfrp.state, "none");
    t.allowStatus(502);
    await t.state({ accounts: { openfrp: { authResult: "unreachable" } } });
    await p.click(".np-auth-row .np-kbtn");
    await p.waitForSelector(".np-auth-err");
    t.ok((await p.textContent(".np-auth-err")).includes("Can’t connect to OpenFrp"), "授权失败");
    t.eq(await misses(p), []);
  },

  "旧平台响应只给封禁字段，原因原样保留且通用结论只出现一次": async t => {
    const p = await openScene(t, scene("legacy-tunnels"), { lang: "en" });
    const tips = await p.locator(".np-trow").evaluateAll(els => els.map(el => el.dataset.tip));
    t.eq(tips, ["This tunnel has been banned by the platform.", "This tunnel was banned by the platform: 平台原话"]);
    t.eq(await misses(p), []);
  },

  "德文联机地址保留原端口、命令和复制内容，公网端口错误可就地改正": async t => {
    await visit(t.browser, scene("linux"), { lang: "de", width: 320 }, async p => {
      const hint = await p.getAttribute(".np-lanp .np-lb", "data-tip");
      t.ok(hint.includes("sudo ufw allow 25565/tcp") &&
        hint.includes("sudo firewall-cmd --permanent --add-port=25565/tcp && sudo firewall-cmd --reload"), hint);
      t.eq(await p.locator(".np-pubhint .k-link").count(), 1, "整句只含一个可点击的设置链接");
      t.eq(await misses(p), []);
    });
    const p = await openScene(t, scene("frps-invalid"), { lang: "de", width: 320 });
    const field = p.locator(".np-frps-sec .np-inp");
    t.ok((await p.textContent(".np-fmsg")).includes("65535"), "端口上界保持原格式");
    await field.fill("45555");
    t.eq(await p.textContent(".np-fmsg"), "");
    await p.evaluate(() => Object.defineProperty(navigator, "clipboard", {
      configurable: true, value: { writeText: async value => { window.copiedAddress = value; } },
    }));
    await p.click(".np-frpp .np-bigaddr .k-btn-ico");
    t.eq(await p.evaluate(() => window.copiedAddress), "relay.example.invalid:45555");
    t.eq(await misses(p), []);
    await p.click(".wbtn-next");
    await p.waitForURL(/#\/task\//);
    t.eq(t.mock.state.lastCreate.tunnel, { provider: "custom", remotePort: 45555 });
  },
};
