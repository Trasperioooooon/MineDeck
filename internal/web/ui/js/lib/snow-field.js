// 飘雪的点阵、运动和绘制。只收布局坐标，不依赖 DOM。支持离屏画布时由专用线程执行。
// 像素小景的固定调色板。其余颜色均从外面传入。
const colors = { g: "#81be54", l: "#ade277", w: "#f1f4f1", b: "#bed4dc", d: "#558349", s: "#375347", k: "#1c3024" };

const clamp = (v, lo, hi) => Math.min(hi, Math.max(lo, v));
const unit = v => clamp(v, 0, 1);
const ease = v => { const t = unit(v); return t * t * (3 - 2 * t); };
const mix = (a, b, t) => a + (b - a) * t;
const rand = (a, b) => mix(a, b, Math.random());
const tau = Math.PI * 2;
const gravity = 680; // px/s^2，悬空积雪、滚落的雪粒和飘雪共用。
const powderDepth = 0.32; // 一颗浮雪占一列的高度，单位为点距
const settledShare = 0.88; // 沉降以后的雪丘和刚打开时一样高，同 mountSnow 的 initial 默认值
const settleTime = 600; // 高出轮廓的雪沉下去的快慢，单位为秒。大到看不出雪面在动
const holdTime = 20; // 光标停住以后还撑着洞多久，单位为秒

// 每段从上一次的目标值接着走。停留和过渡分别计时，切换时不重置雪粒。
class Transition {
  constructor(initial) {
    this.to = initial;
    this.end = 0;
  }

  next(target, hold, duration) {
    this.from = this.to;
    this.to = target;
    this.start = this.end + hold;
    this.end = this.start + duration;
  }

  at(t) {
    return mix(this.from, this.to, ease((t - this.start) / (this.end - this.start)));
  }
}

class Weather {
  time = 0;
  snow = new Transition(rand(0.03, 0.12));
  gust = new Transition(rand(-24, 24));
  drifts = [];
  phase = rand(0, tau);
  fall = 0.76;

  constructor(lull) {
    if (lull === "wind") {
      // 在同一片积雪上对比同向的微风和强风，之后恢复随机天气。
      this.snow.next(0, 0.5, 3.5);
      this.pause = 16;
      this.drifts = [
        { start: this.snow.end + 1, duration: 5, speed: 34 },
        { start: this.snow.end + 7.5, duration: 7, speed: 84 },
      ];
    } else if (["1", "calm", "gusts"].includes(lull)) {
      this.stopSnow(1.5, 7, lull);
    }
  }

  stopSnow(hold, duration, preview) {
    this.snow.next(0, hold, duration);
    // 短暂停雪较常见，偶尔可以持续一两分钟。预览只指定第一次间歇。
    this.pause = 3 + 117 * Math.random() ** 4;
    if (preview === "calm") this.pause = rand(3, 7);
    if (preview === "gusts") this.pause = rand(22, 32);

    this.drifts.length = 0;
    const pattern = preview === "gusts" ? 1 : Math.random();
    if (preview === "calm" || pattern < 0.32) return;

    // 单阵风可以出现在间歇中的任意位置。多阵风之间有短暂停顿，偶尔平静更久。
    const single = pattern < 0.56;
    const end = this.snow.end + this.pause - 0.6;
    let start = this.snow.end + rand(0.5, Math.min(4, this.pause * 0.25));
    let dir = Math.random() < 0.5 ? -1 : 1;
    while (end - start >= 1.6) {
      const length = Math.min(rand(2.4, 6.2), end - start);
      if (single) start = rand(start, end - length);
      this.drifts.push({ start, duration: length, speed: dir * rand(34, 86) });
      if (single) break;
      // 连续阵风预览让前两阵风换向，常规天气允许连续同向。
      if (Math.random() < 0.6 || (preview === "gusts" && this.drifts.length === 1)) dir = -dir;
      const close = Math.random() < 0.7 || preview === "gusts";
      start += length + (close ? rand(0.2, 1.6) : rand(3, 9));
    }
  }

  nextSnow() {
    const { snow } = this;
    const restart = snow.to === 0;
    // 停雪是两段降雪之间的间歇。每次选择新的降雪目标都使用同一组权重。
    if (!restart && snow.to < 0.32 && snow.from !== 0 && Math.random() < 0.18) {
      this.stopSnow(rand(3, 10), rand(6, 11));
      return;
    }
    const roll = Math.random();
    const target = roll < 0.5 ? rand(0.04, 0.27) : roll < 0.8 ? rand(0.35, 0.63) : rand(0.72, 1);
    const hold = restart ? this.pause : rand(1, 5) + 13 * Math.random() ** 3;
    const duration = rand(5, 10) + 12 * Math.abs(target - snow.to);
    snow.next(target, hold, duration);
  }

  step(dt) {
    const t = this.time += dt;
    const { snow, gust } = this;
    while (t >= snow.end) this.nextSnow();
    // 风力和方向独立抽取。小雪也会遇到强风，大雪也可能近乎垂直地落下。
    while (t >= gust.end) {
      const dir = Math.random() < 0.5 ? -1 : 1;
      const roll = Math.random();
      const speed = roll < 0.46 ? rand(0, 24) : roll < 0.76 ? rand(24, 56) : rand(64, 103);
      gust.next(dir * speed, rand(1.8, 5), rand(3.2, 6.4));
    }
    const s = snow.at(t);
    this.strength = s;
    this.supply = snow.to === 0 || snow.from === 0 ? s / Math.max(snow.from, snow.to) : 1;
    const breeze = 4 * Math.sin(t * 1.27 + this.phase) + 3 * Math.sin(t * 0.68);
    this.wind = (gust.at(t) + breeze) * this.supply;
    const drift = this.drifts[0];
    if (drift && t >= drift.start) {
      const progress = (t - drift.start) / drift.duration;
      if (progress < 1) this.wind += drift.speed * Math.sin(Math.PI * progress) ** 2;
      else this.drifts.shift();
    }
    this.amount = 0.125 * this.supply + 0.92 * s * (0.35 + 0.65 * s);
    this.size = 0.84 + 0.28 * s + 0.09 * Math.sin(t * 0.76 + this.phase);
    // 落速稍晚于风雪变化，避免所有雪片同时加速或刹停。
    const fall = 0.72 + 0.8 * s + 0.12 * Math.sin(t * 0.91 + this.phase) + 0.0015 * Math.abs(this.wind);
    this.fall += (fall - this.fall) * (1 - Math.exp(-1.4 * dt));
  }
}

// 不依赖按键，也不接管页面的拖动。短距离采样避免高频鼠标产生过大的冲量。
class PointerWind {
  last = null;
  idle = 0;
  strokes = [];

