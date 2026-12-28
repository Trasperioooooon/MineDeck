import 'package:flutter/widgets.dart';

import '../kit/controls.dart';
import '../kit/routes.dart';
import '../kit/screen.dart';
import '../kit/skin.dart';
import '../kit/surfaces.dart';
import '../parts.dart';

Future<void> openPower(BuildContext context) =>
    Navigator.of(context).push(SlideRoute<void>((_) => const PowerPage()));

/// 后台运行指引。系统设置打开后程序无法读回结果，是否完成由用户确认。
class PowerPage extends StatefulWidget {
  const PowerPage({super.key});

  @override
  State<PowerPage> createState() => _PowerState();
}

class _PowerState extends State<PowerPage> {
  bool alternate = false, visited = false, working = false;
  Object? failure;

  Future<void> _open() async {
    if (working) return;
    final host = context.fleet.local!;
    setState(() {
      working = true;
      failure = null;
    });
    try {
      // 重新打开前先把已确认清掉，返回后要重新确认，不能沿用上次的结果。
      if (host.confirmed) await host.confirmPower(false);
      if (!mounted) return;
      await host.openSettings();
      if (mounted) setState(() => visited = true);
    } catch (e) {
      if (mounted) {
        setState(() {
          failure = e;
          visited = true;
        });
      }
    } finally {
      if (mounted) setState(() => working = false);
    }
  }

  Future<void> _mark() async {
    if (working) return;
    setState(() => working = true);
    try {
      await context.fleet.local!.confirmPower(true);
      if (mounted) Navigator.of(context).pop();
    } catch (e) {
      if (mounted) await showIssue(context, e);
    } finally {
      if (mounted) setState(() => working = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final w = context.w;
    final host = context.fleet.local;
    if (host == null) return Screen(title: w.power, children: [Blank(w.hostErrorUnsupported)]);
    final vivo = host.vivo && !alternate;
    final steps = vivo
        ? [w.powerStep1, w.powerStep2, w.powerStep3]
        : [w.powerAnyStep1, w.powerAnyStep2, w.powerAnyStep3];
    final returned = visited || host.confirmed;
    final primary = returned ? _mark : _open;
    final secondary = returned ? _open : () => Navigator.of(context).pop();
    return Screen(
      stacked: true,
      actions: [
        Pill(
          returned ? w.powerDone : w.powerOpen,
          tone: Tone.solid,
          big: true,
          busy: working,
          onTap: working ? null : primary,
        ),
        Pill(
          returned ? w.powerReopen : w.powerLater,
          tone: Tone.text,
          big: true,
          onTap: working ? null : secondary,
        ),
      ],
      children: [
        StepTitle(w.power, note: w.powerNote),
        const SizedBox(height: 14),
        Rows([for (final (i, step) in steps.indexed) Line(step, letter: '${i + 1}')]),
        if (host.vivo)
          Padding(
            padding: const EdgeInsets.only(top: 6),
            child: Center(
              child: Tap(
                onTap: () => setState(() => alternate = !alternate),
                shape: Corner.shape(Corner.tile),
                child: Padding(
                  padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 8),
                  child: Text(
                    alternate ? w.powerVivo : w.powerOther,
                    style: face(Scale.sub, color: context.skin.accentText, weight: medium),
                  ),
                ),
              ),
            ),
          ),
        if (failure != null)
          Padding(padding: const EdgeInsets.only(top: 12), child: Notice(issueText(w, failure!))),
        if (returned) Footnote(w.powerConfirm),
        Footnote(host.notifies ? w.worldSwipe : w.worldSwipeQuiet),
      ],
    );
  }
}
