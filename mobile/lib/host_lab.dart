// Android 独立验证入口。普通管理版不会导入本文件或打包 JRE。
import 'dart:async';

import 'package:flutter/cupertino.dart';
import 'package:flutter/services.dart';
import 'package:flutter_localizations/flutter_localizations.dart';

import 'src/bridge.dart';
import 'src/fleet.dart';
import 'src/skin.dart';
import 'src/widgets.dart';

void main() {
  WidgetsFlutterBinding.ensureInitialized();
  runApp(DeckScope(fleet: Fleet(const NativeBridge(), const DeviceVault()), child: const _LabApp()));
}

class _LabApp extends StatelessWidget {
  const _LabApp();
  @override
  Widget build(BuildContext context) {
    final brightness = MediaQuery.platformBrightnessOf(context);
    final s = Skin('craft', brightness);
    return CupertinoApp(
      debugShowCheckedModeBanner: false,
      localizationsDelegates: GlobalCupertinoLocalizations.delegates,
      supportedLocales: const [Locale('zh')],
      locale: const Locale('zh'),
      title: 'MineDeck',
      theme: CupertinoThemeData(
        brightness: brightness,
        primaryColor: s.accent,
        scaffoldBackgroundColor: s.bg,
      ),
      home: const HostLabPage(),
    );
  }
}

class HostLabPage extends StatefulWidget {
  const HostLabPage({super.key});
  @override
  State<HostLabPage> createState() => _HostLabPageState();
}

