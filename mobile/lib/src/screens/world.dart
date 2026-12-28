import 'package:flutter/widgets.dart';

import '../bridge.dart';
import '../fleet.dart';
import '../kit/controls.dart';
import '../kit/routes.dart';
import '../kit/screen.dart';
import '../kit/sheet.dart';
import '../kit/skin.dart';
import '../kit/surfaces.dart';
import '../local_host.dart';
import '../parts.dart';
import 'server.dart';

Future<void> openWorld(BuildContext context) =>
    Navigator.of(context).push(SlideRoute<void>((_) => const WorldPage()));

/// 本机服务器的存档。导出前先保存并停止，由系统文件选择器决定存到哪里。
class WorldPage extends StatefulWidget {
  const WorldPage({super.key});
  @override
  State<WorldPage> createState() => _WorldState();
}

class _WorldState extends State<WorldPage> {
  bool sending = false;

  Future<void> _export(Machine m) async {
    final host = context.fleet.local!;
    if (sending || host.busy) return;
    final run = host.run;
    final stop = host.running;
    // 弹层还在等用户选择，等原生任务实际开始后再显示进度。
    sending = true;
    try {
      if (stop) {
        final game = host.game;
        final go = await showSheet<bool>(context, (sheet) {
          final w = sheet.w;
          final now = current(sheet, m, game);
          return SheetBody(
            title: w.worldExport,
            keys: [
              Pill(
                w.exportConfirm,
                icon: 'upload',
                tone: Tone.solid,
                big: true,
                onTap: () => Navigator.pop(sheet, true),
              ),
              SheetDismiss(w.actionCancel),
            ],
            children: [
              Target(m, now),
              SheetText('${w.exportNote}\n${now.online > 0 ? w.stopPlayers(n: now.online) : w.stopNobody}'),
            ],
          );
        });
        if (go != true || !mounted) return;
      }
      final saved = await host.exportWorld(stop: stop, expectedRun: run);
      if (mounted && saved && ModalRoute.of(context)?.isCurrent == true) await _done(m, host);
    } catch (e) {
      // 导出步骤里的失败已经写在页面上。
      if (mounted && host.exportError.isEmpty) await showIssue(context, e);
    } finally {
      sending = false;
    }
  }

  /// 导出完成后，由用户决定要不要重新开服。
  Future<void> _done(Machine m, LocalHost host) async {
    final start = await showSheet<bool>(context, (sheet) {
      final w = sheet.w;
      return SheetBody(
        title: w.exportDone,
        keys: [
          if (host.stopped) ...[
            Pill(
              w.actionStartServer,
              icon: 'play',
              tone: Tone.solid,
              big: true,
              onTap: () => Navigator.pop(sheet, true),
            ),
            SheetDismiss(w.keepStopped),
          ] else
            SheetDismiss(w.actionClose, big: true),
        ],
        children: [
          const SizedBox(height: 10),
          Line(host.lastExport, icon: 'check', value: sizeText(host.lastSize)),
        ],
      );
    });
    if (start == true && mounted && host.stopped) await _start(m, host);
  }

  Future<void> _start(Machine m, LocalHost host) async {
    final page = Navigator.of(context);
    await operate(context, m, host.game, 'start');
    if (mounted && ModalRoute.of(context)?.isCurrent == true) page.pop();
  }

  @override
  Widget build(BuildContext context) {
    final w = context.w;
    final m = context.fleet.phone;
    final host = context.fleet.local!;
    if (m == null) return Screen(title: w.world, children: [Blank(w.hostErrorMissingWorld)]);
    final ready = host.stopped || host.running;
    final step = exportWord(w, host.exportStep);
    final error = host.exportError;
    final can = ready && (host.world || host.running || host.packed);
    return Screen(
      title: w.world,
      actions: [
        if (step.isNotEmpty || !ready)
          Pill(step.isNotEmpty ? step : GameState.word(w, host.game.status, false), big: true)
        else
          Pill(
            host.packed ? w.exportAgain : w.worldExport,
            icon: host.packed ? 'folder' : 'upload',
            tone: Tone.solid,
            big: true,
            busy: host.busy,
            onTap: can ? () => _export(m) : null,
          ),
      ],
      children: [
        const SizedBox(height: 4),
        Panel(
          curve: Corner.card,
          padding: const EdgeInsets.all(Corner.gap),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              // 导出会停服，写明现在的状态。
              ServerStrip(
                host.game,
                note: w.worldContents,
                state: GameState.of(m, host.game),
                word: GameState.word(w, host.game.status, false),
              ),
              if (step.isNotEmpty)
                const Padding(padding: EdgeInsets.fromLTRB(8, 16, 8, 8), child: PixelBar(null)),
            ],
          ),
        ),
        if (step.isEmpty && error.isNotEmpty) ...[
          const SizedBox(height: 12),
          Notice(issueText(w, DeckError('host.$error')), danger: error != 'cancelled'),
        ] else if (!can && ready) ...[
          const SizedBox(height: 12),
          Notice(w.hostErrorMissingWorld),
        ],
        if (host.lastExport.isNotEmpty) ...[
          Cap(w.worldLast),
          Rows([
            Line(
              host.lastExport,
              icon: 'check',
              value: sizeText(host.lastSize),
              onTap: host.busy ? null : () => _done(m, host),
            ),
          ]),
        ],
        Footnote(w.worldUninstall),
      ],
    );
  }
}

String sizeText(int bytes) => bytes < 1024
    ? '$bytes B'
    : bytes < 1 << 20
    ? '${(bytes / 1024).toStringAsFixed(1)} KB'
    : '${(bytes / (1 << 20)).toStringAsFixed(1)} MB';
