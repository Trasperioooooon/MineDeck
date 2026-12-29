part of 'connect.dart';

Future<bool> _verify(BuildContext context, String fingerprint, {String? previous}) async {
  if (!_current(context)) return false;
  final agreed = await Navigator.of(context).push(SlideRoute<bool>((_) => _Verify(fingerprint, previous)));
  return agreed == true;
}

class _Verify extends StatelessWidget {
  const _Verify(this.fingerprint, this.previous);
  final String fingerprint;
  final String? previous;

  @override
  Widget build(BuildContext context) {
    final w = context.w;
    final changed = previous != null;
    return Screen(
      stacked: true,
      actions: [
        Pill(
          changed ? w.verifyTrust : w.verifySame,
          icon: 'check',
          big: true,
          tone: changed ? Tone.plain : Tone.solid,
          onTap: () {
            if (_current(context)) Navigator.pop(context, true);
          },
        ),
        Pill(w.verifyDiffers, tone: Tone.text, onTap: () => Navigator.popUntil(context, (r) => r.isFirst)),
      ],
      children: [
        if (previous case final old?) ...[
          StepTitle(w.verifyChanged),
          const SizedBox(height: 16),
          Notice(w.verifyChangedNote),
          Cap(w.verifyNew),
          _Fingerprint(fingerprint, warning: true),
          Cap(w.verifyOld),
          _Fingerprint(old),
        ] else ...[
          StepTitle(w.verifyTitle, note: w.verifyNote),
          const SizedBox(height: 20),
          _Fingerprint(fingerprint),
        ],
      ],
    );
  }
}

class _Fingerprint extends StatelessWidget {
  const _Fingerprint(this.value, {this.warning = false});
  final String value;
  final bool warning;
  static const _prefix = 'SHA256:';

  @override
  Widget build(BuildContext context) {
    final s = context.skin;
    // SSH 的形如「ssh-ed25519 SHA256:…」，摘要是区分大小写的 Base64，原样显示。
    // 只对证书的十六进制统一大写、去掉分隔符。
    final at = value.indexOf(_prefix);
    final ssh = at >= 0;
    final split = at + _prefix.length;
    final text = ssh ? value.substring(split) : value.replaceAll(RegExp(r'[:\s-]'), '').toUpperCase();
    final color = warning ? s.warningText : s.text;
    final style = face(15, color: color, mono: true, weight: bold, height: 1);
    return Semantics(
      container: true,
      excludeSemantics: true,
      label: ssh ? value : text,
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          if (ssh)
            Padding(
              padding: const EdgeInsets.only(left: 4, bottom: 8),
              child: Text(value.substring(0, split), style: style.copyWith(height: 1.3)),
            ),
          for (var row = 0; row < text.length; row += 16)
            Padding(
              padding: EdgeInsets.only(top: row == 0 ? 0 : 7),
              child: Row(
                children: [
                  for (var i = row; i < row + 16; i += 4) ...[
                    if (i != row) const SizedBox(width: 7),
                    Expanded(
                      child: i >= text.length
                          ? const SizedBox.shrink()
                          : Container(
                              alignment: Alignment.center,
                              constraints: const BoxConstraints(minHeight: 46),
                              padding: const EdgeInsets.all(4),
                              decoration: ShapeDecoration(
                                color: warning ? s.warningSubtle : s.surface,
                                shape: Corner.shape(13),
                              ),
                              child: FittedBox(
                                fit: BoxFit.scaleDown,
                                child: Text(text.substring(i, math.min(text.length, i + 4)), style: style),
                              ),
                            ),
                    ),
                  ],
                ],
              ),
            ),
        ],
      ),
    );
  }
}
