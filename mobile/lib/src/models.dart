import 'dart:convert';
import 'dart:io';
import 'dart:math';

import 'bridge.dart';

enum Access { lan, https, ssh }

enum Phase { disconnected, connecting, ready, offline, signIn }

List<T> listOf<T>(dynamic input) =>
    input is List ? input.whereType<T>().toList(growable: false) : const <Never>[];

int number(dynamic value) => value is num && value.isFinite ? value.toInt() : 0;

String newId() {
  final random = Random.secure();
  return base64Url.encode(List.generate(18, (_) => random.nextInt(256)));
}

bool privateIp(String host) {
  final ip = InternetAddress.tryParse(host);
  if (ip == null) return false;
  final bytes = ip.rawAddress;
  if (ip.type == InternetAddressType.IPv6) return bytes.first & 254 == 252;
  return bytes[0] == 10 ||
      bytes[0] == 172 && bytes[1] >= 16 && bytes[1] <= 31 ||
      bytes[0] == 192 && bytes[1] == 168;
}

bool validHost(String host) =>
    !host.contains('%') &&
    (InternetAddress.tryParse(host) != null ||
        host.length <= 253 &&
            host
                .split('.')
                .every((part) => RegExp(r'^[A-Za-z0-9](?:[A-Za-z0-9-]{0,61}[A-Za-z0-9])?$').hasMatch(part)));

/// 二维码只提供管理源。拒绝带密码、令牌、路径或片段的内容，不交给外部浏览器。
String parseAddress(Access mode, String raw, {bool scanned = false}) {
  var value = raw.trim();
  const bad = DeckError('badAddress');
  if (value.isEmpty || value.length > 512 || RegExp(r'[\s\\@%?#]').hasMatch(value)) {
    throw bad;
  }
  if (mode == Access.ssh) {
    if (value.startsWith('[') && value.endsWith(']')) {
      value = value.substring(1, value.length - 1);
    }
    if (!validHost(value)) throw bad;
    return value.toLowerCase();
  }

  final bare = !value.contains('://');
  if (bare) {
    if (scanned) throw bad;
    if (InternetAddress.tryParse(value)?.type == InternetAddressType.IPv6) value = '[$value]';
    value = '${mode == Access.lan ? "http" : "https"}://$value';
  }
  if (!RegExp(r'^https?://[^/]+/?$', caseSensitive: false).hasMatch(value) ||
      value.endsWith(':') ||
      value.endsWith(':/')) {
    throw bad;
  }
  final uri = Uri.tryParse(value);
  if (uri == null || !validHost(uri.host) || uri.port < 1 || uri.port > 65535) throw bad;
  if (uri.scheme == 'http' && (mode != Access.lan || !privateIp(uri.host))) {
    throw const DeckError('insecure');
  }
  if (mode == Access.lan && scanned && !privateIp(uri.host)) throw bad;
  final explicitPort = RegExp(r':\d+/?$').hasMatch(value);
  return bare && mode == Access.lan && !explicitPort ? uri.replace(port: 27333).origin : uri.origin;
}

class Profile {
  const Profile({
    required this.id,
    required this.name,
    required this.mode,
    required this.address,
    this.port = 22,
    this.user = '',
    this.keyAuth = false,
    this.pin = '',
    this.session,
    bool? keep,
  }) : keep = keep ?? mode != Access.ssh;
  final String id, name, address, user, pin;
  final int port;
  final Access mode;
  final bool keyAuth, keep;
  final String? session;
  bool get plain => address.startsWith('http://');
  bool get ssh => mode == Access.ssh;
  String get authority => ssh ? '$user@$address:$port' : address;
  String get host => ssh ? address : Uri.parse(address).host;

  // SSH 机密单独保存在安全存储，列表里只有直连的会话。
  Profile authorized(String fingerprint, String? savedSession) => Profile(
    id: id,
    name: name,
    mode: mode,
    address: address,
    user: user,
    port: port,
    keyAuth: keyAuth,
    pin: fingerprint,
    keep: keep,
    session: keep && !ssh ? savedSession : null,
  );

  Json toJson() => {
    'id': id,
    'name': name,
    'kind': mode.name,
    'address': address,
    'pin': pin,
    'keep': keep,
    if (ssh) ...{'port': port, 'user': user, 'keyAuth': keyAuth},
    if (keep && !ssh && session != null) 'session': session,
  };

  factory Profile.fromJson(Json data) {
    final mode = Access.values.byName(data['kind']);
    final address = parseAddress(mode, data['address']);
    final pin = data['pin'] as String? ?? '';
    final keep = data['keep'] as bool? ?? mode != Access.ssh;
    // 旧记录只有 HTTPS 允许保存会话。明文恢复必须有明确的保存选择。
    final restore =
        keep &&
        mode != Access.ssh &&
        (address.startsWith('https://') ? pin.isNotEmpty : data['keep'] == true && pin.isEmpty);
    return Profile(
      id: data['id'],
      name: data['name'],
      mode: mode,
      address: address,
      user: data['user'] ?? '',
      port: data['port'] ?? 22,
      keyAuth: data['keyAuth'] == true,
      pin: pin,
      keep: keep,
      session: restore ? data['session'] : null,
    );
  }
}

