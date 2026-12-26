// 整合包未装上的文件弹窗（详情页页头常驻提示与后半程插件/模组页共用，决策 A3：全核心通用）。
// 对接 GET/POST /api/instances/{name}/import-pending（单批 <= 500 项）与 POST /api/pickdir。

import { isLeft } from "../core/api.js";
import { h } from "../core/dom.js";
import { env, localOnly } from "../core/env.js";
import { openURL } from "../core/host.js";
import { busyWhile } from "../kit/busy.js";
import { confirm, openModal } from "../kit/confirm.js";
import { attachVScroll } from "../kit/scroll.js";
import { emptyState, errorState, skeletonRows } from "../kit/states.js";
import { toast, toastErr } from "../kit/toast.js";
import { icon } from "../lib/icons.js";

const BATCH_LIMIT = 500;

const REASON_LABELS = {
  cf: "未配置 CurseForge API Key",
  host: "站点不在允许列表中",
  nohash: "整合包未提供校验值",
  badurl: "下载地址不合法",
  hash: "文件校验不符",
  download: "下载失败",
  checksum: "文件校验不符",
  missing: "远程资源不存在",
};

function isHttpsUrl(raw) {
  return typeof raw === "string" && /^https:\/\//i.test(raw.trim());
}

function reasonText(it) {
  if (it.reason && REASON_LABELS[it.reason]) return REASON_LABELS[it.reason];
  if (it.note) return String(it.note);
  return it.reason ? `未装上（${it.reason}）` : "导入时未能自动下载";
}

/** 分批提交处理动作（每批最多 500 项，匹配后端 pendingResolveMax）。 */
async function resolveBatches(ctx, instName, actions) {
  const url = `/api/instances/${encodeURIComponent(instName)}/import-pending`;
  let last = null;
  const allResolved = [];
  let error = null;
  for (let i = 0; i < actions.length; i += BATCH_LIMIT) {
    const chunk = actions.slice(i, i + BATCH_LIMIT);
    try {
      const res = await ctx.api.post(url, { items: chunk });
      if (res) last = res;
      if (Array.isArray(res && res.resolved)) allResolved.push(...res.resolved);
    } catch (e) {
      if (isLeft(e)) throw e;
      error = e;
      break;
    }
  }
  return {
    resolved: allResolved,
    pending: Array.isArray(last && last.pending) ? last.pending : null,
    skipped: Array.isArray(last && last.skipped) ? last.skipped : null,
    hasCommit: !!last,
    error,
  };
}

