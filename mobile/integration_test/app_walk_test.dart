// 在模拟器上驱动整个应用，后端同 native_session_test.dart，步骤见 mobile/README.md。
// 使用真实的安全存储，但键名与正式应用分开，结束时清除。
import 'dart:convert';
import 'dart:io';

import 'package:flutter/material.dart';
import 'package:flutter_secure_storage/flutter_secure_storage.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:integration_test/integration_test.dart';
import 'package:minedeck_mobile/l10n/words.dart';
import 'package:minedeck_mobile/src/app.dart';
import 'package:minedeck_mobile/src/bridge.dart';
import 'package:minedeck_mobile/src/fleet.dart';
import 'package:minedeck_mobile/src/kit/controls.dart';

class _Vault implements Vault {
  static const _storage = FlutterSecureStorage();
  static const _key = 'minedeck.walk';
  @override
  Future<String?> load() => _storage.read(key: _key);
  @override
  Future<void> save(String value) => _storage.write(key: _key, value: value);
  @override
  Future<String?> loadSecret(String id) => _storage.read(key: '$_key.$id');
  @override
  Future<void> saveSecret(String id, String value) => _storage.write(key: '$_key.$id', value: value);
  @override
  Future<void> deleteSecret(String id) => _storage.delete(key: '$_key.$id');
  Future<Map<String, String>> all() async => {
    for (final e in (await _storage.readAll()).entries)
      if (e.key.startsWith(_key)) e.key: e.value,
  };
}

void main() {
  IntegrationTestWidgetsFlutterBinding.ensureInitialized();
  const http = int.fromEnvironment('MD_TEST_HTTP');
  const tls = int.fromEnvironment('MD_TEST_HTTPS');
  const ssh = int.fromEnvironment('MD_TEST_SSH');
  const password = String.fromEnvironment('MD_TEST_PASSWORD');
  final host = Platform.isAndroid ? '10.0.2.2' : '127.0.0.1';
  final vault = _Vault();

  testWidgets('添加、管理、重新打开后自动恢复', (tester) async {
    if (http == 0 || tls == 0 || ssh == 0 || password.isEmpty) {
      fail('Start TestMobileFixture and pass its configuration with --dart-define-from-file');
    }
    for (final key in (await vault.all()).keys) {
      await _Vault._storage.delete(key: key);
    }
    // 真实输入法会把自己的内容写回来，与脚本填入的互相覆盖。键盘另用真机操作验证。
    tester.testTextInput.register();
    addTearDown(tester.testTextInput.unregister);
    Words words() => Words.of(tester.element(find.byType(Navigator).first));

    // 真实网络没有固定耗时，等到出现为止。
    Future<void> until(Finder finder, {int seconds = 30}) async {
      for (var i = 0; i < seconds * 5 && finder.evaluate().isEmpty; i++) {
        await tester.pump(const Duration(milliseconds: 200));
      }
      expect(finder, findsWidgets);
      await tester.pump(const Duration(milliseconds: 500));
    }

    Future<void> tap(String text, {bool last = false}) async {
      await until(find.text(text));
      final target = last ? find.text(text).last : find.text(text).first;
      await Scrollable.maybeOf(
        tester.element(target),
      )?.position.ensureVisible(tester.renderObject(target), alignment: .5);
      await tester.pump(const Duration(milliseconds: 100));
      await tester.tap(target);
      await tester.pump(const Duration(milliseconds: 700));
    }

    Future<void> type(int index, String text) async {
      await tester.enterText(find.byType(TextField).at(index), text);
      await tester.pump(const Duration(milliseconds: 100));
    }

    // 供外部脚本按名称截屏。
    Future<void> shot(String name) async {
      debugPrint('SHOT $name');
      for (var i = 0; i < 12; i++) {
        await tester.pump(const Duration(milliseconds: 200));
      }
    }

    Future<Fleet> open() async {
      final fleet = Fleet(const NativeBridge(), vault);
      await tester.pumpWidget(MineDeckApp(key: ObjectKey(fleet), fleet: fleet, observeNetwork: false));
      await tester.pump(const Duration(milliseconds: 800));
      return fleet;
    }

    Future<void> close() async {
      await tester.pumpWidget(const SizedBox.shrink());
      await tester.pump(const Duration(seconds: 1));
    }

    await vault.save(jsonEncode({'hosts': [], 'language': 'zh', 'theme': 'dark'}));
    var fleet = await open();
    await shot('hello');

    if (Platform.isAndroid) {
      await tap(words().hostLan);
      await shot('scan');
      await tap(words().scanManual);
      await type(0, 'http://$host:$http');
      await shot('address');
      await tap(words().actionContinue);
      await type(0, 'wrong');
      await tap(words().connect);
      await until(find.text(words().errorBadPassword));
      await type(0, password);
      await shot('password');
      await tap(words().connect);
      await until(find.text('生存服'));
      expect(fleet.hosts.single.profile.plain, isTrue);
      await shot('home');
      await tap('生存服');
      await until(find.text(words().actionStartServer));
      await tap(words().actionStartServer);
      await until(find.text(words().actionRestart), seconds: 60);
      await shot('server');
      await tap(words().console);
      await until(find.byType(TextField));
      await type(0, 'list');
      await tester.tap(find.byWidgetPredicate((w) => w is IconKey && w.icon == 'arrowUp'));
      await until(find.textContaining('> list', findRichText: true));
      await shot('console');
      await tester.binding.handlePopRoute();
      await tester.pump(const Duration(milliseconds: 700));
      await tap(words().actionStop);
      await shot('stop');
      await tap(words().actionStop, last: true);
      await until(find.text(words().actionStartServer), seconds: 60);
      await tester.binding.handlePopRoute();
      await tester.pump(const Duration(milliseconds: 700));

      // 关闭应用再打开，局域网登录从安全存储恢复，密码没有落盘。
      await close();
      expect((await vault.all()).values.join(), isNot(contains(password)));
      fleet = await open();
      await until(find.text('生存服'));
      await fleet.disconnect(fleet.hosts.single, forget: true);
      await close();
      fleet = await open();
    }

    await tap(words().hostCloud);
    await tap(words().methodHttps);
    await type(0, 'https://$host:$tls');
    await tap(words().actionContinue);
    await type(0, password);
    await tap(words().connect);
    await until(find.text(words().verifyTitle));
    await shot('verify');
    await tap(words().verifySame);
    await until(find.text('生存服'));
    await close();
    fleet = await open();
    await until(find.text('生存服'));
    await fleet.disconnect(fleet.hosts.single, forget: true);
    await close();

    // SSH 默认不保存。打开开关后，重新打开应用用保存的密码重连。
    fleet = await open();
    await tap(words().hostCloud);
    await tap(words().methodSsh);
    await type(0, host);
    await type(1, '$ssh');
    await type(2, 'ops');
    await shot('ssh');
    await tap(words().actionContinue);
    await type(0, password);
    await tap(words().connectRemember);
    await shot('sshauth');
    await tap(words().connect);
    await until(find.text(words().verifyTitle));
    await tap(words().verifySame);
    await until(find.text('生存服'));
    expect((await vault.all()).keys, hasLength(2));
    await close();
    fleet = await open();
    await until(find.text('生存服'));
    await fleet.disconnect(fleet.hosts.single, forget: true);
    expect((await vault.all()).keys, hasLength(1));
    await close();
    await _Vault._storage.delete(key: _Vault._key);
  }, timeout: const Timeout(Duration(minutes: 6)));
}
