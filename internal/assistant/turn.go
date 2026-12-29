package assistant

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"minedeck/internal/ai"
	"minedeck/internal/ops"
)

// 等待任务单独限次，每次实际等待可多请求一次。普通调用仍保留原来的收尾轮数。
const (
	maxWaits  = 8
	maxRounds = maxTools + 3
)

// attachTTL 打包好的排错资料多久内发送有效（过期了要重新预览，免得发出去的和看到的不一样）。
const attachTTL = 30 * time.Minute

// 思考片段合并后再推：第一段马上发，之后最多约 100ms 一次，避免每个 token 都刷一次界面。
const (
	thinkGap   = 100 * time.Millisecond
	thinkBatch = 240
)

// maxThink 一条回复存下来的思考最多多少字节（会话文件和每次订阅的快照里都有它）。超出时留最后一段。
const maxThink = 32 << 10

func capThink(s string) string {
	if len(s) <= maxThink {
		return s
	}
	cut := len(s) - maxThink
	for cut < len(s) && !utf8.RuneStart(s[cut]) {
		cut++
	}
	return "……（前面的思考太长，没有保存）\n" + s[cut:]
}

type thinkBuf struct {
	b    strings.Builder
	last time.Time
}

func (tb *thinkBuf) add(s string) { tb.b.WriteString(s) }

func (tb *thinkBuf) flush(force bool, emit func(string)) {
	if tb.b.Len() == 0 {
		return
	}
	if !force && !tb.last.IsZero() && time.Since(tb.last) < thinkGap && tb.b.Len() < thinkBatch {
		return
	}
	s := tb.b.String()
	tb.b.Reset()
	tb.last = time.Now()
	emit(s)
}

// ---------- 事件 ----------

// 发给界面的事件：
//
//	{"type":"session","session":View}        订阅时先发一份完整的会话
//	{"type":"item","item":Item}              新增或更新一条（按 id 替换）
//	{"type":"delta","id":"i3","text":"…"}    AI 回复的文字片段（追加到这一条）
//	{"type":"thinking","id":"i3","text":"…"} 思考片段（节流后的一小段，追加；默认折叠）
//	{"type":"state","busy":…,"waiting":…,"needReply":…,"quota":…}
//	{"type":"retry","attempt":1,"err":"…"}  服务商出错，正在重试
type event map[string]any

func (s *Service) publishItem(sess *Session, it *Item) {
	sess.mu.Lock()
	defer sess.mu.Unlock()
	// 快照和推送保持同一顺序，避免旧的待处理卡片覆盖刚回报的结果。
	sess.hub.publish(event{"type": "item", "item": sess.slim(it)})
}

func (s *Service) publishState(sess *Session) {
	sess.mu.Lock()
	defer sess.mu.Unlock()
	v := s.viewLocked(sess)
	sess.hub.publish(event{"type": "state", "busy": v.Busy, "waiting": v.Waiting, "needReply": v.NeedReply, "stale": v.Stale,
		"long": v.Long, "attach": v.Attach, "attachTokens": v.AttachTokens, "images": v.Images, "title": v.Title, "vision": v.Vision,
		"quota": v.Quota})
}

// Subscribe 订阅会话的事件：先给一份完整的会话，之后是增量。cancel 取消订阅。
func (s *Service) Subscribe(who ops.Caller, id string) (*View, <-chan []byte, func(), error) {
	sess, err := s.get(who, id)
	if err != nil {
		return nil, nil, nil, err
	}
	// 订阅和取快照在同一次加锁里做：追加类的事件（delta、thinking）也是在 sess.mu 里改完就推的，
	// 这样一个片段要么已经在快照里、要么之后作为事件到达，不会两边都有（中途打开面板时重复一段）。
	sess.mu.Lock()
	ch, cancel := sess.hub.subscribe()
	v := s.viewLocked(sess)
	sess.mu.Unlock()
	return v, ch, cancel, nil
}

// ---------- 发消息、继续、停止 ----------

// Send 用户发一条消息，在后台开始这一轮（结果经事件推给界面）。attach 为 true 时附上之前预览过的排错资料。
// 有确认卡片还没处理时，没处理的提案作废（「用户没有处理就发了新消息」），结果一起交还给 AI。
func (s *Service) Send(who ops.Caller, id, text string, attach bool) error {
	return s.SendWithFiles(who, id, text, attach, nil)
}

// SendWithFiles 发消息并可附带图片、文本或 .log.gz 附件（B6-01、B6-02）。
func (s *Service) SendWithFiles(who ops.Caller, id, text string, attach bool, uploads []UploadFile) error {
	sess, err := s.get(who, id)
	if err != nil {
		return err
	}
	text = strings.TrimSpace(text)
	if utf8.RuneCountInString(text) > 20000 {
		return ops.Errorf(400, "消息太长了（最多 2 万字）")
	}
	// 先做 start 里那几样便宜的检查（AI 能不能用、今天的额度、正在回复、会话不能接着用），start 里照样再查一遍：
	// 发不出去的时候不白解码、缩放图片；纯文字也先查，免得下面估额度的 429 盖住「正在回复」「不能接着用」
	if err := s.canStart(sess); err != nil {
		return err
	}
	prep, err := s.prepareFiles(uploads)
	if err != nil {
		return err
	}
	sess.mu.Lock()
	var pack string
	if attach {
		if sess.attach == nil || s.now().Sub(sess.attach.created) > attachTTL {
			sess.mu.Unlock()
			return ops.Errorf(409, "排错资料已经过期，请重新点「让 AI 分析」生成预览")
		}
		pack = sess.attach.text
		if text == "" && len(prep.items) == 0 {
			text = "请帮我分析这台服务器的问题。"
		}
	}
	hist := historyImages(sess)
	sess.mu.Unlock()
	if text == "" && len(prep.items) == 0 {
		return ops.Errorf(400, "消息是空的")
	}
	// B6-02：发送前按估算的 token 对照今日剩余额度，超了直接拦下。纯文字也拦：对话历史里的图每一轮都照发（作者 12-01 定算上）
	if q := s.quota(); q.Limit > 0 && q.Used < q.Limit {
		est := estimateSend(text, pack, prep.textBlocks, len(prep.images)+hist)
		if rem := q.Limit - q.Used; int64(est) > rem {
			if hist > 0 {
				return ops.Errorf(429, "本次内容预计约 %d token（含对话里每轮都会重发的 %d 张图片），超出今日剩余额度（%d token）", est, hist, rem)
			}
			return ops.Errorf(429, "本次内容预计约 %d token，超出今日剩余额度（%d token）", est, rem)
		}
	}
	return s.start(who, sess, func(ctx context.Context) bool { return s.addUser(sess, text, pack, prep) })
}

