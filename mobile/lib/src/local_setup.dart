import 'package:flutter/cupertino.dart';

import 'bridge.dart';
import 'cards.dart';
import 'host_symbol.dart';
import 'local_host.dart';
import 'server.dart';
import 'skin.dart';
import 'widgets.dart';
import 'words.dart';

Future<void> showLocalSetup(BuildContext context) async {
  if (!context.fleet.canCreate) return;
  await Navigator.of(context).push(CupertinoPageRoute<void>(builder: (_) => const _Setup()));
}

class _Setup extends StatefulWidget {
  const _Setup();
  @override
  State<_Setup> createState() => _SetupState();
}

class _SetupState extends State<_Setup> {
  bool consent = false, sending = false;
  late int memory = context.fleet.local!.heap;
  String? error;

  Future<void> _begin() async {
    if (sending) return;
    final host = context.fleet.local!;
    if (!host.wifi || !consent) {
      setState(() => error = host.wifi ? 'terms' : 'wifi');
      return;
    }
    final name = context.t('口袋小镇');
    setState(() {
      sending = true;
      error = null;
    });
    try {
      await host.create(name, memory, agreed: consent);
    } catch (e) {
      if (mounted) await showIssue(context, e);
    } finally {
      if (mounted) setState(() => sending = false);
    }
  }

  Future<void> _terms() async {
    try {
      await context.fleet.local!.terms();
    } catch (e) {
      if (mounted) await showIssue(context, e);
    }
  }

  @override
  Widget build(BuildContext context) {
    final fleet = context.fleet;
    final s = context.skin;
    final t = context.t;
    // 两个标签都可能保存着首次开服页。任一入口创建成功后均展示同一台服务器。
    if (fleet.phone case final phone?) {
      return ServerPage(host: phone, name: phone.servers.single.name, section: 0);
    }
    final host = fleet.local!;
    final connected = host.wifi;
    final agreement = Row(
      children: [
        Expanded(
          child: CupertinoButton(
            padding: EdgeInsets.zero,
            alignment: Alignment.centerLeft,
            onPressed: _terms,
            child: Row(
              children: [
                Flexible(
                  child: Text(t('同意 Minecraft EULA'), style: type(16, color: s.accent)),
                ),
                const SizedBox(width: 4),
                Icon(CupertinoIcons.arrow_up_right_square, size: 16, color: s.accent),
              ],
            ),
          ),
        ),
        const SizedBox(width: 6),
        Semantics(
          label: t('同意 Minecraft EULA'),
          child: CupertinoSwitch(
            activeTrackColor: s.solid,
            value: consent,
            onChanged: sending
                ? null
                : (v) => setState(() {
                    consent = v;
                    error = null;
                  }),
          ),
        ),
      ],
    );
    return ColoredBox(
      color: s.bg,
      child: Column(
        children: [
          Header(t('本机开服')),
          Expanded(
            child: ScrollBody([
              Panel(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.stretch,
                  children: [
                    Cover(host.game, setup: true),
                    Option(t('运行环境'), glyph: CupertinoIcons.cube, note: t('内置 Java 21')),
                    const _Rule(),
                    Option(
                      t(connected ? '联机范围' : '请连接 Wi-Fi'),
                      glyph: CupertinoIcons.wifi,
                      danger: !connected,
                      note: t(connected ? '同一局域网' : '重新检查'),
                      onTap: connected
                          ? null
                          : () async {
                              await host.refresh();
                              if (mounted) setState(() => error = host.wifi ? null : 'wifi');
                            },
                    ),
                    const _Rule(),
                    Padding(
                      padding: const EdgeInsets.fromLTRB(8, 12, 8, 0),
                      child: Column(
                        crossAxisAlignment: CrossAxisAlignment.start,
                        children: [
                          Text(t('内存上限'), style: type(17, color: s.ink)),
                          const SizedBox(height: 5),
                          // 档位由设备内存决定。只有一档可用时直接显示，不给选择。
                          if (host.heaps.length == 1)
                            Text('${host.heaps.single} GB', style: type(17, color: s.muted))
                          else
                            Segments(
                              [for (final gb in host.heaps) '$gb GB'],
                              host.heaps.indexOf(memory).clamp(0, host.heaps.length - 1),
                              (index) {
                                if (!sending) setState(() => memory = host.heaps[index]);
                              },
                            ),
                        ],
                      ),
                    ),
                  ],
                ),
              ),
              gap,
              const Group([PowerOption()]),
              gap,
              Panel(padding: const EdgeInsets.symmetric(horizontal: 18, vertical: 6), child: agreement),
              if (error == 'terms' || error == 'wifi' && !connected)
                Hint(context.issue(DeckError('host.$error')), error: true),
              const SizedBox(height: 5),
              Hint(t('首次开服通过 Wi-Fi 下载约 54 MiB 的服务端。')),
              gap,
              Pill(
                t('一键开服'),
                glyph: CupertinoIcons.play_fill,
                tone: Tone.primary,
                wide: true,
                busy: sending,
                onTap: _begin,
              ),
            ], refresh: host.refresh),
          ),
        ],
      ),
    );
  }
}

