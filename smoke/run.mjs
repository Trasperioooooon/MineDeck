// 真窗口冒烟：v3.5.2 走全套，v3.5.1 只跑一遍按键当对照（它没关浏览器功能键，应当有反应；没反应说明按键没送到，结论作废）。
import { spawn, spawnSync } from "node:child_process";
import fs from "node:fs";
import path from "node:path";
import readline from "node:readline";
import { createRequire } from "node:module";

const { chromium } = createRequire(path.resolve("tools/ui-dev/package.json"))("playwright");
const ROOT = "C:\\md", OUT = path.join(ROOT, "out");
fs.mkdirSync(OUT, { recursive: true });
const sleep = ms => new Promise(r => setTimeout(r, ms));
const rows = [];
const note = (st, name, detail = "") => { rows.push({ st, name, detail }); console.log(`${st}  ${name}${detail ? "  | " + detail : ""}`); };
const check = (name, ok, detail) => note(ok ? "PASS" : "FAIL", name, detail);

// ---- 系统按键助手 ----
const helper = spawn("pwsh", ["-NoProfile", "-File", "smoke/win.ps1"], { stdio: ["pipe", "pipe", "inherit"] });
const waiting = [];
readline.createInterface({ input: helper.stdout }).on("line", l => { const w = waiting.shift(); if (w) w(JSON.parse(l)); });
const next = () => new Promise(r => waiting.push(r));
await next();
async function win(op, a = {}) {
  helper.stdin.write(JSON.stringify({ op, ...a }) + "\n");
  const r = await next();
  if (!r.ok) throw new Error(`${op}: ${r.e}`);
  return r.r;
}
const windows = async () => (await win("windows")).map(s => {
  const [h, pid, cls, title, l, t, r, b, cx, cy, min, max, fg] = s.split("|");
  return { h: +h, pid: +pid, cls, title, l: +l, t: +t, r: +r, b: +b, cx: +cx, cy: +cy, min: min === "1", max: max === "1", fg: fg === "1" };
});
let shotNo = 0;
const shot = async name => { const f = `${String(++shotNo).padStart(2, "0")}-${name}.png`; await win("shot", { file: path.join(OUT, f) }); return f; };
const limit = (p, ms, what) => Promise.race([p, sleep(ms).then(() => { throw new Error(`${what} 超过 ${ms} ms`); })]);

