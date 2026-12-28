import 'dart:async';

import 'package:flutter/widgets.dart';

import '../fleet.dart';
import '../kit/controls.dart';
import '../kit/routes.dart';
import '../kit/screen.dart';
import '../kit/sheet.dart';
import '../kit/skin.dart';
import '../kit/surfaces.dart';
import '../models.dart';
import 'records.dart';

Future<void> openPlayers(BuildContext context, Machine m, String name) =>
    Navigator.of(context).push(SlideRoute<void>((_) => PlayersPage(m, name)));

/// 服务器页里的一行，写出在线玩家的名字。名单在人数变化时才重读，不定时刷新。
class PlayersLine extends StatefulWidget {
  const PlayersLine(this.host, this.name, {super.key});
  final Machine host;
  final String name;
  @override
  State<PlayersLine> createState() => _PlayersLineState();
}

class _PlayersLineState extends RecordsState<PlayersLine, Players> {
  int? _online;

  @override
  Machine get machine => widget.host;
  @override
  String get server => widget.name;
  @override
  Future<Players> fetch() => fleet.players(machine, server);

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    final now = machine.game(server)?.online;
    if (now != _online && data != null) unawaited(load());
    _online = now;
  }

  @override
  Widget build(BuildContext context) {
    final w = context.w;
    final game = machine.game(server);
    final names = data?.online ?? const [];
    final several = game != null && game.running && game.online > 0;
    final comma = const ['zh', 'ja'].contains(Localizations.localeOf(context).languageCode) ? '、' : ', ';
    return Line(
      w.players,
      icon: 'player',
      // 名单还没读到时先写人数。
      note: !several
          ? w.playersNobody
          : names.isEmpty
          ? null
          : names.join(comma),
      value: several && names.isEmpty ? game.playerLabel : null,
      onTap: () => openPlayers(context, machine, server),
    );
  }
}

class PlayersPage extends StatefulWidget {
  const PlayersPage(this.host, this.name, {super.key});
  final Machine host;
  final String name;

  @override
  State<PlayersPage> createState() => _PlayersState();
}

class _PlayersState extends RecordsState<PlayersPage, Players> {
  @override
  Machine get machine => widget.host;
  @override
  String get server => widget.name;
  @override
  bool get poll => true;
  @override
  Future<Players> fetch() => fleet.players(machine, server);

  Future<void> _invite() async {
    final shown = data;
    if (shown == null || busy) return;
    final name = await showSheet<String>(context, (_) => _InviteSheet(shown.whitelist));
    if (name == null || !mounted) return;
    await write('whitelist', value: name);
  }

  @override
  Widget build(BuildContext context) {
    final w = context.w;
    final m = widget.host;
    final game = m.game(widget.name);
    // 本机服务器没运行时没有玩家会话，不能改名单；列表还没读到时也无法判断重名。
    final canAdd = usable && data != null && (!m.local || game?.running == true);
    return Screen(
      title: w.players,
      refresh: load,
      actions: [
        Pill(
          w.whitelistAdd,
          icon: 'plus',
          tone: Tone.solid,
          big: true,
          busy: busy,
          onTap: canAdd ? _invite : null,
        ),
      ],
      children: shown((p) {
        final capacity = game?.capacity ?? 0;
        final online = capacity > 0 ? '${p.online.length} / $capacity' : '${p.online.length}';
        return [
          Cap(w.playersOnline, note: online, first: true),
          if (p.online.isEmpty)
            Blank(w.playersNobody)
          else
            Rows([for (final name in p.online) _Person(name)]),
          Cap(
            w.whitelist,
            note: '${p.whitelist.length}',
            end: p.enabled == null ? null : _WhitelistState(p.enabled!),
          ),
          if (p.whitelist.isEmpty)
            Blank(w.whitelistEmpty)
          else
            Rows([for (final name in p.whitelist) _Person(name)]),
        ];
      }),
    );
  }
}

/// 名字首字母的方块加名字。
class _Person extends StatelessWidget {
  const _Person(this.name);
  final String name;

  @override
  Widget build(BuildContext context) =>
      Line(name, letter: name.isEmpty ? '' : name.substring(0, 1).toUpperCase(), mute: true);
}

/// 白名单是否开启的状态标签，enabled 为空时整个不显示。
class _WhitelistState extends StatelessWidget {
  const _WhitelistState(this.on);
  final bool on;

  @override
  Widget build(BuildContext context) {
    final s = context.skin;
    final w = context.w;
    return Row(
      mainAxisSize: MainAxisSize.min,
      children: [
        Lamp(on ? s.success : s.muted, halo: on ? s.successSubtle : null),
        const SizedBox(width: 7),
        Text(
          on ? w.whitelistOn : w.whitelistOff,
          style: face(Scale.small, color: on ? s.successText : s.muted, weight: medium),
        ),
      ],
    );
  }
}

/// 加入白名单的弹层。名字先在本地校验，合法才把名字交回页面写入。
class _InviteSheet extends StatefulWidget {
  const _InviteSheet(this.existing);
  final List<String> existing;

  @override
  State<_InviteSheet> createState() => _InviteSheetState();
}

class _InviteSheetState extends State<_InviteSheet> {
  final field = TextEditingController();
  String? error;

  @override
  void dispose() {
    field.dispose();
    super.dispose();
  }

  void _submit() {
    final w = context.w;
    final value = field.text.trim();
    if (!RegExp(r'^[A-Za-z0-9_]{1,16}$').hasMatch(value)) {
      setState(() => error = w.errorPlayerName);
      return;
    }
    // 服务器上的名单不区分大小写，重名判断也按同样规则。
    if (widget.existing.any((n) => n.toLowerCase() == value.toLowerCase())) {
      setState(() => error = w.errorPlayerListed);
      return;
    }
    Navigator.pop(context, value);
  }

  @override
  Widget build(BuildContext context) {
    final w = context.w;
    return SheetBody(
      title: w.whitelistAdd,
      keys: [Pill(w.whitelistAdd, icon: 'plus', tone: Tone.solid, big: true, onTap: _submit)],
      children: [
        Field(w.playerName, field, mono: true, max: 16, autofocus: true, error: error, onSubmit: _submit),
      ],
    );
  }
}
