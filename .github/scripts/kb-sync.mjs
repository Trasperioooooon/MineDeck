// 把官网上整理好、发布了的排错条目取回来，写进 website/data/kb.json。由 .github/workflows/kb-sync.yml 每天跑一次。
// 方向是 GitHub 去取，不是服务器来推：服务器上不用放能写仓库的密钥。取回来的当外来数据看，格式不对一个字都不写。
// 用法：node .github/scripts/kb-sync.mjs [--url=地址] [--out=文件] [--force]
import { existsSync, readFileSync, writeFileSync } from "node:fs";

const arg = (k, d) => (process.argv.find(a => a.startsWith(`--${k}=`)) || "").slice(k.length + 3) || d;
const URL_ = arg("url", "https://minedeck.cn/api/kb"), OUT = arg("out", "website/data/kb.json"), FORCE = process.argv.includes("--force");
const MAX = 5 << 20;

const str = (v, max, name) => {
  if (typeof v !== "string" || v.length > max) throw new Error(`${name} 不对`);
  return v;
};
const strs = (v, name) => {
  if (!Array.isArray(v) || v.length > 500) throw new Error(`${name} 不对`);
  return v.map(x => str(x, 300, name));
};

/** 只抄认得的字段；有一条不对就整份不要。 */
export function clean(raw) {
  if (!raw || raw.schema !== "minedeck.kb/v1" || !Array.isArray(raw.entries) || !Array.isArray(raw.categories)) throw new Error("不是排错条目的格式");
  const categories = raw.categories.map(c => ({ id: str(c.id, 40, "大类编号"), name: str(c.name, 40, "大类名字") }));
  const known = new Set(categories.map(c => c.id)), seen = new Set();
  const entries = raw.entries.map(e => {
    const slug = str(e.slug, 80, "短名");
    if (!/^[a-z0-9]+(-[a-z0-9]+)*$/.test(slug) || seen.has(slug)) throw new Error(`短名不对或重复：${slug.slice(0, 80)}`);
    seen.add(slug);
    if (!known.has(e.category)) throw new Error(`${slug}：没有这个大类`);
    return {
      slug, category: e.category, title: str(e.title, 200, slug), symptom: str(e.symptom, 4000, slug), cause: str(e.cause, 4000, slug), fix: str(e.fix, 4000, slug),
      cores: strs(e.cores, slug), ...(e.mcMin ? { mcMin: str(e.mcMin, 20, slug) } : {}), ...(e.mcMax ? { mcMax: str(e.mcMax, 20, slug) } : {}),
      mods: strs(e.mods, slug), prints: strs(e.prints, slug), reports: Number.isInteger(e.reports) && e.reports >= 0 ? e.reports : 0, updated: str(e.updated, 40, slug),
    };
  });
  return { schema: raw.schema, updated: str(raw.updated, 40, "更新时间"), categories, entries };
}

async function load() {
  let last;
  for (let i = 0; i < 4; i++) { // 从国外连国内的服务器，偶尔会断
    if (i) await new Promise(r => setTimeout(r, i * 5000));
    try {
      const r = await fetch(URL_, { headers: { "User-Agent": "MineDeck-kb-sync" }, redirect: "error", signal: AbortSignal.timeout(60000) });
      if (r.status === 404) return null;
      if (!r.ok) throw new Error(`HTTP ${r.status}`);
      const text = await r.text();
      if (text.length > MAX) throw new Error("内容太大");
      return JSON.parse(text);
    } catch (e) { last = e; }
  }
  throw last;
}

const raw = await load();
if (!raw) {
  console.log("服务还没有上线，这次跳过");
} else {
  const kb = clean(raw), next = JSON.stringify(kb, null, 1) + "\n", old = existsSync(OUT) ? readFileSync(OUT, "utf8") : "";
  const had = old ? JSON.parse(old).entries.length : 0;
  // 一下子少了一半，多半是服务器那头出了事
  if (!FORCE && had >= 10 && kb.entries.length < had / 2) throw new Error(`条目从 ${had} 条变成 ${kb.entries.length} 条，不写。确实要减的手动跑一次并勾上 force`);
  if (next === old) console.log(`没有变化，共 ${had} 条`);
  else {
    writeFileSync(OUT, next);
    console.log(`从 ${had} 条更新到 ${kb.entries.length} 条`);
  }
}
