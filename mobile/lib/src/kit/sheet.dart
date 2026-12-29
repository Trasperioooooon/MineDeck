import 'package:flutter/material.dart' show showModalBottomSheet;
import 'package:flutter/widgets.dart';

import 'controls.dart';
import 'skin.dart';

/// 底部弹层。选择和确认都用它，可以下拉或点外面关闭，键盘弹出时跟着抬起。
Future<T?> showSheet<T>(BuildContext context, WidgetBuilder builder) {
  final s = context.skin;
  return showModalBottomSheet<T>(
    context: context,
    isScrollControlled: true,
    useRootNavigator: true,
    backgroundColor: s.overlay,
    barrierColor: s.veil,
    elevation: 0,
    clipBehavior: Clip.antiAlias,
    shape: RoundedSuperellipseBorder(
      borderRadius: BorderRadius.vertical(top: Corner.radius(Corner.sheet).topLeft),
    ),
    constraints: BoxConstraints(maxWidth: 640, maxHeight: MediaQuery.sizeOf(context).height * .88),
    sheetAnimationStyle: context.still ? AnimationStyle.noAnimation : null,
    builder: (sheet) => SkinScope(
      skin: s,
      child: DefaultTextStyle(
        style: face(Scale.body, color: s.text),
        child: Padding(
          padding: EdgeInsets.only(bottom: MediaQuery.viewInsetsOf(sheet).bottom),
          child: SafeArea(
            top: false,
            minimum: const EdgeInsets.only(bottom: 14),
            child: Column(
              mainAxisSize: MainAxisSize.min,
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: [
                SizedBox(
                  height: 26,
                  child: Center(
                    child: Container(
                      width: 38,
                      height: 4,
                      decoration: ShapeDecoration(color: s.borderStrong, shape: const StadiumBorder()),
                    ),
                  ),
                ),
                Flexible(
                  child: SingleChildScrollView(
                    padding: const EdgeInsets.fromLTRB(gutter, 0, gutter, 4),
                    child: Builder(builder: builder),
                  ),
                ),
              ],
            ),
          ),
        ),
      ),
    ),
  );
}

/// 弹层的标准内容：标题、正文、一组上下排列的键。
class SheetBody extends StatelessWidget {
  const SheetBody({super.key, this.title, this.children = const [], this.keys = const []});
  final String? title;
  final List<Widget> children, keys;

  @override
  Widget build(BuildContext context) {
    final s = context.skin;
    return Column(
      mainAxisSize: MainAxisSize.min,
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        if (title != null)
          Padding(
            padding: const EdgeInsets.fromLTRB(6, 4, 6, 0),
            child: Semantics(
              header: true,
              child: Text(
                title!,
                style: face(Scale.title, color: s.text, weight: bold, height: 1.3),
              ),
            ),
          ),
        ...children,
        if (keys.isNotEmpty) const SizedBox(height: 20),
        for (final (i, key) in keys.indexed) ...[if (i > 0) const SizedBox(height: 8), key],
      ],
    );
  }
}

/// 弹层里的说明文字。
class SheetText extends StatelessWidget {
  const SheetText(this.text, {super.key, this.muted = false});
  final String text;
  final bool muted;
  @override
  Widget build(BuildContext context) => Padding(
    padding: const EdgeInsets.fromLTRB(6, 12, 6, 0),
    child: Text(
      text,
      style: face(muted ? Scale.sub : Scale.body, color: muted ? context.skin.muted : context.skin.text),
    ),
  );
}

/// 关闭弹层的次要键。
class SheetDismiss extends StatelessWidget {
  const SheetDismiss(this.text, {super.key, this.big = false});
  final String text;
  final bool big;
  @override
  Widget build(BuildContext context) =>
      Pill(text, big: big, tone: big ? Tone.plain : Tone.text, onTap: () => Navigator.pop(context));
}
