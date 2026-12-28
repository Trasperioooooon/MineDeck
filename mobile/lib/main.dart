import 'dart:io';

import 'package:flutter/cupertino.dart';

import 'src/app.dart';
import 'src/bridge.dart';
import 'src/fleet.dart';
import 'src/local_host.dart';

void main() {
  WidgetsFlutterBinding.ensureInitialized();
  runApp(
    MineDeckApp(
      fleet: Fleet(const NativeBridge(), const DeviceVault(), local: Platform.isAndroid ? LocalHost() : null),
    ),
  );
}
