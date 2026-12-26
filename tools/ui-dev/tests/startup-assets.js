"use strict";

// 只在首航期间允许重开一次。HTTP 404/500 不产生 requestfailed；用户取消的请求也不属于加载故障。
function lostAsset(request, origin) {
  const url = new URL(request.url());
  const why = request.failure()?.errorText;
  if (!why || why === "net::ERR_ABORTED" || request.method() !== "GET" || url.origin !== origin) return;
  const file = url.pathname.replace(/^\/next\//, "/");
  const type = request.resourceType();
  if (type === "stylesheet" && /^\/(?:styles\/.+|themes)\.css$/.test(file)) {
    return { path: url.pathname, why, type };
  }
  if (why !== "net::ERR_NO_BUFFER_SPACE") return;
  if ((type === "font" && /^\/fonts\/.+\.woff2$/.test(file)) ||
      (type === "image" && /^\/img\/.+\.(png|svg|jpg)$/.test(file)) ||
      (type === "script" && /^\/js\/.+\.m?js$/.test(file))) {
    return { path: url.pathname, why, type };
  }
}

// 第一次的脚本报错、其他文件的失败以及后续开页的失败一律保留。
function causedByAsset(error, lost) {
  return lost.some(({ type, path, why }) =>
    error === `控制台：Failed to load resource: ${why}（${path}）` ||
    (type === "stylesheet" && error.split("\n", 1)[0].endsWith("样式表没加载上：" + path.replace(/^\/(?:next\/)?styles\//, ""))));
}

module.exports = { lostAsset, causedByAsset };
