// 服务器详情页 · 世界与备份 → 换地图子页（design-system/redesign/detail-world.js、B4-10、作者决策 A4）。
// - 决策 A4：标题「替换当前存档」旁保留淡淡的 level-name（如 world），悬停说明对应 server.properties 中的 level-name；
// - B4-10：换地图进度页显示 4 步（核对地图和服务器、复制地图到暂存区、停服并占用这台服务器、换上新地图），不含多余第 5 步「完成」；
// - 支持 ZIP 上传（/api/world/upload）、本机路径扫描（/api/world/scan + /api/pickdir）、候选筛选、说明书查看、导入计划核对（/api/world/plan）、
//   确认并执行（/api/world/import）、任务取消（/api/world/cancel）及恢复点换回/删除/重试恢复（/api/instances/{name}/world/*）。

import { api as rawApi, isLeft } from "../../core/api.js";
import { h } from "../../core/dom.js";
import { env } from "../../core/env.js";
import { busyWhile, spinWhile } from "../../kit/busy.js";
import { confirm, openModal } from "../../kit/confirm.js";
import { createCopyButton } from "../../kit/copy.js";
import { setHold } from "../../kit/hold.js";
import { attachVScroll } from "../../kit/scroll.js";
import { shake } from "../../kit/shake.js";
import { errorState, skeletonRows } from "../../kit/states.js";
import { createSwitch } from "../../kit/switch.js";
import { setTip } from "../../kit/tip.js";
import { toast, toastErr } from "../../kit/toast.js";
import { icon } from "../../lib/icons.js";
import { mapFileErr } from "../../parts/world-file.js";
import { svg as pxSvg } from "../../lib/pixel16.js";

export const styles = ["pages/inst-world.css"];

const DELETABLE = new Set(["committed", "rolled-back", "restored"]);
const SET_NAME = { difficulty: "难度", gamemode: "默认游戏模式" };
const SET_VAL = {
  peaceful: "和平", easy: "简单", normal: "普通", hard: "困难",
  survival: "生存", creative: "创造", adventure: "冒险", spectator: "旁观",
};

function fmtBytes(bytes) {
  const mb = (Number(bytes) || 0) / (1024 * 1024);
  if (mb >= 1024) return `${(mb / 1024).toFixed(mb >= 10240 ? 0 : 1)} GB`;
  return `${Math.max(0.1, mb).toFixed(1)} MB`;
}

