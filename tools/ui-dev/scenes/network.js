"use strict";

// 直接恢复到原版向导最后一步。跨步骤及提交另由新建向导用例验证。
async function resume(ctx) {
  await ctx.addInitScript(() => {
    sessionStorage.setItem("md_s3_handoff", JSON.stringify({ pending: {
      route: "/new", state: { stepId: "net", core: "vanilla", mc: "1.21.4", port: "25565", portTouched: true, eula: true },
    } }));
  });
}

const state = { tunnels: [], local: true, stage3: { vlans: [] } };
const net = { hash: "#/new", root: ".s3-page", ready: ".np-vias", options: { setup: resume }, state };
const linux = { ...state, headless: true, platform: "linux" };
const frps = { ...state, stage3: { frps: { addr: "relay.example.invalid", port: 7000, tokenSet: true } } };
const nodeData = [
  { selector: ".np-nd-name, .np-nd-desc", attr: "text", reason: "节点名、说明由平台提供" },
  { selector: ".np-nd:not(.is-off)", attr: "data-tip", reason: "可用节点的悬停显示编号、原名及平台说明" },
  { selector: ".np-trow-name", attr: "text", reason: "隧道名由平台提供" },
  { selector: ".np-trow", text: ["宿迁电信", "镇江多线", "节点甲", "平台原话", "来自平台 {port}"], reason: "节点名、封禁原因由平台提供，作为参数插进译文" },
];
const tags = [
  { id: 11, region: 2, name: "A", udp: true, https: true, bandwidth: 100, bandwidthMul: 1.5, extAddress: true, needRealname: true },
  { id: 12, region: 2, name: "B", bandwidth: 2000 },
  { id: 13, region: 2, name: "C", tier: "other", block: "tier" },
];
const example = { name: "Alex", group: "Normal" };
const online = { state: "connected", overview: example };
const clickTab = async (p, provider) => p.click(`.np-vcard[data-via="${provider}"]`);
const useExisting = async p => p.click('.np-nbar [data-value="use"]');

function platform(name, provider, account, ready, act, setup) {
  return {
    ...net, name, state: { ...state, accounts: { [provider]: account } }, allow: nodeData,
    options: setup ? { setup: async ctx => { await resume(ctx); await setup(ctx); } } : net.options,
    before(t) { if (account.readFail || account.tunnelsFail) t.allowStatus(502, 409); },
    async act(page, t) {
      await clickTab(page, provider);
      await page.waitForSelector(ready);
      if (act) await act(page, t);
    },
  };
}

async function showBlocked(p) {
  for (const key of ["full", "off", "perm"]) await p.click(`[data-ck="${key}"]`);
  await p.waitForSelector(".np-nd.is-off");
}

const existing = async p => {
  await useExisting(p);
  await p.waitForSelector(".np-trow");
};

const tunnelCases = [
  { proxyId: "71", name: "游戏", type: "tcp", localPort: 25565, nodeName: "节点甲" },
  { proxyId: "72", name: "No reason", type: "tcp", localPort: 25565, banned: "已被平台封禁" },
  { proxyId: "73", name: "Reason", type: "tcp", localPort: 25565, banned: "来自平台 {port}", bannedReason: "来自平台 {port}" },
  { proxyId: "74", name: "Masked", type: "tcp", localPort: 25565, banned: "See （网址已略去）",
    bannedReason: "See （网址已略去）", bannedReasonMsg: { id: "network.failure.removedURL", args: {
      before: "See ", hidden: { id: "network.failure.hidden" }, after: "",
    } } },
  { proxyId: "75", name: "UDP", type: "udp", localPort: 24454 },
  { proxyId: "76", name: "Port", type: "tcp", nodeId: 12345, localPort: 25566 },
  { proxyId: "77", name: "HTTP", type: "http", localPort: 80 },
  { proxyId: "78", name: "Unknown", type: "", localPort: 25565 },
];

const server = "生存服 · 朋友";
const bound = { id: "game", name: "game", platformName: "Alpha", provider: "openfrp", purpose: "game", proxyId: "42",
  nodeId: 12, nodeName: "East", boundInstance: server, running: true, online: true, autoStart: true, publicAddr: "play.example.invalid:23456" };

// 从新建页进入详情，使用此前加载的真实词包。详情页首次进入时的声明由详情页用例验证。
function manage(name, changes, ready, act) {
  return {
    hash: "#/new", name, state: { ...state, ...changes }, ready: ".s3-vrow.is-on", root: ".np-root",
    allow: nodeData,
    async act(page) {
      await page.evaluate(hash => { location.hash = hash; }, "/inst/" + encodeURIComponent(server) + "/net");
      await page.waitForSelector(ready);
      if (act) await act(page);
    },
  };
}

