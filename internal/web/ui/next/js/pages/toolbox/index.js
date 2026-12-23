// 工具箱页面入口（#/toolbox、#/toolbox/skin、#/toolbox/mrpack、#/toolbox/serverpack，旧地址经 main.js aliases 自动跳转）。
// 三页均保留底部胶囊（不调 ctx.shell.setWizard）；点胶囊里选中的「工具箱」回到入口页。

import { h } from "../../core/dom.js";
import * as router from "../../core/router.js";
import { icon } from "../../lib/icons.js";
import { styles as modCartStyles } from "../../parts/mod-cart.js";
import { mountMrpack } from "./mrpack.js";
import { mountServerPack } from "./serverpack.js";
import { mountSkin } from "./skin.js";

export const styles = ["pages/toolbox.css", ...modCartStyles];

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
  {
    id: "serverpack",
    title: "整合包转服务端包",
    tag: "自动识别客户端模组",
    ico: "server",
    cover: "forge",
    desc: "将客户端整合包转换为服务端包：识别只在客户端使用的模组并默认禁用，去除光影、纯资源包等客户端文件；可先开服验证，再下载或直接导入为服务器。",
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
    if (t && t !== "skin" && t !== "mrpack" && t !== "serverpack") {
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
      subLife = ctx.child(ctx.el);
      subCleanup = mountMrpack(subLife);
      return;
    }
    if (t === "serverpack") {
      subLife = ctx.child(ctx.el);
      subCleanup = mountServerPack(subLife);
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
