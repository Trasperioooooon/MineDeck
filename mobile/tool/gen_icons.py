"""用定稿的应用图标画法生成手机端图标，写进 android/ 和 ios/。

机柜、底板颜色和单色图形都取自 tools/mac-icon/draw.py，与 Mac 版是同一个标志。
手机系统自己裁切外形，所以这里不画圆角底板，只有 Android 8 以前的旧图标例外。
像素画逐尺寸重画，每格都是整数个像素。在 mobile/ 下运行，需要 Pillow。
"""

import importlib.util
import json
from pathlib import Path

from PIL import Image

MOBILE = Path(__file__).resolve().parents[1]
RES = MOBILE / "android/app/src/main/res"
IOS = MOBILE / "ios/Runner/Assets.xcassets/AppIcon.appiconset"
spec = importlib.util.spec_from_file_location("draw", MOBILE.parent / "tools/mac-icon/draw.py")
draw = importlib.util.module_from_spec(spec)
spec.loader.exec_module(draw)
TOP, BOTTOM, HI, LO, GROUND = draw.PLATE_LIGHT
DENSITY = {"mdpi": 1, "hdpi": 1.5, "xhdpi": 2, "xxhdpi": 3, "xxxhdpi": 4}


def fit(target):
    """最接近目标边长的画法：几格、每格几像素。一样近时取格数多的。"""
    options = [(n, c) for n in (16, 20, 24, 32, 40) for c in range(1, 64)]
    return min(options, key=lambda o: (abs(o[0] * o[1] - target), -o[0]))


def cube(size, target):
    """透明底上的机柜，带投影。"""
    n, cell = fit(target)
    art = draw.cube(n).resize((n * cell, n * cell), Image.NEAREST)
    at = (size - art.width) // 2
    im = Image.new("RGBA", (size, size), (0, 0, 0, 0))
    if size >= 64:
        cast = Image.new("L", (size, size))
        cast.paste(art.getchannel("A"), (at, at))
        im.alpha_composite(draw.shadow(size, cast, round(size * 22 / 1024), size * 20 / 1024, GROUND))
    im.alpha_composite(art, (at, at))
    return im


def save(image, path):
    path.parent.mkdir(parents=True, exist_ok=True)
    image.save(path, optimize=True)


def android():
    for name, scale in DENSITY.items():
        folder = RES / f"mipmap-{name}"
        # 自适应图标的画布是 108，系统最多裁到中间 66 的圆，机柜取 58
        save(cube(round(108 * scale), 58 * scale), folder / "ic_launcher_foreground.png")
        size = round(48 * scale)
        n, cell = fit(size * 0.62)
        save(draw.on_plate(size, draw.cube(n), cell, TOP, BOTTOM, HI, LO, GROUND), folder / "ic_launcher.png")
    left = lambda x, y: (2.1 + x * 6.2, 6.35 + y * 6.9 + x * 3.28)
    right = lambda x, y: (15.9 - x * 6.2, 6.35 + y * 6.9 + x * 3.28)
    face = lambda f: [f(0, 0), f(1, 0), f(1, 1), f(0, 1)]
    slot = lambda y: [left(0.18, y), left(0.82, y), left(0.82, y + 0.19), left(0.18, y + 0.19)]
    shapes = [[(9, 1.2), (15.9, 4.85), (9, 8.5), (2.1, 4.85)], face(left), slot(0.24), slot(0.57), face(right)]
    path = "".join("M" + "L".join(f"{x:.2f},{y:.2f}" for x, y in s) + "Z" for s in shapes)
    # 通知栏用 18 的原尺寸，主题图标放进自适应图标的安全区
    for name, view, shift in (("ic_stat_host", 18, 0), ("ic_launcher_mono", 34, 8)):
        (RES / "drawable" / f"{name}.xml").write_text(f"""<!-- 由 tool/gen_icons.py 生成，图形与 Mac 菜单栏图标相同 -->
<vector xmlns:android="http://schemas.android.com/apk/res/android"
    android:width="{24 if view == 18 else 108}dp" android:height="{24 if view == 18 else 108}dp"
    android:viewportWidth="{view}" android:viewportHeight="{view}">
    <group android:translateX="{shift}" android:translateY="{shift}">
        <path android:fillColor="#FFFFFFFF" android:fillType="evenOdd"
            android:pathData="{path}"/>
    </group>
</vector>
""", encoding="utf-8", newline="\n")
    (RES / "drawable/ic_launcher_background.xml").write_text(f"""<!-- 由 tool/gen_icons.py 生成 -->
<shape xmlns:android="http://schemas.android.com/apk/res/android">
    <gradient android:angle="270" android:startColor="{TOP}" android:endColor="{BOTTOM}"/>
</shape>
""", encoding="utf-8", newline="\n")


def ios():
    for item in json.loads((IOS / "Contents.json").read_text(encoding="utf-8"))["images"]:
        size = round(float(item["size"].split("x")[0]) * float(item["scale"][0]))
        im = draw.gradient(size, TOP, BOTTOM, 0, size)
        im.alpha_composite(cube(size, size * 0.66))
        save(im.convert("RGB"), IOS / item["filename"])  # App Store 不接受带透明通道的图标


if __name__ == "__main__":
    android()
    ios()