module.exports = [
  { ...net, name: "lan", ready: ".np-lanp" },
  { ...net, name: "linux", state: linux, ready: ".np-pubhint" },
  { ...net, name: "empty", state: { ...state, stage3: { lanIps: [], vlans: [] } }, ready: ".np-bigaddr-ph" },
  { ...net, name: "remote", state: { ...state, local: false }, ready: ".np-vcard.is-off" },
  { ...net, name: "vlan", state: { ...state, stage3: { vlans: [
    { name: "VPN", ip: "vpn.example.invalid" }, { name: "Test LAN", ip: "lan.example.invalid" },
  ] } }, ready: ".np-netrow" },
  { ...net, name: "direct", state: { ...linux, publicHost: "mc.example.invalid" }, ready: ".np-direct" },
  { ...net, name: "frps", state: frps, async act(p) {
    await p.click(".np-frpp .k-sw");
    await p.fill(".np-frps-sec input", "45454");
  } },
  { ...net, name: "frps-invalid", state: frps, async act(p) {
    await p.click(".np-frpp .k-sw");
    await p.fill(".np-frps-sec input", "65536");
    await p.press(".wbtn-next", "Enter");
    await p.waitForSelector(".np-inp.is-bad");
  } },
  platform("account", "openfrp", { state: "none" }, ".np-auth-row"),
  platform("requesting", "openfrp", { state: "none" }, ".np-auth-row", async (p, t) => {
    // 由仿真后端扣住授权请求。在浏览器里拦着不回的话，用例收尾解除拦截时请求会被放行，页面拿到授权地址就去打开真的平台网站。
    await t.state({ holdReq: "POST /api/accounts/openfrp/authorize" });
    await p.click(".np-auth-row .np-kbtn");
    await p.waitForSelector(".np-kbtn:disabled");
  }),
  platform("pending", "openfrp", { state: "pending" }, ".np-auth-row .k-btn"),
  platform("timeout", "openfrp", { state: "none", reason: "authTimeout", lastError: "授权已超时，请重新授权",
    lastErrorMsg: { id: "network.open.timeout" } }, ".np-auth-err"),
  { ...platform("legacy", "openfrp", { state: "none", lastError: "原平台返回的说明" }, ".np-auth-err"),
    allow: [{ selector: ".np-auth-err", attr: "text", reason: "旧后端没有 lastErrorMsg，按原文显示" }] },
  platform("key", "natfrp", { state: "none" }, ".np-keyrow"),
  { ...platform("key-linux", "natfrp", {}, ".np-keyrow"), state: linux },
  { ...platform("key-mac", "natfrp", {}, ".np-keyrow"), state: { ...state, platform: "darwin" } },
  platform("key-failed", "natfrp", { state: "none", keyReject: true }, ".np-keyrow", async (p, t) => {
    t.allowStatus(400);
    await p.fill(".np-keyrow input", "mock");
    await p.click(".np-keyrow .np-kbtn");
    await p.waitForSelector(".np-auth-err:not(:empty)");
  }),
  platform("unreadable", "natfrp", { state: "unreadable", reason: "expired", lastError: "樱花穿透访问密钥无效或已重置，请重新连接",
    lastErrorMsg: { id: "network.credentials.sakuraExpired" } }, ".np-auth-err"),
  platform("nodes", "openfrp", online, ".np-nd"),
  platform("tags", "openfrp", { ...online, nodes: tags }, ".np-nd", async p => {
    await p.click('[data-ck="perm"]');
    await p.waitForSelector('[data-node="13"]');
  }),
  platform("blocked", "openfrp", online, ".np-nd", showBlocked),
  platform("no-nodes", "openfrp", { ...online, nodes: [] }, ".np-empty"),
  platform("loading", "openfrp", online, ".np-nlist .k-skel-wrap", null,
    ctx => ctx.route("**/api/accounts/openfrp/nodes*", () => {})),
  platform("failed", "openfrp", { ...online, readFail: "network" }, ".np-nlist .k-state"),
  platform("retry", "openfrp", { ...online, readFail: "platform" }, ".np-nlist .k-state", async (p, t) => {
    await t.state({ accounts: { openfrp: { readFail: "" } } });
    await p.click(".np-nlist .k-state .k-btn");
    await p.waitForSelector(".np-nd");
  }),
  platform("legacy-tunnels", "natfrp", online, ".np-nd", existing, ctx =>
    ctx.route("**/api/accounts/natfrp/tunnels*", route => route.fulfill({ json: { ok: true, data: {
      provider: "natfrp", tunnels: [
        { proxyId: "1", name: "A", type: "tcp", localPort: 25565, banned: "已被平台封禁" },
        { proxyId: "2", name: "B", type: "tcp", localPort: 25565, banned: "平台原话" },
      ],
    } } }))),
  platform("tunnels", "openfrp", online, ".np-nd", existing),
  platform("no-tunnels", "natfrp", { ...online, tunnels: [] }, ".np-nd", async p => {
    await useExisting(p);
    await p.waitForSelector(".np-empty");
  }),
  platform("tunnel-error", "natfrp", { ...online, tunnelsFail: true }, ".np-nd", async p => {
    await useExisting(p);
    await p.waitForSelector(".np-nlist .k-state");
  }),
  platform("sakura", "natfrp", online, ".np-nd", async p => {
    await p.click(".np-pub-wrap .k-sw");
    await showBlocked(p);
  }),
  platform("banned", "natfrp", { ...online, tunnels: tunnelCases }, ".np-nd", existing),
  manage("manage-lan", {}, ".np-lanp"),
  manage("manage-frps", frps, ".np-fsrv .mono"),
  manage("manage-remote", { local: false }, ".np-vias", async p => {
    await clickTab(p, "openfrp");
    await p.waitForSelector(".np-nph");
  }),
  manage("manage-nodes", { accounts: { openfrp: online } }, ".np-vias", async p => {
    await clickTab(p, "openfrp");
    await p.waitForSelector(".np-nd");
  }),
  // 换节点时，隧道现在所在的节点灰着，标签和悬停写明原因。
  manage("manage-swap", { accounts: { openfrp: online }, tunnels: [bound] }, ".nt-bound", async p => {
    await p.click(".nt-card-acts .k-btn");
    await p.waitForSelector('[data-node="12"].is-off');
  }),
];
