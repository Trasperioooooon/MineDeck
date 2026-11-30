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

module.exports = {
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
    const okC = cardC.locator('button:has-text("确认执行")');
    t.eq(await okC.getAttribute("aria-disabled"), "true", "未同意 EULA 时应灰着");
    await cardC.locator(".k-sw").click();
    await t.until(async () => (await okC.getAttribute("aria-disabled")) === null, "同意 EULA 后应解锁");
    await okC.click();
    await t.until(async () => (await page.locator(".as-out.confirmed").count()) >= 2, "EULA 提案确认后应执行成功");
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
};
