import { appInfo } from "./data.js";

const JAVA_DOWNLOADABLE = [8, 11, 16, 17, 21, 25];
const MAC_DOWNLOADABLE = [11, 17, 21, 25];

// 等程序信息可用后再选择，不影响扫描得到的本机 Java。
export function downloadableJava() {
  return (appInfo.value?.platform === "darwin" ? MAC_DOWNLOADABLE : JAVA_DOWNLOADABLE).slice();
}
