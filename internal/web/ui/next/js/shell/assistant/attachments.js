// AI 助手消息附件处理（B6-01、B6-02、B6-03）：格式与大小校验、图片缩略图与超大 WebP 压缩、.log.gz 客户端解压校验、发送前 token 估算。

export const MAX_FILES = 6;
export const MAX_IMG_BYTES = 10 * 1024 * 1024;
export const MAX_TXT_BYTES = 5 * 1024 * 1024;
export const MAX_FILE_CHARS = 20000;
const MAX_IMG_SIDE = 1568;
const THUMB_SIDE = 96;
const WEBP_CLIENT_COMPRESS_BYTES = 4 * 1024 * 1024;

const IMG_EXTS = new Set([".png", ".jpg", ".jpeg", ".webp", ".gif"]);
const TXT_EXTS = new Set([
  ".txt", ".log", ".json", ".json5", ".toml", ".yml", ".yaml",
  ".properties", ".cfg", ".conf", ".ini", ".md", ".csv", ".xml",
]);
const TAIL_EXTS = new Set([".log", ".txt"]);
const ARCHIVE_EXTS = new Set([".gz", ".zip", ".rar", ".7z", ".tar", ".xz", ".bz2"]);
const EXEC_EXTS = new Set([".jar", ".exe", ".dll", ".bat", ".cmd", ".ps1", ".msi"]);

let seq = 0;

export function fmtSize(n) {
  if (!Number.isFinite(n) || n < 0) return "0 B";
  if (n < 1024) return `${n} B`;
  if (n < 1024 * 1024) return `${(n / 1024).toFixed(n < 10240 ? 1 : 0)} KB`;
  return `${(n / (1024 * 1024)).toFixed(1)} MB`;
}

export function midName(name, maxLen = 16) {
  const s = String(name || "");
  const chars = [...s];
  if (chars.length <= maxLen) return s;
  const keepTail = Math.max(4, Math.min(8, Math.floor(maxLen / 2)));
  const keepHead = Math.max(3, maxLen - keepTail - 1);
  return chars.slice(0, keepHead).join("") + "…" + chars.slice(-keepTail).join("");
}

export function extOf(name) {
  const low = String(name || "").toLowerCase();
  if (low.endsWith(".log.gz")) return ".log.gz";
  const i = low.lastIndexOf(".");
  return i >= 0 ? low.slice(i) : "";
}

function loadImageSizeAndThumb(blob, wantDownscale) {
  return new Promise((resolve, reject) => {
    const url = URL.createObjectURL(blob);
    const img = new Image();
    img.onload = () => {
      const w = img.naturalWidth || 0;
      const h = img.naturalHeight || 0;
      if (!w || !h) {
        URL.revokeObjectURL(url);
        reject(new Error("图片无法解码"));
        return;
      }
      // 生成 <= 96x96 缩略图
      let thumb = "";
      try {
        const scale = Math.min(1, THUMB_SIDE / Math.max(w, h));
        const tw = Math.max(1, Math.round(w * scale));
        const th = Math.max(1, Math.round(h * scale));
        const cv = document.createElement("canvas");
        cv.width = tw;
        cv.height = th;
        cv.getContext("2d").drawImage(img, 0, 0, tw, th);
        thumb = cv.toDataURL("image/jpeg", 0.78);
      } catch { thumb = ""; }

      // 超大 WebP 提前在浏览器端缩放为 PNG/WebP，确保后端不依赖第三方 WebP 编解码库也能接收
      if (wantDownscale && (Math.max(w, h) > MAX_IMG_SIDE || blob.size > WEBP_CLIENT_COMPRESS_BYTES)) {
        try {
          const s = Math.min(1, MAX_IMG_SIDE / Math.max(w, h));
          const dw = Math.max(1, Math.round(w * s));
          const dh = Math.max(1, Math.round(h * s));
          const cv = document.createElement("canvas");
          cv.width = dw;
          cv.height = dh;
          cv.getContext("2d").drawImage(img, 0, 0, dw, dh);
          cv.toBlob(out => {
            URL.revokeObjectURL(url);
            resolve({ w, h, thumb, uploadBlob: out || blob });
          }, "image/png");
          return;
        } catch { /* 回退原文件 */ }
      }
      URL.revokeObjectURL(url);
      resolve({ w, h, thumb, uploadBlob: blob });
    };
    img.onerror = () => {
      URL.revokeObjectURL(url);
      reject(new Error("图片损坏或无法解码"));
    };
    img.src = url;
  });
}

