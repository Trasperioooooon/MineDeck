import 'dart:async';

import 'package:flutter/foundation.dart';
import 'package:flutter/services.dart';

import 'bridge.dart';
import 'models.dart';

/// 只连接本应用的原生前台服务。本机记录不进入远端连接列表或凭据存储。
class LocalHost extends ChangeNotifier {
  LocalHost({MethodChannel? channel}) : _channel = channel ?? const MethodChannel('cn.minedeck.mobile/host');

  final MethodChannel _channel;
  Json _data = const {};
  List<String> _lines = const [];
  int _revision = -1, _ticket = 0;
  bool _foreground = true, _disposed = false, _polling = false, _writing = false;
  Timer? _timer;

  bool get available => _data['available'] == true;
  bool get created => _data['agreed'] == true;
  bool get vivo => _data['vivo'] == true;
  bool get confirmed => _data['confirmed'] == true;
  bool get wifi => _data['wifi'] == true;

  /// 通知栏里有没有停止入口。没有授权通知时，服务器照常运行但看不到通知。
  bool get notifies => _data['notify'] != false;
  bool get world => _data['world'] == true;
  bool get packed => _data['packed'] == true;
  String get phase => _data['phase'] ?? 'new';
  String get name => _data['name'] ?? 'Minecraft';
  String get version => _data['version'] ?? '';
  int get heap => _data['heap'] ?? 2;

  /// 可选的内存上限（GB），由原生层按设备内存给出。
  List<int> get heaps => _data['heaps'] is List ? listOf<int>(_data['heaps']) : const [1, 2, 3];
  int get run => number(_data['run']);
  int get progress => number(_data['progress']).clamp(0, 100);

  /// 停服时世界没有保存成功，与导出失败分开说明，后者见 [exportError]。
  String get error => _data['error'] == 'save' ? 'unsaved' : _data['error'] ?? '';
  String get exportStep => _data['exportStep'] ?? '';
  String get exportError => _data['exportError'] ?? '';
  String get lastExport => _data['lastExport'] ?? '';
  int get lastSize => number(_data['lastSize']);
  bool get running => phase == 'running';
  bool get stopped => const ['new', 'stopped', 'error'].contains(phase);
  bool get busy => _writing || exportStep.isNotEmpty;
  String get logDetail => _lines.isEmpty ? '' : _lines.reversed.take(8).toList().reversed.join('\n');

  // 只使用本次进程明确绑定的 Wi-Fi 地址，不从连接到的电脑推测地址。
  String? get ip {
    if (!running || !wifi || !_foreground) return null;
    final value = _data['address'] as String? ?? '';
    final m = RegExp(r'^([0-9.]+):25565$').firstMatch(value);
    return m != null && privateIp(m[1]!) ? m[1] : null;
  }

  Game get game => Game(
    name: name,
    mc: version,
    core: 'vanilla',
    status: running
        ? 'running'
        : stopped
        ? 'stopped'
        : phase == 'stopping'
        ? 'stopping'
        : phase == 'starting'
        ? 'starting'
        : 'installing',
    online: number(_data['online']),
    capacity: number(_data['capacity']),
    memory: heap * 1024,
    uptime: number(_data['uptime']),
    lastStart: _data['last'] ?? '',
    port: ip == null ? 0 : 25565,
    error: error,
  );

  void _changed() {
    if (!_disposed) notifyListeners();
  }

  void _schedule() {
    if (_disposed || !_foreground || !available || stopped && !busy) {
      _timer?.cancel();
      _timer = null;
      return;
    }
    _timer ??= Timer.periodic(const Duration(seconds: 1), (_) async {
      if (_polling) return;
      _polling = true;
      try {
        await refresh();
      } finally {
        _polling = false;
      }
    });
  }

  void setForeground(bool value) {
    if (_foreground == value || _disposed) return;
    _foreground = value;
    _schedule();
    invalidateAddress();
  }

  void invalidateAddress() {
    if (_disposed) return;
    ++_ticket;
    if (_data['address'] != null) {
      _data = {..._data, 'address': ''};
      _changed();
    }
    if (_foreground) unawaited(refresh());
  }

