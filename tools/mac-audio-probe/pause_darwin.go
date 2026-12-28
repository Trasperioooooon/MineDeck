//go:build darwin && cgo

package main

import (
	"errors"
	"time"

	"minedeck/internal/music"
)

// 等待子进程确认输出状态时仍消费帧，避免队列积压造成序号缺口。
func (b *child) changeOutput(c *music.Capture, command byte, observe func(music.Frame)) error {
	if _, err := b.control.Write([]byte{command}); err != nil {
		return err
	}
	timer := time.NewTimer(time.Second)
	defer timer.Stop()
	for {
		select {
		case stamp, ok := <-b.times:
			if !ok || stamp <= 0 {
				return errors.New("测试进程未确认输出状态")
			}
			return nil
		case f, ok := <-c.Frames():
			if !ok {
				return errors.New("切换输出期间采集提前结束")
			}
			if observe != nil {
				observe(f)
			}
		case <-timer.C:
			return errors.New("等待测试进程停止输出超时")
		}
	}
}

type pauseCheck struct {
	next                  uint64
	gaps, frames, nonzero int
}

func (p *pauseCheck) track(f music.Frame) {
	if f.Seq != p.next {
		p.gaps++
	}
	p.next = f.Seq + 1
}

// 已释放 tap 时可以完全没有帧。用定时器结束观察，不能靠累计静音帧计时。
func (p *pauseCheck) watch(c *music.Capture, d time.Duration, paused bool) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	for {
		select {
		case f, ok := <-c.Frames():
			if !ok {
				return errors.New("暂停期间采集提前结束")
			}
			p.track(f)
			if paused {
				p.frames++
				if music.PeakOf(f.Samples) > 0 {
					p.nonzero++
				}
			}
		case <-timer.C:
			return nil
		}
	}
}

func (p *pauseCheck) measure(c *music.Capture, b *child, obs *pauseObservations, values metrics) error {
	first, err := firstSignal(c.Frames(), 2*time.Second)
	if err != nil {
		return err
	}
	p.next = first.Seq + 1
	// 先排空设备和采集队列中的上一段测试音，关闭 AudioUnit 后再计满三秒。
	if err = b.changeOutput(c, 's', p.track); err != nil {
		return err
	}
	if err = p.watch(c, 200*time.Millisecond, false); err != nil {
		return err
	}
	if err = b.changeOutput(c, 'x', p.track); err != nil {
		return err
	}
	start := time.Now()
	before := c.Stats().IOCallbacks
	if err = p.watch(c, 1500*time.Millisecond, true); err != nil {
		return err
	}
	obs.observeProcess(b.pid())
	if err = p.watch(c, 3*time.Second-time.Since(start), true); err != nil {
		return err
	}
	calls := c.Stats().IOCallbacks - before
	obs.Callbacks = &calls
	values["暂停时长 ms"] = float64(time.Since(start)) / 1e6
	delay, err := toneDelay(c, b, 'r', p.track)
	if err != nil {
		return err
	}
	values["恢复首帧 ms"] = delay
	if delay > 1000 {
		return errors.New("恢复后一秒内未录到测试音")
	}
	return nil
}

func (r *report) checkPause(b *child) {
	const name = "暂停后恢复"
	values := metrics{}
	c, err := capture(b.pid())
	if err != nil {
		r.add(name, false, values, err)
		return
	}
	var p pauseCheck
	err = p.measure(c, b, &r.Observations, values)
	err = errors.Join(err, c.Stop())
	values["暂停期间帧数"] = float64(p.frames)
	values["暂停期间非零帧数"] = float64(p.nonzero)
	values["序号异常次数"] = float64(p.gaps)
	r.add(name, p.nonzero == 0 && p.gaps == 0, values, err)
}
