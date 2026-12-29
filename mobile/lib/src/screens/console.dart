import 'dart:async';

import 'package:flutter/material.dart' show SelectionArea;
import 'package:flutter/services.dart';
import 'package:flutter/widgets.dart';

import '../fleet.dart';
import '../kit/controls.dart';
import '../kit/routes.dart';
import '../kit/screen.dart';
import '../kit/skin.dart';
import '../log.dart';
import '../models.dart';
import '../parts.dart';

Future<void> openConsole(BuildContext context, Machine m, String name) =>
    Navigator.of(context).push(RiseRoute<void>((_) => ConsolePage(m, name)));

/// 点一下填入输入框，不直接发送。末尾带空格的需要接着输入。
const _common = ['list', 'save-all', 'say ', 'time set day', 'weather clear'];

/// 控制台占满整屏，恒用终端配色。目标服务器一直显示在顶部，发送命令不再逐条确认。
class ConsolePage extends StatefulWidget {
  const ConsolePage(this.host, this.name, {super.key});
  final Machine host;
  final String name;
  @override
  State<ConsolePage> createState() => _ConsoleState();
}

class _ConsoleState extends State<ConsolePage> {
  late final TextEditingController input;
  final focus = FocusNode();
  final scroll = ScrollController();
  LogFeed? feed;
  int replays = 0, generation = 0;
  bool follow = true, settling = false, sending = false;

  Machine get host => widget.host;

