// 全局设置 -> 下载与网络（MASTER 第 4.2、6、12 节；B5-08、B5-09、B5-23）。
// 三组下载线路即时分段（服务端核心与 Java / 模组与插件 / 软件更新）、CurseForge API Key、信任的下载站点、下载缓存。

import { isLeft } from "../../core/api.js";
import { appInfo } from "../../core/data.js";
import { h } from "../../core/dom.js";
import { env, localOnly } from "../../core/env.js";
import * as host from "../../core/host.js";
import { confirm } from "../../kit/confirm.js";
import { setHold, setIdle } from "../../kit/hold.js";
import { attachVScroll } from "../../kit/scroll.js";
import { createSeg } from "../../kit/seg.js";
import { removeRow } from "../../kit/swap.js";
import { setTip } from "../../kit/tip.js";
import { toastErr } from "../../kit/toast.js";
import { icon } from "../../lib/icons.js";

// 「自动」悬停末尾那句（B5-39，草图 settings-download.js 的 PROBE_NOTE）
const PROBE_NOTE = "测速与下载一样直接连接各下载站，结果仅保存在本机内存中，MineDeck 不收集、不上传任何结果。";

const LINES = [
  {
    key: "source",
    name: "服务端核心与 Java",
    tip: "下载服务端核心与 Java 时使用的线路。\nMojang 原版、Forge、NeoForge、Fabric 经 BMCLAPI 等国内镜像下载，Java 经国内高校镜像站下载；Paper、Purpur、Leaves、Mohist 无国内镜像，始终从官方下载。",
    opts: [
      { value: "auto", label: "自动（推荐）", tip: "下载服务端核心前测试国内镜像（BMCLAPI）与官方源的速度，优先使用较快的线路；依赖库与版本列表优先使用 BMCLAPI，Java 优先使用国内高校镜像站。下载中速度持续过慢时自动切换至更快的线路。\n" + PROBE_NOTE },
      { value: "mirror", label: "仅国内镜像", tip: "仅使用 BMCLAPI 与国内高校镜像站（Paper、Purpur、Leaves、Mohist 无国内镜像，仍从官方下载）" },
      { value: "official", label: "仅官方源", tip: "仅使用 Mojang / Forge / Adoptium 等官方源（海外网络适用）" },
    ],
  },
  {
    key: "modSource",
    name: "模组与插件",
    tip: "下载模组与插件时使用的线路，国内镜像为 MCIM（社区维护的 Modrinth 镜像）。\n适用于「模组 / 插件」页的搜索与安装、整合包中的 Modrinth 文件、AI 伙伴模组，以及音乐共享所需的 Simple Voice Chat。",
    opts: [
      { value: "auto", label: "自动（推荐）", tip: "下载前测试国内镜像（MCIM）与 Modrinth 官方的速度，优先使用较快的线路，下载中速度持续过慢时自动切换。\n" + PROBE_NOTE },
      { value: "mirror", label: "仅国内镜像", tip: "仅使用 MCIM 镜像，新上架的文件可能尚未同步" },
      { value: "official", label: "仅官方源", tip: "仅使用 Modrinth 官方（海外网络适用）" },
    ],
  },
  {
    key: "updateSource",
    name: "软件更新",
    tip: "检查与下载 MineDeck 自身更新时使用的线路。\n无论选择哪条线路，均先向 GitHub 核对校验值，无法连接时才使用官网提供的校验值。",
    opts: [
      { value: "auto", label: "自动（推荐）", tip: "官网与 GitHub 均检查，取较新的版本；下载前测试官网下载站、GitHub 加速站与 GitHub 的速度，优先使用较快的线路，下载中速度持续过慢时自动切换。\n" + PROBE_NOTE },
      { value: "site", label: "仅官网", tip: "仅从官网检查与下载" },
      { value: "github", label: "仅 GitHub", tip: "仅从 GitHub 检查与下载（海外网络适用）" },
    ],
  },
];

// 密钥保存的说法（作者 12-16 定）：Linux 上用数据目录里的 secret.key 加密，不绑系统用户
const CF_TIP = () => "导入 CurseForge 格式整合包并下载其中的模组时使用，Modrinth 格式无需填写。\n"
  + (env.isLinux ? "密钥加密保存，换机器或 secret.key 丢失后需要重填。" : "密钥加密保存在本机，更换电脑或系统用户后需重新填写。");
