package main

import (
	"testing"
	"time"
)

// 三段日子首尾都含，按当地日期算：12 月 24 日到 1 月 3 日两个半球都下（跨年），1 月 4 日到 2 月 3 日只有北半球，
// 6 月 24 日到 8 月 3 日只有南半球。每一段的两头各差一天、各差一小时都要对。
func TestSeasonAt(t *testing.T) {
	day := func(y int, m time.Month, d, hh int) time.Time { return time.Date(y, m, d, hh, 0, 0, 0, time.Local) }
	for _, c := range []struct {
		at   time.Time
		want string
	}{
		{day(2026, time.December, 23, 23), ""},
		{day(2026, time.December, 24, 0), "snow"},
		{day(2026, time.December, 25, 12), "snow"},
		{day(2026, time.December, 31, 23), "snow"},
		{day(2027, time.January, 1, 0), "snow"},
		{day(2027, time.January, 3, 23), "snow"},
		{day(2027, time.January, 4, 0), "snow-north"},
		{day(2027, time.January, 31, 12), "snow-north"},
		{day(2027, time.February, 3, 23), "snow-north"},
		{day(2027, time.February, 4, 0), ""},
		{day(2027, time.April, 1, 12), ""},
		{day(2027, time.June, 23, 23), ""},
		{day(2027, time.June, 24, 0), "snow-south"},
		{day(2027, time.July, 1, 12), "snow-south"},
		{day(2027, time.August, 3, 23), "snow-south"},
		{day(2027, time.August, 4, 0), ""},
		{day(2027, time.November, 30, 12), ""},
	} {
		if got := seasonAt(c.at); got != c.want {
			t.Errorf("%s：得到 %q，应为 %q", c.at.Format("2006-01-02 15:04"), got, c.want)
		}
	}
}
