"""从程序界面的配色、图标和字体生成手机端的外观资源。

来源只有一份：internal/web/ui/ 下的 themes.css、styles/tokens.css、js/lib/icons.js 和 fonts/。
那边改了以后，在 mobile/ 下重新运行本脚本并提交结果。--check 只核对，不写文件。
需要 Python 3.12，fonttools 和 brotli 的版本见 tools/fonts/requirements.txt。
"""

import argparse
import io
import re
import sys
from pathlib import Path

from fontTools.pens.recordingPen import RecordingPen
from fontTools.svgLib.path import parse_path
from fontTools.ttLib import TTFont
from fontTools.varLib import instancer

MOBILE = Path(__file__).resolve().parents[1]
UI = MOBILE.parent / "internal" / "web" / "ui"
LOOK = MOBILE / "lib" / "src" / "kit"
NOTE = "// 由 tool/gen_look.py 从 internal/web/ui 生成，不手改。\n// dart format off\n"

SCHEMES = ["craft", "fluent", "github", "graphite", "nord", "catppuccin", "solarized"]
TOKENS = """bg surface surface-2 overlay control field border border-strong text muted faint accent accent-text
accent-solid on-accent accent-subtle success success-text success-subtle warning warning-text warning-subtle
danger danger-text danger-subtle danger-solid on-danger term-bg term-fg term-cmd term-warn term-err""".split()
ICONS = """archive arrowLeft arrowUp bolt check chevronDown chevronRight clock cloud console copy doc folder gear
globe info key link lock map monitor more package palette pencil phone play player plug plus refresh server share
shield stop textSize trash upload warn wifi x""".split()


def camel(name):
    head, *rest = name.split("-")
    return head + "".join(part.capitalize() for part in rest)


def argb(value):
    value = value.strip()
    if value.startswith("#"):
        value = value[1:]
        if len(value) == 3:
            value = "".join(c * 2 for c in value)
        return f"0xff{value.lower()}"
    r, g, b, *a = [float(x) for x in re.findall(r"[\d.]+", value)]
    alpha = round((a[0] if a else 1) * 255)
    return f"0x{alpha:02x}{int(r):02x}{int(g):02x}{int(b):02x}"


def palettes():
    css = (UI / "themes.css").read_text(encoding="utf-8")
    blocks = {}
    for m in re.finditer(r'\[data-scheme="(\w+)"\]\[data-theme="(\w+)"\]\s*\{([^}]*)\}', css):
        values = dict(re.findall(r"--([\w-]+):\s*([^;]+);", m[3]))
        if "surface" in values:
            blocks[m[1], m[2]] = values
    out = [NOTE, "import 'package:flutter/painting.dart';\n\nimport 'skin.dart';\n\n",
           "/// 每套配色依次是浅色和深色。\nconst skins = <String, (Skin, Skin)>{\n"]
    for scheme in SCHEMES:
        out.append(f"  '{scheme}': (\n")
        for theme in ("light", "dark"):
            values = blocks[scheme, theme]
            shadow = " ".join(values["shadow-rgb"].split())
            r, g, b = [int(x) for x in shadow.split()]
            out.append(f"    Skin(\n      dark: {'true' if theme == 'dark' else 'false'},\n")
            out.extend(f"      {camel(t)}: Color({argb(values[t])}),\n" for t in TOKENS)
            out.append(f"      shadow: Color(0xff{r:02x}{g:02x}{b:02x}),\n    ),\n")
        out.append("  ),\n")
    out.append("};\n\n")
    tokens = (UI / "styles" / "tokens.css").read_text(encoding="utf-8")
    cores = re.findall(r"--cover-(\w+): color-mix\(in srgb, (#\w{6}) 30%", tokens)
    out.append("/// 各核心的基色，封面和头像都从它混出来。\nconst coreHues = <String, Color>{\n")
    out.extend(f"  '{name}': Color({argb(hue)}),\n" for name, hue in cores)
    out.append("};\n")
    return "".join(out)


