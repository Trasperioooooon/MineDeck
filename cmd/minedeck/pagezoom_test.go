package main

import "testing"

func TestLogicalPageZoom(t *testing.T) {
	for _, c := range []struct{ w, h, want float64 }{
		{1280, 800, 1}, {1500, 900, 1}, {1024, 640, 0.799}, {1280, 400, 0.499}, {640, 800, 0.499}, {100, 100, 0.25}, {0, 800, 0}, {1280, -1, 0},
	} {
		if z, ok := logicalPageZoom(c.w, c.h); z != c.want || ok != (c.want > 0) {
			t.Errorf("%gx%g: (%g, %t), want %g", c.w, c.h, z, ok, c.want)
		}
	}
}
