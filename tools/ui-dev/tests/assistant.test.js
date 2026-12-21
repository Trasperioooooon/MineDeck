// 新界面 AI 助手右侧悬浮抽屉测试（阶段 6：B6-01、B6-02、B6-03、B6-06 + MCP 待确认栏 + 让 AI 分析预览）。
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

// 只给新界面推送测试会话，沿用抽屉实际订阅的事件流。
async function pushSession(t, patch) {
  await t.until(() => t.mock.state.asst.sessions[0]?.subs.size > 0, "会话事件流应就绪");
  const s = t.mock.state.asst.sessions[0];
  const r = await fetch(t.url(`/api/assistant/sessions/${s.id}`), { headers: { "X-Token": "mock" } });
  const session = { ...(await r.json()).data, ...patch };
  for (const stream of s.subs) stream.write(`data: ${JSON.stringify({ type: "session", session })}\n\n`);
  return s.id;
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
    const after = `09:05 command：${command}；每隔 45 分钟 command：say 提示`;
    await pushSession(t, { waiting: true, items: [{ id: "i1", kind: "assistant", tools: [{
      id: "timer", name: "instance_policies_set", status: "pending", level: "D",
      proposal: { id: "p_timer", op: "instance.policies.set", level: "D", title: "修改崩溃重启与定时任务",
        args: { addSchedules: [{ type: "command", at: "9:05", args: command }] },
        plan: { changes: [{ what: "定时任务", after }], warning: "请核对命令全文与执行时间。" } },
    }] }] });
    const card = page.locator('[data-pid="p_timer"].is-danger');
    const ok = card.getByText("确认执行", { exact: true });
    await t.until(() => card.isVisible(), "定时命令应显示危险卡片");
    t.eq(await card.locator(".as-dsc").getAttribute("aria-expanded"), "false", "无需展开参数");
    t.eq(await card.locator(".as-cdc ins").textContent(), after, "命令与时间按原文完整显示");
    t.eq(await card.locator(".as-cdc ins").innerText(), after, "命令中的连续空格不能合并");
    t.eq(await ok.getAttribute("aria-disabled"), "true", "未复核不能提交");
    await ok.click({ force: true });
    t.eq(posted.length, 0, "未确认不得发送");
    await card.locator(".k-sw").click();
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

  "手动引导卡只跳白名单页面，已完成与跳过都不触发提案确认": async t => {
    await t.state({ ai: AI_ON });
    const page = await t.open("#/");
    await openDrawer(t);
    const decisions = [], confirms = [];
    page.on("request", req => {
      if (/\/api\/ops\/proposals\/.*\/confirm/.test(req.url())) confirms.push(req.url());
    });
    await page.route("**/api/assistant/sessions/*/guide", route => {
      decisions.push(route.request().postDataJSON());
      return route.fulfill({ json: { ok: true, data: "ok" } });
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
    await show("instance.console", inst);
    const card = page.locator('[data-pid="gd_1"]');
    const link = card.locator('a:has-text("前往")');
    await t.until(() => link.isVisible(), "应显示引导卡");
    t.ok((await card.innerText()).includes("<b>设置</b>"), "说明只能按文字显示");
    t.eq(await card.locator(".k-sw").count(), 0, "不能用引导卡确认提案或条款");
    await link.click();
    await t.until(() => decodeURIComponent(new URL(page.url()).hash) === `#/inst/${inst}/console`, "应进入指定服务器的控制台");
    t.eq(decisions.length, 0, "前往不等于完成");
    await card.getByText("已完成", { exact: true }).click();
    await t.until(() => decisions.length === 1, "应回报完成");
    await show("instance.console", inst, "done");
    await t.until(async () => (await card.innerText()).includes("尚未核实"), "完成只是自述");
    for (const [target, href] of [["settings.tunnels", "#/settings/tunnels"], ["new", "#/new"], ["import.modpack", "#/import/modpack"]]) {
      await show(target);
      await t.until(async () => (await link.getAttribute("href")) === href, `应拼出内部地址 ${href}`);
    }
    for (const [target, name] of [["https://example.invalid", ""], ["instance.files", "../new"], ["settings.unknown", ""]]) {
      await show(target, name);
      await t.until(() => link.isHidden(), "非白名单目标不应有可点击的地址");
    }
    await card.getByText("跳过", { exact: true }).click();
    await t.until(() => decisions.length === 2, "不可用的目标也能跳过");
    t.eq(decisions, [{ id: "gd_1", decision: "done" }, { id: "gd_1", decision: "skip" }], "只能发送卡片编号和结果");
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

    // 非模态：打开抽屉时仍可直接点底部胶囊切到 #/toolbox，且抽屉保持开启（跨路由常驻）
    // （此时尚未建工具箱页也可以通过 hash 切换验证，先切回 #/ 即可）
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
    // 1. 本机但未配置 AI
    await t.state({ ai: { reset: true } });
    let page = await t.open("#/");
    await openDrawer(t);
    await t.until(async () => (await page.locator(".as-g1").textContent() || "").includes("还没有配置 AI"), "未配置时应显示配置门页");
    t.ok(await page.locator('.as-gt button:has-text("前往设置 AI")').isVisible(), "本机应提供前往设置 AI 按钮");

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

    // 2. 先配好 AI 开一个会话，再停用 AI：门页有历史键，进历史列表时没有「新对话」键
    await t.state({ ai: AI_ON, asst: { reset: true } });
    const r = await fetch(t.url("/api/assistant/sessions"), {
      method: "POST", headers: { "Content-Type": "application/json", "X-Token": "mock" }, body: "{}",
    });
    t.eq(r.status, 200, "仿真后端应能新建会话");
    await t.state({ ai: { reset: true } });
    page = await t.open("#/");
    await openDrawer(t);
    await t.until(() => page.locator('.as-hd [aria-label="历史对话"]').isVisible(), "停用 AI 以后门页顶栏仍应有历史对话键");
    t.ok(!(await headText(page)).includes("null"), "门页顶栏不应出现「null」字样：" + await headText(page));
    await page.click('.as-hd [aria-label="历史对话"]');
    await t.until(async () => (await headText(page)).includes("历史对话"), "应进入历史列表");
    t.eq(await page.locator('.as-hd button:has-text("新对话")').count(), 0, "用不了助手时历史列表不应有「新对话」键");
    t.ok(!(await headText(page)).includes("null"), "历史列表顶栏不应出现「null」字样：" + await headText(page));
  },

  "会话新建、切换、就地改名（顶栏与列表菜单）、删除与清空全部": async t => {
    await t.state({ ai: AI_ON });
    const page = await t.open("#/");
    await openDrawer(t);
    await t.until(() => page.locator(".as-ta").isVisible(), "应自动建好首条会话");

    // 1. 顶栏点击标题就地改名（B6-06）
    await page.click(".as-hd .as-tt.is-ed");
    const hdInp = page.locator(".as-hd .as-tt input");
    await t.until(() => hdInp.isVisible(), "点击顶栏标题应出现输入框");
    await hdInp.fill("排错会话 A");
    await hdInp.press("Enter");
    await t.until(async () => (await page.locator(".as-hd .as-tn").textContent() || "").trim() === "排错会话 A", "顶栏标题应更新为新名字");

    // 2. 点右上角 + 新建关联服务器会话
    await page.click('.as-hd button[aria-label="新建对话"]');
    await t.until(() => page.locator('#menus .k-menu .k-menu-it:has-text("生存服 · 朋友")').isVisible(), "新建菜单应列出服务器");
    await page.click('#menus .k-menu .k-menu-it:has-text("生存服 · 朋友")');
    await t.until(async () => (await page.locator(".as-hd .as-ts").textContent() || "").includes("生存服 · 朋友"), "新会话副标题应显示关联服务器");

    // 3. 切到历史对话列表，通过 ··· → 改名
    await page.click('.as-hd button[aria-label="历史对话"]');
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
    await page.click('.as-hd button[aria-label="历史对话"]');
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

  "流式 Markdown、防 XSS、代码复制，以及写/危险/同意条款提案确认与拒绝": async t => {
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

    // 2. 写操作提案（人数）+ 拒绝并填理由
    await page.fill(".as-ta", "把人数改成 10");
    await page.keyboard.press("Enter");
    await t.until(() => page.locator('.as-cd.is-pending:has-text("修改 server.properties")').isVisible(), "应出现写操作待确认卡片");
    const cardW = page.locator(".as-cd.is-pending").last();
    await cardW.locator('button:has-text("拒绝…")').click();
    await cardW.locator(".as-rs input").fill("先不改人数");
    await cardW.locator('button:has-text("确认拒绝")').click();
    await t.until(async () => (await page.locator(".as-out.rejected").last().textContent() || "").includes("先不改人数"), "拒绝理由应回显在结局里");
    await t.until(() => page.locator(".as-snd:not(.is-stop)").isVisible(), "拒绝后回复应完成");

    // 3. 危险操作提案（重启）：未开确认开关时被 setHold 拦下，开开关后执行成功
    await page.fill(".as-ta", "帮我重启服务器");
    await page.keyboard.press("Enter");
    const cardD = page.locator('.as-cd.is-danger.is-pending:has-text("重启服务器")');
    await t.until(() => cardD.isVisible(), "应出现危险操作待确认卡片");
    const okD = cardD.locator('button:has-text("确认执行")');
    t.eq(await okD.getAttribute("aria-disabled"), "true", "未开危险确认开关时确认执行应处于条件未满足灰态");
    await okD.click({ force: true }); // 应被 hold 拦下，卡片仍在 pending
    await page.waitForTimeout(80);
    t.ok(await cardD.isVisible(), "未开开关点击确认不应直接提交");
    await t.until(() => cardD.locator(".k-sw.k-held-bad").isVisible(), "hold 拦截应把确认开关标红晃动");
    await cardD.locator(".k-sw").click();
    await t.until(async () => (await okD.getAttribute("aria-disabled")) === null, "开启危险开关后按钮应解锁");
    await okD.click();
    await t.until(() => page.locator('.as-out.confirmed').last().isVisible(), "危险提案确认后应显示已确认，已执行");
    await t.until(() => page.locator(".as-snd:not(.is-stop)").isVisible(), "危险提案回复应完成");

    // 4. 带同意条款提案（新建服务器 EULA）
    await page.fill(".as-ta", "帮我新建一台服");
    await page.keyboard.press("Enter");
    const cardC = page.locator('.as-cd.is-pending:has-text("新建服务器")');
    await t.until(() => cardC.isVisible(), "应出现 EULA 条款提案卡片");
    t.eq(await cardC.locator(".as-dsc").getAttribute("aria-expanded"), "false", "具体参数仍应折叠");
    const values = cardC.locator(".as-cdc");
    t.ok(await values.isVisible(), "未展开具体参数时，建服实际设置应可见");
    t.eq(await values.locator("dt, dd").allInnerTexts(), [
      "正版验证", "开", "白名单", "关", "端口", "25565", "最大内存", "2048 MB", "局域网广播", "开",
    ], "建服确认卡的五项设置");
    t.ok(await values.evaluate(el => el.scrollHeight <= el.clientHeight), "五项设置应一次显示完整");
    const okC = cardC.locator('button:has-text("确认执行")');
    t.eq(await okC.getAttribute("aria-disabled"), "true", "未同意 EULA 时应灰着");
    await cardC.locator(".k-sw").click();
    await t.until(async () => (await okC.getAttribute("aria-disabled")) === null, "同意 EULA 后应解锁");
    await okC.click();
    await t.until(async () => (await page.locator(".as-out.confirmed").count()) >= 2, "EULA 提案确认后应执行成功");
  },

  "外部 MCP 建服：具体参数折叠时可见五项实际设置，仍须本人同意 EULA": async t => {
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
    const card = page.locator(".as-ext .as-cd.is-pending");
    await t.until(() => card.locator(".as-cdc").isVisible(), "外部提案的建服设置应可见");
    t.eq(await card.locator(".as-dsc").getAttribute("aria-expanded"), "false", "具体参数应保持折叠");
    t.eq(await card.locator(".as-cdc dt, .as-cdc dd").allInnerTexts(), [
      "正版验证", "关", "白名单", "开", "端口", "25565", "最大内存", "1024 MB", "局域网广播", "关",
    ], "外部提案按实际值展示五项设置");
    const ok = card.getByText("确认执行", { exact: true });
    t.eq(await ok.getAttribute("aria-disabled"), "true", "未同意 EULA 不能确认建服");
    await card.locator(".k-sw").click();
    t.eq(await ok.getAttribute("aria-disabled"), null, "本人勾选后才能确认");
  },

  "外部 MCP 待确认栏、关闭态未读红点与右上角提示": async t => {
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

    // 点提示里的「去查看」打开抽屉并看到 MCP 待确认条
    await page.click('#toasts .k-toast button:has-text("去查看")');
    await t.until(() => page.locator(".as-ext:not([hidden]) .as-cd.is-pending").isVisible(), "抽屉顶部应显示外部 MCP 待确认卡片");
    t.ok(await page.locator(".as-dock-dot").isHidden(), "抽屉打开后未读小方点应隐藏");

    // 确认执行外部提案后 MCP 条清空
    await page.locator('.as-ext .as-cd button:has-text("确认执行")').click();
    await t.until(() => page.locator(".as-ext").isHidden(), "外部待确认清空后顶条应隐藏");
  },

  "改动很多的确认卡片（装满满一张待装清单）：改动清单限高、能滚到最后一行，确认键不用往下翻（#45）": async t => {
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
    const card = page.locator(".as-ext:not([hidden]) .as-cd.is-pending");
    await t.until(() => card.isVisible(), "外部待确认卡片");
    await t.until(() => card.locator(".as-cdc").evaluate(el => el.getBoundingClientRect().height > 0), "改动清单排好");
    const box = await card.locator(".as-cdc").evaluate(el => ({ h: el.getBoundingClientRect().height, sh: el.scrollHeight, ch: el.clientHeight }));
    // 左边是长句（安装 名称 版本）时折行，右边不被挤成一个字一行
    const rowH = await card.locator(".as-cdc dd").first().evaluate(el => el.getBoundingClientRect().height);
    t.ok(rowH < 80, `每一行不该被挤得很高：${rowH}`);
    t.ok(box.h <= 230 && box.sh > box.ch, `改动清单要限高、能滚：${JSON.stringify(box)}`);
    t.eq(await card.locator(".as-cdc dt").count(), 300, "每个文件都列着");
    await card.locator(".as-cdc").evaluate(el => { el.scrollTop = el.scrollHeight; });
    t.ok(await card.locator(".as-cdc dt").last().isVisible(), "能滚到最后一行");
    const ok = card.locator('button:has-text("确认执行")');
    const ob = await ok.boundingBox();
    t.ok(ob && ob.y + ob.height <= 800, `确认键在窗口里：${JSON.stringify(ob)}`);
  },

  "附件上传（图片/.log/.log.gz 脱敏与发送内容弹窗）、不支持图片判断与额度预估拦截": async t => {
    // 1. B6-03：模型不支持图片时，回形针菜单「上传图片」置灰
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

    // 3. B6-02：发送前 token 估算超今日剩余额度时告警并拦截发送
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
    await t.until(() => page.locator('.as-cd.is-pending:has-text("启用 / 禁用模组")').isVisible(), "AI 应分析排错资料并给出禁用小地图提案");
  },

  "B6-04 读取本机文件：ask 档拒绝/允许本次/总是允许确认、secret 始终拦截、never 与局域网拦截": async t => {
    await t.state({ ai: AI_ON, stage5: { readFiles: "ask" } });
    const page = await t.open("#/");
    await openDrawer(t);
    await t.until(() => page.locator(".as-ta").isVisible(), "输入框应就绪");
    const waitIdle = () => t.until(() => page.locator(".as-snd:not(.is-stop)").isVisible(), "应结束当前回复");

    // 1. ask 档：触发读取本机文件确认卡片，点击「拒绝」
    await page.fill(".as-ta", "我本机连不上自己的服务器");
    await page.keyboard.press("Enter");
    await t.until(() => page.locator(".as-cd.as-rd.is-pending").isVisible(), "ask 档应展示读取本机文件确认卡片");
    const cardTxt = await page.locator(".as-cd.as-rd.is-pending").textContent();
    t.ok(cardTxt.includes("只读") && cardTxt.includes("latest.log") && cardTxt.includes("原因"), "读取卡片应包含只读标签、路径与原因");
    await page.click('.as-cd.as-rd.is-pending button[data-act="rdno"]');
    await t.until(() => page.locator('.as-tr.rejected:has-text("已拒绝读取")').isVisible(), "拒绝后应折叠为已拒绝读取行");
    await t.until(() => page.locator('.as-md:has-text("未读取客户端日志")').isVisible(), "拒绝后 AI 应继续回复");
    await waitIdle();

    // 2. ask 档：再次请求并点击「允许本次」，展开并查看返回给 AI 的脱敏内容
    await page.fill(".as-ta", "还是帮我读取本机客户端日志吧");
    await page.keyboard.press("Enter");
    await t.until(() => page.locator(".as-cd.as-rd.is-pending").isVisible(), "应再次出现读取本机文件确认卡片");
    await page.click('.as-cd.as-rd.is-pending button[data-act="rdok"]');
    await t.until(() => page.locator('.as-tr.done:has-text("已允许读取 latest.log")').isVisible(), "允许本次后应折叠为已允许读取行");
    t.ok((await page.locator('.as-tr.done:has-text("已允许读取 latest.log")').first().textContent()).includes("仅本次"), "允许本次右侧应显示「仅本次」");
    await waitIdle();
    await page.locator('.as-tr.done:has-text("已允许读取 latest.log") .as-trh').first().click();
    await t.until(() => page.locator('.as-tr.done.is-open button:has-text("查看返回给 AI 的内容")').isVisible(), "展开工具行应可见查看返回内容按钮");
    await page.locator('.as-tr.done.is-open button:has-text("查看返回给 AI 的内容")').first().click();
    await t.until(() => page.locator("#dialogs .as-pre").isVisible(), "应打开工具返回内容弹窗");
    const toolSent = await page.locator("#dialogs .as-pre").textContent();
    t.ok(toolSent.includes("<局域网IP>") && toolSent.includes("25575"), "返回给 AI 的内容应含脱敏占位符和日志内容");
    await page.click('#dialogs button:has-text("关闭")');
    await t.until(() => page.locator("#dialogs .as-pre").isHidden(), "弹窗应关闭");

    // 3. ask 档：点击「总是允许读取」-> 先弹危险确认框（取消保留卡片，确认后持久化 readFiles=always）
    await page.fill(".as-ta", "再读取本机日志核对一下");
    await page.keyboard.press("Enter");
    await t.until(() => page.locator(".as-cd.as-rd.is-pending").isVisible(), "应出现待确认读取卡片");
    await page.click('.as-cd.as-rd.is-pending button[data-act="rdall"]');
    await t.until(() => page.locator('#dialogs .k-dlg:has-text("总是允许 AI 读取本机文件")').isVisible(), "应弹出总是允许危险确认框");
    t.ok((await page.locator("#dialogs .k-dlg").textContent()).includes("存放密钥与密码的文件除外"), "确认框文案应注明存放密钥与密码的文件除外");
    await page.click('#dialogs button:has-text("取消")');
    await t.until(() => page.locator("#dialogs .k-dlg").isHidden(), "取消后确认框关闭");
    t.ok(await page.locator(".as-cd.as-rd.is-pending").isVisible(), "取消确认后读取卡片应保持可点");

    await page.click('.as-cd.as-rd.is-pending button[data-act="rdall"]');
    await t.until(() => page.locator('#dialogs .k-dlg:has-text("总是允许 AI 读取本机文件")').isVisible(), "再次打开危险确认框");
    await page.click('#dialogs button:has-text("总是允许读取")');
    await t.until(() => page.locator('.as-tr.done:has-text("已设为总是允许")').isVisible(), "确认后卡片应折叠为已设为总是允许");
    await waitIdle();
    const aiSet = await page.evaluate(() => fetch("/api/ai/settings").then(r => r.json()));
    t.eq(aiSet.data.readFiles, "always", "确认总是允许后 /api/ai/settings 应返回 readFiles=always");

    // 4. always 档下请求 .ssh/config -> 不出确认卡片，直接始终拦截为 secret
    await page.fill(".as-ta", "顺便看看我电脑里的 SSH 配置地址对不对");
    await page.keyboard.press("Enter");
    await t.until(() => page.locator('.as-tr.secret:has-text("未读取 .ssh\\\\config")').isVisible(), "敏感文件即使在 always 档也应直接拦截为 secret");
    t.ok((await page.locator(".as-tr.secret").first().textContent()).includes("始终不读取"), "secret 行应显示「始终不读取」");
    t.eq(await page.locator(".as-cd.as-rd.is-pending").count(), 0, "敏感文件不应弹出确认卡片");
    await waitIdle();

    // 5. never 档：直接拦截为 blocked，带「可在「设置 → AI」更改」链接指向 #/settings/ai
    await t.state({ stage5: { readFiles: "never" } });
    await page.fill(".as-ta", "再读取本机客户端日志看看");
    await page.keyboard.press("Enter");
    await t.until(() => page.locator('.as-tr.blocked:has-text("设置为不允许")').isVisible(), "never 档应显示设置为不允许");
    await waitIdle();
    const setLink = page.locator('.as-tr.blocked a:has-text("可在「设置 → AI」更改")');
    t.ok(await setLink.isVisible(), "never 档下方应显示前往设置的链接");
    t.eq(await setLink.getAttribute("href"), "#/settings/ai", "设置链接应指向 #/settings/ai");
    await setLink.click();
    await t.until(() => page.evaluate(() => location.hash === "#/settings/ai"), "点链接应跳到「设置 → AI」");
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
    t.eq(await page.locator(".as-cd.as-rd").count(), 0, "局域网会话绝不应出现读取本机文件卡片");
  },

  "读文件工具从「执行中」变成被拦下或待确认时就地换掉那一行，不留下转圈的旧行": async t => {
    const page = await t.open("#/");
    const rows = await page.evaluate(async () => {
      const { syncAsstItem } = await import("/next/js/shell/assistant/render.js");
      const cb = { onSent() {}, onConfirm() {}, onReject() {}, onDecideRead() {} };
      const args = { path: "D:\\x\\notes.txt", reason: "看看" };
      const run = (tool, busy) => {
        const it = { id: "a1", tools: [tool] };
        return { it, session: { items: [it], busy } };
      };
      const out = {};
      for (const [k, status] of [["blocked", "blocked"], ["pending", "pending"]]) {
        const el = document.createElement("div");
        document.body.appendChild(el);
        const r1 = run({ id: "call_1", name: "file_read", title: "读取本机文件", status: "running", args }, true);
        syncAsstItem(el, r1.it, { session: r1.session, ...cb });
        const r2 = run({ id: "call_1", name: "file_read", status, args, proposal: { id: "rd_1", kind: "read", path: args.path, label: "notes.txt" } }, false);
        syncAsstItem(el, r2.it, { session: r2.session, ...cb });
        out[k] = [...el.querySelectorAll(".as-tls > *")].map(e => e.className);
        el.remove();
      }
      return out;
    });
    t.eq(rows.blocked, ["as-tr blocked"], "被拦下以后只应剩被拦下的那一行");
    t.eq(rows.pending.length, 1, "转成待确认卡片以后只应剩卡片一项：" + JSON.stringify(rows.pending));
    t.ok(!rows.pending.some(c => c.includes("running")), "不应留下「执行中」的旧行");
  },

  "PR #43 M5c：Linux 远程管理员在未配置 AI 与关闭远程使用开关时的抽屉门页、跳转按钮与接口边界": async t => {
    t.allowErrors = true;

    // 1. Linux 远程管理员 + 未配置 AI + lan=true：应显示「前往设置 AI」而非提示去运行 MineDeck 的电脑上配置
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
    const goBtn1 = page.locator('.as-gt button:has-text("前往设置 AI")');
    t.ok(await goBtn1.isVisible(), "应显示「前往设置 AI」按钮");
    await goBtn1.click();
    await t.until(() => page.evaluate(() => location.hash === "#/settings/ai"), "点击「前往设置 AI」应跳转到 AI 设置页");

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
    await t.until(() => page.evaluate(() => location.hash === "#/settings/ai"), "点击入口按钮应跳转到 #/settings/ai");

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
    t.ok(await page.locator('.as-gt button:has-text("前往设置 AI")').isVisible(), "AI 没配时新界面应提供「前往设置 AI」按钮");

    const unexpected = t.errors.filter(e => !e.includes("403"));
    t.eq(unexpected, [], "除预期的 403 接口边界检查外不应有其他页面报错");
  },
};
