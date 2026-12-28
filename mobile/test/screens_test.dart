import 'dart:async';

import 'package:flutter/cupertino.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:minedeck_mobile/src/app.dart';
import 'package:minedeck_mobile/src/fleet.dart';
import 'package:minedeck_mobile/src/widgets.dart';
import 'package:minedeck_mobile/src/words.dart';

import 'support.dart';

void main() {
  Future<void> show(WidgetTester tester, Fleet fleet, {double width = 390, double height = 844}) async {
    tester.view.devicePixelRatio = 1;
    tester.view.physicalSize = Size(width, height);
    addTearDown(tester.view.reset);
    await tester.pumpWidget(MineDeckApp(fleet: fleet, observeNetwork: false));
    await tester.pumpAndSettle();
  }

  Future<void> tap(WidgetTester tester, String label, {bool last = false}) async {
    final match = last ? find.text(label).last : find.text(label).first;
    await tester.ensureVisible(match);
    await tester.tap(match);
    // 核对指纹时底下的连接按钮仍在转，等待弹层入场即可。
    if (label == '连接') {
      await tester.pump();
      await tester.pump(const Duration(milliseconds: 500));
      return;
    }
    await tester.pumpAndSettle();
  }

  Future<void> finish(WidgetTester tester) async {
    await tester.pumpWidget(const SizedBox.shrink());
    await tester.pump(const Duration(milliseconds: 400));
  }

  testWidgets('空页面、HTTP 明文确认与取消', (tester) async {
    final bridge = FixtureBridge();
    final fleet = Fleet(bridge, MemoryVault());
    await show(tester, fleet);
    await tap(tester, '连接局域网');
    final fields = find.byType(CupertinoTextField);
    await tester.enterText(fields.at(1), '192.168.0.5');
    await tester.enterText(fields.at(2), 'demo');
    await tap(tester, '连接');
    expect(bridge.calls, isEmpty);
    await tap(tester, '取消');
    expect(bridge.calls, isEmpty);
    await tap(tester, '连接');
    await tap(tester, '仅本次连接');
    expect(find.text('松林生存服'), findsOneWidget);
    expect(bridge.calls.where((c) => c['op'] == 'open').length, 1);
    await finish(tester);
  });
  testWidgets('云端先核对指纹，切换 SSH 不沿用 HTTPS 的密码', (tester) async {
    final bridge = FixtureBridge()..askForPin = true;
    final fleet = Fleet(bridge, MemoryVault());
    await show(tester, fleet);
    await tap(tester, '连接云服务器');
    final fields = find.byType(CupertinoTextField);
    await tester.enterText(fields.at(2), 'first');
    await tap(tester, 'SSH 通道');
    await tap(tester, 'SSH 密钥');
    expect(find.text('选择私钥'), findsOneWidget);
    await tap(tester, 'HTTPS');
    expect(tester.widget<CupertinoTextField>(fields.at(2)).controller!.text, isEmpty);
    await tester.enterText(fields.at(1), 'panel.example');
    await tester.enterText(fields.at(2), 'second');
    await tap(tester, '连接');
    expect(find.text('核对证书指纹'), findsOneWidget);
    await tap(tester, '指纹一致');
    expect(fleet.hosts.single.profile.pin, 'sample');
    await finish(tester);
  });
  testWidgets('停止确认、控制台、玩家和备份', (tester) async {
    final bridge = FixtureBridge();
    final fleet = Fleet(bridge, MemoryVault(hosts: true));
    await show(tester, fleet);
    await tap(tester, '松林生存服');
    expect(find.text('play.example:25565'), findsOneWidget);
    await tap(tester, '停止');
    await tap(tester, '取消');
    expect(bridge.calls.where((e) => e['op'] == 'stop'), isEmpty);
    await tap(tester, '控制台');
    expect(find.text('Saved the game'), findsNWidgets(2));
    await tester.enterText(find.byType(CupertinoTextField), 'list');
    await tester.pump();
    await tap(tester, '开服机');
    await tap(tester, '服务器');
    expect(find.text('list'), findsOneWidget);
    expect(find.text('Saved the game'), findsNWidgets(2));
    await tester.tap(find.byIcon(CupertinoIcons.arrow_up));
    await tester.pumpAndSettle();
    await tap(tester, '发送');
    expect(bridge.commands, ['list']);
    await tap(tester, '玩家');
    await tester.enterText(find.byType(CupertinoTextField), 'bad name');
    await tester.tap(find.byIcon(CupertinoIcons.add));
    await tester.pumpAndSettle();
    expect(find.byType(Hint), findsOneWidget);
    await tester.enterText(find.byType(CupertinoTextField), 'Spruce2');
    await tester.tap(find.byIcon(CupertinoIcons.add));
    await tester.pumpAndSettle();
    expect(bridge.allow, contains('Spruce2'));
    await tap(tester, '备份');
    await tap(tester, '立即备份');
    expect(find.text('world.zip'), findsOneWidget);
    await tap(tester, '概览');
    await tap(tester, '停止');
    await tap(tester, '停止服务器');
    expect(find.text('启动服务器'), findsOneWidget);
    expect(find.text('play.example:25565'), findsNothing);
    await finish(tester);
  });
  testWidgets('玩家列表偶尔刷新失败时保留已有内容，并自动恢复', (tester) async {
    final bridge = FixtureBridge();
    final fleet = Fleet(bridge, MemoryVault(hosts: true));
    await show(tester, fleet);
    await tap(tester, '松林生存服');
    await tap(tester, '玩家');
    expect(find.text('Spruce_7'), findsOneWidget);
    bridge.failures['players'] = 'timeout';
    await tester.pump(const Duration(seconds: 8));
    await tester.pump();
    expect(find.text('Spruce_7'), findsOneWidget);
    expect(find.text('请求超时，请先核对结果'), findsOneWidget);
    bridge.failures.clear();
    await tester.pump(const Duration(seconds: 8));
    await tester.pump();
    expect(find.text('请求超时，请先核对结果'), findsNothing);
    expect(find.text('Spruce_7'), findsOneWidget);
    await finish(tester);
  });
  testWidgets('备份超时后重新读取列表，显示已经完成的备份', (tester) async {
    final bridge = FixtureBridge();
    final fleet = Fleet(bridge, MemoryVault(hosts: true));
    await show(tester, fleet);
    await tap(tester, '松林生存服');
    await tap(tester, '备份');
    bridge.failures['backup'] = 'timeout';
    bridge.backups.add({'file': 'late.zip', 'time': '09:41', 'sizeMb': 1.2});
    await tap(tester, '立即备份');
    await tap(tester, '好');
    expect(find.text('late.zip'), findsOneWidget);
    await finish(tester);
  });
  // 切到别的底部标签时页面还在，切到「概览」再回来则是新建的页面，两种都要看到新备份。
  for (final (away, back) in [('设置', '服务器'), ('概览', '备份')]) {
    testWidgets('备份期间切到「$away」，回来后列表是新的', (tester) async {
      final bridge = FixtureBridge();
      final fleet = Fleet(bridge, MemoryVault(hosts: true));
      await show(tester, fleet);
      await tap(tester, '松林生存服');
      await tap(tester, '备份');
      bridge.heldOp = 'backup';
      bridge.hold = Completer();
      // 备份进行中按键一直在转，不能等动画停下。
      Future<void> press(String label) async {
        await tester.tap(find.text(label).last);
        await tester.pump();
        await tester.pump(const Duration(milliseconds: 400));
      }

      await press('立即备份');
      await press(away);
      if (away == '概览') await press(back);
      bridge.backups.add({'file': 'world.zip', 'time': '09:41', 'sizeMb': 1.2});
      bridge.hold!.complete(null);
      await tester.pump();
      if (away == '设置') await press(back);
      await tester.pumpAndSettle();
      expect(find.text('world.zip'), findsOneWidget);
      await finish(tester);
    });
  }
  testWidgets('备份完成后列表一直读不出来时，不反复请求', (tester) async {
    final bridge = FixtureBridge();
    final fleet = Fleet(bridge, MemoryVault(hosts: true));
    await show(tester, fleet);
    await tap(tester, '松林生存服');
    await tap(tester, '备份');
    bridge.failures['backups'] = 'unreachable';
    bridge.calls.clear();
    await tester.tap(find.text('立即备份'));
    for (var i = 0; i < 30; i++) {
      await tester.pump(const Duration(milliseconds: 100));
    }
    expect(bridge.calls.where((c) => c['op'] == 'backups').length, lessThanOrEqualTo(2));
    await finish(tester);
  });
  testWidgets('横屏软键盘弹出后可见控制台输入和发送按钮', (tester) async {
    final fleet = Fleet(FixtureBridge(), MemoryVault(hosts: true, large: true));
    await show(tester, fleet, width: 812, height: 375);
    await tap(tester, '松林生存服');
    await tap(tester, '控制台');
    await tester.enterText(find.byType(CupertinoTextField), 'list');
    tester.view.viewInsets = const FakeViewPadding(bottom: 213);
    await tester.pumpAndSettle();
    expect(tester.getBottomRight(find.byIcon(CupertinoIcons.arrow_up)).dy, lessThan(162));
    expect(find.text('设置'), findsNothing);
    tester.view.resetViewInsets();
    await finish(tester);
  });
  testWidgets('开服机列表中的指示箭头对齐', (tester) async {
    final fleet = Fleet(FixtureBridge(), MemoryVault(hosts: true));
    await show(tester, fleet);
    await tap(tester, '开服机');
    final xs = tester.getRect(find.byIcon(CupertinoIcons.chevron_right).first).right;
    for (final icon in find.byIcon(CupertinoIcons.chevron_right).evaluate()) {
      expect(tester.getRect(find.byWidget(icon.widget)).right, xs);
    }
    await finish(tester);
  });
  for (final locale in languages.keys) {
    testWidgets('$locale 小屏大字与横屏布局', (tester) async {
      final fleet = Fleet(
        FixtureBridge(),
        MemoryVault(language: locale, hosts: true, large: true, theme: 'dark'),
      );
      await show(tester, fleet, width: 320, height: 650);
      await tap(tester, '松林生存服');
      expect(find.byType(Segments), findsOneWidget);
      for (final i in [1, 2, 3]) {
        final keys = find.descendant(of: find.byType(Segments), matching: find.byType(CupertinoButton));
        await tester.tap(keys.at(i));
        await tester.pumpAndSettle();
      }
      tester.view.physicalSize = const Size(812, 375);
      await tester.pumpAndSettle();
      await tester.tap(
        find.descendant(of: find.byType(Segments), matching: find.byType(CupertinoButton)).at(1),
      );
      await tester.pumpAndSettle();
      await finish(tester);
    });
  }
}
