// 共用件测试：确认框（confirm）、表单弹窗（form-dialog）、右上角提示（toast）与 main.js 全局报错接线
"use strict";

const HARNESS = `<!DOCTYPE html>
<html lang="zh-CN" data-theme="dark" data-theme-pref="dark" data-scheme="craft" data-accent="auto">
<head><meta charset="utf-8"><title>弹层与提示夹具</title>
<link rel="stylesheet" href="../themes.css">
<link rel="stylesheet" href="styles/tokens.css">
<link rel="stylesheet" href="styles/base.css">
<link rel="stylesheet" href="styles/kit.css">
<link rel="stylesheet" href="styles/shell.css">
</head><body>
<header class="tb" id="titlebar">
  <span class="tb-sp"></span>
  <div class="tb-win"><button type="button" class="tb-wc tb-close" id="fake-close" aria-label="关闭">×</button></div>
</header>
<main class="pages" id="pages"><section class="pg" style="padding:24px"><button type="button" class="k-btn" id="trigger">打开</button></section></main>
<div id="dialogs"></div>
<div id="menus"></div>
<div id="toasts" aria-live="polite"></div>
<div id="tips"></div>
<script type="module">
import { ApiError, PageLeft } from "./js/core/api.js";
import { h } from "./js/core/dom.js";
import { confirm } from "./js/kit/confirm.js";
import { createField } from "./js/kit/field.js";
import { createCheck, formDialog } from "./js/kit/form-dialog.js";
import { installHold } from "./js/kit/hold.js";
import { createSwitch } from "./js/kit/switch.js";
import { installTip } from "./js/kit/tip.js";
import { clearToasts, errDetail, errSummary, toast, toastErr } from "./js/kit/toast.js";
installTip();
installHold();
window.K = { ApiError, PageLeft, h, confirm, createField, createCheck, formDialog, createSwitch, clearToasts, errDetail, errSummary, toast, toastErr };
window.__tbHits = 0;
document.getElementById("fake-close").addEventListener("click", () => { window.__tbHits++; });
</script></body></html>`;

async function openHarness(t, { theme = "dark", reducedMotion = "no-preference" } = {}) {
  const page = await t.open("#/", {
    theme,
    path: "/kit-overlays.html",
    setup: async ctx => {
      await ctx.route("**/kit-overlays.html", r => r.fulfill({ contentType: "text/html; charset=utf-8", body: HARNESS }));
    },
  });
  await page.emulateMedia({ reducedMotion });
  await page.waitForFunction(() => !!window.K);
  return page;
}

