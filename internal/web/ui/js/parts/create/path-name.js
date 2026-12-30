// 阶段 3 共用存储路径与服务器名称校验辅助（必修 #3、#4）。
// 对齐 Go 端 internal/inst/create.go（slugify 与 Mohist / Banner 非 ASCII 路径拒绝）与 inst.go（validateName）。

import { h, tr } from "../../core/dom.js";
import { env, localOnly, words } from "../../core/env.js";
import { setTip } from "../../kit/tip.js";

const NON_ASCII_RE = /[^\x00-\x7f]/;
const INVALID_NAME_CHARS_RE = /[\\/:*?"<>|]/;
const CTRL_CHAR_RE = /[\x00-\x1f\x7f]/;
const ASCII_PATH_CORES = new Set(["mohist", "banner"]);

/**
 * 将服务器显示名转为 ASCII 安全的文件夹名（与 Go internal/inst/create.go 的 slugify 逐字一致）。
 * 全非 ASCII 或清洗后为空时返回空串，由界面显示按创建时间起名的说明（不编造具体时间）。
 */
export function slugifyServerName(name) {
  let out = "";
  for (const ch of String(name || "")) {
    if ((ch >= "0" && ch <= "9") || (ch >= "a" && ch <= "z") || (ch >= "A" && ch <= "Z") || ch === "-" || ch === "_") {
      out += ch;
    } else if (ch === " " || ch === ".") {
      out += "-";
    }
  }
  return out.replace(/^[-_]+|[-_]+$/g, "");
}

/** 从 /api/app 数据读取默认服务器存放根路径（优先 serversRoot，回退 config.serversDir）。 */
export function resolveServersRoot(info, fallback = "MineDeck\\servers") {
  const root = String(info?.serversRoot || info?.config?.serversDir || "").trim();
  return root || fallback;
}

/** 校验服务器名称（对齐 Go inst.go validateName 与已有服务器重名检查）。 */
export function validateServerName(raw, existingInstances = null) {
  const s = String(raw ?? "").trim();
  if (!s) return tr("create.path.required", "请填写服务器名称");
  if ([...s].length > 40) return tr("create.path.length", "服务器名称最多 40 个字符");
  if (CTRL_CHAR_RE.test(s)) return tr("create.path.control", "服务器名称不能包含控制字符");
  if (INVALID_NAME_CHARS_RE.test(s)) return tr("create.path.forbidden", "名称不能包含 \\ / : * ? \" < > |");
  if (s === "." || s === ".." || s.endsWith(".")) return tr("create.path.invalid", "服务器名称不合法");
  if (Array.isArray(existingInstances) && existingInstances.some(x => x && x.name === s)) {
    return tr("create.path.duplicate", "已有同名服务器「{name}」", { name: s });
  }
  return "";
}

/**
 * 渲染存储路径框并更新 Mohist / Banner 非英文路径提示。
 * inplaceDir 非空表示接管本地服的原位模式（直接显示原文件夹并按原路径核对 ASCII）。
 */
export function renderPathDisplay(pathTxtEl, pathBtnEl, pathNoteEl, opts = {}) {
  if (!pathTxtEl) return;
  const {
    base = "MineDeck\\servers",
    name = "",
    core = "",
    inplaceDir = "",
    isLocal = true,
    isAdoptCopy = false,
  } = opts;

  const coreKey = String(core || "").toLowerCase();
  const needAscii = ASCII_PATH_CORES.has(coreKey);

  if (inplaceDir) {
    const rawClean = String(inplaceDir).trim();
    const clean = /^\/+$/.test(rawClean) ? "/" : rawClean.replace(/[\\/]+$/, "");
    const cut = Math.max(clean.lastIndexOf("\\"), clean.lastIndexOf("/"));
    if (cut > 0) {
      pathTxtEl.replaceChildren(
        h("span", { class: "s3-path-hd", text: clean.slice(0, cut) }),
        h("span", { class: "s3-path-tl", text: clean.slice(cut) }),
      );
    } else {
      pathTxtEl.replaceChildren(h("span", { class: "s3-path-tl", text: clean }));
    }
    const { run, runBackup: bak } = words();
    const tip = `在原位置接管：文件保留在原路径，接管不会移动文件。MineDeck 仅在此写入 instance.json 与启动脚本 ${run}（原 ${run} 会备份为 ${bak}；Forge / NeoForge 还会更新并备份 user_jvm_args.txt），其余文件保持不变；接管失败时恢复原样`;
    if (pathBtnEl) setTip(pathBtnEl, tip);
    if (pathNoteEl) {
      if (needAscii && NON_ASCII_RE.test(clean)) {
        pathNoteEl.textContent = "Mohist / Taiyitist 不支持非英文路径，接管将被拒绝，请先将原文件夹移至纯英文路径";
        pathNoteEl.className = "s3-fld-note is-bad";
      } else {
        pathNoteEl.textContent = "";
        pathNoteEl.className = "s3-fld-note";
      }
    }
    return;
  }

  const baseInput = String(base || "MineDeck\\servers").trim() || "MineDeck\\servers";
  const isPosixRoot = /^\/+$/.test(baseInput);
  const rawBase = isPosixRoot ? "/" : baseInput.replace(/[\\/]+$/, "");
  const sep = isPosixRoot ? "" : (rawBase.includes("/") && !rawBase.includes("\\") ? "/" : "\\");
  const slug = slugifyServerName(name);
  const separator = isPosixRoot ? "/" : sep;
  const tailText = slug ? separator + slug : tr("create.path.automatic", "{separator}（按创建时间命名）", { separator });

  pathTxtEl.replaceChildren(...(isPosixRoot
    ? [h("span", { class: "s3-path-tl" + (slug ? "" : " is-auto"), text: tailText })]
    : [
        h("span", { class: "s3-path-hd", text: rawBase }),
        h("span", { class: "s3-path-tl" + (slug ? "" : " is-auto"), text: tailText }),
      ]));

  const tipLines = [slug
    ? tr("create.path.preview", "存储路径：{base}{separator}{slug}", { base: rawBase, separator: sep, slug })
    : tr("create.path.byTime", "存储路径：{base}{separator}按创建时间起名（名称不含英文字母或数字，将按创建时间命名文件夹）", { base: rawBase, separator: sep })];
  if (isAdoptCopy) tipLines.push("原文件夹将复制至此，原文件夹保持不变");
  tipLines.push(rootPickWhy(isLocal) || tr("create.path.change", "点击更改存储路径"));
  if (pathBtnEl) {
    pathBtnEl.classList.toggle("is-ro", !!rootPickWhy(isLocal));
    setTip(pathBtnEl, tipLines.join("\n"));
  }

  // slugify 结果恒为纯 ASCII，最终路径是否含非 ASCII 仅取决于存放根路径 rawBase
  if (pathNoteEl) {
    if (needAscii && NON_ASCII_RE.test(rawBase)) {
      pathNoteEl.textContent = tr("create.path.hybrid", "Mohist / Taiyitist 不支持非英文路径，创建将被拒绝，请将存放文件夹改为纯英文路径");
      pathNoteEl.className = "s3-fld-note is-bad";
    } else {
      pathNoteEl.textContent = env.isLinux ? linuxRootNote() : ""; // Linux 上路径框点不了，底下说一句为什么
      pathNoteEl.className = "s3-fld-note";
    }
  }
}

/**
 * Linux 无界面版：服务器只能放在数据目录里（服务单元只许写数据目录），也弹不出选文件夹的框，所以新建、导入这几页的
 * 存放路径只显示、点不了，路径框底下写这一句（作者 12-16 定；有 Mohist 非英文路径的报错时让给报错）。
 */
function linuxRootNote() {
  return tr("create.path.linux", "Linux 版的服务器放在数据目录里");
}

/**
 * 存放路径框为什么点不了：Linux 上（本机、别的设备打开都一样）说放在数据目录里；Windows 上别的设备打开时说仅本机；能点时是空串。
 * 各页的点击先看它，不为空就只弹这句、不调 /api/pickdir。
 */
export function rootPickWhy(isLocal) {
  if (env.isLinux) return linuxRootNote();
  return isLocal ? "" : localOnly("changePath");
}
