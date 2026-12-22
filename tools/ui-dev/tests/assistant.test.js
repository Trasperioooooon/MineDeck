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
    { id: "main", preset: "deepseek", protocol: "openai", baseUrl: "https://api.deepseek.com", model: "deepseek-v4-flash", key: "sk-ds" },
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
    const command = "say  " + "内容".repeat(340) + "<b>结束</b>";
    const after = `09:05 命令：${command}；每隔 45 分钟 命令：say 提示`;
    await pushSession(t, { waiting: true, items: [{ id: "i1", kind: "assistant", tools: [{
      id: "timer", name: "instance_policies_set", status: "pending", level: "D",
      proposal: { id: "p_timer", op: "instance.policies.set", level: "D", title: "修改崩溃重启与定时任务",
        args: { addSchedules: [{ type: "command", at: "9:05", args: command }] },
        plan: { changes: [{ what: "定时任务", after }] , warning: "请核对命令全文与执行时间。" } },
    }] }] });
    // 等确认的提案进底部确认框，整块顶替输入框
    const dock = await waitDock(t, page, "修改崩溃重启与定时任务");
    t.ok(await page.locator(".as-ft").isHidden(), "确认框顶替输入框时输入区应隐藏");
    // 命令与执行时间按原文完整显示：换行、不截断、不用省略号
    const ins = dock.locator(".as-dk-cl ins");
    t.eq(await ins.textContent(), after, "命令与时间按原文完整显示");
    t.eq(await ins.innerText(), after, "命令中的连续空格不能合并");
    // 参数的完整内容在标题右边的小图标键里（原来「具体参数」折叠里的东西）
    await dock.locator(".as-dk-args-btn").click();
    await t.until(() => page.locator("#dialogs .k-dlg:has-text(\"具体参数\")").isVisible(), "点图标键应打开具体参数弹窗");
    t.ok(((await page.locator("#dialogs .as-kv").textContent()) || "").includes("addSchedules"), "参数弹窗里应有完整内容");
    await page.click('#dialogs button:has-text("关闭")');
    await t.until(() => page.locator("#dialogs .k-dlg").isHidden(), "参数弹窗应关闭");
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
    t.ok(((await dock.textContent()) || "").includes("外部助手 提出"), "外部 AI 的应写明是谁提的");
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
    await t.until(() => dock.locator(".as-dk-clbox").evaluate(el => el.getBoundingClientRect().height > 0), "改动清单排好");
    const box = await dock.locator(".as-dk-clbox").evaluate(el => ({ h: el.getBoundingClientRect().height, sh: el.scrollHeight, ch: el.clientHeight }));
    // 左边是长句（安装 名称 版本）时折行，右边不被挤成一个字一行
    const rowH = await dock.locator(".as-dk-cl dd").first().evaluate(el => el.getBoundingClientRect().height);
    t.ok(rowH < 80, `每一行不该被挤得很高：${rowH}`);
    t.ok(box.h <= 200 && box.sh > box.ch, `改动清单要在框里自己滚：${JSON.stringify(box)}`);
    t.eq(await dock.locator(".as-dk-cl dt").count(), 300, "每个文件都列着");
    // 完整显示：最后一行的原文一个字不丢
    const lastText = await dock.locator(".as-dk-cl dd").last().textContent();
    t.ok(lastText.includes("mods/some-long-mod-299-1.2.299.jar（许可证 MIT）"), "最后一行应完整显示：" + lastText);
    await dock.locator(".as-dk-clbox").evaluate(el => { el.scrollTop = el.scrollHeight; });
    t.ok(await dock.locator(".as-dk-cl dt").last().isVisible(), "能滚到最后一行");
    const ok = dock.getByText("确认执行", { exact: true });
    const ob = await ok.boundingBox();
    t.ok(ob && ob.y + ob.height <= 800, `确认键在窗口里：${JSON.stringify(ob)}`);
  },

  "附件上传（图片/.log/.log.gz 脱敏与发送内容弹窗）、不支持图片判断与额度预估拦截": async t => {
    // 1. 模型不支持图片时，回形针菜单「上传图片」置灰
    await t.state({ ai: AI_ON, stage6: { vision: false } });
    const page = await t.open("#/");
    await openDrawer(t);
    await t.until(() => page.locator(".as-ta").isVisible(), "输入框应出现");
    await page.click('button[aria-label="添加附件"]');
    const imgItem = page.locator('#menus .k-menu .k-menu-it:has-text("上传图片")');
    await t.until(() => imgItem.isVisible(), "回形针菜单应展开");
    t.eq(await imgItem.getAttribute("aria-disabled"), "true", "vision=false 时上传图片应置灰禁用");
    await page.keyboard.press("Escape");

    // 2. 开启 vision，上传合法 PNG + .log（带隐私信息）+ .log.gz + 非法 .zip
    await t.state({ stage6: { vision: true } });
    await page.click('.as-hd button[aria-label="关闭 AI 助手"]');
    await t.until(() => page.locator(".as-dw").isHidden(), "关闭抽屉以刷新状态");
    await openDrawer(t);

    const gzBuf = zlib.gzipSync(Buffer.from("[21:00:00 INFO]: Booting at C:\\Users\\alice\\mc on 192.168.1.23\n", "utf8"));
    const fileInput = page.locator('#assistant-root input[type="file"]').nth(1);
    const imgInput = page.locator('#assistant-root input[type="file"]').nth(0);

    await imgInput.setInputFiles({ name: "err-shot.png", mimeType: "image/png", buffer: PNG_1X1 });
    await fileInput.setInputFiles([
      { name: "crash.log", mimeType: "text/plain", buffer: Buffer.from("Path: C:\\Users\\bob\\server\nIP: 192.168.1.99\n", "utf8") },
      { name: "2026-11-30-1.log.gz", mimeType: "application/gzip", buffer: gzBuf },
      { name: "mods.zip", mimeType: "application/zip", buffer: Buffer.from("PK\x05\x06") },
    ]);

    await t.until(async () => (await page.locator(".as-fl .as-fc").count()) === 4, "待发区应出现 4 张附件卡片");
    t.eq(await page.locator(".as-fl .as-fc.is-bad").count(), 1, "mods.zip 应标红为无法发送");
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
    await t.state({
      ai: {
        ...AI_ON,
        quota: { assistant: 124000 },
        today: { assistant: { requests: 12, tokens: 123456 } },
      },
    });
    await page.click('.as-hd button[aria-label="关闭 AI 助手"]');
    await t.until(() => page.locator(".as-dw").isHidden(), "关闭抽屉刷新额度");
    await openDrawer(t);
    await page.fill(".as-ta", "查".repeat(1200));
    await t.until(async () => (await page.locator(".as-stl").textContent() || "").includes("超出今日剩余"), "超出剩余额度时应显示预估提醒行");
    t.eq(await page.locator(".as-snd").getAttribute("aria-disabled"), "true", "超额时发送键应被 hold");
  },

  "首轮报错撤回后放回输入框恢复，以及 analyze 预览发送流": async t => {
    await t.state({ ai: AI_ON });
    const page = await t.open("#/");
    await openDrawer(t);
    await t.until(() => page.locator(".as-ta").isVisible(), "输入框应就绪");

    // 1. 触发首轮报错并撤回
    await page.fill(".as-ta", "模拟报错 帮我看看");
    await page.keyboard.press("Enter");
    await t.until(() => page.locator(".as-u.is-wd").isVisible(), "首轮失败应标记用户消息已撤回");
    await t.until(() => page.locator(".as-nt.error").isVisible(), "应显示报错提示行");
    await page.click('.as-u.is-wd button:has-text("放回输入框")');
    t.eq(await page.locator(".as-ta").inputValue(), "模拟报错 帮我看看", "点放回输入框应恢复原提问");

    // 2. 调用 analyze("机械动力整合包") 打开预览弹窗并确认发送
    await page.click('.as-hd button[aria-label="关闭 AI 助手"]');
    await t.until(() => page.locator(".as-dw").isHidden(), "先收起抽屉");
    const analyzePromise = page.evaluate(() => import("/next/js/shell/assistant.js").then(m => m.analyze("机械动力整合包")));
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
      const { syncAsstItem } = await import("/next/js/shell/assistant/render.js");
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

    // 外部 AI 来了提案：确认框整块顶替输入框
    await t.state({ mcp: { propose: MCP_PROPOSE } });
    const dock = await waitDock(t, page, "修改 server.properties");
    t.ok(await page.locator(".as-ft").isHidden(), "确认框应顶替输入框（输入区隐藏但 DOM 留着）");

    // 处理掉这一件
    await dock.getByText("确认执行", { exact: true }).click();
    await waitComposer(t, page);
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

    // 先来会话里的提案（真发一条消息让 AI 提出）
    await page.fill(".as-ta", "把人数改成 10");
    await page.keyboard.press("Enter");
    await waitDock(t, page, "修改 server.properties");
    t.eq(await page.locator(".as-dk-pos").count(), 0, "只有一件时不写序号");

    // 再来两件外部 AI 的
    await t.state({ mcp: { propose: [MCP_PROPOSE, { ...MCP_PROPOSE, title: "重启服务器", op: "instance.restart", level: "D" }] } });
    await t.until(async () => (await page.locator(".as-dk-pos").textContent() || "") === "1 / 3", "三件时应写 1 / 3");
    // 按提出的先后：最先提出的（会话里那件）排在最前
    t.ok(((await page.locator(".as-dock .as-dk").first().textContent()) || "").includes("修改 server.properties"), "先提出的排在前面");

    // 处理掉第一件 → 换成下一件，写成 1 / 2
    await page.locator(".as-dock .as-dk").first().getByText("确认执行", { exact: true }).click();
    await t.until(async () => (await page.locator(".as-dk-pos").textContent() || "") === "1 / 2", "处理完一件应换成下一件并写 1 / 2");
    t.ok(((await page.locator(".as-dock .as-dk").first().textContent()) || "").includes("Claude Desktop 提出"), "下一件是外部 AI 的");

    // 第二件是外部 AI 的写操作，直接确认；处理完还剩一件，不写序号
    await page.locator(".as-dock .as-dk").first().getByText("确认执行", { exact: true }).click();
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
    // 清单在框里自己滚，能滚到最后一行
    const box = await dock.locator(".as-dk-clbox").evaluate(el => ({ sh: el.scrollHeight, ch: el.clientHeight }));
    t.ok(box.sh > box.ch, "长清单应在框里自己滚：" + JSON.stringify(box));
    await dock.locator(".as-dk-clbox").evaluate(el => { el.scrollTop = el.scrollHeight; });
    t.ok(await dock.locator(".as-dk-cl dt").last().isVisible(), "能滚到最后一行");
    // 键一直看得见（不用往下翻）
    const okBox = await dock.getByText("确认执行", { exact: true }).boundingBox();
    t.ok(okBox && okBox.y + okBox.height <= 800, `确认键在窗口里：${JSON.stringify(okBox)}`);
  },

  "确认框里的提案过期时换成下一件，对话里写明结果": async t => {
    await t.state({ ai: AI_ON });
    const page = await t.open("#/");
    await openDrawer(t);
    const soon = new Date(Date.now() + 2500).toISOString();
    const later = new Date(Date.now() + 300e3).toISOString();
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
    // 过期了：确认框换成下一件
    await t.until(async () => ((await page.locator(".as-dock .as-dk").first().textContent()) || "").includes("后面才过期的提案"),
      "过期后应换成下一件", 8000);
    // 后端推来「已过期」的结局：对话里写明结果
    await pushSession(t, { waiting: true, items: [
      { id: "i1", kind: "assistant", t: new Date(Date.now() - 2000).toISOString(), tools: [{
        id: "c1", name: "instance_props_set", status: "expired", level: "W",
        proposal: { id: "p_soon", op: "instance.props.set", level: "W", title: "马上过期的提案", args: {},
          plan: { changes: [{ what: "pvp", after: "false" }] }, expires: soon, outcome: "expired" },
      }] },
      { id: "i2", kind: "assistant", t: new Date(Date.now() - 1000).toISOString(), tools: [{
        id: "c2", name: "instance_props_set", status: "pending", level: "W",
        proposal: { id: "p_later", op: "instance.props.set", level: "W", title: "后面才过期的提案", args: {},
          plan: { changes: [{ what: "max-players", after: "10" }] }, expires: later },
      }] },
    ] });
    await t.until(() => page.locator(".as-oc.expired").isVisible(), "对话里应出现已过期的结局行");
    t.ok(((await page.locator(".as-oc.expired").textContent()) || "").includes("已过期"), "结局行应写「已过期」");
    await waitDock(t, page, "后面才过期的提案");
  },

  "局域网设备：模型和思考深度只显示不能改，服务器照常能换": async t => {
    await t.state({ local: false, ai: { ...AI_ON, local: false } });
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
    t.eq(t.mock.state.asst.sessions.length, 1, "初始只有一个空会话");
    await page.fill(".as-ta", "打了一半的问题");
    await page.click(".as-ch-srv");
    await t.until(() => page.locator("#menus .k-menu").isVisible(), "服务器菜单应打开");
    await page.click('#menus .k-menu .k-menu-it:has-text("机械动力整合包")');
    await t.until(() => t.mock.state.asst.sessions.length === 1 && t.mock.state.asst.sessions[0].inst === "机械动力整合包",
      "应只留下一个关联新服务器的会话");
    await t.until(async () => ((await page.locator(".as-ch-srv .as-ch-n").textContent()) || "").includes("机械动力整合包"), "服务器芯片应更新");
    t.eq(await page.inputValue(".as-ta"), "打了一半的问题", "换服务器不能丢掉打了一半的字");
    await page.click('.as-hd button[aria-label="会话记录"]');
    await t.until(async () => (await page.locator(".as-sr").count()) === 1, "会话记录里不留下多余的空会话");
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
    const failRow = page.locator(".as-tr.error");
    t.eq(await failRow.count(), 1, "失败的应单独一行");
    t.ok(((await failRow.textContent()) || "").includes("没有权限读取这个文件"), "失败行应写结论");
    t.ok(((await groups.last().locator(".as-rgh").textContent()) || "").includes("已查看 1 项"), "失败后面的自己成一组");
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

    // 3. 没有上限：只画底圈
    await t.state({ ai: { quota: {}, today: { assistant: { requests: 1, tokens: 250 } } } });
    await closeDrawer(t, page);
    await openDrawer(t);
    await t.until(async () => (await page.locator(".as-ring").count()) === 1, "底圈还在");
    t.eq(await page.locator(".as-ring-arc").count(), 0, "没有上限时不画弧");
    const tip3 = await page.locator(".as-rib").getAttribute("data-tip");
    t.ok(tip3.includes("今日已用 250 token") && !tip3.includes("/"), "没有上限时悬停只写已用：" + tip3);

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
    await page.locator(".as-pop-it", { hasText: "qwen-flash" }).first().click();
    await t.until(() => t.mock.state.ai.profiles.find(p => p.id === "p2").model === "qwen-flash", "同家换模型应直接生效");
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
    await page.locator(".as-pop-it", { hasText: "deepseek-v4-flash" }).first().click();
    await t.until(() => t.mock.state.ai.active === "main", "应直接换回原来那家");
    t.eq(await page.locator("#dialogs .k-dlg").count(), 0, "换回原来那家不用先问");
    await t.until(async () => !((await page.locator(".as-stl").textContent()) || "").includes("不能接着用"), "旧会话又能接着用");
    t.eq(t.mock.state.asst.sessions.length, oldCount + 1, "没有多建会话");
  },

  "选模型：两份自定义接口是两家，换 Claude 模型也接不上，都要先问；取失败的列表下次打开再试": async t => {
    const custom = (id, port, model, more) => ({ id, preset: "custom", protocol: "openai", baseUrl: `http://${id}.example.com:${port}/v1`, model, key: "sk-" + id, ...more });
    await t.state({ ai: { reset: true, profiles: [custom("c1", 7001, "one"), custom("c2", 7002, "two"),
      { id: "cl", preset: "claude", protocol: "anthropic", baseUrl: "https://api.anthropic.com", model: "claude-opus-5-5", key: "sk-cl" }], active: "c1" }, asst: { reset: true } });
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
    t.eq((await page.locator(".as-pop-gp").allInnerTexts()).slice(0, 2), ["自定义接口 · c1.example.com", "自定义接口 · c2.example.com"], "两份自定义接口带主机名");
    await page.locator(".as-pop-it", { hasText: "two" }).first().click();
    await asked.waitFor();
    await page.click('#dialogs .k-dlg button:has-text("取消")');
    await asked.waitFor({ state: "detached" });
    await page.click(".as-ch-model");
    await t.until(() => fails === 2, "取失败的下次打开应再试");
    await page.locator(".as-pop-it", { hasText: "claude-opus-5-5" }).first().click();
    await asked.waitFor();
    await page.click('#dialogs .k-dlg button:has-text("切换并新建")');
    await t.until(() => t.mock.state.ai.active === "cl", "切到 Claude");
    await t.until(() => page.locator(".as-a").count().then(n => n === 0), "应是新会话");
    await say("你好");
    await pick("claude-sonnet-5-5");
    await asked.waitFor();
  },

  "在设置页换了服务商再打开助手：停着的空会话换成新的一家，直接能用": async t => {
    await t.state({ ai: TWO_PROVIDERS, asst: { reset: true } });
    const page = await t.open("#/");
    await openDrawer(t);
    await t.until(() => page.locator(".as-ta").isVisible(), "输入框应就绪");
    await page.click('.as-hd button[aria-label="关闭 AI 助手"]');
    await t.until(() => page.locator(".as-dw").isHidden(), "收起抽屉");
    await page.evaluate(() => fetch("/api/ai/profiles/p2/use", { method: "POST", headers: { "X-Token": "mock", "Content-Type": "application/json" }, body: "{}" }));
    await page.reload();
    await openDrawer(t);
    await t.until(() => t.mock.state.asst.sessions.length === 1 && t.mock.state.asst.sessions[0].ai.id === "p2", "空会话应换成新的一家");
    await t.until(() => page.locator(".as-ta").isEnabled(), "输入框应能用");
    t.ok(!((await page.locator(".as-stl").textContent()) || "").includes("不能接着用"), "不该让人再去点开启新对话");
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
    // 第二件照常能点；填理由时又来一件，字还在
    await page.click('.as-dk button:has-text("拒绝")');
    await page.fill(".as-rs input", "先不改");
    await t.state({ mcp: { propose: { op: "instance.start", title: "启动服务器", actor: "Codex", args: { inst: "生存服 · 朋友" } } } });
    await t.until(() => page.locator(".as-dk-pos").innerText().then(x => x === "1 / 2").catch(() => false), "位置应更新");
    t.eq(await page.inputValue(".as-rs input"), "先不改", "正在填的拒绝理由不能丢");
    await page.click('.as-dk button:has-text("确认拒绝")');
    await t.until(() => t.mock.state.mcp.rejected.some(x => x.reason === "先不改"), "拒绝应带上理由");
    await waitDock(t, page, "启动服务器");
    t.mock.state.mcp.pending.push(first); // 放行前放回去，让那次确认照常走完
    release();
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
};
