// 即时保存的开关共用的保存队列：保存途中的操作不丢，按先后逐次保存。
// 界面照 value 画，它是「已保存的值加上尚未存完的操作」：操作立即显示，没存成的那次自行退回，界面与后端保持一致。
// 怎么存、怎么画由页面交进来，这里不认识接口和界面。

/**
 * 建一个保存队列。o：
 *   saved            后端现在的值
 *   merge(值, 操作)   一次操作以后的值
 *   save(操作, 值)    存一次，第二个参数是这次以前的值。返回存完以后的值，不返回就按 merge 算；抛错表示没存成
 *   paint()          value 可能变了，照着重画
 *   fail(错)          有一次没存成。这时已经退回，排在后面的照样存
 *   after()          都存完了。返回 Promise 时等它落定才算收尾，这期间的操作接着存
 * 返回：
 *   value            现在该显示的值
 *   add(操作)         操作一次
 *   sync(值)          交进从后端读到的值。还有没存完的操作时不采用：读到的可能是保存以前的
 */
export function saveQueue({ saved, merge, save, paint, fail, after = () => {} }) {
  const todo = [];
  let busy = false;
  // paint、fail、after 出错不能打断队列，否则排着的操作就停在这里。错误异步再抛出去，照常出现在控制台
  const safely = async fn => { try { await fn(); } catch (e) { setTimeout(() => { throw e; }); } };
  return {
    get value() { return todo.reduce((now, op) => merge(now, op), saved); },
    sync(v) { if (!todo.length) saved = v; },
    async add(op) {
      todo.push(op);
      safely(paint);
      if (busy) return;
      busy = true;
      try {
        while (todo.length) {
          let err = null;
          try { saved = await save(todo[0], saved) ?? merge(saved, todo[0]); } catch (e) { err = e; }
          todo.shift();
          safely(paint);
          if (err) safely(() => fail(err));
          if (!todo.length) await safely(after);
        }
      } finally {
        busy = false;
      }
    },
  };
}
