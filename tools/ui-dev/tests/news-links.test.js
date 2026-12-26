// 资讯的正文和外链（js/pages/news/body.js、js/lib/news-sites.js）：内容从网上取，按不可信的画。
// 名单里的网站点了直接打开，名单外的先弹确认框、确认以前什么都不发生；窗口版、嵌入模式、浏览器里都一样。
"use strict";

const ready = page => page.waitForSelector("#pages > .pg", { state: "attached" });

// 在页面（或框）里直接用真的模块画一段正文，外面套一个能按 id 找链接的盒子
const draw = (page, src) => page.evaluate(async text => {
  const { bodyEl } = await import("./js/pages/news/body.js");
  document.getElementById("fx")?.remove();
  const ctx = { run: async fn => fn(), wait: p => p }; // 路由给的 ctx 里只用到这两样
  const box = bodyEl(ctx, text);
  box.id = "fx";
  box.style.cssText = "position:fixed;left:20px;top:60px;width:600px;z-index:9;background:#222;padding:12px";
  document.body.append(box);
  return box.innerHTML;
}, src);

const dialog = page => page.locator("#dialogs .k-dlg");
const gone = (t, page) => t.until(async () => (await dialog(page).count()) === 0, "确认框关掉");
const settle = page => page.waitForTimeout(150);
const LINKS = "[好的](https://docs.papermc.io/paper/aikars-flags) [别处](https://evil.example.com/a?b=1#c) [冒充](https://modrınth.com:8443/) [明文](http://modrinth.com/)";

