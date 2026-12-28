package main

import (
	"math"
	"slices"

	"minedeck/internal/music"
)

const (
	toneA = 700
	toneB = 1170
)

// 按一秒分段加 Hann 窗，再计算指定频率的正交投影。分段取功率平均，避免不同段的相位相消。
func amplitude(samples []int16, hz int) float64 {
	const n = music.SampleRate
	blocks := len(samples) / n
	if blocks == 0 {
		return 0
	}
	var power float64
	for block := range blocks {
		var x, y float64
		for i, v := range samples[block*n : (block+1)*n] {
			phase := 2 * math.Pi * float64(i) / n
			a := float64(v) * (1 - math.Cos(phase))
			s, c := math.Sincos(phase * float64(hz))
			x += a * c
			y += a * s
		}
		power += x*x + y*y
	}
	return 2 * math.Sqrt(power/float64(blocks)) / (n * 32768)
}

// 低于 −65 dBFS 的目标信号无法可靠验证隔离度，静音必须判失败。
func isolated(target, other float64) bool {
	return target >= math.Pow(10, -65.0/20) && other <= target/1000
}

func decibels(a float64) float64 {
	// 报告使用有限数值，便于 JSON 编码。
	return 20 * math.Log10(max(a, 1e-9))
}

func percentiles(delays []float64) (median, p95 float64) {
	n := len(delays)
	if n == 0 {
		return 0, 0
	}
	ordered := slices.Sorted(slices.Values(delays))
	return (ordered[(n-1)/2] + ordered[n/2]) / 2, ordered[(95*n+99)/100-1]
}
