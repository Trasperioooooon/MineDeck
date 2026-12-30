# MineDeck 手机端

Flutter 客户端支持 Android 和 iOS，可以管理已有的局域网和云端 MineDeck。支持的 Android 手机上还能在应用内启动一个原版 Java 版服务器。界面提供简体中文、英语、日语、韩语、德语和法语。

## 界面

底部三个入口是服务器、开服机和设置，其余页面整页推入。点服务器卡片的封面进入服务器页，启动、停止和重启固定在页面底部。设计与数值见[第三版草图说明](../docs/计划/2026-12-28-手机端第三版草图说明.md)。

## 在安卓手机上开服

1. 将手机接入可信的私有 Wi-Fi，关闭 VPN。点右上角的加号，选「用这台手机开服」。
2. 选择内存上限。默认 2 GB，可选档位按手机内存计算：4 GB 内存的手机固定为 1 GB，8 GB 的最高 3 GB，12 GB 的最高 4 GB，16 GB 的最高 6 GB，24 GB 的最高 8 GB。点击「同意 Minecraft EULA」的文字阅读协议，由用户本人打开右侧开关，再点「创建并启动」。首次启动从 Mojang 下载约 56 MB 的原版 1.21.11 服务端，运行前检查长度与 SHA-1。准备和下载期间可以取消。手机无需 root、Termux 或单独安装 Java。
3. 就绪后自动进入服务器页，在这里复制或分享联机地址。仅支持同一局域网内的 Java 版客户端，游戏端口为 25565，启用正版验证。没有设置公网转发或跨版本代理。Wi-Fi 切换后会撤回失效地址，需要重新绑定时请停止后再启动。
4. 停止后可以调整内存上限。停服时先保存世界，超过 100 秒仍未退出则强制结束，并提示服务器异常中断。

### 后台运行

从最近任务中划掉应用后，MineDeck 先保存一次世界，服务器继续在后台运行，由通知中的「保存并停止」结束。没有授权通知时看不到这个入口，重新打开应用同样可以停止。

服务器页和创建页都有「后台运行」，按步骤允许后台耗电。vivo 实测路径为「应用信息 → 电量 → 后台耗电管理 → 允许后台耗电」，其他手机查看通用步骤。MineDeck 无法读取这项设置，完成后由用户手动确认，也可以跳过。

应用使用前台服务和定时续期的部分唤醒锁，耗电会增加。设备仍可能在切换应用或熄屏时暂停进程。单次亮屏后台对照结果见[首轮报告](../docs/测试与评审/2026-12-28-安卓本机开服验证.md)，不能据此推算挂机时长和承载人数。

### 导出存档

进入服务器页的「存档 → 导出存档」。服务器运行时先核对在线人数，确认「停止并导出」后保存世界并停止服务器。已停止时直接打包。应用校验临时压缩包后打开系统文件选择器，保存成功后可以重新启动或保持停止。

- 压缩包包含 `world/` 下已有的主世界、下界、末地与玩家数据，解压后可在电脑上用同版本服务器读取。不包含 Java、服务端、服务器配置、连接凭据和运行日志。世界与玩家数据可能包含私人信息，分享前请核对。
- 在确认时取消，服务器继续运行。在文件选择器里取消，服务器保持停止，可以重新选择位置。写入失败时注意检查未完成的目标文件。原存档留在应用私有空间，卸载或清除数据前应先导出。
- 导出途中没有确认世界保存成功，或服务器被强制结束时，本次不导出并说明原因。可以重新启动并正常停止后再导出，也可以再次点导出，直接取出磁盘上现有的存档。
- 当前仅支持一个本机世界。预览包和正式应用使用不同的 Android 应用标识，存档和协议记录不互通。尚未提供自动迁移与手机端导入功能。
- 本机开服要求 Android API 26 及以上、ARM64、4 KiB 内存页，并且安装包带有本机运行时。当前真机验证限一台 Android 16 的 vivo 手机。iOS、其他架构、16 KiB 内存页和纯管理构建只显示远程管理。见[集成验收记录](../docs/测试与评审/2026-12-28-安卓本机开服集成验收.md)。

## 添加开服机

点右上角的加号选择方式。

