package main

import (
	"errors"
	"time"

	"minedeck/internal/music"
)

const authorizationLimit = 90 * time.Second

var errAuthorizationTimeout = errors.New("等待 90 秒仍未录到测试音。")

type probeStream interface {
	Frames() <-chan music.Frame
	Stop() error
}

func firstSignal(frames <-chan music.Frame, timeout time.Duration) (music.Frame, error) {
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	for {
		select {
		case f, ok := <-frames:
			if !ok {
				return music.Frame{}, errors.New("发声前采集已结束")
			}
			if music.PeakOf(f.Samples) > 0 {
				return f, nil
			}
		case <-timer.C:
			return music.Frame{}, errors.New("等待非零采样超时")
		}
	}
}

// 首次授权可能阻塞原生启动。总超时覆盖启动、收帧和停止，迟到的采集由启动方负责关闭。
func (r *report) waitForAuthorization(open func() (probeStream, error)) error {
	start := time.Now()
	deadline := start.Add(authorizationLimit)
	defer func() { r.AuthorizationWait = time.Since(start).Seconds() }()
	for time.Now().Before(deadline) {
		result := make(chan error, 1)
		go func() {
			c, err := open()
			if err == nil {
				if remaining := time.Until(deadline); remaining > 0 {
					_, err = firstSignal(c.Frames(), min(3*time.Second, remaining))
				}
				err = errors.Join(err, c.Stop())
			}
			result <- err
		}()
		select {
		case err := <-result:
			if err == nil && time.Now().Before(deadline) {
				r.AuthorizationDetail = ""
				return nil
			}
			if err != nil {
				r.AuthorizationDetail = err.Error()
			}
		case <-time.After(time.Until(deadline)):
			return errAuthorizationTimeout
		}
		// 旧流可能在用户允许后仍只返回静音。等它完全释放后再开始下一次尝试。
		time.Sleep(min(250*time.Millisecond, time.Until(deadline)))
	}
	return errAuthorizationTimeout
}