// estimateSend 发送前估这一轮大约要多少 token（B6-02）：这次的文字、排错资料、文本附件拼给 AI 的样子，加上这次附的图和
// 对话历史里每一轮都照发的图，每张图按 imageTokenFallback 算。界面（shell/assistant/attachments.js 的 estimateSendTokens）
// 和仿真后端照同一个算法，拦与不拦三处一致。
func estimateSend(text, pack string, blocks []string, images int) int {
	est := estimateTokens(text) + estimateTokens(pack) + images*imageTokenFallback
	for _, b := range blocks {
		est += estimateTokens(b)
	}
	return est
}

// Continue 上一次回复没完成（停止、出错、空回复），或者确认卡片都处理完了：接着让 AI 回复。
func (s *Service) Continue(who ops.Caller, id string) error {
	sess, err := s.get(who, id)
	if err != nil {
		return err
	}
	return s.start(who, sess, nil)
}

// Stop 停止正在进行的回复（已经执行的工具不撤回）。
func (s *Service) Stop(who ops.Caller, id string) error {
	sess, err := s.get(who, id)
	if err != nil {
		return err
	}
	sess.mu.Lock()
	if sess.cancel != nil {
		sess.cancel()
	} else if w := sess.Wait; w != nil && len(w.Guides) > 0 {
		// 引导已经暂停，没有运行中的请求可取消。只撤销未处理的引导，不代替用户处理其他卡片。
		sess.cancelGuidesLocked(guideStopped)
		if len(w.Results) == len(w.Calls) {
			s.handBackLocked(sess)
		}
		sess.Updated = s.now()
		_ = s.saveLocked(sess)
	}
	sess.mu.Unlock()
	s.publishState(sess)
	return nil
}

// beginErr AI 用不了（没配好、停用了、今天的额度用完了）时回给界面的错误：额度用完是 429，其余 400。
func beginErr(err error) error {
	var qe *ai.QuotaError
	if errors.As(err, &qe) {
		return ops.Wrap(429, err)
	}
	return ops.Wrap(400, err)
}

// blockedLocked 这个会话眼下能不能开始新的一轮：正在回复，或者 AI 设置改过、不能接着用（调用方持有 sess.mu）。
func (s *Service) blockedLocked(sess *Session) error {
	// 已确认的操作会自行回报结局。不能由新消息或「继续回复」把它当成过期卡片收掉。
	if sess.Wait != nil && len(sess.Wait.Executing) > 0 {
		return ops.Errorf(409, "正在执行…")
	}
	if sess.busy {
		return ErrBusy
	}
	if st := s.stale(sess); st != "" {
		return ops.Errorf(409, "%s", st)
	}
	return nil
}

// canStart start 开头那几样检查，只查不占：带附件的消息在解码图片之前先调它。
func (s *Service) canStart(sess *Session) error {
	if err := s.ai.Begin(ai.FeatAssistant); err != nil {
		return beginErr(err)
	}
	sess.mu.Lock()
	defer sess.mu.Unlock()
	return s.blockedLocked(sess)
}

