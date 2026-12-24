// 壁纸与卡片透明度外壳（B5-17，每台设备存在 localStorage）。
// 存储键：amh_bg（壁纸文件名，位于 /bg/<name>）、amh_bg_uploaded（"1" 表示由界面上传，移除时可删文件）、
// amh_card_alpha（"0" | "15" | "30" | "45"，默认 "0" 不透明）。

import { api } from "../core/api.js";

const KEY_BG = "amh_bg";
const KEY_UP = "amh_bg_uploaded";
const KEY_ALPHA = "amh_card_alpha";
const ALPHAS = new Set([0, 15, 30, 45]);

const subs = new Set();
let state = { name: "", uploaded: false, alpha: 0 };
let probeSeq = 0;

function readStorage() {
  let name = "";
  let uploaded = false;
  let alpha = 0;
  try {
    name = (localStorage.getItem(KEY_BG) || "").trim();
    uploaded = localStorage.getItem(KEY_UP) === "1";
    const a = Number(localStorage.getItem(KEY_ALPHA));
    if (ALPHAS.has(a)) alpha = a;
  } catch { /* localStorage 不可用 */ }
  return { name, uploaded, alpha };
}

function writeStorage() {
  try {
    if (state.name) localStorage.setItem(KEY_BG, state.name);
    else localStorage.removeItem(KEY_BG);
    if (state.name && state.uploaded) localStorage.setItem(KEY_UP, "1");
    else localStorage.removeItem(KEY_UP);
    if (state.alpha > 0) localStorage.setItem(KEY_ALPHA, String(state.alpha));
    else localStorage.removeItem(KEY_ALPHA);
  } catch { /* 忽略写入受限 */ }
}

/** 根据文件名拼出安全访问地址。 */
export function wallpaperUrl(name) {
  return name ? `/bg/${encodeURIComponent(name)}` : "";
}

function paint() {
  const body = document.body;
  if (!body) return;
  if (state.name) {
    body.classList.add("has-bg");
    body.style.setProperty("--wp-url", `url("${wallpaperUrl(state.name)}")`);
    if (state.alpha > 0) body.dataset.cardAlpha = String(state.alpha);
    else delete body.dataset.cardAlpha;
  } else {
    body.classList.remove("has-bg");
    body.style.removeProperty("--wp-url");
    delete body.dataset.cardAlpha;
  }
}

function notify() {
  const snap = getWallpaperState();
  for (const fn of [...subs]) {
    try { fn(snap); } catch (e) { reportError(e); }
  }
}

function probe(name) {
  if (!name) return;
  const seq = ++probeSeq;
  fetch(wallpaperUrl(name), { credentials: "same-origin" })
    .then(res => {
      if (seq !== probeSeq || state.name !== name) return;
      if (res.status === 404 || res.status === 410) {
        state = { ...state, name: "", uploaded: false };
        writeStorage();
        paint();
        notify();
        return;
      }
      if (res.ok && document.body) {
        document.body.style.removeProperty("--wp-url");
        paint();
      }
    })
    .catch(() => { /* 登录过期或临时断网时不清除已保存的背景图 */ });
}

/** 读取当前壁纸与卡片透明度状态副本。 */
export function getWallpaperState() {
  return { ...state, url: wallpaperUrl(state.name) };
}

/** 订阅壁纸状态变化，返回退订函数。 */
export function subscribeWallpaper(fn) {
  subs.add(fn);
  return () => { subs.delete(fn); };
}

/** 应用并持久化壁纸；自动探测可用性（文件失效时自动清除）。 */
export function setWallpaper(name, { uploaded = false, skipProbe = false } = {}) {
  const next = String(name || "").trim();
  state = { ...state, name: next, uploaded: !!next && !!uploaded };
  writeStorage();
  paint();
  notify();
  if (next && !skipProbe) probe(next);
}

/** 清除当前壁纸；由界面上传的文件在本机移除时一并清理后端文件。 */
export async function clearWallpaper({ deleteFile = false } = {}) {
  const prevName = state.name;
  const wasUploaded = state.uploaded;
  probeSeq++;
  state = { ...state, name: "", uploaded: false };
  writeStorage();
  paint();
  notify();
  if (deleteFile && prevName && wasUploaded) {
    try {
      await api.del(`/api/bg/${encodeURIComponent(prevName)}`);
    } catch { /* 文件已被手动删掉或无权时不影响界面撤掉 */ }
  }
}

/** 切换卡片透明度（0 / 15 / 30 / 45）。 */
export function setCardAlpha(alpha) {
  const n = Number(alpha);
  const next = ALPHAS.has(n) ? n : 0;
  if (state.alpha === next) return;
  state = { ...state, alpha: next };
  writeStorage();
  paint();
  notify();
}

/** 初始化壁纸与卡片透明度（启动外壳时调用一次）。 */
export function mountWallpaper() {
  state = readStorage();
  paint();
  if (state.name) probe(state.name);
  return getWallpaperState();
}

/** 登录后重新挂载并校验已保存的背景图。 */
export function reloadWallpaper() {
  state = readStorage();
  paint();
  if (state.name) probe(state.name);
  notify();
  return getWallpaperState();
}
