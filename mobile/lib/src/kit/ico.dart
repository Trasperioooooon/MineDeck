import 'package:flutter/widgets.dart';

import 'icon_shapes.dart';

final _cache = <String, List<(String, Path)>>{};

List<(String, Path)> _shapes(String name) =>
    _cache[name] ??= [for (final (kind, data) in iconShapes[name]!) (kind, _parse(data))];

Path _parse(String data) {
  final path = Path();
  for (final m in RegExp(r'([MLCZ])([^MLCZ]*)').allMatches(data)) {
    final v = [for (final n in RegExp(r'-?[\d.]+').allMatches(m[2]!)) double.parse(n[0]!)];
    switch (m[1]) {
      case 'M':
        path.moveTo(v[0], v[1]);
      case 'L':
        path.lineTo(v[0], v[1]);
      case 'C':
        path.cubicTo(v[0], v[1], v[2], v[3], v[4], v[5]);
      case 'Z':
        path.close();
    }
  }
  return path;
}

/// 与程序界面同一套图标：16 × 16 网格，描边 1.3，圆角端点。
class Ico extends StatelessWidget {
  const Ico(this.name, {super.key, this.size = 20, this.color});
  final String name;
  final double size;
  final Color? color;

  @override
  Widget build(BuildContext context) => CustomPaint(
    size: Size.square(size),
    painter: _IcoPainter(name, color ?? DefaultTextStyle.of(context).style.color!),
  );
}

class _IcoPainter extends CustomPainter {
  _IcoPainter(this.name, this.color);
  final String name;
  final Color color;

  @override
  void paint(Canvas canvas, Size size) {
    canvas.scale(size.width / 16);
    for (final (kind, path) in _shapes(name)) {
      canvas.drawPath(
        path,
        Paint()
          ..color = color
          ..style = kind == 'f' ? PaintingStyle.fill : PaintingStyle.stroke
          ..strokeWidth = kind == 'd' ? 1.8 : 1.3
          ..strokeCap = StrokeCap.round
          ..strokeJoin = StrokeJoin.round,
      );
    }
  }

  @override
  bool shouldRepaint(_IcoPainter old) => old.name != name || old.color != color;
}
