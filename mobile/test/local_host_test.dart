import 'dart:async';
import 'dart:convert';

import 'package:flutter/cupertino.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:minedeck_mobile/src/app.dart';
import 'package:minedeck_mobile/src/bridge.dart';
import 'package:minedeck_mobile/src/fleet.dart';
import 'package:minedeck_mobile/src/local_host.dart';
import 'package:minedeck_mobile/src/words.dart';

import 'support.dart';

const _channel = MethodChannel('cn.minedeck.mobile/host');
final _sampleAddress = '${[10, 0, 2, 15].join('.')}:25565';

class _Phone {
  final state = <String, dynamic>{
    'available': true,
    'phase': 'new',
    'wifi': true,
    'vivo': true,
    'heap': 2,
    'version': '1.21.11',
    'agreed': false,
    'name': '口袋小镇',
    'revision': 0,
    'run': 0,
    'lines': <String>[],
    'capacity': 4,
  };
  final calls = <MethodCall>[];
  Completer<void>? packWait;
  Completer<Json>? readWait;
  String outcome = 'ok';

  void running() => state.addAll({
    'agreed': true,
    'phase': 'running',
    'world': true,
    'address': _sampleAddress,
    'online': 1,
    'run': 1,
    'revision': 2,
    'lines': ['line', 'line'],
  });

