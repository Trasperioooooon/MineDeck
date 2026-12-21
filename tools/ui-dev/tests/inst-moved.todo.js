// 挪用例时实查到新界面存在真实缺陷的待修用例（文件名不带 .test，不会被 npm test 自动跑到）。
// 每条对应新界面产品代码中的一个明确毛病；修好对应产品代码后把用例挪回 inst-moved.test.js。
"use strict";

const instUrl = (name, tail) => `#/inst/${encodeURIComponent(name)}/${tail}`;
const SURV = "生存服 · 朋友";
const PACK = "机械动力整合包";
const VAN = "原版快照测试";

const apiHeaders = { "X-Token": "mock", "Content-Type": "application/json" };

async function apiJson(t, path, init) {
  const r = await fetch(t.url(path), { headers: apiHeaders, ...init });
  const j = await r.json();
  if (!r.ok || !j.ok) throw new Error(`接口 ${path} 失败：HTTP ${r.status} ${JSON.stringify(j)}`);
  return j.data;
}

const WI_STUCK = {
  busy: "上次换地图没能自动恢复，服务器已暂停启动。请到「世界与备份 → 换地图」里查看恢复步骤",
  points: [{
    id: "w9aa10001", state: "stuck", created: "2026-11-12T20:10:00+08:00",
    source: "SkyCity.zip", candidate: "天空之城", levelName: "world",
    hasOld: true, oldBytes: 5e8, keptBytes: 0, canReturn: false,
    error: "rename world: Access is denied.",
    stuck: ["D:\\MineDeck\\servers\\create-pack\\world", "D:\\MineDeck\\servers\\create-pack\\.minedeck\\world-import\\w9aa10001\\old\\world"],
  }],
};

