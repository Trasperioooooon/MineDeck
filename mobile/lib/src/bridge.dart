import 'dart:convert';
import 'dart:ffi';
import 'dart:isolate';

import 'package:ffi/ffi.dart';

typedef Json = Map<String, dynamic>;

/// UI 只使用有限的操作名。会话、SSH 和流均由 Go 层的连接句柄持有。
abstract interface class Bridge {
  Future<dynamic> call(Json request);
}

class DeckError implements Exception {
  const DeckError(this.code, {this.detail, this.fingerprint, this.retryAfter});
  final String code;
  final String? detail;
  final String? fingerprint;
  final int? retryAfter;

  /// 请求已经发出但没有等到答复，操作可能已经执行。
  bool get unsettled => code == 'timeout' || code == 'unreachable';

  @override
  String toString() => 'DeckError($code)';
}

const _asset = 'package:minedeck_mobile/src/bridge.dart';

@Native<Pointer<Utf8> Function(Pointer<Utf8>)>(assetId: _asset, symbol: 'MineDeckCall')
external Pointer<Utf8> _call(Pointer<Utf8> input);

@Native<Void Function(Pointer<Utf8>)>(assetId: _asset, symbol: 'MineDeckFree')
external void _free(Pointer<Utf8> result);

class NativeBridge implements Bridge {
  const NativeBridge();

  @override
  Future<dynamic> call(Json request) async {
    // 连续等候事件或远端保存存档时，UI isolate 仍可接收取消操作。
    final reply = await Isolate.run(() => _invoke(request));
    if (reply['ok'] != true) {
      throw DeckError(
        reply['code'] as String? ?? 'failed',
        detail: reply['detail'] as String?,
        fingerprint: reply['fingerprint'] as String?,
        retryAfter: reply['retryAfter'] as int?,
      );
    }
    return reply['data'];
  }
}

Json _invoke(Json request) {
  final raw = jsonEncode(request).toNativeUtf8();
  try {
    final result = _call(raw);
    try {
      return jsonDecode(result.toDartString()) as Json;
    } finally {
      _free(result);
    }
  } finally {
    raw.cast<Uint8>().asTypedList(raw.length).fillRange(0, raw.length, 0);
    malloc.free(raw);
  }
}
