import 'dart:math' as math;

import 'package:flutter/cupertino.dart';

import 'connection.dart';
import 'fleet.dart';
import 'models.dart';
import 'skin.dart';
import 'widgets.dart';
import 'words.dart';

const _cores = {
  'vanilla': 0xff5b8c3a,
  'paper': 0xff6e7189,
  'purpur': 0xff9b6bc7,
  'leaves': 0xff3f9e57,
  'folia': 0xff2f9e94,
  'fabric': 0xffa08a5a,
  'neoforge': 0xffd0743a,
  'forge': 0xff4f6a8f,
  'mohist': 0xffb05f36,
  'banner': 0xffc4942f,
  'velocity': 0xff2f9fb8,
  'waterfall': 0xff3f7fc7,
  'unknown': 0xff7a8aa0,
};

class Badge extends StatelessWidget {
  const Badge(this.game, {super.key, this.busy = false});
  final Game game;
  final bool busy;
  @override
  Widget build(BuildContext context) {
    final s = context.skin;
    final color = busy
        ? s.warning
        : game.running
        ? s.success
        : game.stopped
        ? s.muted
        : s.warning;
    final status = busy
        ? '处理中'
        : switch (game.status) {
            'running' => '运行中',
            'stopped' => '已停止',
            'starting' => '启动中',
            'stopping' => '停止中',
            'installing' => '安装中',
            _ => '状态未知',
          };
    return Row(
      mainAxisSize: MainAxisSize.min,
      children: [
        if (busy || game.status == 'starting' || game.status == 'stopping')
          CupertinoActivityIndicator(radius: 7, color: color)
        else
          DecoratedBox(
            decoration: BoxDecoration(shape: BoxShape.circle, color: color),
            child: const SizedBox.square(dimension: 8),
          ),
        const SizedBox(width: 6),
        Flexible(
          child: Text(
            context.t(status),
            style: type(13, color: color, weight: FontWeight.w500),
            maxLines: 2,
            overflow: TextOverflow.ellipsis,
          ),
        ),
      ],
    );
  }
}

class Cover extends StatelessWidget {
  const Cover(this.game, {this.open, this.busy = false, this.setup = false, super.key});
  final Game game;
  final VoidCallback? open;
  final bool busy, setup;

  @override
  Widget build(BuildContext context) {
    final s = context.skin;
    final core = _cores.containsKey(game.core) ? game.core : 'unknown';
    final tile = Panel(
      inset: Panel.gap * 2,
      padding: EdgeInsets.zero,
      child: SizedBox.square(
        dimension: MediaQuery.sizeOf(context).width < 370 ? 46 : 52,
        child: Center(
          child: Image.asset(
            'assets/$core.png',
            width: 32,
            height: 32,
            filterQuality: FilterQuality.none,
            excludeFromSemantics: true,
          ),
        ),
      ),
    );
    final title = Column(
      mainAxisSize: MainAxisSize.min,
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Text(
          setup
              ? context.t('口袋小镇')
              : open == null
              ? game.coreLabel
              : game.name,
          style: type(17, color: s.ink, weight: FontWeight.w600),
          maxLines: 2,
          overflow: TextOverflow.ellipsis,
        ),
        const SizedBox(height: 2),
        Text(
          setup
              ? '${game.coreLabel} ${game.mc} · ${context.t('Java 版')}'
              : open == null
              ? game.mc
              : '${game.coreLabel} ${game.mc}',
          style: type(13, color: s.muted),
          maxLines: 2,
          overflow: TextOverflow.ellipsis,
        ),
      ],
    );
    final child = Panel(
      inset: Panel.gap,
      padding: EdgeInsets.zero,
      child: CustomPaint(
        painter: _Checker(Color(_cores[core]!), s.secondary),
        child: Padding(
          padding: const EdgeInsets.all(10),
          child: LayoutBuilder(
            builder: (context, box) {
              final compact =
                  context.big || box.maxWidth < 296 || context.lang == 'fr' || context.lang == 'de';
              final badge = Badge(game, busy: busy);
              return Row(
                children: [
                  tile,
                  const SizedBox(width: 11),
                  Expanded(
                    child: compact && !setup
                        ? Column(
                            crossAxisAlignment: CrossAxisAlignment.start,
                            children: [title, const SizedBox(height: 5), badge],
                          )
                        : title,
                  ),
                  if (!compact && !setup) ...[const SizedBox(width: 5), badge],
                  if (open != null) ...[
                    const SizedBox(width: 4),
                    Icon(CupertinoIcons.chevron_right, color: s.muted, size: 15),
                  ],
                ],
              );
            },
          ),
        ),
      ),
    );
    if (open == null) return child;
    return CupertinoButton(padding: EdgeInsets.zero, onPressed: open, child: child);
  }
}

