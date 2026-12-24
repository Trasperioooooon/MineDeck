// 「加入待装清单…」：弹出这台机器上的服务器，逐台核对装不装得上，选一台加进去。
// 列服务器和核对都要等，等的时候人可能换了一条、收起了菜单：那一次就作废，晚到的不弹菜单、不报错，免得看着这一条却把上一条加了进去。
// 选好服务器、已经在加入的不作废：结果按条目记下，回到那一条看得到。

import { isLeft } from "../../core/api.js";
import { servers } from "../../core/data.js";
import { h } from "../../core/dom.js";
import { openMenu } from "../../kit/menu.js";
import { toast, toastErr } from "../../kit/toast.js";
import { icon } from "../../lib/icons.js";
import { svg as coreSvg } from "../../lib/pixel16.js";
import { coreLabel } from "../../parts/inst-util.js";
import { pickFor } from "./model.js";

const avatar = core => h("span", { class: "k-menu-av", "data-core": core, "aria-hidden": "true", html: coreSvg(core, 16) });
const version = srv => h("span", { text: `${coreLabel(srv.core)} ${srv.mc}` });
const spinner = () => h("span", { class: "k-spin", html: icon("spinner") });
const fail = (what, e) => { if (!e.needLogin) toastErr(what, e); }; // 登录过期的已经弹了登录框，不另报

/**
 * onAdded(条目编号, { server, text, skipped })：加进去了；onBusy(条目编号, 是不是正在加)。
 * 返回 { toggle, adding(条目编号), close }。
 */
export function createAdder(ctx, { onAdded, onBusy }) {
  let menu = null;
  let turn = 0; // 第几次点主键。作废时也加一，回来的对不上就不管
  let listing = false; // 这一次正在取服务器列表
  const adding = new Set(); // 正在加入的条目：这一条再点没有反应，免得发两遍；别的条照常能加

  // 点主键：btn 是那颗键，it 是现在这一条，members 是要加的几条（单条就是它自己）
  async function toggle(btn, it, members) {
    if (menu) { menu.close(); return; }
    if (listing || adding.has(it.id)) return;
    const my = ++turn;
    listing = true;
    let list;
    try {
      list = await ctx.wait(servers.refresh());
    } catch (e) {
      if (isLeft(e)) throw e;
      if (my === turn) fail("无法获取服务器列表", e);
      return;
    } finally { if (my === turn) listing = false; }
    if (my !== turn) return;
    if (!list.length) { toast("还没有服务器"); return; }

    const rows = list.map(s => ({ label: s.name, lead: avatar(s.core), trail: [version(s), spinner()], pending: true, onSelect: row => add(it, row) }));
    const mine = menu = openMenu(btn, rows, { tall: true, label: "加入哪台服务器的待装清单", onClose: () => { menu = null; } });
    let res;
    try {
      res = await ctx.api.get("/api/news/fit?id=" + encodeURIComponent(it.id));
    } catch (e) {
      if (isLeft(e)) throw e;
      if (menu !== mine) return;
      mine.close({ restoreFocus: true });
      fail("无法核对能装到哪些服务器", e);
      return;
    }
    if (menu !== mine) return;
    list.forEach((s, i) => {
      const srv = res.servers.find(x => x.name === s.name);
      if (!srv) { mine.setItem(i, { pending: false, disabled: true, trail: version(s) }); return; } // 这一会儿刚删掉的
      const pick = pickFor(srv, members, it.kind === "topic");
      const inCart = !pick.ok && srv.items.length === 1 && srv.items[0].fit === "cart";
      mine.setItem(i, {
        pending: false, disabled: !pick.ok, reason: pick.reason, pick,
        trail: pick.ok && it.kind === "topic" ? h("span", { class: "nw-n", text: `${pick.add.length} 项可装` }) : [inCart ? h("span", { class: "nw-in", html: icon("check") }) : null, version(srv)],
      });
    });
  }

  function add(it, row) {
    adding.add(it.id);
    onBusy(it.id, true);
    ctx.run(async () => {
      try {
        const { add: items, skip } = row.pick;
        const r = await ctx.api.post("/api/modcart", { inst: row.label, projectIds: items.map(x => x.modrinth) });
        // 加入时后端又核对了一遍，临到这时才查不到、不合适的不在里面
        const late = (r.skipped || []).map(x => `${items.find(m => m.modrinth === x.projectId)?.title || x.title || x.projectId}：${x.reason}`);
        const n = items.length - late.length;
        onAdded(it.id, {
          server: row.label,
          text: it.kind === "topic" ? `已将 ${n} 项加入「${row.label}」的待装清单` : `已加入「${row.label}」的待装清单`,
          skipped: [...skip, ...late].join("\n"),
        });
      } catch (e) {
        if (isLeft(e)) throw e;
        fail("加入待装清单失败", e);
      } finally {
        adding.delete(it.id);
        onBusy(it.id, false);
      }
    });
  }

  // 换了一条、离开这一页：收起菜单，还没弹出来的不再弹
  function close() {
    turn++;
    listing = false;
    menu?.close();
  }

  return { toggle, adding: id => adding.has(id), close };
}