// start 检查能不能开始，然后在后台跑这一轮。prepare 在回复之前执行（追加用户的话），返回 false 表示不用再请求 AI。
func (s *Service) start(who ops.Caller, sess *Session, prepare func(ctx context.Context) bool) error {
	if err := s.ai.Begin(ai.FeatAssistant); err != nil {
		return beginErr(err)
	}
	sess.mu.Lock()
	if err := s.blockedLocked(sess); err != nil {
		sess.mu.Unlock()
		return err
	}
	if prepare == nil && sess.Wait == nil && !sess.conv.NeedsReply() {
		sess.mu.Unlock()
		return ops.Errorf(409, "没有要继续的回复")
	}
	if prepare == nil && sess.Wait != nil && len(sess.Wait.Results) < len(sess.Wait.Calls) && !s.expiredAllLocked(sess) {
		sess.mu.Unlock()
		return ops.Errorf(409, "还有确认卡片没处理")
	}
	// 确认请求可能已经从注册表取走提案，尚未进入 onConfirming。必须在接受消息前决出先后。
	var notify func()
	if open := sess.Wait.pendingProposals(); len(open) > 0 {
		var ok bool
		if notify, ok = s.reg.CancelAssistantPending(who, sess.ID, open); !ok {
			sess.mu.Unlock()
			return ops.Errorf(409, "正在执行…")
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	sess.busy, sess.cancel = true, cancel
	sess.mu.Unlock()
	if notify != nil {
		notify()
	}
	s.publishState(sess)
	go s.turn(ctx, who, sess, prepare)
	return nil
}

// expiredAllLocked 没处理的提案是不是都过期了（过期的可以直接继续）；文件读取和手动引导卡不过期。
func (s *Service) expiredAllLocked(sess *Session) bool {
	now := s.now()
	for pid, callID := range sess.Wait.Props {
		if _, ok := sess.Wait.Results[callID]; ok {
			continue
		}
		if p := s.reg.Proposal(pid); p != nil && now.Before(p.Expires) {
			return false
		}
	}
	for _, pr := range sess.Wait.Reads {
		if _, ok := sess.Wait.Results[pr.CallID]; !ok {
			return false
		}
	}
	for _, callID := range sess.Wait.Guides {
		if _, ok := sess.Wait.Results[callID]; !ok {
			return false
		}
	}
	return true
}

// turn 后台跑一轮：先把等着的确认卡片收尾（没处理的作废），追加用户的话，再循环请求 AI、执行工具。
func (s *Service) turn(ctx context.Context, who ops.Caller, sess *Session, prepare func(ctx context.Context) bool) {
	defer func() {
		sess.mu.Lock()
		sess.busy, sess.cancel = false, nil
		// 最后一张卡片可能恰好在 runTools 决定暂停后、清除 busy 前处理完。
		resume := sess.Wait != nil && sess.Wait.resumePending
		if w := sess.Wait; w != nil && ctx.Err() != nil { // 用户点过停止：交还结果后由用户决定要不要继续
			resume = false
			sess.cancelGuidesLocked(guideStopped)
			if len(w.Results) == len(w.Calls) {
				s.handBackLocked(sess)
			}
		}
		sess.Updated = s.now()
		_ = s.saveLocked(sess)
		sess.mu.Unlock()
		s.publishState(sess)
		if resume {
			s.resume(sess)
		}
	}()
	var budget turnBudget
	sess.mu.Lock()
	if w := sess.Wait; w != nil && prepare == nil { // 确认卡片处理完了，接着这一轮
		budget = w.nextBudget()
		w.resumePending = false
		ctx = ai.ResumeResponseBudget(ctx, w.ResponseBytes)
	}
	sess.mu.Unlock()
	if !s.settleWait(who, sess) {
		return
	}
	if prepare != nil && !prepare(ctx) {
		return
	}
	s.loop(ctx, sess, budget)
}

func (w *Wait) pendingProposals() []string {
	if w == nil {
		return nil
	}
	var open []string
	for pid, callID := range w.Props {
		if _, ok := w.Results[callID]; !ok {
			open = append(open, pid)
		}
	}
	return open
}

// settleWait 把等着的这一轮收尾：没处理的提案和文件读取卡片作废，全部结果一起交还给 AI。
func (s *Service) settleWait(who ops.Caller, sess *Session) bool {
	sess.mu.Lock()
	w := sess.Wait
	open := w.pendingProposals()
	var openReads []*PendingRead
	if w != nil {
		sess.cancelGuidesLocked(guideExpired)
		for _, pr := range w.Reads {
			if _, ok := w.Results[pr.CallID]; !ok {
				openReads = append(openReads, pr)
			}
		}
	}
	sess.mu.Unlock()
	if w == nil {
		return true
	}
	for _, pid := range open {
		// 仍缺结果的是已经由注册表回收的提案。已取走的提案在接受消息前已排除或通知。
		out := string(ops.OutExpired)
		sess.mu.Lock()
		callID := w.Props[pid]
		if _, done := w.Results[callID]; done {
			sess.mu.Unlock()
			continue
		}
		w.Results[callID] = ai.ToolResult{ID: callID, IsError: true, Content: outcomeText(out, "")}
		it := setOutcome(sess, pid, out, "", who.Actor, "")
		if it != nil {
			setSent(it, callID, w.Results[callID].Content)
		}
		sess.mu.Unlock()
		if it != nil {
			s.publishItem(sess, it)
		}
	}
	for _, pr := range openReads {
		sess.mu.Lock()
		if _, ok := w.Results[pr.CallID]; !ok {
			w.Results[pr.CallID] = ai.ToolResult{ID: pr.CallID, IsError: true, Content: fileReadCanceledText}
			it := setReadOutcome(sess, pr.ID, "canceled", fileReadCanceledText, "")
			sess.mu.Unlock()
			if it != nil {
				s.publishItem(sess, it)
			}
		} else {
			sess.mu.Unlock()
		}
	}
	sess.mu.Lock()
	defer sess.mu.Unlock()
	return s.handBackLocked(sess)
}

// handBackLocked 把等着的这一轮的全部结果交还给 AI（调用方持有 sess.mu，sess.Wait 不为 nil）。
func (s *Service) handBackLocked(sess *Session) bool {
	if err := sess.conv.AddToolResults(orderedResults(sess.Wait)); err != nil {
		s.noticeLocked(sess, "error", "结果没能交给 AI："+err.Error())
		return false
	}
	sess.Wait = nil
	return true
}

func setSent(it *Item, callID, content string) {
	for _, t := range it.Tools {
		if t.ID == callID {
			t.Sent = content
		}
	}
}

func orderedResults(w *Wait) []ai.ToolResult {
	out := make([]ai.ToolResult, 0, len(w.Calls))
	for _, c := range w.Calls {
		r, ok := w.Results[c.ID]
		if !ok {
			r = ai.ToolResult{ID: c.ID, IsError: true, Content: "没有执行。"}
		}
		out = append(out, r)
	}
	return out
}

// addUser 追加用户的话：脱敏后发给 AI（附上排错资料和文本/图片附件）；界面上显示原话和附件卡片。
func (s *Service) addUser(sess *Session, text, pack string, prep *preparedFiles) bool {
	if prep == nil {
		prep = &preparedFiles{}
	}
	masked := s.redact.Text(text)
	var parts []string
	if masked != "" {
		parts = append(parts, masked)
	}
	if pack != "" {
		parts = append(parts, pack)
	}
	parts = append(parts, prep.textBlocks...)
	sent := strings.Join(parts, "\n\n")

	sess.mu.Lock()
	if err := sess.conv.AddUserMessage(sent, prep.images); err != nil {
		s.noticeLocked(sess, "error", "发不出去："+err.Error())
		sess.mu.Unlock()
		return false
	}
	it := sess.newItem("user", s.now())
	it.Text = text
	if sent != text {
		it.Sent = sent
	}
	it.Masked = (masked != text) || prep.anyMasked
	if len(prep.items) > 0 {
		it.Files = prep.items
	}
	if pack != "" {
		it.Attach = utf8.RuneCountInString(pack)
		sess.attach = nil
	}
	if sess.Title == "新会话" || strings.HasPrefix(sess.Title, "新会话 · ") {
		fallbackName := ""
		if len(prep.items) > 0 {
			fallbackName = prep.items[0].Name
		}
		sess.Title = title(text, sess.Inst, pack != "", fallbackName)
	}
	_ = s.saveLocked(sess)
	sess.mu.Unlock()
	s.publishItem(sess, it)
	return true
}

func title(text, inst string, analyze bool, firstFile string) string {
	if analyze && inst != "" {
		return "分析「" + inst + "」的问题"
	}
	t := strings.Join(strings.Fields(text), " ")
	if t == "" && firstFile != "" {
		t = firstFile
	}
	if r := []rune(t); len(r) > 30 {
		t = string(r[:30]) + "…"
	}
	return t
}

func (s *Service) noticeLocked(sess *Session, level, text string) *Item {
	return s.noticeDetailLocked(sess, level, text, "")
}

// noticeDetailLocked 带原文的提示：text 是给人看的结论，detail 是脱敏后的报错原文（界面上「复制原文」）。
func (s *Service) noticeDetailLocked(sess *Session, level, text, detail string) *Item {
	it := sess.newItem("notice", s.now())
	it.Level, it.Text, it.Detail = level, text, detail
	sess.hub.publish(event{"type": "item", "item": sess.slim(it)})
	return it
}

// failText 请求失败时提示的正文和原文。正文只写结论（docs/文案重写/01-补完口径.md）：
//   - 有 Hint 的接 Hint；回复中途断开的单独说（流里来的错误、网络断开的 Hint 接在后面）；
//   - 本来就是一句短的中文、除了网址和几个固定叫法（Key、AI、服务商名）不夹英文的（比如「还没选模型」「先填写 Key」）照用；
//   - 剩下带状态码、英文原话、路径的只写「请求 AI 失败」，原文放进 detail（界面上「复制原文」）。
//     拿不准的宁可放进 detail：正文里少一句，比正文里冒出一串英文好。
func failText(err error, raw string) (text, detail string) {
	h := ai.HintOf(err)
	if errors.Is(err, ai.ErrDisconnected) && errors.Is(err, ai.ErrResponseTooLarge) {
		return ai.ErrResponseTooLarge.Error(), raw
	}
	if errors.Is(err, ai.ErrDisconnected) {
		if h != "" {
			return "回复中途断开了：" + h, raw
		}
		return "回复中途断开了", raw
	}
	if h != "" {
		return "请求 AI 失败：" + h, raw
	}
	if plainChinese(raw) {
		return "请求 AI 失败：" + raw, ""
	}
	return "请求 AI 失败", raw
}

// plainChinese 能不能原样放进正文：六十字以内、有汉字，去掉网址和固定叫法以后没有两个字母以上的英文。
func plainChinese(raw string) bool {
	if utf8.RuneCountInString(raw) > 60 || !hasHan(raw) {
		return false
	}
	rest := knownWord.ReplaceAllString(urlLike.ReplaceAllString(raw, ""), "")
	return !englishWord.MatchString(rest)
}

var (
	// 网址只算到第一个非 ASCII 字符（后面紧跟的中文标点、中文说明不算网址）；不分大小写
	urlLike = regexp.MustCompile(`(?i)https?://[!-~]*`)
	// 程序自己的中文提示里会出现的固定叫法
	knownWord   = regexp.MustCompile(`\b(?:AI|API|Key|Token|token|MB|Claude|OpenAI|DeepSeek|MiMo|Kimi|Qwen|Ollama)\b`)
	englishWord = regexp.MustCompile(`[A-Za-z]{2,}`)
)

func hasHan(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Han, r) {
			return true
		}
	}
	return false
}

