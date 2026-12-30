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

  "提示没有消息时，外语摘要改用报错本身的固定句子": async t => {
    // 提示来自系统组件时可能只有中文。带参数的报错不提进摘要：参数里可能有路径或系统的英文原文。
    const cases = {
      fixed: { errorMsg: { id: "request.server.localOnly" } },
      args: { errorMsg: { id: "toast.reason", args: { what: "/var/tmp", reason: "EACCES" } } },
      none: {},
      unknown: { errorMsg: { id: "test.unknown" } },
      own: { errorMsg: { id: "request.server.localOnly" }, hintMsg: { id: "request.server.needLogin" } },
      unsafe: { errorMsg: { id: "request.server.localOnly" }, safeSummary: false },
      long: { raw: "原".repeat(61), errorMsg: { id: "request.server.localOnly" } },
    };
    const hint = "请解锁钥匙串";
    const read = async lang => {
      const p = await t.open("#/", { lang });
      await p.waitForSelector("#dock a");
      return p.evaluate(async ([cases, hint]) => {
        const { ApiError } = await import("./js/core/api.js");
        const { errSummary } = await import("./js/kit/toast.js");
        return Object.fromEntries(Object.entries(cases).map(([k, { raw = "当前仅允许本机访问", ...fields }]) =>
          [k, errSummary("Test", new ApiError({ raw, hint, fields })).text]));
      }, [cases, hint]);
    };
    const as = reason => "Test: " + reason;
    t.eq(await read("en"), {
      fixed: as("Only local access is currently allowed."), args: as(hint), none: as(hint), unknown: as(hint),
      own: as("Sign-in required"), unsafe: "Test", long: as(hint),
    }, "英文");
    const zh = "Test：" + hint;
    for (const lang of [undefined, "zh-CN"]) {
      t.eq(await read(lang), { fixed: zh, args: zh, none: zh, unknown: zh, own: zh, unsafe: "Test", long: zh }, "中文始终显示提示，" + lang);
    }
  },

  "登录失败的提示没有消息时，外语改用报错本身的固定句子": async t => {
    t.allowStatus(401, 403);
    await t.state(scenes("^login/password$")[0].state);
    for (const [lang, want] of [["en", "Only local access is currently allowed."], [undefined, "请解锁钥匙串"]]) {
      const p = await t.open("#/", { lang, token: null });
      await p.waitForSelector(".lg-brand");
      await p.route("**/api/login", r => r.fulfill({ status: 403, json: {
        ok: false, error: "当前仅允许本机访问", errorMsg: { id: "request.server.localOnly" }, hint: "请解锁钥匙串",
      } }));
      await p.fill(".k-field-in", "mock");
      await p.click(".k-dlg-acts .k-btn-pri");
      await p.waitForSelector(".k-dlg-err:not(:empty)");
      t.eq((await p.textContent(".k-dlg-err")).trim(), want, String(lang));
    }
  },

  "已是译文的原因按字宽限长，中文界面的上限不变": async t => {
    const read = async lang => {
      const p = await t.open("#/", { lang });
      await p.waitForSelector("#dock a");
      return p.evaluate(async () => {
        const { loadPacks } = await import("./js/core/dom.js");
        await loadPacks(["create"]);
        const { cropIconTo64Png } = await import("./js/parts/create/icon-crop.js");
        const { errSummary } = await import("./js/kit/toast.js");
        const local = text => Object.assign(new Error(text), { safeSummary: true });
        const reason = await cropIconTo64Png(new File(["not an image"], "a.png", { type: "image/png" })).catch(e => e);
        const shown = n => errSummary("Test", local("a".repeat(n))).text !== "Test";
        return { icon: errSummary("Test", reason).text.includes(reason.message), latin: [60, 61, 120, 121].map(shown),
          cjk: ["字", "あ", "한"].map(c => errSummary("Test", local(c.repeat(61))).text) };
      });
    };
    const cjk = ["Test", "Test", "Test"];
    // 三种语言的图标报错译文为 75、101、91 个字符。
    for (const lang of ["en", "de", "fr", "ja", "ko"]) t.eq(await read(lang), { icon: true, latin: [true, true, true, false], cjk }, lang);
    t.eq(await read(undefined), { icon: true, latin: [true, false, false, false], cjk }, "未打开试验");
  },

  "伪语言检查能发现作为参数插进译文的中文": async t => {
    const p = await t.open("#/", { lang: "pseudo" });
    await p.waitForSelector("#dock a");
    await p.evaluate(async () => {
      const { h, msgText, tr, trNodes } = await import("./js/core/dom.js");
      const join = args => tr("toast.reason", "{what}：{reason}", args);
      const what = tr("request.failed", "操作失败");
      const nested = { id: "toast.reason", args: { what: { id: "request.failed" }, reason: "嵌套的中文" } };
      document.body.append(h("div", { id: "probe" },
        h("p", { text: join({ what, reason: what }) }), // 参数本身是译文
        h("p", { text: join({ what, reason: "EOF" }) }),
        h("p", { text: join({ what, reason: "没有接入" }) }),
        h("p", { "data-tip": join({ what, reason: "悬停里的中文" }) }, "x"),
        h("p", null, ...trNodes("toast.reason", "{what}：{reason}", { what: h("b", { text: what }), reason: "节点旁的中文" })),
        h("p", { text: msgText({ id: "toast.reason", args: { what: { id: "request.failed" }, reason: nested } }, "拼好的原文") }),
        h("p", { text: "没有取词" }),
      ));
    });
    const found = ["没有接入", "悬停里的中文", "节点旁的中文", "嵌套的中文", "没有取词"];
    t.eq(await leaks(p, "#probe"), found, "参数里的中文与没有取词的中文都要报出");
    const allow = text => [{ selector: "#probe", text, reason: "用例数据" }];
    t.eq(await leaks(p, "#probe", allow("没有接入")), found.slice(1), "只放过指定的数据");
    t.eq(await leaks(p, "#probe", allow(["没有", "中文"])), ["接入", "悬停里的", "节点旁的", "嵌套的", "取词"], "其余文字照查");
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
