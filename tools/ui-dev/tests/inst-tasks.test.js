// 服务器详情页 · 定时任务标签测试（阶段 4 第 9 步，B4-13 / B4-14 / B4-15 / B4-16）。
"use strict";

const instUrl = (name, tail) => `#/inst/${encodeURIComponent(name)}/${tail}`;

module.exports = {
  "定时命令：保存中追加的命令仍是草稿，离开选保存再取消确认应留在本页": async t => {
    await t.state({ stage4: { active: true } });
    const page = await t.open(instUrl("生存服 · 朋友", "tasks"));
    await page.click('.tk-add .k-seg[aria-label="任务类型"] .k-seg-opt[data-value="command"]');
    const add = async (at, cmd) => {
      await page.fill(".tk-at .tk-in", at);
      await page.fill(".tk-cmd .tk-in", cmd);
      await page.click(".tk-addb");
    };
    const writes = [];
    let first;
    await page.route("**/policies", route => {
      if (route.request().method() !== "PUT") return route.continue();
      writes.push(route.request().postDataJSON());
      if (writes.length === 1) first = route;
      else return route.continue();
    });
    const dialog = page.locator("#dialogs .k-mask:not(.is-leave) .k-dlg");
    await add("06:00", "say 早安");
    await page.click(".tk .k-sbar-save");
    await dialog.getByText("确认保存", { exact: true }).click();
    await t.until(() => !!first, "第一条命令已提交");
    await add("20:00", "say  晚安");
    await first.continue();
    await t.until(async () => (await page.locator(".tk .k-sbar-save").getAttribute("aria-disabled")) !== "true", "后加的命令仍可保存");
    t.eq(writes[0].addSchedules.map(s => s.args), ["say 早安"], "只提交已确认的命令");
    await page.click('.in-tab[data-tab="players"]');
    await dialog.locator('[data-key="save"]').click();
    await dialog.getByText("确认保存", { exact: true }).waitFor();
    const body = await dialog.locator(".k-dlg-body").innerText();
    t.ok(body.includes("每天 20:00：say  晚安") && !body.includes("早安"), "只确认后加的命令，保留原有空格");
    await dialog.getByText("取消", { exact: true }).click();
    await t.until(async () => (await dialog.isHidden()) && (await page.isVisible(".tk .k-sbar.is-dirty")), "取消后留在定时任务页");
    t.ok((await page.textContent(".tk .k-sbar-count")).includes("1 项修改未保存"), "仍有一项未保存");
    t.eq(writes.length, 1, "取消后没有再次提交");
    await page.click(".tk .k-sbar-save");
    await dialog.getByText("确认保存", { exact: true }).click();
    await t.until(() => page.isVisible(".tk .k-sbar:not(.is-dirty)"), "重新确认后保存成功");
    t.eq(writes[1].addSchedules.map(s => s.args), ["say  晚安"], "草稿原样保留");
  },

  "定时任务：崩溃自动重启、一键预设、每天/每隔步进、文件夹操作与未保存拦截": async t => {
    await t.state({ stage4: { active: true } });
    const page = await t.open(instUrl("生存服 · 朋友", "tasks"));
    await page.waitForSelector(".tk-box");

    // 初始有 2 条未分组任务，保存条干净
    await t.until(async () => (await page.locator(".tk-row").count()) === 2, "初始加载 2 条任务");
    t.ok(!(await page.locator(".tk .k-sbar").evaluate(el => el.classList.contains("is-dirty"))), "初始保存条干净");

    // 崩溃自动重启开关（B4-16）
    const crashBtn = page.getByRole("switch", { name: "崩溃自动重启" }); // 保存条里另有「随 MineDeck 启动」（#47）
    const initChecked = await crashBtn.getAttribute("aria-checked");
    await crashBtn.click();
    await t.until(async () => (await crashBtn.getAttribute("aria-checked")) !== initChecked, "切换崩溃自动重启");
    await t.until(async () => (await page.locator(".tk .k-sbar-count").textContent()).includes("1 项修改未保存"), "保存条显示 1 项未保存");

    // 一键添加「每小时存档」-> 自动创建「存档」文件夹并标已有
    const savePreset = page.locator('.tk-chip[data-pre="save"]');
    await savePreset.click();
    await t.until(async () => (await page.locator('.tk-fd[data-folder="存档"]').count()) === 1, "一键添加创建存档文件夹");
    await t.until(async () => savePreset.evaluate(el => el.classList.contains("is-has")), "预设切换为已有态");
    // 再点一次不重复添加
    const rowCountBefore = await page.locator(".tk-row").count();
    await savePreset.click();
    t.ok((await page.locator(".tk-row").count()) === rowCountBefore, "重复点击预设不应新增重复任务");

    // 表单添加：命令 + 每天 + 9:05（离焦补零 09:05）+ 新建文件夹「活动」
    await page.locator('.tk-add .k-seg[aria-label="任务类型"] .k-seg-opt[data-value="command"]').click();
    // 命令为空时点击「添加」应标红拦下
    await page.locator(".tk-addb").click({ force: true });
    await t.until(async () => page.locator(".tk-cmd").evaluate(el => el.classList.contains("is-bad")), "命令为空点击添加标红");

    const atIn = page.locator(".tk-at .tk-in");
    await atIn.fill("9:05");
    await atIn.blur();
    t.ok((await atIn.inputValue()) === "09:05", "时间离焦补零为 09:05");
    await page.locator(".tk-cmd .tk-in").fill("say 每日活动开始");

    // 文件夹下拉 -> 新建文件夹「活动」
    await page.locator(".tk-sel").click();
    await page.locator('#menus [data-new-folder="1"]').click();
    const nfIn = page.locator("#menus .tk-nf-in");
    await nfIn.fill("活动");
    await nfIn.press("Enter");
    t.ok((await page.locator(".tk-selv").textContent()) === "活动", "表单文件夹选中新建的活动");

    await page.locator(".tk-addb").click();
    await t.until(async () => (await page.locator('.tk-fd[data-folder="活动"]').count()) === 1, "创建活动文件夹");
    t.ok((await page.locator(".tk-cmd .tk-in").inputValue()) === "", "添加命令任务后命令框清空");

    // 切换到「每隔」模式 + 步进就地输入（B4-13）
    await page.locator('.tk-add .k-seg[aria-label="任务类型"] .k-seg-opt[data-value="restart"]').click();
    await page.locator('.tk-add .k-seg[aria-label="执行方式"] .k-seg-opt[data-value="every"]').click();
    await page.waitForSelector(".tk-whenv .k-step-val");
    await page.locator(".tk-whenv .k-step-val").click();
    const stepIn = page.locator(".tk-whenv .k-step-in");
    await stepIn.fill("2 小时");
    await stepIn.press("Enter");
    await t.until(async () => (await page.locator(".tk-whenv .k-step-val").textContent()) === "2 小时", "步进就地输入 2 小时");
    await page.locator(".tk-addb").click();
    await t.until(async () => (await page.locator(".tk-row .tk-when").allTextContents()).some(s => s.includes("每隔 2 小时")), "新增每隔 2 小时任务");

    // 文件夹收起与展开（B4-15）
    const actFolder = page.locator('.tk-fd[data-folder="活动"]');
    await actFolder.locator(".tk-fh").click();
    await t.until(async () => (await actFolder.locator(".tk-fh").getAttribute("aria-expanded")) === "false", "收起活动文件夹");
    t.ok(await actFolder.evaluate(el => el.classList.contains("is-shut") && el.classList.contains("is-draft")), "收起含草稿任务的文件夹亮未保存小点");
    await actFolder.locator(".tk-fh").click();
    await t.until(async () => (await actFolder.locator(".tk-fh").getAttribute("aria-expanded")) === "true", "展开活动文件夹");

    // 文件夹就地重命名：「活动」->「日常」
    await actFolder.hover();
    await actFolder.locator(".tk-more").click({ force: true });
    await page.locator('#menus .k-menu-it:has-text("重命名")').click();
    const feIn = page.locator(".tk-fe-in");
    await feIn.fill("日常");
    await feIn.press("Enter");
    await t.until(async () => (await page.locator('.tk-fd[data-folder="日常"]').count()) === 1, "文件夹重命名为日常");

    // 删除文件夹确认弹窗（删除「存档」文件夹）
    const archFolder = page.locator('.tk-fd[data-folder="存档"]');
    await archFolder.hover();
    await archFolder.locator(".tk-more").click({ force: true });
    await page.locator('#menus .k-menu-it:has-text("删除文件夹")').click();
    await page.waitForSelector("#dialogs .k-dlg");
    await page.locator('#dialogs .k-dlg .k-btn-dgr:has-text("删除")').click();
    await t.until(async () => (await page.locator('.tk-fd[data-folder="存档"]').count()) === 0, "删除存档文件夹");

    // 离开前未保存拦截：切去「玩家」应弹确认框，取消留在当前页
    await page.locator('.in-tab[data-tab="players"]').click();
    await page.waitForSelector("#dialogs .k-dlg");
    const dlgTitle = await page.locator("#dialogs .k-dlg-title").textContent();
    t.ok(dlgTitle.includes("未保存"), "离开脏页面弹出未保存确认框");
    await page.locator('#dialogs .k-dlg .k-btn:has-text("取消")').click();
    await t.until(async () => (await page.locator("#dialogs .k-dlg").count()) === 0, "取消离开关闭确认框");

    // 本次新增了命令。取消额外确认时不能提交，草稿仍在。
    let writes = 0;
    page.on("request", r => {
      if (r.method() === "PUT" && r.url().endsWith("/policies")) writes++;
    });
    await page.locator(".tk .k-sbar-save").click();
    const danger = page.locator("#dialogs .k-mask:not(.is-leave) .k-dlg");
    await t.until(() => danger.isVisible(), "新增命令应当额外确认");
    t.ok((await danger.innerText()).includes("每天 09:05：say 每日活动开始"), "显示完整的命令和时间");
    await danger.getByText("取消", { exact: true }).click();
    await t.until(() => danger.isHidden(), "取消后关闭确认框");
    t.eq(writes, 0, "取消时不能保存");
    t.ok(await page.locator(".tk .k-sbar.is-dirty").isVisible(), "取消后保留草稿");

    // 确认保存 -> 变干净且切标签再回来依然保留
    await page.locator(".tk .k-sbar-save").click();
    await danger.locator(".k-btn-dgr").click();
    await t.until(async () => !(await page.locator(".tk .k-sbar").evaluate(el => el.classList.contains("is-dirty"))), "保存后保存条恢复干净");
    t.eq(writes, 1, "只保存已确认的内容");

    await page.locator('.in-tab[data-tab="players"]').click();
    await page.waitForSelector(".pl");
    await page.locator('.in-tab[data-tab="tasks"]').click();
    await page.waitForSelector(".tk-box");
    await t.until(async () => (await page.locator('.tk-fd[data-folder="日常"]').count()) === 1, "切回定时任务保留日常文件夹");
    t.ok((await page.getByRole("switch", { name: "崩溃自动重启" }).getAttribute("aria-checked")) !== initChecked, "崩溃自动重启保存后持久化");
  },

  "代理端：禁用定时备份与两颗预设，后端拒绝含 backup 的策略（B4-14）": async t => {
    await t.state({ stage4: { active: true } });
    const page = await t.open(instUrl("群组代理", "tasks"));
    await page.waitForSelector(".tk-box");

    // 备份类型分段选项和两颗预设胶囊都禁用
    const backupOpt = page.locator('.tk-add .k-seg[aria-label="任务类型"] .k-seg-opt[data-value="backup"]');
    t.ok((await backupOpt.getAttribute("aria-disabled")) === "true", "代理端禁用备份类型选项");
    const savePre = page.locator('.tk-chip[data-pre="save"]');
    const sweepPre = page.locator('.tk-chip[data-pre="sweep"]');
    t.ok((await savePre.getAttribute("aria-disabled")) === "true", "代理端禁用每小时存档预设");
    t.ok((await sweepPre.getAttribute("aria-disabled")) === "true", "代理端禁用每小时扫地预设");

    // 添加一条普通每天定时重启并保存成功
    await page.locator(".tk-at .tk-in").fill("05:00");
    await page.locator(".tk-addb").click();
    await page.locator(".tk .k-sbar-save").click();
    await t.until(async () => !(await page.locator(".tk .k-sbar").evaluate(el => el.classList.contains("is-dirty"))), "代理端保存普通重启任务成功");

    // 后端校验：直接提交含 backup 的策略应被代理端拒绝（400）
    const res = await fetch(t.url(`/api/instances/${encodeURIComponent("群组代理")}/policies`), {
      method: "PUT",
      headers: { "Content-Type": "application/json", "X-Token": "mock" },
      body: JSON.stringify({ addSchedules: [{ type: "backup", at: "04:00" }] }),
    });
    t.ok(res.status === 400, "代理端提交定时备份策略返回 400，实际：" + res.status);
  },
};
