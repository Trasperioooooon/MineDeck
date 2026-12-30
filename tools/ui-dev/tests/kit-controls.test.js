// 共用件测试：步进（stepper）、分段选（seg）、滑动选中框（slide）、开关（switch）、输入框（field）、复制（copy）、焦点环与按钮按下
"use strict";

const HARNESS = `<!DOCTYPE html>
<html lang="zh-CN" data-theme="dark" data-theme-pref="dark" data-scheme="craft" data-accent="auto">
<head><meta charset="utf-8"><title>控件夹具</title>
<link rel="stylesheet" href="../themes.css">
<link rel="stylesheet" href="styles/tokens.css">
<link rel="stylesheet" href="styles/base.css">
<link rel="stylesheet" href="styles/kit.css">
<link rel="stylesheet" href="styles/shell.css">
</head><body>
<header class="tb" id="titlebar"></header>
<main class="pages" id="pages"><section class="pg" id="root" style="padding:24px;display:flex;flex-direction:column;gap:14px;max-width:640px"></section></main>
<div id="dialogs"></div>
<div id="menus"></div>
<div id="toasts" aria-live="polite"></div>
<div id="tips"></div>
<script type="module">
import { h } from "./js/core/dom.js";
import { copyText, createCopyButton } from "./js/kit/copy.js";
import { createField } from "./js/kit/field.js";
import { installHold } from "./js/kit/hold.js";
import { createSeg } from "./js/kit/seg.js";
import { shake } from "./js/kit/shake.js";
import { createSlider } from "./js/kit/slide.js";
import { createStepper } from "./js/kit/stepper.js";
import { createSwitch } from "./js/kit/switch.js";
import { installTip } from "./js/kit/tip.js";
installTip();
installHold();

const root = document.getElementById("root");
window.__log = [];

// 1. 离散档位步进（初始值 7 不在档位 [2, 4, 8, 16] 上）
const stpSteps = createStepper({
  value: 7,
  steps: [2, 4, 8, 16],
  label: "视距",
  format: v => v + " 区块",
  onChange: v => window.__log.push("stp:" + v),
});
// 2. 等距步进（步长 512，范围 512..4096，初始 1000 不在档上）
const stpStep = createStepper({
  value: 1000,
  min: 512,
  max: 4096,
  step: 512,
  label: "内存",
  onChange: v => window.__log.push("mem:" + v),
});
// 3. 分段选（field 40 高 + pill 32 高）
const segField = createSeg({
  label: "难度",
  size: "field",
  value: "easy",
  options: [["peaceful", "和平"], ["easy", "简单"], ["normal", "普通"], ["hard", "困难"]],
  onChange: v => window.__log.push("seg:" + v),
});
const segPill = createSeg({
  label: "视图",
  size: "pill",
  value: "cards",
  options: [["cards", "卡片"], ["list", "列表"]],
  onChange: v => window.__log.push("pill:" + v),
});
// 4. 开关
const sw = createSwitch({
  label: "白名单",
  checked: false,
  tip: "仅允许白名单内的玩家进入",
  onChange: on => window.__log.push("sw:" + on),
});
// 5. 输入框（普通校验、平时是字、搜索框、多行文本框）
const fldBox = createField({
  label: "端口",
  value: "25565",
  validate: v => (/^\\d+$/.test(v) && +v >= 1 && +v <= 65535 ? "" : "端口需为 1～65535"),
});
const fldInline = createField({ variant: "inline", value: "我的生存服", ariaLabel: "服务器名称" });
const fldSearch = createField({ variant: "search", placeholder: "搜索配置", debounce: 40, onInput: v => window.__log.push("q:" + v) });
const fldMulti = createField({ label: "JVM 参数", multiline: true, rows: 3, value: Array.from({ length: 12 }, (_, i) => "-Darg" + i + "=value").join("\\n") });

// 6. 复制按钮与普通图标按钮
const copyBtn = createCopyButton({ text: "mc.example.com:25565", label: "复制地址" });
copyBtn.id = "copy-btn";
const icoBtn = h("button", { type: "button", class: "k-btn-ico", id: "ico-btn", "aria-label": "操作", text: "+" });
const focusBtn = h("button", { type: "button", class: "k-btn k-btn-pri", id: "focus-btn", text: "主按钮" });

root.append(stpSteps.el, stpStep.el, segField.el, segPill.el, sw.el, fldBox.el, fldInline.el, fldSearch.el, fldMulti.el, h("div", { style: "display:flex;gap:8px;align-items:center" }, copyBtn, icoBtn, focusBtn));
window.K = { stpSteps, stpStep, segField, segPill, sw, fldBox, fldInline, fldSearch, fldMulti, copyBtn, copyText, shake, createSlider };
</script></body></html>`;

