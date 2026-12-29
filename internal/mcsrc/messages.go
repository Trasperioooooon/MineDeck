package mcsrc

import "minedeck/internal/msg"

// 各来源保留原来的项目标识和错误链。dl 依次尝试各地址失败时，错误带着 download.failure 消息，
// 作为嵌套参数传给界面；没有消息的错误（例如调用方取消）按原文传。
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
