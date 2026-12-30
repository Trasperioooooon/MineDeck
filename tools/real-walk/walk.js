// 用真程序和全新的数据目录，以一种语言走一遍「从第一次打开到复制联机地址」的完整路径，含失败和取消。
// 用法和各步骤见同目录的 README.md。程序经脚本内置的直通代理出网，脚本用它限速和断网。
"use strict";
const fs = require("fs"), net = require("net"), http = require("http"), path = require("path");
const { spawn } = require("child_process");

const REPO = path.resolve(__dirname, "../..");
const LOCALES = { en: "en-US", "zh-CN": "zh-CN", ja: "ja-JP", ko: "ko-KR", de: "de-DE", fr: "fr-FR" };
const USAGE = `用法：node walk.js --bin <程序> --out <仓库外的输出目录> [--lang en|zh-CN|ja|ko|de|fr] [--index 0]
            [--trial on|off] [--part all|offline] [--second-version 1.21.4] [--java-cache <目录>] [--keep-data]`;

function options(argv) {
  const o = { lang: "en", index: "0", trial: "on", part: "all", "second-version": "1.21.4" };
  for (let i = 0; i < argv.length; i++) {
    const key = argv[i].replace(/^--/, "");
    if (!argv[i].startsWith("--")) throw new Error("不认识的参数：" + argv[i]);
    if (key === "keep-data") o[key] = true; else o[key] = argv[++i];
  }
  return o;
}
const inside = (dir, parent) => { const rel = path.relative(parent, dir); return !rel.startsWith("..") && !path.isAbsolute(rel); };

const opt = options(process.argv.slice(2));
if (!opt.bin || !opt.out || !LOCALES[opt.lang]) { console.error(USAGE); process.exit(2); }
const bin = path.resolve(opt.bin), OUT = path.resolve(opt.out);
// 程序把数据写在数据目录里，仓库里不运行程序，也不放它的数据。有的核心不认非英文路径。
if (inside(OUT, REPO) || inside(bin, REPO)) { console.error("程序和输出目录都要放在仓库外面"); process.exit(2); }
if (/[^\x20-\x7e]/.test(OUT)) { console.error("输出目录的路径只能用英文字符"); process.exit(2); }
if (!fs.existsSync(bin)) { console.error("找不到程序：" + bin); process.exit(2); }
// 浏览器和 Playwright 借用界面用例的那一套。
let launch;
try { ({ launch } = require("../ui-dev/browser")); } catch (e) {
  if (e.code !== "MODULE_NOT_FOUND") throw e;
  console.error("找不到 Playwright：先在 tools/ui-dev 里运行 npm ci（见那里的 README）"); process.exit(2);
}

const lang = opt.lang, idx = +opt.index, trial = opt.trial !== "off", offline = opt.part === "offline";
const tag = lang + (trial ? "" : "-off") + (offline ? "-offline" : "");
// 每一份走查用自己的一组端口，几份可以同时跑：网页、内置代理、两台服务器。
const webPort = 28200 + idx, proxyPort = 28300 + idx, mc = 25700 + idx * 10;
const dir = path.join(OUT, "data-" + tag), shots = path.join(OUT, "shots");
const next = "#wnav .wbtn-next";
const report = { lang, trial, part: opt.part, steps: [] };
const sleep = ms => new Promise(r => setTimeout(r, ms));
const say = (...x) => console.log(`[${tag}]`, ...x);

// ---- 直通代理：slow 拖慢回程，block 一律拒绝 ----
const px = { slow: false, block: false, hosts: new Set() };
function startProxy() {
  const server = http.createServer((req, res) => { res.writeHead(502); res.end(); });
  server.on("connect", (req, sock) => {
    const [host, port] = req.url.split(":");
    px.hosts.add(host);
    if (px.block) { sock.end("HTTP/1.1 502 Bad Gateway\r\n\r\n"); return; }
    const up = net.connect(+port || 443, host, () => { sock.write("HTTP/1.1 200 Connection Established\r\n\r\n"); sock.pipe(up); });
    up.on("data", data => {
      if (!px.slow) { if (!sock.destroyed) sock.write(data); return; }
      up.pause();
      setTimeout(() => { if (!sock.destroyed) sock.write(data); up.resume(); }, 250);
    });
    up.on("end", () => sock.end());
    const kill = () => { up.destroy(); sock.destroy(); };
    up.on("error", kill); sock.on("error", kill);
    // 断网以后，已经连着的也掐掉。
    const watch = setInterval(() => { if (px.block) { kill(); clearInterval(watch); } }, 300);
    sock.on("close", () => clearInterval(watch));
  });
  return new Promise(ok => server.listen(proxyPort, "127.0.0.1", () => ok(server)));
}
// 占住一个端口，装作别的程序。macOS 上只占 IPv4 时程序查不出来，所以占双栈。
const hog = port => new Promise((ok, no) => {
  const server = net.createServer(c => c.destroy());
  server.once("error", no).listen(port, "::", () => ok(() => new Promise(r => server.close(r))));
});