  move(x, y, t) {
    this.idle = 0;
    const a = this.last;
    let downward = false;
    if (a && t - a.t <= 0.16) {
      const dx = x - a.x, dy = y - a.y, length = Math.hypot(dx, dy);
      if (length < 3) return;
      downward = dy > Math.abs(dx);
      this.strokes.push({ x: a.x, y: a.y, dx, dy, length, downward });
    }
    this.last = { x, y, t, downward };
  }

  // 鼠标穿过一粒雪时，给它沿运动方向的速度和离开笔划的侧向速度。
  push(p) {
    for (const s of this.strokes) {
      if (s.length > 320) continue;
      const t = unit(((p.x - s.x) * s.dx + (p.y - s.y) * s.dy) / (s.length * s.length));
      const x = p.x - s.x - t * s.dx, y = p.y - s.y - t * s.dy;
      const d2 = x * x + y * y;
      if (d2 > 105 * 105) continue;
      const k = Math.min(1, s.length / 55) * Math.exp(-d2 / 3200);
      const side = 105 / (Math.sqrt(d2) + 8);
      p.vx = mix(p.vx, 165 * s.dx / s.length + side * x, k);
      p.vy = mix(p.vy, 165 * s.dy / s.length + side * y, k);
    }
  }
}

// 每列的雪量以点距为单位。雪面只因落雪、滑落、风力搬运和光标划过而改变。
class Snowbank {
  windLoad = 0;
  tunnels = new Map();
  trail = [];
  phases = [rand(0, tau), rand(0, tau), rand(0, tau)];
  unsettled = 0;

  fit(width, height, initial, flat) {
    const n = Math.max(1, Math.round(width / clamp(width / 173, 6.5, 10)));
    const gap = width / n;
    const rows = Math.min(43, height * 0.31 / gap, width * 0.22 / gap);
    // 改变网格前把在途的雪落到旧网格，之后再按比例重采样。
    if (this.slides) this.landSlides(Infinity);
    this.tunnels.clear();
    this.trail.length = 0;
    const old = this.mass, oldCut = this.cut, oldRows = this.rows;
    this.n = n;
    this.gap = gap;
    this.rows = rows;
    this.bottom = height - gap * 0.48;
    this.mass = new Float32Array(n);
    // 保留切口相对原雪面的深度，用于绘制沟壁；雪量按两者中较低的一层计算。
    this.cut = new Float32Array(n).fill(rows);
    this.face = new Float32Array(n);
    this.wait = new Float32Array(n);
    this.rest = new Float32Array(n);
    this.incoming = new Float32Array(n);
    this.slides = [];
    // 只在首次加载时生成已有积雪。
    for (let i = 0; i < n; i++) {
      if (old) {
        const x = i / n * old.length, j = Math.floor(x), k = (j + 1) % old.length;
        this.mass[i] = mix(old[j], old[k], x - j) / oldRows * rows;
        this.cut[i] = mix(oldCut[j], oldCut[k], x - j) / oldRows * rows;
      } else {
        this.mass[i] = (flat ? 1 : this.ridge(i, 0)) * rows * initial;
      }
      this.face[i] = this.level(i);
    }
  }

  // 雪丘的轮廓，占高度上限的比例。中间较低，给内容让出位置。hours 让三道波朝不同方向慢慢移动，几小时换一副样子。
  ridge(i, hours) {
    const u = (i + 0.5) / this.n, turn = tau * hours, [a, b, c] = this.phases;
    return clamp(0.41 + 0.45 * (2 * u - 1) ** 2 + 0.16 * Math.cos(3 * tau * u + a + turn / 4)
      + 0.115 * Math.sin(5 * tau * u + b - turn / 3) + 0.06 * Math.cos(9 * tau * u + c + turn / 2), 0.07, 1);
  }

  // 落雪只增不减，不压实的话约三小时就会填平。高出轮廓的部分慢慢沉下去，低于轮廓的地方只等落雪填上。
  // 只按总量或厚度压实留不住雪丘：风会一直把雪往高处堆，最后不是顶到上限就是露出地面。
  compact(dt, hours) {
    this.unsettled += dt;
    if (this.unsettled < 1) return;
    for (let i = 0; i < this.n; i++) {
      const extra = this.level(i) - this.ridge(i, hours) * this.rows * settledShare;
      if (extra > 0) this.transfer(i, -extra * this.unsettled / settleTime);
    }
    this.unsettled = 0;
  }

  level(i) {
    return Math.min(this.mass[i], this.cut[i]);
  }

  top(i) {
    const h = this.level(i);
    return this.bottom - Math.max(0, this.rowAt(i, h) - 0.5) * this.gap;
  }

  // 雪量按落定后的高度记账。只有洞顶悬空的列需要额外记录每一粒的实际位置。
  rowAt(i, j) {
    const dots = this.tunnels.get(i);
    if (!dots) return j;
    const k = clamp(Math.floor(j), 0, dots.length - 1);
    return j + dots[k].y - k;
  }

  // 已经在下落途中的雪也占用容量，避免洞顶和坡面超过高度上限。
  room(i) {
    const h = this.level(i);
    return Math.max(0, this.rows - this.rowAt(i, h) - this.incoming[i]);
  }

  // 填满凹槽后，剩下的雪才继续垒高。负值表示从这一列取走的雪。
  transfer(i, amount) {
    const h = this.level(i) + amount;
    if (h < this.mass[i] && this.cut[i] < this.mass[i]) this.cut[i] = h;
    else {
      this.mass[i] = h;
      this.cut[i] = this.rows;
    }
  }

  deposit(i, amount) {
    const accepted = Math.min(this.room(i), amount);
    if (accepted > 0) this.transfer(i, accepted);
    return amount - accepted;
  }

  // 只有实际碰到雪面的粒子才能增厚积雪。达到上限时先让余雪滑到相邻低处。
  settle(i, volume) {
    let rest = this.deposit(i, volume);
    if (rest <= 0) return;
    const dir = i > 0 && (i + 1 === this.n || this.level(i - 1) < this.level(i + 1)) ? -1 : 1;
    if (this.mass[i + dir] !== undefined) rest = this.deposit(i + dir, rest);
    if (rest > 0 && this.mass[i - dir] !== undefined) this.deposit(i - dir, rest);
  }

