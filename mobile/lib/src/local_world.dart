import 'package:flutter/cupertino.dart';

import 'bridge.dart';
import 'cards.dart';
import 'host_symbol.dart';
import 'local_host.dart';
import 'local_setup.dart';
import 'skin.dart';
import 'widgets.dart';
import 'words.dart';

class LocalWorld extends StatefulWidget {
  const LocalWorld({super.key, required this.active, required this.overview});
  final bool active;
  final VoidCallback overview;

  @override
  State<LocalWorld> createState() => _LocalWorldState();
}

class _LocalWorldState extends State<LocalWorld> {
  bool sending = false;

  Future<void> _receipt(LocalHost host) async {
    final restart = await Navigator.of(
      context,
    ).push<bool>(CupertinoPageRoute(builder: (_) => _ExportResult(host)));
    if (!mounted || restart == null) return;
    final machine = context.fleet.phone!;
    widget.overview();
    if (restart && host.stopped) {
      await operation(context, machine, host.game, 'start');
    }
  }

  Future<void> _export() async {
    final host = context.fleet.local!;
    if (sending || host.busy) return;
    final t = context.t;
    final run = host.run;
    final stop = host.running;
    // 操作表还在等用户选择，等原生任务实际开始后再显示进度。
    sending = true;
    try {
      if (stop) {
        final count = host.game.online;
        final impact = count > 0 ? t('将断开 {n} 名玩家', {'n': '$count'}) : t('当前没有玩家在线');
        final yes = await confirm(
          context,
          t('导出「{name}」的存档', {'name': host.name}),
          '${t('这台手机')} · $impact\n${t('将先保存世界并停服。导出后可手动重开。')}',
          t('停服并导出'),
          danger: true,
        );
        if (!yes || !mounted || !widget.active) return;
      }
      final saved = await host.exportWorld(stop: stop, expectedRun: run);
      if (mounted && saved && ModalRoute.of(context)?.isCurrent == true) {
        await _receipt(host);
      }
    } catch (e) {
      if (mounted && host.exportError.isEmpty) await showIssue(context, e);
    } finally {
      sending = false;
    }
  }

  @override
  Widget build(BuildContext context) {
    final t = context.t;
    final host = context.fleet.local!;
    final ready = host.stopped || host.running;
    final error = host.exportError;
    final retry = host.packed;
    final canExport = ready && (host.world || host.running || retry);
    return ScrollBody([
      HostHeading(
        HostSymbol.archive,
        t('世界存档'),
        '${t('Java 版')} ${host.version} · ${t('ZIP 压缩包')}',
        rows: [
          Option(t('世界'), glyph: CupertinoIcons.map, note: t('主世界、下界和末地')),
          Option(t('玩家数据'), glyph: CupertinoIcons.person, note: t('物品、位置和进度')),
        ],
      ),
      gap,
      if (host.exportStep.isNotEmpty || !ready)
        HostStatusLine(host)
      else ...[
        if (error.isNotEmpty)
          Hint(
            [
              context.issue(DeckError('host.$error')),
              if (host.stopped && host.world && error != 'save') t('原存档已保留，服务器已停止。'),
            ].join('\n'),
            error: error != 'cancelled',
            warning: error == 'cancelled',
          )
        else if (!canExport)
          Hint(t('还没有保存的世界。'))
        else
          Hint(t(host.running ? '导出前需保存并停止服务器，在线玩家将断开连接。' : '停服后可直接导出。卸载应用会删除本机存档。')),
        gap,
        Pill(
          t(retry ? '重新选择位置' : '导出存档'),
          tone: Tone.primary,
          glyph: retry ? CupertinoIcons.folder : CupertinoIcons.arrow_down_to_line,
          busy: host.busy,
          wide: true,
          onTap: canExport ? _export : null,
        ),
        if (error.isNotEmpty && host.stopped) ...[
          gap,
          Pill(
            t('重新开服'),
            glyph: CupertinoIcons.play_fill,
            wide: true,
            onTap: sending || host.busy
                ? null
                : () async {
                    final m = context.fleet.phone!;
                    widget.overview();
                    await operation(context, m, host.game, 'start');
                  },
          ),
        ],
      ],
      if (host.lastExport.isNotEmpty) ...[
        gap,
        GroupLabel(t('最近一次导出'), icon: CupertinoIcons.clock),
        Group([Option(host.lastExport, glyph: CupertinoIcons.doc, onTap: () => _receipt(host))]),
      ],
      const SizedBox(height: 6),
      Hint(t('压缩包不含服务端、服务器设置和日志。')),
    ]);
  }
}

class _ExportResult extends StatelessWidget {
  const _ExportResult(this.host);
  final LocalHost host;

  @override
  Widget build(BuildContext context) {
    final t = context.t;
    final size = host.lastSize;
    final label = size < 1024
        ? '$size B'
        : size < 1048576
        ? '${(size / 1024).toStringAsFixed(1)} KiB'
        : '${(size / 1048576).toStringAsFixed(1)} MiB';
    return ColoredBox(
      color: context.skin.bg,
      child: Column(
        children: [
          Header(t('存档导出')),
          Expanded(
            child: ScrollBody([
              HostHeading(
                HostSymbol.success,
                t('存档已导出'),
                host.lastExport,
                rows: [
                  Option(t('文件大小'), glyph: CupertinoIcons.archivebox, note: label),
                  Option(
                    t('服务器'),
                    glyph: CupertinoIcons.square_stack_3d_up,
                    note: t(
                      host.running
                          ? '运行中'
                          : host.stopped
                          ? '已停止'
                          : '处理中',
                    ),
                  ),
                ],
              ),
              gap,
              Hint(t('本机仍保留原存档。解压 ZIP 后可在电脑上使用。')),
              gap,
              if (host.stopped && !host.busy) ...[
                Pill(
                  t('重新开服'),
                  glyph: CupertinoIcons.play_fill,
                  tone: Tone.primary,
                  wide: true,
                  onTap: () => Navigator.pop(context, true),
                ),
                CupertinoButton(
                  onPressed: () => Navigator.pop(context, false),
                  child: Text(t('保持停服'), style: type(16, color: context.skin.accent)),
                ),
              ] else
                Pill(t('返回概览'), tone: Tone.primary, wide: true, onTap: () => Navigator.pop(context, false)),
            ]),
          ),
        ],
      ),
    );
  }
}
