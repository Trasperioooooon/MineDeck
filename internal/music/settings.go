package music

import (
	"context"
	"errors"
	"os/exec"
	"runtime"
)

var ErrSettingsUnavailable = errors.New("本机不支持打开系统音频录制权限设置")

// OpenAudioSettings 只交给系统打开固定的录音权限页面。是否授权由用户在系统设置里决定。
func OpenAudioSettings(ctx context.Context) error {
	if runtime.GOOS != "darwin" || !Detect().CanProcess {
		return ErrSettingsUnavailable
	}
	return audioSettingsCommand(ctx).Run()
}

func audioSettingsCommand(ctx context.Context) *exec.Cmd {
	const page = "x-apple.systempreferences:com.apple.preference.security?Privacy_AudioCapture"
	return exec.CommandContext(ctx, "/usr/bin/open", page)
}
