import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:minedeck_mobile/l10n/words.dart';
import 'package:minedeck_mobile/src/app.dart';
import 'package:minedeck_mobile/src/fleet.dart';
import 'package:minedeck_mobile/src/kit/controls.dart';

/// 打开整个应用。默认是 390 × 844 的手机。
Future<void> show(WidgetTester tester, Fleet fleet, {Size size = const Size(390, 844)}) async {
  tester.view.devicePixelRatio = 1;
  tester.view.physicalSize = size;
  addTearDown(tester.view.reset);
  await tester.pumpWidget(MineDeckApp(fleet: fleet, observeNetwork: false));
  await tester.pumpAndSettle();
}

/// 卸下应用，等在途的计时器结束。
Future<void> finish(WidgetTester tester) async {
  await tester.pumpWidget(const SizedBox.shrink());
  await tester.pump(const Duration(seconds: 2));
}

extension Hands on WidgetTester {
  /// 点一段文字。同样的字出现多处时，[last] 取最上层的那一个。
  Future<void> tapText(String text, {bool last = false}) async {
    final all = find.text(text);
    if (all.evaluate().isEmpty) {
      await scrollUntilVisible(all, 160, scrollable: find.byType(Scrollable).last, maxScrolls: 14);
    }
    final target = last ? all.last : all.first;
    // 居中，避开盖在上面的顶栏和底部操作区。
    await Scrollable.ensureVisible(element(target), alignment: .5);
    await pumpAndSettle();
    await tap(target);
    await pumpAndSettle();
  }

  /// 点只有图标的键，按读屏名称找。
  Future<void> tapKey(String label, {bool last = false}) async {
    final all = find.byWidgetPredicate((w) => w is IconKey && w.label == label);
    await tap(last ? all.last : all.first);
    await pumpAndSettle();
  }

  /// 点开关一类没有文字的控件，先滚到看得见的位置。
  Future<void> tapOn(Finder finder) async {
    if (finder.evaluate().isEmpty) {
      await scrollUntilVisible(finder, 160, scrollable: find.byType(Scrollable).last, maxScrolls: 14);
    }
    await Scrollable.ensureVisible(element(finder), alignment: .5);
    await pumpAndSettle();
    await tap(finder);
    await pumpAndSettle();
  }

  /// 系统返回手势。
  Future<void> back() async {
    await binding.handlePopRoute();
    await pumpAndSettle();
  }

  Words get words => Words.of(element(find.byType(Navigator).first));
}
