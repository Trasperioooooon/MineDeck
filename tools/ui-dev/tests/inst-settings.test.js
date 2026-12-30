// 服务器详情页 · 常用设置与全部配置测试（阶段 4 第 10 步，B4-17 / B4-18 / B4-22）。
"use strict";

const instUrl = (name, tail) => `#/inst/${encodeURIComponent(name)}/${tail}`;

module.exports = {
  "常用设置：搜索筛选、两行 MOTD 与选区调色板（B4-17/18）、端口校验与保存后重启提示": async t => {
    await t.state({ stage4: { active: true } });
    const page = await t.open(instUrl("生存服 · 朋友", "settings/common"));
    await page.waitForSelector(".st-cm .st-box");

    // 1) 搜索筛选 + Esc 清空
    const qIn = page.locator(".st-search .k-field-in");
    await qIn.fill("视距");
    await t.until(async () => await page.locator('.st-f[data-k="motd"]').evaluate(el => el.hidden), "搜索视距时隐藏 MOTD");
    t.ok(!(await page.locator('.st-f[data-k="view-distance"]').evaluate(el => el.hidden)), "搜索视距时保留视距项");
    await qIn.press("Escape");
    await t.until(async () => !(await page.locator('.st-f[data-k="motd"]').evaluate(el => el.hidden)), "按 Esc 清空搜索恢复 MOTD");

    // 2) B4-17 + B4-18：两行 MOTD 限制与调色板局部选区着色
    const motdTa = page.locator('.st-f[data-k="motd"] textarea.st-in');
    await motdTa.fill("Hello World");
    // 选中 "Hello"（0..5），点调色板金色 §6 -> 应只包裹 "Hello" 并在后补 §r
    await motdTa.evaluate(el => { el.focus(); el.setSelectionRange(0, 5); });
    await page.locator('.st-f[data-k="motd"] .k-btn-ico').click();
    await page.waitForSelector("#menus .st-palp");
    await page.locator('#menus .st-palp .st-pc[data-c="6"]').click();
    t.ok((await motdTa.inputValue()) === "§6Hello§r World", "选区着色只改选中段并补 §r，实际：" + (await motdTa.inputValue()));
    // 关掉调色板
    await page.keyboard.press("Escape");
    await t.until(async () => (await page.locator("#menus .st-palp").count()) === 0, "Esc 关闭调色板");

    // 换行形成两行，第三次回车被阻止
    await motdTa.evaluate(el => {
      el.focus();
      el.setSelectionRange(el.value.length, el.value.length);
    });
    await motdTa.press("Enter");
    await motdTa.type("Line 2");
    await motdTa.press("Enter");
    const motdVal = await motdTa.inputValue();
    t.ok(motdVal.split("\n").length === 2 && motdVal.endsWith("Line 2"), "MOTD 最多两行，第三行回车被阻止，实际：" + JSON.stringify(motdVal));
    t.ok((await page.locator(".st-mdp").textContent()).includes("Line 2"), "MOTD 预览实时显示两行内容");

    // 3) 端口越界拦下保存，修正后允许保存
    const portIn = page.locator('.st-f[data-k="server-port"] .st-in');
    await portIn.fill("70000");
    await t.until(async () => page.locator('.st-f[data-k="server-port"] .st-iw').evaluate(el => el.classList.contains("is-bad")), "端口 70000 标红");
    t.ok((await page.locator(".st-cm .k-sbar-save").getAttribute("aria-disabled")) === "true", "存在填错项时保存键置灰");
    await page.locator(".st-cm .k-sbar-save").click({ force: true });
    t.ok(!t.mock.state.lastPropsPut, "存在填错项时点击保存被拦下");

    await portIn.fill("25566");
    await t.until(async () => (await page.locator(".st-cm .k-sbar-save").getAttribute("aria-disabled")) === null, "端口改回有效值后保存键亮起");
    t.ok((await page.locator(".st-cm .k-sbar-note").textContent()).includes("保存后需重启生效"), "运行中有改动时提示保存后需重启生效");

    // 4) 保存提交双行 MOTD 与端口，出现「已保存，重启服务器后生效」与「立即重启」
    await page.locator(".st-cm .k-sbar-save").click();
    await t.until(async () => !!t.mock.state.lastPropsPut, "提交 PUT /properties");
    const motdSent = t.mock.state.lastPropsPut.pairs.find(p => p.key === "motd");
    t.ok(motdSent && motdSent.value === "§6Hello§r World\nLine 2", "提交的 MOTD 保留双行换行");
    await t.until(async () => (await page.locator(".st-cm .k-sbar-note").textContent()).includes("已保存，重启服务器后生效"), "保存后显示待重启提示");
    t.ok((await page.locator('.st-cm .st-sbar-re:has-text("立即重启")').count()) === 1, "保存后出现立即重启按钮");
  },

  "常用设置（26.2 原版）：游戏规则区启动中禁用，运行中即时发 /gamerule 不进保存条": async t => {
    await t.state({ stage4: { active: true } });
    const page = await t.open(instUrl("原版快照测试", "settings/common"));
    await page.waitForSelector('.st-sw-wrap[data-gr="pvp"]');

    // 原版快照测试初始状态为 starting，游戏规则开关禁用
    const pvpSw = page.locator('.st-sw-wrap[data-gr="pvp"] .k-sw');
    t.ok((await pvpSw.getAttribute("aria-disabled")) === "true", "未运行时游戏规则开关禁用");

    // 切为 running 后重新打开，开关可用且立即发 /gamerule 命令
    await t.state({ inst: { name: "原版快照测试", status: "running" } });
    const page2 = await t.open(instUrl("原版快照测试", "settings/common"));
    await page2.waitForSelector('.st-sw-wrap[data-gr="pvp"]');
    const pvpSw2 = page2.locator('.st-sw-wrap[data-gr="pvp"] .k-sw');
    t.ok((await pvpSw2.getAttribute("aria-disabled")) === null, "运行中游戏规则开关可用");
    await pvpSw2.click();
    await t.until(() => (t.mock.state.commands || []).some(c => c.cmd === "gamerule pvp false"), "发送 gamerule pvp false");
    t.ok(!(await page2.locator(".st-cm .k-sbar").evaluate(el => el.classList.contains("is-dirty"))), "切换游戏规则不进保存条");
  },

  "全部配置（B4-22）：布尔两段、版本下拉、异常值标黄、搜索与未保存拦截": async t => {
    await t.state({
      stage4: {
        active: true,
        props: {
          "生存服 · 朋友": [
            { key: "difficulty", value: "insane" },
            { key: "level-type", value: "minecraft:normal" },
            { key: "max-players", value: "20" },
            { key: "online-mode", value: "yes" },
            { key: "pvp", value: "true" },
          ],
        },
      },
    });
    const page = await t.open(instUrl("生存服 · 朋友", "settings/raw"));
    await page.waitForSelector(".rw-row");

    // 异常布尔值 online-mode=yes 标黄（is-odd）且不选中任一段
    const onlineRow = page.locator('.rw-row[data-k="online-mode"]');
    t.ok(await onlineRow.locator(".rw-seg-wrap").evaluate(el => el.classList.contains("is-odd")), "异常布尔值标黄");
    t.ok((await onlineRow.locator(".k-seg-opt.is-on").count()) === 0, "异常布尔值两段都不选中");

    // 异常枚举值 difficulty=insane 标黄（is-odd）
    const diffRow = page.locator('.rw-row[data-k="difficulty"]');
    t.ok(await diffRow.locator(".rw-sel").evaluate(el => el.classList.contains("is-odd")), "异常枚举值标黄");

    // 正常布尔项 pvp 切换为 false
    const pvpRow = page.locator('.rw-row[data-k="pvp"]');
    await pvpRow.locator('.k-seg-opt[data-value="false"]').click();
    t.ok(await pvpRow.evaluate(el => el.classList.contains("is-mod")), "改动行显示未保存小点");

    // 版本化 level-type 下拉选 minecraft:flat
    const ltRow = page.locator('.rw-row[data-k="level-type"]');
    await ltRow.locator(".rw-sel").click();
    await page.locator('#menus .k-menu-it:has-text("minecraft:flat")').click();
    t.ok((await ltRow.locator(".rw-sv").textContent()) === "minecraft:flat", "选中 minecraft:flat");

    // 搜索 + Esc 清空
    const qIn = page.locator(".rw-search .k-field-in");
    await qIn.fill("max-players");
    await t.until(async () => (await page.locator(".rw-c").textContent()) === "找到 1 项", "搜索找到 1 项");
    await qIn.press("Escape");
    await t.until(async () => (await page.locator(".rw-c").textContent()) === "共 5 项", "Esc 恢复共 5 项");

    // 未保存拦截 -> 取消 -> 点击保存
    t.ok((await page.locator(".rw .k-sbar-note").textContent()).includes("保存后需重启生效"), "运行中显示保存后需重启生效");
    await page.locator('.in-tab[data-tab="players"]').click();
    await page.waitForSelector("#dialogs .k-dlg");
    await page.locator('#dialogs .k-dlg .k-btn:has-text("取消")').click();
    await t.until(async () => (await page.locator("#dialogs .k-dlg").count()) === 0, "取消离开关闭确认框");

    await page.locator(".rw .k-sbar-save").click();
    await t.until(async () => !(await page.locator(".rw .k-sbar").evaluate(el => el.classList.contains("is-dirty"))), "保存成功恢复干净");
    t.ok(t.mock.state.lastPropsPut.pairs.some(p => p.key === "level-type" && p.value === "minecraft:flat"), "保存携带修改的 level-type");
  },

  "全部配置：两行 MOTD 改别的键或改 MOTD 自身均原样保留换行（二.11）": async t => {
    await t.state({
      stage4: {
        active: true,
        props: {
          "生存服 · 朋友": [
            { key: "max-players", value: "20" },
            { key: "motd", value: "§a欢迎来到生存服\n§7周末联机中" },
          ],
        },
      },
    });
    const page = await t.open(instUrl("生存服 · 朋友", "settings/raw"));
    await page.waitForSelector('.rw-row[data-k="motd"] textarea.rw-v.is-motd');

    const motdTa = page.locator('.rw-row[data-k="motd"] textarea.rw-v.is-motd');
    t.eq(await motdTa.inputValue(), "§a欢迎来到生存服\n§7周末联机中", "读入两行 MOTD 保留换行");

    // 1) 改别的键保存，motd 不被剥离换行且保持原两行
    const mpIn = page.locator('.rw-row[data-k="max-players"] input.rw-v');
    await mpIn.fill("30");
    await page.click(".rw .k-sbar-save");
    await t.until(async () => !(await page.locator(".rw .k-sbar").evaluate(el => el.classList.contains("is-dirty"))), "保存 max-players 完成");
    t.eq(await motdTa.inputValue(), "§a欢迎来到生存服\n§7周末联机中", "改别的键后两行 MOTD 仍是两行（二.11）");

    // 2) 直接编辑 motd（第三行回车被拦下），保存后仍携带换行符
    await motdTa.click();
    await motdTa.fill("Line One\nLine Two");
    await motdTa.press("Enter");
    t.eq(await motdTa.inputValue(), "Line One\nLine Two", "第三行回车被拦截");
    await page.click(".rw .k-sbar-save");
    await t.until(() => t.mock.state.lastPropsPut && t.mock.state.lastPropsPut.pairs.some(p => p.key === "motd"), "保存 MOTD");
    const sent = t.mock.state.lastPropsPut.pairs.find(p => p.key === "motd");
    t.eq(sent.value, "Line One\nLine Two", "编辑 MOTD 保存后两行换行原样往返（二.11）");
  },

  "常用设置、全部配置：改了没存就离开这台服务器，选「保存」存好以后马上换页，页面上没有报错（存完顺手刷新页头，离开就算了）": async t => {
    await t.state({ stage4: { active: true } });
    for (const [tail, edit, sentKey] of [
      ["settings/raw", page => page.locator('.rw-row[data-k="pvp"] .k-seg-opt[data-value="false"]').click(), "pvp"],
      ["settings/common", page => page.locator('.st-f[data-k="server-port"] .st-in').fill("25566"), "server-port"],
    ]) {
      const page = await t.open(instUrl("生存服 · 朋友", tail));
      await page.waitForSelector(tail === "settings/raw" ? ".rw-row" : ".st-cm .st-box");
      await edit(page);
      await page.evaluate(() => { location.hash = "#/"; });
      await t.until(async () => (await page.evaluate(() => document.querySelector("#dialogs .k-dlg-title")?.textContent || "")) === "有未保存的修改",
        `${tail}：离开前先问有未保存的修改`);
      await page.click('#dialogs [data-key="save"]');
      await page.waitForSelector(".hm-hd");
      t.ok(((t.mock.state.lastPropsPut || {}).pairs || []).some(p => p.key === sentKey), `${tail}：改的那一项存上了`);
      // 存完顺手发出去的刷新在换页那一刻就作废了，首页装上时没接住的 Promise 早该冒出来；再多等一会儿只是留余量，不是时限
      await page.waitForTimeout(300);
      t.eq(t.errors, [], `${tail}：存好以后马上离开，页面上没有报错`);
    }
  },
  "常用设置、全部配置的搜索框：输入法组字时按 Esc 不清空，上屏以后按一次才清空": async t => {
    await t.state({ stage4: { active: true } });
    for (const [tail, sel, ready] of [["settings/common", ".st-search .k-field-in", ".st-cm .st-box"], ["settings/raw", ".rw-search .k-field-in", ".rw-row"]]) {
      const page = await t.open(instUrl("生存服 · 朋友", tail));
      await page.waitForSelector(ready);
      const qIn = page.locator(sel);
      await qIn.fill("视距");
      // 组字期间的按键带着 isComposing；有的浏览器在头尾两个按键上只有 keyCode 229。这时的 Esc 是取消候选字
      for (const init of [{ isComposing: true }, { keyCode: 229 }]) {
        await qIn.evaluate((el, o) => el.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true, cancelable: true, ...o })), init);
        t.eq(await qIn.inputValue(), "视距", `${tail}：组字时的 Esc 留给输入法（${Object.keys(init)[0]}）`);
      }
      await qIn.press("Escape");
      t.eq(await qIn.inputValue(), "", `${tail}：没有组字时按一次 Esc 清空`);
    }
  },
};
