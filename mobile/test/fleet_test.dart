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

  test('已保存明文会话换网时先关闭旧句柄，再用新句柄恢复，不发送注销', () async {
    final m = Machine(lan);
    await fleet.connect(m, {'password': 'temporary'});
    bridge.calls.clear();
    bridge.heldOp = 'close';
    final closing = bridge.hold = Completer();
    final old = m.generation;
    fleet.networkChanged();
    expect(m.ready, isFalse);
    expect(m.generation, greaterThan(old));
    await Future<void>.delayed(Duration.zero);
    expect(bridge.calls.single['op'], 'close');
    closing.complete();
    await Future<void>.delayed(Duration.zero);
    expect(bridge.calls.map((c) => c['op']), ['close', 'new', 'open', 'instances', 'addresses']);
    expect(bridge.calls.first['id'], 1);
    final restored = bridge.calls[2];
    expect(restored['id'], 2);
    final params = restored['connection'] as Json;
    expect(params['session'], 'fixture-1');
    expect(params['keep'], isTrue);
    expect(params['cleartext'], isTrue);
    expect(params, isNot(contains('password')));
    expect(m.ready, isTrue);
  });

  test('后台换网时立即关闭，回前台后发现会话失效即清除', () async {
    final m = Machine(lan);
    await fleet.connect(m, {});
    fleet.setForeground(false);
    bridge.calls.clear();
    fleet.networkChanged();
    expect(bridge.calls.single['op'], 'close');
    expect(m.phase, Phase.offline);
    bridge.failures['open'] = 'expired';
    fleet.setForeground(true);
    await Future<void>.delayed(Duration.zero);
    expect(m.phase, Phase.signIn);
    expect(vault.value, isNot(contains('fixture-1')));
    expect(await fleet.reconnect(m), isFalse);
  });

  test('换网打断正在恢复的明文会话，迟到的结果不能替换新连接', () async {
    final m = Machine(lan);
    await fleet.connect(m, {});
    bridge.heldOp = 'open';
    final late = bridge.hold = Completer();
    fleet.networkChanged();
    await Future<void>.delayed(Duration.zero);
    bridge.heldOp = null;
    fleet.networkChanged();
    await Future<void>.delayed(Duration.zero);
    late.complete(<String, dynamic>{'session': 'stale'});
    await Future<void>.delayed(Duration.zero);
    expect(m.ready, isTrue);
    expect(m.profile.session, 'fixture-3');
    expect(bridge.calls.where((c) => c['op'] == 'logout'), isEmpty);
    expect(bridge.calls.where((c) => c['id'] == 2 && c['op'] == 'instances'), isEmpty);
  });

  test('编辑关闭保存后 HTTPS 会话立即清除，重启不恢复', () async {
    final m = Machine(remote);
    await fleet.connect(m, {});
    final changed = Profile.fromJson({...m.profile.toJson(), 'keep': false});
    await fleet.connect(Machine(changed), {'password': 'temporary'}, replacing: m);
    expect(m.ready, isTrue);
    expect(m.profile.session, isNull);
    expect(vault.value, isNot(contains('fixture-')));
    final next = Fleet(FixtureBridge(), vault);
    addTearDown(next.dispose);
    await next.initialize();
    expect(next.hosts.single.connecting, isFalse);
    expect(await next.reconnect(next.hosts.single), isFalse);
  });

  final savedSsh = Profile.fromJson({...ssh.toJson(), 'keep': true});
  const login = {'password': 'temporary', 'localURL': 'private'};

  test('SSH 私钥与口令独立保存，改设置不读写私钥，重启时仅用于对应目标', () async {
    final profile = Profile.fromJson({...savedSsh.toJson(), 'keyAuth': true});
    const key = {'key': 'sample-key', 'passphrase': 'sample-phrase', 'localURL': 'sample-url'};
    await fleet.connect(Machine(profile), key);
    fleet.large = true;
    await fleet.persist();
    expect(vault.secretReads, 0);
    expect(vault.secretWrites, 1);
    for (final text in key.values) {
      expect(vault.value, isNot(contains(text)));
      expect(vault.secrets[profile.id], contains(text));
    }
    final fresh = FixtureBridge();
    final next = Fleet(fresh, vault);
    addTearDown(next.dispose);
    await next.initialize();
    await Future<void>.delayed(Duration.zero);
    expect(next.hosts.single.ready, isTrue);
    final open = fresh.calls.singleWhere((c) => c['op'] == 'open')['connection'] as Json;
    for (final entry in key.entries) {
      expect(open[entry.key], entry.value);
    }
    expect(open, isNot(contains('password')));
    expect(vault.secretWrites, 1);
    expect(vault.secretReads, 1);
    final state = jsonDecode(vault.value!) as Json;
    state['hosts'][0]['address'] = 'other.example';
    vault.value = jsonEncode(state);
    final other = FixtureBridge();
    final mismatched = Fleet(other, vault);
    addTearDown(mismatched.dispose);
    await mismatched.initialize();
    await Future<void>.delayed(Duration.zero);
    expect(other.calls, isEmpty);
    expect(mismatched.hosts.single.phase, Phase.signIn);
  });

  for (final forget in [true, false]) {
    test('主动断开或移除时删除 SSH 机密，移除=$forget', () async {
      final m = Machine(savedSsh);
      await fleet.connect(m, login);
      expect(vault.secrets, contains(savedSsh.id));
      await fleet.disconnect(m, forget: forget);
      expect(vault.secrets, isEmpty);
      expect(fleet.hosts.isEmpty, forget);
      expect(bridge.calls.where((c) => c['op'] == 'logout'), isEmpty);
      expect(await fleet.reconnect(m), isFalse);
    });
  }

  test('SSH 编辑失败保留凭据和原连接，成功关闭保存后删除', () async {
    final m = Machine(savedSsh);
    await fleet.connect(m, login);
    final original = vault.secrets[savedSsh.id];
    bridge.failures['open'] = 'sshAuth';
    await expectLater(
      fleet.connect(Machine(ssh), {'password': 'other'}, replacing: m),
      throwsA(isA<DeckError>()),
    );
    expect(vault.secrets[savedSsh.id], original);
    expect(m.ready, isTrue);
    expect(m.profile.keep, isTrue);
    bridge.failures.clear();
    await fleet.connect(Machine(ssh), login, replacing: m);
    expect(m.profile.keep, isFalse);
    expect(vault.secrets, isEmpty);
  });

  test('SSH 机密读失败不以空内容覆盖，解锁后重试', () async {
    final m = Machine(savedSsh);
    await fleet.connect(m, login);
    final original = vault.secrets[savedSsh.id];
    vault.secretsLocked = true;
    await fleet.disconnect(m, error: const DeckError('expired'));
    await fleet.resumeSession(m);
    expect(fleet.storageFailed, isTrue);
    await fleet.persist();
    expect(fleet.storageFailed, isTrue);
    expect(vault.secrets[savedSsh.id], original);
    expect(bridge.issued, 1);
    vault.secretsLocked = false;
    await fleet.retryStorage();
    expect(fleet.storageFailed, isFalse);
    expect(m.ready, isTrue);
    expect(vault.secretWrites, 1);
  });

  test('安全存储暂时读不出来时按断线处理，解锁后点重新连接或重启应用都能恢复', () async {
    final m = Machine(savedSsh);
    await fleet.connect(m, login);
    vault.secretsLocked = true;
    await fleet.disconnect(m, error: const DeckError('expired'));
    await fleet.resumeSession(m);
    expect(m.phase, Phase.offline);
    fleet.theme = 'dark';
    await fleet.persist();
    expect(vault.value, isNot(contains('loginRequired')));
    vault.secretsLocked = false;
    final next = Fleet(FixtureBridge(), vault);
    await next.initialize();
    await Future<void>.delayed(const Duration(milliseconds: 10));
    expect(next.hosts.single.ready, isTrue);
    next.dispose();
    expect(await fleet.reconnect(m), isTrue);
    expect(m.ready, isTrue);
  });

  test('记录写完之后登录才算完成', () async {
    final writing = vault.writing = Completer<void>();
    var done = false;
    final login1 = fleet.connect(Machine(savedSsh), login, waitForRefresh: false).then((_) => done = true);
    await Future<void>.delayed(const Duration(milliseconds: 10));
    expect(done, isFalse);
    writing.complete();
    await login1;
    expect(jsonDecode(vault.value!)['hosts'], hasLength(1));
  });

  test('保存的凭据与记录对不上时不使用，重新登录后以新的为准', () async {
    final m = Machine(savedSsh);
    await fleet.connect(m, login);
    // 两次写入之间应用被结束，凭据已经是新地址的，记录还是旧的。
    vault.secrets[savedSsh.id] = vault.secrets[savedSsh.id]!.replaceFirst(savedSsh.address, 'other.example');
    final next = Fleet(bridge, vault);
    await next.initialize();
    await Future<void>.delayed(const Duration(milliseconds: 10));
    final old = next.hosts.single;
    expect(old.phase, Phase.signIn);
    expect(bridge.calls.where((c) => c['op'] == 'open'), hasLength(1));
    await next.connect(
      Machine(Profile.fromJson({...savedSsh.toJson(), 'keep': false})),
      login,
      replacing: old,
    );
    expect(vault.secrets, isEmpty);
    next.dispose();
  });

  test('本机记录没有清掉时，不说成只有远端注销失败', () async {
    Matcher code(String value) => throwsA(isA<DeckError>().having((e) => e.code, 'code', value));
    final saved = MemoryVault(hosts: true);
    final next = Fleet(FixtureBridge()..failure = 'unreachable', saved);
    await next.initialize();
    await Future<void>.delayed(const Duration(milliseconds: 10));
    final [first, second] = [...next.hosts];
    expect(first.profile.session, isNotNull);
    saved.locked = true;
    await expectLater(next.disconnect(first), code('storage'));
    expect(jsonDecode(saved.value!)['hosts'].first['session'], isNotNull);
    saved.locked = false;
    await expectLater(next.disconnect(second), code('logoutFailed'));
    expect(saved.value, isNot(contains('session')));
    next.dispose();
  });

  test('关闭保存登录时旧凭据没有删掉，连接照常可用，结果如实返回', () async {
    final m = Machine(savedSsh);
    expect(await fleet.connect(m, login), isTrue);
    vault.secretsLocked = true;
    final once = Machine(Profile.fromJson({...savedSsh.toJson(), 'keep': false}));
    expect(await fleet.connect(once, login, replacing: m), isFalse);
    expect(m.ready, isTrue);
    expect(vault.secrets, isNotEmpty);
    vault.secretsLocked = false;
    await fleet.retryStorage();
    expect(vault.secrets, isEmpty);
    expect(jsonDecode(vault.value!)['hosts'].single['keep'], isNot(true));
  });

  test('保存新凭据时，后台按旧记录重试不会把它删掉', () async {
    final m = Machine(savedSsh);
    await fleet.connect(m, login);
    await fleet.disconnect(m, error: const DeckError('expired'));
    final moved = Profile.fromJson({...savedSsh.toJson(), 'address': 'moved.example'});
    final storing = vault.writingSecret = Completer<void>();
    final saving = fleet.connect(Machine(moved), login, replacing: m);
    await Future<void>.delayed(Duration.zero);
    final retry = fleet.resumeSession(m); // 轮询恰好在这时按旧记录重试
    storing.complete();
    await Future.wait([saving, retry]);
    await fleet.persist();
    expect(vault.secrets[savedSsh.id], contains('moved.example'));
    expect(m.profile.address, 'moved.example');
  });

  test('SSH 机密写入失败不替换原连接，删除失败后可重试', () async {
    final m = Machine(savedSsh);
    await fleet.connect(m, login);
    vault.failSecretWrite = true;
    await expectLater(
      fleet.connect(Machine(savedSsh), {'password': 'other'}, replacing: m),
      throwsA(isA<DeckError>().having((e) => e.code, 'code', 'storage')),
    );
    expect(fleet.storageFailed, isTrue);
    expect(m.ready, isTrue);
    expect(vault.secrets[savedSsh.id], contains(login['password']));
    vault.failSecretWrite = false;
    vault.secretsLocked = true;
    await expectLater(
      fleet.disconnect(m, forget: true),
      throwsA(isA<DeckError>().having((e) => e.code, 'code', 'storage')),
    );
    expect(fleet.storageFailed, isTrue);
    vault.secretsLocked = false;
    await fleet.retryStorage();
    expect(fleet.storageFailed, isFalse);
    expect(vault.secrets, isEmpty);
    expect(jsonDecode(vault.value!)['hosts'], isEmpty);
  });

  test('编辑时在机密写入期间返回，迟到的写入完成后还原原凭据', () async {
    final m = Machine(savedSsh);
    await fleet.connect(m, login);
    final original = vault.secrets[savedSsh.id];
    final before = m.generation;
    final draft = Machine(savedSsh);
    final pending = vault.writingSecret = Completer<void>();
    final updating = fleet.connect(draft, {'password': 'other'}, replacing: m);
    await Future<void>.delayed(Duration.zero);
    expect(vault.secretWrites, 2);
    fleet.cancelAttempt(draft);
    pending.complete();
    await expectLater(updating, throwsA(isA<DeckError>()));
    expect(vault.secrets[savedSsh.id], original);
    expect(m.generation, before);
    expect(m.ready, isTrue);
  });

  test('刷新时保留已有服务器的次序，新增服务器追加到末尾', () async {
    final m = Machine(lan);
    await fleet.connect(m, {});
    final previous = m.servers.map((g) => g.name).toList();
    bridge.records[1] = [gameRow('新增'), ...bridge.records[1]!.reversed];
    await fleet.refresh(m);
    expect(m.servers.map((g) => g.name), [...previous, '新增']);
  });

  test('凭据按开服机隔离。直连默认保存会话，列表不写入密码、私钥和本机管理地址', () async {
    for (final p in [lan, remote, ssh]) {
      await fleet.connect(Machine(p), {'password': 'temporary', 'key': 'fixture', 'localURL': 'private'});
    }
    final snapshot = jsonDecode(vault.value!) as Json;
    final hosts = snapshot['hosts'] as List;
    expect(hosts[0]['session'], 'fixture-1');
    expect(hosts[1]['session'], 'fixture-2');
    expect(hosts[2], isNot(contains('session')));
    expect(vault.value!, isNot(contains('temporary')));
    expect(vault.value!, isNot(contains('private')));
    expect(hosts[2], isNot(contains('key')));
    expect(hosts[0], isNot(contains('cleartext')));
    expect(vault.secrets, isEmpty);
    await fleet.disconnect(fleet.hosts[1]);
    expect(vault.value!, isNot(contains('fixture-2')));
    expect(bridge.calls.where((e) => e['op'] == 'logout').single['id'], 2);
  });
  test('关闭保存后换网丢弃局域网明文会话，不向新网络发送登出请求', () async {
    final machine = Machine(Profile.fromJson({...lan.toJson(), 'keep': false}));
    await fleet.connect(machine, {});
    expect(vault.value, isNot(contains('fixture-1')));
    fleet.networkChanged();
    expect(machine.ready, isFalse);
    expect(machine.error?.code, 'networkChanged');
    await expectLater(fleet.perform(machine, '松林生存服', 'start'), throwsA(isA<DeckError>()));
    expect(bridge.calls.where((e) => ['start', 'logout'].contains(e['op'])), isEmpty);
    expect(bridge.issued, 1);
    expect(await fleet.reconnect(machine), isFalse);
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
    // 保留断开前的列表，由界面按状态未知显示。迟到的结果不进来。
    expect(m.servers.map((g) => g.name), isNot(contains('late')));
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
    final busy = m.pending.containsKey('松林生存服');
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
  const ssh = Profile(
    id: 'ssh',
    name: 'ssh',
    mode: Access.ssh,
    address: 'cloud.example',
    pin: 'SHA256:sample',
    user: 'demo',
    keep: true,
  );

  testWidgets('SSH 通道中断后使用保存的凭据重建，网络故障按轮询退避', (tester) async {
    final bridge = FixtureBridge();
    final vault = MemoryVault();
    final fleet = Fleet(bridge, vault);
    await fleet.initialize();
    final m = Machine(ssh);
    await fleet.connect(m, {'password': 'sample-password', 'localURL': 'sample-url'});
    bridge.failures['instances'] = 'expired';
    await tester.pump(const Duration(seconds: 4));
    expect(m.phase, Phase.offline);
    expect(m.canRefresh, isFalse);
    bridge.failures.clear();
    bridge.failures['open'] = 'unreachable';
    await tester.pump(const Duration(seconds: 4));
    expect(bridge.issued, 2);
    expect(m.phase, Phase.offline);
    bridge.failures.clear();
    await tester.pump(const Duration(seconds: 4));
    expect(bridge.issued, 2);
    await tester.pump(const Duration(seconds: 4));
    expect(m.ready, isTrue);
    expect(bridge.issued, 3);
    final last = bridge.calls.lastWhere((c) => c['op'] == 'open')['connection'];
    expect(last['password'], 'sample-password');
    expect(last['localURL'], 'sample-url');
    expect(last['pin'], ssh.pin);
    expect(vault.secretWrites, 1);
    fleet.dispose();
  });

  // 开服机换了地址，用户在编辑页提交时，原记录仍在后台按旧地址重试。
  testWidgets('编辑断线的开服机时，后台重试不打断正在提交的连接', (tester) async {
    final bridge = FixtureBridge();
    final fleet = Fleet(bridge, MemoryVault());
    await fleet.initialize();
    final m = Machine(ssh);
    await fleet.connect(m, {'password': 'temporary'});
    await fleet.disconnect(m, error: const DeckError('expired'));
    expect(m.phase, Phase.offline);
    bridge.heldOp = 'open';
    final held = bridge.hold = Completer();
    final draft = Machine(
      const Profile(
        id: 'ssh',
        name: 'ssh',
        mode: Access.ssh,
        address: 'moved.example',
        pin: 'SHA256:other',
        user: 'demo',
        keep: true,
      ),
    );
    final saving = fleet.connect(draft, {'password': 'temporary'}, replacing: m, waitForRefresh: false);
    await tester.pump(const Duration(seconds: 8));
    bridge.heldOp = null;
    held.complete({'session': null});
    await saving;
    for (var i = 0; i < 3; i++) {
      await tester.pump(const Duration(milliseconds: 100)); // 认证之后还要写入记录、读取列表
    }
    expect(fleet.hosts.single.profile.address, 'moved.example');
    expect(m.ready, isTrue);
    fleet.dispose();
  });

  // 同一个私网地址在别的网络里可能是打印机或路由器，回到原来的网络后应当自己恢复。
  for (final reason in ['notMineDeck', 'loginDisabled', 'redirect']) {
    testWidgets('恢复直连会话时返回 $reason，保留会话并继续重试', (tester) async {
      final bridge = FixtureBridge();
      final vault = MemoryVault(hosts: true);
      bridge.failures['open'] = reason;
      final fleet = Fleet(bridge, vault);
      await fleet.initialize();
      await tester.pump();
      expect(fleet.hosts.first.phase, Phase.offline);
      expect(fleet.hosts.first.error?.code, reason);
      bridge.failures.clear();
      await tester.pump(const Duration(seconds: 4));
      await tester.pump(const Duration(seconds: 4));
      expect(fleet.hosts.first.ready, isTrue);
      fleet.dispose();
    });
  }

  for (final reason in [
    'sshAuth',
    'badKey',
    'passphrase',
    'badPassword',
    'needURL',
    'noForward',
    'rateLimit',
    'pinChanged',
  ]) {
    testWidgets('SSH 恢复返回 $reason 后不再尝试，换网与重启也不重试', (tester) async {
      final bridge = FixtureBridge();
      final vault = MemoryVault();
      final fleet = Fleet(bridge, vault);
      await fleet.initialize();
      final m = Machine(ssh);
      await fleet.connect(m, {'password': 'temporary'});
      await fleet.disconnect(m, error: const DeckError('expired'));
      bridge.failures['open'] = reason;
      await tester.pump(const Duration(seconds: 4));
      expect(m.phase, Phase.signIn);
      expect(m.error?.code, reason);
      fleet.networkChanged();
      fleet.setForeground(false);
      fleet.setForeground(true);
      await tester.pump(const Duration(minutes: 3));
      expect(await fleet.reconnect(m), isFalse);
      expect(bridge.issued, 2);
      expect(vault.secretWrites, 1);
      fleet.dispose();
      final next = Fleet(bridge, vault);
      await next.initialize();
      await tester.pump(const Duration(seconds: 20));
      expect(bridge.issued, 2);
      expect(next.hosts.single.phase, Phase.signIn);
      next.dispose();
    });
  }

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