  Future<void> refresh() async {
    if (_disposed) return;
    final key = ++_ticket;
    try {
      final next = await _channel.invokeMapMethod<String, dynamic>('status', {'since': _revision});
      if (key != _ticket || _disposed || next == null) return;
      _data = next;
      if (next['lines'] is List) {
        _lines = listOf<String>(next['lines']);
        _revision = number(next['revision']);
      }
    } on MissingPluginException {
      if (key != _ticket || _disposed) return;
      _data = const {};
    } on PlatformException {
      if (key != _ticket || _disposed) return;
      _data = {..._data, 'address': '', 'wifi': false};
    }
    _schedule();
    _changed();
  }

  Future<dynamic> _call(String op, [Json? arguments]) async {
    try {
      return await _channel.invokeMethod<dynamic>(op, arguments);
    } on PlatformException catch (e) {
      throw DeckError('host.${e.code}');
    } on MissingPluginException {
      throw const DeckError('host.unsupported');
    }
  }

  Future<T> _write<T>(Future<T> Function() job) async {
    if (busy || _disposed || !_foreground) throw const DeckError('busy');
    _writing = true;
    ++_ticket;
    _schedule();
    _changed();
    try {
      return await job();
    } finally {
      try {
        await refresh();
      } finally {
        _writing = false;
        _schedule();
        _changed();
      }
    }
  }

  Future<void> create(String title, int gb, {required bool agreed}) async {
    if (created) throw const DeckError('busy');
    if (!agreed) throw const DeckError('host.terms');
    if (!wifi) throw const DeckError('host.wifi');
    await _write(() => _call('start', {'agreed': true, 'heap': gb, 'name': title}));
  }

  Future<void> perform(String op, {String? value}) async {
    if (!created || !const ['command', 'start', 'restart', 'stop', 'whitelist'].contains(op)) {
      throw const DeckError('invalid');
    }
    await _write(() async {
      final answer = await _call(op, switch (op) {
        'command' => {'command': value},
        'whitelist' => {'value': value},
        'start' => {'agreed': false, 'heap': heap},
        _ => null,
      });
      if (op == 'command' && answer != true) throw const DeckError('failed');
    });
  }

  Future<void> setMemory(int value) => _write(() async {
    await _call('memory', {'heap': value});
  });
  Future<void> terms() async => _call('terms');
  Future<void> openSettings() async => _call('settings');
  Future<void> confirmPower(bool value) => _write(() async {
    await _call('confirmed', {'value': value});
  });

  Future<Players> players() async {
    final result = Map<String, dynamic>.from(await _call('players') as Map);
    result['whitelist'] = listOf<Map>(result['whitelist']).map((entry) => Json.from(entry)).toList();
    return Players(result);
  }

  Future<bool> exportWorld({required bool stop, required int expectedRun}) => _write(() async {
    if (run != expectedRun || !created || running && !stop || !stopped && !running) {
      throw const DeckError('busy');
    }
    // 等用户确认停服期间，服务器自己异常停了，不能当作正常保存过的存档导出。
    if (stop && stopped && error.isNotEmpty) throw DeckError('host.$error');
    if (!packed) {
      await _call('pack', {'stop': stop, 'run': expectedRun});
      await refresh();
    }
    // 切到后台后不主动弹出系统选择器，已打包内容可从存档页继续保存。
    if (!_foreground || _disposed) return false;
    return await _call('save') == true;
  });

  Stream<List<String>> console() => Stream.multi((out) {
    var seen = -1;
    void emit() {
      if (_revision < 0 || seen == _revision) return;
      final count = seen < 0 || _revision < seen ? _lines.length : _revision - seen;
      seen = _revision;
      if (_lines.isNotEmpty) out.add(_lines.sublist((_lines.length - count).clamp(0, _lines.length)));
    }

    addListener(emit);
    emit();
    out.onCancel = () => removeListener(emit);
  });

  @override
  void dispose() {
    _disposed = true;
    _timer?.cancel();
    super.dispose();
  }
}
