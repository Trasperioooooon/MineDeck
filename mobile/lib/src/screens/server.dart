import 'package:flutter/widgets.dart';

import '../../l10n/words.dart';
import '../bridge.dart';
import '../connect/connect.dart';
import '../fleet.dart';
import '../kit/controls.dart';
import '../kit/ico.dart';
import '../kit/routes.dart';
import '../kit/screen.dart';
import '../kit/sheet.dart';
import '../kit/skin.dart';
import '../kit/surfaces.dart';
import '../local_host.dart';
import '../log.dart';
import '../models.dart';
import '../parts.dart';
import 'backups.dart';
import 'console.dart';
import 'home.dart';
import 'local.dart';
import 'players.dart';
import 'power.dart';
import 'world.dart';

/// 从封面条打开时传入它的位置，封面由此展开成整页。
Future<void> openServer(BuildContext context, Machine m, String name, {Rect? from}) =>
    Navigator.of(context).push(ExpandRoute<void>((_) => ServerPage(m, name), from: from));

class ServerPage extends StatelessWidget {
  const ServerPage(this.host, this.name, {super.key});
  final Machine host;
  final String name;

  @override
  Widget build(BuildContext context) {
    final f = context.fleet;
    final w = context.w;
    final m = host;
    final g = m.game(name);
    Future<void> refresh() => f.refresh(m, forceAddresses: true);
    if (g == null) {
      return Screen(
        title: name,
        refresh: m.ready ? refresh : null,
        children: [if (m.ready) Blank(w.errorServerMissing) else HostNotice(m)],
      );
    }
    final local = m.local ? f.local : null;
    final failed = m.ready && g.stopped && g.error.isNotEmpty;
    final making = local != null && !local.running && !local.stopped && local.phase != 'stopping';
    return Screen(
      title: name,
      refresh: refresh,
      trailing: IconKey('more', w.actionMore, m.ready ? () => _more(context, g) : null),
      hero: Fade(
        tone: Fade.toneOf(g.core),
        sink: true,
        child: CoverHead(
          tile: CoreTile(g.core, size: 76, curve: 22),
          title: g.name,
          note: '${gameKind(g)} · ${hostName(context, m)}',
          state: GameState.of(m, g, busy: m.ready && isBusy(context, m, g), size: Scale.sub),
        ),
      ),
      actions: _actions(context, g),
      // 重新连接后，订阅和列表都从头来过，不沿用旧连接的内容。
      children: spaced([
        if (!m.ready) HostNotice(m, action: false),
        if (failed) StartFailure(m, g),
        if (making) Panel(padding: const EdgeInsets.all(18), child: StartSteps(local)),
        if (m.ready) ...[_Facts(g), _Join(m, g)],
        _LogCard(m, name, key: ValueKey(m.generation)),
        if (m.ready)
          Rows([
            PlayersLine(m, name),
            if (local == null)
              BackupsLine(m, name)
            else ...[
              Line(w.world, icon: 'map', note: w.worldContents, onTap: () => openWorld(context)),
              if (local.stopped && local.heaps.length > 1)
                Line(
                  w.localMemory,
                  icon: 'gear',
                  value: '${local.heap} GB',
                  onTap: local.busy ? null : () => pickMemory(context, local),
                ),
              Line(
                w.power,
                icon: 'bolt',
                value: local.confirmed ? w.powerDone : null,
                onTap: () => openPower(context),
              ),
            ],
          ]),
      ]),
    );
  }