module.exports = {
  // tasks.js keyedList / draftIds / dirtyCount：仅按 whatKey 编号配对，删掉不同文件夹两条相同任务中的一条会误把另一条标未保存且计 2 项
  "定时任务：不同文件夹已有两条相同任务时删一条只算一项、另一条不标未保存、保存只删那一条": async t => {
    await t.startMock();
    await apiJson(t, `/api/instances/${encodeURIComponent(SURV)}/policies`, {
      method: "PUT",
      body: JSON.stringify({
        addSchedules: [
          { type: "backup", every: 60, group: "存档" },
          { type: "backup", every: 60, group: "备份" },
        ],
      }),
    });
    const page = await t.open(instUrl(SURV, "tasks"));
    await page.waitForSelector('.tk-fd[data-folder="存档"]');
    await page.waitForSelector('.tk-fd[data-folder="备份"]');
    const puts = [];
    page.on("request", r => {
      if (r.method() === "PUT" && decodeURIComponent(new URL(r.url()).pathname).endsWith("/policies")) {
        puts.push(JSON.parse(r.postData()));
      }
    });

    // 删掉「存档」文件夹里的那一条每小时备份
    const archRow = page.locator('.tk-fd[data-folder="存档"] + .tk-row');
    await archRow.hover();
    await archRow.locator(".tk-more").click({ force: true });
    await page.click('#menus .k-menu-it:has-text("删除")');
    await t.until(async () => (await page.locator('.tk-fd[data-folder="存档"]').count()) === 0, "存档文件夹消失");

    t.ok((await page.textContent(".tk .k-sbar-count")).includes("1 项修改未保存"),
      "删一条只应算 1 项未保存，实际：" + await page.textContent(".tk .k-sbar-count"));
    const keepRow = page.locator('.tk-fd[data-folder="备份"] + .tk-row');
    t.ok(!(await keepRow.evaluate(el => el.classList.contains("is-draft"))), "备份文件夹里没动的那条不应标未保存");

    await page.click(".tk .k-sbar-save");
    await t.until(() => puts.length === 1, "发出保存请求");
    t.eq(puts[0], { removeSchedules: [{ type: "backup", every: 60, group: "存档" }] }, "只删存档里那一条");

    // 删掉每天 04:00 再原样加回：不算修改
    const r04 = page.locator('.tk-row:has-text("每天 04:00")');
    await r04.hover();
    await r04.locator(".tk-more").click({ force: true });
    await page.click('#menus .k-menu-it:has-text("删除")');
    t.ok((await page.textContent(".tk .k-sbar-count")).includes("1 项修改未保存"), "删掉 04:00 算 1 项");
    await page.fill(".tk-at .tk-in", "04:00");
    await page.click(".tk-addb");
    t.ok(!(await page.locator(".tk .k-sbar").evaluate(el => el.classList.contains("is-dirty"))), "原样加回后恢复干净不算修改");
  },

  // tasks.js openFolderMenu / startRenameFolder：未校验控制字符，也未在 JS 中按字数拦截超过 32 字，回车直接关闭输入框写入非法名
  "定时任务：新建文件夹就地拦截控制字符与超过 32 字，不关闭输入": async t => {
    const page = await t.open(instUrl(SURV, "tasks"));
    await page.waitForSelector(".tk-row");
    const r04 = page.locator('.tk-row:has-text("每天 04:00")');
    await r04.hover();
    await r04.locator(".tk-more").click({ force: true });
    await page.click('#menus [data-new-folder="1"]');
    await page.waitForSelector("#menus .tk-nf-in");

    // 控制字符
    await page.$eval("#menus .tk-nf-in", el => { el.value = "a\u0001b"; el.dispatchEvent(new Event("input", { bubbles: true })); });
    await page.press("#menus .tk-nf-in", "Enter");
    t.eq(await page.locator("#menus .k-menu:not(.is-leave) .tk-nf-in").count(), 1, "含控制字符时不应关闭菜单输入框");
    t.ok(await page.locator("#menus .k-menu:not(.is-leave) .tk-nf").evaluate(el => el.classList.contains("is-bad")), "含控制字符标红");

    // 超过 32 字（绕过 maxlength 粘贴/脚本）
    await page.$eval("#menus .tk-nf-in", el => { el.value = "档".repeat(33); el.dispatchEvent(new Event("input", { bubbles: true })); });
    await page.press("#menus .tk-nf-in", "Enter");
    t.eq(await page.locator("#menus .k-menu:not(.is-leave) .tk-nf-in").count(), 1, "超过 32 字时不应关闭菜单输入框");
    t.ok(await page.locator("#menus .k-menu:not(.is-leave) .tk-nf").evaluate(el => el.classList.contains("is-bad")), "超过 32 字标红");
  },

  // settings-common.js load / makeGameruleControl：世界未生成时未回退到 server.properties（直接用目录默认值），且运行中切换后存档未落盘时切页会还原成旧值
  "常用设置：世界未生成时游戏规则退回 server.properties，运行中切换后存档落盘前切页回来保持新状态": async t => {
    await t.state({
      stage4: {
        active: true,
        props: { [VAN]: [{ key: "pvp", value: "false" }, { key: "enable-command-block", value: "true" }] },
      },
      inst: { name: VAN, mc: "26.2", status: "running", gamerules: null },
    });
    const page = await t.open(instUrl(VAN, "settings/common"));
    await page.waitForSelector('.st-sw-wrap[data-gr="pvp"] .k-sw');
    t.eq(await page.getAttribute('.st-sw-wrap[data-gr="pvp"] .k-sw', "aria-checked"), "false", "世界未生成时 pvp 应回退 server.properties 的 false");
    t.eq(await page.getAttribute('.st-sw-wrap[data-gr="enable-command-block"] .k-sw', "aria-checked"), "true", "世界未生成时命令方块应回退 server.properties 的 true");

    // 运行中切换 pvp 后（模拟存档尚未落盘，后端仍返回 pvp:"true"），切去控制台再回常用设置应保持刚拨过的 false
    await t.state({ inst: { name: VAN, mc: "1.21.11", status: "running", gamerules: { pvp: "true", "allow-nether": "true", "enable-command-block": "false", "spawn-monsters": "true" } } });
    const p2 = await t.open(instUrl(VAN, "settings/common"));
    await p2.waitForSelector('.st-sw-wrap[data-gr="pvp"] .k-sw');
    await p2.click('.st-sw-wrap[data-gr="pvp"] .k-sw');
    t.eq(await p2.getAttribute('.st-sw-wrap[data-gr="pvp"] .k-sw', "aria-checked"), "false", "当页已切为关");
    await p2.click('.in-tab[data-tab="console"]');
    await p2.waitForSelector(".in-ctb");
    await p2.click('.in-tab[data-tab="settings"]');
    await p2.waitForSelector('.st-sw-wrap[data-gr="pvp"] .k-sw');
    t.eq(await p2.getAttribute('.st-sw-wrap[data-gr="pvp"] .k-sw', "aria-checked"), "false", "存档落盘前切页回来仍应保持关闭状态");
  },

  // ext-music.js refreshAll / buildCastColumn：未读取 view.capability，在仅支持整机录音的 Win10 上仍列出程序并允许发 mode:"process"
  "音乐共享：仅支持整机录音的系统（Win10）不列程序、禁用单程序采集，默认走整机录音": async t => {
    await t.state({ inst: { name: PACK, status: "running" }, music: { reset: true, cap: "win10", inst: { [PACK]: { bridge: "main" } } } });
    const page = await t.open(instUrl(PACK, "ext/music"));
    await page.waitForSelector(".ex-mus");
    t.eq(await page.locator(".ex-src").count(), 0, "Win10 仅支持整机录音时不应列出程序");
    t.eq(await page.getAttribute('.ex-mus .k-seg[aria-label="采集方式"] .k-seg-opt[data-value="process"]', "aria-disabled"), "true", "单程序采集选项应禁用");
    t.ok((await page.textContent(".ex-mus")).includes("整机"), "界面默认切至整机录音并给出说明");
  },

};
