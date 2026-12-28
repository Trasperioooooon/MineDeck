package musicshare

import (
	"context"
	"time"

	"minedeck/internal/music"
)

type pendingStart struct {
	inst   string
	cancel context.CancelFunc
}

type canceledStart struct{}

func (canceledStart) Error() string               { return "已取消，未开始广播" }
func (canceledStart) ErrorFields() map[string]any { return map[string]any{"canceled": true} }

var errStartCanceled = &Error{Code: 409, Err: canceledStart{}}

func checkCaptureMode(c music.Capability, mode string) error {
	if !c.CanProcess && !c.CanSystem {
		return errorf(400, "本机不支持音频采集")
	}
	if !c.CanSystem && mode != "process" {
		return errorf(400, "本机仅支持按程序采集音频")
	}
	if !c.CanProcess && mode == "process" {
		return errorf(400, "当前系统（%s）仅支持整机录音，单程序采集需要 Windows 11", c.OS())
	}
	return nil
}

func (s *Service) captureOptions(req StartReq, c music.Capability) (music.Options, error) {
	if err := checkCaptureMode(c, req.Mode); err != nil {
		return music.Options{}, err
	}
	switch req.Mode {
	case "process":
		if req.PID == 0 {
			return music.Options{}, errorf(400, "先在列表里选一个正在出声的程序")
		}
		return music.Options{Mode: music.ModeProcess, PID: req.PID, Queue: 50}, nil
	case "system":
		s.mu.Lock()
		confirmed, device := s.set.SystemConfirmed, s.set.Device
		s.mu.Unlock()
		if !confirmed {
			return music.Options{}, &Error{Code: 409, Err: ErrNeedConfirm}
		}
		if req.Device != "" {
			device = req.Device
		}
		return music.Options{Mode: music.ModeSystem, Device: device, Queue: 50}, nil
	default:
		return music.Options{}, errorf(400, "采集方式只能是 process（只录一个程序）或 system（整机录音）")
	}
}

func (s *Service) serverRunning(name string) bool {
	info, err := s.d.Instances.Info(name)
	return err == nil && info.Status == "running"
}

// 等待系统询问不占用服务锁。原生调用无法中断，使用无缓冲通道交接采集流，
// 取消后没有接收者时由启动协程负责释放，不连接桥接模组。
func (s *Service) waitCapture(ctx context.Context, name string, opts music.Options) (Capturer, error) {
	if ctx.Err() != nil {
		return nil, errStartCanceled
	}
	type result struct {
		cap Capturer
		err error
	}
	ready := make(chan result)
	go func() {
		c, err := s.d.StartCapture(opts)
		select {
		case ready <- result{c, err}:
		case <-ctx.Done():
			if c != nil {
				_ = c.Stop()
			}
		}
	}()
	t := time.NewTicker(s.d.tick)
	defer t.Stop()
	for {
		select {
		case r := <-ready:
			return r.cap, r.err
		case <-ctx.Done():
			return nil, errStartCanceled
		case <-t.C:
			if !s.serverRunning(name) {
				return nil, errStartCanceled
			}
		}
	}
}
