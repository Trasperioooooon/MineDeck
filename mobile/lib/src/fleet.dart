import 'dart:async';
import 'dart:convert';
import 'dart:math' as math;

import 'package:flutter/foundation.dart';
import 'package:flutter_secure_storage/flutter_secure_storage.dart';

import 'bridge.dart';
import 'local_host.dart';
import 'models.dart';

abstract interface class Vault {
  Future<String?> load();
  Future<void> save(String value);
  Future<String?> loadSecret(String id);
  Future<void> saveSecret(String id, String value);
  Future<void> deleteSecret(String id);
}

class DeviceVault implements Vault {
  const DeviceVault();
  static const _storage = FlutterSecureStorage(
    iOptions: IOSOptions(accessibility: KeychainAccessibility.unlocked_this_device),
  );
  static const _key = 'minedeck.mobile.v1';
  @override
  Future<String?> load() => _storage.read(key: _key);
  @override
  Future<void> save(String value) => _storage.write(key: _key, value: value);
  @override
  Future<String?> loadSecret(String id) => _storage.read(key: '$_key.ssh.$id');
  @override
  Future<void> saveSecret(String id, String value) => _storage.write(key: '$_key.ssh.$id', value: value);
  @override
  Future<void> deleteSecret(String id) => _storage.delete(key: '$_key.ssh.$id');
}

class Machine {
  Machine(this.profile, {this.local = false});
  final bool local;
  Profile profile;
  Phase phase = Phase.disconnected;
  DeckError? error;
  List<Game> servers = const []; // 断开后保留最后一次的列表，界面按状态未知显示
  Addresses addresses = const Addresses();
  final Map<String, String> pending = {}; // 正在执行操作的服务器和操作名，同一台服务器一次只接受一个
  final Map<String, int> changes = {}; // 每台服务器的备份和名单改过几次，页面据此判断列表是否过时
  final Map<String, String> drafts = {};
  int? _handle;
  int _generation = 0;
  int _readTicket = 0;
  bool _refreshing = false;
  int _misses = 0, _wait = 0; // 断线后连续失败的次数，以及还要跳过几轮再试
  bool _again = false; // 正在连接时又换了网，这次失败后马上再试
  int _attempt = 0;
  Future<void> _latest = Future.value(); // 最后一次发出的列表请求
  Future<void>? _closing;
  DateTime? _lastAddresses;
  DateTime? retryAt;

  bool _listed = false; // 这次连接已经取到过服务器列表

  /// 已经连上，并且取到了服务器列表。
  bool get ready => _linked && _listed;

  /// 正在建立连接，或者刚连上、还没有取到列表。
  bool get connecting => _linking || _linked && !_listed;
  bool get _linked => phase == Phase.ready;
  bool get _linking => phase == Phase.connecting;

  /// 还有连接或保存的登录可以断开。
  bool get canDisconnect =>
      canRefresh || profile.session != null || profile.ssh && _saved && phase != Phase.disconnected;
  bool get _saved => profile.keep && (profile.ssh ? profile.pin.isNotEmpty : profile.session != null);
  void _settle() {
    _misses = _wait = 0;
    _again = false;
  }

  int get generation => _generation;
  bool get canRefresh => local || !_linking && _handle != null;
  Game? game(String name) => servers.where((g) => g.name == name).firstOrNull;
  int get secondsToRetry {
    final remaining = retryAt?.difference(DateTime.now()).inMilliseconds ?? 0;
    return remaining <= 0 ? 0 : (remaining + 999) ~/ 1000;
  }
}

/// 每个对象只对应一台开服机。关闭或切换会话时先使旧请求失效，
/// 迟到的结果不能覆盖重连后的列表，写操作不会自动重试。
class Fleet extends ChangeNotifier {
  Fleet(this.bridge, this.vault, {this.local}) {
    local?.addListener(_syncLocal);
  }
  final Bridge bridge;
  final Vault vault;
  final LocalHost? local;
  final Machine _phone =
      Machine(const Profile(id: 'device', name: '', mode: Access.lan, address: ''), local: true)
        ..phase = Phase.ready
        .._listed = true;
  Machine? get phone => local?.created == true ? _phone : null;
  bool get canCreate => local?.available == true && phone == null;
  // 仅这里合并展示列表。手机没有远端句柄，不参与自动连接、断开或凭据持久化。
  List<Machine> get visibleHosts => [?phone, ..._hosts];

