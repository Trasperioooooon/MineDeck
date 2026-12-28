# Mac 等待窗口的启动画面

在仓库根目录使用 Node.js 24 或更高版本运行。脚本只使用内置模块。

```sh
node tools/mac-splash/generate.mjs
node tools/mac-splash/generate.mjs --check
```

脚本读取 `internal/web/ui/img/logo-16.png`，调用 `internal/web/ui/js/lib/wordmark.js` 的 `svg`，生成 `internal/machost/splash.png`。Go 直接嵌入生成图。修改来源后需要重新生成并一同提交。`--check` 只核对来源和像素。

尺寸与间距取自 `splash.js` 和 `shell.css`。底部留出 20 像素透明区域，保持去掉进度条后的垂直位置。网页布局变化时需同步调整脚本和尺寸用例。