// ---- 起一份 ----
async function launch(tag, exe, port, cdp) {
  const dir = path.join(ROOT, tag);
  fs.mkdirSync(path.join(dir, "p", "Local"), { recursive: true });
  fs.mkdirSync(path.join(dir, "p", "Roaming"), { recursive: true });
  fs.copyFileSync(exe, path.join(dir, "MineDeck.exe"));
  // 这台机器上程序以管理员身份运行，WebView2 可能不认环境变量里的附加参数，改走策略注册表（只在这台一次性机器上设）
  for (const name of ["MineDeck.exe", "*"]) spawnSync("reg", ["add", "HKLM\\SOFTWARE\\Policies\\Microsoft\\Edge\\WebView2\\AdditionalBrowserArguments", "/v", name, "/t", "REG_SZ", "/d", `--remote-debugging-port=${cdp}`, "/f"], { stdio: "ignore" });
  const logFile = path.join(dir, "run.log"), fd = fs.openSync(logFile, "w");
  const p = spawn(path.join(dir, "MineDeck.exe"), ["-port", String(port)], {
    cwd: dir, stdio: ["ignore", fd, fd],
    env: { ...process.env, LOCALAPPDATA: path.join(dir, "p", "Local"), APPDATA: path.join(dir, "p", "Roaming"), WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS: `--remote-debugging-port=${cdp}` },
  });
  let exited = null; p.on("exit", c => { exited = c; });
  let token = "";
  for (let i = 0; i < 100 && !token; i++) { await sleep(200); token = (/token=([0-9A-Za-z_-]+)/.exec(fs.readFileSync(logFile, "utf8")) || [])[1] || ""; }
  if (!token) throw new Error(`${tag} 没有报出启动行：${fs.readFileSync(logFile, "utf8").slice(-800)}`);
  let browser = null, why = "";
  for (let i = 0; i < 40 && !browser; i++) { try { browser = await chromium.connectOverCDP(`http://127.0.0.1:${cdp}`, { timeout: 15000 }); } catch (e) { why = String(e.message).split("\n")[0]; await sleep(500); } }
  if (!browser) {
    const ps = spawnSync("pwsh", ["-NoProfile", "-Command", "Get-CimInstance Win32_Process -Filter \"Name='msedgewebview2.exe'\" | Select-Object -First 1 -ExpandProperty CommandLine"], { encoding: "utf8" });
    console.log("WebView2 的命令行：", (ps.stdout || ps.stderr || "").slice(0, 1500));
    console.log("程序日志：", fs.readFileSync(logFile, "utf8").replace(/token=\S+/g, "token=…").slice(-1500));
    throw new Error(`${tag} 连不上调试端口：${why}`);
  }
  let page = null;
  for (let i = 0; i < 50 && !page; i++) { page = browser.contexts()[0].pages().find(x => x.url().includes(`:${port}`)); if (!page) await sleep(200); }
  const errors = [];
  page.on("pageerror", e => errors.push("pageerror " + e.message));
  page.on("console", m => { if (m.type() === "error") errors.push("console " + m.text()); });
  page.setDefaultTimeout(12000);
  await page.waitForLoadState("load");
  const api = async (method, url, body) => {
    const r = await fetch(`http://127.0.0.1:${port}${url}`, { method, headers: { "X-Token": token, "Content-Type": "application/json" }, body: body ? JSON.stringify(body) : undefined });
    const j = await r.json();
    if (!j.ok) throw new Error(`${method} ${url}: ${JSON.stringify(j).slice(0, 300)}`);
    return j.data;
  };
  const main = async () => (await windows()).find(w => w.pid === p.pid && w.title.startsWith("MineDeck"));
  const app = { tag, dir, p, page, browser, api, main, errors, logFile, gone: () => exited };
  for (let i = 0; i < 50 && !(await main()); i++) await sleep(200);
  return app;
}
const front = async app => { const w = await app.main(); if (!await win("front", { h: w.h })) console.log("  没能把窗口提到前面"); await sleep(200); return app.main(); };
const hasFocus = app => limit(app.page.evaluate(() => document.hasFocus()), 3000, "hasFocus").catch(() => null);
// 在这一页上做个记号；记号没了就是重新加载过。页面没有回应时报「没有回应」，不和重新加载混在一起
const mark = app => limit(app.page.evaluate(() => { window.__mark = 1; }), 5000, "做记号");
const reloaded = app => limit(app.page.evaluate(() => window.__mark !== 1), 5000, "看记号").catch(() => "没有回应");
// 页面里一个元素的中心，换算成屏幕上的像素
async function at(app, sel) {
  const w = await app.main();
  const r = await app.page.evaluate(s => { const e = typeof s === "string" ? document.querySelector(s) : null; if (!e) return null; const b = e.getBoundingClientRect(); return { x: b.left + b.width / 2, y: b.top + b.height / 2, w: b.width, h: b.height, d: devicePixelRatio }; }, sel);
  if (!r) throw new Error("找不到 " + sel);
  return { x: Math.round(w.cx + r.x * r.d), y: Math.round(w.cy + r.y * r.d), r };
}