  void _syncLocal() {
    final host = local;
    if (host == null || _disposed) return;
    _phone.servers = host.created ? [host.game] : const [];
    _phone.addresses = Addresses(lanIps: [?host.ip]);
    _changed();
  }

  final List<Machine> _hosts = [];
  final Map<Machine, int> _opening = {};
  List<Machine> get hosts => List.unmodifiable(_hosts);
  bool loading = true, storageFailed = false;
  bool _loaded = false, _disposed = false, _foreground = true;
  bool get foreground => _foreground;
  int resumes = 0; // 回到前台几次，页面据此判断要不要重新读取
  String theme = 'system', language = 'system', scheme = 'craft';
  bool large = false;
  Timer? _poll;
  Future<void> _writes = Future.value();
  final _deleting = <String>{};
  final _unread = <Machine>{};
  final _cooldowns = <String, ({Timer timer, DateTime until, int seconds})>{};

  Future<void> initialize() async {
    if (_loaded || _disposed) return;
    final localRead = local?.refresh();
    try {
      final raw = await vault.load();
      if (_disposed) return;
      if (raw != null) {
        final state = jsonDecode(raw) as Json;
        final profiles = (state['hosts'] as List).map((p) {
          final m = Machine(Profile.fromJson(p as Json));
          if (p['loginRequired'] == true) m.phase = Phase.signIn;
          return m;
        }).toList();
        theme = state['theme'] ?? 'system';
        language = state['language'] ?? 'system';
        scheme = state['scheme'] ?? 'craft';
        large = state['large'] == true;
        _hosts.addAll(profiles);
      }
      _loaded = true;
      storageFailed = false;
    } catch (_) {
      // 钥匙串未解锁或文档损坏时不能用空列表覆盖原记录。
      storageFailed = true;
    }
    await localRead;
    if (_disposed) return;
    loading = false;
    _changed();
    if (!_loaded || _disposed) return;
    for (final m in _hosts) {
      if (m._saved && m.phase != Phase.signIn) unawaited(resumeSession(m));
    }
    _startPoll();
  }

  void _changed() {
    if (!_disposed) notifyListeners();
  }

  /// 返回是否已经全部写入。没有写入或删除的留到下一次，首页同时给出重试入口。
  Future<bool> persist() {
    _changed();
    if (!_loaded) return Future.value(false);
    final done = _writes.then((_) async {
      final state = jsonEncode({
        'hosts': [
          for (final m in _hosts)
            {
              ...m.profile.toJson(),
              // 重启应用也不能再次尝试已被拒绝的 SSH 凭据。
              if (m._saved && (m.phase == Phase.signIn || m.phase == Phase.disconnected))
                'loginRequired': true,
            },
        ],
        'theme': theme,
        'scheme': scheme,
        'language': language,
        'large': large,
      });
      try {
        for (final id in _deleting.toList()) {
          await vault.deleteSecret(id);
          _deleting.remove(id);
        }
        await vault.save(state);
        if (storageFailed && _unread.isEmpty) {
          storageFailed = false;
          _changed();
        }
        return true;
      } catch (_) {
        storageFailed = true;
        _changed();
        return false;
      }
    });
    _writes = done;
    return done;
  }

  Future<void> retryStorage() async {
    if (!_loaded) return initialize();
    for (final m in _unread.toList()) {
      if (!_disposed && _hosts.contains(m)) await resumeSession(m);
    }
    await persist();
  }

  // 限流属于目标地址。退出表单重新进入也要沿用服务器给出的等待时间。
  int retryIn(Profile p) {
    final wait = _cooldowns[p.authority];
    if (wait == null) return 0;
    final remaining = wait.until.difference(DateTime.now()).inMilliseconds;
    return math.max(0, math.min(wait.seconds - wait.timer.tick, (remaining + 999) ~/ 1000));
  }

  void _limit(Machine m, int seconds) {
    if (seconds <= 0) return;
    final p = m.profile;
    _cooldowns.remove(p.authority)?.timer.cancel();
    final until = DateTime.now().add(Duration(seconds: seconds));
    m.retryAt = until;
    final timer = Timer.periodic(const Duration(seconds: 1), (timer) {
      if (retryIn(p) == 0) {
        timer.cancel();
        _cooldowns.remove(p.authority);
        if (m.retryAt == until) m.retryAt = null;
      }
      _changed();
    });
    _cooldowns[p.authority] = (timer: timer, until: until, seconds: seconds);
  }

