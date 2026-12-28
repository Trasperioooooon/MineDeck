import 'package:flutter/widgets.dart';

import '../connect/connect.dart';
import '../fleet.dart';
import '../kit/controls.dart';
import '../kit/ico.dart';
import '../kit/routes.dart';
import '../kit/screen.dart';
import '../kit/sheet.dart';
import '../kit/skin.dart';
import '../kit/surfaces.dart';
import '../parts.dart';
import 'home.dart';

Future<void> openHost(BuildContext context, Machine m) =>
    Navigator.of(context).push(SlideRoute<void>((_) => HostPage(m)));

class HostsPage extends StatelessWidget {
  const HostsPage({super.key, required this.scroll});
  final ScrollController scroll;

  @override
  Widget build(BuildContext context) {
    final f = context.fleet;
    final w = context.w;
    final hosts = f.visibleHosts;
    return RootPage(
      scroll: scroll,
      head: RootPage.title(context, w.navHosts),
      trailing: IconKey('plus', w.hostAdd, () => addHost(context)),
      refresh: () => Future.wait([
        for (final m in hosts)
          if (m.canRefresh) f.refresh(m, forceAddresses: true),
      ]),
      children: [
        const StorageNotice(),
        if (hosts.isEmpty)
          const Ways()
        else
          for (final m in hosts)
            Padding(padding: const EdgeInsets.only(bottom: 12), child: Rows([_HostRow(m)])),
      ],
    );
  }
}

/// 开服机列表的一行：图标、名称、单行省略的说明和连接状态。
class _HostRow extends StatelessWidget {
  const _HostRow(this.m);
  final Machine m;

  @override
  Widget build(BuildContext context) {
    final s = context.skin;
    final note = m.local ? context.w.hostThisPhoneNote : m.profile.authority;
    return Tap(
      onTap: () => openHost(context, m),
      shape: Corner.shape(Corner.cover),
      child: ConstrainedBox(
        constraints: const BoxConstraints(minHeight: 58),
        child: Padding(
          padding: const EdgeInsets.fromLTRB(8, 8, 12, 8),
          child: Row(
            children: [
              Plate(
                size: 40,
                curve: Corner.icon,
                color: s.accentSubtle,
                child: Ico(hostIcon(m), color: s.accentText),
              ),
              const SizedBox(width: 13),
              Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  mainAxisSize: MainAxisSize.min,
                  children: [
                    Text(
                      hostName(context, m),
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                      style: face(Scale.body, color: s.text, weight: medium),
                    ),
                    Text(
                      note,
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                      style: face(Scale.small, color: s.muted),
                    ),
                  ],
                ),
              ),
              const SizedBox(width: 10),
              HostState(m),
            ],
          ),
        ),
      ),
    );
  }
}

class HostPage extends StatelessWidget {
  const HostPage(this.host, {super.key});
  final Machine host;

  @override
  Widget build(BuildContext context) {
    final f = context.fleet;
    final s = context.skin;
    final w = context.w;
    final m = host;
    // 只读取开服机对象本身，不按编号回 fleet 里查找，在别处被移除也不会崩。
    final name = hostName(context, m);
    return Screen(
      title: name,
      trailing: m.local ? null : IconKey('more', w.actionMore, () => _more(context)),
      refresh: () => f.refresh(m, forceAddresses: true),
      hero: Fade(
        tone: s.muted,
        sink: true,
        child: CoverHead(
          tile: Plate(size: 76, curve: 22, child: Ico(hostIcon(m), size: 34, color: s.accentText)),
          title: name,
          // 还没有取到过列表时不写成 0 台。
          note: m.ready || m.servers.isNotEmpty
              ? '${hostKind(context, m)} · ${w.hostServers(n: m.servers.length)}'
              : hostKind(context, m),
          state: HostState(m, size: Scale.sub),
        ),
      ),
      actions: [
        // 正在连接时底部不放键，等连接结果自己更新页面。
        if (!m.ready && !m.connecting)
          Pill(
            w.actionReconnect,
            icon: 'refresh',
            tone: Tone.solid,
            big: true,
            onTap: () => reconnect(context, m),
          ),
      ],
      children: [
        if (!m.ready)
          Padding(padding: const EdgeInsets.only(bottom: 12), child: HostNotice(m, action: false)),
        if (!m.local && (m.profile.authority.isNotEmpty || m.profile.pin.isNotEmpty)) ...[
          Rows([
            if (m.profile.authority.isNotEmpty) _InfoRow(w.hostAddress, 'link', m.profile.authority),
            if (m.profile.pin.isNotEmpty)
              _InfoRow(m.profile.ssh ? w.hostKey : w.hostFingerprint, 'shield', m.profile.pin),
          ]),
          const SizedBox(height: 4),
        ],
        // 断线后列出已知的服务器，状态写未知。
        if (m.ready || m.servers.isNotEmpty) ...[
          Cap(w.navServers),
          if (m.servers.isEmpty)
            Blank(w.hostNoServers)
          else
            for (final (i, game) in m.servers.indexed)
              Padding(
                key: ValueKey((m.profile.id, game.name)),
                padding: EdgeInsets.only(bottom: i + 1 == m.servers.length ? 0 : 12),
                child: ServerCard(m, game),
              ),
        ],
      ],
    );
  }

