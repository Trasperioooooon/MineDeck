import 'dart:async';

import 'package:flutter/cupertino.dart';
import 'package:flutter/services.dart';

import 'bridge.dart';
import 'skin.dart';
import 'words.dart';

enum Tone { normal, primary, subtle, destructive }

class Pill extends StatelessWidget {
  const Pill(
    this.text, {
    super.key,
    this.glyph,
    this.onTap,
    this.tone = Tone.normal,
    this.busy = false,
    this.wide = false,
  });
  final String text;
  final IconData? glyph;
  final VoidCallback? onTap;
  final Tone tone;
  final bool busy, wide;

  @override
  Widget build(BuildContext context) {
    final s = context.skin;
    final (bg, fg) = switch (tone) {
      Tone.primary => (s.solid, s.onAccent),
      Tone.subtle => (s.hint, s.accent),
      Tone.destructive => (Color.alphaBlend(s.danger.withValues(alpha: .09), s.surface), s.danger),
      Tone.normal => (s.control, s.ink),
    };
    final color = onTap == null || busy ? s.muted : fg;
    return Semantics(
      container: true,
      label: busy ? text : null,
      child: SizedBox(
        width: wide ? double.infinity : null,
        child: CupertinoButton(
          padding: EdgeInsets.symmetric(horizontal: wide ? 17 : 14, vertical: 8),
          minimumSize: Size(44, wide ? 50 : 44),
          onPressed: busy ? null : onTap,
          color: bg,
          disabledColor: s.control,
          borderRadius: BorderRadius.circular(100),
          child: busy
              ? CupertinoActivityIndicator(color: color)
              : Row(
                  mainAxisSize: MainAxisSize.min,
                  mainAxisAlignment: MainAxisAlignment.center,
                  children: [
                    if (glyph != null) ...[Icon(glyph, size: 17, color: color), const SizedBox(width: 5)],
                    Flexible(
                      child: Text(
                        text,
                        style: type(wide ? 17 : 15, color: color, weight: FontWeight.w600),
                        textAlign: TextAlign.center,
                      ),
                    ),
                  ],
                ),
        ),
      ),
    );
  }
}

class GlyphButton extends StatelessWidget {
  const GlyphButton(
    this.glyph,
    this.label,
    this.onTap, {
    super.key,
    this.tone,
    this.glass = false,
    this.size = 22,
  });
  final IconData glyph;
  final String label;
  final VoidCallback? onTap;
  final bool glass;
  final double size;
  final Tone? tone;
  @override
  Widget build(BuildContext context) {
    final s = context.skin;
    final primary = tone == Tone.primary;
    final child = CupertinoButton(
      onPressed: onTap,
      padding: EdgeInsets.zero,
      minimumSize: const Size.square(44),
      color: primary
          ? s.solid
          : tone == Tone.subtle
          ? s.hint
          : null,
      disabledColor: s.control,
      borderRadius: BorderRadius.circular(30),
      child: Icon(
        glyph,
        size: size,
        semanticLabel: label,
        color: onTap == null
            ? s.muted
            : glass
            ? s.ink
            : primary
            ? s.onAccent
            : s.accent,
      ),
    );
    return glass ? Glass(child: child) : child;
  }
}

class Header extends StatelessWidget {
  const Header(this.title, {super.key, this.subtitle, this.large = false, this.trailing});
  final String title;
  final String? subtitle;
  final bool large;
  final Widget? trailing;

  @override
  Widget build(BuildContext context) {
    final scroll = large ? PrimaryScrollController.maybeOf(context) : null;
    if (scroll == null) return _bar(context, 0);
    return ListenableBuilder(
      listenable: scroll,
      builder: (context, _) {
        final offset = scroll.positions.length == 1 ? scroll.offset : 0.0;
        return _bar(context, (offset / 44).clamp(0, 1).toDouble());
      },
    );
  }

