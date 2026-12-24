// 服务器详情页 →「文件」（2026-12-16）。方案在 docs/计划/2026-12-16-文件管理.md，接口在 docs/设计与参考/API.md「服务器文件」一节，
// 样子照草图 design-system/redesign/detail-files.js。
// 一栏：最上面一行是路径（点哪一段回到哪一层）和右边的筛选框、图标按钮；中间是列表（一行：勾选、图标、名字、大小、修改时间、「···」）；
// 最底下一行淡字（这一层几项、文件合计多大；任务占着时换成原因；上传、压缩、解压、复制时换成进度）。
//   · 点名字打开：文件夹进去，文本文件在同一栏里换成共用的编辑区（text-editor.js，同「代理配置」），保存条换掉底下那一行；别的文件名字不是链接。
//   · 点行的空白处或勾选框是选中；选了东西以后右边的按钮换成「已选 N 项」和批量的下载、复制到、移动到、压缩、删除、取消选择。
//   · 右键和「···」是同一张菜单；新建、改名在行里改（回车确定、Esc 放弃，名字不能用就描红、晃一下、后面一句原因）。
//   · 上传：按钮选文件或文件夹，或者从资源管理器拖进栏里；先核对、弹单子，再传。删除进「最近删除」，右上角能恢复、彻底删除。
// 灰着的一律照 MASTER 第 6 节「条件没满足的键」：看着灰、还能点、点了弹原因；原因取接口给的 lock、read、into、write。
// 列表按名字对账：刷新、任务做完、上传完、服务器开关变了，都只增删改变了的那几行，不整块重画。

import { isLeft, streamURL } from "../../core/api.js";
import { appInfo } from "../../core/data.js";
import { h, zoomK } from "../../core/dom.js";
import { env } from "../../core/env.js";
import { curve, ms, reduced } from "../../core/motion.js";
import * as router from "../../core/router.js";
import { confirm, openModal } from "../../kit/confirm.js";
import { setHold } from "../../kit/hold.js";
import { closeMenu, openMenu } from "../../kit/menu.js";
import { attachVScroll } from "../../kit/scroll.js";
import { createSeg } from "../../kit/seg.js";
import { shake } from "../../kit/shake.js";
import { emptyState, errorState, skeletonRows } from "../../kit/states.js";
import { removeRow, swapBatch, swapItems } from "../../kit/swap.js";
import { setTip, showTip } from "../../kit/tip.js";
import { toastErr } from "../../kit/toast.js";
import { icon } from "../../lib/icons.js";
import { saveAsErr } from "../../parts/inst-util.js";
import { createTextEditor } from "./text-editor.js";

// 编辑区的样子（.px-*）在设置页那份样式表里，和「代理配置」共用
export const styles = ["pages/inst-settings.css", "pages/inst-files.css"];

const EDIT_MAX = 2 * 1048576; // 编辑区里的文字上限（方案第八节第 7 条）
const PAGE = 200; // 一次画多少行：一层很多时往下滚自动接着画
const TEXT_RE = /\.(ya?ml|toml|json5?|jsonc|properties|txt|cfg|conf|ini|snbt|log|md|sh|bat|mcmeta|xml)$/i; // 只用来分「超过 2 MB」和「不是文本」两句悬停
const RESERVED = /^(con|prn|aux|nul|conin\$|conout\$|com[0-9\u00b9\u00b2\u00b3]|lpt[0-9\u00b9\u00b2\u00b3])( *\..*)?$/i;
// 名字不能用的原因：行里那一格放短的，悬停看全（同草图）
const ERR_TIP = {
  "不能以点或空格结尾": "Windows 会自动去掉名称结尾的点和空格，保存下来就不是这个名称了",
  "不能使用 Windows 设备名": "Windows 不允许 CON、PRN、AUX、NUL、COM1～COM9、LPT1～LPT9 这些名称，带扩展名的（如 CON.txt）也不行",
  "已存在仅大小写不同的同名项": "Windows 不区分大小写，只差大小写的两个名称是同一个文件",
};
// 同名的怎么办：按最上面一层算（同后端）。覆盖时同名的文件夹合并、里面同名的文件旧的那份移入「最近删除」；跳过是整项不放；保留两份是最上面一层加编号
const MODES = [["overwrite", "覆盖", "旧的一份移入「最近删除」；同名的文件夹合并"], ["skip", "跳过", "同名的整项不放"], ["rename", "保留两份", "新的一份名称后面加「 (2)」"]];
const RESTORE_TIP = "恢复至原位置；原位置已有同名项时，加编号放回（代理端的转发密钥与主配置除外，需先处理原位置的那一份）";
const LAN_OFF = "开服电脑未允许局域网设备浏览文件";
const LAN_RO = "开服电脑未允许局域网设备修改文件";