| 场景 | 操作 |
|---|---|
| 局域网 | 电脑端进入「设置 → 手机远程管理」，设置访问密码并开启，按提示重启。手机连接同一局域网，扫描二维码或手动输入地址。只填私网 IP 时使用管理端口 `27333` |
| 云服务器 HTTPS | 在已安装 MineDeck 的 Linux 主机上配置 HTTPS 管理入口，填写管理网址和访问密码。仅支持根地址。首次连接核对叶证书的 SHA-256 指纹 |
| 云服务器 SSH | 适用于 Linux 端只监听本机的情况。输入主机、端口、用户名，再用 SSH 密码或 OpenSSH、PEM 私钥认证。首次连接核对 SSH 主机密钥。无法自动读取管理地址时，按提示粘贴远端 `minedeck url` 的输出 |

管理地址和游戏地址用途不同。朋友进服只分享服务器页的联机地址。云端未配置公网游戏主机、也没有已连接的游戏隧道时，手机不推测公网联机地址。云厂商控制台或单独运行的 Minecraft 服务端无法直接接入。

使用 MineDeck 自带 TLS 时，可在主机终端用 `sudo minedeck tls-fingerprint` 核对证书。经过反向代理时核对代理实际提供的证书。证书续期或重装系统后指纹会变化，手机停止连接并对照显示新旧指纹，确认后重新登录即可。无法确认变更来源时不要继续。不要把本机管理地址、私钥或登录凭据发给玩家。

### 保存登录状态

连接时可以选择「在这台手机上保存登录状态」，内容存入系统的安全存储。

| 方式 | 默认 | 保存的内容 |
|---|---|---|
| 局域网、HTTPS | 开 | 登录会话，不保存访问密码 |
| SSH | 关 | 登录所需的密码或私钥，以及手动填写的本机管理地址 |

保存后，断线、换网和重新打开应用时自动恢复连接。恢复会话前先核对对方是 MineDeck 且指纹一致。SSH 自动重连只要有一次认证失败就停止，等待用户处理，避免触发主机的登录限制。断开连接和移除开服机会删除已保存的内容。

SSH 凭据可以登录整台主机，手机未设锁屏密码时不要保存。局域网 HTTP 没有加密，密码和会话在网络中可被读取，仅在可信网络中使用。

## 日常操作

- 首页按开服机分组。断线的开服机自动重试，期间服务器显示为状态未知，不显示断线前的人数和时间。
- 停止和重启先列出目标服务器、所在开服机和受影响的玩家数。控制台顶部一直显示目标服务器，命令直接发送，不逐条确认。
- 玩家页查看在线玩家和白名单，可将玩家加入白名单。备份页查看和创建备份，备份文件留在开服机。远程创建服务器、还原、删除、文件及穿透配置在电脑或浏览器管理页完成。
- 开服机页可以编辑、断开或移除连接。断开管理连接不会停止服务器。控制台命令按服务器的现有权限执行。

## 构建

保留仓库层级。`mobile/` 与 `go.mod`、`go.sum`、`internal/` 共同组成构建输入。使用 Flutter 3.50 或更高版本（Android 工程固定为 Gradle 9.5.0、AGP 9.3.1、Kotlin 2.4.20，更早的 Flutter 构建不了）、与根模块兼容的 Go 工具链。`pubspec.lock` 里的地址是镜像 `pub.flutter-io.cn`，取依赖时设 `PUB_HOSTED_URL=https://pub.flutter-io.cn`，免得改写整份锁定文件。在构建进程的 `PATH` 中提供 `go`。下列 Flutter 命令都在 `mobile/` 下执行。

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

预览包路径为 `build/app/outputs/flutter-apk/app-release.apk`。macOS 和 Linux 上把开关写在命令前面：`MINEDECK_PREVIEW=true flutter build apk --release --target-platform android-arm64`。

### Android 正式签名与测试版

发布密钥和口令不放进仓库。打正式签名的包时，把环境变量 `MINEDECK_ANDROID_KEY_PROPERTIES` 指向一份 properties 文件，或者把这份文件放在 `android/key.properties`（已被忽略）。文件里写四项：`storeFile`（可以写相对这份文件的路径）、`storePassword`、`keyAlias`、`keyPassword`。两处都没有时，release 包没有签名，装不上；环境变量指向的文件不存在时构建会报错停下；设了 `MINEDECK_PREVIEW=true` 时仍用调试签名和预览标识。

