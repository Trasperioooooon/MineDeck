package inst

import (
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
	return launch.WriteScript(launchSpec(i), runtime.GOOS)
}
