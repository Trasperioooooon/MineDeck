// 从仓库既有的点阵、字标和体素机柜生成核心头像、字标和启动图。应用图标由 gen_icons.py 生成。
// 只在品牌图案更新时运行。使用 tools/ui-dev 已有的 Playwright。
import { copyFile, readFile, writeFile } from "node:fs/promises";
import { fileURLToPath } from "node:url";
import { createRequire } from "node:module";

const root = new URL("../../", import.meta.url);
const { launch } = createRequire(import.meta.url)("../../tools/ui-dev/browser.js");
const file = path => fileURLToPath(new URL(path, root));
const ui = "internal/web/ui/";
const mobile = path => file("mobile/" + path);
const moduleFrom = async name => import("data:text/javascript;base64," +
  (await readFile(file(ui + "js/lib/" + name + ".js"))).toString("base64"));
const pixel = await moduleFrom("pixel16"), word = await moduleFrom("wordmark");

const browser = await launch();
try {
  const page = await browser.newPage();
  async function raster(path, svg) {
    const url = "data:image/svg+xml;base64," +
      Buffer.from(svg.replace("<svg ", '<svg xmlns="http://www.w3.org/2000/svg" ')).toString("base64");
    const bytes = await page.evaluate(async url => {
      const img = new Image();
      img.src = url;
      await img.decode();
      const canvas = document.createElement("canvas");
      canvas.width = img.width;
      canvas.height = img.height;
      const ctx = canvas.getContext("2d");
      ctx.imageSmoothingEnabled = false;
      ctx.drawImage(img, 0, 0);
      return canvas.toDataURL().split(",")[1];
    }, url);
    await writeFile(mobile(path), Buffer.from(bytes, "base64"));
  }
  for (const core of pixel.CORES) await raster("assets/" + core + ".png", pixel.svg(core, 32));
  await raster("assets/wordmark.png", word.svg({ cell: 4 }));
} finally {
  await browser.close();
}
const logo = (size, path) => copyFile(file(ui + "img/logo-" + size + ".png"), mobile(path));
await logo(144, "assets/logo.png");
await logo(144, "android/app/src/main/res/drawable-nodpi/voxel.png");
for (const n of [1, 2, 3]) {
  await logo(48 * n, "ios/Runner/Assets.xcassets/LaunchImage.imageset/LaunchImage" + (n === 1 ? "" : "@" + n + "x") + ".png");
}
