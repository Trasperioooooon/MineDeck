// 顶部提示胶囊与三栏浮层（B2-07）：后台任务（干净室实现）、未建完的文件夹、因重名未列出的文件夹；
// 12-06 加了最上面一栏「全局设置」：这次启动时 config.json 读不出来（/api/app 的 configBroken，草图 home.html 的 CFGB）。
// 严格依据 design-system/redesign/home.html（第 792–959 行）与 docs/设计与参考/API.md 独立编写。

import { isLeft } from "../../core/api.js";
import { esc, h, language, msgText, tr, trNodes, viewH, viewW, zoomK } from "../../core/dom.js";
import { curve, ms, reduced } from "../../core/motion.js";
import * as router from "../../core/router.js";
import { confirm } from "../../kit/confirm.js";
import { attachVScroll } from "../../kit/scroll.js";
import { removeRow, swapEl } from "../../kit/swap.js";
import { toastErr } from "../../kit/toast.js";
import { icon } from "../../lib/icons.js";
import { configBrokenText } from "../../parts/config-broken.js";

// 这两类告警和「没装上的文件」说的是同一件事（后端 tasks.Summary 的约定由界面并掉）：文件处理完了，任务不再算「含提示」
const PENDING_WARN_KINDS = new Set(["cf-unresolved", "import-pending"]);

function endLabel(status) {
  if (status === "done") return tr("home.notices.doneLabel", "已完成");
  if (status === "cancelled") return tr("home.notices.cancelled", "已取消");
  return tr("home.notices.failedLabel", "失败");
}

/** 按 GET /api/tasks 摘要字段将后台任务分为三组：进行中、需关注、可折叠的已结束任务。 */
function partitionTasks(tasks, dismissed) {
  const run = [];
  const look = [];
  const done = [];
  for (const raw of Array.isArray(tasks) ? tasks : []) {
    if (!raw || !raw.id) continue;
    const title = msgText(raw.titleMsg, raw.title) || raw.id;
    if (!raw.ended) {
      run.push({
        id: raw.id,
        title,
        state: raw.cancelling ? tr("home.notices.cancelling", "正在取消…") :
          msgText(raw.labelMsg, raw.label) || msgText(raw.stepMsg, raw.step) || tr("home.notices.running", "正在进行"),
        tone: "run",
        go: tr("home.notices.progress", "查看进度"),
        goAccent: false,
        canHide: false,
      });
      continue;
    }
    const pending = Math.floor(Number(raw.pendingCount) || 0);
    // 已取消的没做成什么，带着告警也不算「已完成，含提示」，和不带告警的一样折进已结束
    const hasWarn = !raw.cancelled && Array.isArray(raw.warnKinds) && raw.warnKinds.some(k => !PENDING_WARN_KINDS.has(k));
    const failed = !raw.cancelled && !!raw.error;
    const isDismissed = dismissed.has(raw.id);

    if (pending > 0) {
      look.push({
        id: raw.id,
        title,
        state: tr("home.notices.pending", "已完成，{count} 个文件待处理", { count: pending }),
        tone: "warn",
        go: tr("home.notices.review", "前往处理"),
        goAccent: true,
        canHide: false,
      });
    } else if (failed && !isDismissed) {
      look.push({
        id: raw.id,
        title,
        state: tr("home.notices.failed", "失败"),
        tone: "bad",
        go: tr("home.notices.result", "查看结果"),
        goAccent: false,
        canHide: true,
      });
    } else if (hasWarn && !isDismissed) {
      look.push({
        id: raw.id,
        title,
        state: tr("home.notices.warning", "已完成，含提示"),
        tone: "warn",
        go: tr("home.notices.warningResult", "查看结果"),
        goAccent: false,
        canHide: true,
      });
    } else {
      const status = raw.cancelled ? "cancelled" : failed ? "error" : "done";
      done.push({
        id: raw.id,
        title,
        status,
        state: endLabel(status),
        tone: "",
        go: tr("home.notices.details", "查看结果"),
        goAccent: false,
        canHide: false,
      });
    }
  }
  return { run, look, done };
}