function fmtDate(iso) {
  if (!iso || iso.startsWith("0001-")) return ""; // Go 的零值时间：没有记下来
  const d = new Date(iso);
  if (!Number.isFinite(d.getTime())) return String(iso);
  const p = n => String(n).padStart(2, "0");
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())} ${p(d.getHours())}:${p(d.getMinutes())}`;
}

function pointStateMeta(pt) {
  switch (pt.state) {
    case "committed":
      return pt.canReturn
        ? ["is-acc", "已导入", "当前正在使用此地图。导入前的存档保留在恢复点中，可随时换回"]
        : ["is-acc", "已导入", pt.hasOld ? "当前无法直接换回导入前的存档" : "导入前服务器尚无存档，无可换回的原存档"];
    case "restored":
      return ["", "已换回", "已换回导入前的存档。曾导入的地图仍另行保留，确认不再需要后可删除"];
    case "rolled-back":
      return ["", "未生效", "此次导入未生效，服务器仍使用原存档"];
    case "committing":
    case "restoring":
    case "rolling-back":
      return ["is-warn", "处理中", "正在更换或恢复存档，请稍候"];
    case "stuck":
    case "unreadable":
      return ["is-warn", "需手动处理", "自动恢复未成功。所有文件均未删除，服务器已暂停启动"];
    default:
      return ["", "未完成", "原存档未变动"];
  }
}

function relationMeta(rel) {
  if (rel === "same") return ["is-ok", "版本一致"];
  if (rel === "older") return ["is-warn", "旧版本，首次启动将升级"];
  if (rel === "newer") return ["is-bad", "地图版本更新，无法读取"];
  return ["is-warn", "版本未知"];
}

export function mount(ctx, shell) {
  const instName = shell.name;
  const encName = encodeURIComponent(instName);
  let inst = shell.getInst();
  let local = shell.isLocal();

  let status = { levelName: "world", points: [], busy: "", blocked: "", task: null };
  let firstLoaded = false;

  // 换地图向导状态：home | pick | check | task
  let screen = "home";
  let uploadPct = -1;
  let scanning = false;
  let srcErr = "";
  let pathInputVal = "";
  let scan = null;
  let activeScanId = "";
  let pickedCandId = "";
  let plan = null;
  let ackChecked = false;
  let stopChecked = false;
  let selectedSettings = new Set();
  let taskId = "";
  let taskSnap = null;
  let taskWorldMeta = { canCancel: true, cancelWhy: "" };
  let taskRefs = null;
  let taskStopPoll = null;
  let cancelBusy = false;
  let cancelRequested = false;
  const scrolls = [];

  const isLive = () => !!(inst && inst.status !== "stopped");

  function clearScrolls() {
    while (scrolls.length) scrolls.pop().destroy();
  }

  function stopTaskPoll() {
    if (taskStopPoll) { taskStopPoll(); taskStopPoll = null; }
  }

  function discardPendingScan(explicitId = "") {
    const id = explicitId || activeScanId;
    if (id && id === activeScanId) activeScanId = "";
    if (!id) return;
    rawApi.post("/api/world/discard", { scanId: id }).catch(() => {});
  }

  function resetFlow({ keepScan = false } = {}) {
    stopTaskPoll();
    if (!keepScan) discardPendingScan();
    screen = "home";
    uploadPct = -1;
    scanning = false;
    srcErr = "";
    if (!keepScan) {
      scan = null;
      pickedCandId = "";
    }
    plan = null;
    ackChecked = false;
    stopChecked = false;
    selectedSettings = new Set();
    taskId = "";
    taskSnap = null;
    taskRefs = null;
    cancelBusy = false;
    cancelRequested = false;
    taskWorldMeta = { canCancel: true, cancelWhy: "" };
  }

  async function loadStatus() {
    try {
      const data = await ctx.api.get(`/api/instances/${encName}/world`);
      status = {
        levelName: (data && data.levelName) || "world",
        points: Array.isArray(data && data.points) ? data.points : [],
        busy: (data && data.busy) || "",
        blocked: (data && data.blocked) || "",
        task: (data && data.task) || null,
      };
      firstLoaded = true;
      if (status.task && status.task.id && screen === "home") {
        enterTask(status.task.id, status.task);
        return;
      }
      if (screen === "home") render();
    } catch (e) {
      if (isLeft(e)) return;
      if (!firstLoaded) {
        const node = errorState("无法读取世界状态", e, { onRetry: loadStatus });
        if (node) ctx.el.replaceChildren(node);
      } else {
        toastErr("无法刷新世界状态", e);
      }
    }
  }

  function enterTask(id, initMeta = null) {
    stopTaskPoll();
    taskId = id;
    screen = "task";
    taskSnap = null;
    taskRefs = null;
    cancelBusy = false;
    cancelRequested = false;
    taskWorldMeta = initMeta
      ? { canCancel: !!initMeta.canCancel, cancelWhy: initMeta.cancelWhy || "" }
      : { canCancel: true, cancelWhy: "" };
    render();
    taskStopPoll = ctx.poll(async () => {
      try {
        const [snap, wRes] = await Promise.all([
          ctx.api.get(`/api/tasks/${encodeURIComponent(taskId)}`),
          ctx.api.get(`/api/instances/${encName}/world`).catch(e => { if (isLeft(e)) throw e; return null; }),
        ]);
        if (cancelRequested && snap && !snap.ended) snap.cancelling = true;
        taskSnap = snap;
        if (wRes && wRes.task && wRes.task.id === taskId) {
          taskWorldMeta = { canCancel: !!wRes.task.canCancel, cancelWhy: wRes.task.cancelWhy || "" };
        } else if (snap && typeof snap.canCancel === "boolean") {
          taskWorldMeta = { canCancel: snap.canCancel, cancelWhy: snap.cancelWhy || taskWorldMeta.cancelWhy };
        }
        patchTaskView();
        if (snap && snap.ended) {
          stopTaskPoll();
          if (!snap.error && !snap.cancelled) {
            const doneScanId = activeScanId || (scan && scan.id) || "";
            activeScanId = "";
            discardPendingScan(doneScanId);
          }
          await Promise.all([loadStatus(), shell.refresh()]);
        }
      } catch (e) {
        if (isLeft(e)) return;
        stopTaskPoll();
        toastErr("无法查询换地图进度", e);
      }
    }, 600);
  }

  async function handleScanResult(res) {
    discardPendingScan();
    scan = res;
    activeScanId = (res && res.id) || "";
    scanning = false;
    uploadPct = -1;
    if (!scan || !Array.isArray(scan.candidates) || !scan.candidates.length) {
      const firstIssue = scan && Array.isArray(scan.issues) && scan.issues[0];
      srcErr = (firstIssue && firstIssue.msg) || "未检测到可用的 Java 版地图存档";
      discardPendingScan();
      screen = "home";
      render();
      return;
    }
    const usable = scan.candidates.find(c => !Array.isArray(c.issues) || !c.issues.some(x => x.sev === "block")) || scan.candidates[0];
    pickedCandId = usable.id;
    srcErr = "";
    screen = "pick";
    render();
  }

  async function uploadZip(file) {
    if (!file) return;
    srcErr = mapFileErr(file, local);
    if (srcErr) { render(); return; }
    uploadPct = 0;
    scanning = false;
    render();
    const form = new FormData();
    form.append("file", file, file.name);
    try {
      const res = await ctx.api.upload("/api/world/upload", form, {
        onProgress: (loaded, total) => {
          uploadPct = total > 0 ? Math.min(100, Math.round((loaded / total) * 100)) : 50;
          const fill = ctx.el.querySelector(".wd-upbar");
          const txt = ctx.el.querySelector(".wd-uptxt");
          if (fill) {
            const onN = Math.round((uploadPct / 100) * 30);
            [...fill.children].forEach((el, idx) => el.classList.toggle("is-on", idx < onN));
          }
          if (txt) txt.textContent = `已上传 ${uploadPct}%`;
        },
      });
      await handleScanResult(res);
    } catch (e) {
      if (isLeft(e)) return;
      uploadPct = -1;
      srcErr = (e && (e.hint || e.raw || e.message)) || "上传或识别失败";
      render();
    }
  }

  async function scanLocalPath(pathStr) {
    const p = String(pathStr || "").trim();
    if (!p) return;
    pathInputVal = p;
    srcErr = "";
    scanning = true;
    render();
    try {
      const res = await ctx.api.post("/api/world/scan", { path: p });
      await handleScanResult(res);
    } catch (e) {
      if (isLeft(e)) return;
      scanning = false;
      srcErr = (e && (e.hint || e.raw || e.message)) || "无法读取该路径";
      render();
    }
  }

  let planSeq = 0;
  async function openPlan() {
    if (!scan || !pickedCandId) return;
    const my = ++planSeq, scanId = scan.id, candidate = pickedCandId;
    // 等的时候改选了别的地图、退回去重新检测、或者又核对了一次：这一份不是眼下要的，不能拿来导入
    const outdated = () => my !== planSeq || !scan || scan.id !== scanId || pickedCandId !== candidate;
    try {
      const got = await ctx.api.post("/api/world/plan", { scanId, candidate, inst: instName });
      if (outdated()) return;
      plan = got;
      ackChecked = false;
      stopChecked = false;
      selectedSettings = new Set();
      screen = "check";
      render();
    } catch (e) {
      if (isLeft(e) || outdated()) return;
      toastErr("无法生成导入计划", e);
    }
  }

  async function startImport(stripEl) {
    if (!plan || plan.blocked) return;
    if ((plan.needConfirm && !ackChecked) || (plan.mustStop && !stopChecked)) {
      if (stripEl) {
        stripEl.classList.add("is-bad");
        shake(stripEl);
      }
      return;
    }
    const planId = plan.id;
    const choice = await ctx.wait(confirm({
      title: `替换「${instName}」的当前存档？`,
      body: `原存档将完整保留在恢复点中，随时可换回；${plan.mustStop ? "导入时将先停止服务器，完成后不会自动启动。" : "导入完成后请手动启动服务器检查。"}`,
      icon: "map",
      danger: true,
      width: 420,
      okText: plan.mustStop ? "停服并替换" : "开始替换",
      cancelText: "取消",
    }));
    if (choice !== "ok") return;

    try {
      const res = await ctx.api.post("/api/world/import", {
        planId,
        confirm: "replace",
        acknowledge: ackChecked,
        stopFirst: stopChecked,
        settings: [...selectedSettings],
      });
      if (res && res.taskId) enterTask(res.taskId);
    } catch (e) {
      if (isLeft(e)) return;
      toastErr("无法开始换地图", e);
    }
  }

  async function restorePoint(pt) {
    const choice = await ctx.wait(confirm({
      title: "换回导入前的存档？",
      body: `将把「${instName}」换回导入「${pt.candidate || pt.source}」前的原存档。当前地图会另行保留，不会删除。`,
      icon: "restore",
      danger: true,
      width: 420,
      okText: "换回原存档",
      cancelText: "取消",
    }));
    if (choice !== "ok") return;
    try {
      const res = await ctx.api.post(`/api/instances/${encName}/world/restore`, {
        id: pt.id,
        confirm: "restore",
      });
      if (res && res.taskId) enterTask(res.taskId);
    } catch (e) {
      if (isLeft(e)) return;
      toastErr("无法换回原存档", e);
    }
  }

  async function deletePoint(pt) {
    const choice = await ctx.wait(confirm({
      title: `删除恢复点「${pt.candidate || pt.source}」？`,
      body: "恢复点内留存的存档副本将被永久删除，无法恢复。",
      icon: "trash",
      danger: true,
      width: 400,
      okText: "删除恢复点",
      cancelText: "取消",
    }));
    if (choice !== "ok") return;
    try {
      await ctx.api.post(`/api/instances/${encName}/world/delete`, {
        id: pt.id,
        confirm: "delete",
      });
      toast("已删除恢复点");
      await loadStatus();
    } catch (e) {
      if (isLeft(e)) return;
      toastErr("无法删除恢复点", e);
    }
  }

  async function retryBlocked() {
    try {
      await ctx.api.post(`/api/instances/${encName}/world/retry`, {});
      toast("已恢复存档状态");
      await Promise.all([loadStatus(), shell.refresh()]);
    } catch (e) {
      if (isLeft(e)) return;
      toastErr("重试恢复失败", e);
    }
  }

  async function showReadme(cand, file) {
    try {
      const res = await ctx.api.post("/api/world/readme", {
        scanId: scan.id,
        candidate: cand.id,
        file,
      });
      const text = (res && res.text) || "";
      const pre = h("div", { class: "k-raw-text", text });
      const { promise } = openModal({
        title: `说明书 · ${file}`,
        width: 520,
        extra: h("div", { class: "k-raw" }, pre),
        buttons: [{ key: "close", label: "关闭", tone: "primary" }],
        backdropClose: true,
      });
      await ctx.wait(promise);
    } catch (e) {
      if (isLeft(e)) return;
      toastErr("无法读取说明书", e);
    }
  }

  // ---- 视图渲染 ----
  function renderHome() {
    const fileInput = h("input", { type: "file", accept: ".zip", hidden: true });
    fileInput.addEventListener("change", () => {
      if (fileInput.files && fileInput.files[0]) ctx.run(() => uploadZip(fileInput.files[0]));
      fileInput.value = "";
    });

    const isBlocked = !!status.blocked;
    const isBusy = !!status.busy && !isBlocked;
    const holdWhy = isBusy ? "正在更换地图，请等待操作完成" : isBlocked ? "换地图尚未完成，请先重试恢复" : "";

    let dzCls = "wd-dz";
    const dzContent = h("div", { class: "wd-dzc" });
    if (isBusy) {
      dzCls += " is-hold";
      dzContent.append(
        h("span", { class: "wd-dzi is-warn", html: icon("spinner", "k-spin") }),
        h("div", { class: "wd-dz-t", text: "正在更换地图" }),
        h("div", { class: "wd-dz-s", text: status.busy }),
      );
    } else if (isBlocked) {
      dzCls += " is-hold";
      const retryBtn = h("button", {
        type: "button",
        class: "k-btn k-btn-sm",
        onclick: () => ctx.run(() => spinWhile(retryBtn, retryBlocked)),
      }, h("span", { class: "k-btn-lbl", html: icon("refresh") }, "重试恢复"));
      if (isLive()) setHold(retryBtn, "请先停止服务器");
      dzContent.append(
        h("span", { class: "wd-dzi is-warn", html: icon("warn") }),
        h("div", { class: "wd-dz-t", text: "换地图未完成，自动恢复失败" }),
        h("div", { class: "wd-dz-s", text: status.blocked }),
        retryBtn,
      );
    } else if (uploadPct >= 0) {
      dzCls += " is-busy";
      const bar = h("div", { class: "wd-upbar" }, ...Array.from({ length: 30 }, () => h("i")));
      dzContent.append(
        h("span", { class: "wd-dzi", html: icon("arrowUp") }),
        h("div", { class: "wd-dz-t", text: "正在上传地图压缩包…" }),
        bar,
        h("div", { class: "wd-dz-s wd-uptxt", text: `已上传 ${uploadPct}%` }),
      );
    } else if (scanning) {
      dzCls += " is-busy";
      dzContent.append(
        h("span", { class: "wd-dzi", html: icon("spinner", "k-spin") }),
        h("div", { class: "wd-dz-t", text: "正在识别地图…" }),
        h("div", { class: "wd-dz-s k-mono", text: pathInputVal }),
      );
    } else if (srcErr) {
      dzCls += " is-bad";
      dzContent.append(
        h("span", { class: "wd-dzi is-bad", html: icon("warn") }),
        h("div", { class: "wd-dz-t", text: "无法使用此地图来源" }),
        h("div", { class: "wd-dz-s is-bad", text: srcErr }),
      );
    } else {
      dzContent.append(
        h("span", { class: "wd-dzi", html: icon("map") }),
        h("div", { class: "wd-dz-t", text: "拖入地图压缩包，或点击选择" }),
        h("div", { class: "wd-dz-s", text: ".zip · 最大 8 GB" }),
      );
    }

    const dz = h("div", {
      class: dzCls,
      role: "button",
      tabindex: isBusy || isBlocked ? "-1" : "0",
      "aria-label": "拖入地图压缩包，或点击选择",
      "data-tip": isBusy || isBlocked ? undefined : "原存档不会删除，将完整保留在恢复点中随时换回",
      onclick: () => { if (!isBusy && !isBlocked && uploadPct < 0 && !scanning) fileInput.click(); },
      onkeydown: e => { if ((e.key === "Enter" || e.key === " ") && !isBusy && !isBlocked) { e.preventDefault(); fileInput.click(); } },
      ondragover: e => { if (!isBusy && !isBlocked) { e.preventDefault(); dz.classList.add("is-over"); } },
      ondragleave: () => dz.classList.remove("is-over"),
      ondrop: e => {
        e.preventDefault();
        dz.classList.remove("is-over");
        if (!isBusy && !isBlocked && e.dataTransfer && e.dataTransfer.files && e.dataTransfer.files[0]) {
          ctx.run(() => uploadZip(e.dataTransfer.files[0]));
        }
      },
    }, dzContent, fileInput);

    const pathWhy = holdWhy || (!local ? "仅可在运行 MineDeck 的设备上选择文件夹或填写本机路径；当前设备请上传 ZIP" : "");
    const pathInp = h("input", {
      type: "text",
      value: pathInputVal,
      // Linux 上的例子放在数据目录下（MineDeck 服务只能写数据目录）
      placeholder: `或输入文件夹 / ZIP 路径，如 ${env.isLinux ? "/var/lib/minedeck/imports/SkyCity" : "D:\\Maps\\SkyCity"}`,
      "aria-label": "地图文件夹或 ZIP 文件的路径",
      readonly: pathWhy ? true : undefined,
      tabindex: pathWhy ? "-1" : undefined,
      oninput: e => { pathInputVal = e.target.value; },
      onkeydown: e => { if (e.key === "Enter" && !pathWhy) { e.preventDefault(); ctx.run(() => scanLocalPath(pathInp.value)); } },
    });
    const pickBtn = env.isLinux ? null : h("button", { // Linux 上弹不出选文件夹的框：不出这一颗，路径照样能手填（作者 12-16 定）
      type: "button",
      class: "k-btn-ico",
      "aria-label": "选择本机地图文件夹",
      "data-tip": pathWhy || "选择地图文件夹",
      html: icon("folder"),
      onclick: () => ctx.run(async () => {
        try {
          const r = await ctx.api.post("/api/pickdir", {});
          if (r && r.path) {
            pathInp.value = r.path;
            await scanLocalPath(r.path);
          }
        } catch (e) { if (isLeft(e)) throw e; toastErr("无法选择文件夹", e); }
      }),
    });
    const scanBtn = h("button", {
      type: "button",
      class: "k-btn-ico",
      "aria-label": "检测地图路径",
      "data-tip": pathWhy || "检测",
      html: icon("search"),
      onclick: () => ctx.run(() => scanLocalPath(pathInp.value)),
    });
    if (pathWhy) {
      if (pickBtn) setHold(pickBtn, pathWhy);
      setHold(scanBtn, pathWhy);
    }

    // 决策 A4：标题「替换当前存档」旁保留淡淡的 level-name，悬停说明对应 server.properties 中的 level-name
    const leftCol = h("section", { class: "wd-col" },
      h("div", { class: "wd-hd" },
        h("span", { class: "wd-t", text: "替换当前存档" }),
        h("span", {
          class: "wd-lv",
          "data-tip": `当前使用的存档文件夹 ${status.levelName}（对应 server.properties 中的 level-name）`,
          text: status.levelName,
        }),
      ),
      dz,
      h("label", { class: "wd-prow" + (pathWhy ? " is-off" : ""), "data-tip": pathWhy || undefined }, pathInp, pickBtn, scanBtn),
    );

    const openWorldBtn = env.isLinux ? null : h("button", { // Linux 上打不开服务器上的文件夹：不出这一颗（作者 12-16 定）
      type: "button",
      class: "k-btn-ico",
      "aria-label": "打开存档文件夹",
      "data-tip": local ? "打开存档文件夹" : "仅支持在运行 MineDeck 的电脑上打开文件夹",
      html: icon("folder"),
      onclick: () => ctx.run(async () => {
        try { await ctx.api.post(`/api/instances/${encName}/opendir?sub=world`); }
        catch (e) { if (isLeft(e)) throw e; toastErr("无法打开存档文件夹", e); }
      }),
    });
    if (openWorldBtn && !local) setHold(openWorldBtn, "仅支持在运行 MineDeck 的电脑上打开文件夹");

    const ptsList = h("div", { class: "wd-list" }, ...status.points.map(pt => {
      const [tagCls, tagText, tagTip] = pointStateMeta(pt);
      const actWhy = holdWhy || (isLive() ? "请先停止服务器后再操作恢复点" : "");
      const acts = h("span", { class: "wd-pa" });
      if (pt.canReturn) {
        const retBtn = h("button", {
          type: "button",
          class: "k-btn k-btn-sm",
          "data-tip": actWhy || "换回此次导入前的原存档",
          onclick: () => ctx.run(() => restorePoint(pt)),
        }, h("span", { class: "k-btn-lbl", html: icon("restore") }, "换回导入前的存档"));
        if (actWhy) setHold(retBtn, actWhy);
        acts.appendChild(retBtn);
      }
      if (DELETABLE.has(pt.state)) {
        const delBtn = h("button", {
          type: "button",
          class: "k-btn-ico",
          "aria-label": "删除恢复点",
          "data-tip": actWhy || "删除恢复点",
          html: icon("trash"),
          onclick: () => ctx.run(() => deletePoint(pt)),
        });
        if (actWhy) setHold(delBtn, actWhy);
        acts.appendChild(delBtn);
      }
      const sizes = [
        pt.oldBytes > 0 ? `原存档 ${fmtBytes(pt.oldBytes)}` : "",
        pt.keptBytes > 0 ? `已保留地图 ${fmtBytes(pt.keptBytes)}` : "",
      ].filter(Boolean).join(" · ");
      const date = fmtDate(pt.created);
      const line = [date ? `${date} 导入` : "", pt.source, sizes].filter(Boolean).join(" · ");
      // 要人动手的：原因和要看的文件夹直接写出来（局域网设备上后端只给一句「在这台电脑上查看」，不给路径）
      const manual = pt.state === "stuck" || pt.state === "unreadable";
      const where = (manual && pt.stuck) || [];
      return h("div", { class: "wd-pt", "data-pt-id": pt.id },
        h("div", { class: "wd-pn" },
          h("span", { class: "wd-pn-nm", text: pt.candidate || pt.source || (pt.state === "unreadable" ? "无法读取的换地图记录" : pt.id) }),
          h("span", { class: `wd-tag ${tagCls}`.trim(), "data-tip": tagTip + (pt.error ? `\n原因：${pt.error}` : ""), text: tagText }),
          h("span", { class: "k-sp" }),
          acts,
        ),
        line ? h("div", { class: "wd-ps", text: line }) : null,
        manual && (pt.error || where.length)
          ? h("div", { class: "wd-pw" },
              pt.error ? h("div", { text: `原因：${pt.error}` }) : null,
              where.length ? h("div", { text: "请检查以下文件夹：" }) : null,
              ...where.map(x => h("div", { class: "k-mono", text: x })),
            )
          : null,
      );
    }));

    const ptsLw = h("div", { class: "wd-lw" },
      ptsList,
      status.points.length ? null : h("div", { class: "wd-none", text: "暂无恢复点" }),
    );
    scrolls.push(attachVScroll({ wrap: ptsLw, list: ptsList }));

    const rightCol = h("section", { class: "wd-col wd-pts" },
      openWorldBtn ? h("div", { class: "wd-fd" }, openWorldBtn) : null,
      h("div", { class: "wd-hd" + (openWorldBtn ? " has-fd" : "") }, // has-fd 给右上角那颗让位
        h("span", { class: "wd-t", text: "恢复点" }),
        h("span", { class: "wd-n", text: status.points.length ? String(status.points.length) : "" }),
      ),
      ptsLw,
    );

    ctx.el.replaceChildren(h("div", { class: "wd-map" }, h("div", { class: "wd-home" }, leftCol, rightCol)));
  }

  const issueList = list => h("div", { class: "wd-issues" }, ...list.map(it => h("div", {
    class: `wd-nt is-${it.sev || "info"}`,
  },
    h("span", { html: icon(it.sev === "block" || it.sev === "confirm" || it.sev === "warn" ? "warn" : "info") }).firstElementChild,
    h("span", { text: it.msg }),
  )));

  function renderPick() {
    const cands = (scan && scan.candidates) || [];
    const cur = cands.find(c => c.id === pickedCandId) || cands[0];
    const isBlocked = c => Array.isArray(c.issues) && c.issues.some(x => x.sev === "block");

    const cov = h("div", { class: "wd-cov" },
      h("span", { class: "px-avatar", "data-core": "vanilla", html: pxSvg("vanilla", 32) }),
      h("div", { class: "wd-ct" },
        h("div", { class: "wd-cn", text: (scan.source && scan.source.name) || "地图来源" }),
        h("div", { class: "wd-cs", text: `${cands.length} 张地图 · 共 ${fmtBytes(scan.bytes)}` }),
      ),
    );

    const candList = h("div", { class: "wd-list" }, ...cands.map(c => {
      const blocked = isBlocked(c);
      return h("div", {
        class: "wd-cand" + (c.id === cur.id ? " is-on" : "") + (blocked ? " is-off" : ""),
        "data-cand-id": c.id,
        onclick: () => { if (!blocked) { pickedCandId = c.id; render(); } },
      },
        h("span", { class: "wd-ci", html: icon("map") }),
        h("div", { class: "wd-cm" },
          h("div", { class: "wd-cm-n", text: (c.meta && c.meta.levelName) || c.folderName || c.id }),
          h("div", { class: "wd-cm-s", text: `${c.root || c.folderName || ""} · ${fmtBytes(c.bytes)}` }),
        ),
        blocked ? h("span", { class: "wd-tag is-bad", "data-tip": c.issues.filter(x => x.sev === "block").map(x => x.msg).join("\n"), text: "无法导入" }) : null,
      );
    }));
    const candLw = h("div", { class: "wd-lw" }, candList);
    scrolls.push(attachVScroll({ wrap: candLw, list: candList }));

    const dimsText = (cur.dimensions || []).map(d => (d.id === "minecraft:overworld" ? "主世界" : d.id === "minecraft:the_nether" ? "下界" : d.id === "minecraft:the_end" ? "末地" : d.id)).join(" · ") || "主世界";
    const readmeNode = cur.readme && cur.readme.length
      ? h("dd", null,
          h("span", { class: "k-mono", text: cur.readme[0] }),
          h("button", {
            type: "button",
            class: "k-btn-ico",
            "aria-label": "查看说明书",
            "data-tip": "查看说明书（纯文本）",
            html: icon("doc"),
            onclick: () => ctx.run(() => showReadme(cur, cur.readme[0])),
          }),
        )
      : h("dd", { class: "k-faint", text: "无" });

    const facts = h("dl", { class: "wd-facts" },
      h("dt", { text: "保存于" }), h("dd", { class: "k-mono", text: (cur.meta && cur.meta.versionName) || "未记录" }),
      h("dt", { text: "维度" }), h("dd", { text: dimsText }),
      h("dt", { text: "数据包" }), h("dd", { text: cur.datapacks && cur.datapacks.length ? cur.datapacks.join("、") : "无" }),
      h("dt", { text: "资源包" }), h("dd", { text: cur.resourcePack ? "resources.zip（不会自动下发）" : "无" }),
      h("dt", { text: "玩家进度" }), h("dd", { text: cur.playerFiles > 0 ? `${cur.playerFiles} 份玩家数据` : "无" }),
      h("dt", { text: "说明书" }), readmeNode,
    );

    // 这张地图自己的问题（一张都不能用时原因只写在这里，不在 scan.issues 里）
    const curIssues = Array.isArray(cur.issues) && cur.issues.length ? issueList(cur.issues) : null;

    const nextBtn = h("button", {
      type: "button",
      class: "k-btn k-btn-pri",
      onclick: () => ctx.run(() => busyWhile(nextBtn, openPlan)),
    }, "下一步：核对计划");
    if (isBlocked(cur)) setHold(nextBtn, "当前选中的地图损坏，无法导入");

    ctx.el.replaceChildren(h("div", { class: "wd-map" }, h("div", { class: "wd-flow" },
      cov,
      h("div", { class: "wd-scols" },
        h("section", { class: "wd-col" }, h("div", { class: "wd-hd" }, h("span", { class: "wd-t", text: "地图" }), h("span", { class: "wd-n", text: String(cands.length) })), candLw),
        h("section", { class: "wd-col" }, h("div", { class: "wd-hd" }, h("span", { class: "wd-t", text: "地图详情" })), curIssues, facts),
      ),
      h("div", { class: "wd-foot" },
        h("button", { type: "button", class: "k-btn", text: "上一步", onclick: () => { resetFlow(); render(); } }),
        h("span", { class: "k-sp" }),
        nextBtn,
      ),
    )));
  }

  function renderCheck() {
    const [relCls, relText] = relationMeta(plan.relation);
    const issuesEl = issueList(plan.issues || []);
    const issuesLw = h("div", { class: "wd-lw" }, issuesEl);
    scrolls.push(attachVScroll({ wrap: issuesLw, list: issuesEl }));

    const leftCol = h("section", { class: "wd-col" },
      h("div", { class: "wd-rel" },
        h("div", { class: "wd-rv" }, h("div", { class: "wd-rv-k", text: "目标服务器" }), h("div", { class: "wd-rv-v", text: `${instName} · ${plan.mc}` })),
        h("span", { class: "k-sp" }),
        h("span", { class: `wd-tag ${relCls}`, text: relText }),
      ),
      h("dl", { class: "wd-facts" },
        h("dt", { text: "替换目录" }), h("dd", { class: "k-mono", text: (plan.replace || []).join("、") || "新建存档目录" }),
        h("dt", { text: "所需空间" }), h("dd", { text: `${fmtBytes(plan.needBytes)}（可用 ${fmtBytes(plan.freeBytes)}）` }),
      ),
      issuesLw,
    );

    const hasSettings = Array.isArray(plan.settings) && plan.settings.length > 0;
    let rightCol = null;
    if (hasSettings) {
      const setsWrap = h("div", { class: "wd-sets" }, ...plan.settings.map(s => {
        const sw = createSwitch({
          label: SET_NAME[s.key] || s.key,
          checked: selectedSettings.has(s.key),
          onChange: on => { if (on) selectedSettings.add(s.key); else selectedSettings.delete(s.key); },
        });
        return h("div", { class: "wd-set-row" },
          sw.el,
          h("span", { class: "wd-set-val", text: `${SET_VAL[s.before] || s.before} → ${SET_VAL[s.after] || s.after}` }),
        );
      }));
      rightCol = h("section", { class: "wd-col" },
        h("div", { class: "wd-hd" }, h("span", { class: "wd-t", text: "可同时调整的设置" })),
        setsWrap,
      );
    }

    const strip = h("div", { class: "wd-strip" });
    if (plan.blocked) {
      strip.appendChild(h("span", { class: "k-danger-text", text: "存在无法导入的阻断项，请更换地图或使用更高版本服务器。" }));
    } else {
      if (plan.needConfirm) {
        const ackSw = createSwitch({
          label: "我已了解上述版本或存档提示",
          checked: ackChecked,
          onChange: on => { ackChecked = on; strip.classList.remove("is-bad"); },
        });
        strip.appendChild(ackSw.el);
      }
      if (plan.mustStop) {
        const stopSw = createSwitch({
          label: "先停止服务器再替换地图",
          checked: stopChecked,
          onChange: on => { stopChecked = on; strip.classList.remove("is-bad"); },
        });
        strip.appendChild(stopSw.el);
      }
      if (!plan.needConfirm && !plan.mustStop) {
        strip.appendChild(h("span", { class: "k-muted", text: "核对无阻断项，原存档将保留在恢复点中。" }));
      }
    }

    const goBtn = h("button", {
      type: "button",
      class: "k-btn k-btn-pri",
      onclick: () => ctx.run(() => startImport(strip)),
    }, plan.mustStop ? "停服并导入" : "开始导入");
    if (plan.blocked) setHold(goBtn, "存在阻断项，无法导入");

    ctx.el.replaceChildren(h("div", { class: "wd-map" }, h("div", { class: "wd-flow" },
      h("div", { class: "wd-scols" + (hasSettings ? "" : " is-one") }, leftCol, rightCol),
      strip,
      h("div", { class: "wd-foot" },
        h("button", { type: "button", class: "k-btn", text: "上一步", onclick: () => { screen = "pick"; render(); } }),
        h("span", { class: "k-sp" }),
        goBtn,
      ),
    )));
  }

  function stepIconHTML(statusName) {
    if (statusName === "done") return icon("check");
    if (statusName === "running") return icon("spinner", "k-spin");
    if (statusName === "error") return icon("x");
    if (statusName === "cancelled") return '<span class="wd-dash"></span>';
    return '<span class="wd-dot"></span>';
  }

  function stepClassName(statusName) {
    if (statusName === "done") return "wd-step is-done";
    if (statusName === "running") return "wd-step is-run";
    if (statusName === "error") return "wd-step is-err";
    if (statusName === "cancelled") return "wd-step is-cx";
    return "wd-step";
  }

  function mountTaskView() {
    const stepsEl = h("div", { class: "wd-steps" });
    const xpCells = Array.from({ length: 30 }, () => h("i"));
    const xpBar = h("div", { class: "wd-xp" }, ...xpCells);
    const logList = h("div", { class: "wd-log-list" });
    const logWrap = h("div", { class: "wd-log" }, logList);
    const msgEl = h("div", { class: "wd-msg", hidden: true });

    const againBtn = h("button", {
      type: "button",
      class: "k-btn",
      "data-wd-act": "again",
      hidden: true,
      onclick: () => ctx.run(() => busyWhile(againBtn, async () => {
        stopTaskPoll();
        taskRefs = null;
        await openPlan();
      })),
    }, h("span", { class: "k-btn-lbl", html: icon("refresh") }, "重新核对地图"));

    const cancelBtn = h("button", {
      type: "button",
      class: "k-btn",
      "data-wd-act": "cancel",
      text: "取消换地图",
      onclick: () => ctx.run(async () => {
        if (cancelBusy || !taskSnap || taskSnap.ended || taskSnap.cancelling || !taskWorldMeta.canCancel) return;
        const choice = await ctx.wait(confirm({
          title: "取消换地图？",
          body: "取消后不会替换任何文件，原存档保持不变。",
          icon: "warn",
          danger: true,
          width: 380,
          okText: "取消换地图",
          cancelText: "继续换地图",
        }));
        if (choice !== "ok") return;
        // B4-10：确认框期间任务可能已结束或进入不可取消阶段，确认后再次核对世界状态再决定是否发取消请求
        if (cancelBusy || !taskSnap || taskSnap.ended || taskSnap.cancelling || !taskWorldMeta.canCancel) {
          patchTaskView();
          return;
        }
        cancelBusy = true;
        patchTaskView();
        let freshCan = taskWorldMeta.canCancel;
        let stillRunning = true;
        try {
          try {
            const wRes = await ctx.api.get(`/api/instances/${encName}/world`);
            if (wRes && wRes.task && wRes.task.id === taskId) {
              freshCan = !!wRes.task.canCancel;
              taskWorldMeta = { canCancel: freshCan, cancelWhy: wRes.task.cancelWhy || "" };
            } else {
              stillRunning = false;
            }
          } catch (e) {
            if (isLeft(e)) throw e;
          }
          if (!stillRunning || !taskSnap || taskSnap.ended || taskSnap.cancelling || !freshCan) {
            patchTaskView();
            return;
          }
          await ctx.api.post("/api/world/cancel", { taskId });
          cancelRequested = true;
          if (taskSnap && !taskSnap.ended) taskSnap.cancelling = true;
          patchTaskView();
        } catch (e) {
          if (isLeft(e)) throw e;
          toastErr("无法取消任务", e);
        } finally {
          cancelBusy = false;
          patchTaskView();
        }
      }),
    });

    const doneBtn = h("button", {
      type: "button",
      class: "k-btn k-btn-pri",
      "data-wd-act": "done",
      hidden: true,
      text: "完成",
      onclick: () => { resetFlow(); ctx.run(loadStatus); },
    });

    const foot = h("div", { class: "wd-foot" }, againBtn, h("span", { class: "k-sp" }), cancelBtn, doneBtn);
    ctx.el.replaceChildren(h("div", { class: "wd-map" }, h("div", { class: "wd-flow" },
      h("section", { class: "wd-col wd-task" },
        stepsEl,
        h("div", { class: "wd-prog" }, xpBar, logWrap, msgEl),
      ),
      foot,
    )));
    const logScroll = attachVScroll({ wrap: logWrap, list: logList });
    scrolls.push(logScroll);

    taskRefs = {
      stepsEl,
      stepRows: [],
      xpBar,
      xpCells,
      logList,
      logScroll,
      logCount: 0,
      msgEl,
      msgSig: "",
      againBtn,
      cancelBtn,
      doneBtn,
    };
    patchTaskView();
  }

  function patchTaskView() {
    if (!taskRefs || screen !== "task") return;
    const snap = taskSnap || { title: "正在替换地图…", steps: [], log: [], ended: false };
    const isCancelled = !!(snap.ended && snap.cancelled);
    const isError = !!(snap.ended && snap.error && !snap.cancelled);
    const isOk = !!(snap.ended && !snap.error && !snap.cancelled);

    // 1. 步骤（B4-10：4 步进度，过滤末尾「完成」；原地更新图标与类名）
    const rawSteps = Array.isArray(snap.steps) ? snap.steps : [];
    const steps = rawSteps.filter((st, idx) => !(idx === rawSteps.length - 1 && st && st.name === "完成"));
    if (steps.length !== taskRefs.stepRows.length) {
      taskRefs.stepRows = steps.map(st => {
        const icEl = h("span", { class: "wd-step-ic" });
        const nmEl = h("span", { text: st.name });
        const rowEl = h("div", { class: "wd-step" }, icEl, nmEl);
        return { rowEl, icEl, nmEl, status: "" };
      });
      taskRefs.stepsEl.replaceChildren(...taskRefs.stepRows.map(r => r.rowEl));
    }
    steps.forEach((st, idx) => {
      const r = taskRefs.stepRows[idx];
      if (!r) return;
      let stKey = st.status || "pending";
      if (isCancelled && (stKey === "running" || stKey === "error")) stKey = "cancelled";
      if (r.nmEl.textContent !== st.name) r.nmEl.textContent = st.name;
      if (r.status !== stKey) {
        r.status = stKey;
        r.rowEl.className = stepClassName(stKey);
        r.icEl.innerHTML = stepIconHTML(stKey);
      }
    });

    // 2. 30 格进度条
    const pct = snap.total > 0 ? Math.min(100, Math.round((snap.done / snap.total) * 100)) : (isOk ? 100 : 0);
    const onCount = Math.round((pct / 100) * 30);
    taskRefs.xpBar.classList.toggle("is-done", !!snap.ended);
    for (let i = 0; i < 30; i++) {
      taskRefs.xpCells[i].classList.toggle("is-on", i < onCount);
    }

    // 3. 日志增量追加（绝不重建已有行）
    const logArr = Array.isArray(snap.log) ? snap.log : [];
    if (logArr.length < taskRefs.logCount) {
      taskRefs.logList.replaceChildren();
      taskRefs.logCount = 0;
    }
    if (logArr.length > taskRefs.logCount) {
      const frag = document.createDocumentFragment();
      for (let i = taskRefs.logCount; i < logArr.length; i++) {
        const line = logArr[i];
        frag.appendChild(h("div", {
          class: "wd-log-line" + (isError && snap.error && (line === snap.error || line.includes(snap.error)) ? " is-err" : ""),
          text: line,
        }));
      }
      taskRefs.logList.appendChild(frag);
      taskRefs.logCount = logArr.length;
      taskRefs.logList.scrollTop = taskRefs.logList.scrollHeight;
      taskRefs.logScroll.paint();
    }

    // 4. 结束提示（照草图 detail-world.js:682-687）
    const msgSig = snap.ended ? JSON.stringify([isOk, isCancelled, isError, snap.errHint || "", snap.error || ""]) : "";
    if (msgSig !== taskRefs.msgSig) {
      taskRefs.msgSig = msgSig;
      if (!snap.ended) {
        taskRefs.msgEl.hidden = true;
        taskRefs.msgEl.replaceChildren();
      } else if (isOk) {
        taskRefs.msgEl.hidden = false;
        taskRefs.msgEl.className = "wd-msg is-ok";
        taskRefs.msgEl.replaceChildren(
          h("span", { class: "wd-msg-main" },
            h("span", { html: icon("check") }).firstElementChild,
            h("span", { text: "地图已替换完成。" }),
          ),
        );
      } else if (isCancelled) {
        taskRefs.msgEl.hidden = false;
        taskRefs.msgEl.className = "wd-msg is-cx";
        taskRefs.msgEl.replaceChildren(
          h("span", { class: "wd-msg-main" },
            h("span", { html: icon("info") }).firstElementChild,
            h("span", { text: "已取消换地图：未替换任何文件，原存档未变动。" }),
          ),
        );
      } else {
        taskRefs.msgEl.hidden = false;
        taskRefs.msgEl.className = "wd-msg is-err";
        const errHintText = snap.errHint || "请查看上方过程记录中的具体报错原因";
        const copyBtn = createCopyButton({
          text: () => String(snap.error || ""),
          label: "复制报错信息",
          tip: "复制报错信息",
        });
        taskRefs.msgEl.replaceChildren(
          h("span", { class: "wd-msg-main" },
            h("span", { html: icon("warn") }).firstElementChild,
            h("span", { text: "导入未完成，已退回导入前的存档。" }),
          ),
          h("span", { class: "wd-msg-sub" },
            h("span", { text: errHintText }),
            copyBtn,
          ),
        );
      }
    }

    // 5. 底栏固定按钮原地更新（不替换 DOM 节点）
    if (!snap.ended) {
      taskRefs.againBtn.hidden = true;
      taskRefs.doneBtn.hidden = true;
      taskRefs.cancelBtn.hidden = false;
      if (snap.cancelling) {
        taskRefs.cancelBtn.disabled = true;
        setHold(taskRefs.cancelBtn, "");
        if (!taskRefs.cancelBtn.querySelector(".k-spin")) {
          taskRefs.cancelBtn.replaceChildren(h("span", { class: "k-btn-lbl", html: icon("spinner", "k-spin") }, "正在取消"));
        }
      } else if (!taskWorldMeta.canCancel) {
        taskRefs.cancelBtn.disabled = false;
        taskRefs.cancelBtn.textContent = "取消换地图";
        setHold(taskRefs.cancelBtn, taskWorldMeta.cancelWhy || "已开始替换存档，无法取消；若出错将自动退回原存档");
      } else {
        taskRefs.cancelBtn.disabled = cancelBusy;
        taskRefs.cancelBtn.textContent = "取消换地图";
        setHold(taskRefs.cancelBtn, "");
        setTip(taskRefs.cancelBtn, "地图正在复制，原存档尚未变动");
      }
    } else if (isOk) {
      taskRefs.cancelBtn.hidden = true;
      taskRefs.againBtn.hidden = true;
      taskRefs.doneBtn.hidden = false;
      taskRefs.doneBtn.textContent = "完成";
    } else {
      // 出错或已取消：左「重新核对地图」（有扫描时）、右「返回换地图」
      taskRefs.cancelBtn.hidden = true;
      taskRefs.againBtn.hidden = !(scan && pickedCandId);
      taskRefs.doneBtn.hidden = false;
      taskRefs.doneBtn.textContent = "返回换地图";
    }
  }

  function render() {
    clearScrolls();
    if (screen === "pick") renderPick();
    else if (screen === "check") renderCheck();
    else if (screen === "task") mountTaskView();
    else renderHome();
  }

  ctx.el.replaceChildren(skeletonRows({ count: 6, widths: [60, 50, 68, 44, 56, 40] }));
  ctx.run(loadStatus);

  return {
    onInstUpdate(nextInst, nextLocal) {
      const prevStatus = inst ? inst.status : "";
      inst = nextInst;
      local = nextLocal;
      if (firstLoaded && screen === "home" && (inst && inst.status) !== prevStatus) render();
    },
    destroy() {
      stopTaskPoll();
      discardPendingScan();
      clearScrolls();
    },
  };
}
