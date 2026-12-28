package music

import (
	"errors"
	"math"
	"slices"
	"sync/atomic"
	"time"
)

var (
	errNoOutput       = errors.New("所选程序及其子进程没有活动的音频输出")
	errDeviceChanged  = errors.New("启动采集期间设备或格式已变化")
	errMembersChanged = errors.New("启动采集期间发声进程已变化")
	errTapStopped     = errors.New("采集已停止")
)

const (
	tapScanInterval = 100 * time.Millisecond
	tapRetryLimit   = 3 * time.Second
)

// 只有确认设备、格式或发声进程发生变化，且本次资源已释放，才能重试。
type tapChange struct{ error }

// tapInput 持有一次设备协商的结果，close 在 I/O 完全停止后才释放 ring。
type tapInput struct {
	ring         *tapRing
	format       sampleFormat
	bufferFrames uint32
	close        func() error
}

// 只有采集 goroutine 修改会话。实时回调只写 ring，不进入 Go。
type tapSession struct {
	c        *Capture
	gain     float64
	target   tapProcess
	lookup   func(uint32) (tapProcess, error)
	snapshot func(tapProcess) ([]tapMember, error)
	open     func([]tapMember) (*tapInput, error)
	stop     <-chan struct{}

	members        []tapMember
	input          *tapInput
	conv           *converter
	seq            uint64
	scratch        []byte
	meter          silenceMeter
	lastTime       float64
	lost           uint32
	changeDeadline time.Time // 新设备交付首帧前再次失效时，沿用同一重试期限
}

func (s *tapSession) run(stop <-chan struct{}) {
	err := s.loop(stop)
	if err != nil || s.invalid() {
		s.discardFrames()
	}
	if closeErr := s.close(); closeErr != nil {
		err = errors.Join(err, closeErr)
	}
	// 进程退出时，系统可能先移除它的音频对象，再发送退出通知。
	if err != nil && !errors.Is(err, ErrProcessExited) {
		if errors.Is(s.verifyTarget(), ErrProcessExited) {
			err = errors.Join(ErrProcessExited, err)
		}
	}
	s.c.setErr(err)
	close(s.c.frames)
	close(s.c.done)
}

func (s *tapSession) loop(stop <-chan struct{}) error {
	s.stop = stop
	tick := time.NewTicker(5 * time.Millisecond)
	defer tick.Stop()
	nextScan := time.Now().Add(tapScanInterval)
	for {
		select {
		case <-stop:
			return nil
		case now := <-tick.C:
			scan := !now.Before(nextScan)
			if scan {
				nextScan = now.Add(tapScanInterval)
			}
			// 首次 Start 仍要求有活动输出。已开始的采集保留帧通道，等待播放器恢复。
			switch err := s.step(scan); err {
			case nil, errNoOutput:
			case errTapStopped:
				return nil
			default:
				return err
			}
		}
	}
}

func (s *tapSession) step(scan bool) error {
	if s.input == nil {
		if !scan {
			return nil
		}
		if err := s.verifyTarget(); err != nil {
			return err
		}
		return s.rebuild()
	}
	if s.invalid() {
		return s.rebuild()
	}
	if scan {
		members, err := s.snapshot(s.target)
		if err != nil {
			return err
		}
		if !slices.Equal(members, s.members) {
			return s.rebuild()
		}
		// 在整个重试期内没有再次失效的静音设备，后续切换应单独计时。
		if !s.changeDeadline.IsZero() && time.Now().After(s.changeDeadline) {
			s.changeDeadline = time.Time{}
		}
	}
	if err := s.drain(); err != nil {
		return err
	}
	if s.invalid() {
		return s.rebuild()
	}
	return nil
}

func (s *tapSession) invalid() bool {
	return s.input != nil && atomic.LoadUint32(&s.input.ring.invalid) != 0
}

func (s *tapSession) discardFrames() {
	for {
		select {
		case <-s.c.frames:
		default:
			return
		}
	}
}

func (s *tapSession) close() error {
	if s.input == nil {
		return nil
	}
	in := s.input
	s.input, s.members, s.conv = nil, nil, nil
	s.meter = silenceMeter{}
	s.c.mu.Lock()
	s.c.info.Warning = ""
	s.c.stats = s.c.stats.withCallbacks(s.c.tapRing)
	s.c.tapRing = nil
	s.c.mu.Unlock()
	return in.close()
}

// 必须先停止交付并丢弃旧队列，再核验目标。新设备有独立的环形缓冲、重采样器和分帧缓存。
func (s *tapSession) rebuild() error {
	deadline := time.Now().Add(tapRetryLimit)
	changed := s.invalid()
	var last error
	if changed && !s.changeDeadline.IsZero() {
		deadline, last = s.changeDeadline, errDeviceChanged
	}
	s.changeDeadline = time.Time{}
	s.discardFrames()
	if err := s.close(); err != nil {
		return err
	}
	for {
		if last != nil {
			select {
			case <-s.stop:
				return errTapStopped
			case <-time.After(min(tapScanInterval, time.Until(deadline))):
			}
			if err := s.verifyTarget(); err != nil {
				return err
			}
			if !time.Now().Before(deadline) {
				return last
			}
		}
		err := s.openVerified()
		if change, retry := err.(*tapChange); retry {
			last = change.error
			continue
		}
		if err != nil {
			return err
		}
		if changed || last != nil {
			// 同步的原生协商可能在期限之后才返回。迟到的流也必须关闭。
			if time.Now().After(deadline) {
				if last == nil {
					last = errDeviceChanged
				}
				return errors.Join(last, s.close())
			}
			s.changeDeadline = deadline
		}
		return nil
	}
}

