import 'dart:async';

import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:minedeck_mobile/src/bridge.dart';

const hostChannel = MethodChannel('cn.minedeck.mobile/host');
final sampleAddress = '${[10, 0, 2, 15].join('.')}:25565';

/// 代替安卓原生层的本机服务器。
class PhoneFixture {
  final state = <String, dynamic>{
    'available': true,
    'phase': 'new',
    'wifi': true,
    'vivo': true,
    'heap': 2,
    'version': '1.21.11',
    'agreed': false,
    'name': '本机服务器',
    'revision': 0,
    'run': 0,
    'lines': <String>[],
    'capacity': 4,
  };
  final calls = <MethodCall>[];
  Completer<void>? packWait, startWait;
  Completer<Json>? readWait;
  String outcome = 'ok';
  String launch = 'running'; // 点「启动」之后停在哪一步

  void running() => state.addAll({
    'agreed': true,
    'phase': 'running',
    'world': true,
    'address': sampleAddress,
    'online': 1,
    'run': 1,
    'revision': 2,
    'lines': ['line', 'line'],
  });

  Future<Object?> handle(MethodCall call) async {
    if (call.method == 'status') {
      if (readWait case final pending?) {
        readWait = null;
        return pending.future;
      }
      return {...state};
    }
    if (call.method == 'players') {
      return {
        'online': ['Mica'],
        'whitelist': [
          {'name': 'StoneCat'},
        ],
        'whitelistOn': false,
      };
    }
    calls.add(call); // 只记会改变状态的操作
    final args = call.arguments as Map?;
    switch (call.method) {
      case 'start':
        await startWait?.future;
        if (launch == 'refused') {
          // 协议已经记下，前台服务没有起来
          state.addAll({'agreed': true, 'phase': 'error', 'error': 'service'});
          throw PlatformException(code: 'service');
        }
        if (launch == 'running') {
          running();
        } else {
          state.addAll({'agreed': true, 'phase': launch, 'run': 1});
        }
        state['heap'] = args!['heap'];
        state['name'] = args['name'] ?? state['name'];
      case 'confirmed':
        state['confirmed'] = args!['value'];
      case 'memory':
        state['heap'] = args!['heap'];
      case 'pack':
        // 与原生层一致：要求停服的导出，遇到服务器已经自己异常停了就拒绝。
        if (args!['stop'] == true && state['phase'] == 'error') {
          throw PlatformException(code: state['error']);
        }
        state['exportStep'] = 'packing';
        await packWait?.future;
        state.addAll({'phase': 'stopped', 'address': '', 'exportStep': '', 'packed': true});
        if (outcome == 'saveFailed') {
          state.addAll({'exportError': 'save', 'packed': false});
          throw PlatformException(code: 'save');
        }
      case 'save':
        if (outcome == 'cancel') {
          state['exportError'] = 'cancelled';
          return false;
        }
        if (outcome == 'writeFailed') {
          state['exportError'] = 'destination';
          throw PlatformException(code: 'destination');
        }
        state.addAll({'packed': false, 'exportError': '', 'lastExport': 'world.zip', 'lastSize': 1536});
        return true;
      case 'command':
        return true;
      case 'stop':
        state.addAll({'phase': 'stopped', 'online': 0, 'address': ''});
    }
    return null;
  }
}

/// 每个用例换一台新的，返回后可以改 [PhoneFixture.state]。
PhoneFixture plugPhone() {
  final phone = PhoneFixture();
  final messenger = TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger;
  messenger.setMockMethodCallHandler(hostChannel, phone.handle);
  addTearDown(() => messenger.setMockMethodCallHandler(hostChannel, null));
  return phone;
}
