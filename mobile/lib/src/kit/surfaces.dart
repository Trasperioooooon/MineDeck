import 'dart:math' as math;

import 'package:flutter/widgets.dart';

import 'controls.dart';
import 'ico.dart';
import 'palettes.dart';
import 'skin.dart';

/// 封面：从核心色向右渐隐，棋盘格一起变淡。
/// 34% 与 18% 是七套配色、深浅两种、十三种核心下，封面上的字对比度都不低于 4.5 的上限，再浓就要重新核算。
class Fade extends StatelessWidget {
  const Fade({super.key, required this.tone, required this.child, this.shape, this.sink = false});
  final Color tone;
  final Widget child;
  final ShapeBorder? shape;

  /// 下缘再渐隐到页面底色，用于整页的封面。
  final bool sink;

  static Color toneOf(String core) => coreHues[core] ?? coreHues['unknown']!;

  @override
  Widget build(BuildContext context) {
    final s = context.skin;
    final painted = CustomPaint(
      painter: _FadePainter(tone, s.surface, s.surface2, sink ? s.bg : null),
      child: child,
    );
    return shape == null
        ? ClipRect(child: painted)
        : ClipPath(
            clipper: ShapeBorderClipper(shape: shape!),
            child: painted,
          );
  }
}

class _FadePainter extends CustomPainter {
  _FadePainter(this.tone, this.surface, this.end, this.sink);
  final Color tone, surface, end;
  final Color? sink;

  @override
  void paint(Canvas canvas, Size size) {
    final rect = Offset.zero & size;
    canvas.drawRect(
      rect,
      Paint()
        ..shader = LinearGradient(
          begin: const Alignment(-1, -.12),
          end: const Alignment(1, .12),
          colors: [Skin.mix(tone, surface, .34), Skin.mix(tone, end, .16), end],
          stops: const [0, .56, 1],
        ).createShader(rect),
    );
    const step = 14.0;
    final reach = size.width * .76;
    for (var x = 0.0; x < reach; x += step) {
      final paint = Paint()..color = tone.withValues(alpha: .18 * (1 - x / reach));
      for (var y = (x ~/ step).isEven ? 0.0 : step; y < size.height; y += step * 2) {
        canvas.drawRect(Rect.fromLTWH(x, y, step, step), paint);
      }
    }
    if (sink case final bg?) {
      final low = Rect.fromLTRB(0, size.height * .4, size.width, size.height);
      canvas.drawRect(
        low,
        Paint()
          ..shader = LinearGradient(
            begin: Alignment.topCenter,
            end: Alignment.bottomCenter,
            colors: [bg.withValues(alpha: 0), bg],
          ).createShader(low),
      );
    }
  }

  @override
  bool shouldRepaint(_FadePainter old) =>
      old.tone != tone || old.surface != surface || old.end != end || old.sink != sink;
}

/// 像素头像的瓦片。
class CoreTile extends StatelessWidget {
  const CoreTile(this.core, {super.key, this.size = 52, this.curve = Corner.avatar});
  final String core;
  final double size, curve;

  @override
  Widget build(BuildContext context) => Plate(
    size: size,
    curve: curve,
    child: PixelImage(
      'assets/${coreHues.containsKey(core) ? core : 'unknown'}.png',
      16,
      16,
      size > 60 ? 48 : 32,
    ),
  );
}

/// 像素图。每一格都占整数个物理像素，屏幕密度不是整数倍时略微缩小，格子大小保持一致。
class PixelImage extends StatelessWidget {
  const PixelImage(this.asset, this.columns, this.rows, this.height, {super.key, this.label});
  final String asset;
  final int columns, rows;
  final double height;
  final String? label;

  @override
  Widget build(BuildContext context) {
    final ratio = MediaQuery.devicePixelRatioOf(context);
    final cell = math.max(1, (height * ratio / rows).floor()) / ratio;
    return Image.asset(
      asset,
      width: cell * columns,
      height: cell * rows,
      fit: BoxFit.fill, // 默认不放大
      filterQuality: FilterQuality.none,
      semanticLabel: label,
      excludeFromSemantics: label == null,
    );
  }
}