  void _startPoll() {
    _poll?.cancel();
    if (!_foreground || _disposed) return;
    _poll = Timer.periodic(const Duration(seconds: 4), (_) {
      for (final m in _hosts) {
        if (m._refreshing || m._linking) continue;
        if (m._linked) {
          unawaited(refresh(m));
        } else if (m.phase == Phase.offline && m._wait-- <= 0) {
          unawaited(_recover(m));
        }
      }
    });
  }

  /// 断线的开服机由轮询继续尝试，连续失败时间隔逐步拉长到一分钟。
  /// 登录失效或用户主动断开的不自动尝试。
  Future<void> _recover(Machine m) async {
    final attempt = ++m._attempt;
    if (m.canRefresh) {
      await refresh(m, forceAddresses: true);
    } else {
      await resumeSession(m);
    }
    // 期间可能已由用户断开或换成新的连接，只有仍处于断线状态才计入失败。
    if (m.phase != Phase.offline || attempt != m._attempt) return;
    m._wait = m._again ? 0 : math.min(1 << m._misses, 14);
    m._misses = m._again ? 0 : math.min(m._misses + 1, 4);
    m._again = false;
  }

  /// 切回前台或换网后不等下一轮，马上核对一次。
  void _wake(Machine m) {
    if (m._linking) m._again = true;
    if (!m._linked && m.phase != Phase.offline) return;
    m._misses = 0;
    unawaited(_recover(m));
  }

  /// 用户点「重新连接」。现有通道或已存会话可用时直接恢复，
  /// 返回 false 表示登录已失效，需要重新填写凭据。
  Future<bool> reconnect(Machine m) async {
    if (m._linking) return true;
    if (m.phase == Phase.signIn || m.phase == Phase.disconnected || m.error?.code == 'pinChanged') {
      return false;
    }
    if (!m.canRefresh && !m._saved) return false;
    m._misses = 0;
    await _recover(m);
    return m.phase != Phase.signIn;
  }

  void setForeground(bool active) {
    if (_foreground == active || _disposed) return;
    _foreground = active;
    if (active) ++resumes;
    local?.setForeground(active);
    _startPoll();
    if (active) _hosts.toList().forEach(_wake);
    _changed();
  }

  void networkChanged() {
    local?.invalidateAddress();
    // 登录表单的草稿在认证成功前不在已保存的列表中，换网同样要撤销。
    for (final m in _opening.keys.toList()) {
      if (m.profile.plain && m._linking && !_hosts.contains(m)) {
        m.error = const DeckError('networkChanged');
        cancelAttempt(m);
      }
    }
    for (final m in _hosts.toList()) {
      if (m.profile.plain && (m._handle != null || m._linking)) {
        // 先撤销旧句柄，后台换网则等切回前台再探测。
        _drop(m, const DeckError('networkChanged'), recover: m._saved);
        if (_foreground && m.phase == Phase.offline) _wake(m);
      } else if (_foreground) {
        _wake(m);
      }
    }
  }

  Future<void> resumeSession(Machine m) async {
    if (m._linking || !m._saved || !_hosts.contains(m) || _disposed) return;
    if (m.phase == Phase.signIn && !_unread.contains(m)) return;
    try {
      await _connect(m, null);
    } on DeckError {
      // 状态已记在相应开服机上，不打断其他连接。
    }
  }

  Future<Json> _readLogin(Machine m) async {
    final p = m.profile;
    if (!p.ssh) {
      // FFI 调用分属不同的 isolate，先发出关闭操作不代表它已执行完毕。
      if (p.plain) await m._closing;
      return {'session': p.session};
    }
    await _writes;
    try {
      final raw = await vault.loadSecret(p.id);
      _unread.remove(m);
      if (raw == null) throw const DeckError('expired');
      final data = jsonDecode(raw) as Json;
      // 列表与机密分开写入。即使两次写入之间被系统结束，也不能把凭据发给另一台主机。
      if (data['authority'] != p.authority || data['pin'] != p.pin || data['keyAuth'] != p.keyAuth) {
        // 不在这里删除：可能是用户正在保存的新凭据。重新登录会覆盖它，断开和移除会删除它。
        throw const DeckError('expired');
      }
      return _sshLogin(p, data);
    } on DeckError {
      rethrow;
    } catch (_) {
      throw const DeckError('storage');
    }
  }

