import 'package:flutter/cupertino.dart';

import 'skin.dart';

/// 按草图的 72 点网格绘制。镂空跟随当前面板颜色，避免在深色和高对比配色中出现白边。
enum HostSymbol { power, archive, success }

class HostIllustration extends CustomPainter {
  HostIllustration(this.symbol, Skin skin) : ink = skin.accent, paper = skin.surface;
  final HostSymbol symbol;
  final Color ink, paper;

  Paint get fill => Paint()..color = ink;
  Paint line(double width) => fill
    ..strokeCap = StrokeCap.round
    ..strokeJoin = StrokeJoin.round
    ..strokeWidth = width
    ..style = PaintingStyle.stroke;

  @override
  void paint(Canvas canvas, Size size) {
    canvas.save();
    canvas.scale(size.width / 72, size.height / 72);
    switch (symbol) {
      case HostSymbol.power:
        _power(canvas);
      case HostSymbol.archive:
        _archive(canvas);
      case HostSymbol.success:
        const center = Offset(36, 36);
        canvas.drawCircle(center, 31, fill..color = ink.withValues(alpha: .12));
        canvas.drawCircle(center, 24, fill);
        canvas.drawPath(
          Path()
            ..moveTo(24, 36)
            ..lineTo(32, 44)
            ..lineTo(48, 27),
          line(4)..color = paper,
        );
    }
    canvas.restore();
  }

  void _power(Canvas canvas) {
    canvas.drawRRect(
      RRect.fromRectAndRadius(const Rect.fromLTWH(8, 19, 53, 34), const Radius.circular(10)),
      line(3.3),
    );
    canvas.drawPath(
      Path()
        ..moveTo(66, 31)
        ..quadraticBezierTo(70, 36, 66, 41),
      line(3.3),
    );
    canvas.drawRRect(
      RRect.fromRectAndRadius(const Rect.fromLTWH(13, 24, 43, 24), const Radius.circular(6)),
      fill..color = ink.withValues(alpha: .19),
    );
    final bolt = Path()
      ..moveTo(40, 10)
      ..cubicTo(41, 9, 43, 10, 42.6, 11.4)
      ..lineTo(38, 31)
      ..lineTo(47, 31)
      ..quadraticBezierTo(49.2, 31, 48, 33.3)
      ..lineTo(29, 61)
      ..cubicTo(27.8, 62.5, 26, 61.5, 26.3, 59.7)
      ..lineTo(31, 40)
      ..lineTo(22, 40)
      ..quadraticBezierTo(19.7, 40, 20.8, 37.7)
      ..close();
    canvas.drawPath(bolt, fill);
    canvas.drawPath(bolt, line(2.5)..color = paper);
  }

  void _archive(Canvas canvas) {
    final back = Path()
      ..moveTo(5, 23)
      ..quadraticBezierTo(5, 16, 12, 16)
      ..lineTo(26, 16)
      ..quadraticBezierTo(29, 16, 31, 19)
      ..lineTo(35, 23)
      ..lineTo(58, 23)
      ..quadraticBezierTo(66, 23, 66, 31)
      ..lineTo(66, 54)
      ..lineTo(5, 54)
      ..close();
    canvas.drawPath(back, fill..color = ink.withValues(alpha: .32));
    canvas.save();
    canvas.translate(41, 35);
    canvas.rotate(.12217);
    canvas.translate(-41, -35);
    final page = Path()
      ..moveTo(22, 13)
      ..quadraticBezierTo(22, 7, 28, 7)
      ..lineTo(47, 7)
      ..lineTo(58, 18)
      ..lineTo(58, 49)
      ..lineTo(22, 49)
      ..close();
    canvas.drawPath(page, Paint()..color = paper);
    canvas.drawPath(page, line(2.5));
    canvas.drawPath(
      Path()
        ..moveTo(47, 8)
        ..lineTo(47, 18)
        ..lineTo(57, 18),
      line(2.5),
    );
    for (int i = 0; i < 5; i++) {
      canvas.drawRect(Rect.fromLTWH(i.isEven ? 34 : 38, 8 + i * 4.0, 4, 4), fill);
    }
    canvas.restore();
    canvas.drawRRect(
      RRect.fromRectAndRadius(const Rect.fromLTWH(5, 29, 62, 34), const Radius.circular(7)),
      fill,
    );
    canvas.drawPath(
      Path()
        ..moveTo(36, 36)
        ..lineTo(36, 54)
        ..moveTo(29, 47)
        ..lineTo(36, 54)
        ..lineTo(43, 47),
      line(3.5)..color = paper,
    );
  }

  @override
  bool shouldRepaint(HostIllustration oldDelegate) =>
      oldDelegate.symbol != symbol || oldDelegate.ink != ink || oldDelegate.paper != paper;
}
