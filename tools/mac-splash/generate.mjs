import { readFileSync, writeFileSync } from "node:fs";
import { crc32, deflateSync, inflateSync } from "node:zlib";
import { svg } from "../../internal/web/ui/js/lib/wordmark.js";

const ui = new URL("../../internal/web/ui/", import.meta.url);
const output = new URL("../../internal/machost/splash.png", import.meta.url);
const signature = Buffer.from("89504e470d0a1a0a", "hex");

function paeth(a, b, c) {
  const x = Math.abs(b - c), y = Math.abs(a - c), z = Math.abs(a + b - 2 * c);
  return x <= y && x <= z ? a : y <= z ? b : c;
}

// 只读取图标和生成图使用的非交错 RGBA8 PNG。按行还原 PNG 的五种过滤方式。
function decode(png, width, height) {
  if (!png.subarray(0, 8).equals(signature)) throw Error("无效的 PNG 文件");
  const data = [];
  let header, source;
  for (let pos = 8; pos < png.length;) {
    const end = pos + 8 + png.readUInt32BE(pos);
    const type = png.toString("ascii", pos + 4, pos + 8);
    const bytes = png.subarray(pos + 8, end);
    if (crc32(png.subarray(pos + 4, end)) !== png.readUInt32BE(end)) throw Error("PNG 校验失败");
    if (type === "IHDR") header = bytes;
    if (type === "IDAT") data.push(bytes);
    if (type === "tEXt") source = bytes.toString();
    pos = end + 4;
    if (type === "IEND") break;
  }
  if (!header?.equals(ihdr(width, height))) throw Error("PNG 尺寸或格式不符合预期");
  const raw = inflateSync(Buffer.concat(data));
  const stride = width * 4;
  if (raw.length !== (stride + 1) * height) throw Error("PNG 数据长度错误");
  const pixels = Buffer.alloc(stride * height);
  for (let y = 0; y < height; y++) {
    const filter = raw[y * (stride + 1)];
    if (filter > 4) throw Error("未知 PNG 过滤方式");
    for (let x = 0; x < stride; x++) {
      const i = y * stride + x;
      const a = x >= 4 ? pixels[i - 4] : 0;
      const b = y ? pixels[i - stride] : 0;
      const c = x >= 4 && y ? pixels[i - stride - 4] : 0;
      pixels[i] = raw[i + y + 1] + [0, a, b, (a + b) >> 1, paeth(a, b, c)][filter];
    }
  }
  return { pixels, source };
}

function ihdr(width, height) {
  const header = Buffer.alloc(13);
  header.writeUInt32BE(width);
  header.writeUInt32BE(height, 4);
  header.set([8, 6], 8);
  return header;
}

function chunk(type, bytes = Buffer.alloc(0)) {
  const out = Buffer.alloc(bytes.length + 12);
  out.writeUInt32BE(bytes.length);
  out.write(type, 4);
  out.set(bytes, 8);
  out.writeUInt32BE(crc32(out.subarray(4, -4)), out.length - 4);
  return out;
}

const logo = readFileSync(new URL("img/logo-16.png", ui));
const word = readFileSync(new URL("js/lib/wordmark.js", ui), "utf8").replaceAll("\r\n", "\n");
const source = `Source\0logo-16.png ${crc32(logo)} wordmark.js ${crc32(word)}`;
const cell = 4, icon = 96, gap = 16;
const mark = svg({ cell, tone: "duo" });
const [, w, h] = mark.match(/<svg viewBox="0 0 (\d+) (\d+)"/);
const width = w * cell;
// .splash-inner 整组居中。进度条和它上面的间距留空，图标与字标的位置保持不变。
const height = icon + gap + h * cell + gap + 4;
const pixels = Buffer.alloc(width * height * 4);
function rect(x, y, w, h, rgba) {
  for (let row = y; row < y + h; row++) {
    const i = (row * width + x) * 4;
    pixels.fill(rgba, i, i + w * 4);
  }
}

const { pixels: image } = decode(logo, 16, 16);
const scale = icon / 16;
for (let i = 0; i < 16 * 16; i++) {
  rect((width - icon) / 2 + (i % 16) * scale, Math.floor(i / 16) * scale,
    scale, scale, image.subarray(i * 4, i * 4 + 4));
}
// 直接使用网页输出的矩形和颜色，避免复制字形、描边及配色算法。
const body = mark.slice(mark.indexOf(">") + 1, -"</svg>".length);
const pattern = /<rect x="(\d+)" y="(\d+)" width="(\d+)" height="1" fill="#([0-9a-f]{6})"\/>/gi;
if (!body || body.replace(pattern, "").trim()) throw Error("无法识别字标 SVG");
for (const [, x, y, n, color] of body.matchAll(pattern)) {
  rect(x * cell, icon + gap + y * cell, n * cell, cell, Buffer.from(color + "ff", "hex"));
}

if (process.argv.includes("--check")) {
  // 不同版本的 zlib 可能生成不同的压缩流，校验解码后的像素和来源。
  const saved = decode(readFileSync(output), width, height);
  if (saved.source !== source || !saved.pixels.equals(pixels)) {
    throw Error("启动画面已过期，请运行 node tools/mac-splash/generate.mjs");
  }
} else {
  const stride = width * 4;
  const rows = Buffer.alloc((stride + 1) * height);
  for (let y = 0; y < height; y++) {
    pixels.copy(rows, y * (stride + 1) + 1, y * stride, (y + 1) * stride);
  }
  writeFileSync(output, Buffer.concat([signature, chunk("IHDR", ihdr(width, height)),
    chunk("tEXt", Buffer.from(source)), chunk("IDAT", deflateSync(rows, { level: 9 })), chunk("IEND")]));
}
console.log(`internal/machost/splash.png  ${width}×${height}`);
