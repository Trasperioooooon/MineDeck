// 16×16 核心像素头像（由草图 design-system/redesign/pixel16.js 改写为独立 ES module，不依赖外部模块）：
// - 每个物体最外一圈为描边（物体自身最深色），画在形状内部；
// - 光源从左上来：描边内侧左上提亮、右下压暗，中间为本色；
// - 方块类（原版草方块、Purpur 紫珀块、未知核心圆石）统一画成斜视角立方体；
// - avatar() 输出带 data-core 的瓦片，配色走样式表 token，不写内联样式。

const N = 16;

const inb = (x, y) => x >= 0 && y >= 0 && x < N && y < N;

function pip(px, py, pts) {
  let inside = false;
  for (let i = 0, j = pts.length - 1; i < pts.length; j = i++) {
    const [xi, yi] = pts[i];
    const [xj, yj] = pts[j];
    if ((yi > py) !== (yj > py) && px < ((xj - xi) * (py - yi)) / (yj - yi) + xi) {
      inside = !inside;
    }
  }
  return inside;
}

// 形状函数：按像素中心 (x + 0.5, y + 0.5) 判定是否在图形内
const S = {
  rect: (x0, y0, x1, y1) => (x, y) => x >= x0 && x <= x1 && y >= y0 && y <= y1,
  circle: (cx, cy, r) => (x, y) => (x + 0.5 - cx) ** 2 + (y + 0.5 - cy) ** 2 <= r * r,
  poly: pts => (x, y) => pip(x + 0.5, y + 0.5, pts),
  or: (...fs) => (x, y) => fs.some(g => g(x, y)),
  and: (...fs) => (x, y) => fs.every(g => g(x, y)),
  not: f => (x, y) => !f(x, y),
  rows: t => (x, y) => !!t[y] && x >= t[y][0] && x <= t[y][1],
  leaf: (cx, cy, dx, dy, a, b, p = 0.8) => {
    const l = Math.hypot(dx, dy);
    const ux = dx / l;
    const uy = dy / l;
    return (x, y) => {
      const px = x + 0.5 - cx;
      const py = y + 0.5 - cy;
      const u = px * ux + py * uy;
      const v = -px * uy + py * ux;
      return Math.abs(u) <= a && Math.abs(v) <= b * Math.pow(Math.max(0, 1 - (u / a) ** 2), p);
    };
  },
};

function hash(x, y, s = 0) {
  let h = (x * 374761393 + y * 668265263 + s * 982451653) >>> 0;
  h = Math.imul(h ^ (h >>> 13), 1274126177) >>> 0;
  return (h ^ (h >>> 16)) >>> 0;
}

const pick = (arr, x, y, s) => arr[hash(x, y, s) % arr.length];
const makeGrid = () => Array.from({ length: N }, () => Array(N).fill(null));

function obj(g, f, c) {
  const inside = (x, y) => inb(x, y) && f(x, y);
  const edge = (x, y) => inside(x, y) && (!inside(x - 1, y) || !inside(x + 1, y) || !inside(x, y - 1) || !inside(x, y + 1));
  for (let y = 0; y < N; y++) {
    for (let x = 0; x < N; x++) {
      if (!inside(x, y)) continue;
      let col = c.base;
      let ring = "base";
      if (edge(x, y)) {
        col = c.o;
        ring = "o";
      } else if (c.light && (edge(x, y - 1) || edge(x - 1, y))) {
        col = c.light;
        ring = "light";
      } else if (c.dark && (edge(x, y + 1) || edge(x + 1, y))) {
        col = c.dark;
        ring = "dark";
      }
      if (c.tex && ring !== "o") {
        const t = c.tex(x, y, ring);
        if (t) col = t;
      }
      g[y][x] = col;
    }
  }
}

function fill(g, f, col) {
  for (let y = 0; y < N; y++) {
    for (let x = 0; x < N; x++) {
      if (f(x, y)) g[y][x] = typeof col === "function" ? col(x, y) : col;
    }
  }
}

function dot(g, list, col) {
  for (const [x, y] of list) {
    if (inb(x, y)) g[y][x] = col;
  }
}

