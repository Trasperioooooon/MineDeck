// AI 助手抽屉的窄屏排法（styles/pages/assistant.css 末尾「窄屏」一段）：铺满整屏，对话、底部确认框、历史列表、门页都排得下，
// 键盘弹出时输入框和确认框的键还在屏幕里。手机上能用助手的有两种：开了「局域网可用 AI 助手」的局域网设备，和 Linux 版的远程管理员。
"use strict";
const { PHONES, SMALL, TABLET, openNarrow, audit } = require("./narrow");
const AI_ON = { preset: "claude", protocol: "anthropic", baseUrl: "https://api.anthropic.com", model: "claude-sonnet-4-5", key: "sk-ant-test-key" };
const ADMIN = { platform: "linux", headless: true };

async function openDrawer(t, o = {}) {
  const page = await openNarrow(t, "#/", { state: { ...ADMIN, ai: AI_ON }, ...o });
  await t.until(() => page.isVisible('[data-dock="ai"]'), "胶囊里有 AI 助手");
  await page.tap('[data-dock="ai"]');
  await t.until(() => page.isVisible(".as-dw"), "助手打开");
  await page.waitForTimeout(350);
  return page;
}
const clean = async (t, page, what) => t.eq(await audit(page, { root: ".as-dw" }), [], `${what}（${page.viewportSize().width} 宽）`);

