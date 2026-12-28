package music

import (
	"errors"
	"sync/atomic"
)

// 布局与 tap_darwin.h 一致。回调独占写指针，采集 goroutine 独占读指针。
// 指针按包递增，取模只用于寻址。满时生产者丢弃新包，不能覆盖正在转换的包。
type tapRing struct {
	write, read, lost, invalid uint32
	callbacks                  uint64
	slots                      [32]tapPacket
}

type tapPacket struct {
	hostTime       uint64
	sampleTime     float64
	frames, planes uint32
	data           [65536]byte
}

func (r *tapRing) next() *tapPacket {
	n := atomic.LoadUint32(&r.read)
	if n == atomic.LoadUint32(&r.write) {
		return nil
	}
	return &r.slots[n%uint32(len(r.slots))]
}

func (r *tapRing) release() {
	atomic.AddUint32(&r.read, 1)
}

func (r *tapRing) discard() {
	atomic.StoreUint32(&r.read, atomic.LoadUint32(&r.write))
}

// 每个平面存一个声道的连续采样。单缓冲输入可以直接交给 converter。
func (p *tapPacket) interleaved(f sampleFormat, scratch []byte) ([]byte, error) {
	n := int(p.frames) * f.blockAlign()
	if n <= 0 || n > len(p.data) || p.planes != 1 && int(p.planes) != f.Channels {
		return nil, errors.New("音频缓冲与输入格式不符")
	}
	if p.planes == 1 {
		return p.data[:n], nil
	}
	if cap(scratch) < n {
		scratch = make([]byte, n)
	}
	dst := scratch[:n]
	width := f.Bits / 8
	for ch := range f.Channels {
		src := ch * int(p.frames) * width
		for i := ch * width; i < n; i += f.blockAlign() {
			copy(dst[i:i+width], p.data[src:src+width])
			src += width
		}
	}
	return dst, nil
}

const tapSilenceWarning = "目标程序正在输出音频，但采样持续为零。可能没有允许录制系统音频。"

// 统计转换前的连续零采样，避免把低电平量化为零或左右声道相消误判为静音。
type silenceMeter struct {
	zeroFrames   int
	retrySeconds int // 持续静音时重建输入的间隔。重建后保留警告，收到非零采样即复位。
}

func (m *silenceMeter) observe(data []byte, f sampleFormat) string {
	width := f.Bits / 8
	for i, b := range data {
		// 浮点负零的符号位为 1。
		if b != 0 && !(f.Float && b == 0x80 && i%width == width-1) {
			*m = silenceMeter{}
			return ""
		}
	}
	limit := max(3, m.retrySeconds) * f.Rate
	m.zeroFrames = min(limit, m.zeroFrames+len(data)/f.blockAlign())
	if m.retrySeconds > 0 || m.zeroFrames >= limit {
		return tapSilenceWarning
	}
	return ""
}

// 按实际收到的连续静音时长退避。播放器暂停或设备没有送包时不重试。
func (m *silenceMeter) retry(rate int) bool {
	seconds := max(3, m.retrySeconds)
	if m.zeroFrames < seconds*rate {
		return false
	}
	*m = silenceMeter{retrySeconds: min(30, seconds*2)}
	return true
}
