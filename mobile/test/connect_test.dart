import 'dart:async';
import 'dart:convert';

import 'package:flutter/material.dart' show CustomScrollView, MaterialApp, TextField;
import 'package:flutter/services.dart';
import 'package:flutter/widgets.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:minedeck_mobile/l10n/words.dart';
import 'package:minedeck_mobile/src/bridge.dart';
import 'package:minedeck_mobile/src/connect/connect.dart';
import 'package:minedeck_mobile/src/fleet.dart';
import 'package:minedeck_mobile/src/kit/controls.dart';
import 'package:minedeck_mobile/src/kit/routes.dart';
import 'package:minedeck_mobile/src/kit/screen.dart';
import 'package:minedeck_mobile/src/kit/skin.dart';
import 'package:minedeck_mobile/src/local_host.dart';
import 'package:minedeck_mobile/src/models.dart';
import 'package:mobile_scanner/mobile_scanner.dart';

import 'phone.dart';
import 'support.dart';

class _Camera extends MobileScannerPlatform {
  final frames = StreamController<BarcodeCapture>.broadcast();
  bool denied = false, running = false;
  int starts = 0;
  void scan(String text) => frames.add(
    BarcodeCapture(
      barcodes: [Barcode(format: BarcodeFormat.qrCode, rawValue: text)],
    ),
  );
  @override
  Stream<BarcodeCapture> get barcodesStream => frames.stream;
  @override
  Stream<double> get zoomScaleStateStream => const Stream.empty();
  @override
  Stream<TorchState> get torchStateStream => const Stream.empty();
  @override
  Widget buildCameraView() => const SizedBox.expand();
  @override
  Future<MobileScannerViewAttributes> start(StartOptions startOptions) async {
    starts++;
    if (denied) throw const MobileScannerException(errorCode: MobileScannerErrorCode.permissionDenied);
    running = true;
    return const MobileScannerViewAttributes(
      cameraDirection: CameraFacing.back,
      currentTorchMode: TorchState.off,
      size: Size(390, 844),
    );
  }

  @override
  Future<void> stop() async => running = false;
  @override
  Future<void> dispose() async => running = false;
}