  // 笔尖只划开一条细缝。走得更远时才撕开身后的雪，两端自然收尖。
  bore(x, y) {
    const path = this.trail;
    const last = path[path.length - 1];
    const step = last ? Math.hypot(x - last.x, y - last.y) : 0;
    if (step > 1 || y > this.rows + 1 || y < -1) path.length = 0;
    const s = path.length ? last.s + step : 0;
    if (!path.length || step > 0) path.push({ x, y, s, age: 0, slope: s ? Math.abs(y - last.y) / step : 0 });
    let changed = false;
    // 慢划时缩短笔尖后方的渐宽段，让雪壁在碎雪落地前成形。
    while (path.length > 1 && (s - path[0].s > 8 || path[0].age > 0.18)) path.shift();
    for (const p of path) {
      const behind = s - p.s;
      if (!step && behind) continue;
      const taper = Math.max(behind / 7, Math.min(behind / 2.5, p.age / 0.13));
      const spread = Math.min(p.s / 7, taper, 1);
      if (behind && p.spread === spread) continue;
      p.spread = spread;
      const across = 0.55 + spread * p.slope * (1.65 + 0.55 * Math.sin(p.y * 1.86));
      for (let i = Math.max(0, Math.floor(p.x - across)); i < Math.min(this.n, p.x + across); i++) {
        const dx = Math.abs(i + 0.5 - p.x);
        if (dx > across) continue;
        // 两侧各有长短不一的缺口。纹理固定在雪层上，停住或折返时不会反复扩孔。
        const pocket = 0.65 * Math.sin(i * 0.43 + p.y * 0.28) + 0.5 * Math.sin(i * 0.19 - p.y);
        const roof = 1.85 + pocket + 0.81 * Math.sin(i * 1.91 + p.y * 0.77);
        const base = 1.38 + pocket * 0.55 + 0.82 * Math.sin(i * 2.63 - p.y * 0.51);
        const w = spread * (1 - 0.78 * p.slope);
        const low = p.y - 0.57 - w * Math.max(0, base);
        const high = p.y + 0.57 + w * Math.max(0, roof);
        if (this.excavate(i, low, high, behind === 0)) changed = true;
      }
    }
    return changed;
  }

  // 同一列可以有多个空洞，折返划过时按雪粒的实际位置命中。
  excavate(i, low, high, tip) {
    const h = this.face[i];
    if (this.rowAt(i, h) < low || high < 0) return false;
    // 笔尖只挡住眼前的雪，刚划过的位置可以随即松动。
    if (tip) this.wait[i] = 0.055;
    let first = 0;
    while (first < h && this.rowAt(i, first) < low) first++;
    let end = first;
    while (end < h && this.rowAt(i, end) <= high) end++;
    if (end === first) return false;

    const dots = this.tunnels.get(i) || [];
    // 笔迹变宽时，新洞顶沿用这处第一次失去支撑时的计时。已经落下的雪不再被笔迹抹掉。
    let exposed;
    if (!tip) {
      for (let j = first; j <= end && j < dots.length; j++) {
        if (dots[j].start !== undefined) return false;
        if (dots[j].y > (j ? dots[j - 1].y + 1 : 0)) exposed = dots[j];
      }
    }
    for (let j = dots.length; j < h; j++) {
      dots.push({ y: this.rowAt(i, j), speed: 0 });
    }
    dots.splice(first, end - first);
    const lost = Math.min(h, end) - first;
    const layer = this.cut[i] < this.mass[i] ? this.cut : this.mass;
    layer[i] = Math.max(0, layer[i] - lost);
    this.face[i] = h - lost;
    // 洞顶少数浮雪先松脱，紧实的部分暂时靠两侧支撑。
    const edge = dots[first];
    if (edge && !edge.free) {
      edge.crumb = exposed?.crumb ?? (Math.random() < 0.2);
      edge.delay = exposed?.delay ?? (edge.crumb ? rand(0.01, 0.06) : rand(0.1, 0.32));
    }
    if (dots.length && dots[dots.length - 1].y > dots.length - 1) this.tunnels.set(i, dots);
    else this.tunnels.delete(i);
    return true;
  }

  // 沿当前断面寻找同样悬空的邻粒。只带走相连的浅层，遇到实雪或另一处空洞就停。
  breakRoof(i, j) {
    const dots = this.tunnels.get(i), origin = dots[j];
    const chunk = !origin.crumb && Math.random() < 0.52;
    const drift = rand(-0.36, 0.36);
    const speed = rand(11, 23) / this.gap;
    const release = (stack, k, count) => {
      for (let r = k; r < k + count && r < stack.length; r++) {
        const p = stack[r];
        if (p.free || p.y <= r || (r > k && p.y - stack[r - 1].y > 1.1)) break;
        p.free = true;
        p.start = p.y;
        p.speed = speed;
        p.drift = drift + rand(-0.08, 0.08);
      }
    };
    if (!chunk) return release(dots, j, 1);
    let linked = false;
    for (const side of [-1, 1]) {
      let height = origin.y;
      const reach = Math.floor(rand(1, 4));
      for (let d = 1; d <= reach; d++) {
        const col = i + side * d, stack = this.tunnels.get(col);
        if (!stack || this.wait[col]) break;
        const k = stack.findIndex((p, r) => !p.free && p.y > r && Math.abs(p.y - height) < 1.8 &&
          p.y > (r ? stack[r - 1].y + 1 : 0) + 0.02);
        if (k < 0) break;
        linked = true;
        height = stack[k].y;
        release(stack, k, Math.floor(rand(1, 4)));
      }
    }
    release(dots, j, linked ? Math.floor(rand(1, 4)) : 1);
  }

  collapse(dt) {
    const acceleration = gravity / this.gap;
    // 只有下方失去支撑的颗粒才开始松动。先决定断裂范围，再让整片在同一帧下落。
    for (const [i, dots] of this.tunnels) {
      for (let j = 0; j < dots.length; j++) {
        const p = dots[j], floor = j ? dots[j - 1].y + 1 : 0;
        if (p.free || p.y <= floor) continue;
        // 一颗浮雪掉落后，旁边的雪仍能托住它上方的雪层一小会儿。
        p.delay ??= dots[j - 1]?.crumb ? rand(0.1, 0.25) : rand(0.012, 0.061);
        p.delay -= dt;
        if (p.delay <= 0 && !this.wait[i]) this.breakRoof(i, j);
      }
    }
    for (const [i, dots] of this.tunnels) {
      if (this.wait[i]) continue;
      for (let j = 0; j < dots.length; j++) {
        const p = dots[j];
        if (!p.free) continue;
        const floor = j ? dots[j - 1].y + 1 : 0;
        p.speed += acceleration * dt;
        p.y = Math.max(floor, p.y - p.speed * dt);
        p.x = p.drift * ease(p.start - p.y) * ease(p.y - j);
        if (p.y === floor) p.speed = j ? dots[j - 1].speed : 0;
        if (p.y === j) p.free = false;
      }
      if (dots[dots.length - 1].y <= dots.length - 1) this.tunnels.delete(i);
    }
  }