class _Rule extends StatelessWidget {
  const _Rule();
  @override
  Widget build(BuildContext context) => Container(
    height: 1 / MediaQuery.devicePixelRatioOf(context),
    margin: const EdgeInsets.symmetric(horizontal: 8),
    color: context.skin.rule,
  );
}

class PowerOption extends StatelessWidget {
  const PowerOption({super.key});
  @override
  Widget build(BuildContext context) => Option(
    context.t('后台运行'),
    glyph: CupertinoIcons.battery_75_percent,
    note: context.t(context.fleet.local!.confirmed ? '已手动确认' : '设置指引'),
    onTap: () => showPowerGuide(context),
  );
}

Future<void> showPowerGuide(BuildContext context) async {
  await Navigator.of(context).push(CupertinoPageRoute<void>(builder: (_) => const _PowerGuide()));
}

class _PowerGuide extends StatefulWidget {
  const _PowerGuide();
  @override
  State<_PowerGuide> createState() => _PowerGuideState();
}

class _PowerGuideState extends State<_PowerGuide> {
  bool alternate = false, visited = false, opening = false;
  String? failure;

  Future<void> _open() async {
    if (opening) return;
    final host = context.fleet.local!;
    setState(() {
      opening = true;
      failure = null;
    });
    try {
      if (host.confirmed) await host.confirmPower(false);
      if (!mounted) return;
      await host.openSettings();
      if (mounted) setState(() => visited = true);
    } catch (e) {
      if (mounted) {
        setState(() {
          failure = context.issue(e);
          visited = true;
        });
      }
    } finally {
      if (mounted) setState(() => opening = false);
    }
  }

  Future<void> _mark() async {
    try {
      await context.fleet.local!.confirmPower(true);
      if (mounted) Navigator.of(context).pop();
    } catch (e) {
      if (mounted) await showIssue(context, e);
    }
  }