function cube(g, faces, o) {
  const dx = x => (x < 8 ? 7 - x : x - 8);
  const topRow = x => Math.floor(dx(x) / 2);
  const botRow = x => 7 - Math.floor(dx(x) / 2);
  const top = (x, y) => inb(x, y) && y >= topRow(x) && y <= botRow(x);
  const side = (x, y) => inb(x, y) && y > botRow(x) && y <= botRow(x) + 7;
  const all = (x, y) => top(x, y) || side(x, y);
  for (let y = 0; y < N; y++) {
    for (let x = 0; x < N; x++) {
      if (!all(x, y)) continue;
      const v = y - botRow(x) - 1;
      let col;
      if (!all(x - 1, y) || !all(x + 1, y) || !all(x, y - 1) || !all(x, y + 1)) {
        col = o;
      } else if (top(x, y)) {
        col = side(x, y + 1) && faces.topEdge ? faces.topEdge : faces.top(x, y);
      } else {
        col = x < 8 ? faces.left(x, v) : faces.right(x, v);
      }
      g[y][x] = col;
    }
  }
}

const METAL = { o: "#1e232a", light: "#cfd6de", base: "#8f99a6", dark: "#5c6470" };

function anvil(g, dy) {
  const m = S.or(
    S.poly([[0.5, 3 + dy], [15.5, 3 + dy], [15.5, 6 + dy], [4, 6 + dy], [2, 5 + dy]]),
    S.rect(6, 6 + dy, 10, 8 + dy),
    S.rect(5, 9 + dy, 11, 9 + dy),
    S.rect(3, 10 + dy, 13, 11 + dy),
    S.rect(2, 12 + dy, 14, 13 + dy),
  );
  obj(g, m, METAL);
}

