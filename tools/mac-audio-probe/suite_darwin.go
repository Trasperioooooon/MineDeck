//go:build darwin && cgo

package main

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"time"

	"minedeck/internal/music"
)

func capture(pid uint32) (*music.Capture, error) {
	return music.Start(music.Options{Mode: music.ModeProcess, PID: pid})
}

func (r *report) run(exe string) error {
	if music.Detect().Mode != music.ModeProcess {
		return errors.New("验证需要 macOS 14.2 或更高版本。")
	}
	a, err := startChild(exe, "a")
	if err != nil {
		return err
	}
	defer a.close()
	if err := r.waitForAuthorization(func() (probeStream, error) { return capture(a.pid()) }); err != nil {
		return err
	}
	b, err := startChild(exe, "b")
	if err != nil {
		return err
	}
	defer b.close()
	before, inventoryErr := audioInventory()
	r.checkTone("只录甲", a.pid(), b.pid(), toneA, false)
	r.checkTone("只录乙", b.pid(), a.pid(), toneB, false)
	r.checkPause(b)
	b.close()
	parent, err := startChild(exe, "parent")
	if err != nil {
		r.add("选择父进程", false, metrics{}, err)
	} else {
		r.checkTone("选择父进程", parent.pid(), a.pid(), toneB, true)
		parent.close()
	}
	r.checkExit(a)
	a.close()
	quiet, err := startChild(exe, "quiet")
	if err != nil {
		r.add("无输出进程", false, metrics{}, err)
	} else {
		r.checkRejected("无输出进程", quiet.pid())
		quiet.close()
	}
	r.checkRejected("不存在的进程", math.MaxInt32)

	player, err := startChild(exe, "b")
	if err != nil {
		return err
	}
	defer player.close()
	r.checkCycles(player.pid())
	r.checkContinuity(player.pid())
	r.checkLatency(player)
	player.close()
	after, err := waitInventory(before)
	r.add("整轮验证后的设备和 tap", before.equal(after), inventoryMetrics(before, after), errors.Join(inventoryErr, err))
	return nil
}

// 两个测试音必须同时在播放。父进程用例还要求 ListSources 能映射回真正发声的子进程。
func confirmSources(pid, other uint32, childOnly bool) error {
	list, err := music.ListSources()
	if err != nil {
		return err
	}
	var selected, competing bool
	for _, src := range list {
		if !src.Playing {
			continue
		}
		if src.PID == pid && len(src.OutputPIDs) > 0 {
			selected = slices.Contains(src.OutputPIDs, pid) != childOnly
		}
		if src.PID == other && slices.Contains(src.OutputPIDs, other) {
			competing = true
		}
	}
	if !selected || !competing {
		return errors.New("无法同时确认两个测试进程的输出及归属")
	}
	return nil
}

func (r *report) checkTone(name string, pid, other uint32, hz int, childOnly bool) {
	const skip = 25
	const needed = 100
	values := metrics{"目标频率 Hz": float64(hz), "另一频率 Hz": float64(toneA + toneB - hz), "帧数": 0}
	// 首次播放回调可能早于系统公布活动进程列表。
	deadline := time.Now().Add(500 * time.Millisecond)
	sourceErr := confirmSources(pid, other, childOnly)
	for sourceErr != nil && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
		sourceErr = confirmSources(pid, other, childOnly)
	}
	c, err := capture(pid)
	if err != nil {
		r.add(name, false, values, errors.Join(sourceErr, err))
		return
	}
	var samples []int16
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	for i := 0; i < needed+skip && err == nil; i++ {
		select {
		case f, ok := <-c.Frames():
			if !ok {
				err = errors.New("采集提前结束")
				break
			}
			if i >= skip {
				samples = append(samples, f.Samples...)
			}
		case <-timer.C:
			err = errors.New("等待测试音超时")
		}
	}
	err = errors.Join(sourceErr, err, c.Stop(), confirmSources(pid, other, childOnly))
	want := amplitude(samples, hz)
	unwanted := amplitude(samples, toneA+toneB-hz)
	values["帧数"] = float64(len(samples) / music.FrameSamples)
	values["目标 dBFS"] = decibels(want)
	values["另一音源 dBFS"] = decibels(unwanted)
	values["隔离度 dB"] = decibels(want) - decibels(unwanted)
	r.heard = r.heard || music.PeakOf(samples) > 0
	r.add(name, len(samples) == needed*music.FrameSamples && isolated(want, unwanted), values, err)
}

