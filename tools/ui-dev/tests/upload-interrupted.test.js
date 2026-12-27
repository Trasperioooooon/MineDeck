"use strict";
const http = require("node:http");

module.exports = {
  "仿真上传：请求体未收完就断开，不进入 uploadHold，完整文件保留，随后能再次上传": async t => {
    const inst = "机械动力整合包";
    await t.state({ files: { uploadHold: 1 } });
    const url = t.url(`/api/instances/${encodeURIComponent(inst)}/files/upload`);
    const files = t.mock.state.files;
    const part = name => `--test-boundary\r\nContent-Disposition: form-data; name="${name}"; filename="${name}"\r\n\r\n${name}\r\n`;
    // 两段完整、第三段缺少结束分界。正常收完整个请求时，uploadHold 只会先放一段。
    const req = http.request(url, { method: "POST", headers: {
      "X-Token": "mock", "Content-Type": "multipart/form-data; boundary=test-boundary",
    } });
    let failure;
    req.on("error", e => { if (e.code !== "ECONNRESET") failure = e; });
    try {
      req.write(part("one.txt") + part("two.txt") + part("partial.txt"));
      await t.until(() => !!files.uploading[inst], "请求体尚未结束时已经占用服务器");
      req.destroy();
      await t.until(() => files.uploads.length === 1, "请求断开后直接收尾，不能等待放行");
      t.eq(files.uploads[0].cut, true, "仿真记录确认为中断");
      t.eq(files.uploads[0].names, ["one.txt", "two.txt"], "只保留已经接收完整的文件");
      t.ok(!files.trees[inst].some(x => x.n === "partial.txt"), "未收完的文件不存在");
      t.eq(files.uploadGo, null, "没有留下等待放行的回调");
      await t.until(() => !files.uploading[inst], "释放上传占用");
      if (failure) throw failure;
    } finally {
      req.destroy();
      await t.state({ files: { uploadHold: 0 } });
    }
    const form = new FormData();
    form.set("next.txt", new Blob(["next"]), "next.txt");
    const r = await fetch(url, { method: "POST", headers: { "X-Token": "mock" }, body: form });
    t.eq((await r.json()).data?.saved, ["next.txt"], "下一次上传可以完成");
  },
};
