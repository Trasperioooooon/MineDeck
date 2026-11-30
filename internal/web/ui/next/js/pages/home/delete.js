// 方案 1 删除服务器弹窗（作者定稿）：
// 去掉「同时删除服务器文件夹」开关与「只移出列表」模式，始终彻底删除（DELETE /api/instances/{name}?files=1）。
// 保留文件夹路径展示、接管服黄色警告条与输入服务器名确认；未输对时主键中性灰但仍可点击，点或回车标红晃动聚焦。

import { isLeft } from "../../core/api.js";
import { h } from "../../core/dom.js";
import { confirm } from "../../kit/confirm.js";
import { createField } from "../../kit/field.js";
import { errDetail, errSummary, toast } from "../../kit/toast.js";
import { icon } from "../../lib/icons.js";
import { removePin } from "./util.js";

const HOLD_TIP = "输入的服务器名对上了才能删";
const MISMATCH_MSG = "服务器名对不上";

function splitDir(dir) {
  const raw = String(dir || "");
  const idx = Math.max(raw.lastIndexOf("\\"), raw.lastIndexOf("/"));
  if (idx <= 0) return { head: "", tail: raw };
  return { head: raw.slice(0, idx), tail: raw.slice(idx) };
}

/** 打开方案 1 删除服务器确认弹窗。删除成功后清理收藏并回调 onDeleted。 */
export async function openDeleteDialog(ctx, inst, onDeleted) {
  const name = inst.name;
  const { head, tail } = splitDir(inst.dir || "");

  const bodyFrag = document.createDocumentFragment();
  bodyFrag.append(
    document.createTextNode("文件夹和里面的存档会一起删掉，"),
    h("span", { class: "k-danger-text", text: "无法恢复" }),
    h("span", {
      class: "hm-tipi",
      "data-tip": "已有的存档备份在备份文件夹里，不受影响。",
      "aria-label": "已有的存档备份在备份文件夹里，不受影响。",
      html: icon("info"),
    }),
  );

  const pathEl = h("div", { class: "hm-pathf", "data-tip": inst.dir || undefined },
    h("span", { html: icon("folder") }).firstElementChild,
    h("span", { class: "hm-pathf-txt" },
      head ? h("span", { class: "hm-pathf-hd", text: head }) : null,
      h("span", { class: "hm-pathf-tl", text: tail }),
    ),
  );

  const warnEl = inst.adopted
    ? h("div", { class: "k-dlg-warn" },
        h("span", { html: icon("warn") }).firstElementChild,
        h("span", { text: "这台是接管进来的，删掉的是你原来的那个文件夹" }),
      )
    : null;

  let dlgApi = null;
  let submitting = false;
  let errBox = null;

  const setSubmitError = (what, err) => {
    const { text, raw } = errSummary(what, err);
    if (!errBox) {
      errBox = h("div", { class: "k-dlg-err", role: "alert" });
      if (dlgApi) dlgApi.extra.appendChild(errBox);
    }
    errBox.replaceChildren(
      h("span", { html: icon("warn") }).firstElementChild,
      h("span", { text }),
      h("button", {
        type: "button",
        class: "k-btn k-btn-sm",
        text: "详情",
        onclick: () => errDetail(raw),
      }),
    );
  };

  const clearSubmitError = () => {
    if (errBox) {
      errBox.remove();
      errBox = null;
    }
  };

  async function doSubmit() {
    if (submitting || !dlgApi) return false;
    if (field.value.trim() !== name) {
      field.setError(MISMATCH_MSG);
      field.focus();
      field.shake();
      return false;
    }
    clearSubmitError();
    submitting = true;
    // 请求发出去以后弹窗「忙」着：Esc、点遮罩都关不掉，删成了、删失败了都在这个框里有交代（不然后台照删、报错没处放）
    dlgApi.setBusy(true);
    dlgApi.setButton("ok", { disabled: true, label: "正在删除…" }, false);
    dlgApi.setButton("cancel", { disabled: true }, false);
    field.setDisabled(true);
    try {
      const res = await ctx.api.del(`/api/instances/${encodeURIComponent(name)}?files=1`);
      removePin(name);
      if (res && typeof res === "object" && res.note) toast(res.note);
      // 已经删掉了：刷新列表出了错也不能算「无法删除」（不然框里报错、再点一次就对删掉的服务器又发一遍）
      if (typeof onDeleted === "function") {
        try { await onDeleted(); } catch (err) { if (isLeft(err)) throw err; }
      }
      return true;
    } catch (e) {
      if (isLeft(e)) return true;
      submitting = false;
      dlgApi.setBusy(false);
      field.setDisabled(false);
      dlgApi.setButton("cancel", { disabled: false }, false);
      dlgApi.setButton("ok", { disabled: false, label: "删除服务器和文件夹" }, false);
      setSubmitError("无法删除服务器", e);
      return false;
    }
  }

  const field = createField({
    label: "输入服务器名以确认删除",
    ariaLabel: "输入服务器名以确认删除",
    errorPos: "label",
    onInput: val => {
      clearSubmitError();
      const matched = val.trim() === name;
      if (matched && field.error) field.clearError();
      if (dlgApi) {
        dlgApi.setButton("ok", { hold: matched ? "" : HOLD_TIP, holdPassive: true }, false);
      }
    },
    onEnter: () => {
      if (!dlgApi) return;
      doSubmit().then(ok => {
        if (ok && dlgApi) dlgApi.close("ok");
      });
    },
  });

  const extraNodes = [pathEl, warnEl, field.el].filter(Boolean);

  const p = confirm({
    title: `删除「${name}」和它的文件夹？`,
    body: bodyFrag,
    icon: "trash",
    danger: true,
    width: 440,
    extra: api => {
      dlgApi = api;
      return extraNodes;
    },
    buttons: [
      { key: "cancel", label: "取消" },
      {
        key: "ok",
        label: "删除服务器和文件夹",
        tone: "danger",
        hold: HOLD_TIP,
        holdPassive: true,
        onClick: () => doSubmit(),
      },
    ],
  });

  try {
    return await ctx.wait(p);
  } finally {
    field.destroy();
    if (dlgApi) dlgApi.close("cancel");
  }
}
