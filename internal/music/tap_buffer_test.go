package music

import (
	"bytes"
	"math"
	"sync/atomic"
	"testing"
)

// 模拟实时回调发布一个已写完的槽，直接验证采集线程使用的内存布局和读写协议。
func publishPacket(r *tapRing, timestamp uint64, frames uint32, value byte) bool {
	n := atomic.LoadUint32(&r.write)
	if n-atomic.LoadUint32(&r.read) >= uint32(len(r.slots)) {
		atomic.AddUint32(&r.lost, 1)
		return false
	}
	p := &r.slots[n%uint32(len(r.slots))]
	p.hostTime, p.sampleTime, p.frames, p.planes = timestamp, -1, frames, 1
	p.data[0] = value
	atomic.StoreUint32(&r.write, n+1)
	return true
}

func TestTapRingOverflowAndWrap(t *testing.T) {
	r := &tapRing{write: math.MaxUint32 - 3, read: math.MaxUint32 - 3}
	if r.next() != nil {
		t.Fatal("空缓冲应返回 nil")
	}
	for i := range len(r.slots) {
		if !publishPacket(r, uint64(i), 1, byte(i)) {
			t.Fatal("提前溢出")
		}
	}
	if publishPacket(r, 55, 1, 99) || r.lost != 1 {
		t.Fatal("满时必须丢弃新包")
	}
	for i := range len(r.slots) {
		p := r.next()
		if p == nil || p.hostTime != uint64(i) || p.data[0] != byte(i) {
			t.Fatalf("第 %d 个包被覆盖或错序", i)
		}
		r.release()
		if !publishPacket(r, 66, 1, 88) {
			t.Fatal("已释放的槽未复用")
		}
	}
	r.discard()
	if r.next() != nil {
		t.Fatal("重建后仍能读取旧包")
	}
}

func TestTapPlanarToInterleaved(t *testing.T) {
	p := &tapPacket{frames: 2, planes: 2}
	copy(p.data[:], []byte{1, 2, 3, 4, 5, 6, 7, 8})
	got, err := p.interleaved(stereoPCM48, nil)
	if err != nil || !bytes.Equal(got, []byte{1, 2, 5, 6, 3, 4, 7, 8}) {
		t.Fatalf("交错结果 %v，%v", got, err)
	}
	p.planes = 1
	if direct, err := p.interleaved(stereoPCM48, got); err != nil || &direct[0] != &p.data[0] {
		t.Fatal("交错数据应直接读取")
	}
	p.planes = 3
	if _, err := p.interleaved(stereoPCM48, nil); err == nil {
		t.Fatal("平面数错误")
	}
	p.frames, p.planes = 65536, 1
	if _, err := p.interleaved(stereoPCM48, nil); err == nil {
		t.Fatal("长度越界")
	}
}

func TestTapZeroSamples(t *testing.T) {
	var meter silenceMeter
	f := sampleFormat{Bits: 32, Float: true, Channels: 1, Rate: 44100}
	for i := range 3 {
		data := make([]byte, 4*f.Rate)
		data[3] = 0x80
		if got := meter.observe(data, f); (got != "") != (i == 2) {
			t.Fatalf("第 %d 秒警告 %q", i+1, got)
		}
	}
	if got := meter.observe([]byte{1, 0, 0, 0}, f); got != "" || meter.zeroFrames != 0 {
		t.Fatal("非零输入应清除警告")
	}
	if got := meter.observe([]byte{0, 128, 0, 128}, stereoPCM48); got != "" || meter.zeroFrames != 0 {
		t.Fatal("有符号整数最小值不能当成负零")
	}
}
