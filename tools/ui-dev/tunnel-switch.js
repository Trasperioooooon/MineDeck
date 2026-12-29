// 试连独立于页面和任务查询。测试可控制何时上线、启动或提交是否失败。
"use strict";

function startSwitch(state, old, b, frpsAddr) {
  const s4 = state.stage4;
  const id = "task-tunnel-move-" + ++s4.moveSeq;
  s4.lastSwitch = { ...b, id: old.id, taskId: id };
  const custom = b.provider === "custom";
  const inst = old.boundInstance;
  const steps = [
    { name: custom ? "准备自建 frps 隧道" : b.proxyId ? "导入已有隧道" : "创建新隧道", status: "done" },
    { name: "启动并验证连接", status: "running" },
    { name: "切换并清理旧隧道", status: "pending" },
  ];
  const task = { id, title: "切换游戏隧道", kind: "tunnel-move", inst, steps, log: [], warnings: [], ended: false };
  state.taskList.push(task);
  const fail = (message, step = 1) => {
    steps[step].status = "error";
    Object.assign(task, { ended: true, error: message });
    return id;
  };
  const same = t => t.boundInstance === inst;
  const linked = t => !t.serverAddr && !Number(t.serverPort);
  const voice = state.tunnels.filter(t => same(t) && t.purpose === "voice" && t.provider === old.provider &&
    (custom || (linked(old) && linked(t) && t.remotePort === old.remotePort)));
  let next = state.tunnels.find(t => t.id === b.targetId);
  const port = state.instances.find(i => i.name === inst)?.port || 25565;
  if (!next) {
    const acct = state.accounts[b.provider];
    const pt = b.proxyId && acct?.tunnels.find(t => t.proxyId === b.proxyId);
    if (b.proxyId && !pt) return fail("平台上没有这条隧道", 0);
    next = { id: "tun" + ++state.accounts.localSeq, name: inst + "-" + b.provider, boundInstance: inst,
      provider: b.provider, purpose: "game", running: false, autoStart: false };
    if (custom) {
      Object.assign(next, { localPort: port, remotePort: b.remotePort, proto: "tcp" });
    } else {
      const proxyId = pt ? pt.proxyId : String(++acct.seq);
      const node = acct.nodes.find(n => n.id === (pt?.nodeId || b.node));
      Object.assign(next, { proxyId, hasCredential: true, nodeId: node?.id, nodeName: node?.name,
        publicAddr: pt?.address || "node.example.com:30001", switchFrom: old.id });
      if (!pt) acct.tunnels.push({ proxyId, name: next.name, type: "tcp", localPort: port, nodeId: b.node, address: next.publicAddr });
    }
    state.tunnels.push(next);
  }
  if (!same(next) || next.switchTask || next.running || next.provider !== b.provider) return fail("隧道状态已改变，请重试", 0);
  const before = { remotePort: next.remotePort, localPort: next.localPort, autoStart: next.autoStart };
  if (custom) Object.assign(next, { localPort: port, remotePort: b.remotePort });
  Object.assign(next, { running: true, switchTask: id, autoStart: false, online: false, lastError: "" });
  const failure = s4.switchFailure;
  if (failure === "start") next.lastError = "新隧道启动失败，已保留原隧道";
  const commit = () => {
    next.switchTask = "";
    if (!same(next)) return fail("隧道状态已改变，请重试");
    if (next.lastError || !next.running || !same(old) || voice.some(v => !same(v)) || failure) {
      Object.assign(next, before, { running: false, online: false });
      return fail(next.lastError || "切换期间隧道配置或绑定已被修改，已中止切换并保留原隧道，请刷新后重试");
    }
    Object.assign(next, { online: true, autoStart: custom || before.autoStart, switchFrom: "" });
    if (custom) next.publicAddr = frpsAddr(state, next);
    for (const t of [old, ...voice]) Object.assign(t, { running: false, online: false, autoStart: false, boundInstance: "" });
    if (voice.length) task.warnings.push({ kind: "voice-unbound", title: custom
      ? "原平台语音隧道已停止并解除本机绑定，如需语音请在下方重新开启"
      : "原自建 frps 的语音隧道已停止并解除绑定，如需语音请在此处重新开启。" });
    for (const step of steps) step.status = "done";
    Object.assign(task, { ended: true, result: next.publicAddr });
  };
  setTimeout(commit, next.addrDelay ?? s4.switchDelay ?? 900).unref();
  return id;
}

module.exports = { startSwitch };
