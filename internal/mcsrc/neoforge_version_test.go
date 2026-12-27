package mcsrc

import (
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"

	"minedeck/internal/dl"
)

func TestNeoBuildMatches(t *testing.T) {
	for _, tc := range []struct {
		mc, build string
		want      bool
	}{
		{"1.20.2", "20.2.93", true},
		{"1.21", "21.0.167", true},
		{"1.21", "21.1.268", false},
		{"26.1", "26.1.0.19-beta", true},
		{"26.1", "26.1.2.130", false},
		{"26.1.2", "26.1.2.130", true},
		{"26.1.2", "26.1.0.19-beta", false},
		{"26.3", "26.3.0.119", true},
		{"26.3", "26.3.1.5", false},
		{"26.3", "26.3.0.", false},
		{"26.3", "26.3-beta.1", false},
		{"26.3", "26.3.0.invalid", false},
	} {
		if got := NeoBuildMatches(tc.mc, tc.build); got != tc.want {
			t.Errorf("Minecraft %s，构建 %s：匹配=%t，预期 %t", tc.mc, tc.build, got, tc.want)
		}
	}
}

func TestNeoMavenVersionsKeepsPatchLevel(t *testing.T) {
	old := dl.Client.Transport
	t.Cleanup(func() { dl.Client.Transport = old })
	dl.Client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		const meta = `<metadata><versioning><versions>
		<version>26.1.0.19-beta</version><version>26.1.1.15-beta</version><version>26.1.2.130</version>
		</versions></versioning></metadata>`
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(meta))}, nil
	})
	got, err := neoMavenVersions(t.Context(), "26.1")
	if err != nil || !slices.Equal(got, []string{"26.1.0.19-beta"}) {
		t.Fatalf("26.1 的候选中不应混入 26.1.1 和 26.1.2：%v，%v", got, err)
	}
}