  List<Widget> _actions(BuildContext context, Game g) {
    final w = context.w;
    final m = host;
    if (m.connecting) return const [];
    if (!m.ready) {
      return [Pill(w.actionReconnect, icon: 'refresh', big: true, onTap: () => reconnect(context, m))];
    }
    final local = m.local ? context.fleet.local! : null;
    final busy = isBusy(context, m, g);
    final step = local == null ? '' : exportWord(w, local.exportStep);
    if (step.isNotEmpty) return [Pill(step, big: true)];
    Widget stop() => Pill(
      w.actionStop,
      icon: 'stop',
      tone: Tone.danger,
      big: true,
      onTap: busy ? null : () => operate(context, m, g, 'stop'),
    );
    return switch (g.status) {
      'stopped' => [
        Pill(
          w.actionStartServer,
          icon: 'play',
          tone: Tone.solid,
          big: true,
          busy: busy,
          onTap: () => operate(context, m, g, 'start'),
        ),
      ],
      'running' => [
        Pill(
          w.actionRestart,
          icon: 'refresh',
          big: true,
          onTap: busy ? null : () => operate(context, m, g, 'restart'),
        ),
        stop(),
      ],
      'starting' => [Pill(w.stateStarting, big: true), stop()],
      // 手机上正在准备或下载，还没有存档和玩家，直接取消。
      'installing' when local != null => [
        Pill(w.actionCancel, icon: 'x', big: true, onTap: busy ? null : () => cancelStart(context)),
      ],
      _ => [Pill(GameState.word(w, g.status, false), big: true)],
    };
  }

  Future<void> _more(BuildContext context, Game g) async {
    final m = host;
    // 换网或停服后地址会撤回，弹层里的入口跟着消失，点的时候也以当时的地址为准。
    JoinAddress? address() {
      final now = m.game(name);
      return !m.ready || now == null ? null : m.addresses.forGame(m.profile, now);
    }

    final act = await showSheet<String>(context, (sheet) {
      final w = sheet.w;
      final now = current(sheet, m, g);
      final join = address();
      Line item(String id, String icon, String title, [String? note]) => Line(
        title,
        icon: icon,
        note: note,
        end: const SizedBox.shrink(),
        onTap: () => Navigator.pop(sheet, id),
      );
      return SheetBody(
        children: [
          ServerStrip(now, small: true, note: gameKind(now)),
          const SizedBox(height: 10),
          if (join != null) ...[
            item('copy', 'copy', w.addressCopy, join.value),
            item('share', 'share', w.addressShare),
          ],
          item('refresh', 'refresh', w.actionRefresh),
        ],
      );
    });
    if (act == null || !context.mounted) return;
    final join = address();
    switch (act) {
      case 'copy' when join != null:
        await copyText(join.value);
      case 'share' when join != null:
        await shareAddress(context, g, join);
      default:
        await context.fleet.refresh(m, forceAddresses: true);
    }
  }
}

/// 各块之间统一隔开 10。
List<Widget> spaced(List<Widget> blocks) => [
  for (final (i, block) in blocks.indexed)
    Padding(
      key: block.key == null ? null : ValueKey((block.key, 'gap')),
      padding: EdgeInsets.only(top: i == 0 ? 0 : 10),
      child: block,
    ),
];

/// 人数、运行时间、内存。文字放大后改为逐行排列。
class _Facts extends StatelessWidget {
  const _Facts(this.g);
  final Game g;

