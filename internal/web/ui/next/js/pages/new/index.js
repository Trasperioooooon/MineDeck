// 新建服务器向导（#/new，按 wizard.html 与 API.md 独立实现）。
// 原版 3 步（核心与版本 → 配置服务器参数 → 配置联机与访问）；
// 其余 11 种可下载核心 4 步（多第二步预装插件/模组）；不包含 `other`（按原样启动，只在接管本地服出现）。

import { isLeft } from "../../core/api.js";
import { appInfo, servers } from "../../core/data.js";
import { h } from "../../core/dom.js";
import { cloudEligible, localOnly } from "../../core/env.js";
import { openURL } from "../../core/host.js";
import { go } from "../../core/router.js";
import { icon } from "../../lib/icons.js";
import { createSeg } from "../../kit/seg.js";
import { shake } from "../../kit/shake.js";
import { setHold } from "../../kit/hold.js";
import { createSwitch } from "../../kit/switch.js";
import { setTip, showTip } from "../../kit/tip.js";
import { toastErr } from "../../kit/toast.js";
import { createMemGrid, styles as memStyles } from "../../parts/mem-grid.js";
import { createModCart, styles as cartStyles } from "../../parts/mod-cart.js";
import { createNetPanel, styles as netStyles } from "../../parts/net-panel.js";
import {
  coreLabel,
  createCorePicker,
  fetchLatestBuild,
  isProxyCore,
  nounOfCore,
} from "../stage3-shared/core-picker.js";
import { createCoverCard } from "../stage3-shared/cover-card.js";
import {
  consumePendingDraft,
  saveFormDraft,
  saveModCartHandoff,
  saveTaskMeta,
} from "../stage3-shared/handoff.js";
import {
  renderPathDisplay,
  resolveServersRoot,
  rootPickWhy,
  validateServerName,
} from "../stage3-shared/path-name.js";
import { createWhoBar } from "../stage3-shared/whitelist-chips.js";

export const styles = ["pages/new.css", ...memStyles, ...cartStyles, ...netStyles];

const EULA_URL = "https://aka.ms/MinecraftEULA";
const DEFAULT_MOTD = "MineDeck 开服 · 一起来玩";

const ALT_LINKS = [
  { href: "#/import/modpack", ic: "package", label: "导入整合包", lanTip: "导入整合包仅支持在本机操作" },
  { href: "#/import/map", ic: "map", label: "导入地图存档" },
  { href: "#/import/transfer", ic: "archiveRestore", label: "导入交接包" },
  { href: "#/import/adopt", ic: "folderInput", label: "接管本地服" },
];

function validPortNum(raw) {
  const s = String(raw ?? "").trim();
  if (!/^\d+$/.test(s)) return 0;
  const n = Number(s);
  return n >= 1 && n <= 65535 ? n : 0;
}

function memInfoFromApp(info) {
  const ramMb = Number(info?.ramMb) || 0;
  if (!(ramMb > 0)) return { ramMb: 0, availMb: 0, capMb: 0, availUnknown: true };
  const availMb = Number(info?.availRamMb ?? info?.availMb) || 0;
  const capMb = availMb >= 512 ? Math.floor(availMb / 512) * 512 : 0;
  return { ramMb, availMb, capMb, availUnknown: !(availMb > 0) };
}

