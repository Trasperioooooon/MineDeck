package music

import (
	"errors"
	"runtime"
	"slices"
	"testing"
)

func TestAudioSettingsCommand(t *testing.T) {
	cmd := audioSettingsCommand(t.Context())
	want := []string{"/usr/bin/open", "x-apple.systempreferences:com.apple.preference.security?Privacy_AudioCapture"}
	if cmd.Path != want[0] || !slices.Equal(cmd.Args, want) {
		t.Fatalf("只能打开系统音频录制权限设置，得到 %v", cmd.Args)
	}
	if runtime.GOOS != "darwin" || !Detect().CanProcess {
		if err := OpenAudioSettings(t.Context()); !errors.Is(err, ErrSettingsUnavailable) {
			t.Fatalf("不支持采集的系统应拒绝打开录音设置，%v", err)
		}
	}
}