  @override
  Widget build(BuildContext context) {
    final s = context.skin;
    final t = context.t;
    final host = context.fleet.local!;
    final vivo = host.vivo && !alternate;
    final steps = vivo
        ? ['打开 MineDeck 的应用信息', '进入「电量」→「后台耗电管理」', '选择「允许后台耗电」']
        : ['长按 MineDeck 图标，打开应用信息', '查找「电池」或「电量」', '允许后台运行，或选择「不受限制」'];
    final returned = visited || host.confirmed;
    return ColoredBox(
      color: s.bg,
      child: Column(
        children: [
          Header(t('后台运行')),
          Expanded(
            child: ScrollBody([
              HostHeading(HostSymbol.power, t('允许后台耗电'), t('切到后台时，系统可能会暂停服务器。')),
              gap,
              GroupLabel(t(vivo ? 'vivo 设置步骤' : 'Android 设置步骤'), icon: CupertinoIcons.device_phone_portrait),
              Group([
                for (final (i, step) in steps.indexed)
                  ConstrainedBox(
                    constraints: const BoxConstraints(minHeight: 50),
                    child: Padding(
                      padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 8),
                      child: Row(
                        children: [
                          DecoratedBox(
                            decoration: BoxDecoration(shape: BoxShape.circle, color: s.hint),
                            child: SizedBox.square(
                              dimension: context.big ? 34 : 27,
                              child: Center(
                                child: Text(
                                  '${i + 1}',
                                  style: type(13, weight: FontWeight.w600, color: s.accent),
                                ),
                              ),
                            ),
                          ),
                          const SizedBox(width: 12),
                          Expanded(
                            child: Text(t(step), style: type(15, color: s.ink)),
                          ),
                        ],
                      ),
                    ),
                  ),
                if (host.vivo)
                  CupertinoButton(
                    padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 6),
                    onPressed: () => setState(() => alternate = !alternate),
                    child: Text(
                      t(vivo ? '找不到这些选项' : '查看 vivo 设置步骤'),
                      textAlign: TextAlign.center,
                      style: type(14, color: s.accent),
                    ),
                  ),
              ]),
              const SizedBox(height: 6),
              if (failure != null) Hint(failure!, warning: true),
              Hint(t(returned ? '请手动确认。MineDeck 无法读取这项设置。' : '耗电量可能增加。熄屏后仍可能中断。')),
              gap,
              Pill(
                t(returned ? '我已设置' : '前往系统设置'),
                glyph: returned ? CupertinoIcons.check_mark : CupertinoIcons.arrow_up_right_square,
                tone: Tone.primary,
                busy: opening,
                wide: true,
                onTap: returned ? _mark : _open,
              ),
              CupertinoButton(
                padding: const EdgeInsets.all(8),
                onPressed: returned ? _open : () => Navigator.of(context).pop(),
                child: Text(
                  t(returned ? '重新打开系统设置' : '暂不设置'),
                  textAlign: TextAlign.center,
                  style: type(16, color: s.accent),
                ),
              ),
            ]),
          ),
        ],
      ),
    );
  }
}

/// 本机开服的后台设置、存档与导出结果使用同一组标题和说明间距。
class HostHeading extends StatelessWidget {
  const HostHeading(this.symbol, this.title, this.subtitle, {this.rows = const [], super.key});
  final HostSymbol symbol;
  final String title, subtitle;
  final List<Widget> rows;

  @override
  Widget build(BuildContext context) {
    final s = context.skin;
    return Panel(
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Padding(
            padding: const EdgeInsets.symmetric(vertical: 14, horizontal: 10),
            child: Column(
              children: [
                CustomPaint(size: const Size.square(68), painter: HostIllustration(symbol, s)),
                const SizedBox(height: 10),
                Text(
                  title,
                  textAlign: TextAlign.center,
                  style: type(22, color: s.ink, weight: FontWeight.w600),
                ),
                const SizedBox(height: 6),
                Text(
                  subtitle,
                  textAlign: TextAlign.center,
                  style: type(15, color: s.muted),
                ),
              ],
            ),
          ),
          for (final row in rows) ...[const _Rule(), row],
        ],
      ),
    );
  }
}

class HostStatusLine extends StatelessWidget {
  const HostStatusLine(this.host, {super.key});
  final LocalHost host;
  @override
  Widget build(BuildContext context) {
    final t = context.t;
    final msg = switch (host.exportStep.isEmpty ? host.phase : host.exportStep) {
      'preparing' => t('准备内置 Java'),
      'checking' => t('校验服务端'),
      'downloading' => t('下载服务端 · {n}%', {'n': '${host.progress}'}),
      'starting' => t('启动中'),
      'stopping' => t('停止中'),
      'saving' => t('保存世界并停服'),
      'packing' => t('正在压缩存档'),
      'verifying' => t('正在校验存档'),
      'picking' => t('选择保存位置'),
      'writing' => t('正在写入存档'),
      _ => t('处理中'),
    };
    return Semantics(
      liveRegion: true,
      child: Panel(
        child: Padding(
          padding: const EdgeInsets.all(12),
          child: Row(
            children: [
              const CupertinoActivityIndicator(),
              const SizedBox(width: 12),
              Expanded(
                child: Text(msg, style: type(16, color: context.skin.ink)),
              ),
            ],
          ),
        ),
      ),
    );
  }
}
