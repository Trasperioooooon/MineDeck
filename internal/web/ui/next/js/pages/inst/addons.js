// 服务器详情页 · 插件 / 模组标签（B4-11 / B4-12 / C5 / A31）。
// - 核心为 other 时单栏展示已安装文件，不提供 Modrinth 推荐、安装与更新（C5）；
// - 其余核心双栏复用 parts/mod-cart.js（mode: "instance"），左栏顶部分段切换「已安装 / 添加」，右栏常驻「待装清单」；
// - 运行中置灰已安装列表的开关、删除与更新按钮并给出原因，待装清单安装后标「重启后生效」。

import { isLeft } from "../../core/api.js";
import { h } from "../../core/dom.js";
import { env } from "../../core/env.js";
import { openURL } from "../../core/host.js";
import { confirm } from "../../kit/confirm.js";
import { createField } from "../../kit/field.js";
import { setHold } from "../../kit/hold.js";
import { attachVScroll } from "../../kit/scroll.js";
import { createSeg } from "../../kit/seg.js";
import { emptyState, errorState, skeletonRows } from "../../kit/states.js";
import { removeRow } from "../../kit/swap.js";
import { createSwitch } from "../../kit/switch.js";
import { setTip } from "../../kit/tip.js";
import { toast, toastErr } from "../../kit/toast.js";
import { icon } from "../../lib/icons.js";
import { coreLabel } from "../../parts/inst-util.js";
import { createModCart, styles as modCartStyles } from "../../parts/mod-cart.js";

export const styles = [...modCartStyles, "pages/inst-addons.css"];

const PLUGIN_CORES = new Set(["paper", "purpur", "leaves", "folia", "velocity", "waterfall"]);

function canonicalFile(file) {
  return String(file || "").replace(/\.disabled$/i, "");
}

function nounOf(core) {
  return PLUGIN_CORES.has(String(core || "").toLowerCase()) ? "插件" : "模组";
}

function hueOf(key) {
  let sum = 0;
  for (const ch of String(key || "")) sum += ch.charCodeAt(0);
  return sum % 10;
}

function makeTile(name, key, iconUrl) {
  const clean = String(name || "?");
  const first = (clean.replace(/^[^A-Za-z]*\s?/, "")[0] || clean[0] || "?").toUpperCase();
  const tile = h("span", {
    class: "ad-tile" + (iconUrl ? " is-img" : ""),
    "data-hue": String(hueOf(key || clean)),
    text: first,
  });
  if (iconUrl) {
    const img = h("img", { src: iconUrl, alt: "", loading: "lazy" });
    img.addEventListener("error", () => {
      tile.classList.remove("is-img");
      img.remove();
    });
    tile.appendChild(img);
  }
  return tile;
}

/** 计算前端悬停提示用的双向联动更新伙伴名称（与后端 PlanAddonUpdates 口径一致）。 */
function linkedUpdatePartners(items, targetFile) {
  const byFile = new Map(items.map(it => [it.file, it]));
  const dependents = new Map();
  for (const it of items) {
    for (const req of it.needs || []) {
      if (!dependents.has(req)) dependents.set(req, []);
      dependents.get(req).push(it.file);
    }
  }
  const seen = new Set([targetFile]);
  const queue = [targetFile];
  const extras = [];
  for (let idx = 0; idx < queue.length; idx++) {
    const cur = byFile.get(queue[idx]);
    if (!cur) continue;
    for (const preF of cur.needs || []) {
      const pre = byFile.get(preF);
      if (pre && pre.update && !seen.has(preF)) {
        seen.add(preF);
        queue.push(preF);
        extras.push(pre.name);
      }
    }
    for (const depF of dependents.get(cur.file) || []) {
      const dep = byFile.get(depF);
      if (dep && dep.update && !seen.has(depF)) {
        seen.add(depF);
        queue.push(depF);
        extras.push(dep.name);
      }
    }
  }
  return extras;
}

