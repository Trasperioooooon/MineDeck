// AI 助手的会话记录列表（第二稿）：行、就地改名、行内删除确认、清空全部、点一行切回对话。
// 改名进行中不重画那一行（重画会换掉输入框，敲了一半的字、光标、焦点、输入法组字都没了）。

import { h } from "../../core/dom.js";
import { reduced } from "../../core/motion.js";
import { confirm } from "../../kit/confirm.js";
import { openMenu } from "../../kit/menu.js";
import { attachVScroll } from "../../kit/scroll.js";
import { toastErr } from "../../kit/toast.js";
import { api } from "../../core/api.js";
import { icon } from "../../lib/icons.js";

function relTime(iso) {
  const t = Date.parse(iso);
  if (!Number.isFinite(t)) return "";
  const sec = Math.max(0, Math.floor((Date.now() - t) / 1000));
  if (sec < 60) return "刚刚";
  if (sec < 3600) return `${Math.floor(sec / 60)} 分钟前`;
  if (sec < 86400) return `${Math.floor(sec / 3600)} 小时前`;
  const d = new Date(t);
  return `${d.getMonth() + 1}/${d.getDate()}`;
}

export function createList(ctx) {
  const { state, act } = ctx;
  const el = h("div", { class: "as-list" });
  let vsList = null;
  let clearing = false;

  /** 正在列表里改名时不重画（参见文件头） */
  function isRenaming() {
    return !!state.editingListId && !!el.querySelector(".as-sr.is-editing input");
  }

  async function clearAll() {
    if (clearing) return;
    const ans = await confirm({
      title: "清空全部对话？",
      body: "将删除所有历史会话记录，正在回复中的对话会停止，待确认的操作也会一并作废。",
      danger: true,
      okText: "清空全部",
    });
    if (ans !== "ok") return;
    clearing = true;
    try {
      const rows = [...el.querySelectorAll(".as-sr")];
      if (!reduced() && rows.length) {
        rows.forEach((r, i) => setTimeout(() => r.classList.add("is-out"), i * 22));
        await new Promise(r => setTimeout(r, Math.min(260, rows.length * 22 + 120)));
      }
      await api.del("/api/assistant/sessions");
      act.afterClearAll();
    } catch (e) {
      toastErr("清空失败", e);
    } finally {
      clearing = false;
    }
  }

  function render() {
    if (vsList) { vsList.destroy(); vsList = null; }
    el.replaceChildren();

    if (!state.sessions.length) {
      el.appendChild(h("div", { class: "as-gt" },
        h("span", { class: "as-gi is-muted", html: icon("clock") }),
        h("div", { class: "as-g1", text: "还没有历史对话" }),
        state.status && state.status.allowed
          ? h("button", { type: "button", class: "k-btn k-btn-pri", text: "开始新对话", onclick: () => act.createNewSession("") })
          : null,
      ));
      return;
    }

    const list = h("div", { class: "as-ss", role: "list" });
    for (const s of state.sessions) {
      const isCur = s.id === state.curId;
      const isEdit = state.editingListId === s.id;
      const isDel = state.confirmDelId === s.id;
      const row = h("div", {
        class: "as-sr" + (isCur ? " is-cur" : "") + (isEdit ? " is-editing" : ""),
        role: "listitem",
        "data-sid": s.id,
      });

      if (isEdit) {
        const input = h("input", {
          type: "text",
          value: s.title || "",
          maxlength: "60",
          "aria-label": "修改会话名称",
        });
        let done = false;
        const finish = async save => {
          if (done) return;
          done = true;
          const val = input.value.trim();
          state.editingListId = "";
          if (save && val && val !== s.title) await act.renameSession(s.id, val);
          // 改名请求在路上时用户可能已经点回了对话：按眼下的视图重画，别把对话界面换成列表
          if (state.view === "list") render();
          else act.renderHeader();
        };
        input.addEventListener("keydown", e => {
          if (e.isComposing || e.keyCode === 229) return; // 输入法正在组字：回车、Esc 都留给输入法
          if (e.key === "Enter") { e.preventDefault(); finish(true); }
          else if (e.key === "Escape") { e.preventDefault(); e.stopPropagation(); finish(false); }
        });
        input.addEventListener("blur", () => finish(true));
        row.appendChild(input);
        requestAnimationFrame(() => { input.focus({ preventScroll: true }); input.select(); });
      } else {
        const meta = [];
        if (s.inst) meta.push(s.inst);
        if (s.updated) meta.push(relTime(s.updated));
        const info = h("div", { class: "as-srx" },
          h("div", { class: "as-srt", text: s.title || "新会话" }),
          h("div", { class: "as-srm" },
            h("span", { text: meta.join(" · ") || "通用问答" }),
            s.waiting ? h("span", { class: "as-tag", text: "待确认" }) : null,
            s.busy ? h("span", { class: "as-tag is-neu", text: "回复中" }) : null,
          ),
        );
        row.appendChild(info);

        if (isDel) {
          row.appendChild(h("div", { class: "as-sr-del" },
            h("button", {
              type: "button",
              class: "k-btn k-btn-sm",
              text: "取消",
              onclick: e => { e.stopPropagation(); state.confirmDelId = ""; render(); },
            }),
            h("button", {
              type: "button",
              class: "k-btn k-btn-sm k-btn-dgr",
              text: "删除",
              onclick: async e => {
                e.stopPropagation();
                state.confirmDelId = "";
                await act.deleteSession(s.id);
                render();
              },
            }),
          ));
        } else {
          const moreBtn = h("button", {
            type: "button",
            class: "k-btn-ico as-sr-more",
            "aria-label": `更多操作：${s.title}`,
            "data-tip": "更多",
            html: icon("more"),
            onclick: e => {
              e.stopPropagation();
              openMenu(moreBtn, [
                { label: "改名", icon: "pencil", onSelect: () => { state.editingListId = s.id; state.confirmDelId = ""; render(); } },
                { label: "删除会话", icon: "trash", danger: true, onSelect: () => { state.confirmDelId = s.id; state.editingListId = ""; render(); } },
              ], { align: "right" });
            },
          });
          row.appendChild(moreBtn);
          row.addEventListener("click", () => act.openSession(s.id));
        }
      }
      list.appendChild(row);
    }

    const foot = h("div", { class: "as-lf" },
      h("span", { class: "as-sp" }),
      h("button", {
        type: "button",
        class: "k-btn k-btn-sm k-btn-ghost k-btn-dgr-txt",
        text: "清空全部",
        onclick: () => clearAll(),
      }),
    );

    el.append(list, foot);
    vsList = attachVScroll(list);
  }

  return { el, render, isRenaming };
}
