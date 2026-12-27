// 发布以后：把旧版本放进空文件夹、照用户那样开着窗口，在程序里更新到新版本。用法：node smoke/update.mjs <旧标签> <新标签>
import { spawn, spawnSync } from "node:child_process";
import crypto from "node:crypto";
import fs from "node:fs";
import path from "node:path";

const [, , FROM, TO] = process.argv, WANT = TO.slice(1);
const REPO = "https://github.com/Trasperioooooon/MineDeck/releases/download", dir = path.join("C:\\upd", FROM), exe = path.join(dir, "MineDeck.exe"), CDP = 9351;
const sleep = ms => new Promise(r => setTimeout(r, ms));
let bad = 0; const check = (name, ok, d = "") => { if (!ok) bad++; console.log(`${ok ? "PASS" : "FAIL"}  ${FROM}：${name}${d ? "  | " + d : ""}`); };
const get = async u => { for (let i = 0; ; i++) { try { const r = await fetch(u); if (!r.ok) throw new Error(r.status + " " + u); return Buffer.from(await r.arrayBuffer()); } catch (e) { if (i > 3) throw e; await sleep(2000); } } };
const sha = f => crypto.createHash("sha256").update(fs.readFileSync(f)).digest("hex");
const procs = () => { const r = spawnSync("pwsh", ["-NoProfile", "-Command", "Get-CimInstance Win32_Process -Filter \"Name='MineDeck.exe'\" | ForEach-Object { \"$($_.ProcessId)|$($_.ExecutablePath)\" }"], { encoding: "utf8" }); return r.stdout.trim().split(/\r?\n/).filter(Boolean).map(l => l.split("|")).filter(x => x[1] && x[1].toLowerCase() === exe.toLowerCase()).map(x => +x[0]); };
setTimeout(() => { console.log("FAIL  超过 6 分钟，停下"); process.exit(2); }, 360000).unref();

for (const s of ["Local", "Roaming"]) fs.mkdirSync(path.join(dir, "p", s), { recursive: true });
const sums = (await get(`${REPO}/${TO}/SHA256SUMS`)).toString(), want = /^([0-9a-f]{64}) \*MineDeck\.exe/m.exec(sums)[1];
fs.writeFileSync(exe, await get(`${REPO}/${FROM}/MineDeck.exe`));
for (const n of ["MineDeck.exe", "*"]) spawnSync("reg", ["add", "HKLM\\SOFTWARE\\Policies\\Microsoft\\Edge\\WebView2\\AdditionalBrowserArguments", "/v", n, "/t", "REG_SZ", "/d", `--remote-debugging-port=${CDP}`, "/f"], { stdio: "ignore" });

