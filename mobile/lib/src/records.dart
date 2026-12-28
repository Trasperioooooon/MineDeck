import 'dart:async';

import 'package:flutter/cupertino.dart';

import 'bridge.dart';
import 'fleet.dart';
import 'models.dart';
import 'skin.dart';
import 'widgets.dart';
import 'words.dart';

/// 仅玩家列表需要定期刷新。保留已显示的内容，页面离开后丢弃旧请求。
abstract class _Records<W extends StatefulWidget, T> extends State<W> {
  late Fleet fleet;
  T? data;
  Object? error;
  bool loading = false, writing = false;
  int _seen = 0; // 读取列表时的修改次数，见 [Machine.changes]
  int get _changes => machine.changes[game.name] ?? 0;
  Timer? timer;
  int epoch = 0;
  bool get active;
  bool get poll => false;
  Machine get machine;
  Game get game;
  Future<T> fetch();
  Widget content(BuildContext context, T data);

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    fleet = context.fleet;
    if (!loading && data == null && error == null && active) _start();
  }

  void _start() {
    timer?.cancel();
    unawaited(load());
    if (poll) {
      timer = Timer.periodic(const Duration(seconds: 8), (_) {
        if (!writing) unawaited(load());
      });
    }
  }

  @override
  void didUpdateWidget(W oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (!active) {
      ++epoch;
      timer?.cancel();
      loading = false;
      timer = null;
    } else if (_seen != _changes || data == null && !loading && error == null || poll && timer == null) {
      _start();
    }
  }

  Future<void> load() async {
    if (!active || !mounted || loading) return;
    loading = true;
    _seen = _changes;
    final generation = ++epoch;
    try {
      final result = await fetch();
      if (mounted && epoch == generation) {
        setState(() {
          data = result;
          error = null;
        });
      }
    } catch (e) {
      if (mounted && epoch == generation) setState(() => error = e);
    } finally {
      if (epoch == generation) loading = false;
    }
  }

  Future<void> write(String action, {String? value, VoidCallback? success}) async {
    if (writing || machine.pending.contains(game.name)) return;
    setState(() => writing = true);
    Object? problem;
    try {
      await fleet.perform(machine, game.name, action, value: value);
      if (mounted) success?.call();
    } catch (e) {
      problem = e;
    }
    // 没有等到答复的备份或名单修改可能已经完成，同样重新读取列表。
    if (mounted && (problem == null || problem is DeckError && problem.unsettled)) {
      ++epoch;
      loading = false;
      await load();
    }
    if (!mounted) return;
    setState(() => writing = false);
    if (problem != null) await showIssue(context, problem);
  }

  @override
  void dispose() {
    timer?.cancel();
    ++epoch;
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final shown = data, problem = error;
    if (shown != null) {
      final body = content(context, shown);
      if (problem == null) return body;
      // 偶尔一次刷新失败时保留已有内容，只在上方说明，下一次成功后自动消失。
      return Column(
        children: [
          Padding(
            padding: EdgeInsets.fromLTRB(context.side, 0, context.side, 8),
            child: Hint(context.issue(problem), warning: true),
          ),
          Expanded(child: body),
        ],
      );
    }
    if (problem == null) return const Center(child: CupertinoActivityIndicator());
    return ScrollBody([
      Hint(context.issue(problem), error: true),
      gap,
      Pill(context.t('重试'), glyph: CupertinoIcons.arrow_clockwise, onTap: load),
    ]);
  }
}

class PlayerPage extends StatefulWidget {
  const PlayerPage({super.key, required this.host, required this.game, required this.active});
  final Machine host;
  final Game game;
  final bool active;
  @override
  State<PlayerPage> createState() => _PlayersState();
}

class _PlayersState extends _Records<PlayerPage, Players> {
  final field = TextEditingController();
  String? invalid;
  @override
  Machine get machine => widget.host;
  @override
  Game get game => widget.game;
  @override
  bool get active => widget.active;
  @override
  bool get poll => true;
  @override
  Future<Players> fetch() => fleet.players(machine, game.name);
  @override
  void dispose() {
    field.dispose();
    super.dispose();
  }

  Future<void> _add() async {
    final value = field.text.trim();
    if (!RegExp(r'^[A-Za-z_0-9]{1,16}$').hasMatch(value)) {
      setState(() => invalid = '请输入 1 至 16 位字母、数字或下划线');
      return;
    }
    if (data!.whitelist.any((n) => n.toLowerCase() == value.toLowerCase())) {
      setState(() => invalid = '已在白名单中');
      return;
    }
    setState(() => invalid = null);
    await write('whitelist', value: value, success: field.clear);
  }

