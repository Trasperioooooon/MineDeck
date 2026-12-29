// 控制台里「故障已解决」「待确认」那条横幅（design-system/redesign/detail.html?diag=solved、solvedq）。
// 和报错横幅同一个位置、不同时出：还有报错时先看报错。
//   · 程序确认修好了：绿的，「查看并分享报告」；
//   · 开服很久才出的故障，程序判断不了：黄的，「标记为已解决」，点了变成上面那条。
// 点 × 收起，记录还在「···」→「故障记录…」里。

import { isLeft } from "../../core/api.js";
import { h, msgText, tr } from "../../core/dom.js";
import { toastErr } from "../../kit/toast.js";
import { icon } from "../../lib/icons.js";
import { CASES_CHANGED, openCaseShare } from "../../parts/case-share.js";

const POLL_MS = 15000; // 有没修好的故障、服务器又开着：隔一会儿看一眼修好了没有
const FRESH_MS = 24 * 3600 * 1000; // 修好一天以后不再占着控制台

/** 该显示哪一条；没有时为 null。 */
export function pickCase(list, now = Date.now()) {
  const c = (Array.isArray(list) ? list : []).find(x => x && !x.hidden && !x.submitted);
  if (!c) return null;
  if (c.state === "fixed") return now - new Date(c.fixedAt).getTime() < FRESH_MS ? c : null;
  return c.confirm ? c : null;
}

/**
 * opts：name 服务器名；slot 放横幅的容器；blocked() 报错横幅正占着；running() 服务器开着；onPaint 高度变了。
 */
export function createCaseBanner(ctx, { name, slot, blocked, running, onPaint }) {
  const url = `/api/instances/${encodeURIComponent(name)}/cases`;
  let list = [];
  let busy = false;
  let seq = 0;
  let sig = "";

  async function load() {
    const my = ++seq;
    let got;
    try {
      got = await ctx.api.get(url);
    } catch (e) {
      if (isLeft(e)) throw e;
      return; // 只是多一条提示，取不到就不出
    }
    if (my !== seq) return;
    list = Array.isArray(got) ? got : [];
    paint();
  }

  const act = (what, fn) => ctx.run(async () => {
    if (busy) return;
    busy = true;
    try {
      await fn();
    } catch (e) {
      if (isLeft(e)) throw e;
      toastErr(what, e);
    } finally {
      busy = false;
    }
    await load();
  });

  function paint() {
    const c = blocked() ? null : pickCase(list);
    const next = c ? `${c.id}|${c.state}|${c.title}|${c.fix || c.change}` : "";
    if (next === sig) return;
    sig = next;
    slot.replaceChildren();
    if (c) slot.appendChild(render(c));
    if (onPaint) onPaint();
  }

  function render(c) {
    const fixed = c.state === "fixed";
    const title = msgText(c.titleMsg, c.title);
    const how = msgText(c.fixMsg, c.fix) || msgText(c.changeMsg, c.change) || "";
    // 「出了什么问题，怎么解决的」是一前一后两件事，不是并列的几项，两者之间用标点隔开。
    const text = !fixed ? how : title && how
      ? tr("console.incident.summary", "{title}，{how}", { title, how }) : title || how;
    const item = `/api/cases/${encodeURIComponent(c.id)}`;
    return h("div", { class: "in-dg " + (fixed ? "is-ok" : "is-warn"), role: "status", "data-case": c.id },
      h("div", { class: "in-dgh" },
        h("span", { class: "in-dgi", html: icon(fixed ? "check" : "clock") }),
        h("div", { class: "in-dgt", "data-tip": text || undefined },
          h("b", { text: fixed ? tr("console.incident.recovered", "故障已解决") : tr("console.incident.previous", "上次异常退出：{title}", { title }) }),
          h("span", { text })),
        fixed
          ? h("button", {
              type: "button",
              class: "in-dga",
              onclick: () => act(tr("console.incident.openFailed", "无法打开故障报告"), () => openCaseShare({ wait: ctx.wait, inst: name, id: c.id })),
            }, h("span", { html: icon("share") }).firstElementChild, tr("console.incident.share", "查看并分享报告"))
          : h("button", {
              type: "button",
              class: "in-dga",
              onclick: () => act(tr("console.incident.resolveFailed", "无法标记为已解决"), () => ctx.api.post(`${item}/resolve`)),
            }, h("span", { html: icon("check") }).firstElementChild, tr("console.incident.resolve", "标记为已解决")),
        h("button", {
          type: "button",
          class: "in-dgx",
          "aria-label": tr("console.incident.hide", "收起"),
          "data-tip": tr("console.incident.hideTip", "收起，可在「故障记录」中查看"),
          html: icon("x"),
          onclick: () => act(tr("console.incident.hideFailed", "无法收起提示"), () => ctx.api.post(`${item}/hide`)),
        })));
  }

  // 修好与否由后端过一会儿才定，服务器的状态不会变，没有别的动静可等
  const stop = ctx.poll(async () => {
    if (running() && list.some(c => c.state === "open")) await load();
  }, POLL_MS);

  const off = ctx.on(window, CASES_CHANGED, () => ctx.run(load)); // 在「故障记录」或助手里提交、撤回、删除过

  return { load, paint, destroy() { stop(); off(); } };
}
