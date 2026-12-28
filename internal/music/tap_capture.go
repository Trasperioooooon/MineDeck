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

// 旧输入没有释放干净时不能再开新的，采集必须结束。
type tapCloseError struct{ error }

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
	heard          bool      // 录到过声音，说明已经授权。此后的静音来自播放器，不重建输入，也不再提示授权
	reopenAt       time.Time // 静音时重新打开输入失败，到这个时间再试
	lastTime       float64
	lost           uint32
	changeDeadline time.Time // 新设备交付首帧前再次失效时，沿用同一重试期限
}

func (s *tapSession) run(stop <-chan struct{}) {
	err := s.loop(stop)
	if err != nil || s.invalid() {
		s.discardFrames()
	}
	s.resetSilence()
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
		if s.reopenAt.IsZero() {
			return s.reopen(true)
		}
		// 等待重试时暂停了播放：收起提示。用户可能正去系统设置里允许，恢复播放后马上再试。
		members, err := s.snapshot(s.target)
		if err != nil {
			return err
		}
		if len(members) == 0 {
			s.reopenAt = time.Time{}
			s.resetSilence()
			return nil
		}
		if time.Now().Before(s.reopenAt) {
			return nil
		}
		return s.reopen(false)
	}
	if s.invalid() {
		return s.reopen(true)
	}
	if scan {
		members, err := s.snapshot(s.target)
		if err != nil {
			return err
		}
		if !slices.Equal(members, s.members) {
			return s.reopen(true)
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
		return s.reopen(true)
	}
	// 授权后旧 tap 可能仍只交付零采样。只在本次扫描确认目标仍有输出后重建。
	if scan && !s.heard && s.input != nil && s.meter.retry(s.input.format.Rate) {
		return s.reopen(false)
	}
	return nil
}

// 广播中重新打开输入。换了设备、发声进程或恢复播放时 fresh 为 true，静音从头计时。
// 还没有录到声音时，打开失败可能是因为没有授权：保留广播和提示，到下一个间隔再试，用户允许后才能接上。
// 目标退出、身份无法核验或旧输入没有关闭成功时仍结束采集。
func (s *tapSession) reopen(fresh bool) error {
	s.reopenAt = time.Time{}
	if fresh {
		s.resetSilence()
	}
	err := s.replaceInput()
	var closeErr tapCloseError
	if err == nil || s.heard || err == errNoOutput || err == errTapStopped ||
		errors.Is(err, ErrProcessExited) || errors.As(err, &closeErr) {
		return err
	}
	if verifyErr := s.verifyTarget(); verifyErr != nil {
		return errors.Join(verifyErr, err)
	}
	wait := max(6, s.meter.retrySeconds)
	s.meter.retrySeconds = min(30, wait*2)
	s.reopenAt = time.Now().Add(time.Duration(wait) * time.Second)
	s.warn(tapSilenceWarning)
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
	s.c.mu.Lock()
	s.c.stats = s.c.stats.withCallbacks(s.c.tapRing)
	s.c.tapRing = nil
	s.c.mu.Unlock()
	if err := in.close(); err != nil {
		return tapCloseError{err}
	}
	return nil
}

func (s *tapSession) resetSilence() {
	s.meter = silenceMeter{}
	s.warn("")
}

func (s *tapSession) warn(text string) {
	s.c.mu.Lock()
	s.c.info.Warning, s.c.info.WarningCode = text, ""
	if text != "" {
		s.c.info.WarningCode = WarningZeroSamples
	}
	s.c.mu.Unlock()
}

// 首次启动使用。打开失败直接返回，由广播服务告诉用户。
func (s *tapSession) rebuild() error {
	s.resetSilence()
	return s.replaceInput()
}

// 必须先停止交付并丢弃旧队列，再核验目标。新设备有独立的环形缓冲、重采样器和分帧缓存。
func (s *tapSession) replaceInput() error {
	var deadline time.Time // 从第一次发现变化时起算
	var last error
	if s.invalid() {
		deadline = time.Now().Add(tapRetryLimit)
		if !s.changeDeadline.IsZero() {
			deadline, last = s.changeDeadline, errDeviceChanged
		}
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
		began := time.Now()
		err := s.openVerified()
		if !deadline.IsZero() { // 打开输入时可能在等用户答复系统询问，这段时间不计入期限
			deadline = deadline.Add(time.Since(began))
		}
		if change, retry := err.(*tapChange); retry {
			if deadline.IsZero() {
				deadline = time.Now().Add(tapRetryLimit)
			}
			last = change.error
			continue
		}
		if err != nil {
			if err == errNoOutput {
				s.resetSilence()
			}
			return err
		}
		s.changeDeadline = deadline
		return nil
	}
}

// 运行中重建 tap 也可能等系统授权。停止后不再接收结果，由打开输入的协程释放迟到的资源。
func (s *tapSession) openInput(members []tapMember) (*tapInput, error) {
	if s.stop == nil {
		return s.open(members) // 首次启动由广播服务处理等待和取消。
	}
	type result struct {
		input *tapInput
		err   error
	}
	ready := make(chan result)
	go func() {
		in, err := s.open(members)
		select {
		case ready <- result{in, err}:
		case <-s.stop:
			if in != nil {
				_ = in.close()
			}
		}
	}()
	select {
	case r := <-ready:
		return r.input, r.err
	case <-s.stop:
		return nil, errTapStopped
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
	in, err := s.openInput(members)
	if err == errTapStopped {
		return err
	}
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
	// 重建输入时保留程序名，静音重试期间也保留警告。
	s.c.info.Mode, s.c.info.Format = ModeProcess, FormatNative
	s.c.info.Input, s.c.info.Convert = in.format.String(), conv.describe()
	s.c.info.BufferFrames = in.bufferFrames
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
			return s.reopen(true)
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
	s.heard = s.heard || len(data) > 0 && s.meter.zeroFrames == 0
	if s.heard {
		warning = ""
	}
	s.warn(warning)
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