class _HostLabPageState extends State<HostLabPage> with WidgetsBindingObserver {
  static const channel = MethodChannel('cn.minedeck.mobile/host-lab');
  static const states = {
    'new': '准备中',
    'preparing': '自检中',
    'ready': '准备就绪',
    'checking': '校验中',
    'downloading': '下载中',
    'starting': '启动中',
    'running': '运行中',
    'stopping': '停止中',
    'stopped': '已停止',
    'error': '未启动',
  };
  static const problems = {
    'wifi': '请连接有私网地址的 Wi-Fi。',
    'download': '服务端下载或校验失败',
    'java': 'Java 自检未通过',
    'service': '无法启动前台服务',
    'start': '服务端未正常运行',
    'operation': '操作未完成',
    'terms': '无法打开协议，请访问 minecraft.net/eula',
  };
  Timer? timer;
  final input = TextEditingController();
  Map<dynamic, dynamic> data = {};
  List<String> lines = [];
  int heap = 2;
  bool consent = false, polling = false, pending = false;
  String? failure;
  String get phase => data['phase'] ?? 'new';
  bool get accepted => data['agreed'] == true;
  bool get active => phase == 'running';
  bool get busy => !['ready', 'stopped', 'error'].contains(phase);
  String get uptime {
    final t = Duration(seconds: data['uptime'] ?? 0);
    return '${t.inHours}:${(t.inMinutes % 60).toString().padLeft(2, "0")}:${(t.inSeconds % 60).toString().padLeft(2, "0")}';
  }

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addObserver(this);
    listen();
  }

  void listen() {
    timer?.cancel();
    unawaited(refresh());
    timer = Timer.periodic(const Duration(milliseconds: 850), (_) => refresh());
  }

  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    if (state == AppLifecycleState.resumed) listen();
    if (state == AppLifecycleState.paused) timer?.cancel();
  }

  Future<void> refresh() async {
    if (polling || !mounted) return;
    polling = true;
    try {
      final value = await channel.invokeMapMethod<dynamic, dynamic>('status', {
        'since': data['revision'] ?? -1,
      });
      if (!mounted || value == null) return;
      setState(() {
        data = value;
        if (value['lines'] is List) lines = (value['lines'] as List).cast<String>();
        if (busy) heap = value['heap'] ?? 2;
      });
    } on PlatformException catch (_) {
      if (mounted) setState(() => failure = 'operation');
    } finally {
      polling = false;
    }
  }

  Future<void> action(String name, [Map<String, dynamic>? params]) async {
    if (pending) return;
    setState(() {
      pending = true;
      failure = null;
    });
    try {
      final value = await channel.invokeMethod<dynamic>(name, params);
      if (name == 'command') {
        if (value == true) {
          input.clear();
        } else {
          failure = 'operation';
        }
      }
    } on PlatformException catch (e) {
      failure = name == 'terms' ? 'terms' : e.code;
    } finally {
      if (mounted) setState(() => pending = false);
      await refresh();
    }
  }

  Future<void> start() async {
    if (data['java'] == '') return action('probe');
    if (!consent && !accepted) {
      setState(() => failure = 'eula');
      return;
    }
    await action('start', {'agreed': consent, 'heap': heap});
  }

  Future<void> send(String cmd) async {
    if (cmd.isEmpty) return;
    final stop = cmd == 'stop';
    if (!await confirm(
          context,
          stop ? '停止「口袋小镇」' : '发送命令',
          stop ? '保存存档并断开玩家连接。' : cmd,
          stop ? '保存并停止' : '发送',
          danger: stop,
        ) ||
        !mounted) {
      return;
    }
    await action('command', {'command': cmd});
  }

  @override
  void dispose() {
    timer?.cancel();
    WidgetsBinding.instance.removeObserver(this);
    input.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final s = context.skin;
    final problem = failure ?? data['error'];
    final hint = problem == 'eula' ? '请先阅读并同意 Minecraft EULA' : problems[problem];
    final address = data['address'] as String? ?? '';
    final progress = data['progress'] as int? ?? 0;
    final javaReady = (data['java'] as String? ?? '').isNotEmpty;
    return CupertinoPageScaffold(
      child: SafeArea(
        child: Column(
          children: [
            const Header('用手机开服', large: true),
            Expanded(
              child: ScrollBody([
                const GroupLabel('这台手机', icon: CupertinoIcons.device_phone_portrait, note: 'Android · 实验功能'),
                Panel(
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.stretch,
                    children: [
                      Panel(
                        inset: 10,
                        color: s.hint,
                        child: Row(
                          children: [
                            Panel(
                              inset: 20,
                              padding: const EdgeInsets.all(10),
                              child: Image.asset(
                                'assets/vanilla.png',
                                width: 32,
                                height: 32,
                                filterQuality: FilterQuality.none,
                              ),
                            ),
                            const SizedBox(width: 10),
                            Expanded(
                              child: Column(
                                crossAxisAlignment: CrossAxisAlignment.start,
                                children: [
                                  Text(
                                    '口袋小镇',
                                    style: type(17, color: s.ink, weight: FontWeight.w600),
                                  ),
                                  Text('Vanilla 1.21.11', style: type(13, color: s.muted)),
                                ],
                              ),
                            ),
                            Text(
                              states[phase] ?? '',
                              style: type(13, color: active || phase == 'ready' ? s.success : s.muted),
                            ),
                          ],
                        ),
                      ),
                      Option('内置 Java 21', glyph: CupertinoIcons.cube, note: javaReady ? '自检通过' : '准备中'),
                      if (!active) const Option('联机范围', glyph: CupertinoIcons.wifi, note: '同一局域网'),
                      if (active) ...[
                        Option('运行时长', glyph: CupertinoIcons.clock, note: uptime),
                        Row(
                          children: [
                            Expanded(
                              child: Padding(
                                padding: const EdgeInsets.symmetric(horizontal: 8),
                                child: Text(address, style: type(17, color: s.ink, mono: true)),
                              ),
                            ),
                            CopyButton(address),
                          ],
                        ),
                      ],
                      if (!busy) ...[
                        Padding(
                          padding: const EdgeInsets.symmetric(horizontal: 8),
                          child: Text('内存上限', style: type(15, color: s.ink)),
                        ),
                        Segments(
                          const ['1 GB', '2 GB', '3 GB'],
                          heap - 1,
                          (i) => setState(() => heap = i + 1),
                        ),
                      ],
                      if (data['world'] == true)
                        const Option('存档', glyph: CupertinoIcons.archivebox, note: '已保留'),
                    ],
                  ),
                ),
                gap,
                if (hint != null) ...[Hint(hint, error: true), gap],
                if (!accepted) ...[
                  Group([
                    Option('Minecraft EULA', glyph: CupertinoIcons.doc_text, onTap: () => action('terms')),
                    Option(
                      '同意 Minecraft EULA',
                      trailing: CupertinoSwitch(
                        value: consent,
                        onChanged: pending
                            ? null
                            : (v) => setState(() {
                                consent = v;
                                failure = null;
                              }),
                      ),
                    ),
                  ]),
                  const SizedBox(height: 8),
                  const Hint('首次开服通过 Wi-Fi 下载约 54 MiB。熄屏或过热可能中断开服。'),
                  gap,
                ],
                if (active || phase == 'starting') ...[
                  Pill(
                    '停止服务器',
                    tone: Tone.destructive,
                    wide: true,
                    glyph: CupertinoIcons.stop_fill,
                    onTap: () => send('stop'),
                  ),
                ] else if (busy) ...[
                  Panel(
                    child: Row(
                      mainAxisAlignment: MainAxisAlignment.center,
                      children: [
                        const CupertinoActivityIndicator(),
                        const SizedBox(width: 10),
                        Text(
                          phase == 'downloading' ? '下载服务端 · $progress%' : states[phase] ?? '',
                          style: type(16, color: s.ink),
                        ),
                      ],
                    ),
                  ),
                ] else
                  Pill(
                    javaReady ? '一键开服' : '重新自检',
                    tone: !javaReady || consent || accepted ? Tone.primary : Tone.normal,
                    wide: true,
                    glyph: CupertinoIcons.play_fill,
                    busy: pending,
                    onTap: start,
                  ),
                if (active || lines.isNotEmpty) ...[
                  gap,
                  Panel(
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.stretch,
                      children: [
                        Padding(
                          padding: const EdgeInsets.only(left: 8, bottom: 8, top: 4),
                          child: Text(
                            '控制台',
                            style: type(16, color: s.ink, weight: FontWeight.w600),
                          ),
                        ),
                        Panel(
                          inset: 10,
                          color: Skin.console,
                          child: SizedBox(
                            height: 170,
                            child: ListView.builder(
                              reverse: true,
                              itemCount: lines.length,
                              itemBuilder: (context, i) => Text(
                                lines[lines.length - i - 1],
                                style: type(12, color: Skin.log, mono: true).copyWith(height: 1.55),
                              ),
                            ),
                          ),
                        ),
                        if (active) ...[
                          const SizedBox(height: 8),
                          Row(
                            children: [
                              Expanded(
                                child: CupertinoTextField(
                                  controller: input,
                                  placeholder: '输入命令',
                                  autocorrect: false,
                                  padding: const EdgeInsets.all(12),
                                  style: type(16, color: s.ink, mono: true),
                                  placeholderStyle: type(16, color: s.muted),
                                  maxLength: 1024,
                                  decoration: BoxDecoration(
                                    color: s.control,
                                    borderRadius: BorderRadius.circular(28),
                                  ),
                                  onSubmitted: (v) => send(v.trim()),
                                ),
                              ),
                              const SizedBox(width: 8),
                              GlyphButton(
                                CupertinoIcons.arrow_up,
                                '发送命令',
                                () => send(input.text.trim()),
                                tone: Tone.primary,
                              ),
                            ],
                          ),
                        ],
                      ],
                    ),
                  ),
                ],
              ], bottom: 22),
            ),
          ],
        ),
      ),
    );
  }
}
