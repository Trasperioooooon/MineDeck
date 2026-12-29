import 'package:flutter/widgets.dart';

import '../bridge.dart';
import '../connect/connect.dart';
import '../fleet.dart';
import '../kit/controls.dart';
import '../kit/ico.dart';
import '../kit/routes.dart';
import '../kit/screen.dart';
import '../kit/skin.dart';
import '../kit/surfaces.dart';
import '../models.dart';
import '../parts.dart';
import 'console.dart';
import 'hosts.dart';
import 'server.dart';

class HomePage extends StatelessWidget {
  const HomePage({super.key, required this.scroll});
  final ScrollController scroll;

  @override
  Widget build(BuildContext context) {
    final f = context.fleet;
    final hosts = f.visibleHosts;
    if (hosts.isEmpty) return _Hello(scroll: scroll);
    return RootPage(
      scroll: scroll,
      head: const PixelImage('assets/wordmark.png', 70, 14, 30, label: 'MineDeck'),
      trailing: IconKey('plus', context.w.hostAdd, () => addHost(context)),
      refresh: () => Future.wait([
        for (final m in hosts)
          if (m.canRefresh) f.refresh(m, forceAddresses: true),
      ]),
      children: [
        const StorageNotice(),
        _Summary(hosts),
        for (final (i, m) in hosts.indexed) ...[
          _HostHead(m, first: i == 0),
          if (!m.ready) Padding(padding: const EdgeInsets.only(bottom: 12), child: HostNotice(m)),
          if (m.ready && m.servers.isEmpty)
            Blank(context.w.hostNoServers)
          else
            for (final game in m.servers)
              Padding(
                key: ValueKey((m.profile.id, game.name)),
                padding: const EdgeInsets.only(bottom: 12),
                child: ServerCard(m, game),
              ),
        ],
      ],
    );
  }
}

/// 只统计连得上的开服机。全部断开时说明没有连接，不写成没有服务器在运行。
class _Summary extends StatelessWidget {
  const _Summary(this.hosts);
  final List<Machine> hosts;
  @override
  Widget build(BuildContext context) {
    final s = context.skin;
    final w = context.w;
    final running = [
      for (final m in hosts)
        if (m.ready) ...m.servers.where((g) => g.running),
    ];
    // 刚打开应用时多半正在恢复连接，不先报成没有连接。
    final waiting = !hosts.any((m) => m.ready) && hosts.any((m) => m.connecting);
    final text = running.isNotEmpty
        ? w.homeSummary(running: running.length, players: running.fold(0, (n, g) => n + g.online))
        : waiting
        ? w.hostConnecting
        : hosts.any((m) => m.ready)
        ? w.homeIdle
        : w.homeOffline;
    return Padding(
      padding: const EdgeInsets.fromLTRB(2, 0, 2, 4),
      child: Row(
        children: [
          Lamp(
            running.isNotEmpty
                ? s.success
                : waiting
                ? s.warning
                : s.faint,
            blink: waiting,
          ),
          const SizedBox(width: 9),
          Expanded(
            child: Text(text, style: face(Scale.sub, color: s.muted)),
          ),
        ],
      ),
    );
  }
}

class _HostHead extends StatelessWidget {
  const _HostHead(this.m, {required this.first});
  final Machine m;
  final bool first;
  @override
  Widget build(BuildContext context) {
    final s = context.skin;
    final name = Text(
      hostName(context, m),
      maxLines: 1,
      overflow: TextOverflow.ellipsis,
      style: face(Scale.body, color: s.text, weight: bold),
    );
    final kind = Text(hostKind(context, m), style: face(Scale.small, color: s.muted));
    return Tap(
      onTap: () => openHost(context, m),
      shape: Corner.shape(Corner.tile),
      child: Padding(
        padding: EdgeInsets.fromLTRB(2, first ? 14 : 12, 2, 12),
        child: Row(
          children: [
            Ico(hostIcon(m), color: s.muted),
            const SizedBox(width: 10),
            Expanded(
              child: context.roomy
                  ? Column(crossAxisAlignment: CrossAxisAlignment.start, children: [name, kind])
                  : Row(
                      children: [
                        Flexible(child: name),
                        const SizedBox(width: 10),
                        kind,
                      ],
                    ),
            ),
            const SizedBox(width: 10),
            Ico('chevronRight', size: 15, color: s.muted),
          ],
        ),
      ),
    );
  }
}

/// 连不上时说明原因，并给出重新连接的入口。
class HostNotice extends StatelessWidget {
  const HostNotice(this.m, {super.key, this.action = true});
  final Machine m;

  /// 页面底部已经有「重新连接」时不再重复。
  final bool action;

  @override
  Widget build(BuildContext context) {
    final s = context.skin;
    final w = context.w;
    if (m.connecting) {
      return Panel(
        curve: Corner.notice,
        padding: const EdgeInsets.symmetric(horizontal: 16, vertical: 18),
        child: Row(
          children: [
            const Pulse(),
            const SizedBox(width: 13),
            Expanded(
              child: Text(w.hostConnecting, style: face(Scale.sub, color: s.muted)),
            ),
          ],
        ),
      );
    }
    final out = m.phase == Phase.signIn;
    final text = switch (m.error?.code) {
      'expired' => w.hostSignedOut,
      null || 'timeout' || 'unreachable' || 'closed' => out ? w.hostSignedOut : w.hostOffline,
      _ => issueText(w, m.error!),
    };
    return Notice(
      text,
      action: action
          ? Pill(w.actionReconnect, icon: out ? 'key' : 'refresh', onTap: () => reconnect(context, m))
          : null,
    );
  }
}