/** 打开「没装上的文件」处理弹窗。 */
export async function openPendingDialog(ctx, instName, { local = true, canManage = local, onChanged = null } = {}) {
  let pending = [];
  let skipped = [];
  let skippedOpen = false;
  let busy = false;
  let modalApi = null;
  let vscroll = null;

  const root = h("div", { class: "in-pend" });
  const toolbar = h("div", { class: "in-pend-bar" });
  const listWrap = h("div", { class: "in-pend-list" });
  root.append(toolbar, listWrap);

  const notifyChanged = () => {
    if (typeof onChanged === "function") onChanged({ pending: pending.slice(), skipped: skipped.slice() });
  };

  async function reconcileFromServer() {
    try {
      const data = await ctx.api.get(`/api/instances/${encodeURIComponent(instName)}/import-pending`);
      pending = Array.isArray(data && data.pending) ? data.pending : [];
      skipped = Array.isArray(data && data.skipped) ? data.skipped : [];
      notifyChanged();
      render();
      return true;
    } catch (e) {
      if (isLeft(e)) throw e;
      return false;
    }
  }

  // btn 是点的那颗键：要下载、要逐个核对文件的一做就是好一会儿，给了就在键上转着
  async function applyActions(actions, okMsg, btn = null) {
    if (busy || !actions.length) return;
    busy = true;
    const work = async () => {
      if (modalApi) modalApi.setBusy(true);
      try {
        const res = await resolveBatches(ctx, instName, actions);
        if (res.hasCommit) {
          if (res.pending && res.skipped) {
            pending = res.pending;
            skipped = res.skipped;
            notifyChanged();
            render();
          } else {
            await reconcileFromServer();
          }
        }
        if (res.error) {
          toastErr("无法处理文件清单", res.error);
          return;
        }
        const fails = res.resolved.filter(r => !r.ok);
        if (fails.length) {
          toastErr(`有 ${fails.length} 项未处理成功`, fails.map(f => `${f.path || f.id}：${f.note}`).join("\n"));
        } else if (okMsg) {
          toast(okMsg);
        }
      } catch (e) {
        if (isLeft(e)) throw e;
        toastErr("无法处理文件清单", e);
      } finally {
        busy = false;
        if (modalApi) modalApi.setBusy(false);
      }
    };
    await (btn ? busyWhile(btn, work) : work());
  }

  function buildItemRow(it, isSkipped) {
    const safeUrls = Array.isArray(it.urls) ? it.urls.filter(isHttpsUrl).map(u => u.trim()) : [];
    const hasHash = !!String(it.sha1 || "").trim();
    const canTrust = safeUrls.length > 0 && hasHash;
    const opts = Array.isArray(it.options) && it.options.length
      ? it.options.filter(o => o !== "trust" || canTrust)
      : [isSkipped ? null : "skip", "local", ...(canTrust ? ["trust"] : [])].filter(Boolean);

    const acts = h("div", { class: "in-pend-acts" });
    const inlineArea = h("div", { class: "in-pend-sub", hidden: true });

    if (safeUrls[0]) {
      acts.appendChild(h("button", {
        type: "button",
        class: "k-btn-ico",
        "aria-label": "在浏览器中打开下载地址",
        "data-tip": "在浏览器中打开下载地址",
        html: icon("share"),
        onclick: () => openURL(safeUrls[0]),
      }));
    }

    if (canManage) {
      if (local && opts.includes("local")) {
        acts.appendChild(h("button", {
          type: "button",
          class: "k-btn k-btn-sm",
          text: "本地文件",
          onclick: () => {
            if (!inlineArea.hidden && inlineArea.dataset.mode === "local") {
              inlineArea.hidden = true;
              return;
            }
            inlineArea.dataset.mode = "local";
            inlineArea.hidden = false;
            const inp = h("input", {
              type: "text",
              class: "in-pend-in",
              placeholder: "填写本地文件或文件夹路径",
              "aria-label": `${it.path} 本地路径`,
            });
            const pickBtn = env.isLinux ? null : h("button", { // Linux 上弹不出选文件夹的框：不出这一颗，路径照样能手填（作者 12-16 定）
              type: "button",
              class: "k-btn k-btn-sm",
              text: "选文件夹",
              onclick: () => ctx.run(async () => {
                try {
                  const r = await ctx.api.post("/api/pickdir", {});
                  if (r && r.path) inp.value = r.path;
                } catch (e) {
                  if (isLeft(e)) throw e;
                  toastErr("无法打开文件夹选择框", e);
                }
              }),
            });
            const applyBtn = h("button", {
              type: "button",
              class: "k-btn k-btn-sm k-btn-pri",
              text: "应用",
              onclick: () => ctx.run(async () => {
                const p = inp.value.trim();
                if (!p) { inp.focus(); return; }
                await applyActions([{ id: it.id, act: "local", path: p }], `已使用本地文件替换 ${it.path}`, applyBtn);
              }),
            });
            inlineArea.replaceChildren(...[inp, pickBtn, applyBtn].filter(Boolean));
            inp.focus();
            if (vscroll) vscroll.paint();
          },
        }));
      }

      if (opts.includes("trust") && canTrust) {
        const trustBtn = h("button", {
          type: "button",
          class: "k-btn k-btn-sm",
          text: "信任下载",
          onclick: () => ctx.run(async () => {
            const url = safeUrls[0];
            const host = it.host || (() => { try { return new URL(url).host; } catch { return "外部站点"; } })();
            const choice = await ctx.wait(confirm({
              title: `信任站点「${host}」并下载？`,
              body: `将从 ${url} 下载「${it.path}」，下载后校验文件摘要。确认信任该外部来源后继续。`,
              icon: "warn",
              width: 440,
              okText: "确认信任并下载",
              cancelText: "取消",
            }));
            if (choice !== "ok") return;
            await applyActions([{ id: it.id, act: "trust", url, ack: true }], `已下载并安装 ${it.path}`, trustBtn);
          }),
        });
        acts.appendChild(trustBtn);
      }

      if (!isSkipped && opts.includes("skip")) {
        acts.appendChild(h("button", {
          type: "button",
          class: "k-btn k-btn-sm k-btn-ghost",
          text: "跳过",
          onclick: () => ctx.run(() => applyActions([{ id: it.id, act: "skip" }], `已跳过 ${it.path}`)),
        }));
      }
    }

    return h("div", { class: "in-pend-row" + (isSkipped ? " is-skip" : ""), "data-pend-id": it.id },
      h("div", { class: "in-pend-main" },
        h("div", { class: "in-pend-info" },
          h("div", { class: "in-pend-path", text: it.path || it.id }),
          h("div", {
            class: "in-pend-why",
            "data-tip": it.note ? String(it.note) : undefined,
            text: reasonText(it) + (it.host ? ` · ${it.host}` : ""),
          }),
        ),
        acts,
      ),
      inlineArea,
    );
  }

  function render() {
    toolbar.replaceChildren();
    listWrap.replaceChildren();

    if (!canManage) {
      toolbar.appendChild(h("div", { class: "k-dlg-warn" },
        h("span", { html: icon("info") }).firstElementChild,
        h("span", { text: localOnly("远程管理仅可查看清单；处理文件请在运行 MineDeck 的电脑上操作。") }),
      ));
    } else if (pending.length > 0) {
      toolbar.append(
        h("span", { class: "in-pend-cnt", text: `待处理 ${pending.length} 项` }),
        h("span", { class: "k-sp" }),
        ...(local && !env.isLinux // 只能靠选文件夹的框：Linux 上弹不出，不出这一颗（作者 12-16 定）
          ? [h("button", {
              type: "button",
              class: "k-btn k-btn-sm",
              text: "从文件夹批量匹配",
              onclick: ({ currentTarget: btn }) => ctx.run(async () => {
                try {
                  const r = await ctx.api.post("/api/pickdir", {});
                  if (!r || !r.path) return;
                  const acts = pending.map(it => ({ id: it.id, act: "local", path: r.path }));
                  await applyActions(acts, "已完成本地文件夹匹配", btn);
                } catch (e) {
                  if (isLeft(e)) throw e;
                  toastErr("无法选择文件夹", e);
                }
              }),
            })]
          : []),
        h("button", {
          type: "button",
          class: "k-btn k-btn-sm k-btn-ghost",
          text: "全部跳过",
          onclick: () => ctx.run(() => applyActions(
            pending.map(it => ({ id: it.id, act: "skip" })),
            `已跳过 ${pending.length} 项文件`,
          )),
        }),
      );
    }

    if (!pending.length && !skipped.length) {
      listWrap.appendChild(emptyState({
        icon: "check",
        title: "所有文件都已处理完毕",
        subtitle: "这台服务器没有遗漏的整合包文件。",
      }));
      if (vscroll) vscroll.paint();
      return;
    }

    for (const it of pending) listWrap.appendChild(buildItemRow(it, false));

    if (skipped.length > 0) {
      const foldBtn = h("button", {
        type: "button",
        class: "in-pend-fold" + (skippedOpen ? " is-open" : ""),
        "aria-expanded": String(skippedOpen),
        onclick: () => {
          skippedOpen = !skippedOpen;
          render();
        },
      },
        h("span", { text: `已跳过 (${skipped.length})` }),
        h("span", { html: icon("chevronDown") }).firstElementChild,
      );
      listWrap.appendChild(foldBtn);
      if (skippedOpen) {
        for (const it of skipped) listWrap.appendChild(buildItemRow(it, true));
      }
    }

    if (vscroll) vscroll.paint();
  }

  async function load() {
    listWrap.replaceChildren(skeletonRows({ count: 4 }));
    try {
      const data = await ctx.api.get(`/api/instances/${encodeURIComponent(instName)}/import-pending`);
      pending = Array.isArray(data && data.pending) ? data.pending : [];
      skipped = Array.isArray(data && data.skipped) ? data.skipped : [];
      if (!pending.length && skipped.length) skippedOpen = true;
      notifyChanged();
      render();
    } catch (e) {
      if (isLeft(e)) return;
      const errNode = errorState("无法读取未装上的文件清单", e, { onRetry: load });
      if (errNode) listWrap.replaceChildren(errNode);
    }
  }

  const { promise, api } = openModal({
    title: "没装上的文件",
    body: "导入整合包时未能自动装上的文件会留在这里，可选择本地文件代替、确认信任来源下载或暂时跳过。",
    icon: "pending",
    width: 620,
    extra: root,
    buttons: [{ key: "close", label: "关闭", tone: "primary" }],
    focus: "close",
    backdropClose: true,
    cancelValue: "close",
    onMount: mApi => {
      modalApi = mApi;
      vscroll = attachVScroll(listWrap);
      ctx.run(load);
    },
  });

  try {
    await ctx.wait(promise);
  } finally {
    if (vscroll) vscroll.destroy();
    api.close("close");
  }
}