async function openHarness(t, { theme = "dark" } = {}) {
  const page = await t.open("#/", {
    theme,
    path: "/kit-controls.html",
    setup: async ctx => {
      await ctx.route("**/kit-controls.html", r => r.fulfill({ contentType: "text/html; charset=utf-8", body: HARNESS }));
    },
  });
  await page.waitForFunction(() => !!window.K);
  return page;
}

module.exports = {
  "步进：全部数字规则（尺寸、档外落最近档、到头灰掉、就地打字、回车/Esc/填错/失焦放回）": async t => {
    const page = await openHarness(t);

    // 尺寸与圆角
    const geo = await page.evaluate(() => {
      const s = window.K.stpSteps.el;
      const b = s.querySelector(".k-btn-ico");
      return {
        h: Math.round(s.getBoundingClientRect().height),
        r: parseFloat(getComputedStyle(s).borderRadius),
        bw: Math.round(b.getBoundingClientRect().width),
        br: parseFloat(getComputedStyle(b).borderRadius),
      };
    });
    t.eq(geo, { h: 40, r: 10, bw: 28, br: 4 }, "步进高 40 圆角 10，左右按钮 28 见方圆角 4");

    // 离散档位 [2,4,8,16]，当前 7 不在档上：点加落 8；设回 7 点减落 4
    await page.click(".k-step:nth-of-type(1) button:last-of-type");
    t.eq(await page.evaluate(() => window.K.stpSteps.value), 8, "7 点加应落到上方最近一档 8");
    await page.evaluate(() => window.K.stpSteps.setValue(7, { silent: true }));
    await page.click(".k-step:nth-of-type(1) button:first-of-type");
    t.eq(await page.evaluate(() => window.K.stpSteps.value), 4, "7 点减应落到下方最近一档 4");

    // 到头那边灰掉（等透明度过渡完成）
    await page.click(".k-step:nth-of-type(1) button:first-of-type");
    await t.until(() => page.evaluate(() => getComputedStyle(window.K.stpSteps.el.querySelector("button:first-of-type")).opacity === "0.45"), "到头按钮透明度过渡到 0.45");
    const atMin = await page.evaluate(() => {
      const m = window.K.stpSteps.el.querySelector("button:first-of-type");
      return { v: window.K.stpSteps.value, disabled: m.disabled, op: getComputedStyle(m).opacity };
    });
    t.eq(atMin, { v: 2, disabled: true, op: "0.45" }, "到最小档时减号按钮灰掉且透明度为 0.45");

    // 等距步进（步长 512，当前 1000 不在档上）：点加落 1024，设回 1000 点减落 512
    await page.click(".k-step:nth-of-type(2) button:last-of-type");
    t.eq(await page.evaluate(() => window.K.stpStep.value), 1024, "1000 点加应落到 1024");
    await page.evaluate(() => window.K.stpStep.setValue(1000, { silent: true }));
    await page.click(".k-step:nth-of-type(2) button:first-of-type");
    t.eq(await page.evaluate(() => window.K.stpStep.value), 512, "1000 点减应落到 512");

    // 就地打字：可输入不在档上的合法数 11，回车确定
    const valSel = ".k-step:nth-of-type(1) .k-step-val";
    await page.click(valSel);
    await page.waitForSelector(".k-step-in");
    await page.fill(".k-step-in", "11");
    await page.keyboard.press("Enter");
    t.eq(await page.evaluate(() => [window.K.stpSteps.value, document.querySelector(".k-step:nth-of-type(1) .k-step-val").textContent]), [11, "11 区块"], "就地输入档外合法值并回车确定");

    // 就地打字 Esc 不改
    await page.click(valSel);
    await page.fill(".k-step-in", "15");
    await page.keyboard.press("Escape");
    t.eq(await page.evaluate(() => window.K.stpSteps.value), 11, "Esc 不改原值");

    // 填错按回车：整个步进框描红 + 马上出「请输入 2～16 之间的整数」提示且不退出编辑
    await page.click(valSel);
    // 移开鼠标，避免输错后控件晃动触发悬停事件，盖掉键盘触发的错误提示。
    await page.mouse.move(0, 0);
    await page.fill(".k-step-in", "99");
    await page.keyboard.press("Enter");
    await page.waitForSelector(".k-tip.is-on"); // 说明下一帧才亮起来
    const errState = await page.evaluate(() => ({
      bad: window.K.stpSteps.el.classList.contains("is-bad"),
      stillEditing: !!document.querySelector(".k-step-in"),
      tip: document.querySelector(".k-tip.is-on")?.textContent,
    }));
    t.eq(errState, { bad: true, stillEditing: true, tip: "请输入 2～16 之间的整数" }, "填错按回车标红并出提示");

    // 填错时直接点别处（blur）：照原样放回原值并清红框和提示
    await page.click("#focus-btn");
    const afterBlur = await page.evaluate(() => ({
      v: window.K.stpSteps.value,
      bad: window.K.stpSteps.el.classList.contains("is-bad"),
      stillEditing: !!document.querySelector(".k-step-in"),
      text: document.querySelector(".k-step:nth-of-type(1) .k-step-val").textContent,
    }));
    t.eq(afterBlur, { v: 11, bad: false, stillEditing: false, text: "11 区块" }, "填错点别处照原样放回");
  },

  "步进：回车报错提示显示后，按一次 Esc 退出编辑并还原原值": async t => {
    const page = await openHarness(t);
    const value = page.locator(".k-step-val").first();
    await value.click();
    await page.mouse.move(0, 0);
    await page.fill(".k-step-in", "99");
    await page.keyboard.press("Enter");
    await page.waitForSelector(".k-tip.is-on");
    await page.keyboard.press("Escape");
    t.eq(await page.locator(".k-step-in, .k-tip.is-on").count(), 0, "编辑区和错误提示一起收起");
    t.eq(await value.textContent(), "7 区块", "数值未修改");
    t.ok(await value.evaluate(el => el === document.activeElement), "焦点回到原数值");
  },

  "步进：就地打字时方向键只移光标，不加减；焦点在数上时方向键照常加减": async t => {
    const page = await openHarness(t);
    const valSel = ".k-step:nth-of-type(2) .k-step-val"; // 等距步进：1000，步长 512，范围 512..4096
    const caret = () => page.evaluate(() => { const i = document.querySelector(".k-step-in"); return [i.value, i.selectionStart, i.selectionEnd]; });

    await page.click(valSel);
    await page.waitForSelector(".k-step-in");
    await page.evaluate(() => { const i = document.querySelector(".k-step-in"); i.setSelectionRange(4, 4); });
    await page.keyboard.press("ArrowLeft");
    t.eq(await caret(), ["1000", 3, 3], "框里按左方向键，光标应左移一格");
    await page.keyboard.press("ArrowRight");
    t.eq(await caret(), ["1000", 4, 4], "框里按右方向键，光标应右移一格");
    await page.keyboard.press("ArrowUp");
    await page.keyboard.press("ArrowDown");
    t.eq(await page.evaluate(() => [window.K.stpStep.value, !!document.querySelector(".k-step-in"), window.__log.filter(x => x.startsWith("mem:"))]), [1000, true, []],
      "框里按方向键不该加减，也不该退出打字");

    // Esc 退出打字，焦点回到数上：这时方向键是加减（上、右加一档，下、左减一档）
    await page.keyboard.press("Escape");
    t.eq(await page.evaluate(() => document.activeElement === document.querySelector(".k-step:nth-of-type(2) .k-step-val")), true, "Esc 以后焦点应回到数上");
    await page.keyboard.press("ArrowUp");
    t.eq(await page.evaluate(() => window.K.stpStep.value), 1024, "焦点在数上按上方向键应加一档");
    await page.keyboard.press("ArrowLeft");
    t.eq(await page.evaluate(() => window.K.stpStep.value), 512, "焦点在数上按左方向键应减一档");
  },

  "分段选与滑动选中框：两档尺寸、键盘方向键切换、zoom 下选中块精确对齐": async t => {
    const page = await openHarness(t);
    await page.waitForFunction(() => [window.K.segField, window.K.segPill].every(
      seg => seg.el.querySelector(".k-slide-hl").getBoundingClientRect().width > 0,
    ));

    const geo = await page.evaluate(() => {
      const f = window.K.segField.el, p = window.K.segPill.el;
      const fhl = f.querySelector(".k-slide-hl"), phl = p.querySelector(".k-slide-hl");
      return {
        fh: Math.round(f.getBoundingClientRect().height),
        fr: parseFloat(getComputedStyle(f).borderRadius),
        fhlR: parseFloat(getComputedStyle(fhl).borderRadius),
        ph: Math.round(p.getBoundingClientRect().height),
        pr: parseFloat(getComputedStyle(p).borderRadius),
        phlR: parseFloat(getComputedStyle(phl).borderRadius),
      };
    });
    t.eq([geo.fh, geo.fr, geo.fhlR], [40, 10, 6], "表单分段 40 高圆角 10、选中块圆角 6");
    t.eq([geo.ph, geo.pr >= 16, geo.phlR >= 12], [32, true, true], "胶囊分段 32 高且为胶囊");

    // 键盘方向键切换
    await page.focus('.k-seg:not(.k-seg-pill) .k-seg-opt.is-on');
    await page.keyboard.press("ArrowRight");
    t.eq(await page.evaluate(() => window.K.segField.value), "normal", "右方向键切到下一项");

    // zoom=0.8 下滑块与选中按钮精确对齐
    await page.evaluate(() => {
      document.documentElement.style.zoom = "0.8";
      window.K.segField.setValue("hard", { animate: false });
    });
    const align = await page.evaluate(() => {
      const on = window.K.segField.el.querySelector(".k-seg-opt.is-on").getBoundingClientRect();
      const hl = window.K.segField.el.querySelector(".k-slide-hl").getBoundingClientRect();
      return { dl: Math.round(Math.abs(on.left - hl.left)), dw: Math.round(Math.abs(on.width - hl.width)) };
    });
    t.ok(align.dl <= 2 && align.dw <= 2, `zoom 下选中块应精确贴合选项：dl=${align.dl} dw=${align.dw}`);
  },

  "开关：36×20 在字左边、点名字不切换、只认开关本身、空格切换": async t => {
    const page = await openHarness(t);
    const geo = await page.evaluate(() => {
      const sw = window.K.sw.btn.getBoundingClientRect();
      const lbl = window.K.sw.el.querySelector(".k-sw-lbl").getBoundingClientRect();
      return { w: Math.round(sw.width), h: Math.round(sw.height), leftOfLabel: sw.right < lbl.left };
    });
    t.eq(geo, { w: 36, h: 20, leftOfLabel: true }, "开关 36×20 且位于文字左侧");

    // 点旁边的名字不切换
    await page.click(".k-sw-lbl");
    t.eq(await page.evaluate(() => window.K.sw.checked), false, "点名字不得切换开关");

    // 点开关本身切换
    await page.click(".k-sw");
    t.eq(await page.evaluate(() => window.K.sw.checked), true, "点开关本身切换为开");

    // 键盘聚焦在开关上按空格切换
    await page.focus(".k-sw");
    await page.keyboard.press("Space");
    t.eq(await page.evaluate(() => window.K.sw.checked), false, "聚焦按空格切换回关");
  },

  "输入框（普通 / 平时是字 / 搜索 / 多行）与焦点环": async t => {
    const page = await openHarness(t);

    // 失焦校验 + 出错后输入即时复核
    const boxId = await page.evaluate(() => window.K.fldBox.input.id);
    await page.fill(`#${boxId}`, "abc");
    await page.click("#focus-btn");
    t.eq(await page.evaluate(() => [window.K.fldBox.error, window.K.fldBox.el.classList.contains("is-bad")]), ["端口需为 1～65535", true], "失焦标红并就地报错");
    await page.fill(`#${boxId}`, "25565");
    t.eq(await page.evaluate(() => [window.K.fldBox.error, window.K.fldBox.el.classList.contains("is-bad")]), ["", false], "出错后随输入即时复核清错");

    // 鼠标点击文本框不画键盘焦点环（outline: none），保留光晕（box-shadow）
    await page.click(`#${boxId}`);
    const inpFocus = await page.evaluate(() => {
      const inp = window.K.fldBox.input;
      const box = window.K.fldBox.box;
      return { outlineStyle: getComputedStyle(inp).outlineStyle, boxShadow: getComputedStyle(box).boxShadow };
    });
    t.eq(inpFocus.outlineStyle, "none", "鼠标点进文本框不画键盘 outline 环");
    t.ok(inpFocus.boxShadow !== "none", "输入框聚焦保留强调色光晕");

    // 键盘聚焦到按钮：画 outline 键盘焦点环
    await page.focus("#focus-btn");
    await page.keyboard.press("Shift+Tab");
    await page.keyboard.press("Tab");
    const btnFocus = await page.evaluate(() => {
      const cs = getComputedStyle(document.getElementById("focus-btn"));
      return { style: cs.outlineStyle, width: cs.outlineWidth, offset: cs.outlineOffset };
    });
    t.eq([btnFocus.style, btnFocus.offset], ["solid", "2px"], "按钮键盘聚焦用 outline + 2px 外移，不占 box-shadow");

    // 平时是字（inline）：未聚焦底色透明，聚焦后底色过渡为 --field
    const idleBg = await page.evaluate(() => getComputedStyle(window.K.fldInline.box).backgroundColor);
    t.eq(idleBg, "rgba(0, 0, 0, 0)", "inline 框平时底色透明");
    await page.evaluate(() => window.K.fldInline.focus());
    await t.until(() => page.evaluate(() => getComputedStyle(window.K.fldInline.box).backgroundColor !== "rgba(0, 0, 0, 0)"), "inline 框聚焦后显现底色");

    // 搜索框：32 高胶囊、清空图标
    const sIn = await page.evaluate(() => window.K.fldSearch.input.id);
    await page.fill(`#${sIn}`, "motd");
    await t.until(() => page.evaluate(() => window.__log.includes("q:motd")), "搜索防抖回调");
    await page.click(".k-search-clear");
    t.eq(await page.evaluate(() => window.K.fldSearch.value), "", "点清空图标清空搜索框");

    // 多行文本框自动挂细滚动条
    const taThumb = await page.evaluate(() => {
      const w = window.K.fldMulti.el.querySelector(".k-scroll");
      const th = w && w.querySelector(".k-thumb");
      return { hasThumb: !!th, fits: w && w.classList.contains("is-fits") };
    });
    t.eq(taThumb, { hasThumb: true, fits: false }, "多行文本框内容超出时显示自绘细滚动条");

    // 28 见方图标按钮圆角 4
    const icoGeo = await page.evaluate(() => {
      const b = document.getElementById("ico-btn");
      return [Math.round(b.getBoundingClientRect().width), Math.round(b.getBoundingClientRect().height), parseFloat(getComputedStyle(b).borderRadius)];
    });
    t.eq(icoGeo, [28, 28, 4], "28 见方图标按钮圆角统一为 4px");
  },

  "复制：成功换勾、剪贴板写不进去不变勾并弹手动复制框": async t => {
    const page = await openHarness(t);

    // 1. 模拟剪贴板成功
    await page.evaluate(() => {
      Object.defineProperty(navigator, "clipboard", {
        configurable: true,
        value: { writeText: async txt => { window.__copied = txt; } },
      });
    });
    await page.click("#copy-btn");
    await t.until(() => page.evaluate(() => window.__copied === "mc.example.com:25565"), "写入剪贴板");
    t.eq(await page.evaluate(() => window.K.copyBtn.classList.contains("is-copied")), true, "复制成功图标换成勾");
    await t.until(() => page.evaluate(() => !window.K.copyBtn.classList.contains("is-copied")), "1.2 秒后换回复制图标", 2500);

    // 2. 模拟剪贴板失败 + execCommand 失败：不变勾，弹手动复制框且全文选中
    await page.evaluate(() => {
      Object.defineProperty(navigator, "clipboard", {
        configurable: true,
        value: { writeText: async () => { throw new Error("denied"); } },
      });
      document.execCommand = () => false;
    });
    await page.click("#copy-btn");
    await page.waitForSelector(".k-copy-fb");
    const fb = await page.evaluate(() => {
      const ta = document.querySelector(".k-copy-fb");
      return {
        copiedClass: window.K.copyBtn.classList.contains("is-copied"),
        val: ta.value,
        selected: ta.selectionStart === 0 && ta.selectionEnd === ta.value.length,
      };
    });
    t.eq(fb, { copiedClass: false, val: "mc.example.com:25565", selected: true }, "复制失败不变勾、弹手动复制框并选中全文");
    await page.keyboard.press("Escape");
  },
};
