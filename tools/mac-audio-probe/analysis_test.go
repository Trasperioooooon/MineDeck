package main

import (
	"math"
	"testing"

	"minedeck/internal/music"
)

func TestIsolationBoundary(t *testing.T) {
	for _, target := range []int{toneA, toneB} {
		other := toneA + toneB - target
		for _, db := range []float64{0, 59, 59.9, 60.1, 61, 80} {
			samples := make([]int16, music.SampleRate*2)
			for i := range samples {
				p := 2 * math.Pi * float64(i) / music.SampleRate
				samples[i] = int16(math.Round(15000 * (math.Sin(float64(target)*p) + math.Pow(10, -db/20)*math.Cos(float64(other)*p))))
			}
			a, b := amplitude(samples, target), amplitude(samples, other)
			if isolated(a, b) != (db >= 60) || math.Abs(decibels(a)-decibels(b)-db) > 0.15 {
				t.Fatalf("目标 %d Hz，预期隔离度 %.2f dB，实测 %.3f dB", target, db, decibels(a)-decibels(b))
			}
		}
	}
	if !isolated(1, 0.001) || isolated(1, math.Nextafter(0.001, 1)) || isolated(0, 0) || isolated(1e-6, 0) {
		t.Fatal("60 dB 边界或静音判定错误")
	}
}

func TestPercentiles(t *testing.T) {
	var d []float64
	for i := 20; i > 0; i-- {
		d = append(d, float64(i))
	}
	if m, p := percentiles(d); m != 10.5 || p != 19 {
		t.Fatalf("中位数 %.2f，P95 %.2f", m, p)
	}
}