// ---- 应当没有反应的键 ----
const DEAD = [
  ["Ctrl+F", 0x46, "c"], ["F3", 0x72, ""], ["Ctrl+G", 0x47, "c"], ["Ctrl+P", 0x50, "c"], ["Ctrl+S", 0x53, "c"], ["Ctrl+O", 0x4F, "c"],
  ["Ctrl+U", 0x55, "c"], ["Ctrl+J", 0x4A, "c"], ["F7", 0x76, ""], ["F12", 0x7B, ""], ["Ctrl+Shift+I", 0x49, "cs"], ["Alt+Left", 0x25, "a"], ["Alt+Right", 0x27, "a"],
];
async function deadKeys(app) {
  const { page } = app;
  await page.evaluate(() => { location.hash = "#/settings/about"; });
  await sleep(1800);
  await page.evaluate(() => { window.__prints = 0; addEventListener("beforeprint", () => { window.__prints++; }); });
  const reacted = {};
  for (const [name, vk, mod] of DEAD) {
    let w = await front(app);
    const area = { l: w.l, t: w.t, w: w.r - w.l, h: w.b - w.t };
    await sleep(150);
    const h0 = await win("hash", area), h1 = (await sleep(250), await win("hash", area));
    const before = await windows(), url0 = page.url(); await mark(app);
    await win("key", { vk, ctrl: mod.includes("c"), shift: mod.includes("s"), alt: mod.includes("a") });
    await sleep(900);
    const after = await windows(), why = [];
    const fresh = after.filter(a => !before.some(b => b.h === a.h));
    if (fresh.length) why.push("新窗口 " + fresh.map(f => `${f.cls}「${f.title}」`).join("、"));
    const prints = await limit(page.evaluate(() => window.__prints), 2500, "prints").catch(() => "页面卡住");
    if (prints) why.push(`打印 ${prints}`);
    const o1 = await reloaded(app); if (o1) why.push(o1 === true ? "重新加载" : "页面" + o1);
    if (page.url() !== url0) why.push(`地址变成 ${page.url().split("#")[1] || page.url()}`);
    if (h0 === h1 && await win("hash", area) !== h1) why.push("画面变了");
    if (h0 !== h1) why.push("（按之前画面就在动，没比画面）");
    if (why.length) { reacted[name] = why.join("；"); await shot(`${app.tag}-${name.replace(/\+/g, "_")}`); }
    for (const f of fresh) await win("close", { h: f.h });
    for (let i = 0; i < 2; i++) { await win("key", { vk: 0x1B }); await sleep(120); }
    await sleep(250);
    if (!page.url().includes("/settings/about")) { await limit(page.evaluate(() => { location.hash = "#/settings/about"; }), 3000, "back").catch(() => {}); await sleep(900); }
  }
  return reacted;
}

// ---- 雪在不在动 ----
const sample = app => limit(app.page.evaluate(() => [...document.querySelectorAll(".fx-snow canvas")].map(c => {
  if (!c.width || !c.height) return "0";
  const t = document.createElement("canvas"); t.width = c.width; t.height = c.height;
  const x = t.getContext("2d", { willReadFrequently: true }); x.drawImage(c, 0, 0);
  const d = x.getImageData(0, 0, t.width, t.height).data; let n = 0, k = 0;
  for (let i = 3; i < d.length; i += 4) if (d[i]) { n++; k = (k * 31 + d[i] + i) | 0; }
  return n + ":" + k;
}).join(" ")), 8000, "sample");
async function moving(app, ms = 5000) { const a = await sample(app), t = Date.now(); if (!/[1-9]\d*:/.test(a)) console.log("画面是空的：" + a); while (Date.now() - t < ms) { await sleep(300); if (await sample(app) !== a) return true; } return false; }

async function step(name, fn) { if (!only.includes(name)) return; const t0 = Date.now(); try { await limit(fn(), name.startsWith("真建") ? 280000 : 120000, name); } catch (e) { note("FAIL", name, "脚本出错：" + e.message); await shot("error-" + name.replace(/[^\w\u4e00-\u9fa5]/g, "")).catch(() => {}); } console.log(`-- ${name} ${((Date.now() - t0) / 1000).toFixed(1)}s`); }