class Plate extends StatelessWidget {
  const Plate({super.key, required this.child, this.size = 52, this.curve = Corner.avatar, this.color});
  final Widget child;
  final double size, curve;
  final Color? color;
  @override
  Widget build(BuildContext context) => Container(
    width: size,
    height: size,
    alignment: Alignment.center,
    decoration: ShapeDecoration(
      color: color ?? context.skin.surface,
      shape: Corner.shape(curve),
      shadows: size > 60 ? context.skin.high : null,
    ),
    child: child,
  );
}

/// 面板。卡片、列表、联机地址都是它，只有圆角和内边距不同。
class Panel extends StatelessWidget {
  const Panel({
    super.key,
    required this.child,
    this.curve = Corner.list,
    this.padding = const EdgeInsets.all(6),
    this.color,
  });
  final Widget child;
  final double curve;
  final EdgeInsetsGeometry padding;
  final Color? color;
  @override
  Widget build(BuildContext context) => Container(
    padding: padding,
    decoration: ShapeDecoration(
      color: color ?? context.skin.surface,
      shape: Corner.shape(curve),
      shadows: context.skin.low,
    ),
    child: child,
  );
}

class Rows extends StatelessWidget {
  const Rows(this.children, {super.key});
  final List<Widget> children;
  @override
  Widget build(BuildContext context) => Panel(
    child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: children),
  );
}

/// 很长的列表，只建看得见的行，样子与 [Rows] 相同。用在 [Screen.tail]。
class SliverRows extends StatelessWidget {
  const SliverRows(this.count, this.row, {super.key});
  final int count;
  final IndexedWidgetBuilder row;
  @override
  Widget build(BuildContext context) => DecoratedSliver(
    decoration: ShapeDecoration(
      color: context.skin.surface,
      shape: Corner.shape(Corner.list),
      shadows: context.skin.low,
    ),
    sliver: SliverPadding(
      padding: const EdgeInsets.all(6),
      sliver: SliverList.builder(itemCount: count, itemBuilder: row),
    ),
  );
}

/// 列表的一行：图标瓦片、标题、说明、右侧的值。
class Line extends StatelessWidget {
  const Line(
    this.title, {
    super.key,
    this.icon,
    this.letter,
    this.note,
    this.value,
    this.end,
    this.onTap,
    this.mute = false,
    this.danger = false,
    this.toggled,
    this.selected,
  });
  final String title;
  final String? icon, letter, note, value;
  final Widget? end;
  final VoidCallback? onTap;
  final bool mute, danger;
  final bool? toggled, selected;

  @override
  Widget build(BuildContext context) {
    final s = context.skin;
    final (bg, fg) = danger
        ? (s.dangerSubtle, s.dangerText)
        : mute
        ? (s.well, s.muted)
        : (s.accentSubtle, s.accentText);
    final wrap = context.roomy;
    final amount = value == null
        ? null
        : Text(
            value!,
            style: face(Scale.sub, color: s.muted),
            textAlign: wrap ? TextAlign.start : TextAlign.end,
          );
    final row = ConstrainedBox(
      constraints: const BoxConstraints(minHeight: 58),
      child: Padding(
        padding: const EdgeInsets.fromLTRB(8, 8, 12, 8),
        child: Row(
          children: [
            if (icon != null || letter != null)
              Padding(
                padding: const EdgeInsets.only(right: 13),
                child: Plate(
                  size: 40,
                  curve: Corner.icon,
                  color: bg,
                  child: icon != null
                      ? Ico(icon!, color: fg)
                      : ExcludeSemantics(
                          // 名字的首字母只是装饰，读屏不重复读。
                          child: Text(
                            letter!,
                            style: face(Scale.body, color: fg, weight: bold),
                          ),
                        ),
                ),
              ),
            Expanded(
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                mainAxisSize: MainAxisSize.min,
                children: [
                  Text(
                    title,
                    style: face(Scale.body, color: danger ? s.dangerText : s.text, weight: medium),
                  ),
                  if (note != null && note!.isNotEmpty)
                    Text(
                      note!,
                      maxLines: wrap ? 4 : 2,
                      overflow: TextOverflow.ellipsis,
                      style: face(Scale.small, color: s.muted),
                    ),
                  if (wrap && amount != null) amount,
                ],
              ),
            ),
            if (!wrap && amount != null)
              ConstrainedBox(
                constraints: BoxConstraints(maxWidth: MediaQuery.sizeOf(context).width * .44),
                child: Padding(padding: const EdgeInsets.only(left: 10), child: amount),
              ),
            if (end != null)
              // 右侧是状态一类的文字时，放大后在一半宽度内折行。
              ConstrainedBox(
                constraints: BoxConstraints(maxWidth: MediaQuery.sizeOf(context).width * .48),
                child: Padding(padding: const EdgeInsets.only(left: 10), child: end),
              )
            else if (onTap != null)
              Padding(
                padding: const EdgeInsets.only(left: 8),
                child: Ico('chevronRight', size: 15, color: s.faint),
              ),
          ],
        ),
      ),
    );
    if (onTap == null) return MergeSemantics(child: row);
    return Tap(
      onTap: onTap,
      shape: Corner.shape(Corner.cover),
      toggled: toggled,
      selected: selected,
      child: row,
    );
  }
}