// ---- 残留中文：日语界面里的汉字是正常的，只认简体独有的字 ----
const SIMP = "这们为时发过对说还经务设开关闭启动运载击页测试错误导进选择级删复连线络码简态录缓储备仅须请该议让应现产实从两问间题长门见观电话语读买卖图书馆场热爱师药园圆护报纸创网联单节并个无据输确认败检继续";
async function leaks(page, root = "body") {
  if (lang === "zh-CN") return [];
  const found = await page.evaluate(([sel, simp, ja]) => {
    const base = document.querySelector(sel) || document.body, out = [];
    const bad = v => ja ? [...v].some(c => simp.includes(c)) : /[\u4e00-\u9fff]/.test(v);
    const seen = el => { const r = el.getBoundingClientRect(), s = getComputedStyle(el); return r.width > 0 && r.height > 0 && s.visibility !== "hidden" && s.display !== "none"; };
    const walker = document.createTreeWalker(base, NodeFilter.SHOW_TEXT);
    for (let n = walker.nextNode(); n; n = walker.nextNode()) {
      const v = n.nodeValue.trim();
      if (v && bad(v) && n.parentElement && seen(n.parentElement)) out.push("文字: " + v.slice(0, 70));
    }
    const attrs = ["aria-label", "title", "placeholder", "data-tip", "alt"];
    for (const el of base.querySelectorAll(attrs.map(a => `[${a}]`).join(","))) {
      for (const a of attrs) { const v = el.getAttribute(a); if (v && bad(v) && seen(el)) out.push(a + ": " + v.slice(0, 70)); }
    }
    return [...new Set(out)];
  }, [root, SIMP, lang === "ja"]);
  return found.length > 6 ? found.slice(0, 6).concat(`……共 ${found.length} 条`) : found;
}

let page, tk = "", shotNo = 0;
const errs = [], bad = [];
const text = (sel, max = 400) => page.evaluate(([s, m]) => (document.querySelector(s)?.innerText || "").replace(/\s+/g, " ").trim().slice(0, m), [sel, max]);
const toasts = () => page.evaluate(() => [...document.querySelectorAll("#toasts .k-toast")].map(e => e.innerText.replace(/\s+/g, " ").trim().slice(0, 260)));
const dialogs = () => page.evaluate(() => [...document.querySelectorAll("[role=dialog], [role=alertdialog]")].filter(e => e.getBoundingClientRect().width > 0)
  .map(e => ({ text: e.innerText.replace(/\s+/g, " ").slice(0, 320), buttons: [...e.querySelectorAll("button")].map(b => b.textContent.trim().slice(0, 40)) })));
const slots = () => page.evaluate(() => [...document.querySelectorAll(".tk-slot button, .tk-slot a")].filter(e => e.getBoundingClientRect().width > 0).map(b => "#" + b.id + " «" + b.textContent.trim().slice(0, 40) + "»"));
const taskLog = max => page.evaluate(m => [...document.querySelectorAll(".tk-log-list > *")].map(e => e.innerText.replace(/\s+/g, " ").slice(0, m)), max);
const api = (method, url, body) => page.evaluate(async ([m, u, b]) => {
  const { api } = await import("./js/core/api.js");
  try { return await api[m](u, b); } catch (e) { return { __error: String(e.message || e).slice(0, 200) }; }
}, [method, url, body]);
const inst = async name => (await api("get", "/api/instances")).find(i => i.name === name);
const shot = async name => { const file = path.join(shots, `${tag}-${String(++shotNo).padStart(2, "0")}-${name}.png`); await page.screenshot({ path: file }); return path.basename(file); };
async function untilStatus(name, want, ms) {
  let status;
  for (const t0 = Date.now(); Date.now() - t0 < ms; await sleep(1500)) { status = (await inst(name))?.status; if (status === want) return status; }
  return status;
}
const mineLines = async () => (await page.evaluate(() => document.querySelector(".pg")?.innerText || "")).split("\n").filter(l => l.startsWith("[MineDeck]")).map(l => l.slice(0, 200));