func (s *Service) notice(sess *Session, level, text string) {
	sess.mu.Lock()
	s.noticeLocked(sess, level, text)
	sess.mu.Unlock()
}

// loop 循环请求 AI、执行工具，直到 AI 不再调用工具、要等确认卡片，或者出错。
func (s *Service) loop(ctx context.Context, sess *Session, budget turnBudget) {
	ctx = ai.WithResponseBudget(ctx)
	for {
		if budget.Rounds >= maxRounds+min(budget.Waits, maxWaits) {
			s.notice(sess, "warn", "这一轮请求 AI 的次数到上限了，先停在这里。可以点「继续回复」，或者换个问法。")
			return
		}
		budget.Rounds++

		if err := s.ai.Begin(ai.FeatAssistant); err != nil {
			s.fail(sess, nil, err)
			return
		}
		cl, target, err := s.ai.ClientWithCurrent(true)
		if err != nil {
			s.fail(sess, nil, err)
			return
		}
		sess.mu.Lock()
		// 等卡片期间可能已经切换配置，不能把旧会话的工具清单发给只支持对话的新模型。
		if stale := s.staleFor(sess, target); stale != "" {
			s.noticeLocked(sess, "warn", stale)
			sess.mu.Unlock()
			return
		}
		it := sess.newItem("assistant", s.now())
		conv := sess.conv
		sess.mu.Unlock()
		s.publishItem(sess, it)

		// 思考片段先攒着，推出去的那一刻才记进 it.Think（和推送在同一次加锁里），快照和事件才对得上。
		// 正文或工具调用一开始就把攒着的推完，不然思考的最后一小段要等这一轮全部结束才出现。
		var think thinkBuf
		flushThink := func(force bool) {
			think.flush(force, func(text string) {
				sess.mu.Lock()
				it.Think += text
				sess.hub.publish(event{"type": "thinking", "id": it.ID, "text": text})
				sess.mu.Unlock()
			})
		}
		res, err := cl.Chat(ctx, conv, func(e ai.Event) {
			switch e.Type {
			case ai.EvText:
				flushThink(true)
				sess.mu.Lock()
				it.Text += e.Text
				sess.hub.publish(event{"type": "delta", "id": it.ID, "text": e.Text})
				sess.mu.Unlock()
			case ai.EvToolStart:
				flushThink(true)
				if e.Tool != nil {
					sess.hub.publish(event{"type": "tool_start", "id": it.ID, "name": e.Tool.Name})
				}
			case ai.EvRetry:
				sess.hub.publish(event{"type": "retry", "attempt": e.Attempt, "err": s.redact.Text(e.Err), "hint": e.Hint})
			case ai.EvReasoning:
				think.add(e.Text)
				flushThink(false)
			}
		})
		flushThink(true)
		cost := s.ai.Record(ai.FeatAssistant, res) // 不管成没成功，花了的都要记
		if ctx.Err() == nil && !sess.AdviceOnly && len(sess.Tools) > 0 && ai.ToolsUnsupported(err) {
			if saveErr := s.ai.NoteUnsupported(target); saveErr != nil {
				s.notice(sess, "warn", "未能保存模型能力，请在「设置 → AI」重新测试连接。")
			}
			err = errNoTools
		}
		sess.mu.Lock()
		if res != nil {
			u := res.Usage
			it.Usage, it.Cost, it.Model = &u, cost, res.Model
			if res.Reasoning != "" {
				it.Think = res.Reasoning
			}
			it.Think = capThink(it.Think)
			if res.Usage.Prompt() > 100000 {
				sess.Long = true
			}
		}
		if err == nil && res.Stop == ai.StopRefusal {
			err = errRefused
		}
		if err == nil && sess.AdviceOnly && len(res.ToolCalls) != 0 {
			// 即使服务商在无工具请求中返回了调用，也不能执行或写入等待队列。
			err = errNoTools
		}
		if err == nil && len(res.ToolCalls) > 0 {
			// 本批卡片和结果按调用编号一一对应。写入历史前拦下无法交还结果的回复。
			seen := make(map[string]bool, len(res.ToolCalls))
			for _, call := range res.ToolCalls {
				if call.ID == "" || seen[call.ID] {
					err = errors.New("服务商返回的工具调用编号为空或重复，请重试")
					break
				}
				seen[call.ID] = true
			}
		}
		if err == nil && conv.AddResult(res) != nil { // 空回复：Claude 空的 end_turn、OpenAI 兼容只给了思考内容
			err = errEmpty
		}
		if err != nil {
			sess.mu.Unlock()
			if ctx.Err() != nil { // 用户点了停止（开始输出以后停的，接入层报的是「中途断开」）
				err = context.Canceled
			}
			s.fail(sess, it, err)
			return
		}
		it.Text = res.Text
		if res.Stop == ai.StopMaxTokens && len(res.ToolCalls) == 0 {
			s.noticeLocked(sess, "warn", "回复太长，到了输出上限，后面的被截断了")
		}
		_ = s.saveLocked(sess)
		sess.mu.Unlock()
		s.publishItem(sess, it)
		if len(res.ToolCalls) == 0 {
			return
		}
		if !s.runTools(ctx, sess, it, res, &budget) {
			return // 等确认卡片
		}
	}
}

