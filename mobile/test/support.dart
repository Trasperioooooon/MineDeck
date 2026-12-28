import 'dart:async';
import 'dart:convert';

import 'package:minedeck_mobile/src/bridge.dart';
import 'package:minedeck_mobile/src/fleet.dart';

class MemoryVault implements Vault {
  MemoryVault({String language = 'zh', String theme = 'light', bool large = false, bool hosts = false}) {
    value = jsonEncode({
      'hosts': [
        if (hosts) ...[
          {
            'id': 'home',
            'kind': 'https',
            'name': '家里的电脑',
            'address': 'https://lan.example',
            'pin': 'a',
            'session': 'test-a',
          },
          {
            'id': 'cloud',
            'kind': 'https',
            'name': '云服务器',
            'address': 'https://cloud.example',
            'pin': 'b',
            'session': 'test-b',
          },
        ],
      ],
      'theme': theme,
      'language': language,
      'large': large,
    });
  }
  String? value;
  bool locked = false;
  bool secretsLocked = false;
  bool failSecretWrite = false;
  Completer<void>? writingSecret, writing;
  final secrets = <String, String>{};
  int secretReads = 0, secretWrites = 0;
  @override
  Future<String?> loadSecret(String id) async {
    if (locked || secretsLocked) throw StateError('unavailable');
    secretReads++;
    return secrets[id];
  }

  @override
  Future<void> saveSecret(String id, String value) async {
    if (locked || secretsLocked || failSecretWrite) throw StateError('unavailable');
    secretWrites++;
    if (writingSecret case final pending?) await pending.future;
    secrets[id] = value;
  }

  @override
  Future<void> deleteSecret(String id) async {
    if (locked || secretsLocked) throw StateError('unavailable');
    secrets.remove(id);
  }

  @override
  Future<String?> load() async {
    if (locked) throw StateError('unavailable');
    return value;
  }

  @override
  Future<void> save(String next) async {
    if (locked) throw StateError('unavailable');
    if (writing case final pending?) await pending.future;
    value = next;
  }
}

Json gameRow(String name, {String status = 'running', String core = 'vanilla'}) => {
  'name': name,
  'status': status,
  'core': core,
  'mc': '1.21.11',
  'onlineCount': 3,
  'maxPlayers': 12,
  'xmxMb': 4096,
  'uptimeSec': 8168,
  'connectPort': 25565,
  'lastStartedAt': '2026-12-28T07:25:00', // 不带时区，在哪里跑显示都一样
};

class FixtureBridge implements Bridge {
  int issued = 0, streams = 0;
  final List<Json> calls = [];
  final records = <int, List<Json>>{};
  final waits = <int, Completer<List<String>>>{};
  final commands = <String>[];
  final names = ['Spruce_7', 'Mica_2', 'StoneCat'];
  final backups = <Json>[];
  final allow = ['SnowSeed'];
  bool askForPin = false;
  DeckError? openError;
  String? fingerprint;
  String? failure;
  final failures = <String, String>{}; // 只让指定的操作失败
  Completer<dynamic>? hold;
  String? heldOp;
  List<String> lines = ['Done (5.641s)!', 'Saved the game', 'Saved the game'];

  @override
  Future<dynamic> call(Json request) async {
    calls.add(request);
    final op = request['op'];
    if (op == 'new') return ++issued;
    final id = request['id'] as int;
    if (heldOp == op && hold != null) return hold!.future;
    if (op == 'unwatch' || op == 'close') {
      final sub = waits.remove(request['stream']);
      if (sub != null && !sub.isCompleted) sub.complete([]);
      return null;
    }
    if (failures[op] case final code?) throw DeckError(code);
    if (failure != null) throw DeckError(failure!);
    switch (op) {
      case 'open':
        final c = request['connection'] as Json;
        if (openError case final issue?) throw issue;
        if (askForPin && c['pin'] == '') {
          throw DeckError(
            c['kind'] == 'ssh' ? 'trustHost' : 'trustCert',
            fingerprint: fingerprint ?? 'sample',
          );
        }
        records[id] = id == 1
            ? [gameRow('松林生存服'), gameRow('红石试验场', status: 'stopped', core: 'fabric')]
            : [gameRow('云上群岛', core: 'paper')];
        return {'session': 'fixture-$id'};
      case 'instances':
        return records[id];
      case 'addresses':
        return {'publicHost': 'play.example', 'lanIps': null, 'tunnels': <String, dynamic>{}};
      case 'watch':
        return ++streams;
      case 'read':
        final sub = request['stream'] as int;
        if (waits[sub] != null) return waits[sub]!.future;
        waits[sub] = Completer();
        return lines;
      case 'stop':
      case 'start':
      case 'restart':
        records[id]!.firstWhere((g) => g['name'] == request['server'])['status'] = op == 'stop'
            ? 'stopped'
            : 'running';
        return null;
      case 'command':
        commands.add(request['value']);
        return null;
      case 'players':
        return {
          'online': names,
          'whitelist': allow.map((n) => <String, dynamic>{'name': n}).toList(),
          'whitelistOn': true,
        };
      case 'whitelist':
        allow.add(request['value']);
        return null;
      case 'backups':
        return backups;
      case 'backup':
        backups.add({'file': 'world.zip', 'time': '09:41', 'sizeMb': 1.2});
        return null;
      case 'logout':
        return null;
      default:
        throw StateError('unexpected operation $op');
    }
  }
}
