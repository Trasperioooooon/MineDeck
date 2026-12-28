//go:build !darwin || !cgo

package music

// Source 是一个可选的音源：在播放设备上开了音频会话的进程（同一进程的多个会话已合并）。
type Source struct {
	PID     uint32
	Exe     string   // exe 文件名；取不到（如权限不足）时为空
	Path    string   // exe 完整路径；取不到时为空
	Name    string   // 会话显示名，多数程序不设置
	Playing bool     // 会话处于活动状态：开着音频流（正在出声，或暂停了但没关流）
	Peak    float32  // 列举时刻的峰值电平，0–1
	Devices []string // 会话所在的播放设备，默认设备带「（默认）」
}

// Stats 是采集统计。
type Stats struct {
	Packets         uint64 // 收到的包
	InFrames        uint64 // 收到的采样帧（同一时刻的所有声道算一帧）
	SilentPackets   uint64 // 带 AUDCLNT_BUFFERFLAGS_SILENT 的包（已按静音补零）
	Discontinuities uint64 // 带 AUDCLNT_BUFFERFLAGS_DATA_DISCONTINUITY 的包
	Frames          uint64 // 交出的 20ms 帧
	Dropped         uint64 // 帧通道满了丢掉的帧
}

func (s Stats) withCallbacks(*tapRing) Stats { return s }
