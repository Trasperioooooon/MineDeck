import 'dart:async';

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:minedeck_mobile/src/app.dart';
import 'package:minedeck_mobile/src/fleet.dart';
import 'package:minedeck_mobile/src/kit/controls.dart';
import 'package:minedeck_mobile/src/kit/skin.dart';
import 'package:minedeck_mobile/src/log.dart';
import 'package:minedeck_mobile/src/parts.dart';
import 'package:minedeck_mobile/src/screens/console.dart';
import 'package:minedeck_mobile/src/screens/server.dart';

import 'pump.dart';
import 'support.dart';

void main() {
  late FixtureBridge bridge;
  setUp(() => bridge = FixtureBridge());
  Fleet fleet({String language = 'zh', bool large = false}) =>
      Fleet(bridge, MemoryVault(hosts: true, language: language, large: large));
  Iterable<String> ops() => bridge.calls.map((c) => c['op'] as String);

  testWidgets('首页汇总运行中的服务器和在线人数', (tester) async {
    await show(tester, fleet());
    expect(find.text('2 台运行中 · 6 人在线'), findsOneWidget);
    expect(find.text('家里的电脑'), findsOneWidget);
    expect(find.text('红石试验场'), findsOneWidget);
    expect(find.text('上次启动 12/28 07:25'), findsOneWidget);
    await finish(tester);
  });

  testWidgets('断线后卡片写状态未知，不显示断线前的人数和时间', (tester) async {
    await show(tester, fleet());
    bridge.failure = 'unreachable';
    await tester.pump(const Duration(seconds: 4));
    await tester.pumpAndSettle();
    expect(find.text('未连接到开服机'), findsOneWidget);
    expect(find.text('连接已断开'), findsNWidgets(2));
    expect(find.text('状态未知'), findsNWidgets(3));
    expect(find.textContaining('12'), findsNothing);
    expect(find.byType(Uptime), findsNothing);
    // 断线时仍能打开服务器页，底部只有重新连接。
    await tester.tapText('松林生存服');
    expect(find.text('状态未知'), findsOneWidget);
    expect(find.text('重新连接'), findsOneWidget);
    expect(find.text('停止'), findsNothing);
    bridge.failure = null;
    await tester.pump(const Duration(seconds: 4));
    await tester.pump(const Duration(seconds: 4));
    await tester.pumpAndSettle();
    expect(find.text('运行中'), findsOneWidget);
    expect(find.text('停止'), findsOneWidget);
    await finish(tester);
  });

  testWidgets('停止先确认目标和受影响的玩家，取消不发请求', (tester) async {
    await show(tester, fleet());
    await tester.tapText('松林生存服');
    expect(find.text('play.example:25565'), findsOneWidget);
    await tester.tapText('停止');
    expect(find.text('停止服务器'), findsOneWidget);
    expect(find.text('3 名在线玩家的连接将断开。'), findsOneWidget);
    expect(find.text('家里的电脑'), findsOneWidget);
    await tester.tapText('取消');
    expect(ops(), isNot(contains('stop')));
    // 点弹层外面和按返回同样取消，页面还在。
    await tester.tapText('停止');
    await tester.back();
    expect(find.text('停止服务器'), findsNothing);
    expect(find.byType(ServerPage), findsOneWidget);
    await tester.tapText('停止');
    await tester.tapText('停止', last: true);
    expect(ops().where((op) => op == 'stop'), hasLength(1));
    expect(find.text('启动服务器'), findsOneWidget);
    expect(find.text('play.example:25565'), findsNothing);
    await finish(tester);
  });

  testWidgets('启停进行中锁住按键，连点只发一次', (tester) async {
    await show(tester, fleet());
    bridge.heldOp = 'start';
    bridge.hold = Completer();
    final start = find.text('启动');
    await tester.tap(start);
    await tester.pump();
    await tester.tap(start, warnIfMissed: false);
    await tester.pump();
    expect(ops().where((op) => op == 'start'), hasLength(1));
    expect(find.text('处理中'), findsOneWidget);
    bridge.hold!.completeError(StateError('结束'));
    await tester.pumpAndSettle();
    await finish(tester);
  });

  testWidgets('控制台直接发送，常用命令只填入，草稿离开后还在', (tester) async {
    await show(tester, fleet());
    await tester.tapText('松林生存服');
    expect(find.text('Saved the game', findRichText: true), findsNWidgets(2));
    await tester.tapText('控制台');
    expect(find.byType(ConsolePage), findsOneWidget);
    await tester.tapText('say');
    expect(bridge.commands, isEmpty);
    final input = find.byType(TextField);
    expect(tester.widget<TextField>(input).controller!.text, 'say ');
    await tester.enterText(input, 'say 你好');
    await tester.back();
    await tester.tapText('控制台');
    expect(tester.widget<TextField>(input).controller!.text, 'say 你好');
    await tester.tapKey('发送命令');
    expect(bridge.commands, ['say 你好']);
    expect(tester.widget<TextField>(input).controller!.text, isEmpty);
    // 用键盘上的发送键，斜杠可写可不写，发送后键盘不收起。
    await tester.enterText(input, '/list');
    await tester.testTextInput.receiveAction(TextInputAction.send);
    await tester.pumpAndSettle();
    expect(bridge.commands, ['say 你好', 'list']);
    expect(tester.widget<TextField>(input).focusNode!.hasFocus, isTrue);
    await finish(tester);
  });

  testWidgets('命令发送失败时保留输入', (tester) async {
    await show(tester, fleet());
    await tester.tapText('控制台');
    await tester.enterText(find.byType(TextField), 'list');
    await tester.pump();
    bridge.failures['command'] = 'forbidden';
    await tester.tapKey('发送命令');
    expect(find.text('当前连接无权执行此操作。'), findsOneWidget);
    await tester.tapText('关闭');
    expect(tester.widget<TextField>(find.byType(TextField)).controller!.text, 'list');
    await finish(tester);
  });

  testWidgets('控制台盖住服务器页后，下面那份日志不再订阅', (tester) async {
    await show(tester, fleet());
    await tester.tapText('松林生存服');
    expect(bridge.waits, hasLength(1));
    await tester.tapText('控制台');
    expect(bridge.waits, hasLength(1));
    await tester.back();
    expect(bridge.waits, hasLength(1));
    await tester.back();
    expect(bridge.waits, isEmpty);
    await finish(tester);
  });

  testWidgets('横屏弹出软键盘后，控制台的输入框、发送键和日志都看得到', (tester) async {
    await show(tester, fleet(large: true), size: const Size(812, 375));
    await tester.tapText('控制台');
    await tester.enterText(find.byType(TextField), 'list');
    tester.view.viewInsets = const FakeViewPadding(bottom: 213);
    await tester.pumpAndSettle();
    final send = find.byWidgetPredicate((w) => w is IconKey && w.icon == 'arrowUp');
    expect(tester.getBottomRight(send).dy, lessThanOrEqualTo(162));
    expect(tester.getSize(find.byType(ListView)).height, greaterThan(40));
    tester.view.resetViewInsets();
    await finish(tester);
  });

  testWidgets('启动失败可以看原文并再次启动', (tester) async {
    await show(tester, fleet());
    bridge.records[1]![1]['lastStartError'] = 'Address already in use';
    await tester.pump(const Duration(seconds: 4));
    await tester.pumpAndSettle();
    await tester.tapText('上次启动失败');
    expect(find.text('Address already in use'), findsOneWidget);
    await tester.tapText('启动服务器');
    expect(ops(), contains('start'));
    await finish(tester);
  });

  testWidgets('更多操作里可以复制地址和刷新', (tester) async {
    await show(tester, fleet());
    await tester.tapText('松林生存服');
    await tester.tapKey('更多操作');
    expect(find.text('复制联机地址'), findsOneWidget);
    bridge.calls.clear();
    await tester.tapText('刷新状态');
    expect(ops(), contains('instances'));
    await finish(tester);
  });

  testWidgets('服务器被删除后页面说明情况，不崩溃', (tester) async {
    await show(tester, fleet());
    await tester.tapText('松林生存服');
    bridge.records[1]!.removeAt(0);
    await tester.pump(const Duration(seconds: 4));
    await tester.pumpAndSettle();
    expect(find.text('该服务器已不在列表中，请刷新或返回。'), findsOneWidget);
    await finish(tester);
  });

  testWidgets('系统返回先回到第一个入口', (tester) async {
    await show(tester, fleet());
    await tester.tapText('设置');
    expect(find.text('松林生存服').hitTestable(), findsNothing);
    await tester.back();
    expect(find.text('松林生存服').hitTestable(), findsOneWidget);
    await finish(tester);
  });

  testWidgets('安全存储读不出来时说明情况，不写回空列表', (tester) async {
    final vault = MemoryVault(hosts: true)..locked = true;
    await show(tester, Fleet(bridge, vault));
    // 语言设置也在里面，读不出来时跟随系统。
    expect(find.text(tester.words.errorStorage), findsOneWidget);
    vault.locked = false;
    await tester.tapText(tester.words.actionRetry);
    expect(find.text('家里的电脑'), findsOneWidget);
    expect(vault.value, contains('家里的电脑'));
    await finish(tester);
  });

  testWidgets('能点的地方都有读屏名称，状态能读出来', (tester) async {
    final semantics = tester.ensureSemantics();
    Future<void> check() => expectLater(tester, meetsGuideline(labeledTapTargetGuideline));
    await show(tester, fleet());
    await check();
    expect(find.bySemanticsLabel(RegExp('松林生存服.*运行中', dotAll: true)), findsOneWidget);
    await tester.tapText('松林生存服');
    await check();
    await tester.tapText('停止');
    await check();
    await tester.tapText('取消');
    await tester.tapText('控制台');
    await check();
    expect(find.bySemanticsLabel('发送命令'), findsOneWidget);
    await finish(tester);
    semantics.dispose();
  });

  for (final locale in languages.keys) {
    testWidgets('$locale · 窄屏大字和横屏没有溢出', (tester) async {
      final f = fleet(language: locale, large: true);
      await show(tester, f, size: const Size(320, 650));
      final w = tester.words;
      await tester.tapText('松林生存服');
      await tester.tapKey(w.actionMore);
      await tester.back();
      await tester.tapText(w.actionStop);
      await tester.back();
      tester.view.physicalSize = const Size(812, 375);
      await tester.pumpAndSettle();
      await tester.tapText(w.console);
      await tester.pumpAndSettle();
      expect(tester.takeException(), isNull);
      await finish(tester);
    });
  }

  testWidgets('系统字号 200% 时没有溢出', (tester) async {
    tester.platformDispatcher.textScaleFactorTestValue = 2;
    addTearDown(tester.platformDispatcher.clearTextScaleFactorTestValue);
    await show(tester, fleet(language: 'de'), size: const Size(360, 740));
    final w = tester.words;
    await tester.tapText('松林生存服');
    await tester.tapKey(w.actionMore);
    await tester.back();
    await tester.tapText(w.actionStop);
    await tester.back();
    await tester.tapText(w.console);
    expect(tester.takeException(), isNull);
    await finish(tester);
  });

  test('日志只留时间和正文，级别用颜色表示', () {
    final s = Skin.named('craft', Brightness.dark).terminal;
    (String, Color?) read(String line) {
      final spans = <TextSpan>[];
      logSpan(s, line).visitChildren((span) {
        if (span is TextSpan && span.text != null) spans.add(span);
        return true;
      });
      return (spans.map((e) => e.text).join(), spans.last.style?.color);
    }

    expect(read('[07:25:06] [Server thread/INFO]: Done (5.641s)! For help'), (
      '07:25:06 Done (5.641s)! For help',
      s.termCmd,
    ));
    expect(read('[07:25:06 WARN]: Can\'t keep up!'), ("07:25:06 Can't keep up!", s.termWarn));
    expect(read('[11:51:02.264] [main/ERROR] [mod/]: boom'), ('11:51:02 boom', s.termErr));
    expect(read('[07:25:07] [Server thread/INFO]: Mica_2 joined the game'), (
      '07:25:07 Mica_2 joined the game',
      s.termCmd,
    ));
    expect(read('\tat net.minecraft.Main.run'), ('\tat net.minecraft.Main.run', s.termErr));
    expect(read('> list'), ('> list', s.termCmd));
    expect(read('plain text'), ('plain text', s.termFg));
  });
}
