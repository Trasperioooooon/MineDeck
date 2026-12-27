// 首页的大卡排序模式。收藏、地址和时长与详情页共用 parts/inst-util.js。
import { readStorage, writeStorage } from "../../parts/inst-util.js";

const MODE_KEY = "amh_home_mode";
const VALID_MODES = new Set(["recent", "hours", "pin"]);

export function getMode() {
  const m = readStorage(MODE_KEY, "recent");
  return VALID_MODES.has(m) ? m : "recent";
}

export function setMode(mode) {
  if (VALID_MODES.has(mode)) writeStorage(MODE_KEY, mode);
}