void main() {
  final w = lookupWords(const Locale('zh'));
  late FixtureBridge bridge;
  late MemoryVault vault;
  late Fleet fleet;
  late _Camera camera;
  late WidgetTester t;
  final fields = find.byType(TextField);
  const channel = MethodChannel('cn.minedeck.mobile/key');
  const address = 'http://192.168.0.8:27333';
  const remote = Profile(
    id: 'saved',
    name: 'sample',
    mode: Access.https,
    address: 'https://panel.example',
    pin: 'abcd1234',
  );
  Iterable<Json> opens() => bridge.calls.where((c) => c['op'] == 'open').map((c) => c['connection'] as Json);
  BuildContext root() => t.element(find.byType(Ways));

  void scenario(String name, Future<void> Function() exercise, {bool local = false}) {
    testWidgets(name, (tester) async {
      t = tester;
      t.view.devicePixelRatio = 1;
      t.view.physicalSize = const Size(390, 844);
      final original = MobileScannerPlatform.instance;
      camera = _Camera();
      MobileScannerPlatform.instance = camera;
      bridge = FixtureBridge();
      vault = MemoryVault();
      if (local) plugPhone();
      fleet = Fleet(bridge, vault, local: local ? LocalHost() : null);
      await fleet.initialize();
      try {
        await t.pumpWidget(
          DeckScope(
            fleet: fleet,
            child: MaterialApp(
              locale: const Locale('zh'),
              localizationsDelegates: Words.localizationsDelegates,
              supportedLocales: Words.supportedLocales,
              builder: (_, child) => SkinScope(skin: Skin.named('craft', Brightness.light), child: child!),
              home: const PageBase(child: Ways()),
            ),
          ),
        );
        await t.pumpAndSettle();
        await exercise();
      } finally {
        await t.pumpWidget(const SizedBox.shrink());
        await t.pump();
        fleet.dispose();
        await camera.frames.close();
        MobileScannerPlatform.instance = original;
        t.binding.defaultBinaryMessenger.setMockMethodCallHandler(channel, null);
        t.view.reset();
      }
    });
  }

  // 插件释放相机前要等订阅取消，这一步走真实的事件循环，假时钟推不动。
  Future<void> release() async {
    await t.runAsync(() => Future<void>.delayed(const Duration(milliseconds: 5)));
    await t.pump();
  }

  Future<void> tap(String label) async {
    final match = find.text(label).last;
    await t.ensureVisible(match);
    await t.tap(match);
    await t.pumpAndSettle();
  }

  Future<void> back() async {
    await t.binding.handlePopRoute();
    await t.pumpAndSettle();
  }

  Future<void> enter(int i, String value) async {
    await t.enterText(fields.at(i), value);
    await t.pump();
  }

  Future<void> cloud({bool ssh = false}) async {
    await tap(w.hostCloud);
    await tap(ssh ? w.methodSsh : w.methodHttps);
    await enter(0, 'panel.example');
    if (ssh) await enter(2, 'demo');
    await tap(w.actionContinue);
  }

  scenario('支持本机开服时首次使用页显示手机入口，选择后进入本机设置', () async {
    expect(find.text(w.hostThisPhone), findsOneWidget);
    await tap(w.hostThisPhone);
    expect(find.text(w.localMemory), findsOneWidget);
    expect(find.text(w.localCreate), findsOneWidget);
    expect(opens(), isEmpty);
  }, local: true);

  scenario('横屏弹出键盘后，输入框和主键都不被盖住', () async {
    t.view.physicalSize = const Size(812, 375);
    await cloud();
    // 点进输入框，键盘随后弹出。
    await t.tap(fields.at(0));
    await t.pump();
    t.view.viewInsets = const FakeViewPadding(bottom: 213);
    await t.pumpAndSettle();
    final field = t.getRect(fields.at(0));
    expect(field.top, greaterThan(50));
    expect(field.bottom, lessThan(162));
    expect(fields.at(0).hitTestable(), findsOneWidget);
    // 主键接在内容末尾，往下滚就能点到。
    final page = find.descendant(of: find.byType(CustomScrollView).last, matching: find.byType(Scrollable));
    await t.scrollUntilVisible(find.text(w.connect), 60, scrollable: page.first);
    await t.pumpAndSettle();
    expect(find.text(w.connect).hitTestable(), findsOneWidget);
    t.view.resetViewInsets();
  });

  scenario('添加弹层先关闭，再手填局域网地址。只提示明文风险，不二次确认', () async {
    unawaited(addHost(root()));
    await t.pumpAndSettle();
    expect(find.text(w.hostAdd), findsOneWidget);
    expect(find.text(w.hostThisPhone), findsNothing);
    await tap(w.hostLan);
    expect(find.text(w.hostAdd), findsNothing);
    await tap(w.scanManual);
    await release();
    expect(camera.running, isFalse);
    await enter(0, 'http://panel.example');
    await tap(w.actionContinue);
    expect(find.text(w.errorInsecure), findsOneWidget);
    expect(opens(), isEmpty);
    await enter(0, '192.168.0.8');
    await tap(w.actionContinue);
    expect(find.text(w.connectPlain), findsOneWidget);
    expect(find.text(address), findsOneWidget);
    expect(t.widget<SwitchLine>(find.byType(SwitchLine)).on, isTrue);
    await enter(0, 'sample');
    await tap(w.connect);
    expect(opens().single['cleartext'], isTrue);
    expect(fleet.hosts.single.profile.session, 'fixture-1');
    expect(find.byType(Ways), findsOneWidget);
  });

  scenario('连上了但没有写进存储时，关闭登录页并当场说明', () async {
    await tap(w.hostLan);
    await tap(w.scanManual);
    await release();
    await enter(0, '192.168.0.8');
    await tap(w.actionContinue);
    await enter(0, 'sample');
    vault.locked = true;
    await tap(w.connect);
    expect(fleet.hosts.single.ready, isTrue);
    expect(find.text(w.connectPassword), findsNothing);
    expect(find.text(w.errorStorage), findsOneWidget);
    await tap(w.actionClose);
    expect(find.byType(Ways), findsOneWidget);
  });

  scenario('无关二维码不离开取景页，遇到有效地址才进入密码页，返回后恢复扫码', () async {
    await tap(w.hostLan);
    expect(camera.running, isTrue);
    camera.scan('other');
    camera.scan('other');
    await t.pumpAndSettle();
    expect(find.text(w.errorBadAddress), findsOneWidget);
    expect(find.text(w.scanManual), findsOneWidget);
    expect(camera.starts, 1);
    camera.scan(address);
    camera.scan(address);
    await t.pumpAndSettle();
    expect(find.text(w.connectPassword), findsOneWidget);
    await release();
    expect(camera.running, isFalse);
    await enter(0, 'sample');
    await back();
    expect(camera.running, isTrue);
    expect(find.text(w.errorBadAddress), findsNothing);
    camera.scan(address);
    await t.pumpAndSettle();
    expect(t.widget<TextField>(fields.first).controller!.text, isEmpty);
    expect(camera.starts, 2);
  });

  scenario('编辑 SSH 时换认证方式仍核对原来的主机密钥，密钥变了就新旧对照', () async {
    const saved = Profile(
      id: 'ssh',
      name: 'sample',
      mode: Access.ssh,
      address: 'panel.example',
      user: 'demo',
      pin: 'ssh-ed25519 SHA256:aaaaBBBB',
    );
    final m = Machine(saved);
    await fleet.connect(m, {'password': 'first'});
    await t.pumpAndSettle();
    unawaited(editHost(root(), m));
    await t.pumpAndSettle();
    await tap(w.actionContinue);
    t.binding.defaultBinaryMessenger.setMockMethodCallHandler(
      channel,
      (_) async => Uint8List.fromList([1, 2]),
    );
    await tap(w.sshKeyFile);
    await tap(w.sshPickKey);
    bridge.openError = const DeckError('pinChanged', fingerprint: 'ssh-ed25519 SHA256:ccccDDDD');
    await tap(w.connect);
    expect(opens().last['key'], isNotNull);
    expect(opens().last['pin'], saved.pin);
    expect(find.text(w.verifyChanged), findsOneWidget);
    expect(find.text('BBBB'), findsOneWidget);
    expect(find.text('DDDD'), findsOneWidget);
    bridge.openError = null;
    await tap(w.verifyTrust);
    // 核对之后要重新选择私钥，不把先前选的直接发出去。
    expect(find.text(w.sshKeyChosen), findsNothing);
    expect(m.profile.pin, saved.pin);
  });

  scenario('读屏把输入框的名称只读一遍，报错单独播报', () async {
    final semantics = t.ensureSemantics();
    await tap(w.hostCloud);
    await tap(w.methodHttps);
    await enter(0, 'bad address!');
    await tap(w.actionContinue);
    expect(find.bySemanticsLabel(w.hostAddress), findsOneWidget);
    expect(find.bySemanticsLabel(w.errorBadAddress), findsOneWidget);
    semantics.dispose();
  });

  scenario('相机不可用仍可手动输入', () async {
    camera.denied = true;
    await tap(w.hostLan);
    expect(find.text(w.errorCamera), findsOneWidget);
    await tap(w.scanManual);
    expect(find.text(w.connectAddress), findsOneWidget);
  });

  scenario('HTTPS 指纹按四格排版，读屏完整，确认后才带原始指纹连接', () async {
    const fingerprint =
        'ab:cd:ef:09:12:34:ab:cd:ef:01:23:45:ab:cd:ef:87:01:23:45:67:89:ab:cd:ef:01:23:45:67:89:ab:cd:ef';
    bridge.askForPin = true;
    bridge.fingerprint = fingerprint;
    await cloud();
    expect(find.text(w.connectPlain), findsNothing);
    await enter(0, 'sample');
    await tap(w.connect);
    expect(find.text(w.verifyTitle), findsOneWidget);
    expect(find.bySemanticsLabel(fingerprint.replaceAll(':', '').toUpperCase()), findsOneWidget);
    expect(t.getTopLeft(find.text('EF09')).dy, t.getTopLeft(find.text('1234')).dy);
    expect(t.getTopLeft(find.text('EF01')).dy, greaterThan(t.getTopLeft(find.text('EF09')).dy));
    expect(fleet.hosts, isEmpty);
    await tap(w.verifySame);
    expect(opens().map((c) => c['pin']), ['', fingerprint]);
    expect(fleet.hosts.single.profile.pin, fingerprint);
    expect(find.byType(Ways), findsOneWidget);
  });

  scenario('SSH 密码默认不保存，SHA256 前缀独立显示且摘要区分大小写', () async {
    const fingerprint = 'ssh-ed25519 SHA256:abCdE+fG/123'; // 与 internal/cloudssh 返回的格式一致
    bridge.askForPin = true;
    bridge.fingerprint = fingerprint;
    await cloud(ssh: true);
    expect(t.widget<SwitchLine>(find.byType(SwitchLine)).on, isFalse);
    await enter(0, 'sample');
    await tap(w.connect);
    expect(find.text('ssh-ed25519 SHA256:'), findsOneWidget);
    expect(find.text('abCd'), findsOneWidget);
    expect(find.text('E+fG'), findsOneWidget);
    expect(find.bySemanticsLabel(fingerprint), findsOneWidget);
    await tap(w.verifySame);
    expect(opens().last['password'], 'sample');
    expect(opens().last['port'], 22);
    expect(fleet.hosts.single.profile.pin, fingerprint);
    expect(vault.secrets, isEmpty);
  });

  scenario('切换认证方式清除输入，私钥认证收到 needURL 才要求本机地址', () async {
    t.binding.defaultBinaryMessenger.setMockMethodCallHandler(channel, (call) async {
      expect(call.method, 'pick');
      return Uint8List.fromList([1, 2, 3]);
    });
    await cloud(ssh: true);
    await enter(0, 'sample-password');
    await tap(w.sshKeyFile);
    await tap(w.sshPickKey);
    await enter(0, 'sample-phrase');
    await tap(w.sshPassword);
    expect(t.widget<TextField>(fields.first).controller!.text, isEmpty);
    await tap(w.sshKeyFile);
    expect(t.widget<TextField>(fields.first).controller!.text, isEmpty);
    expect(find.text(w.sshKeyChosen), findsNothing);
    await tap(w.sshPickKey);
    await enter(0, 'sample-phrase');
    await tap(w.connectRemember);
    expect(find.text(w.sshLocalUrl), findsNothing);
    bridge.openError = const DeckError('needURL');
    await tap(w.connect);
    expect(find.text(w.sshLocalUrl), findsOneWidget);
    expect(t.widget<TextField>(fields.at(1)).obscureText, isTrue);
    expect(vault.secrets, isEmpty);
    bridge.openError = null;
    await enter(1, 'sample-url');
    await tap(w.connect);
    final sent = opens().last;
    expect(sent['key'], base64Encode([1, 2, 3]));
    expect(sent['passphrase'], 'sample-phrase');
    expect(sent['localURL'], 'sample-url');
    expect(sent, isNot(contains('password')));
    expect(vault.secrets.length, 1);
    expect(vault.value, isNot(contains('sample-url')));
  });

  scenario('限流跨页面保留，等待期间不能重复提交', () async {
    await cloud();
    bridge.openError = const DeckError('rateLimit', retryAfter: 8);
    await enter(0, 'sample');
    await tap(w.connect);
    expect(find.text(w.connectWait(n: 8)), findsOneWidget);
    await back();
    await tap(w.actionContinue);
    await enter(0, 'sample');
    expect(t.widget<Pill>(find.byType(Pill).last).onTap, isNull);
    await t.testTextInput.receiveAction(TextInputAction.done);
    await t.pump(const Duration(seconds: 2));
    expect(opens().length, 1);
    expect(
      t.widget<Pill>(find.byType(Pill).last).text,
      isIn([for (var n = 1; n <= 6; n++) w.connectWait(n: n)]),
    );
    bridge.openError = null;
    await t.pump(const Duration(seconds: 8));
    await tap(w.connect);
    expect(opens().length, 2);
    expect(fleet.hosts.single.ready, isTrue);
  });

  scenario('连接时锁住输入，连点只发一次，返回后忽略迟到的指纹提示', () async {
    await cloud();
    await enter(0, 'sample');
    bridge.heldOp = 'open';
    final result = bridge.hold = Completer();
    await t.tap(find.text(w.connect));
    await t.tap(find.text(w.connect));
    await t.pump();
    expect(find.byType(Pulse), findsOneWidget);
    expect(t.widgetList<TextField>(fields).every((f) => f.enabled == false), isTrue);
    expect(opens().length, 1);
    await t.binding.handlePopRoute();
    expect(bridge.calls.last['op'], 'close');
    result.completeError(const DeckError('trustCert', fingerprint: '1234'));
    await t.pumpAndSettle();
    expect(find.text(w.connectAddress), findsOneWidget);
    expect(find.text(w.verifyTitle), findsNothing);
    expect(fleet.hosts, isEmpty);
  });

  scenario('编辑时预填原值，修改地址不沿用旧指纹，失败和返回不影响原连接', () async {
    final m = Machine(remote);
    await fleet.connect(m, {});
    final saved = vault.value;
    final version = m.generation;
    unawaited(editHost(root(), m));
    await t.pumpAndSettle();
    expect(t.widget<TextField>(fields.first).controller!.text, remote.address);
    await enter(0, 'other.example');
    await tap(w.actionContinue);
    expect(t.widget<TextField>(fields.last).controller!.text, remote.name);
    await enter(0, 'sample');
    bridge.openError = const DeckError('badPassword');
    await tap(w.connect);
    expect(find.text(w.errorBadPassword), findsOneWidget);
    expect(opens().last['pin'], isEmpty);
    await back();
    await back();
    expect(m.generation, version);
    expect(m.ready, isTrue);
    expect(vault.value, saved);
    expect(bridge.calls.where((c) => c['op'] == 'logout'), isEmpty);
  });

  scenario('重新登录对照指纹，拒绝或中途返回保留旧指纹，认证成功返回发起页', () async {
    final m = Machine(remote);
    await fleet.connect(m, {});
    const next = 'fedc4321';
    await fleet.disconnect(m, error: const DeckError('pinChanged', fingerprint: next));
    final saved = vault.value;
    unawaited(reconnect(root(), m));
    await t.pumpAndSettle();
    expect(find.text(w.verifyChanged), findsOneWidget);
    expect(find.text('ABCD'), findsOneWidget);
    expect(find.text('FEDC'), findsOneWidget);
    expect(t.widget<Pill>(find.byType(Pill).first).tone, Tone.plain);
    await tap(w.verifyDiffers);
    expect(opens().length, 1);
    expect(vault.value, saved);
    unawaited(reconnect(root(), m));
    await t.pumpAndSettle();
    await tap(w.verifyTrust);
    expect(find.text(remote.address), findsOneWidget);
    expect(find.text(w.hostAddress), findsNothing);
    await back();
    expect(m.profile.pin, remote.pin);
    expect(vault.value, saved);
    unawaited(
      Navigator.of(root()).push(
        SlideRoute<void>(
          (ctx) => Screen(children: [Pill(w.actionReconnect, onTap: () => reconnect(ctx, m))]),
        ),
      ),
    );
    await t.pumpAndSettle();
    await tap(w.actionReconnect);
    await tap(w.verifyTrust);
    await enter(0, 'sample');
    bridge.openError = const DeckError('badPassword');
    await tap(w.connect);
    expect(m.profile.pin, remote.pin);
    expect(vault.value, saved);
    bridge.openError = null;
    await tap(w.connect);
    expect(m.profile.pin, next);
    expect(opens().last['pin'], next);
    expect(find.text(w.actionReconnect), findsOneWidget);
  });
}
