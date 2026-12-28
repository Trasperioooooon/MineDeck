import 'dart:async';

import 'package:flutter/widgets.dart';

import 'bridge.dart';
import 'fleet.dart';
import 'kit/skin.dart';

/// 一台服务器的日志订阅。断开后自动重订，间隔逐步拉长到 20 秒。
///
/// 每次订阅都会先回放历史，等到第一批才替换旧内容，不能按行去重。
class LogFeed extends ChangeNotifier {
  LogFeed(this.fleet, this.host, this.server, {required this.limit}) {
    fleet.addListener(_check);
  }
  final Fleet fleet;
  final Machine host;
  final String server;
  final int limit;
  final List<String> lines = [];
  Object? issue;

  /// 收到重新订阅后的第一批，旧内容已经换掉。
  int replays = 0;
  bool _awaiting = true, _on = false, _disposed = false;
  late bool _front = fleet.foreground;
  int _ticket = 0, _delay = 1;
  StreamSubscription<List<String>>? _subscription;
  Timer? _retry;

  /// 页面可见且开服机连得上时才订阅。
  void follow(bool on) {
    if (_on == on) return;
    _on = on;
    on && _front ? _watch() : _stop();
  }

  // 应用在后台时不再重建界面，不能等页面来通知。回到前台不沿用后台期间累积的重试间隔。
  void _check() {
    if (_front == fleet.foreground) return;
    _front = fleet.foreground;
    _delay = 1;
    if (_on) _front ? _watch() : _stop();
  }

  void _stop() {
    ++_ticket;
    _retry?.cancel();
    unawaited(_subscription?.cancel());
    _subscription = null;
  }

  void _watch() {
    _stop();
    _awaiting = true;
    final run = _ticket;
    _subscription = fleet
        .console(host, server)
        .listen(
          (batch) {
            if (run != _ticket) return;
            if (_awaiting) {
              lines.clear();
              ++replays;
            }
            _awaiting = false;
            _delay = 1;
            issue = null;
            lines.addAll(batch);
            if (lines.length > limit) lines.removeRange(0, lines.length - limit);
            notifyListeners();
          },
          onError: (Object e) {
            if (run != _ticket) return;
            issue = e;
            notifyListeners();
          },
          onDone: () {
            if (run != _ticket || !_on || !_front || !host.ready) return;
            if (issue case DeckError(
              :final code,
            ) when const ['expired', 'pinChanged', 'forbidden', 'notMineDeck'].contains(code)) {
              return;
            }
            _retry = Timer(Duration(seconds: _delay), _watch);
            _delay = (_delay * 2).clamp(1, 20);
          },
        );
  }

  @override
  void notifyListeners() {
    if (!_disposed) super.notifyListeners();
  }

  @override
  void dispose() {
    _disposed = true;
    fleet.removeListener(_check);
    _stop();
    super.dispose();
  }
}

// 原版、Paper 和 NeoForge 三种前缀，与后端 internal/mclog 的写法一致。
final _prefix = RegExp(
  r'^\[(\d{2}:\d{2}:\d{2})(?:\.\d{3})?(?: ([A-Z]+)|\] \[[^\]]+/([A-Z]+)(?:\] \[[^\]]*)?)\]: (.*)$',
);
final _bad = RegExp(r'ERROR|SEVERE|FATAL|Exception|^\tat |^Caused by');
final _good = RegExp(r'^Done \(|^Saved the game|^\S+ joined the game$');

/// 手机屏幕窄，只留时间和正文，级别改用颜色表示。
TextSpan logSpan(Skin s, String line) {
  if (line.startsWith('>') || line.startsWith('[MineDeck]')) {
    return TextSpan(
      text: line,
      style: TextStyle(color: s.termCmd),
    );
  }
  final m = _prefix.firstMatch(line);
  final level = m == null ? '' : m[2] ?? m[3]!;
  final text = m == null ? line : m[4]!;
  final color = const ['ERROR', 'SEVERE', 'FATAL'].contains(level) || m == null && _bad.hasMatch(line)
      ? s.termErr
      : level == 'WARN' || m == null && line.contains('WARN')
      ? s.termWarn
      : _good.hasMatch(text)
      ? s.termCmd
      : s.termFg;
  return TextSpan(
    children: [
      if (m != null)
        TextSpan(
          text: '${m[1]} ',
          style: TextStyle(color: Skin.mix(s.termFg, s.termBg, .6)),
        ),
      TextSpan(
        text: text,
        style: TextStyle(color: color),
      ),
    ],
  );
}
