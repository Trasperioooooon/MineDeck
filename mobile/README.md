# MineDeck 手机端

Flutter 客户端支持 Android 和 iOS，可以管理已有的局域网和云端 MineDeck。支持的 Android 手机上还能在应用内启动一个原版 Java 版服务器。界面提供简体中文、英语、日语、韩语、德语和法语。

## 在安卓手机上开服

1. 将手机接入可信的私有 Wi-Fi。首次使用选「用这台手机开服」。已有开服机时点「服务器 → ＋」或「开服机 → 用这台手机开服」。
2. 默认 Java 堆上限为 2 GB，可选 1、2 或 3 GB。点击 Minecraft EULA 阅读协议，由用户本人同意后点「一键开服」。首次使用 Wi-Fi 从 Mojang 下载约 54 MiB 的原版 1.21.11 服务端，启动前检查长度与 SHA-1。手机无需 root、Termux 或单独安装 Java。
3. 在「这台手机」的服务器概览复制或分享游戏地址。仅支持同一局域网内的 Java 版客户端，游戏端口为 25565，启用正版验证。没有设置公网转发或跨版本代理。Wi-Fi 切换后会撤回失效地址，需要重新绑定时请停服再开。
4. 再次启动可直接点首页卡片上的「启动」。停止后可调整内存上限。点「停止」并确认，等待「已停止」再关闭应用。运行时不要直接划掉应用、强制关闭进程或切断网络。

### 后台运行

开服设置、服务器概览和意外停止提示均可进入后台耗电指引。vivo 实测路径为「应用信息 → 电量 → 后台耗电管理 → 允许后台耗电」。其他手机可查看通用指引。进入设置不等于已授权。根据实际操作选择「我已设置」，也可以跳过。

应用使用前台服务和有时限的部分唤醒锁。后台运行可能增加耗电。设备仍可能在切换应用或熄屏时暂停进程。单次亮屏后台对照结果见[首轮报告](../docs/测试与评审/2026-12-28-安卓本机开服验证.md)，不能据此推算挂机时长和承载人数。

### 导出本机存档

进入「这台手机 → 服务器详情 → 存档 → 导出存档」。服务器运行时先核对玩家人数，确认「停服并导出」后将保存世界并停止服务器。已停止时直接打包。应用校验临时 ZIP 后打开系统文件选择器。确认文件保存成功后再选择「重新开服」或「保持停服」。

- ZIP 包含 `world/` 下已有的主世界、下界、末地与玩家数据。解压后可在电脑上使用同版本服务器读取。压缩包不包含 Java、服务端、服务器配置、连接凭据和运行日志。世界与玩家数据可能包含私人信息，分享前请核对。
- 在停服确认时取消，服务器继续运行。在文件选择器里取消，服务器保持停止，可以重新选择位置。目标写入失败时注意检查未完成的目标文件。原存档留在应用私有空间，卸载或清除数据前应先将导出文件保存到应用外。
- 当前仅支持一个本机世界。实验包、管理预览包和正式应用使用独立的 Android 应用标识，存档和协议记录不互通。尚未提供自动迁移与手机端导入功能。请保留仍有存档的旧包。
- 本机开服要求 Android API 26 及以上、ARM64、4 KiB 内存页，并且安装包带有本机运行时。当前真机验证限一台 Android 16 的 vivo 手机。iOS、其他架构、16 KiB 内存页和纯管理构建只显示远程管理。见[集成验收记录](../docs/测试与评审/2026-12-28-安卓本机开服集成验收.md)。

## 添加开服机

| 场景 | 操作 |
|---|---|
| 局域网 | 电脑端进入「设置 → 手机远程管理」，设置访问密码并开启，按提示重启。手机连接同一局域网，选择「连接局域网」扫码或手填管理地址。只填私网 IP 时使用管理端口 `27333` |
| 云服务器 HTTPS | 在已安装 MineDeck 的 Linux 主机上配置 HTTPS 管理入口。选择「连接云服务器 → HTTPS」，填写管理网址和访问密码。仅支持根地址。首次连接核对叶证书的 SHA-256 指纹 |
| 云服务器 SSH | 适用于 Linux 端只监听本机的情况。选择「SSH 通道」，输入主机、端口、用户名和 SSH 密码，或选择 OpenSSH、PEM 私钥。首次连接核对 SSH 主机密钥。无法自动读取时按提示粘贴从远端 `minedeck url` 获得的本机地址 |