var (
	errRefused = errors.New("模型拒绝回答这个问题")
	errEmpty   = errors.New("模型没有给出回复")
	errNoTools = errors.New(adviceNotice)
)

// fail 这次请求没得到能用的回复：记账已经做了；最后一条是用户的话就撤回（界面把原话放回输入框，换个说法再问），
// 否则会话停在「工具结果已交回、等 AI 回复」，可以继续回复或者接着说话。
func (s *Service) fail(sess *Session, it *Item, err error) {
	sess.mu.Lock()
	defer sess.mu.Unlock()
	if it != nil {
		// 只有思考、没有正文和工具调用的也撤掉：下面会把用户的话撤回、放回输入框，
		// 留着这段思考就成了挂在撤回消息后面的孤儿，重发以后还一直留在历史里。
		if it.Text == "" && len(it.Tools) == 0 {
			sess.Items = removeItem(sess.Items, it.ID)
			sess.hub.publish(event{"type": "remove", "id": it.ID})
		} else {
			it.Partial, it.Think = true, capThink(it.Think)
			sess.hub.publish(event{"type": "item", "item": sess.slim(it)})
		}
	}
	if sess.conv.UndoUser() {
		for k := len(sess.Items) - 1; k >= 0; k-- {
			if sess.Items[k].Kind == "user" && !sess.Items[k].Withdrawn {
				sess.Items[k].Withdrawn = true
				sess.hub.publish(event{"type": "item", "item": sess.slim(sess.Items[k])})
				break
			}
		}
	}
	var msg, detail string
	var qe *ai.QuotaError
	switch {
	case errors.Is(err, context.Canceled):
		msg = "已停止"
	case errors.As(err, &qe), errors.Is(err, ai.ErrDisabled), errors.Is(err, errNoTools):
		msg = err.Error()
	case errors.Is(err, errRefused):
		msg = "模型拒绝回答这个问题。可以换个说法再问，或者开一个新会话。"
	case errors.Is(err, errEmpty):
		msg = "模型没有给出回复。可以换个说法再问一次。"
	default:
		msg, detail = failText(err, s.redact.Text(err.Error()))
	}
	level := "error"
	if msg == "已停止" {
		level = "info"
	}
	s.noticeDetailLocked(sess, level, msg, detail)
	_ = s.saveLocked(sess)
}