const PART = process.argv[2] || "window";
setTimeout(() => { console.log("FAIL  整份超过 5 分钟，停下"); process.exit(2); }, 300000).unref();
const only = { window: ["启动", "首次引导时刷新", "首页飘雪", "首页刷新", "飘雪开关", "编辑键", "页面报错和退出"], keys: ["启动", "浏览器功能键"], focus: ["启动", "断开以后看焦点"], server: ["启动", "真建一台并启动、停止", "页面报错和退出"], old: ["对照 v3.5.1"] }[PART];
let a = null;
await step("启动", async () => {
  try { const { execSync } = await import("node:child_process"); execSync("pwsh -NoProfile -Command \"Set-DisplayResolution -Width 1600 -Height 900 -Force\"", { stdio: "ignore" }); } catch { /* 换不了就用原来的 */ }
  await sleep(1500);
  console.log("屏幕", (await win("screen")).join("×"));
  a = await launch("v352", path.join(ROOT, "new.exe"), 27481, 9341);
  const info = await a.api("GET", "/api/app");
  check("程序报 3.5.2，窗口打开", info.version === "3.5.2" && !!(await a.main()), `version=${info.version}`);
  console.log("WebView2", await a.page.evaluate(() => navigator.userAgent), "DPR", await a.page.evaluate(() => devicePixelRatio), "时区", await a.page.evaluate(() => Intl.DateTimeFormat().resolvedOptions().timeZone));
  await sleep(1500); await shot("welcome");
});
if (!a && PART !== "old") process.exit(1);
if (PART === "keys" || PART === "server") { await a.api("PUT", "/api/config", { onboarded: true, tosAccepted: true }); await a.page.reload(); await sleep(2500); }

await step("首次引导时刷新", async () => {
  for (const [n, vk, ctrl] of [["F5", 0x74, false], ["Ctrl+R", 0x52, true]]) {
    await front(a);
    await mark(a); let navs = 0; const f = fr => { if (fr === a.page.mainFrame()) navs++; }; a.page.on("framenavigated", f);
    await win("key", { vk, ctrl }); await sleep(1800); a.page.off("framenavigated", f);
    check(`首次引导时按 ${n} 刷新一次`, await reloaded(a) === true && navs === 1, `导航 ${navs} 次`);
  }
});

await step("首页飘雪", async () => {
  await a.api("PUT", "/api/config", { onboarded: true, tosAccepted: true });
  await a.page.reload(); await a.page.waitForSelector(".tb-snow", { timeout: 15000 });
  check("宿主给的日子", await a.page.evaluate(() => window.__MD_SEASON) === "snow", await a.page.evaluate(() => window.__MD_SEASON));
  await a.page.waitForSelector(".fx-snow canvas", { timeout: 10000 });
  await front(a); await sleep(2500);
  check("首页在下雪", await moving(a), `焦点 ${await hasFocus(a)}`);
  await shot("home-snow");
});

await step("首页刷新", async () => {
  for (const [n, vk, ctrl] of [["F5", 0x74, false], ["Ctrl+R", 0x52, true]]) {
    await front(a);
    await mark(a); let navs = 0; const f = fr => { if (fr === a.page.mainFrame()) navs++; }; a.page.on("framenavigated", f);
    await win("key", { vk, ctrl }); await sleep(2200); a.page.off("framenavigated", f);
    check(`首页按 ${n} 刷新一次`, await reloaded(a) === true && navs === 1, `导航 ${navs} 次`);
  }
  await a.page.waitForSelector(".fx-snow canvas", { timeout: 10000 });
  check("刷新以后接着下", await moving(a));
});

