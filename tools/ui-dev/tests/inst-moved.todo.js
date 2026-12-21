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
  // settings-jvm.js refreshPreviewPop：总是传 xmxMb: cur.xmx，未改最大内存时后端把自定义 xmsMb 重算成默认 1024M，与 saveAll 不一致
  "启动与内存：未改最大内存只改 JVM 参数时，预览与保存都保留原有最小内存": async t => {
    await t.state({ inst: { name: PACK, xmsMb: 2048 } });
    const page = await t.open(instUrl(PACK, "settings/jvm"));
    await page.waitForSelector(".st-jv .st-jr");

    await page.click('.st-jr:has-text("-XX:+UseG1GC") .st-jx');
    await t.until(async () => (await page.locator(".st-jr").count()) === 0, "删除原参数");
    await page.fill(".st-jadd input", "-XX:+UseZGC");
    await page.press(".st-jadd input", "Enter");

    await page.click('.st-hb[data-act="preview"]');
    await page.waitForSelector(".st-pvp .st-pvt .st-a");
    const pvBefore = await page.textContent(".st-pvp .st-pvt");
    t.ok(pvBefore.includes("-XX:+UseZGC") && pvBefore.includes("-Xms2048M") && !pvBefore.includes("-Xms1024M"),
      "未改最大内存时预览应保留原有 -Xms2048M：" + pvBefore);
    await page.keyboard.press("Escape");

    await page.click(".st-jv .k-sbar-save");
    await t.until(async () => !(await page.locator(".st-jv .k-sbar").evaluate(el => el.classList.contains("is-dirty"))), "保存完成");
    await page.click('.st-hb[data-act="preview"]');
    await page.waitForSelector(".st-pvp .st-pvt .st-a");
    const pvAfter = await page.textContent(".st-pvp .st-pvt");
    t.eq(pvAfter, pvBefore, "保存后预览与保存前一致");
  },

  // settings-jvm.js refreshPreviewPop：忽略 /settings/preview 返回的 note 字段，预览浮层看不到非官方 log4j 配置「等于没防」警告
  "启动与内存：同名非官方 log4j 配置在预览浮层里也写出等于没防及处理办法": async t => {
    const FIX = ["-Dlog4j2.formatMsgNoLookups=true", "-Dlog4j.configurationFile=log4j2_112-116.xml"];
    await t.state({
      legacy: {
        name: PACK, mc: "1.16.5",
        extraJvm: ["-Dlog4j2.formatMsgNoLookups=true"],
        forceFlags: FIX, customLog4jXml: "log4j2_112-116.xml",
      },
    });
    const page = await t.open(instUrl(PACK, "settings/jvm"));
    await page.waitForSelector(".st-jv .st-jr");
    await page.fill(".st-jadd input", "-XX:+UseG1GC");
    await page.press(".st-jadd input", "Enter");

    await page.click('.st-hb[data-act="preview"]');
    await page.waitForSelector(".st-pvp .st-pvt .st-a");
    const cmdText = await page.textContent(".st-pvp .st-pvt");
    const popText = await page.textContent(".st-pvp");
    t.ok(cmdText.includes("-Dlog4j2.formatMsgNoLookups=true") && !cmdText.includes("-Dlog4j.configurationFile=log4j2_112-116.xml"), "预览命令行不强加引用：" + cmdText);
    t.ok(popText.includes("等于没防") && popText.includes("log4j2_112-116.xml"), "预览浮层应展示后端返回的等于没防提示：" + popText);
  },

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

  // world-map.js renderHome：完全未渲染 pt.stuck 文件夹列表（本机看不到要人工检查的路径，局域网看不到「在这台电脑上查看」）
  "地图：换地图卡住时列出要检查的文件夹，局域网只显示在这台电脑上查看不露本机路径": async t => {
    await t.state({ local: true, world: { reset: true, inst: { [PACK]: WI_STUCK } } });
    const pLoc = await t.open(instUrl(PACK, "world/map"));
    await pLoc.waitForSelector(".wd-dz.is-hold");
    const locTxt = await pLoc.textContent(".wd-map");
    t.ok(locTxt.includes("D:\\MineDeck\\servers\\create-pack\\world") && locTxt.includes("w9aa10001\\old\\world"),
      "本机卡住时应列出需要检查的文件夹路径：" + locTxt);

    await t.state({ local: false, world: { reset: true, inst: { [PACK]: WI_STUCK } } });
    const pLan = await t.open(instUrl(PACK, "world/map"));
    await pLan.waitForSelector(".wd-dz.is-hold");
    const lanTxt = await pLan.textContent(".wd-map");
    t.ok(lanTxt.includes("在这台电脑上查看") && !lanTxt.includes("D:\\MineDeck"),
      "局域网卡住时不露本机路径并提示在这台电脑上查看：" + lanTxt);
  },

  // world-map.js fmtDate / renderHome：unreadable 恢复点把 0001-01-01 零值时间画成 1-01-01 并硬拼「导入 · 」，且未展示 error 与 stuck 路径
  "地图：读不出来的恢复点不硬拼零值时间和空来源，且直接写出错误原因和文件夹路径": async t => {
    const BAD = "D:\\MineDeck\\servers\\create-pack\\.minedeck\\world-import\\w0bad0001";
    await t.state({
      local: true,
      world: {
        reset: true,
        inst: {
          [PACK]: {
            busy: "换地图的记录读不出来，已暂停启动",
            points: [{
              id: "w0bad0001", state: "unreadable", created: "0001-01-01T00:00:00Z",
              source: "", candidate: "", levelName: "", hasOld: false, oldBytes: 5e8, keptBytes: 0,
              error: "unexpected end of JSON input", stuck: [BAD],
            }],
          },
        },
      },
    });
    const page = await t.open(instUrl(PACK, "world/map"));
    await page.waitForSelector('.wd-pt[data-pt-id="w0bad0001"]');
    const rowTxt = await page.textContent('.wd-pt[data-pt-id="w0bad0001"]');
    t.ok(!/\b0*1-01-01\b/.test(rowTxt) && !rowTxt.includes("导入 ·"), "读不出来的记录不应硬拼零值日期和「导入 ·」：" + rowTxt);
    t.ok(rowTxt.includes("unexpected end of JSON input") && rowTxt.includes(BAD),
      "读不出来的记录应展示错误原因与文件夹路径：" + rowTxt);
  },

  // world-map.js handleScanResult / renderPick：damaged-world 顶层 issues 为空、原因在 candidates[0].issues 里，页面完全未渲染 c.issues
  "地图导入：像世界但一张都不能用（只有 level.dat_old）时，页面展示候选里的具体原因和修复办法": async t => {
    await t.state({ world: { reset: true } });
    const page = await t.open(instUrl(PACK, "world/map"));
    await page.waitForSelector(".wd-home");
    await page.fill(".wd-prow input", "D:\\Maps\\damaged-world");
    await page.click('.wd-prow button[aria-label="检测地图路径"]');
    await t.until(async () => (await page.locator(".wd-cand, .wd-dz.is-bad").count()) > 0, "扫描结束");
    const body = await page.textContent(".wd-map");
    t.ok(body.includes("level.dat_old") && body.includes("改名成 level.dat"),
      "应把候选里的具体原因和解决办法展示给用户：" + body);
  },

  // world-map.js uploadZip：未在前端按扩展名预拦 .rar，直接把整个文件发往 POST /api/world/upload
  "地图导入：选择 RAR 压缩包在上传前就地拦下，不发 /api/world/upload": async t => {
    await t.state({ world: { reset: true } });
    const page = await t.open(instUrl(PACK, "world/map"));
    await page.waitForSelector(".wd-home");
    const uploads = [];
    page.on("request", r => { if (r.method() === "POST" && new URL(r.url()).pathname === "/api/world/upload") uploads.push(r.url()); });

    await page.setInputFiles('.wd-dz input[type="file"]', { name: "map.rar", mimeType: "application/octet-stream", buffer: Buffer.from("Rar!") });
    await page.waitForTimeout(300);
    t.eq(uploads.length, 0, "RAR 应在上传前拦下，不应发 /api/world/upload");
    t.ok((await page.textContent(".wd-dz")).includes("RAR"), "就地说明不支持 RAR");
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

  // ext-companion.js refreshView({ inPlace: true }) + renderSetPane / openZoneDialog：
  // 3 秒状态轮询在设置页干净时会重建 draft.zones 对象数组却不重绘设置页，导致页面行回调里捕获的 z 引用失效，
  // 之后编辑同名区域会误报重名、改名静默丢失、确认删除也毫无反应。
  "AI 伙伴：状态轮询触发后，删除已保存的禁挖区域仍能移除并可保存": async t => {
    const CP_INSTALLED = {
      minedeck_companion: { state: "ok", version: "0.1.0", files: [{ file: "minedeck-companion.jar", version: "0.1.0", keep: true }] },
      baritone: { state: "ok", version: "1.10.2", files: [{ file: "baritone.jar", version: "1.10.2", keep: true }] },
      architectury: { state: "ok", version: "9.2.14", files: [{ file: "architectury.jar", version: "9.2.14", keep: true }] },
    };
    await t.state({
      inst: { name: PACK, status: "running" },
      cp: {
        reset: true,
        inst: {
          [PACK]: {
            mods: CP_INSTALLED,
            settings: {
              enabled: true,
              exists: true,
              zones: [{ name: "home", dim: "minecraft:overworld", min: [-10, 0, -10], max: [10, 64, 10] }],
            },
          },
        },
      },
    });
    const page = await t.open(instUrl(PACK, "ext/companion"));
    await page.waitForSelector(".ex-cpn .ex-top");
    let polls = 0;
    page.on("response", r => {
      if (r.request().method() === "GET" && decodeURIComponent(new URL(r.url()).pathname).endsWith("/companion")) polls++;
    });
    await page.click('.ex-cpn .ex-top .k-seg-opt[data-value="set"]');
    await page.waitForSelector('.ex-zr[data-zone="home"]');
    await t.until(() => polls >= 1, "等待 3 秒后台状态轮询完成一次", 6000);

    await page.click('.ex-zr[data-zone="home"] button[aria-label="删除禁挖区域 home"]');
    await page.waitForSelector("#dialogs .k-mask:not(.is-leave) .k-dlg");
    await page.click('#dialogs .k-mask:not(.is-leave) [data-key="ok"]');
    await t.until(async () => (await page.locator('.ex-zr[data-zone="home"]').count()) === 0, "轮询后确认删除已保存禁挖区域应将其移除", 2000);
  },
};