  // 从雪面向下划保留窄沟。横穿积雪时，笔划上方仍然有雪。
  // 光标停久了就松手，让雪合上。洞顶的雪只进不出，一直撑着会在光标上方堆出一根细柱。
  carve(pointer) {
    if (!pointer.last || pointer.idle > holdTime) {
      this.trail.length = 0;
      return false;
    }
    const { bottom, gap, rows, mass } = this;
    const radius = 1.45; // 以点距为单位
    let changed = false;
    const cut = (x, y, downward) => {
      const low = (bottom - y) / gap - radius;
      if (low >= rows) {
        this.trail.length = 0;
        return;
      }
      const center = clamp(Math.floor(x / gap), 0, this.n - 1);
      if (!downward || this.tunnels.has(center) || this.face[center] > low + radius * 2) {
        if (this.bore(x / gap, low + radius)) changed = true;
        return;
      }
      this.trail.length = 0;
      for (let i = 0; i < mass.length; i++) {
        if (mass[i] <= low || this.tunnels.has(i)) continue;
        const dx = i + 0.5 - x / gap;
        const rise = Math.hypot(dx, radius) - radius;
        const rough = 1.65 * Math.sin(i * 2.37) + 1.2 * Math.sin(i * 0.94);
        const limit = Math.max(0, low + 3.5 * rise + rough * ease(rise / 2));
        if (limit >= mass[i]) continue;
        this.wait[i] = 0.32;
        this.face[i] = Math.min(this.face[i], limit);
        if (limit >= this.cut[i]) continue;
        if (Math.min(mass[i], this.cut[i]) - limit > 0.1) changed = true;
        this.cut[i] = limit;
      }
    };
    // 沿整条轨迹采样，包括向上穿过洞顶和快速斜划。
    for (const s of pointer.strokes) {
      const steps = Math.ceil(s.length / (gap * 0.6));
      for (let j = 0; j < steps; j++) cut(s.x + s.dx * j / steps, s.y + s.dy * j / steps, s.downward);
    }
    cut(pointer.last.x, pointer.last.y, pointer.last.downward);
    if (changed) this.landSlides(0);
    return changed;
  }

  // 雪本身有黏结力。稳定的小起伏保持原状，过陡的坡面才会局部失稳。
  slideInto(i, dt, gust) {
    const left = i > 0 ? this.level(i - 1) : 0;
    const right = i + 1 < this.n ? this.level(i + 1) : 0;
    const dir = left > right ? 1 : -1, from = i - dir;
    const slope = Math.max(left, right) - this.level(i) - this.incoming[i];
    if (slope <= 1 || this.rest[from] || Math.random() >= dt * (0.12 + 0.32 * slope + gust * 0.25)) return;
    this.startSlide(from, dir, slope);
  }

  impact(i) {
    if (this.wait[i] || this.rest[i]) return;
    const left = i > 0 ? this.level(i - 1) : this.rows;
    const right = i + 1 < this.n ? this.level(i + 1) : this.rows;
    const slope = this.level(i) - Math.min(left, right), dir = left < right ? -1 : 1;
    if (slope > 1) this.startSlide(i, dir, slope);
  }

  startSlide(from, dir, slope) {
    // 松散的陡坡更容易牵动周围的雪。单独松动的雪粒通常只滑一两格。
    const loose = Math.random() < 0.22 + 0.38 * ease(slope / 4);
    const reach = loose ? Math.floor(rand(2, 6)) : (Math.random() < 0.75 ? 1 : 2);
    const pace = loose ? rand(0.88, 1.25) : rand(0.6, 1.05);
    const s = this.release(from, dir, reach, pace, 0);
    if (s && loose) s.trigger = rand(0.24, 0.62);
  }

  release(from, dir, reach, pace, delay) {
    const { wait, incoming } = this;
    let to = from + dir;
    if (from < 0 || from >= this.n || to < 0 || to >= this.n || wait[from] || wait[to] ||
        this.tunnels.has(from) || this.tunnels.has(to) ||
        this.surface(from) - this.surface(to) <= 0.18) return;
    const source = this.level(from), slope = source - this.level(to);
    if (slope <= 1) return;
    // 已在途的雪也占落点，避免两侧同时堆出尖刺。
    while (Math.abs(to - from) < reach) {
      const k = to + dir;
      if (k < 0 || k >= this.n || wait[k] || this.tunnels.has(k) ||
          this.level(to) - this.level(k) - incoming[k] < 0.85) break;
      to = k;
    }
    const floor = this.level(to) + incoming[to], drop = source - floor;
    const amount = Math.min(rand(0.58, 1.04), slope * 0.65, drop * 0.48, this.room(to));
    if (amount < 0.25) return;

    this.transfer(from, -amount);
    incoming[to] += amount;
    this.rest[from] = Math.max(this.rest[from], delay + rand(0.2, 0.55));
    const s = { cell: from, dir, to, amount, delay, pace, speed: 0, progress: 0, trigger: 0 };
    this.slides.push(s);
    return s;
  }

  // 第一粒滑出一段后才带动邻近的雪。跟随的雪粒不再向外传递。
  loosenNeighbors(s) {
    const { cell, dir, pace } = s;
    const side = Math.random() < 0.5 ? dir : -dir;
    let delay = 0;
    for (const from of [cell + side, cell - side, cell]) {
      if (from !== cell && this.rest[from]) continue;
      const reach = Math.floor(rand(1, 5));
      if (this.release(from, dir, reach, pace * rand(0.75, 1.08), delay)) {
        delay += rand(0.045, 0.16);
      }
    }
  }

  // 绘制点阵和测量坡面使用同一份碎雪分布。
  depthAt(i, j) {
    const cut = this.face[i], h = Math.max(cut, this.mass[i]);
    if (cut >= h) return h - j;
    const grain = 1.9 * Math.sin(i * 5.71 + j * 1.43) + 1.55 * Math.sin(i * 2.16 - j * 2.67);
    return Math.min(h - j, cut - j + Math.min(0.65, grain) * ease((h - cut) / 4));
  }

  // 深处的点都已填满，只需数边缘几行。未长成的点按实际大小计入高度。
  surface(i) {
    const h = this.face[i];
    let filled = Math.max(0, Math.floor(h - 3.5));
    for (let j = filled; j < h + 0.65; j++) filled += ease(this.depthAt(i, j) * 1.4);
    return Math.max(0, filled - 0.5);
  }

  landSlides(dt) {
    for (let i = this.slides.length - 1; i >= 0; i--) {
      const s = this.slides[i];
      const next = s.cell + s.dir;
      const erased = this.wait[s.cell] || this.wait[next] || this.wait[s.to];
      if (!erased && dt !== Infinity) {
        if (s.delay > 0) {
          s.delay -= dt;
          continue;
        }
        // 每次只走一列。坡面变平或被新雪挡住时，就在当前位置落定。
        const drop = this.surface(s.cell) - this.surface(next);
        if (drop > 0.18) {
          const distance = Math.hypot(1, drop);
          const pull = gravity / this.gap * Math.max(0, drop - 0.18) / distance;
          s.speed = (s.speed + pull * dt) / (1 + 5 * dt / s.pace);
          s.progress += dt * s.speed / distance;
          if (s.trigger && s.progress >= s.trigger) {
            this.loosenNeighbors(s);
            s.trigger = 0;
          }
          if (s.progress < 1) continue;
          s.cell = next;
          s.progress = 0;
          if (s.cell !== s.to) continue;
        }
      }
      this.incoming[s.to] = Math.max(0, this.incoming[s.to] - s.amount);
      this.slides.splice(i, 1);
      if (erased) continue;
      const k = s.cell;
      this.settle(k, s.amount);
      // 刚停住的雪会粘在坡面上片刻，期间仍能接住后面的雪粒。
      this.rest[k] = Math.max(this.rest[k], rand(0.18, 0.72));
    }
  }

