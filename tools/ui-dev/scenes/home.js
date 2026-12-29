"use strict";

const home = { hash: "#/", root: ".hm-page", tables: ["首页"] };
const empty = [".hm-hero-tip", "home.empty", "点击底部导航栏的开始创建服务器，或者……探索一下本应用？", { icon: { node: "button" } }];
const instances = ["running", "starting", "stopped", "stopped"].map((status, i) => ({
  name: "Vanilla " + (i + 1), core: "vanilla", kind: "game", mc: "1.21.4",
  port: 25565 + i, status, onlineCount: i ? 0 : 12, maxPlayers: 20, uptimeSec: 123,
  startStep: "world", createdAt: "2026-05-01", lastStartedAt: "2026-05-30",
}));
const cards = {
  ...home, ready: ".hm-lc", state: { instances, tunnels: [] },
  samples: [
    [".hm-chip", "home.running", "1台运行中", { count: { node: "b" } }],
    [".hm-chip", "home.online", "12人在线", { count: { node: "b" } }],
    [".hm-chip", "home.servers", "4台服务器", { count: { node: "b" } }],
  ],
};

module.exports = [
  { ...home, name: "empty", state: { empty: true }, ready: ".hm-hero", samples: [empty] },
  { ...cards, name: "cards" },
  { ...cards, name: "search", async act(page) {
    await page.fill(".hm-find-in", "zzz");
    await page.waitForSelector(".hm-no-match");
  } },
  { ...cards, name: "broken", state: { ...cards.state,
    brokenInstances: [{ id: "broken", folder: "demo", reason: "JSON" }],
  }, ready: ".hm-rc.is-broken" },
  { ...cards, name: "long", state: { ...cards.state,
    instances: instances.map((s, i) => i === 1 || i === 3 ? { ...s, name: "Vanilla".repeat(8) + i } : s),
  } },
];
