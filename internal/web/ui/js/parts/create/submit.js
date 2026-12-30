// 新建、导入、接管的表单点了「创建」以后：发请求，再把以后要用的东西记下来（handoff.js）。
// 这一段不绑在页面上：点完马上切走，后端照样在建，回来的任务编号、填过的配置、待装清单给哪台都要照样记上，
// 不然任务失败时没有「返回修改」、建好以后清单没人接着装。

import { api, isLeft } from "../../core/api.js";
import { tr } from "../../core/dom.js";
import { toastErr } from "../../kit/toast.js";
import { addonKindOfCore } from "../inst-util.js";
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
    if (!taskId) throw Object.assign(new Error(tr("create.missingTaskId", "未返回任务编号")), { safeSummary: true });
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

// 返回修改的旧草稿在 sessionStorage 里保存了中文值。只在读写旧字段时使用。
const LEGACY_FAMILY = { vanilla: "原版", plugin: "插件", mod: "模组" };
const legacyIds = new Map(Object.entries(LEGACY_FAMILY).map(([id, label]) => [label, id]));

// 原版没有预装步骤，与任何待装项都不兼容。空串表示还没选过。
const draftFamilyOf = core => (core === "vanilla" ? "vanilla" : addonKindOfCore(core));

// 按大类核对一次草稿待装清单：有对不上的就清掉（原版和什么都对不上），都合得上的留着。没记下挑的时候是什么核心的，
// 按 Modrinth 的类型看；有从电脑添加的文件时一律清掉。current() 说这次还算不算数，不算了就不动清单、返回 false
async function checkDraft(pageApi, family, current) {
  if (!current()) return false;
  const cart = await pageApi.get("/api/modcart");
  if (!current()) return false;
  const items = cart?.items || [], local = cart?.local || [];
  const kindOf = it => (it.pickedCore ? addonKindOfCore(it.pickedCore) : it.kind === "plugin" ? "plugin" : "mod");
  if (local.length || items.some(it => kindOf(it) !== family)) await pageApi.post("/api/modcart/clear", {});
  return true;
}

/**
 * 向导里换核心大类时核对草稿待装清单（新建、导入地图共用）。family 是上次选到的大类，返回修改时交回来。
 *   fields      保存到表单草稿的分类字段，同时保留旧版可读的值
 *   pending     正在核对的那次（Promise），没有时是 null：读清单、把清单交给建服以前先等它落定
 *   pick(core)  选了一个核心。换了大类、开始重新核对时返回 true，之前记着的清单摘要不作数了。
 *               第一次不算换：向导开头默认是插件核心，AI 可能刚按模组核心放好清单、再引导人来这里建服。
 *               很快又换了大类时由最后选的那个说了算；还没核对就换回原来的，清单没动过，不用再核对。
 */
export function createDraftCheck(pageApi, family = "") {
  let now = legacyIds.get(family) || family;
  let checked = now; // 清单现在的样子是按哪个大类核对过的，空串是说不准
  let seq = 0;
  let pending = null;
  return {
    get fields() { return { lastAddonFamilyId: now, lastAddonFamily: LEGACY_FAMILY[now] || "" }; },
    get pending() { return pending; },
    pick(core) {
      const next = draftFamilyOf(core);
      if (next === now) return false;
      if (!now) checked = next;
      now = next;
      const mine = ++seq;
      if (next === checked) return false;
      const p = (pending || Promise.resolve())
        .then(() => checkDraft(pageApi, next, () => mine === seq))
        .then(done => { if (done) checked = now; })
        .catch(() => { checked = ""; }) // 清单读不出来：不动它，说不准合不合得上，下次选核心时重新核对（离开了这一页的也走这里，没有下次了）
        .finally(() => { if (pending === p) pending = null; });
      pending = p;
      return true;
    },
  };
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
