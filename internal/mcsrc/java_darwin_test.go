package mcsrc

import "testing"

func TestMacMinecraft117Java(t *testing.T) {
	for input, want := range map[string]int{"1.17": 17, "1.17.1": 17, "1.16.5": 8, "1.18": 17, "1.21": 21} {
		if got := fallbackJavaForVersion(input); got != want {
			t.Errorf("%s: %d", input, got)
		}
	}
}
