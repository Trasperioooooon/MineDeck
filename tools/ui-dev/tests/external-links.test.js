// 自己也接了点击处理的外链：激活一次只打开一次。窗口版里 core/host.js 的 handOffLinks 先接下、交给宿主（记在 window.__host），
// 链接自己的处理（openLink）看到已经接下就不再开；浏览器里没有宿主，由链接自己开一个新标签页。
// 一共三类：新建和四个导入页的 EULA 链接、任务页「提示」里的下载地址、插件和模组卡片上的外链。
// 没有自己处理的普通外链在 app-moved.test.js，嵌入模式的在 embed.test.js，资讯里的在 news-links.test.js。
"use strict";

const EULA = "https://aka.ms/MinecraftEULA";
const CF_FILE = "https://www.curseforge.com/minecraft/mc-mods/example";

const next = page => page.click("#wnav .wbtn-next");
const pickFile = async (page, name) => {
  await page.waitForSelector(".imp-dz");
  await page.setInputFiles('input[type="file"]', { name, mimeType: "application/zip", buffer: Buffer.from("PK\x03\x04x") });
  await page.waitForSelector(".imp-cov");
  await next(page);
};

// 每一处：地址、链接的选择器、应打开的网址，和从刚打开这一页走到链接露出来的步骤
const SPOTS = {
  "新建向导的 EULA 链接": {
    hash: "#/new", sel: "#nw-eula a", url: EULA,
    reach: async page => {
      await page.click('[data-core="vanilla"]');
      await page.waitForSelector(".s3-vrow.is-on");
      await next(page);
    },
  },
  "导入整合包的 EULA 链接": { hash: "#/import/modpack", sel: "#imp-eula a", url: EULA, reach: page => pickFile(page, "pack.mrpack") },
  "导入交接包的 EULA 链接": { hash: "#/import/transfer", sel: "#imp-eula a", url: EULA, reach: page => pickFile(page, "handover.mdpack") },
  "导入地图存档的 EULA 链接": {
    hash: "#/import/map", sel: "#imp-eula a", url: EULA,
    reach: async page => {
      await page.click("#imp-map-launchers");
      await page.click('.imp-svr[data-save-folder="Survival3"]');
      await page.waitForSelector(".imp-cov");
      await next(page);
      await page.click('.s3-play[data-play="vanilla"]'); // 原版没有「选择预装模组」那一步
      await page.waitForSelector('.s3-vrow[data-ver="1.19.4"].is-on');
      await next(page);
    },
  },
  "接管本地服的 EULA 链接": {
    hash: "#/import/adopt", sel: "#imp-eula a", url: EULA,
    reach: async page => {
      await page.fill("#imp-adopt-path", "D:\\MCSM\\InstanceData\\abc123");
      await page.click("#imp-adopt-scan-btn");
      await page.waitForSelector("#imp-adopt-place");
      await next(page);
    },
  },
  "任务页「提示」里的下载地址": {
    hash: "#/task/task-cf", sel: '.tk-wb[data-warn-kind="cf-unresolved"] a', url: CF_FILE,
    state: { taskList: [{
      id: "task-cf", kind: "modpack", title: "导入整合包 机械动力整合包", ended: true, result: "机械动力整合包",
      steps: [{ name: "下载整合包文件", status: "done" }], log: ["整合包导入完成"],
      warnings: [{ kind: "cf-unresolved", title: "1 个文件需要手动下载", items: [{ name: "mods/a.jar（Example Mod）", url: CF_FILE }] }],
    }] },
    reach: page => page.click('#t-tabs .k-seg-opt[data-value="warn"]'),
  },
  "插件卡片上的外链": {
    hash: "#/new", sel: '.mc-card[data-pid="essentialsx"] .mc-ext', url: "https://modrinth.com/plugin/essentialsx",
    inCard: true,
    reach: async (page, t) => {
      // 记下每一次加入和移除：只看最后的清单不够，误点两次正好加了又删
      t.cartWrites = [];
      page.on("request", r => {
        const p = new URL(r.url()).pathname;
        if (r.method() !== "POST" || !["/api/modcart", "/api/modcart/remove"].includes(p)) return;
        const d = r.postDataJSON();
        t.cartWrites.push(`${p} ${d.projectIds || d.projectId}`);
      });
      await page.waitForSelector(".s3-vrow.is-on"); // 默认选着 Paper
      await next(page);
    },
    // 点外链不能顺带点到卡片。再真加一张别的：要是误点过，请求排在它前面
    after: async (page, t) => {
      await page.click('.mc-card[data-pid="luckperms"]');
      await page.waitForSelector('.mc-crow[data-rk="mr:luckperms"]');
      t.eq(t.cartWrites, ["/api/modcart luckperms"], "点外链不该把卡片加进待装清单");
    },
  },
};

