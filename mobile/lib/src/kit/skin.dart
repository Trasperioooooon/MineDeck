import 'dart:ui' as ui;

import 'package:flutter/widgets.dart';

import '../fleet.dart';
import 'palettes.dart';

class DeckScope extends InheritedNotifier<Fleet> {
  const DeckScope({super.key, required Fleet fleet, required super.child}) : super(notifier: fleet);
}

extension DeckLook on BuildContext {
  Fleet get fleet => dependOnInheritedWidgetOfExactType<DeckScope>()!.notifier!;
  Skin get skin => SkinScope.of(this);
  bool get still => MediaQuery.disableAnimationsOf(this);

  /// 系统或应用内放大文字后，并排的内容要改为折行。
  bool get roomy => MediaQuery.textScalerOf(this).scale(16) > 18.5;

  /// 页面仍在最上面，应用也在前台。被别的页面完全盖住后不再订阅日志和定时刷新，
  /// 上面只有弹层时照常。
  bool get live => TickerMode.valuesOf(this).enabled && fleet.foreground;
}

/// 控制台整屏使用终端配色，所以配色随子树取，不直接读设置。
class SkinScope extends InheritedWidget {
  const SkinScope({super.key, required this.skin, required super.child});
  final Skin skin;
  static Skin of(BuildContext context) => context.dependOnInheritedWidgetOfExactType<SkinScope>()!.skin;
  @override
  bool updateShouldNotify(SkinScope old) => old.skin != skin;
}

/// 一套配色。取值由 tool/gen_look.py 从程序界面的 themes.css 生成，名称与那边一致。
@immutable
class Skin {
  const Skin({
    required this.dark,
    required this.bg,
    required this.surface,
    required this.surface2,
    required this.overlay,
    required this.control,
    required this.field,
    required this.border,
    required this.borderStrong,
    required this.text,
    required this.muted,
    required this.faint,
    required this.accent,
    required this.accentText,
    required this.accentSolid,
    required this.onAccent,
    required this.accentSubtle,
    required this.success,
    required this.successText,
    required this.successSubtle,
    required this.warning,
    required this.warningText,
    required this.warningSubtle,
    required this.danger,
    required this.dangerText,
    required this.dangerSubtle,
    required this.dangerSolid,
    required this.onDanger,
    required this.termBg,
    required this.termFg,
    required this.termCmd,
    required this.termWarn,
    required this.termErr,
    required this.shadow,
  });

  final bool dark;
  final Color bg, surface, surface2, overlay, control, field, border, borderStrong;
  final Color text, muted, faint, accent, accentText, accentSolid, onAccent, accentSubtle;
  final Color success, successText, successSubtle, warning, warningText, warningSubtle;
  final Color danger, dangerText, dangerSubtle, dangerSolid, onDanger;
  final Color termBg, termFg, termCmd, termWarn, termErr, shadow;

  static Skin named(String scheme, Brightness brightness) {
    final pair = skins[scheme] ?? skins['craft']!;
    return brightness == Brightness.dark ? pair.$2 : pair.$1;
  }

  static Color mix(Color a, Color b, double share) => Color.lerp(b, a, share)!;

  Color get well => text.withValues(alpha: .05);
  Color get press => text.withValues(alpha: .09);
  Color get track => text.withValues(alpha: .18);
  Color get bar => text.withValues(alpha: .14);
  Color get veil => dark ? const Color(0x8c000000) : shadow.withValues(alpha: .42);

  List<BoxShadow> get low => [
    BoxShadow(
      color: dark ? const Color(0x52000000) : shadow.withValues(alpha: .08),
      blurRadius: 2,
      offset: const Offset(0, 1),
    ),
  ];
  List<BoxShadow> get high => [
    BoxShadow(
      color: dark ? const Color(0x99000000) : shadow.withValues(alpha: .2),
      blurRadius: 24,
      spreadRadius: -8,
      offset: const Offset(0, 11),
    ),
  ];

  /// 控制台、日志一类恒为深色的地方。普通控件放进来直接取到终端的颜色。
  Skin get terminal => Skin(
    dark: true,
    bg: termBg,
    surface: termBg,
    surface2: mix(termFg, termBg, .05),
    overlay: mix(termFg, termBg, .1),
    control: mix(termFg, termBg, .08),
    field: mix(termFg, termBg, .08),
    border: termFg.withValues(alpha: .16),
    borderStrong: termFg.withValues(alpha: .26),
    text: termFg,
    muted: mix(termFg, termBg, .86),
    faint: mix(termFg, termBg, .55),
    accent: termCmd,
    accentText: termCmd,
    accentSolid: termCmd,
    onAccent: termBg,
    accentSubtle: mix(termCmd, termBg, .2),
    success: termCmd,
    successText: termCmd,
    successSubtle: termCmd.withValues(alpha: .13),
    warning: termWarn,
    warningText: termWarn,
    warningSubtle: termWarn.withValues(alpha: .13),
    danger: termErr,
    dangerText: termErr,
    dangerSubtle: termErr.withValues(alpha: .13),
    dangerSolid: dangerSolid,
    onDanger: onDanger,
    termBg: termBg,
    termFg: termFg,
    termCmd: termCmd,
    termWarn: termWarn,
    termErr: termErr,
    shadow: const Color(0xff000000),
  );
}

/// 字阶。数值与草图相同，随系统字号缩放。
abstract final class Scale {
  static const double hero = 27,
      step = 25,
      title = 20,
      head = 17,
      body = 16,
      sub = 14.5,
      small = 13,
      tiny = 12;
}

const regular = FontWeight.w400, medium = FontWeight.w500, bold = FontWeight.w600;

TextStyle face(
  double size, {
  Color? color,
  FontWeight weight = regular,
  bool mono = false,
  double height = 1.35,
}) => TextStyle(
  fontSize: size,
  color: color,
  fontWeight: weight,
  height: height,
  letterSpacing: mono ? -.02 * size : 0,
  fontFamily: mono ? 'MD Geist Mono' : 'MD Geist',
  // 中日韩文字由系统字体补上。
  fontFamilyFallback: [mono ? 'monospace' : 'sans-serif'],
  fontFeatures: mono ? const [ui.FontFeature.tabularFigures(), ui.FontFeature.disable('liga')] : null,
  leadingDistribution: TextLeadingDistribution.even,
);

/// 圆角按曲线起点计。卡片 26、封面 18、头像 10，间距都是 8，所以三层轮廓的转弯起点对齐。
abstract final class Corner {
  static const double sheet = 30,
      card = 26,
      list = 24,
      block = 22,
      notice = 20,
      cover = 18,
      tile = 14,
      icon = 12;
  static const double avatar = 10, gap = 8;

  // 连续曲率的转弯起点约在圆角半径的 1.53 倍处。
  static BorderRadius radius(double start) => BorderRadius.circular(start / 1.53);
  static RoundedSuperellipseBorder shape(double start, {BorderSide side = BorderSide.none}) =>
      RoundedSuperellipseBorder(borderRadius: radius(start), side: side);
}

/// 一行文字的宽度，用来决定并排还是折行。各语言长短差别很大，不按语言写死。
double textWidth(BuildContext context, String text, TextStyle style) {
  final painter = TextPainter(
    text: TextSpan(text: text, style: style),
    textDirection: TextDirection.ltr,
    textScaler: MediaQuery.textScalerOf(context),
    maxLines: 1,
  )..layout();
  final width = painter.width;
  painter.dispose();
  return width;
}

/// 页面左右边距。
const double gutter = 16;
