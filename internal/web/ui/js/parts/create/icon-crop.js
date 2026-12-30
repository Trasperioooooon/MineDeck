// 服务器图标（server-icon.png）64×64 PNG 居中裁剪与缩放工具（A2）。
// 支持选择 PNG / JPEG / WebP，前端 <canvas> 居中裁成正方形并缩放到 64×64 PNG data URL，
// 交给后端再次做严格 64×64 PNG 校验并落盘。

import { tr } from "../../core/dom.js";
import { toastErr } from "../../kit/toast.js";

const ACCEPT_MIME = new Set(["image/png", "image/jpeg", "image/webp"]);
const ACCEPT_EXT = /\.(png|jpe?g|webp)$/i;

// 这些是本地校验结论。系统抛出的异常仍由提示组件判断能否放进摘要。
function iconError(text) {
  return Object.assign(new Error(text), { safeSummary: true });
}

function loadImage(file) {
  return new Promise((resolve, reject) => {
    const url = URL.createObjectURL(file);
    const img = new Image();
    img.onload = () => {
      URL.revokeObjectURL(url);
      resolve(img);
    };
    img.onerror = () => {
      URL.revokeObjectURL(url);
      reject(iconError(tr("create.icon.decode", "无法解码所选图片，请选择有效的 PNG、JPEG 或 WebP 图片")));
    };
    img.src = url;
  });
}

/**
 * 将图片 File 居中裁剪为正方形并缩放到精确 64×64 的 PNG data URL。
 * 非支持格式或解码失败会抛出错误。
 */
export async function cropIconTo64Png(file) {
  if (!file) throw iconError(tr("create.icon.missing", "未选择图片文件"));
  const mime = String(file.type || "").toLowerCase();
  const name = String(file.name || "");
  if (mime && !ACCEPT_MIME.has(mime) && !ACCEPT_EXT.test(name)) {
    throw iconError(tr("create.icon.format", "仅支持 PNG、JPEG 或 WebP 格式的图片"));
  }
  if (!mime && name && !ACCEPT_EXT.test(name)) {
    throw iconError(tr("create.icon.mime", "仅支持 PNG、JPEG 或 WebP 格式的图片"));
  }
  const img = await loadImage(file);
  const w = img.naturalWidth || img.width;
  const h = img.naturalHeight || img.height;
  if (!(w > 0 && h > 0)) {
    throw iconError(tr("create.icon.dimensions", "图片尺寸无效"));
  }
  const side = Math.min(w, h);
  const sx = Math.floor((w - side) / 2);
  const sy = Math.floor((h - side) / 2);

  const canvas = document.createElement("canvas");
  canvas.width = 64;
  canvas.height = 64;
  const ctx = canvas.getContext("2d");
  if (!ctx) throw iconError(tr("create.icon.unsupported", "浏览器不支持图片裁剪"));
  ctx.imageSmoothingEnabled = true;
  ctx.imageSmoothingQuality = "high";
  ctx.clearRect(0, 0, 64, 64);
  ctx.drawImage(img, sx, sy, side, side, 0, 0, 64, 64);
  return canvas.toDataURL("image/png");
}

/**
 * 打开隐藏文件选择器并处理选中的图标；取消选择返回 ""，出错弹右上角提示并返回 ""。
 */
export function attachIconInput(inputEl, onPicked) {
  inputEl.accept = "image/png,image/jpeg,image/webp";
  inputEl.addEventListener("change", async () => {
    const file = inputEl.files && inputEl.files[0];
    inputEl.value = "";
    if (!file) return;
    try {
      const dataUrl = await cropIconTo64Png(file);
      if (typeof onPicked === "function") onPicked(dataUrl);
    } catch (e) {
      toastErr(tr("create.icon.failed", "图标处理失败"), e);
    }
  });
}
