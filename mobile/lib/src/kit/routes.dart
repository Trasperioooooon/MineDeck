import 'package:flutter/cupertino.dart' show CupertinoPageTransition, CupertinoRouteTransitionMixin;
import 'package:flutter/widgets.dart';

import 'skin.dart';

/// 整页推入。从左边缘右滑时页面跟着手指走，安卓的系统返回照常。
class SlideRoute<T> extends PageRoute<T> with CupertinoRouteTransitionMixin<T> {
  SlideRoute(this.builder, {super.settings});
  final WidgetBuilder builder;
  @override
  Widget buildContent(BuildContext context) => builder(context);
  @override
  bool get maintainState => true;
  @override
  String? get title => null;
  @override
  Duration get transitionDuration => const Duration(milliseconds: 400);
  @override
  Duration get reverseTransitionDuration => const Duration(milliseconds: 320);
}

/// 封面条展开成整页。[from] 是封面条在屏幕上的位置，返回时与其他页面一样向右滑出。
class ExpandRoute<T> extends SlideRoute<T> {
  ExpandRoute(super.builder, {required this.from});
  final Rect? from;

  /// 展开已经结束。右滑返回时框架直接改动画进度，状态仍是 forward，要靠它区分入场和返回。
  bool _entered = false;

  @override
  TickerFuture didPush() => super.didPush()..whenCompleteOrCancel(() => _entered = true);

  // 展开时下面的页面不动，返回时才跟着滑回来。
  @override
  DelegatedTransitionBuilder? get delegatedTransition => _under;
  Widget? _under(
    BuildContext context,
    Animation<double> animation,
    Animation<double> secondaryAnimation,
    bool allowSnapshotting,
    Widget? child,
  ) => !_entered && secondaryAnimation.status == AnimationStatus.forward
      ? child
      : CupertinoPageTransition.delegatedTransition(
          context,
          animation,
          secondaryAnimation,
          allowSnapshotting,
          child,
        );

  @override
  Widget buildTransitions(
    BuildContext context,
    Animation<double> animation,
    Animation<double> secondaryAnimation,
    Widget child,
  ) {
    final start = from;
    if (start == null || _entered || animation.status != AnimationStatus.forward) {
      return super.buildTransitions(context, animation, secondaryAnimation, child);
    }
    return AnimatedBuilder(
      animation: animation,
      child: child,
      builder: (context, child) {
        final t = Curves.easeOutCubic.transform(animation.value);
        return Opacity(
          opacity: (.4 + t * 1.8).clamp(0, 1),
          child: ClipPath(clipper: _Grow(start, t), child: child),
        );
      },
    );
  }
}

class _Grow extends CustomClipper<Path> {
  _Grow(this.from, this.t);
  final Rect from;
  final double t;
  @override
  Path getClip(Size size) => Path()
    ..addRSuperellipse(
      RSuperellipse.fromRectAndRadius(
        Rect.lerp(from, Offset.zero & size, t)!,
        Radius.circular(Corner.radius(Corner.cover).topLeft.x * (1 - t)),
      ),
    );
  @override
  bool shouldReclip(_Grow old) => old.t != t || old.from != from;
}

/// 从底部升起，用于占满整屏的控制台和扫码。
class RiseRoute<T> extends PageRouteBuilder<T> {
  RiseRoute(WidgetBuilder builder)
    : super(
        pageBuilder: (context, _, _) => builder(context),
        transitionDuration: const Duration(milliseconds: 340),
        reverseTransitionDuration: const Duration(milliseconds: 260),
        transitionsBuilder: (context, animation, _, child) => SlideTransition(
          position: animation
              .drive(CurveTween(curve: Curves.easeOutCubic))
              .drive(Tween(begin: const Offset(0, 1), end: Offset.zero)),
          child: child,
        ),
      );
}

/// 控件在屏幕上的位置，供封面展开时取起点。
Rect? placeOf(BuildContext context) {
  final box = context.findRenderObject();
  return box is RenderBox && box.hasSize ? box.localToGlobal(Offset.zero) & box.size : null;
}
