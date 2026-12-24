// 资讯页（#/news，草图 design-system/redesign/news.html 的 entry=dock 那一版）。左边挑，右边看。
// 内容经 core/news.js 从后端取；分类、搜索和给人看的字在 model.js，右边三块在 reader.js，加入待装清单在 cart.js，正文和外链在 body.js。

import { isLeft } from "../../core/api.js";
import { news } from "../../core/data.js";
import { h } from "../../core/dom.js";
import { env } from "../../core/env.js";
import { reduced } from "../../core/motion.js";
import { isUnread, loadNews, markSeen, refreshNews } from "../../core/news.js";
import { createField } from "../../kit/field.js";
import { attachVScroll } from "../../kit/scroll.js";
import { createSeg } from "../../kit/seg.js";
import { createSlider } from "../../kit/slide.js";
import { emptyState } from "../../kit/states.js";
import { swapBatch } from "../../kit/swap.js";
import { setTip } from "../../kit/tip.js";
import { toastErr } from "../../kit/toast.js";
import { icon } from "../../lib/icons.js";
import { fmtAt } from "../../parts/defender.js";
import { styles as modCartStyles } from "../../parts/mod-cart.js";
import { TABS, filterItems, kindLabel } from "./model.js";
import { createReader, tileOf } from "./reader.js";

export const styles = ["pages/news.css", ...modCartStyles];

const SUGGEST = "https://minedeck.cn/feedback/?kind=suggestion";

let facts = {}; // 各个 Modrinth 项目的图标、加载器、下载量。离开再回来先用上一次的，不从首字母重新变一遍