func removeItem(items []*Item, id string) []*Item {
	out := items[:0]
	for _, it := range items {
		if it.ID != id {
			out = append(out, it)
		}
	}
	return out
}

// runTools 执行这次回复里的工具调用：读操作直接执行，写操作和危险操作生成提案。返回 true 表示结果都有了
// （已经交回，可以接着请求 AI），false 表示要等确认卡片（或者出错停下了）。
func (s *Service) runTools(ctx context.Context, sess *Session, it *Item, res *ai.Result, budget *turnBudget) bool {
	sess.mu.Lock()
	w := &Wait{Item: it.ID, Calls: res.ToolCalls, Results: map[string]ai.ToolResult{}, Props: map[string]string{},
		turnBudget: *budget, ResponseBytes: ai.ResponseBytes(ctx)} // 执行期间处理卡片会存盘，已用的次数要在里面
	sess.Wait = w // 先挂上：确认得很快时，操作层的通知回来也找得到
	caller := sess.caller()
	sess.mu.Unlock()
	for _, tc := range res.ToolCalls {
		opName := sess.Tools[tc.Name]
		isFileRead := opName == fileReadOp
		isWait := opName == "task.wait"
		var op *ops.Op
		if !isFileRead {
			op = s.reg.Op(opName)
		}
		ti := &ToolItem{ID: tc.ID, Name: tc.Name, Args: tc.Args, Status: "running"}
		if isFileRead {
			ti.Op, ti.Title, ti.Level = fileReadOp, "读取本机文件", "R"
		} else if op != nil {
			ti.Op, ti.Title, ti.Level = op.Name, op.Title, op.Level.String()
		}
		sess.mu.Lock()
		it.Tools = append(it.Tools, ti)
		sess.mu.Unlock()
		s.publishItem(sess, it)

		var status, msg, content string
		var prop *ops.Proposal
		var guide *Guide
		var readDone bool
		switch {
		case ctx.Err() != nil:
			status, msg = "skipped", "已停止，本次调用未执行。"
		case res.Stop == ai.StopMaxTokens:
			status, msg = "skipped", "回复到了输出上限被截断，这次调用的参数可能不完整，没有执行。"
		case tc.Bad != "":
			status, msg = "error", "参数格式不对（"+s.redact.Text(tc.Bad)+"），没有执行。请重新调用。"
		case (isFileRead || tc.Name == fileReadToolName) && !fileReadPlatformAllowed():
			status, msg = "error", "Linux 服务端模式已禁用读取主机其它文件的 file_read 工具。"
		case !isFileRead && op == nil:
			status, msg = "error", "没有这个工具："+s.redact.Text(tc.Name)
		case isFileRead && (!caller.Local || caller.Source != ops.SrcAssistant):
			status, msg = "error", "局域网会话不能读取主机上的其它文件。"
		case isWait && budget.Waits >= maxWaits:
			status, msg = "skipped", fmt.Sprintf("本轮等待任务已达 %d 次上限，本次未执行。请说明已知进度，不要假定任务已经结束。", maxWaits)
		case !isWait && budget.Tools >= maxTools:
			status, msg = "skipped", fmt.Sprintf("这一轮已经调用了 %d 次工具，到上限了，没有执行。请根据已经拿到的信息回答；需要的话请用户让你继续。", maxTools)
		case isFileRead:
			budget.Tools++
			s.runFileRead(sess, w, ti, tc)
			readDone = true
		default:
			if isWait {
				budget.Waits++
			} else {
				budget.Tools++
			}
			out, err := s.reg.Do(ctx, caller, opName, ops.Args(tc.Args))
			if err != nil {
				status, msg = "error", "执行失败："+s.redact.Text(err.Error())
				content = "执行失败：\n" + FormatError(s.redact, err)
				break
			}
			switch p := out.(type) {
			case *ops.Proposal:
				status, prop = "pending", p
			case *Guide:
				status, guide = "pending", p
				guide.Instruction = s.redact.Text(guide.Instruction)
			default:
				status, content = "done", s.content(out)
			}
		}
		if readDone {
			s.publishItem(sess, it)
			continue
		}
		if content == "" && msg != "" {
			content = s.content(msg)
		}
		sess.mu.Lock()
		ti.Status = status
		switch {
		case prop != nil:
			ti.Level = prop.Level.String() // 预览可能按实际改动提高本次风险等级
			ti.Proposal = proposalView(prop)
			w.Props[prop.ID] = tc.ID
		case guide != nil:
			if w.Guides == nil {
				w.Guides = make(map[string]string)
			}
			id := newID("gd_")
			ti.Proposal = &ProposalView{ID: id, Kind: "guide", Op: opName, Title: ti.Title, Level: ti.Level, Guide: guide}
			w.Guides[id] = tc.ID
			w.turnBudget = *budget
			_ = s.saveLocked(sess) // 同批后面可能还要等长任务，先保存可操作的卡片
		case status == "done":
			ti.Sent = content
			w.Results[tc.ID] = ai.ToolResult{ID: tc.ID, Content: content}
		default:
			ti.Error, ti.Sent = msg, content
			w.Results[tc.ID] = ai.ToolResult{ID: tc.ID, IsError: true, Content: content}
		}
		var early *ops.Resolution
		if prop != nil {
			if r, ok := sess.early[prop.ID]; ok {
				delete(sess.early, prop.ID)
				early = &r
			}
		}
		sess.mu.Unlock()
		if early != nil {
			s.applyResolution(sess, *early)
		}
		s.publishItem(sess, it)
	}
	sess.mu.Lock()
	defer sess.mu.Unlock()
	w.turnBudget = *budget
	w.ResponseBytes = ai.ResponseBytes(ctx)
	if len(w.Results) < len(w.Calls) {
		_ = s.saveLocked(sess)
		return false // 等确认卡片：处理完了由操作层的通知接着跑（resume）
	}
	*budget = w.nextBudget() // 本批提案在其他工具执行期间已全部处理
	sess.Wait = nil
	if err := sess.conv.AddToolResults(orderedResults(w)); err != nil {
		s.noticeLocked(sess, "error", "结果没能交给 AI："+err.Error())
		return false
	}
	_ = s.saveLocked(sess)
	return true
}

