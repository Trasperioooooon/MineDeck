"""Mac 图标的草图：用现有的像素画画出几版应用图标和菜单栏图标，给 mac-icon.html 用。
用法（仓库根目录）：python design-system/redesign/mac-icon.py <输出文件夹>。需要 Pillow。
草图页里的应用图标不是这里直接写出的图，是把它们做成 .app 以后系统显示的样子，办法见草图说明。

应用图标的画布照系统的图标模板：1024 里一块 824 的圆角底板，四周留 100，投影画在留白里。
底板在每个尺寸里都要恰好是画布的 824/1024（64 里是 51.5，不能凑成 52）：macOS 27.3 上实测，差一点点系统就当它
不合规矩，另外套一块灰底。像素画逐尺寸重画，每格都是整数个像素，不拿大图缩小。"""
import os
import re
import sys

from PIL import Image, ImageDraw, ImageFilter

ROOT = os.path.abspath(os.path.join(os.path.dirname(__file__), "..", ".."))
SIZES = (16, 32, 64, 128, 256, 512, 1024)

# 系统的连续圆角（SwiftUI RoundedRectangle，.continuous，824 见方、圆角 185.4）导出的路径
PLATE = ("M824 412.00L824 540.59C824 622.19 824 663 810.11 706.92C792.66 754.88 754.88 792.66 706.92 810.11C663 824 "
         "622.19 824 540.59 824.00L283.41 824.00C201.81 824 161 824 117.08 810.11C69.12 792.66 31.34 754.88 13.89 "
         "706.92C0 663 0 622.19 0 540.59L0 283.41C0 201.81 0 161 13.89 117.08C31.34 69.12 69.12 31.34 117.08 13.89C161 0 "
         "201.81 0 283.41 0.00L540.59 0.00C622.19 0 663 0 706.92 13.89C754.88 31.34 792.66 69.12 810.11 117.08C824 161 "
         "824 201.81 824 283.41Z")

# 现有图标的颜色（assets/icon.ico）
RIM, GRASS, SPOT, LEFT_G, RIGHT_G = "#5b7b31", "#6cbf3a", "#a6e05a", "#4c9a2c", "#3a7a22"
EDGE_L, EDGE_R, BODY_L, BODY_R, MID = "#282d34", "#1d2127", "#4a5260", "#363c47", "#434b58"
SLOT, VENT, LED, AMBER = "#1a1e24", "#272c34", "#8dff6a", "#ffcc4d"


def rgb(h, a=255):
    return tuple(int(h[i:i + 2], 16) for i in (1, 3, 5)) + (a,)


def flatten(path):
    """把上面的路径拆成多边形顶点。"""
    pts, cur = [], None
    for cmd, nums in re.findall(r"([MLC])([^MLCZ]*)", path):
        v = [float(x) for x in nums.split()]
        p = list(zip(v[::2], v[1::2]))
        if cmd in "ML":
            cur = p[0]
            pts.append(cur)
        else:
            a, b, c, d = cur, *p
            for i in range(1, 33):
                t = i / 32
                pts.append(tuple((1 - t) ** 3 * a[k] + 3 * (1 - t) ** 2 * t * b[k] + 3 * (1 - t) * t * t * c[k] + t ** 3 * d[k] for k in (0, 1)))
            cur = d
    return pts


def mask(size, plate, inset=0.0):
    """size 见方的画布正中，边长 plate 的圆角底板；inset 往里收。8 倍放大画完再缩，边缘平滑。"""
    k = 8 if size <= 256 else 4
    im = Image.new("L", (size * k, size * k))
    side = (plate - 2 * inset) * k
    off = (size * k - side) / 2
    ImageDraw.Draw(im).polygon([(x / 824 * side + off, y / 824 * side + off) for x, y in flatten(PLATE)], fill=255)
    return im.resize((size, size), Image.LANCZOS)


def gradient(size, top, bottom, y0, y1):
    im = Image.new("RGBA", (1, size))
    a, b = rgb(top), rgb(bottom)
    for y in range(size):
        t = min(1, max(0, (y - y0) / max(1, y1 - y0)))
        im.putpixel((0, y), tuple(round(a[i] + (b[i] - a[i]) * t) for i in range(4)))
    return im.resize((size, size))