await step("失去和取回焦点", async () => {
  const np = spawn("notepad.exe", [], { stdio: "ignore", detached: true }); await sleep(2500);
  const other = (await windows()).find(w => /notepad/i.test(w.cls) || /notepad|记事本/i.test(w.title));
  if (other) await win("front", { h: other.h });
  await sleep(600);
  check("别的窗口在前面时停下", !(await moving(a, 2000)), `前台 ${((await windows()).find(w => w.fg) || {}).cls}，焦点 ${await hasFocus(a)}`);
  await front(a);
  check("切回来接着下", await moving(a), `焦点 ${await hasFocus(a)}`);
  try { process.kill(np.pid); } catch { /* 已经没了 */ }
  if (other) await win("close", { h: other.h });
  await sleep(500);
  const w = await a.main();
  await win("show", { h: w.h, c: 6 }); await sleep(900);
  await win("show", { h: w.h, c: 9 }); await sleep(900);
  check("最小化再还原，不点页面接着下", await moving(a), `焦点 ${await hasFocus(a)}`);
});

await step("拖标题栏", async () => {
  let w = await front(a);
  const p = await at(a, ".tb-sp");
  await win("drag", { x1: p.x, y1: p.y, x2: p.x + 60, y2: p.y + 45 }); await sleep(700);
  const w2 = await a.main();
  check("拖标题栏能移动窗口", w2.l !== w.l || w2.t !== w.t, `(${w.l},${w.t}) → (${w2.l},${w2.t})`);
  check("拖完松手，不点页面接着下", await moving(a), `焦点 ${await hasFocus(a)}`);
  const q = await at(a, ".tb-sp");
  await win("click", { x: q.x, y: q.y, n: 2 }); await sleep(1200);
  check("双击标题栏最大化，不点页面接着下", (await a.main()).max && await moving(a), `最大化 ${(await a.main()).max}，焦点 ${await hasFocus(a)}`);
  await shot("home-max");
  const s = await at(a, ".tb-sp"); await sleep(700);
  await win("click", { x: s.x, y: s.y, n: 2 }); await sleep(1200);
  check("再双击还原，不点页面接着下", !(await a.main()).max && await moving(a), `最大化 ${(await a.main()).max}，焦点 ${await hasFocus(a)}`);
});

// Playwright 连着的时候会模拟焦点（页面以为自己一直在前台），所以这一份先断开，之后只用系统按键和截屏。
// 看窗口右下一块（底部的积雪和落下的雪粒），别的窗口挪到左上角，不盖住它
await step("断开以后看焦点", async () => {
  await a.api("PUT", "/api/config", { onboarded: true, tosAccepted: true });
  await a.page.reload(); await a.page.waitForSelector(".fx-snow canvas", { timeout: 15000 });
  await front(a);
  let w = await a.main(); await win("move", { h: w.h, x: 300, y: 40, w: 0, hh: 0 }); await sleep(500);
  const bar = await at(a, ".tb-sp"); w = await a.main();
  const off = { x: bar.x - w.l, y: bar.y - w.t };
  await a.browser.close(); await sleep(1500);
  const area = async () => { const m = await a.main(); return { l: m.r - 620, t: m.b - 330, w: 600, h: 300 }; };
  const live = async (ms = 4000) => { const r = await area(), h = await win("hash", r), t = Date.now(); while (Date.now() - t < ms) { await sleep(250); if (await win("hash", r) !== h) return true; } return false; };
  const fg = async () => { const f = (await windows()).find(x => x.fg); return f ? f.title || f.cls : "没有"; };
  check("断开以后，前台时在下雪", await live(), `前台 ${await fg()}`);

  spawn("notepad.exe", [], { stdio: "ignore", detached: true }).unref(); await sleep(2500);
  const note1 = (await windows()).find(x => /notepad/i.test(x.cls) || /notepad/i.test(x.title));
  await win("move", { h: note1.h, x: 0, y: 0, w: 280, hh: 300 }); await win("front", { h: note1.h }); await sleep(900);
  const paused = !(await live(2500)); check("别的窗口在前面时停下", paused, `前台 ${await fg()}`);
  await shot("focus-away");
  await front(a); check("切回来（不点页面）接着下", await live(), `前台 ${await fg()}`);
  await win("close", { h: note1.h }); await sleep(600);

  w = await a.main(); await win("show", { h: w.h, c: 6 }); await sleep(900); await win("show", { h: w.h, c: 9 }); await sleep(900);
  check("最小化再还原，不点页面接着下", await live(), `前台 ${await fg()}`);

  w = await a.main(); await win("drag", { x1: w.l + off.x, y1: w.t + off.y, x2: w.l + off.x - 60, y2: w.t + off.y + 25 }); await sleep(700);
  const m = await a.main(); check("拖标题栏能移动窗口", m.l !== w.l, `(${w.l},${w.t}) → (${m.l},${m.t})`);
  check("拖完松手，不点页面接着下", await live(), `前台 ${await fg()}`);

  await win("click", { x: m.l + off.x, y: m.t + off.y, n: 2 }); await sleep(1300);
  check("双击标题栏最大化，不点页面接着下", (await a.main()).max && await live(), `最大化 ${(await a.main()).max}`);
  const z = await a.main(); await win("click", { x: Math.round((z.l + z.r) / 2), y: z.t + off.y + 4, n: 2 }); await sleep(1300);
  check("再双击还原，不点页面接着下", !(await a.main()).max && await live(), `最大化 ${(await a.main()).max}`);

  // 单按一下 Alt：老版本上冒烟第三次运行时发现，按完以后程序像停住了。只记录，不算通过与否
  await front(a); await win("key", { vk: 0x12 }); await sleep(700); const alt = await live(2500);
  await win("key", { vk: 0x1B }); await sleep(500); console.log("日志：单按 Alt 以后雪", alt ? "照常下" : "停住了", "；再按 Esc", await live(2500) ? "接着下" : "仍停着");
  a.p.kill();
});