const log = path.join(dir, "run.log"), fd = fs.openSync(log, "w");
// PATH 里去掉 Git 自带的工具：旧版本的换程序脚本会用错它的 find
const PATH = (process.env.PATH || process.env.Path).split(";").filter(x => !/\\Git\\/i.test(x)).join(";");
const env = Object.fromEntries(Object.entries(process.env).filter(([k]) => k.toUpperCase() !== "PATH"));
const old = spawn(exe, [], { cwd: dir, stdio: ["ignore", fd, fd], env: { ...env, PATH, LOCALAPPDATA: path.join(dir, "p", "Local"), APPDATA: path.join(dir, "p", "Roaming") } });
let gone = null; old.on("exit", c => { gone = c; });
let m = null; for (let i = 0; i < 100 && !m; i++) { await sleep(200); m = /127\.0\.0\.1:(\d+)\/\S*token=([0-9A-Za-z_-]+)/.exec(fs.readFileSync(log, "utf8")); }
if (!m) { console.log("FAIL  旧版本没报出启动行：", fs.readFileSync(log, "utf8").slice(-800)); process.exit(1); }
const [, port, tok] = m;
const api = async (method, u, body) => { const r = await fetch(`http://127.0.0.1:${port}${u}`, { method, headers: { "X-Token": tok, "Content-Type": "application/json" }, body: body ? JSON.stringify(body) : undefined }); const j = await r.json(); if (!j.ok) throw new Error(`${method} ${u}: ${JSON.stringify(j).slice(0, 300)}`); return j.data; };
const KEYS = ["onboarded", "tosAccepted", "source", "modSource", "backupKeep", "closeToTray", "updateChannel", "frpsAddr", "frpsPort"];
const pick = c => JSON.stringify(Object.fromEntries(KEYS.map(k => [k, c[k] ?? null])));
await api("PUT", "/api/config", { onboarded: true, tosAccepted: true, source: "official", frpsAddr: "frps.example.com", frpsPort: 7000 });
await api("POST", "/api/tunnels", { provider: "custom", name: "keep-me", serverAddr: "", serverPort: 0, localPort: 25565, remotePort: 25570, autoStart: false });
const a0 = await api("GET", "/api/app"), t0 = (await api("GET", "/api/tunnels")).map(t => `${t.name}:${t.localPort}:${t.remotePort}`).join();
check("旧版本起来", a0.version === FROM.slice(1), `报 ${a0.version}`);
const c = await api("POST", "/api/update/check", {});
check(`查得到 ${TO}`, JSON.stringify(c).includes(`"${TO}"`), JSON.stringify({ ...c, notes: undefined }).slice(0, 300));
await api("POST", "/api/update/download", {});
let st = null; for (let i = 0; i < 240; i++) { st = await api("GET", "/api/update/status"); if (st.phase === "ready" || st.phase === "error") break; await sleep(500); }
check("下载并校验", st.phase === "ready" && st.tag === TO, `${st.phase} ${st.tag || ""} ${st.error || ""} 来源 ${st.source || ""}`);
const at = Date.now(); await api("POST", "/api/update/apply", {}).catch(e => console.log("  apply 的回话：", e.message));
for (let i = 0; i < 60 && gone === null; i++) await sleep(500);
check("旧程序退出", gone === 0, `退出码 ${gone}，${((Date.now() - at) / 1000).toFixed(1)} 秒`);
let now = []; for (let i = 0; i < 40 && !now.length; i++) { await sleep(700); now = procs(); }
check("新程序自己启动，只有一个", now.length === 1 && now[0] !== old.pid, `${((Date.now() - at) / 1000).toFixed(1)} 秒`);
check("文件夹里的程序与发布的附件一致", sha(exe) === want, want.slice(0, 12));
await sleep(5000);
// 新进程的令牌是随机的，从它的窗口页面里问
const ask = async () => {
  const t = (await (await fetch(`http://127.0.0.1:${CDP}/json/list`)).json()).find(x => x.type === "page"), ws = new WebSocket(t.webSocketDebuggerUrl);
  return new Promise((ok, no) => { ws.onerror = no; ws.onopen = () => ws.send(JSON.stringify({ id: 1, method: "Runtime.evaluate", params: { awaitPromise: true, returnByValue: true, expression: `(async () => { const h = { "X-Token": sessionStorage.getItem("amh_token") || localStorage.getItem("amh_token") }; const g = async u => (await (await fetch(u, { headers: h })).json()).data; return JSON.stringify([await g("/api/app"), await g("/api/tunnels")]); })()` } })); ws.onmessage = e => { ok(JSON.parse(JSON.parse(e.data).result.result.value)); ws.close(); }; });
};
let r = null; for (let i = 0; i < 30 && !r; i++) { try { const x = await ask(); if (x[0] && x[1]) r = x; } catch { /* 页面还没起来 */ } if (!r) await sleep(1000); }
check(`更新后报 ${WANT}`, !!r && r[0].version === WANT, r ? r[0].version : "问不到");
if (r) { check("设置保留", pick(r[0].config) === pick(a0.config), pick(r[0].config)); check("隧道保留", r[1].map(t => `${t.name}:${t.localPort}:${t.remotePort}`).join() === t0, t0); }
const left = fs.readdirSync(dir).filter(f => /new|update\.bat|\.old/i.test(f)); check("没有残留的临时文件", !left.length, left.join());
for (const id of procs()) process.kill(id);
console.log(`共未通过 ${bad} 项`); process.exit(bad ? 1 : 0);
