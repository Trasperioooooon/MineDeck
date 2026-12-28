import 'package:flutter/widgets.dart';

import '../fleet.dart';

/// 打开「添加开服机」弹层。
Future<void> addHost(BuildContext context) async {}

/// 用户点「重新连接」：现有通道或已保存的登录可用时直接恢复，否则进入重新登录。
Future<void> reconnect(BuildContext context, Machine m) async {}

/// 打开「编辑连接」。
Future<void> editHost(BuildContext context, Machine m) async {}

/// 三种添加方式的列表，添加弹层和首次使用的页面共用。
class Ways extends StatelessWidget {
  const Ways({super.key});
  @override
  Widget build(BuildContext context) => const SizedBox.shrink();
}
