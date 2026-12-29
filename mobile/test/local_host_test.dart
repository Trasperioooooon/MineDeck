import 'dart:async';
import 'dart:convert';

import 'package:flutter_test/flutter_test.dart';
import 'package:minedeck_mobile/src/bridge.dart';
import 'package:minedeck_mobile/src/fleet.dart';
import 'package:minedeck_mobile/src/local_host.dart';

import 'phone.dart';
import 'support.dart';

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();
  late PhoneFixture phone;
  late LocalHost host;
  setUp(() {
    phone = plugPhone();
    host = LocalHost();
  });

  test('本机与同名远程服按来源分离，写操作、日志与凭据不串用', () async {
    phone.running();
    final bridge = FixtureBridge();
    final vault = MemoryVault(hosts: true);
    phone.state['name'] = '松林生存服';
    final fleet = Fleet(bridge, vault, local: host);
    addTearDown(fleet.dispose);
    await fleet.initialize();
    await Future<void>.delayed(Duration.zero);
    expect(fleet.hosts.length, 2);
    expect(fleet.visibleHosts.length, 3);
    final m = fleet.phone!;
    expect(m.addresses.forGame(m.profile, host.game)?.value, sampleAddress);
    await fleet.perform(m, host.name, 'command', value: 'list');
    expect(bridge.commands, isEmpty);
    expect(phone.calls.last.method, 'command');
    final p = await fleet.players(m, host.name);
    expect(p.online, ['Mica']);
    expect(p.whitelist, ['StoneCat']);
    final lines = <String>[];
    final sub = fleet.console(m, host.name).listen(lines.addAll);
    await Future<void>.delayed(Duration.zero);
    phone.state.addAll({
      'revision': 3,
      'lines': ['line', 'line', 'line'],
    });
    await host.refresh();
    await host.refresh();
    await Future<void>.delayed(Duration.zero);
    expect(lines, ['line', 'line', 'line']);
    await sub.cancel();
    await fleet.persist();
    expect((jsonDecode(vault.value!)['hosts'] as List).length, 2);
    expect(vault.value, isNot(contains(sampleAddress)));
  });

  test('没有同意或没有 Wi-Fi 时，不调用启动方法', () async {
    addTearDown(host.dispose);
    await host.refresh();
    await expectLater(host.create('world', 2, agreed: false), throwsA(isA<DeckError>()));
    phone.state['wifi'] = false;
    await host.refresh();
    await expectLater(host.create('world', 2, agreed: true), throwsA(isA<DeckError>()));
    expect(phone.calls, isEmpty);
  });

  test('换网和切到后台立即撤回地址，迟到的旧状态不会让地址重新出现', () async {
    addTearDown(host.dispose);
    phone.running();
    await host.refresh();
    expect(host.ip, isNotNull);
    final pending = Completer<Json>();
    phone.readWait = pending;
    final read = host.refresh();
    final old = Json.from(phone.state);
    phone.state['address'] = '';
    host.invalidateAddress();
    expect(host.ip, isNull);
    pending.complete(old);
    await read;
    expect(host.ip, isNull);
    phone.state['address'] = sampleAddress;
    await host.refresh();
    host.setForeground(false);
    expect(host.ip, isNull);
  });

  test('导出需要当前运行编号和停服授权，等待保存时互斥，切后台不弹文件选择器', () async {
    addTearDown(host.dispose);
    phone.running();
    await host.refresh();
    await expectLater(host.exportWorld(stop: false, expectedRun: 1), throwsA(isA<DeckError>()));
    await expectLater(host.exportWorld(stop: true, expectedRun: 0), throwsA(isA<DeckError>()));
    expect(phone.calls, isEmpty);
    final wait = phone.packWait = Completer<void>();
    final first = host.exportWorld(stop: true, expectedRun: 1);
    await expectLater(host.perform('start'), throwsA(isA<DeckError>()));
    await expectLater(host.exportWorld(stop: true, expectedRun: 1), throwsA(isA<DeckError>()));
    host.setForeground(false);
    wait.complete();
    expect(await first, isFalse);
    expect(phone.calls.map((e) => e.method), ['pack']);
    expect(host.packed, isTrue);
  });

  test('保存未确认时不会打开文件选择器，写入失败后复用已经打包的文件', () async {
    addTearDown(host.dispose);
    phone.running();
    phone.outcome = 'saveFailed';
    await host.refresh();
    await expectLater(host.exportWorld(stop: true, expectedRun: 1), throwsA(isA<DeckError>()));
    expect(phone.calls.map((e) => e.method), ['pack']);
    phone.outcome = 'writeFailed';
    await expectLater(host.exportWorld(stop: false, expectedRun: 1), throwsA(isA<DeckError>()));
    expect(host.packed, isTrue);
    expect(host.lastExport, isEmpty);
    phone.outcome = 'ok';
    expect(await host.exportWorld(stop: false, expectedRun: 1), isTrue);
    expect(phone.calls.map((e) => e.method), ['pack', 'pack', 'save', 'save']);
    expect(host.lastExport, 'world.zip');
  });
}
