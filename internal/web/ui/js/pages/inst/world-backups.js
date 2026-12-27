// 服务器详情页 · 世界与备份 → 备份子页（design-system/redesign/detail-world.js、B4-08 / B4-09、作者决策 A1）。
// - 决策 A1：还原确认框与悬停文案彻底去掉「仅替换存档」，只写「还原前会自动备份当前存档，需要时可再次还原。」；
// - B4-08：本机走 POST /api/instances/{name}/backups/save-as（fallback: true 时退回浏览器下载），远程走 GET .../backups/download；
// - B4-09：删除备份走 DELETE /api/instances/{name}/backups?file=...；
// - 手动备份拒绝标签「定时」，自动备份开关同步 GET/PUT /api/instances/{name}/policies。

import { isLeft, streamURL } from "../../core/api.js";
import { appInfo } from "../../core/data.js";
import { h } from "../../core/dom.js";
import { env } from "../../core/env.js";
import { confirm } from "../../kit/confirm.js";
import { createField } from "../../kit/field.js";
import { setHold } from "../../kit/hold.js";
import { attachVScroll } from "../../kit/scroll.js";
import { errorState, skeletonRows } from "../../kit/states.js";
import { removeRow } from "../../kit/swap.js";
import { createSwitch } from "../../kit/switch.js";
import { setTip } from "../../kit/tip.js";
import { toast, toastErr } from "../../kit/toast.js";
import { icon } from "../../lib/icons.js";
import { saveAsErr } from "../../parts/inst-util.js";
import { skeepN } from "./tasks.js";

export const styles = ["pages/inst-world.css"];

const AUTO_SCHED = { type: "backup", at: "04:00" };
const isSched = b => String(b && b.label || "") === "定时";
const isSys = l => l === "定时" || l === "还原前自动";

function formatSize(mb) {
  const n = Number(mb) || 0;
  if (n >= 1024) return `${(n / 1024).toFixed(n >= 10240 ? 0 : 1)} GB`;
  return `${n.toFixed(1)} MB`;
}

function whenText(s) {
  if (s.every) return `每隔 ${s.every % 60 ? `${s.every} 分钟` : `${s.every / 60} 小时`}`;
  return `每天 ${s.at || "04:00"}`;
}

function triggerDownload(url, filename) {
  const a = h("a", { href: url, download: filename });
  document.body.appendChild(a);
  a.click();
  a.remove();
}

