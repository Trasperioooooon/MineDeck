import 'dart:math' as math;

import 'package:flutter/material.dart' show Material, RefreshIndicator;
import 'package:flutter/services.dart';
import 'package:flutter/widgets.dart';

import '../../l10n/words.dart';
import 'controls.dart';
import 'skin.dart';

extension Speech on BuildContext {
  Words get w => Words.of(this);
}

/// 整页的骨架：顶栏、内容、固定在底部的操作区。
///
/// [hero] 是延伸到状态栏下面的封面，有它时顶栏叠在封面上，内容滚过封面后才出现底色和标题。
/// [actions] 贴着屏幕底边，键盘弹出时贴着键盘。
class Screen extends StatefulWidget {
  const Screen({
    super.key,
    this.title = '',
    this.trailing,
    this.hero,
    required this.children,
    this.actions = const [],
    this.stacked = false,
    this.refresh,
    this.tail,
  });
  final String title;
  final Widget? trailing, hero;
  final List<Widget> children, actions;

  /// 接在 [children] 后面的 sliver，用于很长的列表。
  final Widget? tail;

  /// 底部的键上下排列，用于一主一次；否则并排平分。
  final bool stacked;
  final Future<void> Function()? refresh;

  @override
  State<Screen> createState() => _ScreenState();
}

class _ScreenState extends State<Screen> {
  final scroll = ScrollController();
  bool passed = false;
  double low = 0;

  @override
  void initState() {
    super.initState();
    scroll.addListener(() {
      final now = scroll.offset > 96;
      if (now != passed) setState(() => passed = now);
    });
  }

  @override
  void dispose() {
    scroll.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final s = context.skin;
    final media = MediaQuery.of(context);
    final keyboard = media.viewInsets.bottom;
    final hero = widget.hero;
    final bottom = math.max(media.viewPadding.bottom, 12.0);
    // 横屏弹出键盘后只剩一百多像素，固定在底部的键会盖住输入框，改为接在内容末尾。
    final inline = widget.actions.isNotEmpty && media.size.height - keyboard < 320;
    final fixed = widget.actions.isNotEmpty && !inline;
    final end = fixed ? low + 8 : bottom + 16;
    final bar = _Bar(
      title: widget.title,
      trailing: widget.trailing,
      over: hero != null,
      shown: hero == null || passed,
    );
    Widget body = CustomScrollView(
      controller: scroll,
      physics: const AlwaysScrollableScrollPhysics(),
      keyboardDismissBehavior: ScrollViewKeyboardDismissBehavior.onDrag,
      slivers: [
        if (hero != null) SliverToBoxAdapter(child: hero),
        SliverPadding(
          padding: EdgeInsets.fromLTRB(gutter, hero == null ? 2 : 0, gutter, widget.tail == null ? end : 0),
          sliver: SliverList.list(
            children: [
              ...widget.children,
              if (inline)
                Padding(
                  padding: const EdgeInsets.only(top: 18),
                  child: _Keys(widget.actions, stacked: widget.stacked),
                ),
            ],
          ),
        ),
        if (widget.tail case final tail?)
          SliverPadding(padding: EdgeInsets.fromLTRB(gutter, 0, gutter, end), sliver: tail),
      ],
    );
    if (widget.refresh case final refresh?) {
      body = RefreshIndicator(
        onRefresh: refresh,
        color: s.accentText,
        backgroundColor: s.overlay,
        edgeOffset: hero == null ? 0 : media.padding.top + 54,
        child: body,
      );
    }
    return PageBase(
      child: Padding(
        padding: EdgeInsets.only(bottom: keyboard),
        child: Stack(
          children: [
            Positioned.fill(
              child: hero == null
                  ? Column(
                      children: [
                        bar,
                        Expanded(child: body),
                      ],
                    )
                  : body,
            ),
            if (hero != null) Positioned(left: 0, right: 0, top: 0, child: bar),
            if (fixed)
              Positioned(
                left: 0,
                right: 0,
                bottom: 0,
                child: _Measure(
                  onHeight: (height) {
                    if (mounted && height != low) setState(() => low = height);
                  },
                  child: _Actions(
                    widget.actions,
                    stacked: widget.stacked,
                    bottom: keyboard > 0 ? 14 : bottom + 10,
                  ),
                ),
              ),
          ],
        ),
      ),
    );
  }
}

