// 服务器详情页 →「设置 → 代理配置」。
"use strict";

const instUrl = (name, tail = "") => `#/inst/${encodeURIComponent(name)}${tail ? "/" + tail : ""}`;

module.exports = {
  "Velocity 能打开并保存主配置，只列出一层插件配置": async t => {
    const page = await t.open(instUrl("群组代理", "settings/proxy"));
    await page.waitForSelector(".px-ed");
    const chips = await page.evaluate(() => [...document.querySelectorAll(".px-files .st-chip")].map(b => b.dataset.px));
    t.eq(chips, ["velocity.toml", "forwarding.secret", "plugins/ViaVersion/config.yml"], "主配置加上一层插件配置，更深的不列");
    t.ok((await page.getAttribute(".px-files", "title")).includes("不能上传、删除"), "写明不是文件管理器在 files 的 title 里");
    t.ok((await page.getAttribute('.px-files .st-chip[data-px="velocity.toml"]', "title")).includes("保存后要重启才读"), "各个文件在 chip 上带具体 title（照草图的字）");
    t.ok((await page.inputValue(".px-ed")).includes('bind = "0.0.0.0:25577"'), "打开 velocity.toml");

    const ed = page.locator(".px-ed");
    await ed.fill('bind = "0.0.0.0:25580"\nmotd = "大厅"\n');
    await t.until(async () => await page.locator(".k-sbar-save .k-btn-lbl").textContent() === "保存", "保存键变成草图要求的“保存”");
    await page.click(".k-sbar-save");
    await t.until(() => t.mock.state.lastProxyCfg && t.mock.state.lastProxyCfg.path === "velocity.toml", "应提交这份配置");
    t.eq(t.mock.state.lastProxyCfg.mode, "replace", "整份替换");
    t.ok(t.mock.state.lastProxyCfg.content.includes("25580"), "新的监听端口写进去了");
    await t.until(async () => (await page.locator(".k-sbar.is-dirty").count()) === 0, "保存后不再算未保存");
    t.eq(t.mock.state.lastProxyCfg.ack, false, "普通配置不用确认");
  },

  "保存转发密钥要先确认，取消不写入": async t => {
    const page = await t.open(instUrl("群组代理", "settings/proxy"));
    await page.waitForSelector('.px-files .st-chip[data-px="forwarding.secret"]');
    await page.click('.px-files .st-chip[data-px="forwarding.secret"]');
    await t.until(async () => (await page.inputValue(".px-ed")).includes("secret-from-velocity"), "打开转发密钥");
    await page.fill(".px-ed", "new-secret-value\n");
    await page.click(".k-sbar-save");
    await page.waitForSelector("#dialogs .k-dlg");
    t.ok((await page.textContent("#dialogs .k-dlg")).includes("保存转发密钥"), "先问一句");
    await page.click('#dialogs .k-dlg button:has-text("取消")');
    await t.until(async () => (await page.locator("#dialogs .k-dlg").count()) === 0, "取消关掉确认框");
    t.eq(t.mock.state.lastProxyCfg, null, "取消不应写入");
    await page.click(".k-sbar-save");
    await page.click('#dialogs .k-dlg .k-btn-dgr:has-text("确认保存")');
    await t.until(() => t.mock.state.lastProxyCfg && t.mock.state.lastProxyCfg.path === "forwarding.secret", "确认后才保存");
    t.eq(t.mock.state.lastProxyCfg.ack, true, "确认以后带上 ack");
    t.ok(t.mock.state.lastProxyCfg.content.includes("new-secret-value"), "新密钥写进去了");
  },

  "还没有主配置时说明要等第一次启动，远程管理写明能改不能开文件夹": async t => {
    t.allowErrors = true; // 还没有的主配置会去读一次，接口按原来的约定回 404，浏览器控制台会记一条
    await t.state({
      local: false,
      proxyCfg: { "群组代理": { "forwarding.secret": "only\n" } },
    });
    const page = await t.open(instUrl("群组代理", "settings/proxy"));
    await page.waitForSelector(".px");
    t.ok((await page.textContent(".px")).includes("还没有 velocity.toml"), "缺文件时说明第一次启动后生成");
    t.ok((await page.getAttribute(".px-files", "title")).includes("正在远程管理"), "远程管理说明收进文件栏悬停 title");
    t.eq(await page.locator(".px-ed").count(), 0, "还没有的文件不给一个空编辑器");
    t.eq(await page.locator('.px-undo[aria-disabled="true"]').count(), 1, "缺文件时恢复上一份按钮应置灰");
    t.ok((await page.getAttribute(".px-undo", "title")).includes("尚未生成"), "缺文件时悬停说明原因");
    const other = t.errors.filter(e => !String(e).includes("404"));
    t.eq(other, [], "除了还没有的配置文件，不该有别的报错");
  },

  "深浅主题下编辑框的字和底色分得开": async t => {
    for (const theme of ["light", "dark"]) {
      const page = await t.open(instUrl("群组代理", "settings/proxy"), { theme });
      await page.waitForSelector(".px-ed");
      // 底色在外面那层 .px-edw 上（里面的 textarea 是透明的，挂 scroll.js 的细滚动条）
      const ratio = await page.evaluate(() => {
        const fg = getComputedStyle(document.querySelector(".px-ed")).color;
        const bg = getComputedStyle(document.querySelector(".px-edw")).backgroundColor;
        const nums = c => (String(c).match(/\d+/g) || []).slice(0, 3).map(Number);
        const lin = v => { v /= 255; return v <= 0.03928 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4; };
        const L = c => 0.2126 * lin(c[0]) + 0.7152 * lin(c[1]) + 0.0722 * lin(c[2]);
        const a = L(nums(fg));
        const b = L(nums(bg));
        return (Math.max(a, b) + 0.05) / (Math.min(a, b) + 0.05);
      });
      t.ok(ratio >= 4.5, `${theme} 主题对比度应至少 4.5，实际 ${ratio}`);
      // 不出系统滚动条（MASTER 第 6 节）：编辑框挂的是 scroll.js 的细条
      const sb = await page.evaluate(() => ({
        width: getComputedStyle(document.querySelector(".px-ed")).scrollbarWidth,
        thumb: !!document.querySelector(".px-edw > .k-thumb"),
      }));
      t.eq(sb, { width: "none", thumb: true }, `${theme} 主题下编辑框不出系统滚动条，用自己画的细条`);
    }
  },

  "选中的那份有滑动选中框，换文件时跟过去": async t => {
    const page = await t.open(instUrl("群组代理", "settings/proxy"));
    await page.waitForSelector(".px-ed");
    const hlOn = sel => page.evaluate(s => {
      const hl = document.querySelector(".px-files > .k-slide-hl");
      const on = document.querySelector(s);
      if (!hl || !on || getComputedStyle(hl).opacity === "0") return false;
      const a = hl.getBoundingClientRect(), b = on.getBoundingClientRect();
      return Math.abs(a.left - b.left) < 1.5 && Math.abs(a.top - b.top) < 1.5 && Math.abs(a.width - b.width) < 1.5;
    }, sel);
    await t.until(() => hlOn('.px-files .st-chip[data-px="velocity.toml"]'), "选中框落在 velocity.toml 上");
    await page.click('.px-files .st-chip[data-px="plugins/ViaVersion/config.yml"]');
    await t.until(() => hlOn('.px-files .st-chip[data-px="plugins/ViaVersion/config.yml"]'), "换文件后选中框跟过去");
  },

  "配置长了在编辑框里自己滚，细滚动条跟着走": async t => {
    const wide = "# " + "很长的一行说明，".repeat(40);
    const long = wide + "\n" + Array.from({ length: 160 }, (_, n) => `# 第 ${n + 1} 行说明`).join("\n") + '\nbind = "0.0.0.0:25577"\n';
    await t.state({ proxyCfg: { "群组代理": { "velocity.toml": long, "forwarding.secret": "secret-from-velocity\n" } } });
    const page = await t.open(instUrl("群组代理", "settings/proxy"));
    await page.waitForSelector(".px-edw > .k-thumb");
    await t.until(async () => !(await page.evaluate(() => document.querySelector(".px-edw").classList.contains("is-fits"))), "内容超过编辑框高度时细条要出来");
    const top0 = await page.evaluate(() => parseFloat(document.querySelector(".px-edw > .k-thumb").style.top) || 0);
    await page.evaluate(() => { const ta = document.querySelector(".px-ed"); ta.scrollTop = ta.scrollHeight; });
    await t.until(async () => (await page.evaluate(() => parseFloat(document.querySelector(".px-edw > .k-thumb").style.top) || 0)) > top0, "滚到底细条跟着往下走");
    t.ok(await page.evaluate(() => document.querySelector(".px-edw").classList.contains("can-up")), "滚下去以后上面那头淡出");
    // 配置不折行：长行要能横着滚（scroll.js 默认关了横向滚动，这里单独放开；横向不出可见的条）
    await page.evaluate(() => { const ta = document.querySelector(".px-ed"); ta.scrollTop = 0; ta.scrollLeft = 0; });
    const box = await page.locator(".px-ed").boundingBox();
    await page.mouse.move(box.x + box.width / 2, box.y + box.height / 2);
    await page.mouse.wheel(400, 0);
    await t.until(async () => (await page.evaluate(() => document.querySelector(".px-ed").scrollLeft)) > 0, "长行能用滚轮横着滚");
  },

  "游戏服的设置里没有代理配置": async t => {
    const page = await t.open(instUrl("生存服 · 朋友", "settings/proxy"));
    await page.waitForSelector(".st-cm, .rw, .st-jv");
    t.eq(await page.locator('.in-sub[data-sub="proxy"]').count(), 0, "游戏服不出现代理配置");
    t.ok(!decodeURIComponent(await page.evaluate(() => location.hash)).endsWith("/settings/proxy"), "用不了的地址会离开代理配置");
  },

  "同一次打开连着保存两次（含等长修改）不触发 409，第二次成功写入": async t => {
    const page = await t.open(instUrl("群组代理", "settings/proxy"));
    await page.waitForSelector(".px-ed");
    const orig = await page.inputValue(".px-ed");
    // 两次都是等长替换（25577 -> 25588 -> 25599），证明指纹按内容算且保存后会刷新 fileHash
    const first = orig.replace("25577", "25588");
    const second = orig.replace("25577", "25599");
    t.eq(first.length, orig.length, "第一次修改应与原内容等长");
    t.eq(second.length, first.length, "第二次修改应与第一次等长");

    await page.fill(".px-ed", first);
    await page.click(".k-sbar-save");
    await t.until(() => t.mock.state.proxyCfg["群组代理"]["velocity.toml"] === first, "第一次保存应写入后端");
    await t.until(async () => (await page.locator(".k-sbar.is-dirty").count()) === 0, "第一次保存后保存条应收起");
    t.eq(await page.locator("#dialogs .k-dlg").count(), 0, "第一次保存不应弹出冲突框");

    await page.fill(".px-ed", second);
    await page.click(".k-sbar-save");
    await t.until(() => t.mock.state.proxyCfg["群组代理"]["velocity.toml"] === second, "第二次保存应写入后端");
    await t.until(async () => (await page.locator(".k-sbar.is-dirty").count()) === 0, "第二次保存后保存条应收起");
    t.eq(await page.locator("#dialogs .k-dlg").count(), 0, "第二次保存不应触发 409 冲突框");
    t.eq(t.mock.state.lastProxyCfg.content, second, "后端最终内容应为第二次保存的值");
  },

  "远程换转发密钥看不到原值，放弃可清空，不离开页面可连续更换两次": async t => {
    const crypto = require("node:crypto");
    await t.state({ local: false });
    const page = await t.open(instUrl("群组代理", "settings/proxy"));
    await page.waitForSelector('.px-files .st-chip[data-px="forwarding.secret"]');

    // 校验仿真后端远程读 forwarding.secret 不回 content 和 size，且指纹不是明文 SHA-256
    const remoteMeta = await page.evaluate(async () => {
      const r = await fetch(`/api/instances/${encodeURIComponent("群组代理")}/config?path=forwarding.secret`, {
        headers: { "X-Token": "mock" },
      });
      return r.json();
    });
    t.eq(remoteMeta.ok, true, "远程读转发密钥元信息成功");
    t.eq(remoteMeta.data.secret, true, "应标明 secret: true");
    t.eq("content" in remoteMeta.data, false, "远程读整份密钥不应返回 content");
    t.eq("size" in remoteMeta.data, false, "远程读整份密钥不应返回 size");
    const plainSha = crypto.createHash("sha256").update("secret-from-velocity\n", "utf8").digest("hex");
    t.ok(remoteMeta.data.hash && remoteMeta.data.hash !== plainSha, "远程指纹应使用带密钥哈希而非明文 SHA-256");

    await page.click('.px-files .st-chip[data-px="forwarding.secret"]');
    await page.waitForSelector(".px-new");
    t.eq(await page.locator(".px-ed").count(), 0, "远程转发密钥不显示整份编辑框");
    t.ok(!(await page.textContent(".px")).includes("secret-from-velocity"), "页面上看不到原密钥");
    t.eq(await page.inputValue(".px-new"), "", "输入框初始为空");

    // 输入后点「放弃修改」能清空 .px-new
    await page.fill(".px-new", "draft-secret-temp");
    await t.until(async () => (await page.locator(".k-sbar.is-dirty").count()) === 1, "输入新密钥后应出现未保存态");
    await page.click(".k-sbar-discard");
    await t.until(async () => (await page.locator(".k-sbar.is-dirty").count()) === 0, "放弃后不再算未保存");
    t.eq(await page.inputValue(".px-new"), "", "放弃后应清空 .px-new 输入框");

    // 第一次远程换密钥：确认框 + ack: true + 写入后清空输入框
    await page.fill(".px-new", "remote-secret-one");
    await page.click(".k-sbar-save");
    await page.waitForSelector("#dialogs .k-dlg");
    t.ok((await page.textContent("#dialogs .k-dlg")).includes("保存转发密钥"), "第一次换密钥应先弹出确认框");
    await page.click('#dialogs .k-dlg .k-btn-dgr:has-text("确认保存")');
    await t.until(() => t.mock.state.proxyCfg["群组代理"]["forwarding.secret"] === "remote-secret-one", "第一次新密钥应写入后端");
    t.eq(t.mock.state.lastProxyCfg.ack, true, "第一次远程保存应带 ack: true");
    await t.until(async () => (await page.locator(".k-sbar.is-dirty").count()) === 0, "第一次保存后保存条应收起");
    t.eq(await page.inputValue(".px-new"), "", "第一次保存后应清空 .px-new 输入框");

    // 不离开页面接着换第二次转发密钥（等长替换）也成功
    await page.fill(".px-new", "remote-secret-two");
    await t.until(async () => (await page.locator(".k-sbar.is-dirty").count()) === 1, "再次输入新密钥应触发未保存态");
    await page.click(".k-sbar-save");
    await page.waitForSelector("#dialogs .k-dlg");
    await page.click('#dialogs .k-dlg .k-btn-dgr:has-text("确认保存")');
    await t.until(() => t.mock.state.proxyCfg["群组代理"]["forwarding.secret"] === "remote-secret-two", "第二次新密钥应写入后端");
    t.eq(t.mock.state.lastProxyCfg.ack, true, "第二次远程保存应带 ack: true");
    await t.until(async () => (await page.locator(".k-sbar.is-dirty").count()) === 0, "第二次保存后保存条应收起");
    t.eq(await page.inputValue(".px-new"), "", "第二次保存后应再次清空 .px-new");
  },

  "收到 409 冲突时保留未保存修改，确认重新读取才加载最新内容": async t => {
    t.allowErrors = true; // 模拟的 409 响应会在浏览器控制台记一条 HTTP 409
    const page = await t.open(instUrl("群组代理", "settings/proxy"));
    await page.waitForSelector(".px-ed");

    // 先验证切换文件不整页重画（.px 与 .px-files DOM 引用 === 保持同一节点）
    const rootHandle = await page.evaluateHandle(() => document.querySelector(".px"));
    const filesHandle = await page.evaluateHandle(() => document.querySelector(".px-files"));
    await page.click('.px-files .st-chip[data-px="forwarding.secret"]');
    await t.until(async () => await page.locator('.px-files .st-chip[data-px="forwarding.secret"]').getAttribute("aria-selected") === "true", "切换文件成功");
    t.eq(await page.evaluate(r => document.querySelector(".px") === r, rootHandle), true, "切换文件时不应销毁重建外壳 .px");
    t.eq(await page.evaluate(f => document.querySelector(".px-files") === f, filesHandle), true, "切换文件时不应销毁重建文件栏 .px-files");
    await page.click('.px-files .st-chip[data-px="velocity.toml"]');
    await t.until(async () => await page.locator('.px-files .st-chip[data-px="velocity.toml"]').getAttribute("aria-selected") === "true", "切回 velocity.toml");
    await t.until(async () => (await page.inputValue(".px-ed")).includes("25577"), "切回后已载入 velocity.toml");

    // 模拟后台文件在打开后被外部修改
    const external = 'bind = "0.0.0.0:25590"\nmotd = "外部已修改"\nplayer-info-forwarding-mode = "modern"\n';
    const mine = 'bind = "0.0.0.0:25581"\nmotd = "我的未保存草稿"\nplayer-info-forwarding-mode = "modern"\n';
    t.mock.state.proxyCfg["群组代理"]["velocity.toml"] = external;

    await page.fill(".px-ed", mine);
    await page.click(".k-sbar-save");
    await page.waitForSelector("#dialogs .k-dlg");
    t.ok((await page.textContent("#dialogs .k-dlg")).includes("这份配置在别处改过了"), "409 应弹出冲突确认框");

    // 点取消（保留当前修改）：编辑框里未保存的新内容完好保留，后端未被覆盖
    await page.click('#dialogs .k-dlg button:has-text("保留当前修改")');
    await t.until(async () => (await page.locator("#dialogs .k-dlg").count()) === 0, "点击保留当前修改应关闭弹窗");
    t.eq(await page.inputValue(".px-ed"), mine, "取消后应完整保留编辑框里未保存的内容");
    t.eq(await page.locator(".k-sbar.is-dirty").count(), 1, "取消后仍保持未保存状态");
    t.eq(t.mock.state.proxyCfg["群组代理"]["velocity.toml"], external, "后台文件不应被覆盖");

    // 再点保存触发 409 后点确认（重新读取）：加载出后台最新内容
    await page.click(".k-sbar-save");
    await page.waitForSelector("#dialogs .k-dlg");
    await page.click('#dialogs .k-dlg .k-btn-dgr:has-text("重新读取")');
    await t.until(async () => (await page.locator("#dialogs .k-dlg").count()) === 0, "点击重新读取应关闭弹窗");
    await t.until(async () => (await page.inputValue(".px-ed")) === external, "确认重新读取后应加载后台最新内容");
    await t.until(async () => (await page.locator(".k-sbar.is-dirty").count()) === 0, "重新读取后保存条应收起");
    const other = t.errors.filter(e => !String(e).includes("409"));
    t.eq(other, [], "除了模拟的 409，不该有别的报错");
  },

  "恢复上一份在有未保存修改时提醒，且无备份时置灰，恢复后提示另存路径": async t => {
    const page = await t.open(instUrl("群组代理", "settings/proxy"));
    await page.waitForSelector(".px-ed");
    
    // 初始没有备份，恢复上一份按钮应置灰并有悬停提示，强制点击也不应发请求（只弹出原因提示）
    t.eq(await page.locator('.px-undo[aria-disabled="true"]').count(), 1, "初始无备份，恢复上一份按钮应置灰");
    t.ok((await page.getAttribute(".px-undo", "title")).includes("还没有可恢复的备份"), "悬停原因");
    await page.click(".px-undo", { force: true });
    t.eq(await page.locator("#dialogs .k-dlg").count(), 0, "无备份置灰时点击不应弹恢复确认框");
    t.eq(t.mock.state.lastProxyCfg, null, "无备份置灰时点击不应发 undo 请求");

    const orig = await page.inputValue(".px-ed");
    const saved = orig.replace("25577", "25582");
    await page.fill(".px-ed", saved);
    await page.click(".k-sbar-save");
    await t.until(() => t.mock.state.proxyCfg["群组代理"]["velocity.toml"] === saved, "先存一版留出备份");
    await t.until(async () => (await page.locator('.px-undo[aria-disabled="true"]').count()) === 0, "保存后立即点亮恢复上一份按钮");

    await page.fill(".px-ed", saved.replace("25582", "25583"));
    await page.click('.px-undo');
    await page.waitForSelector("#dialogs .k-dlg");
    const undoDlg = await page.textContent("#dialogs .k-dlg");
    t.ok(undoDlg.includes("未保存的修改"), "有未保存修改时恢复确认框应提醒会一并丢掉");
    t.ok(undoDlg.includes("恢复上一份 velocity.toml？"), "确认框标题带上文件名（照草图）");
    await page.click('#dialogs .k-dlg .k-btn-dgr:has-text("确认恢复")');
    await t.until(async () => (await page.inputValue(".px-ed")) === orig, "恢复后应回到上一份内容");
    await t.until(async () => {
      const txt = await page.textContent("#toasts");
      return txt.includes(".minedeck/config-backups/") && txt.includes(".kept~");
    }, "恢复成功提示应写出原内容另存路径");
    t.eq(t.mock.state.lastProxyCfg.mode, "undo", "应发送 undo 请求");
    t.ok(String(t.mock.state.lastProxyCfg.kept || "").startsWith(".minedeck/config-backups/"), "后端应返回 kept 相对路径");
    
    await t.until(async () => (await page.locator('.px-undo[aria-disabled="true"]').count()) === 1, "恢复消费唯一备份后按钮再次置灰");
  },

  "连着点两个文件、先点的那份后读回来，页面停在后点的那份": async t => {
    const page = await t.open(instUrl("群组代理", "settings/proxy"));
    await page.waitForSelector(".px-ed");
    let released = null;
    const gate = new Promise(r => { released = r; });
    // 让 forwarding.secret 那一次读慢下来：等后点的那份已经画好以后才放行
    await page.route(/\/config\?path=forwarding\.secret/, async route => { await gate; await route.continue(); });
    await page.click('.px-files .st-chip[data-px="forwarding.secret"]');
    await page.click('.px-files .st-chip[data-px="plugins/ViaVersion/config.yml"]');
    await t.until(async () => await page.locator('.px-files .st-chip[data-px="plugins/ViaVersion/config.yml"]').getAttribute("aria-selected") === "true", "后点的那份选中");
    const via = await page.inputValue(".px-ed");
    released();
    await page.waitForTimeout(400);
    t.eq(await page.locator('.px-files .st-chip[aria-selected="true"]').getAttribute("data-px"), "plugins/ViaVersion/config.yml", "选中的还是后点的那份");
    t.eq(await page.inputValue(".px-ed"), via, "先点的那份晚回来，不能把编辑框换成它的内容");
    t.ok(!(await page.inputValue(".px-ed")).includes("secret-from-velocity"), "编辑框里不该出现转发密钥");
  },

  "保存的这一会儿又打了字，存完照旧算没保存": async t => {
    const page = await t.open(instUrl("群组代理", "settings/proxy"));
    await page.waitForSelector(".px-ed");
    const orig = await page.inputValue(".px-ed");
    const first = orig.replace("25577", "25578");
    const later = orig.replace("25577", "25579");
    let released = null;
    const gate = new Promise(r => { released = r; });
    await page.route(/\/config$/, async route => {
      if (route.request().method() === "PUT") await gate;
      await route.continue();
    });
    await page.fill(".px-ed", first);
    await page.click(".k-sbar-save");
    await page.fill(".px-ed", later); // 保存还没回来，又改了一处
    released();
    await t.until(() => t.mock.state.proxyCfg["群组代理"]["velocity.toml"] === first, "先存进去的是点保存那一刻的内容");
    await page.waitForTimeout(300);
    t.eq(await page.inputValue(".px-ed"), later, "编辑框里还是后来打的字");
    t.eq(await page.locator(".k-sbar.is-dirty").count(), 1, "后来打的字没存，保存条应还在");
    await page.click(".k-sbar-save");
    await t.until(() => t.mock.state.proxyCfg["群组代理"]["velocity.toml"] === later, "再存一次把后来打的字存进去（不该 409）");
    t.eq(await page.locator("#dialogs .k-dlg").count(), 0, "不该弹冲突框");
  },

  "换文件时新的那份还没读回来，旧编辑框不能再打字、不能保存": async t => {
    const page = await t.open(instUrl("群组代理", "settings/proxy"));
    await page.waitForSelector(".px-ed");
    const puts = [];
    page.on("request", r => { if (r.method() === "PUT") puts.push(r.postDataJSON()); });
    let released = null;
    const gate = new Promise(r => { released = r; });
    await page.route(/\/config\?path=plugins%2FViaVersion/, async route => { await gate; await route.continue(); });
    const edBox = await page.locator(".px-ed").boundingBox();
    await page.click('.px-files .st-chip[data-px="plugins/ViaVersion/config.yml"]');
    await page.waitForTimeout(200);
    // 新的那份还在读：在原来编辑框的位置点一下、打字、点保存
    await page.mouse.click(edBox.x + 40, edBox.y + 40);
    await page.keyboard.type("TYPED-WHILE-LOADING");
    await page.click(".k-sbar-save", { force: true });
    await page.waitForTimeout(400);
    t.eq(puts.filter(p => p && p.path === "plugins/ViaVersion/config.yml"), [], "新的那份读回来之前，不能把旧编辑框里的正文写到它的路径上");
    released();
    await t.until(async () => (await page.locator(".px-ed").count()) === 1 && (await page.inputValue(".px-ed")).includes("check-for-updates"), "读回来以后显示新的那份");
    t.ok(!(await page.inputValue(".px-ed")).includes("TYPED-WHILE-LOADING"), "读回来之前打的字不该出现在新的那份里");
    t.eq(t.mock.state.lastProxyCfg, null, "整个过程不该写过任何配置");
  },

  "恢复 A 还没回来就换到 B 打了字，A 恢复完不能冲掉 B 的修改": async t => {
    const page = await t.open(instUrl("群组代理", "settings/proxy"));
    await page.waitForSelector(".px-ed");
    // 先存一版，velocity.toml 才有备份可恢复
    const orig = await page.inputValue(".px-ed");
    await page.fill(".px-ed", orig.replace("25577", "25578"));
    await page.click(".k-sbar-save");
    await t.until(async () => (await page.locator('.px-undo[aria-disabled="true"]').count()) === 0, "保存后有备份可恢复");
    let released = null;
    const gate = new Promise(r => { released = r; });
    await page.route(/\/config$/, async route => {
      const req = route.request();
      if (req.method() === "PUT" && (req.postDataJSON() || {}).mode === "undo") await gate;
      await route.continue();
    });
    await page.click(".px-undo");
    await page.click('#dialogs .k-dlg .k-btn-dgr:has-text("确认恢复")');
    await t.until(async () => (await page.locator("#dialogs .k-dlg").count()) === 0, "确认框关掉");
    await page.click('.px-files .st-chip[data-px="plugins/ViaVersion/config.yml"]');
    await t.until(async () => (await page.locator(".px-ed").count()) === 1 && (await page.inputValue(".px-ed")).includes("check-for-updates"), "换到 ViaVersion 的配置");
    const mine = "check-for-updates: false\n# 这里没存的修改\n";
    await page.fill(".px-ed", mine);
    released();
    await t.until(() => t.mock.state.lastProxyCfg && t.mock.state.lastProxyCfg.mode === "undo", "velocity.toml 的恢复做完了");
    await page.waitForTimeout(500);
    t.eq(await page.locator('.px-files .st-chip[aria-selected="true"]').getAttribute("data-px"), "plugins/ViaVersion/config.yml", "页面停在后换的那份");
    t.eq(await page.inputValue(".px-ed"), mine, "后换的那份上没存的修改还在");
    t.eq(await page.locator(".k-sbar.is-dirty").count(), 1, "后换的那份照旧算没保存");
  },

  "远程换密钥保存还没回来又改了输入框，存完不能清掉新输入": async t => {
    await t.state({ local: false });
    const page = await t.open(instUrl("群组代理", "settings/proxy"));
    await page.waitForSelector('.px-files .st-chip[data-px="forwarding.secret"]');
    await page.click('.px-files .st-chip[data-px="forwarding.secret"]');
    await page.waitForSelector(".px-new");
    let released = null;
    const gate = new Promise(r => { released = r; });
    await page.route(/\/config$/, async route => {
      if (route.request().method() === "PUT") await gate;
      await route.continue();
    });
    await page.fill(".px-new", "remote-secret-A");
    await page.click(".k-sbar-save");
    await page.click('#dialogs .k-dlg .k-btn-dgr:has-text("确认保存")');
    await t.until(async () => (await page.locator("#dialogs .k-dlg").count()) === 0, "确认框关掉");
    await page.fill(".px-new", "remote-secret-B"); // 保存还没回来，又改成了 B
    released();
    await t.until(() => t.mock.state.proxyCfg["群组代理"]["forwarding.secret"] === "remote-secret-A", "先存进去的是点保存那一刻的 A");
    await page.waitForTimeout(400);
    t.eq(await page.inputValue(".px-new"), "remote-secret-B", "后来输入的 B 还在");
    t.eq(await page.locator(".k-sbar.is-dirty").count(), 1, "B 还没存，保存条应还在");
  },

  "单份配置读不出时保留上面文件栏，可切到另一份": async t => {
    t.allowErrors = true; // 超大文件接口返回 400
    const page = await t.open(instUrl("群组代理", "settings/proxy"));
    await page.waitForSelector(".px-ed");

    // 让 plugins/ViaVersion/config.yml 超过 1 MB，真走后端 400 读取失败路径
    t.mock.state.proxyCfg["群组代理"]["plugins/ViaVersion/config.yml"] = "x".repeat(1024 * 1024 + 16);
    await page.click('.px-files .st-chip[data-px="plugins/ViaVersion/config.yml"]');

    await t.until(async () => {
      const el = page.locator(".px-box .k-state-t1");
      return (await el.count()) > 0 && (await el.textContent()).includes("这份配置读不出来");
    }, "局部内容区应显示这份配置读不出来");
    t.ok((await page.locator(".px-box .k-state-t2").textContent()).includes("可以换上面另一份"), "提示可换上面另一份");
    t.eq(await page.locator(".px-files .st-chip").count(), 3, "上方文件栏应仍在且可切换");
    t.eq(await page.locator('.px-undo[aria-disabled="true"]').count(), 1, "单份读取失败时恢复上一份按钮应置灰");

    // 切回 velocity.toml 正常编辑
    await page.click('.px-files .st-chip[data-px="velocity.toml"]');
    await t.until(async () => (await page.locator(".px-ed").count()) === 1, "切回正常文件应重新显示编辑器");
    const other = t.errors.filter(e => !String(e).includes("400"));
    t.eq(other, [], "除了模拟的超大文件 400，不该有别的报错");
  },
};