  Json _sshLogin(Profile p, Json data) {
    final field = p.keyAuth ? 'key' : 'password';
    final value = data[field] as String?;
    if (value == null || value.isEmpty) throw const DeckError('expired');
    return {
      field: value,
      if (p.keyAuth) 'passphrase': data['passphrase'] ?? '',
      if (data['localURL'] != null) 'localURL': data['localURL'],
    };
  }

  // 只在用户重新认证成功后写入。写入期间取消编辑时还原原记录。
  Future<void> _storeLogin(Profile p, Json credentials, Machine? replacing, bool Function() current) async {
    final data = jsonEncode({
      'authority': p.authority,
      'pin': p.pin,
      'keyAuth': p.keyAuth,
      ..._sshLogin(p, credentials),
    });
    var failed = false;
    await (_writes = _writes.then((_) async {
      if (!current()) return;
      try {
        final old = replacing?.profile.ssh == true && replacing!.profile.keep
            ? await vault.loadSecret(p.id)
            : null;
        if (!current()) return;
        await vault.saveSecret(p.id, data);
        if (!current()) {
          if (old == null) {
            await vault.deleteSecret(p.id);
          } else {
            await vault.saveSecret(p.id, old);
          }
        } else {
          _deleting.remove(p.id);
        }
      } catch (_) {
        storageFailed = failed = true;
        _changed();
      }
    }));
    if (failed) throw const DeckError('storage');
  }

  /// 连接并加入列表。返回记录和凭据是否都已写进存储，连接本身失败时抛出。
  Future<bool> connect(
    Machine m,
    Json credentials, {
    String? pin,
    Machine? replacing,
    bool waitForRefresh = true,
  }) => _connect(m, credentials, pin: pin, replacing: replacing, waitForRefresh: waitForRefresh);

  Future<bool> _connect(
    Machine m,
    Json? credentials, {
    String? pin,
    Machine? replacing,
    bool waitForRefresh = true,
  }) async {
    if (m._linking) throw const DeckError('busy');
    final p = m.profile;
    final wait = math.max(m.secondsToRetry, retryIn(p));
    if (wait > 0) throw DeckError('rateLimit', retryAfter: wait);
    if (_hosts.any((other) => other != m && other != replacing && other.profile.authority == p.authority)) {
      throw const DeckError('duplicate');
    }
    final attempt = ++m._generation;
    _opening[m] = attempt;
    final previous = m._handle;
    m._handle = null;
    m._refreshing = false;
    m.phase = Phase.connecting;
    m._listed = false;
    m.error = null;
    m.addresses = const Addresses();
    m._lastAddresses = null;
    _changed();
    if (previous != null) unawaited(_close(previous));
    bool current() =>
        !_disposed &&
        m._generation == attempt &&
        // 原记录在后台重试会改变自己的代次，只要它还在列表里，用户提交的连接就有效。
        (replacing == null || _hosts.contains(replacing));
    try {
      final login = credentials ?? await _readLogin(m);
      if (!current()) throw m.error ?? const DeckError('closed');
      final id = await bridge.call({'op': 'new'}) as int;
      if (!current()) {
        unawaited(_close(id));
        throw m.error ?? const DeckError('closed');
      }
      m._handle = id;
      final authorized = await _authenticate(id, p, pin ?? p.pin, login);
      if (!current()) throw m.error ?? const DeckError('closed');
      if (credentials != null && p.ssh && p.keep) {
        if (!_loaded) throw const DeckError('storage');
        await _storeLogin(authorized, credentials, replacing, current);
        if (!current()) throw m.error ?? const DeckError('closed');
      }
      m.profile = authorized;
    } catch (e) {
      if (_disposed || m._generation != attempt) throw m.error ?? const DeckError('closed');
      if (m._handle case final id?) unawaited(_close(id));
      m._handle = null;
      final error = e is DeckError ? e : const DeckError('failed');
      await _failedLogin(m, error, restoring: credentials == null);
      throw error;
    } finally {
      if (_opening[m] == attempt) _opening.remove(m);
    }
    // 认证已完成。记录写好以后再关闭表单，紧接着划掉应用也不会丢。
    // 列表另外加载，不占用可取消的连接按钮。
    final host = _activate(m, replacing);
    final version = host.generation;
    final stored = await persist();
    if (host.generation != version) return stored; // 写入期间被断开或移除
    final listing = refresh(host, forceAddresses: true);
    if (waitForRefresh) await listing;
    return stored;
  }

