// 启动测试和截图用的浏览器。
// Playwright 自带的 Chromium 版本跟着 playwright 包走，本机可能装的是别的版本（npx playwright install 在别处装的），
// 也可能根本没装：找不到就改用本机装的 Google Chrome（channel: "chrome"），不用为测试再下载一份浏览器。
// 想指定的话：CHROME=<chrome.exe 的完整路径> 或 PW_CHANNEL=chrome / msedge。
"use strict";
const fs = require("fs");
const { chromium, webkit } = require("playwright");

// 用例和截图只访问 127.0.0.1 上的仿真后端，其余主机一律连不上：页面误开外部链接时不会真的连出去。
// 由 route 托管的外部地址不经过网络，照常可用。系统设了代理时域名由代理解析，所以 Chromium 也不用系统代理。
const CHROMIUM_LOCAL = ["--no-proxy-server", "--host-resolver-rules=MAP * ~NOTFOUND , EXCLUDE 127.0.0.1"];
// WebKit 没有对应的启动参数，把其余主机交给一个没有程序监听的代理端口。
const WEBKIT_LOCAL = { server: "http://127.0.0.1:9", bypass: "127.0.0.1" };

async function launch(opts = {}) {
  // PW_ENGINE=webkit 用于兼容性检查，不复用 Chromium 的渠道和可执行文件。
  if (process.env.PW_ENGINE === "webkit") return webkit.launch({ proxy: WEBKIT_LOCAL, ...opts });
  opts = { ...opts, args: [...(opts.args || []), ...CHROMIUM_LOCAL] };
  if (process.env.CHROME) return chromium.launch({ ...opts, executablePath: process.env.CHROME });
  if (process.env.PW_CHANNEL) return chromium.launch({ ...opts, channel: process.env.PW_CHANNEL });
  let bundled = "";
  try { bundled = chromium.executablePath(); } catch { /* 没装过任何浏览器时这里会抛 */ }
  if (bundled && fs.existsSync(bundled)) return chromium.launch(opts);
  return chromium.launch({ ...opts, channel: "chrome" });
}

module.exports = { launch };
