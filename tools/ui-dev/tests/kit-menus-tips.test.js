// 共用件测试：菜单与自绘下拉（menu）、悬停提示（tip）、条件没满足（hold）、CSS zoom 缩放定位对齐
"use strict";

const HARNESS = `<!DOCTYPE html>
<html lang="zh-CN" data-theme="dark" data-theme-pref="dark" data-scheme="craft" data-accent="auto">
<head><meta charset="utf-8"><title>菜单提示与缩放夹具</title>
<link rel="stylesheet" href="../themes.css">
<link rel="stylesheet" href="styles/tokens.css">
<link rel="stylesheet" href="styles/base.css">
<link rel="stylesheet" href="styles/kit.css">
<link rel="stylesheet" href="styles/shell.css">
</head><body>
<header class="tb" id="titlebar"></header>
<main class="pages" id="pages"><section class="pg" id="playground">
  <button type="button" class="k-btn" id="tip-mid" data-tip="普通悬停提示" style="position:absolute;left:300px;top:200px">中间按钮</button>
  <button type="button" class="k-btn" id="tip-next" data-tip="第二个悬停提示" style="position:absolute;left:440px;top:200px">相邻按钮</button>
  <button type="button" class="k-btn" id="tip-top" data-tip="顶边向下翻转" style="position:absolute;left:300px;top:4px">顶边按钮</button>
  <button type="button" class="k-btn" id="menu-mid" style="position:absolute;left:500px;top:200px">打开菜单</button>
  <button type="button" class="k-btn" id="menu-bot" style="position:absolute;left:1120px;top:690px">右下菜单</button>
  <div id="sel-slot" style="position:absolute;left:300px;top:300px;width:240px"></div>
  <input class="k-field-in" id="hold-inp" style="position:absolute;left:300px;top:400px;width:180px;height:40px;border:1px solid var(--border);border-radius:10px;padding:0 12px" placeholder="待改框">
  <button type="button" class="k-btn k-btn-pri" id="hold-with" style="position:absolute;left:500px;top:400px">有目标条件键</button>
  <button type="button" class="k-btn k-btn-pri" id="hold-plain" style="position:absolute;left:660px;top:400px">无目标条件键</button>
  <button type="button" class="k-btn k-btn-pri" id="idle-btn" style="position:absolute;left:820px;top:400px">无事可做键</button>
</section></main>
<nav id="dock"><button type="button" id="dock-item" data-tip="不应由全局tip接管" style="position:fixed;left:600px;bottom:20px;width:40px;height:40px">D</button></nav>
<div id="dialogs"></div>
<div id="menus"></div>
<div id="toasts" aria-live="polite"></div>
<div id="tips"></div>
<script type="module">
import { confirm } from "./js/kit/confirm.js";
import { installHold, setHold, setIdle } from "./js/kit/hold.js";
import { closeMenu, createSelect, openMenu } from "./js/kit/menu.js";
import { hideTip, installTip, showTip } from "./js/kit/tip.js";
installTip();
installHold();
window.K = { confirm, setHold, setIdle, closeMenu, createSelect, openMenu, hideTip, showTip };
window.__picked = [];
window.__clicks = { with: 0, plain: 0, idle: 0 };

const items = [
  { header: "操作" },
  { label: "打开文件夹", value: "dir", icon: "info" },
  { sep: true },
  { label: "导出交接包…", value: "export", disabled: true, reason: "需先停止服务器" },
  { label: "删除服务器…", value: "delete", danger: true },
];
document.getElementById("menu-mid").addEventListener("click", e => {
  openMenu(e.currentTarget, items, { onSelect: it => window.__picked.push(it.value) });
});
document.getElementById("menu-bot").addEventListener("click", e => {
  openMenu(e.currentTarget, items, { onSelect: it => window.__picked.push(it.value) });
});

const sel = createSelect({
  label: "世界类型",
  value: "default",
  options: [
    { value: "default", label: "默认" },
    { value: "flat", label: "超平坦" },
    { value: "large", label: "巨型生物群系" },
  ],
  onChange: v => window.__picked.push("sel:" + v),
});
window.__sel = sel;
document.getElementById("sel-slot").appendChild(sel.el);

const bWith = document.getElementById("hold-with");
const bPlain = document.getElementById("hold-plain");
const bIdle = document.getElementById("idle-btn");
setHold(bWith, "请先填好名称", { target: "#hold-inp" });
setHold(bPlain, "服务器运行中无法执行");
setIdle(bIdle, true, "暂无修改");
bWith.addEventListener("click", () => { window.__clicks.with++; });
bPlain.addEventListener("click", () => { window.__clicks.plain++; });
bIdle.addEventListener("click", () => { window.__clicks.idle++; });
</script></body></html>`;

