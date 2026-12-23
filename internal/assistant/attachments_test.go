package assistant

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"

	"minedeck/internal/ai"
	"minedeck/internal/ops"
)

func makePNG(t *testing.T, w, h int, opaque bool) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	a := uint8(255)
	if !opaque {
		a = 180
	}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, color.RGBA{R: uint8(x % 256), G: uint8(y % 256), B: 120, A: a})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func makeMinimalWebP(w, h int) []byte {
	// 合法的 RIFF WEBP VP8X 头（30 字节）
	b := make([]byte, 30)
	copy(b[0:4], "RIFF")
	binary.LittleEndian.PutUint32(b[4:8], uint32(len(b)-8))
	copy(b[8:12], "WEBP")
	copy(b[12:16], "VP8X")
	binary.LittleEndian.PutUint32(b[16:20], 10)
	ww := uint32(w - 1)
	hh := uint32(h - 1)
	b[24], b[25], b[26] = byte(ww), byte(ww>>8), byte(ww>>16)
	b[27], b[28], b[29] = byte(hh), byte(hh>>8), byte(hh>>16)
	return b
}

func makeGzip(t *testing.T, data []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	if _, err := zw.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestAttachmentsImageResizeThumbAndWebP(t *testing.T) {
	f := newFixture(t)
	id := f.open(local)
	f.ai.queue(textReply("看到了截图。"))

	// 大图 2400x1200：发给服务商前会缩到长边 <= 1568；会话视图里只留 <=96x96 缩略图
	bigPNG := makePNG(t, 2400, 1200, true)
	webp := makeMinimalWebP(800, 600)
	if err := f.as.SendWithFiles(local, id, "", false, []UploadFile{
		{Name: "crash.png", Data: bigPNG},
		{Name: "shot.webp", Data: webp},
	}); err != nil {
		t.Fatal(err)
	}

	v := f.wait(id, func(v *View) bool { return len(v.Items) >= 2 })
	if v.Title != "crash.png" {
		t.Errorf("无文字发附件时标题应取首个文件名：%q", v.Title)
	}
	u := v.Items[0]
	if len(u.Files) != 2 {
		t.Fatalf("应记录 2 个附件：%+v", u.Files)
	}
	if u.Files[0].Kind != "image" || !strings.HasPrefix(u.Files[0].Thumb, "data:image/") || len(u.Files[0].Thumb) > 20000 {
		t.Errorf("PNG 应生成小缩略图：len=%d prefix=%q", len(u.Files[0].Thumb), u.Files[0].Thumb[:min(30, len(u.Files[0].Thumb))])
	}
	if u.Files[1].Kind != "image" || u.Files[1].Note != "800 × 600" {
		t.Errorf("WebP 尺寸识别不对：%+v", u.Files[1])
	}
	body := string(f.ai.requests()[0])
	if !strings.Contains(body, `"type":"image_url"`) || !strings.Contains(body, "data:image/webp;base64,") {
		t.Errorf("发给服务商的请求应带多模态图片块：%.300s", body)
	}
	sent, err := f.as.Sent(local, id, u.ID, "")
	if err != nil || !strings.Contains(sent, "2 张图片附件") {
		t.Errorf("纯图消息 Sent 预览：%v %q", err, sent)
	}
}

func TestAttachmentsTextLogGzRedactAndLimits(t *testing.T) {
	f := newFixture(t)
	id := f.open(local)
	f.ai.queue(textReply("日志看完了。"))

	// .log.gz：包含隐私信息和超长内容，验证解压、留末尾 20000 字、脱敏与数据边界
	headMarker := "HEAD_MARKER_SHOULD_BE_DROPPED"
	tailMarker := "TAIL_MARKER_MUST_SURVIVE"
	// 填充用短词：一长串字母会被脱敏当成 Key 换成 ***，现在先脱敏再截，就截不到了
	longLog := headMarker + "\n" + strings.Repeat("A ", MaxFileRunes/2+500) + "\n" + `C:\Users\bob\mc C:\Users\` + winUser + `\mc ` + lanIP + " " + tailMarker
	gzData := makeGzip(t, []byte(longLog))

	// 普通配置文件 .properties：超过 20000 字留开头
	cfgHead := "CFG_HEAD_MUST_STAY=true\n"
	cfgTail := "\nCFG_TAIL_DROPPED=1"
	longCfg := cfgHead + strings.Repeat("k=v\n", MaxFileRunes/2) + cfgTail

	if err := f.as.SendWithFiles(local, id, "帮忙看日志", false, []UploadFile{
		{Name: "2026-11-30-1.log.gz", Data: gzData},
		{Name: "server.properties", Data: []byte(longCfg)},
	}); err != nil {
		t.Fatal(err)
	}
	v := f.wait(id, func(v *View) bool { return len(v.Items) >= 2 })
	u := v.Items[0]
	if !u.Masked || len(u.Files) != 2 || !u.Files[0].Masked {
		t.Fatalf("日志脱敏状态不对：%+v", u)
	}
	sent, err := f.as.Sent(local, id, u.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(sent, headMarker) || !strings.Contains(sent, tailMarker) {
		t.Errorf(".log.gz 应保留末尾 2 万字，不保留开头")
	}
	if !strings.Contains(sent, "CFG_HEAD_MUST_STAY") || strings.Contains(sent, "CFG_TAIL_DROPPED") {
		t.Errorf(".properties 应保留开头 2 万字")
	}
	if strings.Contains(sent, winUser) || strings.Contains(sent, lanIP) || !strings.Contains(sent, phUser) || !strings.Contains(sent, phIP) {
		t.Errorf("附件文本未正确脱敏")
	}
	if !strings.Contains(sent, fileDataBegin) || !strings.Contains(sent, dataEnd) {
		t.Errorf("附件文本缺少数据边界标记")
	}

	// 拒收测试：损坏的 .log.gz、解压超过 5 MB 的 .log.gz 炸弹、其它 .gz/.zip/.exe/.pdf、超过 6 个附件
	bomb := makeGzip(t, bytes.Repeat([]byte("x"), MaxTextBytes+2048))
	badCases := []struct {
		name string
		up   []UploadFile
		want string
	}{
		{"坏 gzip", []UploadFile{{Name: "bad.log.gz", Data: []byte("not-gzip")}}, "无法解压"},
		{"解压炸弹", []UploadFile{{Name: "bomb.log.gz", Data: bomb}}, "超过 5 MB"},
		{"其它 gz", []UploadFile{{Name: "world.tar.gz", Data: gzData}}, "不支持"},
		{"zip", []UploadFile{{Name: "pack.zip", Data: []byte("PK")}}, "不支持"},
		{"exe", []UploadFile{{Name: "a.exe", Data: []byte("MZ")}}, "不支持"},
		{"pdf", []UploadFile{{Name: "doc.pdf", Data: []byte("%PDF")}}, "PDF"},
		{"超过 6 个", make([]UploadFile, 7), "最多附带 6 个"},
	}
	for _, tc := range badCases {
		err := f.as.SendWithFiles(local, id, "测试", false, tc.up)
		if err == nil || ops.CodeOf(err) != 400 || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s：期望 400 包含 %q，实际 %v", tc.name, tc.want, err)
		}
	}
}

func TestAttachmentPreSendQuotaGuard(t *testing.T) {
	f := newFixture(t)
	id := f.open(local)
	// 今日额度设成 1000（未用完），附带一张图片（约 1600 token）应在发送前返回 429
	if err := f.svc.SetQuota(map[ai.Feature]int64{ai.FeatAssistant: 1000}); err != nil {
		t.Fatal(err)
	}
	err := f.as.SendWithFiles(local, id, "看图", false, []UploadFile{
		{Name: "shot.png", Data: makePNG(t, 64, 64, true)},
	})
	if err == nil || ops.CodeOf(err) != 429 || !strings.Contains(err.Error(), "超出今日剩余额度") {
		t.Fatalf("带附件超今日剩余额度应报 429：%v", err)
	}
}

func TestSessionRename(t *testing.T) {
	f := newFixture(t)
	mine := f.open(local)
	theirs := f.open(lan)

	v, ch, cancel, err := f.as.Subscribe(local, mine)
	if err != nil {
		t.Fatal(err)
	}
	defer cancel()
	if !v.Vision {
		t.Error("未命中价格本的模型 Vision 应默认 true")
	}

	renamed, err := f.as.Rename(local, mine, "  排查   模组冲突  ")
	if err != nil {
		t.Fatal(err)
	}
	if renamed.Title != "排查 模组冲突" {
		t.Fatalf("改名结果不对：%q", renamed.Title)
	}
	select {
	case ev := <-ch:
		if !strings.Contains(string(ev), `"title":"排查 模组冲突"`) {
			t.Errorf("SSE state 应推新标题：%s", ev)
		}
	default:
		t.Error("改名后应推 SSE state 事件")
	}

	if _, err := f.as.Rename(local, mine, "   "); ops.CodeOf(err) != 400 {
		t.Errorf("空白标题应报 400：%v", err)
	}
	if _, err := f.as.Rename(local, mine, strings.Repeat("字", 61)); ops.CodeOf(err) != 400 {
		t.Errorf("超过 60 字应报 400：%v", err)
	}
	if _, err := f.as.Rename(lan, mine, "越权"); ops.CodeOf(err) != 404 {
		t.Errorf("局域网不能改本机会话标题：%v", err)
	}
	if _, err := f.as.Rename(lan, theirs, "局域网会话名"); err != nil {
		t.Errorf("局域网应能改自己的会话标题：%v", err)
	}
}

// pngHeaderOnly 只有文件头（宽高写在 IHDR 里）、没有图像数据的 PNG：解码之前按宽高就该拒掉的，用它测得出没去解码。
func pngHeaderOnly(w, h int) []byte {
	var b bytes.Buffer
	b.WriteString("\x89PNG\r\n\x1a\n")
	ihdr := make([]byte, 13)
	binary.BigEndian.PutUint32(ihdr[0:], uint32(w))
	binary.BigEndian.PutUint32(ihdr[4:], uint32(h))
	ihdr[8], ihdr[9] = 8, 6 // 8 位 RGBA
	_ = binary.Write(&b, binary.BigEndian, uint32(len(ihdr)))
	b.WriteString("IHDR")
	b.Write(ihdr)
	_ = binary.Write(&b, binary.BigEndian, crc32.ChecksumIEEE(append([]byte("IHDR"), ihdr...)))
	return b.Bytes()
}

// 单边不超、总像素超了的图在解码之前就拒掉（压得极小的 PNG 解开能有 2 亿多像素）；手机高像素模式的照片照收。
func TestImagePixelCap(t *testing.T) {
	for _, c := range []struct {
		w, h int
		ok   bool
	}{
		{8000, 6000, true}, {8160, 6120, true}, {7071, 7071, true},
		{8000, 8000, false}, {16384, 16384, false}, {16385, 10, false}, {0, 10, false},
	} {
		if err := checkImageDims(c.w, c.h); (err == nil) != c.ok {
			t.Errorf("%d × %d：err=%v，应收=%v", c.w, c.h, err, c.ok)
		}
	}
	for _, up := range []UploadFile{
		{Name: "bomb.png", Data: pngHeaderOnly(16384, 16384)},
		{Name: "bomb.webp", Data: makeMinimalWebP(10000, 10000)},
	} {
		_, _, err := processImageAttachment(up.Name, imageExts[strings.ToLower(up.Name[strings.LastIndexByte(up.Name, '.'):])], up.Data, "")
		if err == nil || !strings.Contains(err.Error(), "像素太多") {
			t.Errorf("%s 应在解码前按总像素拒掉：%v", up.Name, err)
		}
	}
}

// 会话正在回复时带附件发消息：先报「正在回复」，不先去解码附件（坏图片要是先解码，报的会是 400）。
func TestSendWithFilesChecksBeforeDecoding(t *testing.T) {
	f := newFixture(t)
	id := f.open(local)
	f.as.mu.Lock()
	sess := f.as.sessions[id]
	f.as.mu.Unlock()
	sess.mu.Lock()
	sess.busy = true
	sess.mu.Unlock()
	err := f.as.SendWithFiles(local, id, "看图", false, []UploadFile{{Name: "broken.png", Data: []byte("not a png")}})
	if !errors.Is(err, ErrBusy) {
		t.Fatalf("正在回复时应先报正忙、不解码附件：%v", err)
	}
	sess.mu.Lock()
	sess.busy = false
	sess.mu.Unlock()
	if err := f.as.SendWithFiles(local, id, "看图", false, []UploadFile{{Name: "broken.png", Data: []byte("not a png")}}); ops.CodeOf(err) != 400 {
		t.Fatalf("不忙时坏图片应报 400：%v", err)
	}
}

// 发送前的额度预估把对话历史里的图也算上（作者 12-01 定：历史里的图之后每一轮都照发）；纯文字的消息也照样拦，
// 和界面、仿真后端同一个算法（estimateSend）。
func TestSendEstimateCountsHistoryImages(t *testing.T) {
	f := newFixture(t)
	id := f.open(local)
	f.ai.queue(textReply("看到了。"))
	if err := f.as.SendWithFiles(local, id, "看图", false, []UploadFile{{Name: "shot.png", Data: makePNG(t, 64, 64, true)}}); err != nil {
		t.Fatal(err)
	}
	v := f.wait(id, func(v *View) bool { return len(v.Items) >= 2 && !v.Busy })
	if v.Images != 1 {
		t.Fatalf("对话里有一张图，images 应为 1：%d", v.Images)
	}

	// 剩 1000：文字本身只要几个 token，加上历史里那张图（1600）就超了
	used := f.as.Status(local).Quota.Used
	if err := f.svc.SetQuota(map[ai.Feature]int64{ai.FeatAssistant: used + 1000}); err != nil {
		t.Fatal(err)
	}
	err := f.as.Send(local, id, "再问一句", false)
	if ops.CodeOf(err) != 429 || !strings.Contains(err.Error(), "含对话里每轮都会重发的 1 张图片") {
		t.Fatalf("历史里的图算进预估以后应拦下并写明：%v", err)
	}

	// 没有图的会话，同样的剩余照常能发
	id2 := f.open(local)
	f.ai.queue(textReply("好的。"))
	if err := f.as.Send(local, id2, "再问一句", false); err != nil {
		t.Fatalf("没有图的会话不该被拦：%v", err)
	}
	f.wait(id2, func(v *View) bool { return len(v.Items) >= 2 && !v.Busy })

	// 纯文字超了也拦（以前只在带附件、排错资料时拦，界面却连纯文字也拦，两边对不上）
	used = f.as.Status(local).Quota.Used
	if err := f.svc.SetQuota(map[ai.Feature]int64{ai.FeatAssistant: used + 3}); err != nil {
		t.Fatal(err)
	}
	err = f.as.Send(local, id2, strings.Repeat("服", 10), false)
	if ops.CodeOf(err) != 429 || !strings.Contains(err.Error(), "本次内容预计约 10 token，超出今日剩余额度（3 token）") {
		t.Fatalf("纯文字超出剩余额度也应拦下：%v", err)
	}
}

// 撤回的那条已经从历史里拿掉了，它带的图不算；不是用户发的不算；文本附件不算。
func TestHistoryImagesSkipsWithdrawn(t *testing.T) {
	sess := &Session{Items: []*Item{
		{Kind: "user", Files: []ItemFile{{Kind: "image"}, {Kind: "image"}, {Kind: "text"}}},
		{Kind: "assistant"},
		{Kind: "user", Withdrawn: true, Files: []ItemFile{{Kind: "image"}}},
		{Kind: "user", Files: []ItemFile{{Kind: "image"}}},
	}}
	if n := historyImages(sess); n != 3 {
		t.Fatalf("历史里照发的图应为 3 张：%d", n)
	}
}

// 换成不支持图片的模型以后，带过图的会话标成不能接着用（历史里的图每一轮都照发，服务商会报错）；没有图的会话不受影响。
func TestStaleWhenModelLosesVision(t *testing.T) {
	f := newFixture(t)
	f.ai.mu.Lock()
	f.ai.prices = priceFile(t, "text-only-model", false)
	f.ai.mu.Unlock()
	id := f.open(local)
	f.ai.queue(textReply("看到了。"))
	if err := f.as.SendWithFiles(local, id, "看图", false, []UploadFile{{Name: "shot.png", Data: makePNG(t, 64, 64, true)}}); err != nil {
		t.Fatal(err)
	}
	f.wait(id, func(v *View) bool { return len(v.Items) >= 2 && !v.Busy })
	plain := f.open(local)

	m := "text-only-model"
	if _, err := f.svc.SaveProfile(ai.ProfilePatch{ID: f.svc.View().Active, Model: &m}); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.RefreshPrices(context.Background()); err != nil {
		t.Fatal(err)
	}
	v, err := f.as.Get(local, id)
	if err != nil {
		t.Fatal(err)
	}
	if v.Vision || v.Stale != "这个会话里有图片，当前模型不支持图片，请开新会话" {
		t.Fatalf("换成不支持图片的模型后，带图的会话应不能接着用：vision=%v stale=%q", v.Vision, v.Stale)
	}
	if err := f.as.Send(local, id, "再问一句", false); ops.CodeOf(err) != 409 {
		t.Fatalf("不能接着用的会话发消息应报 409：%v", err)
	}
	// 额度也不够时，先说不能接着用（409），不让估额度的 429 盖住它（纯文字和带附件一样先查）
	used := f.as.Status(local).Quota.Used
	if err := f.svc.SetQuota(map[ai.Feature]int64{ai.FeatAssistant: used + 10}); err != nil {
		t.Fatal(err)
	}
	if err := f.as.Send(local, id, "再问一句", false); ops.CodeOf(err) != 409 {
		t.Fatalf("不能接着用、额度又不够时应先报 409：%v", err)
	}
	_ = f.svc.SetQuota(map[ai.Feature]int64{ai.FeatAssistant: 0})
	if v2, _ := f.as.Get(local, plain); v2.Stale != "" {
		t.Fatalf("没有图的会话换了 OpenAI 兼容的模型照常能用：%q", v2.Stale)
	}
	// 会话列表也带上 stale：改设置不会给已开着的会话推 state，界面重新打开抽屉时照列表补上
	list, err := f.as.List(local)
	if err != nil {
		t.Fatal(err)
	}
	for _, sum := range list {
		want := ""
		if sum.ID == id {
			want = v.Stale
		}
		if sum.Stale != want {
			t.Fatalf("会话列表里 %s 的 stale 应为 %q：%q", sum.ID, want, sum.Stale)
		}
	}
}

// clipRedacted 的几处边角：原文没超 2 万字、脱敏把占位符撑长了几个字也不截，写出来的「共 N 字」不比留下的少；
// 一整行很长的文件往外扩到整行时单边最多扩 maxLineExtend 字（不退化成整份脱敏，也不因为这一行开头像密码就把整行换成 ***）；
// 留开头时截断点切在密钥那一行中间，值照样认得出来。
func TestClipRedactedEdges(t *testing.T) {
	f := newFixture(t)
	red := f.as.redact

	// 原文 19995 字，五处用户名路径脱敏以后各长 2 字，共 20005 字：不截
	text := strings.Repeat(`C:\Users\bob\x `, 5) + strings.Repeat("y ", (MaxFileRunes-5-75)/2)
	if n := len([]rune(text)); n != MaxFileRunes-5 {
		t.Fatalf("测试数据长度不对：%d", n)
	}
	out, total, kept, cut, masked := clipRedacted(red, text, true, 0)
	if cut || !masked || kept != total || total != MaxFileRunes+5 || !strings.HasPrefix(out, `C:\Users\`+phUser) {
		t.Fatalf("原文没超 2 万字时不该截：cut=%v masked=%v kept=%d total=%d", cut, masked, kept, total)
	}

	// 一整行 6 万字、开头像一行密码：只往回扩 maxLineExtend 字，留下的是末尾那 2 万字原样，不是整行换成的 ***
	line := "password=SECRETVALUE " + strings.Repeat("x ", 30000)
	out, total, kept, cut, _ = clipRedacted(red, line, true, 0)
	if !cut || kept != MaxFileRunes || total != len([]rune(line)) || strings.Contains(out, "***") || !strings.HasSuffix(out, "x ") {
		t.Fatalf("单行大文件应按上限扩、原样留末尾：cut=%v kept=%d total=%d 开头=%q", cut, kept, total, out[:min(40, len(out))])
	}

	// 留开头：第 2 万字落在「api_key = 」后面的值里，值整个认得出来
	const value = "Zq8vS3cretValueABC"
	need := MaxFileRunes - len("api_key = ") - 5
	head := strings.Repeat("o\n", need/2) + strings.Repeat("\n", need%2) + "api_key = " + value + "\n" + strings.Repeat("o\n", 100)
	out, _, _, cut, _ = clipRedacted(red, head, false, 0)
	if !cut || strings.Contains(out, "Zq8v") {
		t.Fatalf("留开头时切在密钥那一行中间，值也应被换掉：cut=%v 结尾=%q", cut, out[max(0, len(out)-40):])
	}
}

// 先脱敏再截：留末尾时截断点正好切在「rcon.password=…」这一行的等号后面，剩下的半截值没了键名，以前就原样发了出去。
func TestAttachmentRedactsBeforeClipping(t *testing.T) {
	f := newFixture(t)
	id := f.open(local)
	f.ai.queue(textReply("看完了。"))
	const value = "Zq8vS3cretValue"
	if err := f.as.SendWithFiles(local, id, "看日志", false, []UploadFile{{Name: "latest.log", Data: []byte(cutAfterKey(value))}}); err != nil {
		t.Fatal(err)
	}
	v := f.wait(id, func(v *View) bool { return len(v.Items) >= 2 })
	sent, err := f.as.Sent(local, id, v.Items[0].ID, "")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(sent, value) || !strings.Contains(sent, "已取末尾") {
		t.Fatalf("截断点切在密码那一行中间时，半截值不应原样发出去：%s", sent[:min(300, len(sent))])
	}
}

// cutAfterKey 一段日志：末尾 2 万字正好从「rcon.password=」后面的值开始（截断点切在这一行的等号后面）。
func cutAfterKey(value string) string {
	need := MaxFileRunes - len([]rune(value)) - 1
	filler := strings.Repeat("ok\n", need/3) + strings.Repeat("k", need%3)
	return "first line\nrcon.password=" + value + "\n" + filler
}