  blow(dt, wind, emit) {
    const { n, gap } = this;
    const speed = Math.abs(wind), dir = Math.sign(wind);
    const breeze = ease((speed - 10) / 24), strong = ease((speed - 44) / 32);
    // 风要持续吹向同一侧才会松动丘顶。减弱时立即停止搬运，换向后重新蓄力。
    this.windLoad += (dir * strong - this.windLoad) * (1 - Math.exp(-dt / 0.75));
    const scour = strong * ease((dir * this.windLoad - 0.08) / 0.5);
    if (!breeze) return 0;
    // 从下风端往回处理，刚落定的颗粒不会在同一帧又被吹到更远处。
    for (let i = dir > 0 ? n - 1 : 0; i >= 0 && i < n; i -= dir) {
      const h = this.level(i);
      if (h < 0.5 || this.wait[i] || this.tunnels.has(i)) continue;
      const down = this.level(clamp(i + dir, 0, n - 1));
      if (h >= down && Math.random() < dt * (0.03 * breeze + 0.08 * strong)) {
        const lift = rand(75, 104) + 36 * strong;
        if (emit((i + 0.5) * gap, this.top(i), wind * rand(0.4, 0.9), -lift, powderDepth))
          this.transfer(i, -powderDepth);
      }
      if (!scour) continue;
      // 暴露的迎风坡先失去表层松雪，背风侧接收同等雪量。
      const up = this.level(clamp(i - 4 * dir, 0, n - 1));
      const lee = this.level(clamp(i + 4 * dir, 0, n - 1));
      const crest = ease((h - mix(up, lee, 0.4) + 0.5) / 3.2);
      if (!crest) continue;
      const carried = Math.min(this.level(i), 1.35 * scour * crest * dt);
      for (let d = 2; d <= 6; d++) {
        const j = i + dir * d;
        if (j < 0 || j >= n) break;
        if (this.wait[j] || this.tunnels.has(j)) continue;
        const share = Math.min(this.room(j), carried * (3 - Math.abs(d - 4)) / 9);
        this.transfer(i, -share);
        this.transfer(j, share);
      }
    }
    return scour;
  }

  step(dt, weather, emit) {
    const { n } = this;
    const gust = this.blow(dt, weather.wind, emit);
    for (let i = 0; i < n; i++) {
      this.wait[i] = Math.max(0, this.wait[i] - dt);
      this.rest[i] = Math.max(0, this.rest[i] - dt);
      // 一批雪松动或落定时，坡面逐渐跟上雪量变化，避免带着途中的雪粒跳动。
      this.face[i] += clamp(this.level(i) - this.face[i], -4 * dt, 4 * dt);
    }
    // 慢慢移动时，不再回头扩大已经开始塌落的空隙。
    for (const p of this.trail) p.age += dt;
    this.collapse(dt);
    this.landSlides(dt);
    for (let i = 0; i < n; i++) {
      if (!this.wait[i] && !this.tunnels.has(i)) this.slideInto(i, dt, gust);
    }
    this.compact(dt, weather.time / 3600);
  }

  paint(ctx, ink, light) {
    const { n, gap, rows, face, bottom } = this;
    ctx.fillStyle = ink;
    // 点距与相位固定，只在轮廓处渐入。越深处圆点越细，空隙越大。
    for (let j = 0; j < rows; j++) {
      const z = j / rows, y = bottom - j * gap;
      const r = gap * (0.092 + 0.073 * ease(z * 1.85));
      ctx.globalAlpha = (light ? 0.29 : 0.39) * (0.86 + 0.14 * z);
      ctx.beginPath();
      for (let i = 0; i < n; i++) {
        if (face[i] + 0.65 <= j) continue;
        const depth = this.depthAt(i, j);
        if (depth <= 0) continue;
        // 空地上第一粒落雪就能看见，厚度仍按实际落下的体积累计。
        const fill = j === 0 ? Math.max(0.7 * ease(depth / crust), ease(depth * 1.4)) : ease(depth * 1.4);
        const radius = (r + 0.34 * (1 - ease(depth / 4))) * fill;
        const dots = this.tunnels.size ? this.tunnels.get(i) : null;
        const x = (i + 0.5 + (dots?.[j]?.x || 0)) * gap;
        const py = dots ? bottom - this.rowAt(i, j) * gap : y;
        ctx.moveTo(x + radius, py);
        ctx.arc(x, py, radius, 0, tau);
      }
      ctx.fill();
    }
    // 用同一个进度沿相邻两列的实时雪面移动，横向不会抢先越过斜坡。
    ctx.globalAlpha = light ? 0.38 : 0.49;
    for (const s of this.slides) {
      if (s.delay > 0) continue;
      const t = s.cell + s.dir === s.to ? mix(s.progress, ease(s.progress), 0.55) : s.progress;
      const x = s.cell + 0.5 + s.dir * t;
      const h = mix(this.surface(s.cell), this.surface(s.cell + s.dir), t);
      ctx.beginPath();
      ctx.arc(x * gap, bottom - h * gap, gap * (0.115 + s.amount * 0.065), 0, tau);
      ctx.fill();
    }
    ctx.globalAlpha = 1;
  }
}