const DRAW = {
  // 原版：草方块
  vanilla: g => cube(g, {
    top: (x, y) => pick(["#6cbf3a", "#6cbf3a", "#6cbf3a", "#7fcd48", "#5aa832", "#8fd65a"], x, y, 1),
    topEdge: "#8fd65a",
    left: (x, v) => (v <= 1 || (v === 2 && hash(x, 0, 3) % 2 === 0)
      ? pick(["#5eaa34", "#5eaa34", "#4c9a2c"], x, v, 2)
      : pick(["#93613a", "#93613a", "#93613a", "#a8754a", "#6f4727"], x, v, 4)),
    right: (x, v) => (v <= 1 || (v === 2 && hash(x, 0, 5) % 2 === 0)
      ? pick(["#4a922b", "#4a922b", "#3f8524"], x, v, 6)
      : pick(["#7a5030", "#7a5030", "#7a5030", "#8d6038", "#5a3a20"], x, v, 7)),
  }, "#1f1a12"),

  // Paper：纸飞机
  paper: g => {
    const up = S.poly([[0.3, 7.4], [15.7, 0.3], [6.5, 10.2]]);
    const low = S.poly([[6.5, 10.2], [15.7, 0.3], [9.2, 15.7]]);
    const under = S.poly([[0.3, 7.4], [6.5, 10.2], [4.2, 13.2]]);
    const all = (x, y) => inb(x, y) && (up(x, y) || low(x, y) || under(x, y));
    const edge = (x, y) => all(x, y) && (!all(x - 1, y) || !all(x + 1, y) || !all(x, y - 1) || !all(x, y + 1));
    for (let y = 0; y < N; y++) {
      for (let x = 0; x < N; x++) {
        if (!all(x, y)) continue;
        g[y][x] = edge(x, y)
          ? "#2c3346"
          : up(x, y)
            ? (edge(x, y - 1) || edge(x - 1, y) ? "#ffffff" : "#eef2f9")
            : low(x, y) ? "#bfc9dc" : "#8793ad";
      }
    }
  },

  // Purpur：紫珀块
  purpur: g => cube(g, {
    top: (x, y) => (Math.abs((y + 0.5 - 4) - (x + 0.5 - 8) / 2) < 0.5 || Math.abs((y + 0.5 - 4) + (x + 0.5 - 8) / 2) < 0.5
      ? "#b48fd6"
      : pick(["#dcc4f1", "#dcc4f1", "#dcc4f1", "#e6d3f6"], x, y, 8)),
    topEdge: "#f1e5fb",
    left: (x, v) => ((v === 3 || x === 3) ? "#6b4590" : pick(["#9b6cc0", "#9b6cc0", "#a476c7"], x, v, 9)),
    right: (x, v) => ((v === 3 || x === 12) ? "#3f2459" : pick(["#5e3a80", "#5e3a80", "#664287"], x, v, 10)),
  }, "#24162f"),

  // Leaves：叶片
  leaves: g => {
    const lf = S.leaf(8.3, 7.5, 1, -1, 7.4, 3.4, 0.75);
    obj(g, lf, {
      o: "#1c4a24",
      light: "#8fdc7e",
      base: "#55b55c",
      dark: "#3b8f45",
      tex: (x, y, ring) => {
        const px = x + 0.5 - 8.3;
        const py = y + 0.5 - 7.5;
        const u = (px - py) / Math.SQRT2;
        const v = (px + py) / Math.SQRT2;
        if (Math.abs(v) < 0.6 && u > -6.2 && u < 5.8) return "#2f7a38";
        if (ring === "base" && Math.abs(v) >= 1 && Math.abs(v) <= 2.3 && Math.abs((((u - Math.abs(v)) % 3) + 3) % 3 - 1.5) < 0.55) {
          return "#46a24f";
        }
        return null;
      },
    });
    dot(g, [[2, 13], [1, 14]], "#1c4a24");
  },

  // Folia：盆栽树苗
  folia: g => {
    obj(g, S.poly([[3.6, 11], [12.4, 11], [11.2, 15.6], [4.8, 15.6]]), {
      o: "#4a2416", light: "#e0905f", base: "#b9683e", dark: "#8a4628",
    });
    dot(g, [[5, 12], [6, 12], [7, 12], [8, 12], [9, 12], [10, 12]], "#5a3a20");
    fill(g, S.rect(7, 7, 7, 11), "#6aa83f");
    fill(g, S.rect(8, 7, 8, 11), "#3f7a2a");
    const leafPal = { o: "#134a40", light: "#86e3c9", base: "#41b79b", dark: "#2a8a75" };
    obj(g, S.leaf(4.5, 6.4, -1, -0.5, 4.1, 2.3, 0.8), leafPal);
    obj(g, S.leaf(11.5, 4.7, 1, -0.72, 4.3, 2.4, 0.8), leafPal);
  },

  // Fabric：线轴
  fabric: g => {
    const thread = {
      o: "#5b4a2a", light: "#fff2cf", base: "#ead7a6", dark: "#c8b07c",
      tex: (x, y, r) => (r === "base" && y % 2 === 0 ? "#d9c28e" : null),
    };
    obj(g, S.rect(4, 3, 11, 12), thread);
    const wood = { o: "#3d2814", light: "#e8bd84", base: "#c4925a", dark: "#946635" };
    obj(g, S.rect(2, 1, 13, 3), wood);
    obj(g, S.rect(2, 12, 13, 14), wood);
    dot(g, [[12, 7], [13, 8], [13, 9], [14, 10], [14, 11]], "#b89a5e");
  },

  // Forge：铁砧
  forge: g => anvil(g, 1),

  // NeoForge：铁砧、火锭与火星
  neoforge: g => {
    anvil(g, 2);
    obj(g, S.rect(5, 2, 10, 4), { o: "#6b1f08", light: "#ffe08a", base: "#ffa53a", dark: "#e0701e" });
    dot(g, [[3, 1], [12, 0], [13, 2], [2, 3]], "#ffd35a");
  },

  // Mohist：齿轮
  mohist: g => {
    const dia = (cx, cy, r) => S.poly([[cx, cy - r], [cx + r, cy], [cx, cy + r], [cx - r, cy]]);
    obj(g, S.and(S.or(
      S.circle(8, 8, 5.3),
      S.rect(6, 0, 9, 3), S.rect(6, 12, 9, 15), S.rect(0, 6, 3, 9), S.rect(12, 6, 15, 9),
      dia(3.4, 3.4, 2.6), dia(12.6, 3.4, 2.6), dia(3.4, 12.6, 2.6), dia(12.6, 12.6, 2.6),
    ), S.not(S.circle(8, 8, 2.3))), { o: "#3f1a0b", light: "#f0aa78", base: "#c97a44", dark: "#8f4c24" });
  },

  // Taiyitist（原 Banner）：挂旗
  banner: g => {
    obj(g, S.rect(1, 1, 14, 3), { o: "#3a240f", light: "#c48a52", base: "#8f5d30", dark: "#6a4220" });
    obj(g, S.and(S.rect(3, 3, 12, 15), (x, y) => !(y >= 13 && Math.abs(x + 0.5 - 8) < y - 11.5)), {
      o: "#4a3410", light: "#f8de8a", base: "#e2b84e", dark: "#b88d28",
    });
    fill(g, (x, y) => Math.abs(x + 0.5 - 8) + Math.abs(y + 0.5 - 8.5) <= 2.6, "#b8432f");
    dot(g, [[7, 8], [8, 8]], "#e8735a");
  },

  // Velocity：闪电
  velocity: g => obj(g, S.rows([
    null, [6, 12], [6, 11], [5, 11], [5, 10], [4, 10], [4, 13], [3, 13], [3, 12],
    [7, 11], [7, 10], [6, 10], [6, 9], [5, 8], [5, 7], [4, 5],
  ]), { o: "#4a2f04", light: "#fff2b0", base: "#ffd04a", dark: "#e09a1a" }),

  // Waterfall：水滴
  waterfall: g => {
    obj(g, S.rows([
      null, [7, 8], [6, 9], [6, 9], [5, 10], [4, 11], [4, 11], [3, 12], [3, 12],
      [2, 13], [2, 13], [2, 13], [3, 12], [3, 12], [4, 11], [6, 9],
    ]), { o: "#123a63", light: "#9fdcff", base: "#3f8fd6", dark: "#2a66a6" });
    dot(g, [[5, 7], [4, 9], [4, 10]], "#f2faff");
  },

  // 未知核心：圆石
  unknown: g => cube(g, {
    top: (x, y) => pick(["#a3abb4", "#a3abb4", "#8a929b", "#bcc3ca", "#6f7780"], x, y, 11),
    topEdge: "#c3c9d0",
    left: (x, v) => pick(["#8a929b", "#8a929b", "#737b84", "#9aa2ab", "#5d646c"], x, v, 12),
    right: (x, v) => pick(["#6b737b", "#6b737b", "#575e66", "#7b838c", "#474d54"], x, v, 13),
  }, "#22262b"),
};