async function inspectLogGz(file) {
  if (file.size === 0) return { bad: "空文件", badDetail: "文件是空的，没有内容可以发送" };
  if (file.size > MAX_TXT_BYTES) return { bad: "超过 5 MB", badDetail: "压缩文件超过了 5 MB 上限" };
  if (typeof DecompressionStream !== "function") {
    return { rawSize: file.size, chars: Math.min(MAX_FILE_CHARS, file.size), gz: true };
  }
  try {
    const ds = new DecompressionStream("gzip");
    const reader = file.stream().pipeThrough(ds).getReader();
    const chunks = [];
    let total = 0;
    while (true) {
      const { value, done } = await reader.read();
      if (done) break;
      total += value.byteLength;
      if (total > MAX_TXT_BYTES) {
        try { await reader.cancel(); } catch { /* 忽略取消错误 */ }
        return { bad: "解压超过 5 MB", badDetail: "解压后超过 5 MB 上限，请先截取报错前后的一段再传" };
      }
      chunks.push(value);
    }
    const merged = new Uint8Array(total);
    let off = 0;
    for (const c of chunks) { merged.set(c, off); off += c.byteLength; }
    const text = new TextDecoder("utf-8", { fatal: false }).decode(merged);
    return { rawSize: total, chars: [...text].length, gz: true };
  } catch {
    return { bad: "无法解压", badDetail: "无法解压这个 .log.gz 文件（文件已损坏或不是 gzip 格式）" };
  }
}

/**
 * 校验并准备一条待发附件记录。
 * 返回对象：{ id, name, size, kind: "image"|"text", file, uploadFile, thumb, w, h, chars, rawSize, gz, tail, bad, badDetail }
 */
export async function prepareAttachment(file, { vision = true } = {}) {
  const id = `f_${++seq}`;
  const name = (file && file.name) ? String(file.name) : `截图-${seq}.png`;
  const size = Number(file && file.size) || 0;
  const ext = extOf(name);
  const mime = String((file && file.type) || "").toLowerCase();
  const isImage = IMG_EXTS.has(ext) || (!ext && mime.startsWith("image/"));

  if (ext === ".log.gz") {
    const info = await inspectLogGz(file);
    return {
      id, name, size, kind: "text", file, uploadFile: file, tail: true, gz: true,
      rawSize: info.rawSize || size, chars: info.chars || 0,
      bad: info.bad || "", badDetail: info.badDetail || "",
    };
  }

  if (isImage) {
    if (!vision) {
      return {
        id, name, size, kind: "image", file, uploadFile: file,
        bad: "模型不支持图片", badDetail: "当前模型不支持图片输入，请在「设置 → AI」切换支持图片的模型",
      };
    }
    if (size === 0) return { id, name, size, kind: "image", file, uploadFile: file, bad: "空文件", badDetail: "图片文件是空的" };
    if (size > MAX_IMG_BYTES) {
      return { id, name, size, kind: "image", file, uploadFile: file, bad: "超过 10 MB", badDetail: "单张图片不能超过 10 MB" };
    }
    try {
      const { w, h, thumb, uploadBlob } = await loadImageSizeAndThumb(file, ext === ".webp");
      const uploadFile = uploadBlob === file ? file : new File([uploadBlob], name.replace(/\.webp$/i, ".png"), { type: "image/png" });
      return { id, name, size, kind: "image", file, uploadFile, thumb, w, h, bad: "", badDetail: "" };
    } catch (e) {
      return { id, name, size, kind: "image", file, uploadFile: file, bad: "图片损坏", badDetail: e.message || "图片无法解码" };
    }
  }

  if (TXT_EXTS.has(ext)) {
    if (size > MAX_TXT_BYTES) {
      return { id, name, size, kind: "text", file, uploadFile: file, bad: "超过 5 MB", badDetail: "单个文本文件不能超过 5 MB" };
    }
    let chars = 0;
    try {
      const text = await file.text();
      chars = [...text].length;
    } catch { chars = size; }
    return {
      id, name, size, kind: "text", file, uploadFile: file,
      chars, tail: TAIL_EXTS.has(ext), gz: false, bad: "", badDetail: "",
    };
  }

  if (ARCHIVE_EXTS.has(ext)) {
    return { id, name, size, kind: "text", file, uploadFile: file, bad: "不支持压缩包", badDetail: "不接收其它压缩包，仅支持 Minecraft 归档日志 .log.gz" };
  }
  if (EXEC_EXTS.has(ext)) {
    return { id, name, size, kind: "text", file, uploadFile: file, bad: "不支持此类型", badDetail: "不接收可执行文件或插件包" };
  }
  if (ext === ".pdf") {
    return { id, name, size, kind: "text", file, uploadFile: file, bad: "不支持 PDF", badDetail: "暂不接收 PDF，请截图或复制里面的文字发送" };
  }
  return { id, name, size, kind: "text", file, uploadFile: file, bad: "格式不支持", badDetail: "不支持该文件格式，支持图片、日志、配置文件与 .log.gz" };
}