  Widget _bar(BuildContext context, double collapse) {
    final s = context.skin;
    return Padding(
      padding: EdgeInsets.fromLTRB(context.side, 6, context.side, 10),
      child: Row(
        children: [
          if (large)
            SizedBox(width: 44 * collapse)
          else
            GlyphButton(
              CupertinoIcons.chevron_back,
              context.t('返回'),
              () => Navigator.maybePop(context),
              glass: true,
            ),
          Expanded(
            child: Padding(
              padding: EdgeInsets.symmetric(horizontal: large ? 0 : 6),
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.stretch,
                children: [
                  Semantics(
                    header: true,
                    child: Align(
                      alignment: Alignment(large ? collapse - 1 : 0, 0),
                      child: Text(
                        title,
                        style: type(large ? 34 - 17 * collapse : 17, weight: FontWeight.w600, color: s.ink),
                        maxLines: 2,
                        overflow: TextOverflow.ellipsis,
                        textAlign: large ? TextAlign.start : TextAlign.center,
                      ),
                    ),
                  ),
                  if (subtitle != null)
                    Text(
                      subtitle!,
                      textAlign: TextAlign.center,
                      style: type(13, color: s.muted),
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                    ),
                ],
              ),
            ),
          ),
          trailing ?? const SizedBox.square(dimension: 44),
        ],
      ),
    );
  }
}

class GroupLabel extends StatelessWidget {
  const GroupLabel(this.title, {super.key, this.icon, this.note});
  final String title;
  final IconData? icon;
  final String? note;
  @override
  Widget build(BuildContext context) {
    final s = context.skin;
    return Padding(
      padding: const EdgeInsets.fromLTRB(8, 8, 8, 10),
      child: Row(
        children: [
          if (icon != null) ...[Icon(icon, size: 18, color: s.muted), const SizedBox(width: 7)],
          Expanded(
            child: Text(
              title,
              style: type(15, color: s.muted, weight: FontWeight.w500),
            ),
          ),
          if (note != null)
            Flexible(
              fit: FlexFit.loose,
              flex: 0,
              child: Padding(
                padding: const EdgeInsets.only(left: 4),
                child: Text(note!, style: type(13, color: s.muted)),
              ),
            ),
        ],
      ),
    );
  }
}

class Option extends StatelessWidget {
  const Option(
    this.title, {
    super.key,
    this.glyph,
    this.note,
    this.trailing,
    this.onTap,
    this.danger = false,
  });
  final String title;
  final IconData? glyph;
  final String? note;
  final Widget? trailing;
  final VoidCallback? onTap;
  final bool danger;

  @override
  Widget build(BuildContext context) {
    final s = context.skin;
    final row = ConstrainedBox(
      constraints: const BoxConstraints(minHeight: 50),
      child: Padding(
        padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 6),
        child: Row(
          children: [
            if (glyph != null) ...[
              Icon(glyph, color: danger ? s.danger : s.accent, size: 21),
              const SizedBox(width: 10),
            ],
            Expanded(
              child: Text(title, style: type(17, color: danger ? s.danger : s.ink)),
            ),
            if (note != null)
              ConstrainedBox(
                constraints: BoxConstraints(
                  maxWidth: (MediaQuery.sizeOf(context).width * .43).clamp(0, 280).toDouble(),
                ),
                child: Padding(
                  padding: const EdgeInsets.only(left: 6),
                  child: Text(
                    note!,
                    textAlign: TextAlign.end,
                    style: type(14, color: s.muted),
                  ),
                ),
              ),
            ?trailing,
            if (onTap != null && trailing == null) ...[
              const SizedBox(width: 5),
              Icon(CupertinoIcons.chevron_right, size: 16, color: s.muted),
            ],
          ],
        ),
      ),
    );
    if (onTap == null) return row;
    return CupertinoButton(padding: EdgeInsets.zero, onPressed: onTap, child: row);
  }
}

class Group extends StatelessWidget {
  const Group(this.items, {super.key});
  final List<Widget> items;
  @override
  Widget build(BuildContext context) => Panel(
    padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 5),
    child: Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        for (final (i, w) in items.indexed) ...[
          if (i != 0)
            Container(
              height: 1 / MediaQuery.devicePixelRatioOf(context),
              color: context.skin.rule,
              margin: const EdgeInsets.symmetric(horizontal: 8),
            ),
          w,
        ],
      ],
    ),
  );
}