def number(value):
    return f"{value:.2f}".rstrip("0").rstrip(".") if value else "0"


def commands(d):
    pen = RecordingPen()
    parse_path(d, pen)
    out = []
    for op, args in pen.value:
        flat = " ".join(number(v) for point in args for v in point)
        if op == "qCurveTo":
            raise ValueError("图标里出现二次曲线，需要先换算")
        out.append({"moveTo": "M", "lineTo": "L", "curveTo": "C", "closePath": "Z", "endPath": ""}[op] + flat)
    return "".join(out)


def shapes(svg):
    """把一枚图标拆成描边和填充两类路径，圆和圆角矩形先换成路径。"""
    for tag, body in re.findall(r"<(path|circle|rect)([^>]*?)/>", svg):
        a = dict(re.findall(r'([\w-]+)="([^"]*)"', body))
        if tag == "circle":
            x, y, r = (float(a[k]) for k in ("cx", "cy", "r"))
            d = f"M{x - r} {y}A{r} {r} 0 1 1 {x + r} {y}A{r} {r} 0 1 1 {x - r} {y}Z"
        elif tag == "rect":
            x, y, w, h = (float(a[k]) for k in ("x", "y", "width", "height"))
            r = float(a.get("rx", 0))
            d = (f"M{x + r} {y}H{x + w - r}A{r} {r} 0 0 1 {x + w} {y + r}V{y + h - r}A{r} {r} 0 0 1 {x + w - r} {y + h}"
                 f"H{x + r}A{r} {r} 0 0 1 {x} {y + h - r}V{y + r}A{r} {r} 0 0 1 {x + r} {y}Z")
        else:
            d = a["d"]
        filled = a.get("fill") == "currentColor"
        if filled:
            yield "f", commands(d)
        if a.get("stroke") != "none":
            yield ("d" if a.get("stroke-width") else "s"), commands(d)


def icons():
    source = (UI / "js" / "lib" / "icons.js").read_text(encoding="utf-8")
    out = [NOTE, "/// 16 × 16 网格上的图标。s 描边，d 加粗的点，f 填充。路径只含绝对坐标的 M、L、C、Z。\n",
           "const iconShapes = <String, List<(String, String)>>{\n"]
    for name in ICONS:
        m = re.search(rf"^\s*{name}:\s*'(.*?)',?\s*(?://.*)?$", source, re.M)
        if not m:
            raise ValueError(f"icons.js 里没有 {name}")
        out.append(f"  '{name}': [\n")
        out.extend(f"    ('{kind}', '{path}'),\n" for kind, path in shapes(m[1]))
        out.append("  ],\n")
    out.append("};\n")
    return "".join(out)


def fonts():
    for source, family in (("Geist-latin.woff2", "Geist"), ("GeistMono-latin.woff2", "GeistMono")):
        for weight in (400, 500, 600):
            # 不重写时间戳，同样的输入得到同样的文件
            font = TTFont(UI / "fonts" / source, recalcTimestamp=False)
            font = instancer.instantiateVariableFont(font, {"wght": weight})
            font.flavor = None
            buffer = io.BytesIO()
            font.save(buffer)
            yield MOBILE / "assets" / "fonts" / f"{family}-{weight}.ttf", buffer.getvalue()
    yield MOBILE / "assets" / "fonts" / "OFL.txt", (UI / "fonts" / "OFL-Geist.txt").read_bytes()


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--check", action="store_true")
    args = parser.parse_args()
    files = {LOOK / "palettes.dart": palettes().encode(), LOOK / "icon_shapes.dart": icons().encode(), **dict(fonts())}
    stale = [p for p, data in files.items()
             if not p.exists() or p.read_bytes().replace(b"\r\n", b"\n") != data.replace(b"\r\n", b"\n")]
    if args.check:
        for path in stale:
            print("需要重新生成", path.relative_to(MOBILE))
        sys.exit(1 if stale else 0)
    for path in stale:
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_bytes(files[path])
        print("已写出", path.relative_to(MOBILE), len(files[path]))


if __name__ == "__main__":
    main()
