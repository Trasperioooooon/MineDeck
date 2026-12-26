// 路径模板、旧地址对照表和匹配规则，与窗口、历史记录和页面加载无关。main.js 负责给模板登记页面。
export const routePaths = {
  home: "/",
  new: "/new",
  import: "/import/:kind?",
  task: "/task/:id",
  inst: "/inst/:name/:tab/:sub?",
  settings: "/settings/:sec/:sub?",
  toolbox: "/toolbox/:tool?",
  news: "/news",
};

export const legacyAliases = [
  { from: "/instances", to: "/" },
  { from: "/create", to: "/new" },
  { from: "/create/new", to: "/new" },
  { from: "/import", to: "/import/modpack" },
  { from: "/import/world", to: "/import/map" },
  { from: "/create/import", to: "/import/modpack" },
  { from: "/create/world", to: "/import/map" },
  { from: "/create/transfer", to: "/import/transfer" },
  { from: "/create/adopt", to: "/import/adopt" },
  { from: "/inst/:name", to: p => `/inst/${encodeURIComponent(p.name)}/console` },
  { from: "/inst/:name/backups", to: p => `/inst/${encodeURIComponent(p.name)}/world/backups` },
  { from: "/inst/:name/worldmap", to: p => `/inst/${encodeURIComponent(p.name)}/world/map` },
  { from: "/inst/:name/map", to: p => `/inst/${encodeURIComponent(p.name)}/world/map` },
  { from: "/inst/:name/common", to: p => `/inst/${encodeURIComponent(p.name)}/settings/common` },
  { from: "/inst/:name/jvm", to: p => `/inst/${encodeURIComponent(p.name)}/settings/jvm` },
  { from: "/inst/:name/raw", to: p => `/inst/${encodeURIComponent(p.name)}/settings/raw` },
  { from: "/inst/:name/props", to: p => `/inst/${encodeURIComponent(p.name)}/settings/raw` },
  { from: "/inst/:name/gameai", to: p => `/inst/${encodeURIComponent(p.name)}/ext/gameai` },
  { from: "/inst/:name/companion", to: p => `/inst/${encodeURIComponent(p.name)}/ext/companion` },
  { from: "/inst/:name/music", to: p => `/inst/${encodeURIComponent(p.name)}/ext/music` },
  { from: "/inst/:name/mods", to: p => `/inst/${encodeURIComponent(p.name)}/addons` },
  { from: "/inst/:name/plugins", to: p => `/inst/${encodeURIComponent(p.name)}/addons` },
  // 旧界面 beta.3 以前的标签编号：老书签落到 addons
  { from: "/inst/:name/res", to: p => `/inst/${encodeURIComponent(p.name)}/addons` },
  { from: "/inst/:name/cart", to: p => `/inst/${encodeURIComponent(p.name)}/addons` },
  { from: "/settings", to: "/settings/tunnels" }, // 裸 #/settings 落到第一个分类（路由改成 :sec/:sub? 后 :sec 必填）
  { from: "/tunnels", to: "/settings/tunnels" },
  { from: "/settings/startup", to: "/settings/about" },
  { from: "/settings/notify", to: "/settings/about" },
  { from: "/toolbox/skin-pack", to: "/toolbox/skin" },
  { from: "/toolbox/mrpack-export", to: "/toolbox/mrpack" },
];

// 路径一律整理成：以 / 开头、不带末尾的 /、每一段按 encodeURIComponent 编码（# 后面的中文浏览器会编码，这样比得上）。

const encodeSeg = s => { try { return encodeURIComponent(decodeURIComponent(s)); } catch { return encodeURIComponent(s); } };
const decodeSeg = s => { try { return decodeURIComponent(s); } catch { return s; } };

export function normalize(path) {
  const segs = String(path || "").replace(/^#/, "").split("/").filter(Boolean);
  return "/" + segs.map(encodeSeg).join("/");
}

// "/inst/:name/:tab"、"/toolbox/:tool?" 这样的写法 → 匹配函数（参数解码以后给）
function compile(pattern) {
  const parts = pattern.split("/").filter(Boolean);
  return path => {
    const segs = path.split("/").filter(Boolean);
    const params = {};
    for (let i = 0; i < Math.max(parts.length, segs.length); i++) {
      const p = parts[i];
      if (p === undefined) return null;
      if (p.startsWith(":")) {
        const opt = p.endsWith("?"), key = p.slice(1, opt ? -1 : undefined);
        if (segs[i] === undefined) { if (opt) continue; return null; }
        params[key] = decodeSeg(segs[i]);
      } else if (segs[i] === undefined || decodeSeg(segs[i]) !== p) return null;
    }
    return params;
  };
}

// 一次登记只编译一次。相同模板始终返回同一个路由对象，供 router.js 识别同页更新和复用加载结果。
export function createResolver(options) {
  const routes = options.routes.map(r => ({ ...r, match: compile(r.path) }));
  const aliases = (options.aliases || []).map(a => ({ ...a, match: compile(a.from) }));
  const { fallback } = options;

  // 路径 → { path（转过旧地址以后的）, route, params }。旧地址最多转几层；哪条都不认的去 fallback
  function resolve(path) {
    for (let hop = 0; hop < 8; hop++) {
      const alias = aliases.find(a => a.match(path));
      if (!alias) break;
      const params = alias.match(path);
      path = normalize(typeof alias.to === "function" ? alias.to(params) : alias.to);
    }
    for (const route of routes) {
      const params = route.match(path);
      if (params) return { path, route, params };
    }
    if (path === normalize(fallback)) throw new Error("fallback 不是登记过的地址：" + fallback);
    return resolve(normalize(fallback));
  }
  return resolve;
}