class Hint extends StatelessWidget {
  const Hint(this.text, {super.key, this.error = false, this.warning = false});
  final String text;
  final bool error, warning;
  @override
  Widget build(BuildContext context) {
    final s = context.skin;
    final color = error
        ? s.danger
        : warning
        ? s.warning
        : s.muted;
    final body = Text(text, style: type(error || warning ? 15 : 13, color: color));
    if (error || warning) {
      return Semantics(
        liveRegion: true,
        child: Panel(
          inset: 10,
          color: Color.alphaBlend(color.withValues(alpha: .09), s.surface),
          padding: const EdgeInsets.all(14),
          child: body,
        ),
      );
    }
    return Padding(padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 4), child: body);
  }
}

/// 视觉高度与命中区域分开。固定槽之间仅移动选中轮廓。
class Segments extends StatelessWidget {
  const Segments(this.labels, this.index, this.select, {super.key});
  final List<String> labels;
  final int index;
  final ValueChanged<int> select;
  @override
  Widget build(BuildContext context) {
    final s = context.skin;
    return LayoutBuilder(
      builder: (context, box) {
        final textStyle = type(13, weight: FontWeight.w600);
        final wrap = labels.any((v) {
          final p = TextPainter(
            text: TextSpan(text: v, style: textStyle),
            textDirection: TextDirection.ltr,
            textScaler: MediaQuery.textScalerOf(context),
          )..layout();
          final needs = p.width > box.maxWidth / labels.length - 9;
          p.dispose();
          return needs;
        });
        final cols = wrap && labels.length == 4 ? 2 : labels.length;
        final rows = (labels.length / cols).ceil();
        final height = (wrap ? 56.0 : 44.0) * rows;
        return SizedBox(
          height: height,
          child: Stack(
            fit: StackFit.expand,
            children: [
              Padding(
                padding: const EdgeInsets.symmetric(vertical: 4),
                child: DecoratedBox(
                  decoration: BoxDecoration(
                    borderRadius: BorderRadius.circular(rows > 1 ? 22 : 40),
                    color: s.selection,
                  ),
                ),
              ),
              Padding(
                padding: const EdgeInsets.symmetric(horizontal: 3, vertical: 7),
                child: AnimatedAlign(
                  duration: context.reduceMotion ? Duration.zero : const Duration(milliseconds: 260),
                  curve: Curves.easeOutCubic,
                  alignment: Alignment(
                    (index % cols) * 2 / (cols - 1) - 1,
                    rows == 1 ? 0 : (index ~/ cols) * 2 / (rows - 1) - 1,
                  ),
                  child: FractionallySizedBox(
                    widthFactor: 1 / cols,
                    heightFactor: 1 / rows,
                    child: DecoratedBox(
                      decoration: BoxDecoration(
                        color: s.dark
                            ? Color.alphaBlend(s.ink.withValues(alpha: .22), s.secondary)
                            : s.surface,
                        borderRadius: BorderRadius.circular(rows > 1 ? 18 : 40),
                        boxShadow: const [
                          BoxShadow(color: Color(0x22000000), blurRadius: 4, offset: Offset(0, 1)),
                        ],
                      ),
                    ),
                  ),
                ),
              ),
              Column(
                children: [
                  for (int y = 0; y < rows; y++)
                    Expanded(
                      child: Row(
                        children: [
                          for (int x = 0; x < cols; x++)
                            Expanded(
                              child: Semantics(
                                selected: y * cols + x == index,
                                child: CupertinoButton(
                                  padding: const EdgeInsets.symmetric(horizontal: 3),
                                  onPressed: () => select(y * cols + x),
                                  child: Text(
                                    labels[y * cols + x],
                                    style: type(
                                      13,
                                      weight: y * cols + x == index ? FontWeight.w600 : FontWeight.w500,
                                      color: s.ink,
                                    ),
                                    maxLines: 2,
                                    textAlign: TextAlign.center,
                                    overflow: TextOverflow.ellipsis,
                                  ),
                                ),
                              ),
                            ),
                        ],
                      ),
                    ),
                ],
              ),
            ],
          ),
        );
      },
    );
  }
}

