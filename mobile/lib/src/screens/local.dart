import 'dart:async';

import 'package:flutter/widgets.dart';

import '../bridge.dart';
import '../kit/controls.dart';
import '../kit/ico.dart';
import '../kit/routes.dart';
import '../kit/screen.dart';
import '../kit/sheet.dart';
import '../kit/skin.dart';
import '../kit/surfaces.dart';
import '../local_host.dart';
import '../parts.dart';
import 'power.dart';
import 'server.dart';

/// 「用这台手机开服」。已经创建过时直接打开那台服务器。
Future<void> openLocalSetup(BuildContext context) async {
  final phone = context.fleet.phone;
  if (phone != null) return openServer(context, phone, phone.servers.single.name);
  if (context.fleet.canCreate) await Navigator.of(context).push(SlideRoute<void>((_) => const SetupPage()));
}

class SetupPage extends StatefulWidget {
  const SetupPage({super.key});
  @override
  State<SetupPage> createState() => _SetupState();
}

class _SetupState extends State<SetupPage> {
  bool agreed = false, sending = false, nag = false;
  late int memory = context.fleet.local!.heap;

  Future<void> _create() async {
    final host = context.fleet.local!;
    if (sending) return;
    if (!agreed) return setState(() => nag = true);
    setState(() => sending = true);
    // 等待期间已经返回的，不再把用户带回来。
    bool here() => mounted && ModalRoute.of(context)?.isCurrent == true;
    try {
      await host.create(context.w.localName, memory, agreed: agreed);
      if (!mounted || !here()) return;
      await Navigator.of(
        context,
      ).pushAndRemoveUntil(SlideRoute<void>((_) => const MakingPage()), (route) => route.isFirst);
    } catch (e) {
      if (!mounted || !here()) return;
      // 服务器已经建好，只是没有启动起来。留在这里不能再建一次，改到服务器页重试。
      final phone = context.fleet.phone;
      final nav = Navigator.of(context);
      if (phone != null) {
        unawaited(
          nav.pushAndRemoveUntil(
            SlideRoute<void>((_) => ServerPage(phone, phone.servers.single.name)),
            (route) => route.isFirst,
          ),
        );
      }
      await showIssue(nav.context, e);
    } finally {
      if (mounted) setState(() => sending = false);
    }
  }

  Future<void> _terms() async {
    try {
      await context.fleet.local!.terms();
    } catch (e) {
      if (mounted) await showIssue(context, e);
    }
  }

  @override
  Widget build(BuildContext context) {
    final s = context.skin;
    final w = context.w;
    final host = context.fleet.local!;
    return Screen(
      refresh: host.refresh,
      actions: [
        Pill(
          w.localCreate,
          icon: 'play',
          tone: Tone.solid,
          big: true,
          busy: sending,
          onTap: host.wifi ? _create : null,
        ),
      ],
      children: [
        StepTitle(w.localTitle, note: w.localDownload),
        const SizedBox(height: 4),
        Cap(w.localMemory),
        MemoryGrid(host.heaps, memory, sending ? null : (gb) => setState(() => memory = gb)),
        const SizedBox(height: 14),
        if (!host.wifi) ...[
          Notice(
            w.hostErrorWifi,
            action: Pill(w.localWifiCheck, icon: 'refresh', onTap: host.refresh),
          ),
          const SizedBox(height: 12),
        ],
        Rows([
          Line(w.localVersion, icon: 'package', value: '${host.version} · Java 21'),
          Line(w.localScope, icon: 'wifi', value: w.localScopeNote),
          Line(
            w.power,
            icon: 'bolt',
            value: host.confirmed ? w.powerDone : null,
            onTap: () => openPower(context),
          ),
        ]),
        const SizedBox(height: 12),
        Container(
          foregroundDecoration: nag
              ? ShapeDecoration(
                  shape: Corner.shape(Corner.list, side: BorderSide(color: s.danger, width: 2)),
                )
              : null,
          child: Rows([
            Row(
              children: [
                // 点文字打开协议原文，开关表示同意，两者分开。
                Expanded(
                  child: Tap(
                    onTap: _terms,
                    shape: Corner.shape(Corner.cover),
                    child: Padding(
                      padding: const EdgeInsets.fromLTRB(8, 9, 8, 9),
                      child: Row(
                        children: [
                          Plate(
                            size: 40,
                            curve: Corner.icon,
                            color: s.well,
                            child: Ico('doc', color: s.muted),
                          ),
                          const SizedBox(width: 13),
                          Flexible(
                            child: Text(
                              w.localEula,
                              style: face(Scale.body, color: s.accentText, weight: medium),
                            ),
                          ),
                          const SizedBox(width: 7),
                          Ico('share', size: 15, color: s.accentText),
                        ],
                      ),
                    ),
                  ),
                ),
                Tap(
                  label: w.localEula,
                  toggled: agreed,
                  shape: Corner.shape(Corner.cover),
                  onTap: sending
                      ? null
                      : () => setState(() {
                          agreed = !agreed;
                          nag = false;
                        }),
                  child: Padding(
                    padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 14),
                    child: Switcher(agreed),
                  ),
                ),
              ],
            ),
          ]),
        ),
        if (nag)
          Padding(
            padding: const EdgeInsets.fromLTRB(6, 10, 6, 0),
            child: Semantics(
              liveRegion: true,
              child: Text(w.localEulaNeeded, style: face(Scale.small, color: s.dangerText)),
            ),
          ),
      ],
    );
  }
}