func proposalView(p *ops.Proposal) *ProposalView {
	return &ProposalView{ID: p.ID, Op: p.Op, Title: p.Title, Level: p.Level.String(), Args: p.Args, Plan: p.Plan, Consent: p.Consent, Expires: p.Expires}
}

// content 工具结果交还给 AI 的样子，见 FormatResult。
func (s *Service) content(v any) string { return FormatResult(s.redact, v) }

// FormatResult 操作的结果交给 AI 的样子：脱敏后的紧凑 JSON（字符串原样脱敏），外面加上边界标记，超过 64 KB 截断并注明。
// 带 lines 的结果（控制台、日志的末尾）从最旧的行删起，留下最新的；其余的截掉后面的部分。应用内助手和 MCP 接口共用。
func FormatResult(red *Redactor, v any) string {
	var body string
	if str, ok := v.(string); ok {
		body = red.Text(str)
	} else {
		body = red.JSON(v)
		if len(body) > maxResult {
			body = trimLines(red, v, body)
		}
	}
	return dataBlock(body)
}

// dataBlock 为已脱敏的正文标出不可信数据边界。
func dataBlock(body string) string {
	if len(body) > maxResult {
		cut := maxResult
		for cut > 0 && !utf8.RuneStart(body[cut]) {
			cut--
		}
		body = body[:cut] + fmt.Sprintf("\n……（已截断：结果共 %d KB，只给出前 64 KB。需要后面的内容请缩小范围再查）", (len(body)+1023)/1024)
	}
	return dataBegin + "\n" + maskMarks(body) + "\n" + dataEnd
}

// maskMarks 正文里出现的同名边界标记换掉：日志或配置不能提前结束数据段，也不能另起一段。
func maskMarks(s string) string {
	s = strings.ReplaceAll(s, dataBegin, "〔数据开始〕")
	return strings.ReplaceAll(s, dataEnd, "〔数据结束〕")
}

// UserWords 用户在确认卡片上写的话（拒绝的理由）交给 AI 的样子：脱敏，但不放进数据段。
// 这是用户本人的意思，标成不可信数据的话，AI 会照规矩不理会（比如「内存改成 4G 再来」）。
func UserWords(red *Redactor, s string) string { return maskMarks(red.Text(s)) }

// trimLines 结果里有 lines 数组时，从前面删行直到装得下，并写明删了几行。
func trimLines(red *Redactor, v any, body string) string {
	var m map[string]any
	if decode(v, &m) != nil {
		return body
	}
	lines, ok := m["lines"].([]any)
	if !ok || len(lines) < 2 {
		return body
	}
	lo, hi := 1, len(lines) // 二分找最少删几行
	for lo < hi {
		mid := (lo + hi) / 2
		m["lines"], m["omitted"] = lines[mid:], fmt.Sprintf("太长了，前面 %d 行没有给出", mid)
		if len(red.JSON(m)) <= maxResult {
			hi = mid
		} else {
			lo = mid + 1
		}
	}
	m["lines"], m["omitted"] = lines[lo:], fmt.Sprintf("太长了，前面 %d 行没有给出", lo)
	return red.JSON(m)
}

// ---------- 提案确认与处理结果 ----------

