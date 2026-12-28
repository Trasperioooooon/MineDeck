import 'package:flutter/cupertino.dart';

import 'cards.dart';
import 'connection.dart';
import 'fleet.dart';
import 'local_setup.dart';
import 'models.dart';
import 'server.dart';
import 'skin.dart';
import 'widgets.dart';
import 'words.dart';

class ServerList extends StatelessWidget {
  const ServerList({super.key, this.only});
  final Machine? only;

  @override
  Widget build(BuildContext context) {
    final f = context.fleet;
    final filter = only;
    final hosts = filter == null ? f.visibleHosts : [filter];
    final empty = hosts.isEmpty;
    return Column(
      children: [
        Header(
          filter?.profile.name ?? context.t('服务器'),
          large: filter == null,
          trailing: filter != null
              ? GlyphButton(
                  CupertinoIcons.ellipsis,
                  context.t('管理连接'),
                  () => _manage(context, filter),
                  glass: true,
                )
              : empty
              ? null
              : GlyphButton(CupertinoIcons.add, context.t('添加开服机'), () => addHost(context), glass: true),
        ),
        if (f.storageFailed) StorageWarning(),
        Expanded(
          child: empty
              ? const _Welcome()
              : ScrollBody(
                  [
                    for (final host in hosts) ...[
                      GroupLabel(
                        filter == null ? context.machineName(host) : context.t('服务器'),
                        icon: host.local
                            ? CupertinoIcons.device_phone_portrait
                            : host.profile.mode == Access.lan
                            ? CupertinoIcons.desktopcomputer
                            : CupertinoIcons.cloud,
                        note: host.local ? 'Android' : context.access(host.profile),
                      ),
                      if (!host.ready) ...[
                        HostStatus(host),
                        gap,
                      ] else if (host.servers.isEmpty) ...[
                        Panel(child: Hint(context.t('暂无服务器，请在开服机上创建。'))),
                        gap,
                      ] else
                        for (final game in host.servers) ...[
                          _ServerCard(host, game, key: ValueKey((host.profile.id, game.name))),
                          gap,
                        ],
                    ],
                  ],
                  refresh: () async {
                    await Future.wait(
                      hosts.where((m) => m.canRefresh).map((m) => f.refresh(m, forceAddresses: true)),
                    );
                  },
                ),
        ),
      ],
    );
  }
}

class _Welcome extends StatelessWidget {
  const _Welcome();
  @override
  Widget build(BuildContext context) => LayoutBuilder(
    builder: (context, box) => SingleChildScrollView(
      padding: EdgeInsets.fromLTRB(26, 12, 26, context.bottomBar),
      child: ConstrainedBox(
        constraints: BoxConstraints(
          minHeight: (box.maxHeight - context.bottomBar - 12).clamp(0, double.infinity),
        ),
        child: Column(
          mainAxisAlignment: MainAxisAlignment.center,
          children: [
            Image.asset('assets/logo.png', width: 72, height: 72, filterQuality: FilterQuality.none),
            const SizedBox(height: 18),
            Image.asset(
              'assets/wordmark.png',
              width: 210,
              semanticLabel: 'MineDeck',
              filterQuality: FilterQuality.none,
            ),
            const SizedBox(height: 34),
            if (context.fleet.canCreate) ...[
              Pill(
                context.t('用这台手机开服'),
                glyph: CupertinoIcons.device_phone_portrait,
                tone: Tone.primary,
                wide: true,
                onTap: () => showLocalSetup(context),
              ),
              const SizedBox(height: 12),
            ] else ...[
              Text(
                context.t('添加开服机'),
                style: type(22, color: context.skin.ink, weight: FontWeight.w600),
              ),
              const SizedBox(height: 20),
            ],
            Pill(
              context.t('连接局域网'),
              glyph: CupertinoIcons.wifi,
              tone: context.fleet.canCreate ? Tone.normal : Tone.primary,
              wide: true,
              onTap: () => showConnection(context, Access.lan),
            ),
            const SizedBox(height: 12),
            Pill(
              context.t('连接云服务器'),
              glyph: CupertinoIcons.cloud,
              wide: true,
              onTap: () => showConnection(context, Access.https),
            ),
          ],
        ),
      ),
    ),
  );
}

class _ServerCard extends StatelessWidget {
  const _ServerCard(this.host, this.game, {super.key});
  final Machine host;
  final Game game;

