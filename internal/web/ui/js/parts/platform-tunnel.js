// 联机页只选游戏隧道，设置页也能把 UDP 隧道绑定为语音隧道。
import { msgText, tr } from "../core/dom.js";

export function platformTunnelBlock(t, allowVoice = false) {
  if (t.banned) {
    // 旧响应只有 banned，缺少原因时用通用结论，避免把结论重复显示为原因。
    const reason = t.bannedReason ?? (t.banned === "已被平台封禁" ? "" : t.banned);
    return reason
      ? tr("network.nodes.occupied", "这条隧道已被平台封禁：{reason}", { reason: msgText(t.bannedReasonMsg, reason) })
      : msgText(t.bannedMsg, tr("network.nodes.banned", "这条隧道已被平台封禁"));
  }
  const proto = String(t.type || "").toLowerCase();
  if (proto === "tcp" || (proto === "udp" && allowVoice)) return "";
  if (proto === "udp") return tr("network.nodes.udp", "此为 UDP 隧道（通常用于语音），游戏联机需使用 TCP 隧道；语音隧道可在创建服务器后于「联机」页添加");
  return proto ? tr("network.nodes.protocol", "此为 {protocol} 隧道，游戏联机需使用 TCP 隧道", { protocol: proto.toUpperCase() }) : tr("network.nodes.noProtocol", "游戏联机需使用 TCP 隧道");
}
