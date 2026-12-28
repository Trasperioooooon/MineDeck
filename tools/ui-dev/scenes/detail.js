"use strict";

const inst = "生存服 · 朋友";
const long = "Vanilla".repeat(10);
const detail = { hash: "#/inst/" + encodeURIComponent(inst) + "/console", ready: ".in-out",
  root: ".in-page", tables: ["详情与诊断", "首页"] };
module.exports = [
  { ...detail, name: "running" },
  { ...detail, name: "long", hash: "#/inst/" + long + "/console", state: {
    instances: [{ name: long, status: "running", core: "vanilla", kind: "game", port: 25565, mc: "1.21.4" }],
  } },
  { ...detail, name: "recovered", ready: ".in-dg[data-case]",
    state: { stage4: { active: true, diag: { [inst]: { findings: [], crashed: false, lines: 5 } } },
      cases: { list: { [inst]: [{ state: "fixed", fixedAt: "2026-06-01T11:55:00Z" }] } } } },
  { ...detail, name: "port", ready: ".in-ntc .k-btn", state: {
    inst: { name: inst, status: "stopped", lastStartError: "端口被占用", startPortBusy: { port: 25565, suggest: 25568 } },
  }, samples: [[".in-ntc .k-btn", "detail.suggest", "改为 25568 并启动", { port: "25568" }]] },
  { ...detail, name: "stopped", state: { inst: { name: inst, status: "stopped" }, tunnels: [] } },
  { ...detail, name: "starting", samples: [[".in-boot-sec", "detail.bootSeconds", "123 秒", { seconds: "123" }]], state: { inst: { name: inst, status: "starting", startStep: "world", uptimeSec: 123 } } },
  { ...detail, name: "ipv6", hash: "#/inst/" + encodeURIComponent(inst) + "/net", ready: ".np-root", root: ".in-head", state: { tunnels: [{ id: "game", name: "game", provider: "custom", boundInstance: inst,
    purpose: "game", running: true, online: true, publicAddr: "[2001:db8:abcd:1234:4567:89ab:cdef:1234]:25565" }] } },
  { ...detail, name: "world", hash: "#/inst/" + encodeURIComponent(inst) + "/world/backups", ready: ".in-sub.is-on", root: ".in-snav" },
  { ...detail, name: "settings", hash: "#/inst/" + encodeURIComponent(inst) + "/settings/jvm", ready: ".st-jv-mem" },
  { ...detail, name: "net", hash: "#/inst/" + encodeURIComponent(inst) + "/net", ready: ".np-root" },
];