const BROKEN_TIP = () => (env.isLinux ? "密钥无法解密，可能已换机器或 secret.key 丢失，请重新填写" : "密钥无法解密，可能已更换电脑或系统用户，请重新填写");
const TRUST_TIP = "导入整合包或在工具箱里转换服务端包时，来自 Modrinth、GitHub、GitLab 以外站点的文件需逐个确认；确认过的站点记录在此，之后不再询问。\n移除后，下次遇到该站点时将重新询问。";
const CACHE_TIP = "已下载的服务端核心、Java 与模组安装包按校验值保存在此，新建服务器时直接复用。\n清理不影响已建好的服务器，之后用到时重新下载。";
const KEY_NEED = "请先粘贴 API Key";
const RO_TRUST = () => localOnly("信任站点仅支持在本机修改");
const RO_CACHE = () => localOnly("清理下载缓存仅支持在本机操作");

const PARTS = [
  { key: "core", label: "核心" },
  { key: "java", label: "Java" },
  { key: "mods", label: "模组" },
];

function makeIcon(name, cls = "") {
  const w = h("span", { html: icon(name, cls) });
  return w.firstElementChild;
}

function fmtBytes(bytes) {
  const n = Math.max(0, Number(bytes) || 0);
  if (n === 0) return "0 B";
  if (n >= 1024 ** 3) return `${(n / 1024 ** 3).toFixed(1)} GB`;
  if (n >= 1024 ** 2) return `${Math.round(n / 1024 ** 2)} MB`;
  if (n >= 1024) return `${Math.round(n / 1024)} KB`;
  return `${Math.round(n)} B`;
}

function fmtTrustDate(raw) {
  const s = String(raw || "").trim();
  if (!s) return "";
  const m = s.match(/^\d{4}-(\d{2}-\d{2})/);
  if (m) return `${m[1]} 确认`;
  if (/^\d{2}-\d{2}$/.test(s)) return `${s} 确认`;
  return s;
}

