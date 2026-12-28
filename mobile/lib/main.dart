import 'dart:io';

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
  runApp(
    MineDeckApp(
      fleet: Fleet(const NativeBridge(), const DeviceVault(), local: Platform.isAndroid ? LocalHost() : null),
    ),
  );
}