async function openHarness(t, { theme = "dark" } = {}) {
  const page = await t.open("#/", {
    theme,
    path: "/kit-menus-tips.html",
    setup: async ctx => {
      await ctx.route("**/kit-menus-tips.html", r => r.fulfill({ contentType: "text/html; charset=utf-8", body: HARNESS }));
    },
  });
  await page.waitForFunction(() => !!window.K);
  return page;
}

// macOS WebKit 用 Option+Tab 将按钮纳入键盘导航。
const tabKey = process.platform === "darwin" && process.env.PW_ENGINE === "webkit" ? "Alt+Tab" : "Tab";
const afterTipFrames = page => page.evaluate(() => new Promise(r => requestAnimationFrame(() => requestAnimationFrame(() => requestAnimationFrame(r)))));
const tipShown = (t, page, text) => t.until(async () => (await page.locator(".k-tip.is-on").allTextContents())[0] === text, `显示提示「${text}」`);
// 在第一个带提示的键前面放一个搜索框：自己带提示，按 Esc 清空（同设置页、控制台的搜索框）
const addSearch = page => page.evaluate(() => {
  const inp = document.createElement("input");
  inp.id = "tip-search";
  inp.dataset.tip = "Esc 清空";
  inp.style.cssText = "position:absolute;left:300px;top:120px;width:180px;height:32px";
  inp.addEventListener("keydown", e => { if (e.key === "Escape") inp.value = ""; });
  document.querySelector("#tip-mid").before(inp);
});