// 一步：记下返回的内容、残留中文、没料到的报错。出错也接着走后面的步骤。
async function step(name, fn, { expect = [], root = "body" } = {}) {
  errs.length = 0; bad.length = 0;
  const rec = { step: name }, t0 = Date.now();
  try { rec.data = await fn(); rec.ok = true; } catch (e) { rec.ok = false; rec.error = String(e.message || e).split("\n")[0].slice(0, 300); }
  try { rec.leaks = await leaks(page, root); rec.shot = await shot(name); } catch (e) { rec.shotError = String(e.message).slice(0, 120); }
  const allowed = x => expect.some(r => r.test(x));
  rec.unexpected = [...errs, ...bad].filter(x => !allowed(x) && !/Failed to load resource/.test(x));
  rec.sec = Math.round((Date.now() - t0) / 1000);
  report.steps.push(rec);
  say(`${rec.ok ? "✓" : "✗"} ${name}（${rec.sec}s）` + (rec.error ? " 出错：" + rec.error : "")
    + (rec.leaks?.length ? " 残留中文：" + JSON.stringify(rec.leaks) : "") + (rec.unexpected.length ? " 报错：" + JSON.stringify(rec.unexpected).slice(0, 400) : ""));
  return rec;
}

// 向导的第二、三步不显示底部导航。有草稿时向导会直接回到草稿所在的那一步，先退回第一步。
async function toPickStep() {
  await page.waitForSelector("[data-play], .s3-ie.is-title, .s3-who", { timeout: 15000 });
  for (let i = 0; i < 3 && !(await page.locator("[data-play]").first().isVisible().catch(() => false)); i++) { await page.click("#wnav .wbtn-back"); await sleep(900); }
  await page.waitForSelector("[data-play]", { state: "visible", timeout: 10000 });
}
async function leaveWizard() {
  await toPickStep(); await page.click("#wnav .wbtn-back"); await sleep(1200);
  const open = await dialogs();
  if (open.length) { await page.locator("[role=dialog] button, [role=alertdialog] button").last().click(); await sleep(1000); }
  await page.waitForSelector("#dock:not([hidden])", { timeout: 15000 });
  return open;
}
async function wizard({ name, port, nth = 0, version = "" }) {
  await page.click('[data-dock="new"]'); await toPickStep();
  await page.click('[data-play="vanilla"]');
  // 版本清单偶尔取不到（镜像一时很慢）。像用户一样点「重试」，最多三次，次数记进报告。
  for (let i = 0; ; i++) {
    const listed = page.waitForSelector(".s3-pick.is-two .s3-vrow.is-on", { timeout: 60000 }).then(() => "ok", () => "timeout");
    const failed = page.waitForSelector(".s3-pick .k-state-acts .k-btn", { timeout: 60000 }).then(() => "retry", () => "timeout");
    const got = await Promise.race([listed, failed]);
    if (got === "ok") break;
    if (got !== "retry" || i >= 3) throw new Error("版本列表没有出来：" + (await text(".s3-pick .k-state", 200)));
    report.listRetries = (report.listRetries || 0) + 1;
    report.listErrors = (report.listErrors || []).concat(await text(".s3-pick .k-state-t1", 200));
    await sleep(2500); await page.locator(".s3-pick .k-state-acts .k-btn").first().click(); await sleep(1500);
  }
  await sleep(500);
  if (nth) { await page.locator(".s3-vrow").nth(nth).click(); await sleep(400); }
  // 按版本号找：用来选一个本机已装的 Java 就能跑的版本。
  if (version) { await page.fill(".s3-vfind-in", version); await sleep(700); await page.click(`.s3-vrow[data-ver="${version}"]`); await sleep(400); }
  const picked = await text(".s3-vrow.is-on", 60);
  await page.click(next); await page.waitForSelector(".s3-ie.is-title"); await sleep(500);
  const defaults = [await page.inputValue(".s3-ie.is-title"), await page.inputValue(".s3-ie.is-sub")];
  if (name) await page.fill(".s3-ie.is-title", name);
  await page.fill("#nw-port", String(port));
  if (await page.getAttribute("#nw-eula .k-sw", "aria-checked") !== "true") await page.click("#nw-eula .k-sw");
  return { version: picked, defaults };
}
async function toNetworkStep() { await page.click(next); await page.waitForSelector(".s3-who", { timeout: 15000 }); await sleep(700); }
// Java 运行时和核心都是真下载，线路慢时一次建服要十几分钟。
async function waitTask(ms = 1500000) {
  const labels = new Set();
  for (const t0 = Date.now(); ; ) {
    await sleep(1200);
    const label = await text(".tk-lbl", 80); if (label) labels.add(label);
    if (await page.$("#t-go")) return { end: "done", labels: [...labels] };
    if (await page.$(".tk-fail")) return { end: "fail", labels: [...labels] };
    if (Date.now() - t0 > ms) return { end: "timeout", labels: [...labels] };
  }
}
const javaPacks = from => fs.existsSync(from) ? fs.readdirSync(from).filter(f => /\.(tar\.gz|zip)$/.test(f)) : [];

