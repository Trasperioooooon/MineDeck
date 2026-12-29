#!/bin/sh
# 在 Mac 上从仓库或移动端源码包检查 iOS 的两条构建路径。全程不安装到真机。
set -eu
cd "$(dirname "$0")/.."
for tool in go flutter pod xcodebuild xcrun; do
  if ! command -v "$tool" >/dev/null 2>&1; then
    echo "缺少 $tool，请先配置 iOS 开发环境。" >&2
    exit 1
  fi
done
xcodebuild -version
go version
flutter --version
flutter pub get
flutter analyze --no-pub
flutter test --no-pub
flutter build ios --simulator --debug
flutter build ios --release --no-codesign

# Go 通过 Flutter 的原生资源钩子打包。检查最终应用里的入口，避免仅编译 Dart 成功。
for platform in iphonesimulator iphoneos; do
  app="build/ios/$platform/Runner.app"
  if [ ! -d "$app" ]; then
    echo "未找到 $platform 应用包。" >&2
    exit 1
  fi
  found=0
  for framework in "$app"/Frameworks/*.framework; do
    binary="$framework/$(basename "$framework" .framework)"
    if [ -f "$binary" ] &&
        xcrun nm -gjU "$binary" | grep -qx '_MineDeckCall' &&
        xcrun nm -gjU "$binary" | grep -qx '_MineDeckFree'; then
      found=1
      xcrun lipo -info "$binary"
      break
    fi
  done
  if [ "$found" != 1 ]; then
    echo "$platform 应用包缺少 MineDeck 原生接口。" >&2
    exit 1
  fi
  for locale in en zh-Hans ja ko de fr; do
    plutil -lint "$app/$locale.lproj/InfoPlist.strings"
  done
done