class ServerCard extends StatelessWidget {
  const ServerCard(this.m, this.game, {super.key});
  final Machine m;
  final Game game;

  @override
  Widget build(BuildContext context) {
    final s = context.skin;
    final w = context.w;
    final busy = isBusy(context, m, game);
    final cover = Builder(
      builder: (place) => Tap(
        onTap: () => openServer(context, m, game.name, from: placeOf(place)),
        shape: Corner.shape(Corner.cover),
        child: ServerStrip(
          game,
          note: gameKind(game),
          state: GameState.of(m, game, busy: busy && m.ready),
          word: GameState.word(w, m.ready ? game.status : 'unknown', busy && m.ready),
        ),
      ),
    );
    Widget fact(String icon, Widget child) => Row(
      mainAxisSize: MainAxisSize.min,
      children: [
        Ico(icon, size: 16, color: s.muted),
        const SizedBox(width: 6),
        Flexible(child: child),
      ],
    );
    final style = face(Scale.sub, color: s.text);
    final facts = game.running
        ? Wrap(
            spacing: 14,
            runSpacing: 2,
            children: [
              fact(
                'player',
                Text.rich(
                  TextSpan(
                    text: '${game.online}',
                    children: [
                      if (game.capacity > 0)
                        TextSpan(
                          text: ' / ${game.capacity}',
                          style: TextStyle(color: s.muted),
                        ),
                    ],
                  ),
                  style: style,
                ),
              ),
              fact('clock', Uptime(game.uptime, style: face(Scale.sub, color: s.text, mono: true))),
            ],
          )
        : fact(
            'clock',
            Text(
              game.lastStart.isEmpty
                  ? w.neverStarted
                  : w.lastStarted(time: shortTime(context, game.lastStart)),
              style: face(Scale.sub, color: s.muted),
            ),
          );
    final action = game.stopped
        ? Pill(
            w.actionStart,
            icon: 'play',
            tone: Tone.solid,
            busy: busy,
            onTap: () => operate(context, m, game, 'start'),
          )
        : Pill(w.console, icon: 'console', tone: Tone.soft, onTap: () => openConsole(context, m, game.name));
    final card = Panel(
      curve: Corner.card,
      padding: const EdgeInsets.all(Corner.gap),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          cover,
          if (m.ready)
            Padding(
              padding: const EdgeInsets.fromLTRB(8, 8, 0, 0),
              child: context.roomy
                  ? Column(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: [facts, const SizedBox(height: 8), action],
                    )
                  : Row(
                      children: [
                        Expanded(child: facts),
                        const SizedBox(width: 8),
                        action,
                      ],
                    ),
            ),
          if (m.ready && game.stopped && game.error.isNotEmpty)
            Padding(padding: const EdgeInsets.only(top: 8), child: StartFailure(m, game)),
        ],
      ),
    );
    return m.ready ? card : Opacity(opacity: .55, child: card);
  }
}

/// 安全存储读不出来时，不能用空列表覆盖原记录，只能重试。
class StorageNotice extends StatelessWidget {
  const StorageNotice({super.key});
  @override
  Widget build(BuildContext context) {
    final f = context.fleet;
    if (!f.storageFailed) return const SizedBox.shrink();
    return Padding(
      padding: const EdgeInsets.only(bottom: 12),
      child: Notice(
        context.w.errorStorage,
        danger: true,
        action: Pill(context.w.actionRetry, icon: 'refresh', onTap: f.retryStorage),
      ),
    );
  }
}

/// 首次使用。
class _Hello extends StatelessWidget {
  const _Hello({required this.scroll});
  final ScrollController scroll;
  @override
  Widget build(BuildContext context) => LayoutBuilder(
    builder: (context, box) => SingleChildScrollView(
      controller: scroll,
      padding: EdgeInsets.fromLTRB(gutter, MediaQuery.paddingOf(context).top + 12, gutter, 18),
      child: ConstrainedBox(
        constraints: BoxConstraints(
          minHeight: (box.maxHeight - MediaQuery.paddingOf(context).top - 30).clamp(0, double.infinity),
        ),
        child: IntrinsicHeight(
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              const StorageNotice(),
              const Expanded(
                child: Padding(
                  padding: EdgeInsets.symmetric(vertical: 24),
                  child: Column(
                    mainAxisAlignment: MainAxisAlignment.center,
                    children: [
                      PixelImage('assets/logo.png', 24, 24, 112),
                      SizedBox(height: 26),
                      PixelImage('assets/wordmark.png', 70, 14, 43, label: 'MineDeck'),
                    ],
                  ),
                ),
              ),
              RootPage.title(context, context.w.homeEmptyTitle),
              const Ways(),
            ],
          ),
        ),
      ),
    ),
  );
}

/// 上次启动失败的提示行，点开看原文，可以直接再启动一次。
class StartFailure extends StatelessWidget {
  const StartFailure(this.m, this.game, {super.key});
  final Machine m;
  final Game game;
  @override
  Widget build(BuildContext context) => Trouble(
    m.local ? issueText(context.w, DeckError('host.${game.error}')) : context.w.lastStartFailed,
    onTap: () => showFailure(context, m, game),
  );
}