module.exports = {
  "报错摘要：优先使用后端标志，详情保留原文，旧响应仍按原规则处理": async t => {
    const page = await openHarness(t);
    t.allowStatus(409);
    await page.route("**/api/summary-test", route => route.fulfill({
      status: 409,
      json: { ok: false, error: "原始错误", hint: "Disk full", safeSummary: true, portBusy: true },
    }));
    const got = await page.evaluate(async () => {
      const { api } = await import("./js/core/api.js");
      const { ApiError, errSummary } = window.K;
      const read = async p => {
        try { await p; } catch (e) {
          return [e.status, e.fields.portBusy, errSummary("保存失败", e)];
        }
      };
      const brief = (raw, safeSummary, hint = "") => errSummary("保存失败", new ApiError({ raw, hint, fields: { safeSummary } })).text;
      return [
        await read(api.get("/api/summary-test")),
        await read(api.upload("/api/summary-test", new FormData())),
        brief("请先停止服务器", false), brief("Disk full", "true"),
        brief("请先停止服务器"), brief("上传失败"), brief("出错：logs/output.log"),
        brief("保存失败：文件被占用", true), brief("压缩失败：文件被占用", true),
        brief("原文", false, "文件被占用"), brief("长".repeat(61), true),
        brief("出错\n详情", true), brief("保存失败", true),
        errSummary("保存失败", new ApiError({ raw: "故障", offline: true, fields: { safeSummary: true } })).text,
      ];
    });
    const result = [409, true, { text: "保存失败：Disk full", raw: "原始错误" }];
    t.eq(got, [
      result, result, "保存失败", "保存失败",
      "保存失败：请先停止服务器", "保存失败", "保存失败",
      "保存失败：文件被占用", "保存失败。压缩失败：文件被占用",
      "保存失败", "保存失败", "保存失败", "保存失败", "保存失败：连不上 MineDeck",
    ], "安全摘要、旧响应和离线提示");
  },

  "确认框：尺寸圆角、危险默认聚焦取消、遮罩不盖标题栏、Esc 顶层关闭与焦点还原": async t => {
    const page = await openHarness(t);
    await page.focus("#trigger");

    // 1. 危险确认框：量几何、默认聚焦取消、常显细框、标题栏仍可点
    await page.evaluate(() => {
      window.__res1 = window.K.confirm({
        title: "删除备份「更新模组前」？",
        body: "删除后无法恢复。",
        danger: true,
        okText: "删除备份",
        cancelText: "取消",
      });
    });
    await page.waitForSelector(".k-dlg");

    const geo = await page.evaluate(() => {
      const mask = document.querySelector(".k-mask");
      const dlg = document.querySelector(".k-dlg");
      const col = document.querySelector(".k-dlg-col");
      const ico = document.querySelector(".k-dlg-ico");
      const btns = [...document.querySelectorAll(".k-dlg-acts .k-btn")];
      const cs = el => getComputedStyle(el);
      return {
        maskTop: Math.round(mask.getBoundingClientRect().top),
        dlgR: parseFloat(cs(dlg).borderRadius),
        colR: parseFloat(cs(col).borderRadius),
        icoW: Math.round(ico.getBoundingClientRect().width),
        icoH: Math.round(ico.getBoundingClientRect().height),
        icoR: parseFloat(cs(ico).borderRadius),
        btnHs: btns.map(b => Math.round(b.getBoundingClientRect().height)),
        btnWs: btns.map(b => Math.round(b.getBoundingClientRect().width)),
        focusedKey: document.activeElement?.dataset.key,
        hasFk: document.activeElement?.classList.contains("k-fk"),
      };
    });
    t.eq(geo.maskTop, 40, "遮罩应从标题栏下方 40px 盖起");
    t.eq([geo.dlgR, geo.colR, geo.icoW, geo.icoH, geo.icoR], [26, 18, 40, 40, 10], "弹窗面板/栏/图标块尺寸圆角");
    t.eq(geo.btnHs, [36, 36], "底部按钮高 36");
    t.ok(Math.abs(geo.btnWs[0] - geo.btnWs[1]) <= 1, `底部按钮应等宽：${geo.btnWs}`);
    t.eq([geo.focusedKey, geo.hasFk], ["cancel", true], "危险确认框默认聚焦「取消」且带常显细框");

    // 标题栏上的关闭键在遮罩之上，应能直接点到
    await page.click("#fake-close");
    t.eq(await page.evaluate(() => window.__tbHits), 1, "弹窗打开时标题栏按钮必须始终可点");

    // 焦点陷阱：刚点过标题栏后按 Tab 立刻回到弹窗第一颗键，再 Tab 移到第二颗键，再 Tab 循环回第一颗键
    await page.keyboard.press("Tab");
    t.eq(await page.evaluate(() => document.activeElement?.dataset.key), "cancel", "从标题栏按 Tab 回到弹窗第一颗键");
    await page.keyboard.press("Tab");
    t.eq(await page.evaluate(() => document.activeElement?.dataset.key), "ok", "Tab 移到第二颗键");
    t.eq(await page.evaluate(() => document.querySelectorAll(".k-fk").length), 0, "焦移后收掉默认常显细框");
    await page.keyboard.press("Tab");
    t.eq(await page.evaluate(() => document.activeElement?.dataset.key), "cancel", "Tab 循环回第一颗键");

    // 叠开第二层普通确认框（默认聚焦主键），按一次 Esc 只关第二层
    await page.evaluate(() => {
      window.__res2 = window.K.confirm({ title: "二层确认", okText: "继续", cancelText: "先不" });
    });
    await page.waitForFunction(() => document.querySelectorAll(".k-mask").length === 2);
    t.eq(await page.evaluate(() => document.activeElement?.dataset.key), "ok", "普通确认框默认聚焦主键");

    await page.keyboard.press("Escape");
    t.eq(await page.evaluate(() => window.__res2), "cancel", "Esc 关掉二层并 resolve 为 cancel");
    await t.until(() => page.evaluate(() => document.querySelectorAll(".k-mask").length === 1), "二层移除后一层仍在");

    // 再按一次 Esc 关第一层，焦点回到原触发按钮 #trigger
    await page.keyboard.press("Escape");
    t.eq(await page.evaluate(() => window.__res1), "cancel", "Esc 关掉一层并 resolve 为 cancel");
    t.eq(await page.evaluate(() => document.activeElement?.id), "trigger", "关闭后焦点回到打开它的元素");
  },

  "确认框：三键、带开关与逐项换（不重画弹窗 DOM）": async t => {
    const page = await openHarness(t);
    await page.evaluate(() => {
      const sw = window.K.createSwitch({ label: "以后关窗都最小化到托盘", checked: false });
      window.__sw = sw;
      window.__p = window.K.confirm({
        title: "有 2 台服务器正在运行",
        body: "退出前会先保存世界。",
        width: 460,
        extra: sw.el,
        buttons: [
          { key: "cancel", label: "取消" },
          { key: "quit", label: "停止服务器并退出", tone: "soft-danger" },
          { key: "tray", label: "最小化到托盘", tone: "primary" },
        ],
        onMount(api) {
          window.__dlgNode = api.dlg;
          sw.btn.addEventListener("click", () => {
            api.setTitle(sw.checked ? "以后直接缩到托盘" : "有 2 台服务器正在运行", false);
            api.setButton("tray", { label: sw.checked ? "记住并缩到托盘" : "最小化到托盘" }, false);
          });
        },
      });
    });
    await page.waitForSelector(".k-dlg");
    t.eq(await page.evaluate(() => document.activeElement?.dataset.key), "tray", "三键非实底红时默认聚焦主键");
    await page.click(".k-sw");
    const after = await page.evaluate(() => ({
      sameNode: document.querySelector(".k-dlg") === window.__dlgNode,
      title: document.querySelector(".k-dlg-title").textContent,
      trayTxt: document.querySelector('[data-key="tray"]').textContent,
      checked: window.__sw.checked,
    }));
    t.eq(after, { sameNode: true, title: "以后直接缩到托盘", trayTxt: "记住并缩到托盘", checked: true }, "拨开关逐项换字且不重画弹窗");

    await page.click('[data-key="tray"]');
    t.eq(await page.evaluate(() => window.__p), "tray", "选了哪颗键就 resolve 哪个 key");
  },

  "表单弹窗：提交全量检查、光标落第一个错框、中性灰主键可点拦下、遮罩不误关": async t => {
    const page = await openHarness(t);
    await page.evaluate(() => {
      const f1 = window.K.createField({
        label: "服务器名",
        validate: v => (v.trim() === "生存服" ? "" : "服务器名对不上"),
      });
      const f2 = window.K.createField({
        label: "端口",
        value: "99999",
        validate: v => (/^\d+$/.test(v) && +v >= 1 && +v <= 65535 ? "" : "端口需在 1～65535"),
      });
      window.__f1 = f1;
      window.__f2 = f2;
      window.__submitted = 0;
      window.__fp = window.K.formDialog({
        title: "删除服务器",
        danger: true,
        okText: "删除服务器和文件夹",
        fields: [f1, f2],
        content: [f1.el, f2.el],
        onMount(api) {
          api.setSubmitHold("输入服务器名对上了才能删");
          f1.input.addEventListener("input", () => {
            api.setSubmitHold(f1.value.trim() === "生存服" ? "" : "输入服务器名对上了才能删");
          });
        },
        onSubmit() {
          window.__submitted++;
          return { name: f1.value.trim(), port: +f2.value };
        },
      });
    });
    await page.waitForSelector(".k-dlg");

    // 点遮罩不应关闭带表单的弹窗
    await page.mouse.click(20, 120);
    t.eq(await page.evaluate(() => document.querySelectorAll(".k-dlg").length), 1, "表单弹窗点遮罩不关");

    // 主键是中性灰（aria-disabled="true"，背景为 --control 而非 --danger-solid）但仍可点
    await t.until(() => page.evaluate(() => getComputedStyle(document.querySelector('[data-key="ok"]')).opacity === "0.45"), "条件没满足时主键透明度过渡到 0.45");
    t.eq(await page.getAttribute('[data-key="ok"]', "aria-disabled"), "true", "条件没满足时主键标 aria-disabled");

    // 用真实鼠标点击灰着的主键：两个错框同时标红、光标落到第一个错框、不出 toast
    const okBox = await page.locator('[data-key="ok"]').boundingBox();
    await page.mouse.click(okBox.x + okBox.width / 2, okBox.y + okBox.height / 2);
    const badState = await page.evaluate(() => ({
      e1: window.__f1.error,
      e2: window.__f2.error,
      focusedIsF1: document.activeElement === window.__f1.input,
      toasts: document.querySelectorAll("#toasts .k-toast").length,
      submitted: window.__submitted,
    }));
    t.eq(badState, { e1: "服务器名对不上", e2: "端口需在 1～65535", focusedIsF1: true, toasts: 0, submitted: 0 }, "全量校验且光标落第一个错误、不用 toast");

    // 改正确并提交
    await page.fill(`#${await page.evaluate(() => window.__f1.input.id)}`, "生存服");
    await page.fill(`#${await page.evaluate(() => window.__f2.input.id)}`, "25565");
    t.eq(await page.evaluate(() => document.querySelector('[data-key="ok"]').getAttribute("aria-disabled")), null, "条件满足后主键恢复可点");
    await page.click('[data-key="ok"]');
    t.eq(await page.evaluate(() => window.__fp), { name: "生存服", port: 25565 }, "提交通过后关闭并 resolve 返回值");
  },

  "右上角提示：停留、报错详情、忽略 PageLeft、A66 限高排队与全部关闭": async t => {
    const page = await openHarness(t);

    // 1. PageLeft 一律不出声
    const leftNull = await page.evaluate(() => {
      const r1 = window.K.toast(new window.K.PageLeft());
      const r2 = window.K.toastErr("保存失败", new window.K.PageLeft());
      return [r1, r2, document.querySelectorAll(".k-toast").length];
    });
    t.eq(leftNull, [null, null, 0], "收到 PageLeft 不出任何提示");

    // 2. 普通提示点击即关；报错提示带详情与复制
    await page.evaluate(() => {
      window.K.toast("已启动服务器", { duration: 10000 });
    });
    await page.waitForSelector(".k-toast");
    await page.click(".k-toast");
    await t.until(() => page.evaluate(() => document.querySelectorAll(".k-toast").length === 0), "普通提示点一下关闭");

    await page.evaluate(() => {
      const err = new window.K.ApiError({ raw: "fork/exec java.exe: not found", hint: "找不到 Java" });
      window.K.toastErr("无法启动服务器", err, { actions: [{ label: "去换 Java", close: true, onClick: () => { window.__fixed = true; } }] });
    });
    await page.waitForSelector(".k-toast.is-err");
    t.eq(await page.textContent(".k-toast-msg"), "无法启动服务器：找不到 Java", "报错摘要拼上后端中文 hint");

    // 原句自己带着结论开头的不说两遍；不是同一个结论的照旧拼在后面
    t.eq(await page.evaluate(() => [
      ["压缩失败", "压缩失败：文件被占用"], ["解压失败", "解压失败（a.zip）：文件被占用"], ["无法压缩", "压缩失败：文件被占用"], ["无法删除", "服务器正在运行"], ["压缩失败", "压缩失败"],
    ].map(([what, raw]) => window.K.errSummary(what, new window.K.ApiError({ raw })).text)),
    ["压缩失败：文件被占用", "解压失败（a.zip）：文件被占用", "无法压缩。压缩失败：文件被占用", "无法删除：服务器正在运行", "压缩失败"], "报错摘要的拼法");

    // 点「详情」弹出 520 宽只读框，含完整英文原文
    await page.click('.k-toast-acts button:has-text("详情")');
    await page.waitForSelector(".k-raw-text");
    const detailCheck = await page.evaluate(() => {
      const dlg = document.querySelector(".k-dlg").getBoundingClientRect();
      const toasts = document.getElementById("toasts").getBoundingClientRect();
      return {
        raw: document.querySelector(".k-raw-text").textContent,
        dlgRight: Math.round(dlg.right),
        toastLeft: Math.round(toasts.left),
      };
    });
    t.eq(detailCheck.raw, "fork/exec java.exe: not found", "详情里保留完整原文");
    t.ok(detailCheck.dlgRight < detailCheck.toastLeft, `A66：1280 宽下详情弹窗右边(${detailCheck.dlgRight})不应与右上角提示左边(${detailCheck.toastLeft})重叠`);
    await page.keyboard.press("Escape");
    await t.until(() => page.evaluate(() => document.querySelectorAll(".k-dlg").length === 0), "Esc 关详情");
    await page.evaluate(() => window.K.clearToasts());
    await t.until(() => page.evaluate(() => document.querySelectorAll(".k-toast").length === 0), "清空提示");

    // 3. A66 限高：连发 6 条提示，最多显示 4 条、不压底部胶囊（bottom <= 714）、出现汇总条，关掉一条自动补位
    await page.evaluate(() => {
      for (let i = 1; i <= 6; i++) window.K.toast(`报错消息 ${i}`, { err: true, raw: `raw ${i}`, pinned: true });
    });
    const stack = await page.evaluate(() => {
      const box = document.getElementById("toasts").getBoundingClientRect();
      return {
        shown: document.querySelectorAll(".k-toast").length,
        more: document.querySelector(".k-toast-more-txt")?.textContent,
        bottom: Math.round(box.bottom),
      };
    });
    t.eq([stack.shown, stack.more], [4, "还有 2 条提示"], "超过 4 条入队并汇总");
    t.ok(stack.bottom <= 714, `提示叠高底边(${stack.bottom})不应压进底部胶囊留白(<=714)`);

    // 关掉第一条，队列第 5 条补上，汇总变「还有 1 条提示」
    await page.click(".k-toast:first-child .k-toast-x");
    await t.until(() => page.evaluate(() => document.querySelector(".k-toast-more-txt")?.textContent === "还有 1 条提示"), "关一条后队首自动补入");

    // 点「全部关闭」一次性清空
    await page.click('.k-toast-more button:has-text("全部关闭")');
    await t.until(() => page.evaluate(() => document.querySelectorAll(".k-toast, .k-toast-more").length === 0), "全部关闭清空所有可见与排队提示");
  },

  "main.js 接线：打开外链失败（onOpenURLFailed）与离开后写请求失败（failedAfterLeave）均弹出报错提示": async t => {
    const page = await t.open("#/", {
      host: true,
      setup: async ctx => {
        await ctx.route("**/api/config", r => r.fulfill({
          status: 200,
          contentType: "application/json",
          body: JSON.stringify({ ok: false, error: "模拟写入磁盘失败", hint: "磁盘空间不足" }),
        }));
      },
    });
    await page.waitForSelector("#pages > .pg", { state: "attached" });
    await page.evaluate(() => { window.__mdOpenURLFailed(new Error("shell open failed")); });
    await page.waitForSelector("#toasts .k-toast.is-err");
    t.eq(await page.textContent("#toasts .k-toast-msg"), "无法打开链接", "外链打开失败弹出报错提示");

    // 离开后写请求失败：用真 core/api.js 的 bindApi 发写请求，请求返回前中止 signal（模拟离开页面），回失败后走 main.js 登记的 failedAfterLeave 弹报错提示
    await page.evaluate(async () => {
      const { bindApi } = await import("./js/core/api.js");
      const ac = new AbortController();
      const bound = bindApi(ac.signal);
      const p = bound.put("/api/config", { chromeColor: "#112233" });
      ac.abort();
      await p.catch(() => {});
    });
    await t.until(() => page.evaluate(() => [...document.querySelectorAll("#toasts .k-toast-msg")].some(el => el.textContent === "操作失败：磁盘空间不足")), "离开后写请求失败经 main.js 弹出报错提示");
  },

  // 阶段 2 复审（11-30）：提交中按 Esc、点取消能把弹窗关掉，结果和报错没处放；没有取消键的框 Esc 照样能关；
  // 输入法组字时的回车会提交；报错提示开着详情时再点会叠出第二个一样的框
  "弹窗忙着时 Esc、取消键、再回车都不起作用；没有取消键的表单 Esc 不关；组字的回车不提交；报错提示连点只开一个详情": async t => {
    const page = await openHarness(t);
    const dlgs = () => page.evaluate(() => document.querySelectorAll("#dialogs .k-mask:not(.is-leave)").length);

    // 1) onSubmit 跑着：Esc、点取消、在框里再回车都不关、不再提交
    await page.evaluate(() => {
      window.__sub = 0;
      window.__release = null;
      const f = window.K.createField({ label: "名字", value: "x" });
      window.__fd = window.K.formDialog({
        title: "表单", content: f.el, fields: [f], okText: "保存",
        onSubmit: () => { window.__sub++; return new Promise(r => { window.__release = r; }); },
      });
    });
    await page.waitForSelector("#dialogs .k-dlg");
    await page.click('#dialogs [data-key="ok"]');
    await t.until(() => page.evaluate(() => !!window.__release), "onSubmit 已经在跑");
    await page.keyboard.press("Escape");
    await page.click('#dialogs [data-key="cancel"]');
    await page.focus("#dialogs input");
    await page.keyboard.press("Enter");
    await page.waitForTimeout(200);
    t.eq([await dlgs(), await page.evaluate(() => window.__sub)], [1, 1], "忙着时关不掉、也不会提交第二次");
    await page.evaluate(() => window.__release());
    t.eq(await page.evaluate(() => window.__fd), true, "提交完成照常关窗");

    // 2) 没有取消键的表单：Esc 不关；组字的回车不提交，正常回车提交
    await page.evaluate(() => {
      const f = window.K.createField({ label: "密码", value: "abc" });
      window.__fd2 = window.K.formDialog({ title: "登录", content: f.el, fields: [f], cancelText: "", okText: "登录", onSubmit: () => true });
    });
    await page.waitForSelector("#dialogs .k-dlg");
    await page.keyboard.press("Escape");
    await page.waitForTimeout(200);
    t.eq(await dlgs(), 1, "没有取消键的表单 Esc 不关");
    await page.evaluate(() => {
      document.querySelector("#dialogs input").dispatchEvent(new KeyboardEvent("keydown", { key: "Enter", isComposing: true, bubbles: true, cancelable: true }));
    });
    await page.waitForTimeout(200);
    t.eq(await dlgs(), 1, "输入法组字时的回车不提交");
    await page.focus("#dialogs input");
    await page.keyboard.press("Enter");
    t.eq(await page.evaluate(() => window.__fd2), true, "正常回车提交");
    await t.until(async () => (await dlgs()) === 0, "提交以后关窗");

    // 2b) 组字时的 Esc 是给输入法的，不关框；框里的件自己接了的回车（onEnter）不当成提交
    await page.evaluate(() => {
      window.__sub3 = 0;
      window.__enter3 = 0;
      const f = window.K.createField({ label: "名字", value: "x", onEnter: () => { window.__enter3++; } });
      window.__fd3 = window.K.formDialog({ title: "表单", content: f.el, fields: [f], okText: "保存", onSubmit: () => { window.__sub3++; return true; } });
    });
    await page.waitForSelector("#dialogs .k-dlg");
    await page.evaluate(() => {
      document.querySelector("#dialogs input").dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", isComposing: true, bubbles: true, cancelable: true }));
    });
    await page.waitForTimeout(200);
    t.eq(await dlgs(), 1, "输入法组字时的 Esc 不关框");
    await page.focus("#dialogs input");
    await page.keyboard.press("Enter");
    await page.waitForTimeout(200);
    t.eq(await page.evaluate(() => [window.__enter3, window.__sub3, document.querySelectorAll("#dialogs .k-mask:not(.is-leave)").length]), [1, 0, 1], "字段自己接了的回车不提交整张表");
    await page.keyboard.press("Escape");
    t.eq(await page.evaluate(() => window.__fd3), null, "正常的 Esc 照样关");

    // 3) 报错提示：点开详情以后再点这条提示，不叠第二个框
    await page.evaluate(() => { window.K.toastErr("无法启动服务器", new Error("exit status 1: something")); });
    await page.waitForSelector("#toasts .k-toast.is-err");
    await page.click("#toasts .k-toast.is-err .k-toast-msg");
    await page.waitForSelector("#dialogs .k-dlg");
    await page.click("#toasts .k-toast.is-err .k-toast-msg");
    await page.waitForTimeout(200);
    t.eq(await dlgs(), 1, "报错详情只开一个");
  },

  // 关闭时先收尾（细滚动条的 destroy()）、再播退场：收尾拆了滚动外层的话，原文框在退场里缩回去、内容溢出弹窗，滚动位置跳回顶上
  "弹窗关闭的退场里，带滚动的内容不变样：报错详情的原文、限高的表单": async t => {
    const page = await openHarness(t);
    // 在页面里跑：把 sel 这一块滚下去 120，点 key 这颗键关掉弹窗，量退场刚开始时的样子。
    // 收尾挂在弹窗的 Promise 上，是微任务，排在拿掉弹窗的定时器前面：等微任务跑完就量，不会量晚
    const closeAndLook = (sel, key) => page.evaluate(async ({ sel, key }) => {
      const mask = document.querySelector("#dialogs .k-mask:not(.is-leave)"), dlg = mask.querySelector(".k-dlg"), box = dlg.querySelector(sel);
      box.scrollTop = 120;
      const look = () => ({ wrapped: box.parentElement.classList.contains("k-scroll"), ov: getComputedStyle(box).overflowY, h: box.clientHeight, top: box.scrollTop, dlgH: dlg.offsetHeight });
      const before = look();
      [...dlg.querySelectorAll(".k-dlg-acts .k-btn")].find(b => b.textContent.trim() === key).click();
      for (let i = 0; i < 20; i++) await Promise.resolve();
      return { before, after: look(), leaving: mask.isConnected && mask.classList.contains("is-leave") };
    }, { sel, key });

    // 1) 报错详情：80 行原文，原文框在里面滚
    await page.evaluate(() => { window.K.errDetail(Array.from({ length: 80 }, (_, i) => "第 " + (i + 1) + " 行 java.lang.IllegalStateException: failed to load world").join("\n")); });
    await page.waitForSelector("#dialogs .k-raw .k-scroll > .k-raw-text");
    const raw = await closeAndLook(".k-raw-text", "关闭");
    t.ok(raw.leaving, "报错详情：关掉以后弹窗还在播退场");
    t.eq([raw.before.wrapped, raw.before.ov, raw.before.top], [true, "auto", 120], "报错详情：关掉以前原文框在里面滚到 120");
    t.eq(raw.after, raw.before, "报错详情：退场里原文框和弹窗的高度不变、照旧裁剪，滚到的位置不跳回顶上");
    await t.until(() => page.evaluate(() => !document.querySelector("#dialogs .k-mask")), "报错详情关完");

    // 2) 限高 200 的表单：30 行内容在里面滚
    await page.evaluate(() => {
      window.K.formDialog({
        title: "很长的表单", scrollable: 200,
        content: Array.from({ length: 30 }, (_, i) => window.K.h("div", { style: "height:32px", text: "第 " + (i + 1) + " 行" })),
      });
    });
    await page.waitForSelector("#dialogs form .k-scroll > .k-scroll-body");
    const form = await closeAndLook("form .k-scroll-body", "取消");
    t.ok(form.leaving, "表单：关掉以后弹窗还在播退场");
    t.eq([form.before.wrapped, form.before.ov, form.before.h, form.before.top], [true, "auto", 200, 120], "表单：关掉以前内容限高 200、在里面滚到 120");
    t.eq(form.after, form.before, "表单：退场里内容照旧限高、裁剪，滚到的位置不跳回顶上");
  },
};
