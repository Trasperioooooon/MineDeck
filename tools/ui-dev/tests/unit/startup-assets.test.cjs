"use strict";
const { test } = require("node:test");
const assert = require("node:assert/strict");
const { lostAsset, causedByAsset } = require("../startup-assets");
const { Case } = require("../helpers");

const origin = "http://127.0.0.1:12345";
const bufferError = "net::ERR_NO_BUFFER_SPACE";
function failure(path, type, why = bufferError, method = "GET") {
  return lostAsset({
    url: () => new URL(path, origin).href, resourceType: () => type,
    failure: () => why && { errorText: why }, method: () => method,
  }, origin);
}

test("只在同源静态文件请求遇到特定连接错误时恢复，保留其他页面错误", () => {
  const font = failure("/next/fonts/demo.woff2?test=1", "font");
  assert.equal(font.path, "/next/fonts/demo.woff2");
  assert.ok(failure("/js/main.js", "script"));
  assert.ok(failure("/img/test.svg", "image"));
  assert.ok(failure("/styles/base.css", "stylesheet", "net::ERR_FAILED"));
  assert.ok(!failure("/styles/base.css", "stylesheet", "net::ERR_ABORTED"));
  const css = failure("/next/styles/pages/home.css", "stylesheet", "net::ERR_FAILED");
  assert.ok(causedByAsset("Error: 样式表没加载上：pages/home.css\n    at link.onerror", [css]));
  assert.ok(!causedByAsset("Error: 样式表没加载上：other/home.css", [css]));
  assert.ok(!failure("/api/home.css", "stylesheet"));
  assert.ok(!failure("/fonts/broken.woff2", "font", "net::ERR_FAILED"));
  assert.ok(!failure("/fonts/broken.woff2", "font", null));
  assert.ok(!failure("/api/list", "fetch"));
  assert.ok(!failure("/api/logo.png", "image"));
  assert.ok(!failure("https://example.invalid/img/logo.png", "image"));
  assert.ok(!failure("/img/logo.png", "image", bufferError, "POST"));
  const line = "控制台：Failed to load resource: " + bufferError + "（/next/fonts/demo.woff2）";
  assert.ok(causedByAsset(line, [font]));
  for (const other of [line.replace("demo", "other"), line.replace(bufferError, "net::ERR_FAILED"),
    "页面脚本报错", "控制台：Failed to load resource: the server responded with a status of 500"]) {
    assert.equal(causedByAsset(other, [font]), false);
  }
});

function fixture({ write = false, always = false } = {}) {
  const t = new Case(null);
  t.mock = { writes: 0 };
  t.openOnce = async (_hash, _opts, lost) => {
    t.ctx = { close: async () => {} };
    t.opens++;
    if (t.opens === 1 || always) {
      lost.push(failure("/fonts/demo.woff2", "font"));
      t.errors.push("控制台：Failed to load resource: " + bufferError + "（/fonts/demo.woff2）");
    }
    if (write) t.mock.writes++;
  };
  return t;
}

test("首航字体缓冲耗尽只重开一次，之前的报错不能丢，持续失败不能通过", async () => {
  const t = fixture();
  t.errors.push("之前的报错");
  await t.open();
  assert.deepEqual(t.errors, ["之前的报错"]);
  assert.equal(t.reopens, 1);
  const broken = fixture({ always: true });
  broken.allowErrors = true;
  await broken.open();
  assert.equal(broken.opens, 2);
  assert.throws(() => broken.noErrors(), /ERR_NO_BUFFER_SPACE/);
});

test("开页时发过写请求不能重放", async () => {
  const t = fixture({ write: true });
  await assert.rejects(t.open(), /不能重开/);
  assert.equal(t.opens, 1);
});