func (s *Service) proposalSession(p *ops.Proposal) *Session {
	if p == nil || p.Caller.Source != ops.SrcAssistant {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.sessions[p.Caller.Session]
}

// 确认后复查和执行期间，原订阅、重新取会话以及新订阅都应看到同一状态。
func (s *Service) onConfirming(p *ops.Proposal) {
	sess := s.proposalSession(p)
	if sess == nil {
		return
	}
	sess.mu.Lock()
	w := sess.Wait
	if w == nil {
		sess.mu.Unlock()
		return
	}
	if w.Executing == nil {
		w.Executing = make(map[string]bool)
	}
	w.Executing[p.ID] = true
	_ = s.saveLocked(sess)
	it := sess.item(w.Item)
	sess.mu.Unlock()
	if it != nil {
		s.publishItem(sess, it)
	}
	s.publishState(sess)
}

// onResolve 操作层通知：助手提出的提案处理完了（确认后执行完、执行失败、拒绝、过期、作废）。
// 记进会话，这一轮的提案都处理完了就接着请求 AI。
func (s *Service) onResolve(r ops.Resolution) {
	sess := s.proposalSession(r.Proposal)
	if sess == nil {
		return
	}
	if s.applyResolution(sess, r) {
		s.resume(sess)
	}
}

// applyResolution 把结果记进等着的这一轮；返回这一轮是不是都处理完了。
func (s *Service) applyResolution(sess *Session, r ops.Resolution) bool {
	sess.mu.Lock()
	w := sess.Wait
	callID := ""
	if w != nil {
		callID = w.Props[r.Proposal.ID]
		delete(w.Executing, r.Proposal.ID)
	}
	if callID == "" { // 还没记下对照（确认得极快）：先存着
		if w != nil || sess.busy {
			if sess.early == nil {
				sess.early = map[string]ops.Resolution{}
			}
			sess.early[r.Proposal.ID] = r
		}
		sess.mu.Unlock()
		return false
	}
	if _, done := w.Results[callID]; done {
		sess.mu.Unlock()
		return false
	}
	errText := ""
	if r.Err != nil {
		errText = s.redact.Text(r.Err.Error())
	}
	reason := UserWords(s.redact, r.Reason)
	res := ai.ToolResult{ID: callID, IsError: r.Outcome != ops.OutDone}
	switch r.Outcome {
	case ops.OutDone:
		res.Content = "用户确认了，已经执行。结果：\n" + s.content(r.Result)
	case ops.OutCanceled:
		reason = ""
		res.Content = outcomeText(string(r.Outcome), "")
	case ops.OutRejected:
		res.Content = outcomeText(string(r.Outcome), reason)
	default:
		res.Content = outcomeText(string(r.Outcome), "") + "\n" + FormatError(s.redact, r.Err)
	}
	if r.By.Source.Human() && (r.Outcome == ops.OutDone || r.Outcome == ops.OutFailed) {
		w.Confirmed = true
	}
	w.Results[callID] = res
	it := setOutcome(sess, r.Proposal.ID, string(r.Outcome), reason, r.By.Actor, errText)
	if it != nil {
		setSent(it, callID, res.Content)
	}
	all := len(w.Results) == len(w.Calls)
	w.resumePending = all && sess.busy
	sess.Updated = s.now()
	_ = s.saveLocked(sess)
	busy := sess.busy
	sess.mu.Unlock()
	if it != nil {
		s.publishItem(sess, it)
	}
	if !all {
		s.publishState(sess)
	}
	return all && !busy
}

// resume 这一轮的确认卡片都处理完了：接着请求 AI（人刚处理完，接着花 token 是预期之中的）。
func (s *Service) resume(sess *Session) {
	sess.mu.Lock()
	if sess.busy || sess.Wait == nil || len(sess.Wait.Results) != len(sess.Wait.Calls) {
		sess.mu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	sess.busy, sess.cancel = true, cancel
	sess.mu.Unlock()
	s.publishState(sess)
	src := ops.SrcUI
	if !sess.Origin.Local {
		src = ops.SrcLAN
	}
	go s.turn(ctx, ops.Caller{Source: src, Actor: sess.Origin.Actor, Local: sess.Origin.Local, RemoteAdmin: !sess.Origin.Local && sess.Origin.RemoteAdmin}, sess, nil)
}

// setOutcome 在界面的那一条上记下提案的结果（调用方持有 sess.mu），返回改了的那一条。
func setOutcome(sess *Session, pid, outcome, reason, by, errText string) *Item {
	for _, it := range sess.Items {
		for _, t := range it.Tools {
			if t.Proposal != nil && t.Proposal.ID == pid {
				t.Proposal.Outcome, t.Proposal.Reason, t.Proposal.By, t.Proposal.Error = outcome, reason, by, errText
				t.Status = map[string]string{string(ops.OutDone): "confirmed"}[outcome]
				if t.Status == "" {
					t.Status = outcome
				}
				return it
			}
		}
	}
	return nil
}

// outcomeText 提案的结局交还给 AI 时怎么说。
func outcomeText(outcome, reason string) string {
	switch outcome {
	case string(ops.OutFailed):
		return "用户确认了，但执行失败："
	case string(ops.OutRejected):
		if reason != "" {
			return "用户拒绝了这个操作，没有执行。用户说：" + reason
		}
		return "用户拒绝了这个操作，没有执行。"
	case string(ops.OutExpired):
		return "提案在有效期内没有被确认，已经过期，没有执行。需要的话可以重新提出。"
	case string(ops.OutInvalid):
		return "提案作废了，没有执行。请先核对最新情况。"
	case string(ops.OutCanceled):
		return "用户没有处理这张确认卡片，直接发了新消息，提案已取消，没有执行。"
	}
	return "没有执行。"
}

// ---------- 排错资料 ----------

// Context 「让 AI 分析」：打包这个会话关联的实例的排错资料（脱敏后），存起来等用户看过预览再发；返回将要发送的全文。
func (s *Service) Context(ctx context.Context, who ops.Caller, id string) (*Preview, error) {
	if err := s.allow(who); err != nil {
		return nil, err
	}
	sess, err := s.get(who, id)
	if err != nil {
		return nil, err
	}
	sess.mu.Lock()
	inst, caller := sess.Inst, sess.caller()
	sess.mu.Unlock()
	if inst == "" {
		return nil, ops.Errorf(400, "这个会话没有关联服务器")
	}
	out, err := s.reg.Do(ctx, caller, packOp, ops.ArgsOf(map[string]string{"inst": inst}))
	if err != nil {
		return nil, err
	}
	text := s.content(out)
	sess.mu.Lock()
	sess.attach = &attachment{text: text, created: s.now()}
	sess.mu.Unlock()
	s.publishState(sess)
	lead := "请帮我分析这台服务器的问题。"
	full := lead + "\n\n" + text
	return &Preview{Lead: lead, Text: full, Chars: utf8.RuneCountInString(full), Tokens: estimateTokens(full)}, nil
}

// Preview 发送预览：将要发给 AI 的全文、字数和大约的 token 数。
type Preview struct {
	Lead   string `json:"lead"` // 默认的提问（用户可以改）
	Text   string `json:"text"`
	Chars  int    `json:"chars"`
	Tokens int    `json:"tokens"`
}

// estimateTokens 粗估 token 数：中文大约一个字一个 token，西文大约四个字符一个。
func estimateTokens(s string) int {
	cjk, other := 0, 0
	for _, r := range s {
		if r > 0x2E80 {
			cjk++
		} else {
			other++
		}
	}
	return cjk + other/4
}

// decode 把操作的结果（Go 的值）按 JSON 转成具体的结构（打包排错资料、截断结果时用）。
func decode(v any, out any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, out)
}
