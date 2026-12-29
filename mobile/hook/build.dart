// 在 Flutter 构建期将仓库中的 Go 客户端编入应用。Flutter 负责合并架构及签名。
import 'dart:io';

import 'package:code_assets/code_assets.dart';
import 'package:hooks/hooks.dart';

Future<void> main(List<String> args) => build(args, (input, output) async {
  if (!input.config.buildCodeAssets) return;
  final config = input.config.code;
  final android = config.targetOS == OS.android;
  if (!android && config.targetOS != OS.iOS) return;

  final root = input.packageRoot.resolve('../');
  final buildDir = input.outputDirectory;
  final goArch = switch (config.targetArchitecture) {
    Architecture.arm64 => 'arm64',
    Architecture.arm => 'arm',
    Architecture.x64 => 'amd64',
    _ => throw UnsupportedError('Unsupported architecture: ${config.targetArchitecture}'),
  };

  final environment = {
    'CGO_ENABLED': '1',
    // Flutter 的构建钩子只继承一部分环境变量，Windows 上没有 LOCALAPPDATA。
    'GOCACHE': input.outputDirectoryShared.resolve('go-build/').toFilePath(),
    'GOOS': android ? 'android' : 'ios',
    'GOARCH': goArch,
    if (goArch == 'arm') 'GOARM': '7',
  };
  final library = buildDir.resolve(android ? 'libminedeck.so' : 'libminedeck.dylib');
  final archive = buildDir.resolve('libminedeck.a');
  final appleFlags = <String>[];
  if (android) {
    final compiler = config.cCompiler!.compiler.toFilePath();
    final target = switch (goArch) {
      'arm64' => 'aarch64-linux-android',
      'arm' => 'armv7a-linux-androideabi',
      _ => 'x86_64-linux-android',
    };
    final api = config.android.targetNdkApi;
    environment['CC'] = '"$compiler" --target=$target$api';
    environment['CGO_LDFLAGS'] = '-Wl,-z,max-page-size=16384';
  } else {
    // Go 在 iOS 上输出静态归档，再由当前 SDK 的 clang 链接动态库。
    final sdk = config.iOS.targetSdk;
    final sysroot = await _run('xcrun', ['--sdk', sdk.type, '--show-sdk-path']);
    final cc = await _run('xcrun', ['--sdk', sdk.type, '--find', 'clang']);
    final cpu = goArch == 'amd64' ? 'x86_64' : 'arm64';
    final version = config.iOS.targetVersion;
    final simulator = sdk == IOSSdk.iPhoneSimulator ? '-simulator' : '';
    appleFlags.addAll(['-target', '$cpu-apple-ios$version.0$simulator', '-isysroot', sysroot]);
    environment['CC'] = '"$cc" -target ${appleFlags[1]} -isysroot "$sysroot"';
  }

  await _run(
    'go',
    [
      'build',
      '-trimpath',
      '-buildvcs=false',
      '-mod=readonly',
      '-buildmode=${android ? "c-shared" : "c-archive"}',
      '-ldflags=-s -w',
      '-o',
      (android ? library : archive).toFilePath(),
      './mobile/native',
    ],
    dir: root,
    env: environment,
  );

  if (!android) {
    await _run('xcrun', [
      'clang',
      ...appleFlags,
      '-dynamiclib',
      '-Wl,-force_load,${archive.toFilePath()}',
      '-framework',
      'CoreFoundation',
      '-framework',
      'Security',
      '-framework',
      'Foundation',
      '-lresolv',
      '-Wl,-headerpad_max_install_names',
      '-install_name',
      '@rpath/libminedeck.dylib',
      '-o',
      library.toFilePath(),
    ]);
  }
  output.assets.code.add(
    CodeAsset(
      package: input.packageName,
      name: 'src/bridge.dart',
      linkMode: DynamicLoadingBundled(),
      file: library,
    ),
  );
  for (final name in ['go.mod', 'go.sum']) {
    output.dependencies.add(root.resolve(name));
  }
  for (final folder in ['mobile/native/', 'internal/mobile/', 'internal/cloudrelay/', 'internal/cloudssh/']) {
    final dir = Directory.fromUri(root.resolve(folder));
    await for (final file in dir.list()) {
      if (file.path.endsWith('.go') && !file.path.endsWith('_test.go')) {
        output.dependencies.add(file.uri);
      }
    }
  }
});

Future<String> _run(String command, List<String> args, {Uri? dir, Map<String, String>? env}) async {
  final result = await Process.run(command, args, workingDirectory: dir?.toFilePath(), environment: env);
  if (result.exitCode != 0) {
    throw ProcessException(command, args, '${result.stdout}\n${result.stderr}', result.exitCode);
  }
  return result.stdout.toString().trim();
}