```sh
MINEDECK_ANDROID_KEY_PROPERTIES=<仓库外的文件夹>/key.properties flutter build apk --release --target-platform android-arm64
```

打出来以后用 Android SDK 的 `apksigner verify --print-certs` 核对证书。应用标识 `cn.minedeck.mobile` 和发布密钥在发出去以后实际上不能再改：换了密钥，已经安装的应用就收不到更新。

**安卓应用目前只发测试版。** 发布说明、下载页和其他对外的说明提到安卓应用时，都要写明「仅为测试版，不代表最终产品」。调试、集成测试和优化构建之间切换时，保留 Flutter 默认的依赖处理，以便重新生成对应模式的插件清单。

### Android 运行时与纯管理构建

包含 `android-arm64` 的构建默认准备 Android OpenJDK 21。构建电脑需安装 Python 3.12 或更新的版本（3.14 实测可用）、JDK 17 或 21（`javac` 和 `jar` 可在 PATH 调用）及 Android NDK 28.2.13676358。Gradle 在 `preBuild` 时调用[准备脚本](tool/prepare_runtime.py)，下载固定版本的[第三方 JRE](https://github.com/Project-crafting/openjdk-android-hostcraft/releases/tag/openjdk-2026.11.01-0456)，核对固定 SHA-256。可通过环境变量 `PYTHON` 指定解释器。运行时来源与 OpenJDK、NDK 声明打包至 `assets/host/`。Minecraft 服务端不随 APK 分发。

离线构建可先在 `mobile/` 执行 `python tool/prepare_runtime.py --archive <jre-21-aarch64.tar.xz>`。使用 `ANDROID_HOME` 查找 NDK，也可传 `--ndk`。生成物在 `.dart_tool/host-runtime/`，清理 Flutter 缓存后需要重新准备。仅构建 ARM64 时将预览命令的目标设为 `--target-platform android-arm64`。

设置 `MINEDECK_MANAGER_ONLY=true` 可构建不带本机运行时、前台开服服务和唤醒锁权限的管理包。仅构建 x86_64 和 32 位 ARM 时也走纯管理路径。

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

- `lib/src/kit/` 是界面底座，包含配色、字阶、圆角、图标、按钮、面板、弹层、整页骨架和转场。`lib/src/screens/` 是各个页面，`lib/src/connect/` 是添加和重新登录开服机的流程，`lib/src/parts.dart` 是与服务器有关的公用部件。`fleet.dart` 按开服机隔离连接、轮询、未发送的命令和日志订阅，`log.dart` 管理日志的重订与显示。
- 界面文字只在 `docs/多语言/手机端文案.csv` 修改，再运行 `python tool/gen_words.py`。它生成 `lib/l10n/`、安卓通知文字和 iOS 权限说明，`flutter pub get` 时再生成 Dart 代码。
- 配色、图标和字体来自程序界面，那边改动后运行 `python tool/gen_look.py`，需要 `fonttools` 和 `brotli`。两个脚本加 `--check` 只核对是否一致。
- `hook/build.dart` 在 Flutter 构建期调用 Go 编译 `native/`。Android 使用 NDK 生成动态库，iOS 由当前 SDK 将静态归档链接到 Flutter 打包的动态库。`lib/src/bridge.dart` 在工作 isolate 调用有限的操作集合。`internal/mobile` 复用 `internal/cloudrelay` 和 `internal/cloudssh`，手机不运行网页中转服务。
- 在完整仓库根目录运行 `go test -v ./internal/mobile ./internal/cloudrelay ./internal/cloudssh ./internal/cloudconn` 和 `go test -v ./internal/web -run '^TestMobile'`。可单独运行 `go test -v -tags mobilefixture ./internal/web -run '^TestMobileSlowBackup$'` 验证延迟超过 30 秒的备份。
- 应用图标、主题图标和通知图标由 `python tool/gen_icons.py` 生成，需要 Pillow，画法取自 `tools/mac-icon/draw.py`。核心头像、字标和启动图更新时，先在 `tools/ui-dev/` 安装已有测试依赖，再在仓库根目录运行 `node mobile/tool/export_assets.mjs`。生成的资源已随工程提供，日常构建不需要重新生成。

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
