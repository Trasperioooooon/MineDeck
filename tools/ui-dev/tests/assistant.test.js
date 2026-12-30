// 新界面 AI 助手右侧悬浮抽屉测试（第二稿：确认框顶替输入框、步骤合并、用量圆环、选模型/服务器/思考深度）。
// 行为逻辑（会话流、提案、附件、改名、断线重连、迟到的结果）沿用第一稿，断言的意思不变，只换成新界面的操作。
"use strict";
const zlib = require("node:zlib");

const AI_ON = {
  preset: "claude",
  protocol: "anthropic",
  baseUrl: "https://api.anthropic.com",
  model: "claude-sonnet-4-5",
  key: "sk-ant-test-key",
};

// 生成标准 1×1 PNG（67 字节，带有效 IHDR/IDAT/IEND）
const PNG_1X1 = Buffer.from(
  "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==",
  "base64"
);

async function openDrawer(t) {
  const page = t.page;
  await page.waitForSelector("#assistant-root", { state: "attached" });
  await page.click('[data-dock="ai"]');
  await t.until(() => page.locator(".as-dw:not([hidden])").isVisible(), "AI 助手抽屉应打开");
}

async function closeDrawer(t, page) {
  await page.click('.as-hd button[aria-label="关闭 AI 助手"]');
  await t.until(() => page.locator(".as-dw").isHidden(), "抽屉应先收起");
}

// 两家服务商：DeepSeek（OpenAI 协议）正在使用 + 通义千问（OpenAI 协议）候选
const TWO_PROVIDERS = {
  profiles: [
    { id: "main", preset: "deepseek", protocol: "openai", baseUrl: "https://api.deepseek.com", model: "deepseek-flash", key: "sk-ds" },
    { id: "p2", preset: "qwen", protocol: "openai", baseUrl: "https://dashscope.aliyuncs.com/compatible-mode/v1", model: "qwen-plus", key: "sk-qw" },
  ],
  active: "main",
};

const MCP_PROPOSE = {
  actor: "Claude Desktop", op: "instance.props.set", title: "修改 server.properties", level: "W",
  args: { inst: "生存服 · 朋友", pairs: [{ key: "pvp", value: "false" }] },
  plan: { summary: "把 PvP 关闭", changes: [{ what: "pvp", before: "true", after: "false" }] },
};

// 只给新界面推送测试会话，沿用抽屉实际订阅的事件流。
// 同时把 items / waiting 写进仿真后端的会话状态：guide、fileread 这些接口按后端状态找工具，
// 只推事件流不改状态的话，点卡片上的键会找不到那条工具。
async function pushSession(t, patch) {
  await t.until(() => t.mock.state.asst.sessions[0]?.subs.size > 0, "会话事件流应就绪");
  const s = t.mock.state.asst.sessions[0];
  const r = await fetch(t.url(`/api/assistant/sessions/${s.id}`), { headers: { "X-Token": "mock" } });
  const session = { ...(await r.json()).data, ...patch };
  if (patch.items) {
    s.items = session.items;
    s.next = Math.max(s.next || 0, 1000); // 让开推来的编号，后面真回复生成的编号不撞
  }
  if ("waiting" in patch) s.waiting = !!patch.waiting;
  if ("busy" in patch) s.busy = !!patch.busy;
  for (const stream of s.subs) stream.write(`data: ${JSON.stringify({ type: "session", session })}\n\n`);
  return s.id;
}

const runningTool = () => ({
  id: "call_running", name: "instance_props_set", level: "W", title: "修改设置", status: "running",
  proposal: { id: "p_running", op: "instance.props.set", title: "修改设置", level: "W", args: {} },
});

// 等底部确认框出现（确认框顶替输入框）
async function waitDock(t, page, text = "") {
  const dock = page.locator(".as-dock:not([hidden]) .as-dk").first();
  await t.until(async () => (await dock.count()) > 0 && (!text || ((await dock.textContent()) || "").includes(text)),
    `底部确认框应出现${text ? `（${text}）` : ""}`);
  return dock;
}

// 等确认框收起、输入框连同草稿一起回来
async function waitComposer(t, page) {
  await t.until(() => page.locator(".as-dock").isHidden(), "确认框应收起");
  await t.until(() => page.locator(".as-ta").isVisible(), "输入框应回来");
}

