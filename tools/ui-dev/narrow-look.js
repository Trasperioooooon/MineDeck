// 把新界面的各页放到手机宽度下看一遍：逐页打出 tests/narrow.js 的 audit 量到的毛病，给了 --out 就顺手截图。
//   node narrow-look.js [正则] [--size=375x812] [--theme=dark|light] [--out=<目录>] [--full] [--local] [--inst=<服务器名>] [--jobs=4]
// 正则对页的名字（见下面 PAGES）。--full 截整页（把页面撑到全高），不给只截第一屏。每页都是一份全新的仿真后端。
"use strict";
const fs = require("fs");
const path = require("path");
const { launch } = require("./browser");
const { Case } = require("./tests/helpers");
const { openNarrow, audit } = require("./tests/narrow");

const args = process.argv.slice(2);
const val = (name, d) => { const a = args.find(x => x.startsWith(`--${name}=`)); return a ? a.slice(name.length + 3) : d; };
const has = name => args.includes(`--${name}`);
const only = new RegExp(args.find(a => !a.startsWith("--")) || ".");
const [width, height] = val("size", "375x812").split("x").map(Number);
const theme = val("theme", "dark"), out = val("out", ""), INST = val("inst", "生存服 · 朋友");
const I = (sub, name = INST) => `#/inst/${encodeURIComponent(name)}/${sub}`;
const MODDED = "机械动力整合包"; // 音乐共享、AI 伙伴只有模组端的服务器有

const PAGES = {
  home: "#/", new: "#/new",
  "import-modpack": "#/import/modpack", "import-map": "#/import/map", "import-transfer": "#/import/transfer", "import-adopt": "#/import/adopt",
  "inst-console": I("console"), "inst-players": I("players"), "inst-addons": I("addons"), "inst-files": I("files"), "inst-net": I("net"),
  "inst-world": I("world/map"), "inst-backups": I("world/backups"), "inst-tasks": I("tasks"),
  "inst-common": I("settings/common"), "inst-jvm": I("settings/jvm"), "inst-raw": I("settings/raw"),
  "inst-music": I("ext/music", MODDED), "inst-gameai": I("ext/gameai"), "inst-companion": I("ext/companion", MODDED),
  "set-tunnels": "#/settings/tunnels", "set-download": "#/settings/download", "set-java": "#/settings/java", "set-storage": "#/settings/storage",
  "set-ai": "#/settings/ai", "set-remote": "#/settings/remote", "set-appearance": "#/settings/appearance", "set-about": "#/settings/about",
  // 要先摆好仿真状态才看得到的：{ hash, local, state }
  welcome: { hash: "#/", local: true, state: { onboarded: false, stage5: { tosVersion: 0 } } },
  "task-fail": { hash: "#/task/look", state: { stage3: { tasks: { look: { id: "look", title: "创建服务器 失败服（paper 1.21.4）", kind: "", steps: [{ name: "下载服务端核心", status: "error" }], ended: true, error: "下载 paper.jar 失败（超时）", errHint: "请检查网络或代理后重试", canRetry: true, log: ["❌ 下载 paper.jar 失败（超时）"] } } } } },
  "task-export": { hash: "#/task/look", state: { stage3: { tasks: { look: { id: "look", title: "导出交接包 生存服 · 朋友", kind: "transfer-out", inst: "生存服 · 朋友", steps: [{ name: "打包交接包", status: "done" }], ended: true, result: "D:\\MineDeck\\exports\\生存服 · 朋友-20261221-153012.mdpack", log: ["交接包已生成"] } } } } },
  toolbox: "#/toolbox", "toolbox-skin": "#/toolbox/skin", "toolbox-mrpack": "#/toolbox/mrpack", "toolbox-serverpack": "#/toolbox/serverpack",
  news: "#/news", "news-failed": { hash: "#/news", state: { news: { cached: false, fail: "offline" } } },
};

const JOBS = Math.max(1, Number(val("jobs", "4")) || 4); // 几页同时看

async function look(browser, name, what) {
  const { hash, local = has("local"), state = {} } = typeof what === "string" ? { hash: what } : what;
  const lines = [];
  let count = 0;
  const t = new Case(browser);
  try {
    const page = await openNarrow(t, hash, { theme, viewport: { width, height }, local, state });
    await page.waitForTimeout(900);
    const bad = await audit(page);
    count = bad.length;
    lines.push(`${name}：${count ? count + " 处" : "没有毛病"}`);
    for (const x of bad) lines.push(`  ${x.kind}  ${x.what}  ${x.detail}`);
    for (const e of t.errors) lines.push("  页面报错  " + e.split("\n")[0]);
    count += t.errors.length;
    if (out) {
      if (has("full")) {
        const h = await page.evaluate(() => { const p = document.querySelector("#pages > .pg:not([inert])"); return Math.min(6000, p.scrollHeight + 60); });
        if (h > height) { await page.setViewportSize({ width, height: h }); await page.waitForTimeout(250); }
      }
      await page.screenshot({ path: path.join(out, `${name}-${theme}.png`) });
    }
  } catch (e) {
    count++;
    lines.push(`${name}：打不开  ${e.message.split("\n")[0]}`);
  } finally {
    await t.close();
  }
  return { text: lines.join("\n"), count };
}

(async () => {
  if (out) fs.mkdirSync(out, { recursive: true });
  const todo = Object.entries(PAGES).filter(([name]) => only.test(name));
  const done = new Array(todo.length);
  const browser = await launch();
  let next = 0;
  try {
    await Promise.all(Array.from({ length: Math.min(JOBS, todo.length) }, async () => {
      while (next < todo.length) { const i = next++; done[i] = await look(browser, ...todo[i]); }
    }));
  } finally {
    await browser.close();
  }
  for (const d of done) console.log(d.text);
  const total = done.reduce((a, d) => a + d.count, 0);
  console.log(`\n一共 ${total} 处（${width}×${height}）`);
  process.exitCode = total ? 1 : 0;
})().catch(e => { console.error(e); process.exitCode = 1; });
