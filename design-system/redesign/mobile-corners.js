/* 草图的连续圆角。直边端的曲率从零渐增，中段保持不变，再渐减至零。
   内框沿同一条曲线的法线等距内移，内外框的转弯起点对齐。
   浏览器用 path 近似展示，不依赖 Safari 是否支持 CSS corner-shape。 */
(() => {
  const steps = 24;
  const turn = t => Math.PI / 2 * (t < .25 ? 2 * t * t :
    t > .75 ? .75 - 2 * (1 - t) ** 2 : t - .125) / .75;
  const arc = [];
  let x = 0, y = 0;
  for (let i = 0; i <= steps; i++) {
    const angle = turn(i / steps);
    arc.push([x, y, Math.cos(angle), Math.sin(angle)]);
    const mid = turn((i + .5) / steps);
    if (i < steps) { x += Math.cos(mid); y += Math.sin(mid); }
  }
  const reach = x;
  function outline(w, h, radius, pad) {
    const a = Math.min(radius, w / 2 + pad, h / 2 + pad);
    const points = arc.map(([x, y, cos, sin]) =>
      [a * x / reach - pad * sin, a * y / reach + pad * cos - pad]);
    const r = a - pad;
    const at = [
      (u, v) => [w - r + u, v], (u, v) => [w - v, h - r + u],
      (u, v) => [r - u, h - v], (u, v) => [v, r - u],
    ];
    const pair = ([u, v]) => u.toFixed(2) + " " + v.toFixed(2);
    const corners = at.map(fn => {
      const p = points.map(([u, v]) => fn(u, v));
      let d = pair(p[0]);
      for (let i = 0; i < steps; i++) {
        const [x, y] = p[i], [nx, ny] = p[i + 1];
        d += "Q" + pair(p[i]) + " " + pair([(x + nx) / 2, (y + ny) / 2]);
      }
      return d + "Q" + pair(p[steps]) + " " + pair(p[steps]);
    });
    return 'path("M' + corners.join("L") + 'Z")';
  }
  const ro = new ResizeObserver(entries => {
    for (const entry of entries) {
      const el = entry.target;
      const { inlineSize: w, blockSize: h } = entry.borderBoxSize[0];
      if (!w || !h) continue;
      const css = getComputedStyle(el);
      const radius = parseFloat(css.getPropertyValue("--curve"));
      const pad = parseFloat(css.getPropertyValue("--inset")) || 0;
      el.style.clipPath = radius ? outline(w, h, radius, pad) : "";
    }
  });
  window.roundMobile = scope => {
    for (const el of scope.querySelectorAll(".display,.panel,.cover,.avatar,.log,.sheet-body,.alert,.notice,.error")) {
      ro.observe(el, { box: "border-box" });
    }
  };
})();