  Future<void> _more(BuildContext context) async {
    final m = host;
    final f = context.fleet;
    final act = await showSheet<String>(context, (sheet) {
      final w = sheet.w;
      Line item(String id, String icon, String title, {String? note, bool danger = false}) => Line(
        title,
        icon: icon,
        note: note,
        danger: danger,
        end: const SizedBox.shrink(),
        onTap: () => Navigator.pop(sheet, id),
      );
      return SheetBody(
        title: hostName(sheet, m),
        children: [
          const SizedBox(height: 12),
          Rows([
            if (m.canRefresh) item('refresh', 'refresh', w.actionRefresh),
            if (!m.connecting) item('edit', 'pencil', w.hostEdit),
            if (m.canDisconnect) item('disconnect', 'plug', w.hostDisconnect),
            item('forget', 'trash', w.hostRemove, note: w.hostRemoveNote, danger: true),
          ]),
        ],
      );
    });
    if (act == null || !context.mounted) return;
    switch (act) {
      case 'refresh':
        await f.refresh(m, forceAddresses: true);
      case 'edit':
        await editHost(context, m);
      case 'disconnect':
        await _disconnect(context);
      case 'forget':
        await _forget(context);
    }
  }

  Future<void> _disconnect(BuildContext context) async {
    final f = context.fleet;
    try {
      await f.disconnect(host);
    } catch (e) {
      if (context.mounted) await showIssue(context, e);
    }
  }

  Future<void> _forget(BuildContext context) async {
    final m = host;
    final f = context.fleet;
    final go = await showSheet<bool>(
      context,
      (sheet) => SheetBody(
        title: sheet.w.hostRemove,
        keys: [
          Pill(sheet.w.hostRemove, tone: Tone.kill, big: true, onTap: () => Navigator.pop(sheet, true)),
          SheetDismiss(sheet.w.actionCancel),
        ],
        children: [SheetText(sheet.w.hostRemoveNote)],
      ),
    );
    if (go != true || !context.mounted) return;
    Object? problem;
    try {
      await f.disconnect(m, forget: true);
    } catch (e) {
      problem = e;
    }
    // 本机记录已在断开时移除，无论远端注销是否成功都退出这一页。
    if (!context.mounted) return;
    final nav = Navigator.of(context);
    nav.popUntil((route) => route.isFirst);
    final home = nav.context;
    if (problem != null && home.mounted) await showIssue(home, problem);
  }
}

/// 一行标题加整段显示的值，用于管理地址和指纹。指纹要逐段核对，不能省略。
class _InfoRow extends StatelessWidget {
  const _InfoRow(this.title, this.icon, this.value);
  final String title, icon, value;

  @override
  Widget build(BuildContext context) {
    final s = context.skin;
    return Padding(
      padding: const EdgeInsets.fromLTRB(8, 8, 12, 8),
      child: Row(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Plate(
            size: 40,
            curve: Corner.icon,
            color: s.well,
            child: Ico(icon, color: s.muted),
          ),
          const SizedBox(width: 13),
          Expanded(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              mainAxisSize: MainAxisSize.min,
              children: [
                Text(
                  title,
                  style: face(Scale.body, color: s.text, weight: medium),
                ),
                Text(value, style: face(Scale.small, color: s.muted, mono: true)),
              ],
            ),
          ),
        ],
      ),
    );
  }
}
