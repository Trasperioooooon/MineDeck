import 'dart:async';

import 'package:flutter/services.dart';
import 'package:flutter/widgets.dart';
import 'package:intl/intl.dart' show DateFormat;
import 'package:share_plus/share_plus.dart';

import '../l10n/words.dart';
import 'bridge.dart';
import 'fleet.dart';
import 'kit/controls.dart';
import 'kit/ico.dart';
import 'kit/routes.dart';
import 'kit/screen.dart';
import 'kit/sheet.dart';
import 'kit/skin.dart';
import 'kit/surfaces.dart';
import 'models.dart';

/// 报错对应的一句话。原文只在「查看原因」里显示。
String issueText(Words w, Object error) => switch (error is DeckError ? error.code : '') {
  'insecure' => w.errorInsecure,
  'badAddress' => w.errorBadAddress,
  'invalid' => w.errorInvalidInput,
  'badPassword' => w.errorBadPassword,
  'loginDisabled' => w.errorLoginDisabled,
  'enterPassword' => w.errorEnterPassword,
  'expired' => w.errorExpired,
  'networkChanged' => w.errorNetworkChanged,
  'timeout' => w.errorTimeout,
  'unreachable' || 'closed' => w.errorUnreachable,
  'busy' || 'host.busy' => w.errorBusy,
  'duplicate' => w.errorDuplicateHost,
  'pinChanged' => w.errorPinChanged,
  'rateLimit' => w.errorRateLimit,
  'notMineDeck' => w.errorNotMineDeck,
  'forbidden' => w.errorForbidden,
  'redirect' => w.errorRedirect,
  'sshAuth' => w.errorSshAuth,
  'badKey' => w.errorBadKey,
  'passphrase' => w.errorPassphrase,
  'needURL' => w.errorNeedLocalUrl,
  'noForward' => w.errorNoForward,
  'tooLarge' => w.errorTooLarge,
  'startFailed' => w.lastStartFailed,
  'logoutFailed' => w.errorLogoutFailed,
  'storage' => w.errorStorage,
  'host.terms' => w.localEulaNeeded,
  'host.wifi' => w.hostErrorWifi,
  'host.java' => w.hostErrorJava,
  'host.service' => w.hostErrorService,
  'host.start' => w.hostErrorStart,
  'host.download' => w.hostErrorDownload,
  'host.interrupted' => w.hostErrorInterrupted,
  'host.openTerms' => w.hostErrorOpenTerms,
  'host.settings' => w.hostErrorSettings,
  'host.save' => w.hostErrorSave,
  'host.unsaved' => w.hostErrorUnsaved,
  'host.pack' => w.hostErrorPack,
  'host.destination' => w.hostErrorDestination,
  'host.storage' => w.hostErrorStorage,
  'host.cancelled' => w.hostErrorCancelled,
  'host.missingWorld' => w.hostErrorMissingWorld,
  'host.missingArchive' => w.hostErrorMissingArchive,
  'host.unsupported' => w.hostErrorUnsupported,
  _ => w.errorGeneric,
};

Future<void> showIssue(BuildContext context, Object error) {
  final detail = error is DeckError ? error.detail ?? '' : '';
  return showSheet<void>(
    context,
    (sheet) => SheetBody(
      title: issueText(sheet.w, error),
      keys: [SheetDismiss(sheet.w.actionClose, big: true)],
      children: [if (detail.isNotEmpty) RawText(detail)],
    ),
  );
}

/// 原始报错和日志片段，可以选中复制。
class RawText extends StatelessWidget {
  const RawText(this.text, {super.key});
  final String text;
  @override
  Widget build(BuildContext context) {
    final s = context.skin;
    return Container(
      width: double.infinity,
      margin: const EdgeInsets.only(top: 14),
      padding: const EdgeInsets.symmetric(horizontal: 16, vertical: 14),
      decoration: ShapeDecoration(color: s.termBg, shape: Corner.shape(Corner.block)),
      child: Text(text, style: face(12, color: s.termFg, mono: true, height: 1.6)),
    );
  }
}