function foldLabel(runCount, lookCount, done) {
  const counts = { done: 0, cancelled: 0, error: 0 };
  for (const task of done) counts[task.status]++;
  const parts = Object.entries(counts)
    .filter(([, n]) => n > 0)
    .map(([status, count]) => tr("home.notices.tally", "{count} 个{status}", { count, status: endLabel(status) }));
  const more = runCount + lookCount > 0;
  if (parts.length === 1) {
    return more ? tr("home.notices.moreEnded", "另外 {tally}的任务", { tally: parts[0] })
      : tr("home.notices.ended", "{tally}的任务", { tally: parts[0] });
  }
  const breakdown = language?.formatList(parts, "，") ?? parts.join("，");
  const count = done.length;
  return more ? tr("home.notices.moreSummary", "另外 {count} 个已结束的任务（{breakdown}）", { count, breakdown })
    : tr("home.notices.summary", "{count} 个已结束的任务（{breakdown}）", { count, breakdown });
}

function buildPillHTML({ run, look, done, leftovers, duplicates, cfg, authAlert, weakPassword }) {
  const need = look.length + leftovers.length + duplicates.length + (cfg ? 1 : 0) + (authAlert ? 1 : 0) + (weakPassword ? 1 : 0);
  const parts = [];
  if (run.length) parts.push(`<span class="hm-nseg is-run">${icon("spinner")}${esc(tr("home.notices.active", "{count} 个任务进行中", { count: run.length }))}</span>`);
  if (need) parts.push(`<span class="hm-nseg is-need">${icon("warn")}${esc(tr("home.notices.attention", "{count} 项待处理", { count: need }))}</span>`);
  if (!parts.length && done.length) parts.push(`<span class="hm-nseg is-done">${esc(tr("home.notices.endedCount", "{count} 个已结束的任务", { count: done.length }))}</span>`);
  return parts.join('<i class="hm-ndiv" aria-hidden="true"></i>') + `<span class="hm-nchev">${icon("chevronDown")}</span>`;
}

function hasBlockingDialog() {
  const dialogs = document.getElementById("dialogs");
  const menus = document.getElementById("menus");
  if (dialogs && dialogs.querySelector(".k-mask:not(.is-leave)")) return true;
  if (menus && menus.querySelector(".k-menu:not(.is-leave)")) return true;
  return false;
}

