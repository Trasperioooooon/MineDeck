// 页面在当前客户端、当前服务器上有没有。设置页的分类、服务器页左侧的标签和 AI 助手的引导卡都看这一份：
// 各判各的会对不上，引导卡给出「前往」，点进去却被那一页转到别处。
// 后端生成引导时另有一份只看系统和核心的判断（internal/assistant/guide_access.go），
// 两边都和 tools/ui-dev/tests/guide-pages.json 对，改条件时三处一起改。

import { appInfo, servers } from "./data.js";
import { cloudEligible, env } from "./env.js";

const COMPANION_CORES = new Set(["forge", "neoforge"]);
const MUSIC_CORES = new Set(["forge", "neoforge", "mohist"]);

/** 设置里的这一类现在出不出现。程序信息还没到时窗口版先留着「云服务器」，到了以后设置页会再判断一次。 */
export function settingsSecVisible(id) {
  return id !== "cloud" || (appInfo.value ? cloudEligible() : env.isWindow && !env.isMac);
}

/** 这台服务器有哪些页面，写成「标签」或「标签/子页」。 */
export function instPages(inst) {
  const core = inst.core || "", proxy = inst.kind === "proxy";
  return [
    "console",
    !proxy && "players",
    "net",
    !proxy && "world/backups",
    !proxy && "world/map",
    core !== "vanilla" && "addons",
    "tasks",
    "files",
    !proxy && "settings/common",
    "settings/jvm",
    proxy ? "settings/proxy" : "settings/raw",
    !proxy && "ext/gameai",
    COMPANION_CORES.has(core) && "ext/companion",
    // 旧后端没有采集能力字段，沿用原先的入口范围。
    MUSIC_CORES.has(core) && !env.isLinux && (appInfo.value?.musicCapture ?? !env.isMac) && "ext/music",
  ].filter(Boolean);
}

/** 引导的目标页现在打不开的原因。打得开，或者服务器列表还没取到、没法判断时回空串。 */
export function guideBlocked(target, name) {
  if (target === "settings.cloud") return settingsSecVisible("cloud") ? "" : "云服务器仅在本机的 Windows 窗口中提供";
  if (!target.startsWith("instance.") || !Array.isArray(servers.value)) return "";
  const inst = servers.value.find(s => s.name === name);
  if (!inst) return "服务器不存在，可能已改名或删除";
  const page = target.slice("instance.".length).replaceAll(".", "/");
  if (instPages(inst).includes(page)) return "";
  if (page === "settings/proxy") return "仅代理端提供「代理配置」";
  if (inst.kind === "proxy") return "代理端没有此页面";
  if (page === "addons") return "原版服务器不能安装模组或插件";
  if (page === "ext/companion") return "AI 伙伴仅支持 NeoForge 和 Forge 服务器";
  if (page === "ext/music") return MUSIC_CORES.has(inst.core) ? "当前系统不支持音乐共享" : "音乐共享仅支持 NeoForge、Forge 和 Mohist 服务器";
  return "此服务器没有该页面";
}