  @override
  Widget build(BuildContext context) {
    final s = context.skin;
    final w = context.w;
    final big = face(19, color: s.text, weight: bold, mono: true, height: 1.25);
    final unit = face(14, color: s.muted);
    Widget number(String value, [String tail = '']) => Text.rich(
      TextSpan(
        text: value,
        style: big,
        children: [TextSpan(text: tail, style: unit)],
      ),
      maxLines: 1,
    );
    final gb = g.memory % 1024 == 0;
    final items = [
      (10, w.statPlayers, number(g.running ? '${g.online}' : '0', g.capacity > 0 ? ' / ${g.capacity}' : '')),
      (12, w.statUptime, g.running ? Uptime(g.uptime, style: big) : number('—')),
      (
        9,
        w.statMemory,
        g.memory <= 0 ? number('—') : number('${gb ? g.memory ~/ 1024 : g.memory}', gb ? ' GB' : ' MB'),
      ),
    ];
    if (context.roomy) {
      return Rows([
        for (final (_, label, value) in items)
          Padding(
            padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 9),
            child: Wrap(
              alignment: WrapAlignment.spaceBetween,
              crossAxisAlignment: WrapCrossAlignment.center,
              spacing: 12,
              children: [
                Text(label, style: face(Scale.sub, color: s.muted)),
                value,
              ],
            ),
          ),
      ]);
    }
    return IntrinsicHeight(
      child: Row(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          for (final (i, (flex, label, value)) in items.indexed) ...[
            if (i > 0) const SizedBox(width: 8),
            Expanded(
              flex: flex,
              child: Panel(
                curve: Corner.cover,
                padding: const EdgeInsets.fromLTRB(14, 12, 10, 12),
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  mainAxisAlignment: MainAxisAlignment.spaceBetween,
                  children: [
                    Text(
                      label,
                      maxLines: 2,
                      overflow: TextOverflow.ellipsis,
                      style: face(Scale.tiny, color: s.muted, height: 1.25),
                    ),
                    const SizedBox(height: 3),
                    FittedBox(fit: BoxFit.scaleDown, alignment: Alignment.centerLeft, child: value),
                  ],
                ),
              ),
            ),
          ],
        ],
      ),
    );
  }
}

class _Join extends StatelessWidget {
  const _Join(this.m, this.g);
  final Machine m;
  final Game g;

  @override
  Widget build(BuildContext context) {
    final s = context.skin;
    final w = context.w;
    final address = m.addresses.forGame(m.profile, g);
    if (address == null) {
      return Panel(
        curve: Corner.block,
        padding: const EdgeInsets.all(16),
        child: Text(g.running ? w.addressNone : w.addressStopped, style: face(Scale.sub, color: s.muted)),
      );
    }
    return Panel(
      curve: Corner.block,
      padding: const EdgeInsets.fromLTRB(16, 12, 10, 12),
      child: Row(
        children: [
          Expanded(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Text(addressLabel(w, address), style: face(Scale.small, color: s.muted)),
                const SizedBox(height: 2),
                Text(
                  address.value,
                  style: face(Scale.body, color: s.text, weight: bold, mono: true),
                ),
              ],
            ),
          ),
          const SizedBox(width: 6),
          CopyKey(address.value),
          const SizedBox(width: 6),
          Builder(
            builder: (key) =>
                IconKey('share', w.addressShare, () => shareAddress(key, g, address), tint: true),
          ),
        ],
      ),
    );
  }
}

/// 控制台的最近三行，点开进入控制台。
class _LogCard extends StatefulWidget {
  const _LogCard(this.host, this.name, {super.key});
  final Machine host;
  final String name;
  @override
  State<_LogCard> createState() => _LogCardState();
}

class _LogCardState extends State<_LogCard> {
  LogFeed? feed;

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    feed ??= LogFeed(context.fleet, widget.host, widget.name, limit: 3);
    feed!.follow(context.live && widget.host.ready);
  }

  @override
  void dispose() {
    feed?.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final s = context.skin.terminal;
    final w = context.w;
    final shape = Corner.shape(Corner.block);
    return Tap(
      onTap: () => openConsole(context, widget.host, widget.name),
      shape: shape,
      child: Container(
        padding: const EdgeInsets.fromLTRB(16, 14, 16, 15),
        decoration: ShapeDecoration(color: s.termBg, shape: shape, shadows: context.skin.low),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            Row(
              children: [
                Ico('console', size: 17, color: s.termCmd),
                const SizedBox(width: 9),
                Expanded(
                  child: Text(
                    w.console,
                    style: face(Scale.body, color: s.text, weight: bold),
                  ),
                ),
                Ico('chevronRight', size: 14, color: s.muted),
              ],
            ),
            const SizedBox(height: 9),
            ListenableBuilder(
              listenable: feed!,
              builder: (context, _) {
                final lines = feed!.lines;
                final broken = feed!.issue != null || !widget.host.ready;
                if (lines.isEmpty) {
                  return Text(
                    broken ? w.errorLogStream : w.consoleWaiting,
                    style: face(Scale.small, color: broken ? s.termWarn : s.muted),
                  );
                }
                return Column(
                  crossAxisAlignment: CrossAxisAlignment.stretch,
                  children: [
                    for (final line in lines)
                      Text.rich(
                        logSpan(s, line.length > 320 ? line.substring(0, 320) : line),
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                        style: face(12, mono: true, height: 1.65),
                      ),
                  ],
                );
              },
            ),
          ],
        ),
      ),
    );
  }
}

