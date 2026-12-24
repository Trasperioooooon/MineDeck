// 导出交接包（.mdpack）弹窗（详情页「···」菜单共用）。
// 对接 POST /api/instances/{name}/transfer/export（参数：mode、full、dest、mkdir）与 POST /api/pickdir。

import { isLeft } from "../core/api.js";
import { h } from "../core/dom.js";
import { env } from "../core/env.js";
import * as router from "../core/router.js";
import { confirm } from "../kit/confirm.js";
import { createField } from "../kit/field.js";
import { formDialog } from "../kit/form-dialog.js";
import { createSeg } from "../kit/seg.js";
import { createSwitch } from "../kit/switch.js";
import { errDetail, toast, toastErr } from "../kit/toast.js";
import { icon } from "../lib/icons.js";

const MISSING_DIR_RE = /找不到这个文件夹|导出文件夹不可用/;

/** 打开导出交接包弹窗，返回 { taskId } 或 null（取消）。 */
export async function openExportDialog(ctx, inst, { local = true } = {}) {
  const name = inst.name;
  let mode = "handover";
  let full = false;
  let destField = null;
  let segCtrl = null;

  const modeSeg = createSeg({
    options: [
      { value: "handover", label: "交给下一任服主", tip: "包含存档、配置、模组与玩家名单，对方接手继续运行" },
      { value: "distributable", label: "分享给朋友开服", tip: "包内文件相同，对方导入时按复刻开服引导提示" },
    ],
    value: mode,
    label: "导出用途",
    onChange: v => { mode = v; },
  });
  segCtrl = modeSeg;

  const fullSw = createSwitch({
    label: "完整模式（一并打包服务端核心）",
    checked: full,
    tip: "默认瘦身模式不含核心文件，对方导入时自动重新下载；开启后连同核心一起打包",
    onChange: v => { full = v; },
  });

  const modeField = h("div", { class: "k-field" },
    h("div", { class: "k-field-lb", text: "导出用途" }),
    modeSeg.el,
  );

  let destBlock = null;
  if (local) {
    // Linux 上弹不出选文件夹的框：不出「浏览…」，导出位置照样能手填（作者 12-16 定）
    const pickBtn = env.isLinux ? null : h("button", {
      type: "button",
      class: "k-btn k-btn-sm",
      text: "浏览…",
      onclick: () => ctx.run(async () => {
        pickBtn.disabled = true;
        try {
          const r = await ctx.api.post("/api/pickdir", {});
          if (r && r.path && destField) {
            destField.setValue(r.path);
            destField.clearError();
          }
        } catch (e) {
          if (isLeft(e)) throw e;
          toastErr("无法打开文件夹选择框", e);
        } finally {
          if (pickBtn.isConnected) pickBtn.disabled = false;
        }
      }),
    });
    destField = createField({
      label: "导出位置（留空则存到 MineDeck 缓存目录）",
      placeholder: env.isLinux ? "例如 /var/lib/minedeck/exports" : "例如 D:\\Exports", // Linux 上服务只能写数据目录
      mono: true,
      suffix: pickBtn,
    });
    destBlock = destField.el;
  } else {
    destBlock = h("div", {
      class: "k-field-note",
      text: "远程管理时导出文件将保存到运行 MineDeck 电脑的缓存目录。",
    });
  }

  const warnRow = text => h("div", { class: "k-dlg-warn" },
    h("span", { html: icon("warn") }).firstElementChild,
    h("span", { text }),
  );
  const warnBox = warnRow("交接包包含存档、白名单及配置文件中的密码或令牌，交接前请确认内容并征得成员同意。");
  // Velocity 的转发密钥在文件夹里时，瘦身、完整两种模式都会带上它，所以不跟着上面的开关变（后端只说在不在）
  const secretBox = inst.forwardingSecret
    ? warnRow("交接包包含转发密钥（forwarding.secret），仅发给接手的人；转交后建议更换。")
    : null;

  async function submitExport(payload) {
    return ctx.api.post(`/api/instances/${encodeURIComponent(name)}/transfer/export`, payload);
  }

  const p = formDialog({
    title: `导出「${name}」交接包`,
    body: "打包存档、server.properties、核心配置、模组或插件、脚本目录与玩家名单（不含日志和崩溃报告）。",
    icon: "share",
    width: 480,
    content: [modeField, fullSw.el, destBlock, warnBox, secretBox],
    okText: "开始导出",
    okIcon: "share",
    onErrorDetail: raw => errDetail(raw),
    onSubmit: async () => {
      const dest = local && destField ? destField.value.trim() : "";
      const payload = { full, mode, ...(dest ? { dest } : {}) };
      try {
        const res = await submitExport(payload);
        return res || { taskId: "" };
      } catch (e) {
        if (isLeft(e)) throw e;
        const msg = String((e && (e.raw || e.message)) || "");
        if (local && dest && e && e.status === 400 && MISSING_DIR_RE.test(msg)) {
          const choice = await ctx.wait(confirm({
            title: "目标文件夹不存在",
            body: `文件夹「${dest}」尚未创建。仅支持自动新建最后一级文件夹，是否新建并继续导出？`,
            icon: "folder",
            width: 420,
            okText: "新建并导出",
            cancelText: "取消",
          }));
          if (choice !== "ok") return false;
          const res = await submitExport({ ...payload, mkdir: true });
          return res || { taskId: "" };
        }
        throw e;
      }
    },
  });

  try {
    const out = await ctx.wait(p);
    if (out && out.taskId) {
      toast("已开始导出交接包", {
        actions: [{
          label: "查看进度",
          close: true,
          onClick: () => router.go(`/task/${encodeURIComponent(out.taskId)}`),
        }],
      });
    }
    return out;
  } finally {
    if (segCtrl) segCtrl.destroy();
    if (destField) destField.destroy();
  }
}
