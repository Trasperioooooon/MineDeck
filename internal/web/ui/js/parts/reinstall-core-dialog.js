// 重新安装核心（B5-34，design-system/redesign/detail.html 的 reinstallWhy、askReinstall）：
// 详情页「···」的「重新安装核心…」和控制台横幅「核心文件缺失或已损坏」上的那颗共用。
// 灰着的原因先看服务器停没停（同导出、删除），再看后端给的 reinstallWhy（核心是「其他」、没记下构建号或版本）；
// 确认框写明要装的是哪个（核心、版本、构建）和什么不变，会连 Java 一起换时（reinstallJava）写明从几换成几，核心不是 MineDeck 装的（coreForeign）多一句黄字；
// 确认以后先过离开前拦（有没保存的修改先存或丢），再 POST /api/instances/{name}/core/reinstall，拿到 taskId 去任务页。

import { isLeft } from "../core/api.js";
import { h, tr } from "../core/dom.js";
import * as router from "../core/router.js";
import { confirm } from "../kit/confirm.js";
import { toastErr } from "../kit/toast.js";
import { HYBRID_CORES, MOD_CORES, coreLabel } from "./inst-util.js";

const INSTALLER_CORES = new Set(["forge", "neoforge"]); // 要重新运行官方安装器的

let submitting = false;

/** 「重新安装核心」灰着的原因；空串 = 能点。 */
export function reinstallWhyOf(inst) {
  if (!inst || inst.status !== "stopped") return tr("detail.stopBeforeReinstall", "需先停止服务器");
  return String(inst.reinstallWhy || "");
}

// 要装的是哪个：Forge 写「Forge 1.20.1-47.3.0」，NeoForge 的版本号自带 MC 版本只写构建，原版只写版本，别的「Paper 1.21.4（构建 232）」
function targetOf(inst) {
  const core = inst.core || "";
  const mc = String(inst.mc || "");
  let build = String(inst.build || "").trim();
  // 旧代理端记录里的 latest 不指明原构建，任务会按启动文件核对。
  if (inst.kind === "proxy" && build.toLowerCase() === "latest") build = "";
  if (core === "forge") return `Forge ${build ? (build.startsWith(mc + "-") ? build : `${mc}-${build}`) : mc}`;
  if (core === "neoforge") return `NeoForge ${build || mc}`;
  if (core === "vanilla") return `原版 ${mc}`;
  return `${coreLabel(core)} ${mc}${build ? `（构建 ${build}）` : ""}`;
}

// 什么不变：代理端没有存档，原版没有插件、模组
function keptOf(inst) {
  const core = inst.core || "";
  if (inst.kind === "proxy") return "插件、配置";
  if (core === "vanilla") return "存档、配置";
  if (HYBRID_CORES.has(core)) return "存档、插件、模组、配置";
  if (MOD_CORES.has(core)) return "存档、模组、配置";
  return "存档、插件、配置";
}

/** 弹确认框，确认以后发起重装并去任务页。返回任务编号，取消或失败返回 null。 */
export async function openReinstallCoreDialog(ctx, inst) {
  if (!inst || submitting) return null;
  const name = inst.name;
  const body = [
    h("p", { class: "in-rc-p" },
      "将重新下载 ",
      h("span", { class: "k-mono", text: targetOf(inst) }),
      INSTALLER_CORES.has(inst.core) ? "，重新运行官方安装器，替换核心文件与依赖库。" : "，替换核心文件。",
    ),
    inst.reinstallJava
      ? h("p", { class: "in-rc-p", text: `当前的 Java ${inst.reinstallJavaFrom || inst.javaMajor} 低于该版本的要求，将一并更换为 Java ${inst.reinstallJava}。` })
      : null,
    h("p", { class: "in-rc-p is-dim", text: `${keptOf(inst)}和${inst.reinstallJava ? "其他" : ""}启动设置不变；安装失败时保留原有核心。` }),
    inst.coreForeign
      ? h("p", { class: "in-rc-p is-warn", text: "该服务器的核心并非由 MineDeck 安装，重新安装后将改用官方发布的版本，对核心文件所做的改动不会保留。" })
      : null,
  ];
  const choice = await ctx.wait(confirm({
    title: `重新安装「${name}」的核心？`,
    body,
    icon: "refresh",
    width: 440,
    okText: "重新安装",
    cancelText: "取消",
  }));
  if (choice !== "ok") return null;
  submitting = true;
  try {
    // 设置子页有没保存的修改时先问（同换页），存好或丢掉再发请求：反过来的话后台先占上维护的位，
    // 点「保存」撞上「正在重新安装核心」报错、人留在设置页，重装却已经在后台跑了。点取消就不装
    if (!(await ctx.wait(router.confirmLeave()))) return null;
    const res = await ctx.api.post(`/api/instances/${encodeURIComponent(name)}/core/reinstall`);
    const taskId = res && res.taskId;
    if (!taskId) throw new Error("未返回任务编号");
    router.go(`/task/${encodeURIComponent(taskId)}`);
    return taskId;
  } catch (e) {
    if (isLeft(e)) throw e;
    toastErr("无法重新安装核心", e);
    return null;
  } finally {
    submitting = false;
  }
}
