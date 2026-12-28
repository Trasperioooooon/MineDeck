import 'package:flutter/cupertino.dart';
import 'package:share_plus/share_plus.dart';

import 'app.dart';
import 'bridge.dart';
import 'cards.dart';
import 'console.dart';
import 'fleet.dart';
import 'local_host.dart';
import 'local_setup.dart';
import 'local_world.dart';
import 'models.dart';
import 'records.dart';
import 'skin.dart';
import 'widgets.dart';
import 'words.dart';

class ServerPage extends StatefulWidget {
  const ServerPage({super.key, required this.host, required this.name, required this.section});
  final Machine host;
  final String name;
  final int section;
  @override
  State<ServerPage> createState() => _ServerPageState();
}

class _ServerPageState extends State<ServerPage> {
  late int section = widget.section;
  bool refreshing = false;
  Future<void> refresh() async {
    if (refreshing) return;
    setState(() => refreshing = true);
    try {
      await context.fleet.refresh(widget.host, forceAddresses: true);
    } finally {
      if (mounted) setState(() => refreshing = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final f = context.fleet;
    final m = widget.host;
    final g = m.game(widget.name);
    final local = m.local ? f.local : null;
    final active = TabActivity.of(context) && f.foreground;
    final keyboard = TabActivity.keyboardHeight(context);
    final compactInput =
        section == 1 &&
        keyboard > 0 &&
        MediaQuery.sizeOf(context).height - keyboard < 340 &&
        m.ready &&
        g != null;
    final t = context.t;
    return ColoredBox(
      color: context.skin.bg,
      child: Column(
        children: [
          if (!compactInput)
            Header(
              widget.name,
              subtitle: context.machineName(m),
              trailing: refreshing
                  ? const SizedBox.square(dimension: 44, child: CupertinoActivityIndicator())
                  : GlyphButton(
                      CupertinoIcons.arrow_clockwise,
                      t('刷新状态'),
                      m.canRefresh ? refresh : null,
                      glass: true,
                    ),
            ),
          if (!m.ready)
            Expanded(child: ScrollBody([HostStatus(m)]))
          else if (g == null)
            Expanded(child: ScrollBody([Hint(t('找不到服务器'), warning: true)], refresh: refresh))
          else ...[
            if (!compactInput)
              Padding(
                padding: EdgeInsets.fromLTRB(context.side, 0, context.side, 10),
                child: Segments([t('概览'), t('控制台'), t('玩家'), t(m.local ? '存档' : '备份')], section, (value) {
                  FocusScope.of(context).unfocus();
                  if (value != section) setState(() => section = value);
                }),
              ),
            Expanded(
              child: KeyedSubtree(
                key: ValueKey(m.generation),
                child: switch (section) {
                  1 => Console(host: m, game: g, active: active),
                  2 => PlayerPage(host: m, game: g, active: active),
                  3 =>
                    local == null
                        ? BackupPage(host: m, game: g, active: active)
                        : LocalWorld(active: active, overview: () => setState(() => section = 0)),
                  _ => ScrollBody([
                    if (local != null && local.error.isNotEmpty) ...[_LocalFailure(local), gap],
                    _Summary(m, g),
                    gap,
                    if (local != null &&
                        (!local.running && !local.stopped || local.exportStep.isNotEmpty)) ...[
                      HostStatusLine(local),
                      gap,
                    ],
                    if (g.running) ...[_Join(m, g), gap],
                    if (local != null) ...[_LocalActions(local, () => setState(() => section = 3)), gap],
                    if (local == null && g.stopped && g.error.isNotEmpty) ...[
                      Group([
                        Option(
                          t('上次启动失败'),
                          glyph: CupertinoIcons.exclamationmark_triangle,
                          danger: true,
                          onTap: () => showIssue(context, DeckError('startFailed', detail: g.error)),
                        ),
                      ]),
                      gap,
                    ],
                    Console(
                      host: m,
                      game: g,
                      active: active,
                      preview: true,
                      onExpand: () => setState(() => section = 1),
                    ),
                  ], refresh: refresh),
                },
              ),
            ),
          ],
        ],
      ),
    );
  }
}

class _LocalFailure extends StatelessWidget {
  const _LocalFailure(this.host);
  final LocalHost host;
  @override
  Widget build(BuildContext context) {
    final t = context.t;
    final problem = DeckError('host.${host.error}', detail: host.logDetail);
    return Group([
      Option(
        context.issue(problem),
        glyph: CupertinoIcons.exclamationmark_triangle,
        danger: true,
        note: host.logDetail.isEmpty ? null : t('详情'),
        onTap: host.logDetail.isEmpty ? null : () => showIssue(context, problem),
      ),
      if (host.error == 'interrupted')
        Option(t('查看后台运行指引'), glyph: CupertinoIcons.battery_75_percent, onTap: () => showPowerGuide(context)),
    ]);
  }
}

class _LocalActions extends StatelessWidget {
  const _LocalActions(this.host, this.openWorld);
  final LocalHost host;
  final VoidCallback openWorld;
  Future<void> _memory(BuildContext context) async {
    final selected = await choices(context, context.t('内存上限'), {
      for (var gb = 1; gb <= host.maxHeap; gb++) gb: '$gb GB',
    }, selected: host.heap);
    if (selected == null || selected == host.heap || !context.mounted) return;
    try {
      await host.setMemory(selected);
    } catch (e) {
      if (context.mounted) await showIssue(context, e);
    }
  }

  @override
  Widget build(BuildContext context) => Group([
    if (host.error != 'interrupted') const PowerOption(),
    if (host.stopped)
      Option(
        context.t('内存上限'),
        glyph: CupertinoIcons.settings,
        note: '${host.heap} GB',
        onTap: host.busy || host.maxHeap == 1 ? null : () => _memory(context),
      ),
    Option(context.t('导出存档'), glyph: CupertinoIcons.archivebox, note: 'ZIP', onTap: openWorld),
  ]);
}

class _Summary extends StatelessWidget {
  const _Summary(this.m, this.g);
  final Machine m;
  final Game g;

  @override
  Widget build(BuildContext context) {
    final s = context.skin;
    final busy = m.pending.contains(g.name) || m.local && context.fleet.local!.busy;
    final data = [
      (context.t('在线玩家'), g.running ? g.playerLabel : '—'),
      (context.t('运行时长'), g.running ? g.time : '—'),
      (context.t('内存上限'), g.memoryLabel),
    ];
    final vertical =
        context.big || MediaQuery.sizeOf(context).width < 355 || ['fr', 'de'].contains(context.lang);
    Widget label(String text) => Text(
      text,
      style: type(13, color: s.muted),
      textAlign: TextAlign.center,
    );
    Widget value(String text) => Text(
      text,
      style: type(17, color: s.ink, weight: FontWeight.w600),
      textAlign: TextAlign.center,
    );
    return Panel(
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Cover(g, busy: busy),
          if (m.local && g.stopped)
            const SizedBox(height: 10)
          else
            Padding(
              padding: const EdgeInsets.symmetric(vertical: 18, horizontal: 5),
              child: vertical
                  ? Column(
                      children: [
                        for (final (k, v) in data)
                          Padding(
                            padding: const EdgeInsets.symmetric(vertical: 4, horizontal: 4),
                            child: Row(
                              mainAxisAlignment: MainAxisAlignment.spaceBetween,
                              children: [
                                Flexible(child: label(k)),
                                const SizedBox(width: 6),
                                value(v),
                              ],
                            ),
                          ),
                      ],
                    )
                  : Row(
                      children: [
                        for (final (i, (k, v)) in data.indexed) ...[
                          if (i > 0) Container(width: .6, height: 40, color: s.rule),
                          Expanded(
                            flex: i == 1 ? 12 : 10,
                            child: Column(
                              children: [
                                label(k),
                                const SizedBox(height: 4),
                                FittedBox(fit: BoxFit.scaleDown, child: value(v)),
                              ],
                            ),
                          ),
                        ],
                      ],
                    ),
            ),
          if (g.stopped)
            Pill(
              context.t('启动服务器'),
              glyph: CupertinoIcons.play_fill,
              tone: Tone.primary,
              busy: busy,
              onTap: () => operation(context, m, g, 'start'),
            )
          else if (g.running || g.status == 'starting' || m.local && g.status == 'installing')
            Row(
              children: [
                Expanded(
                  child: Pill(
                    context.t('重启'),
                    glyph: CupertinoIcons.arrow_clockwise,
                    onTap: busy || !g.running ? null : () => operation(context, m, g, 'restart'),
                  ),
                ),
                const SizedBox(width: 10),
                Expanded(
                  child: Pill(
                    context.t('停止'),
                    glyph: CupertinoIcons.stop_fill,
                    tone: Tone.destructive,
                    onTap: busy ? null : () => operation(context, m, g, 'stop'),
                  ),
                ),
              ],
            ),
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
    final address = m.addresses.forGame(m.profile, g);
    if (address == null) return Panel(child: Hint(context.t('暂无可用联机地址')));
    final s = context.skin;
    final label = context.t(
      address.tunnel
          ? '公网隧道'
          : address.lan
          ? '局域网联机地址'
          : '公网联机 · 未验证',
    );
    final words = Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Text(label, style: type(13, color: s.muted)),
        const SizedBox(height: 3),
        Text(
          address.value,
          style: type(16, color: s.ink, mono: true, weight: FontWeight.w600),
        ),
      ],
    );
    final actions = Row(
      mainAxisSize: MainAxisSize.min,
      children: [
        CopyButton(address.value),
        const SizedBox(width: 6),
        Builder(
          builder: (source) => GlyphButton(CupertinoIcons.share, context.t('分享联机地址'), () async {
            final anchor = source.findRenderObject() as RenderBox;
            try {
              await SharePlus.instance.share(
                ShareParams(
                  text: '${g.name} · $label\n${address.value}',
                  sharePositionOrigin: anchor.localToGlobal(Offset.zero) & anchor.size,
                ),
              );
            } catch (e) {
              if (context.mounted) await showIssue(context, e);
            }
          }, tone: Tone.subtle),
        ),
      ],
    );
    return Panel(
      padding: const EdgeInsets.fromLTRB(18, 14, 14, 14),
      child: context.big || MediaQuery.sizeOf(context).width < 355
          ? Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                words,
                Align(alignment: Alignment.centerRight, child: actions),
              ],
            )
          : Row(
              children: [
                Expanded(child: words),
                const SizedBox(width: 6),
                actions,
              ],
            ),
    );
  }
}