/** 创建首页提示胶囊与三栏浮层控制器。 */
export function createNotices(ctx, { onRefresh, onToggle = null } = {}) {
  const dismissed = new Set();
  let cfgHidden = false; // config.json 那一条点过 ×（同收起任务，只记在这次打开的首页里）
  let authHidden = false;
  let weakHidden = false;
  let state = { tasks: [], leftovers: [], duplicates: [], local: true, configBroken: null, unseenAuthAlerts: 0, weakPassword: false };
  let pill = null;
  let panel = null;
  let vscroll = null;
  let foldOpen = false;
  let closeTimer = 0;
  let lastBodySig = ""; // 浮层里现在画着的结构；轮询时结构没变只改进行中任务那一行的字（MASTER 第 8 节）

  const isOpen = () => !!(panel && !panel.classList.contains("is-leave"));

  function notify() {
    if (typeof onToggle === "function") onToggle(isOpen());
  }

  function computed() {
    const groups = partitionTasks(state.tasks, dismissed);
    return {
      ...groups,
      leftovers: Array.isArray(state.leftovers) ? state.leftovers : [],
      duplicates: Array.isArray(state.duplicates) ? state.duplicates : [],
      cfg: cfgHidden ? null : configBrokenText(state.configBroken, "hm-mono"),
      authAlert: authHidden ? 0 : (Number(state.unseenAuthAlerts) || 0),
      weakPassword: weakHidden ? false : !!state.weakPassword,
    };
  }

  function totalCount(data) {
    return data.run.length + data.look.length + data.done.length + data.leftovers.length + data.duplicates.length + (data.cfg ? 1 : 0) + (data.authAlert ? 1 : 0) + (data.weakPassword ? 1 : 0);
  }

  function placePanel() {
    if (!panel || !pill || !pill.isConnected) return;
    const k = zoomK();
    const r = pill.getBoundingClientRect();
    const top = Math.round(r.bottom / k + 8);
    const centerX = (r.left + r.width / 2) / k;
    const w = panel.offsetWidth || 460;
    const vw = viewW();
    const vh = viewH();
    const left = Math.min(Math.max(8, Math.round(centerX - w / 2)), Math.max(8, vw - w - 8));
    panel.style.left = `${left}px`;
    panel.style.top = `${top}px`;
    panel.style.maxHeight = `${Math.max(120, vh - top - 86)}px`;
    if (vscroll) vscroll.paint();
  }

  function closePanel({ restoreFocus = false, instant = false } = {}) {
    const p = panel;
    if (!p) return;
    panel = null;
    clearTimeout(closeTimer);
    if (vscroll) { vscroll.destroy(); vscroll = null; }
    if (pill) {
      pill.classList.remove("is-open");
      pill.setAttribute("aria-expanded", "false");
      if (restoreFocus && pill.isConnected) pill.focus({ preventScroll: true });
    }
    if (instant || reduced()) {
      p.remove();
    } else {
      p.classList.remove("is-enter");
      p.classList.add("is-leave");
      closeTimer = setTimeout(() => p.remove(), ms("--dur-out") || 90);
    }
    notify();
  }

  function buildTaskRow(t, isFolded = false) {
    const cls = "hm-nrow" + (isFolded ? " is-folded" : "");
    const stateCls = "hm-nrow-s" + (t.tone ? ` is-${t.tone}` : "");
    const goBtn = h("button", {
      type: "button",
      class: "hm-nbtn" + (t.goAccent ? " is-go" : ""),
      text: t.go,
      onclick: () => {
        closePanel({ instant: true });
        router.go(`/task/${encodeURIComponent(t.id)}`);
      },
    });
    const hideBtn = t.canHide
      ? h("button", {
          type: "button",
          class: "k-btn-ico",
          "data-hide-task": t.id,
          "aria-label": tr("home.notices.dismiss", "收起此记录"),
          "data-tip": tr("home.notices.dismissTip", "收起此记录"),
          html: icon("x"),
          onclick: () => handleDismiss(t.id),
        })
      : null;

    return h("div", { class: cls, "data-task-id": t.id },
      h("div", { class: "hm-nrow-m" },
        h("div", { class: "hm-nrow-t", "data-tip": t.title, text: t.title }),
        h("div", { class: stateCls, html: `${t.tone ? '<i aria-hidden="true"></i>' : ""}${esc(t.state)}` }),
      ),
      h("div", { class: "hm-task-actions" }, goBtn, hideBtn),
    );
  }

  async function handleDismiss(id) {
    if (!panel) return;
    const row = panel.querySelector(`.hm-nrow[data-task-id="${CSS.escape(id)}"]`);
    if (!row || row.dataset.removing === "1") return;
    row.dataset.removing = "1";
    dismissed.add(id);

    const data = computed();
    updatePillContent(data);

    const col = panel.querySelector(".hm-ncol-tasks");
    let foldBtn = col && col.querySelector(".hm-nfold");
    if (col && data.done.length) {
      const nextText = foldLabel(data.run.length, data.look.length, data.done);
      if (foldBtn) {
        const span = foldBtn.querySelector("span");
        if (span) swapEl(span, nextText);
        if (foldOpen) {
          const moved = data.done.find(x => x.id === id);
          if (moved) foldBtn.after(buildTaskRow(moved, true));
        }
      } else {
        foldBtn = buildFoldButton(data);
        col.appendChild(foldBtn);
      }
    }

    lastBodySig = bodySig(data);
    await removeRow(row, { slide: 32, gap: 6 });
    if (vscroll) vscroll.paint();
  }

  /** 收起 config.json 那一条：整栏往右划掉（同收起任务，栏间 8）；没别的事了就连浮层带胶囊一起收掉。 */
  async function handleHideCfg() {
    if (!panel) return;
    const col = panel.querySelector(".hm-ncol-cfg");
    if (!col || col.dataset.removing === "1") return;
    col.dataset.removing = "1";
    cfgHidden = true;
    const data = computed();
    if (totalCount(data) === 0) {
      closePanel();
      updatePillContent(data);
      return;
    }
    updatePillContent(data);
    lastBodySig = bodySig(data);
    await removeRow(col, { slide: 32, gap: 8 });
    if (vscroll) vscroll.paint();
  }

  async function handleHideAuthRow(rowAttr, kind) {
    if (!panel) return;
    const col = panel.querySelector(".hm-ncol-auth");
    const row = col && col.querySelector(`.hm-nrow[${rowAttr}]`);
    if (!col || !row || row.dataset.removing === "1") return;
    row.dataset.removing = "1";
    if (kind === "alert") {
      authHidden = true;
      ctx.api.post("/api/auth/audit/seen", {}).catch(() => {});
    } else {
      weakHidden = true;
    }
    const data = computed();
    if (totalCount(data) === 0) {
      closePanel();
      updatePillContent(data);
      return;
    }
    updatePillContent(data);
    lastBodySig = bodySig(data);
    const hasMore = data.authAlert > 0 || data.weakPassword;
    await removeRow(hasMore ? row : col, { slide: 32, gap: hasMore ? 6 : 8 });
    if (vscroll) vscroll.paint();
  }

  function buildFoldButton(data) {
    const btn = h("button", {
      type: "button",
      class: "hm-nfold" + (foldOpen ? " is-open" : ""),
      "aria-expanded": String(foldOpen),
    },
      h("span", { text: foldLabel(data.run.length, data.look.length, data.done) }),
      h("span", { html: icon("chevronDown") }).firstElementChild,
    );
    btn.addEventListener("click", () => {
      if (!panel) return;
      const col = btn.parentElement;
      if (!col) return;
      foldOpen = !foldOpen;
      btn.classList.toggle("is-open", foldOpen);
      btn.setAttribute("aria-expanded", String(foldOpen));
      const cur = computed();
      lastBodySig = bodySig(cur);
      if (foldOpen) {
        col.querySelectorAll(".hm-nrow.is-folded").forEach(el => el.remove());
        const rows = cur.done.map(t => buildTaskRow(t, true));
        for (let i = rows.length - 1; i >= 0; i--) btn.after(rows[i]);
        if (!reduced()) {
          const dur = ms("--dur-in") || 220;
          const step = ms("--stagger") || 22;
          const ease = curve("--ease-out");
          rows.forEach((r, i) => {
            if (typeof r.animate === "function") {
              r.animate(
                [{ opacity: 0, transform: "translateY(5px)" }, { opacity: 1, transform: "none" }],
                { duration: dur, delay: i * step, easing: ease, fill: "backwards" },
              );
            }
          });
        }
        if (vscroll) vscroll.paint();
      } else {
        const rows = [...col.querySelectorAll(".hm-nrow.is-folded")];
        if (reduced()) {
          rows.forEach(r => r.remove());
          if (vscroll) vscroll.paint();
        } else {
          const dur = ms("--dur-out") || 90;
          const ease = curve("--ease-in");
          Promise.all(rows.map(r => (typeof r.animate === "function"
            ? r.animate([{ opacity: 1 }, { opacity: 0 }], { duration: dur, easing: ease, fill: "forwards" }).finished.then(() => {}, () => {})
            : Promise.resolve()))).then(() => {
            rows.forEach(r => r.remove());
            if (vscroll) vscroll.paint();
          });
        }
      }
    });
    return btn;
  }

  async function handleDiscardLeftover(item) {
    closePanel({ instant: true });
    const bodyFrag = document.createDocumentFragment();
    const root = h("span", { class: "k-mono", text: item.root || "" });
    const permanent = h("span", { class: "k-danger-text", text: tr("home.notices.permanent", "无法恢复") });
    const warning = item.hasWorld
      ? trNodes("home.notices.saves", "位于 {root}。里面的存档文件会一起删掉，{permanent}", { root, permanent })
      : trNodes("home.notices.content", "位于 {root}。文件夹内的内容会一起删掉，{permanent}", { root, permanent });
    bodyFrag.append(...warning,
      h("span", {
        class: "hm-tipi",
        "data-tip": tr("home.notices.intact", "已建好的服务器和其他文件夹不会受影响。"),
        "aria-label": tr("home.notices.intactNote", "已建好的服务器和其他文件夹不会受影响。"),
        html: icon("info"),
      }),
    );

    const choice = await ctx.wait(confirm({
      title: tr("home.notices.confirmDelete", "删除没建完的文件夹「{name}」？", { name: item.name }),
      body: bodyFrag,
      icon: "trash",
      danger: true,
      width: 420,
      okText: tr("home.notices.remove", "删除文件夹"),
      cancelText: tr("home.notices.cancel", "取消"),
    }));
    if (choice !== "ok") return;

    try {
      await ctx.api.post("/api/creating-leftovers/discard", { id: item.id, confirm: true });
    } catch (e) {
      if (isLeft(e)) throw e;
      toastErr(tr("home.notices.cleanupFailed", "无法删除文件夹"), e);
    }
    // 没删成也重取：多半是别处已经删掉了，这一行不该还留着
    if (typeof onRefresh === "function") await onRefresh();
  }

  /** 浮层的结构：这些变了才重画浮层；进行中任务第二行的字（正在下的那一项）不算，轮询时就地改。 */
  function bodySig(data) {
    return JSON.stringify([
      data.cfg,
      data.authAlert,
      data.weakPassword,
      foldOpen,
      data.run.map(t => [t.id, t.title]),
      data.look.map(t => [t.id, t.title, t.state, t.tone, t.go, t.canHide]),
      data.done.map(t => [t.id, t.title, t.status]),
      data.leftovers.map(l => [l.id, l.name, !!l.hasWorld, l.root || ""]),
      data.duplicates.map(d => [d.dir, d.name, d.keptDir || ""]),
    ]);
  }

  /** 只改进行中任务那几行的第二行字。 */
  function patchRunStates(listEl, data) {
    for (const t of data.run) {
      const row = listEl.querySelector(`.hm-nrow[data-task-id="${CSS.escape(t.id)}"] .hm-nrow-s`);
      if (!row) continue;
      const text = String(t.state);
      const last = row.lastChild;
      if (last && last.nodeType === Node.TEXT_NODE) {
        if (last.data !== text) last.data = text; // 只改字，前面那颗小方点不动
      } else {
        row.append(document.createTextNode(text));
      }
    }
  }

  function renderPanelBody(listEl, data) {
    lastBodySig = bodySig(data);
    const cols = [];
    if (data.cfg) {
      const cb = data.cfg;
      cols.push(h("div", { class: "hm-ncol hm-ncol-cfg" },
        h("h3", { class: "hm-ncol-h" },
          document.createTextNode(tr("home.config.global", "全局设置")),
          h("span", { class: "hm-ncol-info", "data-tip": cb.tip, "aria-label": cb.tip, html: icon("info") }),
        ),
        h("div", { class: "hm-nrow" },
          h("div", { class: "hm-nrow-m" },
            h("div", { class: "hm-nrow-t", html: cb.head }),
            h("div", { class: `hm-nrow-s is-${cb.tone}`, html: `<i aria-hidden="true"></i>${cb.sub}` }),
          ),
          h("button", {
            type: "button",
            class: "k-btn-ico",
            "data-hide-cfg": "",
            "aria-label": tr("home.config.close", "收起此提示"),
            "data-tip": tr("home.config.closeTip", "收起此提示"),
            html: icon("x"),
            onclick: () => handleHideCfg(),
          }),
        ),
      ));
    }
    if (data.authAlert > 0 || data.weakPassword) {
      const authRows = [];
      if (data.authAlert > 0) {
        authRows.push(h("div", { class: "hm-nrow", "data-auth-kind": "alert" },
          h("div", { class: "hm-nrow-m" },
            h("div", { class: "hm-nrow-t", text: tr("home.notices.alerts", "近期有 {count} 条异常登录安全提醒", { count: data.authAlert }) }),
            h("div", { class: "hm-nrow-s is-warn", html: '<i aria-hidden="true"></i>' }, tr("home.notices.alertBadge", "可前往「设置 → 手机远程管理」查看登录记录")),
          ),
          h("button", {
            type: "button",
            class: "hm-nbtn is-go",
            text: tr("home.notices.viewAlert", "查看"),
            onclick: () => {
              authHidden = true;
              ctx.api.post("/api/auth/audit/seen", {}).catch(() => {});
              closePanel({ instant: true });
              router.go("/settings/remote");
            },
          }),
          h("button", {
            type: "button",
            class: "k-btn-ico",
            "data-hide-auth": "",
            "aria-label": tr("home.notices.read", "标为已读"),
            "data-tip": tr("home.notices.readTip", "标为已读"),
            html: icon("x"),
            onclick: () => handleHideAuthRow('data-auth-kind="alert"', "alert"),
          }),
        ));
      }
      if (data.weakPassword) {
        authRows.push(h("div", { class: "hm-nrow", "data-auth-kind": "weak" },
          h("div", { class: "hm-nrow-m" },
            h("div", { class: "hm-nrow-t", text: tr("home.notices.weak", "当前远程访问密码较弱") }),
            h("div", { class: "hm-nrow-s is-warn", html: '<i aria-hidden="true"></i>' }, tr("home.notices.weakBadge", "建议前往「设置 → 手机远程管理」修改为 12 位以上强密码")),
          ),
          h("button", {
            type: "button",
            class: "hm-nbtn is-go",
            text: tr("home.notices.viewPassword", "查看"),
            onclick: () => {
              closePanel({ instant: true });
              router.go("/settings/remote");
            },
          }),
          h("button", {
            type: "button",
            class: "k-btn-ico",
            "data-hide-weak": "",
            "aria-label": tr("home.notices.hide", "收起此提示"),
            "data-tip": tr("home.notices.hideTip", "收起此提示"),
            html: icon("x"),
            onclick: () => handleHideAuthRow('data-auth-kind="weak"', "weak"),
          }),
        ));
      }
      cols.push(h("div", { class: "hm-ncol hm-ncol-auth" },
        h("h3", { class: "hm-ncol-h", text: tr("home.notices.security", "安全提醒") }),
        ...authRows,
      ));
    }
    if (data.run.length || data.look.length || data.done.length) {
      const col = h("div", { class: "hm-ncol hm-ncol-tasks" },
        h("h3", { class: "hm-ncol-h", text: tr("home.notices.tasks", "后台任务") }),
        ...data.run.map(t => buildTaskRow(t, false)),
        ...data.look.map(t => buildTaskRow(t, false)),
      );
      if (data.done.length) {
        col.appendChild(buildFoldButton(data));
        if (foldOpen) {
          for (const t of data.done) col.appendChild(buildTaskRow(t, true));
        }
      }
      cols.push(col);
    }

    if (data.leftovers.length) {
      const tip = tr("home.notices.interrupted", "创建过程中断而残留的文件夹（如程序关闭、崩溃、断电或失败后未清理）。\n已接管或手动放入的文件夹不会列出，也不会自动删除。");
      cols.push(h("div", { class: "hm-ncol hm-ncol-left" },
        h("h3", { class: "hm-ncol-h" },
          document.createTextNode(tr("home.notices.unfinished", "未建完的文件夹")),
          h("span", { class: "hm-ncol-n", text: language?.formatNumber(data.leftovers.length) ?? String(data.leftovers.length) }),
          h("span", { class: "hm-ncol-info", "data-tip": tip, "aria-label": tip, html: icon("info") }),
        ),
        ...data.leftovers.map(item => h("div", { class: "hm-nrow", "data-leftover-id": item.id },
          h("div", { class: "hm-nrow-m" },
            h("div", { class: "hm-nrow-t is-mono", "data-tip": item.name, text: item.name }),
            h("div", {
              class: "hm-nrow-s",
              html: `${item.hasWorld ? esc(tr("home.notices.hasSaves", "含存档文件")) + " · " : ""}<span class="hm-mono">${esc(item.root || "")}</span>`,
            }),
          ),
          h("button", {
            type: "button",
            class: "k-btn-ico hm-ndel",
            "aria-label": tr("home.notices.delete", "删除文件夹 {name}", { name: item.name }),
            "data-tip": tr("home.notices.deleteTip", "删除文件夹"),
            html: icon("trash"),
            onclick: () => ctx.run(() => handleDiscardLeftover(item)),
          }),
        )),
      ));
    }

    if (data.duplicates.length) {
      const tip = tr("home.notices.duplicateTip", "如需同时显示两台服务器，请修改其中一台的名称：打开未列出文件夹中的 instance.json，修改 \"name\" 后重启 MineDeck。");
      cols.push(h("div", { class: "hm-ncol hm-ncol-dups" },
        h("h3", { class: "hm-ncol-h" },
          document.createTextNode(tr("home.notices.duplicates", "因重名未列出的文件夹")),
          h("span", { class: "hm-ncol-n", text: language?.formatNumber(data.duplicates.length) ?? String(data.duplicates.length) }),
          h("span", { class: "hm-ncol-info", "data-tip": tip, "aria-label": tip, html: icon("info") }),
        ),
        ...data.duplicates.map(d => h("div", { class: "hm-nrow" },
          h("div", { class: "hm-nrow-m" },
            h("div", { class: "hm-nrow-t is-mono", "data-tip": d.dir, text: d.dir }),
            h("div", { class: "hm-nrow-s" }, trNodes("home.notices.duplicate", "与「{name}」重名（{dir}）", {
              name: d.name, dir: h("span", { class: "hm-mono", text: d.keptDir || "" }),
            })),
          ),
        )),
      ));
    }

    // 合并名称两侧的相邻文本节点，保留原有的整段文字与等宽文件夹名。
    listEl.replaceChildren(...cols);
    listEl.querySelector(".hm-ncol-dups")?.normalize();
  }

  function openPanel() {
    if (isOpen()) {
      closePanel();
      return;
    }
    const data = computed();
    if (totalCount(data) === 0 || !pill) return;

    const host = document.getElementById("menus") || document.body;
    host.querySelectorAll(".hm-npanel.is-leave").forEach(el => el.remove());

    const listEl = h("div", { class: "hm-nlist" });
    renderPanelBody(listEl, data);
    panel = h("div", {
      class: "hm-npanel" + (reduced() ? "" : " is-enter"),
      role: "dialog",
      "aria-label": tr("home.notices.title", "后台任务与待处理文件夹"),
    }, listEl);
    host.appendChild(panel);
    vscroll = attachVScroll(listEl);

    pill.classList.add("is-open");
    pill.setAttribute("aria-expanded", "true");
    placePanel();
    notify();
  }

  function updatePillContent(data) {
    if (!pill) return;
    if (totalCount(data) === 0) {
      pill.hidden = true;
      closePanel({ instant: true });
      return;
    }
    pill.hidden = false;
    const html = buildPillHTML(data);
    if (pill._html !== html) {
      pill.innerHTML = html;
      pill._html = html;
      if (panel) placePanel(); // 数量或状态变化时，提示可能从两行变成一行。
    }
  }

  function ensurePill() {
    if (pill) return pill;
    pill = h("button", {
      type: "button",
      class: "hm-ntc",
      "aria-haspopup": "dialog",
      "aria-expanded": "false",
      hidden: true,
      onclick: () => openPanel(),
    });
    return pill;
  }

  function attach(host, { emptyPos = false } = {}) {
    const el = ensurePill();
    el.classList.toggle("is-empty-pos", !!emptyPos);
    if (el.parentElement !== host) host.appendChild(el);
    updatePillContent(computed());
    if (isOpen()) placePanel();
  }

  function update(next) {
    state = { ...state, ...next };
    const data = computed();
    updatePillContent(data);
    if (panel) {
      if (totalCount(data) === 0) {
        closePanel({ instant: true });
      } else {
        const listEl = panel.querySelector(".hm-nlist");
        if (listEl && bodySig(data) !== lastBodySig) {
          renderPanelBody(listEl, data);
          placePanel();
        } else if (listEl) {
          patchRunStates(listEl, data);
        }
      }
    }
  }

  ctx.on(document, "pointerdown", e => {
    if (!isOpen()) return;
    if (e.target instanceof Node && (panel.contains(e.target) || (pill && pill.contains(e.target)))) return;
    closePanel();
  }, true);

  ctx.on(document, "keydown", e => {
    if (e.key !== "Escape" || !isOpen() || hasBlockingDialog()) return;
    e.preventDefault();
    e.stopPropagation();
    closePanel({ restoreFocus: true });
  });

  ctx.on(window, "resize", () => {
    if (isOpen()) placePanel();
  });

  // 胶囊留在页面里，跟着页面一起淡出、一起被拿掉：离开时页面还在屏幕上，先删它会比别的早一步消失
  function destroy() {
    closePanel({ instant: true });
    pill = null;
  }

  return { attach, update, close: closePanel, isOpen, destroy };
}