/** 13 种核心（含未知兜底）对应的主题基色，与 tokens.css 的 --cover-* / --av-* 一致。 */
export const CORE_COLORS = {
  vanilla: "#5b8c3a",
  paper: "#6e7189",
  purpur: "#9b6bc7",
  leaves: "#3f9e57",
  folia: "#2f9e94",
  fabric: "#a08a5a",
  neoforge: "#d0743a",
  forge: "#4f6a8f",
  mohist: "#b05f36",
  banner: "#c4942f",
  velocity: "#2f9fb8",
  waterfall: "#3f7fc7",
  unknown: "#7a8aa0",
};

/** 全部核心编号列表（含 unknown）。 */
export const CORES = [
  "vanilla", "paper", "purpur", "leaves", "folia", "fabric",
  "forge", "neoforge", "mohist", "banner", "velocity", "waterfall", "unknown",
];

const cache = new Map();

function coreKey(core) {
  return Object.prototype.hasOwnProperty.call(DRAW, core) ? core : "unknown";
}

/** 返回指定核心的 16×16 像素色值二维数组（带缓存）。 */
export function pixels(core) {
  const key = coreKey(core);
  if (!cache.has(key)) {
    const g = makeGrid();
    DRAW[key](g);
    cache.set(key, g);
  }
  return cache.get(key);
}

/** 生成 16×16 像素核心图标的内联 SVG 字符串（size 取 16 的整数倍最锐利）。 */
export function svg(core, size = 32) {
  const g = pixels(core);
  let out = "";
  for (let y = 0; y < N; y++) {
    let x = 0;
    while (x < N) {
      const c = g[y][x];
      if (!c) { x++; continue; }
      let w = 1;
      while (x + w < N && g[y][x + w] === c) w++;
      out += `<rect x="${x}" y="${y}" width="${w}" height="1" fill="${c}"/>`;
      x += w;
    }
  }
  return `<svg viewBox="0 0 16 16" width="${size}" height="${size}" shape-rendering="crispEdges" aria-hidden="true">${out}</svg>`;
}

/** 生成带核心色瓦片底的像素头像 HTML（通过 data-core 匹配样式表 token，不写内联样式）。 */
export function avatar(core, cls = "", size = 32) {
  const key = coreKey(core);
  return `<span class="px-avatar${cls ? " " + cls : ""}" data-core="${key}" aria-hidden="true">${svg(key, size)}</span>`;
}
