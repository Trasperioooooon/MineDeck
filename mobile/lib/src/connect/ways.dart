part of 'connect.dart';

enum _Way {
  local,
  lan,
  cloud;

  Future<void> open(BuildContext context) => switch (this) {
    _Way.local => openLocalSetup(context),
    _Way.lan => _push(context, const _Scan()),
    _Way.cloud => _push(context, const _Methods()),
  };
}

/// 弹层用返回值传递选择，首次使用页直接打开对应流程。
class Ways extends StatelessWidget {
  const Ways({super.key}) : _inSheet = false;
  const Ways._sheet() : _inSheet = true;
  final bool _inSheet;

  @override
  Widget build(BuildContext context) {
    final w = context.w;
    void select(_Way way) {
      if (!_current(context)) return;
      if (_inSheet) {
        Navigator.pop(context, way);
      } else {
        way.open(context);
      }
    }

    return Column(
      mainAxisSize: MainAxisSize.min,
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        if (context.fleet.canCreate)
          _Pick('phone', w.hostThisPhone, w.hostThisPhoneNote, () => select(_Way.local)),
        _Pick('monitor', w.hostLan, w.hostLanNote, () => select(_Way.lan)),
        _Pick('cloud', w.hostCloud, w.hostCloudNote, () => select(_Way.cloud)),
      ],
    );
  }
}

class _Methods extends StatelessWidget {
  const _Methods({this.existing});
  final Machine? existing;

  @override
  Widget build(BuildContext context) {
    final w = context.w;
    void choose(Access mode) {
      if (existing?.profile.mode == mode) {
        Navigator.pop(context);
      } else {
        _push(context, _Address(mode, existing: existing));
      }
    }

    return Screen(
      children: [
        StepTitle(w.connectMethod),
        if (existing != null) _Pick('monitor', w.hostLan, w.hostLanNote, () => choose(Access.lan)),
        _Pick('globe', w.methodHttps, w.methodHttpsNote, () => choose(Access.https)),
        _Pick('key', w.methodSsh, w.methodSshNote, () => choose(Access.ssh)),
      ],
    );
  }
}

class _Pick extends StatelessWidget {
  const _Pick(this.icon, this.title, this.note, this.select);
  final String icon, title, note;
  final VoidCallback select;

  @override
  Widget build(BuildContext context) {
    final s = context.skin;
    return Padding(
      padding: const EdgeInsets.only(top: 12),
      child: Tap(
        onTap: select,
        shape: Corner.shape(Corner.list),
        child: Panel(
          padding: const EdgeInsets.all(14),
          child: Row(
            children: [
              Plate(
                size: 48,
                curve: Corner.tile,
                color: s.accentSubtle,
                child: Ico(icon, color: s.accentText, size: 24),
              ),
              const SizedBox(width: 14),
              Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Text(
                      title,
                      style: face(Scale.head, weight: bold, color: s.text),
                    ),
                    const SizedBox(height: 1),
                    Text(note, style: face(Scale.small, color: s.muted)),
                  ],
                ),
              ),
              const SizedBox(width: 14),
              Ico('chevronRight', size: 15, color: s.faint),
            ],
          ),
        ),
      ),
    );
  }
}