const block = [
  "..........l.....",
  ".......g.ll.....",
  "....wwwwggww....",
  "..wwwwwwwwwwww..",
  ".wwwwwwwwwwwbbw.",
  ".bbwwbbbbbbbbbs.",
  ".lgwlllgllgggds.",
  ".llglgllgggdgds.",
  ".lgllggllggddds.",
  ".ggkkgggkkggsds.",
  ".dggggggggdssds.",
  ".sddgdddgdsdsds.",
  "..ssssssssssss..",
];
function sleepingBlock(ctx, edge, t, still, ink) {
  const x = Math.round(edge.right) - 59, y = Math.round(edge.top) - 26;
  // 每一格的边对齐到画布像素。系统缩放为 125%、150% 时一格不是整数个像素，不对齐的话相邻两格的边都是半透明，会透出一层网格线。
  const { a: scale, e: dx, f: dy } = ctx.getTransform();
  const snapX = v => (Math.round(v * scale + dx) - dx) / scale, snapY = v => (Math.round(v * scale + dy) - dy) / scale;
  block.forEach((line, j) => {
    const top = snapY(y + j * 2), height = snapY(y + j * 2 + 2) - top;
    for (let i = 0; i < line.length; i++) {
      const color = colors[line[i]];
      if (!color) continue;
      const left = snapX(x + i * 2);
      ctx.fillStyle = color;
      ctx.fillRect(left, top, snapX(x + i * 2 + 2) - left, height);
    }
  });
  ctx.fillStyle = ink;
  for (let i = 0; i < 2; i++) {
    const phase = still ? 0.55 : (t / 3 + 0.5 * i) % 1;
    ctx.globalAlpha = (still ? 0.55 : Math.sin(Math.PI * phase) * 0.72);
    const s = i ? 1.5 : 1;
    const left = x + 28 + 8 * i, top = y - Math.round(phase * 6) - 5 * i;
    ctx.fillRect(left, top, s * 4, s);
    ctx.fillRect(left + s * 2, top + s, s, s);
    ctx.fillRect(left + s, top + 2 * s, s, s);
    ctx.fillRect(left, top + 3 * s, s * 4, s);
  }
  ctx.globalAlpha = 1;
}

// 一个小雪团占据的雪量和地面共用单位，滚到下一层时直接转交。
const crust = 0.045;
const clumpRadius = volume => clamp(1.55 * Math.cbrt(volume / crust), 0.75, 2.65);

class Ledges {
  constructor(initial) {
    this.initial = initial;
    this.panels = [];
    this.edges = [];
  }

  // 同一块表面保留积雪和正在滚动的雪团。重新排版只改变它们的位置。
  measure(boxes) {
    const last = new Map(this.edges.map(e => [e.id, e]));
    this.panels = boxes.filter(b => b.visible);
    this.edges = [];
    for (const box of boxes) {
      if (!box.surface || !box.width) continue;
      const { radius, main } = box;
      const span = Math.max(1, box.width - radius * 2);
      const count = Math.max(1, Math.round(span / 6));
      const previous = last.get(box.id);
      const edge = { ...box, left: box.left + radius, y: box.top - 1.7,
        radius: radius + 1.7, span, pitch: span / count, rolls: previous?.rolls || [] };
      if (previous?.dots.length === count) {
        edge.dots = previous.dots;
        edge.grip = previous.grip;
      } else {
        edge.grip = Array.from({ length: count }, () => rand(30, 91));
        edge.dots = new Float64Array(count);
        if (previous) {
          const ratio = span / previous.span;
          previous.dots.forEach((v, i) => { edge.dots[Math.floor((i + 0.5) * count / previous.dots.length)] += v; });
          for (const roll of edge.rolls) roll.s *= ratio;
        } else if (this.initial) {
          for (let i = 0; i < count; i++) {
            if (Math.random() < this.initial * (main ? 0.26 : 0.10)) edge.dots[i] = crust * rand(0.45, 1);
          }
          // 短边也留一颗，确保静态模式有积雪。
          if (!edge.dots.some(Boolean)) edge.dots[Math.floor(count / 2)] = crust;
        }
      }
      this.edges.push(edge);
    }
    this.edges.sort((a, b) => a.y - b.y);
  }

  opacity(p, strength) {
    for (const r of this.panels) {
      if (p.x > r.minX && p.x < r.maxX && p.y > r.minY && p.y < r.maxY)
        return (p.loose ? 0.52 : 0.09 + 0.22 * p.z) * mix(1, 0.4, strength);
    }
    return 1;
  }

  catchFlake(p, oldY, volume) {
    if (p.y <= oldY) return false;
    for (const e of this.edges) {
      if (!e.exposed || p.x < e.minX || p.x > e.maxX) continue;
      // 只拦住与组件处于同一景深的雪片，远处的飘雪继续经过背景。
      if (!p.loose && Math.abs(p.z - (e.main ? 0.78 : 0.62)) > (e.main ? 0.048 : 0.033)) continue;
      const s = p.x - e.left, i = Math.floor(s / e.pitch);
      if (i < 0 || i >= e.dots.length) continue;
      const top = e.y - Math.min(5, 1.8 * e.dots[i] / crust);
      if (oldY >= top || p.y < top) continue;
      // 顶部堆满时，新来的雪沿迎面一侧越过边沿。斜着撞上的雪保留部分切向速度。
      if (e.dots[i] >= 2 * crust) continue;
      if (Math.abs(p.vx) > e.grip[i] * 0.8 || e.dots[i] + volume > 2.5 * crust) {
        e.rolls.push({ s, speed: p.vx * 0.65, volume });
      } else e.dots[i] += volume;
      return true;
    }
    return false;
  }

  // 用沿边缘的弧长记录位置。平面上会因摩擦停下，进入圆角后重力沿切线加速。
  roll(e, p, wind, dt, emit) {
    const i = Math.floor(p.s / e.pitch);
    const over = p.s - clamp(p.s, 0, e.span);
    const angle = clamp(over / e.radius, -Math.PI / 2, Math.PI / 2);
    const flat = !over;
    const slope = flat ? clamp(((e.dots[i - 1] || 0) - (e.dots[i + 1] || 0)) / (5 * crust), -0.6, 0.6) : 0;
    const pull = gravity * (Math.sin(angle) + slope);
    const drag = 3.6 * (wind * Math.cos(angle) - p.speed);
    p.speed += (pull + drag) * dt;
    const friction = (flat ? 1.55 * e.grip[Math.min(i, e.dots.length - 1)] : 14) * dt;
    p.speed -= clamp(p.speed, -friction, friction);
    p.s += p.speed * dt;
    const x = clamp(p.s, 0, e.span);
    const a = clamp((p.s - x) / e.radius, -Math.PI / 2, Math.PI / 2);
    p.x = e.left + x + e.radius * Math.sin(a);
    p.y = e.y + e.radius * (1 - Math.cos(a));
    if (a) {
      // 速度过快时，重力不足以让雪贴住圆角，沿当时的切线飞离。
      if (a * p.speed > 0 && (p.speed ** 2 >= gravity * e.radius * Math.cos(a) || Math.abs(a) >= Math.PI / 2)) {
        return emit(p.x, p.y, p.speed * Math.cos(a), p.speed * Math.sin(a), p.volume);
      }
    } else {
      const k = Math.min(e.dots.length - 1, Math.floor(x / e.pitch));
      const u = x / e.pitch - 0.5, j = Math.floor(u);
      p.y -= 1.8 * mix(e.dots[j] || 0, e.dots[j + 1] || 0, u - j) / crust;
      if (Math.abs(p.speed) < 2) {
        // 窄边容不下更多积雪时，雪团从前沿失去支撑，直接向下掉。
        if (e.dots[k] + p.volume > 2.5 * crust) return emit(p.x, e.y, p.speed, 0, p.volume);
        e.dots[k] += p.volume;
        return true;
      }
    }
    return false;
  }