class Game {
  const Game({
    required this.name,
    required this.core,
    required this.mc,
    required this.status,
    this.online = 0,
    this.capacity = 0,
    this.uptime = 0,
    this.memory = 0,
    this.port = 0,
    this.lastStart = '',
    this.error = '',
  });
  final String name, core, mc, status, lastStart, error;
  final int online, capacity, uptime, memory, port;
  bool get running => status == 'running';
  bool get stopped => status == 'stopped';
  String get time =>
      '${uptime ~/ 3600}:${(uptime ~/ 60 % 60).toString().padLeft(2, "0")}:${(uptime % 60).toString().padLeft(2, "0")}';
  String get memoryLabel => memory <= 0
      ? '—'
      : memory % 1024 == 0
      ? '${memory ~/ 1024} GB'
      : '$memory MB';
  String get playerLabel => capacity > 0 ? '$online / $capacity' : '$online';
  String get coreLabel => switch (core) {
    'neoforge' => 'NeoForge',
    '' => 'Minecraft',
    _ => core[0].toUpperCase() + core.substring(1),
  };
  factory Game.fromJson(Json data) => Game(
    name: data['name'],
    core: (data['core'] as String? ?? '').toLowerCase(),
    mc: data['mc'] ?? '',
    status: data['status'] ?? 'unknown',
    online: number(data['onlineCount']),
    capacity: number(data['maxPlayers']),
    uptime: number(data['uptimeSec']),
    memory: number(data['xmxMb']),
    port: number(data['connectPort'] ?? data['port']),
    lastStart: data['lastStartedAt'] ?? '',
    error: data['lastStartError'] ?? '',
  );
}

class JoinAddress {
  const JoinAddress(this.value, {this.lan = false, this.tunnel = false});
  final String value;
  final bool lan, tunnel;
}

class Addresses {
  const Addresses({this.publicHost = '', this.tunnels = const {}, this.lanIps = const []});
  final String publicHost;
  final Json tunnels;
  final List<String> lanIps;

  factory Addresses.fromJson(Json m) => Addresses(
    publicHost: m['publicHost'] ?? '',
    tunnels: m['tunnels'] ?? {},
    lanIps: listOf<String>(m['lanIps']),
  );

  /// 分享内容只从游戏端口、已连接的游戏隧道或显式配置的游戏主机生成。
  /// 不能把云端管理域名、SSH 端口或反向代理地址猜成玩家地址。
  JoinAddress? forGame(Profile p, Game game) {
    if (!game.running) return null;
    final tunnel = tunnels[game.name];
    if (tunnel is String && tunnel.isNotEmpty) {
      final parsed = Uri.tryParse('tcp://$tunnel');
      if (parsed != null &&
          parsed.userInfo.isEmpty &&
          !parsed.hasQuery &&
          !parsed.hasFragment &&
          parsed.path.isEmpty &&
          validHost(parsed.host) &&
          parsed.hasPort &&
          parsed.port > 0 &&
          parsed.port <= 65535 &&
          !RegExp(r'[\s\\%@/?#]').hasMatch(tunnel)) {
        return JoinAddress(tunnel, tunnel: true);
      }
    }
    if (game.port <= 0 || game.port > 65535) return null;
    final lan = p.mode == Access.lan;
    var host = lan ? (privateIp(p.host) ? p.host : lanIps.where(privateIp).firstOrNull ?? '') : publicHost;
    if (host.startsWith('[') && host.endsWith(']')) host = host.substring(1, host.length - 1);
    if (!validHost(host) || host == 'localhost' || InternetAddress.tryParse(host)?.isLoopback == true) {
      return null;
    }
    if (!lan && privateIp(host)) return null;
    final name = host.contains(':') ? '[$host]' : host;
    return JoinAddress('$name:${game.port}', lan: lan);
  }
}

class Players {
  Players(Json data)
    : online = listOf<String>(data['online']),
      whitelist = listOf<Json>(data['whitelist']).map((e) => e['name'] as String).toList(),
      enabled = data['whitelistOn'] as bool?;
  final List<String> online, whitelist;
  final bool? enabled;
}

class Backup {
  Backup(Json data)
    : file = data['file'],
      label = data['label'] ?? '',
      time = data['time'] ?? '',
      size = (data['sizeMb'] as num?)?.toDouble() ?? 0;
  final String file, label, time;
  final double size;

  String get sizeLabel {
    if (size <= 0) return '0 B';
    if (size < 1 / 1024) return '${(size * 1024 * 1024).round()} B';
    if (size < 1) return '${(size * 1024).toStringAsFixed(1)} KB';
    if (size >= 1024) return '${(size / 1024).toStringAsFixed(1)} GB';
    return '${size.toStringAsFixed(1)} MB';
  }
}
