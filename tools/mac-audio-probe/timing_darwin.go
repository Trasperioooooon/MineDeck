//go:build darwin && cgo

package main

import (
	"errors"
	"time"

	"minedeck/internal/music"
)

func (r *report) checkContinuity(pid uint32) {
	const name = "10 秒帧连续性"
	values := metrics{"帧数": 0, "丢帧数": 0, "序号异常次数": 0, "非零帧数": 0}
	c, err := capture(pid)
	if err != nil {
		r.add(name, false, values, err)
		return
	}
	timer := time.NewTimer(12 * time.Second)
	defer timer.Stop()
	var next, missing uint64
	var start time.Time
	var baseline music.Stats
	const frames = 10 * time.Second / music.FrameDuration
	count, nonzero := 0, 0
	for count < int(frames) && err == nil {
		select {
		case f, ok := <-c.Frames():
			if !ok {
				err = errors.New("采集提前结束")
				break
			}
			if start.IsZero() {
				start = time.Now()
				next = f.Seq + 1
				baseline = c.Stats()
				continue
			}
			if f.Seq != next {
				values["序号异常次数"]++
			}
			if f.Seq > next {
				missing += f.Seq - next
			}
			next = f.Seq + 1
			count++
			if music.PeakOf(f.Samples) > 0 {
				nonzero++
				r.heard = true
			}
		case <-timer.C:
			err = errors.New("未收到完整的 10 秒测试音")
		}
	}
	var elapsed time.Duration
	if !start.IsZero() {
		elapsed = time.Since(start)
	}
	stats := c.Stats()
	if c.Info().Warning == music.ZeroSamplesWarning {
		err = errors.Join(err, errors.New(music.ZeroSamplesWarning))
	}
	err = errors.Join(err, c.Stop())
	values["帧数"] = float64(count)
	values["非零帧数"] = float64(nonzero)
	values["耗时 ms"] = float64(elapsed) / 1e6
	values["队列丢帧数"] = float64(stats.Dropped - baseline.Dropped)
	values["输入断续次数"] = float64(stats.Discontinuities - baseline.Discontinuities)
	// 序号缺口和队列满时的计数可能指向同一帧。
	values["丢帧数"] = max(float64(missing), values["队列丢帧数"], float64(frames)-values["帧数"])
	r.add(name, values["非零帧数"] == float64(frames) && values["丢帧数"] == 0 && values["序号异常次数"] == 0 &&
		values["输入断续次数"] == 0 && elapsed >= 9750*time.Millisecond && elapsed <= 10250*time.Millisecond, values, err)
}

// 每次脉冲前先收到一段连续静音，排除上一次发声的尾部和排队帧。
func waitSilence(c *music.Capture) error {
	timer := time.NewTimer(1500 * time.Millisecond)
	defer timer.Stop()
	for zeros := 0; zeros < 10; {
		select {
		case f, ok := <-c.Frames():
			if !ok {
				return errors.New("脉冲间采集提前结束")
			}
			if music.PeakOf(f.Samples) == 0 {
				zeros++
			} else {
				zeros = 0
			}
		case <-timer.C:
			return errors.New("未收到连续静音帧")
		}
	}
	return nil
}

// 首个非零帧可能先于子进程的时间戳到达，分别记录两者。
func toneDelay(c *music.Capture, b *child, command byte, observe func(music.Frame)) (float64, error) {
	if _, err := b.control.Write([]byte{command}); err != nil {
		return 0, err
	}
	// 重开 AudioUnit 需要时间。恢复后的一秒以发声回调的时间戳为起点。
	timeout := time.Second
	if command == 'r' {
		timeout = 3 * time.Second
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	var onset, arrival int64
	for onset == 0 || arrival == 0 {
		select {
		case stamp, ok := <-b.times:
			if !ok || stamp <= 0 {
				return 0, errors.New("未收到发声时间")
			}
			onset = stamp
			if command == 'r' && arrival == 0 {
				timer.Reset(time.Second - time.Duration(monotonicNow()-onset))
			}
		case f, ok := <-c.Frames():
			now := monotonicNow()
			if !ok {
				return 0, errors.New("采集提前结束")
			}
			if observe != nil {
				observe(f)
			}
			if arrival == 0 && music.PeakOf(f.Samples) > 0 {
				arrival = now
			}
		case <-timer.C:
			if command == 'r' && onset == 0 {
				return 0, errors.New("恢复测试音时未收到发声时间戳")
			}
			return 0, errors.New("一秒内未收到首个非零帧或发声时间戳")
		}
	}
	if arrival < onset {
		return 0, errors.New("采集时间早于发声时间")
	}
	return float64(arrival-onset) / 1e6, nil
}

func (r *report) checkLatency(b *child) {
	const name = "首帧延迟"
	values := metrics{"有效次数": 0}
	c, err := capture(b.pid())
	if err != nil {
		r.add(name, false, values, err)
		return
	}
	err = b.changeOutput(c, 's', nil)
	var delays []float64
	for len(delays) < 20 && err == nil {
		if err = waitSilence(c); err != nil {
			break
		}
		var delay float64
		if delay, err = toneDelay(c, b, 'p', nil); err == nil {
			delays = append(delays, delay)
			r.heard = true
		}
	}
	err = errors.Join(err, c.Stop())
	values["有效次数"] = float64(len(delays))
	if len(delays) > 0 {
		values["中位数 ms"], values["P95 ms"] = percentiles(delays)
	}
	r.add(name, len(delays) == 20, values, err)
}
