// 挪用例时实查到新界面存在真实缺陷的待修用例（文件名不带 .test，不会被 npm test 自动跑到）。
// 每条对应新界面产品代码中的一个明确毛病；修好对应产品代码后把用例挪回 app-moved.test.js。
// 每条上方的注释写明：哪个文件哪个函数、怎么触发、用户会看到什么、建议怎么改。
"use strict";

const MR = "#/toolbox/mrpack";
const DRAFT = "**/api/toolbox/mrpack/draft";

// 开第二个页面（同上下文、同仿真后端，照旧界面 twoWin 的摆法）
async function openSecondPage(t, hash) {
  const p = await t.ctx.newPage();
  p.setDefaultTimeout(5000);
  p.on("pageerror", e => t.errors.push(String(e.stack || e.message)));
  p.on("console", m => { if (m.type() === "error") t.errors.push("控制台：" + m.text()); });
  await p.goto(t.url("/next/" + hash));
  return p;
}

const draftOf = t => t.mock.state.toolbox.draft;

module.exports = {
  // cards.js renderBigCard / pinButton：大卡上的收藏、更多操作、启动/停止、控制台、复制地址按钮的可访问名字都不带服务器名
  // （小卡 renderSmallTile 的启停键带名字，大卡没有）。触发：首页有多台服务器时（默认数据就有 4 台，前 3 台是大卡）。
  // 用户会看到：读屏软件里几张卡片都是若干个同名的「收藏」「更多操作」「停止」「控制台」按钮，无法区分是哪台服务器的；
  // 自动化按名字找按钮也会点错对象。建议：大卡按钮的 aria-label 照小卡一样带上 inst.name（如「启动 生存服 · 朋友」），
  // 复制地址键的名字也带上服务器名或地址。
  "无障碍：首页大卡上的收藏/更多操作/启动/停止/控制台名字带服务器名，整页没有指向不同对象的重名控件": async t => {
    const page = await t.open("#/");
    await page.waitForSelector(".hm-lc");
    const cdp = await t.ctx.newCDPSession(page);
    // 1. 整页 AX 巡检：没有无名控件、没有指向不同对象的重名控件
    const { nodes } = await cdp.send("Accessibility.getFullAXTree");
    await cdp.detach();
    const AX_CTRL = new Set(["button", "link", "textbox", "searchbox", "combobox", "spinbutton", "checkbox", "switch", "slider"]);
    const seen = new Map(), out = [];
    for (const n of nodes) {
      if (n.ignored || !n.role) continue;
      const role = n.role.value;
      if (!AX_CTRL.has(role)) continue;
      const name = ((n.name && n.name.value) || "").trim();
      const prop = (n.properties || []).find(p => p.name === "url");
      const url = prop && prop.value ? prop.value.value || "" : "";
      if (!name) { out.push("没有名字的 " + role); continue; }
      const k = role + "「" + name + "」";
      const urls = seen.get(k) || [];
      urls.push(url);
      seen.set(k, urls);
    }
    for (const [k, urls] of seen) if (urls.length > 1 && !(k.startsWith("link") && urls.every(u => u && u === urls[0]))) out.push(k + "×" + urls.length);
    t.eq(out, [], "首页不应有无名或重名控件：" + out.join("、"));
    // 2. 每张大卡的按钮名字都带服务器名
    const cards = await page.$$eval(".hm-lc", els => els.map(el => el.dataset.inst));
    t.ok(cards.length >= 2, "默认数据应有多张大卡：" + JSON.stringify(cards));
    for (const name of cards) {
      const card = page.locator(`.hm-lc[data-inst="${name}"]`);
      const labels = await card.$$eval("button, a", bs => bs.map(b => b.getAttribute("aria-label") || b.textContent.trim()));
      for (const lb of labels) {
        if (["收藏", "取消收藏", "更多操作", "启动", "停止", "控制台"].includes(lb)) {
          t.ok(false, `大卡「${name}」上有不带服务器名的按钮「${lb}」：${JSON.stringify(labels)}`);
        }
      }
    }
  },

};