  Future<Profile> _authenticate(int id, Profile p, String pin, Json login) async {
    final result =
        await bridge.call({
              'op': 'open',
              'id': id,
              'connection': {
                ...login,
                'kind': p.mode.name,
                'address': p.address,
                'pin': pin,
                'keep': p.keep,
                if (p.plain) 'cleartext': true,
                if (p.ssh) ...{'port': p.port, 'user': p.user},
              },
            })
            as Json?;
    return p.authorized(pin, result?['session'] as String?);
  }

  Future<void> _failedLogin(Machine m, DeckError error, {required bool restoring}) async {
    m.error = error;
    // SSH 只有网络错误才退避重试，重复发送已经被拒绝的凭据可能导致来源 IP 被封禁。
    // 直连恢复时只有会话或指纹失效才需要登录。同一地址换了网络可能是别的设备，会话还有效。
    // 安全存储暂时读不出来时还没有连接过对方，凭据仍然有效。
    final lost =
        !restoring ||
        error.code != 'storage' &&
            (m.profile.ssh || const {'expired', 'pinChanged', 'badPassword'}.contains(error.code));
    m.phase = error.unsettled || !lost ? Phase.offline : Phase.signIn;
    if (error.retryAfter != null) _limit(m, error.retryAfter!);
    if (error.code == 'storage') {
      storageFailed = true;
      if (restoring) _unread.add(m);
    } else if (restoring && m.phase == Phase.signIn) {
      if (error.code == 'expired' && !m.profile.ssh) m.profile = m.profile.authorized(m.profile.pin, null);
      await persist();
    }
    _changed();
  }

  /// 换上新的连接，返回列表里的那台开服机。
  Machine _activate(Machine draft, Machine? replacing) {
    final m = replacing ?? draft;
    if (replacing != null) {
      // 保持原对象的身份，已打开的页面继续观察同一台开服机。
      final previous = m.profile;
      final old = _detach(m);
      if (old != null) unawaited(_retire(old, logout: !previous.ssh));
      m._handle = draft._handle;
      m.profile = draft.profile;
      if (previous.authority != m.profile.authority) m.servers = const [];
      if (previous.ssh && (!m.profile.ssh || !m.profile.keep || previous.id != m.profile.id)) {
        _deleting.add(previous.id);
      }
      draft._handle = null;
      draft.phase = Phase.disconnected;
    } else if (!_hosts.contains(m)) {
      _hosts.add(m);
    }
    _unread.remove(m);
    m.phase = Phase.ready;
    m.error = null;
    m.retryAt = null;
    m._settle();
    return m;
  }

  Future<void> _close(int id) async {
    try {
      await bridge.call({'id': id, 'op': 'close'});
    } catch (_) {
      // 句柄已在 UI 侧撤回，不能再次使用。
    }
  }

  Future<bool> _retire(int id, {required bool logout}) async {
    bool failed = false;
    if (logout) {
      try {
        await bridge.call({'id': id, 'op': 'logout'}).timeout(const Duration(seconds: 6));
      } on DeckError catch (e) {
        failed = e.code != 'expired';
      } catch (_) {
        failed = true;
      }
    }
    await _close(id);
    return !failed;
  }

  void cancelAttempt(Machine m) {
    if (!m._linking) return;
    final id = m._handle;
    ++m._generation;
    m.phase = Phase.disconnected;
    m._handle = null;
    if (id != null) unawaited(_close(id));
  }

  int? _detach(Machine m) {
    final id = m._handle;
    ++m._generation;
    m._handle = null;
    m._refreshing = false;
    m._listed = false;
    m._settle();
    m.addresses = const Addresses();
    m._lastAddresses = null;
    m.drafts.clear();
    m.pending.clear();
    return id;
  }

  void _drop(Machine m, DeckError error, {required bool recover}) {
    final id = _detach(m);
    m.phase = recover ? Phase.offline : Phase.signIn;
    m.error = error;
    if (id != null) m._closing = _close(id);
    _changed();
  }

