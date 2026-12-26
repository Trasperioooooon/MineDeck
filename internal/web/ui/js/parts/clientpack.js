// 整合包导入和转换之间只交接会话编号，文件和候选目录由后端持有。
import { h } from "../core/dom.js";
import { isLeft } from "../core/api.js";
import { go } from "../core/router.js";
import { busyWhile } from "../kit/busy.js";
import { createSelect, openMenu } from "../kit/menu.js";
import { createField } from "../kit/field.js";
import { formDialog } from "../kit/form-dialog.js";
import { toastErr } from "../kit/toast.js";
import { fetchVersions } from "./create/core-picker.js";

let handoff = null;

export function openConversion(start) {
  handoff = start;
  go("/toolbox/serverpack");
}

export function takeConversion() {
  const next = handoff;
  handoff = null;
  return next;
}

export async function pickClient(api, anchor, fromLauncher, accept) {
  if (anchor.disabled) return;
  anchor.disabled = true;
  try {
    const choose = async () => {
      const pick = await api.post("/api/pickdir", { title: "选择客户端游戏文件夹" });
      if (pick?.path && anchor.isConnected) await accept(pick.path);
    };
    if (!fromLauncher) return await choose();
    const data = await busyWhile(anchor, () => api.get("/api/world/launchers")); // 要扫一遍各启动器的文件夹
    if (!anchor.isConnected) return;
    const roots = (data?.roots || []).filter(r => r.exists);
    const items = roots.map(r => ({
      label: r.label || r.path, sub: r.path, tip: r.path,
      onSelect: () => accept(r.path),
    }));
    if (items.length) items.push({ sep: true });
    items.push({ label: "选择其他文件夹", onSelect: () => choose().catch(e => {
      if (!isLeft(e)) toastErr("选择文件夹失败", e);
    }) });
    openMenu(anchor, items, { align: "left", label: "选择启动器目录" });
  } catch (e) {
    if (!isLeft(e)) toastErr("读取游戏文件夹失败", e);
  } finally {
    anchor.disabled = false;
  }
}

const names = { fabric: "Fabric", forge: "Forge", neoforge: "NeoForge" };

// 多版本不预选。缺字段时沿用新建服务器的版本列表，已识别的值不可覆盖。
export function candidatePicker(api, view, submit, navigation) {
  const list = view.candidates || [];
  const box = h("div", { class: "tb-client-pick" });
  const details = h("div", { class: "tb-client-pick" });
  const msg = h("span", { class: "tb-wrow", role: "status" });
  let current;
  let serial = 0;
  const row = (label, select) => h("div", { class: "tb-fld" }, h("span", { class: "tb-lb", text: label }), select.el);
  const valid = () => current && current.core && current.mc && (current.loader || current.core === "fabric");
  async function paint(c, selection) {
    const id = ++serial;
    current = selection || { candidate: c.id, core: c.core, mc: c.mc, loader: c.loader };
    navigation(null);
    msg.textContent = "";
    details.replaceChildren();
    const sub = [c.launcher, c.mc, names[c.core] || c.core, c.loader, c.modCount + " 个模组"].filter(Boolean).join(" · ");
    details.append(h("div", { class: "tb-wrow", text: sub, "data-tip": (c.evidence || []).join("\n") }));
    if (c.conflict || (c.core && !names[c.core])) {
      msg.textContent = c.conflict || "暂不支持该加载器";
      return;
    }
    const add = (key, label, options) => {
      const sel = createSelect({ label, options, value: current[key], onChange: value => {
        const opts = { ...current, [key]: value };
        if (key === "core" && !c.mc) opts.mc = "";
        if (key !== "loader" && !c.loader) opts.loader = "";
        paint(c, opts);
      } });
      details.append(row(label, sel));
    };
    try {
      if (!c.core) add("core", "加载器", Object.entries(names));
      if (!current.core) return;
      if (!c.mc) {
        msg.textContent = "正在读取游戏版本…";
        const versions = await fetchVersions(api, current.core, { snapshots: false });
        if (id !== serial) return;
        msg.textContent = versions.length ? "" : "未找到可选的游戏版本";
        add("mc", "游戏版本", versions.map(v => [v.id, v.id]));
      }
      if (!current.mc) return;
      if (!c.loader && current.core !== "fabric") {
        msg.textContent = "正在读取加载器版本…";
        const builds = await api.get("/api/builds?" + new URLSearchParams({ core: current.core, mc: current.mc }));
        if (id !== serial) return;
        msg.textContent = builds?.length ? "" : "未找到可选的加载器版本";
        add("loader", "加载器版本", (builds || []).map(b => [b.id, b.label || b.id]));
      }
      if (!c.loader && current.core === "fabric") msg.textContent = "使用推荐的 Fabric 加载器版本";
      navigation(valid() ? run : null);
    } catch (e) {
      if (!isLeft(e) && id === serial) msg.textContent = e.hint || "无法读取版本列表，请重新选择";
    }
  }
  navigation(null);
  async function run() {
    if (!valid()) return;
    navigation(null);
    try { await submit(current); }
    catch (e) { if (!isLeft(e)) toastErr("选择版本失败", e); }
    finally { navigation(valid() ? run : null); }
  }
  const nameCounts = new Map();
  for (const c of list) nameCounts.set(c.name, (nameCounts.get(c.name) || 0) + 1);
  const picker = createSelect({
    label: "客户端版本", placeholder: "请选择要开服的版本",
    value: list.length === 1 ? list[0].id : "",
    options: list.map(c => ({
      value: c.id,
      label: nameCounts.get(c.name) > 1 ? c.name + (c.isolated ? "（版本文件夹）" : "（.minecraft 文件夹）") : c.name,
      sub: [c.mc, names[c.core], c.loader, c.modCount + " 个模组"].filter(Boolean).join(" · "),
    })),
    onChange: value => paint(list.find(c => c.id === value)),
  });
  box.append(row("客户端版本", picker), details, msg);
  if (list.length === 1) paint(list[0]);
  return box;
}

// 本机文件可直接读取，避免浏览器先上传完整客户端。
export async function openLocalArchive(api, accept) {
  const field = createField({
    label: "整合包路径", placeholder: "本机 ZIP 或 MRPACK 文件的完整路径",
    validate: value => value.trim() ? "" : "请填写文件路径",
  });
  const start = await formDialog({
    title: "读取本机整合包", content: field.el, fields: [field], focusEl: field.input, okText: "分析整合包",
    onSubmit: () => api.post("/api/toolbox/serverpack/analyze", {
      source: "file", path: field.value.trim().replace(/^"|"$/g, ""),
    }),
  });
  if (start?.session) await accept(start);
}