// 每次都重新查询音频对象。授权或设备协商结束后再核对一次，期间积压的数据不交付。
func (s *tapSession) openVerified() error {
	members, err := s.snapshot(s.target)
	if err != nil {
		return err
	}
	if len(members) == 0 {
		return errNoOutput
	}
	in, err := s.open(members)
	if err != nil {
		// 创建 tap 或等待授权期间目标可能已退出。
		if verifyErr := s.verifyTarget(); verifyErr != nil {
			return errors.Join(verifyErr, err)
		}
		return err
	}
	s.input = in
	conv, err := newConverter(in.format, s.gain)
	if err != nil {
		return errors.Join(err, s.close())
	}
	verified, err := s.snapshot(s.target)
	if err == nil {
		switch {
		case len(verified) == 0:
			err = errNoOutput
		case !slices.EqualFunc(members, verified, func(a, b tapMember) bool { return a.process == b.process }):
			// 播放器可能恰好新增或结束了辅助进程。重试时重新核验归属，不会带入别的程序。
			err = &tapChange{errMembersChanged}
		case !slices.Equal(members, verified) || s.invalid():
			err = &tapChange{errDeviceChanged}
		}
	}
	if err != nil {
		if closeErr := s.close(); closeErr != nil {
			return errors.Join(err, closeErr)
		}
		return err
	}
	in.ring.discard()
	s.members, s.conv = members, conv
	s.conv.seq = s.seq
	s.lastTime, s.lost = -1, atomic.LoadUint32(&in.ring.lost)
	s.c.mu.Lock()
	s.c.tapRing = in.ring
	s.c.info = StreamInfo{Mode: ModeProcess, Format: FormatNative, Input: in.format.String(),
		Convert: conv.describe(), BufferFrames: in.bufferFrames}
	s.c.mu.Unlock()
	return nil
}

func (s *tapSession) verifyTarget() error {
	p, err := s.lookup(s.target.pid)
	if err != nil {
		return err
	}
	if !s.target.matches(p) {
		return ErrProcessExited
	}
	return nil
}

// 每批交付前检查 PID 和启动时间，即使设备没有送包也要检测目标退出。
func (s *tapSession) drain() error {
	if err := s.verifyTarget(); err != nil {
		return err
	}
	r := s.input.ring
	if r.next() == nil {
		return nil
	}
	// 辅助进程的直接父进程可以不变，但更上层的进程已退出。沿父链核对到所选程序。
	tree := processTree{s.target.pid: s.target}
	for _, m := range s.members {
		if m.process.pid == s.target.pid {
			continue
		}
		tree.load(m.process.pid, s.target.pid, s.lookup)
		if tree[m.process.pid] != m.process || !slices.ContainsFunc(tree.lineage(m.process.pid), s.target.matches) {
			return s.rebuild()
		}
	}
	var delta Stats
	lost := atomic.LoadUint32(&r.lost)
	delta.Discontinuities = uint64(lost - s.lost)
	s.lost = lost
	// 限制每轮读取量，避免消费持续落后时延误停止和身份核验。
	for range len(r.slots) {
		packet := r.next()
		if packet == nil || s.invalid() {
			break
		}
		if err := s.consume(packet, &delta); err != nil {
			return err
		}
		r.release()
	}
	s.c.addStats(delta)
	return nil
}

func (s *tapSession) consume(packet *tapPacket, delta *Stats) error {
	data, err := packet.interleaved(s.input.format, s.scratch)
	if err != nil {
		return err
	}
	if packet.planes > 1 {
		s.scratch = data
	}
	if packet.sampleTime >= 0 && s.lastTime >= 0 && math.Abs(packet.sampleTime-s.lastTime) > 0.5 {
		delta.Discontinuities++
		s.meter = silenceMeter{}
	}
	s.lastTime = packet.sampleTime
	if s.lastTime >= 0 {
		s.lastTime += float64(packet.frames)
	}
	delta.Packets++
	delta.InFrames += uint64(packet.frames)
	warning := s.meter.observe(data, s.input.format)
	s.c.mu.Lock()
	s.c.info.Warning = warning
	s.c.mu.Unlock()
	s.conv.push(data, int(packet.frames), false, func(f Frame) {
		if s.invalid() {
			return
		}
		s.changeDeadline = time.Time{}
		s.seq = f.Seq + 1
		select {
		case s.c.frames <- f:
			delta.Frames++
		default:
			delta.Dropped++
		}
	})
	return nil
}
