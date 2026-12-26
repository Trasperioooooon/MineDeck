"use strict";
const assert = require("node:assert/strict");
const { test } = require("node:test");
const paths = import("../../../../internal/web/ui/js/core/route-paths.js");

async function appResolver(fallback = "/") {
  const { createResolver, normalize, routePaths, legacyAliases } = await paths;
  const routes = Object.entries(routePaths).map(([name, path]) => ({ name, path }));
  const resolve = createResolver({ routes, aliases: legacyAliases, fallback });
  return hash => resolve(normalize(hash));
}

test("旧书签的每一条映射都要落到对应的页面", async () => {
  const { legacyAliases } = await paths;
  // 回退页区别于所有旧地址的目标，防止 /instances 匹配失败后也恰好落到首页。
  const resolve = await appResolver("/news");
  const expected = {
    "/instances": "/",
    "/create": "/new",
    "/create/new": "/new",
    "/import": "/import/modpack",
    "/import/world": "/import/map",
    "/create/import": "/import/modpack",
    "/create/world": "/import/map",
    "/create/transfer": "/import/transfer",
    "/create/adopt": "/import/adopt",
    "/inst/:name": "/inst/:name/console",
    "/inst/:name/backups": "/inst/:name/world/backups",
    "/inst/:name/worldmap": "/inst/:name/world/map",
    "/inst/:name/map": "/inst/:name/world/map",
    "/inst/:name/common": "/inst/:name/settings/common",
    "/inst/:name/jvm": "/inst/:name/settings/jvm",
    "/inst/:name/raw": "/inst/:name/settings/raw",
    "/inst/:name/props": "/inst/:name/settings/raw",
    "/inst/:name/gameai": "/inst/:name/ext/gameai",
    "/inst/:name/companion": "/inst/:name/ext/companion",
    "/inst/:name/music": "/inst/:name/ext/music",
    "/inst/:name/mods": "/inst/:name/addons",
    "/inst/:name/plugins": "/inst/:name/addons",
    "/inst/:name/res": "/inst/:name/addons",
    "/inst/:name/cart": "/inst/:name/addons",
    "/settings": "/settings/tunnels",
    "/tunnels": "/settings/tunnels",
    "/settings/startup": "/settings/about",
    "/settings/notify": "/settings/about",
    "/toolbox/skin-pack": "/toolbox/skin",
    "/toolbox/mrpack-export": "/toolbox/mrpack",
  };
  assert.deepEqual(legacyAliases.map(a => a.from).sort(), Object.keys(expected).sort());
  const name = "生存服 · 朋友 100%";
  const encoded = encodeURIComponent(name);
  for (const [from, to] of Object.entries(expected)) {
    const result = resolve("#" + from.replace(":name", encoded));
    assert.equal(result.path, to.replace(":name", encoded), from);
    if (from.includes(":name")) assert.equal(result.params.name, name, from);
  }
  assert.equal(resolve("#/settings/storage").path, "/settings/storage");
});

test("同一页面的不同参数复用路由，中文、百分号和已转义的分隔符只解码一次", async () => {
  const resolve = await appResolver();
  const a = resolve("#//inst/生存服%20A/console/");
  const b = resolve("#/inst/甲%2F乙%252F/backups");
  assert.equal(a.route.name, "inst");
  assert.equal(a.path, "/inst/" + encodeURIComponent("生存服 A") + "/console");
  assert.deepEqual(a.params, { name: "生存服 A", tab: "console" });
  assert.strictEqual(a.route, b.route);
  assert.deepEqual(b.params, { name: "甲/乙%2F", tab: "world", sub: "backups" });
  assert.equal(resolve("#/task/100%").params.id, "100%");
  assert.deepEqual(resolve("#/toolbox").params, {});
  assert.equal(resolve("#/news").route.name, "news");
  for (const path of ["#/task", "#/news/extra", "#/unknown"]) assert.equal(resolve(path).path, "/", path);
});

test("旧地址可连续转换，循环有上限，未登记的回退地址须报错", async () => {
  const { createResolver } = await paths;
  const routes = [{ path: "/home" }, { path: "/fallback" }];
  const aliases = [
    { from: "/a", to: "/b" }, { from: "/b", to: "/home" },
    { from: "/c", to: "/d" }, { from: "/d", to: "/c" },
  ];
  const resolve = createResolver({ routes, aliases, fallback: "/fallback" });
  assert.equal(resolve("/a").path, "/home");
  assert.equal(resolve("/c").path, "/fallback");
  assert.throws(() => createResolver({ routes, fallback: "/" })("/nope"), /fallback/);
});
