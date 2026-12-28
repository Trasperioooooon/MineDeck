import 'dart:async';

import 'package:flutter/widgets.dart';

import '../bridge.dart';
import '../fleet.dart';
import '../kit/controls.dart';
import '../kit/screen.dart';
import '../kit/skin.dart';
import '../kit/surfaces.dart';
import '../parts.dart';

/// 玩家、备份一类按服务器读取的列表。
///
/// 保留已显示的内容，页面被盖住或离开后丢弃旧请求；这台服务器的列表被改过就重新读取一次。
abstract class RecordsState<W extends StatefulWidget, T> extends State<W> {
  late Fleet fleet;
  T? data;
  Object? error;
  bool loading = false, writing = false;
  bool _active = false;
  int _seen = 0, _epoch = 0;
  Timer? _timer;

  Machine get machine;
  String get server;
  Future<T> fetch();

  /// 需要定时刷新时返回 true，目前只有玩家列表。
  bool get poll => false;

  int get _changes => machine.changes[server] ?? 0;
  bool get busy => writing || machine.pending.containsKey(server);

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    fleet = context.fleet;
    final active = context.live && machine.ready && machine.game(server) != null;
    if (!active) {
      ++_epoch;
      _timer?.cancel();
      _timer = null;
      loading = false;
    } else if (_seen != _changes ||
        data == null && !loading && error == null ||
        !_active && poll ||
        !_active && error != null) {
      _start();
    }
    _active = active;
  }

  void _start() {
    unawaited(load());
    if (!poll) return;
    _timer?.cancel();
    _timer = Timer.periodic(const Duration(seconds: 8), (_) {
      if (!writing) unawaited(load());
    });
  }

  Future<void> load() async {
    if (!mounted || loading) return;
    loading = true;
    _seen = _changes;
    final run = ++_epoch;
    try {
      final result = await fetch();
      if (mounted && _epoch == run) {
        setState(() {
          data = result;
          error = null;
        });
      }
    } catch (e) {
      if (mounted && _epoch == run) setState(() => error = e);
    } finally {
      if (_epoch == run) loading = false;
    }
  }

  /// 修改后重新读取。返回是否成功，失败的说明已经显示过。
  Future<bool> write(String action, {String? value}) async {
    if (busy) return false;
    setState(() => writing = true);
    Object? problem;
    try {
      await fleet.perform(machine, server, action, value: value);
    } catch (e) {
      problem = e;
    }
    // 没有等到答复的备份或名单修改可能已经完成，同样重新读取列表。
    if (mounted && (problem == null || problem is DeckError && problem.unsettled)) {
      ++_epoch;
      loading = false;
      await load();
    }
    if (!mounted) return problem == null;
    setState(() => writing = false);
    if (problem != null) await showIssue(context, problem);
    return problem == null;
  }

  @override
  void dispose() {
    _timer?.cancel();
    ++_epoch;
    super.dispose();
  }

  /// 读到之前显示等待，读取失败时在内容上方说明，下一次成功后自动消失。
  List<Widget> shown(List<Widget> Function(T data) content) {
    final now = data, problem = error;
    return [
      if (problem != null)
        Padding(
          padding: const EdgeInsets.only(bottom: 12),
          child: Notice(
            issueText(context.w, problem),
            action: now == null ? Pill(context.w.actionRetry, icon: 'refresh', onTap: load) : null,
          ),
        ),
      if (now != null) ...content(now) else if (problem == null) const Blank('', busy: true),
    ];
  }
}
