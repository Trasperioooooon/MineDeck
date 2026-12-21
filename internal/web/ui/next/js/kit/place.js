// 窄屏里摆浮层：给「输入框加一块列表」这种自己画的浮层用（kit/menu.js 的菜单自己会摆，宽屏的几处各有各的摆法）。
// 上下哪边宽敞放哪边；两边都放不下就把里面的列表压矮、列表自己滚。整块不出屏幕，也不钻到软键盘底下。
// 横过来的手机只有三百多高、键盘一弹又少一半，浮层是固定在屏幕上的，伸出去的部分滚页面也滚不出来。

const PAD = 8; // 离屏幕边至少这么多
const LIST_MIN = 88; // 列表至少留两行

/** 摆一次。pop 浮层、anchor 贴着谁、list 里面会滚的那块、gap 离 anchor 多远。左右和宽由调用方定。 */
export function placeBox(pop, anchor, list, gap = 4) {
  const vv = window.visualViewport;
  const top = vv ? vv.offsetTop : 0;
  const bottom = top + (vv ? vv.height : innerHeight);
  const a = anchor.getBoundingClientRect();
  list.style.maxHeight = "";
  const below = bottom - PAD - (a.bottom + gap);
  const above = Math.min(a.top - gap, bottom - PAD) - (top + PAD);
  const up = pop.offsetHeight > below && above > below;
  const room = up ? above : below;
  const rest = pop.offsetHeight - list.offsetHeight;
  if (pop.offsetHeight > room) list.style.maxHeight = Math.max(LIST_MIN, Math.floor(room - rest)) + "px";
  const tall = pop.offsetHeight;
  const at = up ? a.top - gap - tall : a.bottom + gap;
  pop.style.bottom = "";
  pop.style.top = Math.round(Math.max(top + PAD, Math.min(at, bottom - PAD - tall))) + "px";
}

/** 看得见的那一块变了（键盘弹出收起、转屏；iOS 弹键盘时还会把看得见的那块往下挪）就再摆一次。返回停下的函数。 */
export function keepPlaced(place) {
  const vv = window.visualViewport || window;
  vv.addEventListener("resize", place);
  if (vv !== window) vv.addEventListener("scroll", place);
  return () => {
    vv.removeEventListener("resize", place);
    vv.removeEventListener("scroll", place);
  };
}
