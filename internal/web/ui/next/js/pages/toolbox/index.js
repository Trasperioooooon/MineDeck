// 工具箱页面入口（#/toolbox、#/toolbox/skin、#/toolbox/mrpack，旧地址经 main.js aliases 自动跳转）。
// 三页均保留底部胶囊（不调 ctx.shell.setWizard）；点胶囊里选中的「工具箱」回到入口页。

import { h } from "../../core/dom.js";
import * as router from "../../core/router.js";
import { emptyState } from "../../kit/states.js";
import { icon } from "../../lib/icons.js";
import { mountSkin } from "./skin.js";

export const styles = ["pages/toolbox.css"];

const TOOLS = [
  {
    id: "skin",
    title: "离线皮肤包生成",
    tag: "客户端资源包",
    ico: "player",
    cover: "vanilla",
    desc: "将离线服务器玩家的皮肤 PNG 打包为客户端资源包，支持按玩家名离线 UUID 映射默认皮肤，或按顺序替换。",
  },
  {
    id: "mrpack",
    title: "导出 Modrinth 整合包",
    tag: ".mrpack 分享包",
    ico: "package",
    cover: "neoforge",
    desc: "将模组与配置打包为标准 .mrpack 整合包；支持从已有模组服务器直接导出，或自选模组并由 MineDeck 自动补全前置。",
  },
];

function renderHome(host) {
  const cards = TOOLS.map(t => h("a", {
    class: "tb-card",
    href: `#/toolbox/${t.id}`,
    "data-tool": t.id,
    "data-cover": t.cover,
    "data-tip": t.desc,
  },
    h("div", { class: "tb-card-cover", html: icon(t.ico) }),
    h("div", { class: "tb-card-title", text: t.title }),
    h("div", { class: "tb-card-tag", text: t.tag }),
  ));

  host.replaceChildren(h("div", { class: "tb-page is-home" },
    h("h1", { class: "tb-q", text: "工具箱" }),
    h("div", { class: "tb-cards", role: "list" }, ...cards),
  ));
}

function renderMrpackPlaceholder(host) {
  const backBtn = h("button", {
    type: "button",
    class: "wbtn wbtn-back",
    onclick: () => router.go("/toolbox"),
  }, h("span", { class: "wbtn-lbl", html: icon("chevronRight") }, "上一步"));

  host.replaceChildren(
    h("div", { class: "tb-page is-placeholder" },
      emptyState({
        icon: "package",
        title: "导出 Modrinth 整合包",
        subtitle: "正在接入模组待装清单部件，请稍后再试",
        action: { label: "返回工具箱", onClick: () => router.go("/toolbox") },
      }),
    ),
    h("div", { class: "tb-nav" }, h("div", { class: "tb-nav-in" }, backBtn)),
  );
}

export function mount(ctx) {
  let subLife = null;
  let subCleanup = null;
  let curTool = null;

  function tearDownSub() {
    if (subCleanup) {
      subCleanup();
      subCleanup = null;
    }
    if (subLife) {
      subLife.end();
      subLife = null;
    }
  }

  function show(tool) {
    const t = String(tool || "").trim();
    if (t && t !== "skin" && t !== "mrpack") {
      router.go("/toolbox", { replace: true });
      return;
    }
    if (curTool === t && ctx.el.childElementCount > 0) return;

    tearDownSub();
    curTool = t;
    ctx.el.replaceChildren();

    if (t === "") {
      renderHome(ctx.el);
      return;
    }
    if (t === "skin") {
      subLife = ctx.child(ctx.el);
      subCleanup = mountSkin(subLife);
      return;
    }
    if (t === "mrpack") {
      renderMrpackPlaceholder(ctx.el);
    }
  }

  show(ctx.params.tool);

  return {
    update(params, { again } = {}) {
      if (again && !params.tool) {
        curTool = null;
      }
      show(params.tool);
    },
    unmount() {
      tearDownSub();
    },
  };
}
