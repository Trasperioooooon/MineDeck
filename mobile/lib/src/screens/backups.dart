import 'package:flutter/widgets.dart';

import '../fleet.dart';
import '../kit/controls.dart';
import '../kit/routes.dart';
import '../kit/screen.dart';
import '../kit/surfaces.dart';
import '../models.dart';
import '../parts.dart';
import 'records.dart';

Future<void> openBackups(BuildContext context, Machine m, String name) =>
    Navigator.of(context).push(SlideRoute<void>((_) => BackupsPage(m, name)));

class BackupsPage extends StatefulWidget {
  const BackupsPage(this.host, this.name, {super.key});
  final Machine host;
  final String name;

  @override
  State<BackupsPage> createState() => _BackupsState();
}

class _BackupsState extends RecordsState<BackupsPage, List<Backup>> {
  @override
  Machine get machine => widget.host;
  @override
  String get server => widget.name;
  @override
  Future<List<Backup>> fetch() => fleet.backups(machine, server);

  @override
  Widget build(BuildContext context) {
    final w = context.w;
    // 离开后再回来，这一次备份可能还在进行。
    final running = writing || machine.pending[server] == 'backup';
    return Screen(
      title: w.backups,
      refresh: load,
      actions: [
        // 进行中锁住，连点不会重复提交。同一台服务器在启停时也不能备份。
        if (running)
          Pill(w.backupRunning, big: true)
        else
          Pill(
            w.backupNow,
            icon: 'archive',
            tone: Tone.solid,
            big: true,
            busy: busy,
            onTap: () => write('backup'),
          ),
      ],
      children: shown(
        (list) => [
          if (running) ...[
            const Panel(padding: EdgeInsets.all(16), child: PixelBar(null)),
            const SizedBox(height: 12),
          ],
          if (list.isEmpty)
            Blank(w.backupsEmpty)
          else
            // 每份备份单独一块：Screen 的列表按需布局，整块 Rows 会一次建完所有行。
            for (final (i, backup) in list.indexed)
              Padding(
                padding: EdgeInsets.only(bottom: i + 1 == list.length ? 0 : 8),
                child: _BackupTile(backup, first: i == 0),
              ),
        ],
      ),
    );
  }
}

/// 一份备份：时间或标签作标题，另一个作说明，右侧大小。最新一份用强调色图标。
class _BackupTile extends StatelessWidget {
  const _BackupTile(this.backup, {required this.first});
  final Backup backup;
  final bool first;

  @override
  Widget build(BuildContext context) {
    final b = backup;
    final time = shortTime(context, b.time);
    final labeled = b.label.isNotEmpty;
    return Rows([
      Line(
        labeled
            ? b.label
            : time.isNotEmpty
            ? time
            : b.file,
        icon: 'archive',
        mute: !first,
        note: labeled ? time : b.file,
        value: b.sizeLabel,
      ),
    ]);
  }
}