module.exports = {
  "资讯·名单按解析后的主机名比，冒充的、带账号的、别的协议都不算": async t => {
    const page = await t.open("#/");
    await ready(page);
    const got = await page.evaluate(async () => {
      const { isTrusted, parseLink } = await import("./js/lib/news-sites.js");
      const yes = ["https://modrinth.com/project/gvQqBUqZ", "https://docs.papermc.io/", "https://MineDeck.cn/docs/", "https://github.com/a/b#c"];
      const no = ["https://evilmodrinth.com/", "https://modrinth.com.evil.net/", "https://evil.net/modrinth.com", "https://evil.net/?https://modrinth.com/",
        "https://gist.github.com/x", "https://a.github.io/", "https://modrinth.com:8443/", "https://modrinth.com./"];
      const bad = ["https://modrinth.com@evil.net/", "https://u:p@modrinth.com/", "http://modrinth.com/", "javascript:alert(1)", "data:text/html,x", "file:///c:/x", "//modrinth.com/", "/api/shutdown", "", null];
      return { yes: yes.filter(u => !isTrusted(u)), no: no.filter(isTrusted), noParse: no.filter(u => !parseLink(u)), bad: bad.filter(u => parseLink(u) || isTrusted(u)) };
    });
    t.eq(got, { yes: [], no: [], noParse: [], bad: [] }, "判断不对的地址");
  },

  "资讯·窗口版：名单里的直接交给系统浏览器，名单外的确认以前不交、取消不交、点「打开」才交": async t => {
    const page = await t.open("#/", { host: true });
    await ready(page);
    await draw(page, LINKS);
    const opened = () => page.evaluate(() => window.__host.filter(x => x.startsWith("hostOpenURL")));
    await page.click("#fx >> text=好的");
    await settle(page);
    t.eq(await opened(), ["hostOpenURL https://docs.papermc.io/paper/aikars-flags"], "名单里的直接打开");
    t.eq(await dialog(page).count(), 0, "名单里的不弹确认框");

    const other = page.locator("#fx >> text=别处");
    t.eq(await other.evaluate(a => [a.hasAttribute("href"), a.getAttribute("role"), a.tabIndex]), [false, "link", 0], "名单外的不带 href，键盘走得到");
    await other.click();
    await dialog(page).waitFor();
    await settle(page);
    t.eq((await opened()).length, 1, "确认以前什么都不交给宿主");
    t.eq(await page.locator("#dialogs .nw-site-ask").textContent(), "evil.example.com", "确认框里写出完整的域名");
    await page.click('#dialogs [data-key="cancel"]');
    await settle(page);
    t.eq((await opened()).length, 1, "取消了就不打开");
    await other.click({ button: "middle" });
    await other.click({ modifiers: ["ControlOrMeta"] });
    await settle(page);
    t.eq((await opened()).length, 1, "中键、Ctrl 加点也绕不过确认");
    await page.click('#dialogs [data-key="ok"]');
    await t.until(async () => (await opened()).length === 2, "点「打开」以后交给宿主");
    t.eq((await opened())[1], "hostOpenURL https://evil.example.com/a?b=1#c", "交的是原来的地址");
    await gone(t, page);

    // 键盘：回车同点一下。形近字冒充的写成转码的样子，看得出来
    await page.locator("#fx >> text=冒充").focus();
    await page.keyboard.press("Enter");
    await dialog(page).waitFor();
    t.eq(await page.locator("#dialogs .nw-site-ask").textContent(), "xn--modrnth-ufb.com:8443", "转码的域名和端口都写出来");
    await page.keyboard.press("Escape");
    await settle(page);
    t.eq((await opened()).length, 2, "Esc 等于取消");
    // http 的不成链接，点了什么都没有
    const plain = page.locator("#fx a", { hasText: "明文" });
    t.eq(await plain.evaluate(a => a.getAttributeNames()), [], "http 的只剩字");
    await plain.click();
    await settle(page);
    t.eq([(await opened()).length, await dialog(page).count()], [2, 0], "点了没反应");
  },

  "资讯·解析以后变长的地址：确认框照样写出去哪个网站，名单里的照样直接打开": async t => {
    // 路径里的 { } 解析以后各变成三个字符。原文不超长、解析以后超过上限的，以前确认框是空的，点「打开」却照样打开
    const page = await t.open("#/", { host: true });
    await ready(page);
    const LONG = "https://evil.example.com/" + "{".repeat(190);
    const KNOWN = "https://modrinth.com/mod/" + "}".repeat(190);
    await page.evaluate(async ([long, known]) => {
      const { wireLink } = await import("./js/pages/news/body.js");
      document.getElementById("fx")?.remove();
      const ctx = { run: async fn => fn(), wait: p => p };
      const box = document.createElement("div");
      box.id = "fx";
      box.style.cssText = "position:fixed;left:20px;top:60px;width:600px;z-index:9;background:#222;padding:12px";
      for (const [text, href] of [["名单外", long], ["名单里", known]]) {
        const a = document.createElement("a");
        a.textContent = text;
        box.append(wireLink(ctx, a, href), " ");
      }
      document.body.append(box);
    }, [LONG, KNOWN]);
    const opened = () => page.evaluate(() => window.__host.filter(x => x.startsWith("hostOpenURL")));
    const want = "https://evil.example.com/" + "%7B".repeat(190);
    t.ok(want.length > 500, "样例解析以后超过上限：" + want.length);

    const known = page.locator("#fx >> text=名单里");
    t.eq(await known.evaluate(a => [a.getAttribute("href").length > 500, a.target]), [true, "_blank"], "名单里的仍是直接打开的链接");

    const other = page.locator("#fx >> text=名单外");
    t.eq(await other.evaluate(a => a.hasAttribute("href")), false, "名单外的不带 href");
    await other.click();
    await dialog(page).waitFor();
    await settle(page);
    t.eq(await page.locator("#dialogs .nw-site-ask").textContent(), "evil.example.com", "确认框里写出去哪个网站");
    t.eq((await opened()).length, 0, "确认以前什么都不交给宿主");
    await page.click('#dialogs [data-key="ok"]');
    await t.until(async () => (await opened()).length === 1, "点「打开」以后交给宿主");
    t.eq((await opened())[0], "hostOpenURL " + want, "打开的就是确认框说的那个网站");
    await gone(t, page);
  },

  "资讯·嵌入模式：名单外的确认以前外层页面收不到消息，确认以后只收到一条": async t => {
    const page = await t.open("", { path: "/__test/frame", query: "?src=" + encodeURIComponent("/?embed=cloud#/") });
    let frame = null;
    await t.until(() => { frame = page.frames().find(f => f !== page.mainFrame() && /^https?:/.test(f.url())); return !!frame; }, "框里的页面出现");
    await ready(frame);
    await draw(frame, LINKS);
    const msgs = () => page.evaluate(() => window.__msgs.map(m => m.url));
    await frame.click("#fx >> text=好的");
    await t.until(async () => (await msgs()).length === 1, "名单里的直接交给外层");
    await frame.click("#fx >> text=别处");
    await dialog(frame).waitFor();
    await settle(page);
    t.eq((await msgs()).length, 1, "确认以前外层收不到");
    await frame.click('#dialogs [data-key="ok"]');
    await t.until(async () => (await msgs()).length === 2, "确认以后交给外层");
    await settle(page);
    t.eq(await msgs(), ["https://docs.papermc.io/paper/aikars-flags", "https://evil.example.com/a?b=1#c"], "各一条，不重复");
  },

  "资讯·浏览器里：名单里的是新标签页的普通链接，名单外的确认以后才开新标签页": async t => {
    const page = await t.open("#/", { setup: ctx => ctx.route(/^https?:\/\/(?!127\.0\.0\.1)/, r => r.fulfill({ body: "ok" })) });
    await ready(page);
    await draw(page, LINKS);
    t.eq(await page.locator("#fx >> text=好的").evaluate(a => [a.href, a.target, a.rel]), ["https://docs.papermc.io/paper/aikars-flags", "_blank", "noopener noreferrer"], "名单里的");
    const tabs = [];
    t.ctx.on("page", p => tabs.push(p));
    await page.click("#fx >> text=别处");
    await dialog(page).waitFor();
    await settle(page);
    t.eq(tabs.length, 0, "确认以前不开");
    await page.click('#dialogs [data-key="ok"]');
    await t.until(() => tabs.length === 1, "确认以后开新标签页");
    await t.until(() => tabs[0].url() === "https://evil.example.com/a?b=1#c", () => "新标签页的地址：" + tabs[0].url());
    t.eq(await page.evaluate(() => location.pathname), "/", "本页没有被带走");
  },

  "资讯·正文里的恶意写法只显示成字：没有脚本、图片、事件属性，也没有能点的坏链接": async t => {
    const page = await t.open("#/", { host: true });
    await ready(page);
    const html = await draw(page, [
      "<script>window.__xss=1</script><img src=x onerror=\"window.__xss=1\"><svg onload=window.__xss=1><iframe src=javascript:window.__xss=1></iframe>",
      "![x](https://evil.example.com/a.png) ![x](x\"onerror=\"window.__xss=1)",
      "[a](javascript:window.__xss=1) [b](data:text/html,<script>window.__xss=1</script>) [c](JaVaScRiPt:window.__xss=1) [d](&#106;avascript:window.__xss=1)",
      "[\"><img src=x onerror=window.__xss=1>](https://docs.papermc.io/) [e](https://docs.papermc.io/\"onmouseover=\"window.__xss=1)",
      "[f](https://modrinth.com@evil.example.com/) [g](//evil.example.com) [h](/api/shutdown)",
      "> <b onclick=window.__xss=1>引用</b>", "- <a href=javascript:window.__xss=1>列表</a>", "`<img src=x onerror=window.__xss=1>`",
      "```\"><img src=x onerror=window.__xss=1>\n<script>window.__xss=1</script>\n```", "- [x] <input autofocus onfocus=window.__xss=1>",
      "| <img src=x onerror=window.__xss=1> | b |\n| --- | --- |\n| <script>window.__xss=1</script> | [i](javascript:1) |",
    ].join("\n\n"));
    const r = await page.evaluate(() => {
      const all = [...document.querySelectorAll("#fx *")];
      return {
        tags: [...new Set(all.map(e => e.localName))].filter(x => !["p", "b", "em", "s", "a", "ul", "ol", "li", "blockquote", "code", "pre", "div", "br", "hr", "span", "label", "table", "thead", "tbody", "tr", "th", "td"].includes(x)),
        attrs: [...new Set(all.flatMap(e => [...e.attributes].map(a => a.name)))].filter(x => !["class", "href", "target", "rel", "role", "tabindex", "style"].includes(x)),
        hrefs: all.filter(e => e.hasAttribute("href")).map(e => new URL(e.href).host),
      };
    });
    t.eq([r.tags, r.attrs], [[], []], "只该有正文用得到的标签和属性：" + html.slice(0, 200));
    t.eq([...new Set(r.hrefs)], ["docs.papermc.io"], "带 href 的只有名单里的网站");
    for (const name of ["f", "g", "h"]) {
      const n = await page.locator("#fx a", { hasText: new RegExp(`^${name}$`) }).evaluateAll(as => as.filter(a => a.hasAttribute("href") || a.hasAttribute("role")).length);
      t.eq(n, 0, `[${name}] 不该能点`);
    }
    await settle(page);
    t.eq(await page.evaluate(() => window.__xss), undefined, "没有任何脚本跑起来");
  },
};