await step("飘雪开关", async () => {
  await front(a);
  let p = await at(a, ".tb-snow"); await win("click", { x: p.x, y: p.y, n: 1 }); await sleep(700);
  const off = await a.page.evaluate(() => [document.querySelectorAll(".fx-snow").length, localStorage.getItem("amh_snow")]);
  check("点开关关掉飘雪", off[0] === 0 && off[1] === "off", JSON.stringify(off));
  await a.page.reload(); await a.page.waitForSelector(".tb-snow", { timeout: 15000 }); await sleep(1500);
  check("刷新以后仍是关着的", await a.page.evaluate(() => document.querySelectorAll(".fx-snow").length) === 0);
  await front(a); p = await at(a, ".tb-snow"); await win("click", { x: p.x, y: p.y, n: 1 });
  await a.page.waitForSelector(".fx-snow canvas", { timeout: 8000 });
  check("再点打开接着下", await moving(a));
});

await step("编辑键", async () => {
  await a.page.evaluate(() => { location.hash = "#/settings/about"; }); await sleep(1200);
  await a.page.evaluate(() => { const i = document.createElement("input"); i.id = "zz"; i.style.cssText = "position:fixed;left:80px;top:80px;z-index:9999;width:240px"; document.body.append(i); i.focus(); });
  await front(a); await a.page.focus("#zz");
  const k = async (vk, m = "") => { await win("key", { vk, ctrl: m.includes("c"), shift: m.includes("s") }); await sleep(90); };
  const val = () => a.page.evaluate(() => document.querySelector("#zz").value);
  for (const vk of [0x41, 0x42, 0x43]) await k(vk);
  const typed = await val();
  await k(0x41, "c"); await k(0x43, "c"); await k(0x23); await k(0x56, "c"); const pasted = await val();
  await k(0x5A, "c"); const undone = await val();
  await k(0x24); await k(0x27); await k(0x2E); const moved = await val(); // Home、→、Delete
  await k(0x41, "c"); await k(0x58, "c"); const cut = await val();
  check("复制、粘贴、撤销、全选、剪切、Home、方向键照常", typed === "abc" && pasted === "abcabc" && undone === "abc" && moved === "ac" && cut === "", [typed, pasted, undone, moved, cut].map(x => JSON.stringify(x)).join(" → "));
  await a.page.evaluate(() => document.querySelector("#zz").remove());
});

