"use strict";

module.exports = {
  "Mac 下载列表不提供 8 和 16，已有 Java 不受影响": async t => {
    await t.state({ platform: "darwin" });
    const page = await t.open("#/settings/java");
    await page.waitForSelector("#pages > .pg");
    t.eq(await page.evaluate(async () => {
      const { downloadableJava } = await import("/js/core/java-versions.js");
      const first = downloadableJava();
      first.reverse();
      return downloadableJava();
    }), [11, 17, 21, 25], "仅列出可自动下载的版本");
  },
};
