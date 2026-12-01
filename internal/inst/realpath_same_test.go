package inst

import "testing"

// 卷的编号变了（重启、插拔硬盘）照样认同一个位置；卷后面不一样、只差大小写的都不算同一个。
func TestSameReal(t *testing.T) {
	cases := []struct {
		a, b string
		same bool
	}{
		{`\Device\HarddiskVolume3\Users\a\latest.log`, `\Device\HarddiskVolume3\Users\a\latest.log`, true},
		{`\Device\HarddiskVolume3\Users\a\latest.log`, `\Device\HarddiskVolume5\Users\a\latest.log`, true},
		{`\Device\HarddiskVolume3\Users\a\latest.log`, `\Device\HarddiskVolume3\Users\a\other.log`, false},
		{`\Device\HarddiskVolume3\Users\a\Latest.log`, `\Device\HarddiskVolume3\Users\a\latest.log`, false},
		{`/private/var/a/latest.log`, `/private/var/a/latest.log`, true},
		{`/private/var/a/latest.log`, `/private/var/b/latest.log`, false},
	}
	for _, c := range cases {
		if got := SameReal(c.a, c.b); got != c.same {
			t.Errorf("SameReal(%q, %q) = %v，应为 %v", c.a, c.b, got, c.same)
		}
	}
}
