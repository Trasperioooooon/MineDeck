// 「反馈问题」：反馈 MineDeck 自己的问题（design-system/redesign/case-share.js 的 BUG 那几段）。
// 入口在「设置 → 关于与其他」；AI 写了草稿时，对话末尾也有一行（shell/assistant/case-entry.js）。
// 没有草稿时直接开一份空的；有草稿（自己没写完的、AI 写的）或提交过的，先列出来。

import { api } from "../core/api.js";
import { openRecords, sentText } from "./case-list.js";
import { openCaseShare } from "./case-share.js";

export const openDraft = ({ wait = null, id }) => openCaseShare({ wait, id, kind: "app" });

/** 新的一份。后端给编号；一个字都没写就关掉的，下次接着用，不会越攒越多。 */
export async function newFeedback({ wait }) {
  const { id } = await wait(api.post("/api/feedback", {}));
  return openCaseShare({ wait, id, kind: "app", blank: true });
}

export async function openFeedback({ wait }) {
  const list = await wait(api.get("/api/feedback"));
  if (!Array.isArray(list) || !list.length) return newFeedback({ wait });
  return openRecords({
    wait,
    title: "反馈问题",
    url: "/api/feedback",
    empty: "暂无反馈",
    share: "查看并提交",
    delTitle: "删除这条反馈？",
    summary: c => [sentText(c) || "尚未提交", c.by ? `由 ${c.by} 记录` : c.session ? "由 AI 助手记录" : ""].filter(Boolean).join(" · "),
    open: c => openDraft({ wait, id: c.id }),
    add: { label: "新建反馈", run: () => newFeedback({ wait }) },
  });
}