module.exports = {
  "窄屏·AI 助手：铺满整屏、连胶囊一起盖住，× 关得掉；几种宽度都排得下": async t => {
    for (const viewport of [...PHONES, SMALL, TABLET]) {
      const page = await openDrawer(t, { viewport });
      const b = await page.$eval(".as-dw", el => { const r = el.getBoundingClientRect(); return [r.left, r.top, r.right, r.bottom].map(Math.round); });
      t.eq(b, [0, 0, viewport.width, viewport.height], "铺满整屏");
      await clean(t, page, "刚打开");
      await page.tap('.as-hd button[aria-label="关闭 AI 助手"]');
      await t.until(() => page.isHidden(".as-dw"), "点 × 关掉");
      t.ok(await page.isVisible("#dock"), "胶囊回来");
    }
  },

  "窄屏·AI 助手：问一句，带表格和代码块的回答不撑破；改设置的确认框顶替输入框、看得全、点得到": async t => {
    const page = await openDrawer(t);
    await page.fill(".as-ta", "端口连不上怎么办");
    await page.tap(".as-snd");
    await t.until(() => page.isVisible(".as-md table"), "回答里有表格");
    await t.until(() => page.isVisible(".as-snd:not(.is-stop)"), "回答完了", 8000);
    await clean(t, page, "带表格和代码的回答");
    await page.fill(".as-ta", "把人数改成 10");
    await page.tap(".as-snd");
    const dock = page.locator('.as-dock:not([hidden]) .as-dk:has-text("修改 server.properties")');
    await t.until(() => dock.isVisible(), "底部确认框顶替输入框", 8000);
    t.ok(await page.isHidden(".as-ft"), "确认框顶替时输入区隐藏");
    await clean(t, page, "底部确认框");
    await dock.getByText("确认执行", { exact: true }).tap();
    await t.until(async () => (await page.locator(".as-oc.confirmed").count()) >= 1, "确认以后执行", 8000);
    await t.until(() => page.isVisible(".as-ta"), "处理完输入框回来", 8000);
    await clean(t, page, "处理完确认框以后");
  },

  "窄屏·AI 助手：引导卡点「前往」就收起抽屉，看得到要去的那一页": async t => {
    const page = await openDrawer(t);
    const push = async tool => {
      const s = t.mock.state.asst.sessions[0];
      const session = { ...(await (await fetch(t.url(`/api/assistant/sessions/${s.id}`), { headers: { "X-Token": "mock" } })).json()).data,
        waiting: true, items: [{ id: "i1", kind: "assistant", tools: [tool] }] };
      s.items = session.items;
      s.waiting = true;
      for (const stream of s.subs) stream.write(`data: ${JSON.stringify({ type: "session", session })}\n\n`);
    };
    await t.until(() => t.mock.state.asst.sessions[0]?.subs.size > 0, "会话事件流就绪");
    await push({ id: "g", name: "ui_guide", op: "ui.guide", status: "pending", level: "R",
      proposal: { id: "gd_1", kind: "guide", guide: { target: "new", label: "新建服务器", instruction: "请选好核心和版本。" } } });
    const card = page.locator('[data-pid="gd_1"]');
    await t.until(() => card.isVisible(), "引导卡");
    await clean(t, page, "引导卡");
    await card.getByText("前往", { exact: true }).tap();
    await t.until(() => page.isHidden(".as-dw"), "抽屉收起来");
    await t.until(async () => new URL(page.url()).hash === "#/new" && await page.isVisible(".s3-play"), "到了新建服务器");
    await page.waitForTimeout(300);
    t.ok(await page.isHidden(".as-dw"), "没有自己又打开");
  },

  "窄屏·AI 助手：外部 AI 的长改动清单进底部确认框、历史对话列表和改名、没配 AI 的门页": async t => {
    let page = await openDrawer(t, { local: true, state: { ai: AI_ON } }); // 外部 AI 的待确认只有本机看得到，窄屏里是把浏览器窗口拖窄了
    const changes = Array.from({ length: 60 }, (_, i) => ({ what: `安装 Some Fairly Long Mod Name Number ${i} 1.2.${i}`, before: "未安装", after: `mods/some-long-mod-${i}-1.2.${i}.jar（许可证 MIT）` }));
    await t.state({ mcp: { propose: { actor: "Claude Code", op: "modcart.install", title: "安装待装清单里的模组或插件", level: "W", args: { inst: "生存服 · 朋友" },
      plan: { summary: "把待装清单里的 60 项装进「生存服 · 朋友」", changes } } } });
    const dock = page.locator(".as-dock:not([hidden]) .as-dk");
    await t.until(() => dock.isVisible(), "外部 AI 的提案进底部确认框");
    await page.waitForTimeout(300);
    await clean(t, page, "外部 AI 的底部确认框");
    const okBox = await dock.getByText("确认执行", { exact: true }).boundingBox(), dockBox = await page.locator(".as-dock").boundingBox();
    t.ok(okBox.y + okBox.height <= dockBox.y + dockBox.height, "确认键不用往下翻就看得到：" + JSON.stringify([okBox, dockBox]));
    await dock.getByText("确认执行", { exact: true }).tap();
    await t.until(() => page.isHidden(".as-dock"), "确认以后这一条收掉");

    await page.tap('.as-hd button[aria-label="会话记录"]');
    await page.waitForSelector(".as-sr");
    await page.waitForTimeout(250);
    await clean(t, page, "历史对话");
    await page.tap(".as-sr .as-sr-more");
    await page.waitForSelector("#menus .k-menu");
    await page.waitForTimeout(250);
    t.eq(await audit(page, { root: ".k-menu", minTap: 40 }), [], "会话的菜单");

    page = await openDrawer(t, { state: { ...ADMIN, ai: { reset: true } } });
    await page.waitForSelector(".as-gt");
    await clean(t, page, "没配 AI 的门页");
    await page.tap('.as-gt button:has-text("连接服务商")');
    await t.until(() => page.isVisible(".aic-dlg"), "点「连接服务商」直接打开连接弹窗，不跳设置页");
    await page.keyboard.press("Escape");
    await t.until(() => page.isHidden(".aic-dlg"), "Esc 关掉连接弹窗");
  },

  "窄屏·AI 助手：键盘弹出时输入框和发送键还在屏幕里": async t => {
    const page = await openDrawer(t);
    await page.tap(".as-ta");
    await page.setViewportSize({ width: 375, height: 480 });
    await t.until(() => page.evaluate(() => document.documentElement.hasAttribute("data-kb")), "键盘开着");
    const b = await page.$eval(".as-snd", el => { const r = el.getBoundingClientRect(); return [r.top, r.bottom, r.right]; });
    t.ok(b[0] >= 0 && b[1] <= 480 && b[2] <= 375, "发送键在屏幕里：" + b);
    t.ok(parseFloat(await page.$eval(".as-ta", el => getComputedStyle(el).fontSize)) >= 16, "输入框的字不小于 16");
  },

  "窄屏·AI 助手：抽屉收着时有外部 AI 操作待确认，胶囊下面看得见的字只写「AI 助手」，数量留在 aria-label 和小方点上": async t => {
    const page = await openNarrow(t, "#/", { local: true, state: { ai: AI_ON } });
    await t.until(() => page.isVisible('[data-dock="ai"]'), "胶囊里有 AI 助手");
    await page.waitForTimeout(250); // 等 MCP 事件流首次连接（mcpReady）
    await t.state({ mcp: { propose: { actor: "Claude Desktop", op: "instance.props.set", title: "修改 server.properties", level: "W",
      args: { inst: "生存服 · 朋友", pairs: [{ key: "pvp", value: "false" }] },
      plan: { summary: "把 PvP 关闭", changes: [{ what: "pvp", before: "true", after: "false" }] } } } });
    await t.until(() => page.isVisible(".as-dock-dot:not([hidden])"), "胶囊上应亮小方点");
    // 窄屏里 .dock-tip 就是图标下面看得见的字：不能变成「AI 助手（外部 AI 有 1 个操作待确认）」去跟旁边几颗叠在一起
    const tipText = await page.$eval('[data-dock="ai"] .dock-tip', el => el.textContent);
    t.eq(tipText, "AI 助手", "看得见的字窄屏只写「AI 助手」");
    const aria = await page.$eval('[data-dock="ai"]', el => el.getAttribute("aria-label"));
    t.ok(aria.includes("1 个操作待确认"), "待确认的数量留在 aria-label 里：" + aria);
    // 宽屏同样的状态，悬停提示照旧写全称（把视口放大到宽屏再看）
    await page.setViewportSize({ width: 1280, height: 800 });
    await page.waitForTimeout(150);
    await t.state({ mcp: { propose: { actor: "Claude Desktop", op: "instance.props.set", title: "再改一处", level: "W",
      args: { inst: "生存服 · 朋友", pairs: [{ key: "pvp", value: "true" }] },
      plan: { summary: "把 PvP 打开", changes: [{ what: "pvp", before: "false", after: "true" }] } } } });
    await page.waitForTimeout(150);
    const wideTip = await page.$eval('[data-dock="ai"] .dock-tip', el => el.textContent);
    t.ok(wideTip.includes("个操作待确认"), "宽屏悬停提示照旧写全称：" + wideTip);
  },
};