(async () => {
  if (fs.existsSync(dir)) throw new Error("数据目录已经存在，先删掉或换一个输出目录：" + dir);
  fs.mkdirSync(dir, { recursive: true }); fs.mkdirSync(shots, { recursive: true });
  // 同一晚到 Java 运行时来源的线路可以相差几十倍。给了 --java-cache 时复用里面已经下载好的安装包，记进报告。
  const cache = opt["java-cache"] ? path.resolve(opt["java-cache"]) : "";
  if (cache && !offline && javaPacks(cache).length) {
    fs.mkdirSync(path.join(dir, "cache", "java"), { recursive: true });
    for (const f of javaPacks(cache)) fs.copyFileSync(path.join(cache, f), path.join(dir, "cache", "java", f));
    report.javaReused = javaPacks(cache);
  }
  const proxy = await startProxy(), proxyURL = `http://127.0.0.1:${proxyPort}`;
  // 断网检查要用带注入的构建（见 README）：所有下载都回答查不到域名。别的走查经内置代理出网。
  const env = offline ? { ...process.env, MINEDECK_WALK_NETFAIL: "dns" } : { ...process.env, HTTPS_PROXY: proxyURL, HTTP_PROXY: proxyURL };
  const child = spawn(bin, ["-nogui", "-port", String(webPort), "-datadir", dir], { env, stdio: ["ignore", "pipe", "pipe"] });
  let out = ""; child.stdout.on("data", d => { out += d; }); child.stderr.on("data", d => { out += d; });
  const exited = new Promise(r => child.on("exit", r));
  for (let i = 0; i < 100 && !/#token=[0-9a-f]+/.test(out); i++) await sleep(150);
  tk = (out.match(/#token=([0-9a-f]+)/) || [])[1];
  if (!tk) { child.kill("SIGTERM"); proxy.close(); throw new Error("程序没有启动：" + out.slice(0, 300)); }
  const browser = await launch();
  const ctx = await browser.newContext({ locale: LOCALES[lang], viewport: { width: 1280, height: 800 } });
  await ctx.grantPermissions(["clipboard-read", "clipboard-write"]).catch(() => {});
  page = await ctx.newPage();
  const files = new Set();
  page.on("pageerror", e => errs.push("pageerror: " + e.message.slice(0, 200)));
  page.on("console", m => { if (m.type() === "error") errs.push("console: " + m.text().replace(tk, "…").slice(0, 200)); });
  page.on("response", r => { if (r.status() >= 400) bad.push(r.status() + " " + r.request().method() + " " + new URL(r.url()).pathname); });
  page.on("request", r => { const u = new URL(r.url()).pathname; if (/\/locales\/|core\/i18n\.js/.test(u)) files.add(u.replace(/^\/js\//, "")); });
  // 不打开试验的那一遍不带参数，看的是默认状态。
  const start = `http://127.0.0.1:${webPort}/${trial ? "?i18n=1" : ""}#token=${tk}`;
  const A = { name: "", port: mc }, B = { name: "Second " + mc, port: mc + 1 };
  let releaseHog = null;
  try {
    if (offline) {
      await step("offline-picker", async () => {
        await page.goto(start);
        await page.waitForSelector(".wl-agree", { timeout: 15000 }); await page.click(".wl-agree .k-sw"); await page.click('[data-wl="next"]');
        await page.waitForSelector("#dock:not([hidden])", { timeout: 15000 }); await page.click('[data-dock="new"]'); await page.waitForSelector("[data-play]");
        let state = "";
        const t0 = Date.now();
        while (!state && Date.now() - t0 < 150000) { state = await text(".s3-pick .k-state", 500); if (!state) await sleep(2000); }
        if (!state) throw new Error("没有出现报错：这份程序可能不是带断网注入的构建");
        return { waited: Math.round((Date.now() - t0) / 1000), state };
      }, { expect: [/^5\d\d /, /^4\d\d /] });
      return;
    }
    await step("welcome", async () => {
      await page.goto(start);
      await page.waitForSelector(".wl-agree", { timeout: 15000 }); await sleep(700);
      return { htmlLang: await page.evaluate(() => document.documentElement.lang), title: await text(".wl-ht h1, h1", 60), langButton: await text(".lang-open", 30),
        buttons: [await text('[data-wl="quit"]', 40), await text('[data-wl="next"]', 40)], localeFiles: [...files] };
    });
    await step("home-empty", async () => {
      await page.click(".wl-agree .k-sw"); await page.click('[data-wl="next"]');
      await page.waitForSelector("#dock:not([hidden])", { timeout: 15000 }); await sleep(1200);
      return { text: await text(".pg", 200), dock: await page.evaluate(() => [...document.querySelectorAll("#dock .dock-item")].map(e => e.getAttribute("aria-label") || e.textContent.trim())) };
    });
    await step("pick-core", async () => {
      const r = await wizard({ port: A.port });
      await page.click("#wnav .wbtn-back"); await page.waitForSelector("[data-play]"); await sleep(600);
      return { ...r, heading: await text("h1", 60), page: await text(".s3-page, .pg", 500) };
    });
    await step("config-port-busy", async () => {
      await page.click(next); await page.waitForSelector(".s3-ie.is-title"); await sleep(400);
      releaseHog = await hog(mc + 5); await page.fill("#nw-port", String(mc + 5)); await page.locator("#nw-port").blur(); await sleep(1800);
      const r = await page.evaluate(() => {
        const input = document.querySelector("#nw-port"), box = input.parentElement.parentElement, go = document.querySelector("#wnav .wbtn-next");
        return { field: box.innerText.replace(/\s+/g, " ").slice(0, 200), tips: [...box.querySelectorAll("[data-tip]")].map(e => e.getAttribute("data-tip").slice(0, 200)),
          nextDisabled: go.getAttribute("aria-disabled"), nextTip: go.getAttribute("data-tip") };
      });
      await releaseHog(); releaseHog = null;
      return r;
    });
    await step("config", async () => {
      await page.fill("#nw-port", String(A.port)); await page.locator("#nw-port").blur(); await sleep(1200);
      A.name = await page.inputValue(".s3-ie.is-title");
      return { heading: await text("h1", 60), name: A.name, intro: await page.inputValue(".s3-ie.is-sub"), page: await text(".s3-page, .pg", 600) };
    });
    await step("network-step", async () => { await toNetworkStep(); return { heading: await text("h1", 80), page: await text(".s3-page, .pg", 700), create: await text(next, 40) }; });
    await step("task-running", async () => {
      await page.click(next); await page.waitForURL(/#\/task\//, { timeout: 20000 });
      await page.waitForFunction(() => (document.querySelector(".tk-lbl")?.innerText || "").length > 2, null, { timeout: 60000 }).catch(() => {});
      return { heading: await text("h1", 60), steps: await text(".tk-steps", 300), label: await text(".tk-lbl", 80), slots: await slots() };
    });
    await step("task-done", async () => ({ ...await waitTask(), heading: await text("h1", 60), slots: await slots(), log: await taskLog(160) }));
    await step("console-stopped", async () => {
      await page.click("#t-go"); await page.waitForSelector(".in-btn-go", { timeout: 15000 }); await sleep(1500);
      return { head: await text(".in-acts", 200), tabs: await page.evaluate(() => [...document.querySelectorAll(".in-tab")].map(e => e.textContent.trim())), page: await text(".pg", 500) };
    });
    await step("start", async () => {
      await page.click(".in-btn-go");
      const status = await untilStatus(A.name, "running", 300000); await sleep(3000);
      return { status, head: await text(".in-acts", 200), mine: await mineLines() };
    });
    await step("copy-address", async () => {
      const shown = await text(".in-addr-go", 60);
      await page.click(".in-addr-go ~ .k-btn-ico, .in-addr-go + .k-btn-ico"); await sleep(700);
      const clip = await page.evaluate(() => navigator.clipboard.readText().catch(e => "读不到：" + e.message));
      if (clip !== shown) throw new Error(`剪贴板「${clip}」与显示的「${shown}」不同`);
      return { shown, clip, toasts: await toasts() };
    });
    await step("net-tab", async () => { await page.click('.in-tab[data-tab="net"]'); await sleep(2500); return { page: await text(".pg", 900) }; });
    await step("command", async () => {
      await page.click('.in-tab[data-tab="console"]'); await page.waitForSelector(".in-snd"); await sleep(800);
      const box = page.locator(".in-snd").locator("xpath=..").locator("input, textarea").first();
      await box.fill("say walk-" + lang); await box.press("Enter"); await sleep(2000);
      const last = (await page.evaluate(() => document.querySelector(".pg").innerText)).split("\n").filter(Boolean).slice(-4);
      if (!last.some(l => l.includes("walk-" + lang))) throw new Error("没看到命令的回显：" + JSON.stringify(last).slice(0, 200));
      return { placeholder: await box.getAttribute("placeholder"), tail: last.map(l => l.slice(0, 140)) };
    });
    await step("second-server", async () => {
      const r = await wizard({ name: B.name, port: B.port, version: opt["second-version"] });
      await toNetworkStep(); await page.click(next); await page.waitForURL(/#\/task\//, { timeout: 20000 });
      const task = await waitTask();
      r.log = await taskLog(170);
      // 把第二台的端口改成和第一台一样，下一步启动时相撞。
      const put = await api("put", `/api/instances/${encodeURIComponent(B.name)}/properties`, { pairs: [{ key: "server-port", value: String(A.port) }] });
      return { ...r, end: task.end, setPort: put };
    });
    await step("port-conflict", async () => {
      await page.click("#t-go"); await page.waitForSelector(".in-btn-go", { timeout: 15000 }); await sleep(1200);
      await page.click(".in-btn-go"); await page.waitForSelector(".in-ntc", { timeout: 20000 }); await sleep(1200);
      const second = await inst(B.name);
      return { toasts: await toasts(), notice: await text(".in-ntc", 400), fix: await text(".in-ntc .k-btn-sm", 60), busy: second.startPortBusy, errorMsg: second.lastStartErrorMsg, mine: (await mineLines()).slice(-2) };
    }, { expect: [/400 POST .*\/start/] });
    await step("change-port-and-start", async () => {
      await page.click(".in-ntc .k-btn-sm"); await sleep(1500);
      const shown = await toasts(), status = await untilStatus(B.name, "running", 300000), second = await inst(B.name);
      if (status !== "running" || second.port === A.port) throw new Error(`没有换端口启动：${status} ${second.port}`);
      return { toasts: shown, status, port: second.port, addr: await text(".in-addr-go", 60) };
    });
    await step("stop-both", async () => {
      await page.click(".k-btn-sdg");
      const b = await untilStatus(B.name, "stopped", 90000), mineB = (await mineLines()).slice(-2);
      await page.evaluate(name => { location.hash = "#/inst/" + encodeURIComponent(name) + "/console"; }, A.name);
      await page.waitForSelector(".k-btn-sdg", { timeout: 15000 }); await sleep(1200);
      await page.click(".k-btn-sdg");
      const a = await untilStatus(A.name, "stopped", 90000); await sleep(1200);
      return { a, b, mineB, mineA: (await mineLines()).slice(-2), head: await text(".in-acts", 200) };
    });
    await step("cancel-ask", async () => {
      const r = await wizard({ name: "Cancel " + mc, port: mc + 2, nth: 2 });
      await toNetworkStep();
      px.slow = true; // 核心还没下完时才取消得了
      await page.click(next); await page.waitForURL(/#\/task\//, { timeout: 20000 }); await page.waitForSelector("#t-cancel", { timeout: 15000 });
      await page.waitForFunction(() => (document.querySelector(".tk-lbl")?.innerText || "").length > 2, null, { timeout: 40000 }).catch(() => {});
      await sleep(600);
      const before = [await text(".tk-lbl", 80), await text(".tk-pct", 10)];
      await page.click("#t-cancel"); await sleep(900);
      return { version: r.version, before, dialog: await dialogs() };
    });
    await step("cancelled", async () => {
      await page.click("[role=dialog] .k-btn-dgr, [role=alertdialog] .k-btn-dgr");
      await page.waitForSelector("#t-back-edit", { timeout: 30000 }); px.slow = false; await sleep(800);
      return { heading: await text("h1", 60), page: await text(".pg", 500), slots: await slots() };
    });
    px.slow = false;
    await step("back-to-edit", async () => {
      await page.click("#t-back-edit"); await page.waitForSelector(".s3-who, .s3-ie.is-title", { timeout: 15000 }); await sleep(800);
      const at = await text("h1", 80), restored = await page.inputValue(".s3-ie.is-title").catch(() => null);
      return { at, restored, leaveDialog: await leaveWizard(), hash: await page.evaluate(() => location.hash) };
    });
    await step("download-failed", async () => {
      const r = await wizard({ name: "Fail " + mc, port: mc + 3, nth: 3 });
      await toNetworkStep(); await page.click(next); await page.waitForURL(/#\/task\//, { timeout: 20000 });
      px.block = true;
      const task = await waitTask(120000);
      return { version: r.version, end: task.end, heading: await text("h1", 60), fail: await text(".tk-fail", 700), slots: await slots(), log: await taskLog(200) };
    });
    await step("retry", async () => {
      px.block = false; await page.click("#t-retry"); await sleep(1500);
      const task = await waitTask();
      return { end: task.end, labels: task.labels, heading: await text("h1", 60) };
    });
    px.block = false;
    await step("picker-offline", async () => {
      px.block = true; await page.click('[data-dock="new"]'); await toPickStep(); await page.click('[data-play="mod"]'); await sleep(9000);
      const r = { page: await text(".s3-pick, .s3-page", 500), nextTip: await page.getAttribute(next, "data-tip"), toasts: await toasts() };
      px.block = false;
      return r;
    }, { expect: [/^5\d\d GET /, /^4\d\d GET /] });
    px.block = false;
    await step("home", async () => { const open = await leaveWizard(); await sleep(1500); return { leaveDialog: open, page: await text(".pg", 800) }; });
    await step("home-notices", async () => { await page.click(".hm-ntc"); await sleep(1000); return { panel: await text(".hm-npanel", 800) }; });
    report.localeFiles = [...files].sort();
  } finally {
    px.slow = false; px.block = false;
    if (releaseHog) await releaseHog().catch(() => {});
    report.hosts = [...px.hosts].sort();
    await browser.close().catch(() => {});
    child.kill("SIGTERM"); await Promise.race([exited, sleep(30000)]);
    proxy.close(); proxy.closeAllConnections?.();
    const failed = report.steps.filter(s => !s.ok).map(s => s.step), leaky = report.steps.filter(s => s.leaks?.length).map(s => s.step), noisy = report.steps.filter(s => s.unexpected?.length).map(s => s.step);
    report.passed = report.steps.length > 0 && !failed.length && !noisy.length;
    // 下载好的 Java 安装包留给后面的走查复用。数据目录有几百兆，走完没出问题就删掉，结果都在报告和截图里。
    if (cache && report.passed && !offline) {
      fs.mkdirSync(cache, { recursive: true });
      for (const f of javaPacks(path.join(dir, "cache", "java"))) if (!fs.existsSync(path.join(cache, f))) fs.copyFileSync(path.join(dir, "cache", "java", f), path.join(cache, f));
    }
    if (report.passed && !opt["keep-data"]) fs.rmSync(dir, { recursive: true, force: true });
    fs.writeFileSync(path.join(OUT, `program-${tag}.txt`), out.replace(/token=[0-9a-f]+/g, "token=…"));
    fs.writeFileSync(path.join(OUT, `report-${tag}.json`), JSON.stringify(report, null, 1));
    say(`结束：${report.steps.length} 步，失败 ${JSON.stringify(failed)}，有残留中文 ${JSON.stringify(leaky)}，有报错 ${JSON.stringify(noisy)}`);
  }
})().then(() => process.exit(report.passed ? 0 : 1), e => { console.error(`[${tag}] 中断：`, String(e.stack || e).slice(0, 600)); process.exit(1); });