def ico(n):
    im = Image.open(os.path.join(ROOT, "assets", "icon.ico"))
    im.size = (n, n)
    return im.convert("RGBA")


def cube(n):
    """n 格见方的体素机柜。16、24、32 用现有的原稿，别的照 32 那一档的画法重画（n 是 4 的倍数）。"""
    if n in (16, 24, 32):
        return ico(n)
    im = Image.new("RGBA", (n, n))
    px = im.load()
    q, h = n // 4, n // 2
    thick = max(1, round(n / 16))
    for x in range(n):
        left = x < h
        u = x if left else n - 1 - x          # 离外边几格
        top = q - (u + 1) // 2                # 顶面的上沿
        front = q + (u + 1) // 2              # 顶面的下沿，草从这里往下垂
        low = 3 * q - 1 + (u + 1) // 2        # 侧面的下沿
        for y in range(n):
            if u == 0:
                if q <= y < 3 * q:
                    px[x, y] = rgb(EDGE_L if left else EDGE_R)
            elif top <= y <= low:
                if y == top:
                    c = RIM
                elif y < front:
                    c = GRASS
                elif y < front + thick:
                    c = LEFT_G if left else RIGHT_G
                elif y == low:
                    c = EDGE_L if left else EDGE_R
                else:
                    c = (BODY_L if left else BODY_R) if u < h - 1 or left else MID
                px[x, y] = rgb(c)

    # 侧面的斜线每两格降一行：从单数格起算的两格在同一行，指示灯和散热孔都从单数格开始，才是方的、平的
    def drop(u):
        return q + (u + 1) // 2

    def bar(v, t, u1, led, colour):
        for u in range(2, u1 + 1):
            for d in range(t):
                px[u, drop(u) + v + d] = rgb(colour if led <= u < led + 2 else SLOT)

    def vents(rows, u1):
        for v in rows:
            for u in range(3, u1 + 1):
                if ((u + 1) // 2 + v // 2) % 2 == 0:
                    px[n - 1 - u, drop(u) + v] = rgb(VENT)

    def drips(left, right):
        for side, cols in ((LEFT_G, left), (RIGHT_G, right)):
            for u, deep in cols:
                for d in range(deep):
                    px[u if side == LEFT_G else n - 1 - u, drop(u) + thick + d] = rgb(side)

    if n == 40:
        for x, y, c in ((20, 5, SPOT), (15, 8, LEFT_G), (26, 9, LEFT_G), (9, 11, LEFT_G), (24, 13, SPOT), (30, 11, LEFT_G), (18, 15, LEFT_G)):
            px[x, y] = rgb(c)
        drips(((11, 2), (12, 1)), ((13, 1), (14, 2)))
        bar(6, 2, 17, 13, LED)
        bar(11, 2, 17, 13, AMBER)
        vents(range(6, 16, 2), 16)
    elif n == 20:
        drips(((5, 1),), ((7, 1),))
        bar(3, 1, 8, 5, LED)
        bar(6, 1, 8, 5, AMBER)
        vents((3, 5, 7), 8)
    elif n == 8:
        px[2, 5] = rgb(LED)
    return im


def tile(cells):
    """方案 B：整块底板就是一块「机柜草方块」的正面，cells 格见方（16 给大尺寸，13 给小尺寸）。"""
    n = cells
    im = Image.new("RGBA", (n, n), rgb(BODY_L))
    px = im.load()
    drip = {16: (4, 4, 5, 4, 3, 4, 4, 6, 5, 4, 4, 5, 4, 3, 4, 4), 13: (3, 4, 3, 3, 4, 5, 4, 3, 3, 4, 3, 4, 3)}[n]
    for x in range(n):
        for y in range(n):
            if y < drip[x]:
                px[x, y] = rgb(LEFT_G if y == drip[x] - 1 else GRASS)
            elif y == n - 1:
                px[x, y] = rgb(EDGE_L)
            elif y == drip[x] or x == n - 1:   # 草檐底下的一格阴影，和右边的暗面
                px[x, y] = rgb(BODY_R)
    spots = {16: ((2, 1), (9, 2), (13, 1)), 13: ((2, 1), (9, 1))}[n]
    for x, y in spots:
        px[x, y] = rgb(SPOT)
    for x, y in {16: ((6, 1), (11, 2), (4, 2)), 13: ((6, 1), (4, 0))}[n]:
        px[x, y] = rgb(LEFT_G)

    def unit(y, t, led):
        for x in range(2, n - 2):
            for d in range(t):
                px[x, y + d] = rgb(SLOT)
        for x in range(n - 5, n - 3):
            for d in range(t):
                px[x, y + d] = rgb(led)

    if n == 16:
        unit(7, 2, LED)
        unit(11, 2, AMBER)
    else:
        unit(6, 2, LED)
        unit(9, 2, AMBER)
    return im


def shadow(size, m, dy, blur, alpha):
    a = Image.new("L", (size, size))
    a.paste(m, (0, dy))
    a = a.filter(ImageFilter.GaussianBlur(blur)).point(lambda v: round(v * alpha))
    im = Image.new("RGBA", (size, size), (0, 0, 0, 0))
    im.putalpha(a)
    return im


def rim(size, plate, top, bottom):
    """底板边上一圈细高光：上边亮、下边暗，1024 时约 3 像素。"""
    w = max(0.75, 3 * size / 1024)
    ring = Image.new("L", (size, size))
    outer, inner = mask(size, plate), mask(size, plate, w)
    ring = Image.eval(outer, lambda v: v)
    o, i, r = outer.load(), inner.load(), ring.load()
    for y in range(size):
        for x in range(size):
            if o[x, y]:
                r[x, y] = max(0, o[x, y] - i[x, y])
    g = Image.new("RGBA", (1, size))
    for y in range(size):
        t = y / size
        a, b = top, bottom
        g.putpixel((0, y), tuple(round(a[k] + (b[k] - a[k]) * t) for k in range(4)))
    g = g.resize((size, size))
    g.putalpha(Image.composite(g.getchannel("A"), Image.new("L", (size, size)), ring))
    return g


# 每个尺寸：方案 A 的方块（几格、每格几像素）、方案 B 的格子（几格、每格几像素）
SPEC = {
    1024: (32, 20, 16, 52),
    512: (32, 10, 16, 26),
    256: (32, 5, 16, 13),
    128: (40, 2, 13, 8),
    64: (40, 1, 13, 4),
    32: (20, 1, 13, 2),
    16: (8, 1, 13, 1),
}
PLATES = {
    "a-light": ("#fbf8f0", "#e4ddcb", (255, 255, 255, 200), (120, 104, 70, 50), 0.30),
    "a-sky": ("#d9eefc", "#8fc4ee", (255, 255, 255, 200), (20, 60, 100, 50), 0.32),
    "a-dark": ("#3a4943", "#161d19", (255, 255, 255, 55), (0, 0, 0, 100), 0.55),
}


def on_plate(size, art, cell, top, bottom, hi, lo, ground):
    plate = 824 * size / 1024
    m = mask(size, plate)
    y0 = (size - plate) / 2
    im = Image.new("RGBA", (size, size), (0, 0, 0, 0))
    if size >= 128:
        im.alpha_composite(shadow(size, m, round(size * 10 / 1024), size * 10 / 1024, 0.30))
    body = gradient(size, top, bottom, y0, y0 + plate)
    big = art.resize((art.width * cell, art.height * cell), Image.NEAREST)
    x, y = (size - big.width) // 2, (size - big.height) // 2
    if ground and size >= 64:
        cast = Image.new("L", (size, size))
        cast.paste(big.getchannel("A"), (x, y))
        body.alpha_composite(shadow(size, cast, round(size * 22 / 1024), size * 20 / 1024, ground))
    body.alpha_composite(big, (max(0, x), max(0, y)), (max(0, -x), max(0, -y)))
    body.putalpha(m)
    im.alpha_composite(body)
    if size >= 64:
        im.alpha_composite(rim(size, plate, hi, lo))
    return im


def icon(kind, size):
    n, cell, bn, bcell = SPEC[size]
    if kind == "c":
        n, cell = {1024: (32, 28), 512: (32, 14), 256: (32, 7), 128: (32, 3), 64: (32, 1), 32: (24, 1), 16: (16, 1)}[size]
        if size == 64:
            n, cell = 24, 2
        im = Image.new("RGBA", (size, size), (0, 0, 0, 0))
        a = cube(n).resize((n * cell, n * cell), Image.NEAREST)
        im.alpha_composite(a, ((size - a.width) // 2, (size - a.height) // 2))
        return im
    if kind == "b":
        return on_plate(size, tile(bn), bcell, BODY_L, BODY_L, (255, 255, 255, 110), (0, 0, 0, 90), 0)
    return on_plate(size, cube(n), cell, *PLATES[kind])


# ---- 菜单栏图标：18×18 点的模板图，只有透明度有用，颜色由系统按菜单栏的深浅上 ----

def ink(size, draw):
    """在 18×18 的坐标里画，放大 16 倍画完再缩到 size 像素。draw(poly, line)：透明度 0 到 1，后画的盖住先画的。"""
    k = 16
    im = Image.new("L", (size * k, size * k))
    d, u = ImageDraw.Draw(im), size * k / 18
    p = lambda pts: [(x * u, y * u) for x, y in pts]

    def line(pts, w):
        d.line(p(pts), fill=255, width=round(w * u), joint="curve")
        for x, y in p(pts):
            r = w * u / 2
            d.ellipse((x - r, y - r, x + r, y + r), fill=255)
    draw(lambda pts, a: d.polygon(p(pts), fill=round(a * 255)), line)
    out = Image.new("RGBA", (size, size), (0, 0, 0, 0))
    out.putalpha(im.resize((size, size), Image.LANCZOS))
    return out


def bar_line(size):
    """一：线框方块。"""
    def draw(poly, line):
        hexa = [(9, 1.7), (15.6, 5.3), (15.6, 12.7), (9, 16.3), (2.4, 12.7), (2.4, 5.3), (9, 1.7)]
        line(hexa, 1.3)
        line([(2.4, 5.3), (9, 8.9), (15.6, 5.3)], 1.3)
        line([(9, 8.9), (9, 16.3)], 1.3)
    return ink(size, draw)


def bar_solid(size):
    """二：三个实心面，中间留缝，左面开两道机柜槽。"""
    def draw(poly, line):
        poly([(9, 1.2), (15.9, 4.85), (9, 8.5), (2.1, 4.85)], 1)
        left = lambda x, y: (2.1 + x * 6.2, 6.35 + y * 6.9 + x * 3.28)
        right = lambda x, y: (15.9 - x * 6.2, 6.35 + y * 6.9 + x * 3.28)
        poly([left(0, 0), left(1, 0), left(1, 1), left(0, 1)], 1)
        poly([right(0, 0), right(1, 0), right(1, 1), right(0, 1)], 1)
        for y in (0.24, 0.57):
            poly([left(0.18, y), left(0.82, y), left(0.82, y + 0.19), left(0.18, y + 0.19)], 0)
    return ink(size, draw)


def bar_pixel(size):
    """三：像素方块，直接由 16 格的原稿换成透明度：顶面最实，左面次之，右面最浅，槽是空的，指示灯最实。"""
    tone = {RIM: 1, GRASS: 1, LEFT_G: 1, RIGHT_G: 1, SPOT: 1, LED: 1, AMBER: 1, SLOT: 0,
            EDGE_L: 0.62, BODY_L: 0.62, MID: 0.62, EDGE_R: 0.36, BODY_R: 0.36, VENT: 0.36}
    src, k = ico(16), size // 18
    out = Image.new("RGBA", (18, 18), (0, 0, 0, 0))
    for y in range(16):
        for x in range(16):
            r, g, b, a = src.getpixel((x, y))
            if a:
                out.putpixel((x + 1, y + 1), (0, 0, 0, round(255 * tone.get("#%02x%02x%02x" % (r, g, b), 0.62 if x < 8 else 0.36))))
    return out.resize((18 * k, 18 * k), Image.NEAREST)


BARS = {"line": bar_line, "solid": bar_solid, "pixel": bar_pixel}
KINDS = ("a-light", "a-dark", "a-sky", "b", "c")


def main():
    if len(sys.argv) != 2:
        raise SystemExit("用法：python design-system/redesign/mac-icon.py <输出文件夹>")
    out = sys.argv[1]
    os.makedirs(out, exist_ok=True)
    for kind in KINDS:
        for size in SIZES:
            icon(kind, size).save(os.path.join(out, f"{kind}-{size}.png"), optimize=True)
    for name, draw in BARS.items():
        for size in (18, 36, 180):
            draw(size).save(os.path.join(out, f"bar-{name}-{size}.png"), optimize=True)
    print("写到", out)


if __name__ == "__main__":
    main()