module.exports = {
  "菜单与下拉：尺寸圆角、禁用项悬停在菜单旁、键盘上下回车与弹窗之上叠层": async t => {
    const page = await openHarness(t);

    // 1. 打开普通菜单并量尺寸圆角
    await page.click("#menu-mid");
    await page.waitForSelector(".k-menu");
    const geo = await page.evaluate(() => {
      const m = document.querySelector(".k-menu");
      const it = document.querySelector(".k-menu-it");
      const dis = document.querySelector('.k-menu-it[aria-disabled="true"]');
      return {
        mr: parseFloat(getComputedStyle(m).borderRadius),
        ih: Math.round(it.getBoundingClientRect().height),
        ir: parseFloat(getComputedStyle(it).borderRadius),
        disOp: getComputedStyle(dis).opacity,
      };
    });
    t.eq([geo.mr, geo.ih, geo.ir, geo.disOp], [16, 36, 10, "0.45"], "菜单圆角 16、项高 36 圆角 10、禁用透明度 0.45");

    // 禁用项点击（真实鼠标点击，因带 aria-disabled="true"）：不关菜单、提示弹在菜单旁边
    const disBox = await page.locator('.k-menu-it[aria-disabled="true"]').boundingBox();
    await page.mouse.click(disBox.x + disBox.width / 2, disBox.y + disBox.height / 2);
    await page.waitForSelector(".k-tip.is-on");
    await t.until(() => page.evaluate(() => getComputedStyle(document.querySelector(".k-tip")).transform === "none"), "提示过渡到终点");
    const sideTip = await page.evaluate(() => {
      const mr = document.querySelector(".k-menu").getBoundingClientRect();
      const tr = document.querySelector(".k-tip").getBoundingClientRect();
      return {
        text: document.querySelector(".k-tip").textContent,
        menuStillOpen: !!document.querySelector(".k-menu"),
        atSide: tr.left >= mr.right + 4 || tr.right <= mr.left - 4,
      };
    });
    t.eq(sideTip, { text: "需先停止服务器", menuStillOpen: true, atSide: true }, "禁用项原因弹在菜单旁且不关菜单");

    // 键盘上下选、回车点（当前指针在第 2 项 export 上，ArrowDown 到 delete，再 ArrowUp 两次回到第一项 dir）
    await page.keyboard.press("ArrowDown");
    await page.keyboard.press("ArrowUp");
    await page.keyboard.press("ArrowUp");
    await page.keyboard.press("Enter");
    t.eq(await page.evaluate(() => window.__picked), ["dir"], "键盘上下移动选中第一项并回车触发");

    // 右下角锚点：向上展开且不超出右沿
    await page.click("#menu-bot");
    await page.waitForSelector(".k-menu");
    const upCheck = await page.evaluate(() => {
      const m = document.querySelector(".k-menu");
      const r = m.getBoundingClientRect();
      return { isUp: m.classList.contains("is-up"), inRight: r.right <= innerWidth - 4, inTop: r.top >= 4 };
    });
    t.eq(upCheck, { isUp: true, inRight: true, inTop: true }, "下面放不下自动向上开、左右不出窗口");
    await page.keyboard.press("Escape");

    // 弹窗内部打开自绘下拉：菜单在弹窗之上，按一次 Esc 只关下拉不关弹窗
    await page.evaluate(() => {
      const s = window.K.createSelect({
        value: "a",
        options: [{ value: "a", label: "选项甲" }, { value: "b", label: "选项乙" }],
      });
      window.__innerSel = s;
      window.__dlgP = window.K.confirm({ title: "弹窗带下拉", extra: s.el, okText: "好" });
    });
    await page.waitForSelector(".k-dlg .k-select");
    await page.click(".k-dlg .k-select");
    await page.waitForSelector(".k-menu");
    const hitMenu = await page.evaluate(() => {
      const opt = document.querySelector(".k-menu .k-menu-it");
      const r = opt.getBoundingClientRect();
      const topEl = document.elementFromPoint(r.left + r.width / 2, r.top + r.height / 2);
      return opt.contains(topEl);
    });
    t.ok(hitMenu, "弹窗里开的下拉菜单层叠次序必须在弹窗之上且可命中");

    await page.keyboard.press("Escape");
    await t.until(() => page.evaluate(() => !document.querySelector(".k-menu")), "按 Esc 收起下拉");
    t.eq(await page.evaluate(() => document.querySelectorAll(".k-dlg").length), 1, "收起下拉的 Esc 不得把下层弹窗一并关掉");
    await page.keyboard.press("Escape");
  },

  "键盘聚焦显示同一份悬停提示，保留原有说明，失焦和 Esc 收起": async t => {
    const page = await openHarness(t);
    const tip = page.locator(".k-tip.is-on");
    const tab = tabKey;
    await page.evaluate(() => {
      const next = document.querySelector("#tip-next");
      next.setAttribute("aria-describedby", "tip-top");
      const wrap = document.createElement("span");
      wrap.dataset.tip = next.dataset.tip;
      delete next.dataset.tip;
      next.before(wrap);
      wrap.append(next);
    });
    await page.keyboard.press(tab);
    await t.until(async () => (await tip.allTextContents())[0] === "普通悬停提示", "Tab 看到说明");
    await page.keyboard.press(tab);
    await t.until(async () => (await tip.allTextContents())[0] === "第二个悬停提示", "聚焦子元素也显示父级说明");
    const id = await tip.getAttribute("id");
    t.ok(id, "提示具有标识");
    t.eq(await page.getAttribute("#tip-next", "aria-describedby"), "tip-top " + id, "保留已有说明");
    await page.keyboard.press("Escape");
    t.eq([await tip.count(), await page.getAttribute("#tip-next", "aria-describedby")], [0, "tip-top"], "只移除提示自己的关联");
    await page.keyboard.press("Shift+" + tab);
    await t.until(async () => await tip.count() === 1, "反向切换也显示");
    await page.focus("#dock-item");
    await afterTipFrames(page);
    t.eq([await tip.count(), await page.getAttribute("#tip-mid", "aria-describedby")], [0, null], "失焦清理，胶囊仍自行处理");
    await page.click("#tip-mid");
    await page.waitForTimeout(500);
    t.eq(await tip.count(), 0, "鼠标点击不因聚焦重新显示");
  },

  "键盘提示：在输入框里打字就收起，按一次 Esc 交给输入框自己处理": async t => {
    const page = await openHarness(t);
    const tip = page.locator(".k-tip.is-on");
    await addSearch(page);
    await page.keyboard.press(tabKey);
    await tipShown(t, page, "Esc 清空");
    await page.keyboard.type("abc");
    await afterTipFrames(page);
    t.eq([await tip.count(), await page.inputValue("#tip-search")], [0, "abc"], "打字时收起提示");
    await page.keyboard.press("Escape");
    t.eq(await page.inputValue("#tip-search"), "", "一次 Esc 就清空");
  },

  "键盘提示：走回已有文字的输入框时照常显示，一次 Esc 收起提示并清空": async t => {
    const page = await openHarness(t);
    const tip = page.locator(".k-tip.is-on");
    await addSearch(page);
    await page.keyboard.press(tabKey);
    await page.keyboard.type("rcon");
    await page.keyboard.press(tabKey);
    await tipShown(t, page, "普通悬停提示");
    await page.keyboard.press("Shift+" + tabKey);
    await tipShown(t, page, "Esc 清空");
    await page.keyboard.press("Escape");
    t.eq([await tip.count(), await page.inputValue("#tip-search")], [0, ""], "提示收起，文字同时清空");
  },

  "键盘提示：输入法组字、没有按键的输入（粘贴、语音）也收起提示，上屏以后一次 Esc 交给输入框": async t => {
    const page = await openHarness(t);
    const tip = page.locator(".k-tip.is-on");
    const look = async () => [await tip.count(), await page.getAttribute("#tip-search", "aria-describedby"), await page.inputValue("#tip-search")];
    await addSearch(page);
    await page.keyboard.press(tabKey);
    await tipShown(t, page, "Esc 清空");
    // 组字期间的按键带着 isComposing，不算打字：一开始组字就收起，不等上屏
    await page.evaluate(() => {
      const el = document.querySelector("#tip-search");
      el.dispatchEvent(new CompositionEvent("compositionstart", { bubbles: true }));
      el.dispatchEvent(new KeyboardEvent("keydown", { key: "s", keyCode: 229, isComposing: true, bubbles: true }));
    });
    t.eq(await look(), [0, null, ""], "开始组字就收起");
    await page.evaluate(() => {
      const el = document.querySelector("#tip-search");
      el.value = "视距";
      el.dispatchEvent(new InputEvent("input", { data: "视距", isComposing: true, bubbles: true }));
      el.dispatchEvent(new CompositionEvent("compositionend", { data: "视距", bubbles: true }));
    });
    await page.keyboard.press("Escape");
    t.eq(await look(), [0, null, ""], "上屏以后一次 Esc 就清空");

    // 只有 input、没有按键也没有组字
    await page.keyboard.press(tabKey);
    await page.keyboard.press("Shift+" + tabKey);
    await tipShown(t, page, "Esc 清空");
    await page.keyboard.insertText("rcon");
    t.eq(await look(), [0, null, "rcon"], "没有按键的输入也收起");
    await page.keyboard.press("Escape");
    t.eq(await look(), [0, null, ""], "一次 Esc 就清空");

    // 有的浏览器在组字的头一个或最后一个按键上不带 isComposing，只有 keyCode 229：选字用的方向键不算键盘导航
    await page.evaluate(() => {
      const el = document.querySelector("#tip-search");
      el.dispatchEvent(new KeyboardEvent("keydown", { key: "ArrowDown", keyCode: 229, bubbles: true }));
      el.dispatchEvent(new FocusEvent("focusin", { bubbles: true }));
    });
    await afterTipFrames(page);
    t.eq(await tip.count(), 0, "选字以后焦点没动，不弹提示");
  },

  "键盘提示：焦点移动引起滚动、静止的指针下面换了内容时，照样关联读屏说明，打字和激活以后收起": async t => {
    const page = await openHarness(t);
    const tip = page.locator(".k-tip.is-on");
    await addSearch(page);
    // 指针下面换了内容，浏览器会派发 pointerover，可能赶在提示显示以前。滚动以后隔多久派发，各浏览器不一样，这里在焦点移动时直接派发
    await page.evaluate(() => {
      const mid = document.querySelector("#tip-mid");
      mid.onclick = () => mid.remove();
      document.addEventListener("focusin", () => {
        document.querySelector("#playground").dispatchEvent(new PointerEvent("pointerover", { pointerType: "mouse", bubbles: true }));
      });
    });
    for (const [sel, text, what, act] of [
      ["#tip-search", "Esc 清空", "打字", () => page.keyboard.type("a")],
      ["#tip-mid", "普通悬停提示", "激活以后键自己移除", () => page.keyboard.press("Enter")],
    ]) {
      await page.keyboard.press(tabKey);
      await tipShown(t, page, text);
      t.eq(await page.getAttribute(sel, "aria-describedby"), await tip.getAttribute("id"), `「${text}」关联读屏说明`);
      await act();
      await afterTipFrames(page);
      t.eq(await tip.count(), 0, `${what}：收起提示`);
    }
  },

  "悬停提示：用过键盘以后再悬停，也不算键盘提示，不关联读屏说明，一次 Esc 照样关掉弹窗": async t => {
    const page = await openHarness(t);
    const tip = page.locator(".k-tip.is-on");
    const cancel = '.k-dlg [data-key="cancel"]';
    await page.evaluate(() => {
      window.K.confirm({ title: "弹窗", buttons: [{ key: "cancel", label: "取消", tip: "放弃改动" }, { key: "ok", label: "好" }], focus: "cancel" });
    });
    await page.keyboard.press("Shift"); // 焦点就在「取消」上，用过键盘，焦点没有移动
    await page.hover(cancel);
    await tipShown(t, page, "放弃改动");
    t.eq(await page.getAttribute(cancel, "aria-describedby"), null, "不关联读屏说明");
    await page.keyboard.press("Escape");
    t.eq([await tip.count(), await page.locator(".k-mask:not(.is-leave)").count()], [0, 0], "一次 Esc 收起提示并关掉弹窗");
  },

  "键盘提示：窗口失焦再回来、按过 Alt 这类键以后，仍有焦点的控件不弹提示": async t => {
    const page = await openHarness(t);
    const tip = page.locator(".k-tip.is-on");
    // 浏览器在窗口重新获得焦点时，给原来有焦点的控件再派发一次 focusin。测试环境里窗口不会真的失焦，这里照样派发
    const comeBack = () => page.evaluate(() => {
      dispatchEvent(new Event("blur"));
      dispatchEvent(new Event("focus"));
      document.activeElement.dispatchEvent(new FocusEvent("focusin", { bubbles: true }));
    });
    // 只用鼠标：点一下带提示的键，按 Alt（切换窗口的组合键），切走再回来
    await page.click("#tip-mid");
    await page.mouse.move(5, 300);
    await page.keyboard.press("Alt");
    await comeBack();
    await afterTipFrames(page);
    t.eq(await tip.count(), 0, "鼠标点过的键，切回来不弹提示");

    // 用键盘走到的键：切走时收起，切回来也不重新弹
    await page.keyboard.press(tabKey);
    await t.until(async () => await tip.count() === 1, "Tab 走到时显示");
    await comeBack();
    await afterTipFrames(page);
    t.eq(await tip.count(), 0, "切走再回来不重新弹");
    await page.keyboard.press(tabKey);
    await t.until(async () => await tip.count() === 1, "再按 Tab 照常显示");

    // 窗口失焦会清掉导航状态，上面量不出 Alt 本身算不算导航键：不经过失焦，只派发 focusin 再量一遍
    const refocus = () => page.evaluate(() => document.activeElement.dispatchEvent(new FocusEvent("focusin", { bubbles: true })));
    await page.click("#tip-mid");
    await page.mouse.move(5, 300);
    await page.focus("#tip-mid"); // WebKit 里点一下按钮不给焦点
    for (const key of ["Alt", "Control", "Meta", "Shift"]) {
      await page.keyboard.press(key);
      await refocus();
      await afterTipFrames(page);
      t.eq(await tip.count(), 0, `${key} 不算导航键`);
    }
    await page.keyboard.press("Home");
    await refocus();
    await t.until(async () => await tip.count() === 1, "Home 算导航键，同样派发就显示");
  },

  "键盘提示：Esc 只收起提示，再按一次才关菜单": async t => {
    const page = await openHarness(t);
    await page.click("#menu-mid");
    await page.keyboard.press("Home");
    await page.keyboard.press("ArrowDown");
    await page.waitForSelector(".k-tip.is-on");
    await page.keyboard.press("Escape");
    t.eq(await page.locator(".k-menu:not(.is-leave)").count(), 1, "菜单仍可操作");
    t.eq(await page.locator(".k-tip.is-on").count(), 0, "提示已收起");
    await page.keyboard.press("Escape");
    await page.waitForSelector(".k-menu", { state: "detached" });
  },

  "键盘提示：回车再次显示禁用原因后 Esc 不关闭菜单": async t => {
    const page = await openHarness(t);
    await page.click("#menu-mid");
    await page.keyboard.press("Home");
    await page.keyboard.press("ArrowDown");
    await page.waitForSelector(".k-tip.is-on");
    await page.keyboard.press("Enter");
    await page.waitForSelector(".k-tip.is-on");
    await page.keyboard.press("Escape");
    t.eq(await page.locator(".k-menu:not(.is-leave)").count(), 1, "主动触发的原因也只收提示");
  },

  "键盘提示：更新页面替换聚焦节点后清理浮层": async t => {
    const page = await openHarness(t);
    await page.keyboard.press(tabKey);
    await page.waitForSelector(".k-tip.is-on");
    await page.$eval("#tip-mid", el => el.replaceWith(el.cloneNode(true)));
    await afterTipFrames(page);
    t.eq(await page.locator(".k-tip.is-on").count(), 0, "原控件脱离页面，提示一并收起");
  },

  "键盘提示：收起菜单恢复焦点时不在原按钮上弹提示": async t => {
    const page = await openHarness(t);
    await page.$eval("#menu-mid", el => { el.dataset.tip = "更多操作"; });
    for (const key of ["Escape", "Enter"]) {
      await page.click("#menu-mid");
      await page.mouse.move(10, 30);
      await page.keyboard.press("Home");
      await page.keyboard.press(key);
      await page.waitForSelector(".k-menu", { state: "detached" });
      await afterTipFrames(page);
      t.eq(await page.locator(".k-tip.is-on").count(), 0, key + " 还原焦点不重新弹提示");
    }
  },

  "键盘提示：按键激活后控件移除或禁用不残留提示": async t => {
    const page = await openHarness(t);
    await page.evaluate(() => {
      const a = document.querySelector("#tip-mid"), b = document.querySelector("#tip-next");
      a.onclick = () => a.remove();
      b.onclick = () => { b.disabled = true; };
    });
    for (const key of ["Enter", "Space"]) {
      await page.keyboard.press(tabKey);
      await page.waitForSelector(".k-tip.is-on");
      await page.keyboard.press(key);
      await afterTipFrames(page);
      t.eq(await page.locator(".k-tip.is-on").count(), 0, key + " 后清理提示");
    }
  },

  "悬停提示：400ms 出现、300ms 续热、顶边翻转、忽略 #dock": async t => {
    const page = await openHarness(t);

    // 停 400ms 出现
    await page.hover("#tip-mid");
    await page.waitForTimeout(150);
    t.eq(await page.evaluate(() => !!document.querySelector(".k-tip.is-on")), false, "150ms 时还不该出现");
    await t.until(() => page.evaluate(() => document.querySelector(".k-tip.is-on")?.textContent === "普通悬停提示"), "400ms 后弹出悬停提示");

    // 300ms 内移到相邻元素马上出
    await page.hover("#tip-next");
    await page.waitForTimeout(80);
    t.eq(await page.evaluate(() => document.querySelector(".k-tip.is-on")?.textContent), "第二个悬停提示", "300ms 内移到下一个立即出现");

    // 顶边元素自动翻到下方
    await page.hover("#tip-top");
    await t.until(() => page.evaluate(() => document.querySelector(".k-tip.is-on")?.classList.contains("is-below")), "上方放不下自动翻到下方");

    // 按下立即收
    await page.mouse.down();
    await page.mouse.up();
    t.eq(await page.evaluate(() => !!document.querySelector(".k-tip.is-on")), false, "按下即收悬停提示");

    // #dock 内的元素不归全局 tip.js 管
    await page.hover("#dock-item");
    await page.waitForTimeout(500);
    t.eq(await page.evaluate(() => !!document.querySelector(".k-tip.is-on")), false, "应忽略 #dock 内由胶囊自管的项");
  },

  "整页缩放 zoom=0.8 下 tip.js 与 menu.js 坐标定位精确对齐": async t => {
    const page = await openHarness(t);
    await page.evaluate(() => { document.documentElement.style.zoom = "0.8"; });

    // 1. 缩放下验证 tip.js 位置：等淡入位移完成，紧贴锚点上方 8 设计像素且水平居中对齐
    await page.evaluate(() => { window.K.showTip(document.getElementById("tip-mid"), "缩放定位校验"); });
    await t.until(() => page.evaluate(() => {
      const el = document.querySelector(".k-tip.is-on");
      return el && getComputedStyle(el).transform === "none";
    }), "zoom 下 tip 落定");
    const tipDiff = await page.evaluate(() => {
      const k = document.body.getBoundingClientRect().width / document.body.offsetWidth;
      const a = document.getElementById("tip-mid").getBoundingClientRect();
      const tip = document.querySelector(".k-tip").getBoundingClientRect();
      const dx = Math.abs((tip.left + tip.width / 2) - (a.left + a.width / 2));
      const gap = a.top - tip.bottom;
      return { k: Number(k.toFixed(2)), dx: Math.round(dx), gap: Math.round(gap / k) };
    });
    t.eq(tipDiff.k, 0.8, "当前缩放系数应为 0.8");
    t.ok(tipDiff.dx <= 3, `zoom=0.8 下 tip 水平中心偏差过大：${tipDiff.dx}px`);
    t.ok(Math.abs(tipDiff.gap - 8) <= 3, `zoom=0.8 下 tip 与锚点间距应约 8 设计像素，实测 ${tipDiff.gap}`);

    // 2. 缩放下验证 menu.js 位置：等进场动画完成，菜单右沿与锚点右沿对齐、顶边紧贴锚点底边 + 4 设计像素
    await page.evaluate(() => { document.getElementById("menu-mid").click(); });
    await page.waitForSelector(".k-menu");
    await page.waitForTimeout(260);
    const menuDiff = await page.evaluate(() => {
      const k = document.body.getBoundingClientRect().width / document.body.offsetWidth;
      const a = document.getElementById("menu-mid").getBoundingClientRect();
      const m = document.querySelector(".k-menu").getBoundingClientRect();
      return {
        rightDiff: Math.round(Math.abs(m.right - a.right) / k),
        gap: Math.round((m.top - a.bottom) / k),
      };
    });
    t.ok(menuDiff.rightDiff <= 3, `zoom=0.8 下菜单右对齐偏差过大：${menuDiff.rightDiff}`);
    t.ok(Math.abs(menuDiff.gap - 4) <= 3, `zoom=0.8 下菜单与锚点竖距应约 4 设计像素，实测 ${menuDiff.gap}`);

    // 3. 缩放下菜单项旁边的提示对齐
    await page.evaluate(() => {
      const dis = document.querySelector('.k-menu-it[aria-disabled="true"]');
      window.K.showTip(dis, "需先停止服务器");
    });
    await t.until(() => page.evaluate(() => {
      const el = document.querySelector(".k-tip.is-on");
      return el && getComputedStyle(el).transform === "none";
    }), "zoom 下菜单旁提示落定");
    const sideDiff = await page.evaluate(() => {
      const k = document.body.getBoundingClientRect().width / document.body.offsetWidth;
      const m = document.querySelector(".k-menu").getBoundingClientRect();
      const it = document.querySelector('.k-menu-it[aria-disabled="true"]').getBoundingClientRect();
      const tip = document.querySelector(".k-tip").getBoundingClientRect();
      return {
        gapX: Math.round((tip.left - m.right) / k),
        dy: Math.round(Math.abs((tip.top + tip.height / 2) - (it.top + it.height / 2)) / k),
      };
    });
    t.ok(Math.abs(sideDiff.gapX - 8) <= 3, `zoom=0.8 下菜单旁提示横距应约 8 设计像素，实测 ${sideDiff.gapX}`);
    t.ok(sideDiff.dy <= 3, `zoom=0.8 下菜单旁提示竖向居中偏差过大：${sideDiff.dy}`);
  },

  "菜单项目很多时：最高 372、在里面滚，整块在屏幕里，键盘选到的滚到看得见": async t => {
    const page = await openHarness(t);
    for (const id of ["menu-mid", "menu-bot"]) {
      await page.evaluate(k => window.K.openMenu(document.getElementById(k), Array.from({ length: 40 }, (_, i) => ({ label: "第 " + (i + 1) + " 项" }))), id);
      await page.waitForTimeout(260);
      const m = await page.evaluate(() => { const l = document.querySelector(".k-menu-list"), r = document.querySelector(".k-menu").getBoundingClientRect(); return { list: l.clientHeight, more: l.scrollHeight > l.clientHeight + 100, top: r.top, bottom: r.bottom }; });
      t.eq([m.list, m.more], [372, true], id + "：列表高 372，其余在里面滚");
      t.ok(m.top >= 0 && m.bottom <= 800, `${id}：整块在屏幕里（${m.top} 到 ${m.bottom}）`);
      await page.keyboard.press("End");
      t.ok(await page.evaluate(() => { const b = document.querySelector(".k-menu-it.is-active").getBoundingClientRect(), r = document.querySelector(".k-menu").getBoundingClientRect(); return b.bottom <= r.bottom && b.top >= r.top; }), id + "：最后一项滚到看得见");
      await page.evaluate(() => window.K.closeMenu({ instant: true }));
    }
    // 选着的在下面：一打开就看得见
    await page.evaluate(() => window.K.openMenu(document.getElementById("menu-mid"), Array.from({ length: 40 }, (_, i) => ({ label: "第 " + (i + 1) + " 项", checked: i === 29 })), { role: "listbox" }));
    await page.waitForTimeout(260);
    t.ok(await page.evaluate(() => { const b = document.querySelectorAll(".k-menu-it")[29].getBoundingClientRect(), r = document.querySelector(".k-menu").getBoundingClientRect(); return b.top >= r.top && b.bottom <= r.bottom; }), "选着的第 30 项在里面");
  },

  // 收起时先收尾（细滚动条的 destroy()）、再播退场：收尾拆了滚动外层的话，列表在退场里失去裁剪、滚动位置跳回顶上
  "菜单收起的退场里列表不变样：照旧限高、裁剪，滚到哪还在哪": async t => {
    const page = await openHarness(t);
    await page.evaluate(() => window.K.openMenu(document.getElementById("menu-mid"), Array.from({ length: 40 }, (_, i) => ({ label: "第 " + (i + 1) + " 项" }))));
    await t.until(() => page.evaluate(() => document.querySelector(".k-menu").getAnimations().every(a => a.playState === "finished")), "菜单进场放完");
    const r = await page.evaluate(() => {
      const menu = document.querySelector(".k-menu"), l = menu.querySelector(".k-menu-list");
      l.scrollTop = 300;
      const look = () => ({ ov: getComputedStyle(l).overflowY, h: l.clientHeight, top: l.scrollTop, menuH: menu.offsetHeight, thumb: !!l.parentElement.querySelector(":scope > .k-thumb") });
      const before = look();
      window.K.closeMenu();
      return { before, after: look(), leaving: menu.isConnected && menu.classList.contains("is-leave") };
    });
    t.ok(r.leaving, "收起以后菜单还在播退场");
    t.eq([r.before.ov, r.before.h, r.before.top, r.before.thumb], ["auto", 372, 300, true], "收起以前：列表限高 372、在里面滚到 300");
    t.eq(r.after, r.before, "退场里列表照旧限高、裁剪，滚到的位置不跳回顶上，细滚动条还在");
  },

  "高行菜单：两侧放东西、名字太长用省略号；核对中的点了没反应，结果到了用 setItem 换上": async t => {
    const page = await openHarness(t);
    await page.evaluate(() => {
      const el = s => Object.assign(document.createElement("b"), { textContent: s });
      window.__m = window.K.openMenu(document.getElementById("menu-mid"), [
        { label: "名字".repeat(30), lead: el("头"), trail: el("Paper"), pending: true, onSelect: () => window.__picked.push("a") },
        { label: "第二台", lead: el("头"), trail: [el("Forge"), el("转")], pending: true, onSelect: () => window.__picked.push("b") },
      ], { tall: true, label: "选一台" });
    });
    await page.waitForTimeout(260);
    const m = await page.evaluate(() => { const r = document.querySelector(".k-menu").getBoundingClientRect(), it = document.querySelector(".k-menu-it"), l = it.querySelector(".k-menu-lbl"); return [r.width, it.offsetHeight, l.scrollWidth > l.clientWidth, it.scrollWidth <= it.clientWidth, document.querySelector(".k-menu").getAttribute("aria-label")]; });
    t.eq(m, [320, 44, true, true, "选一台"], "320 宽、每项 44 高、省略号");
    await page.click(".k-menu-it >> nth=1");
    t.eq([await page.evaluate(() => window.__picked), await page.$$eval(".k-menu", e => e.length)], [[], 1], "核对中点了没反应");
    await page.evaluate(() => { window.__m.setItem(0, { pending: false, disabled: true, reason: "装不上", trail: null }); window.__m.setItem(1, { pending: false, trail: document.createTextNode("Forge") }); });
    t.eq(await page.$$eval(".k-menu-it", els => els.map(e => [e.getAttribute("aria-disabled"), e.getAttribute("aria-busy"), e.dataset.tip || "", e.querySelector(".k-menu-trail").textContent])), [["true", null, "装不上", ""], [null, null, "", "Forge"]], "换上结果");
    await page.click(".k-menu-it >> nth=1");
    t.eq(await page.evaluate(() => window.__picked), ["b"], "选中");
    await page.evaluate(() => window.__m.setItem(0, { disabled: false })); // 菜单收了才到的，不出错
  },

  "条件没满足的键与无事可做的键：外观一致，点后分别标红聚焦 / 弹原因 / 静默无反应": async t => {
    const page = await openHarness(t);

    // 外观一致（中性灰 + 0.45 透明度，等透明度过渡完成）
    await t.until(() => page.evaluate(() => getComputedStyle(document.getElementById("hold-with")).opacity === "0.45"), "条件键透明度过渡到 0.45");
    const styles = await page.evaluate(() => {
      return ["hold-with", "hold-plain", "idle-btn"].map(id => {
        const cs = getComputedStyle(document.getElementById(id));
        return [cs.backgroundColor, cs.color, cs.opacity];
      });
    });
    t.eq(styles[0], styles[1], "两种条件键外观完全一致");
    t.eq(styles[1], styles[2], "条件没满足的键与无事可做的键外观完全一致");
    t.eq(styles[0][2], "0.45", "透明度统一为 --op-disabled (0.45)");

    const clickCenter = async sel => {
      const b = await page.locator(sel).boundingBox();
      await page.mouse.click(b.x + b.width / 2, b.y + b.height / 2);
    };

    // 有目标的条件键：拦原点击、目标标红、光标落过去、弹出原因
    await clickCenter("#hold-with");
    await t.until(() => page.evaluate(() => !!document.querySelector(".k-tip.is-on")), "有目标条件键弹出原因");
    const r1 = await page.evaluate(() => ({
      clicks: window.__clicks.with,
      bad: document.getElementById("hold-inp").classList.contains("k-held-bad"),
      focused: document.activeElement?.id === "hold-inp",
      tip: document.querySelector(".k-tip.is-on")?.textContent,
    }));
    t.eq(r1, { clicks: 0, bad: true, focused: true, tip: "请先填好名称" }, "有目标条件键点击反馈");

    // 无目标的条件键：拦原点击、在键上弹出原因
    await clickCenter("#hold-plain");
    await t.until(() => page.evaluate(() => document.querySelector(".k-tip.is-on")?.textContent === "服务器运行中无法执行"), "无目标条件键弹出原因");
    t.eq(await page.evaluate(() => window.__clicks.plain), 0, "无目标条件键拦截原点击");

    // 无事可做的键：点击完全无反应也不出提示
    await page.evaluate(() => window.K.hideTip());
    await clickCenter("#idle-btn");
    const r3 = await page.evaluate(() => ({
      clicks: window.__clicks.idle,
      tip: !!document.querySelector(".k-tip.is-on"),
    }));
    t.eq(r3, { clicks: 0, tip: false }, "无事可做的键点击静默无反应");
  },
};
