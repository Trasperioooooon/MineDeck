// 资讯外链的网站名单（ui/next/js/lib/news-sites.js）：点了直接打开，还是先弹确认框。
// node internal/web/testdata/news-sites.test.mjs；go test ./internal/web 会带上它（md_render_test.go）。
import { test } from "node:test";
import assert from "node:assert/strict";
import { SITES, isTrusted, parseLink } from "../ui/next/js/lib/news-sites.js";

test("名单里的网站和它们的子域名直接打开", () => {
  for (const u of ["https://modrinth.com/project/gvQqBUqZ", "https://docs.papermc.io/paper/", "https://www.minecraft.net/zh-hans/eula", "https://MineDeck.CN/docs/", "https://github.com/a/b/wiki#c"]) {
    assert.equal(isTrusted(u), true, u);
  }
});

test("比的是解析以后的主机名：冒充的、藏在路径里的、换了端口或协议的都要先确认", () => {
  for (const u of ["https://evilmodrinth.com/", "https://modrinth.com.evil.net/", "https://evil.net/modrinth.com/", "https://evil.net/?u=https://modrinth.com/", "https://evil.net/#@modrinth.com",
    "https://gist.github.com/x", "https://someone.github.io/", "https://modrinth.com:8443/", "https://modrinth.com./", "https://xn--modrnth-ufb.com/", "https://127.0.0.1/"]) {
    assert.equal(isTrusted(u), false, u);
    assert.ok(parseLink(u), "是正经地址，确认以后能打开：" + u);
  }
});

test("带账号的、不是 https 的、相对地址、写坏的都不成链接，同后端 webURL", () => {
  for (const u of ["https://modrinth.com@evil.net/", "https://a:b@modrinth.com/", "javascript:alert(1)", "data:text/html,x", "file:///etc/passwd", "ms-settings:", "//modrinth.com/", "/api/shutdown", "modrinth.com", "", null, undefined,
    "http://modrinth.com/", "https:modrinth.com/", "https:/modrinth.com/", "https:\\\\modrinth.com/", "https://modrinth.com\\@evil.net/", " https://modrinth.com/", "https://modrinth.com/a b",
    "https://modrinth.com/%zz", "https://modrinth.com/?q=%", "https://modrinth.com/\"x", "https://modrınth.com/", "https://", "https://modrinth.com/" + "a".repeat(500)]) {
    assert.equal(parseLink(u), null, String(u));
    assert.equal(isTrusted(u), false, String(u));
  }
});

test("名单的写法：小写主机名，谁都能开子域名的站不许写成带点的", () => {
  for (const s of SITES) {
    assert.match(s, /^\.?[a-z0-9-]+(\.[a-z0-9-]+)+$/, s);
    assert.ok(!/^\.(github\.io|gitbook\.io|readthedocs\.io|netlify\.app|vercel\.app|pages\.dev|github\.com)$/.test(s), s);
  }
  assert.equal(new Set(SITES).size, SITES.length, "没有重复的");
});