// —— 开服机和服务器的说法 ——

String hostName(BuildContext context, Machine m) => m.local ? context.w.hostPhone : m.profile.name;
String hostKind(BuildContext context, Machine m) => m.local
    ? 'Android'
    : switch (m.profile.mode) {
        Access.lan => context.w.hostLan,
        Access.https => 'HTTPS',
        Access.ssh => 'SSH',
      };
String hostIcon(Machine m) => m.local
    ? 'phone'
    : m.profile.mode == Access.lan
    ? 'monitor'
    : 'cloud';
String gameKind(Game g) => '${g.coreLabel} ${g.mc}'.trim();

/// 手机上的导出和远端的启停都会占住这台服务器，期间不再接受别的操作。
bool isBusy(BuildContext context, Machine m, Game g) =>
    m.pending.containsKey(g.name) || m.local && context.fleet.local!.busy;

/// 「12/28 07:25」，不是今年的带年份。
String shortTime(BuildContext context, String raw) {
  final time = DateTime.tryParse(raw)?.toLocal();
  if (time == null) return raw;
  final locale = Localizations.localeOf(context).toString();
  return (time.year == DateTime.now().year ? DateFormat.Md(locale) : DateFormat.yMd(locale)).add_Hm().format(
    time,
  );
}

/// 运行时间。列表每四秒取一次，中间按秒走字。
class Uptime extends StatefulWidget {
  const Uptime(this.seconds, {super.key, required this.style});
  final int seconds;
  final TextStyle style;
  @override
  State<Uptime> createState() => _UptimeState();
}

class _UptimeState extends State<Uptime> {
  final passed = Stopwatch()..start();
  Timer? timer;

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    timer?.cancel();
    timer = context.live ? Timer.periodic(const Duration(seconds: 1), (_) => setState(() {})) : null;
  }

  @override
  void didUpdateWidget(Uptime old) {
    super.didUpdateWidget(old);
    if (old.seconds != widget.seconds) passed.reset();
  }

  @override
  void dispose() {
    timer?.cancel();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final all = widget.seconds + passed.elapsed.inSeconds;
    String two(int n) => n.toString().padLeft(2, '0');
    return Text('${all ~/ 3600}:${two(all ~/ 60 % 60)}:${two(all % 60)}', style: widget.style);
  }
}

// —— 状态 ——

class _Tag extends StatelessWidget {
  const _Tag(this.text, this.color, this.lamp, {this.halo, this.blink = false, this.size = Scale.small});
  final String text;
  final Color color, lamp;
  final Color? halo;
  final bool blink;
  final double size;
  @override
  Widget build(BuildContext context) => Row(
    mainAxisSize: MainAxisSize.min,
    children: [
      Lamp(lamp, halo: halo, blink: blink),
      const SizedBox(width: 7),
      Flexible(
        child: Text(
          text,
          style: face(size, color: color, weight: medium, height: 1.25),
        ),
      ),
    ],
  );
}

/// 服务器状态。断线时传 `unknown`，不沿用断线前的状态。
class GameState extends StatelessWidget {
  const GameState(this.status, {super.key, this.busy = false, this.size = Scale.small});
  GameState.of(Machine m, Game g, {super.key, this.busy = false, this.size = Scale.small})
    : status = m.ready && m.game(g.name) != null ? g.status : 'unknown';
  final String status;
  final bool busy;
  final double size;

  static String word(Words w, String status, bool busy) => switch (status) {
    'running' when !busy => w.stateRunning,
    'stopped' when !busy => w.stateStopped,
    'starting' => w.stateStarting,
    'stopping' => w.stateStopping,
    'installing' => w.stateInstalling,
    _ => busy ? w.stateWorking : w.stateUnknown,
  };