module.exports = {
  "定时命令提案不截断命令与执行时间，必须额外确认": async t => {
    await t.state({ ai: AI_ON });
    const page = await t.open("#/");
    await openDrawer(t);
    const posted = [];
    await page.route("**/api/ops/proposals/p_timer/confirm", route => {
      posted.push(route.request().postDataJSON());
      return route.fulfill({ json: { ok: true, data: "ok" } });
    });
    const command = "say  " + "内容".repeat(500) + "<b>结束</b>_TAIL_FULL";
    const summary = "执行命令：\nsay   保留连续空格\n第二行";
    const after = `09:05 命令：${command}；每隔 45 分钟 命令：say 提示`;
    await pushSession(t, { waiting: true, items: [{ id: "i1", kind: "assistant", tools: [{
      id: "timer", name: "instance_policies_set", status: "pending", level: "D",
      proposal: { id: "p_timer", op: "instance.policies.set", level: "D", title: "修改崩溃重启与定时任务",
        args: { addSchedules: [{ type: "command", at: "9:05", args: command }] },
        plan: { summary, changes: [{ what: "定时任务", after }], warning: "请核对命令全文与执行时间。" } },
    }] }] });
    // 等确认的提案进底部确认框，整块顶替输入框
    const dock = await waitDock(t, page, "修改崩溃重启与定时任务");
    t.ok(await page.locator(".as-ft").isHidden(), "确认框顶替输入框时输入区应隐藏");
    // 摘要保留空白和换行（pre-wrap）
    const sumEl = dock.locator(".as-dk-sum");
    t.eq(await sumEl.evaluate(el => getComputedStyle(el).whiteSpace), "pre-wrap", "摘要应保留空白与换行");
    t.eq(await sumEl.innerText(), summary, "摘要里的连续空格和换行不能折叠");
    // 命令与执行时间按原文完整显示：换行、不截断、不用省略号
    const ins = dock.locator(".as-dk-cl ins");
    t.eq(await ins.textContent(), after, "命令与时间按原文完整显示");
    t.eq(await ins.innerText(), after, "命令中的连续空格不能合并");
    // 参数的完整内容在标题右边的小图标键里，不截到 600 字，内容长了在弹窗里滚
    await dock.locator(".as-dk-args-btn").click();
    await t.until(() => page.locator('#dialogs .k-dlg:has-text("具体参数")').isVisible(), "点图标键应打开具体参数弹窗");
    const kvTxt = (await page.locator("#dialogs .as-kv").textContent()) || "";
    t.ok(kvTxt.includes("addSchedules") && kvTxt.includes("_TAIL_FULL") && !kvTxt.includes("…（共"), "参数弹窗应显示完整内容、不截断");
    const kvScroll = await page.locator("#dialogs .as-kv").evaluate(el => ({ sh: el.scrollHeight, ch: el.clientHeight }));
    const closeBox = await page.locator('#dialogs button:has-text("关闭")').boundingBox();
    t.ok(kvScroll.sh >= kvScroll.ch && closeBox && closeBox.y + closeBox.height <= 800, "长参数在弹窗内滚动且关闭键可见");
    await page.click('#dialogs button:has-text("关闭")');
    await t.until(() => page.locator("#dialogs .k-dlg").isHidden(), "参数弹窗应关闭");
    // 对话里的读取行 renderKv 照旧截到 600 字
    const readTrunc = await page.evaluate(async longStr => {
      const { renderKv } = await import("./js/shell/assistant/render.js");
      return renderKv({ text: longStr }).textContent;
    }, "字".repeat(700));
    t.ok(readTrunc.includes("…（共 700 字）"), "默认 renderKv（读取行）仍应截到 600 字");
    const ok = dock.getByText("确认执行", { exact: true });
    t.eq(await ok.getAttribute("aria-disabled"), "true", "未复核不能提交");
    await ok.click({ force: true });
    t.eq(posted.length, 0, "未确认不得发送");
    await dock.locator(".k-sw").click();
    await ok.click();
    await t.until(() => posted.length === 1, "确认后才可执行");
    t.eq(posted[0], { ack: true, consent: false }, "危险确认不是条款同意");
  },

  "仅建议模式在抽屉中说明限制，不锁定对话": async t => {
    await t.state({ ai: AI_ON });
    const page = await t.open("#/");
    await openDrawer(t);
    await pushSession(t, { adviceOnly: true });
    const line = page.locator(".as-stl .as-sl").filter({ hasText: "当前模型只能提供建议" });
    await t.until(() => line.isVisible(), "抽屉应显示建议模式");
    t.ok((await line.innerText()).includes("设置 → AI"), "提示应说明如何更换模型");
    await page.fill(".as-ta", "如何建服？");
    t.eq(await page.locator(".as-snd").getAttribute("aria-disabled"), null, "仍可发送普通消息");
    await pushSession(t, { adviceOnly: false });
    await t.until(() => line.isHidden(), "切回普通会话时清除提示");
  },

  "手动引导卡只跳白名单页面，已完成与跳过都走仿真后端的 guide 接口，不触发提案确认": async t => {
    await t.state({ ai: AI_ON });
    const page = await t.open("#/");
    await openDrawer(t);
    const confirms = [];
    page.on("request", req => {
      if (/\/api\/ops\/proposals\/.*\/confirm/.test(req.url())) confirms.push(req.url());
    });
    const inst = "生存服 · 朋友";
    const show = (target, name, status = "pending") => pushSession(t, {
      waiting: status === "pending",
      items: [{ id: "i1", kind: "assistant", tools: [{
        id: "g", name: "ui_guide", op: "ui.guide", status, level: "R",
        proposal: { id: "gd_1", kind: "guide", guide: { target, inst: name, label: "手动设置",
          instruction: "核对 <b>设置</b>。", path: "https://example.invalid" } },
      }] }],
    });
    const toolInMock = () => {
      const s = t.mock.state.asst.sessions[0];
      const it = s.items.find(x => (x.tools || []).some(t2 => t2.proposal && t2.proposal.id === "gd_1"));
      return it && it.tools.find(t2 => t2.proposal && t2.proposal.id === "gd_1");
    };
    await show("instance.console", inst);
    const card = page.locator('[data-pid="gd_1"]');
    const link = card.locator('a:has-text("前往")');
    await t.until(() => link.isVisible(), "应显示引导卡");
    t.ok((await card.innerText()).includes("<b>设置</b>"), "说明只能按文字显示");
    t.eq(await card.locator(".k-sw").count(), 0, "不能用引导卡确认提案或条款");
    await link.click();
    await t.until(() => decodeURIComponent(new URL(page.url()).hash) === `#/inst/${inst}/console`, "应进入指定服务器的控制台");
    t.eq(toolInMock().status, "pending", "前往不等于完成");
    // 引导卡留在对话里（跳 inst 页不收抽屉），直接点「已完成」
    await card.getByText("已完成", { exact: true }).click();
    await t.until(async () => (await card.innerText()).includes("尚未核实"), "完成只是自述");
    t.eq(toolInMock().status, "done", "已完成应走 guide 接口记下 done");
    t.eq(toolInMock().proposal.outcome, "done", "结果只记卡片编号和 done");
    for (const [target, href] of [["settings.tunnels", "#/settings/tunnels"], ["new", "#/new"], ["import.modpack", "#/import/modpack"]]) {
      await show(target);
      await t.until(async () => (await link.getAttribute("href")) === href, `应拼出内部地址 ${href}`);
    }
    for (const [target, name] of [["https://example.invalid", ""], ["instance.files", "../new"], ["settings.unknown", ""]]) {
      await show(target, name);
      await t.until(() => link.isHidden(), "非白名单目标不应有可点击的地址");
    }
    await card.getByText("跳过", { exact: true }).click();
    await t.until(async () => (await card.innerText()).includes("已跳过"), "不可用的目标也能跳过");
    t.eq(toolInMock().status, "skipped", "跳过应走 guide 接口记下 skip");
    t.eq(confirms, [], "不能走提案确认接口");
  },

  "抽屉开关、非模态穿透、跨路由常驻与左边缘拖宽记忆": async t => {
    await t.state({ ai: AI_ON });
    const page = await t.open("#/");
    await t.until(() => page.locator('[data-dock="ai"]').isVisible(), "底部胶囊 AI 按钮应出现");

    // 初始隐藏
    t.ok(await page.locator(".as-dw").isHidden(), "初始抽屉应隐藏");

    // 点胶囊打开抽屉
    await openDrawer(t);
    await t.until(() => page.locator(".as-ta").isVisible(), "应进入对话视图并显示输入框");
    t.eq(await page.locator('[data-dock="ai"]').getAttribute("aria-expanded"), "true", "打开后 AI 胶囊应标 aria-expanded=true");

    // 非模态：打开抽屉时仍可直接点底部胶囊切到别处，且抽屉保持开启（跨路由常驻）
    await page.click('[data-dock="home"]');
    t.ok(await page.locator(".as-dw:not([hidden])").isVisible(), "点击底部主页胶囊不应关闭抽屉");
    await page.evaluate(() => { location.hash = "#/settings/ai"; });
    await page.waitForTimeout(80);
    t.ok(await page.locator(".as-dw:not([hidden])").isVisible(), "切换路由后抽屉仍应常驻开启");

    // 左边缘键盘调宽 + 指针拖宽并写入 localStorage["amh_as_w"]
    const rz = page.locator(".as-rz");
    await rz.focus();
    await page.keyboard.press("ArrowLeft");
    await page.keyboard.press("ArrowLeft");
    const wKey = await page.evaluate(() => parseInt(localStorage.getItem("amh_as_w") || "0", 10));
    t.eq(wKey, 488, "按两次 ArrowLeft 宽度应从 440 增到 488");

    const box = await rz.boundingBox();
    t.ok(box && box.width > 0, "左边缘拖宽手柄应可命中");
    await page.mouse.move(box.x + box.width / 2, box.y + box.height / 2);
    await page.mouse.down();
    await page.mouse.move(box.x - 400, box.y + box.height / 2, { steps: 5 });
    await page.mouse.up();
    const wMax = await page.evaluate(() => parseInt(localStorage.getItem("amh_as_w") || "0", 10));
    t.eq(wMax, 720, "大幅往左拖宽应钳位在最大 720");

    // Esc 关闭
    await page.keyboard.press("Escape");
    await t.until(() => page.locator(".as-dw").isHidden(), "按 Esc 应关闭抽屉");
    t.eq(await page.locator('[data-dock="ai"]').getAttribute("aria-expanded"), "false", "关闭后 aria-expanded 应为 false");

    // 再次打开并用右上角 × 关闭，且记住宽度
    await openDrawer(t);
    const wMem = await page.locator(".as-dw").evaluate(el => parseInt(getComputedStyle(el).width, 10));
    t.eq(wMem, 720, "重新打开抽屉应沿用记下的宽度");
    await page.click('.as-hd button[aria-label="关闭 AI 助手"]');
    await t.until(() => page.locator(".as-dw").isHidden(), "点关闭键应关闭抽屉");
  },

  "未配置 AI 与局域网关闭门页": async t => {
    // 1. 本机但未配置 AI：门页给「连接服务商」，直接打开连接弹窗，不跳设置页
    await t.state({ ai: { reset: true } });
    let page = await t.open("#/");
    await openDrawer(t);
    await t.until(async () => (await page.locator(".as-g1").textContent() || "").includes("还没有配置 AI"), "未配置时应显示配置门页");
    const connectBtn = page.locator('.as-gt button:has-text("连接服务商")');
    t.ok(await connectBtn.isVisible(), "本机应提供「连接服务商」按钮");
    await connectBtn.click();
    await t.until(() => page.locator(".aic-dlg").isVisible(), "点「连接服务商」应直接打开连接弹窗");
    t.ok(await page.evaluate(() => location.hash !== "#/settings/ai"), "不应跳到设置页");
    await page.keyboard.press("Escape");
    await t.until(() => page.locator(".aic-dlg").isHidden(), "Esc 应关掉连接弹窗");

    // 2. 局域网访问且关闭局域网助手
    await t.state({ local: false, ai: { ...AI_ON, local: false }, asst: { lan: false } });
    page = await t.open("#/");
    await openDrawer(t);
    await t.until(async () => (await page.locator(".as-g1").textContent() || "").includes("局域网 AI 助手未开启"), "局域网禁用时应显示锁定门页");
    t.eq(await page.locator(".as-ta").count(), 0, "门页不应渲染对话输入框");

    // 3. 局域网访问、AI 没配且局域网助手也关着：先说主机没配，不说开关关着
    await t.state({ local: false, ai: { reset: true, local: false }, asst: { lan: false } });
    page = await t.open("#/");
    await openDrawer(t);
    await t.until(async () => (await page.locator(".as-g1").textContent() || "").includes("主机尚未配置 AI 服务商"), "AI 没配且局域网助手关着时应先说主机没配");
    t.ok(!((await page.locator(".as-gt").textContent()) || "").includes("局域网 AI 助手未开启"), "AI 没配时不应先说局域网助手没开");
  },

  "顶栏没有可用的键时不露出「null」：未配置 AI 的门页、有历史但用不了时的历史列表": async t => {
    const headText = page => page.locator(".as-hd").textContent().then(s => s || "");

    // 1. 未配置 AI、也没有历史会话：门页顶栏只有标题和关闭键
    await t.state({ ai: { reset: true }, asst: { reset: true } });
    let page = await t.open("#/");
    await openDrawer(t);
    await t.until(async () => (await page.locator(".as-g1").textContent() || "").includes("还没有配置 AI"), "应显示未配置门页");
    t.ok(!(await headText(page)).includes("null"), "门页顶栏不应出现「null」字样：" + await headText(page));

    // 2. 先配好 AI 开一个会话，再停用 AI：门页有会话记录键，进历史列表时没有「新对话」键
    await t.state({ ai: AI_ON, asst: { reset: true } });
    const r = await fetch(t.url("/api/assistant/sessions"), {
      method: "POST", headers: { "Content-Type": "application/json", "X-Token": "mock" }, body: "{}",
    });
    t.eq(r.status, 200, "仿真后端应能新建会话");
    await t.state({ ai: { reset: true } });
    page = await t.open("#/");
    await openDrawer(t);
    await t.until(() => page.locator('.as-hd [aria-label="会话记录"]').isVisible(), "停用 AI 以后门页顶栏仍应有会话记录键");
    t.ok(!(await headText(page)).includes("null"), "门页顶栏不应出现「null」字样：" + await headText(page));
    await page.click('.as-hd [aria-label="会话记录"]');
    await t.until(async () => (await headText(page)).includes("历史对话"), "应进入历史列表");
    t.eq(await page.locator('.as-hd button:has-text("新对话")').count(), 0, "用不了助手时历史列表不应有「新对话」键");
    t.ok(!(await headText(page)).includes("null"), "历史列表顶栏不应出现「null」字样：" + await headText(page));
  },

  "会话新建、切换、就地改名（顶栏与列表菜单）、删除与清空全部": async t => {
    await t.state({ ai: AI_ON });
    const page = await t.open("#/");
    await openDrawer(t);
    await t.until(() => page.locator(".as-ta").isVisible(), "应自动建好首条会话");

    // 1. 顶栏点击标题就地改名
    await page.click(".as-hd .as-tt.is-ed");
    const hdInp = page.locator(".as-hd .as-tt input");
    await t.until(() => hdInp.isVisible(), "点击顶栏标题应出现输入框");
    await hdInp.fill("排错会话 A");
    await hdInp.press("Enter");
    await t.until(async () => (await page.locator(".as-hd .as-tn").textContent() || "").trim() === "排错会话 A", "顶栏标题应更新为新名字");

    // 2. 点右上角 + 新建关联服务器会话；服务器显示在输入框下面的服务器芯片里（标题下不再写）
    await page.click('.as-hd button[aria-label="新会话"]');
    await t.until(() => page.locator('#menus .k-menu .k-menu-it:has-text("生存服 · 朋友")').isVisible(), "新建菜单应列出服务器");
    await page.click('#menus .k-menu .k-menu-it:has-text("生存服 · 朋友")');
    await t.until(async () => ((await page.locator(".as-ch-srv .as-ch-n").textContent()) || "").includes("生存服 · 朋友"), "新会话的服务器芯片应显示关联服务器");

    // 3. 切到会话记录，通过 ··· → 改名
    await page.click('.as-hd button[aria-label="会话记录"]');
    await t.until(async () => (await page.locator(".as-sr").count()) === 2, "历史列表应有 2 条会话");
    await page.locator(".as-sr").first().locator(".as-sr-more").click();
    await t.until(() => page.locator('#menus .k-menu .k-menu-it:has-text("改名")').isVisible(), "菜单应出现改名项");
    await page.click('#menus .k-menu .k-menu-it:has-text("改名")');
    const rowInp = page.locator(".as-sr.is-editing input");
    await t.until(() => rowInp.isVisible(), "列表行应进入就地编辑");
    await rowInp.fill("生存服排查 B");
    await rowInp.press("Enter");
    await t.until(async () => (await page.locator(".as-sr .as-srt").first().textContent() || "").trim() === "生存服排查 B", "列表改名应生效");

    // 4. 切换回第一条会话
    await page.locator('.as-sr:has-text("排错会话 A")').click();
    await t.until(async () => (await page.locator(".as-hd .as-tn").textContent() || "").trim() === "排错会话 A", "应切回排错会话 A");

    // 5. 回到列表做行内删除确认，再点清空全部
    await page.click('.as-hd button[aria-label="会话记录"]');
    await t.until(async () => (await page.locator(".as-sr").count()) === 2, "应显示 2 条会话");
    await page.locator('.as-sr:has-text("生存服排查 B") .as-sr-more').click();
    await page.click('#menus .k-menu .k-menu-it:has-text("删除会话")');
    await t.until(() => page.locator('.as-sr-del button:has-text("删除")').isVisible(), "应展开行内删除确认");
    await page.click('.as-sr-del button:has-text("删除")');
    await t.until(async () => (await page.locator(".as-sr").count()) === 1, "删掉一条后应剩 1 条");

    await page.click('.as-lf button:has-text("清空全部")');
    await t.until(() => page.locator('#dialogs .k-dlg button:has-text("清空全部")').isVisible(), "清空全部应弹确认框");
    await page.click('#dialogs .k-dlg button:has-text("清空全部")');
    await t.until(async () => (await page.locator(".as-g1").textContent() || "").includes("还没有历史对话"), "清空后应显示空历史状态");
  },

  "流式 Markdown、防 XSS、代码复制，以及写/危险/同意条款提案在底部确认框里确认与拒绝": async t => {
    await t.state({ ai: AI_ON });
    const page = await t.open("#/");
    await openDrawer(t);
    await t.until(() => page.locator(".as-ta").isVisible(), "输入框应就绪");

    // 1. 普通消息触发 Markdown 渲染（ASST_MD 含表格、代码块、XSS 探针）
    await page.fill(".as-ta", "端口连不上怎么办");
    await page.keyboard.press("Enter");
    await t.until(() => page.locator(".as-md table").isVisible(), "应渲染 Markdown 表格");
    await t.until(() => page.locator(".as-md .md-copy").isVisible(), "代码块应带复制按钮");
    await t.until(() => page.locator(".as-snd:not(.is-stop)").isVisible(), "首轮回复应完成");
    t.eq(await page.evaluate(() => window.__xss || 0), 0, "Markdown 里的原始 HTML 绝不可执行脚本");
    await page.click(".as-md .md-copy");
    await t.until(async () => (await page.locator(".as-md .md-copy").getAttribute("aria-label")) !== "", "点复制不应报错");

    // 2. 写操作提案（人数）：确认框顶替输入框；拒绝并填理由
    await page.fill(".as-ta", "把人数改成 10");
    await page.keyboard.press("Enter");
    const dockW = await waitDock(t, page, "修改 server.properties");
    t.ok(await page.locator(".as-ft").isHidden(), "等确认时确认框应顶替输入框");
    await dockW.getByText("拒绝", { exact: true }).click();
    await dockW.locator(".as-rs input").fill("先不改人数");
    await dockW.getByText("确认拒绝", { exact: true }).click();
    await t.until(async () => ((await page.locator(".as-oc.rejected").last().textContent()) || "").includes("先不改人数"), "拒绝理由应回显在对话的结局行里");
    await waitComposer(t, page);
    await t.until(() => page.locator(".as-snd:not(.is-stop)").isVisible(), "拒绝后回复应完成");

    // 3. 危险操作提案（重启）：未开确认开关时被 hold 拦下，开开关后执行成功
    await page.fill(".as-ta", "帮我重启服务器");
    await page.keyboard.press("Enter");
    const dockD = await waitDock(t, page, "重启服务器");
    const okD = dockD.getByText("确认执行", { exact: true });
    t.eq(await okD.getAttribute("aria-disabled"), "true", "未开危险确认开关时确认执行应处于条件未满足灰态");
    await okD.click({ force: true }); // 应被 hold 拦下，确认框仍在
    await page.waitForTimeout(80);
    t.ok(await dockD.isVisible(), "未开开关点击确认不应直接提交");
    await t.until(() => dockD.locator(".k-sw.k-held-bad").isVisible(), "hold 拦截应把确认开关标红晃动");
    await dockD.locator(".k-sw").click();
    await t.until(async () => (await okD.getAttribute("aria-disabled")) === null, "开启危险开关后按钮应解锁");
    await okD.click();
    await t.until(() => page.locator(".as-oc.confirmed").last().isVisible(), "危险提案确认后对话里应出现已允许的结局行");
    await waitComposer(t, page);
    await t.until(() => page.locator(".as-snd:not(.is-stop)").isVisible(), "危险提案回复应完成");

    // 4. 带同意条款提案（新建服务器 EULA）
    await page.fill(".as-ta", "帮我新建一台服");
    await page.keyboard.press("Enter");
    const dockC = await waitDock(t, page, "新建服务器");
    // 改动清单直接摊开显示（不再有「具体参数」折叠挡住）；完整参数在标题右边的图标键里
    const values = dockC.locator(".as-dk-cl");
    t.ok(await values.isVisible(), "建服实际设置应直接可见");
    t.eq(await values.locator("dt, dd").allInnerTexts(), [
      "正版验证", "开", "白名单", "关", "端口", "25565", "最大内存", "2048 MB", "局域网广播", "开",
    ], "建服确认框的五项设置");
    t.ok(await dockC.locator(".as-dk-clbox").evaluate(el => el.scrollHeight <= el.clientHeight + 2), "五项设置应一次显示完整");
    await dockC.locator(".as-dk-args-btn").click();
    await t.until(() => page.locator("#dialogs .k-dlg:has-text(\"具体参数\")").isVisible(), "点图标键应打开具体参数弹窗");
    await page.click('#dialogs button:has-text("关闭")');
    await t.until(() => page.locator("#dialogs .k-dlg").isHidden(), "参数弹窗应关闭");
    const okC = dockC.getByText("确认执行", { exact: true });
    t.eq(await okC.getAttribute("aria-disabled"), "true", "未同意 EULA 时应灰着");
    await dockC.locator(".k-sw").click();
    await t.until(async () => (await okC.getAttribute("aria-disabled")) === null, "同意 EULA 后应解锁");
    await okC.click();
    await t.until(async () => (await page.locator(".as-oc.confirmed").count()) >= 2, "EULA 提案确认后应执行成功");
  },

  "外部 MCP 建服：确认框里直接可见五项实际设置，仍须本人同意 EULA": async t => {
    await t.state({ ai: AI_ON, mcp: { reset: true, enabled: true } });
    const page = await t.open("#/");
    await t.until(() => t.mock.state.mcp.subs.size > 0, "外部提案事件流应就绪");
    // 先把当前会话关联到一台无关服务器，验证外部 AI 提案不会带入当前会话的服务器名
    await openDrawer(t);
    await t.until(() => page.locator(".as-ch-srv").isVisible(), "服务器芯片应就绪");
    await page.click(".as-ch-srv");
    await page.click('#menus .k-menu .k-menu-it:has-text("机械动力整合包")');
    await t.until(async () => ((await page.locator(".as-ch-srv .as-ch-n").textContent()) || "").includes("机械动力整合包"), "当前会话应关联机械动力整合包");
    await closeDrawer(t, page);
    await t.state({ mcp: { propose: {
      actor: "外部助手", op: "instance.create", title: "新建服务器", level: "W",
      args: { name: "新服", core: "paper", mc: "1.21.4", onlineMode: false, whitelist: true, lanBroadcast: false },
      plan: { summary: "新建服务器「新服」（paper 1.21.4）", changes: [
        { what: "正版验证", after: "关" }, { what: "白名单", after: "开" }, { what: "端口", after: "25565" },
        { what: "最大内存", after: "1024 MB" }, { what: "局域网广播", after: "关" },
      ] },
      consent: { param: "eula", text: "我已阅读并同意 Minecraft EULA" },
    } } });
    await page.click('#toasts .k-toast button:has-text("去查看")');
    const dock = await waitDock(t, page, "新建服务器");
    t.eq((await dock.locator(".as-dk-who").textContent() || "").trim(), "外部助手 提出 · 新服", "外部建服应写 args.name，不写无关会话的服务器");
    t.eq(await dock.locator(".as-dk-cl dt, .as-dk-cl dd").allInnerTexts(), [
      "正版验证", "关", "白名单", "开", "端口", "25565", "最大内存", "1024 MB", "局域网广播", "关",
    ], "外部提案按实际值展示五项设置");
    await dock.locator(".as-dk-args-btn").click();
    await t.until(() => page.locator("#dialogs .k-dlg:has-text(\"具体参数\")").isVisible(), "点图标键应打开具体参数弹窗");
    t.ok(((await page.locator("#dialogs .as-kv").textContent()) || "").includes("新服"), "参数弹窗里应有完整参数");
    await page.click('#dialogs button:has-text("关闭")');
    await t.until(() => page.locator("#dialogs .k-dlg").isHidden(), "参数弹窗应关闭");
    const ok = dock.getByText("确认执行", { exact: true });
    t.eq(await ok.getAttribute("aria-disabled"), "true", "未同意 EULA 不能确认建服");
    await dock.locator(".k-sw").click();
    t.eq(await ok.getAttribute("aria-disabled"), null, "本人勾选后才能确认");
    await ok.click();
    await waitComposer(t, page);
    // 无 args.inst 且非新建服务器的外部提案：不写服务器名
    await t.state({ mcp: { propose: {
      actor: "外部助手", op: "app.config.set", title: "修改全局设置", level: "W",
      args: { backupKeep: 15 },
      plan: { summary: "保留份数改为 15" },
    } } });
    const dock2 = await waitDock(t, page, "修改全局设置");
    t.eq((await dock2.locator(".as-dk-who").textContent() || "").trim(), "外部助手 提出", "无服务器参数的外部提案不应写上无关服务器");
  },

  "外部 MCP 提案进底部确认框、关闭态未读红点与右上角提示": async t => {
    await t.state({ ai: AI_ON });
    const page = await t.open("#/");
    await t.until(() => page.locator('[data-dock="ai"]').isVisible(), "胶囊应渲染");
    // 等待 MCP SSE 建立初次连接（mcpReady=true）
    await page.waitForTimeout(200);

    // 抽屉关闭时推入一条外部 MCP 待确认提案
    await t.state({
      mcp: {
        propose: {
          actor: "Claude Code",
          op: "instance.props.set",
          title: "修改 server.properties",
          level: "W",
          args: { inst: "生存服 · 朋友", pairs: [{ key: "pvp", value: "false" }] },
          plan: { summary: "把 PvP 关闭", changes: [{ what: "pvp", before: "true", after: "false" }] },
        },
      },
    });
    await t.until(() => page.locator(".as-dock-dot:not([hidden])").isVisible(), "抽屉关闭时 AI 胶囊应亮未读小方点");
    await t.until(() => page.locator('#toasts .k-toast:has-text("Claude Code")').isVisible(), "抽屉关闭时应弹外部 AI 待确认提示");

    // 点提示里的「去查看」打开抽屉，提案在底部确认框里
    await page.click('#toasts .k-toast button:has-text("去查看")');
    const dock = await waitDock(t, page, "修改 server.properties");
    t.ok(((await dock.textContent()) || "").includes("Claude Code 提出"), "应写明是哪个工具提的");
    t.ok(await page.locator(".as-dock-dot").isHidden(), "抽屉打开后未读小方点应隐藏");

    // 确认执行外部提案后确认框收起、输入框回来
    await dock.getByText("确认执行", { exact: true }).click();
    await waitComposer(t, page);
  },

  "改动很多的确认框（装满满一张待装清单）：改动清单在框里自己滚、完整显示，确认键一直看得见（#45）": async t => {
    await t.state({ ai: AI_ON });
    const page = await t.open("#/");
    await t.until(() => page.locator('[data-dock="ai"]').isVisible(), "胶囊应渲染");
    await page.waitForTimeout(200);
    const changes = Array.from({ length: 300 }, (_, i) => ({ what: `安装 Some Fairly Long Mod Name Number ${i} 1.2.${i}`, before: "未安装", after: `mods/some-long-mod-${i}-1.2.${i}.jar（许可证 MIT）` }));
    await t.state({
      mcp: {
        propose: {
          actor: "Claude Code", op: "modcart.install", title: "安装待装清单里的模组或插件", level: "W",
          args: { inst: "生存服 · 朋友" },
          plan: { summary: "把待装清单里的 200 项装进「生存服 · 朋友」（另补 100 个必装前置），共下载 300 个文件约 600.0 MB", changes },
        },
      },
    });
    await page.click('#toasts .k-toast button:has-text("去查看")');
    const dock = await waitDock(t, page, "安装待装清单");
    await t.until(() => dock.locator(".as-dk-body").evaluate(el => el.getBoundingClientRect().height > 0), "中间滚动区排好");
    // 改动清单自己不再单独限高、单独滚；中间区域由 attachVScroll 一起滚，确认框最高占抽屉七成
    const clBox = await dock.locator(".as-dk-clbox").evaluate(el => ({ sh: el.scrollHeight, ch: el.clientHeight }));
    t.ok(clBox.sh <= clBox.ch + 2, `改动清单不应自己单独滚：${JSON.stringify(clBox)}`);
    t.eq(await dock.locator(":scope > .k-scroll > .as-dk-body").count(), 1, "中间区域应由 attachVScroll 接管");
    const bodyBox = await dock.locator(".as-dk-body").evaluate(el => ({ sh: el.scrollHeight, ch: el.clientHeight }));
    t.ok(bodyBox.sh > bodyBox.ch, `长内容应在中间区域一起滚：${JSON.stringify(bodyBox)}`);
    const ratio = await page.evaluate(() => {
      const dw = document.querySelector(".as-dw").getBoundingClientRect().height;
      const dk = document.querySelector(".as-dk").getBoundingClientRect().height;
      return { dw, dk };
    });
    t.ok(ratio.dk <= ratio.dw * 0.7 + 2, `确认框高度不应超过抽屉七成：${JSON.stringify(ratio)}`);
    // 左边是长句（安装 名称 版本）时折行，右边不被挤成一个字一行
    const rowH = await dock.locator(".as-dk-cl dd").first().evaluate(el => el.getBoundingClientRect().height);
    t.ok(rowH < 80, `每一行不该被挤得很高：${rowH}`);
    t.eq(await dock.locator(".as-dk-cl dt").count(), 300, "每个文件都列着");
    // 完整显示：最后一行的原文一个字不丢
    const lastText = await dock.locator(".as-dk-cl dd").last().textContent();
    t.ok(lastText.includes("mods/some-long-mod-299-1.2.299.jar（许可证 MIT）"), "最后一行应完整显示：" + lastText);
    await dock.locator(".as-dk-body").evaluate(el => { el.scrollTop = el.scrollHeight; });
    t.ok(await dock.locator(".as-dk-cl dt").last().isVisible(), "能滚到最后一行");
    const ok = dock.getByText("确认执行", { exact: true });
    const ob = await ok.boundingBox();
    t.ok(ob && ob.y + ob.height <= 800, `确认键在窗口里：${JSON.stringify(ob)}`);
  },

  "附件上传（图片/.log/.log.gz 脱敏与发送内容弹窗）、不支持图片判断与额度预估拦截": async t => {
    // 1. 模型不支持图片时，回形针菜单「上传图片」置灰；拖入图片报「模型不支持图片」，切到支持看图后自动重跑（文件自身毛病照旧报），再切回不支持又标红
    await t.state({ ai: AI_ON, stage6: { vision: false } });
    const page = await t.open("#/");
    await openDrawer(t);
    await t.until(() => page.locator(".as-ta").isVisible(), "输入框应出现");
    await page.click('button[aria-label="添加附件"]');
    const imgItem = page.locator('#menus .k-menu .k-menu-it:has-text("上传图片")');
    await t.until(() => imgItem.isVisible(), "回形针菜单应展开");
    t.eq(await imgItem.getAttribute("aria-disabled"), "true", "vision=false 时上传图片应置灰禁用");
    await page.keyboard.press("Escape");

    const fileInput = page.locator('#assistant-root input[type="file"]').nth(1);
    const imgInput = page.locator('#assistant-root input[type="file"]').nth(0);
    await imgInput.setInputFiles([
      { name: "ok-recheck.png", mimeType: "image/png", buffer: PNG_1X1 },
      { name: "empty-recheck.png", mimeType: "image/png", buffer: Buffer.alloc(0) },
    ]);
    await fileInput.setInputFiles({ name: "keep.txt", mimeType: "text/plain", buffer: Buffer.from("hello", "utf8") });
    await t.until(async () => (await page.locator(".as-fl .as-fc.is-bad").count()) === 2, "vision=false 时两张图都标为不支持图片");
    t.ok(((await page.locator(".as-fl").textContent()) || "").includes("模型不支持图片"), "应写明模型不支持图片");

    // 2. 开启 vision 后重新核对待发图片：合法图片恢复并出缩略图，空图片照旧报「空文件」，文本不动；再关回 vision 图片又标红
    await t.state({ stage6: { vision: true } });
    await closeDrawer(t, page);
    await openDrawer(t);
    await t.until(async () => (await page.locator(".as-fl .as-fc.is-img img").count()) === 1, "切到支持看图后合法图片应重新核对并出缩略图");
    t.eq(await page.locator(".as-fl .as-fc.is-bad").count(), 1, "空图片文件自身的毛病仍应报红");
    t.ok(((await page.locator(".as-fl .as-fc.is-bad").textContent()) || "").includes("空文件"), "空图片应报「空文件」");
    await page.locator(".as-fl .as-fc.is-bad .as-fcx").click();
    await t.state({ stage6: { vision: false } });
    await closeDrawer(t, page);
    await openDrawer(t);
    await t.until(async () => (await page.locator(".as-fl .as-fc.is-bad").count()) === 1, "切回不支持看图后待发图片应重新标红");
    t.ok(((await page.locator(".as-fl .as-fc.is-bad").textContent()) || "").includes("模型不支持图片"), "切回不支持后应报模型不支持图片");
    // 清掉这批图片再走原有上传流程
    await page.locator(".as-fl .as-fcx").first().click();
    await page.locator(".as-fl .as-fcx").first().click();
    await t.state({ stage6: { vision: true } });
    await closeDrawer(t, page);
    // 抽屉先显示，再同步模型能力，最后拉会话列表。等能力更新后再上传。
    await Promise.all([page.waitForResponse("**/api/assistant/sessions"), openDrawer(t)]);

    const gzBuf = zlib.gzipSync(Buffer.from("[21:00:00 INFO]: Booting at C:\\Users\\alice\\mc on 192.168.1.23\n", "utf8"));

    await imgInput.setInputFiles({ name: "err-shot.png", mimeType: "image/png", buffer: PNG_1X1 });
    await page.waitForSelector(".as-fl .as-fc.is-img img");
    await fileInput.setInputFiles([
      { name: "crash.log", mimeType: "text/plain", buffer: Buffer.from("Path: C:\\Users\\bob\\server\nIP: 192.168.1.99\n", "utf8") },
      { name: "2026-11-30-1.log.gz", mimeType: "application/gzip", buffer: gzBuf },
      { name: "mods.zip", mimeType: "application/zip", buffer: Buffer.from("PK\x05\x06") },
    ]);

    await t.until(async () => (await page.locator(".as-fl .as-fc").count()) === 4, "待发区应出现 4 张附件卡片");
    t.eq(await page.locator(".as-fl .as-fc.is-bad").count(), 1, "mods.zip 应标红为无法发送");
    t.ok((await page.locator(".as-fl .as-fc.is-bad").textContent()).includes("mods.zip"), "被拦的是 mods.zip");
    t.eq(await page.locator(".as-snd").getAttribute("aria-disabled"), "true", "有坏附件时发送键应被 hold");

    // 移除坏附件后发送（允许空文本纯附件或带一句话）
    await page.locator(".as-fl .as-fc.is-bad .as-fcx").click();
    await t.until(async () => (await page.locator(".as-fl .as-fc").count()) === 3, "移除后应剩 3 个有效附件");
    t.eq(await page.locator(".as-snd").getAttribute("aria-disabled"), null, "移除坏附件后发送键应可点");

    await page.click(".as-snd");
    await t.until(async () => (await page.locator(".as-u .as-fc.is-sm").count()) === 3, "发出后用户消息应展示 3 张附件卡片");
    await t.until(() => page.locator('.as-u .as-chp:has-text("隐私信息已替换")').isVisible(), "带隐私的文本附件应显示隐私已替换标记");

    // 点击隐私标记打开 sentModal 检查脱敏结果
    await page.click('.as-u .as-chp:has-text("隐私信息已替换")');
    await t.until(() => page.locator("#dialogs .as-pre").isVisible(), "应打开发送内容弹窗");
    const sentTxt = await page.locator("#dialogs .as-pre").textContent();
    t.ok(sentTxt.includes("<用户名>") && sentTxt.includes("<局域网IP>"), "发送内容弹窗里用户名与局域网 IP 应已脱敏");
    t.ok(!sentTxt.includes("192.168.1.99") && !sentTxt.includes("alice"), "原文隐私信息不应出现在脱敏预览里");
    await page.click('#dialogs button:has-text("关闭")');
    await t.until(() => page.locator("#dialogs .as-pre").isHidden(), "发送内容弹窗应关闭");

    // 3. 发送前 token 估算超今日剩余额度时告警并拦截发送
    await page.waitForSelector(".as-snd:not(.is-stop)");
    await t.state({
      ai: {
        ...AI_ON,
        quota: { assistant: 124000 },
        today: { assistant: { requests: 12, tokens: 123456 } },
      },
    });
    await closeDrawer(t, page);
    await Promise.all([page.waitForResponse("**/api/assistant/sessions"), openDrawer(t)]);
    await page.fill(".as-ta", "查".repeat(1200));
    await t.until(async () => (await page.locator(".as-stl").textContent() || "").includes("超出今日剩余"), "超出剩余额度时应显示预估提醒行");
    t.eq(await page.locator(".as-snd").getAttribute("aria-disabled"), "true", "超额时发送键应被 hold");
  },

  "首轮报错撤回后放回输入框恢复，以及 analyze 预览发送流": async t => {
    await t.state({ ai: AI_ON });
    const page = await t.open("#/");
    await openDrawer(t);
    await t.until(() => page.locator(".as-ta").isVisible(), "输入框应就绪");

    // 1. 触发首轮报错并撤回（带附件），新会话同编号 i1 撤回（不带附件）「放回输入框」不能拿到别的会话的附件
    await page.locator('#assistant-root input[type="file"]').nth(1)
      .setInputFiles({ name: "s1-only.txt", mimeType: "text/plain", buffer: Buffer.from("from s1", "utf8") });
    await t.until(async () => (await page.locator(".as-fl .as-fc").count()) === 1, "S1 附件应挂上");
    await page.fill(".as-ta", "模拟报错 帮我看看");
    await page.keyboard.press("Enter");
    await t.until(() => page.locator(".as-u.is-wd").isVisible(), "首轮失败应标记用户消息已撤回");
    await t.until(() => page.locator(".as-nt.error").isVisible(), "应显示报错提示行");
    await page.waitForTimeout(260); // 等 200ms 记下发送附件
    const s1Id = t.mock.state.asst.sessions[0].id;

    // 建新会话 S2：消息编号也从 i1 开始，不带附件发送失败后点「放回输入框」，不应拿回 S1 的 s1-only.txt
    await page.click('.as-hd button[aria-label="新会话"]');
    await page.click('#menus .k-menu .k-menu-it:has-text("通用问答")');
    await t.until(() => t.mock.state.asst.sessions.length === 2, "应建好 S2");
    // 后端建好会话到页面切换之间有一段间隔，旧会话的输入框、撤回键此时都还在。
    const s2 = t.mock.state.asst.sessions.find(s => s.id !== s1Id);
    await t.until(() => s2.subs.size > 0, "S2 事件流已连接");
    await page.waitForSelector(".as-u.is-wd", { state: "detached" });
    await page.fill(".as-ta", "模拟报错 只要文字");
    await page.keyboard.press("Enter");
    const withdrawn = page.locator('.as-u.is-wd:has-text("模拟报错 只要文字")');
    await t.until(() => withdrawn.isVisible(), "S2 首轮失败应撤回");
    await withdrawn.getByRole("button", { name: "放回输入框" }).click();
    t.eq(await page.locator(".as-ta").inputValue(), "模拟报错 只要文字", "S2 放回输入框应恢复原提问");
    await page.waitForTimeout(80);
    t.eq(await page.locator(".as-fl .as-fc").count(), 0, "S2 不应拿到 S1 的附件");

    // 切回 S1 点「放回输入框」：文字和 s1-only.txt 一并恢复
    await page.click('.as-hd button[aria-label="会话记录"]');
    await page.click(`.as-sr[data-sid="${s1Id}"]`);
    await t.until(() => page.locator('.as-u.is-wd:has-text("模拟报错 帮我看看")').isVisible(), "应切回 S1");
    await page.click('.as-u.is-wd button:has-text("放回输入框")');
    t.eq(await page.locator(".as-ta").inputValue(), "模拟报错 帮我看看", "S1 放回输入框应恢复原提问");
    await t.until(async () => (await page.locator('.as-fl .as-fc:has-text("s1-only.txt")').count()) === 1, "S1 应恢复自己的附件");

    // 2. 调用 analyze("机械动力整合包") 打开预览弹窗并确认发送
    await page.click('.as-hd button[aria-label="关闭 AI 助手"]');
    await t.until(() => page.locator(".as-dw").isHidden(), "先收起抽屉");
    const analyzePromise = page.evaluate(() => import("./js/shell/assistant.js").then(m => m.analyze("机械动力整合包")));
    await t.until(() => page.locator('#dialogs .k-dlg:has-text("发送预览 · 机械动力整合包")').isVisible(), "应打开排错资料发送预览弹窗");
    t.ok((await page.locator("#dialogs .as-pre").textContent() || "").length > 10, "预览弹窗应展示脱敏后的排错资料");
    await page.click('#dialogs button:has-text("发送并开始分析")');
    const ok = await analyzePromise;
    t.eq(ok, true, "确认预览后 analyze 应返回 true");
    await t.until(() => page.locator(".as-dw:not([hidden])").isVisible(), "确认后应自动打开抽屉");
    await t.until(() => page.locator('.as-u .as-chp:has-text("已附排错资料")').isVisible(), "用户消息应附带排错资料标记");
    await waitDock(t, page, "启用 / 禁用模组");
  },

  "B6-04 读取本机文件：ask 档拒绝/允许本次/总是允许确认、secret 始终拦截、never 与局域网拦截": async t => {
    await t.state({ ai: AI_ON, stage5: { readFiles: "ask" } });
    const page = await t.open("#/");
    await openDrawer(t);
    await t.until(() => page.locator(".as-ta").isVisible(), "输入框应就绪");
    const waitIdle = () => t.until(() => page.locator(".as-snd:not(.is-stop)").isVisible(), "应结束当前回复");

    // 1. ask 档：读取请求进底部确认框，点击「拒绝」
    await page.fill(".as-ta", "我本机连不上自己的服务器");
    await page.keyboard.press("Enter");
    const dock1 = await waitDock(t, page, "读取本机文件");
    const cardTxt = await dock1.textContent();
    t.ok(cardTxt.includes("只读") && cardTxt.includes("latest.log") && cardTxt.includes("原因"), "读取确认框应包含只读标签、路径与原因");
    await dock1.locator('button[data-act="rdno"]').click();
    await t.until(() => page.locator('.as-tr.rejected:has-text("已拒绝读取")').isVisible(), "拒绝后对话里应折叠为已拒绝读取行");
    await waitComposer(t, page);
    await t.until(() => page.locator('.as-md:has-text("未读取客户端日志")').isVisible(), "拒绝后 AI 应继续回复");
    await waitIdle();

    // 2. ask 档：再次请求并点击「允许本次」，展开并查看返回给 AI 的脱敏内容
    await page.fill(".as-ta", "还是帮我读取本机客户端日志吧");
    await page.keyboard.press("Enter");
    const dock2 = await waitDock(t, page, "读取本机文件");
    await dock2.locator('button[data-act="rdok"]').click();
    await t.until(() => page.locator('.as-tr.done:has-text("已允许读取 latest.log")').isVisible(), "允许本次后对话里应折叠为已允许读取行");
    t.ok((await page.locator('.as-tr.done:has-text("已允许读取 latest.log")').first().textContent()).includes("仅本次"), "允许本次右侧应显示「仅本次」");
    await waitComposer(t, page);
    await waitIdle();
    await page.locator('.as-tr.done:has-text("已允许读取 latest.log") .as-trh').first().click();
    await t.until(() => page.locator('.as-tr.done.is-open button:has-text("查看返回给 AI 的内容")').isVisible(), "展开工具行应可见查看返回内容按钮");
    await page.locator('.as-tr.done.is-open button:has-text("查看返回给 AI 的内容")').first().click();
    await t.until(() => page.locator("#dialogs .as-pre").isVisible(), "应打开工具返回内容弹窗");
    const toolSent = await page.locator("#dialogs .as-pre").textContent();
    t.ok(toolSent.includes("<局域网IP>") && toolSent.includes("25575"), "返回给 AI 的内容应含脱敏占位符和日志内容");
    await page.click('#dialogs button:has-text("关闭")');
    await t.until(() => page.locator("#dialogs .as-pre").isHidden(), "弹窗应关闭");

    // 3. ask 档：点击「总是允许」-> 先弹危险确认框（取消保留确认框，确认后持久化 readFiles=always）
    await page.fill(".as-ta", "再读取本机日志核对一下");
    await page.keyboard.press("Enter");
    const dock3 = await waitDock(t, page, "读取本机文件");
    await dock3.locator('button[data-act="rdall"]').click();
    await t.until(() => page.locator('#dialogs .k-dlg:has-text("总是允许 AI 读取本机文件")').isVisible(), "应弹出总是允许危险确认框");
    t.ok((await page.locator("#dialogs .k-dlg").textContent()).includes("存放密钥与密码的文件除外"), "确认框文案应注明存放密钥与密码的文件除外");
    await page.click('#dialogs button:has-text("取消")');
    await t.until(() => page.locator("#dialogs .k-dlg").isHidden(), "取消后确认框关闭");
    t.ok(await dock3.isVisible(), "取消确认后读取确认框应保持可点");

    await dock3.locator('button[data-act="rdall"]').click();
    await t.until(() => page.locator('#dialogs .k-dlg:has-text("总是允许 AI 读取本机文件")').isVisible(), "再次打开危险确认框");
    await page.click('#dialogs button:has-text("总是允许读取")');
    await t.until(() => page.locator('.as-tr.done:has-text("已设为总是允许")').isVisible(), "确认后对话里应折叠为已设为总是允许");
    await waitComposer(t, page);
    await waitIdle();
    const aiSet = await page.evaluate(() => fetch("/api/ai/settings").then(r => r.json()));
    t.eq(aiSet.data.readFiles, "always", "确认总是允许后 /api/ai/settings 应返回 readFiles=always");

    // 4. always 档下请求 .ssh/config -> 不出确认框，直接始终拦截为 secret
    await page.fill(".as-ta", "顺便看看我电脑里的 SSH 配置地址对不对");
    await page.keyboard.press("Enter");
    await t.until(() => page.locator('.as-tr.secret:has-text("未读取 .ssh\\\\config")').isVisible(), "敏感文件即使在 always 档也应直接拦截为 secret");
    t.ok((await page.locator(".as-tr.secret").first().textContent()).includes("始终不读取"), "secret 行应显示「始终不读取」");
    t.eq(await page.locator(".as-dock:not([hidden])").count(), 0, "敏感文件不应弹出确认框");
    await waitIdle();

    // 5. never 档：直接拦截为 blocked，带链接指向「用量与权限」
    await t.state({ stage5: { readFiles: "never" } });
    await page.fill(".as-ta", "再读取本机客户端日志看看");
    await page.keyboard.press("Enter");
    await t.until(() => page.locator('.as-tr.blocked:has-text("设置为不允许")').isVisible(), "never 档应显示设置为不允许");
    await waitIdle();
    const setLink = page.locator('.as-tr.blocked a:has-text("用量与权限")');
    t.ok(await setLink.isVisible(), "never 档下方应显示前往设置的链接");
    t.eq(await setLink.getAttribute("href"), "#/settings/ai/usage", "设置链接应指向「用量与权限」");
    await setLink.click();
    await t.until(() => page.evaluate(() => location.hash === "#/settings/ai/usage"), "点链接应跳到「用量与权限」");
    await t.until(() => page.locator(".as-dw").isHidden(), "跳到设置页的同时应收起抽屉，免得盖住右栏");
  },

  "B6-04 局域网会话不提供 file.read，不出读取文件卡片": async t => {
    await t.state({ local: false, ai: { ...AI_ON, local: false } });
    const page = await t.open("#/");
    await openDrawer(t);
    await t.until(() => page.locator(".as-ta").isVisible(), "局域网开着助手开关时应可对话");
    await page.fill(".as-ta", "我连不上自己的服务器，帮我读取本机日志");
    await page.keyboard.press("Enter");
    await t.until(() => page.locator('.as-md:has-text("无法读取主机上的文件")').isVisible(), "局域网会话应提示无法读取主机文件");
    t.eq(await page.locator(".as-dk-read").count(), 0, "局域网会话绝不应出现读取本机文件确认框");
  },

  "读文件工具从「执行中」变成被拦下或待确认时就地换掉那一行，不留下转圈的旧行": async t => {
    const page = await t.open("#/");
    const rows = await page.evaluate(async () => {
      const { syncAsstItem } = await import("./js/shell/assistant/render.js");
      const cb = { onSent() {}, onDecideGuide() {} };
      const args = { path: "D:\\x\\notes.txt", reason: "看看" };
      const run = (tool, busy) => {
        const it = { id: "a1", tools: [tool] };
        return { it, session: { items: [it], busy } };
      };
      const out = {};
      for (const [k, status] of [["blocked", "blocked"], ["pending", "pending"]]) {
        const el = document.createElement("div");
        document.body.appendChild(el);
        const r1 = run({ id: "call_1", name: "file_read", title: "读取本机文件", status: "running", level: "R", args }, true);
        syncAsstItem(el, r1.it, { session: r1.session, ...cb });
        const r2 = run({ id: "call_1", name: "file_read", status, level: "R", args, proposal: { id: "rd_1", kind: "read", path: args.path, label: "notes.txt" } }, false);
        syncAsstItem(el, r2.it, { session: r2.session, ...cb });
        out[k] = [...el.querySelectorAll(".as-tls > *")].map(e => e.className);
        el.remove();
      }
      return out;
    });
    t.eq(rows.blocked, ["as-tr blocked"], "被拦下以后只应剩被拦下的那一行");
    t.eq(rows.pending, [], "等确认的进底部确认框，对话里不应留任何行（含「执行中」的旧行）：" + JSON.stringify(rows.pending));
  },

  "PR #43 M5c：Linux 远程管理员在未配置 AI 与关闭远程使用开关时的抽屉门页、跳转按钮与接口边界": async t => {
    t.allowErrors = true;

    // 1. Linux 远程管理员 + 未配置 AI + lan=true：应给「连接服务商」直接打开连接弹窗
    await t.state({
      platform: "linux",
      headless: true,
      local: false,
      ai: { reset: true },
      asst: { reset: true, lan: true },
    });
    const stUnconf = await fetch(t.url("/api/assistant"), { headers: { "X-Token": "mock" } }).then(r => r.json());
    t.eq({
      enabled: stUnconf.data.enabled,
      allowed: stUnconf.data.allowed,
      local: stUnconf.data.local,
      canManage: stUnconf.data.canManage,
      lan: stUnconf.data.lan,
    }, { enabled: false, allowed: false, local: false, canManage: true, lan: true }, "未配置 AI 时 /api/assistant 应返回 canManage=true 且 allowed=false");

    let page = await t.open("#/");
    await openDrawer(t);
    await t.until(async () => (await page.locator(".as-g1").textContent() || "").includes("还没有配置 AI 服务商"), "Linux 远程管理员未配置 AI 时应提示可直接配置");
    const unconfSub = (await page.locator(".as-g2").textContent()) || "";
    t.ok(!unconfSub.includes("运行 MineDeck 的电脑上"), "不应提示远程管理员去运行 MineDeck 的电脑上配置：" + unconfSub);
    const goBtn1 = page.locator('.as-gt button:has-text("连接服务商")');
    t.ok(await goBtn1.isVisible(), "应显示「连接服务商」按钮");
    await goBtn1.click();
    await t.until(() => page.locator(".aic-dlg").isVisible(), "点击「连接服务商」应直接打开连接弹窗");
    await page.keyboard.press("Escape");
    await t.until(() => page.locator(".aic-dlg").isHidden(), "Esc 应关掉连接弹窗");

    // 2. Linux 远程管理员 + 已配置 AI + lan=false：allowed 必须为 false、会话接口回 403，抽屉冷静说明已关闭并提供跳转按钮
    await t.state({
      platform: "linux",
      headless: true,
      local: false,
      ai: { ...AI_ON },
      asst: { reset: true, lan: false },
    });
    const stClosed = await fetch(t.url("/api/assistant"), { headers: { "X-Token": "mock" } }).then(r => r.json());
    t.eq({
      enabled: stClosed.data.enabled,
      allowed: stClosed.data.allowed,
      local: stClosed.data.local,
      canManage: stClosed.data.canManage,
      lan: stClosed.data.lan,
    }, { enabled: true, allowed: false, local: false, canManage: true, lan: false }, "关闭局域网开关时即使 canManage=true，allowed 也必须为 false");
    const sessRes = await fetch(t.url("/api/assistant/sessions"), { headers: { "X-Token": "mock" } });
    t.eq(sessRes.status, 403, "关闭局域网开关时远程管理员访问会话列表应返回 403");

    page = await t.open("#/");
    await openDrawer(t);
    await t.until(() => page.locator(".as-gt").isVisible(), "关闭远程使用开关后抽屉应显示门页");
    t.eq(await page.locator(".as-ta").count(), 0, "开关关闭时不得渲染对话输入框");
    const closedTxt = ((await page.locator(".as-gt").textContent()) || "").trim();
    t.ok(closedTxt.includes("设置 → AI") && !closedTxt.includes("主机在"), "应冷静说明已在「设置 → AI」中关闭，而不把责任归给主机：" + closedTxt);
    t.ok(closedTxt.includes("「局域网可用 AI 助手」") && !closedTxt.includes("远程浏览器"), "应直接点出设置页上那个开关的名字「局域网可用 AI 助手」：" + closedTxt);
    const goBtn2 = page.locator('.as-gt button:has-text("前往设置 AI")');
    t.ok(await goBtn2.isVisible(), "远程管理员看到关闭门页时应有「前往设置 AI」入口按钮");
    await goBtn2.click();
    await t.until(() => page.evaluate(() => location.hash === "#/settings/ai/usage"), "点击入口按钮应跳转到「用量与权限」");

    // 3. Linux 远程管理员 + 未配置 AI + lan=false：先说 AI 没配，不先说开关关着
    await t.state({
      platform: "linux",
      headless: true,
      local: false,
      ai: { reset: true },
      asst: { reset: true, lan: false },
    });
    const stBoth = await fetch(t.url("/api/assistant"), { headers: { "X-Token": "mock" } }).then(r => r.json());
    t.eq({
      enabled: stBoth.data.enabled,
      allowed: stBoth.data.allowed,
      canManage: stBoth.data.canManage,
      lan: stBoth.data.lan,
    }, { enabled: false, allowed: false, canManage: true, lan: false }, "AI 没配且开关关着时 /api/assistant 应如实返回");
    page = await t.open("#/");
    await openDrawer(t);
    await t.until(async () => (await page.locator(".as-g1").textContent() || "").includes("还没有配置 AI 服务商"), "AI 没配且开关关着时新界面应先说没配");
    const bothTxt = ((await page.locator(".as-gt").textContent()) || "").trim();
    t.ok(!bothTxt.includes("局域网可用 AI 助手"), "AI 没配时新界面不应先说开关关着：" + bothTxt);
    t.ok(await page.locator('.as-gt button:has-text("连接服务商")').isVisible(), "AI 没配时新界面应提供「连接服务商」按钮");

    const unexpected = t.errors.filter(e => !e.includes("403"));
    t.eq(unexpected, [], "除预期的 403 接口边界检查外不应有其他页面报错");
  },

  // ================= 第二稿新增用例 =================

  "确认框顶替输入框：处理完草稿、附件、光标位置原样回来": async t => {
    await t.state({ ai: AI_ON, mcp: { reset: true, enabled: true } });
    const page = await t.open("#/");
    await openDrawer(t);
    await t.until(() => page.locator(".as-ta").isVisible(), "输入框应就绪");
    await t.until(() => t.mock.state.mcp.subs.size > 0, "外部提案事件流应就绪");

    // 打着一半的草稿 + 一个附件 + 光标停在中间
    await page.fill(".as-ta", "还没发的草稿");
    await page.locator('#assistant-root input[type="file"]').nth(1)
      .setInputFiles({ name: "note.txt", mimeType: "text/plain", buffer: Buffer.from("hello", "utf8") });
    await t.until(async () => (await page.locator(".as-fl .as-fc").count()) === 1, "附件卡片应出现");
    await page.locator(".as-ta").evaluate(el => { el.selectionStart = el.selectionEnd = 3; el.focus(); });

    // 外部 AI 来了提案：确认框整块顶替输入框，空会话快捷提问不能点
    await t.state({ mcp: { propose: MCP_PROPOSE } });
    const dock = await waitDock(t, page, "修改 server.properties");
    t.ok(await page.locator(".as-ft").isHidden(), "确认框应顶替输入框（输入区隐藏但 DOM 留着）");
    t.ok(await page.locator(".as-ideas button").first().isDisabled(), "确认框显示着时快捷提问不能点");

    // 处理掉这一件
    await dock.getByText("确认执行", { exact: true }).click();
    await waitComposer(t, page);
    t.ok(await page.locator(".as-ideas button").first().isEnabled(), "确认框收起后快捷提问恢复可点");
    t.eq(await page.locator(".as-ta").inputValue(), "还没发的草稿", "草稿应原样回来");
    t.eq(await page.locator(".as-fl .as-fc").count(), 1, "附件应原样回来");
    const sel = await page.locator(".as-ta").evaluate(el => [el.selectionStart, el.selectionEnd]);
    t.eq(sel, [3, 3], "光标位置应原样回来");
  },

  "会话的提案和外部 AI 的提案排成一队，按提出的先后一件一件处理": async t => {
    await t.state({ ai: AI_ON, mcp: { reset: true, enabled: true } });
    const page = await t.open("#/");
    await openDrawer(t);
    await t.until(() => page.locator(".as-ta").isVisible(), "输入框应就绪");
    await t.until(() => t.mock.state.mcp.subs.size > 0, "外部提案事件流应就绪");

    // 先来会话里的提案（真发一条消息让 AI 提出）：第一件刚出现时按钮立即可点
    await page.fill(".as-ta", "把人数改成 10");
    await page.keyboard.press("Enter");
    const firstDock = await waitDock(t, page, "修改 server.properties");
    t.eq(await firstDock.getByText("确认执行", { exact: true }).isDisabled(), false, "第一件刚出现时键应直接可点");
    t.eq(await page.locator(".as-dk-pos").count(), 0, "只有一件时不写序号");

    // 再来两件外部 AI 的
    await t.state({ mcp: { propose: [MCP_PROPOSE, { ...MCP_PROPOSE, title: "重启服务器", op: "instance.restart", level: "D" }] } });
    await t.until(async () => (await page.locator(".as-dk-pos").textContent() || "") === "1 / 3", "三件时应写 1 / 3");
    // 按提出的先后：最先提出的（会话里那件）排在最前
    t.ok(((await page.locator(".as-dock .as-dk").first().textContent()) || "").includes("修改 server.properties"), "先提出的排在前面");

    // 处理掉第一件 → 换成下一件，头 400 毫秒键不能点（disabled），之后恢复可点
    await page.locator(".as-dock .as-dk").first().getByText("确认执行", { exact: true }).click();
    await t.until(async () => (await page.locator(".as-dk-pos").textContent() || "") === "1 / 2", "处理完一件应换成下一件并写 1 / 2");
    t.ok(((await page.locator(".as-dock .as-dk").first().textContent()) || "").includes("Claude Desktop 提出"), "下一件是外部 AI 的");
    const secondOk = page.locator(".as-dock .as-dk").first().getByText("确认执行", { exact: true });
    t.eq(await secondOk.isDisabled(), true, "换上下一件的头 400 毫秒键应为 disabled");
    await t.until(() => secondOk.isEnabled(), "过 400 毫秒后键应恢复可点", 2000);

    // 第二件是外部 AI 的写操作，直接确认；处理完还剩一件，不写序号
    await secondOk.click();
    await t.until(async () => (await page.locator(".as-dk-pos").count()) === 0, "还剩一件时不写序号");

    // 第三件是外部 AI 的危险操作：要先开开关
    const dock3 = page.locator(".as-dock .as-dk").first();
    await t.until(async () => ((await dock3.textContent()) || "").includes("重启服务器"), "最后一件是危险操作");
    const ok3 = dock3.getByText("确认执行", { exact: true });
    t.eq(await ok3.getAttribute("aria-disabled"), "true", "危险操作未开开关不能提交");
    await dock3.locator(".k-sw").click();
    await ok3.click();
    await waitComposer(t, page);
    t.eq(t.mock.state.mcp.executed.length, 2, "两件外部 AI 的都应执行");
  },

  "没有连接服务商时，外部 AI 的提案照样能在抽屉底部确认": async t => {
    // 移除过全部服务商：底部的 AI 键平时藏着，有外部 AI 的操作等确认时要出来，处理完再收起
    await t.state({ ai: { reset: true, disabled: true }, mcp: { reset: true, enabled: true } });
    const page = await t.open("#/");
    const aiKey = page.locator('[data-dock="ai"]');
    await t.until(() => t.mock.state.mcp.subs.size > 0, "外部提案事件流应就绪");
    await t.until(() => aiKey.isHidden(), "没有服务商时 AI 键藏着");
    await t.state({ mcp: { propose: MCP_PROPOSE } });
    await t.until(() => aiKey.isVisible(), "有操作等确认时 AI 键要出来");
    await openDrawer(t);
    // 门页照旧（还没配置服务商），但底部确认框照样在
    await t.until(async () => ((await page.locator(".as-g1").textContent()) || "").includes("还没有配置 AI"), "应显示未配置门页");
    const dock = await waitDock(t, page, "修改 server.properties");
    t.ok(((await dock.textContent()) || "").includes("Claude Desktop 提出"), "应写明是哪个工具提的");
    await dock.getByText("确认执行", { exact: true }).click();
    await t.until(() => page.locator(".as-dock").isHidden(), "处理完确认框应收起");
    t.eq(t.mock.state.mcp.executed.length, 1, "没连服务商也应能确认外部 AI 的提案（仅本机）");
    await t.until(() => aiKey.isHidden(), "处理完 AI 键收起");
  },

  "长命令和长清单在确认框里完整显示、键一直看得见": async t => {
    await t.state({ ai: AI_ON });
    const page = await t.open("#/");
    await openDrawer(t);
    const command = "say  " + "内容".repeat(300) + "<b>结束</b>";
    const changes = [{ what: "定时任务", after: `09:05 命令：${command}；每隔 45 分钟 命令：say 提示` }]
      .concat(Array.from({ length: 40 }, (_, i) => ({ what: `安装模组 Number ${i}`, before: "未安装", after: `mods/mod-${i}.jar` })));
    await pushSession(t, { waiting: true, items: [{ id: "i1", kind: "assistant", tools: [{
      id: "c1", name: "instance_policies_set", status: "pending", level: "D",
      proposal: { id: "p_long", op: "instance.policies.set", level: "D", title: "修改崩溃重启与定时任务",
        args: { addSchedules: [{ type: "command", at: "9:05", args: command }] },
        plan: { changes, warning: "请核对命令全文与执行时间。" }, expires: new Date(Date.now() + 300e3).toISOString() },
    }] }] });
    const dock = await waitDock(t, page, "修改崩溃重启与定时任务");
    // 命令原文一个字不丢、连续空格不合并
    const first = dock.locator(".as-dk-cl ins").first();
    t.eq(await first.textContent(), `09:05 命令：${command}；每隔 45 分钟 命令：say 提示`, "命令与执行时间按原文完整显示");
    t.eq(await first.innerText(), `09:05 命令：${command}；每隔 45 分钟 命令：say 提示`, "连续空格不能合并");
    // 中间区域合并一起滚（改动清单不再单独滚），能滚到最后一行，标题、开关和键固定可见
    const clBox = await dock.locator(".as-dk-clbox").evaluate(el => ({ sh: el.scrollHeight, ch: el.clientHeight }));
    t.ok(clBox.sh <= clBox.ch + 2, "改动清单不应单独限高滚动：" + JSON.stringify(clBox));
    const bodyBox = await dock.locator(".as-dk-body").evaluate(el => ({ sh: el.scrollHeight, ch: el.clientHeight }));
    t.ok(bodyBox.sh > bodyBox.ch, "长内容应在中间区域一起滚：" + JSON.stringify(bodyBox));
    await dock.locator(".as-dk-body").evaluate(el => { el.scrollTop = el.scrollHeight; });
    t.ok(await dock.locator(".as-dk-cl dt").last().isVisible(), "能滚到最后一行");
    // 标题、开关、键一直看得见（不用往下翻）
    const swBox = await dock.locator(".k-sw").boundingBox();
    const okBox = await dock.getByText("确认执行", { exact: true }).boundingBox();
    t.ok(swBox && okBox && okBox.y + okBox.height <= 800, `开关与确认键都在窗口里：${JSON.stringify([swBox, okBox])}`);
  },

  "重开后已确认但没收到结果的提案显示结果未知": async t => {
    await t.state({ ai: AI_ON });
    const page = await t.open("#/");
    await openDrawer(t);
    const tool = runningTool();
    tool.status = "unknown";
    tool.sent = "用户已确认该操作，但程序重新打开前未收到执行结果，操作可能已经执行，不能当作未执行。请先核实当前状态后再操作。";
    tool.proposal.outcome = "unknown";
    tool.proposal.expires = new Date(Date.now() - 60000).toISOString();
    await pushSession(t, { waiting: false, needReply: true, items: [
      { id: "i1", kind: "assistant", t: new Date().toISOString(), tools: [tool] },
    ] });
    await t.until(() => page.locator(".as-oc.unknown").isVisible(), "已确认的操作应有结局");
    t.ok((await page.locator(".as-oc.unknown").textContent()).includes("已确认，结果未知"), "不能显示过期或未执行");
    t.eq(await page.locator(".as-dock .as-dk").count(), 0, "不能再次确认同一操作");
    t.ok(await page.locator('.as-stl button:has-text("继续回复")').isVisible(), "可以继续回复");
    t.ok(!(await page.textContent(".as-stl")).includes("已过期"), "不提示过期");
    await page.locator(".as-oc.unknown").click();
    await page.waitForSelector("#dialogs .as-pre");
    t.eq(await page.textContent("#dialogs .as-pre"), tool.sent, "发送预览应提醒先核实状态");
  },

  "确认框里的提案过期时换成下一件，对话里写明结果": async t => {
    await t.state({ ai: AI_ON });
    const page = await t.open("#/", { setup: ctx => ctx.clock.install() });
    await openDrawer(t);
    const now = await page.evaluate(() => Date.now());
    const soon = new Date(now + 10000).toISOString();
    const later = new Date(now + 300e3).toISOString();
    await pushSession(t, { waiting: true, items: [
      { id: "i1", kind: "assistant", t: new Date(Date.now() - 2000).toISOString(), tools: [{
        id: "c1", name: "instance_props_set", status: "pending", level: "W",
        proposal: { id: "p_soon", op: "instance.props.set", level: "W", title: "马上过期的提案", args: {},
          plan: { changes: [{ what: "pvp", after: "false" }] }, expires: soon },
      }] },
      { id: "i2", kind: "assistant", t: new Date(Date.now() - 1000).toISOString(), tools: [{
        id: "c2", name: "instance_props_set", status: "pending", level: "W",
        proposal: { id: "p_later", op: "instance.props.set", level: "W", title: "后面才过期的提案", args: {},
          plan: { changes: [{ what: "max-players", after: "10" }] }, expires: later },
      }] },
    ] });
    const dock = await waitDock(t, page, "马上过期的提案");
    // 剩一分钟以内才显示倒计时
    await t.until(() => dock.locator(".as-exp").isVisible(), "剩一分钟以内应显示倒计时");
    // 到点以后后端不会主动推结局：确认框换成下一件，且对话里立刻画成「已过期」
    await page.clock.fastForward(11000);
    await t.until(async () => ((await page.locator(".as-dock .as-dk").first().textContent()) || "").includes("后面才过期的提案"),
      "过期后应换成下一件", 8000);
    await t.until(() => page.locator(".as-oc.expired").isVisible(), "后端不推结局时对话里也应立刻出现已过期行");
    t.ok(((await page.locator(".as-oc.expired").textContent()) || "").includes("已过期"), "结局行应写「已过期」");

    // 只有这一件且自己过期（没有别的等着处理的）：回输入框、不写「作废」、给出「待确认的操作已过期」和「继续回复」
    const onlySoon = await page.evaluate(() => new Date(Date.now() + 10000).toISOString());
    await pushSession(t, { waiting: true, items: [
      { id: "i3", kind: "assistant", t: new Date(Date.now() - 1000).toISOString(), tools: [{
        id: "c3", name: "instance_props_set", status: "pending", level: "W",
        proposal: { id: "p_only", op: "instance.props.set", level: "W", title: "单独过期的提案", args: {},
          plan: { changes: [{ what: "pvp", after: "false" }] }, expires: onlySoon },
      }] },
    ] });
    await waitDock(t, page, "单独过期的提案");
    await page.clock.fastForward(11000);
    await waitComposer(t, page);
    await t.until(() => page.locator('.as-oc.expired:has-text("单独过期的提案")').isVisible(), "过期后对话里应画出已过期行");
    await t.until(async () => ((await page.locator(".as-stl").textContent()) || "").includes("待确认的操作已过期"), "输入框上方应写待确认的操作已过期");
    t.ok(!((await page.locator(".as-stl").textContent()) || "").includes("直接发新消息会让未确认的卡片作废"), "没有别的等着处理时不应写卡片作废提示");
    const contBtn = page.locator('.as-stl button:has-text("继续回复")');
    t.ok(await contBtn.isVisible(), "应带继续回复按钮");
    // continue 还会在仿真后端判一次到期，同步时钟，保留两端各自的检查。
    await t.state({ asst: { proposalNow: await page.evaluate(() => Date.now()) } });
    const [response] = await Promise.all([page.waitForResponse("**/continue"), contBtn.click()]);
    t.eq(response.status(), 200, "后端也应判定全部过期，允许继续回复");
    await t.until(() => page.locator('.as-md:has-text("接着说")').isVisible(), "点继续回复应走 continue 接口接着回复", 8000);
  },

  "局域网设备：模型和思考深度只显示不能改，服务器照常能换": async t => {
    await t.state({ local: false, ai: { ...AI_ON, local: false }, mcp: { reset: true, enabled: true, propose: MCP_PROPOSE } });
    // 本机以外的设备通过 /api/ops/proposals 看不到外部 AI 的提案
    const propsRes = await fetch(t.url("/api/ops/proposals"), { headers: { "X-Token": "mock" } }).then(r => r.json());
    t.eq(propsRes.data, [], "非本机设备 GET /api/ops/proposals 不应看到外部 AI 的提案");
    const page = await t.open("#/");
    await openDrawer(t);
    await t.until(() => page.locator(".as-ta").isVisible(), "局域网开着助手开关时应可对话");
    const chip = page.locator(".as-ch-model");
    t.eq(await chip.getAttribute("aria-disabled"), "true", "局域网设备模型芯片应只读");
    t.eq(await chip.getAttribute("data-tip"), "局域网设备不可更换模型，请在主机上修改", "悬停应说明原因");
    await chip.click({ force: true });
    await page.waitForTimeout(100);
    t.eq(await page.locator(".as-pop").count(), 0, "局域网设备点不开选模型浮层");
    const eff = page.locator(".as-ch-effort");
    t.ok(await eff.isVisible(), "Claude 协议应显示思考深度芯片");
    t.eq(await eff.getAttribute("aria-disabled"), "true", "局域网设备思考深度也应只读");
    const srv = page.locator(".as-ch-srv");
    t.eq(await srv.getAttribute("aria-disabled"), null, "局域网设备服务器芯片照常能点");
    await srv.click();
    await t.until(() => page.locator("#menus .k-menu").isVisible(), "服务器菜单应能打开");
  },

  "空会话换服务器：用新服务器重建这个空会话，不留下多余的空会话": async t => {
    await t.state({ ai: AI_ON, asst: { reset: true } });
    const page = await t.open("#/");
    await openDrawer(t);
    await t.until(() => page.locator(".as-ta").isVisible(), "应自动建好首条空会话");
    // 多建一条旧会话并在后端侧模拟 20 上限清理：顶替回来重取列表后不应再露出已删的那条
    await fetch(t.url("/api/assistant/sessions"), { method: "POST", headers: { "Content-Type": "application/json", "X-Token": "mock" }, body: JSON.stringify({ inst: "生存服 · 朋友" }) });
    await closeDrawer(t, page);
    await openDrawer(t);
    await t.until(() => page.locator(".as-ta").isVisible(), "重开抽屉同步 2 条会话");
    const oldId = t.mock.state.asst.sessions.find(s => s.inst === "").id;
    const prunedId = t.mock.state.asst.sessions.find(s => s.inst === "生存服 · 朋友").id;
    t.mock.state.asst.sessions = t.mock.state.asst.sessions.filter(s => s.id !== prunedId);
    const posts = [], dels = [];
    page.on("request", req => {
      if (req.url().includes("/api/assistant/sessions")) {
        if (req.method() === "POST") posts.push(req.postDataJSON());
        else if (req.method() === "DELETE") dels.push(req.url());
      }
    });
    await page.fill(".as-ta", "打了一半的问题");
    await page.click(".as-ch-srv");
    await t.until(() => page.locator("#menus .k-menu").isVisible(), "服务器菜单应打开");
    await page.click('#menus .k-menu .k-menu-it:has-text("机械动力整合包")');
    await t.until(() => t.mock.state.asst.sessions.length === 1 && t.mock.state.asst.sessions[0].inst === "机械动力整合包",
      "应只留下一个关联新服务器的会话");
    await t.until(async () => ((await page.locator(".as-ch-srv .as-ch-n").textContent()) || "").includes("机械动力整合包"), "服务器芯片应更新");
    t.eq(posts.length, 1, "应只发一次 POST");
    t.eq(posts[0], { inst: "机械动力整合包", replace: oldId }, "顶替空会话应传 replace 字段");
    t.eq(dels, [], "顶替空会话不应另发 DELETE");
    t.eq(await page.inputValue(".as-ta"), "打了一半的问题", "换服务器不能丢掉打了一半的字");
    await page.click('.as-hd button[aria-label="会话记录"]');
    await t.until(async () => (await page.locator(".as-sr").count()) === 1, "回来重取列表后应与后端清理结果一致，只剩 1 条");
  },

  "查询步骤：连续已完成的 R 级工具合成一行「已查看 N 项」，失败的单独一行写结论": async t => {
    await t.state({ ai: AI_ON });
    const page = await t.open("#/");
    await openDrawer(t);
    await pushSession(t, { items: [{ id: "i1", kind: "assistant", text: "让我先看看。", tools: [
      { id: "c1", name: "instance_console_tail", title: "查看控制台输出", level: "R", status: "done", args: { inst: "生存服 · 朋友", lines: 200 }, sent: "控制台内容" },
      { id: "c2", name: "instance_props_get", title: "读取 server.properties", level: "R", status: "done", args: { inst: "生存服 · 朋友" }, sent: "配置内容" },
      { id: "c3", name: "instance_mods_list", title: "查看模组清单", level: "R", status: "done", args: { inst: "生存服 · 朋友", q: "xaero" }, sent: "模组内容" },
      { id: "c4", name: "file_read", title: "读取本机文件", level: "R", status: "error", error: "没有权限读取这个文件", args: { path: "D:\\x\\a.log" } },
      { id: "c5", name: "instance_console_tail", title: "查看控制台输出", level: "R", status: "done", args: { inst: "生存服 · 朋友" }, sent: "又一段控制台内容" },
      { id: "c6", name: "instance_props_set", title: "修改 server.properties", level: "W", status: "confirmed", sent: "操作返回结果原文", proposal: { id: "p_ok", title: "修改 server.properties", outcome: "confirmed" } },
      { id: "c7", name: "instance_props_set", title: "覆盖配置文件", level: "W", status: "invalid", sent: "复查失败", proposal: { id: "p_inv", title: "覆盖配置文件", outcome: "invalid", error: "配置文件已被改动" } },
      { id: "c8", name: "instance_start", title: "启动服务器", level: "W", status: "canceled", sent: "已取消", proposal: { id: "p_can", title: "启动服务器", outcome: "canceled", reason: "已发新消息" } },
      { id: "c9", name: "modcart_add", title: "加入待装清单", level: "S", status: "running" },
    ] }] });
    const groups = page.locator(".as-rg");
    await t.until(async () => (await groups.count()) === 2, "应分成两组（失败的打断连续）");
    const g1 = groups.first();
    t.ok(((await g1.locator(".as-rgh").textContent()) || "").includes("已查看 3 项"), "前三个合成「已查看 3 项」");
    await g1.locator(".as-rgh").click();
    t.eq(await g1.locator(".as-rgi").count(), 3, "展开后应逐条列出");
    const firstRow = await g1.locator(".as-rgi").first().textContent();
    t.ok(firstRow.includes("查看控制台输出") && firstRow.includes("生存服 · 朋友"), "每条是「标题 + 对象」：" + firstRow);
    await g1.locator(".as-rgi").first().click();
    await t.until(() => page.locator("#dialogs .as-pre").isVisible(), "点开应显示发给 AI 的内容");
    t.ok(((await page.locator("#dialogs .as-pre").textContent()) || "").includes("控制台内容"), "应显示这一条工具返回的内容");
    await page.click('#dialogs button:has-text("关闭")');
    await t.until(() => page.locator("#dialogs .k-dlg").isHidden(), "关闭弹窗");
    const failRow = page.locator(".as-tr.error");
    t.eq(await failRow.count(), 1, "失败的应单独一行");
    t.ok(((await failRow.textContent()) || "").includes("没有权限读取这个文件"), "失败行应写结论");
    t.ok(((await groups.last().locator(".as-rgh").textContent()) || "").includes("已查看 1 项"), "失败后面的自己成一组");
    // 结局行可点开查看工具返回给 AI 的内容；正在跑的不可点；作废行写明 error 和 reason
    await page.locator('.as-oc.confirmed[data-t="c6"]').click();
    await t.until(() => page.locator('#dialogs .k-dlg:has-text("工具返回给 AI 的内容")').isVisible(), "点结局行应打开发给 AI 的内容弹窗");
    t.ok(((await page.locator("#dialogs .as-pre").textContent()) || "").includes("操作返回结果原文"), "弹窗应显示该操作返回给 AI 的内容");
    await page.click('#dialogs button:has-text("关闭")');
    await t.until(() => page.locator("#dialogs .k-dlg").isHidden(), "关闭弹窗");
    t.ok(((await page.locator('.as-oc.invalid[data-t="c7"]').textContent()) || "").includes("配置文件已被改动"), "作废行应写明 p.error");
    t.ok(((await page.locator('.as-oc.canceled[data-t="c8"]').textContent()) || "").includes("已发新消息"), "取消行应写明 p.reason");
    const runRow = page.locator('.as-tr.running[data-t="c9"]');
    t.eq(await runRow.evaluate(el => el.tagName), "DIV", "正在跑的工具行不应做成可点按钮");
    await runRow.click();
    t.eq(await page.locator("#dialogs .k-dlg").count(), 0, "点正在跑的工具行不应打开弹窗");
  },

  "用量圆环：有上限画比例弧、到上限变警告色、没有上限只画底圈、没有会话不显示": async t => {
    // 1. 有上限、没到上限：弧长是已用的比例，悬停写今日已用和上限
    await t.state({ ai: { ...AI_ON, quota: { assistant: 1000 }, today: { assistant: { requests: 1, tokens: 250 } } }, asst: { reset: true } });
    const page = await t.open("#/");
    await openDrawer(t);
    const arc = page.locator(".as-ring-arc");
    await t.until(async () => (await arc.count()) === 1, "有上限时应画弧");
    const dash = await arc.getAttribute("stroke-dasharray");
    const frac = parseFloat(dash.split(" ")[0]) / (2 * Math.PI * 6);
    t.ok(Math.abs(frac - 0.25) < 0.02, `弧长应是已用比例 1/4：${dash}`);
    const tip = await page.locator(".as-rib").getAttribute("data-tip");
    t.ok(tip.includes("今日已用 250 / 1,000 token"), "悬停应写今日已用和上限：" + tip);
    t.ok(!tip.includes("上下文"), "不写上下文长度（程序没有这个数）");

    // 2. 到上限：变警告色
    await t.state({ ai: { quota: { assistant: 1000 }, today: { assistant: { requests: 1, tokens: 1000 } } } });
    await closeDrawer(t, page);
    await openDrawer(t);
    await t.until(async () => (await page.locator(".as-ring.is-full").count()) === 1, "到上限应变警告色");

    // 3. 没有上限：只画底圈；发一句回复验证仿真后端今日额度不算缓存（1820+96=1916，不是 2940）
    await t.state({ ai: { quota: {}, today: { assistant: { requests: 1, tokens: 250 } } } });
    await closeDrawer(t, page);
    await openDrawer(t);
    await t.until(async () => (await page.locator(".as-ring-arc").count()) === 0, "没有上限时不画弧");
    t.eq(await page.locator(".as-ring").count(), 1, "底圈还在");
    const tip3 = await page.locator(".as-rib").getAttribute("data-tip");
    t.ok(tip3.includes("今日已用 250 token") && !tip3.includes("/"), "没有上限时悬停只写已用：" + tip3);
    await page.fill(".as-ta", "你好");
    await page.keyboard.press("Enter");
    await t.until(() => page.locator(".as-md").isVisible(), "应收到回复", 8000);
    await t.until(() => page.locator(".as-snd:not(.is-stop)").isVisible(), "回复完成", 8000);
    t.eq(t.mock.state.ai.today.assistant.tokens, 250 + 1820 + 96, "今日额度只算输入与输出，不计缓存");

    // 4. 没有会话（门页）：不显示圆环
    await t.state({ ai: { reset: true } });
    await closeDrawer(t, page);
    await openDrawer(t);
    await t.until(() => page.locator(".as-gt").isVisible(), "应显示门页");
    t.eq(await page.locator(".as-rib").count(), 0, "没有会话时不显示圆环");
  },

  "在助手里连接第一家服务商后直接能发送，不跳设置页": async t => {
    await t.state({ ai: { reset: true }, asst: { reset: true } });
    const page = await t.open("#/");
    await openDrawer(t);
    await t.until(() => page.locator('.as-gt button:has-text("连接服务商")').isVisible(), "门页应有「连接服务商」");
    await page.click('.as-gt button:has-text("连接服务商")');
    await t.until(() => page.locator(".aic-dlg .aic-r").first().isVisible(), "应直接打开连接弹窗");
    t.ok(await page.evaluate(() => location.hash !== "#/settings/ai"), "不应跳到设置页");
    await page.click('.aic-dlg .aic-r:has-text("DeepSeek")');
    await page.fill('.aic-dlg input[aria-label="API Key"]', "sk-test-deepseek");
    await page.click('.aic-dlg button:has-text("连接")');
    await t.until(() => page.locator(".aic-dlg .aic-r-mono").first().isVisible(), "应到选模型一步", 8000);
    await page.locator(".aic-dlg .aic-r-mono").first().click();
    await t.until(() => page.locator(".aic-dlg").isHidden(), "连好后弹窗应关闭", 8000);
    await t.until(() => page.locator(".as-ta").isVisible(), "连好以后马上能用");
    await page.fill(".as-ta", "你好");
    await page.keyboard.press("Enter");
    await t.until(() => page.locator(".as-md").isVisible(), "应能正常对话", 8000);
    const st = await page.evaluate(() => fetch("/api/ai/settings").then(r => r.json()));
    t.eq(st.data.profiles.length, 1, "应保存这一家服务商");
    t.ok(st.data.active, "应设为使用中");
  },

  "选模型：空会话直接切换、会话有内容同家换模型直接切换": async t => {
    await t.state({ ai: TWO_PROVIDERS, asst: { reset: true } });
    const page = await t.open("#/");
    await openDrawer(t);
    await t.until(() => page.locator(".as-ta").isVisible(), "输入框应就绪");
    // 1. 空会话：直接切换，不问；会话跟着换成新的一家，仍只有一个
    await page.fill(".as-ta", "先打了字");
    await page.click(".as-ch-model");
    await t.until(() => page.locator(".as-pop").isVisible(), "应打开选模型浮层");
    await t.until(async () => (await page.locator(".as-pop-gp").count()) >= 2, "应按服务商分组");
    await page.locator(".as-pop-it", { hasText: "qwen-plus" }).first().click();
    await t.until(() => t.mock.state.ai.active === "p2", "空会话应直接切换使用中的服务商");
    await t.until(() => t.mock.state.asst.sessions.length === 1 && t.mock.state.asst.sessions[0].ai.id === "p2", "空会话应换成新的一家，不多留一个");
    t.eq(await page.locator("#dialogs .k-dlg").count(), 0, "空会话不弹确认框");
    await t.until(async () => ((await page.locator(".as-ch-model .as-ch-n").textContent()) || "") === "qwen-plus", "模型芯片应更新");

    t.eq(await page.inputValue(".as-ta"), "先打了字", "换模型不能丢掉打了一半的字");

    // 2. 会话有内容、同家换模型（非 Claude 协议、能力和图片不冲突）：直接切换
    await page.fill(".as-ta", "你好");
    await page.keyboard.press("Enter");
    await t.until(() => page.locator(".as-md").isVisible(), "先让会话有内容", 8000);
    await t.until(() => page.locator(".as-snd:not(.is-stop)").isVisible(), "回复完", 8000);
    await page.click(".as-ch-model");
    await t.until(() => page.locator(".as-pop").isVisible(), "应打开选模型浮层");
    await page.locator(".as-pop-it", { hasText: "qwen3.8-flash" }).first().click();
    await t.until(() => t.mock.state.ai.profiles.find(p => p.id === "p2").model === "qwen3.8-flash", "同家换模型应直接生效");
    t.eq(await page.locator("#dialogs .k-dlg").count(), 0, "同家换模型不弹确认框");
    t.eq(t.mock.state.asst.sessions.length, 1, "同家换模型不新建会话");
  },

  "选模型：会话有内容换到另一家，先确认「切换服务商并新建会话」，确认后切换并新建": async t => {
    await t.state({ ai: TWO_PROVIDERS, asst: { reset: true } });
    const page = await t.open("#/");
    await openDrawer(t);
    await t.until(() => page.locator(".as-ta").isVisible(), "输入框应就绪");
    await page.click('.as-hd button[aria-label="新会话"]');
    await page.click('#menus .k-menu .k-menu-it:has-text("生存服 · 朋友")');
    await t.until(async () => ((await page.locator(".as-ch-srv .as-ch-n").textContent()) || "").includes("生存服 · 朋友"), "应切到关联服务器的会话");
    await page.fill(".as-ta", "你好");
    await page.keyboard.press("Enter");
    await t.until(() => page.locator(".as-snd:not(.is-stop)").isVisible(), "回复完", 8000);
    const oldCount = t.mock.state.asst.sessions.length;
    const oldCurId = t.mock.state.asst.sessions.find(s => s.inst === "生存服 · 朋友").id;

    await page.click(".as-ch-model");
    await t.until(() => page.locator(".as-pop").isVisible(), "应打开选模型浮层");
    await page.locator(".as-pop-it", { hasText: "qwen-plus" }).first().click();
    await t.until(() => page.locator('#dialogs .k-dlg:has-text("切换服务商并新建会话")').isVisible(), "换家应先弹确认框");
    const dlgText = await page.locator("#dialogs .k-dlg").textContent();
    t.ok(dlgText.includes("将切换至所选服务商并新建会话，当前会话保留在会话记录中。"), "确认框正文照定稿");
    await page.click('#dialogs .k-dlg button:has-text("取消")');
    await t.until(() => page.locator("#dialogs .k-dlg").isHidden(), "取消后确认框关闭");
    t.eq(t.mock.state.ai.active, "main", "取消后不切换");
    await page.fill(".as-ta", "接着问");

    await page.click(".as-ch-model");
    await t.until(() => page.locator(".as-pop").isVisible(), "应打开选模型浮层");
    await page.locator(".as-pop-it", { hasText: "qwen-plus" }).first().click();
    await t.until(() => page.locator('#dialogs .k-dlg:has-text("切换服务商并新建会话")').isVisible(), "应再次弹确认框");
    await page.click('#dialogs .k-dlg button:has-text("切换并新建")');
    await t.until(() => t.mock.state.ai.active === "p2", "确认后应切换使用中的服务商");
    await t.until(() => t.mock.state.asst.sessions.length === oldCount + 1, "确认后应新建会话，旧会话保留");
    const fresh = t.mock.state.asst.sessions.find(s => s.id !== oldCurId && s.inst === "生存服 · 朋友");
    t.ok(fresh, "新会话应沿用同一台服务器");
    t.ok(t.mock.state.asst.sessions.some(s => s.id === oldCurId), "旧会话保留在会话记录中");
    t.eq(await page.inputValue(".as-ta"), "接着问", "打了一半的字带到新会话");

    // 回到旧会话：说明不能接着用；换回原来那家的模型后直接能用，不用再新建
    await page.click('.as-hd button[aria-label="会话记录"]');
    await page.click(`.as-sr[data-sid="${oldCurId}"]`);
    await t.until(async () => ((await page.locator(".as-stl").textContent()) || "").includes("不能接着用"), "旧会话应说明不能接着用");
    t.eq(await page.inputValue(".as-ta"), "", "字是给新会话打的，不带进旧会话");
    await page.click(".as-ch-model");
    await page.locator(".as-pop-it", { hasText: "deepseek-flash" }).first().click();
    await t.until(() => t.mock.state.ai.active === "main", "应直接换回原来那家");
    t.eq(await page.locator("#dialogs .k-dlg").count(), 0, "换回原来那家不用先问");
    await t.until(async () => !((await page.locator(".as-stl").textContent()) || "").includes("不能接着用"), "旧会话又能接着用");
    t.eq(t.mock.state.asst.sessions.length, oldCount + 1, "没有多建会话");
  },

  "选模型：两份自定义接口是两家，换 Claude 模型也接不上，都要先问；取失败的列表下次打开再试": async t => {
    const custom = (id, port, model, more) => ({ id, preset: "custom", protocol: "openai", baseUrl: `http://${id}.example.com:${port}/v1`, model, key: "sk-" + id, ...more });
    await t.state({ ai: { reset: true, profiles: [custom("c1", 7001, "one"), custom("c2", 7002, "two"),
      { id: "cl", preset: "claude", protocol: "anthropic", baseUrl: "https://api.anthropic.com", model: "claude-opus-5-6", key: "sk-cl" }], active: "c1" }, asst: { reset: true } });
    const page = await t.open("#/");
    let fails = 0;
    await page.route("**/api/ai/models", async route => {
      const { id } = JSON.parse(route.request().postData());
      if (id !== "c2") return route.continue();
      fails++;
      return route.fulfill({ status: 502, json: { ok: false, error: "连不上" } });
    });
    t.allowErrors = true; // 故意让一家取不到
    await openDrawer(t);
    const say = async text => {
      await page.fill(".as-ta", text);
      await page.keyboard.press("Enter");
      await t.until(() => page.locator(".as-a").count(), "应有回复");
      await t.until(() => page.locator(".as-snd:not(.is-stop)").isVisible(), "回复完", 8000);
    };
    const pick = async name => {
      await page.click(".as-ch-model");
      await page.locator(".as-pop-it", { hasText: name }).first().click();
    };
    const asked = page.locator('#dialogs .k-dlg:has-text("切换服务商并新建会话")');
    await t.until(() => page.locator(".as-ta").isVisible(), "输入框应就绪");
    await say("你好");
    await page.click(".as-ch-model");
    await page.waitForSelector(".as-pop-err");
    t.eq(fails, 1, "第一次打开取一次");
    await page.evaluate(() => document.querySelector(".as-msgs").dispatchEvent(new Event("scroll")));
    t.ok(await page.locator(".as-pop").isVisible(), "对话滚动时选模型的浮层不该关掉");
    t.eq((await page.locator(".as-pop-gp").allInnerTexts()).slice(0, 2), ["自定义接口 · c1.example.com", "自定义接口 · c2.example.com"], "两份自定义接口带主机名");
    await page.locator(".as-pop-it", { hasText: "two" }).first().click();
    await asked.waitFor();
    await page.click('#dialogs .k-dlg button:has-text("取消")');
    await asked.waitFor({ state: "detached" });
    await page.click(".as-ch-model");
    await t.until(() => fails === 2, "取失败的下次打开应再试");
    await page.locator(".as-pop-it", { hasText: "claude-opus-5-6" }).first().click();
    await asked.waitFor();
    await page.click('#dialogs .k-dlg button:has-text("切换并新建")');
    await t.until(() => t.mock.state.ai.active === "cl", "切到 Claude");
    await t.until(() => page.locator(".as-a").count().then(n => n === 0), "应是新会话");
    await say("你好");
    await pick("claude-sonnet-5-5");
    await asked.waitFor();
    await page.click('#dialogs .k-dlg button:has-text("取消")');
    await asked.waitFor({ state: "detached" });

    // 同家换模型按 staleFor 判断：tools===false 不先问；adviceOnly 会话换模型要问；会话有图换 vision===false 要问
    await t.state({ ai: { reset: true, profiles: [
      { id: "ol", preset: "ollama", protocol: "openai", baseUrl: "http://localhost:11434/v1/", model: "llama3.1", toolCapability: "multi" },
      { id: "qw", preset: "qwen", protocol: "openai", baseUrl: "https://dashscope.aliyuncs.com/compatible-mode/v1", model: "qwen-plus", key: "sk-qw" },
    ], active: "ol" }, asst: { reset: true } });
    await page.reload();
    await openDrawer(t);
    await t.until(() => page.locator(".as-ta").isVisible(), "Ollama 抽屉就绪");
    await say("你好");
    await pick("qwen3:8b"); // ollama qwen3:8b 的 tools === false，同家不先问
    await t.until(() => t.mock.state.ai.profiles.find(p => p.id === "ol").model === "qwen3:8b", "目标模型 tools===false 不应先问、直接切换");
    t.eq(await asked.count(), 0, "tools===false 不弹确认框");
    // adviceOnly 会话同家换模型要问
    await pushSession(t, { adviceOnly: true, sessionModel: "qwen3:8b", profile: "ol", items: [{ id: "i1", kind: "user", text: "你好" }] });
    await pick("llama3.1");
    await asked.waitFor();
    await page.click('#dialogs .k-dlg button:has-text("取消")');
    await asked.waitFor({ state: "detached" });
    // 有图的会话同家换到 vision===false 要问
    await t.state({ ai: { active: "qw" }, asst: { reset: true } });
    await page.reload();
    await openDrawer(t);
    await t.until(() => page.locator(".as-ta").isVisible(), "通义抽屉就绪");
    await page.locator('#assistant-root input[type="file"]').nth(0).setInputFiles({ name: "shot.png", mimeType: "image/png", buffer: PNG_1X1 });
    await t.until(async () => (await page.locator(".as-fl .as-fc").count()) === 1, "图片已挂载");
    await page.fill(".as-ta", "看图");
    await page.click(".as-snd");
    await t.until(() => page.locator(".as-a").count(), "带图回复完成");
    await t.until(() => page.locator(".as-snd:not(.is-stop)").isVisible(), "带图回复结束", 8000);
    await pick("qwen3.8-flash"); // qwen3.8-flash vision === false
    await asked.waitFor();
    await page.click('#dialogs .k-dlg button:has-text("取消")');
  },

  "在设置页换了服务商再打开助手：停着的空会话换成新的一家，直接能用": async t => {
    await t.state({ ai: TWO_PROVIDERS, asst: { reset: true } });
    const page = await t.open("#/");
    await openDrawer(t);
    await t.until(() => page.locator(".as-ta").isVisible(), "输入框应就绪");
    // 1. 不刷新页面，在设置页换服务商再打开抽屉：空会话自动换掉
    await closeDrawer(t, page);
    await page.evaluate(() => fetch("/api/ai/profiles/p2/use", { method: "POST", headers: { "X-Token": "mock", "Content-Type": "application/json" }, body: "{}" }));
    await openDrawer(t);
    await t.until(() => t.mock.state.asst.sessions.length === 1 && t.mock.state.asst.sessions[0].ai.id === "p2", "不刷新页面空会话也应换成新的一家");
    await t.until(() => page.locator(".as-ta").isEnabled(), "输入框应能用");
    t.ok(!((await page.locator(".as-stl").textContent()) || "").includes("不能接着用"), "不该让人再去点开启新对话");
    // 2. 连续再换回原来那家，空会话照样能换掉、一直能用
    await closeDrawer(t, page);
    await page.evaluate(() => fetch("/api/ai/profiles/main/use", { method: "POST", headers: { "X-Token": "mock", "Content-Type": "application/json" }, body: "{}" }));
    await openDrawer(t);
    await t.until(() => t.mock.state.asst.sessions.length === 1 && t.mock.state.asst.sessions[0].ai.id === "main", "连续换服务商空会话应再次换掉");
    await t.until(() => page.locator(".as-ta").isEnabled(), "连续换完输入框仍应能用");
    t.ok(!((await page.locator(".as-stl").textContent()) || "").includes("不能接着用"), "连续换服务商不应卡在旧会话");
    // 3. 刷新页面后再换一次同样成立
    await closeDrawer(t, page);
    await page.evaluate(() => fetch("/api/ai/profiles/p2/use", { method: "POST", headers: { "X-Token": "mock", "Content-Type": "application/json" }, body: "{}" }));
    await page.reload();
    await openDrawer(t);
    await t.until(() => t.mock.state.asst.sessions.length === 1 && t.mock.state.asst.sessions[0].ai.id === "p2", "刷新后空会话也应换成新的一家");
    await t.until(() => page.locator(".as-ta").isEnabled(), "输入框应能用");
  },

  "确认框：第一件还在执行时能处理下一件；后面又来新的，正在填的拒绝理由还在": async t => {
    await t.state({ ai: AI_ON, asst: { reset: true }, mcp: { reset: true, enabled: true, propose: [
      { op: "instance.backup.create", title: "创建备份", actor: "Codex", args: { inst: "生存服 · 朋友" } },
      { op: "instance.props.set", title: "修改服务器配置", actor: "Codex", args: { inst: "生存服 · 朋友" } }] } });
    const page = await t.open("#/");
    await openDrawer(t);
    await waitDock(t, page, "创建备份");
    t.eq(await page.innerText(".as-dk-pos"), "1 / 2", "两件排队");
    // 确认第一件：请求一直不回来（像备份那样要几分钟），后端已经把它移出队列
    let release;
    await page.route("**/confirm", async route => { await new Promise(r => { release = r; }); await route.continue(); });
    await page.click('.as-dk button:has-text("确认执行")');
    await t.until(() => page.locator('.as-dk button:has-text("正在执行…")').isDisabled(), "执行途中键不能再点");
    const first = t.mock.state.mcp.pending.shift();
    await t.state({ mcp: {} });
    await waitDock(t, page, "修改服务器配置");
    t.eq(await page.locator(".as-dk-pos").count(), 0, "只剩一件不写位置");
    // 第二件照常能点；填理由时来了时间更早的会话提案和外部提案，正在处理的不被挤走、字还在
    await page.click('.as-dk button:has-text("拒绝")');
    await page.fill(".as-rs input", "先不改");
    await pushSession(t, { waiting: true, items: [{ id: "i_early", kind: "assistant", t: new Date(Date.now() - 600e3).toISOString(), tools: [{
      id: "c_early", name: "instance_stop", status: "pending", level: "W",
      proposal: { id: "p_early", op: "instance.stop", level: "W", title: "更早开始的会话提案", args: {},
        plan: { summary: "停止服务器" }, expires: new Date(Date.now() + 300e3).toISOString() },
    }] }] });
    await t.until(() => page.locator(".as-dk-pos").innerText().then(x => x === "1 / 2").catch(() => false), "位置应更新为 1 / 2");
    t.ok(((await page.locator(".as-dk-title").textContent()) || "").includes("修改服务器配置"), "正在处理的那一件不能被时间更早的会话提案挤走");
    t.eq(await page.inputValue(".as-rs input"), "先不改", "正在填的拒绝理由不能丢");
    await page.click('.as-dk button:has-text("确认拒绝")');
    await t.until(() => t.mock.state.mcp.rejected.some(x => x.reason === "先不改"), "拒绝应带上理由");
    await waitDock(t, page, "更早开始的会话提案");
    t.mock.state.mcp.pending.push(first); // 放行前放回去，让那次确认照常走完
    release();
  },

  "助手执行中：仿真后端拒绝普通消息、带附件的消息和继续回复": async t => {
    await t.state({ ai: AI_ON, asst: { reset: true } });
    const page = await t.open("#/");
    await openDrawer(t);
    const id = await pushSession(t, { items: [{ id: "i1", kind: "assistant", tools: [runningTool()] }] });
    await page.waitForSelector(".as-tr.running");
    t.allowStatus(409);
    const responses = await page.evaluate(async id => {
      const { api } = await import("./js/core/api.js");
      const form = new FormData();
      form.append("text", "下一条");
      form.append("file_0", new File(["sample"], "sample.txt", { type: "text/plain" }));
      const replies = [];
      for (const [path, body] of [["messages", { text: "下一条" }], ["messages", form], ["continue", {}]]) {
        try {
          await api.post(`/api/assistant/sessions/${id}/${path}`, body);
          replies.push(200);
        } catch (e) { replies.push([e.status, e.raw]); }
      }
      return replies;
    }, id);
    t.eq(responses, Array(3).fill([409, "正在执行…"]), "执行完成前不得提前开新一轮");
    t.eq(t.mock.state.asst.sessions[0].items.length, 1, "没有新增消息");
  },

  "助手执行中：同批读取卡处理完不提前接续或残留待确认提示": async t => {
    await t.state({ ai: AI_ON, asst: { reset: true } });
    const page = await t.open("#/");
    await openDrawer(t);
    const read = { id: "r1", name: "file_read", title: "读取本机文件", level: "R", status: "pending",
      proposal: { id: "rd_1", kind: "read", path: "sample.log", label: "sample.log" } };
    await pushSession(t, { waiting: true, items: [{ id: "i1", kind: "assistant", tools: [runningTool(), read] }] });
    const dock = await waitDock(t, page, "读取本机文件");
    await dock.locator('[data-act="rdno"]').click();
    await waitComposer(t, page);
    const s = t.mock.state.asst.sessions[0];
    t.eq([s.waiting, s.busy, s.items.length], [false, false, 1], "另一项还在执行，不能自动回复");
    await t.until(async () => !/待确认|直接发新消息/.test(await page.textContent(".as-stl")), "旧提示应清除");
    t.ok(await page.locator(".as-tr.running").isVisible(), "仍显示执行中的操作");
  },

  "助手执行中：单独收到工具行增删时及时更新发送键": async t => {
    await t.state({ ai: AI_ON, asst: { reset: true } });
    const page = await t.open("#/");
    await openDrawer(t);
    await page.fill(".as-ta", "保留草稿");
    await t.until(() => t.mock.state.asst.sessions[0]?.subs.size > 0, "会话事件流应就绪");
    const emit = e => {
      for (const stream of t.mock.state.asst.sessions[0].subs) stream.write(`data: ${JSON.stringify(e)}\n\n`);
    };
    emit({ type: "item", item: { id: "i1", kind: "assistant", tools: [runningTool()] } });
    await page.waitForSelector(".as-tr.running");
    t.eq(await page.getAttribute(".as-snd", "aria-disabled"), "true", "执行中立即拦住发送");
    emit({ type: "remove", id: "i1" });
    await page.waitForSelector(".as-tr.running", { state: "detached" });
    t.eq(await page.getAttribute(".as-snd", "aria-disabled"), null, "移除后可再次发送");
    t.eq(await page.inputValue(".as-ta"), "保留草稿", "更新不清除输入");
  },

  "助手确认后重新加载：操作执行中不再询问，不会过期，结束后只接一次结果": async t => {
    await t.state({ ai: AI_ON, asst: { reset: true } });
    const page = await t.open("#/", { setup: ctx => ctx.clock.install() });
    await openDrawer(t);
    await page.fill(".as-ta", "把人数改成 10");
    await page.press(".as-ta", "Enter");
    const dock = await waitDock(t, page, "修改 server.properties");
    const asst = t.mock.state.asst;
    let release;
    asst.confirmGate = new Promise(r => { release = r; });
    const running = page.locator('.as-tr.running:has-text("修改 server.properties")');
    try {
      await dock.getByText("确认执行", { exact: true }).click();
      await t.until(() => asst.executed.length === 1, "后端已接受确认");
      await t.until(() => running.isVisible(), "当前页面显示正在执行");
      await page.reload();
      await openDrawer(t);
      await t.until(() => running.isVisible(), "刷新后仍显示正在执行");
      t.eq(await page.locator(".as-dock .as-dk").count(), 0, "不再显示确认框");
      await page.clock.fastForward(310000);
      t.eq(await page.locator(".as-oc.expired").count(), 0, "超过原有效期没有变成过期");
      t.ok(!/待确认|已过期|继续回复/.test(await page.textContent(".as-stl") || ""), "不提示待确认或继续");
      await page.fill(".as-ta", "下一条草稿");
      t.eq(await page.getAttribute(".as-snd", "aria-disabled"), "true", "本次操作完成前不能发新消息作废它");
      t.eq(asst.executed.length, 1, "没有重复发起操作");
    } finally { release(); }
    await t.until(() => page.locator(".as-oc.confirmed").isVisible(), "收到真实结局");
    await t.until(async () => (await page.getAttribute(".as-snd", "aria-label")) === "发送消息" && !(await page.getAttribute(".as-snd", "aria-disabled")), "自动接续后可以发送");
    t.eq(await page.inputValue(".as-ta"), "下一条草稿", "期间草稿保留");
    t.eq(await running.count(), 0, "执行中状态收起");
    t.eq(await page.locator(".as-oc.confirmed").count(), 1, "结果只有一条");
  },

  "确认框：执行得比有效期还久，不当成过期": async t => {
    await t.state({ ai: AI_ON, asst: { reset: true } });
    const page = await t.open("#/", { setup: ctx => ctx.clock.install() });
    await openDrawer(t);
    await t.until(() => page.locator(".as-ta").isVisible(), "输入框应就绪");
    let confirm;
    await page.route("**/confirm", route => { confirm = route; });
    const expires = await page.evaluate(() => new Date(Date.now() + 10000).toISOString());
    await pushSession(t, { waiting: true, items: [{ id: "i1", kind: "assistant", tools: [{ id: "c1", name: "instance_backup_create", title: "创建备份", level: "W", status: "pending", args: {},
      proposal: { id: "p-long", op: "instance.backup.create", title: "创建备份", level: "W", args: {}, expires } }] }] });
    await waitDock(t, page, "创建备份");
    await page.waitForSelector(".as-dk .as-exp");
    await page.click('.as-dk button:has-text("确认执行")');
    await t.until(() => !!confirm, "应发出确认");
    await page.clock.fastForward(11000);
    await page.waitForSelector(".as-dk .as-exp", { state: "hidden" });
    t.ok(await page.locator('.as-dk button:has-text("正在执行…")').isVisible(), "还在执行，确认框应留着");
    t.eq(await page.locator('.as-tr:has-text("已过期")').count(), 0, "对话里不该写已过期");
    await confirm.fulfill({ json: { ok: true, data: {} } });
  },

  "清空全部、删掉最后一条以后点返回对话：接上新会话，能直接发送": async t => {
    await t.state({ ai: AI_ON, asst: { reset: true } });
    const page = await t.open("#/");
    await openDrawer(t);
    const back = async () => {
      await page.click('.as-hd button[aria-label="返回对话"]');
      await t.until(() => t.mock.state.asst.sessions.length === 1 && t.mock.state.asst.sessions[0].subs.size > 0, "应有一个连着的新会话");
      t.eq(await page.locator(".as-sl").count(), 0, "上一个会话的提示不该留着");
      await page.fill(".as-ta", "你好");
      await page.keyboard.press("Enter");
      await t.until(() => page.locator(".as-u").count(), "应能直接发送");
      await t.until(() => page.locator(".as-snd:not(.is-stop)").isVisible(), "回复完", 8000);
    };
    await pushSession(t, { needReply: true, items: [{ id: "i1", kind: "user", text: "旧的" }] });
    await t.until(() => page.locator(".as-sl").count(), "先有一条提示");
    await page.click('.as-hd button[aria-label="会话记录"]');
    await page.click('.as-lf button:has-text("清空全部")');
    await page.click('.k-mask:not(.is-leave) .k-dlg button:has-text("清空全部")');
    await t.until(() => t.mock.state.asst.sessions.length === 0, "应清空");
    await page.waitForSelector(".k-mask", { state: "detached" });
    await back();
    await page.click('.as-hd button[aria-label="会话记录"]');
    await page.click(".as-sr .as-sr-more");
    await page.click('.k-menu .k-menu-it:has-text("删除会话")');
    await page.click('.as-sr-del button:has-text("删除")');
    await t.until(() => t.mock.state.asst.sessions.length === 0, "应删掉");
    await back();
  },

  "第一次打开时建会话失败：抽屉里有内容，不是空白": async t => {
    await t.state({ ai: AI_ON, asst: { reset: true } });
    const page = await t.open("#/");
    t.allowErrors = true; // 故意让新建失败
    await page.route("**/api/assistant/sessions", route => (route.request().method() === "POST" ? route.fulfill({ status: 500, json: { ok: false, error: "写不进去" } }) : route.continue()));
    await openDrawer(t);
    await page.waitForSelector(".k-toast.is-err");
    t.ok(await page.locator(".as-gt").isVisible(), "应显示空会话的内容");
  },

  "对话整块重画时，打了一半的字和焦点都在": async t => {
    await t.state({ ai: AI_ON, asst: { reset: true } });
    const page = await t.open("#/");
    await openDrawer(t);
    await t.until(() => page.locator(".as-ta").isVisible(), "输入框应就绪");
    await page.fill(".as-ta", "打了一半");
    await pushSession(t, { items: [{ id: "x1", kind: "assistant", text: "重连后补上的回答" }] });
    await t.until(() => page.locator('.as-a:has-text("重连后补上的回答")').isVisible(), "应整块重画");
    t.eq(await page.evaluate(() => [document.querySelector(".as-ta").value, document.activeElement === document.querySelector(".as-ta")]), ["打了一半", true], "字和焦点都在");
  },

  "选模型：正在回复时模型芯片灰着，点了说「AI 正在回复，请先停止或等待完成」": async t => {
    await t.state({ ai: AI_ON, asst: { reset: true, slow: 300 } });
    const page = await t.open("#/");
    await openDrawer(t);
    await t.until(() => page.locator(".as-ta").isVisible(), "输入框应就绪");
    await page.fill(".as-ta", "服务器有点卡");
    await page.keyboard.press("Enter");
    const chip = page.locator(".as-ch-model");
    await t.until(async () => (await chip.getAttribute("aria-disabled")) === "true", "回复中模型芯片应灰着");
    t.eq(await chip.getAttribute("data-hold"), "AI 正在回复，请先停止或等待完成", "点的时候应说原因");
    await chip.click({ force: true });
    await page.waitForTimeout(100);
    t.eq(await page.locator(".as-pop").count(), 0, "回复中点不开选模型浮层");
    await t.state({ asst: { slow: 0 } });
  },

  "新建会话防重入，迟到的新建结果不抢走已打开的会话并删掉多余空会话": async t => {
    await t.state({ ai: AI_ON, asst: { reset: true } });
    const page = await t.open("#/");
    await openDrawer(t);
    await t.until(() => page.locator(".as-ta").isVisible(), "首条会话应就绪");
    await page.click('.as-hd button[aria-label="新会话"]');
    await page.click('#menus .k-menu .k-menu-it:has-text("机械动力整合包")');
    await t.until(async () => ((await page.locator(".as-ch-srv .as-ch-n").textContent()) || "").includes("机械动力整合包"), "先建好第二条会话");
    const keptIds = new Set(t.mock.state.asst.sessions.map(s => s.id));
    const targetId = t.mock.state.asst.sessions.find(s => s.inst === "").id;

    let release, postCount = 0;
    await page.route("**/api/assistant/sessions", async route => {
      if (route.request().method() !== "POST") return route.continue();
      postCount++;
      await new Promise(r => { release = r; });
      await route.continue();
    });
    // 连续两次点同一个「新会话 → 生存服 · 朋友」，请求途中不重复发
    for (let i = 0; i < 2; i++) {
      await page.click('.as-hd button[aria-label="新会话"]');
      await page.click('#menus .k-menu .k-menu-it:has-text("生存服 · 朋友")');
    }
    await t.until(() => !!release, "新建请求已发出");
    await page.waitForTimeout(80);
    t.eq(postCount, 1, "请求途中再点同样的新建不应重复发");

    // 趁新建还没回来，去历史里打开另一条会话
    await page.click('.as-hd button[aria-label="会话记录"]');
    await page.click(`.as-sr[data-sid="${targetId}"]`);
    await t.until(async () => ((await page.locator(".as-ch-srv .as-ch-n").textContent()) || "").includes("不指定服务器"), "应切到用户点的会话");

    // 放行迟到的新建结果：不能抢走当前会话，并把刚建的空会话删掉。
    // 请求放行以后才送达后端，在此之前会话只有原有的两条。先等新建的响应回来，再等多出的那条被删掉
    const [late] = await Promise.all([
      page.waitForResponse(r => r.request().method() === "POST" && r.url().endsWith("/api/assistant/sessions")),
      release(),
    ]);
    t.ok(late.ok(), "迟到的新建应成功");
    await t.until(() => t.mock.state.asst.sessions.every(s => keptIds.has(s.id)), "迟到的空会话应被删掉", 5000);
    await page.waitForTimeout(100);
    t.ok(((await page.locator(".as-ch-srv .as-ch-n").textContent()) || "").includes("不指定服务器"), "迟到的新建结果不能抢走当前会话");
    t.eq(t.mock.state.asst.sessions.length, 2, "只保留原有的两条会话");
  },

  "附件和草稿只属于一个会话：处理中或发送中切走不串号，删当前会话或清空时清掉待发附件": async t => {
    await t.state({ ai: AI_ON, asst: { reset: true } });
    const page = await t.open("#/");
    await openDrawer(t);
    await t.until(() => page.locator(".as-ta").isVisible(), "S1 就绪");
    const s1Id = t.mock.state.asst.sessions[0].id;
    await page.click('.as-hd button[aria-label="新会话"]');
    await page.click('#menus .k-menu .k-menu-it:has-text("生存服 · 朋友")');
    await t.until(() => t.mock.state.asst.sessions.length === 2, "S2 就绪");
    const s2 = t.mock.state.asst.sessions.find(s => s.id !== s1Id);
    const s2Id = s2.id;
    await t.until(() => s2.subs.size > 0, "S2 事件流已连接");
    await page.waitForSelector('.as-ch-srv .as-ch-n:has-text("生存服 · 朋友")');

    // 1. doSend 途中切到 S1 并写草稿、挂附件：S2 发送成功后不清空 S1
    const sendURL = `**/api/assistant/sessions/${s2Id}/messages`;
    let send;
    await page.route(sendURL, route => { send = route; });
    const fileInput = page.locator('#assistant-root input[type="file"]').nth(1);
    await fileInput.setInputFiles({ name: "s2.txt", mimeType: "text/plain", buffer: Buffer.from("s2", "utf8") });
    await t.until(async () => (await page.locator(".as-fl .as-fc").count()) === 1, "S2 挂上附件");
    await page.fill(".as-ta", "发给 S2");
    await page.click(".as-snd");
    await t.until(() => !!send, "S2 发送请求已发出");

    await page.click('.as-hd button[aria-label="会话记录"]');
    await page.click(`.as-sr[data-sid="${s1Id}"]`);
    await t.until(async () => ((await page.locator(".as-ch-srv .as-ch-n").textContent()) || "").includes("不指定服务器"), "已切到 S1");
    await page.fill(".as-ta", "S1 的草稿");
    await fileInput.setInputFiles({ name: "s1.txt", mimeType: "text/plain", buffer: Buffer.from("s1", "utf8") });
    await t.until(async () => (await page.locator('.as-fl .as-fc:has-text("s1.txt")').count()) === 1, "S1 挂上附件");
    const [sent] = await Promise.all([page.waitForResponse(sendURL), send.continue()]);
    t.ok(sent.ok(), "S2 发送成功");
    await sent.finished();
    await page.evaluate(() => new Promise(requestAnimationFrame));
    t.eq(await page.inputValue(".as-ta"), "S1 的草稿", "S2 发送完成不能清掉 S1 的草稿");
    t.eq(await page.locator('.as-fl .as-fc:has-text("s1.txt")').count(), 1, "S2 发送完成不能清掉 S1 的附件");

    // 2. addFiles 处理途中切走：处理完的附件丢掉，不落到新会话里
    await page.evaluate(() => {
      const orig = File.prototype.text;
      File.prototype.text = async function () {
        File.prototype.text = orig;
        const text = await orig.call(this);
        await new Promise(resolve => { window.__finishRead = resolve; });
        return text;
      };
    });
    await fileInput.setInputFiles({ name: "slow.txt", mimeType: "text/plain", buffer: Buffer.from("slow", "utf8") });
    await page.waitForFunction(() => !!window.__finishRead);
    await page.click('.as-hd button[aria-label="会话记录"]');
    await page.click(`.as-sr[data-sid="${s2Id}"]`);
    await t.until(async () => ((await page.locator(".as-ch-srv .as-ch-n").textContent()) || "").includes("生存服 · 朋友"), "切到 S2");
    await page.evaluate(() => {
      window.__finishRead();
      delete window.__finishRead;
      return new Promise(requestAnimationFrame);
    });
    t.eq(await page.locator('.as-fl .as-fc:has-text("slow.txt")').count(), 0, "处理途中切走后慢附件应丢掉");

    // 3. 删除当前会话清掉待发附件
    await page.evaluate(() => { delete File.prototype.text; });
    await fileInput.setInputFiles({ name: "del-cur.txt", mimeType: "text/plain", buffer: Buffer.from("x", "utf8") });
    await t.until(async () => (await page.locator(".as-fl .as-fc").count()) === 1, "S2 挂上待发附件");
    await page.click('.as-hd button[aria-label="会话记录"]');
    await page.locator(`.as-sr[data-sid="${s2Id}"] .as-sr-more`).click();
    await page.click('#menus .k-menu .k-menu-it:has-text("删除会话")');
    await page.click('.as-sr-del button:has-text("删除")');
    await t.until(async () => (await page.locator(".as-sr").count()) === 1, "删掉当前会话 S2");
    await page.click('.as-hd button[aria-label="返回对话"]');
    await t.until(() => page.locator(".as-ta").isVisible(), "回到剩下的 S1");
    t.eq(await page.locator(".as-fl .as-fc").count(), 0, "删除当前会话时待发附件应清掉");

    // 4. 清空全部清掉待发附件
    await fileInput.setInputFiles({ name: "clear-all.txt", mimeType: "text/plain", buffer: Buffer.from("y", "utf8") });
    await t.until(async () => (await page.locator(".as-fl .as-fc").count()) === 1, "S1 挂上待发附件");
    await page.click('.as-hd button[aria-label="会话记录"]');
    await page.click('.as-lf button:has-text("清空全部")');
    await page.click('#dialogs .k-dlg button:has-text("清空全部")');
    await t.until(() => page.locator('.as-gt button:has-text("开始新对话")').isVisible(), "清空全部完成");
    await page.click('.as-gt button:has-text("开始新对话")');
    await t.until(() => page.locator(".as-ta").isVisible(), "建新会话");
    t.eq(await page.locator(".as-fl .as-fc").count(), 0, "清空全部时待发附件应清掉");
  },

  "会话事件流永久断开后，再次打开抽屉会重新连接": async t => {
    await t.state({ ai: AI_ON, asst: { reset: true } });
    const page = await t.open("#/", {
      setup: ctx => ctx.addInitScript(() => {
        const Orig = window.EventSource;
        window.__esList = [];
        window.EventSource = function (url, init) {
          const es = new Orig(url, init);
          window.__esList.push({ url: String(url), es });
          return es;
        };
        window.EventSource.prototype = Orig.prototype;
      }),
    });
    await openDrawer(t);
    await t.until(() => t.mock.state.asst.sessions[0]?.subs.size === 1, "首次应建立会话事件流");
    await closeDrawer(t, page);
    // 模拟会话事件流进入永久断开态（readyState === 2）
    await page.evaluate(() => {
      for (const x of window.__esList) if (x.url.includes("/api/assistant/sessions/")) x.es.close();
    });
    await t.until(() => t.mock.state.asst.sessions[0].subs.size === 0, "旧连接应已断开");
    await openDrawer(t);
    await t.until(() => t.mock.state.asst.sessions[0].subs.size === 1, "再次打开抽屉应重新连接会话事件流");
  },

  "选模型：未配置完整不列模型且点击补全，＋ 连好新家带草稿和附件新建会话": async t => {
    await t.state({
      ai: {
        reset: true,
        profiles: [
          { id: "main", preset: "deepseek", protocol: "openai", baseUrl: "https://api.deepseek.com", model: "deepseek-flash", key: "sk-ds" },
          { id: "p2", preset: "qwen", protocol: "openai", baseUrl: "https://dashscope.aliyuncs.com/compatible-mode/v1", model: "qwen-plus", key: "" },
        ],
        active: "main",
      },
      asst: { reset: true },
    });
    const page = await t.open("#/");
    await openDrawer(t);
    await t.until(() => page.locator(".as-ta").isVisible(), "输入框应就绪");
    await page.click(".as-ch-srv");
    await page.click('#menus .k-menu .k-menu-it:has-text("生存服 · 朋友")');
    await t.until(async () => ((await page.locator(".as-ch-srv .as-ch-n").textContent()) || "").includes("生存服 · 朋友"), "关联服务器");
    await page.fill(".as-ta", "先说一句");
    await page.keyboard.press("Enter");
    await t.until(() => page.locator(".as-snd:not(.is-stop)").isVisible(), "先让会话有内容", 8000);

    // 1. 没配置完整的服务商（p2 缺 Key）：不列模型、不能选，组名下写 missing，点了直接打开连接弹窗改这一家（填 Key 步）
    await page.click(".as-ch-model");
    await t.until(() => page.locator(".as-pop").isVisible(), "选模型浮层打开");
    t.eq(await page.locator('.as-pop-it:has-text("qwen-plus")').count(), 0, "未配置完整的服务商不应列模型");
    const missBtn = page.locator(".as-pop-miss");
    await t.until(() => missBtn.isVisible(), "应显示缺失项行");
    t.eq((await missBtn.textContent() || "").trim(), "填写 Key", "缺失行应写 prof.missing");
    await missBtn.click();
    await t.until(() => page.locator(".aic-dlg").isVisible(), "点击缺失行应打开连接弹窗");
    t.ok(((await page.locator(".aic-title").textContent()) || "").includes("通义千问"), "应直接打开通义千问的配置");
    t.ok(await page.locator('.aic-dlg input[aria-label="API Key"]').isVisible(), "应直接进入填写 Key 步骤");
    await page.keyboard.press("Escape");
    await t.until(() => page.locator(".aic-dlg").isHidden(), "关闭弹窗");

    // 2. 从输入框模型浮层的「＋」连好新的一家（Kimi）：当前会话有内容且不能接着用，直接用同台服务器新建并带过草稿和附件
    const oldSessId = t.mock.state.asst.sessions[0].id;
    await page.fill(".as-ta", "带着草稿连新家");
    await page.locator('#assistant-root input[type="file"]').nth(1)
      .setInputFiles({ name: "carry.txt", mimeType: "text/plain", buffer: Buffer.from("carry", "utf8") });
    await t.until(async () => (await page.locator(".as-fl .as-fc").count()) === 1, "附件挂上");
    await page.click(".as-ch-model");
    await page.click(".as-pop-plus");
    await t.until(() => page.locator('.aic-dlg .aic-r:has-text("Kimi")').isVisible(), "打开选服务商");
    await page.click('.aic-dlg .aic-r:has-text("Kimi")');
    await page.fill('.aic-dlg input[aria-label="API Key"]', "sk-kimi-new");
    await page.click('.aic-dlg button:has-text("连接")');
    await t.until(() => page.locator(".aic-dlg .aic-r-mono").first().isVisible(), "选模型步", 8000);
    await page.locator(".aic-dlg .aic-r-mono").first().click();
    await t.until(() => page.locator(".aic-dlg").isHidden(), "连接完成关闭弹窗", 8000);

    await t.until(() => t.mock.state.asst.sessions.length === 2, "有内容且已失效时应自动新建会话");
    const fresh = t.mock.state.asst.sessions.find(s => s.id !== oldSessId);
    t.eq(fresh.inst, "生存服 · 朋友", "新建会话应沿用同一台服务器");
    await t.until(() => page.locator(".as-ta").isEnabled(), "新会话输入框应立即可用");
    t.eq(await page.inputValue(".as-ta"), "带着草稿连新家", "草稿应带到新会话");
    t.eq(await page.locator('.as-fl .as-fc:has-text("carry.txt")').count(), 1, "待发附件应带到新会话");
  },

  "选模型：旧缓存不显示，只换 Key 清空缓存，配置变了不被在途旧请求挡住": async t => {
    await t.state({
      ai: {
        reset: true,
        profiles: [
          { id: "main", preset: "deepseek", protocol: "openai", baseUrl: "https://api.deepseek.com", model: "deepseek-flash", echo: "", key: "sk-ds" },
          { id: "p2", preset: "qwen", protocol: "openai", baseUrl: "https://dashscope.aliyuncs.com/compatible-mode/v1", model: "qwen-plus", echo: "", key: "sk-qw" },
        ],
        active: "main",
      },
      asst: { reset: true },
    });
    const page = await t.open("#/");
    await openDrawer(t);
    await t.until(() => page.locator(".as-ta").isVisible(), "抽屉就绪");

    // 1. 首次打开写入缓存；只换 Key（选回同一个模型，rev 和 keySet 都不变）时 onChange 清空整个缓存，再打开会重新拉取
    let phase = "v1";
    let holdRev2 = null;
    let holdP2Old = null;
    let p2Reqs = 0;
    await page.route("**/api/ai/models", async route => {
      const b = JSON.parse(route.request().postData() || "{}");
      if (b.id === "main") {
        if (phase === "v1") return route.fulfill({ json: { ok: true, data: { models: [{ id: "deepseek-flash", tools: true, vision: false }, { id: "old-model-a", tools: true, vision: false }] } } });
        if (phase === "v2") return route.fulfill({ json: { ok: true, data: { models: [{ id: "deepseek-flash", tools: true, vision: false }, { id: "after-key-model", tools: true, vision: false }] } } });
        if (phase === "rev2") {
          await new Promise(r => { holdRev2 = r; });
          return route.fulfill({ json: { ok: true, data: { models: [{ id: "deepseek-flash", tools: true, vision: false }, { id: "after-rev2-model", tools: true, vision: false }] } } });
        }
      }
      if (b.id === "p2" && phase === "p2race") {
        p2Reqs++;
        if (p2Reqs === 1) {
          await new Promise(r => { holdP2Old = r; });
          return route.fulfill({ json: { ok: true, data: { models: [{ id: "p2-stale-late", tools: true, vision: true }] } } });
        }
        return route.fulfill({ json: { ok: true, data: { models: [{ id: "p2-fresh-model", tools: true, vision: true }] } } });
      }
      return route.continue();
    });
    await page.click(".as-ch-model");
    await t.until(() => page.locator('.as-pop-it:has-text("old-model-a")').isVisible(), "首次拉取进入缓存");
    await page.keyboard.press("Escape");

    const revBefore = (await fetch(t.url("/api/ai/settings")).then(r => r.json())).data.profiles.find(p => p.id === "main").rev;
    await page.click(".as-ch-model");
    await page.click(".as-pop-plus");
    await page.click('.aic-dlg .aic-r:has-text("DeepSeek")');
    await page.fill('.aic-dlg input[aria-label="API Key"]', "sk-ds-rotated");
    phase = "v2";
    await page.click('.aic-dlg button:has-text("连接")');
    await t.until(() => page.locator('.aic-dlg .aic-r-mono:has-text("deepseek-flash")').isVisible(), "选模型步", 8000);
    await page.locator('.aic-dlg .aic-r-mono:has-text("deepseek-flash")').first().click();
    await t.until(() => page.locator(".aic-dlg").isHidden(), "换 Key 完成", 8000);
    const revAfter = (await fetch(t.url("/api/ai/settings")).then(r => r.json())).data.profiles.find(p => p.id === "main").rev;
    t.eq(revAfter, revBefore, "只换 Key 时 rev 确实不变");

    await page.click(".as-ch-model");
    await t.until(() => page.locator('.as-pop-it:has-text("after-key-model")').isVisible(), "换 Key 清空缓存后应重新拉到新列表");
    await page.keyboard.press("Escape");

    // 2. rev 变了但新列表还没回来：paintList 不能继续显示旧 rev 的缓存（after-key-model）
    phase = "rev2";
    t.mock.state.ai.profiles.find(p => p.id === "main").baseUrl = "https://api.deepseek.com/v2";
    await page.click(".as-ch-model");
    await t.until(() => !!holdRev2, "新 rev 应发起重拉");
    t.eq(await page.locator('.as-pop-it:has-text("after-key-model")').count(), 0, "rev 不匹配时 paintList 不能显示旧缓存");
    holdRev2();
    await t.until(() => page.locator('.as-pop-it:has-text("after-rev2-model")').isVisible(), "新 rev 列表回来后应显示");
    await page.keyboard.press("Escape");

    // 3. p2 没缓存且打开时先发旧 rev 请求（卡住），settings 返回新 rev 后不能被未回来的旧请求挡住
    //    先用一次换 Key 清掉缓存，并让 p2 暂未缓存
    t.mock.state.ai.profiles.find(p => p.id === "p2").baseUrl = "https://dashscope.aliyuncs.com/compatible-mode/v2";
    // 清掉 p2 缓存：把 p2 的 rev 改为与缓存不符（但 state.settings 里还是旧 rev，等打开时 GET /api/ai/settings 才拿到新 rev）
    // 先把 p2 标为上次拉取失败以触发打开即发旧 rev 请求
    await page.route("**/api/ai/models", async route => {
      const b = JSON.parse(route.request().postData() || "{}");
      if (b.id === "p2" && phase === "failP2") return route.fulfill({ status: 502, json: { ok: false, error: "暂不可用" } });
      return route.fallback();
    });
    t.allowErrors = true;
    phase = "failP2";
    await page.click(".as-ch-model");
    await t.until(() => page.locator(".as-pop-err").isVisible(), "让 p2 处于未缓存状态");
    await page.keyboard.press("Escape");

    phase = "p2race";
    t.mock.state.ai.profiles.find(p => p.id === "p2").baseUrl = "https://dashscope.aliyuncs.com/compatible-mode/v3";
    await page.click(".as-ch-model");
    await t.until(() => page.locator('.as-pop-it:has-text("p2-fresh-model")').isVisible(), "p2 配置变了应重新发请求，不被未回来的旧请求挡住");
    t.eq(p2Reqs, 2, "旧请求未回来时应为新 rev 发出第 2 个请求");
    if (holdP2Old) holdP2Old();
    await page.waitForTimeout(120);
    t.eq(await page.locator('.as-pop-it:has-text("p2-stale-late")').count(), 0, "迟到的旧请求不能覆盖新列表");
  },
};