export function mount(ctx) {
  let items = [], shown = ""; // 现在画着的内容，和它的 JSON（没变就不重画）
  let tab = "all", query = "", sel = "";
  let asking = false; // 正在取：第一次打开、点了刷新或重试

  // ---- 左栏 ----
  const seg = createSeg({ options: TABS, value: tab, size: "pill", label: "分类", onChange: setTab });
  const search = createField({ variant: "search", placeholder: "搜索", ariaLabel: "搜索资讯", onInput: v => { query = v; refilter(); } });
  const list = h("div", { class: "nw-list" });
  const rows = h("div", { class: "nw-rows" }, list);
  const box = h("div", { class: "nw-scroll", role: "listbox", "aria-label": "资讯" }, rows);
  const warnDot = h("i", { class: "nw-warn", "aria-hidden": "true" });
  const when = h("span", { class: "nw-when" });
  const again = h("button", { type: "button", class: "k-btn-ico", "aria-label": "刷新", "data-tip": "刷新", html: icon("refresh"), onclick: () => ask(refreshNews) });
  const foot = h("div", { class: "nw-foot" }, h("span", { class: "nw-upd" }, warnDot, when), h("span", { class: "k-sp" }),
    h("a", { class: "nw-quiet", href: SUGGEST, target: "_blank", rel: "noopener noreferrer", text: "推荐收录" }), again);
  const left = h("div", { class: "nw-col nw-left" }, seg.el, search.el, h("div", { class: "nw-listw" }, box), foot);
  const vs = attachVScroll(box);
  const slider = createSlider(rows, { itemSelector: ".nw-row.is-on", axis: "y" });

  const find = id => items.find(x => x.id === id);
  const reader = createReader(ctx, { facts: () => facts, find, onGo: goMember });

  const panel = h("div", { class: "nw-panel" }, left, reader.els);
  const failed = h("div", { class: "nw-panel is-failed", hidden: true },
    emptyState({ icon: "globe", title: "暂时无法获取资讯", action: { label: "重试", icon: "refresh", onClick: () => ask(refreshNews) } }));
  ctx.el.append(h("div", { class: "nw-page" }, h("h1", { class: "nw-q", text: "资讯" }), panel, failed));

  // ---- 取内容 ----
  function ask(load) {
    if (asking) return;
    asking = true;
    paint();
    ctx.run(async () => {
      try {
        await ctx.wait(load());
        if (lacking) ctx.run(loadFacts);
      } catch (e) {
        if (isLeft(e)) throw e;
        if (!e.needLogin) toastErr("获取资讯失败", e); // 和 MineDeck 自己断开了；官网连不上的不在这里，那写在 failed 里
      } finally {
        asking = false;
        paint();
      }
    });
  }

  // 整页按现在手上有的画：有内容、正在取、取不到
  function paint() {
    const v = news.value;
    const now = v?.items || [];
    const loading = !now.length && asking;
    panel.hidden = !now.length && !loading;
    failed.hidden = !panel.hidden;
    if (!panel.hidden) paintFoot(v, loading);
    else setTip(failed.querySelector(".k-state-t1"), v?.offline ? "minedeck.cn 和 GitHub 都连不上，本机也还没有缓存" : "没有取到内容，本机也还没有缓存");
    seg.setDisabled(loading);
    search.setDisabled(loading);
    box.setAttribute("aria-busy", String(loading));
    if (loading) { paintSkeleton(); return; }
    const json = JSON.stringify(now);
    if (!now.length || json === shown) return;
    shown = json;
    setItems(now);
  }

  function paintFoot(v, loading) {
    const stale = !loading && !!v?.failed;
    foot.classList.toggle("is-stale", stale);
    setTip(when.parentElement, stale ? `这次没有取到最新内容${v.offline ? "（连不上 minedeck.cn 和 GitHub）" : ""}，显示的是本机缓存` : "");
    when.textContent = loading ? "正在获取" : "更新于 " + fmtAt(v.checkedAt).slice(5);
    again.classList.toggle("is-busy", asking);
    if (asking) again.setAttribute("aria-busy", "true");
    else again.removeAttribute("aria-busy");
  }

  function paintSkeleton() {
    items = []; shown = ""; sel = "";
    const one = () => h("div", { class: "nw-row k-skel" }, h("span", { class: "mc-tile" }),
      h("span", { class: "nw-row-tx" }, h("span", { class: "k-sk nw-sk-t" }), h("span", { class: "k-sk nw-sk-s" })));
    list.replaceChildren(...Array.from({ length: 6 }, one));
    slider.place(false);
    reader.loading();
  }

  // 右边画着的全部内容：专题还列着成员的名字和说明
  const faceOf = it => it && JSON.stringify([it, it.members.map(find)]);

  // 换上一份内容：选着的那一条还列着就接着看它、列表也不挪；没了、改得不合筛选了就看第一条；一条都筛不出来时右边不动
  function setItems(now) {
    const old = find(sel), face = faceOf(old), top = box.scrollTop, focused = list.contains(document.activeElement);
    items = now;
    const left = filterItems(items, tab, query);
    const cur = left.find(x => x.id === sel) || left[0] || find(sel) || items[0];
    if (faceOf(cur) !== face) {
      sel = cur.id;
      markSeen(sel);
      reader.show(cur, { instant: true });
    }
    drawList();
    if (old && cur.id === old.id) box.scrollTop = top;
    if (focused) list.querySelector(".is-on, .nw-none button")?.focus({ preventScroll: true }); // 有焦点的那一行重画掉了
    ctx.run(loadFacts);
  }

  // 图标、加载器、下载量和更新日期向 Modrinth 现取，晚到。取不到不出声：没有它们也看得了
  let asked = 0, got = 0; // 问到第几次、手上是第几次的。内容更新了会再问一次，先问的可能后回，不能盖掉后问的
  let lacking = false; // 最近一次没取到，点「刷新」时再问
  async function loadFacts() {
    const my = ++asked;
    lacking = false;
    let r;
    try { r = await ctx.api.get("/api/news/projects"); } catch (e) { if (isLeft(e)) throw e; if (my === asked) lacking = true; return; }
    if (my < got) return;
    got = my;
    if (JSON.stringify(r.projects) === JSON.stringify(facts)) return;
    facts = r.projects;
    for (const row of list.querySelectorAll(".nw-row")) {
      const it = find(row.dataset.id);
      if (it?.modrinth) row.querySelector(".mc-tile").replaceWith(tileOf(it, facts));
    }
    reader.paintFacts();
  }

  // ---- 列表 ----
  function rowEl(it) {
    const on = it.id === sel;
    return h("div", { class: "nw-row" + (on ? " is-on" : ""), role: "option", tabindex: on ? "0" : "-1", "aria-selected": String(on), "data-id": it.id },
      tileOf(it, facts),
      h("span", { class: "nw-row-tx" },
        h("span", { class: "nw-row-t" }, isUnread(it.id) ? h("i", { class: "nw-dot", role: "img", "aria-label": "新内容" }) : null, h("span", { class: "nw-row-nm", text: it.title })),
        h("span", { class: "nw-row-s", text: it.summary })),
      h("span", { class: "nw-kind", text: kindLabel(it) }));
  }

  const noneEl = () => h("div", { class: "nw-none" }, "没有符合条件的内容",
    query.trim() ? h("button", { type: "button", class: "nw-quiet", text: "清除搜索", onclick: () => { search.setValue(""); query = ""; refilter(); search.focus(); } }) : null);

  function drawList() {
    const now = filterItems(items, tab, query);
    list.replaceChildren(...(now.length ? now.map(rowEl) : [noneEl()]));
    // 选着的在下面看不见时，让它露出来，上面还留一行
    const on = list.querySelector(".is-on");
    box.scrollTop = on && on.offsetTop + on.offsetHeight > box.clientHeight ? on.offsetTop - on.offsetHeight : 0;
    slider.place(false);
    vs.paint();
  }

  // 列表一批换。选中框先收起来，换完再放到新的位置。返回换完的 Promise
  function redraw(dir) {
    slider.el.style.opacity = "0";
    return swapBatch(list, drawList, { dir, scrollContainer: box });
  }

  // 分类、搜索变了：选着的筛掉了就看第一条
  function refilter({ dir = 0 } = {}) {
    if (!items.length) return;
    const now = filterItems(items, tab, query);
    if (now.length && !now.some(x => x.id === sel)) select(now[0].id);
    redraw(dir);
  }

  function resetFilter() {
    search.setValue("");
    query = "";
    tab = "all";
    seg.setValue("all", { silent: true });
  }

  function setTab(v, prev) {
    const at = k => TABS.findIndex(x => x[0] === k);
    tab = v;
    refilter({ dir: Math.sign(at(v) - at(prev)) || 1 });
  }

  function select(id) {
    const it = find(id);
    if (!it || id === sel) return;
    const now = filterItems(items, tab, query);
    const from = now.findIndex(x => x.id === sel), to = now.findIndex(x => x.id === id);
    sel = id;
    markSeen(id);
    for (const row of list.querySelectorAll(".nw-row")) {
      const on = row.dataset.id === id;
      row.classList.toggle("is-on", on);
      row.setAttribute("aria-selected", String(on));
      row.tabIndex = on ? 0 : -1;
      if (!on) continue;
      row.querySelector(".nw-dot")?.remove();
      row.scrollIntoView({ block: "nearest", behavior: reduced() ? "instant" : "smooth" });
    }
    slider.place();
    // 窄屏里正文在屏幕外面，不用逐项换；一次换完，高度定了，接着滚过去才滚得到位
    reader.show(it, { dir: from < 0 || to >= from ? 1 : -1, instant: env.isNarrow });
  }

  // 专题的成员：不在现在这份列表里的（筛着别的类、搜着别的字），先回到「全部」
  function goMember(id) {
    const away = !filterItems(items, tab, query).some(x => x.id === id), dir = tab === "all" ? 0 : -1;
    if (away) resetFilter();
    select(id);
    toReader();
    // 点的那一行跟着专题的正文一起换走了，焦点接到列表里选中的这一条上
    const focus = () => list.querySelector(".is-on")?.focus({ preventScroll: true });
    if (away) redraw(dir).then(focus);
    else focus();
  }

  // 窄屏里正文在列表下面：点了一条就滚过去
  function toReader() {
    if (env.isNarrow) reader.els[0].scrollIntoView({ block: "start", behavior: reduced() ? "instant" : "smooth" });
  }

  list.addEventListener("click", e => {
    const row = e.target.closest(".nw-row[data-id]");
    if (row) { select(row.dataset.id); toReader(); }
  });
  list.addEventListener("keydown", e => {
    const all = [...list.querySelectorAll(".nw-row[data-id]")], i = all.indexOf(e.target.closest(".nw-row"));
    if (i < 0) return;
    const to = { ArrowDown: i + 1, ArrowUp: i - 1, Home: 0, End: all.length - 1 }[e.key];
    if (to === undefined) return;
    e.preventDefault();
    if (!all[to]) return;
    select(all[to].dataset.id);
    all[to].focus({ preventScroll: true });
  });

  ctx.sub(news, paint);
  ask(loadNews);

  return {
    // 又点了一次胶囊里亮着的「资讯」：回到这一页的起点
    update(_, { again } = {}) {
      if (!again || !items.length) return;
      resetFilter();
      select(items[0].id);
      redraw(0);
      ctx.el.scrollTop = 0; // 窄屏是整页在滚
    },
    unmount() {
      reader.destroy();
      vs.destroy();
      slider.destroy();
      seg.destroy();
      search.destroy();
    },
  };
}
