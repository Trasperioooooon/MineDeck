// 资讯里的外链点了能不能直接打开：下面这份名单里的网站直接开，别的先弹确认框、把域名写全。
// 资讯内容从网上取，链接指到哪由内容决定，所以名单跟着程序走，不随内容下发。
// 官网编 feed.json 的脚本（website/news/build-feed.mjs）引同一份，写内容的人当场知道哪条链接会弹确认框。

// 以点开头的连子域名一起算，不带点的只认这一个主机名。
// 谁都能在它下面开子域名的站（github.io、gitbook.io、readthedocs.io 这类）只能写全主机名，不能写成带点的。
export const SITES = [
  ".minedeck.cn",
  ".modrinth.com",
  "github.com",
  ".minecraft.net",
  ".minecraft.wiki",
  ".mcmod.cn",
  ".papermc.io",
  ".fabricmc.net",
  ".neoforged.net",
  ".minecraftforge.net",
  ".bukkit.org",
  ".spigotmc.org",
  ".curseforge.com",
  ".enginehub.org",
  ".geysermc.org",
  ".luckperms.net",
  ".lucko.me",
  ".modrepo.de",
];

/**
 * 解析一个外链。只认 https 和 http 的绝对地址，不收带账号密码的（「https://modrinth.com@别的站/」这种写法会让人看错去哪）。
 * 不合格给 null。
 */
export function parseLink(href) {
  let u;
  try { u = new URL(String(href ?? "")); } catch { return null; }
  if (u.protocol !== "https:" && u.protocol !== "http:") return null;
  if (!u.hostname || u.username || u.password) return null;
  return u;
}

/** 点了能不能直接打开：https、默认端口、主机名在名单里。比的是解析以后的主机名，不在整串地址里找字。 */
export function isTrusted(href) {
  const u = parseLink(href);
  if (!u || u.protocol !== "https:" || u.port) return false;
  const host = u.hostname.toLowerCase();
  return SITES.some(s => (s.startsWith(".") ? host === s.slice(1) || host.endsWith(s) : host === s));
}