const ACTS = {
  "鼠标点": (page, sel) => page.click(sel),
  "按住 Ctrl 点": (page, sel) => page.click(sel, { modifiers: ["ControlOrMeta"] }),
  "中键点": (page, sel) => page.click(sel, { button: "middle" }),
  "按回车": async (page, sel) => { await page.focus(sel); await page.keyboard.press("Enter"); },
};

// 外站一律离线托管，不访问网络。另外记两样：传到 document 的点击有几次、脚本调了几次 window.open
const setup = async ctx => {
  await ctx.route(/^https:\/\/(aka\.ms|www\.curseforge\.com|modrinth\.com)\//, r => r.fulfill({ contentType: "text/html", body: "<title>off</title>ok" }));
  await ctx.addInitScript(() => {
    window.__clicks = 0;
    document.addEventListener("click", () => { window.__clicks++; });
    window.__opens = [];
    const open = window.open;
    window.open = (...a) => { window.__opens.push(String(a[0])); return open.apply(window, a); };
  });
};

async function openSpot(t, spot, o) {
  if (spot.state) await t.state(spot.state);
  const page = await t.open(spot.hash, { setup, ...o });
  await spot.reach(page, t);
  await page.waitForSelector(spot.sel);
  return page;
}

const toHost = page => page.evaluate(() => window.__host.filter(x => x.startsWith("hostOpenURL")));

const cases = module.exports = {};

for (const [where, spot] of Object.entries(SPOTS)) {
  cases[`窗口版：${where}，点一次、按一次回车都只交给宿主一次`] = async t => {
    const page = await openSpot(t, spot, { host: true });
    const at = page.url();
    for (const [how, act] of Object.entries(ACTS)) {
      await page.evaluate(() => { window.__host.length = 0; window.__clicks = 0; });
      await act(page, spot.sel);
      await t.until(async () => (await toHost(page)).length > 0, `${how}：应交给宿主打开`);
      t.eq(await toHost(page), [`hostOpenURL ${spot.url}`], `${how}：只交给宿主一次`);
      // 点别处就收起的浮层靠 document 上的 click，接下外链不能把它截断。中键没有 click；卡片上的外链自己拦着，不让卡片收到
      if (how !== "中键点" && !spot.inCard) t.eq(await page.evaluate(() => window.__clicks), 1, `${how}：这次点击照样传到 document`);
    }
    t.eq([page.url(), t.ctx.pages().length], [at, 1], "界面留在原处，没有另开窗口");
    if (spot.after) await spot.after(page, t);
  };

  cases[`浏览器里：${where}，点一次、按一次回车都只开一个新标签页`] = async t => {
    const page = await openSpot(t, spot);
    const at = page.url();
    const tabs = [];
    t.ctx.on("page", p => tabs.push(p));
    for (const how of ["鼠标点", "按回车"]) {
      const n = tabs.length;
      await page.evaluate(() => { window.__opens.length = 0; });
      await ACTS[how](page, spot.sel);
      await t.until(() => tabs.length > n, `${how}：应开出新标签页`);
      await tabs[n].waitForURL(spot.url);
      t.eq(await page.evaluate(() => window.__opens), [spot.url], `${how}：只开一次`);
      await tabs[n].close();
    }
    t.eq([page.url(), tabs.length], [at, 2], "界面留在原处，两次一共开了两个标签页");
    if (spot.after) await spot.after(page, t);
  };
}

cases["窗口版：开着控制台「字号和编码」的浮层时点助手回答里的外链，浮层照样收起，链接只交给宿主一次"] = async t => {
  await t.state({ ai: { preset: "claude", protocol: "anthropic", baseUrl: "https://api.anthropic.com", model: "claude-sonnet-4-5", key: "sk-ant-test-key" }, asst: { reset: true } });
  const page = await t.open(`#/inst/${encodeURIComponent("生存服 · 朋友")}/console`, { host: true });
  await page.waitForSelector("#assistant-root", { state: "attached" });
  await page.click('[data-dock="ai"]');
  await page.fill(".as-ta", "端口连不上怎么办"); // 仿真后端的回答末尾带一条 Paper 文档的链接
  await page.keyboard.press("Enter");
  const link = '.as-md a[href="https://docs.papermc.io/"]';
  await page.waitForSelector(link);
  await page.waitForSelector(".as-snd:not(.is-stop)"); // 回答写完，版面不再动

  await page.click('[aria-label="字号和编码"]');
  await page.waitForSelector(".in-cpop");
  await page.click(link);
  await t.until(async () => (await page.locator(".in-cpop").count()) === 0, "点别处，浮层应收起");
  t.eq(await toHost(page), ["hostOpenURL https://docs.papermc.io/"], "链接只交给宿主一次");
};
