// 配合 -tags mobilefixture 的临时 MineDeck 使用，详见 mobile/README.md。
// 测试只连接模拟器对应的开发机回环，不读取日常连接记录。
import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:integration_test/integration_test.dart';
import 'package:minedeck_mobile/src/bridge.dart';

void main() {
  IntegrationTestWidgetsFlutterBinding.ensureInitialized();
  const http = int.fromEnvironment('MD_TEST_HTTP');
  const tls = int.fromEnvironment('MD_TEST_HTTPS');
  const ssh = int.fromEnvironment('MD_TEST_SSH');
  const cert = String.fromEnvironment('MD_TEST_CERT');
  const hostKey = String.fromEnvironment('MD_TEST_HOSTKEY');
  const password = String.fromEnvironment('MD_TEST_PASSWORD');
  const native = NativeBridge();
  final host = Platform.isAndroid ? '10.0.2.2' : '127.0.0.1';

  testWidgets('Native client connects to the MineDeck test host', (tester) async {
    if (http == 0 || tls == 0 || ssh == 0 || password.isEmpty || cert.isEmpty || hostKey.isEmpty) {
      fail('Start TestMobileFixture and pass its configuration with --dart-define-from-file');
    }
    final handles = <int>[];
    Future<int> create() async {
      final id = await native.call({'op': 'new'}) as int;
      handles.add(id);
      return id;
    }

    Future<dynamic> call(int id, String op, [Json? fields]) =>
        native.call({'id': id, 'op': op, 'server': '生存服', ...?fields});
    Future<void> verify(int id, Json options, String code, String value) async {
      try {
        await call(id, 'open', {'connection': options});
        fail('First contact must require confirmation');
      } on DeckError catch (e) {
        expect(e.code, code);
        expect(e.fingerprint == value, isTrue);
      }
    }

    try {
      if (Platform.isAndroid) {
        final id = await create();
        final data =
            await call(id, 'open', {
                  'connection': {
                    'kind': 'lan',
                    'address': 'http://$host:$http',
                    'password': password,
                    'cleartext': true,
                  },
                })
                as Json;
        expect(data['session'], isNull);
        expect(await call(id, 'instances'), isNotEmpty);
        await call(id, 'logout');
      }
      final remote = await create();
      final params = <String, dynamic>{
        'kind': 'https',
        'address': 'https://$host:$tls',
        'password': password,
        'keep': true,
      };
      await verify(remote, params, 'trustCert', cert);
      final data =
          await call(remote, 'open', {
                'connection': {...params, 'pin': cert},
              })
              as Json;
      expect(data['session'] != null, isTrue);
      final restored = await create();
      await call(restored, 'open', {
        'connection': {
          'kind': 'https',
          'address': 'https://$host:$tls',
          'pin': cert,
          'session': data['session'],
        },
      });
      expect(await call(restored, 'instances'), isNotEmpty);
      await call(restored, 'backup');
      expect(await call(remote, 'backups'), isNotEmpty);
      await call(restored, 'logout');
      await expectLater(
        call(remote, 'instances'),
        throwsA(isA<DeckError>().having((e) => e.code, 'code', 'expired')),
      );
      final tunnel = await create();
      final sshParams = <String, dynamic>{
        'kind': 'ssh',
        'address': host,
        'port': ssh,
        'user': 'ops',
        'password': password,
      };
      await verify(tunnel, sshParams, 'trustHost', hostKey);
      await call(tunnel, 'open', {
        'connection': {...sshParams, 'pin': hostKey},
      });
      final games = await call(tunnel, 'instances') as List;
      final game = games.singleWhere((m) => m['name'] == '生存服');
      if (game['status'] == 'stopped') await call(tunnel, 'start');
      for (var tries = 0; tries < 50; tries++) {
        final list = await call(tunnel, 'instances') as List;
        if (list.any((m) => m['name'] == '生存服' && m['status'] == 'running')) break;
        await Future<void>.delayed(const Duration(milliseconds: 100));
      }
      final sub = await call(tunnel, 'watch');
      await call(tunnel, 'command', {'value': 'save-all flush'});
      var saved = false;
      for (var i = 0; i < 4 && !saved; i++) {
        final out = await call(tunnel, 'read', {'stream': sub}) as List;
        saved = out.any((line) => line.toString().contains('Saved the game'));
      }
      expect(saved, isTrue);
      await call(tunnel, 'unwatch', {'stream': sub});
      await call(tunnel, 'stop');
    } finally {
      for (final id in handles) {
        await call(id, 'close');
      }
    }
  }, timeout: const Timeout(Duration(minutes: 3)));
}