/** 按当前服务商协议估算单张图片消耗的 token 数（B6-02）。 */
export function estimateImageTokens(f, preset) {
  const w = Number(f.w) || 0;
  const h = Number(f.h) || 0;
  if (!w || !h) return 1600;
  const scale = Math.min(1, MAX_IMG_SIDE / Math.max(w, h));
  const sw = Math.max(1, Math.round(w * scale));
  const sh = Math.max(1, Math.round(h * scale));
  if (preset === "claude" || preset === "anthropic") {
    return Math.min(1600, Math.max(100, Math.ceil((sw * sh) / 750)));
  }
  // OpenAI 兼容瓦片算法：512px 分块
  const shortScale = Math.min(1, 768 / Math.min(sw, sh));
  const tw = Math.max(1, Math.round(sw * shortScale));
  const th = Math.max(1, Math.round(sh * shortScale));
  const tiles = Math.ceil(tw / 512) * Math.ceil(th / 512);
  return 85 + 170 * tiles;
}

/** 发送前总 token 粗估：输入框文字 + 排错资料 + 所有有效附件。 */
export function estimateSendTokens({ text = "", attachChars = 0, files = [], preset = "" }) {
  let chars = [...String(text || "")].length + (Number(attachChars) || 0);
  let imgTokens = 0;
  for (const f of files) {
    if (f.bad) continue;
    if (f.kind === "image") imgTokens += estimateImageTokens(f, preset);
    else chars += Math.min(MAX_FILE_CHARS, Number(f.chars) || 0);
  }
  return Math.ceil(chars / 1.6) + imgTokens;
}

export function fileTip(f, sent = false) {
  if (f.bad) return `${f.name}\n${f.badDetail || f.bad}`;
  if (f.kind === "image") {
    const dim = f.w && f.h ? `${f.w} × ${f.h} · ` : (f.note ? `${f.note} · ` : "");
    return `${f.name}\n${dim}${fmtSize(f.size)}\n图片原样发送（不做文字替换）`;
  }
  const lines = [f.name];
  if (sent) {
    if (f.note) lines.push(f.note);
    lines.push(f.masked ? "已替换其中的隐私信息，点击查看实际发送内容" : "点击查看实际发送内容");
  } else {
    if (f.gz) lines.push(`压缩 ${fmtSize(f.size)}，解压后 ${fmtSize(f.rawSize || f.size)}`);
    else lines.push(fmtSize(f.size));
    if ((f.chars || 0) > MAX_FILE_CHARS) {
      lines.push(f.tail ? `超过 2 万字，发送时仅保留末尾 2 万字` : `超过 2 万字，发送时仅保留开头 2 万字`);
    }
    lines.push("发送前会自动替换路径用户名、局域网 IP、密钥与密码");
  }
  return lines.join("\n");
}
