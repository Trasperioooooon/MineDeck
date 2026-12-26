// 资讯页右边三块：封面、正文、底下一条。换一条时逐项换，画的永远是眼下这一条（连着点时上一次没换完的作废）。

import { h } from "../../core/dom.js";
import { play } from "../../core/motion.js";
import { attachVScroll } from "../../kit/scroll.js";
import { swapItems } from "../../kit/swap.js";
import { icon } from "../../lib/icons.js";
import { fmtDownloads, makeTile } from "../../parts/mod-cart.js";
import { bodyEl, siteOf, wireLink } from "./body.js";
import { createAdder } from "./cart.js";
import { metaText, updatedText } from "./model.js";

/** 图标瓦片。专题、教程用程序的图标，模组和插件用 Modrinth 上的，没有就是首字母。 */
export function tileOf(it, facts) {
  const glyph = { topic: ["list", 7], guide: ["doc", 3] }[it.kind];
  if (glyph) return h("span", { class: "mc-tile", "data-hue": glyph[1], html: icon(glyph[0]) });
  return makeTile(it.title, it.id, facts[it.modrinth]?.icon || "");
}

const put = (el, ...kids) => el.replaceChildren(...kids.flat().filter(Boolean));
const bars = (...names) => names.map(n => h("span", { class: "k-sk " + n }));

/**
 * facts() 给各个 Modrinth 项目的图标、加载器、下载量（{ 项目 ID: {…} }，没取到的不在里面）；find(编号) 找一条；onGo(编号) 点了专题的成员。
 * 返回 { els, show(it, { dir, instant }), loading(), paintFacts(), close(), destroy() }。
 */
