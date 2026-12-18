// 服务器详情页 →「文件」草图（2026-12-16，等作者定；方案在 docs/计划/2026-12-16-文件管理.md，要作者定的在它的第八节）。
// 外壳：detail.html 里新加一个标签「文件」（files），放在「定时任务」和「设置」之间，游戏服、代理端、原版都有。地址 ?tab=files。
//
// 这一页：最上面一行是路径（点哪一段回到哪一层）和右边的筛选框、图标按钮；中间一栏是列表（一行 36 高：勾选、图标、名字、大小、修改时间、「···」）；
// 最底下一行淡字（这一层几项、文件合计多大；任务占着时换成原因；上传、压缩时换成进度）。
//   · 点名字打开：文件夹进去，文本文件在同一栏里换成编辑区（就是「代理配置」那个编辑区和保存条）；别的文件名字不是链接，悬停说只能下载。
//   · 点行的空白处或勾选框是选中；选了东西以后，右边的按钮逐项换成「已选 N 项」和批量的下载、复制到、移动到、压缩、删除、取消选择。
//   · 右键或「···」出菜单；条件不满足的项灰着、点了弹原因（规范第九节）。
//   · 新建、改名在行里改：回车确定、Esc 放弃；名字不能用就描红、晃一下、后面一句原因。
//   · 上传：按钮选文件或文件夹，或者从资源管理器拖进栏里（拖进来是真的：单子里列的是真拖进来的文件）；先弹一张单子再传。
//   · 删除先问一句，移进「最近删除」；右上角「最近删除」能恢复、彻底删除。
//
// 列表的数据是真的：照仓库外测试文件夹里三台测试服务器（Paper 1.21.1、Velocity、Forge 1.20.1）的文件夹，名字、大小、修改时间都是那里取的
// （logs 里少列了几份旧日志）。不是真的、标明了的：Paper 那台的 `.minedeck`（那台还没改过配置，没有这个文件夹，照 Velocity 那台补的）；
// 原版没有测试服务器，照 Paper 那份去掉 Paper 自己的文件；「最近删除」里的几次、上传单子里的预设文件（点按钮、拖文件进来时是真的）；
// 编辑区只带了 bukkit.yml、commands.yml、eula.txt、两份插件配置和 velocity.toml 前 45 行的真内容（bStats 的 serverUuid 换成了全 0），别的文件打开是一行说明。
//
// 左下角第三条切换条看各种样子：&fm= 列表 / sel 已选 / edit 编辑 / menu 右键菜单 / new 新建 / up 上传前 / prog 上传中 / drop 拖进来 /
// move 移动到 / trash 最近删除 / empty 空文件夹 / busy 任务占着；&who= 本机 / lan 局域网·可改 / lanro 局域网·只读 / lanoff 局域网·未开。
// 服务器开着还是停着用左上角第一条（默认运行中：存档和插件 jar 上了锁）。局域网那几种照方案第八节第 4 条的甲（保留遮挡）画的。
(() => {
  window.DETAIL_TABS = window.DETAIL_TABS || {};
  // 程序里还没有的图标（16 格、1.3 粗，同 app.js 的 ICON）
  Object.assign(window.EXTRA_ICONS = window.EXTRA_ICONS || {}, {
    upload: '<path d="M8 10.2V2.6M5 5.4l3-2.8 3 2.8"/><path d="M2.6 9.8v2.4c0 .7.5 1.2 1.2 1.2h8.4c.7 0 1.2-.5 1.2-1.2V9.8"/>',
    folderPlus: '<path d="M2 4.2c0-.7.5-1.2 1.2-1.2h2.9l1.5 1.6h5.2c.7 0 1.2.5 1.2 1.2v6c0 .7-.5 1.2-1.2 1.2H3.2C2.5 13 2 12.5 2 11.8z"/><path d="M8 7.1v3.8M6.1 9h3.8"/>',
    filePlus: '<path d="M9.2 2H4.4c-.7 0-1.2.5-1.2 1.2v9.6c0 .7.5 1.2 1.2 1.2h7.2c.7 0 1.2-.5 1.2-1.2V5.6z"/><path d="M9.2 2v3.6h3.6M8 7.9v3.8M6.1 9.8h3.8"/>',
    archive: '<rect x="2" y="2.6" width="12" height="3" rx=".8"/><path d="M3 5.6v6.8c0 .6.4 1 1 1h8c.6 0 1-.4 1-1V5.6M6.6 8.2h2.8"/>',
    moveTo: '<path d="M2 4.2c0-.7.5-1.2 1.2-1.2h2.9l1.5 1.6h5.2c.7 0 1.2.5 1.2 1.2v6c0 .7-.5 1.2-1.2 1.2H3.2C2.5 13 2 12.5 2 11.8z"/><path d="M5.8 9h4.4M8.6 7.4L10.2 9l-1.6 1.6"/>',
    edit: '<path d="M10.6 2.8l2.6 2.6-7.4 7.4-3.2.6.6-3.2z"/>',
    trashBack: '<path d="M2.8 4.4h10.4M6.2 4.4V2.9h3.6v1.5M4.1 4.4l.6 8.4c0 .4.4.7.8.7h5c.4 0 .8-.3.8-.7l.6-8.4"/><path d="M6.3 10.3a1.9 1.9 0 103.5-1.1M10 7.4v1.8H8.2"/>',
    unzip: '<rect x="2" y="2.6" width="12" height="3" rx=".8"/><path d="M3 5.6v6.8c0 .6.4 1 1 1h8c.6 0 1-.4 1-1V5.6"/><path d="M8 7.4v4M6.4 9.8L8 11.4l1.6-1.6"/>',
  });
  const EASE_IN = "cubic-bezier(.4, 0, 1, 1)", EASE_OUT = "cubic-bezier(.2, .7, .2, 1)", SLIDE = "cubic-bezier(.3, .7, .2, 1)";
  const esc = s => String(s).replace(/[&<>"]/g, c => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" })[c]);
  const $ = (s, r = document) => r.querySelector(s), $$ = (s, r = document) => [...r.querySelectorAll(s)];
  const fmtSize = b => b < 1024 ? `${b} B` : b < 1048576 ? `${(b / 1024).toFixed(1)} KB` : b < 1073741824 ? `${(b / 1048576).toFixed(1)} MB` : `${(b / 1073741824).toFixed(2)} GB`;
  const LIMIT = 4 * 1073741824; // 上传单次合计上限（方案第八节第 7 条）
  const EDIT_MAX = 2 * 1048576;
  const rise = (el, i = 0, dy = 5) => el.animate([{ opacity: 0, transform: `translateY(${dy}px)` }, { opacity: 1, transform: "none" }], { duration: 220, delay: i * 22, easing: EASE_OUT, fill: "backwards" });
  const sink = (el, dy = -5) => el.animate([{ opacity: 1, transform: "none" }, { opacity: 0, transform: `translateY(${dy}px)` }], { duration: 90, easing: EASE_IN, fill: "forwards" });
  const shake = el => el?.animate([{ transform: "none" }, { transform: "translateX(-6px)" }, { transform: "translateX(5px)" }, { transform: "translateX(-3px)" }, { transform: "none" }], { duration: 360, easing: SLIDE });

  // ================= 数据：三台测试服务器的真文件夹 =================
  const F = (n, s, t) => ({ n, s, t });
  const D = (n, t, c = null) => ({ n, t, d: true, c }); // c 是 null：草图里没带这一层（点进去说明一句）
  const gz = (pairs, t0) => pairs.map(([n, s, t]) => F(n + ".log.gz", s, t || t0));
  const PAPER = () => [
    D(".minedeck", "12-13 18:41", [D("config-backups", "12-13 18:41", [F("bukkit.yml~20261213-184102.311", 697, "12-13 18:41")]), D("已删除", "12-13 18:41", [])]),
    F("banned-ips.json", 2, "12-13 18:41"), F("banned-players.json", 2, "12-13 18:41"), F("bukkit.yml", 697, "12-13 18:41"),
    D("cache", "12-12 21:02", [F("mojang_1.21.1.jar", 51627615, "12-12 21:02")]),
    F("commands.yml", 104, "12-13 18:41"),
    D("config", "12-13 18:41", [F("paper-global.yml", 4087, "12-13 18:41"), F("paper-world-defaults.yml", 8507, "12-13 18:41")]),
    F("eula.txt", 96, "12-12 20:52"), F("help.yml", 0, "12-12 21:03"), F("instance.json", 477, "12-13 18:43"),
    D("libraries", "12-12 21:02", ["com", "commons-codec", "commons-io", "commons-lang", "io", "it", "javax", "me", "net", "org"].map(n => D(n, "12-12 21:02"))),
    D("logs", "12-13 18:43", [...gz([["2026-12-12-1", 1765, "12-13 01:07"], ["2026-12-13-1", 1539, "12-13 01:21"], ["2026-12-13-2", 1839, "12-13 02:08"], ["2026-12-13-3", 1763, "12-13 02:19"],
      ["2026-12-13-8", 1752, "12-13 02:59"], ["2026-12-13-9", 1757, "12-13 10:38"], ["2026-12-13-10", 1755, "12-13 10:41"], ["2026-12-13-11", 1765, "12-13 11:13"], ["2026-12-13-12", 1745, "12-13 12:13"],
      ["2026-12-13-13", 1754, "12-13 13:31"], ["2026-12-13-14", 1785, "12-13 16:57"], ["2026-12-13-15", 1755, "12-13 17:06"], ["2026-12-13-16", 1750, "12-13 17:08"], ["2026-12-13-17", 1745, "12-13 18:39"],
      ["2026-12-13-18", 1761, "12-13 18:40"], ["2026-12-13-19", 1753, "12-13 18:41"]]), F("latest.log", 6745, "12-13 18:43")]),
    F("ops.json", 2, "12-13 18:41"), F("permissions.yml", 0, "12-12 21:03"),
    D("plugins", "12-13 01:21", [
      D(".paper-remapped", "12-13 18:43", [D("extra-plugins", "12-13 18:43"), F("index.json", 232, "12-13 18:43"), D("libraries", "12-13 18:43"), D("mappings", "12-12 21:02"),
        D("remap-classpath", "12-12 21:03"), D("unknown-origin", "12-13 18:43"), F("voicechat-bukkit-2.6.25.jar", 939084, "12-13 01:21")]),
      D("bStats", "12-12 21:03", [F("config.yml", 337, "12-12 21:03")]),
      D("spark", "12-12 21:03", [F("config.json", 117, "12-12 21:03"), D("tmp-client", "12-12 21:03", [])]),
      D("voicechat", "12-13 11:13", [F("translations.properties", 1624, "12-13 18:41"), F("voicechat-server.properties", 2904, "12-13 18:41"), F("voicechat-server.properties.bak", 2919, "12-13 11:13")]),
      F("voicechat-bukkit-2.6.25.jar", 939410, "12-13 01:21")]),
    F("run.bat", 331, "12-12 20:52"), F("server.jar", 49394394, "12-12 20:52"), F("server.properties", 1454, "12-13 18:41"), F("spigot.yml", 4920, "12-13 18:41"),
    F("usercache.json", 2, "12-13 18:41"), F("version_history.json", 52, "12-12 21:03"),
    D("versions", "12-12 21:02", [D("1.21.1", "12-12 21:02")]), F("whitelist.json", 2, "12-12 21:03"),
    D("world", "12-13 18:43", [D("data", "12-12 21:08"), D("datapacks", "12-12 21:03", []), D("entities", "12-12 21:08"), F("level.dat", 1506, "12-13 18:43"), F("level.dat_old", 1510, "12-13 18:40"),
      F("paper-world.yml", 223, "12-13 18:41"), D("playerdata", "12-12 21:03"), D("poi", "12-12 21:24"), D("region", "12-12 21:08"), F("session.lock", 3, "12-13 18:41"), F("uid.dat", 16, "12-12 21:03")]),
    D("world_nether", "12-13 18:43", [D("DIM-1", "12-12 21:08"), F("level.dat", 1502, "12-13 18:43"), F("level.dat_old", 1506, "12-13 18:40"), F("paper-world.yml", 231, "12-13 18:41"),
      F("session.lock", 3, "12-13 18:41"), F("uid.dat", 16, "12-12 21:03")]),
    D("world_the_end", "12-13 18:43", [D("DIM1", "12-12 21:08"), F("level.dat", 1559, "12-13 18:43"), F("level.dat_old", 1561, "12-13 18:40"), F("paper-world.yml", 229, "12-13 18:41"),
      F("session.lock", 3, "12-13 18:41"), F("uid.dat", 16, "12-12 21:03")]),
  ];
  const LANGS = [["", 5350], ["_ar_SA", 5925], ["_bg_BG", 7002], ["_cs_CZ", 5121], ["_da_DK", 5123], ["_de_DE", 5535], ["_es_ES", 5398], ["_et_EE", 5030], ["_fi_FI", 5406], ["_fr_FR", 5480]];
  const VELOCITY = () => [
    D(".minedeck", "12-15 22:51", [D("config-backups", "12-16 00:20", ["20261215-225134.749", "20261215-225135.983", "20261216-002038.864", "20261216-002040.112", "20261216-002045.914"]
      .map(t => F("velocity.toml.kept~" + t, 8639, `${t.slice(4, 6)}-${t.slice(6, 8)} ${t.slice(9, 11)}:${t.slice(11, 13)}`)))]),
    F("forwarding.secret", 12, "12-13 12:22"), F("instance.json", 464, "12-13 18:41"),
    D("lang", "12-13 12:22", LANGS.map(([s, b]) => F(`messages${s}.properties`, b, "12-13 12:22"))),
    D("logs", "12-14 15:53", [...gz([["2026-12-13-1", 708, "12-13 13:33"], ["2026-12-13-2", 483, "12-13 13:33"], ["2026-12-13-3", 479, "12-14 15:53"]]), F("latest.log", 1290, "12-14 15:53")]),
    D("plugins", "12-13 12:22", [D("bStats", "12-13 12:22", [F("config.txt", 585, "12-13 12:22")])]),
    F("run.bat", 334, "12-12 20:53"), F("server.jar", 42533469, "12-13 13:33"), F("velocity.toml", 8639, "12-16 00:20"),
  ];
  const FORGE = () => [
    F("banned-ips.json", 2, "12-14 14:06"), F("banned-players.json", 2, "12-14 14:06"),
    D("config", "12-13 01:31", [F("fml.toml", 1146, "12-14 14:06"), D("voicechat", "12-13 16:58", [F("translations.properties", 1182, "12-14 14:06"),
      F("voicechat-server.properties", 3072, "12-14 14:06"), F("voicechat-server.properties.bak", 3087, "12-13 16:58")])]),
    D("defaultconfigs", "12-13 01:29", []), F("eula.txt", 96, "12-13 01:28"),
    F("forge-1.20.1-47.4.20-installer.jar.log", 680160, "12-14 14:08"), F("forge-1.20.1-47.4.29-installer.jar.log", 680163, "12-14 14:06"), F("forge-1.20.1-47.4.9-installer.jar.log", 679967, "12-13 17:37"),
    F("instance.json", 481, "12-13 17:08"), D("libraries", "12-13 01:27"),
    D("logs", "12-14 14:06", gz([["2026-12-13-2", 2314, "12-14 13:24"], ["2026-12-13-3", 2396, "12-13 18:43"], ["2026-12-13-4", 2411, "12-13 17:39"], ["2026-12-13-5", 2508, "12-13 17:38"],
      ["2026-12-13-6", 2497, "12-13 17:35"], ["2026-12-13-7", 2416, "12-13 17:33"], ["2026-12-13-8", 2341, "12-13 17:32"], ["2026-12-13-9", 2349, "12-13 17:07"], ["2026-12-13-10", 2461, "12-13 16:58"],
      ["2026-12-13-11", 2171, "12-13 01:32"], ["2026-12-13-12", 3101, "12-13 01:30"], ["2026-12-14-1", 2402, "12-14 14:06"]])),
    D("mods", "12-13 01:31", [F("voicechat-forge-1.20.1-2.6.22.jar", 4923439, "12-13 01:31")]),
    F("ops.json", 2, "12-14 14:06"), F("run.bat", 352, "12-13 01:28"), F("run.sh", 366, "12-14 14:08"), F("server.properties", 1332, "12-14 14:06"),
    F("user_jvm_args.txt", 38, "12-13 18:42"), F("usercache.json", 2, "12-14 14:06"), F("whitelist.json", 2, "12-13 01:30"),
    D("world", "12-14 14:07", [D("DIM-1", "12-13 01:30"), D("DIM1", "12-13 01:30"), D("data", "12-13 01:30"), D("datapacks", "12-13 01:29", []), D("entities", "12-13 01:30"),
      F("level.dat", 36903, "12-14 14:07"), F("level.dat_old", 36902, "12-14 14:06"), D("playerdata", "12-13 01:30"), D("poi", "12-13 01:31"), D("region", "12-13 01:30"),
      D("serverconfig", "12-13 01:32"), F("session.lock", 3, "12-14 14:06")]),
  ];
  // 原版没有测试服务器：照 Paper 那份去掉 Paper 自己的文件（示例）
  const PAPER_ONLY = new Set(["bukkit.yml", "cache", "commands.yml", "config", "help.yml", "permissions.yml", "plugins", "spigot.yml", "version_history.json", "world_nether", "world_the_end"]);
  const VANILLA = () => PAPER().filter(x => !PAPER_ONLY.has(x.n));
  const TREE = { paper: PAPER, forge: FORGE, vanilla: VANILLA, proxy: VELOCITY };

  // 编辑区里的真内容（照测试服务器上的文件；velocity.toml 只带前 45 行）
  const BUKKIT = "settings:\n  allow-end: true\n  warn-on-overload: true\n  permissions-file: permissions.yml\n  update-folder: update\n  plugin-profiling: false\n  connection-throttle: 4000\n"
    + "  query-plugins: true\n  deprecated-verbose: default\n  shutdown-message: Server closed\n  minimum-api: none\n  use-map-color-cache: true\nspawn-limits:\n  monsters: 70\n  animals: 10\n"
    + "  water-animals: 5\n  water-ambient: 20\n  water-underground-creature: 5\n  axolotls: 5\n  ambient: 15\nchunk-gc:\n  period-in-ticks: 600\nticks-per:\n  animal-spawns: 400\n"
    + "  monster-spawns: 1\n  water-spawns: 1\n  water-ambient-spawns: 1\n  water-underground-creature-spawns: 1\n  axolotl-spawns: 1\n  ambient-spawns: 1\n  autosave: 6000\naliases: now-in-commands.yml\n";
  const VELO = "# Config version. Do not change this\nconfig-version = \"2.9\"\n\n# What port should the proxy be bound to? By default, we'll bind to all addresses on port 25565.\nbind = \"0.0.0.0:25565\"\n\n"
    + "# What should be the MOTD? This gets displayed when the player adds your server to\n# their server list. Only MiniMessage format is accepted.\nmotd = \"<#09add3>A Velocity Server\"\n\n"
    + "# What should we display for the maximum number of players? (Velocity does not support a cap\n# on the number of players online.)\nshow-max-players = 500\n\n"
    + "# Should we authenticate players with Mojang? By default, this is on.\nonline-mode = true\n\n# Should the proxy enforce the new public key security standard? By default, this is on.\nforce-key-authentication = true\n\n"
    + "# If client's ISP/AS sent from this proxy is different from the one from Mojang's\n# authentication server, the player is kicked. This disallows some VPN and proxy\n# connections but is a weak form of protection.\nprevent-client-proxy-connections = false\n\n"
    + "# Should we forward IP addresses and other data to backend servers?\n# Available options:\n# - \"none\":        No forwarding will be done. All players will appear to be connecting\n#                  from the proxy and will have offline-mode UUIDs.\n"
    + "# - \"legacy\":      Forward player IPs and UUIDs in a BungeeCord-compatible format. Use this\n#                  if you run servers using Minecraft 1.12 or lower.\n"
    + "# - \"bungeeguard\": Forward player IPs and UUIDs in a format supported by the BungeeGuard\n#                  plugin. Use this if you run servers using Minecraft 1.12 or lower, and are\n#                  unable to implement network level firewalling (on a shared host).\n"
    + "# - \"modern\":      Forward player IPs and UUIDs as part of the login process using\n#                  Velocity's native forwarding. Only applicable for Minecraft 1.13 or higher.\nplayer-info-forwarding-mode = \"NONE\"\n\n"
    + "# If you are using modern or BungeeGuard IP forwarding, configure a file that contains a unique secret here.\n# The file is expected to be UTF-8 encoded and not empty.\nforwarding-secret-file = \"forwarding.secret\"\n";
  const CONTENT = {
    "bukkit.yml": BUKKIT,
    "commands.yml": "command-block-overrides: []\nignore-vanilla-permissions: false\naliases:\n  icanhasbukkit:\n  - version $1-\n",
    "eula.txt": "# 用户已在 MineDeck 中确认同意 Minecraft EULA (https://aka.ms/MinecraftEULA)\neula=true\n",
    "plugins/spark/config.json": '{\n  "_header": "spark configuration file - https://spark.lucko.me/docs/Configuration",\n  "backgroundProfiler": true\n}\n',
    "plugins/bStats/config.yml": "# bStats collects some data for plugin authors like how many servers are using their plugins.\n# To honor their work, you should not disable it.\n"
      + "# This has nearly no effect on the server performance!\n# Check out https://bStats.org/ to learn more :)\n\nenabled: true\nserverUuid: 00000000-0000-0000-0000-000000000000\nlogFailedRequests: false\n",
    "velocity.toml": VELO,
  };
  const NO_CONTENT = "（草图里没带这份文件的内容）";

  // ================= 规则（同方案第二、四节） =================
  const TEXT_RE = /\.(ya?ml|toml|json5?|jsonc|properties|txt|cfg|conf|ini|snbt|log|md|sh|bat|mcmeta)$/i;
  const isText = (n, s) => (TEXT_RE.test(n.replace(/\.(bak|old)$/i, "")) || n === "forwarding.secret") && s <= EDIT_MAX;
  const isZip = n => /\.zip$/i.test(n);
  const isJar = n => /\.jar$/i.test(n);
  const iconOf = x => x.d ? "folder" : isZip(x.n) ? "archive" : isJar(x.n) ? "package" : x.n === "forwarding.secret" ? "key" : "doc";
  // MineDeck 自己的文件（只读）：根上的这几份，以及整个 .minedeck、config/minedeck
  const OWN_ROOT = {
    "instance.json": "该服务器在 MineDeck 中的设置，仅可查看和下载",
    "run.bat": "启动脚本，由 MineDeck 根据「设置 → 启动与内存」生成，仅可查看和下载",
    "user_jvm_args.txt": "启动参数，请在「设置 → 启动与内存」中修改，此处仅可查看和下载",
    "gameai.json": "游戏内 AI 的设置，仅可查看和下载", "gameai-state.json": "游戏内 AI 的用量记录，仅可查看和下载",
  };
  const OWN_DIR = { ".minedeck": "MineDeck 的配置备份、换地图恢复点与已删除的文件，仅可查看和下载；已删除的文件请在「最近删除」中处理", "config/minedeck": "MineDeck 与模组通信所用的端口和令牌，仅可查看和下载" };
  const WORLDS = new Set(["world", "world_nether", "world_the_end"]);

  let C = null, S = null;
  const who = () => { const w = C?.QS.get("who"); return ["lan", "lanro", "lanoff"].includes(w) ? w : C?.QS.get("from") === "lan" ? "lan" : "local"; };
  const lan = () => who() !== "local";
  const running = () => C && C.st !== "stopped";
  const relOf = (path, n) => [...path, n].join("/");
  const top = rel => rel.split("/")[0];
  const containsJar = x => x.d && (x.c || []).some(y => (!y.d && isJar(y.n)) || containsJar(y));
  // 整页的写有没有被拦（任务占着、局域网只读或没开）
  function writeHold() {
    if (who() === "lanoff") return "开服电脑未允许局域网设备浏览文件";
    if (S.busy) return `正在${S.busy}，完成后方可修改文件`;
    if (who() === "lanro") return "开服电脑未允许局域网设备修改文件";
    return "";
  }
  // 局域网读不到的（方案第八节第 4 条甲）
  function readLock(path, x) {
    if (!lan()) return "";
    const rel = relOf(path, x.n);
    // .minedeck 整个不给局域网读：配置备份、删掉或被覆盖的文件（进了「最近删除」）里都可能有转发密钥的旧内容，按文件身份也认不出来了
    if (rel.startsWith(".minedeck/")) return "局域网设备不能查看 MineDeck 的内部文件（其中可能含有转发密钥的旧备份）";
    if (rel === "config/minedeck" || rel.startsWith("config/minedeck/")) return "局域网设备不能查看 MineDeck 与模组之间的令牌";
    return "";
  }
  // 这一项能不能改、删、改名、移走（不看整页的拦）：MineDeck 自己的、开着的存档、开着的插件 jar、局域网的转发密钥
  function lockOf(path, x) {
    const rel = relOf(path, x.n), t = top(rel);
    if (!path.length && OWN_ROOT[x.n]) return OWN_ROOT[x.n];
    for (const [d, why] of Object.entries(OWN_DIR)) if (rel === d || rel.startsWith(d + "/")) return why;
    if (x.d && !path.length && x.n === "config" && (x.c || []).some(y => y.n === "minedeck")) return "其中含有 MineDeck 的内部文件（config/minedeck），不能整体重命名、移动或删除";
    if (running() && WORLDS.has(t) && C.S.core !== "velocity") return "服务器运行中，存档仅可查看和下载";
    if (running() && !path.length && !x.d && isJar(x.n)) return "服务器运行中，核心文件被占用，停止后方可修改";
    if (running() && (t === "plugins" || t === "mods") && ((!x.d && isJar(x.n)) || containsJar(x))) { const what = t === "mods" ? "模组" : "插件"; return x.d ? `服务器运行中，其中的${what}文件被占用，停止后方可重命名、移动或删除` : `服务器运行中，${what}文件被占用，停止后方可修改`; }
    if (lan() && !path.length && x.n === "forwarding.secret") return "转发密钥：局域网设备只能整份替换，不能查看、下载、复制或移动";
    return "";
  }
  // 往这一层里放东西（上传、新建、粘过来）行不行
  function intoHold(path) {
    const rel = path.join("/"), t = path[0];
    if (rel === ".minedeck" || rel.startsWith(".minedeck/") || rel === "config/minedeck" || rel.startsWith("config/minedeck/")) return "此处为 MineDeck 的内部文件夹，不能放入文件";
    if (running() && WORLDS.has(t) && C.S.core !== "velocity") return "服务器运行中，存档仅可查看和下载";
    return "";
  }
  const ERR_TIP = {
    "不能以点或空格结尾": "Windows 会自动去掉名称结尾的点和空格，保存下来就不是这个名称了",
    "不能使用 Windows 设备名": "Windows 不允许 CON、PRN、AUX、NUL、COM1～COM9、LPT1～LPT9 这些名称，带扩展名的（如 CON.txt）也不行",
    "已存在仅大小写不同的同名项": "Windows 不区分大小写，只差大小写的两个名称是同一个文件",
  };
  const errTip = e => ERR_TIP[e] || e;
  // 名字能不能用（同 internal/winname，外加同一层只差大小写算重名）
  const RESERVED = /^(con|prn|aux|nul|conin\$|conout\$|com[0-9¹²³]|lpt[0-9¹²³])( *\..*)?$/i;
  function nameBad(v, sibs, self) {
    // 原因一句短的（行里那一格放得下）；不允许的字是哪几个、设备名有哪些，悬停在那一格上看全
    if (!v) return "请输入名称";
    if (v !== v.replace(/[. ]+$/, "")) return "不能以点或空格结尾";
    if (/[<>:"/\\|?*\x00-\x1f]/.test(v)) return '不能含 < > : " / \\ | ? *';
    if (RESERVED.test(v)) return "不能使用 Windows 设备名";
    const hit = sibs.find(y => y !== self && y.n.toLowerCase() === v.toLowerCase());
    if (hit) return hit.n === v ? "已存在同名项" : "已存在仅大小写不同的同名项";
    return "";
  }

  // ================= 状态 =================
  function seed(ctx) {
    const fm = ctx.QS.get("fm") || "", key = `${ctx.kind}|${ctx.st}|${who()}|${fm}`;
    if (S && S.key === key) return;
    const tree = TREE[ctx.kind]();
    S = { key, fm, tree, path: [], sel: new Set(), sort: { k: "n", d: 1 }, q: "", view: "list", file: null, base: "", cur: "", saving: false, notice: "",
          busy: "", prog: null, drag: false, edit: null, done: "", trash: [], pick: "" };
    S.trash = [
      { id: 1, t: "12-16 15:02", items: ["plugins/voicechat/voicechat-server.properties.bak"], s: 2919 },
      { id: 2, t: "12-15 21:40", items: ["logs/2026-12-12-1.log.gz", "logs/2026-12-13-1.log.gz", "logs/2026-12-13-2.log.gz", "logs/2026-12-13-3.log.gz", "logs/2026-12-13-8.log.gz", "logs/2026-12-13-9.log.gz"], s: 10415 },
      { id: 3, t: "12-14 10:17", items: ["world_old"], s: 186_400_000 },
    ];
    const proxy = ctx.kind === "proxy";
    if (fm === "sel") S.sel = new Set(proxy ? ["lang", "logs"] : ctx.kind === "paper" ? ["bukkit.yml", "commands.yml", "spigot.yml"] : ["banned-ips.json", "banned-players.json", "ops.json"]);
    if (fm === "edit") { const f = proxy ? "velocity.toml" : ctx.kind === "paper" ? "bukkit.yml" : "eula.txt"; openFileState([], f); S.cur = proxy ? S.base.replace("show-max-players = 500", "show-max-players = 200") : ctx.kind === "paper" ? S.base.replace("monsters: 70", "monsters: 50") : S.base; }
    if (fm === "menu" || fm === "up" || fm === "prog") S.path = ctx.kind === "paper" ? ["plugins"] : ctx.kind === "forge" ? ["mods"] : proxy ? ["plugins"] : [];
    if (fm === "drop") { S.path = ctx.kind === "paper" ? ["plugins", "voicechat"] : []; S.drag = true; }
    if (fm === "move") S.sel = new Set([proxy ? "run.bat" : "commands.yml"].filter(n => tree.some(x => x.n === n)));
    if (fm === "move" && !S.sel.size) S.sel = new Set(["eula.txt"]);
    if (fm === "trash") S.view = "trash";
    if (fm === "empty") S.path = proxy ? ["plugins", "bStats"] : ["world", "datapacks"];
    if (fm === "busy") S.busy = "还原备份";
    if (fm === "prog") S.prog = { what: "上传", i: 2, n: 3, name: ctx.kind === "forge" ? "voicechat-forge-1.20.1-2.6.22.jar" : "voicechat-bukkit-2.6.25.jar", done: 2.4 * 1048576, total: 6.1 * 1048576 };
    if (fm === "new") S.edit = { kind: "mkdir", v: "CON", err: "不能使用 Windows 设备名" };
    if (proxy && fm === "empty") S.path = ["plugins", "bStats"]; // 代理端没有空文件夹：照样进 bStats 看（不是空的）
  }
  const nodeAt = path => { let c = S.tree; for (const n of path) { const x = (c || []).find(y => y.n === n && y.d); if (!x) return null; c = x.c; } return c; };
  const here = () => nodeAt(S.path);
  function rows() {
    const c = here(); if (!c) return null;
    const q = S.q.trim().toLowerCase(), k = S.sort.k, d = S.sort.d;
    return c.filter(x => !q || x.n.toLowerCase().includes(q)).sort((a, b) => (b.d ? 1 : 0) - (a.d ? 1 : 0)
      || (k === "s" ? ((a.s || 0) - (b.s || 0)) * d : k === "t" ? a.t.localeCompare(b.t) * d : a.n.localeCompare(b.n, "en", { sensitivity: "base" }) * d) || a.n.localeCompare(b.n));
  }
  function openFileState(path, n) {
    const rel = relOf(path, n);
    S.view = "edit"; S.file = { path: path.slice(), n, rel };
    // 转发密钥：本机打开看得到原文（草图里不放真密钥，照样是那一行说明）；局域网是「只能整份换」那一态，框里是空的
    S.base = S.cur = CONTENT[rel] ?? (rel === "forwarding.secret" && lan() ? "" : NO_CONTENT);
    S.notice = "";
  }

  // ================= 画 =================
  const ib = (ic, tip, act, hold = "", cls = "") => `<button type="button" class="fm-ib${cls ? " " + cls : ""}" data-fm="${act}" aria-label="${esc(tip.replace(/…$/, ""))}"`
    + (hold ? ` aria-disabled="true" data-hold="${esc(hold)}" title="${esc(hold)}"` : ` title="${esc(tip)}"`) + `><i data-ic="${ic}"></i></button>`;
  // 路径一段一组（data-k 认是不是同一段）：换文件夹时相同的前几段不动，只换后面变了的
  const CZ = `<span class="fm-cz"><i data-ic="chevronRight"></i></span>`;
  function crumbParts() {
    const p = [{ k: "/", cur: !S.path.length && S.view === "list", h: c => `<button type="button" class="fm-cs root${c ? " cur" : ""}" data-fm="cd" data-i="0"><i data-ic="folder"></i>服务器文件夹</button>` }];
    S.path.forEach((n, i) => p.push({ k: `d${i}/${n}`, cur: i === S.path.length - 1 && S.view === "list",
      h: c => `${CZ}<button type="button" class="fm-cs mono${c ? " cur" : ""}" data-fm="cd" data-i="${i + 1}">${esc(n)}</button>` }));
    if (S.view === "edit") p.push({ k: "f/" + S.file.n, cur: true, h: () => `${CZ}<span class="fm-cs mono cur">${esc(S.file.n)}</span>` });
    if (S.view === "trash") p.push({ k: "trash", cur: true, h: () => `${CZ}<span class="fm-cs cur">最近删除</span>` });
    return p;
  }
  const cg = x => `<span class="fm-cg" data-k="${esc(x.k)}">${x.h(x.cur)}</span>`;
  const crumbHTML = () => crumbParts().map(cg).join("");
  function actsHTML() {
    const wh = writeHold(), off = who() === "lanoff";
    if (S.view === "trash") return ib("x", "关闭最近删除", "close");
    if (S.view === "edit") {
      const x = (here() || []).find(y => y.n === S.file.n), dl = x && (lockOf(S.file.path, x) && lan() && x.n === "forwarding.secret") ? lockOf(S.file.path, x) : "";
      return ib("download", "下载", "dl1", dl) + ib("x", "关闭文件", "close");
    }
    if (S.sel.size) {
      const picked = (here() || []).filter(x => S.sel.has(x.n)), lk = picked.map(x => lockOf(S.path, x)).find(Boolean) || "";
      const secret = lan() && picked.some(x => x.n === "forwarding.secret" && !S.path.length) ? lockOf([], { n: "forwarding.secret" }) : "";
      const rdl = picked.map(x => readLock(S.path, x)).find(Boolean) || secret;
      return `<span class="fm-seln">已选 ${S.sel.size} 项</span>`
        + ib("download", "下载", "dlsel", rdl) + ib("copy", "复制到…", "copy", wh || rdl) + ib("moveTo", "移动到…", "move", wh || lk) + ib("archive", "压缩为 zip", "zip", wh || rdl || intoHold(S.path))
        + ib("trash", "删除", "del", wh || lk, "dgr") + `<span class="fm-vr"></span>` + ib("x", "取消选择", "unsel");
    }
    const ih = wh || (here() ? intoHold(S.path) : "") ;
    return `<label class="fm-q"${off ? ` aria-disabled="true"` : ""}><i data-ic="search"></i><input type="text" placeholder="筛选" aria-label="筛选本文件夹" spellcheck="false" value="${esc(S.q)}"${off ? " disabled" : ""}></label>`
      + ib("folderPlus", "新建文件夹", "mkdir", ih) + ib("filePlus", "新建文件", "mkfile", ih) + ib("upload", "上传…", "upload", ih) + ib("refresh", "刷新", "refresh", off ? wh : "")
      + `<span class="fm-vr"></span>` + ib("trashBack", "最近删除", "trash", off ? wh : "") + ib("folder", "打开服务器文件夹", "opendir", lan() ? "仅可在开服电脑上打开文件夹" : "");
  }
  function rowHTML(x) {
    const rk = readLock(S.path, x), lk = rk || lockOf(S.path, x), on = S.sel.has(x.n);
    const open = x.d ? !rk : isText(x.n, x.s) && !rk;
    const tipNm = !open && !x.d ? ` title="${x.s > EDIT_MAX && isText(x.n, 0) ? "文件超过 2 MB，无法在此编辑，可下载" : "无法在此查看，可下载"}"` : rk ? ` title="${esc(rk)}"` : "";
    const key = lan() && !S.path.length && x.n === "forwarding.secret";
    return `<div class="fm-row${on ? " on" : ""}${lk ? " locked" : ""}" data-n="${esc(x.n)}" data-k="${x.d ? "dir" : "file"}" role="row" aria-selected="${on}"${x.d && !rk ? ` data-drop="1"` : ""}>`
      + `<span class="fm-cbw"><button type="button" class="fm-cb${on ? " on" : ""}" data-fm="cb" aria-label="选择 ${esc(x.n)}"><i data-ic="check"></i></button></span>`
      + `<span class="fm-ic"><i data-ic="${iconOf(x)}"></i></span>`
      + `<span class="fm-nmw"><span class="fm-nm${open ? " go" : ""}"${open ? ` data-fm="open"` : ""}${tipNm}>${esc(x.n)}</span>`
      + (lk ? `<span class="fm-lk${key ? " key" : ""}" title="${esc(lk)}"><i data-ic="${key ? "key" : "lock"}"></i></span>` : "") + `</span>`
      + `<span class="fm-sz">${x.d ? "" : fmtSize(x.s)}</span><span class="fm-tm">${esc(x.t)}</span>`
      + `<button type="button" class="fm-more" data-fm="more" title="更多操作" aria-label="更多操作" aria-haspopup="menu"><i data-ic="more"></i></button></div>`;
  }
  function editRowHTML() {
    const e = S.edit;
    return `<div class="fm-row edit${e.err ? " bad" : ""}" data-edit="1"><span class="fm-cbw"></span><span class="fm-ic"><i data-ic="${e.kind === "mkfile" ? "doc" : "folder"}"></i></span>`
      + `<span class="fm-nmw"><input class="fm-in" value="${esc(e.v)}" spellcheck="false" aria-label="${e.kind === "mkdir" ? "新文件夹的名称" : e.kind === "mkfile" ? "新文件的名称" : "新名称"}"></span>`
      + (e.err ? `<span class="fm-err" title="${esc(errTip(e.err))}">${esc(e.err)}</span>` : `<span class="fm-sz"></span><span class="fm-tm"></span><span></span>`) + `</div>`;
  }
  const sortBtn = (k, label, cls = "") => `<button type="button" class="fm-hb${S.sort.k === k ? " on" : ""}${cls ? " " + cls : ""}" data-fm="sort" data-k="${k}">${label}${S.sort.k === k ? `<i data-ic="${S.sort.d > 0 ? "chevronUp" : "chevronDown"}"></i>` : ""}</button>`;
  function listHTML() {
    const list = rows();
    if (list === null) return emptyHTML("folder", "草图里没带这一层的内容", "测试服务器里这个文件夹是有内容的，草图只展开了常用的几层。");
    const all = list.length && list.every(x => S.sel.has(x.n)), part = !all && list.some(x => S.sel.has(x.n));
    const head = `<div class="fm-hd"><span class="fm-cbw"><button type="button" class="fm-cb${all ? " on" : part ? " part" : ""}" data-fm="all" aria-label="全选"><i data-ic="${part ? "minus" : "check"}"></i></button></span><span></span>`
      + sortBtn("n", "名称") + sortBtn("s", "大小", "r") + sortBtn("t", "修改时间", "tm") + `<span></span></div>`;
    const inner = !list.length && !S.q && !S.edit ? emptyHTML("folder", "文件夹为空", "") : `<div class="fm-lw lwrap"><div class="list" role="rowgroup">${bodyHTML(list)}</div><span class="thumb"></span></div>`;
    return head + inner;
  }
  function bodyHTML(list) {
    const body = (S.edit && S.edit.kind !== "rename" ? editRowHTML() : "") + list.map(x => S.edit?.kind === "rename" && S.edit.n === x.n ? editRowHTML() : rowHTML(x)).join("");
    return body + (!list.length && !S.edit && S.q ? `<div class="fm-tail">未找到名称包含「${esc(S.q)}」的项</div>` : "");
  }
  // 列表里加了、少了几项：别的行不动（不整块重画），只有新来的从下面淡进来（规范第七节「清单加减」）
  function refreshList(added = []) {
    const r = root(), list = r && $(".fm-lw .list", r), rs = rows();
    if (!list || S.view !== "list" || !rs || (!rs.length && !S.q && !S.edit)) { swapCol(1); paintFoot(); return; }
    const st = list.scrollTop; list.innerHTML = bodyHTML(rs); hy(list); list.scrollTop = st;
    added.forEach((n, i) => { const el = $$(".fm-row[data-n]", list).find(e => e.dataset.n === n); if (el) { if (i === 0 && (el.offsetTop < list.scrollTop || el.offsetTop + el.offsetHeight > list.scrollTop + list.clientHeight)) list.scrollTop = el.offsetTop - 8; rise(el, i); } });
    paintThin(); paintSel(); paintFoot();
  }
  function refreshTrash() {
    const r = root(), list = r && $(".fm-lw .list", r);
    if (!list || !S.trash.length) { swapCol(1); paintFoot(); return; }
    const t = document.createElement("div"); t.innerHTML = trashHTML(); list.innerHTML = $(".list", t).innerHTML; hy(list); paintThin(); paintFoot();
  }
  const emptyHTML = (ic, b, s, bad) => `<div class="fm-empty"><span class="fm-ei${bad ? " bad" : ""}"><i data-ic="${ic}"></i></span><b>${b}</b>${s ? `<span>${s}</span>` : ""}</div>`;
  function trashHTML() {
    const head = `<div class="fm-thd"><span>保留最近 10 次删除，更早的将被清除</span></div>`; // 「最近删除」路径上已经写了，这里不再写一遍
    if (!S.trash.length) return head + emptyHTML("trash", "暂无已删除的文件", "");
    const wh = writeHold();
    const row = b => {
      const shown = b.items.slice(0, 2).map(p => `<span class="mono">${esc(p)}</span>`).join("、");
      return `<div class="fm-tr" data-id="${b.id}"><span class="tt">${b.t}</span><span class="tw" title="${esc(b.items.join("\n"))}">${shown}${b.items.length > 2 ? `<small>等 ${b.items.length} 项</small>` : ""}</span>`
        + `<span class="ts">${fmtSize(b.s)}</span><span class="ta"><button type="button" class="fm-btn" data-fm="restore"${wh ? ` aria-disabled="true" data-hold="${esc(wh)}" title="${esc(wh)}"` : ` title="恢复至原位置；原位置已有同名项时，加编号放回"`}><i data-ic="restore"></i>恢复</button>`
        + ib("trash", "彻底删除", "purge", wh, "dgr") + `</span></div>`;
    };
    return head + `<div class="fm-lw lwrap"><div class="list">${S.trash.map(row).join("")}</div><span class="thumb"></span></div>`;
  }
  function editHTML() {
    const f = S.file, x = (nodeAt(f.path) || []).find(y => y.n === f.n);
    const lk = x ? lockOf(f.path, x) : "", wh = writeHold(), ro = wh || (lk && !(lan() && f.rel === "forwarding.secret")) ;
    if (lan() && f.rel === "forwarding.secret") { // 局域网：转发密钥只能整份换（同「代理配置」的远程那一态）
      return `<div class="px-remote"><p class="px-hint">看不到现在的密钥，只能整份换成新的。</p><input type="text" class="px-new" value="${esc(S.cur)}" placeholder="输入新的转发密钥" aria-label="新的转发密钥" spellcheck="false" autocomplete="off"${wh ? " disabled" : ""}></div>`
        + `<div class="px-acts"><span class="fm-ro"></span></div>`;
    }
    const ph = S.base === NO_CONTENT;
    return `<div class="px-edw"><textarea class="px-ed list${ph ? " fm-ph" : ""}" spellcheck="false" wrap="off" aria-label="${esc(f.n)}"${ro || ph ? " readonly" : ""}>${esc(S.cur)}</textarea><span class="thumb"></span></div>`
      + `<div class="px-acts">${ro ? `<span class="fm-ro" title="${esc(ro)}"><i data-ic="lock"></i>只读</span>` : `<span class="fm-ro"></span>`}`
      + `<button type="button" class="btn px-undo" data-fm="undo"${ro || ph ? ` aria-disabled="true" data-hold="${esc(ro || "草图里没带这份文件的内容")}" title="${esc(ro || "")}"` : ` title="会用上次保存前的备份盖掉现在的内容。现在这份会另存，但不会变成下一次恢复的目标。"`}><i data-ic="restore"></i>恢复上一份</button></div>`;
  }
  function colHTML() {
    if (who() === "lanoff") return emptyHTML("lock", "开服电脑未允许局域网设备浏览文件", "可在开服电脑的「设置 → 手机远程管理」中开启");
    if (S.view === "trash") return trashHTML();
    if (S.view === "edit") return editHTML();
    const where = S.path.length ? S.path.join("/") + "/" : "服务器文件夹";
    return listHTML() + `<div class="fm-drop${S.drag ? " on" : ""}" aria-hidden="true"><div><i data-ic="upload"></i><b>松开以上传到 <span class="mono">${esc(where)}</span></b><span>单次最多 4 GB</span></div></div>`;
  }
  function footHTML() {
    if (S.view === "edit") {
      const dirty = S.cur !== S.base, on = dirty ? " on" : "";
      return `<div class="st-bar"><span class="st-note" data-mode=""></span><span class="st-sp"></span><span class="st-n${on}" aria-live="polite"><i></i><span>1 项修改未保存</span></span>`
        + `<button type="button" class="st-discard${on}" data-fm="discard"${dirty ? "" : ' tabindex="-1"'}>放弃修改</button>`
        + `<button type="button" class="st-save${on}" data-fm="save"${dirty ? "" : ' aria-disabled="true" title="暂无未保存的修改"'}>保存</button></div>`;
    }
    return `<div class="fm-foot">${footInner()}</div>`;
  }
  function footInner() {
    if (S.prog) {
      const p = S.prog, pct = Math.round(p.done / p.total * 100);
      return `<div class="fm-prog"><span class="fm-bar"><i style="width:${pct}%"></i></span><span class="fm-pt">正在${p.what} ${p.i}/${p.n} · <span class="mono">${esc(p.name)}</span> · ${fmtSize(p.done)} / ${fmtSize(p.total)}</span>`
        + ib("x", `取消${p.what}`, "cancelprog") + `</div>`;
    }
    if (who() === "lanoff") return "";
    if (S.busy) return `<span class="fm-fl warn"><i data-ic="warn"></i>正在${S.busy}，完成后方可修改文件</span>`;
    if (S.done) return `<span class="fm-fl ok"><i data-ic="check"></i>${S.done}</span>`;
    if (S.view === "trash") return `<span class="fm-fl">${S.trash.length} 次 · 共 ${fmtSize(S.trash.reduce((a, b) => a + b.s, 0))}</span>`;
    const c = here(); if (!c) return "";
    const files = c.filter(x => !x.d);
    return `<span class="fm-fl">${c.length} 项${files.length ? ` · 文件合计 ${fmtSize(files.reduce((a, x) => a + x.s, 0))}` : ""}</span>`;
  }
  function html(ctx) {
    C = ctx; seed(ctx);
    return `<div class="fm${S.sel.size ? " picking" : ""}" id="fm"><div class="fm-top"><nav class="fm-crumb" aria-label="路径">${crumbHTML()}</nav><div class="fm-acts">${actsHTML()}</div></div>`
      + `<div class="fm-col">${colHTML()}</div>${footHTML()}</div>`;
  }

  // ================= 只换变了的那一处 =================
  const root = () => document.querySelector(".cp > .fm:not(.fade-out)");
  const hy = el => { C.KIT.hydrate(el); return el; };
  function paintThin() { const r = root(); if (!r) return; const w = $(".fm-lw", r) || $(".px-edw", r); if (w && $(".list", w)) C.thinBar(w); }
  // 逐项换（规范第七节）：旧的往上淡掉 0.09 秒，新的从下面浮上来 0.22 秒、错开 22 毫秒
  function swapEach(el, html) {
    if (!el) return;
    const tok = el._fmTok = (el._fmTok || 0) + 1, kids = [...el.children];
    kids.forEach(k => k.getAnimations().forEach(a => a.cancel()));
    const show = () => { if (el._fmTok !== tok) return; el.innerHTML = html; hy(el); [...el.children].forEach((k, i) => rise(k, i)); };
    if (!kids.length) { show(); return; }
    kids.forEach(k => sink(k)); setTimeout(show, 90);
  }
  // 一批换（换文件夹、排序、筛选）：旧的一起挪走淡掉，新的从点的那一侧一行一行淡进来，只给看得见的做
  function swapCol(dir = 1, keepScroll = false) {
    const r = root(); if (!r) return;
    const col = $(".fm-col", r), tok = col._fmTok = (col._fmTok || 0) + 1;
    const old = [...col.children].filter(k => !k.classList.contains("fm-drop"));
    const done = () => {
      if (col._fmTok !== tok) return;
      col.innerHTML = colHTML(); hy(col); paintThin();
      const vis = $$(".fm-row, .fm-tr, .fm-empty, .fm-hd, .fm-thd, .px-edw, .px-remote, .px-acts", col).filter(k => k.getBoundingClientRect().top < col.getBoundingClientRect().bottom);
      vis.forEach((k, i) => rise(k, i, 5 * dir));
      focusEdit();
    };
    if (!old.length) { done(); return; }
    old.forEach(k => k.animate([{ opacity: 1, transform: "none" }, { opacity: 0, transform: `translateY(${-5 * dir}px)` }], { duration: 90, easing: EASE_IN, fill: "forwards" }));
    setTimeout(done, 90);
    void keepScroll;
  }
  function paintTop() { paintCrumb(); paintActs(); }
  function paintCrumb() {
    const r = root(); if (!r) return;
    const nav = $(".fm-crumb", r), want = crumbParts(), have = [...nav.children].filter(el => !el.classList.contains("gone")), tok = nav._fmTok = (nav._fmTok || 0) + 1;
    let i = 0;
    while (i < want.length && i < have.length && have[i].dataset.k === want[i].k) { have[i].querySelector(".fm-cs")?.classList.toggle("cur", want[i].cur); i++; }
    const old = have.slice(i);
    old.forEach(el => { el.classList.add("gone"); el.style.pointerEvents = "none"; sink(el).onfinish = () => el.remove(); });
    const add = want.slice(i); if (!add.length) return;
    setTimeout(() => {
      if (nav._fmTok !== tok) return;
      add.forEach((x, j) => { nav.insertAdjacentHTML("beforeend", cg(x)); const el = nav.lastElementChild; hy(el); rise(el, j); });
    }, old.length ? 90 : 0);
  }
  function paintActs() {
    const r = root(); if (!r) return; r.classList.toggle("picking", S.sel.size > 0);
    const el = $(".fm-acts", r), h = actsHTML(); if (el._last === h) return; el._last = h; swapEach(el, h);
  }
  function paintFoot() {
    const r = root(); if (!r) return;
    const cur = r.lastElementChild, want = S.view === "edit" ? "st-bar" : "fm-foot";
    if (!cur.classList.contains(want)) { const t = document.createElement("div"); t.innerHTML = footHTML(); const n = t.firstElementChild; cur.replaceWith(n); hy(n); rise(n); paintBar(); return; }
    if (want === "fm-foot") { const html = footInner(); if (cur._last !== html) { cur._last = html; swapEach(cur, html); } } else paintBar();
  }
  // 选中改了：行的底色、勾选框、表头那个、右边按钮
  function paintSel() {
    const r = root(); if (!r) return;
    $$(".fm-row[data-n]", r).forEach(row => { const on = S.sel.has(row.dataset.n); row.classList.toggle("on", on); row.setAttribute("aria-selected", on); $(".fm-cb", row)?.classList.toggle("on", on); });
    const list = rows() || [], all = list.length && list.every(x => S.sel.has(x.n)), part = !all && list.some(x => S.sel.has(x.n));
    const hc = $(".fm-hd .fm-cb", r); if (hc) { hc.classList.toggle("on", !!all); hc.classList.toggle("part", part); hc.innerHTML = C.KIT.icon(part ? "minus" : "check"); }
    const had = $(".fm-seln", r), acts = $(".fm-acts", r);
    if (!!had !== S.sel.size > 0) paintActs(); // 有没有选东西变了：右边逐项换
    else if (had) { const h = actsHTML(); acts._last = h; acts.innerHTML = h; hy(acts); } // 还在选：只换数和各键灰不灰，不再动画
    r.classList.toggle("picking", S.sel.size > 0);
  }
  // 编辑时的保存条（同「代理配置」）
  function paintBar() {
    const r = root(); if (!r || S.view !== "edit") return;
    const dirty = S.cur !== S.base, n = $(".st-n", r), d = $(".st-discard", r), s = $(".st-save", r); if (!s) return;
    n.classList.toggle("on", dirty); d.classList.toggle("on", dirty); d.tabIndex = dirty ? 0 : -1;
    if (!S.saving) { s.classList.toggle("on", dirty); if (dirty) { s.removeAttribute("aria-disabled"); s.removeAttribute("title"); } else { s.setAttribute("aria-disabled", "true"); s.title = "暂无未保存的修改"; } }
    const note = $(".st-note", r), mode = S.notice || (dirty && running() ? "live" : "");
    if (note.dataset.mode !== mode) {
      note.dataset.mode = mode;
      note.innerHTML = mode === "live" ? `<i data-ic="warn"></i><span>保存后需重启生效</span>` : mode === "saved" ? `<i data-ic="check"></i><span>已保存 ${esc(S.file.n)}</span>`
        : mode === "restored" ? `<i data-ic="check"></i><span>已另存当前内容，并恢复上一份</span>` : mode === "pending" ? `<i data-ic="warn"></i><span>已保存，重启服务器后生效</span>` : "";
      hy(note); [...note.children].forEach((k, i) => rise(k, i));
    }
  }
  function flash(msg) { S.done = msg; paintFoot(); clearTimeout(S._doneT); S._doneT = setTimeout(() => { S.done = ""; paintFoot(); }, 2400); }
  function tick(b) { if (!b) return; const old = b.innerHTML; b.classList.add("ok"); b.innerHTML = C.KIT.icon("check"); setTimeout(() => { b.classList.remove("ok"); b.innerHTML = old; }, 1200); }
  // 拿掉几行：往右划 32 像素淡掉（0.18 秒），再收起（规范第七节「清单加减」）
  function dropRows(names, after) {
    const r = root(), els = $$(".fm-row[data-n], .fm-tr", r).filter(el => names.includes(el.dataset.n ?? el.dataset.id));
    if (!els.length) { after(); return; }
    els.forEach(el => el.animate([{ opacity: 1, transform: "none" }, { opacity: 0, transform: "translateX(32px)" }], { duration: 180, easing: EASE_IN, fill: "forwards" }));
    setTimeout(() => {
      els.forEach(el => { el.style.overflow = "hidden"; el.animate([{ height: el.offsetHeight + "px" }, { height: "0px", marginTop: "-2px" }], { duration: 160, easing: SLIDE, fill: "forwards" }); });
      setTimeout(() => { els.forEach(el => el.remove()); after(); }, 160);
    }, 180);
  }
  function focusEdit() {
    const inp = root()?.querySelector(".fm-in"); if (!inp) return;
    inp.focus({ preventScroll: true }); const dot = S.edit.kind === "rename" && !S.edit.d ? inp.value.lastIndexOf(".") : -1;
    inp.setSelectionRange(0, dot > 0 ? dot : inp.value.length);
    if (S.edit.err) { const row = inp.closest(".fm-row"); shake(row); }
  }

  // ================= 动作 =================
  function cd(path, dir) {
    if (S.edit) S.edit = null;
    S.path = path; S.sel.clear(); S.q = ""; S.view = "list"; S.file = null;
    paintTop(); swapCol(dir); paintFoot();
    const q = root()?.querySelector(".fm-q input"); if (q) q.value = "";
  }
  async function leaveEdit() { if (S.view === "edit" && S.cur !== S.base) return C.KIT.leave(DETAIL_TABS.files); return true; }
  async function openItem(n) {
    const x = (here() || []).find(y => y.n === n); if (!x) return;
    if (x.d) { cd([...S.path, n], 1); return; }
    openFileState(S.path, n); S.sel.clear(); paintTop(); swapCol(1); paintFoot();
  }
  async function closeView() {
    if (!(await leaveEdit())) return;
    S.view = "list"; S.file = null; S.notice = ""; paintTop(); swapCol(-1); paintFoot();
  }
  function startEdit(kind, n) {
    const x = n && (here() || []).find(y => y.n === n);
    S.edit = { kind, n, d: x?.d, v: kind === "rename" ? n : "", err: "" };
    if (kind === "rename") { const r = root(), row = $$(".fm-row[data-n]", r).find(e => e.dataset.n === n); if (row) { row.outerHTML = editRowHTML(); hy($(".fm-row.edit", r)); focusEdit(); } return; }
    const list = $(".fm-lw .list", root());
    if (!list) { swapCol(1); return; }
    list.insertAdjacentHTML("afterbegin", editRowHTML()); hy(list.firstElementChild); rise(list.firstElementChild); list.scrollTop = 0; focusEdit();
  }
  function commitEdit() {
    const e = S.edit, inp = root()?.querySelector(".fm-in"); if (!e || !inp) return;
    const v = inp.value, sibs = here() || [], self = e.kind === "rename" ? sibs.find(y => y.n === e.n) : null;
    const err = e.kind === "rename" && v === e.n ? "" : nameBad(v, sibs, self);
    const row = inp.closest(".fm-row");
    if (err) {
      e.v = v; e.err = err; row.classList.add("bad");
      let el = $(".fm-err", row); if (!el) { $$(".fm-sz, .fm-tm", row).forEach(k => k.remove()); row.lastElementChild?.remove(); row.insertAdjacentHTML("beforeend", `<span class="fm-err"></span>`); el = $(".fm-err", row); }
      el.textContent = err; el.title = errTip(err); shake(row); inp.focus(); return;
    }
    if (e.kind === "rename") { if (self && v !== e.n) { self.n = v; self.t = "12-16 15:30"; if (S.sel.delete(e.n)) S.sel.add(v); } }
    else sibs.push(e.kind === "mkdir" ? D(v, "12-16 15:30", []) : F(v, 0, "12-16 15:30"));
    S.edit = null; refreshList(e.kind === "rename" && v === e.n ? [] : [v]);
    flash(e.kind === "rename" ? (v === e.n ? "名称未更改" : `已重命名为 ${v}`) : e.kind === "mkdir" ? `已新建文件夹 ${v}` : `已新建 ${v}`);
  }
  function cancelEdit() { if (!S.edit) return; S.edit = null; refreshList(); }
  function selToggle(n) { if (S.sel.has(n)) S.sel.delete(n); else S.sel.add(n); paintSel(); }
  async function del(names) {
    const picked = (here() || []).filter(x => names.includes(x.n)); if (!picked.length) return;
    const one = picked.length === 1;
    const k = await C.KIT.confirm({ ic: "trash", tone: "dgr", title: one ? `删除<span class="nw">「${esc(picked[0].n)}」？</span>` : `删除 ${picked.length} 项？`,
      body: "将移入「最近删除」，可在其中恢复。", btns: [{ k: "cancel", label: "取消" }, { k: "ok", label: "删除", tone: "dgr" }] });
    if (k !== "ok") return;
    dropRows(picked.map(x => x.n), () => {
      const c = here(); picked.forEach(x => c.splice(c.indexOf(x), 1));
      S.trash.unshift({ id: Date.now(), t: "12-16 15:30", items: picked.map(x => relOf(S.path, x.n)), s: picked.reduce((a, x) => a + (x.s || 0), 0) });
      picked.forEach(x => S.sel.delete(x.n)); refreshList(); flash(`已删除 ${picked.length} 项，可在「最近删除」中恢复`);
    });
  }
  // 复制到、移动到：选文件夹的框（一棵树）
  async function pickDir(names, move) {
    const dirsOf = (c, path) => (c || []).filter(x => x.d).map(x => ({ x, path: [...path, x.n] }));
    let target = S.path.join("/"), open = new Set(S.path.map((_, i) => S.path.slice(0, i + 1).join("/")));
    const bad = path => {
      const rel = path.join("/");
      if (move && rel === S.path.join("/")) return "已在此文件夹中";
      if (names.some(n => rel === relOf(S.path, n) || rel.startsWith(relOf(S.path, n) + "/"))) return "不能移入自身";
      if (lan() && rel.startsWith(".minedeck/")) return "局域网设备不能查看 MineDeck 的内部文件";
      return intoHold(path);
    };
    const nodeHTML = (x, path, lvl) => {
      const rel = path.join("/"), why = bad(path), kids = x === null ? S.tree : x.c, has = (kids || []).some(y => y.d), isOpen = open.has(rel) || rel === "";
      const me = `<div class="nd${target === rel ? " on" : ""}${isOpen && has ? " open" : ""}" data-p="${esc(rel)}" style="padding-left:${4 + lvl * 18}px"${why ? ` aria-disabled="true" title="${esc(why)}"` : ""}>`
        + `<span class="tw">${has ? `<i data-ic="chevronRight"></i>` : ""}</span><i data-ic="folder"></i><span class="${rel ? "mono" : ""}">${rel ? esc(x.n) : "服务器文件夹"}</span></div>`;
      return me + (isOpen ? dirsOf(kids, path).map(k => nodeHTML(k.x, k.path, lvl + 1)).join("") : "");
    };
    const body = () => `<div class="fm-pk"><div class="tree">${nodeHTML(null, [], 0)}</div><div class="to">${move ? "移动" : "复制"}到 <span class="mono">${esc(target || "服务器文件夹")}${target ? "/" : ""}</span></div></div>`;
    const p = C.KIT.confirm({ ic: move ? "moveTo" : "copy", title: `${move ? "移动" : "复制"} ${names.length === 1 ? `「${esc(names[0])}」` : `${names.length} 项`}到…`, body: body(), w: 440,
      btns: [{ k: "cancel", label: "取消" }, { k: "ok", label: move ? "移动到这里" : "复制到这里", tone: "acc" }] });
    const md = $$(".kit-md").pop(), okB = $('[data-k="ok"]', md);
    const repaint = () => {
      const pk = $(".fm-pk", md), st = $(".tree", pk).scrollTop; pk.outerHTML = body(); const n = $(".fm-pk", md); hy(n); $(".tree", n).scrollTop = st; bindPk();
      const why = bad(target ? target.split("/") : []); okB.toggleAttribute("disabled", !!why); okB.style.opacity = why ? ".45" : "";
    };
    const bindPk = () => $(".fm-pk", md).addEventListener("click", e => {
      const nd = e.target.closest(".nd"); if (!nd) return;
      const rel = nd.dataset.p;
      if (e.target.closest(".tw") && rel) { if (open.has(rel)) open.delete(rel); else open.add(rel); repaint(); return; }
      if (nd.getAttribute("aria-disabled") === "true") { shake(nd); return; }
      target = rel; if (rel) open.add(rel); repaint();
    });
    hy($(".fm-pk", md)); bindPk(); repaint();
    if (await p !== "ok") return;
    const dest = nodeAt(target ? target.split("/") : []), c = here(), picked = c.filter(x => names.includes(x.n));
    const apply = () => {
      const added = [];
      picked.forEach(x => {
        let n = x.n; for (let k = 2; dest.some(y => y.n.toLowerCase() === n.toLowerCase()); k++) n = x.n.replace(/(\.[^.]*)?$/, m => ` (${k})${m}`);
        dest.push({ ...x, n, c: x.c && JSON.parse(JSON.stringify(x.c)) }); added.push(n);
        if (move) c.splice(c.indexOf(x), 1);
      });
      S.sel.clear(); refreshList(!move && dest === c ? added : []); flash(`已${move ? "移动" : "复制"} ${picked.length} 项到 ${target || "服务器文件夹"}`);
    };
    if (move) dropRows(picked.map(x => x.n), apply); else apply();
  }
  // 进度（上传、压缩、解压、复制大文件夹都是这一条）：草图里走两秒
  function runProg(what, files, after) {
    const total = files.reduce((a, f) => a + f.s, 0) || 1;
    S.prog = { what, i: 1, n: files.length, name: files[0]?.n || "", done: 0, total };
    paintFoot();
    const t0 = performance.now(), dur = 1800;
    const step = () => {
      if (!S.prog) return;
      const k = Math.min(1, (performance.now() - t0) / dur), done = total * k;
      let acc = 0, i = 0; for (; i < files.length - 1 && acc + files[i].s < done; i++) acc += files[i].s;
      Object.assign(S.prog, { done, i: i + 1, name: files[i]?.n || "" });
      const r = root(), bar = r?.querySelector(".fm-bar i"), pt = r?.querySelector(".fm-pt");
      if (bar) bar.style.width = Math.round(k * 100) + "%";
      if (pt) pt.innerHTML = `正在${what} ${i + 1}/${files.length} · <span class="mono">${esc(files[i]?.n || "")}</span> · ${fmtSize(Math.round(done))} / ${fmtSize(total)}`;
      if (k < 1) requestAnimationFrame(step); else { S.prog = null; after(); }
    };
    requestAnimationFrame(step);
  }
  // 上传前的单子：传到哪、几个、多大、上限；同名的怎么办；哪些不能传
  async function uploadSheet(files) {
    const where = S.path.join("/"), c = here() || [], hold = intoHold(S.path);
    const refused = [], ok = [], same = [];
    // 上传文件夹时名字带着子路径（a/b/c.yml）：每一段都要过名字那一关，同名按第一段比
    const jarDir = ["plugins", "mods"].includes(S.path[0]) && running();
    files.forEach(f => {
      const segs = f.n.split("/"), head = segs[0];
      const busyJar = jarDir && segs.length === 1 && isJar(head) && c.some(y => y.n.toLowerCase() === head.toLowerCase()) ? `服务器运行中，同名的${S.path[0] === "mods" ? "模组" : "插件"}文件被占用` : "";
      const why = hold || (!S.path.length && (OWN_ROOT[head] || head.toLowerCase() === ".minedeck") ? "MineDeck 的内部文件" : "") || segs.map(s => nameBad(s, [], null)).find(Boolean) || busyJar;
      if (why) refused.push({ ...f, why }); else { ok.push(f); if (c.some(y => y.n.toLowerCase() === head.toLowerCase())) same.push(f); }
    });
    const total = ok.reduce((a, f) => a + f.s, 0), over = total > LIMIT;
    let mode = 0; const MODES = ["覆盖", "跳过", "保留两份"];
    const li = (f, why) => `<li><span class="mono">${esc(f.n)}</span><span class="why">${why ? esc(why) : fmtSize(f.s)}</span></li>`;
    const body = `<div class="fm-sh"><p>上传到 <span class="mono t">${esc(where || "服务器文件夹")}${where ? "/" : ""}</span>：${ok.length} 个文件，共 <span class="t">${fmtSize(total)}</span>。</p>`
      + (same.length ? `<div class="grp"><span class="gh">${same.length} 个同名文件</span><ul>${same.map(f => li(f)).join("")}</ul>`
        + `<div class="fm-seg" role="radiogroup" aria-label="同名文件"><span class="hl"></span>${MODES.map((m, i) => `<button type="button" role="radio" aria-checked="${i === mode}" class="${i === mode ? "on" : ""}" data-i="${i}"${i === 0 ? ` title="旧的一份移入「最近删除」"` : i === 2 ? ` title="新传的一份名称后面加「 (2)」"` : ""}>${m}</button>`).join("")}</div></div>` : "")
      + (refused.length ? `<div class="grp"><span class="gh bad"><i data-ic="warn"></i>${refused.length} 项不能上传</span><ul>${refused.map(f => li(f, f.why)).join("")}</ul></div>` : "")
      + `<span class="lim${over ? " bad" : ""}">${over ? `合计 ${fmtSize(total)}，超过单次 4 GB 的上限` : "单次最多 4 GB"}${jarDir && ok.some(f => isJar(f.n)) ? "；新上传的插件将在服务器重启后加载" : ""}</span></div>`;
    const p = C.KIT.confirm({ ic: "upload", title: "上传文件", body, w: 460, btns: [{ k: "cancel", label: "取消" }, { k: "ok", label: "上传", tone: "acc" }] });
    const md = $$(".kit-md").pop(); hy(md);
    const okB = $('[data-k="ok"]', md); if (over || !ok.length) { okB.disabled = true; okB.style.opacity = ".45"; okB.title = over ? "超过单次 4 GB 的上限" : "没有可以上传的文件"; }
    const seg = $(".fm-seg", md);
    if (seg) {
      const place = () => { const b = $$("button", seg)[mode], hl = $(".hl", seg); hl.style.width = b.offsetWidth + "px"; hl.style.transform = `translateX(${b.offsetLeft - 3}px)`; };
      requestAnimationFrame(() => { $(".hl", seg).style.transition = "none"; place(); requestAnimationFrame(() => $(".hl", seg).style.transition = ""); });
      seg.addEventListener("click", e => { const b = e.target.closest("button"); if (!b) return; mode = +b.dataset.i; $$("button", seg).forEach((x, i) => { x.classList.toggle("on", i === mode); x.setAttribute("aria-checked", i === mode); }); place(); });
    }
    if (await p !== "ok") return;
    runProg("上传", ok, () => {
      const added = [];
      ok.forEach(f => {
        if (f.n.includes("/")) { const head = f.n.split("/")[0]; if (!c.some(y => y.n.toLowerCase() === head.toLowerCase())) { c.push(D(head, "12-16 15:30", [])); added.push(head); } return; } // 草图里文件夹只建最上面一层
        const hit = c.find(y => y.n.toLowerCase() === f.n.toLowerCase());
        if (hit && mode === 1) return;
        if (hit && mode === 0) { Object.assign(hit, { s: f.s, t: "12-16 15:30" }); added.push(hit.n); return; }
        let n = f.n; for (let k = 2; c.some(y => y.n.toLowerCase() === n.toLowerCase()); k++) n = f.n.replace(/(\.[^.]*)?$/, m => ` (${k})${m}`);
        c.push(F(n, f.s, "12-16 15:30")); added.push(n);
      });
      refreshList(added); flash(`已上传 ${ok.length} 个文件`);
    });
  }
  const SAMPLE_UP = () => C.kind === "forge" ? [F("voicechat-forge-1.20.1-2.6.22.jar", 4923439), F("jei-1.20.1-forge-15.20.0.106.jar", 1350000), F("instance.json", 481)]
    : [F("voicechat-bukkit-2.6.25.jar", 939410), F("spark-1.10.119-bukkit.jar", 5370000), F("CON.yml", 120)]; // 示例：第一个是测试服务器上那份；后两个是编的（第三个名字不能用）
  function pickFiles(folder) {
    const inp = Object.assign(document.createElement("input"), { type: "file", multiple: true }); if (folder) inp.webkitdirectory = true;
    inp.addEventListener("change", () => { const fs = [...inp.files].map(f => F(folder ? f.webkitRelativePath : f.name, f.size)); if (fs.length) uploadSheet(fs); });
    inp.click();
  }
  // 压缩：在这一层生成 zip，重名的加编号；解压先读清单、再弹单子（草图里没有压缩包，压出来的那个可以试解压）
  function zip(names) {
    const c = here(), picked = c.filter(x => names.includes(x.n));
    const base = picked.length === 1 ? picked[0].n.replace(/\.[^.]*$/, "") || picked[0].n : (S.path[S.path.length - 1] || "服务器文件夹");
    let n = base + ".zip"; for (let k = 2; c.some(y => y.n.toLowerCase() === n.toLowerCase()); k++) n = `${base} (${k}).zip`;
    const size = picked.reduce((a, x) => a + (x.s || 4096), 0);
    S.sel.clear(); paintSel();
    runProg("压缩", picked.map(x => ({ n: x.n, s: x.s || 4096 })), () => { c.push({ ...F(n, Math.round(size * .42), "12-16 15:30"), src: JSON.parse(JSON.stringify(picked)) }); refreshList([n]); flash(`已压缩为 ${n}`); });
  }
  async function unzip(n, ask) {
    const c = here(), z = c.find(y => y.n === n); if (!z) return;
    const items = (z.src || []).map(x => ({ n: x.n, s: x.s || 4096 }));
    if (ask) { pickDir([n], false); return; } // 「解压到…」：草图里沿用选文件夹的框
    const same = items.filter(f => c.some(y => y.n.toLowerCase() === f.n.toLowerCase()));
    const k = await C.KIT.confirm({ ic: "unzip", title: `解压「${esc(n)}」`, w: 460,
      body: `<div class="fm-sh"><p>解压到 <span class="mono t">${esc(S.path.join("/") || "服务器文件夹")}${S.path.length ? "/" : ""}</span>：${items.length} 项，解压后共 <span class="t">${fmtSize(items.reduce((a, f) => a + f.s, 0))}</span>。</p>`
        + (same.length ? `<div class="grp"><span class="gh">${same.length} 个同名</span><ul>${same.map(f => `<li><span class="mono">${esc(f.n)}</span><span class="why">将保留两份</span></li>`).join("")}</ul></div>` : "")
        + `<span class="lim">解压后合计不超过 8 GB、10 万个文件；压缩包中的链接与 MineDeck 内部文件不会解出</span></div>`,
      btns: [{ k: "cancel", label: "取消" }, { k: "ok", label: "解压", tone: "acc" }] });
    if (k !== "ok") return;
    runProg("解压", items, () => { const added = []; items.forEach(f => { let m = f.n; for (let j = 2; c.some(y => y.n.toLowerCase() === m.toLowerCase()); j++) m = f.n.replace(/(\.[^.]*)?$/, s => ` (${j})${s}`); c.push(F(m, f.s, "12-16 15:30")); added.push(m); }); refreshList(added); flash(`已解压 ${items.length} 项`); });
  }

  // ================= 右键菜单（外壳的 .dm） =================
  let menu = null;
  function closeMenu() { if (!menu) return; const m = menu; menu = null; m._a?.classList.remove("open"); m.classList.remove("enter"); m.classList.add("leave"); setTimeout(() => m.remove(), 90); }
  function openMenu(n, at) {
    closeMenu();
    const x = (here() || []).find(y => y.n === n); if (!x) return;
    const wh = writeHold(), rk = readLock(S.path, x), lk = lockOf(S.path, x), ih = intoHold(S.path);
    const secret = lan() && !S.path.length && x.n === "forwarding.secret" ? lk : "";
    const it = (ic, label, act, hold, cls = "") => `<div class="it${cls ? " " + cls : ""}" role="menuitem" data-fma="${act}"${hold ? ` aria-disabled="true" data-hold="${esc(hold)}" title="${esc(hold)}"` : ""}><i data-ic="${ic}"></i>${label}</div>`;
    const canOpen = x.d || isText(x.n, x.s);
    let h = it(x.d ? "folder" : "doc", "打开", "open", rk || (canOpen ? "" : x.s > EDIT_MAX ? "文件超过 2 MB，无法在此编辑，可下载" : "无法在此查看，可下载"))
      + it("download", x.d ? "下载（打包为 zip）" : "下载", "dl", rk || secret)
      + `<div class="sep"></div>`
      + it("edit", "重命名", "rename", wh || lk) + it("copy", "复制到…", "copy", wh || rk || secret) + it("moveTo", "移动到…", "move", wh || lk)
      + it("archive", "压缩为 zip", "zip", wh || rk || secret || ih);
    if (isZip(x.n)) h += it("unzip", "解压到此处", "unzip", wh || ih) + it("unzip", "解压到…", "unzipto", wh);
    h += `<div class="sep"></div>` + it("trash", "删除", "del", wh || lk, "dgr");
    menu = Object.assign(document.createElement("div"), { className: "dm enter", innerHTML: h }); menu.setAttribute("role", "menu"); menu._n = n;
    document.body.appendChild(menu); hy(menu);
    const r = at.getBoundingClientRect ? at.getBoundingClientRect() : { left: at.x, right: at.x, top: at.y, bottom: at.y };
    const left = at.getBoundingClientRect ? r.right - menu.offsetWidth : r.left, topY = Math.min(r.bottom + 4, innerHeight - menu.offsetHeight - 12);
    menu.style.left = Math.round(Math.max(12, Math.min(left, innerWidth - menu.offsetWidth - 12))) + "px"; menu.style.top = Math.round(topY) + "px";
    if (at.classList) { at.classList.add("open"); menu._a = at; }
    menu.addEventListener("click", e => {
      const b = e.target.closest("[data-fma]"); if (!b || b.getAttribute("aria-disabled") === "true") return;
      const n2 = menu._n; closeMenu();
      ({ open: () => openItem(n2), dl: () => flash(`已开始下载 ${n2}${x.d ? ".zip" : ""}`), rename: () => startEdit("rename", n2), copy: () => pickDir([n2], false), move: () => pickDir([n2], true),
         zip: () => zip([n2]), unzip: () => unzip(n2, false), unzipto: () => unzip(n2, true), del: () => del([n2]) })[b.dataset.fma]?.();
    });
  }
  document.addEventListener("pointerdown", e => { if (menu && !e.target.closest(".dm") && !e.target.closest(".fm-more")) closeMenu(); }, true);
  document.addEventListener("keydown", e => { if (e.key === "Escape") closeMenu(); });
  document.addEventListener("scroll", () => closeMenu(), true);
  // 上传按钮：先选文件还是文件夹（同一张菜单的样子）
  function openUpMenu(b) {
    closeMenu();
    menu = Object.assign(document.createElement("div"), { className: "dm enter", innerHTML: `<div class="it" role="menuitem" data-fma="f"><i data-ic="doc"></i>上传文件…</div><div class="it" role="menuitem" data-fma="d"><i data-ic="folder"></i>上传文件夹…</div>` });
    menu.setAttribute("role", "menu"); document.body.appendChild(menu); hy(menu);
    const r = b.getBoundingClientRect(); menu.style.left = Math.round(r.right - menu.offsetWidth) + "px"; menu.style.top = Math.round(r.bottom + 4) + "px";
    b.classList.add("open"); menu._a = b;
    menu.addEventListener("click", e => { const it = e.target.closest("[data-fma]"); if (!it) return; closeMenu(); pickFiles(it.dataset.fma === "d"); });
  }

  // ================= 编辑区：保存、放弃、恢复上一份（同「代理配置」） =================
  async function doSave() {
    if (S.saving || S.cur === S.base) return true;
    if (lan() && S.file.rel === "forwarding.secret") {
      const k = await C.KIT.confirm({ ic: "key", tone: "dgr", title: "保存转发密钥？", body: "这份文件是转发密钥，要和每台子服对上。保存会盖掉现在的内容，旧的一份会先备份。",
        btns: [{ k: "cancel", label: "取消" }, { k: "ok", label: "确认保存", tone: "dgr" }] });
      if (k !== "ok") return false;
    }
    const s = root()?.querySelector(".st-save"); if (s) s.innerHTML = `${C.KIT.icon("spinner", "st-spin")}保存`;
    S.notice = "";
    return S.saving = new Promise(done => setTimeout(() => {
      S.saving = false; S.base = S.cur;
      if (lan() && S.file.rel === "forwarding.secret") { S.base = S.cur = ""; const inp = root()?.querySelector(".px-new"); if (inp) inp.value = ""; }
      S.notice = running() ? "pending" : "saved";
      const s2 = root()?.querySelector(".st-save"); if (s2) s2.textContent = "保存";
      paintBar(); done(true);
    }, 450));
  }
  function doDiscard() {
    if (S.cur === S.base || S.saving) return;
    S.cur = S.base; S.notice = "";
    const ed = root()?.querySelector(".px-ed, .px-new"); if (ed) ed.value = S.base;
    paintThin(); paintBar();
  }
  async function doUndo() {
    const k = await C.KIT.confirm({ ic: "restore", tone: "dgr", title: `恢复上一份 ${esc(S.file.n)}？`, body: "现在磁盘上的内容会被上次保存前的备份盖掉。当前这份会另存一份，但不能靠再点一次找回来。",
      btns: [{ k: "cancel", label: "取消" }, { k: "ok", label: "确认恢复", tone: "dgr" }] });
    if (k !== "ok") return;
    S.base = S.cur = CONTENT[S.file.rel] ?? NO_CONTENT; S.notice = "restored";
    const ed = root()?.querySelector(".px-ed"); if (ed) ed.value = S.base;
    paintThin(); paintBar();
  }

  // ================= 挂上去 =================
  function mount(ctx) {
    C = ctx; seed(ctx);
    const r = root(); if (!r) return;
    $(".fm-acts", r)._last = actsHTML(); const ft = $(".fm-foot", r); if (ft) ft._last = footInner();
    const first = $(".fm-row.on", r), list = $(".fm-lw .list", r); // 选着的在下面时滚到看得见
    if (first && list && first.offsetTop + first.offsetHeight > list.clientHeight) list.scrollTop = first.offsetTop - 8;
    paintThin(); paintBar(); focusEdit();
    r.addEventListener("click", async e => {
      const b = e.target.closest("[data-fm]");
      const row = e.target.closest(".fm-row[data-n]");
      if (!b) { if (row && !e.target.closest("input")) selToggle(row.dataset.n); return; }
      if (b.getAttribute("aria-disabled") === "true") return;
      const act = b.dataset.fm, picked = [...S.sel];
      switch (act) {
        case "cd": { const i = +b.dataset.i; if (b.classList.contains("cur")) return; if (!(await leaveEdit())) return; cd(S.path.slice(0, i), -1); break; }
        case "open": openItem(row.dataset.n); break;
        case "cb": selToggle(row.dataset.n); break;
        case "all": { const list = rows() || [], all = list.length && list.every(x => S.sel.has(x.n)); S.sel = new Set(all ? [] : list.map(x => x.n)); paintSel(); break; }
        case "sort": { const k = b.dataset.k; S.sort = { k, d: S.sort.k === k ? -S.sort.d : 1 }; swapCol(1); break; }
        case "more": openMenu(row.dataset.n, b); break;
        case "mkdir": startEdit("mkdir"); break;
        case "mkfile": startEdit("mkfile"); break;
        case "upload": openUpMenu(b); break;
        case "refresh": b.classList.remove("spin"); void b.offsetWidth; b.classList.add("spin"); swapCol(1); break;
        case "trash": if (!(await leaveEdit())) return; S.view = "trash"; S.sel.clear(); paintTop(); swapCol(1); paintFoot(); break;
        case "close": closeView(); break;
        case "opendir": break; // 本机：打开资源管理器（草图里没反应）
        case "unsel": S.sel.clear(); paintSel(); break;
        case "dlsel": case "dl1": tick(b); flash(act === "dl1" ? `已开始下载 ${S.file.n}` : `已开始下载 ${picked.length} 项（打包为 zip）`); break;
        case "copy": pickDir(picked, false); break;
        case "move": pickDir(picked, true); break;
        case "zip": zip(picked); break;
        case "del": del(picked); break;
        case "cancelprog": S.prog = null; paintFoot(); flash("已取消上传，已完成的文件已保留"); break;
        case "save": doSave(); break;
        case "discard": doDiscard(); break;
        case "undo": doUndo(); break;
        case "restore": { const id = b.closest(".fm-tr").dataset.id; dropRows([id], () => { S.trash = S.trash.filter(t => String(t.id) !== id); refreshTrash(); flash("已恢复至原位置"); }); break; }
        case "purge": {
          const id = b.closest(".fm-tr").dataset.id, t = S.trash.find(x => String(x.id) === id);
          const k = await C.KIT.confirm({ ic: "trash", tone: "dgr", title: `彻底删除此次删除的 ${t.items.length} 项？`, body: `共 ${fmtSize(t.s)}，删除后无法找回。`, btns: [{ k: "cancel", label: "取消" }, { k: "ok", label: "彻底删除", tone: "dgr" }] });
          if (k === "ok") dropRows([id], () => { S.trash = S.trash.filter(x => String(x.id) !== id); refreshTrash(); });
          break;
        }
      }
    });
    r.addEventListener("dblclick", e => { const row = e.target.closest(".fm-row[data-n]"); if (row && !e.target.closest("[data-fm]")) { const x = (here() || []).find(y => y.n === row.dataset.n); if (x && (x.d || isText(x.n, x.s)) && !readLock(S.path, x)) openItem(x.n); } });
    r.addEventListener("contextmenu", e => { const row = e.target.closest(".fm-row[data-n]"); if (!row || e.target.closest("input")) return; e.preventDefault(); openMenu(row.dataset.n, { x: e.clientX, y: e.clientY }); });
    r.addEventListener("input", e => {
      if (e.target.closest(".fm-q")) { S.q = e.target.value; clearTimeout(S._qT); S._qT = setTimeout(() => { swapCol(-1); paintFoot(); }, 180); return; }
      if (e.target.classList.contains("px-ed") || e.target.classList.contains("px-new")) { S.cur = e.target.value; S.notice = ""; if (e.target.classList.contains("px-ed")) paintThin(); paintBar(); return; }
      if (e.target.classList.contains("fm-in") && S.edit?.err) { S.edit.err = ""; const row = e.target.closest(".fm-row"); row.classList.remove("bad"); const er = $(".fm-err", row); if (er) er.textContent = ""; }
    });
    r.addEventListener("keydown", e => {
      if (e.target.classList.contains("fm-in")) { if (e.key === "Enter") { e.preventDefault(); commitEdit(); } else if (e.key === "Escape") { e.preventDefault(); e.stopPropagation(); cancelEdit(); } return; }
      if (e.key === "Delete" && S.sel.size && S.view === "list" && !e.target.closest("input, textarea")) { const h = writeHold() || (here() || []).filter(x => S.sel.has(x.n)).map(x => lockOf(S.path, x)).find(Boolean); if (!h) del([...S.sel]); }
    });
    r.addEventListener("focusout", e => { if (e.target.classList.contains("fm-in") && S.edit && !e.relatedTarget?.closest?.(".fm-row.edit")) setTimeout(() => { if (S.edit && !S.edit.err && document.activeElement !== e.target) cancelEdit(); }, 120); });
    // 从资源管理器拖进来：整栏出虚线框；松手弹上传前的单子（列的是真拖进来的文件）。拖着行放到文件夹上是移动
    const col = $(".fm-col", r);
    let depth = 0;
    const hasFiles = e => [...(e.dataTransfer?.types || [])].includes("Files");
    col.addEventListener("dragenter", e => { if (!hasFiles(e) || S.view !== "list" || writeHold() || intoHold(S.path)) return; e.preventDefault(); if (++depth === 1) { S.drag = true; $(".fm-drop", col)?.classList.add("on"); } });
    col.addEventListener("dragover", e => { if (hasFiles(e) && S.drag) { e.preventDefault(); e.dataTransfer.dropEffect = "copy"; } });
    col.addEventListener("dragleave", e => { if (!S.drag || !hasFiles(e)) return; if (--depth <= 0) { depth = 0; S.drag = false; $(".fm-drop", col)?.classList.remove("on"); } });
    col.addEventListener("drop", e => {
      if (!hasFiles(e) || !S.drag) return; e.preventDefault(); depth = 0; S.drag = false; $(".fm-drop", col)?.classList.remove("on");
      const fs = [...e.dataTransfer.files].map(f => F(f.name, f.size)); if (fs.length) uploadSheet(fs);
    });
    // 预设的几种样子：打开菜单、单子、选文件夹的框
    const fm = S.fm; S.fm = "";
    if (fm === "menu") setTimeout(() => { const row = $$(".fm-row[data-n]", r).find(e => /\.jar$/i.test(e.dataset.n)) || $(".fm-row[data-n]", r); const m = row && $(".fm-more", row); if (m) openMenu(row.dataset.n, m); }, 300);
    if (fm === "up") setTimeout(() => uploadSheet(SAMPLE_UP()), 300);
    if (fm === "move") setTimeout(() => pickDir([...S.sel], true), 300);
  }

  window.DETAIL_TABS.files = {
    html, mount,
    dirty: () => (S && S.view === "edit" && S.cur !== S.base ? 1 : 0),
    save: () => doSave(),
    discard: () => doDiscard(),
    sk: [
      { t: "文件", k: "fm", opts: [[null, "列表"], ["sel", "已选", "选了几项：右边换成批量的几样"], ["edit", "编辑", "打开一份配置、改了没存"], ["menu", "菜单", "右键或「···」的菜单（开着时插件 jar 灰着）"],
        ["new", "新建", "新建文件夹，名字不能用"], ["up", "上传前", "上传前的单子（文件是示例；点上传按钮、从资源管理器拖进来时是真的）"], ["prog", "上传中", "栏底下的进度"],
        ["drop", "拖进来", "从资源管理器拖文件进来"], ["move", "移动到", "选文件夹的框"], ["trash", "最近删除"], ["empty", "空文件夹"], ["busy", "任务占着", "还原备份占着这台服务器"]] },
      { t: "谁在用", k: "who", opts: [[null, "本机"], ["lan", "局域网·可改", "两个开关都开着"], ["lanro", "局域网·只读", "只开了「浏览和下载」"], ["lanoff", "局域网·未开", "两个开关都关着（默认）"]] },
    ],
  };
})();