管理地址和游戏地址用途不同。朋友进服只分享服务器概览里的联机地址。云端未配置公网游戏主机、也没有已连接的游戏隧道时，手机不推测公网联机地址。云厂商控制台或单独运行的 Minecraft 服务端无法直接接入。

使用 MineDeck 自带 TLS 时，可在主机终端用 `sudo minedeck tls-fingerprint` 核对证书。经过反向代理时核对代理实际提供的证书。指纹变更后连接会停止，先通过可信渠道确认主机或证书变更，再移除原记录并重新添加。不要把本机管理地址、私钥或登录凭据发给玩家。

## 远程管理的日常操作

- 服务器页按开服机分组。点封面进入概览，支持启停、重启、查看启动失败原因、复制或分享游戏地址。点击控制台可查看实时输出和发送命令。停止、重启、发送命令前核对开服机和服务器。
- 玩家页显示在线玩家和白名单，可将玩家加入白名单。备份页查看和创建世界存档备份，备份文件留在开服机。远程创建服务器、还原、删除、文件及穿透配置继续在电脑或浏览器管理页完成。
- 点击「开服机 → 已添加的开服机 → …」可编辑、断开或移除。断开管理连接不会停服。HTTP 仅允许在可信私网中明确确认后使用，密码和会话在链路上没有加密，退出应用后须重新连接。优先采用 HTTPS 或 SSH。
- 手机安全存储保留开服机资料、已确认的指纹、外观设置及 HTTPS 会话。SSH 密码、私钥、口令、本机地址中的令牌和明文 HTTP 会话不持久化。SSH 连接在应用退出后需重新认证。控制台命令按服务器的现有权限执行，精简入口不会降低控制台的权限。

## 构建

保留仓库层级。`mobile/` 与 `go.mod`、`go.sum`、`internal/` 共同组成构建输入。使用 Flutter 3.41 或更高版本、Dart 3.11 或更高版本、与根模块兼容的 Go 工具链。在构建进程的 `PATH` 中提供 `go`。下列 Flutter 命令都在 `mobile/` 下执行。

```sh
flutter pub get
flutter analyze
flutter test
```

### Android

管理端最低 API 24，当前目标 API 36。需要 Android SDK、JDK 17、Flutter 指定的 NDK，以及下节列出的运行时构建条件。调试使用 `flutter run`。本地优化预览包使用独立的 `cn.minedeck.mobile.preview` 标识和 Android 调试签名。PowerShell 中可执行以下命令。

```powershell
$env:MINEDECK_PREVIEW = 'true'
try {
    flutter build apk --release --target-platform android-arm,android-arm64,android-x64
} finally {
    Remove-Item Env:MINEDECK_PREVIEW
}
```

预览包路径为 `build/app/outputs/flutter-apk/app-release.apk`。普通发布构建没有在仓库配置签名。调试、集成测试和优化构建之间切换时，保留 Flutter 默认的依赖处理，以便重新生成对应模式的插件清单。

### Android 运行时与纯管理构建