func (r *report) checkExit(a *child) {
	const name = "录制中结束甲"
	values := metrics{"结束后收到的帧数": 0}
	c, err := capture(a.pid())
	if err != nil {
		r.add(name, false, values, err)
		return
	}
	_, warm := firstSignal(c.Frames(), 2*time.Second)
	r.heard = r.heard || warm == nil
	start := time.Now()
	if err := a.terminate(); err != nil {
		r.add(name, false, values, errors.Join(err, c.Stop()))
		return
	}
	baseline := c.Stats().Frames
	select {
	case <-c.Done():
	case <-time.After(time.Second):
		err = errors.New("进程结束后一秒内采集未停止")
	}
	elapsed := time.Since(start)
	reason := c.Stop()
	values["返回 ErrProcessExited"] = 1
	if !errors.Is(reason, music.ErrProcessExited) {
		values["返回 ErrProcessExited"] = 0
		err = errors.Join(err, fmt.Errorf("预期 ErrProcessExited，实际返回 %v", reason))
	}
	for range c.Frames() {
		values["结束后收到的帧数"]++
	}
	values["退出耗时 ms"] = float64(elapsed) / 1e6
	values["进程退出后新交付的帧数"] = float64(c.Stats().Frames - baseline)
	r.add(name, elapsed <= time.Second && values["结束后收到的帧数"] == 0 && values["进程退出后新交付的帧数"] == 0, values, errors.Join(warm, err))
}

func (r *report) checkRejected(name string, pid uint32) {
	c, err := capture(pid)
	values := metrics{"帧数": 0}
	if c != nil {
		time.Sleep(200 * time.Millisecond)
		stopErr := c.Stop()
		values["帧数"] = float64(c.Stats().Frames)
		r.add(name, false, values, errors.Join(errors.New("错误地启动了采集"), stopErr))
		return
	}
	r.add(name, err != nil, values, nil)
	if err != nil {
		r.Checks[len(r.Checks)-1].Detail = err.Error()
	}
}

func inventoryMetrics(a, b inventory) metrics {
	values := metrics{"开始设备数": float64(len(a.devices)), "结束设备数": float64(len(b.devices)),
		"开始 tap 数": float64(len(a.taps)), "结束 tap 数": float64(len(b.taps)),
		"默认输出变化": 0, "设备列表变化": 0, "tap 列表变化": 0}
	if a.output != b.output {
		values["默认输出变化"] = 1
	}
	if !slices.Equal(a.devices, b.devices) {
		values["设备列表变化"] = 1
	}
	if !slices.Equal(a.taps, b.taps) {
		values["tap 列表变化"] = 1
	}
	return values
}

// Core Audio 可能异步发布设备列表。等待系统完成注销，再比较有序对象编号。
func waitInventory(before inventory) (inventory, error) {
	deadline := time.Now().Add(2 * time.Second)
	for {
		time.Sleep(100 * time.Millisecond)
		after, err := audioInventory()
		if err == nil && after.equal(before) || time.Now().After(deadline) {
			return after, err
		}
	}
}

func (r *report) checkCycles(pid uint32) {
	before, startErr := audioInventory()
	success := 0
	var firstErr error
	for range 20 {
		c, err := capture(pid)
		if err == nil {
			// 覆盖多个 I/O 周期，同时保持在默认帧队列的一秒容量以内。
			time.Sleep(750 * time.Millisecond)
			err = errors.Join(c.Stop(), c.Stop())
		}
		if err == nil {
			success++
		} else if firstErr == nil {
			firstErr = err
		}
	}
	after, endErr := waitInventory(before)
	values := inventoryMetrics(before, after)
	values["成功启停次数"] = float64(success)
	r.add("连续启停 20 次", success == 20 && before.equal(after), values, errors.Join(startErr, firstErr, endErr))
}
