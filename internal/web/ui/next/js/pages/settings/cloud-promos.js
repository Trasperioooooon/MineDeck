// 「设置 → 云服务器」空着时显示的推广卡片数据（界面见 pages/settings/cloud.js 的 .sc-promo）。
// 注意：这是推广（广告）链接——作者通过各家的推广计划获得返佣，不影响你的购买价格。
// 只放 https:// 链接；url 留空、或不是合法 https 地址的那项不显示（整块一项都没有就整个不出）。
// 链接由作者提供（2026-12-20）；介绍只写各家主营什么，不写价格和承诺，没核实过的只写「提供云服务器」。

export const CLOUD_PROMOS = [
  { id: "rainyun", name: "雨云", desc: "国内云服务商，提供云服务器与面向开服的游戏云", url: "https://www.rainyun.com/MTMzMDU3NQ==?s=minedeck" },
  { id: "lcayun", name: "莱卡云", desc: "国内云服务商，提供国内及香港、日韩等地区的云服务器", url: "https://www.lcayun.com/aff/NVEBJXRN" },
  { id: "akiracloud", name: "Akiracloud", desc: "提供云服务器", url: "https://portal.akiracloud.net/aff.php?aff=140" },
  { id: "linfengyun", name: "林枫云", desc: "提供云服务器", url: "https://www.dkdun.cn/aff/FQQIXQIA" },
];
