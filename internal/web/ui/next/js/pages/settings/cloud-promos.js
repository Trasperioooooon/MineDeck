// 「设置 → 云服务器」空着时显示的推广卡片数据（界面见 pages/settings/cloud.js 的 .sc-promo）。
// 注意：这是推广（广告）链接——作者通过各家的推广计划获得返佣，不影响你的购买价格。
// 只放 https:// 链接；url 留空、或不是合法 https 地址的那项不显示（整块一项都没有就整个不出）。
// 链接由作者另行提供，这里先留空串占位。

export const CLOUD_PROMOS = [
  { id: "aliyun", name: "阿里云", desc: "国内主流云厂商，产品线覆盖轻量应用服务器与云服务器", url: "" },
  { id: "tencent", name: "腾讯云", desc: "国内主流云厂商，控制台与帮助文档都是中文", url: "" },
  { id: "huawei", name: "华为云", desc: "国内主流云厂商，提供弹性云服务器等计算产品", url: "" },
  { id: "yuyun", name: "雨云", desc: "国内云厂商，提供游戏云与轻量应用服务器", url: "" },
];