  @override
  Widget build(BuildContext context) {
    final s = context.skin;
    final busy = host.pending.contains(game.name) || host.local && context.fleet.local!.busy;
    void open(int section) {
      Navigator.of(context).push(
        CupertinoPageRoute<void>(
          builder: (_) => ServerPage(host: host, name: game.name, section: section),
        ),
      );
    }

    Widget stat(IconData icon, String text) => Row(
      mainAxisSize: MainAxisSize.min,
      children: [
        Icon(icon, size: 16, color: s.muted),
        const SizedBox(width: 5),
        Flexible(
          child: Text(
            text,
            style: type(13, color: s.ink),
            maxLines: 2,
            overflow: TextOverflow.ellipsis,
          ),
        ),
      ],
    );
    final start = game.lastStart.replaceFirst('T', ' ');
    final info = game.running
        ? Wrap(
            spacing: 12,
            runSpacing: 4,
            children: [stat(CupertinoIcons.person, game.playerLabel), stat(CupertinoIcons.clock, game.time)],
          )
        : stat(
            CupertinoIcons.clock,
            start.isEmpty ? context.t('未启动过') : start.substring(0, start.length.clamp(0, 16)),
          );
    final action = game.stopped
        ? Pill(
            context.t('启动'),
            glyph: CupertinoIcons.play_fill,
            tone: Tone.primary,
            busy: busy,
            onTap: () => operation(context, host, game, 'start'),
          )
        : Pill(
            context.t('控制台'),
            glyph: CupertinoIcons.chevron_right_square,
            tone: Tone.subtle,
            onTap: () => open(1),
          );
    return Panel(
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Cover(game, open: () => open(0), busy: busy),
          const SizedBox(height: 9),
          Padding(
            padding: const EdgeInsets.only(left: 8),
            child: context.big
                ? Wrap(
                    alignment: WrapAlignment.spaceBetween,
                    crossAxisAlignment: WrapCrossAlignment.center,
                    spacing: 8,
                    runSpacing: 8,
                    children: [info, action],
                  )
                : Row(
                    children: [
                      Expanded(child: info),
                      const SizedBox(width: 6),
                      action,
                    ],
                  ),
          ),
          if (game.stopped && game.error.isNotEmpty)
            Option(
              context.t(host.local && game.error == 'interrupted' ? '上次开服意外中断' : '上次启动失败'),
              glyph: CupertinoIcons.exclamationmark_triangle,
              danger: true,
              onTap: () => open(0),
            ),
        ],
      ),
    );
  }
}

class StorageWarning extends StatelessWidget {
  const StorageWarning({super.key});
  @override
  Widget build(BuildContext context) => Padding(
    padding: EdgeInsets.symmetric(horizontal: context.side, vertical: 6),
    child: Group([
      Option(context.t('无法访问安全存储'), note: context.t('重试'), danger: true, onTap: context.fleet.retryStorage),
    ]),
  );
}

class HostList extends StatelessWidget {
  const HostList({super.key});
  @override
  Widget build(BuildContext context) {
    final f = context.fleet;
    return Column(
      children: [
        Header(
          context.t('开服机'),
          large: true,
          trailing: GlyphButton(CupertinoIcons.add, context.t('添加开服机'), () => addHost(context), glass: true),
        ),
        if (f.storageFailed) const StorageWarning(),
        Expanded(
          child: ScrollBody([
            if (f.visibleHosts.isNotEmpty) ...[
              GroupLabel(context.t('已添加'), icon: CupertinoIcons.link),
              Group([
                if (f.phone case final m?)
                  Option(
                    context.t('这台手机'),
                    glyph: CupertinoIcons.device_phone_portrait,
                    note: m.servers.first.name,
                    onTap: () => Navigator.of(context).push(
                      CupertinoPageRoute<void>(
                        builder: (_) => ServerPage(host: m, name: m.servers.first.name, section: 0),
                      ),
                    ),
                  ),
                for (final m in f.hosts)
                  Option(
                    m.profile.name,
                    glyph: m.profile.mode == Access.lan
                        ? CupertinoIcons.desktopcomputer
                        : CupertinoIcons.cloud,
                    note: m.ready ? context.access(m.profile) : context.t(m.connecting ? '正在连接' : '未连接'),
                    onTap: () => Navigator.of(context).push(
                      CupertinoPageRoute<void>(
                        builder: (page) => ColoredBox(
                          color: page.skin.bg,
                          child: ServerList(only: m),
                        ),
                      ),
                    ),
                  ),
              ]),
              gap,
            ],
            GroupLabel(context.t(f.canCreate ? '添加开服机' : '添加连接'), icon: CupertinoIcons.plus),
            Group([
              if (f.canCreate)
                Option(
                  context.t('用这台手机开服'),
                  glyph: CupertinoIcons.device_phone_portrait,
                  note: context.t('Java 版'),
                  onTap: () => showLocalSetup(context),
                ),
              Option(
                context.t('局域网'),
                glyph: CupertinoIcons.wifi,
                note: context.t('扫码或填地址'),
                onTap: () => showConnection(context, Access.lan),
              ),
              Option(
                context.t('云服务器'),
                glyph: CupertinoIcons.cloud,
                note: 'HTTPS / SSH',
                onTap: () => showConnection(context, Access.https),
              ),
            ]),
          ]),
        ),
      ],
    );
  }
}

Future<void> _manage(BuildContext context, Machine m) async {
  final f = context.fleet;
  final p = m.profile;
  final act = await choices(
    context,
    p.name,
    {
      if (m.canRefresh) 'refresh': context.t('刷新状态'),
      if (!m.connecting) 'edit': context.t('编辑连接'),
      if (m.ready || m.canRefresh || p.session != null) 'disconnect': context.t('断开连接'),
      'forget': context.t('移除开服机'),
    },
    message: p.authority,
    destructive: 'forget',
  );
  if (!context.mounted || act == null) return;
  if (act == 'refresh') return f.refresh(m, forceAddresses: true);
  if (act == 'edit') return showConnection(context, p.mode, existing: m, edit: true);
  final forget = act == 'forget';
  if (forget &&
      !await confirm(context, p.name, context.t('仅移除手机上的连接记录。'), context.t('移除开服机'), danger: true)) {
    return;
  }
  if (!context.mounted) return;
  try {
    await f.disconnect(m, forget: forget);
  } catch (e) {
    if (context.mounted) await showIssue(context, e);
  }
  if (forget && context.mounted) Navigator.of(context).pop();
}
