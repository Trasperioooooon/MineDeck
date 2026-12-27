// 「资讯」草图的示例数据（12-19）。正文、一句话简介、专题的说明都是主会话写的示例，不是定稿的内容，页面上标了「示例」。
// 模组和插件的名字、Modrinth 项目 ID、图标地址、支持的加载器、累计下载、最近更新，是 2026-12-19 用 Modrinth 公开接口
// （GET https://api.modrinth.com/v2/projects?ids=[…]）真取的；程序里这几样不写进资讯内容，打开时向 Modrinth 现取（见方案说明第六节）。
// 教程链接 12-19 都打开核对过（返回 200）；中文 Minecraft Wiki 拦了脚本访问、没核对到，没放进草图。
// Vault 在 Modrinth 上查不到（slug vault 返回 404），拿它当「只有外部下载页」的那一种。

const MR = (id, slug, icon, loaders, dl, upd) => ({ id, slug, icon: icon ? `https://cdn.modrinth.com/data/${id}/${icon}` : "", loaders, dl, upd });

export const ITEMS = [
  {
    id: "topic-fabric-opt", kind: "topic", title: "Fabric 服务端优化组合", summary: "开新 Fabric 服务器时常一起装的五个模组", fit: "Fabric",
    loaders: ["fabric"], members: ["lithium", "ferrite-core", "krypton", "chunky", "spark"],
    body: "这一组都只需要装在服务端，玩家不用跟着装。建议先装前三个，开服以后用 spark 看还卡在哪里，再决定要不要加别的。\n\n地图要预先生成的，开服前用 Chunky 跑一遍。",
  },
  {
    id: "topic-paper-start", kind: "topic", title: "Paper 服务器起步插件", summary: "权限、破坏追查、常用指令和地图预生成", unread: true, fit: "Paper、Purpur",
    loaders: ["paper"], members: ["luckperms", "coreprotect", "essentialsx", "chunky"],
    body: "分别解决权限管理、破坏追查、常用指令和地图生成，适合刚建好的生存服务器。\n\n先用 LuckPerms 分好权限组，再决定哪些指令开放给普通玩家。CoreProtect 只能追查安装之后的改动，应在开放服务器之前装好。",
  },
  {
    id: "lithium", kind: "mod", title: "Lithium", summary: "通用的服务端性能优化，不改变原版机制",
    mr: MR("gvQqBUqZ", "lithium", "bcc8686c13af0143adf4285d741256af824f70b7_96.webp", ["fabric", "neoforge", "quilt"], 152925564, "2026-12-17"),
    body: "通用的性能优化模组，改进实体、方块、区块等方面的运算，不改变原版的游戏机制。只装在服务端即可，玩家无需安装。\n\n### 适合\n- 大多数 Fabric、NeoForge 服务器\n- 红石和生电玩法较多、对原版机制有要求的服务器\n\n### 注意\n- 和其他修改同一部分逻辑的优化模组一起用时，先看双方的兼容说明\n- 发现和原版不一致的行为，可到项目的问题追踪页反馈",
  },
  {
    id: "ferrite-core", kind: "mod", title: "FerriteCore", summary: "降低内存占用，大型整合包效果明显",
    mr: MR("uXXizFIs", "ferrite-core", "222a126f26f8f9ae1eb339f3b767677f18bff31f_96.webp", ["fabric", "forge", "neoforge", "quilt"], 176381108, "2026-03-24"),
    body: "减少游戏运行时的内存占用。模组越多效果越明显，内存紧张的服务器可以优先装。服务端和客户端各装各的，互不依赖。",
  },
  {
    id: "krypton", kind: "mod", title: "Krypton", summary: "优化网络部分，减轻玩家多时的开销",
    mr: MR("fQEb0iXm", "krypton", "3ea60899d060a9286e03b87bfa9e71d0cbe2dde7_96.webp", ["fabric"], 47456301, "2026-12-10"),
    body: "优化服务器的网络传输部分，在线人数较多时减轻网络方面的开销。只有 Fabric 版。",
  },
  {
    id: "chunky", kind: "modplugin", title: "Chunky", summary: "开服前预生成地图区块",
    mr: MR("fALzjamp", "chunky", "e1954413665e57b7bae1feef44eda530270c7d47_96.webp", ["bukkit", "fabric", "folia", "forge", "neoforge", "paper", "spigot", "sponge"], 21540972, "2026-12-18"),
    links: [{ label: "使用说明（英文）", url: "https://github.com/pop4959/Chunky/wiki" }],
    body: "预先生成指定范围内的地图区块，减少玩家跑图时的卡顿。模组版和插件版都有。\n\n### 用法\n1. 设定中心和半径：`chunky center 0 0`、`chunky radius 5000`\n2. 开始生成：`chunky start`，中途可用 `chunky pause` 暂停\n\n### 注意\n- 生成期间 CPU 和硬盘占用较高，尽量在没人在线时运行\n- 半径越大，存档越大",
  },
  {
    id: "spark", kind: "mod", title: "spark", summary: "找出卡顿来源的性能分析工具",
    mr: MR("l6YH9Als", "spark", "61a777dd08a8447ac93e8b6372e6d27d48cd1e1a_96.webp", ["fabric", "forge", "neoforge", "quilt"], 25601902, "2026-12-10"),
    body: "记录一段时间内服务器各部分的耗时，生成网页报告，用来找出卡顿的来源。\n\n常用指令：`spark profiler start` 开始记录，过一会儿 `spark profiler stop` 停止并得到报告链接。",
  },
  {
    id: "luckperms", kind: "modplugin", title: "LuckPerms", summary: "按权限组管理玩家能用的指令",
    mr: MR("Vebnzrzj", "luckperms", "90943902cc650e95b167265b8f2d7c893f82c8f4_96.webp", ["bukkit", "bungeecord", "fabric", "folia", "forge", "neoforge", "paper", "spigot", "velocity", "waterfall"], 3302086, "2026-12-10"),
    links: [{ label: "官方文档", url: "https://luckperms.net/wiki/Home" }],
    body: "按权限组管理玩家能用哪些指令和功能。自带网页编辑器（`lp editor`），不用手改配置文件。模组版和插件版都有。",
  },
  {
    id: "coreprotect", kind: "plugin", title: "CoreProtect", summary: "方块记录与回滚",
    mr: MR("Lu3KuzdV", "coreprotect", "b2c4b7b0033ab09cc166f2848003ef3a02c70a83.png", ["bukkit", "folia", "paper", "purpur", "spigot"], 648685, "2026-12-09"),
    body: "记录方块的放置、破坏和箱子存取，可以按玩家、时间和范围查询与回滚，被人恶意破坏以后能恢复。\n\n常用指令：`co inspect` 查看某个方块的记录，`co rollback` 回滚。",
  },
  {
    id: "essentialsx", kind: "plugin", title: "EssentialsX", summary: "/home、/tpa 等常用指令合集",
    mr: MR("hXiIvTyT", "essentialsx", "e621675be1d0421b43b65ab8082507532d937009_96.webp", ["bukkit", "paper", "spigot"], 1010354, "2026-05-31"),
    body: "提供 `/home`、`/tpa`、`/spawn`、`/msg` 等常用指令和一套简单的经济系统，适用于 Paper、Spigot。",
  },
  {
    id: "viaversion", kind: "modplugin", title: "ViaVersion", summary: "让新版本客户端进入旧版本服务器",
    mr: MR("P1OZGk5p", "viaversion", "ad14260a7308dc9e4c3385f3f6b5bdabfe17f295_96.webp", ["bungeecord", "fabric", "folia", "paper", "sponge", "velocity"], 3793789, "2026-12-17"),
    body: "让较新版本的客户端连接较旧版本的服务器。反方向（旧客户端连新服务器）还要再装 ViaBackwards。",
  },
  {
    id: "geyser", kind: "modplugin", title: "Geyser", summary: "让基岩版玩家加入 Java 版服务器", unread: true,
    mr: MR("wKkoqHrH", "geyser", "6e8e781d5669ecef9e19a73b5c2eed060d6f73e7_96.webp", ["bungeecord", "fabric", "neoforge", "paper", "spigot", "velocity"], 1658652, "2026-12-18"),
    links: [{ label: "安装说明（英文）", url: "https://geysermc.org/wiki/geyser/setup/" }],
    body: "让基岩版（手机、主机、Windows 版）玩家加入 Java 版服务器。配合 Floodgate，基岩版玩家不需要 Java 版账号也能进。\n\n### 注意\n- 基岩版走 UDP，联机时要另外放行一个 UDP 端口",
  },
  {
    id: "skinsrestorer", kind: "modplugin", title: "SkinsRestorer", summary: "离线服也能显示和更换皮肤",
    mr: MR("TsLS8Py5", "skinsrestorer", "a23c71312561d40d0e182d88585b71be9b5e8d81.webp", ["bukkit", "bungeecord", "fabric", "folia", "neoforge", "paper", "purpur", "spigot", "velocity", "waterfall"], 1942425, "2026-12-10"),
    body: "离线模式下玩家的皮肤会显示成默认皮肤，装上以后玩家可以自己设置皮肤。",
  },
  {
    id: "authmereloaded", kind: "plugin", title: "AuthMeReloaded", summary: "离线服的注册与登录",
    mr: MR("9js4IEHC", "authmereloaded", "bf0d2fab801281ec57a1a0d80b0e5f4e6cb92af1_96.webp", ["bukkit", "bungeecord", "folia", "paper", "spigot", "velocity"], 216938, "2026-09-03"),
    body: "离线模式服务器的注册与登录插件，防止别人冒用玩家名进服。",
  },
  {
    id: "vault", kind: "link", title: "Vault", summary: "经济、权限类插件依赖的接口",
    loaders: ["bukkit", "paper", "spigot"],
    links: [{ label: "下载页", url: "https://dev.bukkit.org/projects/vault", main: true }, { label: "源码", url: "https://github.com/MilkBowl/Vault" }],
    body: "许多经济、权限、聊天类插件都依赖它，本身没有看得见的功能。Modrinth 上没有收录，要从项目页下载，再放进服务器的 `plugins` 文件夹。",
  },
  {
    id: "guide-aikar", kind: "guide", title: "Paper 推荐的 JVM 启动参数", summary: "Paper 官方文档 · 英文", unread: true, lang: "英文",
    links: [{ label: "打开教程", url: "https://docs.papermc.io/paper/aikars-flags", main: true }],
    body: "Paper 官方文档里推荐的一组 JVM 启动参数（针对 G1 垃圾回收器的调优），用来减少卡顿。\n\n在 MineDeck 里，这些参数填在服务器的「设置 → 启动与内存」的额外参数里，内存大小不用在这里写。",
  },
  {
    id: "guide-usage", kind: "guide", title: "Minecraft 使用准则", summary: "开收费服务器之前要读的规定", lang: "中文",
    links: [{ label: "打开教程", url: "https://www.minecraft.net/zh-hans/usage-guidelines", main: true }],
    body: "Mojang 关于服务器收费范围的规定，例如不能出售影响游戏平衡的物品。打算收费或接受赞助之前应先读一遍。",
  },
  {
    id: "guide-opt", kind: "guide", title: "服务器优化指南", summary: "社区维护 · 英文", lang: "英文",
    links: [{ label: "打开教程", url: "https://github.com/YouHaveTrouble/minecraft-optimization", main: true }],
    body: "社区维护的服务器优化指南，逐项解释 Paper、Purpur 等配置文件里和性能有关的选项，以及推荐的取值。",
  },
  {
    id: "guide-minedeck", kind: "guide", title: "MineDeck 文档中心", summary: "开服、联机、备份和常见问题", lang: "中文",
    links: [{ label: "打开教程", url: "https://minedeck.cn/docs/", main: true }],
    body: "MineDeck 自己的使用文档：第一次开服、和朋友联机、备份与还原，以及常见问题。",
  },
];

// 「加入待装清单…」里列的服务器：Windows 窗口版照 home.html 的示例；Linux 和嵌入模式下列的是那台 Linux 服务器上的（名字是示例）
export const SERVERS = {
  win: [
    { name: "末地速通练习", core: "fabric", label: "Fabric", mc: "1.21.1" },
    { name: "匠魂与暮色", core: "neoforge", label: "NeoForge", mc: "1.21.1" },
    { name: "机械动力整合包", core: "forge", label: "Forge", mc: "1.20.1" },
    { name: "生存服 · 朋友", core: "paper", label: "Paper", mc: "1.21.4" },
    { name: "空岛生存", core: "purpur", label: "Purpur", mc: "1.21.4" },
    { name: "群组代理", core: "velocity", label: "Velocity", mc: "3.4.0" },
    { name: "原版快照测试", core: "vanilla", label: "原版", mc: "26.2" },
  ],
  vps: [
    { name: "云上生存", core: "paper", label: "Paper", mc: "1.21.4" },
    { name: "模组测试", core: "fabric", label: "Fabric", mc: "1.21.1" },
  ],
};
