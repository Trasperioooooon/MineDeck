"use strict";
const { scenes, visit } = require("../scenes");
const { leaks } = require("./pseudo");

module.exports = {
  "英、德、法文的等宽文字里，撇号与西文字母等宽": async t => {
    for (const lang of ["en", "de", "fr"]) {
      const p = await t.open("#/", { lang });
      await p.waitForSelector("#dock a");
      const [quote, letter] = await p.evaluate(async () => {
        await document.fonts.ready;
        const width = s => {
          const el = document.createElement("span");
          el.style.cssText = "position:absolute;visibility:hidden;white-space:pre;font:13px var(--mono)";
          el.textContent = s.repeat(20);
          document.body.append(el);
          const w = el.getBoundingClientRect().width / 20;
          el.remove();
          return w;
        };
        return [width("\u2019"), width("a")];
      });
      // 落到内嵌中文字体时，撇号比西文字母窄约 1 px，字形靠左，后面像多了一个空格。
      t.ok(Math.abs(quote - letter) < 0.5, `${lang}：撇号宽 ${quote}，字母宽 ${letter}`);
      await p.context().close();
    }
  },

  "旧报错按原文显示，新报错按编号显示，详情保留原文": async t => {
    const p = await t.open("#/", { lang: "en" });
    await p.waitForSelector("#dock a");
    t.allowStatus(400);
    await p.route("**/api/lang-test", r => r.fulfill({ status: 400, json: {
      ok: false, error: "原始错误", errorMsg: { id: "request.server.localOnly" }, hint: "需要登录",
      hintMsg: { id: "request.server.needLogin" }, safeSummary: true,
    } }));
    const result = await p.evaluate(async () => {
      const { api, ApiError } = await import("./js/core/api.js");
      const { errSummary } = await import("./js/kit/toast.js");
      let error;
      try { await api.get("/api/lang-test"); } catch (e) { error = e; }
      const { localOnly } = await import("./js/core/env.js");
      const { appInfo } = await import("./js/core/data.js");
      const desktop = localOnly("selectNode");
      const old = appInfo.value;
      appInfo.set({ ...old, platform: "linux" });
      const ssh = localOnly("selectNode");
      appInfo.set(old);
      const summary = e => errSummary("Test", e);
      return [error.errorMsg.id, summary(error), summary(new ApiError({ raw: "旧版原因" })),
        summary(new ApiError({ raw: "原文", fields: { safeSummary: false, errorMsg: error.errorMsg } })), desktop, ssh];
    });
    t.eq(result[0], "request.server.localOnly", "保留编号");
    t.ok(result[1].text.includes("Sign-in required") && result[1].raw === "原始错误", "优先显示翻译后的建议，详情保留原文");
    t.ok(result[2].text.includes("旧版原因"), "没有编号时回原文");
    t.eq(result[3], { text: "Test", raw: "原文" }, "尊重摘要标志");
    t.ok(!/\p{Script=Han}/u.test(result[4]) && !result[4].includes("SSH") && result[5].includes("SSH"), "根据访问方式取整句");
  },

  "登录字段、等待秒数与旧版错误": async t => {
    for (const scene of scenes("^login/(incorrect|limited)$")) {
      await visit(t.browser, scene, { lang: "en", width: 320 }, async p => {
        const txt = await p.locator(".k-dlg").innerText();
        t.ok(txt.includes("Sign in") && txt.includes(scene.name === "incorrect" ? "Incorrect password" : "12 seconds"), txt);
        t.eq(await p.evaluate(() => window.__mdLanguageTest.misses), [], "没有缺译");
      });
    }
    await visit(t.browser, scenes("^login/password$")[0], { lang: "de", width: 360 }, async p => {
      let answer;
      await p.route("**/api/login", async r => {
        await new Promise(resolve => { answer = resolve; });
        await r.fulfill({ status: 401, json: { ok: false, error: "旧版提示" } });
      });
      await p.fill(".k-field-in", "mock");
      await p.click(".k-dlg-acts .k-btn-pri");
      const busy = await p.textContent(".k-dlg-acts .k-btn-pri[aria-busy]");
      t.ok(busy.trim() && !/\p{Script=Han}/u.test(busy), "提交期间主键上的字也要译：" + busy);
      await t.until(() => !!answer, "登录请求已发出");
      answer();
      await p.waitForSelector(".k-field.is-bad");
      t.ok((await p.locator(".k-dlg").innerText()).includes("旧版提示"), "没有编号时保留服务端提示");
    });
  },

  "登录页在可见高度 320 像素时保留提交操作": async t => {
    const [scene] = scenes("^login/limited$");
    await visit(t.browser, scene, { lang: "fr", width: 320 }, async p => {
      await p.setViewportSize({ width: 320, height: 320 });
      const pos = await p.locator(".k-dlg-acts .k-btn-pri").boundingBox();
      t.ok(pos.y >= 0 && pos.y + pos.height <= 320, "错误提示不挤走登录按钮");
      const col = p.locator(".lang-login .k-dlg-col");
      t.ok(await col.evaluate(el => el.scrollHeight > el.clientHeight), "表单能滚动");
      await col.evaluate(el => { el.scrollTop = el.scrollHeight; });
      t.eq(await p.locator(".k-dlg-acts .k-btn-pri").boundingBox(), pos, "表单滚动不改变按钮位置");
    });
  },

  "外壳、请求和登录的伪语言覆盖": async t => {
    for (const scene of scenes("^(shell|login)/")) {
      await visit(t.browser, scene, { lang: "pseudo" }, async p => {
        t.eq(await leaks(p, scene.root, scene.allow), [], scene.id);
      });
    }
  },
};