/// 分组标题。
class Cap extends StatelessWidget {
  const Cap(this.title, {super.key, this.note, this.end, this.first = false});
  final String title;
  final String? note;
  final Widget? end;
  final bool first;
  @override
  Widget build(BuildContext context) {
    final s = context.skin;
    return Padding(
      padding: EdgeInsets.fromLTRB(6, first ? 6 : 18, 6, 9),
      child: Row(
        children: [
          Expanded(
            child: Semantics(
              header: true,
              child: Text.rich(
                TextSpan(
                  text: title,
                  style: face(Scale.sub, color: s.text, weight: bold),
                  children: [
                    if (note != null)
                      TextSpan(
                        text: '  $note',
                        style: face(Scale.small, color: s.muted),
                      ),
                  ],
                ),
              ),
            ),
          ),
          ?end,
        ],
      ),
    );
  }
}

class Blank extends StatelessWidget {
  const Blank(this.text, {super.key, this.busy = false});
  final String text;
  final bool busy;
  @override
  Widget build(BuildContext context) => Panel(
    padding: const EdgeInsets.symmetric(horizontal: 18, vertical: 26),
    child: busy
        ? const Center(child: Pulse())
        : Text(
            text,
            textAlign: TextAlign.center,
            style: face(Scale.sub, color: context.skin.muted),
          ),
  );
}

class Footnote extends StatelessWidget {
  const Footnote(this.text, {super.key});
  final String text;
  @override
  Widget build(BuildContext context) => Padding(
    padding: const EdgeInsets.fromLTRB(6, 10, 6, 0),
    child: Text(text, style: face(Scale.small, color: context.skin.muted)),
  );
}

/// 需要留意的一段话。[action] 放在右侧，例如断线后的「重新连接」。
class Notice extends StatelessWidget {
  const Notice(this.text, {super.key, this.danger = false, this.action});
  final String text;
  final bool danger;
  final Widget? action;
  @override
  Widget build(BuildContext context) {
    final s = context.skin;
    final fg = danger ? s.dangerText : s.warningText;
    final words = Text(text, style: face(Scale.sub, color: fg));
    return Semantics(
      liveRegion: true,
      child: Container(
        padding: action == null
            ? const EdgeInsets.symmetric(horizontal: 15, vertical: 13)
            : const EdgeInsets.fromLTRB(16, 8, 8, 8),
        decoration: ShapeDecoration(
          color: Color.alphaBlend(danger ? s.dangerSubtle : s.warningSubtle, s.bg),
          shape: Corner.shape(Corner.notice),
        ),
        child: action == null
            ? Row(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Padding(
                    padding: const EdgeInsets.only(top: 1, right: 11),
                    child: Ico('warn', size: 18, color: fg),
                  ),
                  Expanded(child: words),
                ],
              )
            : context.roomy
            ? Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Padding(padding: const EdgeInsets.symmetric(vertical: 6), child: words),
                  action!,
                ],
              )
            : Row(
                children: [
                  Expanded(child: words),
                  const SizedBox(width: 10),
                  action!,
                ],
              ),
      ),
    );
  }
}
