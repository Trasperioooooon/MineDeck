// 新建、导入、接管的表单点了「创建」以后：发请求，再把以后要用的东西记下来（handoff.js）。
// 这一段不绑在页面上：点完马上切走，后端照样在建，回来的任务编号、填过的配置、待装清单给哪台都要照样记上，
// 不然任务失败时没有「返回修改」、建好以后清单没人接着装。

import { api, isLeft } from "../../core/api.js";
import { toastErr } from "../../kit/toast.js";
import { nounOfCore } from "./core-picker.js";
import { saveModCartHandoff } from "./handoff.js";

/**
 * 发起后台任务，返回任务编号。页面离开了抛「已离开」（同 ctx.api），发请求和记录照样做完。
 *   send(api)        发请求，返回后端的结果（带 taskId）；用交进来的 api，不用 ctx.api
 *   record(taskId)   请求成功以后记草稿、封面这些，可以是 async
 *   failTitle        离开以后才失败时报错提示的标题；还在这一页时失败由调用的地方自己处理
 *   onLeftFail()     离开以后才失败时的收尾（丢掉暂存的整合包这类）
 */
export async function submitTask(ctx, { send, record, failTitle, onLeftFail = null }) {
  const work = (async () => {
    const res = await send(api);
    const taskId = res && res.taskId;
    if (!taskId) throw new Error("未返回任务编号");
    await record(taskId);
    return taskId;
  })();
  try {
    return await ctx.wait(work);
  } catch (e) {
    if (isLeft(e)) {
      work.catch(err => {
        if (onLeftFail) onLeftFail();
        if (!(err && err.needLogin)) toastErr(failTitle, err);
      });
    }
    throw e;
  }
}

/** 核心大类：待装清单按它核对。原版没有插件和模组这一步，单算一类；页面里空串只表示「还没选过」，不能拿来当原版。 */
export const draftFamilyOf = core => (core === "vanilla" ? "原版" : nounOfCore(core));

/**
 * 向导里换了核心大类：草稿清单和新选的对不上才清，合得上的留着（向导开头默认是插件核心，AI 可能刚按模组核心放好清单、
 * 再引导人来这里建服）。family 是新选的大类（draftFamilyOf），原版和什么都对不上。
 * 没记下挑的时候是什么核心的，按 Modrinth 的类型看；有从电脑添加的文件时照旧清掉。清单读不出来就不动它。
 * current() 说这次还算不算数：人很快又换了大类时，前一次的不清，由最后选的那个说了算。
 */
export async function clearUnfitDraft(pageApi, family, current) {
  if (!current()) return;
  const cart = await pageApi.get("/api/modcart");
  if (!current()) return;
  const items = cart?.items || [], local = cart?.local || [];
  if (!items.length && !local.length) return;
  const nounOf = it => (it.pickedCore ? nounOfCore(it.pickedCore) : it.kind === "plugin" ? "插件" : "模组");
  if (!local.length && items.every(it => nounOf(it) === family)) return;
  await pageApi.post("/api/modcart/clear", {});
}

/**
 * 待装清单里有东西时，把草稿清单记到这台服务器名下，并记下建好以后接着装哪些。
 * seen 是选插件 / 模组那一步人看到的清单（createModCart 的摘要）。装的时候后端拿它和现在的清单核对，对不上就不装：
 * 所以这里不能重新去读一遍清单，那样别处刚塞进来、没人看过的文件也会跟着装进新服务器。
 */
export async function handOffCart(taskId, inst, seen) {
  if (!(seen && seen.total > 0)) return;
  // 没记上不挡建服：任务页照样接着装，只是服务器的插件 / 模组页认不出这份草稿是给它的
  await api.post("/api/modcart/draft/target", { inst }).catch(() => {});
  saveModCartHandoff(taskId, {
    inst,
    expect: (seen.items || []).map(x => x.projectId).filter(Boolean),
    expectLocal: (seen.local || []).map(x => x.sha1).filter(Boolean),
  });
}
