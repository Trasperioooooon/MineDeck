"use strict";

const { scenes, visit, openScene } = require("../scenes");
const { leaks } = require("./pseudo");
const { audit } = require("./narrow");
const { checkLayout } = require("./language-layout");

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

  "窄屏外语的占位地址、授权按钮和节点筛选都放得下，点击区不重叠": async t => {
    // 依次为没有局域网地址和 frps 时的占位、等待授权的长按钮、换行后的「公开招人」开关。
    for (const name of ["empty", "pending", "sakura"]) {
      for (const lang of ["en", "ja", "ko", "de", "fr"]) {
        const sample = scene(name);
        await visit(t.browser, sample, { width: 320, lang }, async p => {
          t.eq(await checkLayout(p, sample.root), [], name + " " + lang);
        });
      }
    }
  },

  "端口和编号在文字、悬停、占位和读屏名称里都不加千位分隔符": async t => {
    for (const name of ["lan", "direct", "linux", "frps", "frps-invalid", "tunnels", "banned", "tags", "manage-frps"]) {
      const sample = scene(name);
      await visit(t.browser, sample, { lang: "en" }, async p => {
        const words = await p.locator(sample.root).evaluate(root => [root, ...root.querySelectorAll("*")].flatMap(el => [
          ...[...el.childNodes].filter(n => n.nodeType === Node.TEXT_NODE).map(n => n.data),
          ...["data-tip", "title", "placeholder", "aria-label"].map(key => el.getAttribute(key) || ""),
        ]).filter(text => /\d{4}|\d,\d{3}/.test(text)));
        t.ok(words.length, name + "：应当出现端口或编号");
        t.eq(words.filter(text => /\d,\d{3}/.test(text)), [], name);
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
      ["failed", ".np-nlist .k-state-t1", "Couldn’t reach the remote server"],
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
    // 真实后端按底层的网络错误补提示并带上它的消息，这里显示的是提示。
    t.ok((await p.textContent(".np-auth-err")).includes("Couldn’t reach the remote server"), "授权失败");
    t.eq(await misses(p), []);
  },

  "修复提示只有中文时外语界面改用报错的固定句子，中文界面仍显示原提示": async t => {
    // 与真实后端在 Mac 钥匙串被拒时的回答一致。提示来自系统的密钥存储，没有消息。
    const denied = { ok: false, safeSummary: true, error: "访问密钥没能保存", errorMsg: { id: "network.sakura.invalid" },
      hint: "已取消钥匙串授权，当前无法读写已保存的密钥；请在系统弹窗中允许访问后再试" };
    // 报错的参数里带着平台原话，不能替换。
    const detail = { ...denied, errorMsg: { id: "network.failure.detail", args: { provider: "OpenFrp", detail: "平台原话" } } };
    const own = { ...detail, hintMsg: { id: "network.failure.retry" } };
    // 旧后端连不上平台时只有中文提示。报错的那句只带平台名，并且包含同样的操作建议。
    const offline = { ...denied, error: "连不上 SakuraFrp，请检查网络后重试", hint: "连不上远端服务器，请检查网络、代理或稍后再试",
      errorMsg: { id: "network.failure.unreachable", args: { provider: "SakuraFrp" } } };
    const cases = [["en", denied, "Couldn’t save the access key"], ["en", detail, denied.hint], ["en", own, "The platform isn’t responding"],
      ["en", offline, "Can’t connect to SakuraFrp"], ["zh-CN", denied, denied.hint], [undefined, denied, denied.hint]];
    for (const [lang, json, want] of cases) {
      await visit(t.browser, scene("key-mac"), { lang }, async (p, c) => {
        c.allowStatus(500);
        await p.route("**/api/accounts/natfrp/key", route => route.fulfill({ status: 500, json }));
        await p.fill(".np-keyrow input", "mock");
        await p.click(".np-keyrow .np-kbtn");
        await p.waitForSelector(".np-auth-err:not(:empty)");
        const text = await p.textContent(".np-auth-err");
        t.ok(text.startsWith(want), `${lang || "不打开试验"}：${text}`);
        if (lang) t.eq(await misses(p), [], lang);
      });
    }
    // 节点列表的错误状态走同一条规则。
    await visit(t.browser, { ...scene("nodes"), ready: ".np-vias", async act(p) {
      await p.route("**/api/accounts/openfrp/nodes*", route => route.fulfill({ status: 500, json: denied }));
      await p.click('.np-vcard[data-via="openfrp"]');
      await p.waitForSelector(".np-nlist .k-state");
    }, before: c => c.allowStatus(500) }, { lang: "en" }, async p => {
      const text = await p.textContent(".np-nlist .k-state-t1");
      t.ok(text.endsWith("Couldn’t save the access key"), text);
      t.eq(await misses(p), []);
    });
  },

  "新建和导入隧道失败时按消息显示平台的结论，封禁没有原因时只说一次": async t => {
    const connected = { state: "connected" };
    const manage = scene("manage-nodes");
    const p = await openScene(t, { ...manage, state: { ...manage.state, accounts: { openfrp: connected, natfrp: connected } } }, { lang: "en" });
    t.allowStatus(400, 502);
    const submit = async () => {
      await p.click(".np-bar-right .nt-act-btn:enabled");
      const message = p.locator(".k-toast.is-err .k-toast-msg");
      await message.waitFor();
      const text = await message.textContent();
      await p.click(".k-toast .k-toast-x");
      await message.waitFor({ state: "detached" });
      return text;
    };
    await p.click('[data-node="12"]');
    await t.state({ accounts: { openfrp: { createFail: "rejected" } } });
    let text = await submit();
    t.ok(text.endsWith("OpenFrp rejected this request: 隧道数量已达上限"), text);
    await t.state({ accounts: { openfrp: { createFail: "createdNoId" } } });
    text = await submit();
    t.ok(text.includes("already created on the platform") && !/\p{Script=Han}/u.test(text), text);

    await p.click('.np-vcard[data-via="natfrp"]');
    await p.waitForSelector('[data-node="5"]');
    await p.click(use);
    await p.click('[data-proxy="700001"]');
    // 列表取回以后才被封禁。平台没给原因，后端的原文只有结论。
    await t.state({ accounts: { natfrp: { tunnels: [{ proxyId: "700001", name: "game", type: "tcp", nodeId: 5, localPort: 25565, banned: "已被平台封禁" }] } } });
    text = await submit();
    t.eq(text.match(/banned/g).length, 1, text);
    t.ok(!/\p{Script=Han}/u.test(text), text);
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
