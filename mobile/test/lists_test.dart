import 'dart:async';
import 'dart:convert';
import 'dart:ui' show Tristate;

import 'package:flutter/material.dart' show LicensePage, MaterialLocalizations, TextField;
import 'package:flutter/services.dart';
import 'package:flutter/widgets.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:minedeck_mobile/l10n/words.dart';
import 'package:minedeck_mobile/src/app.dart';
import 'package:minedeck_mobile/src/bridge.dart';
import 'package:minedeck_mobile/src/fleet.dart';
import 'package:minedeck_mobile/src/kit/controls.dart';
import 'package:minedeck_mobile/src/kit/routes.dart';
import 'package:minedeck_mobile/src/kit/sheet.dart';
import 'package:minedeck_mobile/src/kit/skin.dart';
import 'package:minedeck_mobile/src/kit/surfaces.dart';
import 'package:minedeck_mobile/src/local_host.dart';
import 'package:minedeck_mobile/src/models.dart';
import 'package:minedeck_mobile/src/screens/backups.dart';
import 'package:minedeck_mobile/src/screens/hosts.dart';
import 'package:minedeck_mobile/src/screens/players.dart';
import 'package:minedeck_mobile/src/screens/power.dart';
import 'package:minedeck_mobile/src/screens/server.dart';
import 'package:minedeck_mobile/src/screens/settings.dart';

import 'phone.dart';
import 'support.dart';