  step(dt, wind, pointer, emit) {
    for (const e of this.edges) {
      if (!e.exposed) continue;
      for (let i = 0; i < e.dots.length; i++) {
        const mass = e.dots[i];
        if (!mass) continue;
        const s = (i + 0.5) * e.pitch;
        if (e.left + s < e.minX || e.left + s > e.maxX) continue;
        const touch = pointer.strokes.length && pointer.strokes.find(p => Math.abs(e.left + s - p.x) < 21 && Math.abs(e.y - p.y) < 18);
        const left = mass - (e.dots[i - 1] || 0), right = mass - (e.dots[i + 1] || 0);
        const drop = Math.max(left, right) / crust;
        const stress = Math.abs(wind) - e.grip[i] / Math.max(1, Math.sqrt(mass / crust));
        // 风压克服静摩擦，或者局部积雪过陡，才会有雪团开始滚动。
        if (!touch && drop < 2.4 && (stress <= 0 || Math.random() >= stress * 0.009 * dt)) continue;
        const volume = Math.min(mass, crust * 1.25);
        const dir = left === right ? Math.sign(wind) || (i < e.dots.length / 2 ? -1 : 1) : Math.sign(right - left);
        const speed = touch ? (Math.sign(touch.dx) || dir) * 86 : drop >= 2.4 ? dir * 48 : wind * 0.3;
        e.dots[i] -= volume;
        e.rolls.push({ s, speed, volume });
      }
      for (let i = e.rolls.length - 1; i >= 0; i--) {
        if (this.roll(e, e.rolls[i], wind, dt, emit)) e.rolls.splice(i, 1);
      }
    }
  }

  paint(ctx, ink, weather, still, light, damage) {
    ctx.fillStyle = ink;
    for (const e of this.edges) {
      if (!e.exposed) continue;
      const above = e.cube ? 42 : 12;
      const width = e.maxX - e.minX, height = above + e.radius + 8;
      ctx.save();
      ctx.beginPath();
      ctx.rect(e.minX, e.top - above, width, height);
      ctx.clip();
      damage.add(e.minX, e.top - above, width, height);
      for (let i = 0; i < e.dots.length; i++) {
        const volume = e.dots[i];
        if (!volume) continue;
        const x = e.left + (i + 0.5) * e.pitch;
        for (let j = 0; j < 3 && volume > j * crust; j++) {
          const v = unit(volume / crust - j);
          ctx.globalAlpha = 0.32 + 0.26 * v;
          ctx.beginPath();
          ctx.arc(x + (j % 2) * 0.8, e.y - j * 1.85, clumpRadius(v * crust), 0, tau);
          ctx.fill();
        }
      }
      for (const p of e.rolls) {
        if (p.x === undefined) continue;
        const r = clumpRadius(p.volume), a = p.s / r;
        ctx.globalAlpha = light ? 0.55 : 0.72;
        ctx.beginPath();
        ctx.arc(p.x, p.y, r, 0, tau);
        ctx.arc(p.x + r * Math.cos(a), p.y + r * Math.sin(a), r * 0.62, 0, tau);
        ctx.fill();
      }
      ctx.globalAlpha = 1;
      if (e.cube) sleepingBlock(ctx, e, weather.time, still, ink);
      ctx.restore();
    }
  }
}

function flake(x, y, z) {
  return { x, y, vx: 0, vy: 0, z, phase: rand(0, tau), rank: Math.random(), loose: false };
}

// 只清除上一帧实际落笔的区域，留出抗锯齿边缘。复用同一个数组，避免每粒雪每帧创建对象。
class Damage {
  rects = [];
  add(x, y, width, height) {
    this.rects.push(x - 2, y - 2, width + 4, height + 4);
  }
  clear(ctx) {
    const a = this.rects;
    for (let i = 0; i < a.length; i += 4) ctx.clearRect(a[i], a[i + 1], a[i + 2], a[i + 3]);
    a.length = 0;
  }
}

// 以背层为模拟空间，前层允许有独立的偏移和缩放。
function fitCanvas(ctx, box) {
  const c = ctx.canvas;
  if (c.width !== box.width) c.width = box.width;
  if (c.height !== box.height) c.height = box.height;
  ctx.setTransform(box.scale, 0, 0, box.scale, box.x, box.y);
}