/// 页面底色、默认文字和状态栏图标的深浅。宽屏上内容居中，最宽 720。横屏时避开两侧的挖孔。
class PageBase extends StatelessWidget {
  const PageBase({super.key, required this.child, this.wide = false});
  final Widget child;

  /// 不限制内容宽度，用于控制台。
  final bool wide;
  @override
  Widget build(BuildContext context) {
    final s = context.skin;
    return AnnotatedRegion<SystemUiOverlayStyle>(
      value: (s.dark ? SystemUiOverlayStyle.light : SystemUiOverlayStyle.dark).copyWith(
        statusBarColor: const Color(0x00000000),
        systemNavigationBarColor: const Color(0x00000000),
        systemNavigationBarContrastEnforced: false,
      ),
      child: Material(
        color: s.bg,
        child: DefaultTextStyle(
          style: face(Scale.body, color: s.text),
          child: SafeArea(
            top: false,
            bottom: false,
            child: Center(
              child: ConstrainedBox(
                constraints: BoxConstraints(maxWidth: wide ? double.infinity : 720),
                child: child,
              ),
            ),
          ),
        ),
      ),
    );
  }
}

class _Bar extends StatelessWidget {
  const _Bar({required this.title, this.trailing, required this.over, required this.shown});
  final String title;
  final Widget? trailing;
  final bool over, shown;

  @override
  Widget build(BuildContext context) {
    final s = context.skin;
    final solid = over && shown;
    return AnimatedContainer(
      duration: context.still ? Duration.zero : const Duration(milliseconds: 180),
      decoration: BoxDecoration(
        color: solid ? s.bg : s.bg.withValues(alpha: 0),
        border: Border(bottom: BorderSide(color: solid ? s.border : s.border.withValues(alpha: 0))),
      ),
      padding: EdgeInsets.fromLTRB(8, MediaQuery.paddingOf(context).top + 5, 8, 5),
      child: Row(
        children: [
          IconKey('arrowLeft', context.w.actionBack, () => Navigator.maybePop(context)),
          const SizedBox(width: 4),
          Expanded(
            child: AnimatedOpacity(
              duration: context.still ? Duration.zero : const Duration(milliseconds: 180),
              opacity: shown ? 1 : 0,
              child: Semantics(
                header: true,
                child: Text(
                  title,
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: face(over ? Scale.head : Scale.title, color: s.text, weight: bold, height: 1.2),
                ),
              ),
            ),
          ),
          trailing ?? const SizedBox(width: 44, height: 44),
        ],
      ),
    );
  }
}

/// 根页面的内容区：标题栏随内容一起滚动，底部入口由外壳画。
class RootPage extends StatelessWidget {
  const RootPage({
    super.key,
    required this.head,
    this.trailing,
    required this.children,
    this.scroll,
    this.refresh,
  });
  final Widget head;
  final Widget? trailing;
  final List<Widget> children;
  final ScrollController? scroll;
  final Future<void> Function()? refresh;

  /// 文字标题。首页用字标代替。
  static Widget title(BuildContext context, String text) => Semantics(
    header: true,
    child: Text(
      text,
      style: face(Scale.step, color: context.skin.text, weight: bold, height: 1.2),
    ),
  );

  @override
  Widget build(BuildContext context) {
    final s = context.skin;
    final list = CustomScrollView(
      controller: scroll,
      physics: const AlwaysScrollableScrollPhysics(),
      slivers: [
        SliverPadding(
          padding: const EdgeInsets.fromLTRB(gutter, 2, gutter, 22),
          sliver: SliverList.list(children: children),
        ),
      ],
    );
    return Column(
      children: [
        Padding(
          padding: EdgeInsets.fromLTRB(gutter + 2, MediaQuery.paddingOf(context).top + 5, 8, 5),
          child: ConstrainedBox(
            constraints: const BoxConstraints(minHeight: 44),
            child: Row(
              children: [
                Expanded(
                  child: Align(alignment: Alignment.centerLeft, child: head),
                ),
                ?trailing,
              ],
            ),
          ),
        ),
        Expanded(
          child: refresh == null
              ? list
              : RefreshIndicator(
                  onRefresh: refresh!,
                  color: s.accentText,
                  backgroundColor: s.overlay,
                  child: list,
                ),
        ),
      ],
    );
  }
}

