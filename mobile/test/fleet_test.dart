import 'dart:async';
import 'dart:convert';

import 'package:flutter_test/flutter_test.dart';
import 'package:minedeck_mobile/src/bridge.dart';
import 'package:minedeck_mobile/src/fleet.dart';
import 'package:minedeck_mobile/src/models.dart';
import 'support.dart';

void main() {
  group('断线与恢复', _recovery);

  const lan = Profile(id: 'a', name: 'lan', mode: Access.lan, address: 'http://192.168.0.8:27333');
  const remote = Profile(
    id: 'b',
    name: 'https',
    mode: Access.https,
    address: 'https://panel.example',
    pin: 'sample',
  );
  const ssh = Profile(
    id: 'c',
    name: 'ssh',
    mode: Access.ssh,
    address: 'cloud.example',
    user: 'demo',
    pin: 'ssh:test',
  );
  late Fleet fleet;
  late MemoryVault vault;
  late FixtureBridge bridge;

  setUp(() async {
    bridge = FixtureBridge();
    vault = MemoryVault();
    fleet = Fleet(bridge, vault);
    await fleet.initialize();
  });
  tearDown(() => fleet.dispose());

  test('刷新时保留已有服务器的次序，新增服务器追加到末尾', () async {
    final m = Machine(lan);
    await fleet.connect(m, {});
    final previous = m.servers.map((g) => g.name).toList();
    bridge.records[1] = [gameRow('新增'), ...bridge.records[1]!.reversed];
    await fleet.refresh(m);
    expect(m.servers.map((g) => g.name), [...previous, '新增']);
  });

  test('凭据按开服机隔离。密码、私钥、回环地址、明文会话不持久化', () async {
    for (final p in [lan, remote, ssh]) {
      await fleet.connect(Machine(p), {'password': 'temporary', 'key': 'fixture', 'localURL': 'private'});
    }
    final snapshot = jsonDecode(vault.value!) as Json;
    final hosts = snapshot['hosts'] as List;
    expect(hosts[0], isNot(contains('session')));
    expect(hosts[1]['session'], 'fixture-2');
    expect(hosts[2], isNot(contains('session')));
    expect(vault.value!, isNot(contains('temporary')));
    expect(vault.value!, isNot(contains('private')));
    expect(hosts[2], isNot(contains('key')));
    expect(hosts[0], isNot(contains('cleartext')));
    await fleet.disconnect(fleet.hosts[1]);
    expect(vault.value!, isNot(contains('fixture-2')));
    expect(bridge.calls.where((e) => e['op'] == 'logout').single['id'], 2);
  });
  test('换网后丢弃局域网明文会话，不向新网络发送登出请求', () async {
    final machine = Machine(lan);
    await fleet.connect(machine, {});
    fleet.networkChanged();
    expect(machine.ready, isFalse);
    expect(machine.error?.code, 'networkChanged');
    await expectLater(fleet.perform(machine, '松林生存服', 'start'), throwsA(isA<DeckError>()));
    expect(bridge.calls.where((e) => ['start', 'logout'].contains(e['op'])), isEmpty);
  });
  test('断开后迟到的读取不能把列表变回在线', () async {
    final m = Machine(remote);
    await fleet.connect(m, {});
    bridge.heldOp = 'instances';
    bridge.hold = Completer();
    final reading = fleet.refresh(m);
    await fleet.disconnect(m);
    bridge.hold!.complete([gameRow('late')]);
    await reading;
    expect(m.servers, isEmpty);
    expect(m.ready, isFalse);
    expect(m.canRefresh, isFalse);
  });
  test('取消正在建立的连接，迟到的结果不能重新创建开服机', () async {
    final m = Machine(remote);
    bridge.heldOp = 'open';
    bridge.hold = Completer();
    final connecting = fleet.connect(m, {});
    await Future<void>.delayed(Duration.zero);
    fleet.cancelAttempt(m);
    bridge.hold!.complete(<String, dynamic>{});
    await expectLater(connecting, throwsA(isA<DeckError>()));
    expect(fleet.hosts, isEmpty);
    expect(bridge.calls.where((e) => e['op'] == 'close'), isNotEmpty);
  });
  test('同名服务器独立操作，提交后不重复执行', () async {
    final a = Machine(lan), b = Machine(remote);
    await fleet.connect(a, {});
    await fleet.connect(b, {});
    bridge.records[2] = [gameRow('松林生存服')];
    await fleet.refresh(b);
    bridge.heldOp = 'command';
    bridge.hold = Completer();
    final first = fleet.perform(b, '松林生存服', 'command', value: 'list');
    await expectLater(fleet.perform(b, '松林生存服', 'command', value: 'list'), throwsA(isA<DeckError>()));
    bridge.hold!.complete(null);
    await first;
    expect(bridge.calls.where((e) => e['op'] == 'command').single['id'], 2);
    expect(a.pending, isEmpty);
  });
  test('旧会话失效后清除本机凭据，不影响另一台', () async {
    final a = Machine(remote), b = Machine(lan);
    await fleet.connect(a, {});
    await fleet.connect(b, {});
    bridge.failure = 'expired';
    await fleet.refresh(a);
    expect(a.phase, Phase.signIn);
    expect(a.profile.session, isNull);
    expect(b.ready, isTrue);
    expect(vault.value!, isNot(contains('fixture-1')));
  });
  test('安全存储读取失败时不覆盖旧记录', () async {
    final original = MemoryVault(hosts: true)..locked = true;
    final before = original.value;
    final f = Fleet(bridge, original);
    await f.initialize();
    expect(f.storageFailed, isTrue);
    await f.persist();
    expect(original.value, before);
    f.dispose();
  });

  test('在途的 HTTP 登录换网后不能自动完成', () async {
    final machine = Machine(lan);
    bridge.heldOp = 'open';
    bridge.hold = Completer();
    final trying = fleet.connect(machine, {'cleartext': true});
    await Future<void>.delayed(Duration.zero);
    fleet.networkChanged();
    bridge.hold!.complete(<String, dynamic>{});
    await expectLater(trying, throwsA(isA<DeckError>()));
    expect(fleet.hosts, isEmpty);
  });

  test('换连接后旧命令返回不能解除新命令的提交锁', () async {
    final m = Machine(remote);
    await fleet.connect(m, {});
    bridge.heldOp = 'command';
    final old = bridge.hold = Completer();
    final first = fleet.perform(m, '松林生存服', 'command', value: 'list');
    await fleet.connect(Machine(remote), {}, replacing: m);
    bridge.records[2] = [gameRow('松林生存服')];
    await fleet.refresh(m);
    final current = bridge.hold = Completer();
    final second = fleet.perform(m, '松林生存服', 'command', value: 'list');
    old.complete(null);
    await expectLater(first, throwsA(isA<DeckError>()));
    final busy = m.pending.contains('松林生存服');
    current.complete(null);
    await second;
    expect(busy, isTrue);
  });

  test('停止完成后不使用操作前发出的列表请求作为最终状态', () async {
    final m = Machine(remote);
    await fleet.connect(m, {});
    bridge.heldOp = 'instances';
    final old = bridge.hold = Completer();
    final poll = fleet.refresh(m);
    bridge.heldOp = null;
    final write = fleet.perform(m, '松林生存服', 'stop');
    await Future<void>.delayed(Duration.zero);
    old.complete([gameRow('松林生存服')]);
    await poll;
    await write;
    expect(m.game('松林生存服')!.stopped, isTrue);
  });
}

