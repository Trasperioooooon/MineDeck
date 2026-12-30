// C8 跨页部件测试：parts/net-panel.js（局域网/虚拟局域网/自建 frps、OpenFrp 授权与节点面板、樱花密钥与公开招人、代理端与局域网只读态）
"use strict";

const { scenes, openScene } = require("../scenes");

const HARNESS = `<!DOCTYPE html>
<html lang="zh-CN" data-theme="dark" data-theme-pref="dark" data-scheme="craft" data-accent="auto">
<head><meta charset="utf-8"><title>net-panel 夹具</title>
<link rel="stylesheet" href="../themes.css">
<link rel="stylesheet" href="styles/tokens.css">
<link rel="stylesheet" href="styles/base.css">
<link rel="stylesheet" href="styles/kit.css">
<link rel="stylesheet" href="styles/shell.css">
</head><body>
<header class="tb" id="titlebar"></header>
<main class="pages" id="pages"><section class="pg" id="root" style="padding:20px;height:540px;max-width:1040px;display:flex;flex-direction:column"></section></main>
<div id="dialogs"></div><div id="menus"></div><div id="toasts" aria-live="polite"></div><div id="tips"></div>
<script type="module">
import { api } from "./js/core/api.js";
import { loadStyles, start } from "./js/core/router.js";
import { installHold } from "./js/kit/hold.js";
import { installTip } from "./js/kit/tip.js";
import { createNetPanel, styles } from "./js/parts/net-panel.js";
installTip();
installHold();

const qs = new URLSearchParams(location.search);
if (qs.get("router") === "1") {
  const pages = document.getElementById("pages");
  pages.replaceChildren();
  start({
    el: pages,
    fallback: "/",
    routes: [{
      path: "/",
      page: async () => ({
        styles,
        async mount(ctx) {
          const appInfo = await ctx.api.get("/api/app");
          const kid = ctx.child();
          const panel = createNetPanel({
            ctx: kid,
            port: 25565,
            local: appInfo.local !== false,
            lanIps: appInfo.lanIps || [],
            vlans: appInfo.vlans || [],
          });
          ctx.el.appendChild(panel.el);
          window.NP = { panel, kid, ctx, appInfo };
        },
      }),
    }],
  });
} else {
  await loadStyles(styles);
  const root = document.getElementById("root");
  const appInfo = await api.get("/api/app");
  const cfg = appInfo.config || {};
  const frps = cfg.frpsAddr ? { addr: cfg.frpsAddr, port: cfg.frpsPort || 7000, tokenSet: !!cfg.frpsTokenSet } : null;
  const panel = createNetPanel({
    port: 25565,
    local: appInfo.local !== false,
    lanIps: appInfo.lanIps || [],
    vlans: appInfo.vlans || [],
    frps,
  });
  root.appendChild(panel.el);
  window.NP = { panel, appInfo };
}
</script></body></html>`;

async function openHarness(t, { theme = "dark", host = true, query = "" } = {}) {
  const page = await t.open("#/", {
    theme,
    host,
    path: "/parts-net-panel.html",
    query,
    setup: async ctx => {
      await ctx.route("**/parts-net-panel.html*", r => r.fulfill({ contentType: "text/html; charset=utf-8", body: HARNESS }));
    },
  });
  await page.waitForFunction(() => !!window.NP);
  return page;
}

