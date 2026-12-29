package inst

import (
	"errors"
	"fmt"
	"runtime"

	"minedeck/internal/launch"
)

// launchSpec 在调用方原有的锁范围内读取实例字段，按本机系统选择启动参数文件。
func launchSpec(i *Instance) launch.Spec {
	dir := i.Dir
	return launch.Spec{
		Name:            i.Name,
		Dir:             dir,
		JavaPath:        i.JavaPath,
		XmsMB:           i.XmsMB,
		XmxMB:           i.XmxMB,
		ConsoleEncoding: i.ConsoleEncoding,
		ExtraJVM:        i.ExtraJVM,
		Target:          resolveLaunchTarget(dir, i.LaunchTarget),
	}
}

func launchArgs(i *Instance) []string {
	return launch.Args(launchSpec(i))
}

func writeRunScript(i *Instance) error {
	if err := launch.WriteScript(launchSpec(i), runtime.GOOS); err != nil {
		return &scriptWriteError{err}
	}
	return nil
}

type scriptWriteError struct{ error }

func (e *scriptWriteError) Unwrap() error { return e.error }

// ScriptWarning 启动脚本生成失败时给出处理方式。仅在调用方确认设置已经保存时作为警告使用。
func ScriptWarning(err error) string {
	var script *scriptWriteError
	if !errors.As(err, &script) {
		return ""
	}
	return fmt.Sprintf("未能写入启动脚本 %s，请先通过 MineDeck 启动服务器，暂勿直接运行该脚本", launch.ScriptName(runtime.GOOS))
}

func runBatNote(err error) string {
	if err == nil {
		return ""
	}
	return fmt.Sprintf("。未能写入启动脚本 %s（%v），请先通过 MineDeck 启动服务器，暂勿直接运行该脚本", launch.ScriptName(runtime.GOOS), err)
}
