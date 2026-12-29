part of 'connect.dart';

class _AuthOptions extends StatelessWidget {
  const _AuthOptions(this.keyAuth, this.select);
  final bool keyAuth;
  final ValueChanged<bool>? select;

  @override
  Widget build(BuildContext context) {
    final s = context.skin;
    Widget option(bool key, String label) {
      final chosen = key == keyAuth;
      return Expanded(
        child: Tap(
          selected: chosen,
          onTap: select == null ? null : () => select!(key),
          shape: Corner.shape(Corner.cover),
          child: Container(
            constraints: const BoxConstraints(minHeight: 54),
            padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 12),
            alignment: Alignment.center,
            decoration: ShapeDecoration(
              color: chosen ? Color.alphaBlend(s.accentSubtle, s.surface) : s.surface,
              shape: Corner.shape(
                Corner.cover,
                side: chosen ? BorderSide(color: s.accent, width: 2) : BorderSide.none,
              ),
              shadows: chosen ? null : s.low,
            ),
            child: Text(
              label,
              textAlign: TextAlign.center,
              style: face(15, color: chosen ? s.accentText : s.text, weight: bold, height: 1.2),
            ),
          ),
        ),
      );
    }

    return Padding(
      padding: const EdgeInsets.only(top: 18),
      child: Row(
        children: [
          option(false, context.w.sshPassword),
          const SizedBox(width: 8),
          option(true, context.w.sshKeyFile),
        ],
      ),
    );
  }
}
