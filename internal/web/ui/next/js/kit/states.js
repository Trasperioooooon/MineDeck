// 三态（加载骨架 / 空 / 错误）与整页状态（连不上 / 更新中 / 正在退出 / 不存在）。
// 照 MASTER 第 8、11、12 节与 commons.html：
//   - 收到 PageLeft（isLeft(err)）不出报错态，返回 null；
//   - 空态只给一个主行动，次要入口用安静的文字链接；
//   - 错误态写一句中文结论加下一步，原始报错收进 36 圆形复制图标按钮；
//   - 整页状态留着标题栏和窗口三键；只有「正在退出」用 --z-block 连标题栏一起盖；
//   - 「减少动态」开启时，骨架显示静态「正在加载…」指示字，刷新重试按钮提供文字态反馈。

import { isLeft } from "../core/api.js";
import { h } from "../core/dom.js";
import { SHARED } from "../core/env.js";
import { curve, reduced } from "../core/motion.js";
import { icon } from "../lib/icons.js";
import { createCopyButton } from "./copy.js";
import { errSummary } from "./toast.js";

/** 加载骨架 · 首页大卡形态（可传 count 生成多张）。 */
export function skeletonCard({ count = 1 } = {}) {
  const wrap = h("div", { class: "k-skel-wrap", role: "status", "aria-busy": "true", "aria-label": "正在加载" });
  for (let i = 0; i < count; i++) {
    const card = h("div", { class: "k-sk-card k-skel" },
      h("div", { class: "k-sk-cover" },
        h("span", { class: "k-sk k-sk-av" }),
        h("div", { class: "k-sk-lines" },
          h("span", { class: "k-sk k-sk-t1" }),
          h("span", { class: "k-sk k-sk-t2" }),
        ),
      ),
      h("div", { class: "k-sk-stats" },
        h("div", null,
          h("span", { class: "k-sk k-sk-k" }),
          h("span", { class: "k-sk k-sk-v" }),
        ),
        h("div", null,
          h("span", { class: "k-sk k-sk-k" }),
          h("span", { class: "k-sk k-sk-v" }),
        ),
      ),
      h("div", { class: "k-sk-acts" }, h("span"), h("span"), h("span"), h("span", { class: "is-ic" })),
    );
    wrap.appendChild(card);
  }
  wrap.appendChild(h("div", { class: "k-skel-hint", text: "正在加载…" }));
  return wrap;
}

/** 加载骨架 · 列表行形态（每行 36 高）。 */
export function skeletonRows({ count = 6, widths = [62, 44, 52, 40, 48, 44] } = {}) {
  const wrap = h("div", { class: "k-skel-wrap", role: "status", "aria-busy": "true", "aria-label": "正在加载" });
  for (let i = 0; i < count; i++) {
    const w = widths[i % widths.length];
    const bar = h("span", { class: "k-sk" });
    bar.style.width = `${w}%`;
    wrap.appendChild(h("div", { class: "k-sk-row k-skel" },
      bar,
      h("span", { class: "k-sk is-tail" }),
    ));
  }
  wrap.appendChild(h("div", { class: "k-skel-hint", text: "正在加载…" }));
  return wrap;
}

/**
 * 空态（MASTER 第 8、11 节）：图标块 + 一句话 + 至多一个主行动 + 可选安静文字次要链接。
 * opts：icon、title、subtitle、action({ label, icon?, onClick })、secondary({ label, href?, onClick? })
 */
export function emptyState({ icon: ic = "info", title = "", subtitle = "", action = null, secondary = null } = {}) {
  const acts = [];
  if (action) {
    const btn = h("button", { type: "button", class: "k-btn k-btn-pri", onclick: action.onClick },
      h("span", { class: "k-btn-lbl", html: action.icon ? icon(action.icon) : "" }, action.label),
    );
    acts.push(btn);
  }
  if (secondary) {
    acts.push(secondary.href
      ? h("a", { class: "k-link", href: secondary.href, text: secondary.label, onclick: secondary.onClick })
      : h("button", { type: "button", class: "k-link", text: secondary.label, onclick: secondary.onClick }),
    );
  }
  return h("div", { class: "k-state" },
    h("span", { class: "k-state-ico", html: icon(ic) }),
    h("div", { class: "k-state-t1", text: title }),
    subtitle ? h("div", { class: "k-state-t2", text: subtitle }) : null,
    acts.length ? h("div", { class: "k-state-acts" }, ...acts) : null,
  );
}

/**
 * 错误态（MASTER 第 8、11 节）：一句中文结论 + 下一步，原始报错收进 36 圆形复制图标按钮。
 * 收到 PageLeft 返回 null（不在已离开页面画错误）。
 */