  Future<void> disconnect(Machine m, {DeckError? error, bool forget = false}) async {
    if (error?.code == 'expired' && m.profile.ssh && m._saved && !forget) {
      // SSH 通道随网络断开，凭据仍可能有效。由轮询负责重试和退避。
      _drop(m, error!, recover: true);
      return;
    }
    final hadSession = m.profile.session != null;
    final id = _detach(m);
    if (error?.retryAfter case final seconds?) _limit(m, seconds);
    _unread.remove(m);
    m.phase = error == null ? Phase.disconnected : Phase.signIn;
    m.error = error;
    if (error == null || forget) _deleting.add(m.profile.id);
    if (error == null || forget || error.code == 'expired') {
      m.profile = m.profile.authorized(m.profile.pin, null);
    }
    if (forget) _hosts.remove(m);
    final saved = persist();
    final logoutFailed = id != null && !(await _retire(id, logout: !m.profile.ssh && error == null));
    final stored = await saved;
    if (error != null) return;
    // 先看本机：保存的登录状态没有清掉，下次打开仍可能自动登录。远端注销失败的说法以本机已经清除为前提。
    if (!stored) throw const DeckError('storage');
    if (logoutFailed || id == null && hadSession) throw const DeckError('logoutFailed');
  }

  bool _loginLost(Machine m, DeckError e) =>
      e.code == 'expired' ||
      e.code == 'pinChanged' ||
      m.profile.ssh &&
          const {
            'sshAuth',
            'badKey',
            'passphrase',
            'badPassword',
            'needURL',
            'noForward',
            'rateLimit',
          }.contains(e.code);

  Future<dynamic> _call(Machine m, String op, {String? name, String? value, int? readTicket}) async {
    final id = m._handle;
    if (id == null || !_foreground || _disposed) throw const DeckError('closed');
    final version = m._generation;
    bool stale() =>
        _disposed || m._generation != version || readTicket != null && readTicket != m._readTicket;
    try {
      final data = await bridge.call({'id': id, 'op': op, 'server': ?name, 'value': ?value});
      if (stale()) throw const DeckError('closed');
      return data;
    } on DeckError catch (e) {
      if (stale()) throw const DeckError('closed');
      if (_loginLost(m, e)) {
        await disconnect(m, error: e);
      } else if (op == 'instances') {
        m.phase = Phase.offline;
        m.error = e;
        m.addresses = const Addresses();
        m._lastAddresses = null;
        _changed();
      }
      rethrow;
    }
  }

  Future<void> refresh(Machine m, {bool forceAddresses = false}) {
    if (m.local) return local?.refresh() ?? Future.value();
    if (!m.canRefresh || m._refreshing && !forceAddresses || !_foreground || _disposed) return Future.value();
    return m._latest = _refresh(m, forceAddresses);
  }

  /// 操作结果不明时取一次最新状态。期间换网或手动刷新会让较早的请求作废，要等到最后一次结束。
  Future<void> _verify(Machine m) async {
    var seen = refresh(m, forceAddresses: true);
    await seen;
    // 每次请求都有时限。再限定次数，持续有新请求时提交锁也能解除。
    for (var i = 0; i < 3 && !identical(seen, m._latest); i++) {
      seen = m._latest;
      await seen;
    }
  }