await step("浏览器功能键", async () => {
  const mine = await deadKeys(a);
  check("浏览器自带的快捷键都没有反应", Object.keys(mine).length === 0, JSON.stringify(mine));
});

await step("真建一台并启动、停止", async () => {
  const r = await a.api("POST", "/api/instances", { name: "smoke", core: "paper", mc: "1.21.10", build: "", xmxMb: 1536, port: 25599, eula: true, onlineMode: false, motd: "", difficulty: "easy", gamemode: "survival" });
  const id = r.taskId || r.id || r; let t = null;
  for (let i = 0; i < 150; i++) { t = await a.api("GET", `/api/tasks/${id}`); if (t.ended) break; await sleep(2000); }
  check("新建 Paper 1.21.10", t.ended && !t.error, t.error || "");
  await a.page.evaluate(() => { location.hash = "#/inst/smoke/console"; });
  const state = async () => ((await a.api("GET", "/api/instances")).find(x => x.name === "smoke") || {}).state;
  const until = async (want, s) => { for (let i = 0; i < s * 2; i++) { if (await state() === want) return true; await sleep(500); } return false; };
  const press = async (label, sel) => { await a.page.waitForSelector(sel, { timeout: 15000 }); await front(a); const p = await at(a, sel); await win("click", { x: p.x, y: p.y, n: 1 }); await sleep(60); return a.page.evaluate(() => !!document.querySelector('.in-cb [aria-busy="true"], [aria-busy="true"] .k-spin')); };
  await sleep(1500);
  const spin1 = await press("启动", ".in-btn-go");
  check("点启动：起来了", await until("running", 150), `点下去就转 ${spin1}`);
  await sleep(1200); await shot("server-running");
  const stopSel = ".k-btn-sdg";
  const spin2 = await press("停止", stopSel);
  check("点停止：停下来了", await until("stopped", 60), `点下去就转 ${spin2}`);
  await sleep(1200); await shot("server-stopped");
});

await step("页面报错和退出", async () => {
  check("页面没有报错", a.errors.length === 0, a.errors.slice(0, 5).join(" ¦ "));
  await a.page.evaluate(() => { location.hash = "#/"; }); await sleep(800);
  await front(a);
  const p = await at(a, ".tb-close"); await win("click", { x: p.x, y: p.y, n: 1 });
  for (let i = 0; i < 40 && a.gone() === null; i++) await sleep(500);
  check("点 × 正常退出", a.gone() === 0, `退出码 ${a.gone()}`);
  if (a.gone() === null) { await shot("not-closed"); a.p.kill(); }
  const tail = fs.readFileSync(a.logFile, "utf8").split("\n").filter(l => /panic|没关掉|WARN|ERR|失败/i.test(l)).slice(0, 8);
  console.log("日志里的提醒：", tail.length ? tail.join("\n  ") : "没有");
});

await step("对照 v3.5.1", async () => {
  const b = await launch("v351", path.join(ROOT, "old.exe"), 27482, 9342);
  await b.api("PUT", "/api/config", { onboarded: true, tosAccepted: true });
  await b.page.reload(); await sleep(2500);
  const old = await deadKeys(b);
  check("对照有效：同样的按键在 v3.5.1 上有反应", Object.keys(old).length >= 3, JSON.stringify(old));
  b.p.kill();
});

const bad = rows.filter(r => r.st === "FAIL");
console.log(`\n共 ${rows.length} 项，未通过 ${bad.length} 项`);
fs.writeFileSync(path.join(OUT, "result.json"), JSON.stringify(rows, null, 1));
helper.kill();
process.exit(bad.length ? 1 : 0);