  Future<Object?> handle(MethodCall call) async {
    if (call.method == 'status') {
      if (readWait case final pending?) {
        readWait = null;
        return pending.future;
      }
      return {...state};
    }
    calls.add(call);
    final args = call.arguments as Map?;
    switch (call.method) {
      case 'start':
        running();
        state['heap'] = args!['heap'];
        state['name'] = args['name'] ?? state['name'];
      case 'confirmed':
        state['confirmed'] = args!['value'];
      case 'memory':
        state['heap'] = args!['heap'];
      case 'pack':
        state['exportStep'] = 'packing';
        await packWait?.future;
        state.addAll({'phase': 'stopped', 'address': '', 'exportStep': '', 'packed': true});
        if (outcome == 'saveFailed') {
          state.addAll({'exportError': 'save', 'packed': false});
          throw PlatformException(code: 'save');
        }
      case 'save':
        if (outcome == 'cancel') {
          state['exportError'] = 'cancelled';
          return false;
        }
        if (outcome == 'writeFailed') {
          state['exportError'] = 'destination';
          throw PlatformException(code: 'destination');
        }
        state.addAll({'packed': false, 'exportError': '', 'lastExport': 'world.zip', 'lastSize': 1536});
        return true;
      case 'command':
        return true;
      case 'players':
        return {
          'online': ['Mica'],
          'whitelist': [
            {'name': 'StoneCat'},
          ],
          'whitelistOn': false,
        };
      case 'stop':
        state.addAll({'phase': 'stopped', 'online': 0, 'address': ''});
    }
    return null;
  }
}

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();
  late _Phone phone;
  late LocalHost host;
  setUp(() {
    phone = _Phone();
    TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger.setMockMethodCallHandler(
      _channel,
      phone.handle,
    );
    host = LocalHost();
  });
  tearDown(() {
    TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger.setMockMethodCallHandler(
      _channel,
      null,
    );
  });

  Future<Fleet> mount(
    WidgetTester tester, {
    String language = 'zh',
    bool large = false,
    bool remote = false,
  }) async {
    tester.view.devicePixelRatio = 1;
    tester.view.physicalSize = large ? const Size(320, 680) : const Size(390, 844);
    addTearDown(tester.view.reset);
    final fleet = Fleet(
      FixtureBridge(),
      MemoryVault(language: language, large: large, hosts: remote),
      local: host,
    );
    await tester.pumpWidget(MineDeckApp(fleet: fleet, observeNetwork: false));
    await tester.pumpAndSettle();
    return fleet;
  }

  Future<void> tap(WidgetTester tester, String label) async {
    final item = find.text(label);
    if (item.evaluate().isEmpty) {
      await tester.scrollUntilVisible(item, 165, scrollable: find.byType(Scrollable).last, maxScrolls: 12);
    }
    await tester.ensureVisible(item.first);
    await tester.pumpAndSettle();
    await tester.tap(item.first);
    await tester.pumpAndSettle();
  }

  Future<void> end(WidgetTester tester) async {
    await tester.pumpWidget(const SizedBox.shrink());
    await tester.pump(const Duration(milliseconds: 400));
  }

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
    expect(m.addresses.forGame(m.profile, host.game)?.value, _sampleAddress);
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
    expect(vault.value, isNot(contains(_sampleAddress)));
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
    phone.state['address'] = _sampleAddress;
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

  // 档位由原生层按设备内存给出，依次对应 4 GB、6 GB 和 16 GB 的手机。
  for (final heaps in [
    [1],
    [1, 2],
    [1, 2, 3, 4, 6],
  ]) {
    testWidgets('内存档位为 $heaps 的手机按档位开服', (tester) async {
      phone.state.addAll({'heap': heaps.length > 1 ? 2 : 1, 'heaps': heaps});
      await mount(tester);
      await tester.tap(find.text('用这台手机开服'));
      await tester.pumpAndSettle();
      for (final gb in [1, 2, 3, 4, 6, 8]) {
        expect(find.text('$gb GB'), heaps.contains(gb) ? findsOneWidget : findsNothing);
      }
      if (heaps.length > 1) await tester.tap(find.text('${heaps.last} GB'));
      await tester.pumpAndSettle();
      await tester.ensureVisible(find.byType(CupertinoSwitch));
      await tester.tap(find.byType(CupertinoSwitch));
      await tester.pumpAndSettle();
      await tester.ensureVisible(find.text('一键开服'));
      await tester.tap(find.text('一键开服'));
      await tester.pumpAndSettle();
      expect((phone.calls.firstWhere((c) => c.method == 'start').arguments as Map)['heap'], heaps.last);
      await tester.pumpWidget(const SizedBox.shrink());
      await tester.pump(const Duration(seconds: 2));
    });
  }

  testWidgets('下载服务端时可以取消', (tester) async {
    phone.state.addAll({'agreed': true, 'phase': 'downloading', 'progress': 30});
    await mount(tester);
    // 下载进度一直在转，不能等动画停下，只等页面和弹层进场。
    for (final label in ['口袋小镇', '停止', '停止服务器']) {
      await tester.tap(find.text(label).last);
      await tester.pump();
      await tester.pump(const Duration(milliseconds: 600));
    }
    expect(phone.calls.map((c) => c.method), contains('stop'));
    await tester.pumpWidget(const SizedBox.shrink());
    await tester.pump(const Duration(seconds: 2));
  });

  testWidgets('软键盘改变日志高度后继续跟随新行，向上浏览时不跳到底部', (tester) async {
    phone.running();
    final lines = List.generate(70, (i) => 'Server event $i');
    phone.state.addAll({'revision': lines.length, 'lines': lines});
    await mount(tester);
    await tap(tester, '口袋小镇');
    await tap(tester, '控制台');
    final log = find.byType(ListView);
    final scroll = tester.widget<ListView>(log).controller!;
    expect(scroll.position.extentAfter, lessThan(2));
    tester.view.viewInsets = const FakeViewPadding(bottom: 300);
    await tester.pumpAndSettle();
    expect(scroll.position.extentAfter, lessThan(2));
    tester.view.resetViewInsets();
    await tester.pumpAndSettle();
    lines.add('new event');
    phone.state['revision'] = lines.length;
    await host.refresh();
    await tester.pumpAndSettle();
    expect(scroll.position.extentAfter, lessThan(2));
    await tester.drag(log, const Offset(0, 315));
    await tester.pumpAndSettle();
    expect(scroll.position.extentAfter, greaterThan(80));
    final offset = scroll.offset;
    lines.add('later');
    phone.state['revision'] = lines.length;
    await host.refresh();
    await tester.pumpAndSettle();
    expect(scroll.offset, closeTo(offset, 1));
    await end(tester);
  });

  testWidgets('不支持的设备只显示管理功能', (tester) async {
    phone.state['available'] = false;
    await mount(tester);
    expect(find.text('用这台手机开服'), findsNothing);
    expect(find.text('连接云服务器'), findsOneWidget);
    await tap(tester, '开服机');
    expect(find.text('用这台手机开服'), findsNothing);
    await end(tester);
  });

  testWidgets('首次开服、耗电指引、手动确认和同意后提交，创建后收起重复入口', (tester) async {
    await mount(tester);
    await tap(tester, '用这台手机开服');
    await tap(tester, '一键开服');
    expect(find.text('请先阅读并同意 Minecraft EULA。'), findsOneWidget);
    expect(phone.calls, isEmpty);
    await tap(tester, '同意 Minecraft EULA');
    expect(phone.calls.single.method, 'terms');
    expect(tester.widget<CupertinoSwitch>(find.byType(CupertinoSwitch)).value, isFalse);
    await tap(tester, '3 GB');
    await tap(tester, '后台运行');
    await tap(tester, '找不到这些选项');
    expect(find.text('Android 设置步骤'), findsOneWidget);
    await tap(tester, '暂不设置');
    await tap(tester, '后台运行');
    await tap(tester, '前往系统设置');
    expect(host.confirmed, isFalse);
    await tap(tester, '我已设置');
    expect(host.confirmed, isTrue);
    await tester.tap(find.byType(CupertinoSwitch));
    await tester.pumpAndSettle();
    await tap(tester, '一键开服');
    expect(phone.calls.last.method, 'start');
    expect(phone.calls.last.arguments, {'agreed': true, 'heap': 3, 'name': '口袋小镇'});
    expect(find.text(_sampleAddress), findsOneWidget);
    await tap(tester, '开服机');
    expect(find.text('用这台手机开服'), findsNothing);
    expect(find.text('这台手机'), findsOneWidget);
    await end(tester);
  });

  testWidgets('本机存档确认可取消，取消系统保存后重选，成功后保持停服或手动重开', (tester) async {
    phone.running();
    await mount(tester);
    await tap(tester, '口袋小镇');
    await tap(tester, '存档');
    await tap(tester, '导出存档');
    expect(find.textContaining('将断开 1 名玩家'), findsOneWidget);
    await tap(tester, '取消');
    expect(phone.calls, isEmpty);
    phone.outcome = 'cancel';
    await tap(tester, '导出存档');
    await tap(tester, '停服并导出');
    expect(phone.calls.first.arguments, {'stop': true, 'run': 1});
    expect(find.textContaining('已取消保存'), findsOneWidget);
    phone.outcome = 'ok';
    await tap(tester, '重新选择位置');
    expect(find.text('存档已导出'), findsOneWidget);
    expect(find.text('1.5 KiB'), findsOneWidget);
    await tap(tester, '保持停服');
    expect(host.stopped, isTrue);
    await tap(tester, '存档');
    await tap(tester, 'world.zip');
    await tap(tester, '重新开服');
    expect(phone.calls.map((e) => e.method), ['pack', 'save', 'save', 'start']);
    expect(host.running, isTrue);
    await end(tester);
  });

  for (final language in languages.keys) {
    testWidgets('$language · 本机开服和后台设置支持窄屏大字', (tester) async {
      final i = const ['en', 'ja', 'ko', 'de', 'fr'].indexOf(language);
      String text(String key) => i < 0 ? key : translations[key]![i];
      await mount(tester, language: language, large: true);
      await tap(tester, text('用这台手机开服'));
      await tap(tester, text('后台运行'));
      await tap(tester, text('暂不设置'));
      expect(tester.takeException(), isNull);
      await end(tester);
    });

    testWidgets('$language · 本机存档与导出结果支持窄屏大字和横屏', (tester) async {
      final i = const ['en', 'ja', 'ko', 'de', 'fr'].indexOf(language);
      String text(String key) => i < 0 ? key : translations[key]![i];
      phone.running();
      phone.state.addAll({'phase': 'stopped', 'address': '', 'error': 'interrupted'});
      await mount(tester, language: language, large: true, remote: true);
      await tap(tester, '口袋小镇');
      expect(find.text(text('上次开服意外中断')), findsOneWidget);
      await tap(tester, text('存档'));
      await tap(tester, text('导出存档'));
      expect(find.text(text('存档已导出')), findsOneWidget);
      tester.view.physicalSize = const Size(812, 375);
      await tester.pumpAndSettle();
      await tap(tester, text('保持停服'));
      expect(host.stopped, isTrue);
      expect(tester.takeException(), isNull);
      await end(tester);
    });
  }
}
