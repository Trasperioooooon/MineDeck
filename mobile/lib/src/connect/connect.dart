import 'dart:convert';
import 'dart:math' as math;

import 'package:flutter/services.dart';
import 'package:flutter/widgets.dart';
import 'package:mobile_scanner/mobile_scanner.dart';

import '../bridge.dart';
import '../fleet.dart';
import '../kit/controls.dart';
import '../kit/ico.dart';
import '../kit/routes.dart';
import '../kit/screen.dart';
import '../kit/sheet.dart';
import '../kit/skin.dart';
import '../kit/surfaces.dart';
import '../models.dart';
import '../parts.dart';
import '../screens/local.dart';

part 'address.dart';
part 'auth.dart';
part 'scan.dart';
part 'ssh.dart';
part 'verify.dart';
part 'ways.dart';

bool _current(BuildContext context) => context.mounted && ModalRoute.of(context)?.isCurrent == true;

Future<void> _push(BuildContext context, Widget page) async {
  if (!_current(context)) return;
  FocusScope.of(context).unfocus();
  await Navigator.of(context).push(SlideRoute<void>((_) => page));
}

/// 打开「添加开服机」弹层。
Future<void> addHost(BuildContext context) async {
  final way = await showSheet<_Way>(
    context,
    (sheet) => SheetBody(title: sheet.w.hostAdd, children: const [Ways._sheet()]),
  );
  if (way != null && context.mounted) await way.open(context);
}

/// 用户点「重新连接」：现有通道或已保存的登录可用时直接恢复，否则进入重新登录。
Future<void> reconnect(BuildContext context, Machine m) async {
  final from = ModalRoute.of(context);
  if (await context.fleet.reconnect(m) || !context.mounted || !_current(context)) return;
  final profile = m.profile;
  final error = m.error;
  var pin = profile.pin;
  if (error?.code == 'pinChanged') {
    final next = error?.fingerprint;
    if (next == null || next.isEmpty) return showIssue(context, const DeckError('pinChanged'));
    if (!await _verify(context, next, previous: pin)) return;
    pin = next;
  }
  if (!context.mounted || !identical(m.profile, profile) || !context.fleet.hosts.contains(m)) return;
  await _push(context, _Auth(profile.authorized(pin, null), existing: m, from: from));
}

/// 打开「编辑连接」。
Future<void> editHost(BuildContext context, Machine m) =>
    _push(context, _Address(m.profile.mode, existing: m));
