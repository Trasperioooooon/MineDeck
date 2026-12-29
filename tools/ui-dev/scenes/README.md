# 共用界面场景

在 tools/ui-dev 中执行 `node scenes/compare.js origin/main . '^shell/' 320,1280`。前两项为 Git 提交，点号代表当前工作树。工具只导出界面目录，两次都用当前的仿真后端、场景和浏览器。省略正则则运行全部，省略宽度则量 320、360、390、768、1024、1280。每行 JSON 对应一个场景和宽度，diff 为空表示一致。有差异退出 1，运行失败退出 2。输出含仿真数据，只保存在仓库外。

每页一个 JS 文件，导出数组。场景名是文件名和 name，用斜线连接。

```js
module.exports = [{
  name: "empty", hash: "#/", state: { empty: true }, options: { host: true },
  ready: ".hm-hero", root: "#dock",
  async before(t) {}, // 摆好 state、开页前
  async act(page, t) {}, // ready 出现后，操作并等最终画面
}];
```

state 和 options 分别给 t.state 和 t.open。除 name 和 hash 外都可省。操作按选择器定位，避免依赖中文。root 默认 body，可指定要核对的范围。时钟、时区、减少动态已固定。仍会变动的字段用 mask(rows) 就地替换，注明原因，不跳过其他文字和坐标。

从 tests 引用 `const { scenes, widths, visit, snapshot } = require("../scenes")`。用 `await visit(t.browser, scene, { width, lang }, async (page, t) => { /* 检查排版或取 snapshot(page, scene) */ })`，每次创建独立后端和上下文。lang 留空即不打开试验。