export function mount(ctx) {
  const restored = consumePendingDraft("/new");

  const st = {
    stepId: restored?.stepId || "core",
    core: restored?.core || "paper",
    mc: restored?.mc || "",
    name: restored?.name || "",
    nameTouched: !!restored?.nameTouched,
    motd: restored?.motd ?? DEFAULT_MOTD,
    icon: restored?.icon || "",
    xmxMb: Number(restored?.xmxMb) || 0,
    memTouched: !!restored?.memTouched,
    root: restored?.root || "",
    port: restored?.port ? String(restored.port) : "",
    portTouched: !!restored?.portTouched,
    portBusyMsg: "",
    difficulty: restored?.difficulty || "easy",
    gamemode: restored?.gamemode || "survival",
    allowFlight: restored?.allowFlight ?? "1",
    eula: !!restored?.eula,
    onlineMode: !!restored?.onlineMode,
    whiteList: !!restored?.whiteList,
    whitelistPlayers: Array.isArray(restored?.whitelistPlayers) ? restored.whitelistPlayers.slice() : [],
    via: restored?.via || "lan",
    lanBroadcast: restored?.lanBroadcast !== false,
    frpsOn: !!restored?.frpsOn,
    remotePort: restored?.remotePort || "",
    tunnel: restored?.tunnel || null,
    cartSummary: restored?.cartSummary
      ? {
          ...restored.cartSummary,
          items: Array.isArray(restored.cartSummary.items) ? restored.cartSummary.items.slice() : [],
          local: Array.isArray(restored.cartSummary.local) ? restored.cartSummary.local.slice() : [],
        }
      : { count: 0, localCount: 0, total: 0, items: [], local: [] },
    lastAddonFamily: restored?.lastAddonFamily || "",
    verLoading: false,
    submitting: false,
  };

  let stepCtx = null;
  let corePicker = null;
  let modCart = null;
  let coverCard = null;
  let memGrid = null;
  let netPanel = null;
  let whoBar = null;
  let portInp = null;
  let portStEl = null;
  let portNoteEl = null;
  let pathTxtEl = null;
  let pathBtnEl = null;
  let pathNoteEl = null;
  let eulaRowEl = null;
  let eulaMsgEl = null;
  let portCheckSeq = 0;
  let cartClearSeq = 0;
  let cartClearPromise = null;

  let memInfo = memInfoFromApp(appInfo.value);
  let serversDir = resolveServersRoot(appInfo.value);
  let isLocal = appInfo.value?.local !== false;
  let canManage = Boolean(appInfo.value?.canManage ?? isLocal);
  let globalFrps = null;
  let altLanLinks = [];

  function readFrpsFromInfo(info) {
    const cfg = info && info.config;
    if (cfg && cfg.frpsAddr) {
      return { addr: cfg.frpsAddr, port: Number(cfg.frpsPort) || 7000, tokenSet: !!cfg.frpsTokenSet };
    }
    return null;
  }
  globalFrps = readFrpsFromInfo(appInfo.value);

  // 第一步（选核心）标题行右边的云服务器入口：只在本机的 Windows 窗口里出现（同标题栏胶囊的条件，共用 cloudEligible），
  // 只在这一步出现；点它去「设置 → 云服务器」。淡色文字链接用共用的 k-link 样式。
  // 定义放在 ctx.sub(appInfo) 之前：订阅已有值时会马上回调一次，不能引用还没初始化的 const
  const cloudLinkEl = h("a", { class: "k-link s3-cloudlink", href: "#/settings/cloud", hidden: true },
    h("span", { text: "不想在本机开服？不妨看看云服务器！" }),
    h("span", { class: "s3-cloudlink-ic", html: icon("arrowRight") }),
  );
  const paintCloudLink = () => { cloudLinkEl.hidden = !(st.stepId === "core" && cloudEligible()); };

  ctx.sub(appInfo, info => {
    if (!info) return;
    if (typeof info.local === "boolean") isLocal = info.local;
    canManage = Boolean(info.canManage ?? isLocal);
    serversDir = resolveServersRoot(info, serversDir);
    if (!(memInfo.ramMb > 0)) {
      const fromApp = memInfoFromApp(info);
      if (fromApp.ramMb > 0) {
        memInfo = fromApp;
        if (memGrid) memGrid.setMemInfo(memInfo);
      }
    }
    globalFrps = readFrpsFromInfo(info);
    if (pathTxtEl) paintPathDisplay();
    syncAltHold();
    paintCloudLink();
    if (netPanel) {
      netPanel.setFrps(globalFrps);
      netPanel.setLocal(canManage);
    }
  });
  ctx.sub(servers, () => {
    if (st.stepId === "config") syncNav();
  });

  appInfo.load().catch(() => {});
  servers.load().catch(() => {});

  // 后台预加载本机内存上限和推荐端口
  ctx.run(async () => {
    const [mcRes, portRes] = await Promise.allSettled([
      ctx.api.get("/api/memcap"),
      st.portTouched ? Promise.resolve(null) : ctx.api.get("/api/ports/suggest?from=25565"),
    ]);
    if (mcRes.status === "fulfilled" && mcRes.value) {
      memInfo = mcRes.value;
      if (!st.memTouched) {
        st.xmxMb = defaultMemForCore();
      }
      if (memGrid) {
        memGrid.setMemInfo(memInfo);
        if (!st.memTouched) memGrid.setValue(st.xmxMb, { silent: true });
      }
    } else if (mcRes.status === "rejected" && !isLeft(mcRes.reason)) {
      memInfo = { ...memInfo, loadFailed: true };
      if (memGrid) memGrid.setMemInfo(memInfo);
      toastErr("读取系统内存信息失败", mcRes.reason);
    }
    if (portRes.status === "fulfilled" && portRes.value && !st.portTouched && !st.port) {
      st.port = String(portRes.value.port || 25565);
      if (portInp) {
        portInp.value = st.port;
        paintPortStatus();
      }
      if (netPanel) netPanel.setPort(Number(st.port) || 25565);
    }
  });

  const qEl = h("h1", { class: "s3-q", id: "nw-q" });
  const qsubEl = h("div", { class: "s3-qsub", id: "nw-qsub", hidden: true });
  const stageEl = h("div", { class: "s3-stage", id: "nw-stage" });
  const qRowEl = h("div", { class: "s3-qrow" }, qEl, cloudLinkEl);
  const pageEl = h("div", { class: "s3-page" }, qRowEl, qsubEl, stageEl);
  ctx.el.replaceChildren(pageEl);

  function stepOrder() {
    return st.core === "vanilla"
      ? ["core", "config", "net"]
      : ["core", "cart", "config", "net"];
  }

  function curStepIndex() {
    const order = stepOrder();
    const idx = order.indexOf(st.stepId);
    return idx >= 0 ? idx : 0;
  }

  function defaultServerName() {
    return st.core === "vanilla" ? "我的原版服务器" : `我的 ${coreLabel(st.core)} 服务器`;
  }

  function defaultMemForCore() {
    const want = isProxyCore(st.core) ? 1024 : 4096;
    return Math.max(512, Math.min(want, memInfo.capMb || want));
  }

  function endStepCtx() {
    if (corePicker) { corePicker.destroy(); corePicker = null; }
    if (modCart) { modCart.destroy(); modCart = null; }
    if (memGrid) { memGrid.destroy(); memGrid = null; }
    if (netPanel) { netPanel.destroy(); netPanel = null; }
    if (whoBar) { whoBar.destroy(); whoBar = null; }
    coverCard = portInp = portStEl = portNoteEl = pathTxtEl = pathBtnEl = pathNoteEl = eulaRowEl = eulaMsgEl = null;
    if (stepCtx) { stepCtx.end(); stepCtx = null; }
  }

  function syncNav() {
    const order = stepOrder();
    const idx = curStepIndex();
    const isLast = idx === order.length - 1;
    let nextDisabled = st.submitting;
    let nextWhy = "";

    if (st.stepId === "core") {
      if (st.verLoading) {
        nextDisabled = true;
        nextWhy = "正在加载版本列表";
      } else if (!st.mc) {
        nextDisabled = true;
        nextWhy = "请先选择游戏版本";
      }
    } else if (st.stepId === "config") {
      const nameErr = validateServerName(st.name, servers.value);
      if (nameErr) {
        nextDisabled = true;
        nextWhy = nameErr;
      } else if (!isProxyCore(st.core) && !validPortNum(st.port)) {
        nextDisabled = true;
        nextWhy = "端口需为 1～65535 的整数";
      } else if (!isProxyCore(st.core) && !st.eula) {
        nextDisabled = true;
        nextWhy = "开服前需要同意 EULA";
      }
    } else if (st.stepId === "net" && netPanel) {
      const nWhy = netPanel.getWhy();
      if (nWhy) {
        nextDisabled = true;
        nextWhy = nWhy;
      }
    }

    ctx.shell?.setWizard({
      back: {
        label: "上一步",
        icon: true,
        disabled: st.submitting,
        onClick: () => {
          if (st.submitting) return;
          if (idx > 0) goStep(order[idx - 1]);
          else go("/");
        },
      },
      next: {
        label: isLast ? (st.submitting ? "正在创建…" : "创建服务器") : "下一步",
        icon: !isLast,
        disabled: nextDisabled,
        why: nextWhy,
        onClick: () => {
          if (st.submitting) return;
          if (st.stepId === "core") {
            if (st.verLoading || !st.mc) return;
            goStep(order[idx + 1]);
            return;
          }
          if (st.stepId === "cart") {
            if (modCart) st.cartSummary = modCart.getSummary();
            goStep(order[idx + 1]);
            return;
          }
          if (st.stepId === "config") {
            if (!validateConfigStep()) return;
            goStep(order[idx + 1]);
            return;
          }
          if (st.stepId === "net") {
            submitCreate();
          }
        },
      },
      steps: {
        total: order.length,
        current: idx,
        onSelect: targetIdx => {
          if (st.submitting || targetIdx === idx) return;
          if (targetIdx < idx) {
            goStep(order[targetIdx]);
          } else if (targetIdx === idx + 1) {
            // 点下一步小点走同一校验
            if (st.stepId === "config" && !validateConfigStep()) return;
            if (st.stepId === "core" && (st.verLoading || !st.mc)) return;
            goStep(order[targetIdx]);
          }
        },
      },
    });
  }

  function paintPathDisplay() {
    if (!pathTxtEl) return;
    renderPathDisplay(pathTxtEl, pathBtnEl, pathNoteEl, {
      base: st.root || serversDir,
      name: st.name || defaultServerName(),
      core: st.core,
      isLocal,
    });
  }

  function paintPortStatus() {
    if (!portInp || !portStEl || !portNoteEl) return;
    const n = validPortNum(st.port);
    if (!n) {
      portInp.classList.add("is-bad");
      portStEl.className = "s3-ist is-bad";
      portStEl.textContent = "1～65535";
      setTip(portStEl, "请输入 1～65535 的整数");
      portNoteEl.textContent = "";
      portNoteEl.className = "s3-fld-note";
      return;
    }
    if (st.portBusyMsg) {
      portInp.classList.add("is-bad");
      portStEl.className = "s3-ist is-bad";
      portStEl.innerHTML = icon("warn");
      portNoteEl.textContent = st.portBusyMsg;
      portNoteEl.className = "s3-fld-note is-bad";
      return;
    }
    portInp.classList.remove("is-bad");
    portStEl.className = "s3-ist";
    portStEl.innerHTML = icon("check");
    setTip(portStEl, "端口可用");
    portNoteEl.textContent = "";
    portNoteEl.className = "s3-fld-note";
  }

  async function checkPortLive(portNum) {
    const seq = ++portCheckSeq;
    try {
      const res = await ctx.api.get(`/api/ports/${portNum}?proto=tcp`);
      if (seq !== portCheckSeq || !portInp) return;
      if (res && res.tcp && res.tcp.free === false) {
        const owner = res.tcp.owners && res.tcp.owners[0];
        st.portBusyMsg = owner?.instance
          ? `端口 ${portNum} 已被「${owner.instance}」占用`
          : owner?.process
            ? `端口 ${portNum} 已被 ${owner.process} 占用`
            : `端口 ${portNum} 已被占用`;
      } else {
        st.portBusyMsg = "";
      }
      paintPortStatus();
    } catch (e) {
      if (isLeft(e)) return;
    }
  }

  function validateConfigStep() {
    const nameErr = validateServerName(st.name, servers.value);
    if (nameErr) {
      if (coverCard) {
        coverCard.setNameBad(true, nameErr);
        shake(coverCard.nameInput);
        coverCard.focusName();
      }
      return false;
    }
    if (!isProxyCore(st.core)) {
      if (!validPortNum(st.port)) {
        paintPortStatus();
        if (portInp) { shake(portInp); portInp.focus(); }
        return false;
      }
      if (!st.eula) {
        if (eulaRowEl) {
          eulaRowEl.classList.add("is-bad");
          shake(eulaRowEl);
        }
        return false;
      }
    }
    return true;
  }

  function clearDraftCart() {
    const seq = ++cartClearSeq;
    st.cartSummary = { count: 0, localCount: 0, total: 0, items: [], local: [] };
    const p = ctx.api.post("/api/modcart/clear", {})
      .catch(e => { if (!isLeft(e)) { /* 忽略清理偶发异常 */ } })
      .finally(() => {
        if (cartClearSeq === seq && cartClearPromise === p) cartClearPromise = null;
      });
    cartClearPromise = p;
    return p;
  }

  function renderCoreStep() {
    qEl.textContent = "选择核心以进行下一步";
    qEl.classList.remove("has-sub");
    qsubEl.hidden = true;

    corePicker = createCorePicker({
      api: stepCtx.api,
      core: st.core,
      mc: st.mc,
      onChange: info => {
        const prevFamily = st.lastAddonFamily;
        const nextFamily = info.core === "vanilla" ? "" : nounOfCore(info.core);
        st.core = info.core;
        st.mc = info.mc;
        st.verLoading = !!info.loading;
        if (!st.nameTouched) st.name = defaultServerName();
        if (!st.memTouched) st.xmxMb = defaultMemForCore();
        if (prevFamily && prevFamily !== nextFamily) {
          // 切换插件系与模组系，或切回原版时清理草稿待装清单
          clearDraftCart();
        }
        st.lastAddonFamily = nextFamily;
        syncNav();
      },
      onPickNext: info => {
        st.core = info.core;
        st.mc = info.mc;
        st.verLoading = !!info.loading;
        if (!st.nameTouched) st.name = defaultServerName();
        const order = stepOrder();
        if (!st.verLoading && st.mc && order.length > 1) goStep(order[1]);
      },
    });

    altLanLinks = [];
    const altEl = h("div", { class: "s3-alt" },
      ...ALT_LINKS.map(item => {
        const link = h("a", {
          class: "s3-alt-link",
          href: item.href,
        }, h("span", { html: icon(item.ic) }), h("span", { text: item.label }));
        if (item.lanTip) altLanLinks.push([link, localOnly(item.lanTip)]);
        return link;
      }),
    );
    syncAltHold();

    stageEl.replaceChildren(corePicker.el, altEl);
  }

  function syncAltHold() {
    for (const [link, why] of altLanLinks) setHold(link, canManage ? "" : why);
  }

  function renderCartStep() {
    const noun = nounOfCore(st.core);
    qEl.textContent = `选择预装${noun}`;
    qEl.classList.add("has-sub");
    qsubEl.textContent = "暂不预装可直接进入下一步";
    qsubEl.hidden = false;

    modCart = createModCart({
      mode: "draft",
      core: st.core,
      mc: st.mc,
      coreLabel: coreLabel(st.core),
      ctx: stepCtx,
      waitForClear: () => cartClearPromise,
      onChange: summary => {
        st.cartSummary = summary;
      },
    });
    const panel = h("div", { class: "s3-cart-panel" }, modCart.el);
    stageEl.replaceChildren(panel);
  }

  function renderConfigStep() {
    qEl.textContent = "配置服务器参数";
    qEl.classList.remove("has-sub");
    qsubEl.hidden = true;

    const proxy = isProxyCore(st.core);
    if (!st.name && !st.nameTouched) st.name = defaultServerName();
    if (!(st.xmxMb >= 512)) st.xmxMb = defaultMemForCore();
    if (!st.port) st.port = "25565";

    coverCard = createCoverCard({
      core: st.core,
      name: st.name,
      motd: st.motd,
      iconDataUrl: st.icon,
      editableIcon: true,
      showMotd: !proxy,
      validateName: val => validateServerName(val, servers.value),
      onName: val => {
        st.name = val;
        st.nameTouched = true;
        paintPathDisplay();
        syncNav();
      },
      onMotd: val => {
        st.motd = val;
      },
      onIcon: dataUrl => {
        st.icon = dataUrl;
      },
    });

    // 左栏：服务器配置
    memGrid = createMemGrid({
      value: st.xmxMb,
      ramMb: memInfo.ramMb,
      availMb: memInfo.availMb,
      capMb: memInfo.capMb,
      availUnknown: memInfo.availUnknown,
      loadFailed: memInfo.loadFailed,
      proxy,
      kind: proxy ? "proxy" : st.core,
      ctx: stepCtx,
      onChange: mb => {
        st.xmxMb = mb;
        st.memTouched = true;
      },
    });
    const memWrap = h("div", { class: "s3-g-mem" }, memGrid.el);

    pathTxtEl = h("span", { class: "s3-path-txt" });
    pathNoteEl = h("div", { class: "s3-fld-note" });
    pathBtnEl = h("button", {
      type: "button",
      class: "s3-pathf" + (rootPickWhy(isLocal) ? " is-ro" : ""),
      "data-tip": rootPickWhy(isLocal) || "点击更改存放文件夹",
      onclick: async () => {
        const why = rootPickWhy(isLocal); // Linux 上点不了（放在数据目录里），别的设备打开时仅本机
        if (why) {
          showTip(pathBtnEl, why);
          return;
        }
        try {
          const res = await stepCtx.api.post("/api/pickdir", { title: "选择服务器存放文件夹" });
          if (res && res.path) {
            st.root = res.path;
            paintPathDisplay();
          }
        } catch (e) {
          if (!isLeft(e)) toastErr("选择文件夹失败", e);
        }
      },
    }, h("span", { html: icon("folder") }), pathTxtEl);
    const pathFld = h("div", { class: "s3-fld s3-g-path" },
      h("span", { class: "s3-fld-lb", text: "存储路径" }),
      pathBtnEl,
      pathNoteEl,
    );

    let portFld = null;
    if (!proxy) {
      portInp = h("input", {
        type: "text",
        id: "nw-port",
        class: "s3-inp",
        inputmode: "numeric",
        value: st.port,
        "aria-label": "端口配置",
        oninput: () => {
          st.port = portInp.value.trim();
          st.portTouched = true;
          st.portBusyMsg = "";
          paintPortStatus();
          syncNav();
        },
        onblur: () => {
          const n = validPortNum(st.port);
          if (n) checkPortLive(n);
        },
      });
      portStEl = h("span", { class: "s3-ist" });
      portNoteEl = h("div", { class: "s3-fld-note" });
      portFld = h("div", { class: "s3-fld s3-g-port" },
        h("label", { class: "s3-fld-lb", for: "nw-port", text: "端口配置" }),
        h("div", { class: "s3-iwrap" }, portInp, portStEl),
        portNoteEl,
      );
      paintPortStatus();
    }

    const leftCol = h("div", { class: "s3-col" },
      h("h3", { class: "s3-col-h", text: "服务器配置" }),
      h("div", { class: "s3-lgrid" + (proxy ? " is-proxy" : "") }, memWrap, pathFld, portFld),
    );

    // 右栏：游戏规则
    let rightCol;
    if (proxy) {
      const pnote = h("div", { class: "s3-pnote", text: "代理端仅负责转发，无游戏规则" });
      setTip(pnote, "代理端不运行游戏存档，无难度、游戏模式等规则，也无需同意 Minecraft EULA；监听端口与转发规则将在首次启动生成配置文件后设置");
      rightCol = h("div", { class: "s3-col" },
        h("h3", { class: "s3-col-h", text: "游戏规则" }),
        pnote,
      );
    } else {
      const diffSeg = createSeg({
        options: [
          ["peaceful", "和平"],
          ["easy", "简单"],
          ["normal", "普通"],
          ["hard", "困难"],
        ],
        value: st.difficulty,
        label: "难度",
        onChange: v => { st.difficulty = v; },
      });
      const modeSeg = createSeg({
        options: [
          ["survival", "生存"],
          ["creative", "创造"],
          ["adventure", "冒险"],
          ["spectator", "旁观"],
        ],
        value: st.gamemode,
        label: "默认游戏模式",
        onChange: v => { st.gamemode = v; },
      });
      const flyTip = ["neoforge", "fabric", "forge", "mohist", "banner"].includes(st.core)
        ? "开启后可避免骑乘、模组位移等情况被服务端误判为飞行而断开连接"
        : "开启后可避免被误判为飞行而断开连接";
      const flySeg = createSeg({
        options: [["1", "开"], ["0", "关"]],
        value: st.allowFlight,
        label: "允许飞行",
        onChange: v => { st.allowFlight = v; },
      });
      rightCol = h("div", { class: "s3-col" },
        h("h3", { class: "s3-col-h", text: "游戏规则" }),
        h("div", { class: "s3-fld" }, h("span", { class: "s3-fld-lb", text: "难度" }), diffSeg.el),
        h("div", { class: "s3-fld" }, h("span", { class: "s3-fld-lb", text: "默认游戏模式" }), modeSeg.el),
        h("div", { class: "s3-fld s3-g-fly", "data-tip": flyTip }, h("span", { class: "s3-fld-lb", text: "允许飞行" }), flySeg.el),
      );
    }

    // 底部 EULA（代理端隐藏）
    let eulaNode = null;
    if (!proxy) {
      const eulaSw = createSwitch({
        ariaLabel: "同意 Minecraft 最终用户许可协议（EULA）",
        checked: st.eula,
        onChange: on => {
          st.eula = on;
          if (eulaRowEl && on) eulaRowEl.classList.remove("is-bad");
          syncNav();
        },
      });
      eulaMsgEl = h("span", { class: "s3-eula-msg", text: "开服前需要同意 EULA" });
      eulaRowEl = h("div", { class: "s3-eula", id: "nw-eula" },
        eulaSw.el,
        h("span", null,
          "我已阅读并同意 ",
          h("a", {
            class: "k-link",
            href: EULA_URL,
            text: "Minecraft 最终用户许可协议（EULA）",
            onclick: e => { e.preventDefault(); openURL(EULA_URL); },
          }),
        ),
        eulaMsgEl,
      );
      eulaNode = eulaRowEl;
    }

    const panel = h("div", { class: "s3-setp" }, coverCard.el, leftCol, rightCol, eulaNode);
    stageEl.replaceChildren(panel);
    paintPathDisplay();
  }

  function renderNetStep() {
    qEl.textContent = "配置联机与访问";
    qEl.classList.remove("has-sub");
    qsubEl.hidden = true;

    const proxy = isProxyCore(st.core);
    netPanel = createNetPanel({
      mode: "pick",
      via: st.via,
      port: validPortNum(st.port) || 25565,
      proxy,
      lanBroadcast: st.lanBroadcast,
      lanIps: appInfo.value?.lanIps || [],
      vlans: appInfo.value?.vlans || [],
      frps: globalFrps,
      frpsOn: st.frpsOn,
      remotePort: st.remotePort,
      local: canManage,
      ctx: stepCtx,
      onChange: val => {
        st.via = val.via;
        st.lanBroadcast = val.lanBroadcast;
        st.frpsOn = val.frpsOn;
        st.remotePort = val.remotePort;
        st.tunnel = val.tunnel;
        syncNav();
      },
    });

    whoBar = createWhoBar({
      proxy,
      onlineMode: st.onlineMode,
      whiteList: st.whiteList,
      players: st.whitelistPlayers,
      onChange: val => {
        st.onlineMode = val.onlineMode;
        st.whiteList = val.whiteList;
        st.whitelistPlayers = val.whitelistPlayers;
      },
    });

    const panel = h("div", { class: "s3-link" },
      h("div", { class: "s3-link-main" }, netPanel.el),
      whoBar.el,
    );
    stageEl.replaceChildren(panel);
  }

  function renderStep() {
    endStepCtx();
    stepCtx = ctx.child(stageEl);
    if (st.stepId === "core") renderCoreStep();
    else if (st.stepId === "cart") renderCartStep();
    else if (st.stepId === "config") renderConfigStep();
    else renderNetStep();
    paintCloudLink();
    syncNav();
  }

  function goStep(nextId) {
    if (nextId === st.stepId) return;
    st.stepId = nextId;
    renderStep();
  }

  async function submitCreate() {
    if (st.submitting) return;
    if (netPanel) {
      const nv = netPanel.validate();
      if (!nv.ok) return;
      const val = netPanel.getValue();
      st.via = val.via;
      st.lanBroadcast = val.lanBroadcast;
      st.frpsOn = val.frpsOn;
      st.remotePort = val.remotePort;
      st.tunnel = val.tunnel;
    }
    if (whoBar) {
      const wv = whoBar.validate();
      if (!wv.ok) return;
      const val = whoBar.getValue();
      st.onlineMode = val.onlineMode;
      st.whiteList = val.whiteList;
      st.whitelistPlayers = val.whitelistPlayers;
    }

    st.submitting = true;
    syncNav();
    try {
      const proxy = isProxyCore(st.core);
      const build = await fetchLatestBuild(ctx.api, st.core, st.mc);
      const name = st.name.trim() || defaultServerName();
      const body = {
        name,
        core: st.core,
        mc: st.mc,
        ...(build ? { build } : {}),
        xmxMb: st.xmxMb || defaultMemForCore(),
        ...(proxy ? {} : { motd: st.motd }),
        lanBroadcast: st.lanBroadcast,
        ...(st.root ? { root: st.root } : {}),
        ...(st.icon ? { icon: st.icon } : {}),
        ...(st.tunnel ? { tunnel: st.tunnel } : {}),
      };
      if (!proxy) {
        body.port = validPortNum(st.port) || 25565;
        body.difficulty = st.difficulty;
        body.gamemode = st.gamemode;
        body.allowFlight = st.allowFlight === "1";
        body.onlineMode = st.onlineMode;
        body.whitelist = st.whiteList;
        if (st.whiteList && st.whitelistPlayers.length) {
          body.whitelistPlayers = st.whitelistPlayers.slice();
        }
        body.eula = true;
      }

      const res = await ctx.api.post("/api/instances", body);
      const taskId = res && res.taskId;
      if (!taskId) throw new Error("未返回建服任务编号");

      // B3-20：草稿待装清单非空时标记目标服务器并交给任务页自动衔接安装
      if (st.core !== "vanilla") {
        if (cartClearPromise) await cartClearPromise;
        let cartTotal = st.cartSummary.total || 0;
        let cartItems = st.cartSummary.items || [];
        let cartLocal = st.cartSummary.local || [];
        try {
          const qs = new URLSearchParams({ core: st.core, mc: st.mc }).toString();
          const curCart = await ctx.api.get(`/api/modcart?${qs}`);
          if (curCart) {
            cartTotal = curCart.total || 0;
            cartItems = Array.isArray(curCart.items) ? curCart.items : [];
            cartLocal = Array.isArray(curCart.local) ? curCart.local : [];
            st.cartSummary = {
              count: curCart.count || cartItems.length,
              localCount: cartLocal.length,
              total: cartTotal,
              items: cartItems.slice(),
              local: cartLocal.slice(),
            };
          }
        } catch (e) {
          if (isLeft(e)) return;
        }
        if (cartTotal > 0) {
          try {
            await ctx.api.post("/api/modcart/draft/target", { inst: name });
          } catch (e) {
            if (isLeft(e)) return;
          }
          saveModCartHandoff(taskId, {
            inst: name,
            expect: cartItems.map(x => x.projectId).filter(Boolean),
            expectLocal: cartLocal.map(x => x.sha1).filter(Boolean),
          });
        }
      }

      saveFormDraft(taskId, {
        route: "/new",
        flow: "",
        state: { ...st, submitting: false },
      });
      saveTaskMeta(taskId, { name, core: st.core, mc: st.mc, icon: st.icon, from: "new" });
      go(`/task/${encodeURIComponent(taskId)}`);
    } catch (e) {
      if (isLeft(e)) return;
      st.submitting = false;
      // 409 portBusy：跳回「配置服务器参数」并就地标红端口框
      if (e.status === 409 && e.fields && e.fields.portBusy) {
        st.portBusyMsg = e.raw || `端口 ${st.port} 已被占用`;
        st.stepId = "config";
        renderStep();
        if (portInp) {
          shake(portInp);
          portInp.focus({ preventScroll: true });
        }
        return;
      }
      toastErr("创建服务器失败", e);
      syncNav();
    }
  }

  renderStep();

  return {
    update(_params, { again } = {}) {
      if (again) {
        st.stepId = "core";
        renderStep();
      }
    },
    unmount() {
      endStepCtx();
    },
  };
}