  Future<void> _refresh(Machine m, bool forceAddresses) async {
    final version = m._generation;
    // 启停成功后的刷新必须新发。旧轮询的成功和错误均不能覆盖这次读取。
    final ticket = ++m._readTicket;
    bool current() => m._generation == version && ticket == m._readTicket && !_disposed;
    m._refreshing = true;
    try {
      final raw = await _call(m, 'instances', readTicket: ticket);
      if (raw != null && raw is! List) throw const FormatException();
      final fresh = listOf<Json>(raw).map(Game.fromJson);
      if (!current() || !_foreground) return;
      // 创建时间相同时后端次序可能变化。保留已显示的卡片位置，避免轮询把另一台移到手指下面。
      final remaining = {for (final game in fresh) game.name: game};
      final games = [for (final old in m.servers) ?remaining.remove(old.name), ...remaining.values];
      m.servers = games;
      m._listed = true;
      m._settle();
      m.phase = Phase.ready;
      m.error = null;
      _changed();
      if (games.any((g) => g.running) &&
          (forceAddresses ||
              m._lastAddresses == null ||
              DateTime.now().difference(m._lastAddresses!).inSeconds >= 12)) {
        // 可选的联机信息不可用时不阻塞启停和控制台。
        try {
          final data = await bridge.call({'op': 'addresses', 'id': m._handle}) as Json;
          if (!current() || !m._linked) return;
          m.addresses = Addresses.fromJson(data);
          m._lastAddresses = DateTime.now();
        } on DeckError catch (e) {
          if (!current()) return;
          m.addresses = const Addresses();
          if (_loginLost(m, e)) await disconnect(m, error: e);
        }
      }
    } catch (e) {
      if (current() && e is! DeckError) {
        m.phase = Phase.offline;
        m.error = const DeckError('notMineDeck');
      }
    } finally {
      if (current()) {
        m._refreshing = false;
        _changed();
      }
    }
  }

  Future<Players> players(Machine m, String name) async =>
      m.local ? local!.players() : Players(await _read(m, 'players', name) as Json);
  Future<List<Backup>> backups(Machine m, String name) async =>
      listOf<Json>(await _read(m, 'backups', name)).map(Backup.new).toList();

  /// 是否断开只由服务器列表判断。单独一项查询连不上时，马上核对一次。
  Future<dynamic> _read(Machine m, String op, String name) async {
    try {
      return await _call(m, op, name: name);
    } on DeckError catch (e) {
      if (e.code == 'unreachable') unawaited(refresh(m, forceAddresses: true));
      rethrow;
    }
  }

  Future<void> perform(Machine m, String server, String action, {String? value}) async {
    final version = m._generation;
    if (!m.ready || m.game(server) == null) throw const DeckError('closed');
    if (m.pending.containsKey(server)) throw const DeckError('busy');
    m.pending[server] = action;
    _changed();
    try {
      if (m.local) {
        await local!.perform(action, value: value);
        return;
      }
      await _call(m, action, name: server, value: value);
      if (['start', 'stop', 'restart'].contains(action)) {
        await refresh(m, forceAddresses: true);
      }
    } on DeckError catch (e) {
      // 操作可能已经执行。取到最新状态之前不解除提交锁，以免重复提交。
      if (e.unsettled && !m.local) await _verify(m);
      rethrow;
    } finally {
      if (m._generation == version) m.pending.remove(server);
      if (action == 'backup' || action == 'whitelist') m.changes[server] = (m.changes[server] ?? 0) + 1;
      _changed();
    }
  }

  Stream<List<String>> console(Machine m, String server) {
    if (m.local) return local!.console();
    final id = m._handle;
    final version = m._generation;
    bool cancelled = false;
    int? stream;
    late final StreamController<List<String>> lines;
    bool active() => !cancelled && !_disposed && m._generation == version && _foreground && m.ready;
    Future<void> stop() async {
      cancelled = true;
      final sub = stream;
      stream = null;
      if (sub != null) {
        try {
          await bridge.call({'op': 'unwatch', 'id': id, 'stream': sub});
        } catch (_) {}
      }
    }

    Future<void> read() async {
      try {
        stream = await _call(m, 'watch', name: server) as int;
        while (active()) {
          final data = await bridge.call({'op': 'read', 'id': id, 'stream': stream});
          if (!active()) break;
          final batch = listOf<String>(data);
          if (batch.isNotEmpty) lines.add(batch);
          await Future<void>.delayed(const Duration(milliseconds: 100));
        }
      } catch (e) {
        if (active()) {
          lines.addError(e);
          if (e is DeckError && _loginLost(m, e)) await disconnect(m, error: e);
        }
      } finally {
        await stop();
        await lines.close();
      }
    }

    lines = StreamController(onListen: read, onCancel: stop);
    return lines.stream;
  }

  @override
  void dispose() {
    _disposed = true;
    local?.removeListener(_syncLocal);
    local?.dispose();
    _poll?.cancel();
    for (final wait in _cooldowns.values) {
      wait.timer.cancel();
    }
    for (final m in _opening.keys.toList()) {
      cancelAttempt(m);
    }
    for (final m in _hosts) {
      final id = m._handle;
      if (id != null) unawaited(_close(id));
    }
    super.dispose();
  }
}