export function mount(ctx, shell) {
  const instName = shell.name;
  const encName = encodeURIComponent(instName);
  let inst = shell.getInst();
  let local = shell.isLocal();

  let backups = [];
  let scheds = [];
  let making = false;
  const restoringFiles = new Set();
  const dlState = new Map(); // file -> "spin" | "done"
  let firstLoaded = false;
  let vscroll = null;
  let labelField = null;

  const downloadTip = () => local && !env.isLinux ? "下载此备份：另存为，选择位置后保存一份 .zip 副本" : "下载此备份（.zip）";
  const isLive = () => !!(inst && inst.status !== "stopped");
  const keepN = () => Math.max(1, Number(appInfo.value && appInfo.value.config && appInfo.value.config.backupKeep) || 10);

  const countText = () => `手动 ${backups.filter(b => !isSched(b)).length} / ${keepN()}`;

  function bkTitle(b) {
    return b.label || b.time || b.file;
  }

  function keepTipText() {
    const sn = backups.filter(isSched).length;
    return `手动备份：「立即备份存档」、AI 助手创建的备份及还原前自动备份，保留最近 ${keepN()} 份，超出时自动删除最旧的手动备份。\n`
      + `定时备份：定时任务创建的备份（标签「定时」），当前 ${sn} 份，保留最近 ${skeepN()} 份，超出时自动删除最旧的定时备份。\n`
      + "两类分开计数，互不挤占。份数上限所有服务器共用，可在「设置 → 存储位置」中修改";
  }

  function buildWorldFromNode() {
    const wf = inst && inst.worldFrom;
    if (!wf || !wf.backup) return null;
    const labelPart = wf.label ? `（${wf.label}）` : "";
    if (wf.carried) {
      return h("button", {
        type: "button",
        class: "wd-now",
        "data-tip-tap": true,
        "data-tip": `在导出交接包的设备上从该备份还原${labelPart}；该备份不在此设备的备份列表中`,
      },
        h("span", { html: icon("map") }).firstElementChild,
        h("span", { text: `当前存档：随交接包带入，来自原设备 ${wf.backupTime || wf.backup} 的备份` }),
      );
    }
    if (backups.some(b => b.file === wf.backup)) return null;
    return h("button", {
      type: "button",
      class: "wd-now",
      "data-tip-tap": true,
      "data-tip": `还原于 ${wf.at || ""}；该备份已不在列表中`,
    },
      h("span", { html: icon("map") }).firstElementChild,
      h("span", { text: `当前存档：从 ${wf.backupTime || wf.backup} 的备份还原${labelPart}` }),
    );
  }

  async function doMakeBackup() {
    if (making || !inst) return;
    if (inst.status === "starting" || inst.status === "stopping") return;
    const rawLabel = labelField ? labelField.value.trim() : "";
    if (rawLabel === "定时") {
      if (labelField) {
        labelField.setError("标签「定时」留给定时备份使用，请换一个标签");
        labelField.shake();
        labelField.focus();
      }
      return;
    }
    making = true;
    render();
    try {
      await ctx.api.post(`/api/instances/${encName}/backups`, { label: rawLabel });
      if (labelField) labelField.setValue("");
      toast("存档备份已完成");
      await loadAll();
    } catch (e) {
      if (isLeft(e)) throw e;
      toastErr("备份失败", e);
    } finally {
      making = false;
      render();
    }
  }

  function finishDownloadIcon(file) {
    dlState.set(file, "done");
    render();
    ctx.timer(() => {
      if (dlState.get(file) === "done") {
        dlState.delete(file);
        render();
      }
    }, 1200);
  }

  async function doDownload(b) {
    if (dlState.has(b.file)) return;
    const dlUrl = streamURL(`/api/instances/${encName}/backups/download?file=${encodeURIComponent(b.file)}`);
    const dlName = `${instName}-${b.file}`;
    dlState.set(b.file, "spin");
    render();
    if (!local) {
      triggerDownload(dlUrl, dlName);
      ctx.timer(() => finishDownloadIcon(b.file), 350);
      return;
    }
    try {
      const res = await ctx.api.post(`/api/instances/${encName}/backups/save-as`, { file: b.file });
      if (res && res.fallback) {
        triggerDownload(dlUrl, dlName);
        ctx.timer(() => finishDownloadIcon(b.file), 350);
        return;
      }
      if (res && res.saved) {
        // B4-08 / 三.7：另存为成功不弹提示，按钮转一下换成勾 1.2 秒
        finishDownloadIcon(b.file);
        return;
      }
    } catch (e) {
      if (isLeft(e)) throw e;
      toastErr("无法另存为备份", saveAsErr(e));
    }
    dlState.delete(b.file);
    render();
  }

  async function doRestore(b) {
    if (restoringFiles.size > 0) return;
    const lv = isLive();
    const online = lv ? Math.floor(Number(inst && inst.onlineCount) || 0) : 0;
    const nm = bkTitle(b);
    const metaText = `${b.label ? `${b.time || ""} · ` : ""}${formatSize(b.sizeMb)}`;

    // 决策 A1：去掉「仅替换存档」，只写「还原前会自动备份当前存档，需要时可再次还原。」
    const bodyNodes = [
      h("div", { class: "k-mono", text: metaText }),
    ];
    if (inst && inst.status === "starting") {
      bodyNodes.push(h("div", { text: "服务器正在启动，将先停止再还原；还原后不会自动启动。" }));
    } else if (lv) {
      bodyNodes.push(h("div", {
        text: `服务器正在运行${online > 0 ? `，当前有 ${online} 位玩家在线，停止服务器后将断开连接` : ""}：将先保存存档并停止服务器，还原后不会自动启动。`,
      }));
    }
    bodyNodes.push(h("div", { text: "还原前会自动备份当前存档，需要时可再次还原。" }));

    const choice = await ctx.wait(confirm({
      title: `还原备份「${nm}」？`,
      body: bodyNodes,
      icon: "restore",
      danger: true,
      width: 420,
      okText: lv ? "停止并还原" : "还原存档",
      cancelText: "取消",
    }));
    if (choice !== "ok") return;

    restoringFiles.add(b.file);
    render();
    try {
      await ctx.api.post(`/api/instances/${encName}/backups/restore`, {
        file: b.file,
        ...(lv ? { stopFirst: true } : {}),
      });
      restoringFiles.delete(b.file);
      render();
      toast(`已还原备份「${nm}」`);
      await Promise.all([loadAll(), shell.refresh()]);
    } catch (e) {
      restoringFiles.delete(b.file);
      if (isLeft(e)) throw e;
      toastErr("还原备份失败", e);
      render();
    }
  }

  async function doDelete(b, row) {
    const nm = bkTitle(b);
    const choice = await ctx.wait(confirm({
      title: `删除备份「${nm}」？`,
      body: [
        h("div", { class: "k-mono", text: `${b.label ? `${b.time || ""} · ` : ""}${formatSize(b.sizeMb)}` }),
        h("div", null, document.createTextNode("删除后"), h("span", { class: "k-danger-text", text: "无法恢复" }), document.createTextNode("。")),
      ],
      icon: "trash",
      danger: true,
      width: 400,
      okText: "删除备份",
      cancelText: "取消",
    }));
    if (choice !== "ok") return;

    try {
      await ctx.api.del(`/api/instances/${encName}/backups?file=${encodeURIComponent(b.file)}`);
      backups = backups.filter(x => x.file !== b.file);
      await removeRow(row, { slide: 32, gap: 2 });
      render();
    } catch (e) {
      if (isLeft(e)) throw e;
      toastErr("删除备份失败", e);
    }
  }

  async function toggleAutoBackup(nextOn) {
    if (!nextOn && (scheds.length > 1 || (scheds[0] && whenText(scheds[0]) !== whenText(AUTO_SCHED)))) {
      const choice = await ctx.wait(confirm({
        title: "关闭自动备份？",
        body: `将移除「定时任务」中的 ${scheds.length} 条定时备份（${scheds.map(whenText).join("、")}），已有的备份不受影响。`,
        icon: "clock",
        danger: true,
        width: 420,
        okText: "关闭",
        cancelText: "取消",
      }));
      if (choice !== "ok") { render(); return; }
    }
    try {
      if (nextOn) {
        await ctx.api.put(`/api/instances/${encName}/policies`, { addSchedules: [AUTO_SCHED] });
      } else {
        await ctx.api.put(`/api/instances/${encName}/policies`, { removeSchedules: scheds });
      }
      await loadAll();
    } catch (e) {
      if (isLeft(e)) throw e;
      toastErr("无法更新自动备份设置", e);
      render();
    }
  }

  function buildRow(b) {
    const wf = inst && inst.worldFrom;
    const isCur = !!(wf && !wf.carried && wf.backup === b.file);
    const row = h("div", { class: "wd-row", "data-bk-file": b.file });

    const tags = h("span", { class: "wd-tags" });
    if (isCur) {
      tags.appendChild(h("span", {
        class: "wd-tag is-acc",
        "data-tip": wf.at ? `于 ${wf.at} 从此备份还原` : "当前正在使用此备份的存档",
        text: "当前存档",
      }));
    }
    if (b.elsewhere) {
      // 点了打开原来的备份文件夹：Linux 上打不开，只留标签和悬停（路径在悬停里）
      tags.appendChild(h(env.isLinux ? "span" : "button", {
        type: env.isLinux ? undefined : "button",
        class: "wd-tag",
        "data-tip-tap": !local, // 别的设备上点了也打不开文件夹，点一下就说明
        "data-tip": `更改备份位置前创建，位于原文件夹，可正常还原或删除${b.dir ? `\n${b.dir}` : ""}`,
        text: "位于原文件夹",
        onclick: env.isLinux ? undefined : () => {
          if (!local || !b.dir) return;
          ctx.run(async () => {
            try { await ctx.api.post("/api/openpath", { path: b.dir }); }
            catch (e) { if (isLeft(e)) throw e; toastErr("无法打开原备份文件夹", e); }
          });
        },
      }));
    }

    // 决策 A1：悬停文案同样不含「仅替换存档」；二.4：重画时保留进行中的转圈与禁用态
    const isRestoring = restoringFiles.has(b.file);
    const anyRestoring = restoringFiles.size > 0;
    const ds = dlState.get(b.file) || "";
    if (isRestoring) row.classList.add("is-busy");
    if (ds) row.classList.add("is-dl");
    if (ds === "done") row.classList.add("is-done");

    const restoreTip = isLive() ? "将先保存存档并停止服务器，再还原此备份" : "还原此备份存档";
    const restoreBtn = h("button", {
      type: "button",
      class: "k-btn k-btn-sm wd-act",
      "data-act": "restore",
      "data-tip": restoreTip,
      disabled: anyRestoring || undefined,
      onclick: () => ctx.run(() => doRestore(b)),
    }, h("span", { class: "k-btn-lbl", html: icon(isRestoring ? "spinner" : "restore", isRestoring ? "k-spin" : "") }, isRestoring ? "正在还原" : "还原"));

    // Linux 上没有另存为对话框：本机（经 SSH 转发打开的管理页）也是浏览器下载（后端回 fallback）
    const dlBtn = h("button", {
      type: "button",
      class: "k-btn-ico wd-act",
      "data-act": "dl",
      "aria-label": "下载备份",
      "data-tip": downloadTip(),
      disabled: ds === "spin" || undefined,
      html: ds === "spin" ? icon("spinner", "k-spin") : ds === "done" ? icon("check") : icon("download"),
      onclick: () => ctx.run(() => doDownload(b)),
    });

    const delBtn = h("button", {
      type: "button",
      class: "k-btn-ico wd-act",
      "data-act": "del",
      "aria-label": "删除备份",
      "data-tip": "删除",
      disabled: isRestoring || undefined,
      html: icon("trash"),
      onclick: () => ctx.run(() => doDelete(b, row)),
    });

    row.append(
      h("span", { class: "wd-time", "data-tip": b.file, text: b.time || b.file }),
      ...(b.label ? [h("span", { class: "wd-lab" + (isSys(b.label) ? " is-sys" : ""), text: b.label })] : []),
      tags,
      h("span", { class: "k-sp" }),
      restoreBtn,
      dlBtn,
      delBtn,
      h("span", { class: "wd-size", text: formatSize(b.sizeMb) }),
    );
    return row;
  }

  function render() {
    if (vscroll) { vscroll.destroy(); vscroll = null; }
    const savedLabel = labelField ? labelField.value : "";
    if (labelField) { labelField.destroy(); labelField = null; }

    const autoSw = createSwitch({
      label: "自动备份",
      checked: scheds.length > 0,
      tip: scheds.length
        ? `关闭后移除${scheds.length > 1 ? `全部 ${scheds.length} 条` : ""}定时备份，已有的备份不受影响`
        : `开启后每天 04:00 自动备份一次存档，时刻可在「定时任务」中修改`,
      onChange: on => ctx.run(() => toggleAutoBackup(on)),
    });

    const schedChip = scheds.length
      ? h("button", {
          type: "button",
          class: "wd-chip",
          "data-tip": `${scheds.map(whenText).join("、")}（标签「定时」）；点击前往「定时任务」修改`,
          onclick: () => shell.goTab("tasks"),
        },
          h("span", { html: icon("clock") }).firstElementChild,
          document.createTextNode(whenText(scheds[0])),
          scheds.length > 1 ? h("small", { text: `+${scheds.length - 1}` }) : null,
        )
      : null;

    const openDirBtn = env.isLinux ? null : h("button", { // Linux 上打不开服务器上的文件夹：不出这一颗（作者 12-16 定）
      type: "button",
      class: "k-btn-ico",
      "aria-label": "打开备份文件夹",
      "data-tip": local ? "打开备份文件夹" : "仅支持在运行 MineDeck 的电脑上打开文件夹",
      html: icon("folder"),
      onclick: () => ctx.run(async () => {
        try {
          if (inst && inst.backupDir) await ctx.api.post("/api/openpath", { path: inst.backupDir });
          else await ctx.api.post(`/api/instances/${encName}/opendir?sub=backups`);
        } catch (e) {
          if (isLeft(e)) throw e;
          const raw = String((e && (e.raw || e.message)) || "");
          if (e && (e.status === 400 || e.status === 404) && /不存在|找不到|not exist|no such/i.test(raw)) {
            toast("还没有创建过备份，备份文件夹尚未生成");
          } else {
            toastErr("无法打开备份文件夹", e);
          }
        }
      }),
    });
    if (openDirBtn && !local) setHold(openDirBtn, "仅支持在运行 MineDeck 的电脑上打开文件夹");

    const head = h("div", { class: "wd-hd" + (openDirBtn ? " has-fd" : "") }, // has-fd 给右上角那颗让位
      h("span", { class: "wd-t", text: "备份" }),
      h("span", { class: "wd-n", "data-tip": keepTipText(), text: countText() }),
      h("span", { class: "wd-auto" }, autoSw.el, schedChip),
      h("span", { class: "k-sp" }),
      buildWorldFromNode(),
    );

    const listEl = h("div", { class: "wd-list" }, ...backups.map(buildRow));
    const lw = h("div", { class: "wd-lw" },
      listEl,
      backups.length ? null : h("div", { class: "wd-none", text: "暂无备份" }),
    );

    labelField = createField({
      value: savedLabel,
      placeholder: "备份标签（选填，如：更新插件前）",
      ariaLabel: "备份标签（选填）",
      maxlength: 20,
      disabled: making,
      onEnter: () => ctx.run(doMakeBackup),
    });

    const starting = inst && (inst.status === "starting" || inst.status === "stopping");
    const makeBtn = h("button", {
      type: "button",
      class: "k-btn k-btn-pri wd-go",
      disabled: making || undefined,
      onclick: () => ctx.run(doMakeBackup),
    }, h("span", { class: "k-btn-lbl", html: icon(making ? "spinner" : "camera", making ? "k-spin" : "") }, making ? "正在备份" : "立即备份存档"));
    if (starting && !making) setHold(makeBtn, "服务器正在启动或停止，请稍后再备份");

    const col = h("section", { class: "wd-col" },
      openDirBtn ? h("div", { class: "wd-fd" }, openDirBtn) : null,
      head,
      lw,
      h("div", { class: "wd-mk" }, labelField.el, makeBtn),
    );
    ctx.el.replaceChildren(h("div", { class: "wd-bk" }, col));
    vscroll = attachVScroll({ wrap: lw, list: listEl });
  }

  const displayInfo = () => [env.isLinux, keepN(), skeepN()].join("/");
  let lastInfo = displayInfo();
  ctx.sub(appInfo, () => {
    const next = displayInfo();
    if (lastInfo === next) return;
    lastInfo = next;
    if (!firstLoaded) return;
    // 不重建列表和标签输入框，保留滚动位置、输入焦点和进行中的操作。
    const count = ctx.el.querySelector(".wd-hd .wd-n");
    if (count) {
      count.textContent = countText();
      setTip(count, keepTipText());
    }
    const folder = ctx.el.querySelector(".wd-fd");
    if (!env.isLinux || !folder) return;
    folder.remove();
    ctx.el.querySelector(".wd-hd").classList.remove("has-fd");
    for (const tag of ctx.el.querySelectorAll("button.wd-tag")) {
      tag.replaceWith(h("span", { class: "wd-tag", "data-tip": tag.dataset.tip, "data-tip-tap": !local, text: tag.textContent }));
    }
    for (const btn of ctx.el.querySelectorAll('[data-act="dl"]')) setTip(btn, downloadTip());
  });

  async function loadAll() {
    try {
      const [bkRes, polRes] = await Promise.all([
        ctx.api.get(`/api/instances/${encName}/backups`),
        ctx.api.get(`/api/instances/${encName}/policies`).catch(e => { if (isLeft(e)) throw e; return null; }),
      ]);
      backups = Array.isArray(bkRes) ? bkRes : [];
      const allScheds = Array.isArray(polRes && polRes.schedules) ? polRes.schedules : [];
      scheds = allScheds.filter(s => s && s.type === "backup");
      firstLoaded = true;
      render();
    } catch (e) {
      if (isLeft(e)) return;
      if (!firstLoaded) {
        const node = errorState("无法加载备份列表", e, { onRetry: loadAll });
        if (node) ctx.el.replaceChildren(node);
      } else {
        toastErr("无法刷新备份列表", e);
      }
    }
  }

  ctx.el.replaceChildren(skeletonRows({ count: 6, widths: [64, 52, 70, 48, 58, 42] }));
  ctx.run(loadAll);

  return {
    onInstUpdate(nextInst, nextLocal) {
      const prevStatus = inst ? inst.status : "";
      const prevWf = JSON.stringify(inst && inst.worldFrom || null);
      inst = nextInst;
      local = nextLocal;
      if (firstLoaded && ((inst && inst.status) !== prevStatus || JSON.stringify(inst && inst.worldFrom || null) !== prevWf)) {
        render();
      }
    },
    destroy() {
      if (vscroll) vscroll.destroy();
      if (labelField) labelField.destroy();
    },
  };
}
