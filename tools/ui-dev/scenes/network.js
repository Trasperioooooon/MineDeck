"use strict";

const net = {
  hash: "#/inst/" + encodeURIComponent("生存服 · 朋友") + "/net",
  root: ".np-root", ready: ".np-vias", tables: ["联机", "详情与诊断"],
  samples: [[".np-ngh-cnt", "network.nodes.available", "2 个可用", { count: "2" }]],
  state: { tunnels: [], local: true, stage3: { vlans: [] } },
};
const tags = { ...net, state: { ...net.state, accounts: { openfrp: {
  state: "connected",
  nodes: [
    { id: 11, region: 2, name: "A", udp: true, https: true, bandwidth: 100, extAddress: true, needRealname: true },
    { id: 12, region: 2, name: "B" },
    { id: 13, region: 2, name: "C", tier: "other", block: "tier" },
  ],
} } } };
const open = { ...net, state: { ...net.state, accounts: { openfrp: { state: "connected" } } } };
async function nodes(page) {
  await page.click('.np-vcard[data-via="openfrp"]');
  await page.waitForSelector(".np-nd");
}
module.exports = [
  { ...net, name: "lan", ready: ".np-lanp" },
  { ...net, name: "linux", state: { ...net.state, headless: true, platform: "linux" },
    ready: ".np-pubhint", samples: [
      [".np-pubhint", "network.address.cloud", "云服务器可在「设置 → 内网穿透」中填写公网地址", { link: { node: "button" } }],
    ] },
  { ...net, name: "account", async act(page) {
    await page.click('.np-vcard[data-via="openfrp"]');
    await page.waitForSelector(".np-auth-row");
  } },
  { ...open, name: "nodes", act: nodes },
  { ...tags, name: "tags", act: nodes },
  { ...net, name: "vlan", state: { ...net.state, stage3: { vlans: [{ name: "VPN", ip: "vpn.example.invalid" }] } },
    ready: ".np-netrow" },
  { ...net, name: "direct", state: { ...net.state, headless: true, platform: "linux", publicHost: "mc.example.invalid" },
    ready: ".np-direct" },
  { ...open, name: "tunnels", async act(page) {
    await nodes(page);
    await page.click('.np-nbar [data-value="use"]');
    await page.waitForSelector(".np-trow");
  } },
];