  @override
  Widget build(BuildContext context) {
    final s = context.skin;
    final text = word(context.w, status, busy);
    if (busy || const ['starting', 'stopping', 'installing'].contains(status)) {
      return _Tag(text, s.warningText, s.warning, blink: true, size: size);
    }
    return status == 'running'
        ? _Tag(text, s.successText, s.success, halo: s.successSubtle, size: size)
        : _Tag(text, s.muted, s.muted, size: size);
  }
}

class HostState extends StatelessWidget {
  const HostState(this.m, {super.key, this.size = Scale.small});
  final Machine m;
  final double size;
  @override
  Widget build(BuildContext context) {
    final s = context.skin;
    final w = context.w;
    return m.ready
        ? _Tag(w.hostConnected, s.successText, s.success, halo: s.successSubtle, size: size)
        : m.connecting
        ? _Tag(w.hostConnecting, s.warningText, s.warning, blink: true, size: size)
        : _Tag(m.phase == Phase.signIn ? w.hostSignedOut : w.hostOffline, s.dangerText, s.danger, size: size);
  }
}

/// 封面条：头像、名称、一行说明和状态。放不下时状态折到下一行。
class ServerStrip extends StatelessWidget {
  const ServerStrip(
    this.game, {
    super.key,
    required this.note,
    this.state,
    this.word = '',
    this.small = false,
  });
  final Game game;
  final String note, word;
  final Widget? state;
  final bool small;

  @override
  Widget build(BuildContext context) {
    final s = context.skin;
    return Fade(
      tone: Fade.toneOf(game.core),
      shape: Corner.shape(Corner.cover),
      child: Padding(
        padding: const EdgeInsets.fromLTRB(8, 8, 12, 8),
        child: LayoutBuilder(
          builder: (context, box) {
            final tag = state;
            final need = textWidth(context, word, face(Scale.small, weight: medium)) + 27;
            final below = tag != null && box.maxWidth - 64 - need < 124;
            return Row(
              children: [
                CoreTile(game.core, size: small ? 44 : 52),
                const SizedBox(width: 12),
                Expanded(
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    mainAxisSize: MainAxisSize.min,
                    children: [
                      Text(
                        game.name,
                        maxLines: context.roomy ? 2 : 1,
                        overflow: TextOverflow.ellipsis,
                        style: face(Scale.head, color: s.text, weight: bold, height: 1.25),
                      ),
                      const SizedBox(height: 2),
                      Text(
                        note,
                        maxLines: tag == null || context.roomy ? 2 : 1,
                        overflow: TextOverflow.ellipsis,
                        style: face(Scale.small, color: s.text),
                      ),
                      if (below) Padding(padding: const EdgeInsets.only(top: 5), child: tag),
                    ],
                  ),
                ),
                if (tag != null && !below) ...[const SizedBox(width: 10), tag],
              ],
            );
          },
        ),
      ),
    );
  }
}

/// 上次启动失败、存档导出失败一类的提示行，点开看原因。
class Trouble extends StatelessWidget {
  const Trouble(this.text, {super.key, this.onTap});
  final String text;
  final VoidCallback? onTap;
  @override
  Widget build(BuildContext context) {
    final s = context.skin;
    final shape = Corner.shape(Corner.tile);
    final action = Text(context.w.viewReason, style: face(Scale.sub, color: s.dangerText));
    return Tap(
      onTap: onTap,
      shape: shape,
      child: Container(
        constraints: const BoxConstraints(minHeight: 44),
        padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 9),
        decoration: ShapeDecoration(color: s.dangerSubtle, shape: shape),
        child: Row(
          children: [
            Ico('warn', size: 16, color: s.dangerText),
            const SizedBox(width: 8),
            Expanded(
              child: Text(text, style: face(Scale.sub, color: s.dangerText)),
            ),
            if (onTap != null) ...[
              const SizedBox(width: 8),
              context.roomy ? Ico('chevronRight', size: 15, color: s.dangerText) : action,
            ],
          ],
        ),
      ),
    );
  }
}

