import 'dart:ui' as ui;
import 'package:flutter/cupertino.dart';
import 'fleet.dart';

class DeckScope extends InheritedNotifier<Fleet> {
  const DeckScope({super.key, required Fleet fleet, required super.child}) : super(notifier: fleet);
}

extension DeckStyle on BuildContext {
  Fleet get fleet => dependOnInheritedWidgetOfExactType<DeckScope>()!.notifier!;
  Skin get skin => Skin(fleet.scheme, CupertinoTheme.brightnessOf(this));
  bool get big => MediaQuery.textScalerOf(this).scale(17) > 20;
  double get side => MediaQuery.sizeOf(this).width < 370 ? 12 : 18;
  bool get reduceMotion => MediaQuery.disableAnimationsOf(this);
  double get bottomBar => big ? 90 : 81;
}

class Skin {
  Skin(String key, Brightness brightness)
    : dark = brightness == Brightness.dark,
      _values = (_palettes[key] ?? _palettes['craft']!)[brightness == Brightness.dark ? 1 : 0];
  final bool dark;
  final List<int> _values;
  static Iterable<String> get schemes => _palettes.keys;
  Color get bg => Color(_values[0]);
  Color get surface => Color(_values[1]);
  Color get secondary => Color(_values[2]);
  Color get control => Color(_values[3]);
  Color get ink => Color(_values[4]);
  Color get muted => Color(_values[5]);
  Color get solid => Color(_values[6]);
  Color get accent => Color(_values[7]);
  Color get onAccent => Color(_values[8]);
  Color get danger => Color(_values[9]);
  Color get warning => Color(_values[10]);
  Color get rule => ink.withValues(alpha: .15);
  Color get selection => Color.alphaBlend(ink.withValues(alpha: dark ? 0.14 : .075), surface);
  Color get hint => Color.alphaBlend(solid.withValues(alpha: dark ? 0.14 : .09), surface);
  Color get success => dark ? const Color(0xff73eaa3) : const Color(0xff106a40);
  static const console = Color(0xff16191d);
  static const log = Color(0xffe7e9ed);
  static const good = Color(0xff78e59d);
  static const error = Color(0xffff9086);
  static const warn = Color(0xffffce83);
}

// 第二版默认主题，其他方案与 internal/web/ui/themes.css 的色值一致。
const _palettes = <String, List<List<int>>>{
  'craft': [
    [
      0xfff2f2f7,
      0xffffffff,
      0xfff4f4f8,
      0xffeeeef1,
      0xff131417,
      0xff606269,
      0xff107c46,
      0xff127444,
      0xffffffff,
      0xffc72e2a,
      0xff805106,
    ],
    [
      0xff000000,
      0xff1c1c1e,
      0xff2c2c2e,
      0xff303034,
      0xfffafafa,
      0xffadadb6,
      0xff62e797,
      0xff65e79a,
      0xff092616,
      0xffff8379,
      0xfff3ce68,
    ],
  ],
  'fluent': [
    [
      0xfff2f2f2,
      0xffffffff,
      0xfffafafa,
      0xfff7f7f7,
      0xff1b1b1b,
      0xff5d5d5d,
      0xff005fb8,
      0xff005fb8,
      0xffffffff,
      0xffb42618,
      0xff8a5100,
    ],
    [
      0xff282828,
      0xff323232,
      0xff373737,
      0xff3a3a3a,
      0xfff3f3f3,
      0xffb0b0b0,
      0xff60cdff,
      0xff60cdff,
      0xff000000,
      0xffff99a4,
      0xffe8b54a,
    ],
  ],
  'github': [
    [
      0xfff1f2f3,
      0xffffffff,
      0xfff9fafb,
      0xfff6f7f8,
      0xff1f2328,
      0xff59636e,
      0xff0969da,
      0xff0066d7,
      0xffffffff,
      0xffd1242f,
      0xff976400,
    ],
    [
      0xff0f1319,
      0xff1b222a,
      0xff20272f,
      0xff242b33,
      0xfff0f6fc,
      0xff979ea7,
      0xff1f6feb,
      0xff4a99fe,
      0xffffffff,
      0xffff5b53,
      0xffd29922,
    ],
  ],
  'graphite': [
    [
      0xfff2f2f2,
      0xffffffff,
      0xfffafafa,
      0xfff7f7f7,
      0xff09090b,
      0xff63636c,
      0xff18181b,
      0xff18181b,
      0xfffafafa,
      0xffb91c1c,
      0xff9f6001,
    ],
    [
      0xff1b1b1d,
      0xff28282b,
      0xff2d2d30,
      0xff303034,
      0xfffafafa,
      0xffa4a4ad,
      0xfffafafa,
      0xfffafafa,
      0xff18181b,
      0xfffa7373,
      0xffeab308,
    ],
  ],
  'nord': [
    [
      0xffe9ecf1,
      0xfff8f9fb,
      0xfff1f4f8,
      0xffeef1f5,
      0xff2e3440,
      0xff4c566a,
      0xff4c6c96,
      0xff46668f,
      0xffffffff,
      0xff953a44,
      0xff735716,
    ],
    [
      0xff2e3440,
      0xff3b4252,
      0xff3e4758,
      0xff414a5c,
      0xffeceff4,
      0xffc0c8d4,
      0xff88c0d0,
      0xffa3d0dc,
      0xff2e3440,
      0xfff1abb1,
      0xffebcb8b,
    ],
  ],
  'catppuccin': [
    [
      0xffeceef2,
      0xfffafbfc,
      0xfff3f6fb,
      0xfff0f3f8,
      0xff4c4f69,
      0xff5c5f77,
      0xff8839ef,
      0xff7b2fe0,
      0xffffffff,
      0xffb20d31,
      0xff8a5309,
    ],
    [
      0xff202030,
      0xff2b2b3e,
      0xff2f3042,
      0xff333446,
      0xffcdd6f4,
      0xffa6adc8,
      0xffcba6f7,
      0xffcba6f7,
      0xff1e1e2e,
      0xfff38ba8,
      0xfff9e2af,
    ],
  ],
  'solarized': [
    [
      0xfff6efdc,
      0xfffffcf4,
      0xfffdf7e4,
      0xfffaf4e1,
      0xff073642,
      0xff4f6369,
      0xff1c6da8,
      0xff1866a0,
      0xffffffff,
      0xffb02a27,
      0xff735700,
    ],
    [
      0xff002b36,
      0xff073642,
      0xff073b48,
      0xff0d3f4c,
      0xffeee8d5,
      0xffa6b3b3,
      0xff1c6da8,
      0xff74b8ec,
      0xffffffff,
      0xfff3827f,
      0xffcfa22e,
    ],
  ],
};