/// 内存档位，每行三个。只有一档时直接显示，不能改。
class MemoryGrid extends StatelessWidget {
  const MemoryGrid(this.options, this.value, this.onPick, {super.key});
  final List<int> options;
  final int value;
  final ValueChanged<int>? onPick;

  @override
  Widget build(BuildContext context) {
    final s = context.skin;
    final pick = options.length > 1 ? onPick : null;
    return LayoutBuilder(
      builder: (context, box) => Wrap(
        spacing: 8,
        runSpacing: 8,
        children: [
          for (final gb in options)
            SizedBox(
              width: ((box.maxWidth - 16) / 3).floorToDouble(),
              child: Tap(
                onTap: pick == null ? null : () => pick(gb),
                selected: gb == value,
                shape: Corner.shape(Corner.cover),
                child: Container(
                  constraints: const BoxConstraints(minHeight: 54),
                  alignment: Alignment.center,
                  padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 12),
                  decoration: ShapeDecoration(
                    color: gb == value ? Color.alphaBlend(s.accentSubtle, s.surface) : s.surface,
                    shape: Corner.shape(
                      Corner.cover,
                      side: gb == value ? BorderSide(color: s.accent, width: 2) : BorderSide.none,
                    ),
                    shadows: gb == value ? null : s.low,
                  ),
                  child: FittedBox(
                    fit: BoxFit.scaleDown,
                    child: Text(
                      '$gb GB',
                      style: face(
                        19,
                        color: gb == value ? s.accentText : s.text,
                        weight: bold,
                        mono: true,
                        height: 1.2,
                      ),
                    ),
                  ),
                ),
              ),
            ),
        ],
      ),
    );
  }
}

/// 停止时调整内存上限，下次启动生效。
Future<void> pickMemory(BuildContext context, LocalHost host) async {
  final gb = await showSheet<int>(
    context,
    (sheet) => SheetBody(
      title: sheet.w.localMemory,
      children: [
        const SizedBox(height: 14),
        MemoryGrid(host.heaps, host.heap, (gb) => Navigator.pop(sheet, gb)),
        const SizedBox(height: 6),
      ],
    ),
  );
  if (gb == null || gb == host.heap || !context.mounted) return;
  try {
    await host.setMemory(gb);
  } catch (e) {
    if (context.mounted) await showIssue(context, e);
  }
}

/// 准备和下载期间还没有玩家，取消不用再确认。返回是否已经受理。
Future<bool> cancelStart(BuildContext context) async {
  try {
    await context.fleet.local!.perform('stop');
    return true;
  } on DeckError catch (e) {
    if (context.mounted) await showIssue(context, e);
    return false;
  }
}

/// 首次开服的进度。就绪或失败后换成服务器页，由那里显示地址或原因。
class MakingPage extends StatefulWidget {
  const MakingPage({super.key});
  @override
  State<MakingPage> createState() => _MakingState();
}

class _MakingState extends State<MakingPage> {
  bool left = false, cancelled = false;

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    final phone = context.fleet.phone;
    final host = context.fleet.local!;
    // 上面还有弹层时先不换页，等它关闭后再看。
    final here = ModalRoute.of(context)?.isCurrent == true;
    if (left || !here || phone == null || !host.running && !host.stopped) return;
    left = true;
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (!mounted || ModalRoute.of(context)?.isCurrent != true) {
        left = false;
        return;
      }
      final nav = Navigator.of(context);
      if (cancelled) return nav.popUntil((route) => route.isFirst);
      nav.pushReplacement(SlideRoute<void>((_) => ServerPage(phone, host.name)));
    });
  }

  @override
  Widget build(BuildContext context) {
    final w = context.w;
    final host = context.fleet.local!;
    final stopping = host.phase == 'stopping';
    return Screen(
      actions: [
        Pill(
          stopping ? w.stateStopping : w.actionCancel,
          big: true,
          onTap: stopping || host.busy
              ? null
              : () async {
                  cancelled = true;
                  if (!await cancelStart(context)) cancelled = false;
                },
        ),
      ],
      children: [
        StepTitle(stopping ? w.stateStopping : w.stateStarting),
        const SizedBox(height: 26),
        StartSteps(host),
      ],
    );
  }
}
