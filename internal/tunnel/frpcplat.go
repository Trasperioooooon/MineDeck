package tunnel

import (
	"errors"
	"fmt"
	"runtime"
)

// ---------- 这台设备该用哪一份 frpc ----------
//
// 三家服务商的下载文件名都在这一处按平台拼：OpenFrp 的压缩包（frpc_系统_架构.zip / .tar.gz）、樱花的程序本身
// （frpc_系统_架构，Windows 上带 .exe）、frp 官方的发行包（frp_版本_系统_架构.zip / .tar.gz）。以前三处都写死了
// Windows amd64，用户自己去下时也常下错平台，所以由程序按设备选、自动下载，不再请人自己挑。

// frpcPlatform 系统和架构，取值同 Go 的 GOOS、GOARCH。
//
// 跟 MineDeck 自己编译时的 GOOS、GOARCH 走，不去认处理器的真实架构。Windows 版 MineDeck 只发 amd64 的，
// ARM 的 Windows 电脑靠系统转译跑它，frpc 也用 amd64 的：MineDeck 跑得起来，同样转译的 frpc 就跑得起来，三家也都有 amd64 的包。
// 认真实架构要另调系统接口（IsWow64Process2），换来的只是 frpc 少一层转译；frpc 只转发网络数据，不值得，也没有 ARM 的 Windows 可以测。
// 以后真发了原生 arm64 的 MineDeck，GOARCH 就是 arm64，这里自然换成 arm64 的 frpc（三家都有 Windows arm64 的包）。
type frpcPlatform struct{ OS, Arch string }

// frpcPlat 这台设备的平台。是变量只为测试：现有用例都按 Windows amd64 写（假的 PE、.exe 文件名），
// Mac 的 CI 上也照这个跑（见 main_test.go）；Linux、Mac 的下载和解压由专门的用例换过来测。
var frpcPlat = frpcPlatform{runtime.GOOS, runtime.GOARCH}

// supported 三家都给了现成 frpc 的平台：windows、linux、darwin 的 amd64 和 arm64（2026-12-05 核对三家的官方下载列表）。
func (p frpcPlatform) supported() bool {
	switch p.OS {
	case "windows", "linux", "darwin":
		return p.Arch == "amd64" || p.Arch == "arm64"
	}
	return false
}

// key 「系统_架构」，如 windows_amd64：三家的文件名里都是这个写法。
func (p frpcPlatform) key() string { return p.OS + "_" + p.Arch }

// exe 可执行文件的名字：Windows 上加 .exe。
func (p frpcPlatform) exe(name string) string {
	if p.OS == "windows" {
		return name + ".exe"
	}
	return name
}

// archiveExt 压缩包的扩展名：OpenFrp、frp 官方都是 Windows 用 zip，别的系统用 tar.gz。
func (p frpcPlatform) archiveExt() string {
	if p.OS == "windows" {
		return ".zip"
	}
	return ".tar.gz"
}

// stdNames frpc 的两个标准文件名：frpc（frp 官方的包里是它），frpc_系统_架构（OpenFrp 的 Windows 包里、樱花的下载都是它）。
// 提示里叫人手动放的也是这两个。
func (p frpcPlatform) stdNames() []string {
	return []string{p.exe("frpc"), p.exe("frpc_" + p.key())}
}

// installName MineDeck 自己下载、装进 OpenFrp 和樱花文件夹的那个名字（stdNames 的第二个）。
func (p frpcPlatform) installName() string { return p.exe("frpc_" + p.key()) }

// errFrpcNotWindows 其他系统上还不能用内网穿透：当前仅 Windows（DPAPI）与 Linux（主密钥文件）已接入凭据加密并放开下载，
// Mac 版等暂未接入，隧道走不到起 frpc 那一步。下载这一步其实已经按平台选好了（frpcPlatform），
// 这里先拦下，不白下一个用不上的 frpc。
var errFrpcNotWindows = errors.New("这个系统上还不能下载 frpc：内网穿透目前只支持 Windows 和 Linux")

// frpcDownloadable 这个系统上下不下载 frpc（见 errFrpcNotWindows）。是变量只为测试：下载、解压、校验那几步和平台无关，Mac 上跑测试时打开。
var frpcDownloadable = runtime.GOOS == "windows" || runtime.GOOS == "linux"

// errNoFrpcBuild 这台设备的平台三家都没有现成的 frpc（比如 32 位的系统）。
func errNoFrpcBuild(p frpcPlatform) error {
	return fmt.Errorf("这台设备（%s）没有现成的 frpc 可以自动下载", p.key())
}