export async function mount(ctx, shell) {
  const encName = encodeURIComponent(shell.name);
  let inst = shell.getInst();
  let local = shell.isLocal();
  let addonsData = null;
  let viewMode = "installed"; // "installed" | "add"
  let filterQ = "";
  let checkingUpdates = false;
  let bgInFlight = false;
  let fetchSeq = 0;
  let bgSeq = 0;
  let mutGen = 0;
  let installGen = 0;
  const togglingCanon = new Map(); // canonicalFile -> pending enable boolean
  const deletingCanon = new Set(); // canonicalFile -> deleting in flight
  const deletedAtGen = new Map();  // canonicalFile -> mutGen when deleted
  let updatingFiles = new Set(); // 当前正在更新中的文件名集合（"*" 代表全部更新）
  let installing = false;
  const justUpdated = new Map(); // file -> { to, viaName }
  const restartFiles = new Set(); // 运行中新安装或改动需重启生效的文件名

  let modCart = null;
  let seg = null;
  let filterField = null;
  let instScroll = null;
  let otherTitleEl = null;
  let noticeSlot = null;
  let rowsSlot = null;
  let emptySlot = null;
  const rowRecs = new Map(); // file -> { item, rowEl, sw, tileSlot, tileSig, nameEl, tagsSlot, fileEl, verEl, actsSlot }

  const page = h("div", { class: "ad-page ad-mode-installed" });
  ctx.el.replaceChildren(page);

  function noun() {
    return nounOf(inst && inst.core);
  }

  function isStopped() {
    return !inst || inst.status === "stopped";
  }

  function openFolder() {
    const sub = (addonsData && addonsData.dir) || (noun() === "插件" ? "plugins" : "mods");
    ctx.run(async () => {
      try {
        await ctx.api.post(`/api/instances/${encName}/opendir?sub=${encodeURIComponent(sub)}`);
      } catch (e) {
        if (!isLeft(e)) toastErr("无法打开文件夹", e);
      }
    });
  }

  function recalcAddonsCounts() {
    if (!addonsData || !Array.isArray(addonsData.items)) return;
    addonsData.count = addonsData.items.length;
    addonsData.disabled = addonsData.items.filter(x => x.disabled).length;
    addonsData.updatable = addonsData.items.filter(x => x.update).length;
  }

  // 后台 ?updates=1 或刷新等待期间若发生本地变更，仅按规范文件名合入 Modrinth 识别信息与 update，绝不覆写文件启用态或复活已删项
  function mergeUpdatesIntoCurrent(bgData, { includeNew = false, startMutGen = 0 } = {}) {
    if (!addonsData || !Array.isArray(addonsData.items)) return { addedMissing: false };
    const bgItems = (bgData && Array.isArray(bgData.items)) ? bgData.items : [];
    const bgByCanon = new Map();
    for (const bg of bgItems) {
      if (bg && bg.file) bgByCanon.set(canonicalFile(bg.file), bg);
    }
    const curByCanon = new Map();
    for (const cur of addonsData.items) {
      if (cur && cur.file) curByCanon.set(canonicalFile(cur.file), cur);
    }

    let hasSnapshotGap = false;
    for (const cur of addonsData.items) {
      const canon = canonicalFile(cur.file);
      const bg = bgByCanon.get(canon);
      if (!bg) {
        hasSnapshotGap = true;
        continue;
      }
      cur.recognized = !!bg.recognized;
      if (!cur.id && bg.id) cur.id = bg.id;
      if (bg.name) cur.name = bg.name;
      if (bg.version) cur.version = bg.version;
      cur.projectId = bg.projectId || "";
      cur.slug = bg.slug || "";
      cur.projectUrl = bg.projectUrl || "";
      cur.iconUrl = bg.iconUrl || "";
      if ("description" in bg) cur.description = bg.description;
      if ("summary" in bg) cur.summary = bg.summary;
      if ("author" in bg) cur.author = bg.author;
      if (Array.isArray(bg.needs)) {
        const mappedNeeds = [];
        for (const reqFile of bg.needs) {
          const target = curByCanon.get(canonicalFile(reqFile));
          if (target && target.file !== cur.file && !mappedNeeds.includes(target.file)) {
            mappedNeeds.push(target.file);
          }
        }
        cur.needs = mappedNeeds.length ? mappedNeeds : undefined;
      } else {
        cur.needs = undefined;
      }
      if (!cur.disabled && Array.isArray(bg.missingDeps) && bg.missingDeps.length) {
        cur.missingDeps = [...bg.missingDeps];
        cur.missingSlugs = bg.missingSlugs ? { ...bg.missingSlugs } : undefined;
      } else {
        cur.missingDeps = undefined;
        cur.missingSlugs = undefined;
      }
      cur.update = bg.update ? { ...bg.update } : undefined;
    }

    if (includeNew) {
      for (const bg of bgItems) {
        if (!bg || !bg.file) continue;
        const canon = canonicalFile(bg.file);
        if (curByCanon.has(canon)) continue;
        if ((deletedAtGen.get(canon) || 0) > startMutGen) continue;
        addonsData.items.push(bg);
        curByCanon.set(canon, bg);
      }
    }

    if (bgData && Number(bgData.needJava) > 0) {
      addonsData.needJava = bgData.needJava;
    }
    recalcAddonsCounts();
    return { addedMissing: hasSnapshotGap };
  }

  // fresh：人点了「刷新」，后端不用几分钟内记下的 Modrinth 查询结果、重新检查更新
  async function fetchAddons(checkUpdates = true, fresh = false) {
    const seq = ++fetchSeq;
    const startMutGen = mutGen;
    const qs = (checkUpdates ? "?updates=1" : "?updates=0") + (fresh ? "&fresh=1" : "");
    const data = await ctx.api.get(`/api/instances/${encName}/addons${qs}`);
    if (seq !== fetchSeq) return null;
    if (!addonsData || mutGen === startMutGen) {
      addonsData = data;
    } else {
      mergeUpdatesIntoCurrent(data, { includeNew: true, startMutGen });
    }
    return addonsData;
  }

  async function pollTask(taskId, onTick) {
    for (;;) {
      const snap = await ctx.api.get(`/api/tasks/${encodeURIComponent(taskId)}`);
      if (onTick) onTick(snap);
      if (snap && snap.ended) {
        if (snap.error) throw new Error(snap.error);
        return snap;
      }
      await ctx.wait(new Promise(r => setTimeout(r, 320)));
    }
  }

  // ---- 更新任务（单项联动或全部更新，不弹确认、就地转圈） ----
  async function runUpdate(files) {
    if (updatingFiles.size > 0 || !isStopped()) return;
    if (files && files.length) files.forEach(f => updatingFiles.add(f));
    else updatingFiles.add("*");
    paintInstalledArea();

    try {
      const res = await ctx.api.post(`/api/instances/${encName}/mods/update`, files && files.length ? { files } : {});
      const tid = res && res.taskId;
      if (!tid) throw new Error("未返回任务编号");
      const snap = await pollTask(tid);
      mutGen++;
      let updatedList = [];
      try {
        const parsed = JSON.parse(snap.result || "[]");
        if (Array.isArray(parsed)) updatedList = parsed;
      } catch { /* 非 JSON 结果时忽略细节 */ }

      justUpdated.clear();
      for (const u of updatedList) {
        if (u && u.file) {
          justUpdated.set(u.file, { to: u.to || "", viaName: u.reason && u.viaName ? u.viaName : "" });
        }
      }
      bgInFlight = false;
      checkingUpdates = false;
      const fresh = await fetchAddons(true);
      if (fresh) {
        syncSegAndCartIds();
        paintInstalledArea();
      }
    } catch (e) {
      if (!isLeft(e)) toastErr("更新失败", e);
    } finally {
      updatingFiles.clear();
      paintInstalledArea();
    }
  }

  // ---- 启用 / 停用开关（三.4：只原地更新该行，不重建整个列表） ----
  async function runToggle(item, enable, sw) {
    const oldFile = item.file;
    const canon = canonicalFile(oldFile);
    if (togglingCanon.has(canon) || deletingCanon.has(canon)) {
      sw.setChecked(!enable, { silent: true });
      return;
    }
    togglingCanon.set(canon, enable);
    mutGen++;
    try {
      const res = await ctx.api.post(`/api/instances/${encName}/mods/toggle`, { file: oldFile, enable });
      const nextFile = (res && res.file) || (enable ? oldFile.replace(/\.disabled$/i, "") : `${oldFile}.disabled`);
      item.file = nextFile;
      item.disabled = !enable;
      if (!isStopped()) restartFiles.add(nextFile);
      const rec = rowRecs.get(oldFile);
      if (rec) {
        if (oldFile !== nextFile) {
          rowRecs.delete(oldFile);
          rowRecs.set(nextFile, rec);
        }
        togglingCanon.delete(canon);
        updateRowContent(rec, item, (addonsData && addonsData.items) || []);
      }
      recalcAddonsCounts();
      syncSegAndCartIds();
      applyFilter();
    } catch (e) {
      togglingCanon.delete(canon);
      if (!isLeft(e)) {
        sw.setChecked(!enable, { silent: true });
        toastErr("切换状态失败", e);
      }
    } finally {
      togglingCanon.delete(canon);
    }
  }

  // ---- 删除到 .minedeck/已删除/（保留最近 5 次） ----
  async function runDelete(item, rowEl) {
    const canon = canonicalFile(item.file);
    if (deletingCanon.has(canon) || togglingCanon.has(canon)) return;
    const dir = (addonsData && addonsData.dir) || "mods";
    const choice = await ctx.wait(confirm({
      title: `删除「${item.name || item.file}」？`,
      body: `文件将移入服务器文件夹下的 .minedeck/已删除/${dir}/（保留最近 5 次），需要时可手动移回。`,
      icon: "trash",
      danger: true,
      width: 420,
      okText: "删除",
      cancelText: "取消",
    }));
    if (choice !== "ok") return;
    const targetFile = item.file;
    const targetCanon = canonicalFile(targetFile);
    if (deletingCanon.has(targetCanon) || togglingCanon.has(targetCanon)) return;
    deletingCanon.add(targetCanon);
    mutGen++;
    try {
      await ctx.api.post(`/api/instances/${encName}/mods/delete`, { file: targetFile });
      deletedAtGen.set(targetCanon, mutGen);
      rowRecs.delete(targetFile);
      if (addonsData && Array.isArray(addonsData.items)) {
        addonsData.items = addonsData.items.filter(x => x.file !== targetFile);
        recalcAddonsCounts();
      }
      syncSegAndCartIds();
      paintHeaderActions();
      applyFilter();
      rowEl.dataset.removing = "1";
      await removeRow(rowEl);
      if (instScroll) requestAnimationFrame(() => instScroll && instScroll.paint());
    } catch (e) {
      if (!isLeft(e)) toastErr("删除失败", e);
    } finally {
      deletingCanon.delete(targetCanon);
    }
  }

  // 清单在别处改过，后端核对不上、没有装：把现在的清单取回来，看过再点。不取的话每次都拿旧的去对，一直装不了
  async function reloadLists() {
    if (modCart) modCart.reload();
    try {
      const fresh = await ctx.api.get(`/api/instances/${encName}/addons?updates=0`);
      if (!addonsData) return;
      if (fresh && fresh.draft) addonsData.draft = fresh.draft;
      else delete addonsData.draft;
      paintDraftBox();
    } catch (e) {
      if (isLeft(e)) throw e; // 取不到就留着原来的，再点一次还会来取
    }
  }

  // ---- 待装清单「全部安装」/「一并安装」（A31） ----
  async function runInstall(includeDraft = false) {
    if (installing) return;
    const prevFiles = new Set(((addonsData && addonsData.items) || []).map(x => x.file));
    const installBtn = page.querySelector(".mc-install-btn");
    installing = true;
    const setBtnBusy = txt => {
      if (!installBtn) return;
      installBtn.disabled = true;
      installBtn.replaceChildren(h("span", { html: icon("spinner", "k-spin") }).firstElementChild, document.createTextNode(txt));
    };
    setBtnBusy("正在安装…");

    try {
      // 刚点的「加入」「移除」还没回来：等落定了按那时的清单装，不然拿旧清单去核对，会被当成别处改过
      if (modCart) await ctx.wait(modCart.settled());
      const summary = modCart ? modCart.getSummary() : { items: [], local: [] };
      const expectSet = new Set((summary.items || []).map(x => x.projectId).filter(Boolean));
      const expectLocalSet = new Set((summary.local || []).map(x => x.sha1).filter(Boolean));
      if (includeDraft && addonsData && addonsData.draft) {
        for (const it of addonsData.draft.items || []) if (it && it.projectId) expectSet.add(it.projectId);
        for (const lf of addonsData.draft.local || []) if (lf && lf.sha1) expectLocalSet.add(lf.sha1);
      }
      const payload = {
        expect: [...expectSet],
        expectLocal: [...expectLocalSet],
        ...(includeDraft ? { includeDraft: true } : {}),
      };
      const res = await ctx.api.post(`/api/instances/${encName}/modcart/install`, payload);
      const tid = res && res.taskId;
      if (!tid) throw new Error("未返回任务编号");
      const snap = await pollTask(tid, s => {
        const curStep = s && Array.isArray(s.steps) ? s.steps.find(st => st.status === "running") : null;
        if (curStep) setBtnBusy(`${curStep.name}…`);
      });
      mutGen++;
      installGen++;
      const seqSnap = fetchSeq;
      const mutSnap = mutGen;
      const fresh = await ctx.api.get(`/api/instances/${encName}/addons?updates=0`);
      if (seqSnap === fetchSeq) {
        if (!addonsData || mutGen === mutSnap) {
          const prevUpdateByCanon = new Map(
            ((addonsData && addonsData.items) || []).filter(x => x.update).map(x => [canonicalFile(x.file), x.update]),
          );
          addonsData = fresh;
          for (const it of (addonsData && addonsData.items) || []) {
            deletedAtGen.delete(canonicalFile(it.file));
            if (!it.update) {
              const prevUp = prevUpdateByCanon.get(canonicalFile(it.file));
              if (prevUp) it.update = prevUp;
            }
          }
          recalcAddonsCounts();
        } else {
          const curByCanon = new Map((addonsData.items || []).map(x => [canonicalFile(x.file), x]));
          for (const it of (fresh && fresh.items) || []) {
            const canon = canonicalFile(it.file);
            deletedAtGen.delete(canon);
            if (!curByCanon.has(canon) && !((deletedAtGen.get(canon) || 0) > mutSnap)) {
              addonsData.items.push(it);
              curByCanon.set(canon, it);
            }
          }
          if (fresh && fresh.draft) addonsData.draft = fresh.draft;
          else delete addonsData.draft;
          recalcAddonsCounts();
        }
      }
      if (!isStopped()) {
        for (const it of (addonsData && addonsData.items) || []) {
          if (!prevFiles.has(it.file)) restartFiles.add(it.file);
        }
      }
      if (modCart) modCart.refresh();
      syncSegAndCartIds();
      paintDraftBox();
      paintInstalledArea();
      if (!bgInFlight && addonsData && !addonsData.noBrowse) ctx.run(loadUpdatesInBackground);
      if (snap && Array.isArray(snap.warnings) && snap.warnings.length) {
        toast(`安装完成，另有 ${snap.warnings.length} 条提醒`);
      } else {
        toast(isStopped() ? "安装完成" : "安装完成，重启服务器后生效");
      }
    } catch (e) {
      if (!isLeft(e)) toastErr("安装待装清单失败", e);
      if (e && e.status === 409) await reloadLists();
    } finally {
      installing = false;
      if (installBtn && installBtn.isConnected) {
        installBtn.disabled = false;
        const s = modCart ? modCart.getSummary() : { total: 0 };
        installBtn.textContent = s.total > 0 ? `全部安装 · ${s.total}` : "全部安装";
      }
    }
  }

  // ---- 视图引用 ----
  let instHeadActions = null;
  let instListWrap = null;
  let instListEl = null;
  let draftSlot = null;
  let openDirBtn = null;

  function syncSegAndCartIds() {
    const items = (addonsData && addonsData.items) || [];
    if (otherTitleEl) otherTitleEl.textContent = `已安装 (${items.length})`;
    if (seg) {
      const btn = seg.el.querySelector('button[data-val="installed"], button:first-of-type');
      if (btn) btn.textContent = `已安装 ${items.length}`;
      seg.place(false);
    }
    if (modCart) {
      const ids = items.map(x => x.projectId).filter(Boolean);
      modCart.setInstalledIds(ids);
    }
  }

  function paintDraftBox() {
    if (!draftSlot) return;
    draftSlot.replaceChildren();
    const draft = addonsData && addonsData.draft;
    if (!draft || !(draft.total > 0)) {
      draftSlot.hidden = true;
      return;
    }
    draftSlot.hidden = false;
    // 「一并安装」把这里的每一项都当成看过的交给后端核对，所以全部列出来，不能只写前几项
    const preview = [
      ...(draft.local || []).map(x => `${x.title || x.fileName}（本地文件）`),
      ...(draft.items || []).map(x => x.title || x.projectId),
    ].join("、");
    const box = h("div", { class: "ad-draft-box" },
      h("div", { class: "ad-draft-top" },
        h("span", { html: icon("warn") }),
        h("span", { class: "ad-draft-title", text: `新建时挑的 ${draft.total} 项${noun()}还没装上` }),
      ),
      preview ? h("div", { class: "ad-draft-sub", text: preview }) : null,
      h("div", { class: "ad-draft-acts" },
        h("button", {
          type: "button",
          class: "k-btn k-btn-sm k-btn-pri",
          text: "一并安装",
          onclick: () => ctx.run(() => runInstall(true)),
        }),
        h("button", {
          type: "button",
          class: "k-btn k-btn-sm",
          text: "清除",
          onclick: () => ctx.run(async () => {
            try {
              await ctx.api.post("/api/modcart/clear", {});
              if (addonsData) delete addonsData.draft;
              paintDraftBox();
            } catch (e) {
              if (!isLeft(e)) toastErr("清除未装完清单失败", e);
            }
          }),
        }),
      ),
    );
    setTip(box.querySelector(".ad-draft-title"), "在新建服务器向导中预先挑选、尚未自动装入本服的项目");
    draftSlot.appendChild(box);
  }

  function paintHeaderActions() {
    if (!instHeadActions) return;
    const items = (addonsData && addonsData.items) || [];
    const stopped = isStopped();
    const updatableItems = items.filter(x => x.update);
    const allBtnSlot = instHeadActions.querySelector(".ad-allup-slot");
    if (!allBtnSlot) return;
    allBtnSlot.replaceChildren();
    if (!(addonsData && addonsData.noBrowse) && updatableItems.length > 0) {
      const busyAll = updatingFiles.has("*");
      const allBtn = h("button", {
        type: "button",
        class: "k-btn k-btn-sm k-btn-pri ad-allup-btn",
        disabled: updatingFiles.size > 0,
        onclick: () => ctx.run(() => runUpdate([])),
      },
        busyAll ? h("span", { html: icon("spinner", "k-spin") }).firstElementChild : h("span", { html: icon("arrowUp") }).firstElementChild,
        document.createTextNode(busyAll ? "正在更新…" : `全部更新 · ${updatableItems.length}`),
      );
      if (!stopped) setHold(allBtn, "请先停止服务器再更新");
      allBtnSlot.appendChild(allBtn);
    } else if (!(addonsData && addonsData.noBrowse) && checkingUpdates) {
      allBtnSlot.appendChild(h("span", { class: "ad-chk-hint" },
        h("span", { html: icon("spinner", "k-spin") }).firstElementChild,
        document.createTextNode("检查更新…"),
      ));
    }
  }

  function paintNotices() {
    if (!noticeSlot) return;
    const noticeNodes = [];
    // 1. 整合包未装上文件提示行（决策 A3）
    const pend = shell.getPending() || { pending: [], skipped: [] };
    const pTotal = (pend.pending?.length || 0) + (pend.skipped?.length || 0) || Math.floor(Number(inst && inst.importPending) || 0);
    if (pTotal > 0) {
      noticeNodes.push(h("div", { class: "ad-notice-row is-warn" },
        h("span", { html: icon("warn") }),
        h("span", { class: "ad-notice-txt", text: `有 ${pTotal} 个整合包文件没装上，缺失可能导致无法启动或进服异常` }),
        h("button", {
          type: "button",
          class: "k-btn k-btn-sm",
          text: "处理",
          onclick: () => ctx.run(async () => {
            await shell.openPending();
            await fetchAddons(false).catch(() => {});
            paintInstalledArea();
          }),
        }),
      ));
    }

    // 2. Java 版本不足温和提醒
    const needJava = Number(addonsData && addonsData.needJava) || 0;
    const curJava = Number(inst && inst.javaMajor) || 0;
    if (needJava > 0 && curJava > 0 && needJava > curJava) {
      noticeNodes.push(h("div", { class: "ad-notice-row" },
        h("span", { html: icon("info") }),
        h("span", { class: "ad-notice-txt", text: `部分已装${noun()}要求 Java ${needJava} 及以上（当前为 Java ${curJava}）` }),
        h("button", {
          type: "button",
          class: "k-btn k-btn-sm",
          text: "前往更换",
          onclick: () => shell.goTab("settings", "jvm"),
        }),
      ));
    }

    noticeSlot.hidden = noticeNodes.length === 0;
    noticeSlot.replaceChildren(...noticeNodes);
  }

  function createRowRec(it) {
    const rowEl = h("div", { class: "ad-row", "data-file": it.file });
    const rec = { item: it, rowEl, tileSig: "" };

    const sw = createSwitch({
      ariaLabel: `${it.disabled ? "启用" : "停用"} ${it.name || it.file}`,
      checked: !it.disabled,
      disabled: !isStopped(),
      reason: !isStopped() ? "请先停止服务器再启用或停用" : "",
      onChange: on => ctx.run(() => runToggle(rec.item, on, sw)),
    });
    rec.sw = sw;
    rec.tileSlot = h("span", { class: "ad-tile-slot" });
    rec.nameEl = h("span", { class: "ad-name" });
    rec.tagsSlot = h("span", { class: "ad-tags-slot" });
    rec.fileEl = h("span", { class: "ad-file" });
    rec.verEl = h("span", { class: "ad-ver" });
    rec.actsSlot = h("div", { class: "ad-acts" });

    rowEl.append(
      sw.el,
      rec.tileSlot,
      h("div", { class: "ad-info" },
        h("div", { class: "ad-name-line" }, rec.nameEl, rec.tagsSlot),
        h("div", { class: "ad-sub-line" }, rec.fileEl, rec.verEl),
      ),
      rec.actsSlot,
    );
    return rec;
  }

  function updateRowContent(rec, it, items) {
    rec.item = it;
    const stopped = isStopped();
    const upMark = justUpdated.get(it.file);
    rec.rowEl.dataset.file = it.file;
    rec.rowEl.classList.toggle("is-off", !!it.disabled);
    rec.rowEl.classList.toggle("is-just-up", !!upMark);

    const pendingEnable = togglingCanon.get(canonicalFile(it.file));
    rec.sw.setChecked(pendingEnable !== undefined ? pendingEnable : !it.disabled, { silent: true });
    rec.sw.setDisabled(!stopped, !stopped ? "请先停止服务器再启用或停用" : "");
    rec.sw.setTip(!stopped ? "请先停止服务器再启用或停用" : (it.disabled ? "点击启用（去掉 .disabled 后缀）" : "点击停用（改名为 .jar.disabled，不删除文件）"));
    if (rec.sw.btn) rec.sw.btn.setAttribute("aria-label", `${it.disabled ? "启用" : "停用"} ${it.name || it.file}`);

    const tSig = `${it.name || it.file}|${it.projectId || it.file}|${it.iconUrl || ""}`;
    if (rec.tileSig !== tSig) {
      rec.tileSig = tSig;
      rec.tileSlot.replaceChildren(makeTile(it.name || it.file, it.projectId || it.file, it.iconUrl));
    }

    rec.nameEl.textContent = it.name || it.file;
    rec.fileEl.textContent = it.file;
    rec.verEl.textContent = it.version || "";
    rec.verEl.hidden = !it.version;

    const tags = [];
    if (it.disabled) tags.push(h("span", { class: "ad-tag is-muted", text: "已停用" }));
    if (restartFiles.has(it.file)) tags.push(h("span", { class: "ad-tag is-warn", text: "重启后生效" }));
    if (upMark) {
      const txt = upMark.viaName ? `随 ${upMark.viaName} 更新` : `已更新${upMark.to ? " " + upMark.to : ""}`;
      tags.push(h("span", { class: "ad-tag is-ok", text: txt }));
    }
    if (it.err) {
      const errTag = h("span", { class: "ad-tag is-err", text: "读取异常" });
      setTip(errTag, it.err);
      tags.push(errTag);
    }
    if (!(addonsData && addonsData.noBrowse) && Array.isArray(it.missingDeps)) {
      for (const dep of it.missingDeps) {
        // 模组 ID 和 Modrinth 上的名字常常不一样：后端知道是哪个项目的（missingSlugs）拿 slug 搜，不知道的拿模组 ID 搜（后端会推 slug）；
        // 带上 dep，搜不到同名的时结果区会说明
        const slug = it.missingSlugs && Object.prototype.hasOwnProperty.call(it.missingSlugs, dep) ? it.missingSlugs[dep] : "";
        const depBtn = h("button", {
          type: "button",
          class: "ad-dep-chip",
          text: `缺前置 ${dep}`,
          onclick: () => {
            if (seg) seg.setValue("add", { animate: true });
            setViewMode("add");
            if (modCart) modCart.searchFor(slug || dep, { dep: true });
          },
        });
        setTip(depBtn, `点击前往「添加」搜索前置 ${dep}`);
        tags.push(depBtn);
      }
    }

    const acts = [];
    if (!(addonsData && addonsData.noBrowse) && it.update) {
      const partners = linkedUpdatePartners(items, it.file);
      const upBadge = h("span", { class: "ad-tag is-acc", text: `可更新 ${it.update.from} → ${it.update.to}` });
      tags.push(upBadge);
      const isUpBusy = updatingFiles.has("*") || updatingFiles.has(it.file);
      const upBtn = h("button", {
        type: "button",
        class: "k-btn k-btn-sm ad-up-btn",
        disabled: updatingFiles.size > 0,
        onclick: () => ctx.run(() => runUpdate([rec.item.file])),
      },
        isUpBusy ? h("span", { html: icon("spinner", "k-spin") }).firstElementChild : null,
        document.createTextNode(isUpBusy ? "更新中" : "更新"),
      );
      if (!stopped) {
        setHold(upBtn, "请先停止服务器再更新");
      } else if (partners.length) {
        setTip(upBtn, `将一并更新前置/关联项：${partners.join("、")}`);
      } else {
        setTip(upBtn, `更新到 ${it.update.to}（旧版移入 .minedeck/已删除/）`);
      }
      acts.push(upBtn);
    }

    if (it.projectUrl) {
      const linkBtn = h("button", {
        type: "button",
        class: "k-btn-ico ad-ext-btn",
        "aria-label": "在 Modrinth 查看",
        "data-tip": "在 Modrinth 查看项目主页",
        html: icon("share"),
        onclick: () => openURL(rec.item.projectUrl),
      });
      acts.push(linkBtn);
    }

    const delBtn = h("button", {
      type: "button",
      class: "k-btn-ico ad-del-btn",
      "aria-label": `删除 ${it.name || it.file}`,
      html: icon("trash"),
      onclick: () => ctx.run(() => runDelete(rec.item, rec.rowEl)),
    });
    if (!stopped) setHold(delBtn, "请先停止服务器再删除");
    else setTip(delBtn, "移入 .minedeck/已删除/（保留最近 5 次，可随时找回）");
    acts.push(delBtn);

    rec.tagsSlot.replaceChildren(...tags);
    rec.actsSlot.replaceChildren(...acts);
  }

  // 三.4：筛选只切换已有行 hidden，不重建 DOM 节点
  function applyFilter() {
    if (!rowsSlot || !emptySlot) return;
    const q = filterQ.trim().toLowerCase();
    let visibleCount = 0;
    for (const rec of rowRecs.values()) {
      const it = rec.item;
      const hit = !q || `${it.name || ""} ${it.file || ""} ${it.id || ""}`.toLowerCase().includes(q);
      rec.rowEl.hidden = !hit;
      if (hit) visibleCount++;
    }
    if (visibleCount === 0) {
      emptySlot.hidden = false;
      emptySlot.replaceChildren(emptyState({
        icon: noun() === "插件" ? "plug" : "package",
        title: q ? `没有匹配「${filterQ.trim()}」的${noun()}` : `还没有安装任何${noun()}`,
        subtitle: q ? "试试更换关键字" : ((addonsData && addonsData.noBrowse) ? "把 .jar 文件放入文件夹后点刷新即可管理" : "切到「添加」挑选，或直接拖入 .jar 到右侧待装清单"),
      }));
    } else {
      emptySlot.hidden = true;
    }
    if (instScroll) requestAnimationFrame(() => instScroll && instScroll.paint());
  }

  function paintInstalledArea() {
    if (!rowsSlot) return;
    const items = (addonsData && addonsData.items) || [];
    paintHeaderActions();
    paintNotices();

    const nextFiles = new Set(items.map(it => it.file));
    for (const [f, rec] of rowRecs) {
      if (!nextFiles.has(f)) {
        rec.rowEl.remove();
        rowRecs.delete(f);
      }
    }

    let cursor = rowsSlot.firstElementChild;
    while (cursor && cursor.dataset && cursor.dataset.removing === "1") cursor = cursor.nextElementSibling;
    for (const it of items) {
      let rec = rowRecs.get(it.file);
      if (!rec) {
        rec = createRowRec(it);
        rowRecs.set(it.file, rec);
      }
      updateRowContent(rec, it, items);
      if (rec.rowEl !== cursor) {
        rowsSlot.insertBefore(rec.rowEl, cursor);
      } else {
        cursor = cursor.nextElementSibling;
        while (cursor && cursor.dataset && cursor.dataset.removing === "1") cursor = cursor.nextElementSibling;
      }
    }
    applyFilter();
  }

  function setViewMode(nextMode) {
    viewMode = nextMode === "add" ? "add" : "installed";
    page.classList.toggle("ad-mode-installed", viewMode === "installed");
    page.classList.toggle("ad-mode-add", viewMode === "add");
    if (instScroll && viewMode === "installed") {
      requestAnimationFrame(() => instScroll.paint());
    }
  }

  function buildOpenDirBtn() {
    if (env.isLinux) return null; // Linux 上打不开服务器上的文件夹：不出这一颗（作者 12-16 定）
    const sub = (addonsData && addonsData.dir) || (noun() === "插件" ? "plugins" : "mods");
    const btn = h("button", {
      type: "button",
      class: "k-btn-ico",
      "aria-label": `打开 ${sub} 文件夹`,
      html: icon("folder"),
      onclick: openFolder,
    });
    if (!local) setHold(btn, "仅支持在运行 MineDeck 的电脑上打开文件夹");
    else setTip(btn, `打开 ${sub} 文件夹`);
    return btn;
  }

  function buildFilterAndRefresh() {
    filterField = createField({
      variant: "search",
      placeholder: `过滤已安装的${noun()}`,
      ariaLabel: `过滤已安装的${noun()}`,
      value: filterQ,
      debounce: 0,
      onInput: val => { filterQ = val; applyFilter(); },
      onClear: () => { filterQ = ""; applyFilter(); },
    });
    filterField.el.classList.add("ad-filter");

    const refBtn = h("button", {
      type: "button",
      class: "k-btn-ico",
      "aria-label": "刷新已安装列表",
      "data-tip": "刷新列表并重新检查更新",
      html: icon("refresh"),
      onclick: () => ctx.run(async () => {
        if (refBtn.classList.contains("is-busy")) return;
        refBtn.classList.add("is-busy");
        refBtn.querySelector(".ico")?.classList.add("k-spin");
        try {
          bgInFlight = false;
          checkingUpdates = false;
          const fresh = await fetchAddons(true, true);
          if (fresh) {
            syncSegAndCartIds();
            paintDraftBox();
            paintInstalledArea();
          }
        } catch (e) {
          if (!isLeft(e)) toastErr("刷新已安装列表失败", e);
        } finally {
          refBtn.classList.remove("is-busy");
          refBtn.querySelector(".ico")?.classList.remove("k-spin");
        }
      }),
    });

    return h("div", { class: "ad-head-acts" },
      h("span", { class: "ad-allup-slot" }),
      refBtn,
      filterField.el,
    );
  }

  function renderLayout() {
    if (instScroll) { instScroll.destroy(); instScroll = null; }
    if (filterField) { filterField.destroy(); filterField = null; }
    if (seg) { seg.destroy(); seg = null; }
    if (modCart) { modCart.destroy(); modCart = null; }
    rowRecs.clear();
    otherTitleEl = null;

    openDirBtn = buildOpenDirBtn();
    instHeadActions = buildFilterAndRefresh();
    noticeSlot = h("div", { class: "ad-notice-slot", hidden: true });
    rowsSlot = h("div", { class: "ad-rows" });
    emptySlot = h("div", { class: "ad-empty", hidden: true });
    instListEl = h("div", { class: "ad-list" }, noticeSlot, rowsSlot, emptySlot);
    instListWrap = h("div", { class: "ad-list-wrap" }, instListEl);

    // C5：other 核心单栏展示，不提供推荐和安装
    if (addonsData && addonsData.noBrowse) {
      page.className = "ad-page ad-mode-other";
      otherTitleEl = h("h3", { class: "ad-other-title", text: `已安装 (${(addonsData.items || []).length})` });
      const col = h("div", { class: "ad-other-col" },
        h("div", { class: "ad-other-head" },
          otherTitleEl,
          h("span", { class: "k-sp" }),
          instHeadActions,
          openDirBtn,
        ),
        h("div", { class: "ad-other-tip" },
          h("span", { html: icon("info") }),
          h("span", { text: "当前服务器使用「其他（按原样启动）」核心，仅展示文件夹内已有文件，不提供在线推荐、安装与更新。" }),
        ),
        instListWrap,
      );
      page.replaceChildren(col);
      // 二.13：挂进页面后再绑细滚动条，传入 { wrap, list }
      instScroll = attachVScroll({ wrap: instListWrap, list: instListEl });
      paintInstalledArea();
      return;
    }

    // 常规核心：双栏复用 parts/mod-cart.js
    const count = (addonsData && addonsData.items ? addonsData.items.length : 0);
    seg = createSeg({
      size: "pill",
      label: "视图切换",
      value: viewMode,
      options: [
        { value: "installed", label: `已安装 ${count}` },
        { value: "add", label: "添加" },
      ],
      onChange: next => setViewMode(next),
    });

    modCart = createModCart({
      ctx,
      mode: "instance",
      core: inst.core,
      mc: inst.mc,
      coreLabel: coreLabel(inst.core),
      inst: inst.name,
      installedIds: ((addonsData && addonsData.items) || []).map(x => x.projectId).filter(Boolean),
      browseHeadLeft: seg.el,
      cartHeadExtra: openDirBtn,
      onInstall: () => ctx.run(() => runInstall()),
    });

    // 把已安装专用操作区插进左栏头、把已安装列表插进左栏主体
    const browseCol = modCart.el.querySelector(".mc-browse");
    const browseHead = browseCol.querySelector(".mc-head");
    browseHead.appendChild(instHeadActions);
    browseCol.appendChild(instListWrap);

    // 把 A31 草稿提示插槽放进右栏待装清单顶部（cartHead 之后）
    const cartCol = modCart.el.querySelector(".mc-cart");
    const cartHead = cartCol.querySelector(".mc-head");
    draftSlot = h("div", { class: "ad-draft-slot", hidden: true });
    cartHead.after(draftSlot);

    page.className = "ad-page";
    page.replaceChildren(modCart.el);
    // 二.13：容器挂进页面后再绑细滚动条，避免脱树造成无滚动条
    instScroll = attachVScroll({ wrap: instListWrap, list: instListEl });
    setViewMode(viewMode);
    paintDraftBox();
    paintInstalledArea();
    requestAnimationFrame(() => {
      if (seg) seg.place(false);
      if (instScroll) instScroll.paint();
    });
  }

  async function loadUpdatesInBackground() {
    if (!addonsData || addonsData.noBrowse) return;
    const myBgSeq = ++bgSeq;
    const startFetchSeq = fetchSeq;
    const startMutGen = mutGen;
    const startInstallGen = installGen;
    bgInFlight = true;
    checkingUpdates = true;
    paintHeaderActions();
    try {
      const bgData = await ctx.api.get(`/api/instances/${encName}/addons?updates=1`);
      if (myBgSeq !== bgSeq || startFetchSeq !== fetchSeq) return;
      bgInFlight = false;
      checkingUpdates = false;
      if (mutGen === startMutGen) {
        addonsData = bgData;
        syncSegAndCartIds();
        paintDraftBox();
        paintInstalledArea();
      } else {
        const { addedMissing } = mergeUpdatesIntoCurrent(bgData);
        syncSegAndCartIds();
        paintDraftBox();
        paintInstalledArea();
        if (installGen !== startInstallGen && addedMissing && addonsData && !addonsData.noBrowse) {
          ctx.run(loadUpdatesInBackground);
        }
      }
    } catch (e) {
      if (isLeft(e)) return;
      if (myBgSeq !== bgSeq || startFetchSeq !== fetchSeq) return;
      bgInFlight = false;
      checkingUpdates = false;
      paintHeaderActions();
    }
  }

  // ---- 初次加载（三.6：先拉 ?updates=0 立刻画本地已装列表，再后台查识别与更新） ----
  async function initialLoad() {
    bgInFlight = false;
    checkingUpdates = false;
    page.replaceChildren(skeletonRows({ count: 6, widths: [72, 58, 66, 52, 62, 46] }));
    const res = await fetchAddons(false);
    if (!res) return;
    renderLayout();
    if (addonsData && !addonsData.noBrowse) ctx.run(loadUpdatesInBackground);
  }

  try {
    await initialLoad();
  } catch (e) {
    if (isLeft(e)) return;
    const node = errorState("无法加载已安装列表", e, {
      onRetry: () => ctx.run(async () => {
        try {
          await initialLoad();
        } catch (err) {
          if (!isLeft(err)) {
            const errNode = errorState("无法加载已安装列表", err, { onRetry: () => ctx.run(initialLoad) });
            if (errNode) page.replaceChildren(h("div", { class: "ad-err-box" }, errNode));
          }
        }
      }),
    });
    if (node) page.replaceChildren(h("div", { class: "ad-err-box" }, node));
  }

  return {
    onInstUpdate(nextInst, nextLocal) {
      const prevStatus = inst ? inst.status : "";
      const prevPend = inst ? inst.importPending : 0;
      inst = nextInst;
      local = nextLocal;
      if (openDirBtn) {
        const sub = (addonsData && addonsData.dir) || (noun() === "插件" ? "plugins" : "mods");
        setHold(openDirBtn, local ? "" : "仅支持在运行 MineDeck 的电脑上打开文件夹");
        if (local) setTip(openDirBtn, `打开 ${sub} 文件夹`);
      }
      if ((inst && inst.status) !== prevStatus || (inst && inst.importPending) !== prevPend) {
        if (inst && inst.status === "stopped") restartFiles.clear();
        paintInstalledArea();
      }
    },
    destroy() {
      if (instScroll) instScroll.destroy();
      if (filterField) filterField.destroy();
      if (seg) seg.destroy();
      if (modCart) modCart.destroy();
    },
  };
}