module.exports = {
  "向导更新公网地址时保留自建端口输入，实际更换 frps 后更新服务端": async t => {
    const [frps] = scenes("^network/frps$");
    const page = await openScene(t, { ...frps, state: { ...frps.state, platform: "linux", headless: true } }, { lang: "en" });
    const input = await page.waitForSelector(".np-frps-sec input");
    await input.evaluate(el => { el.focus(); el.setSelectionRange(1, 3); });
    const refresh = () => page.evaluate(async () => { await (await import("./js/core/data.js")).appInfo.refresh(); });
    await t.state({ publicHost: "mc.example.invalid" });
    await refresh();
    await page.waitForSelector(".np-direct");
    t.eq(await input.evaluate(el => [document.activeElement === el, el.selectionStart, el.selectionEnd, el.value]),
      [true, 1, 3, "45454"], "配置未变时保留输入和选区");
    await t.state({ stage3: { frps: { addr: "other.example.invalid", port: 7001, tokenSet: true } } });
    await refresh();
    await t.until(async () => await page.textContent(".np-frpp .np-bigaddr-mono") === "other.example.invalid:45454", "实际换地址仍生效");
  },

  "恢复局域网后，进入直连以前发出的网卡请求不能覆盖最新地址": async t => {
    const page = await openScene(t, scenes("^network/linux$")[0]);
    const [first, second] = t.mock.state.stage3.lanIps;
    const hold = t.hold();
    let original;
    await page.route("**/api/net/interfaces", async route => {
      original = route.request();
      await hold.wait;
      await route.fulfill({ json: { ok: true, data: { lanIps: [first], vlans: [] } } });
    }, { times: 1 });
    await page.evaluate(() => dispatchEvent(new Event("focus")));
    await t.until(() => original, "已发起网卡检测");
    const refresh = () => page.evaluate(async () => { await (await import("./js/core/data.js")).appInfo.refresh(); });
    await t.state({ publicHost: "mc.example.invalid" });
    await refresh();
    await page.waitForSelector(".np-direct");
    await t.state({ publicHost: "", stage3: { lanIps: [second] } });
    await refresh();
    await page.waitForSelector(".np-vlan");
    const response = page.waitForResponse(r => r.request() === original);
    hold.open();
    await (await response).finished();
    await page.evaluate(() => new Promise(r => requestAnimationFrame(() => requestAnimationFrame(r))));
    t.eq(await page.textContent(".np-lanp:not(.np-frpp) .np-bigaddr-mono"), second + ":25565", "不再使用旧网卡的结果");
  },

  "广播开关状态回写时保留焦点和虚拟局域网列表": async t => {
    const page = await openHarness(t);
    await page.emulateMedia({ reducedMotion: "reduce" });
    const button = await page.waitForSelector(".np-lanp:not(.np-frpp) .k-sw");
    await button.focus();
    await page.keyboard.press("Space");
    const state = await button.evaluate(el => {
      const list = document.querySelector(".np-vwrap");
      NP.panel.setLanBroadcast(false, "");
      return [el === document.activeElement, list === document.querySelector(".np-vwrap"), el.getAttribute("aria-checked")];
    });
    t.eq(state, [true, true, "false"], "回写同一状态不重建开关和列表");
  },

  "虚拟局域网、节点与已有隧道列表随刷新和搜索更新细条及两端淡出": async t => {
    const vlans = Array.from({ length: 16 }, (_, i) => ({ name: "VLAN " + i, ip: "vlan-" + i }));
    const nodes = Array.from({ length: 24 }, (_, i) => ({ id: 100 + i, name: "节点 " + i, region: 1, udp: i === 0 }));
    const tunnels = Array.from({ length: 12 }, (_, i) => ({
      proxyId: String(200 + i), name: "隧道 " + i, type: "tcp", localPort: 25565,
    }));
    await t.state({ stage3: { vlans }, accounts: { openfrp: { state: "connected", nodes, tunnels } } });
    const page = await openHarness(t);
    const checkScroll = async (wrap, body) => {
      const thumb = await page.waitForSelector(wrap + ".can-down:not(.can-up) > .k-thumb");
      t.ok(await thumb.evaluate(el => el.offsetHeight > 0), body + " 细条有高度");
      await page.$eval(wrap + " > " + body + ".k-scroll-body", el => { el.scrollTop = el.scrollHeight; });
      await page.waitForSelector(wrap + ".can-up:not(.can-down) > .k-thumb");
    };
    const lan = ".np-vlan > .k-scroll";
    const platform = ".np-nbody > .k-scroll";
    await page.waitForSelector(".np-netrow");
    await checkScroll(lan, ".np-vwrap");
    await t.state({ stage3: { vlans: vlans.slice(0, 1) } });
    await page.click('.np-vlh [aria-label="重新检测"]');
    await page.waitForSelector(lan + ".is-fits .np-netrow:only-child");
    t.ok(await page.isHidden(lan + " > .k-thumb"), "只剩一个虚拟局域网时隐藏细条");

    await page.click('.np-vcard[data-via="openfrp"]');
    await page.waitForSelector('.np-nd[data-node="123"]');
    await checkScroll(platform, ".np-nwrap");
    await page.click('[data-nfil="udp"]');
    await page.waitForSelector(platform + ".is-fits .np-nd:only-child");
    t.ok(await page.isHidden(platform + " > .k-thumb"), "按 UDP 筛选到一个节点时隐藏细条");
    await page.click('[data-nfil="all"]');
    await page.waitForSelector(platform + ".can-down:not(.can-up) .np-nd[data-node='123']");

    await page.click('.np-nbar .k-seg-opt[data-value="use"]');
    await page.waitForSelector('.np-trow[data-proxy="211"]');
    await checkScroll(platform, ".np-nwrap");
    await page.fill(".np-nsearch input", "211");
    await page.waitForSelector(platform + ".is-fits .np-trow:only-child");
    t.ok(await page.isHidden(platform + " > .k-thumb"), "搜索到一条隧道时隐藏细条");
  },

  "局域网与自建 frps：VLAN 检测刷新、局域网广播开关、frps 端口校验与代理端锁定": async t => {
    await t.state({ stage3: { lanIps: ["192.168.1.23"], vlans: [], frps: { addr: "frp.example.com", port: 7000, tokenSet: true } } });
    const page = await openHarness(t);

    const overflow = await page.evaluate(() => document.documentElement.scrollHeight > window.innerHeight);
    t.ok(!overflow, "1280x800 下不应出现竖向滚动条");

    // 初始无虚拟局域网时显示左下提示；后端出现 Radmin + ZeroTier 后点刷新即刻出现
    t.ok(await page.evaluate(() => !document.querySelector(".np-vnone").classList.contains("is-gone")), "未检测到 VLAN 时提示可见");
    await t.state({ stage3: { vlans: [{ name: "Radmin VPN", ip: "26.18.4.77" }, { name: "ZeroTier", ip: "10.147.20.3" }] } });
    await page.click('.np-vlh button[aria-label="重新检测"]');
    await t.until(() => page.evaluate(() => document.querySelectorAll(".np-netrow").length === 2), "刷新后应列出 2 条虚拟局域网地址");
    t.ok(await page.evaluate(() => document.querySelector(".np-vnone").classList.contains("is-gone")), "检测到 VLAN 后空提示应隐去");

    // 开启自建 frps，填非法公网端口被 validate() 拦截，填合法 30000 拼出公网地址
    await page.click('.np-frpp .k-sw');
    await page.fill('.np-frps-sec .np-inp', '99999');
    const badRes = await page.evaluate(() => window.NP.panel.validate());
    t.eq(badRes.ok, false, "99999 应被判定为非法公网端口");
    t.ok(await page.evaluate(() => document.querySelector(".np-fmsg").textContent.includes("65535")), "应就地显示端口范围报错");

    await page.fill('.np-frps-sec .np-inp', '30000');
    const okRes = await page.evaluate(() => ({ v: window.NP.panel.validate(), val: window.NP.panel.getValue(), addr: document.querySelector(".np-frpp .np-bigaddr-mono").textContent }));
    t.eq(okRes.v.ok, true, "30000 应校验通过");
    t.eq(okRes.addr, "frp.example.com:30000", "公网联机地址应实时拼接");
    t.eq(okRes.val.tunnel, { provider: "custom", remotePort: 30000 }, "getValue().tunnel 应返回自建 frps 配置");

    // 切到代理端：非局域网卡片灰掉、局域网显示「端口启动后才知道」
    await page.evaluate(() => window.NP.panel.setProxy(true));
    await t.until(() => page.evaluate(() => document.querySelector(".np-bigaddr-unk")?.textContent === "端口启动后才知道"), "代理端应显示端口启动后才知道");
    t.ok(await page.evaluate(() => document.querySelector('[data-via="openfrp"]').classList.contains("is-off")), "代理端应禁用 OpenFrp 卡");
  },

  "OpenFrp 授权连接、节点筛选与已有隧道切换（含 ?refresh=1）": async t => {
    await t.state({ accounts: { openfrp: { state: "none", authDelay: 250, authResult: "ok" } } });
    const page = await openHarness(t);

    await page.click('[data-via="openfrp"]');
    await t.until(() => page.evaluate(() => document.querySelector(".np-kbtn")?.textContent.includes("前往 OpenFrp 授权连接")), "未连接时应显示 OpenFrp 授权按钮");
    await page.click(".np-kbtn");

    // 宿主打开 https://console.openfrp.net/... 授权页，随后自动轮询完成连接并加载节点
    await t.until(() => page.evaluate(() => (window.__host || []).some(x => x.includes("console.openfrp.net"))), "应通过宿主打开 OpenFrp 官方授权地址");
    await t.until(() => page.evaluate(() => document.querySelectorAll(".np-nd").length >= 2), "授权完成后应自动加载 OpenFrp 节点卡片");

    // 默认隐藏满载/离线/无权限（mock 共 5 个节点，仅 2 个可用）
    t.eq(await page.evaluate(() => document.querySelectorAll(".np-nd").length), 2, "默认只展示可用节点");
    await page.click('[data-ck="full"]');
    await t.until(() => page.evaluate(() => document.querySelectorAll(".np-nd").length === 3), "勾选满载后应多出满载节点");

    // 选中节点 #12
    await page.click('.np-nd[data-node="12"]');
    const picked = await page.evaluate(() => window.NP.panel.getValue());
    t.eq(picked.tunnel, { provider: "openfrp", node: 12 }, "选中 #12 节点后 getValue 应给出 node: 12");

    // 点手动刷新按钮应向后端带 ?refresh=1
    await page.click('.np-nbar button[aria-label="刷新节点列表"]');
    await t.until(() => !!t.mock.state.accounts.lastRefresh.openfrp.nodes, "点击刷新节点列表应传 ?refresh=1");

    // 切到「已有隧道」：TCP 25565 可选，UDP 24454 禁用
    await page.click('.np-nbar .k-seg button:nth-of-type(2)');
    await t.until(() => page.evaluate(() => document.querySelectorAll(".np-trow").length === 2), "已有隧道应列出 2 条");
    const rowStates = await page.evaluate(() => [...document.querySelectorAll(".np-trow")].map(r => [r.dataset.proxy, r.classList.contains("is-off")]));
    t.eq(rowStates, [["203117", false], ["203150", true]], "TCP 同端口可选、UDP 隧道禁用");
    await page.click('.np-trow[data-proxy="203117"]');
    t.eq(await page.evaluate(() => window.NP.panel.getValue().tunnel), { provider: "openfrp", proxyId: "203117" }, "选中已有隧道后应返回 proxyId");
  },

  "樱花穿透密钥连接、公开招人过滤与局域网只读提示（浅色主题）": async t => {
    await t.state({ accounts: { natfrp: { state: "none" } } });
    const page = await openHarness(t, { theme: "light" });

    await page.click('[data-via="natfrp"]');
    await t.until(() => page.evaluate(() => !!document.querySelector('.np-keyrow input[type="password"]')), "未连接樱花时应展示访问密钥框");
    t.ok((await page.getAttribute(".np-keyb .k-sw", "data-tip")).endsWith("若关闭此项，当前隧道仍可正常使用（凭据随隧道单独保存），密钥只保留到 MineDeck 退出，重启后新建隧道时需重新输入。"), "「记住密钥」关掉以后的说明");

    // 空密钥点连接应拦截不提交（aria-disabled 拦停态按钮需 force 点击，同用户真实点击）
    await page.click(".np-kbtn", { force: true });
    t.ok(await page.evaluate(() => document.querySelector('.np-keyrow input').classList.contains("is-bad")), "空密钥点连接应标红拦截");

    // 粘贴密钥连接成功后自动加载樱花节点
    await page.fill('.np-keyrow input[type="password"]', "sakura-demo-access-key");
    await page.click(".np-kbtn");
    await t.until(() => page.evaluate(() => document.querySelectorAll(".np-nd").length >= 2), "连接樱花后应加载节点列表");

    // 先选非公开节点 #5，再打开「公开招人」开关：应取消 #5 选中并把 #5 灰掉，再选公开游戏节点 #9
    await page.click('.np-nd[data-node="5"]');
    t.eq(await page.evaluate(() => window.NP.panel.getValue().tunnel), { provider: "natfrp", node: 5 }, "应能选中普通节点 #5");
    await page.click(".np-pub-wrap .k-sw");
    await t.until(() => page.evaluate(() => document.querySelector('.np-nd[data-node="5"]').classList.contains("is-off")), "开启公开招人后非公开节点应置灰");
    t.eq(await page.evaluate(() => window.NP.panel.getValue().tunnel), null, "开启公开招人后原非公开节点选择应清空");

    await page.click('.np-nd[data-node="9"]');
    t.eq(await page.evaluate(() => window.NP.panel.getValue().tunnel), { provider: "natfrp", node: 9, publicGame: true }, "公开招人下选中公开游戏节点应带 publicGame: true");

    // 局域网浏览器只读态（local: false）：pick 模式下三种穿透均灰掉锁定且 getValue().tunnel === null
    await t.state({ local: false, stage3: { lanIps: [], vlans: [], frps: { addr: "frp.example.com", port: 7000, tokenSet: true } } });
    const lanPage = await openHarness(t, { theme: "dark" });
    const lanLock = await lanPage.evaluate(() => ({
      ofOff: document.querySelector('[data-via="openfrp"]').classList.contains("is-off"),
      nfOff: document.querySelector('[data-via="natfrp"]').classList.contains("is-off"),
      frpsOff: document.querySelector(".np-frpp").classList.contains("is-off"),
      lanPlaceholder: document.querySelector(".np-bigaddr .np-bigaddr-ph")?.textContent || "",
      has127: document.body.textContent.includes("127.0.0.1"),
      val: window.NP.panel.getValue(),
    }));
    t.eq(lanLock.ofOff, true, "局域网下 OpenFrp 卡应置灰锁定");
    t.eq(lanLock.nfOff, true, "局域网下樱花穿透卡应置灰锁定");
    t.eq(lanLock.frpsOff, true, "局域网下自建 frps 应置灰锁定");
    t.eq(lanLock.lanPlaceholder, "未检测到局域网地址", "无局域网 IP 时应显示未检测到局域网地址");
    t.eq(lanLock.has127, false, "无局域网 IP 时不应编造 127.0.0.1");
    t.eq(lanLock.val.tunnel, null, "局域网下 getValue().tunnel 应为 null");
    await lanPage.click('[data-via="openfrp"]');
    t.eq(await lanPage.evaluate(() => window.NP.panel.getValue().via), "lan", "局域网下点击灰掉的穿透卡不应切换");
  },

  "复审回归：getWhy 原因、已有隧道失败态重试、樱花空说明不编造": async t => {
    t.allowErrors = true;
    await t.state({
      local: true,
      accounts: {
        openfrp: { state: "connected", tunnelsFail: true },
        natfrp: {
          state: "connected",
          nodes: [
            { id: 77, name: "香港无说明节点", host: "hk.example.com", vip: false, allowGame: true, online: true, full: false, description: "" },
          ],
        },
      },
    });
    const page = await openHarness(t);

    // OpenFrp：未选节点时 getWhy 返回「请先选择节点」
    await page.click('[data-via="openfrp"]');
    await t.until(() => page.evaluate(() => document.querySelectorAll(".np-nd").length >= 1), "OpenFrp 节点应加载");
    t.eq(await page.evaluate(() => window.NP.panel.getWhy()), "请先选择节点", "未选节点时 getWhy 应返回请先选择节点");

    // 切到「已有隧道」：tunnelsFail 时应展示错误态（而非「没有匹配的隧道」），并支持重试恢复
    await page.click('.np-nbar .k-seg button:nth-of-type(2)');
    await t.until(() => page.evaluate(() => !!document.querySelector(".k-state")), "隧道列表失败时应展示错误态而非空态");
    t.eq(await page.evaluate(() => window.NP.panel.getWhy()), "请先选择隧道", "未选已有隧道时 getWhy 应返回请先选择隧道");
    await t.state({ accounts: { openfrp: { tunnelsFail: false } } });
    await page.click(".k-state .k-btn");
    await t.until(() => page.evaluate(() => document.querySelectorAll(".np-trow").length >= 1), "点击重试后应恢复隧道列表");

    // 切到樱花穿透：空说明节点不应编造「通用穿透节点」
    await page.click('[data-via="natfrp"]');
    await t.until(() => page.evaluate(() => !!document.querySelector('.np-nd[data-node="77"]')), "樱花节点应加载");
    const descText = await page.textContent('.np-nd[data-node="77"] .np-nd-desc');
    t.ok(!descText.includes("通用穿透节点"), "樱花空说明节点不应补「通用穿透节点」：" + descText);
  },

  "经路由 styles 加载且 opts.ctx 结束自动停止 focus 监听与轮询": async t => {
    await t.state({ stage3: { lanIps: ["192.168.1.23"], vlans: [] } });
    const page = await openHarness(t, { query: "?router=1" });

    // 验证路由按 export const styles 自动注入了 /styles/parts/net-panel.css
    const hasSheet = await page.evaluate(() => [...document.querySelectorAll('link[rel="stylesheet"]')].some(l => l.href.endsWith("/styles/parts/net-panel.css")));
    t.ok(hasSheet, "router 应加载 /styles/parts/net-panel.css");

    // 先确认 child ctx 存活期间 window focus 会触发 /api/net/interfaces
    let ifaceReqs = 0;
    page.on("request", req => {
      if (new URL(req.url()).pathname === "/api/net/interfaces") ifaceReqs++;
    });
    await page.evaluate(() => window.dispatchEvent(new Event("focus")));
    await t.until(() => ifaceReqs >= 1, "ctx 存活时 window focus 应触发网卡刷新");

    // 仅结束子生命周期 kid.end()（不手动调 panel.destroy()），再触发 focus 并等待，确认不再发请求
    await page.evaluate(() => window.NP.kid.end());
    const afterEnd = ifaceReqs;
    await page.evaluate(() => window.dispatchEvent(new Event("focus")));
    await page.waitForTimeout(300);
    t.eq(ifaceReqs, afterEnd, "opts.ctx 结束后不应再响应 window focus 发起 /api/net/interfaces");
  },

  "联机面板·公网地址判断（core/public-host.js）：公网域名、私网 IP、CGNAT、IPv6 ULA、单个名字各算各的": async t => {
    const page = await openHarness(t);
    const r = await page.evaluate(async () => {
      const m = await import("./js/core/public-host.js");
      const cases = [
        ["mc.example.com", true], ["203.0.113.10", true], ["8.8.8.8", true],
        ["192.168.1.5", false], ["10.0.0.5", false], ["172.16.3.21", false], ["172.31.255.255", false], ["172.15.0.1", true],
        ["100.64.0.1", false], ["100.127.255.254", false], ["100.128.0.1", true],
        ["127.0.0.1", false], ["169.254.1.1", false], ["0.0.0.0", false],
        ["nas.local", false], ["printer.lan", false], ["host.home.arpa", false], ["svc.internal", false], ["localhost", false],
        ["myhost", false], ["", false],
        ["2001:db8::1", true], ["::1", false], ["0:0:0:0:0:0:0:1", false],
        ["fc00::1", false], ["fdff::1", false], ["fe80::1", false], ["febf::1", false], ["fec0::1", true],
        ["[2001:db8::1]", true], // 带方括号的 IPv6 也认
      ];
      return {
        hosts: cases.map(([h, want]) => ({ h, got: m.isPublicHost(h), want })),
        hp: [
          [m.hostPort("mc.example.com", 25565), "mc.example.com:25565"],
          [m.hostPort("2001:db8::1", 25565), "[2001:db8::1]:25565"],
          [m.hostPort("[2001:db8::1]", 25565), "[2001:db8::1]:25565"],
          [m.hostPort("mc.example.com", ""), "mc.example.com"],
        ],
      };
    });
    for (const { h, got, want } of r.hosts) t.eq(got, want, `isPublicHost(${JSON.stringify(h)})`);
    for (const [got, want] of r.hp) t.eq(got, want, "hostPort 拼地址（IPv6 加方括号）");
  },

  "自建 frps 还没配置时：开关那一行只变淡一档，不叠成两成": async t => {
    const page = await openHarness(t, { theme: "dark" });
    await page.waitForSelector(".np-frpp.is-off .np-lh .k-sw-row.is-disabled");
    const got = await page.evaluate(() => {
      const lbl = document.querySelector(".np-frpp .np-lh .k-sw-lbl");
      let op = 1;
      for (let p = lbl; p && p !== document.body; p = p.parentElement) op *= parseFloat(getComputedStyle(p).opacity);
      return {
        name: lbl.textContent,
        op: Math.round(op * 100) / 100,
        one: parseFloat(getComputedStyle(document.documentElement).getPropertyValue("--op-disabled")),
      };
    });
    t.eq(got.name, "自建 frps", "量的是自建 frps 那个开关的名字");
    t.eq(got.op, got.one, "这一行合起来的透明度应是「不可用」那一档，不是两层叠出来的");
  },
};