包含 `android-arm64` 的构建默认准备 Android OpenJDK 21。构建电脑需安装 Python 3.12、JDK 17（`javac` 和 `jar` 可在 PATH 调用）及 Android NDK 28.2.13676358。Gradle 在 `preBuild` 时调用[准备脚本](tool/prepare_host_lab.py)，下载固定版本的[第三方 JRE](https://github.com/Project-crafting/openjdk-android-hostcraft/releases/tag/openjdk-2026.11.01-0456)，核对固定 SHA-256。可通过环境变量 `PYTHON` 指定解释器。运行时来源与 OpenJDK、NDK 声明打包至 `assets/host/`。Minecraft 服务端不随 APK 分发。

离线构建可先在 `mobile/` 执行 `python tool/prepare_host_lab.py --archive <jre-21-aarch64.tar.xz>`。使用 `ANDROID_HOME` 查找 NDK，也可传 `--ndk`。生成物在 `.dart_tool/host-lab/`，清理 Flutter 缓存后需要重新准备。仅构建 ARM64 时将预览命令的目标设为 `--target-platform android-arm64`。

设置 `MINEDECK_MANAGER_ONLY=true` 可构建不带本机运行时、前台开服服务和唤醒锁权限的管理包。仅构建 x86_64 和 32 位 ARM 时也走纯管理路径。旧独立实验包仅保留复验入口，如需复验，使用 `MINEDECK_HOST_LAB=true` 和 `-t lib/host_lab.dart`，不要将该开关用于常规集成版。

### 安卓本机开服实验

早期独立实验的记录和限制见[首次真机验证](../docs/测试与评审/2026-12-28-安卓本机开服验证.md)。常规安卓客户端使用 `lib/main.dart`。

### iOS

部署目标为 iOS 13.0。需要 Mac、Xcode、iOS 模拟器运行时和 CocoaPods。安装依赖后运行以下检查。

```sh
sh tool/check_ios.sh
```

脚本分别构建模拟器应用和未签名的真机应用，再检查两者的原生库入口及权限说明。真机安装还需在 `ios/Runner.xcworkspace` 选择开发团队和可用的 Bundle ID，按设备运行 `flutter run`。保留应用自身的钥匙串访问组。在模拟器上通过本机地址测试 HTTPS 和 SSH，局域网扫码、网络权限及钥匙串恢复另用真机验收。

## 代码与测试

- `lib/src/local_host.dart` 连接本机前台服务。游戏状态、局域网地址、日志和导出进度通过 Android 平台通道传递。世界和文档 URI 留在 Android 端。运行时准备、启停、玩家事件、存档打包与写入分别由 `EmbeddedJava`、`HostRuntime`、`ServerPlayers`、`WorldArchive` 和 `WorldExport` 负责。
- 在 `mobile/` 下可用 JDK 17 测试临时世界占用、错误写入、压缩包回读、文件范围和重试。Windows 下创建符号链接可能需要额外权限，跳过时请在 Android 或支持符号链接的系统复验。

```sh
javac -encoding UTF-8 --release 17 -d build/world-tests android/app/src/main/java/cn/minedeck/mobile/WorldArchive.java tool/tests/WorldArchiveTest.java
java -cp build/world-tests cn.minedeck.mobile.WorldArchiveTest
```

- `lib/src/` 下的 `app.dart`、`skin.dart`、`widgets.dart` 管理界面外壳和公共控件。`fleet.dart` 按开服机隔离连接、轮询、未发送命令和日志订阅。`words.dart` 存放文字。
- `hook/build.dart` 在 Flutter 构建期调用 Go 编译 `native/`。Android 使用 NDK 生成动态库，iOS 由当前 SDK 将静态归档链接到 Flutter 打包的动态库。`lib/src/bridge.dart` 在工作 isolate 调用有限的操作集合。`internal/mobile` 复用 `internal/cloudrelay` 和 `internal/cloudssh`，手机不运行网页中转服务。
- 在完整仓库根目录运行 `go test -v ./internal/mobile ./internal/cloudrelay ./internal/cloudssh ./internal/cloudconn` 和 `go test -v ./internal/web -run '^TestMobile'`。可单独运行 `go test -v -tags mobilefixture ./internal/web -run '^TestMobileSlowBackup$'` 验证延迟超过 30 秒的备份。
- 在完整仓库中更新图标时，先在 `tools/ui-dev/` 安装已有测试依赖，再在仓库根目录运行 `node mobile/tool/export_assets.mjs`。生成的资源已随工程提供，日常构建不依赖 Node.js。

### 模拟器集成测试

在完整仓库根目录启动以下测试服务。它只监听开发机回环，使用临时存档、随机密码、测试 SSH 对端和模拟游戏进程。

```sh
go test -count=1 -v -tags mobilefixture -timeout 35m ./internal/web -run '^TestMobileFixture$'
```

在另一个终端进入 `mobile/`。用 `flutter devices` 查找模拟器标识，将 `MOBILE_FIXTURE` 后面的临时文件路径传给测试。

```sh
flutter test -d <模拟器标识> --dart-define-from-file=<临时配置文件> integration_test/native_session_test.dart
```

Android 模拟器检查局域网 HTTP、HTTPS 和 SSH，iOS 模拟器检查 HTTPS 和 SSH。测试配置只供本次集成测试使用，不复制到项目或普通应用包。测试结束后在临时配置同一文件夹中新建名为 `done` 的空文件，测试进程会停止并清理临时文件。未收到结束标记时最多保持 30 分钟。

本客户端遵循仓库的 AGPL-3.0-only 许可。MineDeck 与 Mojang Studios、Microsoft 无关。
