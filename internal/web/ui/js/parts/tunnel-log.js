// 从别的页面打开某条隧道的日志：日志只在「设置 → 内网穿透」里看，联机页记下是哪一条再跳过去，那一页读到列表后打开。

let want = "";

/** 下次打开「设置 → 内网穿透」时，打开这条隧道的日志。 */
export function requestLog(id) { want = String(id || ""); }

/** 取走要打开的那条的编号，没有是空串。只取一次。 */
export function takeLog() {
  const id = want;
  want = "";
  return id;
}