class ScrollBody extends StatelessWidget {
  const ScrollBody(this.children, {super.key, this.refresh, this.controller, this.bottom});
  final List<Widget> children;
  final Future<void> Function()? refresh;
  final ScrollController? controller;
  final double? bottom;
  @override
  Widget build(BuildContext context) => CustomScrollView(
    controller: controller,
    physics: const BouncingScrollPhysics(parent: AlwaysScrollableScrollPhysics()),
    keyboardDismissBehavior: ScrollViewKeyboardDismissBehavior.onDrag,
    slivers: [
      if (refresh != null) CupertinoSliverRefreshControl(onRefresh: refresh),
      SliverPadding(
        padding: EdgeInsets.fromLTRB(context.side, 3, context.side, bottom ?? context.bottomBar),
        sliver: SliverList.list(children: children),
      ),
    ],
  );
}

const gap = SizedBox(height: 14);

Future<T?> choices<T>(
  BuildContext context,
  String title,
  Map<T, String> options, {
  T? selected,
  T? destructive,
  String? message,
}) => showCupertinoModalPopup<T>(
  context: context,
  semanticsDismissible: true,
  builder: (sheet) => CupertinoActionSheet(
    title: Text(title),
    message: message == null ? null : Text(message),
    actions: [
      for (final e in options.entries)
        CupertinoActionSheetAction(
          isDestructiveAction: destructive == e.key,
          isDefaultAction: selected == e.key,
          onPressed: () => Navigator.pop(sheet, e.key),
          child: Text(selected == e.key ? '✓  ${e.value}' : e.value),
        ),
    ],
    cancelButton: CupertinoActionSheetAction(
      onPressed: () => Navigator.pop(sheet),
      isDefaultAction: true,
      child: Text(context.t('取消')),
    ),
  ),
);

Future<bool> confirm(
  BuildContext context,
  String title,
  String message,
  String label, {
  bool danger = false,
}) async {
  if (danger) {
    return await choices(context, title, {true: label}, message: message, destructive: true) == true;
  }
  return await showCupertinoDialog<bool>(
        context: context,
        builder: (dialog) => CupertinoAlertDialog(
          title: Text(title),
          content: Padding(padding: const EdgeInsets.only(top: 6), child: Text(message)),
          actions: [
            CupertinoDialogAction(
              onPressed: () => Navigator.pop(dialog, false),
              child: Text(context.t('取消')),
            ),
            CupertinoDialogAction(onPressed: () => Navigator.pop(dialog, true), child: Text(label)),
          ],
        ),
      ) ==
      true;
}

Future<void> showIssue(BuildContext context, Object e) async {
  final detail = e is DeckError ? e.detail : null;
  final open = await showCupertinoDialog<bool>(
    context: context,
    builder: (dialog) => CupertinoAlertDialog(
      title: Text(context.issue(e)),
      actions: [
        if (detail != null && detail.isNotEmpty)
          CupertinoDialogAction(onPressed: () => Navigator.pop(dialog, true), child: Text(context.t('详情'))),
        CupertinoDialogAction(onPressed: () => Navigator.pop(dialog, false), child: Text(context.t('好'))),
      ],
    ),
  );
  if (open == true && detail != null && context.mounted) {
    await showCupertinoDialog<void>(
      context: context,
      builder: (dialog) => CupertinoAlertDialog(
        title: Text(context.t('详情')),
        content: Text(detail),
        actions: [
          CupertinoDialogAction(onPressed: () => Navigator.pop(dialog), child: Text(context.t('关闭'))),
        ],
      ),
    );
  }
}

class CopyButton extends StatefulWidget {
  const CopyButton(this.value, {super.key});
  final String value;
  @override
  State<CopyButton> createState() => _CopyState();
}

class _CopyState extends State<CopyButton> {
  bool copied = false;
  Timer? timer;
  @override
  void dispose() {
    timer?.cancel();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) => GlyphButton(
    copied ? CupertinoIcons.check_mark : CupertinoIcons.doc_on_doc,
    context.t(copied ? '已复制' : '复制联机地址'),
    () async {
      try {
        await Clipboard.setData(ClipboardData(text: widget.value));
        if (!mounted) return;
        setState(() => copied = true);
        timer?.cancel();
        timer = Timer(const Duration(milliseconds: 1300), () {
          if (mounted) setState(() => copied = false);
        });
      } catch (e) {
        if (context.mounted) await showIssue(context, e);
      }
    },
  );
}