export function createSnowField({ groundCanvas, airCanvas, initial, flat, density, lull }) {
  const ground = groundCanvas.getContext("2d"), air = airCanvas.getContext("2d");
  const weather = new Weather(lull), bank = new Snowbank(), ledges = new Ledges(initial);
  const damage = new Damage();
  const flakes = [], powder = [];
  const fadeRange = 0.125;
  let pointer = new PointerWind();
  let width = 0, height = 0, light, ink;
  let lastBank = -Infinity, painted, moving = false;
  const emit = (x, y, vx, vy, volume) => {
    if (powder.length >= 190) return false;
    powder.push({ ...flake(x, y, rand(0.28, 1)), vx, vy, loose: true, volume });
    return true;
  };

  function resize(view) {
    fitCanvas(ground, view.ground);
    fitCanvas(air, view.air);
    const w = view.width, h = view.height;
    if (width === w && height === h) return;
    for (const p of [...flakes, ...powder]) { p.x *= w / width; p.y *= h / height; }
    width = w; height = h;
    bank.fit(w, h, initial, flat);
    // 按最大雪量留足粒子，平时按各自的随机顺序渐入渐出。
    const target = w * h / 3470 * clamp(density, 0.1, 3);
    const count = clamp(Math.round(target * 3.6), 100, 2400);
    while (flakes.length < count) flakes.push(flake(rand(0, w), rand(0, h), Math.random() ** 1.3));
    flakes.length = count;
  }

  function flakeOpacity(p) {
    if (p.loose) return 1;
    // 停雪时高处先变稀，复雪时先从上方飘回几颗。
    const depth = unit(p.y / height);
    const delay = (1 - weather.supply) * 0.24 * (weather.snow.to === 0 ? 1 - depth : depth);
    return ease((weather.amount - p.rank - delay) / fadeRange);
  }

  function move(p, dt) {
    const { time, wind, fall, strength } = weather;
    const oldX = p.x, oldY = p.y;
    pointer.push(p);
    // 重力与空气阻力平衡后趋于终端速度。结团的雪更重，离开支撑后保留原有速度。
    const sway = 7 * Math.cos(time * (0.7 + p.z) + p.phase) + 3 * Math.sin(time * 0.73 + p.y * 0.012);
    const flow = p.loose ? wind : wind * (0.53 + p.z * 0.51 + 0.11 * Math.cos(p.y * 0.018 + time)) + sway;
    const terminal = p.loose ? 112 + 44 * clumpRadius(p.volume)
      : (19 + p.z * mix(36, 54, strength)) * fall * (1 + 0.18 * Math.sin(time + p.phase));
    p.vx += (flow - p.vx) * (1 - Math.exp(-dt * (p.loose ? 1.7 : 3.2)));
    p.vy += (terminal - p.vy) * (1 - Math.exp(-dt * gravity / terminal));
    p.x += p.vx * dt;
    p.y += p.vy * dt;
    if (p.loose && (p.x < -3 || p.x > width + 3)) return true;
    if (p.x < -3) p.x += width + 6;
    if (p.x > width + 3) p.x -= width + 6;
    if (flakeOpacity(p) < 0.5) return p.y > height + 5;
    // 将雪片的等效截面积折算为点阵格数。被风卷起或从组件掉落的雪团保持原雪量。
    const volume = p.loose ? p.volume : (0.42 + p.z * 1.12) ** 2 * 1.55 / bank.gap ** 2;
    if (ledges.catchFlake(p, oldY, volume)) return true;
    const i = clamp(Math.floor(p.x / bank.gap), 0, bank.n - 1);
    const top = bank.top(i);
    if (p.y < top || p.vy < 0) return p.y > height + 5;
    // 横风也能让雪片从侧面碰到山坡。仅跳过在雪层内部才渐显的背景雪片。
    if (!p.loose && oldY >= bank.top(clamp(Math.floor(oldX / bank.gap), 0, bank.n - 1))) return p.y > height + 5;
    bank.settle(i, volume);
    if (p.loose || (p.z > 0.5 && Math.random() < strength)) bank.impact(i);
    return true;
  }

  function drawFlake(p) {
    const brightness = flakeOpacity(p);
    if (!brightness) return;
    const pulse = Math.sin(weather.time * (0.8 + p.z) + p.phase);
    // 远处保持细点，近景雪片更大。卡片和字标前的雪退到背景亮度。
    const near = p.loose ? 0 : weather.strength * p.z * p.z;
    const r = p.loose ? clumpRadius(p.volume) : (0.63 + p.z * 1.02 + near) * weather.size * (1 + pulse * 0.13);
    const a = p.loose ? 0.66 : (0.28 + p.z * 0.32) * (0.9 + pulse * 0.1);
    let opacity = ledges.opacity(p, weather.strength);
    // 没有落定的前景雪片逐渐隐入雪丘，保留沟壁的点阵轮廓。
    if (!p.loose) {
      const i = clamp(Math.floor(p.x / bank.gap), 0, bank.n - 1);
      opacity *= 1 - ease((p.y - bank.top(i)) / (2 * bank.gap));
    }
    if (!opacity) return;
    air.globalAlpha = a * brightness * opacity * (light ? 0.83 : 1);
    damage.add(p.x - r, p.y - r, 2 * r, 2 * r);
    air.beginPath();
    air.arc(p.x, p.y, r, 0, tau);
    air.fill();
  }

  function step(dt) {
    weather.step(dt);
    bank.step(dt, weather, emit);
    const carved = bank.carve(pointer);
    if (weather.amount > 0) {
      for (const p of flakes) {
        if (move(p, dt)) Object.assign(p, flake(rand(0, width), rand(-15, -3), Math.random() ** 1.3));
      }
    }
    for (let i = powder.length - 1; i >= 0; i--) {
      if (move(powder[i], dt)) powder.splice(i, 1);
    }
    ledges.step(dt, weather.wind, pointer, emit);
    pointer.strokes.length = 0;
    pointer.idle += dt;
    return carved;
  }

  // 积雪只占底部一条。稳定时延后重画，滑坡和挖洞期间紧跟交互。
  function drawBank(force) {
    const active = !!(bank.tunnels.size || bank.slides.length);
    if (!force && weather.time - lastBank < (active ? 0.03 : 0.1)) return;
    lastBank = weather.time;
    if (!force && !active && !moving && painted && bank.face.every((h, i) => h === painted[i])) return;
    moving = active;
    if (!painted || painted.length !== bank.n) painted = new Float32Array(bank.n);
    painted.set(bank.face);
    const { canvas } = ground;
    ground.save();
    ground.resetTransform();
    ground.clearRect(0, 0, canvas.width, canvas.height);
    ground.restore();
    bank.paint(ground, ink, light);
  }

  function draw({ dt, still, view, boxes, palette, moves, reset }) {
    damage.clear(air);
    if (view) resize(view);
    if (palette) ({ ink, light } = palette);
    if (boxes) ledges.measure(boxes);
    if (reset) pointer = new PointerWind();
    for (const m of moves) pointer.move(m.x, m.y, m.t);
    // 稳态显示两步合成一帧，计算仍用原来的约 60 Hz，保留碰撞和滑落手感。
    let carved = false;
    if (!still) {
      const steps = Math.max(1, Math.round(dt * 60));
      for (let i = 0; i < steps; i++) carved = step(dt / steps) || carved;
    }
    drawBank(view || palette || still || carved);
    air.fillStyle = ink;
    if (!still) {
      if (weather.amount > 0) for (const p of flakes) drawFlake(p);
      for (const p of powder) drawFlake(p);
    }
    air.globalAlpha = 1;
    ledges.paint(air, ink, weather, still, light, damage);
  }

  // 画布自己走时钟。页面只发位置和输入，暂停后舍弃间隔，避免恢复时跳帧。
  let frame = 0, last = 0;
  let pending = { moves: [] };
  function tick(now) {
    frame = requestAnimationFrame(tick);
    const active = pending.moves.length || pending.boxes || pending.view || pending.palette || bank.tunnels.size;
    if (last && now - last < (active ? 15 : 32)) return;
    const dt = last ? Math.min(0.05, (now - last) / 1000) : 0;
    last = now;
    draw({ ...pending, dt });
    pending = { moves: [] };
  }

  return function update(data) {
    if (!data || data.still) {
      if (frame) cancelAnimationFrame(frame);
      frame = last = 0;
      pending.moves.length = 0;
      pending.reset = true;
      if (!data) return;
    }
    if (data.reset) {
      pending.reset = true;
      pending.moves.length = 0;
    }
    if (data.view) pending.view = data.view;
    if (data.boxes) pending.boxes = data.boxes;
    if (data.palette) pending.palette = data.palette;
    pending.moves.push(...data.moves);
    if (data.still) {
      draw({ ...pending, still: true, dt: 0 });
      pending = { moves: [] };
    } else if (!frame) frame = requestAnimationFrame(tick);
  };
}

// 文档中导入没有副作用。只有作为专用线程的入口运行时才接收布局和输入消息。
if (typeof DedicatedWorkerGlobalScope !== "undefined" && self instanceof DedicatedWorkerGlobalScope && self.name === "snow-field") {
  let update;
  self.onmessage = ({ data }) => {
    if (data?.init) update = createSnowField(data.init);
    else update(data);
  };
}
