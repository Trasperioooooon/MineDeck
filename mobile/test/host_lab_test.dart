import 'package:flutter/cupertino.dart';
import 'package:flutter/services.dart';
import 'package:flutter_localizations/flutter_localizations.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:minedeck_mobile/host_lab.dart';
import 'package:minedeck_mobile/src/fleet.dart';
import 'package:minedeck_mobile/src/skin.dart';

import 'support.dart';

void main() {
  const channel = MethodChannel('cn.minedeck.mobile/host-lab');
  late Map<String, dynamic> status;
  late List<MethodCall> writes;
  Future<void> mount(WidgetTester tester) async {
    tester.view.physicalSize = const Size(360, 800);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.reset);
    tester.binding.defaultBinaryMessenger.setMockMethodCallHandler(channel, (call) async {
      if (call.method == 'status') return status;
      writes.add(call);
      return call.method == 'command' ? true : null;
    });
    addTearDown(() => tester.binding.defaultBinaryMessenger.setMockMethodCallHandler(channel, null));
    final fleet = Fleet(FixtureBridge(), MemoryVault());
    addTearDown(fleet.dispose);
    await tester.pumpWidget(
      DeckScope(
        fleet: fleet,
        child: const CupertinoApp(
          localizationsDelegates: GlobalCupertinoLocalizations.delegates,
          supportedLocales: [Locale('zh')],
          home: HostLabPage(),
        ),
      ),
    );
    await tester.pumpAndSettle();
  }

  setUp(() {
    writes = [];
    status = {'phase': 'ready', 'java': '21', 'heap': 2, 'revision': 1, 'lines': <String>[], 'agreed': false};
  });

  testWidgets('自检结束不自动开服，未同意协议时不提交', (tester) async {
    await mount(tester);
    expect(find.byType(CupertinoSwitch), findsOneWidget);
    expect(tester.widget<CupertinoSwitch>(find.byType(CupertinoSwitch)).value, isFalse);
    await tester.tap(find.text('一键开服'));
    await tester.pumpAndSettle();
    expect(find.text('请先阅读并同意 Minecraft EULA'), findsOneWidget);
    expect(writes, isEmpty);
    await tester.pumpWidget(const SizedBox.shrink());
  });

  testWidgets('已有记录时按所选内存启动，不重新提交协议', (tester) async {
    status['agreed'] = true;
    await mount(tester);
    await tester.tap(find.text('1 GB'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('一键开服'));
    await tester.pumpAndSettle();
    expect(writes.single.method, 'start');
    expect(writes.single.arguments, {'agreed': false, 'heap': 1});
    await tester.pumpWidget(const SizedBox.shrink());
  });

  testWidgets('首次同意后由开服按钮提交，下载中不可重复启动', (tester) async {
    await mount(tester);
    await tester.tap(find.byType(CupertinoSwitch));
    await tester.pumpAndSettle();
    expect(writes, isEmpty);
    status.addAll({'phase': 'downloading', 'progress': 37, 'agreed': true});
    await tester.tap(find.text('一键开服'));
    await tester.pump(const Duration(milliseconds: 100));
    expect(writes.single.method, 'start');
    expect(writes.single.arguments, {'agreed': true, 'heap': 2});
    expect(find.text('下载服务端 · 37%'), findsOneWidget);
    expect(find.text('一键开服'), findsNothing);
    await tester.pumpWidget(const SizedBox.shrink());
  });

  testWidgets('Java 自检失败后只重新自检', (tester) async {
    status.addAll({'phase': 'error', 'java': '', 'error': 'java', 'agreed': true});
    await mount(tester);
    expect(find.text('Java 自检未通过'), findsOneWidget);
    expect(find.text('一键开服'), findsNothing);
    await tester.tap(find.text('重新自检'));
    await tester.pumpAndSettle();
    expect(writes.single.method, 'probe');
    await tester.pumpWidget(const SizedBox.shrink());
  });

  testWidgets('运行中的停止操作允许取消', (tester) async {
    status.addAll({'phase': 'running', 'agreed': true, 'address': 'test.example:25565', 'uptime': 93});
    await mount(tester);
    expect(find.text('0:01:33'), findsOneWidget);
    await tester.tap(find.text('停止服务器'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('取消'));
    await tester.pumpAndSettle();
    expect(writes, isEmpty);
    await tester.pumpWidget(const SizedBox.shrink());
  });

  testWidgets('确认停服后等待原版服务器退出，再显示存档与重开按钮', (tester) async {
    status.addAll({'phase': 'running', 'agreed': true, 'address': 'test.example:25565'});
    await mount(tester);
    await tester.tap(find.text('停止服务器'));
    await tester.pumpAndSettle();
    expect(writes, isEmpty);
    status['phase'] = 'stopping';
    await tester.tap(find.text('保存并停止'));
    await tester.pump(const Duration(milliseconds: 500));
    await tester.pump(const Duration(milliseconds: 900));
    expect(writes.single.method, 'command');
    expect(writes.single.arguments, {'command': 'stop'});
    expect(find.text('一键开服'), findsNothing);
    status.addAll({'phase': 'stopped', 'world': true, 'address': ''});
    await tester.pump(const Duration(milliseconds: 900));
    await tester.pumpAndSettle();
    expect(find.text('已保留'), findsOneWidget);
    expect(find.text('一键开服'), findsOneWidget);
    expect(writes, hasLength(1));
    await tester.pumpWidget(const SizedBox.shrink());
  });
}
