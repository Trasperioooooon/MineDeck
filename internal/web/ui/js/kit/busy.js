// 按键的忙碌反馈（MASTER 第 5 节「反馈」）。各处都用这一份，页面里不另写转圈、防重复点和最短时长。
//
// - 刷新类的键（刷新、重新检测、重试）：图标自己转，用 spinWhile。回来得快也转满 --dur-refresh，不然看不出点过。
// - 要等一会儿的操作（启动、加入清单）：图标换成转圈的，用 busyWhile。
// - 键跟着数据一起重画、点了以后整块换掉的：自己照忙不忙画转圈，用 atLeast 等请求。
//
// 忙着的时候再点，两个函数都不再跑一遍，直接返回 undefined。中途离开了这一页、键被换掉了都不要紧。
// 报错由 run 自己处理，没处理的照样往外抛。

import { h } from "../core/dom.js";
import { ms, reduced } from "../core/motion.js";
import { icon } from "../lib/icons.js";

/**
 * 等 job 落定，而且从现在起至少过了 --dur-refresh（「减少动态」开着也一样）。结果和报错照 job 的原样交出去。
 * 数据早就回来、键还转着的这一小段里，人还能接着点别的：数据要么一到就生效（接在 job 的 then 里），要么等画面一起换，
 * 不能只换一半，画面上看到的和真正会用的得是同一份；等完再用的，先看这中间有没有更新的。
 */
export async function atLeast(job) {
  const full = new Promise(ok => { setTimeout(ok, ms("--dur-refresh")); });
  try { return await job; } finally { await full; }
}

/**
 * run() 跑着的时候 btn 的图标转着，返回 run 的结果。run 里数据一到就能画，不用等图标转完。
 * 「减少动态」开着时不转，图标换成强调色（kit.css）。
 * full 传 false 是进页面自己取的那一次，不是谁点的：不用转满，免得刚停下来就去点的那一下不算数。
 */
export async function spinWhile(btn, run, full = true) {
  if (btn.hasAttribute("aria-busy")) return;
  const ico = btn.querySelector(".ico");
  ico.getAnimations().forEach(a => a.cancel()); // 上一次停下以后还在把那一圈转完
  btn.classList.add("is-busy");
  btn.setAttribute("aria-busy", "true");
  ico.classList.add("k-spin");
  try {
    return await (full ? atLeast(run()) : run());
  } finally {
    const m = new DOMMatrixReadOnly(ico.isConnected && !reduced() ? getComputedStyle(ico).transform : "none");
    const turned = (Math.atan2(m.b, m.a) / (2 * Math.PI) + 1) % 1;
    btn.classList.remove("is-busy");
    btn.removeAttribute("aria-busy");
    ico.classList.remove("k-spin");
    // 停在半圈的，照原来的快慢把这一圈转完，不跳回去
    if (turned) ico.animate([{ transform: `rotate(${turned}turn)` }, { transform: "rotate(1turn)" }], ms("--dur-spin") * (1 - turned));
  }
}

/** run() 跑着的时候 btn 的图标换成转圈的（没有图标的加在字前面），完了换回来。返回 run 的结果。 */
export async function busyWhile(btn, run) {
  if (btn.hasAttribute("aria-busy")) return;
  const old = btn.querySelector(".ico"), spin = h("span", { html: icon("spinner", "k-spin") }).firstElementChild;
  if (old) old.replaceWith(spin); else btn.prepend(spin);
  btn.setAttribute("aria-busy", "true");
  try {
    return await run();
  } finally {
    btn.removeAttribute("aria-busy");
    if (old) spin.replaceWith(old); else spin.remove(); // run 里自己换过图标的，spin 已经不在页面上，什么也不发生
  }
}