export function mount(ctx) {
  const st = {
    local: true,
    canManage: true,
    cfSet: false,
    cfBroken: false,
    cfDraft: "",
    cfSaving: false,
    trust: [],
    cache: { core: 0, java: 0, mods: 0, total: 0 },
    cacheLoaded: false,
    cacheError: false,
    cleaning: false,
  };

  let tickTimer = 0;

  const withSpace = s => (/[A-Za-z0-9]$/.test(s) ? s + " " : s);

  // ---- 三组线路分段 ----
  const segs = new Map();
  const lineNodes = LINES.map(def => {
    const seg = createSeg({
      options: def.opts,
      value: "auto",
      label: def.name,
      onChange: (nextVal, prevVal) => {
        ctx.run(async () => {
          try {
            await ctx.api.put("/api/config", { [def.key]: nextVal });
            await appInfo.refresh().catch(() => {});
          } catch (e) {
            seg.setValue(prevVal, { animate: true, silent: true });
            toastErr(`切换${withSpace(def.name)}线路失败`, e);
          }
        });
      },
    });
    segs.set(def.key, seg);
    return h("div", { class: "sd-f", "data-line": def.key },
      h("div", { class: "sd-lb" }, h("span", { "data-tip": def.tip, text: def.name })),
      seg.el,
    );
  });

  // ---- CurseForge API Key ----
  const cfWarnEl = h("span", { class: "sd-warn", hidden: true, "data-tip": BROKEN_TIP() },
    makeIcon("warn"), "密钥无法解密",
  );
  const cfIn = h("input", {
    class: "sd-in",
    type: "password",
    autocomplete: "off",
    spellcheck: false,
    placeholder: "粘贴 API Key",
    "aria-label": "CurseForge API Key",
  });
  const cfSaveBtn = h("button", {
    type: "button",
    class: "k-btn-ico",
    "data-sd": "save",
    "aria-label": "保存 API Key",
    html: icon("save"),
  });
  const cfClearBtn = h("button", {
    type: "button",
    class: "k-btn-ico",
    "data-sd": "clear",
    "aria-label": "清除 CurseForge API Key",
    "data-tip": "清除",
    hidden: true,
    html: icon("trash"),
  });
  const cfWrap = h("label", { class: "sd-iw" }, cfIn, cfSaveBtn, cfClearBtn);
  const cfLb = h("span", { "data-tip": CF_TIP(), text: "CurseForge API Key（选填）" }); // 按平台说：平台晚到时 paintCfKey 再写一遍
  const cfField = h("div", { class: "sd-f", "data-cf": "1" },
    h("div", { class: "sd-lb" },
      cfLb,
      h("button", {
        type: "button",
        class: "sd-lk",
        "data-sd": "apply",
        "aria-label": "免费申请 CurseForge API Key",
        "data-tip": "免费申请（console.curseforge.com）",
        html: icon("share"),
        onclick: () => host.openURL("https://console.curseforge.com/"),
      }),
      h("span", { class: "sd-sp" }),
      cfWarnEl,
    ),
    cfWrap,
  );

  function paintCfKey() {
    setTip(cfLb, CF_TIP());
    setTip(cfWarnEl, BROKEN_TIP());
    cfIn.placeholder = st.cfSet ? "已设置（留空不修改）" : "粘贴 API Key";
    if (cfIn.value !== st.cfDraft) cfIn.value = st.cfDraft;
    cfWarnEl.hidden = !st.cfBroken;
    cfWrap.classList.toggle("is-warn", st.cfBroken);
    cfClearBtn.hidden = !(st.cfSet || st.cfBroken);

    if (st.cfSaving) {
      setHold(cfSaveBtn, "");
      setIdle(cfSaveBtn, true, "正在保存…");
      cfSaveBtn.innerHTML = icon("spinner", "k-spin");
    } else if (!st.cfDraft.trim()) {
      setIdle(cfSaveBtn, false);
      setHold(cfSaveBtn, KEY_NEED, { target: cfWrap });
      if (!tickTimer) cfSaveBtn.innerHTML = icon("save");
    } else {
      setHold(cfSaveBtn, "");
      setIdle(cfSaveBtn, false);
      setTip(cfSaveBtn, "保存");
      if (!tickTimer) cfSaveBtn.innerHTML = icon("save");
    }
  }

  function flashCfSaved() {
    clearTimeout(tickTimer);
    cfSaveBtn.classList.add("is-copied");
    cfSaveBtn.innerHTML = icon("check");
    tickTimer = setTimeout(() => {
      tickTimer = 0;
      cfSaveBtn.classList.remove("is-copied");
      paintCfKey();
    }, 1200);
  }

  function saveCfKey() {
    const val = st.cfDraft.trim();
    if (!val || st.cfSaving) return;
    ctx.run(async () => {
      st.cfSaving = true;
      paintCfKey();
      try {
        await ctx.api.put("/api/config", { cfApiKey: val });
        st.cfSaving = false;
        st.cfSet = true;
        st.cfBroken = false;
        st.cfDraft = "";
        paintCfKey();
        flashCfSaved();
        await appInfo.refresh().catch(() => {});
      } catch (e) {
        st.cfSaving = false;
        paintCfKey();
        toastErr("保存 CurseForge API Key 失败", e);
      }
    });
  }

  cfIn.addEventListener("input", () => {
    st.cfDraft = cfIn.value;
    paintCfKey();
  });
  cfIn.addEventListener("keydown", e => {
    if (e.key === "Enter" && !e.isComposing) {
      e.preventDefault();
      if (st.cfDraft.trim()) saveCfKey();
      else cfSaveBtn.click();
    }
  });
  cfSaveBtn.addEventListener("click", e => {
    e.preventDefault();
    saveCfKey();
  });
  cfClearBtn.addEventListener("click", e => {
    e.preventDefault();
    if (st.cfSaving) return;
    ctx.run(async () => {
      const choice = await ctx.wait(confirm({
        title: "清除 CurseForge API Key？",
        body: "清除后，导入 CurseForge 格式的整合包时将无法自动下载模组，需要时可重新填写。",
        okText: "清除",
        danger: true,
        icon: "trash",
      }));
      if (choice !== "ok") return;
      try {
        await ctx.api.put("/api/config", { cfApiKey: "" });
        st.cfSet = false;
        st.cfBroken = false;
        st.cfDraft = "";
        paintCfKey();
        await appInfo.refresh().catch(() => {});
      } catch (e2) {
        toastErr("清除 CurseForge API Key 失败", e2);
      }
    });
  });

  // ---- 信任的下载站点（B5-08） ----
  const trustCountEl = h("span", { class: "sd-n", hidden: true });
  const trustListEl = h("div", { class: "sd-tlist", role: "list", "aria-label": "信任的下载站点" });
  const trustBox = h("div", { class: "sd-tw" }, trustListEl);
  const trustField = h("div", { class: "sd-f sd-tf", "data-trust": "1" },
    h("div", { class: "sd-lb" },
      h("span", { "data-tip": TRUST_TIP, text: "信任的下载站点" }),
      trustCountEl,
    ),
    trustBox,
  );
  const trustScroll = attachVScroll({ wrap: trustBox, list: trustListEl });

  function paintTrust() {
    const list = st.trust || [];
    trustCountEl.textContent = String(list.length);
    trustCountEl.hidden = list.length === 0;
    if (!list.length) {
      trustListEl.replaceChildren(h("div", { class: "sd-te", text: "暂无信任的站点" }));
      trustScroll.paint();
      return;
    }
    const rows = list.map(item => {
      const hostName = String(item.host || "");
      const scope = String(item.scope || "");
      const rmBtn = h("button", {
        type: "button",
        class: "k-btn-ico",
        "data-sd": "untrust",
        "aria-label": `移除 ${hostName}`,
        "data-tip": st.canManage ? "移除，下次遇到时重新询问" : RO_TRUST(),
        html: icon("x"),
      });
      const row = h("div", { class: "sd-tr", role: "listitem", "data-host": hostName },
        h("b", { class: "sd-th", "data-tip": hostName, text: hostName }),
        h("span", { class: "sd-td", text: fmtTrustDate(item.at) }),
        rmBtn,
      );
      if (!st.canManage) {
        setHold(rmBtn, RO_TRUST());
      } else {
        rmBtn.addEventListener("click", () => {
          ctx.run(async () => {
            try {
              const q = new URLSearchParams({ host: hostName });
              if (scope) q.set("scope", scope);
              const res = await ctx.api.del(`/api/trusted-hosts?${q}`);
              if (row.isConnected) await removeRow(row);
              if (res && Array.isArray(res.trustedHosts)) {
                st.trust = res.trustedHosts;
              } else {
                st.trust = st.trust.filter(x => !(x.host === hostName && (!scope || x.scope === scope)));
              }
              paintTrust();
              await appInfo.refresh().catch(() => {});
            } catch (e) {
              toastErr("移除信任站点失败", e);
            }
          });
        });
      }
      return row;
    });
    trustListEl.replaceChildren(...rows);
    trustScroll.paint();
  }

  // ---- 下载缓存（B5-09） ----
  const cacheTotalEl = h("b", { class: "sd-ct", text: "…" });
  const cachePartsEl = h("span", { class: "sd-cp" });
  const cacheCleanBtn = h("button", {
    type: "button",
    class: "k-btn k-btn-sm",
    "data-sd": "clean",
    text: "清理",
  });
  const cacheField = h("div", { class: "sd-f", "data-cache": "1" },
    h("div", { class: "sd-lb" }, h("span", { "data-tip": CACHE_TIP, text: "下载缓存" })),
    h("div", { class: "sd-cb" }, cacheTotalEl, cachePartsEl, cacheCleanBtn),
  );

  function paintCache() {
    const c = st.cache;
    const total = Number(c.total) || ((Number(c.core) || 0) + (Number(c.java) || 0) + (Number(c.mods) || 0));
    cacheTotalEl.textContent = st.cacheError ? "读取失败" : (st.cacheLoaded ? fmtBytes(total) : "…");
    const parts = st.cleaning || !st.cacheLoaded || st.cacheError
      ? ""
      : PARTS.filter(p => (Number(c[p.key]) || 0) > 0).map(p => `${p.label} ${fmtBytes(c[p.key])}`).join(" · ");
    cachePartsEl.textContent = parts;
    cacheCleanBtn.replaceChildren(
      ...(st.cleaning ? [makeIcon("spinner", "k-spin")] : []),
      st.cleaning ? "清理中…" : "清理",
    );
    if (!st.canManage) {
      setIdle(cacheCleanBtn, false);
      setHold(cacheCleanBtn, RO_CACHE());
    } else if (st.cleaning) {
      setHold(cacheCleanBtn, "");
      setIdle(cacheCleanBtn, true, "正在清理…");
    } else if (st.cacheError) {
      setHold(cacheCleanBtn, "");
      setIdle(cacheCleanBtn, true, "无法读取下载缓存");
    } else if (!st.cacheLoaded || total <= 0) {
      setHold(cacheCleanBtn, "");
      setIdle(cacheCleanBtn, true, st.cacheLoaded ? "缓存已清空" : "");
    } else {
      setHold(cacheCleanBtn, "");
      setIdle(cacheCleanBtn, false);
    }
  }

  cacheCleanBtn.addEventListener("click", () => {
    const total = Number(st.cache.total) || 0;
    if (!st.canManage || st.cleaning || st.cacheError || total <= 0) return;
    ctx.run(async () => {
      const choice = await ctx.wait(confirm({
        title: "清理下载缓存？",
        body: h("span", null, `将删除全部下载缓存，共 ${fmtBytes(total)}。`, h("br"), "已建好的服务器不受影响，之后用到时重新下载。"),
        okText: "清理",
        danger: true,
        icon: "trash",
      }));
      if (choice !== "ok") return;
      st.cleaning = true;
      paintCache();
      try {
        const res = await ctx.api.post("/api/cache/clean", {});
        st.cleaning = false;
        st.cache = res && typeof res === "object" ? res : { core: 0, java: 0, mods: 0, total: 0 };
        st.cacheLoaded = true;
        st.cacheError = false;
        paintCache();
      } catch (e) {
        st.cleaning = false;
        paintCache();
        toastErr("清理下载缓存失败", e);
      }
    });
  });

  // ---- 装配网格 ----
  const grid = h("div", { class: "sd-grid" },
    lineNodes[0],
    lineNodes[1],
    lineNodes[2],
    cfField,
    h("i", { class: "sd-hr" }),
    trustField,
    cacheField,
  );
  const root = h("div", { class: "sd" },
    h("section", { class: "sd-col", "aria-label": "下载与网络" }, grid),
  );
  ctx.el.replaceChildren(root);

  // ---- 数据同步 ----
  const syncInfo = info => {
    if (!info || typeof info !== "object") return;
    st.local = info.local !== false;
    st.canManage = Boolean(info.canManage ?? st.local);
    const cfg = info.config || {};
    segs.get("source").setValue(cfg.source || "auto", { animate: false, silent: true });
    segs.get("modSource").setValue(cfg.modSource || "auto", { animate: false, silent: true });
    segs.get("updateSource").setValue(cfg.updateSource || "auto", { animate: false, silent: true });
    st.cfSet = !!info.cfKeySet;
    st.cfBroken = !!info.cfKeyBroken;
    st.trust = Array.isArray(cfg.trustedHosts) ? cfg.trustedHosts : [];
    paintCfKey();
    paintTrust();
    paintCache();
  };

  ctx.sub(appInfo, syncInfo);
  paintCfKey();
  paintTrust();
  paintCache();

  ctx.run(async () => {
    await Promise.allSettled([
      appInfo.load().then(syncInfo),
      ctx.api.get("/api/cache").then(c => {
        if (c && typeof c === "object") st.cache = c;
        st.cacheLoaded = true;
        st.cacheError = false;
        paintCache();
      }, e => {
        if (!isLeft(e)) {
          st.cacheLoaded = true;
          st.cacheError = true;
          paintCache();
          toastErr("读取下载缓存占用失败", e);
        }
      }),
    ]);
  });

  return {
    unmount() {
      clearTimeout(tickTimer);
      for (const seg of segs.values()) seg.destroy();
      trustScroll.destroy();
    },
  };
}
