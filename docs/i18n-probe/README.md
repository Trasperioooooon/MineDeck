# 六种语言的离线测量

仅保留在 `l4/i18n-probe`，不发 PR，不合入主线。基线 `4dabf07f`。在该分支的干净工作树根目录运行。预先将 `OUT` 指向仓库外的空文件夹（绝对路径），`NODE_PATH` 指向已安装 Playwright 的依赖文件夹。需要 Go、Node 26、Chromium 和 Fontconfig。不会启动 MineDeck。

```sh
set -eu
P=docs/i18n-probe
go build -o "$OUT/count" "$P/count.go"
"$OUT/count"
node --expose-internals "$P/inventory.cjs"
node "$P/probe.cjs" "$OUT/packs"
node "$P/width.cjs"
mkdir "$OUT/source"
git archive 4dabf07f cmd internal go.mod go.sum | tar -x -C "$OUT/source"
cd "$OUT/source"
go build -buildvcs=false -trimpath -ldflags='-s -w' -o "$OUT/base" ./cmd/minedeck
mkdir internal/web/ui/lab
for n in 8 512 6000; do
  cp "$OUT/packs/$n/"*.js internal/web/ui/lab/
  go build -buildvcs=false -trimpath -ldflags='-s -w' -o "$OUT/size$n" ./cmd/minedeck
  wc -c "$OUT/base" "$OUT/size$n"
done
```

- `count.go` 使用语法树统计 Go 字面量，按最近的调用和字段归类。未做类型和调用链分析。
- `inventory.cjs` 使用 Node 随附的 Acorn 及 `fc-query --index 0`。Java 与 Objective-C 按词法近似计算。
- `probe.cjs` 的样本文字未经审校。测试只取法文包，另在 Node 验证六语格式和缺键回退。模拟请求由 Playwright 在进程内应答。计时从导航开始至 24 个按钮完成第一次同步布局。预热 5 轮，按轮次轮换顺序，各取 50 次，原始毫秒值写入 `packs/timings.json`。放大样本只是以不同的键重复 8 个值，未估计全部翻译的压缩率。
- `width.cjs` 只复现四步向导最后一屏的底栏，图标用同尺寸空位，打印两侧按钮到步骤点的几何间距（CSS px）。负数表示相交，尚未扣除额外触控区。