  @override
  void initState() {
    super.initState();
    input = TextEditingController(text: host.drafts[widget.name]);
    // 离开控制台后草稿还在，直到发送或断开连接。
    input.addListener(() {
      if (input.text.isEmpty) {
        host.drafts.remove(widget.name);
      } else {
        host.drafts[widget.name] = input.text;
      }
    });
  }

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    // 换过连接后从头订阅，不接着旧连接的内容往下写。
    if (feed == null || generation != host.generation) {
      feed?.dispose();
      generation = host.generation;
      replays = 0;
      feed = LogFeed(context.fleet, host, widget.name, limit: 1200)..addListener(_changed);
    }
    feed!.follow(context.live && host.ready && host.game(widget.name) != null);
  }

  @override
  void dispose() {
    feed?.dispose();
    input.dispose();
    focus.dispose();
    scroll.dispose();
    super.dispose();
  }

  void _changed() {
    if (feed!.replays != replays) {
      replays = feed!.replays;
      follow = true;
    }
    setState(() {});
    _settle();
  }

  // 软键盘和多行日志会在一帧后继续改变可滚动范围。只在用户停留在底部时跟随。
  void _settle() {
    if (!follow || settling) return;
    settling = true;
    WidgetsBinding.instance.addPostFrameCallback((_) {
      settling = false;
      if (!mounted || !follow || !scroll.hasClients || scroll.position.extentAfter < 1) return;
      scroll.jumpTo(scroll.position.maxScrollExtent);
    });
  }

  void _latest() {
    setState(() => follow = true);
    _settle();
  }

  void _fill(String command) {
    input.value = TextEditingValue(
      text: command,
      selection: TextSelection.collapsed(offset: command.length),
    );
    focus.requestFocus();
  }

  Future<void> _send() async {
    final game = host.game(widget.name);
    final raw = input.text;
    final command = raw.trim().replaceFirst(RegExp(r'^/'), '');
    if (sending ||
        command.isEmpty ||
        !host.ready ||
        game?.running != true ||
        host.pending.containsKey(widget.name)) {
      return;
    }
    setState(() => sending = true);
    unawaited(HapticFeedback.lightImpact());
    try {
      await context.fleet.perform(host, widget.name, 'command', value: command);
      if (!mounted) return;
      // 等待期间又改过的内容不清除。
      if (input.text == raw) input.clear();
      _latest();
    } catch (e) {
      if (mounted) await showIssue(context, e);
    } finally {
      if (mounted) setState(() => sending = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final s = context.skin.terminal;
    final media = MediaQuery.of(context);
    final keyboard = media.viewInsets.bottom;
    final game = host.ready ? host.game(widget.name) : null;
    final running = game?.running == true;
    // 横屏弹出键盘后只剩一百多像素。顶栏压成一行，收起常用命令，留出输入和最近的日志。
    final tight = media.size.height - keyboard < 300;
    return SkinScope(
      skin: s,
      child: PageBase(
        wide: true,
        child: Padding(
          padding: EdgeInsets.only(bottom: keyboard),
          child: Column(
            children: [
              _bar(context, s, game, tight),
              Expanded(child: _log(context, s)),
              if (!tight) _quick(s, running),
              _prompt(context, s, running, keyboard > 0),
            ],
          ),
        ),
      ),
    );
  }

  /// 命令发往哪里一直写在这里，任何尺寸下都不收起。
  Widget _bar(BuildContext context, Skin s, Game? game, bool tight) => DecoratedBox(
    decoration: BoxDecoration(
      border: Border(bottom: BorderSide(color: s.border)),
    ),
    child: Padding(
      padding: EdgeInsets.fromLTRB(8, MediaQuery.paddingOf(context).top + (tight ? 0 : 5), 16, tight ? 0 : 5),
      child: Row(
        children: [
          IconKey(
            'chevronDown',
            context.w.actionBack,
            () => Navigator.maybePop(context),
            size: tight ? 40 : 44,
          ),
          const SizedBox(width: 4),
          if (tight)
            Expanded(
              child: Text(
                '${widget.name} · ${hostName(context, host)}',
                maxLines: 1,
                overflow: TextOverflow.ellipsis,
                style: face(Scale.sub, color: s.text, weight: bold, height: 1.2),
              ),
            )
          else
            Expanded(
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Semantics(
                    header: true,
                    child: Text(
                      widget.name,
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                      style: face(Scale.head, color: s.text, weight: bold, height: 1.2),
                    ),
                  ),
                  Text(
                    hostName(context, host),
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                    style: face(Scale.small, color: s.muted),
                  ),
                ],
              ),
            ),
          const SizedBox(width: 10),
          Flexible(
            flex: 0,
            child: feed!.issue != null
                ? Text(context.w.errorLogStream, style: face(Scale.small, color: s.termWarn))
                : GameState(game?.status ?? 'unknown'),
          ),
        ],
      ),
    ),
  );

  Widget _log(BuildContext context, Skin s) {
    final w = context.w;
    final lines = feed!.lines;
    final gone = host.ready && host.game(widget.name) == null;
    if (gone || lines.isEmpty) {
      return Align(
        alignment: Alignment.topLeft,
        child: Padding(
          padding: const EdgeInsets.all(14),
          child: Text(
            gone
                ? w.errorServerMissing
                : !host.ready
                ? w.hostOffline
                : feed!.issue == null
                ? w.consoleWaiting
                : w.errorLogStream,
            style: face(Scale.small, color: gone || feed!.issue != null ? s.termWarn : s.muted),
          ),
        ),
      );
    }
    return Stack(
      children: [
        Positioned.fill(
          child: NotificationListener<ScrollMetricsNotification>(
            onNotification: (_) {
              _settle();
              return false;
            },
            child: NotificationListener<ScrollNotification>(
              onNotification: (event) {
                if (event is ScrollUpdateNotification && event.dragDetails != null ||
                    event is UserScrollNotification) {
                  final near = event.metrics.extentAfter < 45;
                  if (near != follow) setState(() => follow = near);
                }
                return false;
              },
              child: SelectionArea(
                child: ListView.builder(
                  controller: scroll,
                  // 翻看日志时收起键盘，把地方让给日志。
                  keyboardDismissBehavior: ScrollViewKeyboardDismissBehavior.onDrag,
                  padding: const EdgeInsets.fromLTRB(14, 12, 14, 14),
                  itemCount: lines.length,
                  itemBuilder: (context, i) => Padding(
                    padding: const EdgeInsets.only(bottom: 3),
                    child: Text.rich(logSpan(s, lines[i]), style: face(12.5, mono: true, height: 1.62)),
                  ),
                ),
              ),
            ),
          ),
        ),
        if (!follow)
          Positioned(
            left: 0,
            right: 0,
            bottom: 8,
            child: Center(
              child: Pill(context.w.consoleLatest, icon: 'chevronDown', tone: Tone.solid, onTap: _latest),
            ),
          ),
      ],
    );
  }

  Widget _quick(Skin s, bool running) => SingleChildScrollView(
    scrollDirection: Axis.horizontal,
    padding: const EdgeInsets.fromLTRB(12, 4, 12, 0),
    child: Row(
      children: [
        for (final (i, command) in _common.indexed)
          Padding(
            padding: EdgeInsets.only(left: i == 0 ? 0 : 7),
            child: Tap(
              onTap: running ? () => _fill(command) : null,
              shape: Corner.shape(Corner.icon),
              child: Container(
                constraints: const BoxConstraints(minHeight: 40),
                padding: const EdgeInsets.symmetric(horizontal: 13, vertical: 8),
                alignment: Alignment.center,
                decoration: ShapeDecoration(color: s.field, shape: Corner.shape(Corner.icon)),
                child: Text(
                  command.trim(),
                  style: face(12.5, color: running ? s.text : s.faint, weight: medium, mono: true),
                ),
              ),
            ),
          ),
      ],
    ),
  );

  Widget _prompt(BuildContext context, Skin s, bool running, bool typing) {
    final w = context.w;
    final low = typing ? 10.0 : MediaQuery.viewPaddingOf(context).bottom.clamp(8.0, 60.0) + 8;
    return Padding(
      padding: EdgeInsets.fromLTRB(12, 8, 12, low),
      child: Row(
        children: [
          Expanded(
            child: Container(
              constraints: const BoxConstraints(minHeight: 48),
              padding: const EdgeInsets.symmetric(horizontal: 14),
              decoration: ShapeDecoration(color: s.field, shape: Corner.shape(17)),
              child: Row(
                children: [
                  Text('/', style: face(Scale.body, color: s.termCmd, mono: true)),
                  const SizedBox(width: 8),
                  Expanded(
                    child: PlainInput(
                      input,
                      label: w.consolePlaceholder,
                      hint: running
                          ? w.consolePlaceholder
                          : host.ready
                          ? w.consoleStopped
                          : w.hostOffline,
                      focus: focus,
                      enabled: running,
                      mono: true,
                      keepFocus: true,
                      formatters: [LengthLimitingTextInputFormatter(host.local ? 1024 : 32767)],
                      action: TextInputAction.send,
                      onSubmit: _send,
                    ),
                  ),
                ],
              ),
            ),
          ),
          const SizedBox(width: 8),
          ValueListenableBuilder(
            valueListenable: input,
            builder: (context, value, _) => IconKey(
              'arrowUp',
              w.consoleSend,
              running && !sending && value.text.trim().isNotEmpty && !host.pending.containsKey(widget.name)
                  ? _send
                  : null,
              tint: true,
              size: 48,
            ),
          ),
        ],
      ),
    );
  }
}
