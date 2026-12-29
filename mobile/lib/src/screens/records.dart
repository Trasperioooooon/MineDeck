import 'dart:async';

import 'package:flutter/widgets.dart';

import '../bridge.dart';
import '../fleet.dart';
import '../kit/controls.dart';
import '../kit/screen.dart';
import '../kit/skin.dart';
import '../kit/surfaces.dart';
import '../parts.dart';
import 'home.dart';

/// 玩家、备份一类按服务器读取的列表。
///
/// 页面被盖住、断线或离开后丢弃旧请求，回来时重新读取。读取失败保留已显示的内容，
/// 断线、服务器被删除或换过连接后，不再显示原来的列表。
abstract class RecordsState<W extends StatefulWidget, T> extends State<W> {
  late Fleet fleet;
  T? data;
  Object? error;
  bool loading = false, writing = false;
  bool _active = false;
  int _seen = 0, _epoch = 0, _generation = -1, _resumes = 0;
  Timer? _timer;

  Machine get machine;
  String get server;
  Future<T> fetch();

  /// 需要定时刷新时返回 true，目前只有玩家列表。
  bool get poll => false;

  int get _changes => machine.changes[server] ?? 0;
  bool get busy => writing || machine.pending.containsKey(server);

  /// 连得上，并且这台服务器还在。
  bool get usable => machine.ready && machine.game(server) != null;

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    fleet = context.fleet;
    // 断线、被删除或换过连接以后，原来的内容作废，恢复后从头读取。
    if (_generation != machine.generation || !usable) {
      _generation = machine.generation;
      ++_epoch;
      loading = false;
      data = null;
      error = null;
    }
    // 切到后台时不再重建界面，回来才走到这里，要当作重新打开。切走之前发出的读取不再采用。
    if (_resumes != fleet.resumes) {
      _resumes = fleet.resumes;
      ++_epoch;
      _active = loading = false;
    }
    final active = context.live && usable;
    if (!active) {
      ++_epoch;
      _timer?.cancel();
      _timer = null;
      loading = false;
    } else if (!_active || _seen != _changes || data == null && !loading && error == null) {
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
    // 切到后台后不再重建界面，定时器要到回前台才停，这里先拦下请求。
    if (!mounted || loading || !usable || !fleet.foreground) return;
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
    if (!machine.ready) return [HostNotice(machine)];
    if (!usable) return [Blank(context.w.errorServerMissing)];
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
