part of 'connect.dart';

class _Scan extends StatefulWidget {
  const _Scan();

  @override
  State<_Scan> createState() => _ScanState();
}

class _ScanState extends State<_Scan> {
  bool leaving = false, invalid = false;

  void _detect(BarcodeCapture capture) {
    if (!mounted || leaving || !_current(context) || !context.live) return;
    for (final barcode in capture.barcodes) {
      if (barcode.format != BarcodeFormat.qrCode) continue;
      try {
        final address = parseAddress(Access.lan, barcode.rawValue ?? '', scanned: true);
        final profile = Profile(id: newId(), name: '', mode: Access.lan, address: address);
        _open(_Auth(profile));
        return;
      } on DeckError {
        // 保持一条提示，不留存二维码里的原文，也不随视频帧反复播报。
        if (!invalid) setState(() => invalid = true);
      }
    }
  }

  Future<void> _open(Widget page) async {
    if (leaving || !_current(context)) return;
    setState(() => leaving = true);
    await _push(context, page);
    if (mounted && _current(context)) {
      setState(() {
        invalid = false;
        leaving = false;
      });
    }
  }

  @override
  Widget build(BuildContext context) {
    final w = context.w;
    final s = context.skin.terminal;
    final camera = !leaving && ModalRoute.isCurrentOf(context) == true && context.live;
    // 取景页的关闭键和底部操作叠在实时预览上，保持深色，不随应用主题切换。
    return SkinScope(
      skin: s,
      child: AnnotatedRegion<SystemUiOverlayStyle>(
        value: SystemUiOverlayStyle.light,
        child: DefaultTextStyle(
          style: face(Scale.body, color: s.text),
          child: ColoredBox(
            color: s.bg,
            child: Stack(
              fit: StackFit.expand,
              children: [
                if (camera)
                  MobileScanner(
                    tapToFocus: true,
                    onDetect: _detect,
                    errorBuilder: (context, _) => Align(
                      alignment: const Alignment(0, -.3),
                      child: Padding(
                        padding: const EdgeInsets.symmetric(horizontal: 32),
                        child: Text(
                          w.errorCamera,
                          textAlign: TextAlign.center,
                          style: face(Scale.body, color: s.text),
                        ),
                      ),
                    ),
                    overlayBuilder: (_, _) => IgnorePointer(child: _Finder(context.skin.accent)),
                    // 相机启动要一两秒，先把取景框画出来。
                    placeholderBuilder: (_) => _Finder(context.skin.accent),
                  ),
                SafeArea(
                  bottom: false,
                  child: Align(
                    alignment: Alignment.topCenter,
                    child: Container(
                      color: s.veil,
                      padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 5),
                      child: Row(
                        children: [
                          IconKey('x', w.actionClose, () => Navigator.maybePop(context)),
                          const SizedBox(width: 4),
                          Expanded(
                            child: Semantics(
                              header: true,
                              child: Text(
                                w.scanTitle,
                                style: face(Scale.title, weight: bold, color: s.text),
                              ),
                            ),
                          ),
                        ],
                      ),
                    ),
                  ),
                ),
                Align(
                  alignment: Alignment.bottomCenter,
                  child: DecoratedBox(
                    decoration: BoxDecoration(
                      gradient: LinearGradient(
                        begin: Alignment.topCenter,
                        end: Alignment.bottomCenter,
                        colors: [s.bg.withValues(alpha: 0), s.bg.withValues(alpha: .9), s.bg],
                        stops: const [0, .4, 1],
                      ),
                    ),
                    child: SafeArea(
                      top: false,
                      minimum: const EdgeInsets.fromLTRB(gutter, 40, gutter, 16),
                      child: Column(
                        mainAxisSize: MainAxisSize.min,
                        children: [
                          Semantics(
                            liveRegion: true,
                            child: Text(
                              invalid ? w.errorBadAddress : w.scanHint,
                              textAlign: TextAlign.center,
                              style: face(Scale.body, color: invalid ? s.warningText : s.text),
                            ),
                          ),
                          const SizedBox(height: 16),
                          Pill(
                            w.scanManual,
                            icon: 'pencil',
                            big: true,
                            onTap: () => _open(const _Address(Access.lan)),
                          ),
                        ],
                      ),
                    ),
                  ),
                ),
              ],
            ),
          ),
        ),
      ),
    );
  }
}

class _Finder extends StatelessWidget {
  const _Finder(this.color);
  final Color color;

  @override
  Widget build(BuildContext context) {
    final stroke = BorderSide(color: color, width: 6);
    return Align(
      alignment: const Alignment(0, -.3),
      child: SizedBox.square(
        dimension: 232,
        child: Stack(
          children: [
            for (final corner in [
              Alignment.topLeft,
              Alignment.topRight,
              Alignment.bottomLeft,
              Alignment.bottomRight,
            ])
              Align(
                alignment: corner,
                child: Container(
                  width: 42,
                  height: 42,
                  decoration: BoxDecoration(
                    border: Border(
                      top: corner.y < 0 ? stroke : BorderSide.none,
                      bottom: corner.y > 0 ? stroke : BorderSide.none,
                      left: corner.x < 0 ? stroke : BorderSide.none,
                      right: corner.x > 0 ? stroke : BorderSide.none,
                    ),
                  ),
                ),
              ),
          ],
        ),
      ),
    );
  }
}
