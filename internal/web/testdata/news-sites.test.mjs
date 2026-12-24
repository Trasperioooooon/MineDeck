// 资讯外链的网站名单（ui/js/lib/news-sites.js）：点了直接打开，还是先弹确认框。
// node internal/web/testdata/news-sites.test.mjs；go test ./internal/web 会带上它（md_render_test.go）。
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { SITES, isTrusted, parseLink, trustedURL } from "../ui/js/lib/news-sites.js";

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

test("解析以后变长的地址：按解析出来的那一个判断，不再解析第二遍", () => {
  // new URL 会把路径里的 { } 转成 %xx，给光有域名的补上 /。原文不超长、解析以后超过 MAX_URL 的，
  // （^ 和 ` 也转，但旧一些的 Node 和浏览器不转，样例里不用它们）
  // 把 u.href 再交给 parseLink 会得到 null：以前确认框因此不写去哪个网站，名单里的也被当成名单外的
  const cases = [
    ["https://evil.example.com/" + "{".repeat(190), "evil.example.com", false],
    ["https://modrinth.com/mod/" + "}".repeat(190), "modrinth.com", true],
    ["https://" + "a".repeat(479) + ".modrinth.com", "a".repeat(479) + ".modrinth.com", true],
  ];
  for (const [raw, host, trusted] of cases) {
    const u = parseLink(raw);
    assert.ok(u, "原文不超长，应认：" + raw.slice(0, 40));
    assert.ok(u.href.length > 500 && parseLink(u.href) === null, "这条样例要的就是解析以后超长：" + u.href.length);
    assert.equal(u.host, host);
    assert.equal(trustedURL(u), trusted, raw.slice(0, 40));
    assert.equal(isTrusted(raw), trusted, raw.slice(0, 40));
  }
  assert.equal(trustedURL(null), false);
});

test("不成链接的也不算可信", () => {
  for (const u of ["https://modrinth.com@evil.net/", "http://modrinth.com/", "https:modrinth.com/", "https://modrinth.com/%zz", "", null, undefined]) {
    assert.equal(parseLink(u), null, String(u));
    assert.equal(isTrusted(u), false, String(u));
  }
});

test("认不认一个地址，和后端共用一份样例（internal/news/testdata/links.json）", () => {
  const { ok, bad } = JSON.parse(readFileSync(new URL("../../news/testdata/links.json", import.meta.url), "utf8"));
  assert.ok(ok.length > 5 && bad.length > 20);
  for (const u of ok) assert.ok(parseLink(u), "应认：" + u);
  for (const u of bad) assert.equal(parseLink(u), null, "不该认：" + u);
});

test("收下的地址主机名里没有别的符号；能直接打开的，只有名单里的网站和它们的子域名", () => {
  const forms = [x => `https://evil.test${x}.modrinth.com/`, x => `https://evil.test${x}modrinth.com/`, x => `https://modrinth.com${x}.evil.test/`, x => `https://modrinth.com${x}evil.test/`,
    x => `https://${x}modrinth.com/`, x => `https://modrinth.com${x}/`, x => `https://modrinth.com/${x}@evil.test/`];
  let n = 0;
  for (let c = 0; c < 0x250; c++) {
    for (const f of forms) {
      const s = f(String.fromCharCode(c)), u = parseLink(s);
      if (!u) { assert.equal(isTrusted(s), false, s); continue; }
      n++;
      assert.match(u.host, /^[a-z0-9.-]+(:\d+)?$/, s);
      assert.ok(u.href.startsWith(`https://${u.host}/`), s);
      if (isTrusted(s)) assert.ok(SITES.some(d => u.host === d.replace(/^\./, "") || (d.startsWith(".") && u.host.endsWith(d))), s);
    }
  }
  assert.ok(n > 100, "样例里要有收下的：" + n);
});

test("名单的写法：小写主机名，谁都能开子域名的站不许写成带点的", () => {
  for (const s of SITES) {
    assert.match(s, /^\.?[a-z0-9-]+(\.[a-z0-9-]+)+$/, s);
    assert.ok(!/^\.(github\.io|gitbook\.io|readthedocs\.io|netlify\.app|vercel\.app|pages\.dev|github\.com)$/.test(s), s);
  }
  assert.equal(new Set(SITES).size, SITES.length, "没有重复的");
});