export function createReader(ctx, { facts, find, onGo }) {
  let cur = null;
  const added = new Map(); // 条目编号 → 加入以后底下那一条写的

  const cover = h("div", { class: "nw-col nw-cover" });
  const text = h("div", { class: "nw-text" });
  const read = h("div", { class: "nw-col nw-read" }, h("div", { class: "nw-read-w" }, text));
  const strip = h("div", { class: "nw-col nw-strip" });
  const vs = attachVScroll(text);

  const adder = createAdder(ctx, {
    onAdded(id, res) {
      added.set(id, res);
      if (cur?.id === id) paintResult();
    },
    onBusy(id, on) { if (cur?.id === id) setBusy(strip.querySelector(".nw-main"), on); },
  });
  // 加入时后端要先问 Modrinth 才回话：加号换成转圈的
  const setBusy = (btn, on) => {
    if (!btn) return;
    if (on) btn.setAttribute("aria-busy", "true"); else btn.removeAttribute("aria-busy");
    btn.querySelector(".ico").outerHTML = on ? icon("spinner", "k-spin") : icon("plus");
  };

  // ---- 封面 ----
  const kv = (n, label) => h("div", { class: "nw-kv" }, h("b", { text: n }), h("span", { text: label }));
  function drawCover() {
    const f = facts()[cur.modrinth];
    cover.dataset.kind = cur.kind;
    cover.dataset.id = cur.id;
    put(cover, tileOf(cur, facts()),
      h("div", { class: "nw-ct" }, h("div", { class: "nw-title", text: cur.title }), h("div", { class: "nw-meta", text: metaText(cur, f) })),
      f && h("div", { class: "nw-kvs" }, kv(fmtDownloads(f.downloads), "累计下载"), f.updated && kv(updatedText(f.updated), "最近更新")));
  }

  // ---- 正文 ----
  const memberEl = m => h("button", { type: "button", class: "nw-mem", "data-id": m.id, onclick: () => onGo(m.id) },
    tileOf(m, facts()),
    h("span", { class: "nw-row-tx" }, h("span", { class: "nw-mem-t", text: m.title }), h("span", { class: "nw-row-s", text: m.summary })),
    h("span", { class: "nw-go", html: icon("chevronRight") }));
  const membersOf = it => it.members.map(find).filter(Boolean);
  function drawText() {
    const mems = membersOf(cur);
    put(text, bodyEl(ctx, cur.body), mems.length && h("div", { class: "nw-mems" }, mems.map(memberEl)));
    text.scrollTop = 0;
    vs.paint();
  }

  // ---- 底下一条 ----
  const ext = (url, tip, ic) => wireLink(ctx, h("a", { class: "k-btn-ico", "data-tip": tip, "aria-label": tip.split("\n")[0], html: icon(ic) }), url);
  const label = (ic, s) => h("span", { class: "k-btn-lbl", html: icon(ic) }, s);
  function mainKey(it) {
    if (it.url) return wireLink(ctx, h("a", { class: "k-btn k-btn-pri nw-main" }, label("share", it.kind === "guide" ? "打开教程" : "打开项目页")), it.url);
    const btn = h("button", { type: "button", class: "k-btn k-btn-pri nw-main", "aria-haspopup": "menu", "aria-expanded": "false" },
      label("plus", it.kind === "topic" ? "全部加入待装清单…" : "加入待装清单…"));
    btn.addEventListener("click", () => {
      if (cur !== it) return; // 已经换了一条，这颗键正在淡出
      ctx.run(() => adder.toggle(btn, it, it.kind === "topic" ? membersOf(it) : [it]));
    });
    setBusy(btn, adder.adding(it.id));
    return btn;
  }
  function drawStrip() {
    put(strip,
      cur.url && h("span", { class: "nw-site", text: siteOf(cur.url) }),
      cur.modrinth && ext("https://modrinth.com/project/" + cur.modrinth, "在 Modrinth 查看介绍", "share"),
      cur.links.map(l => ext(l.url, `${l.label}\n${siteOf(l.url)}`, "doc")),
      h("span", { class: "k-sp" }), resultEl(), mainKey(cur));
  }
  function resultEl() {
    const r = added.get(cur.id);
    return r && h("span", { class: "nw-res", role: "status", "data-tip": r.skipped || undefined, html: icon("check") },
      h("span", { class: "nw-res-t", text: r.text }),
      r.skipped ? h("span", { class: "k-sr", text: r.skipped }) : null, // 悬停里的原因，读屏一起念
      h("a", { href: `#/inst/${encodeURIComponent(r.server)}/addons`, text: "前往安装" }));
  }
  // 加完只换结果那一小段，外链和主键不动
  function paintResult() {
    strip.querySelector(".nw-res")?.remove();
    const el = resultEl();
    strip.querySelector(".nw-main")?.before(el);
    play(el, [{ opacity: 0, transform: "translateX(5px)" }, { opacity: 1, transform: "none" }], { dur: "--dur-in", ease: "--ease-out" });
  }

  return {
    els: [cover, read, strip],
    show(it, { dir = 1, instant = false } = {}) {
      const top = cur?.id === it.id ? text.scrollTop : 0; // 看着的这一条内容更新了：停在原来看到的地方
      cur = it;
      adder.close();
      if (instant) { drawCover(); drawText(); text.scrollTop = top; drawStrip(); return; }
      cover.dataset.kind = it.kind; // 底色跟着过渡，不等里面的东西换完
      for (const [el, draw] of [[cover, drawCover], [text, drawText], [strip, drawStrip]]) {
        swapItems(el, () => { if (cur) draw(); }, { dir }); // 旧的淡出这一会儿可能已经变成骨架了
      }
    },
    loading() {
      cur = null;
      cover.dataset.kind = "";
      put(cover, h("span", { class: "mc-tile k-skel" }), h("div", { class: "nw-ct k-skel" }, bars("nw-sk-a", "nw-sk-b")));
      put(text, h("div", { class: "k-skel" }, bars("nw-sk-c", "nw-sk-d", "nw-sk-e")));
      put(strip);
    },
    // 图标和两个数晚到：只改这几处，正文和滚到哪了不动
    paintFacts() {
      if (!cur || cover.dataset.id !== cur.id) return; // 正在换，换上来的那一份会带着新的
      drawCover();
      for (const el of text.querySelectorAll(".nw-mem")) el.querySelector(".mc-tile").replaceWith(tileOf(find(el.dataset.id), facts()));
    },
    close: adder.close,
    destroy() { adder.close(); vs.destroy(); },
  };
}