class _Actions extends StatelessWidget {
  const _Actions(this.items, {required this.stacked, required this.bottom});
  final List<Widget> items;
  final bool stacked;
  final double bottom;
  @override
  Widget build(BuildContext context) {
    final s = context.skin;
    return DecoratedBox(
      decoration: BoxDecoration(
        gradient: LinearGradient(
          begin: Alignment.topCenter,
          end: Alignment.bottomCenter,
          colors: [s.bg.withValues(alpha: 0), s.bg, s.bg],
          stops: const [0, .3, 1],
        ),
      ),
      child: Padding(
        padding: EdgeInsets.fromLTRB(gutter, 26, gutter, bottom),
        child: _Keys(items, stacked: stacked),
      ),
    );
  }
}

class _Keys extends StatelessWidget {
  const _Keys(this.items, {required this.stacked});
  final List<Widget> items;
  final bool stacked;
  @override
  Widget build(BuildContext context) => LayoutBuilder(
    builder: (context, box) {
      // 并排放不下整个词时上下排列，不把词拆开。
      final each = (box.maxWidth - 10 * (items.length - 1)) / items.length;
      final column =
          stacked ||
          items.length > 1 &&
              items.whereType<Pill>().any(
                (key) => textWidth(context, key.text, face(Scale.body, weight: bold)) + 66 > each,
              );
      return column
          ? Column(
              mainAxisSize: MainAxisSize.min,
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: [
                for (final (i, item) in items.indexed) ...[
                  if (i > 0) SizedBox(height: stacked ? 4 : 8),
                  item,
                ],
              ],
            )
          : Row(
              children: [
                for (final (i, item) in items.indexed) ...[
                  if (i > 0) const SizedBox(width: 10),
                  Expanded(child: item),
                ],
              ],
            );
    },
  );
}

/// 底部操作区的高度随文字大小变化，内容要留出同样的空。
class _Measure extends StatelessWidget {
  const _Measure({required this.onHeight, required this.child});
  final ValueChanged<double> onHeight;
  final Widget child;
  @override
  Widget build(BuildContext context) => LayoutBuilder(
    builder: (context, _) {
      WidgetsBinding.instance.addPostFrameCallback((_) {
        final box = context.mounted ? context.findRenderObject() : null;
        if (box is RenderBox && box.hasSize) onHeight(box.size.height);
      });
      return child;
    },
  );
}

/// 整页封面：76 的瓦片、名称、一行说明和状态。
class CoverHead extends StatelessWidget {
  const CoverHead({super.key, required this.tile, required this.title, required this.note, this.state});
  final Widget tile;
  final String title, note;
  final Widget? state;

  @override
  Widget build(BuildContext context) {
    final s = context.skin;
    return Padding(
      padding: EdgeInsets.fromLTRB(20, MediaQuery.paddingOf(context).top + 62, 20, 26),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Row(
            children: [
              tile,
              const SizedBox(width: 16),
              Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Semantics(
                      header: true,
                      child: Text(
                        title,
                        style: face(Scale.hero, color: s.text, weight: bold, height: 1.16),
                      ),
                    ),
                    const SizedBox(height: 5),
                    Text(note, style: face(Scale.sub, color: s.text)),
                  ],
                ),
              ),
            ],
          ),
          if (state != null) ...[
            const SizedBox(height: 18),
            DecoratedBox(
              decoration: ShapeDecoration(
                color: s.surface.withValues(alpha: .7),
                shape: const StadiumBorder(),
              ),
              child: Padding(padding: const EdgeInsets.fromLTRB(12, 7, 13, 7), child: state),
            ),
          ],
        ],
      ),
    );
  }
}

/// 一屏只做一件事的页面标题。
class StepTitle extends StatelessWidget {
  const StepTitle(this.title, {super.key, this.note, this.mono = false});
  final String title;
  final String? note;
  final bool mono;
  @override
  Widget build(BuildContext context) {
    final s = context.skin;
    return Padding(
      padding: const EdgeInsets.fromLTRB(4, 8, 4, 0),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Semantics(
            header: true,
            child: Text(
              title,
              style: face(Scale.step, color: s.text, weight: bold, height: 1.25),
            ),
          ),
          if (note != null)
            Padding(
              padding: const EdgeInsets.only(top: 8),
              child: Text(
                note!,
                style: face(Scale.sub, color: s.muted, mono: mono),
              ),
            ),
        ],
      ),
    );
  }
}
