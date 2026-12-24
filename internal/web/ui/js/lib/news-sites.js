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
  ".coreprotect.net",
  ".essentialsx.net",
  ".skinsrestorer.net",
  ".mvplugins.org",
  ".bluecolored.de",
];

const MAX_URL = 500;
const BAD = /[^\x21-\x7e]|["'\\<>]|%(?![0-9A-Fa-f]{2})/;

/**
 * 解析一个外链，不合格给 null。规矩同后端的 webURL（internal/news/feed.go）：写全 https:// 的绝对地址，可打印的 ASCII，
 * 主机名只用字母、数字、连字符和点，不带账号密码（「https://modrinth.com@别的站/」这种写法会让人看错去哪）。
 * new URL 会把少斜杠、多斜杠的，写坏的转义，主机名里的 ; & 这些也认下来，所以先查一遍字面。
 * 给回来的这个 URL 对象，判断看它、确认框写它、打开也用它，三处是同一个地址。
 */
export function parseLink(href) {
  const s = String(href ?? "");
  if (!/^https:\/\/[a-z0-9.-]+(?::\d+)?(?:[/?#]|$)/i.test(s) || s.length > MAX_URL || BAD.test(s)) return null;
  let u;
  try { u = new URL(s); } catch { return null; }
  return u.hostname && !u.username && !u.password ? u : null;
}

/**
 * parseLink 给回来的地址点了能不能直接打开：默认端口，主机名在名单里。比的是解析以后的主机名，不在整串地址里找字。
 * 手里已经有解析结果的用这个，不要把 u.href 再交给 isTrusted 解析一遍：new URL 会把 { }（新一些的浏览器还有 ^ `）转成 %xx、给光有域名的补上 /，
 * 地址因此变长，过了 MAX_URL 再解析就不认了，判断和确认框会对不上要打开的那个地址。
 */
export function trustedURL(u) {
  if (!u || u.port) return false;
  const host = u.hostname.toLowerCase();
  return SITES.some(s => (s.startsWith(".") ? host === s.slice(1) || host.endsWith(s) : host === s));
}

/** 一个还没解析的地址点了能不能直接打开。 */
export function isTrusted(href) {
  return trustedURL(parseLink(href));
}
