import 'dart:async';

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:minedeck_mobile/src/app.dart';
import 'package:minedeck_mobile/src/fleet.dart';
import 'package:minedeck_mobile/src/kit/controls.dart';
import 'package:minedeck_mobile/src/local_host.dart';
import 'package:minedeck_mobile/src/screens/home.dart';
import 'package:minedeck_mobile/src/screens/local.dart';
import 'package:minedeck_mobile/src/screens/server.dart';

import 'phone.dart';
import 'pump.dart';
import 'support.dart';

void main() {
  late PhoneFixture phone;
  late LocalHost host;
  setUp(() {
    phone = plugPhone();
    host = LocalHost();
  });

  Future<void> mount(WidgetTester tester, {String language = 'zh', bool large = false}) => show(
    tester,
    Fleet(
      FixtureBridge(),
      MemoryVault(language: language, large: large),
      local: host,
    ),
    size: large ? const Size(320, 680) : const Size(390, 844),
  );

  Future<void> setup(WidgetTester tester) async {
    unawaited(openLocalSetup(tester.element(find.byType(HomePage))));
    await tester.pumpAndSettle();
  }

  // 进度和等待标记一直在动，不能等动画停下，只等页面进出场。
  Future<void> press(WidgetTester tester, String label) async {
    await tester.tap(find.text(label).last);
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 600));
  }

  Iterable<String> calls() => phone.calls.map((c) => c.method);

  // 档位由原生层按设备内存给出，依次对应 4 GB、6 GB 和 16 GB 的手机。
  for (final heaps in [
    [1],
    [1, 2],
    [1, 2, 3, 4, 6],
  ]) {
    testWidgets('内存档位为 $heaps 的手机按档位开服', (tester) async {
      phone.state.addAll({'heap': heaps.length > 1 ? 2 : 1, 'heaps': heaps});
      await mount(tester);
      await setup(tester);
      for (final gb in [1, 2, 3, 4, 6, 8]) {
        expect(find.text('$gb GB'), heaps.contains(gb) ? findsOneWidget : findsNothing);
      }
      if (heaps.length > 1) await tester.tapText('${heaps.last} GB');
      await tester.tapOn(find.byType(Switcher));
      await tester.tapText('创建并启动');
      expect((phone.calls.firstWhere((c) => c.method == 'start').arguments as Map)['heap'], heaps.last);
      await finish(tester);
    });
  }

  testWidgets('本人同意协议后才能创建，就绪后进入服务器页', (tester) async {
    await mount(tester);
    await setup(tester);
    await tester.tapText('创建并启动');
    expect(find.text('请先阅读并同意 Minecraft EULA。'), findsOneWidget);
    expect(phone.calls, isEmpty);
    // 点文字只打开协议原文，不代替用户同意。
    await tester.tapText('同意 Minecraft EULA');
    expect(calls(), ['terms']);
    expect(tester.widget<Switcher>(find.byType(Switcher)).on, isFalse);
    await tester.tapText('3 GB');
    await tester.tapOn(find.byType(Switcher));
    phone.launch = 'downloading';
    phone.state['progress'] = 30;
    await press(tester, '创建并启动');
    expect(phone.calls.last.arguments, {'agreed': true, 'heap': 3, 'name': '本机服务器'});
    expect(find.byType(MakingPage), findsOneWidget);
    expect(find.text('30%'), findsOneWidget);
    phone.running();
    await tester.pump(const Duration(seconds: 1));
    await tester.pumpAndSettle();
    expect(find.byType(ServerPage), findsOneWidget);
    expect(find.text(sampleAddress), findsOneWidget);
    // 返回直接到首页，不会回到创建页。
    await tester.back();
    expect(find.byType(SetupPage), findsNothing);
    expect(find.text('这台手机'), findsOneWidget);
    await finish(tester);
  });

  testWidgets('没有 Wi-Fi 时说明原因，不能创建', (tester) async {
    phone.state['wifi'] = false;
    await mount(tester);
    await setup(tester);
    expect(find.text('局域网 Wi-Fi 不可用，请保持 Wi-Fi 连接并关闭 VPN。'), findsOneWidget);
    await tester.tapOn(find.byType(Switcher));
    await tester.tapText('创建并启动');
    expect(calls(), isNot(contains('start')));
    phone.state['wifi'] = true;
    await tester.tapText('重新检查');
    await tester.tapText('创建并启动');
    expect(calls(), contains('start'));
    await finish(tester);
  });

  testWidgets('提交后马上返回，创建完成时不把用户带回去', (tester) async {
    await mount(tester);
    await setup(tester);
    await tester.tapOn(find.byType(Switcher));
    phone.startWait = Completer();
    await press(tester, '创建并启动');
    await tester.binding.handlePopRoute();
    await tester.pump(const Duration(milliseconds: 60)); // 退场动画进行到一半
    phone.launch = 'downloading';
    phone.startWait!.complete();
    await tester.pump();
    await tester.pump(const Duration(seconds: 1));
    expect(find.byType(MakingPage), findsNothing);
    expect(find.byType(SetupPage), findsNothing);
    expect(find.text('安装中'), findsOneWidget);
    await finish(tester);
  });

  testWidgets('已经创建但没有启动起来时，进入服务器页重试', (tester) async {
    phone.launch = 'refused';
    await mount(tester);
    await setup(tester);
    await tester.tapOn(find.byType(Switcher));
    await tester.tapText('创建并启动');
    expect(find.text('前台服务启动失败'), findsWidgets);
    await tester.tapText('关闭');
    expect(find.byType(SetupPage), findsNothing);
    expect(find.byType(ServerPage), findsOneWidget);
    phone.launch = 'running';
    await tester.tapText('启动服务器');
    expect(host.running, isTrue);
    await finish(tester);
  });

  testWidgets('准备进度按当前步骤读出，不重复读总进度', (tester) async {
    final semantics = tester.ensureSemantics();
    phone.state.addAll({'agreed': true, 'phase': 'downloading', 'progress': 30});
    await mount(tester);
    await press(tester, '本机服务器');
    expect(find.bySemanticsLabel('下载服务端 30%'), findsOneWidget);
    expect(find.bySemanticsLabel('准备 Java'), findsNothing);
    await finish(tester);
    semantics.dispose();
  });

  testWidgets('首次下载时取消，回到首页', (tester) async {
    phone.launch = 'downloading';
    await mount(tester);
    await setup(tester);
    await tester.tapOn(find.byType(Switcher));
    await press(tester, '创建并启动');
    await press(tester, '取消');
    expect(calls(), contains('stop'));
    await tester.pumpAndSettle();
    expect(find.byType(MakingPage), findsNothing);
    expect(find.byType(ServerPage), findsNothing);
    expect(find.text('已停止'), findsOneWidget);
    await finish(tester);
  });

  testWidgets('首次开服失败时进入服务器页，可以看日志', (tester) async {
    phone.launch = 'downloading';
    await mount(tester);
    await setup(tester);
    await tester.tapOn(find.byType(Switcher));
    await press(tester, '创建并启动');
    phone.state.addAll({
      'phase': 'error',
      'error': 'download',
      'revision': 1,
      'lines': ['SocketTimeoutException'],
    });
    await tester.pump(const Duration(seconds: 1));
    await tester.pumpAndSettle();
    await tester.tapText('服务端文件下载或校验失败');
    expect(find.text('SocketTimeoutException'), findsWidgets);
    expect(find.text('启动服务器'), findsWidgets);
    await finish(tester);
  });

  testWidgets('从首页重新进入时，服务器页显示准备进度并能取消', (tester) async {
    phone.state.addAll({'agreed': true, 'phase': 'downloading', 'progress': 30});
    await mount(tester);
    expect(find.text('安装中'), findsOneWidget);
    await press(tester, '本机服务器');
    expect(find.text('30%'), findsOneWidget);
    await press(tester, '取消');
    expect(calls(), contains('stop'));
    await finish(tester);
  });

  testWidgets('停止后可以调整内存', (tester) async {
    phone.running();
    await mount(tester);
    await tester.tapText('本机服务器');
    expect(find.text('内存上限'), findsOneWidget);
    phone.state.addAll({'phase': 'stopped', 'address': ''});
    await host.refresh();
    await tester.pumpAndSettle();
    await tester.tapText('内存上限', last: true);
    await tester.tapText('3 GB');
    expect(phone.calls.last.arguments, {'heap': 3});
    expect(find.text('3 GB'), findsNWidgets(2));
    await finish(tester);
  });

  testWidgets('软键盘改变日志高度后继续跟随新行，向上浏览时不跳到底部', (tester) async {
    phone.running();
    final lines = List.generate(70, (i) => 'Server event $i');
    phone.state.addAll({'revision': lines.length, 'lines': lines});
    await mount(tester);
    await tester.tapText('控制台');
    final log = find.byType(ListView);
    final scroll = tester.widget<ListView>(log).controller!;
    expect(scroll.position.extentAfter, lessThan(2));
    tester.view.viewInsets = const FakeViewPadding(bottom: 300);
    await tester.pumpAndSettle();
    expect(scroll.position.extentAfter, lessThan(2));
    tester.view.resetViewInsets();
    await tester.pumpAndSettle();
    Future<void> say(String line) async {
      lines.add(line);
      phone.state['revision'] = lines.length;
      await host.refresh();
      await tester.pumpAndSettle();
    }

    await say('new event');
    expect(scroll.position.extentAfter, lessThan(2));
    expect(find.text('回到最新'), findsNothing);
    await tester.drag(log, const Offset(0, 315));
    await tester.pumpAndSettle();
    expect(scroll.position.extentAfter, greaterThan(80));
    final offset = scroll.offset;
    await say('later');
    expect(scroll.offset, closeTo(offset, 1));
    await tester.tapText('回到最新');
    expect(scroll.position.extentAfter, lessThan(2));
    await finish(tester);
  });

  testWidgets('导出存档：确认可取消，取消保存后重选，完成后保持停止或重新启动', (tester) async {
    phone.running();
    await mount(tester);
    await tester.tapText('本机服务器');
    await tester.tapText('存档');
    await tester.tapText('导出存档');
    expect(find.textContaining('1 名在线玩家的连接将断开。'), findsOneWidget);
    await tester.tapText('取消');
    expect(phone.calls, isEmpty);
    phone.outcome = 'cancel';
    await tester.tapText('导出存档');
    await tester.tapText('停止并导出');
    expect(phone.calls.first.arguments, {'stop': true, 'run': 1});
    expect(find.text('保存已取消，本次未导出存档。'), findsOneWidget);
    phone.outcome = 'ok';
    await tester.tapText('重新选择位置');
    expect(find.text('存档已导出'), findsOneWidget);
    expect(find.text('1.5 KB'), findsWidgets);
    await tester.tapText('保持停止');
    expect(host.stopped, isTrue);
    await tester.tapText('world.zip');
    await tester.tapText('启动服务器');
    expect(calls(), ['pack', 'save', 'save', 'start']);
    expect(host.running, isTrue);
    expect(find.byType(ServerPage), findsOneWidget);
    await finish(tester);
  });

  testWidgets('确认停服期间服务器自己异常停了，不当作保存过的存档导出', (tester) async {
    phone.running();
    await mount(tester);
    await tester.tapText('本机服务器');
    await tester.tapText('存档');
    await tester.tapText('导出存档');
    // 界面每秒读一次状态，这时还以为服务器在运行，由原生层拦下。
    phone.state.addAll({'phase': 'error', 'error': 'interrupted', 'address': ''});
    expect(host.running, isTrue);
    await tester.tapText('停止并导出');
    expect(calls(), ['pack']);
    expect(find.text('服务器上次异常中断'), findsOneWidget);
    await tester.tapText('关闭');
    // 看过原因以后，仍可以取出磁盘上现有的存档。
    await tester.tapText('导出存档', last: true);
    expect(phone.calls[1].arguments, {'stop': false, 'run': 1});
    expect(calls(), ['pack', 'pack', 'save']);
    await finish(tester);
  });

  testWidgets('世界没有保存成功时不导出，说明原因', (tester) async {
    phone.running();
    phone.outcome = 'saveFailed';
    await mount(tester);
    await tester.tapText('本机服务器');
    await tester.tapText('存档');
    await tester.tapText('导出存档');
    await tester.tapText('停止并导出');
    expect(calls(), ['pack']);
    expect(find.text('未能确认世界已完整保存，存档未导出。'), findsOneWidget);
    await finish(tester);
  });

  for (final language in languages.keys) {
    testWidgets('$language · 本机开服、进度和存档在窄屏大字与横屏下没有溢出', (tester) async {
      await mount(tester, language: language, large: true);
      final w = tester.words;
      await setup(tester);
      phone.launch = 'downloading';
      await tester.tapOn(find.byType(Switcher));
      await press(tester, w.localCreate);
      expect(find.byType(MakingPage), findsOneWidget);
      phone.running();
      phone.state.addAll({'phase': 'stopped', 'address': '', 'error': 'interrupted'});
      await tester.pump(const Duration(seconds: 1));
      await tester.pumpAndSettle();
      expect(find.text(w.hostErrorInterrupted), findsOneWidget);
      await tester.tapText(w.hostErrorInterrupted);
      await tester.back();
      await tester.tapText(w.world);
      await tester.tapText(w.worldExport);
      expect(find.text(w.exportDone), findsOneWidget);
      tester.view.physicalSize = const Size(812, 375);
      await tester.pumpAndSettle();
      await tester.tapText(w.keepStopped);
      expect(tester.takeException(), isNull);
      await finish(tester);
    });
  }

  testWidgets('系统字号 200% 时，本机开服和存档没有溢出', (tester) async {
    tester.platformDispatcher.textScaleFactorTestValue = 2;
    addTearDown(tester.platformDispatcher.clearTextScaleFactorTestValue);
    phone.state['heaps'] = [1, 2, 3, 4, 6, 8];
    await mount(tester, language: 'fr', large: true);
    final w = tester.words;
    await setup(tester);
    await tester.tapOn(find.byType(Switcher));
    await tester.tapText(w.localCreate);
    await tester.tapText(w.world);
    await tester.tapText(w.worldExport);
    expect(tester.takeException(), isNull);
    await finish(tester);
  });
}