TextStyle type(double size, {Color? color, FontWeight weight = FontWeight.w400, bool mono = false}) =>
    TextStyle(
      fontSize: size,
      color: color,
      fontWeight: weight,
      height: 1.29,
      fontFamily: mono ? 'monospace' : null,
      fontFeatures: mono ? const [ui.FontFeature.tabularFigures(), ui.FontFeature.disable('liga')] : null,
    );

/// 外框、封面和核心头像逐层收进 10。三者从同一组尺寸推导，
/// 用 Flutter 的连续曲率轮廓裁切，胶囊和圆按钮保持正圆弧。
class Panel extends StatelessWidget {
  const Panel({
    super.key,
    required this.child,
    this.inset = 0,
    this.color,
    this.padding = const EdgeInsets.all(gap),
  });
  static const double gap = 10;
  static const double radius = 27;
  final Widget child;
  final double inset;
  final Color? color;
  final EdgeInsetsGeometry padding;
  @override
  Widget build(BuildContext context) => ClipRSuperellipse(
    borderRadius: BorderRadius.circular(radius - inset),
    child: ColoredBox(
      color: color ?? context.skin.surface,
      child: Padding(padding: padding, child: child),
    ),
  );
}

/// 仅导航元素使用材质。系统高对比度、无障碍与应用偏好均可切换为实底。
class Glass extends StatelessWidget {
  const Glass({super.key, required this.child});
  final Widget child;
  @override
  Widget build(BuildContext context) {
    final s = context.skin;
    final opaque =
        context.fleet.opaque ||
        MediaQuery.highContrastOf(context) ||
        MediaQuery.accessibleNavigationOf(context);
    const radius = BorderRadius.all(Radius.circular(100));
    final plate = DecoratedBox(
      decoration: BoxDecoration(
        borderRadius: radius,
        color: (s.dark ? s.secondary : s.surface).withValues(alpha: opaque ? 1 : .79),
        border: Border.all(color: CupertinoColors.white.withValues(alpha: s.dark ? 0.15 : .8), width: .75),
      ),
      child: child,
    );
    return DecoratedBox(
      decoration: BoxDecoration(
        borderRadius: radius,
        boxShadow: [
          BoxShadow(
            color: CupertinoColors.black.withValues(alpha: s.dark ? 0.22 : .08),
            blurRadius: 14,
            offset: const Offset(0, 3),
          ),
          BoxShadow(color: CupertinoColors.black.withValues(alpha: .05), spreadRadius: .5),
        ],
      ),
      child: ClipRRect(
        borderRadius: radius,
        child: opaque
            ? plate
            : BackdropFilter(filter: ui.ImageFilter.blur(sigmaX: 16, sigmaY: 16), child: plate),
      ),
    );
  }
}