class _Checker extends CustomPainter {
  _Checker(this.tone, this.surface);
  final Color tone, surface;
  @override
  void paint(Canvas canvas, Size size) {
    final rect = Offset.zero & size;
    canvas.drawRect(
      rect,
      Paint()
        ..shader = LinearGradient(
          colors: [Color.alphaBlend(tone.withValues(alpha: .26), surface), surface],
        ).createShader(rect),
    );
    const step = 14.0;
    final paint = Paint();
    for (double x = 0; x < size.width; x += step) {
      paint.color = tone.withValues(alpha: math.max(0, .12 * (1 - x / size.width)));
      for (double y = (x ~/ step).isEven ? 0 : step; y < size.height; y += step * 2) {
        canvas.drawRect(Rect.fromLTWH(x, y, step, step), paint);
      }
    }
  }

  @override
  bool shouldRepaint(_Checker old) => old.tone != tone || old.surface != surface;
}

class HostStatus extends StatelessWidget {
  const HostStatus(this.host, {super.key});
  final Machine host;
  @override
  Widget build(BuildContext context) {
    final f = context.fleet;
    if (host.connecting) {
      return Panel(
        child: Padding(
          padding: const EdgeInsets.all(18),
          child: Row(
            mainAxisAlignment: MainAxisAlignment.center,
            children: [
              const CupertinoActivityIndicator(),
              const SizedBox(width: 10),
              Flexible(
                child: Text(context.t('正在连接'), style: type(15, color: context.skin.muted)),
              ),
            ],
          ),
        ),
      );
    }
    final error = host.error;
    return Panel(
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          if (error != null) Hint(context.issue(error), warning: true) else Hint(context.t('未连接')),
          const SizedBox(height: 8),
          Pill(
            context.t('重新连接'),
            glyph: CupertinoIcons.arrow_clockwise,
            onTap: () async {
              if (host.canRefresh && !host.profile.ssh) {
                await f.refresh(host, forceAddresses: true);
              } else if (host.profile.session != null && error?.code != 'expired') {
                await f.resumeSession(host);
              } else {
                await showConnection(context, host.profile.mode, existing: host);
              }
            },
          ),
        ],
      ),
    );
  }
}

Future<void> operation(BuildContext context, Machine m, Game game, String op, {String? value}) async {
  final f = context.fleet;
  final generation = m.generation;
  if (op == 'stop' || op == 'restart') {
    final verb = context.t(op == 'stop' ? '停止' : '重启');
    final count = game.online;
    final note = count > 0 ? context.t('将断开 {n} 名玩家', {'n': '$count'}) : context.t('当前没有玩家在线');
    if (!await confirm(
      context,
      '$verb · ${game.name}',
      '${context.machineName(m)}\n$note',
      context.t(op == 'stop' ? '停止服务器' : '重启服务器'),
      danger: true,
    )) {
      return;
    }
  }
  if (!context.mounted || !m.ready || generation != m.generation) return;
  try {
    await f.perform(m, game.name, op, value: value);
  } catch (e) {
    if (context.mounted) await showIssue(context, e);
  }
}
