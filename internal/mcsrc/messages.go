package mcsrc

import "minedeck/internal/msg"

// 各来源保留原来的项目标识和错误链。下载错误可能已有消息，原始响应不另作参数。
func versionListError(core string, err error) error {
	return msg.Errorf("versions.list", msg.Args{"core": core, "error": msg.Cause(err)}, "获取 %s 版本列表失败: %w", core, err)
}

func buildListError(core string, err error) error {
	return msg.Errorf("versions.builds", msg.Args{"core": core, "error": msg.Cause(err)}, "获取 %s 构建列表失败: %w", core, err)
}

func latestBuildError(core string, err error) error {
	return msg.Errorf("versions.latest", msg.Args{"core": core, "error": msg.Cause(err)}, "获取 %s 最新构建失败: %w", core, err)
}

func noBuildsError(core, version string) error {
	return msg.Errorf("versions.empty", msg.Args{"core": core, "version": version}, "MC %s 暂无 %s 构建", version, core)
}

func buildNotFoundError(core, build string) error {
	return msg.Errorf("versions.missing", msg.Args{"core": core, "build": build}, "未找到 %s 构建 #%s", core, build)
}

func missingBuildNumberError() error {
	return msg.Errorf("versions.unrecorded", nil, "未记录该服务器的构建号，无法按原样重新安装")
}