  @override
  Widget content(BuildContext context, Players p) {
    final s = context.skin;
    return ScrollBody([
      GroupLabel(context.t('在线玩家'), icon: CupertinoIcons.person_2, note: '${p.online.length}'),
      if (p.online.isEmpty)
        Panel(child: Hint(context.t('暂无在线玩家')))
      else
        Group([for (final name in p.online) Option(name, glyph: CupertinoIcons.person)]),
      gap,
      GroupLabel(
        context.t('白名单'),
        icon: CupertinoIcons.list_bullet,
        note: p.enabled == null ? null : context.t(p.enabled! ? '已开启' : '未开启'),
      ),
      if (machine.local && !game.running && p.whitelist.isEmpty)
        Panel(child: Hint(context.t('服务器未运行')))
      else
        Group([
          if (!machine.local || game.running)
            Padding(
              padding: const EdgeInsets.symmetric(vertical: 5),
              child: Row(
                children: [
                  Expanded(
                    child: CupertinoTextField(
                      controller: field,
                      enabled: !writing,
                      autocorrect: false,
                      enableSuggestions: false,
                      textInputAction: TextInputAction.done,
                      onSubmitted: (_) => _add(),
                      placeholder: context.t('玩家名'),
                      style: type(17, color: s.ink),
                      placeholderStyle: type(16, color: s.muted),
                      padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 12),
                      cursorColor: s.solid,
                      decoration: BoxDecoration(color: s.control, borderRadius: BorderRadius.circular(40)),
                    ),
                  ),
                  const SizedBox(width: 8),
                  if (writing)
                    const CupertinoActivityIndicator()
                  else
                    GlyphButton(CupertinoIcons.add, context.t('加入白名单'), _add, tone: Tone.primary),
                ],
              ),
            ),
          if (invalid != null) Hint(context.t(invalid!), error: true),
          for (final name in p.whitelist) Option(name, glyph: CupertinoIcons.checkmark_shield),
        ]),
    ], refresh: load);
  }
}

class BackupPage extends StatefulWidget {
  const BackupPage({super.key, required this.host, required this.game, required this.active});
  final Machine host;
  final Game game;
  final bool active;
  @override
  State<BackupPage> createState() => _BackupsState();
}

class _BackupsState extends _Records<BackupPage, List<Backup>> {
  @override
  Machine get machine => widget.host;
  @override
  Game get game => widget.game;
  @override
  bool get active => widget.active;
  @override
  Future<List<Backup>> fetch() => fleet.backups(machine, game.name);
  @override
  Widget content(BuildContext context, List<Backup> backups) {
    final busy = writing || machine.pending.contains(game.name);
    return CustomScrollView(
      physics: const BouncingScrollPhysics(parent: AlwaysScrollableScrollPhysics()),
      slivers: [
        CupertinoSliverRefreshControl(onRefresh: load),
        SliverPadding(
          padding: EdgeInsets.symmetric(horizontal: context.side),
          sliver: SliverToBoxAdapter(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: [
                GroupLabel(context.t('世界与备份'), icon: CupertinoIcons.archivebox, note: '${backups.length}'),
                Pill(
                  context.t('立即备份'),
                  glyph: CupertinoIcons.archivebox,
                  tone: Tone.primary,
                  wide: true,
                  busy: busy,
                  onTap: () => write('backup'),
                ),
                gap,
                if (backups.isEmpty) Panel(child: Hint(context.t('暂无备份'))),
              ],
            ),
          ),
        ),
        SliverPadding(
          padding: EdgeInsets.fromLTRB(context.side, 0, context.side, context.bottomBar),
          sliver: SliverList.builder(
            itemCount: backups.length,
            itemBuilder: (context, i) {
              final b = backups[i];
              final title = b.label.isNotEmpty ? b.label : b.time;
              final s = context.skin;
              return Padding(
                padding: const EdgeInsets.only(bottom: 9),
                child: Panel(
                  padding: const EdgeInsets.symmetric(horizontal: 18, vertical: 14),
                  child: Row(
                    children: [
                      Icon(CupertinoIcons.archivebox, color: s.accent, size: 21),
                      const SizedBox(width: 12),
                      Expanded(
                        child: Column(
                          crossAxisAlignment: CrossAxisAlignment.start,
                          children: [
                            Text(
                              title.isEmpty ? b.file : title,
                              style: type(16, color: s.ink, weight: FontWeight.w500),
                            ),
                            Text(b.label.isNotEmpty ? b.time : b.file, style: type(13, color: s.muted)),
                          ],
                        ),
                      ),
                      const SizedBox(width: 6),
                      Text(b.sizeLabel, style: type(13, color: s.muted)),
                    ],
                  ),
                ),
              );
            },
          ),
        ),
      ],
    );
  }
}