/// 时间由测试推进，不等真实的秒数。
void _recovery() {
  const remote = Profile(
    id: 'b',
    name: 'https',
    mode: Access.https,
    address: 'https://panel.example',
    pin: 'p',
  );

  Future<(Fleet, FixtureBridge, Machine)> connected() async {
    final bridge = FixtureBridge();
    final fleet = Fleet(bridge, MemoryVault());
    await fleet.initialize();
    final m = Machine(remote);
    await fleet.connect(m, {});
    return (fleet, bridge, m);
  }

  testWidgets('短暂断线后自动恢复，不用手动重连', (tester) async {
    final (fleet, bridge, m) = await connected();
    bridge.failure = 'unreachable';
    await tester.pump(const Duration(seconds: 5));
    expect(m.phase, Phase.offline);
    bridge.failure = null;
    await tester.pump(const Duration(seconds: 10));
    expect(m.ready, isTrue);
    expect(m.error, isNull);
    fleet.dispose();
  });

  testWidgets('长时间连不上时逐步拉长间隔，恢复后重新按正常频率刷新', (tester) async {
    final (fleet, bridge, m) = await connected();
    bridge.failure = 'unreachable';
    bridge.calls.clear();
    for (var i = 0; i < 300; i++) {
      await tester.pump(const Duration(seconds: 1));
    }
    final tries = bridge.calls.where((c) => c['op'] == 'instances').length;
    expect(tries, inInclusiveRange(5, 12));
    bridge.failure = null;
    await tester.pump(const Duration(seconds: 65));
    expect(m.ready, isTrue);
    bridge.calls.clear();
    for (var i = 0; i < 12; i++) {
      await tester.pump(const Duration(seconds: 1));
    }
    expect(bridge.calls.where((c) => c['op'] == 'instances').length, greaterThanOrEqualTo(2));
    fleet.dispose();
  });

  testWidgets('打开应用时没有网络，联网后用已存会话恢复', (tester) async {
    final bridge = FixtureBridge()..failure = 'unreachable';
    final fleet = Fleet(bridge, MemoryVault(hosts: true));
    await fleet.initialize();
    await tester.pump();
    expect(fleet.hosts.map((m) => m.phase), everyElement(Phase.offline));
    bridge.failure = null;
    fleet.networkChanged();
    await tester.pump();
    expect(fleet.hosts.map((m) => m.ready), everyElement(isTrue));
    fleet.dispose();
  });

  testWidgets('写操作超时只报告这次操作，不把开服机标成断开', (tester) async {
    final (fleet, bridge, m) = await connected();
    bridge.failures['stop'] = 'timeout';
    await expectLater(
      fleet.perform(m, m.servers.first.name, 'stop'),
      throwsA(isA<DeckError>().having((e) => e.code, 'code', 'timeout')),
    );
    expect(m.ready, isTrue);
    fleet.dispose();
  });

  // 超时和响应途中断网时，操作都可能已经在开服机上执行。
  for (final code in ['timeout', 'unreachable']) {
    testWidgets('操作结果不明（$code）时先核对状态，核对完成前不能再次提交', (tester) async {
      final (fleet, bridge, m) = await connected();
      final name = m.servers.first.name;
      bridge.failures['restart'] = code;
      bridge.heldOp = 'instances';
      final first = bridge.hold = Completer();
      Object? problem;
      unawaited(fleet.perform(m, name, 'restart').catchError((Object e) => problem = e));
      await tester.pump();
      expect(m.pending, contains(name));
      await expectLater(fleet.perform(m, name, 'restart'), throwsA(isA<DeckError>()));
      // 核对期间又刷新一次，较早的结果作废，要等后一次的结果。
      final second = bridge.hold = Completer();
      unawaited(fleet.refresh(m, forceAddresses: true));
      first.complete([gameRow(name)]);
      await tester.pump();
      expect(m.pending, contains(name));
      bridge.heldOp = null;
      second.complete([gameRow(name, status: 'starting')]);
      await tester.pump();
      expect(problem, isA<DeckError>().having((e) => e.code, 'code', code));
      expect(m.pending, isEmpty);
      expect(m.game(name)!.status, 'starting');
      fleet.dispose();
    });
  }

  testWidgets('手动刷新成功后，再次断线仍能很快恢复', (tester) async {
    final (fleet, bridge, m) = await connected();
    bridge.failure = 'unreachable';
    // 150 秒时刚好在一次失败之后，间隔已经拉长到一分钟。
    for (var i = 0; i < 150; i++) {
      await tester.pump(const Duration(seconds: 1));
    }
    bridge.failure = null;
    await fleet.refresh(m, forceAddresses: true);
    expect(m.ready, isTrue);
    bridge.failure = 'unreachable';
    await tester.pump(const Duration(seconds: 4));
    expect(m.phase, Phase.offline);
    bridge.failure = null;
    for (var i = 0; i < 12; i++) {
      await tester.pump(const Duration(seconds: 1));
    }
    expect(m.ready, isTrue);
    fleet.dispose();
  });

  testWidgets('单独一项查询连不上时，不把整台开服机标成断开', (tester) async {
    final (fleet, bridge, m) = await connected();
    bridge.failures['players'] = 'unreachable';
    await expectLater(fleet.players(m, m.servers.first.name), throwsA(isA<DeckError>()));
    await tester.pump();
    expect(m.ready, isTrue);
    fleet.dispose();
  });

  testWidgets('正在连接时换网，这次失败后马上再试', (tester) async {
    final bridge = FixtureBridge();
    final fleet = Fleet(bridge, MemoryVault(hosts: true));
    bridge.failure = 'unreachable';
    await fleet.initialize();
    await tester.pump();
    for (var i = 0; i < 200; i++) {
      await tester.pump(const Duration(seconds: 1));
    }
    bridge.failure = null;
    final m = fleet.hosts.first;
    bridge.heldOp = 'open';
    bridge.hold = Completer();
    unawaited(fleet.reconnect(m));
    await tester.pump();
    expect(m.connecting, isTrue);
    fleet.networkChanged();
    bridge.heldOp = null;
    bridge.hold!.completeError(const DeckError('unreachable'));
    await tester.pump();
    await tester.pump(const Duration(seconds: 5));
    expect(m.ready, isTrue);
    fleet.dispose();
  });

  testWidgets('重新连接先用现有通道，登录失效才要求重新填写', (tester) async {
    final bridge = FixtureBridge();
    final fleet = Fleet(bridge, MemoryVault());
    await fleet.initialize();
    final m = Machine(
      const Profile(id: 'c', name: 'ssh', mode: Access.ssh, address: 'cloud.example', user: 'demo', pin: 'k'),
    );
    await fleet.connect(m, {});
    bridge.failure = 'unreachable';
    await fleet.refresh(m);
    expect(m.phase, Phase.offline);
    bridge.failure = null;
    expect(await fleet.reconnect(m), isTrue);
    expect(m.ready, isTrue);
    bridge.failure = 'expired';
    await fleet.refresh(m);
    bridge.failure = null;
    expect(await fleet.reconnect(m), isFalse);
    expect(m.phase, Phase.signIn);
    fleet.dispose();
  });
}
