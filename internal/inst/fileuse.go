package inst

import (
	"errors"
	"sync"
)

// 详情页「文件」（文件管理，2026-12-16）改服务器文件夹里的东西时用的两种占法。
//
//   - 不碰存档、也不碰开着的服务器占着的 jar 的写（改配置、上传到 config、删日志）：登记「修改文件」（UseFilesInstance）。
//     登记着的时候换地图、还原备份、更换构建、重装核心、删除或移出列表、删插件模组、打包交接包都开始不了；
//     反过来它们进行中时登记不上。服务器照样能启动、停止，和现在保存设置一样。
//   - 碰存档（level-name 那几个文件夹）或 mods、plugins、根目录下的 jar 的写：占维护位（BeginWorldChangeInstance，
//     why 用下面两个常量），要求服务器已停止，占着的时候不能启动。只在开头看一眼「已停止」不够，看完到动手之间可能被人开起来。

// FilesUse 「修改文件」登记的名字，也是别的任务被它挡住时报错里说的那件事。
const FilesUse = "修改文件"

// FilesWorldHold 文件管理改存档时占位的原因。做完会清掉 WorldFrom（存档被改过，不再是从那份备份还原来的原样）。
const FilesWorldHold = "修改存档文件"

// FilesJarHold 文件管理只改 jar（插件、模组、核心）时占位的原因：不动世界，做完不清 WorldFrom。
const FilesJarHold = "修改插件或核心文件"

func init() { keepWorldFrom[FilesJarHold] = true }

// UseFilesInstance 登记「修改文件」，返回撤销登记的函数。检查和登记在同一次加锁里：
// 有占位（换地图、还原、删除……）、换地图的意图、没走完的换地图记录，或者正在打包交接包时登记不上，报正在做什么。
// 和 UseWorldInstance 的区别只在多查一样打包：打包读的是整个服务器文件夹，写到一半的文件会被打进包里。
// 打包那边也查这个登记（见 tryMarkPackingInstance）。
func (m *Manager) UseFilesInstance(i *Instance) (release func(), err error) {
	if i == nil {
		return nil, errors.New("服务器不存在")
	}
	name := i.Name
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.insts[name] != i {
		return nil, errors.New("服务器已经删除或重新创建，请刷新后重试")
	}
	if m.worldIntent[name] != nil {
		return nil, errors.New("这台服务器正在准备换地图，请等它完成")
	}
	if r := m.worldHold[name]; r != "" {
		return nil, errors.New("这台服务器正在" + r + "，请等它完成")
	}
	if r := m.worldBlock[name]; r != "" {
		return nil, errors.New(r)
	}
	if m.packing[name] {
		return nil, errors.New("这台服务器正在打包交接包，等打包完成后再修改文件")
	}
	if m.worldUse == nil {
		m.worldUse = map[string]map[string]int{}
	}
	if m.worldUse[name] == nil {
		m.worldUse[name] = map[string]int{}
	}
	m.worldUse[name][FilesUse]++
	var once sync.Once
	return func() {
		once.Do(func() {
			m.mu.Lock()
			defer m.mu.Unlock()
			if u := m.worldUse[name]; u != nil {
				if u[FilesUse]--; u[FilesUse] <= 0 {
					delete(u, FilesUse)
				}
				if len(u) == 0 {
					delete(m.worldUse, name)
				}
			}
		})
	}, nil
}

// FilesBusy 这台服务器现在能不能用文件管理改东西：被占位、换地图、没走完的换地图记录、打包交接包占着时返回原因，否则空串。
// 只给界面提前把按钮灰掉用；真要写的时候以 UseFilesInstance / BeginWorldChangeInstance 的结果为准。
func (m *Manager) FilesBusy(name string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	if r := m.worldHold[name]; r != "" {
		return "这台服务器正在" + r + "，完成后方可修改文件"
	}
	if w := m.worldIntent[name]; w != nil {
		return "这台服务器正在" + w.why + "，完成后方可修改文件"
	}
	if r := m.worldBlock[name]; r != "" {
		return r
	}
	if m.packing[name] {
		return "这台服务器正在打包交接包，完成后方可修改文件"
	}
	return ""
}

// filesInUseLocked 有没有登记着的「修改文件」。调用方持有 m.mu。
func (m *Manager) filesInUseLocked(name string) bool { return m.worldUse[name][FilesUse] > 0 }