// —— 操作 ——

/// 启动直接执行，停止和重启先列出目标服务器和受影响的玩家。
Future<void> operate(BuildContext context, Machine m, Game game, String op) async {
  final fleet = context.fleet;
  final generation = m.generation;
  if (op != 'start') {
    final stop = op == 'stop';
    final go = await showSheet<bool>(context, (sheet) {
      final w = sheet.w;
      final now = current(sheet, m, game);
      // 等待确认期间断线或服务器被删除，人数已经不可信，也没有东西可以操作。
      final live = m.ready && m.game(game.name) != null;
      return SheetBody(
        title: stop ? w.actionStopServer : w.actionRestartServer,
        keys: [
          Pill(
            stop ? w.actionStop : w.actionRestart,
            icon: stop ? 'stop' : 'refresh',
            tone: stop ? Tone.kill : Tone.solid,
            big: true,
            onTap: live ? () => Navigator.pop(sheet, true) : null,
          ),
          SheetDismiss(w.actionCancel),
        ],
        children: [
          Target(m, now),
          SheetText(
            !m.ready
                ? w.hostOffline
                : !live
                ? w.errorServerMissing
                : now.online > 0
                ? w.stopPlayers(n: now.online)
                : w.stopNobody,
          ),
        ],
      );
    });
    if (go != true || !context.mounted || !m.ready || generation != m.generation) return;
  }
  unawaited(HapticFeedback.mediumImpact());
  try {
    await fleet.perform(m, game.name, op);
  } catch (e) {
    if (context.mounted) await showIssue(context, e);
  }
}

/// 弹层打开期间，人数和状态还在变。从这里取最新的一份，弹层随之重建。
Game current(BuildContext context, Machine m, Game game) {
  context.fleet;
  return m.game(game.name) ?? game;
}

/// 确认弹层里的目标：哪台服务器，在哪台开服机上。
class Target extends StatelessWidget {
  const Target(this.m, this.game, {super.key});
  final Machine m;
  final Game game;
  @override
  Widget build(BuildContext context) => Padding(
    padding: const EdgeInsets.only(top: 14),
    child: ServerStrip(
      game,
      small: true,
      note: hostName(context, m),
      state: GameState.of(m, game),
      word: GameState.word(context.w, game.status, false),
    ),
  );
}

Future<void> copyText(String text) async {
  await Clipboard.setData(ClipboardData(text: text));
  unawaited(HapticFeedback.selectionClick());
}

String addressLabel(Words w, JoinAddress address) => address.tunnel
    ? w.addressTunnel
    : address.lan
    ? w.addressLan
    : w.addressPublic;

/// 交给系统的分享面板。[context] 取自被点的键，平板上面板从它旁边弹出。
Future<void> shareAddress(BuildContext context, Game game, JoinAddress address) async {
  final text = '${game.name} · ${addressLabel(context.w, address)}\n${address.value}';
  try {
    await SharePlus.instance.share(ShareParams(text: text, sharePositionOrigin: placeOf(context)));
  } catch (e) {
    if (context.mounted) await showIssue(context, e);
  }
}

/// 复制后图标变成对勾，片刻后恢复。
class CopyKey extends StatefulWidget {
  const CopyKey(this.value, {super.key});
  final String value;
  @override
  State<CopyKey> createState() => _CopyKeyState();
}

class _CopyKeyState extends State<CopyKey> {
  bool done = false;
  Timer? timer;

  @override
  void dispose() {
    timer?.cancel();
    super.dispose();
  }

  Future<void> _copy() async {
    await copyText(widget.value);
    if (!mounted) return;
    setState(() => done = true);
    timer?.cancel();
    timer = Timer(const Duration(milliseconds: 1300), () => setState(() => done = false));
  }

  @override
  Widget build(BuildContext context) =>
      IconKey(done ? 'check' : 'copy', done ? context.w.addressCopied : context.w.addressCopy, _copy);
}