/// 上次启动失败的原文。手机上开服失败时附最近的日志，被系统中断的给出后台设置入口。
Future<void> showFailure(BuildContext context, Machine m, Game g) async {
  final local = m.local ? context.fleet.local! : null;
  final act = await showSheet<String>(context, (sheet) {
    final w = sheet.w;
    final detail = local?.logDetail ?? g.error;
    return SheetBody(
      title: local == null ? w.lastStartFailed : issueText(w, DeckError('host.${local.error}')),
      keys: [
        if (g.stopped)
          Pill(
            w.actionStartServer,
            icon: 'play',
            tone: Tone.solid,
            big: true,
            onTap: () => Navigator.pop(sheet, 'start'),
          ),
        if (local?.error == 'interrupted')
          Pill(w.power, icon: 'bolt', big: true, onTap: () => Navigator.pop(sheet, 'power')),
        SheetDismiss(w.actionClose),
      ],
      children: [if (detail.isNotEmpty) RawText(detail)],
    );
  });
  if (act == null || !context.mounted) return;
  if (act == 'power') return openPower(context);
  final now = m.game(g.name);
  if (now != null && now.stopped) await operate(context, m, now, 'start');
}

/// 手机导出存档的当前步骤，没有在导出时为空。
String exportWord(Words w, String step) => switch (step) {
  '' => '',
  'saving' => w.exportSaving,
  'packing' => w.exportPacking,
  'verifying' => w.exportVerifying,
  'picking' => w.exportPicking,
  'writing' => w.exportWriting,
  _ => w.stateWorking,
};

/// 手机上从准备到就绪的三步。
class StartSteps extends StatelessWidget {
  const StartSteps(this.host, {super.key});
  final LocalHost host;

  @override
  Widget build(BuildContext context) {
    final s = context.skin;
    final w = context.w;
    final (at, value) = switch (host.phase) {
      'preparing' => (0, .08),
      'checking' => (1, .17),
      'downloading' => (1, .17 + .58 * host.progress / 100),
      _ => (2, .8),
    };
    final steps = [w.stepJava, w.stepDownload, w.stepLoad];
    // 总进度和当前步骤的百分比不同，读屏只读当前这一步。
    return Semantics(
      liveRegion: true,
      label: host.phase == 'downloading' ? '${steps[at]} ${host.progress}%' : steps[at],
      excludeSemantics: true,
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          PixelBar(value),
          const SizedBox(height: 22),
          for (final (i, text) in steps.indexed)
            Padding(
              padding: EdgeInsets.only(top: i == 0 ? 0 : 14),
              child: Row(
                children: [
                  Lamp(
                    i == at
                        ? s.accent
                        : i < at
                        ? s.text
                        : s.faint,
                    blink: i == at,
                    size: 10,
                  ),
                  const SizedBox(width: 12),
                  Expanded(
                    child: Text(
                      text,
                      style: face(
                        Scale.body,
                        color: i == at
                            ? s.accentText
                            : i < at
                            ? s.text
                            : s.muted,
                        weight: i == at ? bold : regular,
                      ),
                    ),
                  ),
                  if (i == 1 && host.phase == 'downloading')
                    Text('${host.progress}%', style: face(Scale.sub, color: s.accentText, mono: true)),
                ],
              ),
            ),
        ],
      ),
    );
  }
}
