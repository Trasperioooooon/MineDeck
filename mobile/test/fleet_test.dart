import 'dart:async';
import 'dart:convert';

import 'package:flutter_test/flutter_test.dart';
import 'package:minedeck_mobile/src/bridge.dart';
import 'package:minedeck_mobile/src/fleet.dart';
import 'package:minedeck_mobile/src/models.dart';
import 'support.dart';

void main() {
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
