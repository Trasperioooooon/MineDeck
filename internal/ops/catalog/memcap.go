package catalog

import (
	"fmt"
	"math"
	"strings"

	"minedeck/internal/app"
	"minedeck/internal/msg"
	"minedeck/internal/ops"
	"minedeck/internal/procutil"
)

// MemCapInfo 内存硬上限计算结果（C6 / B3-03）。
// 上限为「当前可用物理内存按 512 MB 向下取整，最少 512 MB」；传了 inst 且该服正在运行时，
// 先把这台服务器进程自己占用的物理内存加回可用量再算，避免运行中和停机时上限不一致。
type MemCapInfo struct {
	CapMB        int  `json:"capMb"`
	RAMMB        int  `json:"ramMb"`
	AvailMB      int  `json:"availMb"`
	SelfMB       int  `json:"selfMb,omitempty"`
	AvailUnknown bool `json:"availUnknown,omitempty"`
}

// memProbe 内存采集钩子，默认读系统真实数据；单测里可替换为确定性假值。
var memProbe = struct {
	total func() int
	avail func() int
	proc  func(pid int) int
}{
	total: app.TotalRAMMB,
	avail: app.AvailRAMMB,
	proc:  procutil.ProcessRAMMB,
}

func (c *cat) memCapFor(instName string) MemCapInfo {
	ram := memProbe.total()
	if ram < 512 {
		ram = 512
	}
	rawAvail := memProbe.avail()
	selfMb := 0
	instName = strings.TrimSpace(instName)
	if instName != "" && c.Mgr != nil {
		if i, err := c.Mgr.Get(instName); err == nil && i.Status() != "stopped" {
			if pid := i.PID(); pid > 0 {
				selfMb = memProbe.proc(pid)
				if selfMb < 0 {
					selfMb = 0
				}
			}
		}
	}
	info := MemCapInfo{
		RAMMB:  ram,
		SelfMB: selfMb,
	}
	effAvail := 0
	if rawAvail <= 0 {
		info.AvailUnknown = true
		effAvail = max(512, ram-2048)
	} else {
		effAvail = min(ram, rawAvail+selfMb)
		info.AvailMB = effAvail
	}
	capMb := (effAvail / 512) * 512
	if capMb < 512 {
		capMb = 512
	}
	info.CapMB = capMb
	return info
}

func fmtMemGB(mb int) string {
	if mb%512 != 0 {
		return fmt.Sprintf("%d MB", mb)
	}
	gb := math.Round(float64(mb)/1024.0*10) / 10
	if gb == math.Trunc(gb) {
		return fmt.Sprintf("%.0f GB", gb)
	}
	return fmt.Sprintf("%.1f GB", gb)
}

func (c *cat) checkMemCap(instName string, xmxMb int) error {
	if xmxMb <= 0 {
		return nil
	}
	info := c.memCapFor(instName)
	if xmxMb > info.CapMB {
		return memoryLimit(info.CapMB)
	}
	return nil
}

// defaultOrCheckMem 新建/导入/接管用：未填有效内存（<512）时默认取 min(2048, capMb)，
// 显式指定了 >=512 且超过当前可用硬上限时返回 400。
func (c *cat) defaultOrCheckMem(xmxMb int) (int, error) {
	info := c.memCapFor("")
	if xmxMb < 512 {
		return min(2048, info.CapMB), nil
	}
	if xmxMb > info.CapMB {
		return 0, memoryLimit(info.CapMB)
	}
	return xmxMb, nil
}

func memoryLimit(capMB int) error {
	return ops.Wrap(400, msg.Errorf("create.server.memoryLimit", msg.Args{"cap": msg.Bytes{Bytes: int64(capMB) << 20}}, "分配内存不能超过当前可用上限 %s（可用内存按 0.5 GB 向下取整）", fmtMemGB(capMB)))
}
