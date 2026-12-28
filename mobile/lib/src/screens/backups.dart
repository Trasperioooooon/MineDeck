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

/// 服务器页里的一行，写出最近一份的时间和总数。
class BackupsLine extends StatefulWidget {
  const BackupsLine(this.host, this.name, {super.key});
  final Machine host;
  final String name;
  @override
  State<BackupsLine> createState() => _BackupsLineState();
}

class _BackupsLineState extends RecordsState<BackupsLine, List<Backup>> {
  @override
  Machine get machine => widget.host;
  @override
  String get server => widget.name;
  @override
  Future<List<Backup>> fetch() => fleet.backups(machine, server);

  @override
  Widget build(BuildContext context) {
    final w = context.w;
    final list = data;
    return Line(
      w.backups,
      icon: 'archive',
      note: list == null
          ? null
          : list.isEmpty
          ? w.backupsEmpty
          : [
              if (list.first.time.isNotEmpty) shortTime(context, list.first.time),
              w.backupsCount(n: list.length),
            ].join(' · '),
      onTap: () => openBackups(context, machine, server),
    );
  }
}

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
    final list = usable ? data ?? const [] : const [];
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
            onTap: usable ? () => write('backup') : null,
          ),
      ],
      tail: list.isEmpty ? null : SliverRows(list.length, (_, i) => _BackupLine(list[i], first: i == 0)),
      children: [
        if (running) ...[
          const Panel(padding: EdgeInsets.all(16), child: PixelBar(null)),
          const SizedBox(height: 12),
        ],
        ...shown((list) => [if (list.isEmpty) Blank(w.backupsEmpty)]),
      ],
    );
  }
}

/// 一份备份：标签或时间，右侧大小。最新一份用强调色图标。
class _BackupLine extends StatelessWidget {
  const _BackupLine(this.backup, {required this.first});
  final Backup backup;
  final bool first;

  @override
  Widget build(BuildContext context) {
    final b = backup;
    final time = shortTime(context, b.time);
    return Line(
      b.label.isNotEmpty
          ? b.label
          : time.isNotEmpty
          ? time
          : b.file,
      icon: 'archive',
      mute: !first,
      note: b.label.isNotEmpty ? time : null,
      value: b.sizeLabel,
    );
  }
}