export function errorState(what, err, { hint = "", onRetry = null, retryLabel = "重试", copyLabel = "复制报错信息", secondary = null } = {}) {
  if (isLeft(err)) return null;
  const { text, raw } = errSummary(what, err);
  const acts = [];

  if (typeof onRetry === "function") {
    let busy = false;
    const lbl = h("span", { class: "k-btn-lbl", html: icon("refresh") }, retryLabel);
    const btn = h("button", { type: "button", class: "k-btn" }, lbl);
    btn.addEventListener("click", async () => {
      if (busy) return;
      busy = true;
      btn.setAttribute("aria-busy", "true");
      if (reduced()) {
        lbl.replaceChildren(document.createTextNode("正在重试…"));
      } else {
        const svg = lbl.querySelector(".ico");
        if (svg && typeof svg.animate === "function") {
          svg.animate([{ transform: "none" }, { transform: "rotate(360deg)" }], { duration: 600, easing: curve("--ease-slide") });
        }
      }
      try {
        await onRetry();
      } finally {
        busy = false;
        if (btn.isConnected) {
          btn.removeAttribute("aria-busy");
          if (reduced()) lbl.replaceChildren(h("span", { html: icon("refresh") }).firstElementChild, document.createTextNode(retryLabel));
        }
      }
    });
    acts.push(btn);
  }

  acts.push(createCopyButton({ text: raw, label: copyLabel, tip: copyLabel, round: true }));

  if (secondary) {
    acts.push(secondary.href
      ? h("a", { class: "k-link", href: secondary.href, text: secondary.label, onclick: secondary.onClick })
      : h("button", { type: "button", class: "k-link", text: secondary.label, onclick: secondary.onClick }),
    );
  }

  return h("div", { class: "k-state", role: "alert" },
    h("span", { class: "k-state-ico is-bad", html: icon("warn") }),
    h("div", { class: "k-state-t1", text }),
    hint ? h("div", { class: "k-state-t2", text: hint }) : null,
    h("div", { class: "k-state-acts" }, ...acts),
  );
}

const PAGE_PRESETS = {
  offline: { logo: true, title: "连不上 MineDeck", subtitle: "请通过程序窗口打开本页面", block: false },
  updating: { logo: true, title: "正在更新", subtitle: "程序将自动重启", spin: true, block: false },
  quitting: { logo: true, title: "正在停止服务器并退出", subtitle: "可以关闭此页面了", block: true },
  missing: { icon: "server", title: "找不到这台服务器", subtitle: "", block: false },
};

/**
 * 构建整页状态节点（offline / updating / quitting / missing 或自定义）。
 * opts：title、subtitle、name（missing 时拼「找不到服务器「X」」）、icon、action、block、cover
 */
export function pageState(kind, opts = {}) {
  const base = PAGE_PRESETS[kind] || {};
  const title = opts.title ?? (kind === "missing" && opts.name ? `找不到服务器「${opts.name}」` : base.title || "");
  const subtitle = opts.subtitle ?? base.subtitle ?? "";
  const useLogo = opts.logo ?? !!base.logo;
  const ic = opts.icon ?? base.icon ?? "";
  const spin = opts.spin ?? !!base.spin;
  const block = opts.block ?? !!base.block;
  const cover = opts.cover ?? false;

  const cls = "k-page-state" + (block ? " is-block" : cover ? " is-cover" : "");
  const head = useLogo
    ? h("img", { class: "k-page-logo", src: SHARED + "img/logo-16.png", alt: "", draggable: "false", width: 64, height: 64 })
    : ic
      ? h("span", { class: "k-page-ico", html: icon(ic) })
      : null;

  const subNode = subtitle
    ? h("div", { class: "k-page-t2" },
        spin ? h("span", { html: icon("spinner", "k-spin") }).firstElementChild : null,
        h("span", { text: subtitle }),
      )
    : null;

  const actNode = opts.action
    ? h("button", { type: "button", class: "k-btn k-btn-pri", text: opts.action.label, onclick: opts.action.onClick })
    : null;

  return h("div", { class: cls, role: block || kind === "offline" ? "alert" : "status" },
    head,
    h("div", { class: "k-page-t1", text: title }),
    subNode,
    actNode,
  );
}

/**
 * 全屏盖住当前窗口显示整页状态。
 * quitting 默认 block: true（--z-block 连标题栏一起盖）；offline / updating 默认 cover: true（留着标题栏和窗口三键）。
 */
export function showPageState(kind, opts = {}) {
  const block = opts.block ?? (kind === "quitting");
  const el = pageState(kind, { ...opts, block, cover: !block });
  document.body.appendChild(el);
  return {
    el,
    close() { el.remove(); },
  };
}
