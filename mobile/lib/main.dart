import 'dart:io';

import 'package:flutter/foundation.dart';
import 'package:flutter/services.dart';
import 'package:flutter/widgets.dart';

import 'src/app.dart';
import 'src/bridge.dart';
import 'src/fleet.dart';
import 'src/local_host.dart';

void main() {
  WidgetsFlutterBinding.ensureInitialized();
  // 内容铺到状态栏和手势条下面。安卓 15 起默认如此，更早的版本要指定。
  SystemChrome.setEnabledSystemUIMode(SystemUiMode.edgeToEdge);
  // 其余依赖的许可由 Flutter 自动收录，字体要自己登记。
  LicenseRegistry.addLicense(() async* {
    yield LicenseEntryWithLineBreaks(const ['Geist'], await rootBundle.loadString('assets/fonts/OFL.txt'));
  });
  runApp(
    MineDeckApp(
      fleet: Fleet(const NativeBridge(), const DeviceVault(), local: Platform.isAndroid ? LocalHost() : null),
    ),
  );
}
