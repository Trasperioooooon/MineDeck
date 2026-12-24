// 选地图压缩包时，传上去以前就看得出读不了的（好几百兆传完才说不行太浪费）。换地图和「导入地图」两处共用。
// 后端照样会查（internal/worldimport/scan.go、internal/web/worldimport.go 的上限）。

const NOT_ZIP = /\.(rar|7z|tar|gz|tgz|xz|bz2)$/i;
const MAX_GB = 8;

/** 返回传不了的原因，能传的返回空串。local：这个页面是不是开在运行 MineDeck 的电脑上（能直接选文件夹）。 */
export function mapFileErr(file, local) {
  const m = NOT_ZIP.exec(file.name || "");
  if (m) return `仅支持 ZIP，无法读取 ${m[1].toUpperCase()} 压缩包。请先用解压软件解开，${local ? "再选择解出的地图文件夹" : "将地图文件夹重新压缩为 ZIP 后上传"}`;
  const gb = file.size / 1024 ** 3;
  if (gb > MAX_GB) return `压缩包大小为 ${gb.toFixed(1)} GB，超过 ${MAX_GB} GB 上限。请在运行 MineDeck 的电脑上解压后直接选择地图文件夹`;
  return "";
}