void main() {
  // 用真实的应用外壳打开页面，导航和返回都按用户操作走。
  Future<void> show(WidgetTester tester, Fleet fleet, {double width = 390, double height = 844}) async {
    tester.view.devicePixelRatio = 1;
    tester.view.physicalSize = Size(width, height);
    addTearDown(tester.view.reset);
    await tester.pumpWidget(MineDeckApp(fleet: fleet, observeNetwork: false));
    await tester.pumpAndSettle();
  }

  Future<void> tap(WidgetTester tester, Finder finder) async {
    await tester.ensureVisible(finder);
    await tester.tap(finder);
    await tester.pumpAndSettle();
  }

  // 卸载应用，让 fleet 只由应用的 dispose 释放一次。
  Future<void> finish(WidgetTester tester) async {
    await tester.pumpWidget(const SizedBox.shrink());
    await tester.pump(const Duration(milliseconds: 400));
  }

  Finder inPage(Type page, Finder finder) => find.descendant(of: find.byType(page), matching: finder);

  Finder capNamed(String title) => find.byWidgetPredicate((w) => w is Cap && w.title == title);

  Finder moreKey() => find.byWidgetPredicate((w) => w is IconKey && w.icon == 'more');

  Future<void> openServer(WidgetTester tester, String name) async {
    await tap(tester, find.text(name).first);
  }

  group('开服机', () {
    testWidgets('列表与详情的内容，断开后给出重新连接', (tester) async {
      final bridge = FixtureBridge();
      final fleet = Fleet(bridge, MemoryVault(hosts: true));
      await show(tester, fleet);
      await tap(tester, find.text('开服机').last);
      expect(inPage(HostsPage, find.text('家里的电脑')), findsOneWidget);
      expect(inPage(HostsPage, find.text('云服务器')), findsOneWidget);
      expect(inPage(HostsPage, find.text('https://lan.example')), findsOneWidget);
      expect(inPage(HostsPage, find.text('已连接')), findsNWidgets(2));

      await tap(tester, inPage(HostsPage, find.text('家里的电脑')));
      expect(inPage(HostPage, find.text('家里的电脑')), findsWidgets);
      expect(inPage(HostPage, find.text('HTTPS · 2 台服务器')), findsOneWidget);
      expect(inPage(HostPage, find.text('管理地址')), findsOneWidget);
      expect(inPage(HostPage, find.text('https://lan.example')), findsOneWidget);
      expect(inPage(HostPage, find.text('证书指纹')), findsOneWidget);
      expect(inPage(HostPage, capNamed('服务器')), findsOneWidget);
      expect(inPage(HostPage, find.text('松林生存服')), findsOneWidget);
      expect(inPage(HostPage, find.text('红石试验场')), findsOneWidget);

      await tap(tester, moreKey());
      expect(find.text('刷新状态'), findsOneWidget);
      expect(find.text('编辑连接'), findsOneWidget);
      await tap(tester, find.text('断开连接'));
      expect(bridge.calls.where((c) => c['op'] == 'logout'), hasLength(1));
      expect(inPage(HostPage, find.text('连接已断开')), findsWidgets);
      expect(inPage(HostPage, find.text('重新连接')), findsOneWidget);
      // 地址和指纹是已保存的资料，断开后仍然列出。
      expect(inPage(HostPage, find.text('管理地址')), findsOneWidget);
      await finish(tester);
    });

    testWidgets('移除开服机：取消保留记录，确认后退出页面', (tester) async {
      final bridge = FixtureBridge();
      final fleet = Fleet(bridge, MemoryVault(hosts: true));
      await show(tester, fleet);
      await tap(tester, find.text('开服机').last);
      await tap(tester, inPage(HostsPage, find.text('云服务器')));

      await tap(tester, moreKey());
      await tap(tester, find.text('移除开服机'));
      expect(find.text('仅移除这台手机上的连接记录，不影响服务器。'), findsOneWidget);
      await tap(tester, find.text('取消'));
      expect(fleet.hosts, hasLength(2));
      expect(find.byType(HostPage), findsOneWidget);

      await tap(tester, moreKey());
      await tap(tester, find.text('移除开服机'));
      await tap(tester, find.widgetWithText(Pill, '移除开服机'));
      expect(fleet.hosts.map((m) => m.profile.name), ['家里的电脑']);
      expect(find.byType(HostPage), findsNothing);
      expect(inPage(HostsPage, find.text('云服务器')), findsNothing);
      expect(inPage(HostsPage, find.text('家里的电脑')), findsOneWidget);
      await finish(tester);
    });

    testWidgets('移除时远端注销失败：记录已移除、仍退出页面并显示说明', (tester) async {
      final bridge = FixtureBridge()..failures['logout'] = 'timeout';
      final fleet = Fleet(bridge, MemoryVault(hosts: true));
      await show(tester, fleet);
      await tap(tester, find.text('开服机').last);
      await tap(tester, inPage(HostsPage, find.text('云服务器')));
      final w = Words.of(tester.element(find.byType(HostPage)));

      await tap(tester, moreKey());
      await tap(tester, find.text('移除开服机'));
      await tap(tester, find.widgetWithText(Pill, '移除开服机'));
      expect(fleet.hosts, hasLength(1));
      expect(find.byType(HostPage), findsNothing);
      expect(find.text(w.errorLogoutFailed), findsOneWidget);
      await tap(tester, find.text('关闭'));
      await finish(tester);
    });
  });

  testWidgets('保存过 SSH 凭据的开服机断线后仍可断开连接，凭据随之删除', (tester) async {
    final bridge = FixtureBridge();
    final vault = MemoryVault();
    final fleet = Fleet(bridge, vault);
    await show(tester, fleet);
    final m = Machine(
      const Profile(
        id: 'ssh',
        name: '云主机',
        mode: Access.ssh,
        address: 'cloud.example',
        user: 'demo',
        pin: 'ssh-ed25519 SHA256:sample',
        keep: true,
      ),
    );
    await fleet.connect(m, {'password': 'sample'});
    bridge.failures['open'] = 'unreachable';
    unawaited(fleet.disconnect(m, error: const DeckError('expired')));
    await tester.pumpAndSettle();
    await tap(tester, find.text('开服机').last);
    await tap(tester, inPage(HostsPage, find.text('云主机')));
    expect(vault.secrets, hasLength(1));
    await tap(tester, moreKey());
    await tap(tester, find.text('断开连接'));
    expect(vault.secrets, isEmpty);
    expect(m.phase, Phase.disconnected);
    await finish(tester);
  });

  testWidgets('断线后，开服机详情仍列出服务器，状态写未知', (tester) async {
    final bridge = FixtureBridge();
    await show(tester, Fleet(bridge, MemoryVault(hosts: true)));
    await tap(tester, find.text('开服机').last);
    await tap(tester, inPage(HostsPage, find.text('家里的电脑')));
    bridge.failure = 'unreachable';
    await tester.pump(const Duration(seconds: 4));
    await tester.pumpAndSettle();
    expect(inPage(HostPage, find.text('松林生存服')), findsOneWidget);
    expect(inPage(HostPage, find.text('状态未知')), findsNWidgets(2));
    expect(inPage(HostPage, find.text('启动')), findsNothing);
    expect(find.widgetWithText(Pill, '重新连接'), findsOneWidget);
    await finish(tester);
  });

  group('设置', () {
    testWidgets('语言列表读得出当前选中的一项', (tester) async {
      final semantics = tester.ensureSemantics();
      await show(tester, Fleet(FixtureBridge(), MemoryVault()));
      await tap(tester, find.text('设置').last);
      await tap(tester, inPage(SettingsPage, find.text('语言')));
      final chosen = find.descendant(of: find.byType(SheetBody), matching: find.text('简体中文'));
      expect(tester.getSemantics(chosen).flagsCollection.isSelected, Tristate.isTrue);
      final other = find.descendant(of: find.byType(SheetBody), matching: find.text('English'));
      expect(tester.getSemantics(other).flagsCollection.isSelected, isNot(Tristate.isTrue));
      await finish(tester);
      semantics.dispose();
    });

    testWidgets('「关于」里能打开开源许可', (tester) async {
      await show(tester, Fleet(FixtureBridge(), MemoryVault()));
      await tap(tester, find.text('设置').last);
      await tap(tester, inPage(SettingsPage, find.text('关于 MineDeck')));
      final licenses = MaterialLocalizations.of(tester.element(find.byType(SheetBody)));
      // 许可列表读取期间有转圈，不等动画停下。
      await tester.tap(find.text(licenses.viewLicensesButtonLabel));
      await tester.pump();
      await tester.pump(const Duration(seconds: 1));
      expect(find.byType(LicensePage), findsOneWidget);
      await finish(tester);
    });

    testWidgets('明暗、配色、放大文字、语言立即生效并写入存储', (tester) async {
      final bridge = FixtureBridge();
      final vault = MemoryVault(hosts: true);
      final fleet = Fleet(bridge, vault);
      await show(tester, fleet);
      await tap(tester, find.text('设置').last);

      await tap(tester, inPage(SettingsPage, find.text('深色')));
      expect(fleet.theme, 'dark');
      expect(tester.widget<SkinScope>(find.byType(SkinScope)).skin.dark, isTrue);
      expect(jsonDecode(vault.value!)['theme'], 'dark');

      await tap(tester, inPage(SettingsPage, find.text('Nord')));
      expect(fleet.scheme, 'nord');
      expect(
        tester.widget<SkinScope>(find.byType(SkinScope)).skin,
        same(Skin.named('nord', Brightness.dark)),
      );
      expect(jsonDecode(vault.value!)['scheme'], 'nord');

      await tap(tester, inPage(SettingsPage, find.text('放大文字')));
      expect(fleet.large, isTrue);
      expect(jsonDecode(vault.value!)['large'], isTrue);
      final below = tester.element(inPage(SettingsPage, find.text('语言')));
      expect(MediaQuery.textScalerOf(below).scale(16), 20.0);

      await tap(tester, inPage(SettingsPage, find.text('语言')));
      expect(find.text('Français'), findsOneWidget);
      await tap(tester, find.text('English'));
      expect(fleet.language, 'en');
      expect(jsonDecode(vault.value!)['language'], 'en');
      expect(inPage(SettingsPage, find.text('Language')), findsOneWidget);
      await finish(tester);
    });
  });

  group('玩家', () {
    Future<void> openPlayers(WidgetTester tester) async {
      await openServer(tester, '松林生存服');
      await tap(tester, inPage(ServerPage, find.text('玩家')));
    }

    testWidgets('列表内容，加入白名单的校验、成功与失败', (tester) async {
      final bridge = FixtureBridge();
      final fleet = Fleet(bridge, MemoryVault(hosts: true));
      await show(tester, fleet);
      await openPlayers(tester);
      final w = Words.of(tester.element(find.byType(PlayersPage)));

      expect(inPage(PlayersPage, find.textContaining('3 / 12', findRichText: true)), findsOneWidget);
      expect(inPage(PlayersPage, find.text('Spruce_7')), findsOneWidget);
      expect(inPage(PlayersPage, capNamed('白名单')), findsOneWidget);
      expect(inPage(PlayersPage, find.text('已开启')), findsOneWidget);
      expect(inPage(PlayersPage, find.text('SnowSeed')), findsOneWidget);

      // 非法名字：只在输入框下方提示，不发请求。
      await tap(tester, find.widgetWithText(Pill, '加入白名单'));
      await tester.enterText(find.byType(TextField), 'bad name');
      await tap(tester, find.widgetWithText(Pill, '加入白名单').last);
      expect(find.text(w.errorPlayerName), findsOneWidget);
      expect(bridge.calls.where((c) => c['op'] == 'whitelist'), isEmpty);

      // 重名按不区分大小写判断，同样不发请求。
      await tester.enterText(find.byType(TextField), 'snowseed');
      await tap(tester, find.widgetWithText(Pill, '加入白名单').last);
      expect(find.text(w.errorPlayerListed), findsOneWidget);
      expect(bridge.calls.where((c) => c['op'] == 'whitelist'), isEmpty);

      // 成功后弹层关闭，页面写入并重新读取列表。
      await tester.enterText(find.byType(TextField), 'NewPlayer');
      await tap(tester, find.widgetWithText(Pill, '加入白名单').last);
      expect(bridge.calls.where((c) => c['op'] == 'whitelist' && c['value'] == 'NewPlayer'), hasLength(1));
      expect(inPage(PlayersPage, find.text('NewPlayer')), findsOneWidget);

      // 写入失败：显示原因，原来的列表还在。
      bridge.failures['whitelist'] = 'forbidden';
      await tap(tester, find.widgetWithText(Pill, '加入白名单'));
      await tester.enterText(find.byType(TextField), 'AnotherOne');
      await tap(tester, find.widgetWithText(Pill, '加入白名单').last);
      expect(find.text(w.errorForbidden), findsOneWidget);
      await tap(tester, find.text('关闭'));
      expect(inPage(PlayersPage, find.text('SnowSeed')), findsOneWidget);
      expect(inPage(PlayersPage, find.text('NewPlayer')), findsOneWidget);
      expect(inPage(PlayersPage, find.text('AnotherOne')), findsNothing);
      await finish(tester);
    });

    testWidgets('定时刷新失败一次保留旧内容，下次成功后说明消失', (tester) async {
      final bridge = FixtureBridge();
      final fleet = Fleet(bridge, MemoryVault(hosts: true));
      await show(tester, fleet);
      await openPlayers(tester);
      final w = Words.of(tester.element(find.byType(PlayersPage)));

      bridge.failures['players'] = 'timeout';
      await tester.pump(const Duration(seconds: 9));
      await tester.pump();
      expect(inPage(PlayersPage, find.text('Spruce_7')), findsOneWidget);
      expect(inPage(PlayersPage, find.text(w.errorTimeout)), findsOneWidget);

      bridge.failures.clear();
      await tester.pump(const Duration(seconds: 9));
      await tester.pump();
      expect(inPage(PlayersPage, find.text(w.errorTimeout)), findsNothing);
      expect(inPage(PlayersPage, find.text('Spruce_7')), findsOneWidget);
      await finish(tester);
    });

    testWidgets('本机服务器没有运行时不能加入白名单', (tester) async {
      final phone = plugPhone();
      phone.state.addAll({'agreed': true, 'phase': 'stopped'});
      final fleet = Fleet(FixtureBridge(), MemoryVault(), local: LocalHost());
      await show(tester, fleet);
      await openServer(tester, '本机服务器');
      await tap(tester, inPage(ServerPage, find.text('玩家')));
      // 列表照常读取，只是添加的键不可用。
      expect(inPage(PlayersPage, find.text('StoneCat')), findsOneWidget);
      final pill = tester.widget<Pill>(find.widgetWithText(Pill, '加入白名单'));
      expect(pill.onTap, isNull);
      await finish(tester);
    });
  });

  group('备份', () {
    Future<void> openBackups(WidgetTester tester) async {
      await openServer(tester, '松林生存服');
      await tap(tester, inPage(ServerPage, find.text('备份')));
    }

    testWidgets('进行中锁住、连点只发一次，完成后列表更新', (tester) async {
      final bridge = FixtureBridge();
      final fleet = Fleet(bridge, MemoryVault(hosts: true));
      await show(tester, fleet);
      await openBackups(tester);
      expect(inPage(BackupsPage, find.text('暂无备份')), findsOneWidget);

      bridge.heldOp = 'backup';
      bridge.hold = Completer();
      final button = find.widgetWithText(Pill, '立即备份');
      // 两次连点之间没有重建，第二次依靠 write 内部的 busy 判断挡住。
      await tester.tap(button);
      await tester.tap(button);
      await tester.pump();
      expect(bridge.calls.where((c) => c['op'] == 'backup'), hasLength(1));
      expect(find.widgetWithText(Pill, '正在备份'), findsOneWidget);
      expect(tester.widget<Pill>(find.widgetWithText(Pill, '正在备份')).onTap, isNull);
      expect(inPage(BackupsPage, find.byType(PixelBar)), findsOneWidget);

      // 开服机上的备份已经完成，等请求返回后重新读取列表。
      bridge.heldOp = null;
      bridge.backups.add({'file': 'world.zip', 'time': '09:41', 'sizeMb': 1.2});
      bridge.hold!.complete(null);
      await tester.pumpAndSettle();
      expect(inPage(BackupsPage, find.text('09:41')), findsOneWidget);
      expect(inPage(BackupsPage, find.byType(PixelBar)), findsNothing);
      expect(find.widgetWithText(Pill, '立即备份'), findsOneWidget);
      await finish(tester);
    });

    testWidgets('启停期间不能备份，也不写成正在备份。备份期间离开再回来仍显示进行中', (tester) async {
      final bridge = FixtureBridge();
      final fleet = Fleet(bridge, MemoryVault(hosts: true));
      await show(tester, fleet);
      await openBackups(tester);
      bridge.heldOp = 'restart';
      var held = bridge.hold = Completer();
      final restart = fleet.perform(fleet.hosts.first, '松林生存服', 'restart');
      await tester.pump();
      expect(find.widgetWithText(Pill, '正在备份'), findsNothing);
      expect(tester.widget<Pill>(find.widgetWithText(Pill, '立即备份')).busy, isTrue);
      held.complete(null);
      await restart;
      await tester.pumpAndSettle();

      bridge.heldOp = 'backup';
      held = bridge.hold = Completer();
      await tester.tap(find.widgetWithText(Pill, '立即备份'));
      await tester.pump();
      await tester.binding.handlePopRoute();
      await tester.pumpAndSettle();
      await tap(tester, inPage(ServerPage, find.text('备份')));
      expect(find.widgetWithText(Pill, '正在备份'), findsOneWidget);
      bridge.heldOp = null;
      held.complete(null);
      await tester.pumpAndSettle();
      expect(find.widgetWithText(Pill, '立即备份'), findsOneWidget);
      await finish(tester);
    });

    testWidgets('超时后重新读取列表，显示已经完成的备份', (tester) async {
      final bridge = FixtureBridge();
      final fleet = Fleet(bridge, MemoryVault(hosts: true));
      await show(tester, fleet);
      await openBackups(tester);
      final w = Words.of(tester.element(find.byType(BackupsPage)));

      bridge.failures['backup'] = 'timeout';
      bridge.backups.add({'file': 'late.zip', 'time': '2026-12-28T09:41:00', 'sizeMb': 1.2});
      await tap(tester, find.widgetWithText(Pill, '立即备份'));
      expect(find.text(w.errorTimeout), findsOneWidget);
      await tap(tester, find.text('关闭'));
      expect(inPage(BackupsPage, find.textContaining('12/28 09:41')), findsOneWidget);
      await finish(tester);
    });

    testWidgets('备份后列表一直读不出来时不反复请求', (tester) async {
      final bridge = FixtureBridge();
      final fleet = Fleet(bridge, MemoryVault(hosts: true));
      await show(tester, fleet);
      await openBackups(tester);

      bridge.failures['backups'] = 'unreachable';
      bridge.calls.clear();
      await tester.tap(find.widgetWithText(Pill, '立即备份'));
      for (var i = 0; i < 30; i++) {
        await tester.pump(const Duration(milliseconds: 100));
      }
      expect(bridge.calls.where((c) => c['op'] == 'backups').length, lessThanOrEqualTo(2));
      await finish(tester);
    });

    testWidgets('两百份备份按需构建，能滚到底', (tester) async {
      final bridge = FixtureBridge();
      bridge.backups.addAll([
        for (var i = 0; i < 200; i++)
          {'file': 'world-$i.zip', 'label': 'backup-$i', 'time': '2026-12-28T09:41:00+09:00', 'sizeMb': 1.2},
      ]);
      final fleet = Fleet(bridge, MemoryVault(hosts: true));
      await show(tester, fleet);
      await openBackups(tester);

      // 首屏之外的行还没有构建。
      expect(find.text('backup-0'), findsOneWidget);
      expect(find.text('backup-199'), findsNothing);
      final scrollable = tester.state<ScrollableState>(inPage(BackupsPage, find.byType(Scrollable)));
      for (var i = 0; i < 3; i++) {
        scrollable.position.jumpTo(scrollable.position.maxScrollExtent);
        await tester.pump();
      }
      expect(find.text('backup-199'), findsOneWidget);
      // 滚远后首屏的行已销毁，不会一次建完所有行。
      expect(find.text('backup-0'), findsNothing);
      await finish(tester);
    });
  });

  group('后台运行', () {
    Future<NavigatorState> pushPower(WidgetTester tester, Fleet fleet) async {
      await show(tester, fleet);
      final nav = tester.state<NavigatorState>(find.byType(Navigator).first);
      unawaited(nav.push(SlideRoute<void>((_) => const PowerPage())));
      await tester.pumpAndSettle();
      return nav;
    }

    testWidgets('去设置、确认、重新打开、切换通用步骤', (tester) async {
      final phone = plugPhone();
      final fleet = Fleet(FixtureBridge(), MemoryVault(), local: LocalHost());
      final nav = await pushPower(tester, fleet);
      final w = Words.of(tester.element(find.byType(PowerPage)));

      expect(find.text(w.powerStep1), findsOneWidget);
      expect(find.text(w.powerStep3), findsOneWidget);
      expect(find.widgetWithText(Pill, w.powerOpen), findsOneWidget);
      expect(find.widgetWithText(Pill, w.powerLater), findsOneWidget);
      expect(find.text(w.worldSwipe), findsOneWidget);

      // 切到通用步骤后 vivo 的步骤不再显示。
      await tap(tester, find.text(w.powerOther));
      expect(find.text(w.powerAnyStep1), findsOneWidget);
      expect(find.text(w.powerStep1), findsNothing);
      await tap(tester, find.text(w.powerVivo));
      expect(find.text(w.powerStep1), findsOneWidget);
      await tap(tester, find.text(w.powerOther));

      await tap(tester, find.widgetWithText(Pill, w.powerOpen));
      expect(phone.calls.map((c) => c.method), contains('settings'));
      expect(find.widgetWithText(Pill, w.powerDone), findsOneWidget);
      expect(find.widgetWithText(Pill, w.powerReopen), findsOneWidget);
      expect(find.text(w.powerConfirm), findsOneWidget);

      // 确认后记录完成并退出页面。
      await tap(tester, find.widgetWithText(Pill, w.powerDone));
      expect(find.byType(PowerPage), findsNothing);
      expect(phone.state['confirmed'], true);

      // 已确认时直接显示完成态；重新打开要先清掉确认再跳设置。
      phone.calls.clear();
      unawaited(nav.push(SlideRoute<void>((_) => const PowerPage())));
      await tester.pumpAndSettle();
      expect(find.widgetWithText(Pill, w.powerDone), findsOneWidget);
      await tap(tester, find.widgetWithText(Pill, w.powerReopen));
      final methods = phone.calls.map((c) => c.method).toList();
      expect(methods.indexOf('confirmed'), greaterThanOrEqualTo(0));
      expect(methods.indexOf('settings'), greaterThan(methods.indexOf('confirmed')));
      expect(phone.state['confirmed'], false);
      await finish(tester);
    });

    testWidgets('没有授权通知时，不说可以在通知里停止', (tester) async {
      plugPhone().state['notify'] = false;
      await pushPower(tester, Fleet(FixtureBridge(), MemoryVault(), local: LocalHost()));
      final w = Words.of(tester.element(find.byType(PowerPage)));
      expect(find.text(w.worldSwipe), findsNothing);
      expect(find.text(w.worldSwipeQuiet), findsOneWidget);
      await finish(tester);
    });

    testWidgets('打开系统设置失败时显示原因', (tester) async {
      final phone = plugPhone();
      final messenger = TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger;
      messenger.setMockMethodCallHandler(hostChannel, (call) async {
        if (call.method == 'settings') throw PlatformException(code: 'settings');
        return phone.handle(call);
      });
      final fleet = Fleet(FixtureBridge(), MemoryVault(), local: LocalHost());
      await pushPower(tester, fleet);
      final w = Words.of(tester.element(find.byType(PowerPage)));

      await tap(tester, find.widgetWithText(Pill, w.powerOpen));
      expect(find.text(w.hostErrorSettings), findsOneWidget);
      await finish(tester);
    });
  });

  // 六种语言、320 窄屏放大文字与横屏下，五个页面都不能溢出或报错。
  for (final locale in const ['zh', 'en', 'ja', 'ko', 'de', 'fr']) {
    testWidgets('$locale：320×650 放大文字与 812×375 打开各页面无异常', (tester) async {
      final phone = plugPhone();
      phone.running();
      final bridge = FixtureBridge();
      bridge.backups.addAll([
        for (var i = 0; i < 5; i++)
          {'file': 'world-$i.zip', 'label': 'backup-$i', 'time': '2026-12-28T09:41:00+09:00', 'sizeMb': 1.2},
      ]);
      final fleet = Fleet(
        bridge,
        MemoryVault(language: locale, hosts: true, large: true, theme: 'dark'),
        local: LocalHost(),
      );
      await show(tester, fleet, width: 320, height: 650);
      final nav = tester.state<NavigatorState>(find.byType(Navigator).first);

      Future<void> sweep() async {
        final remote = fleet.hosts.first;
        final name = remote.servers.first.name;
        for (final page in [
          HostsPage(scroll: ScrollController()),
          HostPage(remote),
          HostPage(fleet.phone!),
          SettingsPage(scroll: ScrollController()),
          PlayersPage(remote, name),
          BackupsPage(remote, name),
          const PowerPage(),
        ]) {
          unawaited(nav.push(SlideRoute<void>((_) => page)));
          await tester.pumpAndSettle();
          expect(tester.takeException(), isNull);
          nav.pop();
          await tester.pumpAndSettle();
          expect(tester.takeException(), isNull);
        }
      }

      await sweep();
      tester.view.physicalSize = const Size(812, 375);
      await tester.pumpAndSettle();
      expect(tester.takeException(), isNull);
      await sweep();
      await finish(tester);
    });
  }
}