const enc = s => encodeURIComponent(s);
const ico = (name, cls = "") => h("span", { html: icon(name, cls) }).firstElementChild;
function fmtSize(b) {
  const n = Math.max(0, Number(b) || 0);
  if (n < 1024) return `${n} B`;
  if (n < 1048576) return `${(n / 1024).toFixed(1)} KB`;
  if (n < 1073741824) return `${(n / 1048576).toFixed(1)} MB`;
  return `${(n / 1073741824).toFixed(2)} GB`;
}
const fmtLimit = b => (b > 0 && b % 1073741824 === 0 ? `${b / 1073741824} GB` : fmtSize(b));
function fmtTime(iso) {
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return "";
  const p = n => String(n).padStart(2, "0");
  const md = `${p(d.getMonth() + 1)}-${p(d.getDate())}`;
  return d.getFullYear() === new Date().getFullYear() ? `${md} ${p(d.getHours())}:${p(d.getMinutes())}` : `${d.getFullYear()}-${md}`;
}
function nameBad(v, sibs, self) {
  if (!v) return "请输入名称";
  if (/[. ]$/.test(v)) return "不能以点或空格结尾";
  if (/[<>:"/\\|?*\x00-\x1f]/.test(v)) return '不能含 < > : " / \\ | ? *';
  if (RESERVED.test(v)) return "不能使用 Windows 设备名";
  const hit = sibs.find(y => y !== self && y.name.toLowerCase() === v.toLowerCase());
  if (hit) return hit.name === v ? "已存在同名项" : "已存在仅大小写不同的同名项";
  return "";
}
const iconOf = x => (x.dir ? "folder" : x.zip ? "archive" : /\.jar$/i.test(x.name) ? "package" : x.secret ? "key" : "doc");
// 局域网的转发密钥 read 里写着不能查看，但能打开「整份换」那一态
const canOpen = x => (x.dir ? !x.read && x.link !== "outside" : (!!x.text || !!x.secret) && (!x.read || !!x.secret) && x.link !== "outside");
function noOpenWhy(x) {
  if (x.read) return x.read;
  if (x.link === "outside") return "链接指向服务器文件夹以外，不能打开";
  if (!x.dir && TEXT_RE.test(x.name.replace(/\.(bak|old)$/i, "")) && x.size > EDIT_MAX) return "文件超过 2 MB，无法在此编辑，可下载";
  return "无法在此查看，可下载";
}
function triggerDownload(url) {
  const a = h("a", { href: url, download: "" });
  document.body.appendChild(a);
  a.click();
  a.remove();
}

export function mount(ctx, shell) {
  const instName = shell.name;
  const encName = enc(instName);
  const API = `/api/instances/${encName}/files`;
  let inst = shell.getInst();
  let local = shell.isLocal();
  let lanRead = false;
  let lanWrite = false;
  let alive = true;

  let path = []; // 现在在哪一层
  let view = "list"; // list | edit | trash
  let listing = null; // 这一层的接口结果 { path, entries, total, more, into, write, running }
  let listErr = null;
  let listSeq = 0;
  let sel = new Set();
  let sort = { k: "n", d: 1 };
  let q = "";
  let qTimer = 0;
  let edit = null; // 行里新建、改名：{ kind: mkdir | mkfile | rename, n?, dir?, err }
  let editRow = null;
  let prog = null; // 栏底下那一条进度：{ what, i, n, name, done, total, cancel?, canCancel }
  let doneText = ""; // 栏底下一闪的「已…」
  let doneTimer = 0;
  let trash = null; // { keep, batches }
  let trashSeq = 0; // 最近删除的清单请求：只认最后发出的那一次（见 openTrash）
  let textLockSeq = 0; // 编辑区重问能不能写：只认最后发出的那一次（见 refreshTextLock）
  let file = null; // 正在编辑的那一项（列表里的一项，加上 rel）
  let ed = null;
  let edCtx = null;
  let painted = 0; // 这一层画了几行（往下滚接着画）
  let listScroll = null;
  let actsMode = "";

  const lan = () => !local;
  const lanOff = () => lan() && !lanRead;
  const relOf = name => [...path, name].join("/");
  const entries = () => (listing && Array.isArray(listing.entries) ? listing.entries : []);
  const entryOf = name => entries().find(x => x.name === name) || null;
  const picked = () => entries().filter(x => sel.has(x.name));

  // ---- 拦的原因 ----
  // 整页的写被拦（局域网没开、只读，任务占着）
  function writeHold() {
    if (lanOff()) return LAN_OFF;
    if (lan() && !lanWrite) return LAN_RO;
    return (listing && listing.write) || "";
  }
  // 长的操作（上传、复制、压缩、解压）一次一样，栏底下只有一条进度
  const progHold = () => (prog ? `正在${prog.what}，完成后再试` : "");
  const intoHold = () => (listing && listing.into) || "";
  const firstOf = (list, key) => (list.map(x => x[key]).find(Boolean) || "");

  // ---- 骨架：最上面一行、中间一栏、最底下一行 ----
  const crumbEl = h("nav", { class: "fm-crumb", "aria-label": "路径" });
  const actsEl = h("div", { class: "fm-acts" });
  const topEl = h("div", { class: "fm-top" }, crumbEl, actsEl);
  const colEl = h("div", { class: "fm-col" });
  const footEl = h("div", { class: "fm-foot" });
  const root = h("div", { class: "fm" }, topEl, colEl, footEl);
  ctx.el.replaceChildren(root);

  // ---- 小动效（同草图：淡进来 0.22 秒、错开 22 毫秒；拿掉往右划；晃一下） ----
  function rise(el, i = 0, dy = 5) {
    if (!el || reduced() || typeof el.animate !== "function") return;
    el.animate([{ opacity: 0, transform: `translateY(${dy}px)` }, { opacity: 1, transform: "none" }],
      { duration: ms("--dur-in") || 220, delay: i * (ms("--stagger") || 22), easing: curve("--ease-out"), fill: "backwards" });
  }
  function sink(el) {
    if (!el || reduced() || typeof el.animate !== "function") return Promise.resolve();
    return el.animate([{ opacity: 1, transform: "none" }, { opacity: 0, transform: "translateY(-5px)" }],
      { duration: ms("--dur-out") || 90, easing: curve("--ease-in"), fill: "forwards" }).finished.then(() => {}, () => {});
  }
  function spin(btn) {
    const svg = btn && btn.querySelector(".ico");
    if (svg && !reduced() && typeof svg.animate === "function") {
      svg.animate([{ transform: "none" }, { transform: "rotate(360deg)" }], { duration: 600, easing: curve("--ease-slide") });
    }
  }
  function tick(btn) {
    if (!btn) return;
    const old = btn.innerHTML;
    btn.classList.add("is-copied");
    btn.innerHTML = icon("check");
    ctx.timer(() => { if (btn.isConnected) { btn.classList.remove("is-copied"); btn.innerHTML = old; } }, 1200);
  }

  // ---- 右上角的按钮（建一次，换模式时逐项换，平时只换灰不灰） ----
  function ib(ic, label, onClick, cls = "") {
    const b = h("button", { type: "button", class: "k-btn-ico fm-ib" + (cls ? " " + cls : ""), "aria-label": label, html: icon(ic) });
    b._tip = label;
    setTip(b, label);
    b.addEventListener("click", e => { if (b.getAttribute("aria-disabled") === "true") return; onClick(e, b); });
    return b;
  }
  function holdBtn(b, why) {
    setHold(b, why || "");
    if (!why) setTip(b, b._tip);
  }
  const qInput = h("input", { type: "text", placeholder: "筛选", "aria-label": "筛选本文件夹", spellcheck: "false", autocomplete: "off" });
  const qBox = h("label", { class: "fm-q" }, ico("search"), qInput);
  const A = {
    mkdir: ib("folderPlus", "新建文件夹", () => startEdit("mkdir")),
    mkfile: ib("filePlus", "新建文件", () => startEdit("mkfile")),
    upload: ib("upload", "上传…", (e, b) => openUpMenu(b)),
    refresh: ib("refresh", "刷新", (e, b) => { spin(b); ctx.run(() => reloadSwap(0)); }),
    trash: ib("trashBack", "最近删除", () => ctx.run(openTrash)),
    opendir: ib("folder", "打开服务器文件夹", () => ctx.run(openDir)),
    dl: ib("download", "下载", (e, b) => ctx.run(() => download(picked().map(x => relOf(x.name)), b))),
    copy: ib("copy", "复制到…", () => ctx.run(() => copyOrMove(picked().map(x => x.name), false))),
    move: ib("moveTo", "移动到…", () => ctx.run(() => copyOrMove(picked().map(x => x.name), true))),
    zip: ib("archive", "压缩为 zip", () => ctx.run(() => zipItems(picked().map(x => x.name)))),
    del: ib("trash", "删除", () => ctx.run(() => del(picked().map(x => x.name))), "is-dgr"),
    unsel: ib("x", "取消选择", () => { sel.clear(); paintSel(); }),
    fileDl: ib("download", "下载", (e, b) => ctx.run(() => download([file.rel], b))),
    close: ib("x", "关闭文件", () => ctx.run(closeFile)),
    trashClose: ib("x", "关闭最近删除", () => ctx.run(closeTrash)),
  };
  const selN = h("span", { class: "fm-seln" });
  const vr = () => h("span", { class: "fm-vr", "aria-hidden": "true" });

  function holdActs() {
    const wh = writeHold(), ph = progHold(), ih = intoHold(), off = lanOff();
    const pk = picked();
    holdBtn(A.mkdir, wh || ih);
    holdBtn(A.mkfile, wh || ih);
    holdBtn(A.upload, wh || ih || ph);
    holdBtn(A.refresh, off ? LAN_OFF : "");
    holdBtn(A.trash, off ? LAN_OFF : "");
    holdBtn(A.opendir, lan() ? "仅可在开服电脑上打开文件夹" : "");
    qInput.disabled = off;
    qBox.classList.toggle("is-off", off);
    holdBtn(A.dl, firstOf(pk, "read"));
    holdBtn(A.copy, wh || ph || firstOf(pk, "read"));
    holdBtn(A.move, wh || firstOf(pk, "lock"));
    holdBtn(A.zip, wh || ph || firstOf(pk, "read") || ih);
    holdBtn(A.del, wh || firstOf(pk, "lock"));
    holdBtn(A.fileDl, file ? (file.read || "") : "");
    selN.textContent = `已选 ${sel.size} 项`;
  }
  function actsFor(mode) {
    if (mode === "trash") return [A.trashClose];
    if (mode === "edit") return [A.fileDl, A.close];
    if (mode === "pick") return [selN, A.dl, A.copy, A.move, A.zip, A.del, vr(), A.unsel];
    // Linux 无界面版打不开文件夹（同 Linux 线第六段：「打开文件夹」整颗不出）
    return [qBox, A.mkdir, A.mkfile, A.upload, A.refresh, vr(), A.trash, ...(env.isLinux ? [] : [A.opendir])];
  }
  function paintActs() {
    holdActs();
    const mode = view === "trash" ? "trash" : view === "edit" ? "edit" : sel.size ? "pick" : "list";
    root.classList.toggle("is-picking", mode === "pick");
    if (mode === actsMode) return;
    const first = !actsMode;
    actsMode = mode;
    if (first) actsEl.replaceChildren(...actsFor(mode));
    else swapItems(actsEl, el => el.replaceChildren(...actsFor(mode)), { dir: 1, axis: "y" });
  }

  // ---- 路径：一段一组，换文件夹时相同的前几段不动，只换后面变了的 ----
  function crumbParts() {
    const parts = [{ k: "/", cur: !path.length && view === "list", n: "", i: 0, root: true }];
    path.forEach((n, i) => parts.push({ k: `d${i}/${n}`, cur: i === path.length - 1 && view === "list", n, i: i + 1 }));
    if (view === "edit" && file) parts.push({ k: "f/" + file.name, cur: true, n: file.name, file: true });
    if (view === "trash") parts.push({ k: "trash", cur: true, n: "最近删除", trash: true });
    return parts;
  }
  function crumbGroup(x) {
    const g = h("span", { class: "fm-cg", "data-k": x.k });
    if (!x.root) g.append(h("span", { class: "fm-cz", html: icon("chevronRight") }));
    if (x.file || x.trash) {
      g.append(h("span", { class: "fm-cs is-cur" + (x.file ? " is-mono" : ""), text: x.n }));
    } else {
      const b = h("button", { type: "button", class: "fm-cs" + (x.root ? " is-root" : " is-mono") + (x.cur ? " is-cur" : ""), "data-i": String(x.i) },
        x.root ? ico("folder") : null, document.createTextNode(x.root ? "服务器文件夹" : x.n));
      b.addEventListener("click", () => {
        if (b.classList.contains("is-cur")) return;
        ctx.run(() => goUp(x.i));
      });
      g.append(b);
    }
    return g;
  }
  let crumbTok = 0;
  function paintCrumb() {
    const want = crumbParts();
    const have = [...crumbEl.children].filter(el => !el.classList.contains("is-gone"));
    const tok = ++crumbTok;
    let i = 0;
    while (i < want.length && i < have.length && have[i].dataset.k === want[i].k) {
      const b = have[i].querySelector("button.fm-cs");
      if (b) b.classList.toggle("is-cur", want[i].cur);
      i++;
    }
    const old = have.slice(i);
    for (const el of old) { el.classList.add("is-gone"); sink(el).then(() => el.remove()); }
    const add = want.slice(i);
    if (!add.length) return;
    const put = () => {
      if (tok !== crumbTok || !alive) return;
      add.forEach((x, j) => { const g = crumbGroup(x); crumbEl.append(g); rise(g, j); });
    };
    if (old.length && !reduced()) setTimeout(put, ms("--dur-out") || 90);
    else put();
  }

  // ---- 列表 ----
  const hdCb = h("button", { type: "button", class: "fm-cb", "aria-label": "全选", html: icon("check") });
  const sortBtns = {};
  const sortBtn = (k, label, cls) => {
    const b = h("button", { type: "button", class: "fm-hb" + (cls ? " " + cls : ""), "data-k": k });
    b.addEventListener("click", () => {
      sort = { k, d: sort.k === k ? -sort.d : 1 };
      paintSortHead();
      swapList(0);
    });
    sortBtns[k] = { b, label };
    return b;
  };
  const hdEl = h("div", { class: "fm-hd", role: "row" },
    h("span", { class: "fm-cbw" }, hdCb), h("span"),
    sortBtn("n", "名称"), sortBtn("s", "大小", "is-r"), sortBtn("t", "修改时间", "is-tm"), h("span"));
  function paintSortHead() {
    for (const [k, { b, label }] of Object.entries(sortBtns)) {
      const on = sort.k === k;
      b.classList.toggle("is-on", on);
      b.replaceChildren(document.createTextNode(label), on ? ico(sort.d > 0 ? "chevronUp" : "chevronDown") : "");
    }
  }
  paintSortHead();
  hdCb.addEventListener("click", () => {
    const list = visible();
    const all = list.length && list.every(x => sel.has(x.name));
    sel = new Set(all ? [] : list.map(x => x.name));
    paintSel();
  });
  const listEl = h("div", { class: "fm-list", role: "rowgroup" });
  const lwEl = h("div", { class: "fm-lw" }, listEl);
  const dropEl = h("div", { class: "fm-drop", "aria-hidden": "true" },
    h("div", null, ico("upload"), h("b", null, "松开以上传到 ", h("span", { class: "fm-mono" })), h("span", { class: "fm-drop-sub", text: "单次最多 4 GB" })));

  function visible() {
    const needle = q.trim().toLowerCase();
    const k = sort.k, d = sort.d;
    return entries().filter(x => !needle || x.name.toLowerCase().includes(needle)).sort((a, b) => ((b.dir ? 1 : 0) - (a.dir ? 1 : 0))
      || (k === "s" ? ((a.size || 0) - (b.size || 0)) * d : k === "t" ? ((Date.parse(a.mtime) || 0) - (Date.parse(b.mtime) || 0)) * d
        : a.name.localeCompare(b.name, "en", { sensitivity: "base" }) * d)
      || a.name.localeCompare(b.name));
  }
  const rowSig = x => JSON.stringify([x.name, x.dir, x.size, x.mtime, x.link, x.text, x.zip, x.secret, x.lock, x.read]);
  function rowEl(x) {
    const on = sel.has(x.name), go = canOpen(x), key = !!x.secret && lan();
    const cb = h("button", { type: "button", class: "fm-cb" + (on ? " is-on" : ""), "data-fm": "cb", "aria-label": `选择 ${x.name}`, html: icon("check") });
    const nm = h("span", { class: "fm-nm" + (go ? " is-go" : ""), "data-fm": go ? "open" : undefined, role: go ? "link" : undefined, tabindex: go ? "0" : undefined, text: x.name });
    if (!go) setTip(nm, noOpenWhy(x));
    let lk = null;
    if (x.lock) { lk = h("span", { class: "fm-lk" + (key ? " is-key" : ""), html: icon(key ? "key" : "lock") }); setTip(lk, x.lock); }
    let ln = null;
    if (x.link) { ln = h("span", { class: "fm-lnk", html: icon("link") }); setTip(ln, x.link === "inside" ? "链接，指向服务器文件夹里面" : "链接指向服务器文件夹以外，不能打开"); }
    const more = h("button", { type: "button", class: "fm-more", "data-fm": "more", "aria-label": "更多操作", "aria-haspopup": "menu", html: icon("more") });
    setTip(more, "更多操作");
    const row = h("div", { class: "fm-row" + (on ? " is-on" : "") + (x.lock ? " is-locked" : ""), role: "row", "aria-selected": String(on), "data-n": x.name, "data-k": x.dir ? "dir" : "file", draggable: "true" },
      h("span", { class: "fm-cbw" }, cb),
      h("span", { class: "fm-ic", html: icon(iconOf(x)) }),
      h("span", { class: "fm-nmw" }, nm, lk, ln),
      h("span", { class: "fm-sz", text: x.dir ? "" : fmtSize(x.size) }),
      h("span", { class: "fm-tm", text: fmtTime(x.mtime) }),
      more);
    row._sig = rowSig(x);
    return row;
  }
  const rowOf = name => [...listEl.children].find(el => el.dataset.n === name && !el.classList.contains("is-gone")) || null;
  function tailEl(list) {
    if (!list.length && q.trim()) return h("div", { class: "fm-tail", text: `未找到名称包含「${q.trim()}」的项` });
    if (listing && listing.more && painted >= list.length) return h("div", { class: "fm-tail", text: `仅列出前 ${entries().length} 项，可用筛选查找` });
    return null;
  }
  // 按名字对账：留着的行不动（变了的就地换掉），新来的从下面淡进来，没了的往右划掉
  function paintRows({ added = [], scrollTo = "" } = {}) {
    if (edit) return; // 行里正在改名、新建：改完再对账
    const list = visible();
    if (!list.length && !q.trim()) {
      if (!listEl.querySelector(".fm-empty")) {
        listEl.replaceChildren(emptyBox("folder", "文件夹为空"));
        rise(listEl.firstElementChild);
      }
      painted = 0;
      afterPaint();
      return;
    }
    listEl.querySelectorAll(".fm-empty, .k-state, .k-skel-wrap").forEach(el => el.remove());
    const want = list.slice(0, Math.min(list.length, Math.max(painted, PAGE)));
    painted = want.length;
    const keep = new Set(want.map(x => x.name));
    for (const el of [...listEl.children]) {
      if (el.classList.contains("fm-tail")) { el.remove(); continue; }
      if (el.dataset.n === undefined || el.classList.contains("is-gone")) continue;
      if (!keep.has(el.dataset.n)) { el.classList.add("is-gone"); removeRow(el); }
    }
    let prev = null;
    const fresh = [];
    for (const x of want) {
      let el = rowOf(x.name);
      if (el && el._sig !== rowSig(x)) { const n = rowEl(x); el.replaceWith(n); el = n; }
      if (!el) { el = rowEl(x); if (added.includes(x.name)) fresh.push(el); }
      const anchor = prev ? prev.nextSibling : listEl.firstChild;
      if (el !== anchor) listEl.insertBefore(el, anchor);
      prev = el;
    }
    const tail = tailEl(list);
    if (tail) listEl.append(tail);
    fresh.forEach((el, i) => rise(el, i));
    const first = scrollTo ? rowOf(scrollTo) : fresh[0];
    if (first && (first.offsetTop < listEl.scrollTop || first.offsetTop + first.offsetHeight > listEl.scrollTop + listEl.clientHeight)) {
      listEl.scrollTop = Math.max(0, first.offsetTop - 8);
    }
    afterPaint();
  }
  // 往下滚到底：接着画下一批
  function paintMore() {
    const list = visible();
    if (painted >= list.length || edit) return;
    const next = list.slice(painted, painted + PAGE);
    listEl.querySelectorAll(".fm-tail").forEach(el => el.remove());
    for (const x of next) listEl.append(rowEl(x));
    painted += next.length;
    const tail = tailEl(list);
    if (tail) listEl.append(tail);
    afterPaint();
  }
  function afterPaint() {
    paintSelBox();
    if (listScroll) listScroll.paint();
  }
  const emptyBox = (ic, title, sub) => h("div", { class: "fm-empty" }, emptyState({ icon: ic, title, subtitle: sub || "" }));
  // 照现在的数据把列表直接画好（不带动效）：读不出来、空文件夹、一行一行和末尾那句
  function fillList() {
    painted = 0;
    listEl.scrollTop = 0;
    const list = visible();
    if (listErr) { listEl.replaceChildren(errBox()); return; }
    if (!list.length && !q.trim()) { listEl.replaceChildren(emptyBox("folder", "文件夹为空")); return; }
    const want = list.slice(0, PAGE);
    painted = want.length;
    listEl.replaceChildren(...want.map(rowEl));
    const tail = tailEl(list);
    if (tail) listEl.append(tail);
  }
  // 一批换（换文件夹、排序、筛选、刷新）：旧的一起淡掉，新的从点的那一侧一行一行淡进来
  function swapList(dir = 0) {
    return swapBatch(listEl, () => fillList(), { dir, axis: "y", scrollContainer: listEl }).then(() => { if (alive) afterPaint(); });
  }
  function errBox() {
    const node = errorState("无法读取这个文件夹", listErr, { onRetry: () => ctx.run(() => reloadSwap(0)) });
    return h("div", { class: "fm-empty" }, node);
  }

  // ---- 中间一栏换成哪一样（列表、编辑区、最近删除、局域网没开） ----
  function listCol() {
    return [hdEl, lwEl, dropEl];
  }
  function lanOffCol() {
    return [emptyBox("lock", LAN_OFF, "可在开服电脑的「设置 → 手机远程管理」中开启")];
  }
  let colScrolls = []; // 中间那一块里另外挂的细滚动条（最近删除的清单），换掉时收掉
  function paintCol(nodes, dir = 1, after = null) {
    if (listScroll) { listScroll.destroy(); listScroll = null; }
    for (const s of colScrolls) s.destroy();
    colScrolls = [];
    return swapBatch(colEl, el => {
      el.replaceChildren(...nodes);
      if (nodes.includes(lwEl)) listScroll = attachVScroll({ wrap: lwEl, list: listEl }, { onMore: () => paintMore() });
      if (after) after();
    }, { dir, axis: "y", resetScroll: false }).then(() => { if (alive && listScroll) listScroll.paint(); });
  }
  async function showList(dir = 1) {
    fillList();
    paintActs();
    await paintCol(listCol(), dir);
    paintSelBox();
    paintFoot();
  }
  async function showOff() {
    listing = null;
    paintActs();
    await paintCol(lanOffCol(), 1);
    paintFoot();
  }

  // ---- 选中 ----
  function paintSelBox() {
    const list = visible();
    const all = list.length > 0 && list.every(x => sel.has(x.name));
    const part = !all && list.some(x => sel.has(x.name));
    hdCb.classList.toggle("is-on", all);
    hdCb.classList.toggle("is-part", part);
    hdCb.innerHTML = icon(part ? "minus" : "check");
  }
  function paintSel() {
    for (const row of listEl.querySelectorAll(".fm-row[data-n]")) {
      const on = sel.has(row.dataset.n);
      row.classList.toggle("is-on", on);
      row.setAttribute("aria-selected", String(on));
      const cb = row.querySelector(".fm-cb");
      if (cb) cb.classList.toggle("is-on", on);
    }
    paintSelBox();
    paintActs();
  }
  function toggleSel(name) {
    if (sel.has(name)) sel.delete(name); else sel.add(name);
    paintSel();
  }

  // ---- 最底下一行 ----
  let footKey = "";
  function footNodes() {
    if (prog) {
      const pct = prog.total > 0 ? Math.min(100, Math.round(prog.done / prog.total * 100)) : 0;
      const bar = h("span", { class: "fm-bar" }, h("i"));
      bar.firstElementChild.style.width = pct + "%";
      const cancel = prog.canCancel ? ib("x", `取消${prog.what}`, () => ctx.run(() => prog && prog.cancel && prog.cancel())) : null;
      return [h("div", { class: "fm-prog" }, bar, h("span", { class: "fm-pt", text: progText() }), cancel)];
    }
    if (view === "edit" || lanOff()) return [];
    if (doneText) return [h("span", { class: "fm-fl is-ok" }, ico("check"), h("span", { text: doneText }))];
    if (view === "trash") {
      if (!trash) return [];
      const n = trash.batches.length;
      return [h("span", { class: "fm-fl", text: `${n} 次 · 共 ${fmtSize(trash.batches.reduce((a, b) => a + (b.size || 0), 0))}` })];
    }
    if (!listing) return [];
    // 任务占着（局域网只读那一句不算：浏览照常，键灰着已经说明了）
    if (listing.write && !(lan() && !lanWrite)) return [h("span", { class: "fm-fl is-warn" }, ico("warn"), h("span", { text: listing.write }))];
    const files = entries().filter(x => !x.dir);
    const total = Math.max(listing.total || 0, entries().length);
    return [h("span", { class: "fm-fl", text: `${total} 项${files.length ? ` · 文件合计 ${fmtSize(files.reduce((a, x) => a + (x.size || 0), 0))}` : ""}` })];
  }
  function progText() {
    const p = prog;
    const what = `正在${p.what}`;
    const parts = [p.n > 1 ? `${what} ${p.i}/${p.n}` : what];
    if (p.name) parts.push(p.name);
    if (p.total > 0) parts.push(`${fmtSize(p.done)} / ${fmtSize(p.total)}`);
    return parts.join(" · ");
  }
  function paintFoot() {
    if (view === "edit") return;
    const key = prog ? `prog:${prog.what}:${prog.canCancel}` : JSON.stringify([view, doneText, lanOff(), footNodes().map(n => n.textContent)]);
    if (prog && footKey === key) {
      // 进度走着：只挪条、换那一句，不重画
      const bar = footEl.querySelector(".fm-bar > i"), pt = footEl.querySelector(".fm-pt");
      if (bar) bar.style.width = (prog.total > 0 ? Math.min(100, Math.round(prog.done / prog.total * 100)) : 0) + "%";
      if (pt) pt.textContent = progText();
      return;
    }
    if (footKey === key) return;
    footKey = key;
    swapItems(footEl, el => el.replaceChildren(...footNodes()), { dir: 1, axis: "y" });
  }
  function flash(text) {
    doneText = text;
    paintFoot();
    clearTimeout(doneTimer);
    doneTimer = setTimeout(() => { if (!alive) return; doneText = ""; paintFoot(); }, 2400);
  }

  // ---- 取数据 ----
  async function fetchListing(parts) {
    return ctx.api.get(`${API}?path=${enc(parts.join("/"))}`);
  }
  /**
   * 取这一层，放进 listing（不画）。返回 "ok" | "err" | "off"（局域网没开或刚被关掉，不发请求或回了 403）| "stale"（取的这一会儿又换了文件夹）。
   */
  async function fetchList() {
    if (lanOff()) { listing = null; listErr = null; return "off"; }
    const seq = ++listSeq;
    const want = path.join("/");
    let got = null;
    let err = null;
    try {
      got = await fetchListing(path);
    } catch (e) {
      if (isLeft(e)) throw e;
      err = e;
    }
    if (seq !== listSeq || want !== path.join("/")) return "stale";
    if (err && err.status === 403 && lan()) {
      // 局域网回了 403：可能是开服电脑上刚把开关关了（和没开一样），也可能只是这一层读不到（.minedeck 这类），重问一次开关再分
      try { syncInfo(await appInfo.refresh()); } catch (e) { if (isLeft(e)) throw e; }
      if (seq !== listSeq || want !== path.join("/")) return "stale";
      if (lanOff()) { listing = null; listErr = null; return "off"; }
    }
    listErr = err;
    if (got) {
      listing = got;
      for (const n of [...sel]) if (!entryOf(n)) sel.delete(n); // 不在这一层的勾选拿掉
    } else if (!listing || listing.path !== want) {
      listing = null;
    }
    if (file && view === "edit") {
      const x = entryOf(file.name);
      if (x && file.path === want) { Object.assign(file, x); if (ed) ed.paintHold(); }
    }
    return err ? "err" : "ok";
  }
  /**
   * 重取这一层，按名字对账：只增删改变了的行。added 是要淡进来的新名字；before 给了的话，比它多出来的都算新的（复制、上传、解压完）。
   */
  async function refreshList({ added = [], before = null, scrollTo = "" } = {}) {
    const r = await fetchList();
    if (r === "stale") return;
    if (view !== "list") { paintActs(); paintFoot(); paintTrashHolds(); return; }
    if (r === "off") { await showOff(); return; }
    if (!colEl.contains(lwEl)) { await showList(1); return; }
    if (r === "err") await swapList(0);
    else paintRows({ added: before ? entries().map(x => x.name).filter(n => !before.has(n)) : added, scrollTo });
    paintActs();
    paintFoot();
  }
  /** 重取这一层，一批换（刷新、换文件夹、从编辑区和最近删除回来）。 */
  async function reloadSwap(dir = 0) {
    const r = await fetchList();
    if (r === "stale") return;
    if (view !== "list") { paintActs(); paintFoot(); return; }
    if (r === "off") { await showOff(); return; }
    if (!colEl.contains(lwEl)) { await showList(dir); return; }
    paintActs();
    await swapList(dir);
    paintFoot();
  }
  async function cd(parts, dir = 1) {
    cancelEdit();
    path = parts.slice();
    sel.clear();
    q = "";
    qInput.value = "";
    view = "list";
    listing = null;
    paintCrumb();
    paintActs();
    await reloadSwap(dir);
  }
  async function goUp(i) {
    if (view === "edit" && !(await closeFile({ quiet: true }))) return;
    if (view === "trash") { view = "list"; trash = null; }
    await cd(path.slice(0, i), -1);
  }

  // ---- 打开 ----
  async function openItem(name) {
    const x = entryOf(name);
    if (!x) return;
    if (!canOpen(x)) { const row = rowOf(name); showTip(row ? row.querySelector(".fm-nm") : root, noOpenWhy(x)); return; }
    if (x.dir) { await cd([...path, name], 1); return; }
    await openFile(x);
  }
  // 这份文件现在不能改的原因：整页的写被拦，或者内容不能写。内容能不能写以读文本接口回的 lock 为准（textLock）：
  // 列表上的 lock 管的是改名、移动、删除（局域网的代理端主配置列表上锁着，编辑区里照样能改）；局域网的转发密钥只能整份换，照样能存
  const fileHold = () => {
    const lk = file ? (file.textLock !== undefined ? file.textLock : file.lock) : "";
    return writeHold() || (lk && !(ed && ed.secretOnly) ? lk : "");
  };
  async function openFile(x) {
    cancelEdit();
    sel.clear();
    file = { ...x, rel: relOf(x.name), path: path.join("/") };
    view = "edit";
    edCtx = ctx.child(colEl);
    const myCtx = edCtx;
    ed = createTextEditor(myCtx, {
      getInst: () => inst,
      read: async rel => {
        const d = await myCtx.api.get(`${API}/text?path=${enc(rel)}`);
        if (file && file.rel === rel) { textLockSeq++; file.textLock = typeof d.lock === "string" ? d.lock : undefined; }
        const hasContent = typeof d.content === "string";
        return { missing: false, truncated: false, content: hasContent ? d.content : "", hasContent, hash: String(d.hash || ""),
          secret: !!d.secret || !!(file && file.secret), hasBackup: !!d.hasBackup };
      },
      write: (rel, { content, base, ack }) => myCtx.api.put(`${API}/text`, { path: rel, content, base, ...(ack ? { ack: true } : {}) }),
      // 转发密钥（局域网只能整份换的那一项）恢复上一份也要带 ack，同整份替换：编辑区里确认框确认过才走到这里
      undo: (rel, { ack }) => myCtx.api.post(`${API}/undo`, { path: rel, ...(ack ? { ack: true } : {}) }),
      restart: () => myCtx.api.post(`/api/instances/${encName}/restart`),
      onChanged: () => { shell.refreshNoWait(); ctx.run(() => refreshList()); },
      readonly: () => fileHold(),
      label: rel => rel.split("/").pop(),
      noun: "文件",
      who: "服务器",
      tipAttr: "tip",
      texts: { errTitle: "这份文件读不出来", errHint: "", saveFail: "保存文件失败" },
    });
    const edBox = h("div", { class: "fm-ed" });
    const { savebar } = ed.mountInto(edBox);
    ed.select(file.rel);
    ed.paint();
    paintCrumb();
    paintActs();
    footEl.replaceWith(savebar.el);
    const reading = ed.load(); // 读和换栏同时走
    await paintCol([edBox], 1);
    if (!(await reading)) return;
    if (ed && ed.box === edBox) ed.paint();
  }
  /** 关掉编辑区回到列表。有没存的修改先问（同换标签）；quiet 时不重画中间（马上要换文件夹的）。返回关没关。 */
  async function closeFile({ quiet = false } = {}) {
    if (view !== "edit" || !ed) return true;
    if (ed.dirty()) {
      const okLeave = await ctx.wait(router.confirmLeave({ within: true })); // 人还在这一页：正在上传的不受影响，不问它
      if (!okLeave) return false;
    }
    const sb = ed.savebar;
    ed.destroy();
    if (edCtx) edCtx.end();
    ed = null;
    edCtx = null;
    if (sb && sb.el.isConnected) sb.el.replaceWith(footEl);
    else if (!footEl.isConnected) root.append(footEl);
    file = null;
    view = "list";
    footKey = "";
    if (!quiet) {
      paintCrumb();
      paintActs();
      await backToList();
    }
    return true;
  }

  // ---- 最近删除 ----
  async function openTrash() {
    if (view === "edit" && !(await closeFile({ quiet: true }))) return;
    cancelEdit();
    sel.clear();
    view = "trash";
    trash = null;
    paintCrumb();
    paintActs();
    paintFoot();
    let err = null, got = null;
    const seq = ++trashSeq;
    try {
      got = await ctx.api.get(`${API}/trash`);
    } catch (e) {
      if (isLeft(e)) throw e;
      err = e;
    }
    // 取的时候又恢复、彻底删除了一批（或者又重取了一次）：这份清单已经旧了，交给后发的那一次（2026-12-17 Codex 第二轮复审）
    if (seq !== trashSeq || view !== "trash") return;
    trash = got;
    await paintTrash(err);
  }
  let trashWrap = null;
  function paintTrash(err) {
    const nodes = trashCol(err);
    return paintCol(nodes, 1, () => {
      if (trashWrap && trashList && nodes.includes(trashWrap)) colScrolls.push(attachVScroll({ wrap: trashWrap, list: trashList }));
    }).then(() => paintFoot());
  }
  async function closeTrash() {
    view = "list";
    trash = null;
    paintCrumb();
    paintActs();
    footKey = "";
    await backToList();
  }
  // 从编辑区、最近删除回到列表：先取这一层，再整栏换回来
  async function backToList() {
    const r = await fetchList();
    if (r === "stale" || view !== "list") return;
    if (r === "off") { await showOff(); return; }
    await showList(-1);
  }
  let trashList = null;
  function trashCol(err) {
    if (err) {
      return [h("div", { class: "fm-empty" }, errorState("无法读取最近删除", err, { onRetry: () => ctx.run(openTrash) }))];
    }
    const head = h("div", { class: "fm-thd" }, h("span", { text: `保留最近 ${trash.keep || 10} 次删除，更早的将被清除` }));
    if (!trash.batches.length) return [head, emptyBox("trash", "暂无已删除的文件")];
    trashList = h("div", { class: "fm-list" }, ...trash.batches.map(trashRow));
    trashWrap = h("div", { class: "fm-lw" }, trashList);
    return [head, trashWrap];
  }
  function trashRow(b) {
    const items = Array.isArray(b.items) ? b.items : [];
    const count = b.count || items.length;
    const who = h("span", { class: "fm-trw" });
    items.slice(0, 2).forEach((p, k) => { if (k) who.append(document.createTextNode("、")); who.append(h("span", { class: "fm-mono", text: p })); });
    if (count > 2) who.append(h("small", { text: `等 ${count} 项` }));
    setTip(who, items.join("\n") + (count > items.length ? `\n……共 ${count} 项` : ""));
    const wh = writeHold();
    const restore = h("button", { type: "button", class: "k-btn k-btn-sm fm-rst" }, h("span", { class: "k-btn-lbl", html: icon("restore") }, "恢复"));
    restore.addEventListener("click", () => ctx.run(() => restoreBatch(b, restore)));
    if (wh) setHold(restore, wh); else setTip(restore, RESTORE_TIP);
    const purge = ib("trash", "彻底删除", () => ctx.run(() => purgeBatch(b)), "is-dgr");
    holdBtn(purge, wh);
    const tr = h("div", { class: "fm-tr", "data-id": b.id },
      h("span", { class: "fm-tt", text: fmtTime(b.at) }), who, h("span", { class: "fm-ts", text: fmtSize(b.size) }),
      h("span", { class: "fm-ta" }, restore, purge));
    tr._restore = restore;
    tr._purge = purge;
    return tr;
  }
  // 最近删除里两颗键灰不灰（整页的写被拦时）：只换这两样
  function paintTrashHolds() {
    if (view !== "trash" || !trashList) return;
    const wh = writeHold();
    for (const tr of trashList.children) {
      if (!tr._restore) continue;
      if (wh) setHold(tr._restore, wh); else { setHold(tr._restore, ""); setTip(tr._restore, RESTORE_TIP); }
      holdBtn(tr._purge, wh);
    }
  }
  // 恢复、彻底删除做完划掉那一行。请求和划掉的动画期间可能已经关了最近删除（trash 清空、回到列表），那就什么都不用做
  async function dropTrashRow(id) {
    if (view !== "trash") return;
    if (!trash) { await openTrash(); return; } // 清单正在重取（比如另一批刚回了 409）：那一份是这次操作之前的，重新取
    trashSeq++; // 已经发出、还没回来的清单请求作废
    trash.batches = trash.batches.filter(x => x.id !== id);
    const row = trashList && [...trashList.children].find(el => el.dataset.id === id);
    if (row) await removeRow(row);
    if (view !== "trash" || !trash) return;
    if (!trash.batches.length) await paintTrash(null);
    paintFoot();
  }
  async function restoreBatch(b) {
    try {
      await ctx.api.post(`${API}/trash/restore`, { id: b.id });
    } catch (e) {
      if (isLeft(e)) throw e;
      toastErr("无法恢复", e);
      // 409：原位置已有代理端的主配置（这一批没动），或者放回了一部分、还剩几项（这一批的内容变了）：重取最近删除
      if (e && e.status === 409 && view === "trash") await openTrash();
      return;
    }
    await dropTrashRow(b.id);
    if (view === "list") ctx.run(() => refreshList()); // 恢复还没回来就关了最近删除：列表可能是恢复之前取的
    flash("已恢复至原位置");
  }
  async function purgeBatch(b) {
    const count = b.count || (b.items || []).length;
    const ch = await ctx.wait(confirm({
      icon: "trash",
      danger: true,
      title: `彻底删除此次删除的 ${count} 项？`,
      body: `共 ${fmtSize(b.size)}，删除后无法找回。`,
      okText: "彻底删除",
      cancelText: "取消",
    }));
    if (ch !== "ok") return;
    try {
      await ctx.api.post(`${API}/trash/purge`, { id: b.id });
    } catch (e) {
      if (isLeft(e)) throw e;
      toastErr("无法彻底删除", e);
      return;
    }
    await dropTrashRow(b.id);
  }

  // ---- 行里新建、改名 ----
  function editRowEl() {
    const e = edit;
    const inp = h("input", { class: "fm-in", spellcheck: "false", autocomplete: "off",
      "aria-label": e.kind === "mkdir" ? "新文件夹的名称" : e.kind === "mkfile" ? "新文件的名称" : "新名称" });
    inp.value = e.kind === "rename" ? e.n : "";
    const errEl = h("span", { class: "fm-err" });
    const row = h("div", { class: "fm-row is-edit", "data-edit": "1" },
      h("span", { class: "fm-cbw" }), h("span", { class: "fm-ic", html: icon(e.kind === "mkfile" || (e.kind === "rename" && !e.dir) ? "doc" : "folder") }),
      h("span", { class: "fm-nmw" }, inp), errEl);
    inp.addEventListener("keydown", ev => {
      if (ev.isComposing || ev.keyCode === 229) return;
      if (ev.key === "Enter") { ev.preventDefault(); ctx.run(commitEdit); }
      else if (ev.key === "Escape") { ev.preventDefault(); ev.stopPropagation(); cancelEdit(); }
    });
    inp.addEventListener("input", () => { if (edit && edit.err) clearEditErr(); });
    inp.addEventListener("blur", () => {
      setTimeout(() => { if (edit && editRow === row && !edit.err && !edit.busy && document.activeElement !== inp) cancelEdit(); }, 120);
    });
    return row;
  }
  function focusEdit() {
    const inp = editRow && editRow.querySelector(".fm-in");
    if (!inp) return;
    inp.focus({ preventScroll: true });
    const dot = edit.kind === "rename" && !edit.dir ? inp.value.lastIndexOf(".") : -1;
    inp.setSelectionRange(0, dot > 0 ? dot : inp.value.length);
  }
  function startEdit(kind, name) {
    if (view !== "list" || !listing) return;
    cancelEdit();
    const x = name ? entryOf(name) : null;
    edit = { kind, n: name || "", dir: !!(x && x.dir), err: "" };
    editRow = editRowEl();
    if (kind === "rename") {
      const row = rowOf(name);
      if (!row) { edit = null; editRow = null; return; }
      row.replaceWith(editRow);
    } else {
      listEl.querySelectorAll(".fm-empty").forEach(el => el.remove());
      listEl.prepend(editRow);
      rise(editRow);
      listEl.scrollTop = 0;
    }
    if (listScroll) listScroll.paint();
    focusEdit();
  }
  function cancelEdit() {
    if (!edit) return;
    const e = edit, row = editRow;
    edit = null;
    editRow = null;
    if (row && row.isConnected) {
      if (e.kind === "rename") { const x = entryOf(e.n); if (x) row.replaceWith(rowEl(x)); else row.remove(); }
      else row.remove();
    }
    if (view === "list" && listing) paintRows();
  }
  function showEditErr(msg) {
    if (!edit || !editRow) return;
    edit.err = msg;
    editRow.classList.add("is-bad");
    const errEl = editRow.querySelector(".fm-err");
    errEl.textContent = msg;
    setTip(errEl, ERR_TIP[msg] || msg);
    shake(editRow);
    const inp = editRow.querySelector(".fm-in");
    if (inp) inp.focus({ preventScroll: true });
  }
  function clearEditErr() {
    edit.err = "";
    editRow.classList.remove("is-bad");
    const errEl = editRow.querySelector(".fm-err");
    errEl.textContent = "";
    setTip(errEl, "");
  }
  async function commitEdit() {
    if (!edit || !editRow || edit.busy) return;
    const e = edit, row = editRow;
    const v = row.querySelector(".fm-in").value;
    if (e.kind === "rename" && v === e.n) { cancelEdit(); flash("名称未更改"); return; }
    const self = e.kind === "rename" ? entryOf(e.n) : null;
    const why = nameBad(v, entries(), self);
    if (why) { showEditErr(why); return; }
    const wh = writeHold() || (e.kind === "rename" ? (self && self.lock) || "" : intoHold());
    if (wh) { showEditErr(wh); return; }
    e.busy = true;
    try {
      if (e.kind === "rename") await ctx.api.post(`${API}/rename`, { path: relOf(e.n), name: v });
      else await ctx.api.post(`${API}/${e.kind === "mkdir" ? "mkdir" : "create"}`, { path: path.join("/"), name: v });
    } catch (err) {
      if (isLeft(err)) throw err;
      e.busy = false;
      if (edit !== e) return;
      if (err && err.status === 400) showEditErr(String(err.raw || err.message || "名称不可用"));
      else toastErr(e.kind === "rename" ? "无法重命名" : "无法新建", err);
      return;
    }
    if (edit !== e) return;
    // 改好了：改名的那一行就地换成新名字（不当成删一行加一行），新建的那一行换成真的一行
    edit = null;
    editRow = null;
    if (listing) {
      if (e.kind === "rename") {
        const x = entryOf(e.n);
        if (x) { x.name = v; if (sel.delete(e.n)) sel.add(v); }
        if (row.isConnected) { if (x) row.replaceWith(rowEl(x)); else row.remove(); }
      } else if (row.isConnected) {
        row.remove();
      }
    }
    await refreshList({ added: e.kind === "rename" ? [] : [v], scrollTo: v });
    flash(e.kind === "rename" ? `已重命名为 ${v}` : e.kind === "mkdir" ? `已新建文件夹 ${v}` : `已新建 ${v}`);
  }

  // ---- 删除 ----
  async function del(names) {
    const items = names.map(entryOf).filter(Boolean);
    if (!items.length) return;
    const one = items.length === 1;
    const ch = await ctx.wait(confirm({
      icon: "trash",
      danger: true,
      title: one ? `删除「${items[0].name}」？` : `删除 ${items.length} 项？`,
      body: "将移入「最近删除」，可在其中恢复。",
      okText: "删除",
      cancelText: "取消",
    }));
    if (ch !== "ok") return;
    try {
      await ctx.api.post(`${API}/delete`, { paths: items.map(x => relOf(x.name)) });
    } catch (e) {
      if (isLeft(e)) throw e;
      toastErr("无法删除", e);
      return;
    }
    const gone = new Set(items.map(x => x.name));
    if (listing) listing.entries = entries().filter(x => !gone.has(x.name));
    for (const n of gone) sel.delete(n);
    if (listing) listing.total = Math.max(0, (listing.total || 0) - gone.size);
    paintRows();
    paintActs();
    flash(`已删除 ${items.length} 项，可在「最近删除」中恢复`);
    ctx.run(() => refreshList());
  }

  // ---- 选文件夹的框（复制到、移动到、解压到） ----
  async function pickDir({ title, ic, okText, names = [], move = false, sayTo }) {
    const pickedRels = names.map(n => relOf(n));
    const here = path.join("/");
    const nodes = new Map(); // rel → { parts, open, kids: null | [rel…], into, why, loading }
    const node = parts => {
      const rel = parts.join("/");
      if (!nodes.has(rel)) nodes.set(rel, { parts, open: false, kids: null, into: "", why: "", loaded: false });
      return nodes.get(rel);
    };
    let target = here;
    const badOf = rel => {
      const n = nodes.get(rel);
      if (move && rel === here) return "已在此文件夹中";
      if (pickedRels.some(p => rel === p || rel.startsWith(p + "/"))) return move ? "不能移入自身" : "不能复制到自身里面";
      if (n && n.why) return n.why;
      if (n && n.into) return n.into;
      return "";
    };
    async function loadNode(n) {
      if (n.loaded) return;
      n.loaded = true;
      try {
        const d = await ctx.api.get(`${API}?path=${enc(n.parts.join("/"))}`);
        n.into = d.into || "";
        n.kids = (d.entries || []).filter(x => x.dir).map(x => {
          const k = node([...n.parts, x.name]);
          if (x.read) k.why = x.read;
          else if (x.link === "outside") k.why = "链接指向服务器文件夹以外，不能打开";
          return k.parts.join("/");
        });
      } catch (e) {
        if (isLeft(e)) throw e;
        n.kids = [];
        n.why = n.why || "无法读取这个文件夹";
      }
    }
    // 先展开到现在这一层
    const rootNode = node([]);
    rootNode.open = true;
    await loadNode(rootNode);
    for (let k = 1; k <= path.length; k++) {
      const n = node(path.slice(0, k));
      n.open = true;
      await loadNode(n);
    }
    const tree = h("div", { class: "fm-tree" });
    const treeWrap = h("div", { class: "fm-treew" }, tree);
    const toEl = h("div", { class: "fm-to" });
    const box = h("div", { class: "fm-pk" }, treeWrap, toEl);
    let api = null;
    let treeScroll = null;
    function nodeEl(n, lvl) {
      const rel = n.parts.join("/");
      const why = badOf(rel);
      const has = n.kids === null || n.kids.length > 0;
      const row = h("div", { class: "fm-nd" + (target === rel ? " is-on" : "") + (n.open && has ? " is-open" : ""), role: "treeitem", tabindex: "0", "data-p": rel,
        "aria-selected": String(target === rel), "aria-disabled": why ? "true" : undefined });
      row.style.paddingLeft = `${4 + lvl * 18}px`;
      const tw = h("span", { class: "fm-twist" }, has && !n.why ? ico("chevronRight") : null);
      row.append(tw, ico("folder"), h("span", { class: rel ? "fm-mono" : "", text: rel ? n.parts[n.parts.length - 1] : "服务器文件夹" }));
      if (why) setTip(row, why);
      return row;
    }
    function walk(n, lvl, out) {
      out.push(nodeEl(n, lvl));
      if (n.open && n.kids) for (const r of n.kids) walk(nodes.get(r), lvl + 1, out);
    }
    function paintTree() {
      const st = tree.scrollTop;
      const out = [];
      walk(rootNode, 0, out);
      tree.replaceChildren(...out);
      tree.scrollTop = st;
      toEl.replaceChildren(document.createTextNode(`${sayTo} `), h("span", { class: "fm-mono", text: target ? target + "/" : "服务器文件夹" }));
      if (treeScroll) treeScroll.paint();
      if (api) api.setButton("ok", { hold: badOf(target) });
    }
    // 点（或键盘回车、空格）一行是选它；点前面的小箭头（或左右方向键）是展开、收起
    async function act(row, twist) {
      const kb = tree.contains(document.activeElement); // 键盘在树里：重画以后焦点落回这一行
      const rel = row.dataset.p;
      const n = nodes.get(rel);
      if (twist && twist !== "toggle" && (!rel || n.why)) return; // 方向键在根上、在点不进去的上面不动
      if (twist && rel && !n.why) {
        if (twist !== "toggle" && (twist === "open") === n.open) return;
        n.open = !n.open;
        if (n.open) await loadNode(n);
        paintTree();
        if (kb) focusNode(rel);
        return;
      }
      if (row.getAttribute("aria-disabled") === "true") { shake(row); showTip(row, badOf(rel)); return; } // 放不进去的不能选，晃一下说原因
      target = rel;
      if (rel && !n.why) { n.open = true; await loadNode(n); }
      paintTree();
      if (kb) focusNode(rel);
    }
    const focusNode = rel => { const el = [...tree.children].find(x => x.dataset.p === rel); if (el) el.focus({ preventScroll: true }); };
    tree.addEventListener("click", e => {
      const row = e.target instanceof Element ? e.target.closest(".fm-nd") : null;
      if (row) ctx.run(() => act(row, e.target.closest(".fm-twist") ? "toggle" : null));
    });
    tree.addEventListener("keydown", e => {
      const row = e.target instanceof Element ? e.target.closest(".fm-nd") : null;
      if (!row) return;
      const twist = e.key === "ArrowRight" ? "open" : e.key === "ArrowLeft" ? "close" : e.key === "Enter" || e.key === " " ? null : undefined;
      if (twist === undefined) return;
      e.preventDefault();
      ctx.run(() => act(row, twist));
    });
    const p = openModal({
      title,
      icon: ic,
      width: 440,
      body: box,
      buttons: [{ key: "cancel", label: "取消" }, { key: "ok", label: okText, tone: "primary" }],
      onMount: a => { api = a; },
    });
    treeScroll = attachVScroll({ wrap: treeWrap, list: tree });
    paintTree();
    const k = await ctx.wait(p.promise);
    if (treeScroll) treeScroll.destroy();
    if (k !== "ok" || badOf(target)) return null;
    return target;
  }

  // ---- 后台任务（复制、压缩、解压）：栏底下一条进度，做完只把新的那几行加进列表 ----
  async function runTask(taskId, what, name = "") {
    let snap = null;
    prog = { what, i: 0, n: 0, name, done: 0, total: 0, canCancel: false,
      cancel: async () => {
        try { await ctx.api.post(`/api/tasks/${enc(taskId)}/cancel`); } catch (e) { if (isLeft(e)) throw e; toastErr(`无法取消${what}`, e); }
      } };
    paintActs();
    paintFoot();
    try {
      for (;;) {
        snap = await ctx.api.get(`/api/tasks/${enc(taskId)}`);
        if (!prog) break;
        prog.done = Number(snap.done) || 0;
        prog.total = Number(snap.total) || 0;
        if (snap.label && snap.label !== snap.title) prog.name = snap.label;
        const can = !!snap.canCancel && !snap.ended && !snap.cancelling;
        if (can !== prog.canCancel) { prog.canCancel = can; footKey = ""; }
        paintFoot();
        if (snap.ended) break;
        await ctx.wait(new Promise(r => setTimeout(r, 320)));
      }
    } finally {
      prog = null;
      footKey = "";
      if (alive) { paintActs(); paintFoot(); }
    }
    let result = {};
    try { result = snap && snap.result ? JSON.parse(snap.result) : {}; } catch { result = {}; }
    if (snap && snap.cancelled) { flash(`已取消${what}`); return null; }
    if (snap && snap.error) { toastErr(`${what}失败`, new Error(snap.error)); return null; }
    return result || {};
  }
  // 做完以后重取这一层：比做之前多出来的就是新的，只把它们淡进来（接口不回新名字，同名加了编号的也认得出）
  const reloadAdding = before => refreshList({ before: new Set(before) });
  /**
   * 半路断掉的上传，后端过一会儿（十几毫秒，机器忙时更久）才发现、才放开这台服务器：断开以后马上重取的列表还说被占着，不再问的话
   * 按钮就一直灰着。隔一会儿再问，放开了就停；真有别的任务占着的，问完这几次照实留着。
   */
  async function recheckHold() {
    for (const ms of [50, 250, 1000]) {
      if (prog || !listing || !listing.write) return;
      await ctx.wait(new Promise(r => setTimeout(r, ms)));
      if (!prog) await refreshList();
    }
  }

  // 移过去：移走的行往右划掉（菜单、批量的「移动到…」和把行拖到文件夹上都走这里）
  async function moveTo(names, to) {
    let res;
    try {
      res = await ctx.api.post(`${API}/move`, { paths: names.map(relOf), to });
    } catch (e) {
      if (isLeft(e)) throw e;
      toastErr("无法移动", e);
      return;
    }
    const gone = new Set(names);
    if (listing && to !== path.join("/")) listing.entries = entries().filter(x => !gone.has(x.name));
    for (const n of gone) sel.delete(n);
    paintRows();
    paintActs();
    flash(`已移动 ${(res && res.moved || names).length} 项到 ${to || "服务器文件夹"}`);
    ctx.run(() => refreshList());
  }
  async function copyOrMove(names, move) {
    if (!names.length) return;
    const to = await pickDir({
      title: `${move ? "移动" : "复制"}${names.length === 1 ? `「${names[0]}」` : ` ${names.length} 项`}到…`,
      ic: move ? "moveTo" : "copy",
      okText: move ? "移动到这里" : "复制到这里",
      names,
      move,
      sayTo: move ? "移动到" : "复制到",
    });
    if (to === null) return;
    if (move) { await moveTo(names, to); return; }
    const paths = names.map(relOf);
    const where = to || "服务器文件夹";
    let res;
    try {
      res = await ctx.api.post(`${API}/copy`, { paths, to });
    } catch (e) {
      if (isLeft(e)) throw e;
      toastErr("无法复制", e);
      return;
    }
    sel.clear();
    paintSel();
    const before = entries().map(x => x.name);
    const r = await runTask(res.taskId, "复制", names.length === 1 ? names[0] : `${names.length} 项`);
    if (!r) { ctx.run(() => refreshList()); return; }
    if (to === path.join("/")) await reloadAdding(before);
    const skipped = Number(r.skipped) || 0, secret = Number(r.secret) || 0;
    const copied = Array.isArray(r.items) ? r.items.length : Math.max(0, names.length - skipped - secret);
    flash(`已复制 ${copied} 项到 ${where}${skipped ? `，跳过 ${skipped} 个链接` : ""}${secret ? `，跳过 ${secret} 份含有转发密钥的配置` : ""}`);
  }

  async function zipItems(names) {
    if (!names.length) return;
    let res;
    try {
      res = await ctx.api.post(`${API}/zip`, { paths: names.map(relOf) });
    } catch (e) {
      if (isLeft(e)) throw e;
      toastErr("无法压缩", e);
      return;
    }
    sel.clear();
    paintSel();
    const before = entries().map(x => x.name);
    const here = path.join("/");
    const r = await runTask(res.taskId, "压缩", String(res.path || "").split("/").pop());
    if (!r) { ctx.run(() => refreshList()); return; }
    if (path.join("/") === here) await reloadAdding(before);
    const made = String(r.path || res.path || "").split("/").pop();
    const skipped = Number(r.skipped) || 0, secret = Number(r.secret) || 0;
    flash(`已压缩为 ${made}${skipped ? `，跳过 ${skipped} 个链接` : ""}${secret ? "，未包含转发密钥" : ""}`);
  }

  // 上传前、解压前的那张单子：传到哪、几个、多大；同名的怎么办；哪些不能放；上限
  function sheetBody({ lead, conflicts, conflictHead, refused, limitLine, limitBad }) {
    // 没列出同名的就按「保留两份」提交：核对以后才冒出来的同名项（另一个窗口刚放进去的）不会被不声不响地覆盖（2026-12-17 Codex 第二轮复审）
    let mode = conflicts.length ? "overwrite" : "rename";
    const parts = [h("p", { class: "fm-sh-p" }, ...lead)];
    const ul = (items, side) => {
      const list = h("div", { class: "fm-ul" }, ...items.map(it => h("div", { class: "fm-li" }, h("span", { class: "fm-mono", text: it.name }), h("span", { class: "fm-why", text: side(it) }))));
      const wrap = h("div", { class: "fm-ulw" }, list);
      queueMicrotask(() => { if (wrap.isConnected) attachVScroll({ wrap, list }); });
      return wrap;
    };
    let seg = null;
    if (conflicts.length) {
      seg = createSeg({ options: MODES.map(([v, l, tip]) => ({ value: v, label: l, tip })), value: mode, label: "同名文件", onChange: v => { mode = v; } });
      parts.push(h("div", { class: "fm-grp" },
        h("span", { class: "fm-gh", text: conflictHead || `${conflicts.length} 个同名` }),
        ul(conflicts, it => it.side || ""),
        seg.el));
    }
    if (refused.length) {
      parts.push(h("div", { class: "fm-grp" },
        h("span", { class: "fm-gh is-bad" }, ico("warn"), h("span", { text: `${refused.length} 项不能${limitLine.verb}` })),
        ul(refused, it => it.why || "")));
    }
    parts.push(h("span", { class: "fm-lim" + (limitBad ? " is-bad" : ""), text: limitLine.text }));
    return { el: h("div", { class: "fm-sh" }, ...parts), mode: () => mode };
  }

  // ---- 解压 ----
  async function unzip(name, ask) {
    const zipRel = relOf(name);
    let to = path.join("/");
    if (ask) {
      const picked2 = await pickDir({ title: `解压「${name}」到…`, ic: "unzip", okText: "解压到这里", sayTo: "解压到" });
      if (picked2 === null) return;
      to = picked2;
    }
    let chk;
    try {
      chk = await ctx.api.post(`${API}/unzip/check`, { path: zipRel, to });
    } catch (e) {
      if (isLeft(e)) throw e;
      toastErr("无法读取压缩包", e);
      return;
    }
    const where = chk.to || to;
    const count = Number(chk.count) || 0;
    const sheet = sheetBody({
      lead: ["解压到 ", h("span", { class: "fm-mono fm-t", text: where ? where + "/" : "服务器文件夹" }), `：${count} 项，解压后共 `, h("span", { class: "fm-t", text: fmtSize(chk.size) }), "。"],
      conflicts: (chk.conflicts || []).map(n => ({ name: n })),
      conflictHead: `${(chk.conflicts || []).length} 个同名`,
      refused: (chk.refused || []).map(x => ({ name: x.path, why: x.why })),
      limitLine: { verb: "解出", text: "解压后合计不超过 8 GB、10 万个文件；压缩包中的链接与 MineDeck 内部文件不会解出" },
      limitBad: false,
    });
    const p = openModal({
      title: `解压「${name}」`,
      icon: "unzip",
      width: 460,
      body: sheet.el,
      buttons: [{ key: "cancel", label: "取消" }, { key: "ok", label: "解压", tone: "primary", hold: count ? "" : "压缩包中没有可以解出的文件" }],
    });
    if (await ctx.wait(p.promise) !== "ok" || !count) return;
    let res;
    try {
      res = await ctx.api.post(`${API}/unzip`, { path: zipRel, to, mode: sheet.mode() });
    } catch (e) {
      if (isLeft(e)) throw e;
      toastErr("无法解压", e);
      return;
    }
    const before = entries().map(x => x.name);
    const here = path.join("/");
    const r = await runTask(res.taskId, "解压", name);
    if (!r) { ctx.run(() => refreshList()); return; }
    if (path.join("/") === here && (r.to ?? to) === here) await reloadAdding(before);
    else ctx.run(() => refreshList());
    const got = Array.isArray(r.items) ? r.items.length : count;
    flash(got ? `已解压 ${got} 项` : "没有解出文件");
  }

  // ---- 上传 ----
  const fileInput = h("input", { type: "file", multiple: true, hidden: true });
  const dirInput = h("input", { type: "file", multiple: true, hidden: true });
  dirInput.webkitdirectory = true;
  root.append(fileInput, dirInput);
  fileInput.addEventListener("change", () => {
    const fs = [...(fileInput.files || [])].map(f => ({ file: f, rel: f.name }));
    fileInput.value = "";
    if (fs.length) ctx.run(() => upload(fs));
  });
  dirInput.addEventListener("change", () => {
    const fs = [...(dirInput.files || [])].map(f => ({ file: f, rel: f.webkitRelativePath || f.name }));
    dirInput.value = "";
    if (fs.length) ctx.run(() => upload(fs));
  });
  function openUpMenu(b) {
    openMenu(b, [
      { label: "上传文件…", icon: "doc", onSelect: () => fileInput.click() },
      { label: "上传文件夹…", icon: "folder", onSelect: () => dirInput.click() },
    ], { align: "right", minWidth: 168 });
  }
  async function upload(files) {
    const hold = writeHold() || intoHold() || progHold();
    if (hold) { showTip(A.upload.isConnected ? A.upload : colEl, hold); return; }
    const here = path.join("/");
    let chk;
    try {
      chk = await ctx.api.post(`${API}/upload/check`, { path: here, files: files.map(f => ({ name: f.rel, size: f.file.size })) });
    } catch (e) {
      if (isLeft(e)) throw e;
      toastErr("无法上传", e);
      return;
    }
    const refusedNames = new Set((chk.refused || []).map(x => x.name));
    const okFiles = files.filter(f => !refusedNames.has(f.rel));
    const total = okFiles.reduce((a, f) => a + f.file.size, 0);
    const limit = Number(chk.limit) || 4 * 1073741824;
    const over = total > limit;
    // 后端的 conflicts 是最上面一层的名字（上传 config 文件夹时是 ["config"]）：一个文件的第一段在里面就算同名
    const conflictTops = new Map((chk.conflicts || []).map(n => [String(n).toLowerCase(), String(n)]));
    const topOf = f => f.rel.split("/")[0];
    const sameTops = [...new Set(okFiles.map(topOf).filter(t => conflictTops.has(t.toLowerCase())))];
    const sameRows = sameTops.map(t => {
      const under = okFiles.filter(f => topOf(f) === t);
      const isDir = under.some(f => f.rel.includes("/"));
      return { name: isDir ? t + "/" : t, isDir, side: isDir ? `文件夹 · ${under.length} 个文件` : fmtSize(under[0].file.size) };
    });
    const dirN = sameRows.filter(x => x.isDir).length;
    const jarDir = listing && listing.running && ["plugins", "mods"].includes(path[0]) && okFiles.some(f => /\.jar$/i.test(f.rel));
    const sheet = sheetBody({
      lead: ["上传到 ", h("span", { class: "fm-mono fm-t", text: here ? here + "/" : "服务器文件夹" }), `：${okFiles.length} 个文件，共 `, h("span", { class: "fm-t", text: fmtSize(total) }), "。"],
      conflicts: sameRows,
      conflictHead: `${sameRows.length} 个同名${!dirN ? "文件" : dirN === sameRows.length ? "文件夹" : "项"}`,
      refused: (chk.refused || []).map(x => ({ name: x.name, why: x.why })),
      limitLine: {
        verb: "上传",
        text: (over ? `合计 ${fmtSize(total)}，超过单次 ${fmtLimit(limit)} 的上限` : `单次最多 ${fmtLimit(limit)}`)
          + (jarDir ? `；新上传的${path[0] === "mods" ? "模组" : "插件"}将在服务器重启后加载` : ""),
      },
      limitBad: over,
    });
    const why = over ? `超过单次 ${fmtLimit(limit)} 的上限` : !okFiles.length ? "没有可以上传的文件" : "";
    const p = openModal({
      title: "上传文件",
      icon: "upload",
      width: 460,
      body: sheet.el,
      buttons: [{ key: "cancel", label: "取消" }, { key: "ok", label: "上传", tone: "primary", hold: why }],
    });
    if (await ctx.wait(p.promise) !== "ok" || why) return;
    const fd = new FormData();
    for (const f of okFiles) fd.append(enc(f.rel), f.file, f.file.name);
    const ac = new AbortController();
    const sizes = okFiles.map(f => f.file.size);
    prog = { what: "上传", i: 1, n: okFiles.length, name: okFiles[0] ? okFiles[0].rel.split("/").pop() : "", done: 0, total, canCancel: true, cancel: () => ac.abort() };
    // 传着的时候离开（换页、换标签、关窗口、刷新）会断掉它：先问一声，选了离开才停。打开、关掉编辑区和换文件夹不断它，不问
    const offGuard = ctx.guard({ stop: () => ac.abort() });
    paintActs();
    paintFoot();
    const before = entries().map(x => x.name);
    let res = null;
    let cancelled = false;
    let failed = false;
    try {
      res = await ctx.api.upload(`${API}/upload?path=${enc(here)}&mode=${enc(sheet.mode())}`, fd, {
        signal: ac.signal,
        onProgress: (loaded, all) => {
          if (!prog) return;
          const done = all > 0 ? Math.round(loaded / all * total) : loaded;
          let acc = 0, i = 0;
          for (; i < sizes.length - 1 && acc + sizes[i] <= done; i++) acc += sizes[i];
          Object.assign(prog, { done, i: i + 1, name: okFiles[i] ? okFiles[i].rel.split("/").pop() : "" });
          paintFoot();
        },
      });
    } catch (e) {
      if (isLeft(e)) throw e;
      if (e && e.name === "AbortError") cancelled = true;
      else { failed = true; toastErr("上传失败", e); }
    } finally {
      prog = null;
      footKey = "";
      if (alive) { paintActs(); paintFoot(); }
      offGuard({ stay: failed });
    }
    if (path.join("/") === here) await reloadAdding(before);
    else if (listing && listing.write) await refreshList(); // 传着的时候换了文件夹：那时取的列表说被这次上传占着
    if (!res) ctx.run(recheckHold);
    if (cancelled) { flash("已取消上传，已完成的文件已保留"); return; }
    if (res) {
      const n = (res.saved || []).length;
      const sk = (res.skipped || []).length;
      flash(`已上传 ${n} 个文件${sk ? `，跳过 ${sk} 个` : ""}`);
    }
  }
  // 从资源管理器拖进来：整栏出虚线框；松手弹上传前的单子。文件夹用 webkitGetAsEntry 读出相对路径（要在 drop 里同步拿到再慢慢读）
  let dragDepth = 0;
  const hasFiles = e => [...((e.dataTransfer && e.dataTransfer.types) || [])].includes("Files");
  const dropHold = () => writeHold() || intoHold() || progHold();
  function showDrop(on) {
    dropEl.classList.toggle("is-on", on);
    if (on) dropEl.querySelector(".fm-mono").textContent = path.length ? path.join("/") + "/" : "服务器文件夹";
  }
  colEl.addEventListener("dragenter", e => {
    if (!hasFiles(e) || view !== "list" || lanOff()) return;
    e.preventDefault();
    if (dropHold()) return;
    if (++dragDepth === 1) showDrop(true);
  });
  colEl.addEventListener("dragover", e => {
    if (!hasFiles(e)) return;
    e.preventDefault(); // 窗口版里外壳拦下没人接的拖放（guardDrops）：这里接
    if (e.dataTransfer) e.dataTransfer.dropEffect = view === "list" && !lanOff() && !dropHold() ? "copy" : "none";
  });
  colEl.addEventListener("dragleave", e => {
    if (!hasFiles(e)) return;
    if (--dragDepth <= 0) { dragDepth = 0; showDrop(false); }
  });
  colEl.addEventListener("drop", e => {
    if (!hasFiles(e)) return;
    e.preventDefault();
    dragDepth = 0;
    showDrop(false);
    if (view !== "list" || lanOff()) return;
    const hold = dropHold();
    if (hold) { showTip(A.upload.isConnected ? A.upload : colEl, hold); return; }
    const dt = e.dataTransfer;
    const items = [...(dt.items || [])].filter(it => it.kind === "file");
    const entriesIn = items.map(it => (typeof it.webkitGetAsEntry === "function" ? it.webkitGetAsEntry() : null));
    const plain = items.length ? items.map(it => it.getAsFile()) : [...(dt.files || [])];
    ctx.run(async () => {
      const out = [];
      for (let k = 0; k < Math.max(entriesIn.length, plain.length); k++) {
        const en = entriesIn[k];
        if (en) await walkEntry(en, "", out);
        else if (plain[k]) out.push({ file: plain[k], rel: plain[k].name });
      }
      if (out.length) await upload(out);
    });
  });
  async function walkEntry(entry, prefix, out) {
    if (entry.isFile) {
      const f = await new Promise((res, rej) => entry.file(res, rej));
      out.push({ file: f, rel: prefix + entry.name });
      return;
    }
    if (!entry.isDirectory) return;
    const reader = entry.createReader();
    for (;;) {
      const batch = await new Promise((res, rej) => reader.readEntries(res, rej));
      if (!batch.length) break;
      for (const child of batch) await walkEntry(child, prefix + entry.name + "/", out);
    }
  }

  // ---- 下载、打开文件夹 ----
  async function download(rels, btn) {
    if (!rels.length) return;
    const url = streamURL(`${API}/download?${rels.map(r => "path=" + enc(r)).join("&")}`);
    const label = rels.length === 1 ? rels[0].split("/").pop() : `${rels.length} 项`;
    const zipped = rels.length > 1 || (rels.length === 1 && (entryOf(rels[0].split("/").pop()) || {}).dir);
    if (!local) {
      triggerDownload(url);
      if (btn) tick(btn); else flash(`已开始下载 ${label}${zipped ? "（打包为 zip）" : ""}`);
      return;
    }
    let res;
    try {
      res = await ctx.api.post(`${API}/save-as`, { paths: rels });
    } catch (e) {
      if (isLeft(e)) throw e;
      toastErr("无法另存为", saveAsErr(e));
      return;
    }
    if (res && res.fallback) {
      triggerDownload(url);
      if (btn) tick(btn); else flash(`已开始下载 ${label}${zipped ? "（打包为 zip）" : ""}`);
      return;
    }
    if (res && res.saved) { if (btn) tick(btn); else flash(`已保存 ${label}`); }
  }
  async function openDir() {
    try {
      await ctx.api.post(`/api/instances/${encName}/opendir`);
    } catch (e) {
      if (isLeft(e)) throw e;
      toastErr("无法打开文件夹", e);
    }
  }

  // ---- 右键和「···」的菜单 ----
  let ptAnchor = null;
  function dropPt() { if (ptAnchor) { ptAnchor.remove(); ptAnchor = null; } }
  function rowMenu(name, anchor) {
    const x = entryOf(name);
    if (!x) return;
    const wh = writeHold(), ih = intoHold(), ph = progHold();
    const it = (ic, label, why, onSelect, danger) => ({ icon: ic, label, disabled: !!why, reason: why || "", danger, onSelect: () => ctx.run(onSelect) });
    const openWhy = canOpen(x) ? "" : noOpenWhy(x);
    // 服务器开着时下载锁着的存档：照样能下，悬停提醒可能不完整（只有存档的锁这样说）
    const dlTip = listing && listing.running && /存档/.test(x.lock || "") ? "服务器运行中，下载的存档可能不完整，建议使用备份" : "";
    const items = [
      it(x.dir ? "folder" : "doc", "打开", openWhy, () => openItem(name)),
      { ...it("download", x.dir ? "下载（打包为 zip）" : "下载", x.read, () => download([relOf(name)])), tip: dlTip },
      { sep: true },
      it("pencil", "重命名", wh || x.lock || (x.link ? "链接请在资源管理器里处理" : ""), () => startEdit("rename", name)),
      it("copy", "复制到…", wh || ph || x.read, () => copyOrMove([name], false)),
      it("moveTo", "移动到…", wh || x.lock || (x.link ? "链接请在资源管理器里处理" : ""), () => copyOrMove([name], true)),
      it("archive", "压缩为 zip", wh || ph || x.read || ih, () => zipItems([name])),
    ];
    if (x.zip) {
      items.push(it("unzip", "解压到此处", wh || ph || x.read || ih, () => unzip(name, false)));
      items.push(it("unzip", "解压到…", wh || ph || x.read, () => unzip(name, true)));
    }
    items.push({ sep: true }, it("trash", "删除", wh || x.lock || (x.link ? "链接请在资源管理器里处理" : ""), () => del([name]), true));
    openMenu(anchor, items, { align: anchor === ptAnchor ? "left" : "right", minWidth: 188, onClose: () => { if (anchor === ptAnchor) setTimeout(dropPt, 0); } });
  }

  // ---- 列表里的点、双击、右键、键盘 ----
  colEl.addEventListener("click", e => {
    const t = e.target instanceof Element ? e.target : null;
    if (!t || view !== "list") return;
    const row = t.closest(".fm-row[data-n]");
    if (!row || row.classList.contains("is-edit")) return;
    const act = t.closest("[data-fm]");
    const name = row.dataset.n;
    if (act && act.dataset.fm === "open") { ctx.run(() => openItem(name)); return; }
    if (act && act.dataset.fm === "more") { rowMenu(name, act); return; }
    toggleSel(name);
  });
  colEl.addEventListener("dblclick", e => {
    const t = e.target instanceof Element ? e.target : null;
    const row = t && t.closest(".fm-row[data-n]");
    if (!row || view !== "list" || t.closest("[data-fm]")) return;
    const x = entryOf(row.dataset.n);
    if (x && canOpen(x)) ctx.run(() => openItem(x.name));
  });
  colEl.addEventListener("contextmenu", e => {
    const t = e.target instanceof Element ? e.target : null;
    const row = t && t.closest(".fm-row[data-n]");
    if (!row || view !== "list" || t.closest("input")) return;
    e.preventDefault();
    closeMenu({ instant: true });
    dropPt();
    const k = zoomK();
    ptAnchor = h("span", { class: "fm-ptr", "aria-hidden": "true" });
    ptAnchor.style.left = `${Math.round(e.clientX / k)}px`;
    ptAnchor.style.top = `${Math.round(e.clientY / k)}px`;
    document.body.append(ptAnchor);
    rowMenu(row.dataset.n, ptAnchor);
  });
  // 把行拖到列表里的某个文件夹上：移过去（选着的几行一起；拖的是没选的那一行就只移它）。
  // 和从资源管理器拖文件进来分得开：这里的 dataTransfer 里没有 Files
  const MOVE_TYPE = "application/x-minedeck-move";
  let dragMove = null;
  let dropRow = null;
  const setDropRow = el => {
    if (dropRow === el) return;
    if (dropRow) dropRow.classList.remove("is-drop");
    dropRow = el;
    if (el) el.classList.add("is-drop");
  };
  const dirTarget = e => {
    const t = e.target instanceof Element ? e.target : null;
    const r = t && t.closest('.fm-row[data-k="dir"][data-n]');
    if (!r || !dragMove || dragMove.includes(r.dataset.n)) return null;
    const x = entryOf(r.dataset.n);
    return x && !x.read && x.link !== "outside" ? r : null;
  };
  colEl.addEventListener("dragstart", e => {
    const t = e.target instanceof Element ? e.target : null;
    const r = t && t.closest(".fm-row[data-n]");
    if (!r || view !== "list" || edit || r.classList.contains("is-edit")) { if (r) e.preventDefault(); return; }
    const moving = sel.has(r.dataset.n) ? [...sel] : [r.dataset.n];
    const items = moving.map(entryOf).filter(Boolean);
    const why = writeHold() || firstOf(items, "lock") || (items.some(x => x.link) ? "链接请在资源管理器里处理" : "");
    if (why) { e.preventDefault(); showTip(r.querySelector(".fm-nm") || r, why); return; }
    dragMove = moving;
    if (e.dataTransfer) {
      e.dataTransfer.setData(MOVE_TYPE, moving.join("\n"));
      e.dataTransfer.effectAllowed = "move";
    }
  });
  colEl.addEventListener("dragover", e => {
    if (!dragMove) return;
    const r = dirTarget(e);
    setDropRow(r);
    if (!r) return;
    e.preventDefault();
    if (e.dataTransfer) e.dataTransfer.dropEffect = "move";
  });
  colEl.addEventListener("drop", e => {
    if (!dragMove) return;
    const r = dirTarget(e);
    const moving = dragMove;
    dragMove = null;
    setDropRow(null);
    if (!r) return;
    e.preventDefault();
    ctx.run(() => moveTo(moving, relOf(r.dataset.n)));
  });
  colEl.addEventListener("dragend", () => { dragMove = null; setDropRow(null); });

  colEl.addEventListener("keydown", e => {
    const t = e.target instanceof Element ? e.target : null;
    if (!t || view !== "list") return;
    if (e.key === "Enter" && t.classList.contains("fm-nm") && t.dataset.fm === "open") {
      e.preventDefault();
      const row = t.closest(".fm-row[data-n]");
      if (row) ctx.run(() => openItem(row.dataset.n));
      return;
    }
    if (e.key === "Delete" && sel.size && !t.closest("input, textarea")) {
      const why = writeHold() || firstOf(picked(), "lock");
      if (why) { showTip(A.del, why); return; }
      ctx.run(() => del([...sel]));
    }
  });
  qInput.addEventListener("input", () => {
    q = qInput.value;
    clearTimeout(qTimer);
    qTimer = setTimeout(() => { if (!alive) return; sel.clear(); paintActs(); swapList(0); paintFoot(); }, 180);
  });

  // ---- 局域网开关（全局设置里拨的）、服务器状态 ----
  function syncInfo(info) {
    const cfg = (info && info.config) || {};
    const r = !!cfg.lanFilesRead, w = !!cfg.lanFilesWrite;
    if (r === lanRead && w === lanWrite) return false;
    lanRead = r;
    lanWrite = w;
    return true;
  }
  let started = false; // 头一次取完以后，开关变了才跟着重取
  ctx.sub(appInfo, info => {
    if (!syncInfo(info) || !lan() || !started) return;
    ctx.run(async () => {
      if (view === "list") await reloadSwap(0);
      else { paintActs(); if (ed) ed.paintHold(); }
    });
  });

  // ---- 回到眼前时重取一次 ----
  // 别的窗口开始还原备份、打包交接包这类占着这台服务器的任务时，这一页并不知道：窗口重新拿到焦点、页面重新看得见时重取这一层，
  // 只动整页的 write、into 和各行的锁（按名字对账，不整块重画），「最近删除」的两颗键和编辑区的只读跟着换
  let backTimer = 0;
  const onBack = () => {
    if (document.visibilityState === "hidden" || !started) return;
    clearTimeout(backTimer);
    backTimer = setTimeout(() => { if (alive) ctx.run(refreshBack); }, 150);
  };
  ctx.on(window, "focus", onBack);
  ctx.on(document, "visibilitychange", onBack);
  async function refreshBack() {
    if (lan()) { try { await appInfo.refresh(); } catch (e) { if (isLeft(e)) throw e; } } // 局域网：开关可能在开服电脑上拨过
    await refreshList();
    await refreshTextLock();
  }
  // 编辑区里这一份的内容现在能不能写：重问读文本接口，只拿它回的 lock（不动编辑框里的字）
  // 几次重问同时在路上（回到眼前、开关服各问一次）时只认最后发出的那一次，先发的晚回来不能把新的锁盖回去（2026-12-17 Codex 第二轮复审）
  async function refreshTextLock() {
    if (view !== "edit" || !file || !ed || !edCtx || ed.secretOnly || ed.loading) return;
    const rel = file.rel, c = edCtx, seq = ++textLockSeq;
    let d = null;
    try { d = await c.api.get(`${API}/text?path=${enc(rel)}`); } catch (e) { if (isLeft(e)) throw e; return; }
    if (seq !== textLockSeq) return;
    if (file && file.rel === rel && d && typeof d.lock === "string") { file.textLock = d.lock; if (ed) ed.paintHold(); }
  }

  // ---- 进来 ----
  colEl.replaceChildren(h("div", { class: "fm-empty" }, skeletonRows({ count: 6, widths: [72, 54, 66, 48, 60, 42] })));
  paintCrumb();
  paintActs();
  ctx.run(async () => {
    // 局域网的设备：开关是开服电脑上拨的，进来时重新问一次
    if (lan()) {
      try { syncInfo(await appInfo.refresh()); } catch (e) { if (isLeft(e)) throw e; }
    }
    const r = await fetchList();
    started = true;
    if (r === "stale") return;
    if (r === "off") { await showOff(); return; }
    await showList(1);
  });

  return {
    onInstUpdate(next, nextLocal) {
      const prev = inst && inst.status;
      const prevLocal = local;
      inst = next;
      local = nextLocal !== undefined ? !!nextLocal : shell.isLocal();
      if (ed) ed.onInstUpdate(prev);
      if (prev !== (inst && inst.status) || prevLocal !== local) {
        // 开关服、本机和局域网换了：锁和能不能写跟着变，只对账变了的行；编辑区重问这一份能不能写
        ctx.run(async () => { await refreshList(); await refreshTextLock(); });
      }
    },
    destroy() {
      alive = false;
      clearTimeout(qTimer);
      clearTimeout(doneTimer);
      clearTimeout(backTimer);
      closeMenu({ instant: true });
      dropPt();
      if (listScroll) listScroll.destroy();
      if (ed) ed.destroy();
    },
  };
}
