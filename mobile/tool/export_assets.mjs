// 从仓库既有的点阵、字标和体素机柜生成移动端资源。
// 只在品牌图案更新时运行。使用 tools/ui-dev 已有的 Playwright。
import { readFile, writeFile } from "node:fs/promises";
import { fileURLToPath } from "node:url";
import { deflateSync, crc32 } from "node:zlib";
import { createRequire } from "node:module";

const root = new URL("../../", import.meta.url);
const { launch } = createRequire(import.meta.url)("../../tools/ui-dev/browser.js");
const file = path => fileURLToPath(new URL(path, root));
const ui = "internal/web/ui/";
const mobile = path => file("mobile/" + path);
const moduleFrom = async name => import("data:text/javascript;base64," +
  (await readFile(file(ui + "js/lib/" + name + ".js"))).toString("base64"));
const pixel = await moduleFrom("pixel16"), word = await moduleFrom("wordmark");

// iOS 应用图标不能带透明通道。直接按 RGB 编码，其他资源保留 RGBA。
function png(size, bytes) {
  function be(n) { const b = Buffer.alloc(4); b.writeUInt32BE(n); return b; }
  function chunk(tag, data) {
    const value = Buffer.concat([Buffer.from(tag), data]);
    return Buffer.concat([be(data.length), value, be(crc32(value))]);
  }
  const rgb = Buffer.alloc((3 * size + 1) * size);
  for (let i = 0; i < size * size; i++) {
    rgb.set(bytes.subarray(4 * i, 4 * i + 3), 3 * i + Math.floor(i / size) + 1);
  }
  return Buffer.concat([
    Buffer.from("89504e470d0a1a0a", "hex"),
    chunk("IHDR", Buffer.concat([be(size),be(size),Buffer.from([8,2,0,0,0])])),
    chunk("IDAT", deflateSync(rgb)), chunk("IEND", Buffer.alloc(0)),
  ]);
}

const browser = await launch();
try {
  const page = await browser.newPage();
  async function raster(path, url, size = 0) {
    const bytes = await page.evaluate(async ({url,size}) => {
      const img = new Image();
      img.src=url;
      await img.decode();
      const canvas = document.createElement("canvas");
      canvas.width = size || img.width;
      canvas.height = size || img.height;
      const ctx = canvas.getContext("2d");
      ctx.imageSmoothingEnabled = false;
      if (!size) {
        ctx.drawImage(img,0,0);
        return canvas.toDataURL().split(",")[1];
      }
      ctx.fillStyle="#f2f2f7";
      ctx.fillRect(0,0,size,size);
      const side = size >= 72 ? 24 * Math.round(size * .72/24) : Math.round(size * .76);
      const d = Math.floor((size - side) / 2);
      ctx.drawImage(img,d,d,side,side);
      const rgba = ctx.getImageData(0,0,size,size).data;
      let raw = "";
      for (let i = 0; i < rgba.length; i+=8192) raw+=String.fromCharCode(...rgba.subarray(i,i+8192));
      return btoa(raw);
    }, {url,size});
    const data = Buffer.from(bytes, "base64");
    await writeFile(mobile(path),size ? png(size,data) : data);
  }
  const svg = source => "data:image/svg+xml;base64," +
    Buffer.from(source.replace("<svg ", '<svg xmlns="http://www.w3.org/2000/svg" ')).toString("base64");
  for (const core of pixel.CORES) await raster("assets/" + core + ".png",svg(pixel.svg(core,32)));
  await raster("assets/wordmark.png",svg(word.svg({cell:4})));
  async function logo(size) { return readFile(file(ui + "img/logo-" + size + ".png")); }
  await writeFile(mobile("assets/logo.png"),await logo(144));
  await writeFile(mobile("android/app/src/main/res/drawable-nodpi/voxel.png"),await logo(144));
  const appLogo = "data:image/png;base64," + (await logo(144)).toString("base64");
  const ios = "ios/Runner/Assets.xcassets/";
  const icons = ios + "AppIcon.appiconset/";
  const catalog=JSON.parse(await readFile(mobile(icons + "Contents.json"),"utf8"));
  for (const img of catalog.images) {
    await raster(icons + img.filename,appLogo,parseFloat(img.size)*parseInt(img.scale));
  }
  for (const n of [1,2,3]) {
    await writeFile(mobile(ios+"LaunchImage.imageset/LaunchImage"+(n===1?"":"@"+n+"x")+".png"),await logo(48*n));
  }
  for (const [density,width] of Object.entries({mdpi:48,hdpi:72,xhdpi:96,xxhdpi:144,xxxhdpi:192})) {
    const path="android/app/src/main/res/mipmap-"+density+"/ic_launcher.png";
    if (width<=144) await writeFile(mobile(path),await logo(width));
    else await raster(path,appLogo,width);
  }
} finally {
  await browser.close();
}
