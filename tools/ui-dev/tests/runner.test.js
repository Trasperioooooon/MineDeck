// 运行器自身的用例：Case 的 allowStatus 只放过指定状态码的那条控制台报错（见 helpers.js），
// 别的状态码、没接住的异常、别的控制台报错都照样让 noErrors 抛错；allowErrors 的旧行为不动。
"use strict";
const { Case } = require("./helpers");

const CONSOLE_409 = "控制台：Failed to load resource: the server responded with a status of 409 (Conflict)";
const CONSOLE_400 = "控制台：Failed to load resource: the server responded with a status of 400 (Bad Request)";
const CONSOLE_OTHER = "控制台：脚本自己打的 console.error";
const PAGE_ERROR = "Error: 没接住的异常\n    at somewhere (page.js:1:1)";

module.exports = {
  "allowStatus 只放过指定状态码的控制台报错，别的状态码、没接住的异常、别的控制台报错都让 noErrors 抛错": async t => {
    const expectThrow = (c, why) => {
      let threw = false;
      try { c.noErrors(); } catch { threw = true; }
      t.ok(threw, why);
    };

    // 登记 409：只有 409 那条被放过，400、别的控制台报错、没接住的异常都还在
    const c1 = new Case(null);
    c1.allowStatus(409);
    c1.errors.push(CONSOLE_409, CONSOLE_400, CONSOLE_OTHER, PAGE_ERROR);
    expectThrow(c1, "还有 400、别的控制台报错和没接住的异常时 noErrors 应抛错");
    t.eq(c1.unallowedErrors(), [CONSOLE_400, CONSOLE_OTHER, PAGE_ERROR], "只放过 409 那一条");

    // 只有一条登记的报错时不抛错
    const c2 = new Case(null);
    c2.allowStatus(409);
    c2.errors.push(CONSOLE_409);
    c2.noErrors();

    // 多个状态码可以一起登记
    const c3 = new Case(null);
    c3.allowStatus(400, 409);
    c3.errors.push(CONSOLE_409, CONSOLE_400);
    c3.noErrors();

    // 没登记的状态码不放过；允许的写法只认「Failed to load resource: … status of N」这一种原文
    const c4 = new Case(null);
    c4.allowStatus(409);
    c4.errors.push("控制台：Failed to load resource: net::ERR_FAILED");
    expectThrow(c4, "不是状态码那条原文的控制台报错不放过");
    const c5 = new Case(null);
    c5.errors.push(CONSOLE_409);
    expectThrow(c5, "没调用 allowStatus 时 409 也不放过");

    // allowErrors 照旧：放过全部控制台报错，不动没接住的异常
    const c6 = new Case(null);
    c6.allowErrors = true;
    c6.errors.push(CONSOLE_409, CONSOLE_OTHER);
    c6.noErrors();
    c6.errors.push(PAGE_ERROR);
    expectThrow(c6, "allowErrors 不放过没接住的异常");
  },
};
