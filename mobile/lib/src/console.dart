import 'dart:async';

import 'package:flutter/cupertino.dart';

import 'app.dart';
import 'bridge.dart';
import 'cards.dart';
import 'fleet.dart';
import 'models.dart';
import 'skin.dart';
import 'widgets.dart';
import 'words.dart';

class Console extends StatefulWidget {
  const Console({
    super.key,
    required this.host,
    required this.game,
    required this.active,
    this.preview = false,
    this.onExpand,
  });
  final Machine host;
  final Game game;
  final bool preview, active;
  final VoidCallback? onExpand;
  @override
  State<Console> createState() => _ConsoleState();
}

class _ConsoleState extends State<Console> {
  late final TextEditingController input;
  late Fleet fleet;
  StreamSubscription<List<String>>? subscription;
  Timer? retry;
  final scroll = ScrollController();
  final List<String> lines = [];
  bool started = false;
  bool awaitingReplay = true;
  bool follow = true, scrollPending = false;
  bool sending = false;
  Object? issue;
  int delay = 1;
  int ticket = 0;

  @override
  void initState() {
    super.initState();
    input = TextEditingController(text: widget.host.drafts[widget.game.name]);
    input.addListener(() {
      final drafts = widget.host.drafts;
      if (input.text.isEmpty) {
        drafts.remove(widget.game.name);
      } else {
        drafts[widget.game.name] = input.text;
      }
    });
  }

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    fleet = context.fleet;
    if (!started) {
      started = true;
      if (widget.active) _watch();
    }
  }

  @override
  void didUpdateWidget(Console oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (!widget.active && oldWidget.active) _stop();
    if (widget.active && !oldWidget.active) _watch();
  }

  void _stop() {
    ++ticket;
    retry?.cancel();
    subscription?.cancel();
    subscription = null;
  }

  // 软键盘和多行日志会在一帧后继续改变可滚动范围。只在用户停留在底部时跟随。
  void _showLatest() {
    if (widget.preview || !follow || scrollPending) return;
    scrollPending = true;
    WidgetsBinding.instance.addPostFrameCallback((_) {
      scrollPending = false;
      if (!mounted || !follow || !scroll.hasClients || scroll.position.extentAfter < 1) return;
      scroll.jumpTo(scroll.position.maxScrollExtent);
    });
  }

  void _watch() {
    _stop();
    awaitingReplay = true;
    final run = ticket;
    subscription = fleet
        .console(widget.host, widget.game.name)
        .listen(
          (batch) {
            if (!mounted || run != ticket) return;
            if (awaitingReplay) follow = true;
            setState(() {
              // 每次 SSE 订阅都会先回放历史。等到第一批才替换旧内容，不能按行去重。
              if (awaitingReplay) lines.clear();
              awaitingReplay = false;
              delay = 1;
              issue = null;
              lines.addAll(batch);
              final limit = widget.preview ? 3 : 1200;
              if (lines.length > limit) lines.removeRange(0, lines.length - limit);
            });
            _showLatest();
          },
          onError: (Object e) {
            if (mounted && run == ticket) setState(() => issue = e);
          },
          onDone: () {
            if (!mounted || run != ticket || !widget.active || !widget.host.ready) return;
            if (issue is DeckError &&
                ['expired', 'pinChanged', 'forbidden', 'notMineDeck'].contains((issue as DeckError).code)) {
              return;
            }
            retry = Timer(Duration(seconds: delay), _watch);
            delay = (delay * 2).clamp(1, 20);
          },
        );
  }

  Future<void> _send() async {
    final m = widget.host, g = widget.game;
    if (sending || !m.ready || !g.running || m.pending.contains(g.name)) return;
    final cmd = input.text.trim().replaceFirst(RegExp(r'^/'), '');
    if (cmd.isEmpty) return;
    final generation = m.generation;
    setState(() => sending = true);
    try {
      final accepted = await confirm(
        context,
        context.t('发送命令'),
        '${context.machineName(m)} · ${g.name}\n\n$cmd',
        context.t('发送'),
      );
      if (!accepted || !mounted || generation != m.generation || !widget.game.running) return;
      await fleet.perform(m, g.name, 'command', value: cmd);
      if (mounted) input.clear();
    } catch (e) {
      if (mounted) await showIssue(context, e);
    } finally {
      if (mounted) setState(() => sending = false);
    }
  }

  @override
  void dispose() {
    _stop();
    input.dispose();
    scroll.dispose();
    super.dispose();
  }

  Widget _line(String line) {
    final color = line.contains('ERROR') || line.contains('FATAL')
        ? Skin.error
        : line.contains('WARN')
        ? Skin.warn
        : line.contains('Done (') ||
              line.contains('joined the game') ||
              line.contains('Saved the') ||
              line.startsWith('> ')
        ? Skin.good
        : Skin.log;
    return Padding(
      padding: const EdgeInsets.symmetric(vertical: 2),
      child: Text(
        line,
        style: type(widget.preview ? 12 : 13, color: color, mono: true).copyWith(height: 1.55),
      ),
    );
  }

  Widget _log(BuildContext context) {
    final placeholder = Text(
      context.t(issue == null ? '等待日志' : '日志连接已断开'),
      style: type(13, color: issue == null ? Skin.log : Skin.warn),
    );
    final scrollable = lines.isNotEmpty
        ? NotificationListener<ScrollMetricsNotification>(
            onNotification: (_) {
              _showLatest();
              return false;
            },
            child: NotificationListener<ScrollNotification>(
              onNotification: (event) {
                if (event is ScrollUpdateNotification && event.dragDetails != null ||
                    event is UserScrollNotification) {
                  follow = event.metrics.extentAfter < 45;
                }
                return false;
              },
              child: ListView.builder(
                controller: scroll,
                itemCount: lines.length,
                itemBuilder: (context, i) => _line(lines[i]),
              ),
            ),
          )
        : Align(alignment: Alignment.topLeft, child: placeholder);
    return Panel(
      color: Skin.console,
      inset: Panel.gap,
      padding: const EdgeInsets.all(13),
      child: widget.preview
          ? SizedBox(
              width: double.infinity,
              child: lines.isEmpty
                  ? placeholder
                  : Column(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: [
                        for (final line in lines)
                          _line(line.length > 320 ? '${line.substring(0, 320)}…' : line),
                      ],
                    ),
            )
          : scrollable,
    );
  }

  @override
  Widget build(BuildContext context) {
    final s = context.skin;
    final g = widget.game;
    if (widget.preview) {
      return Panel(
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            Option(context.t('控制台'), glyph: CupertinoIcons.chevron_right_square, onTap: widget.onExpand),
            _log(context),
          ],
        ),
      );
    }
    final keyboard = TabActivity.keyboardHeight(context) > 0;
    return LayoutBuilder(
      builder: (context, box) {
        final short = box.maxHeight < 265;
        return Padding(
          padding: EdgeInsets.fromLTRB(context.side, 0, context.side, keyboard ? 8 : context.bottomBar),
          child: Panel(
            child: Column(
              children: [
                if (!short)
                  Padding(
                    padding: const EdgeInsets.fromLTRB(7, 5, 7, 12),
                    child: Row(
                      children: [
                        Icon(CupertinoIcons.chevron_right_square, size: 19, color: s.accent),
                        const SizedBox(width: 8),
                        Expanded(
                          child: Text(
                            context.t('控制台'),
                            style: type(15, color: s.ink, weight: FontWeight.w600),
                          ),
                        ),
                        if (issue != null)
                          Flexible(
                            child: Text(context.t('日志连接已断开'), style: type(13, color: s.warning)),
                          )
                        else
                          Badge(g),
                      ],
                    ),
                  ),
                Expanded(child: _log(context)),
                const SizedBox(height: 10),
                Row(
                  children: [
                    Expanded(
                      child: CupertinoTextField(
                        controller: input,
                        placeholder: context.t(g.running ? '输入命令' : '服务器未运行'),
                        enabled: g.running && !sending,
                        autocorrect: false,
                        enableSuggestions: false,
                        enableIMEPersonalizedLearning: false,
                        maxLength: widget.host.local ? 1024 : 32767,
                        textInputAction: TextInputAction.send,
                        onSubmitted: (_) => _send(),
                        padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 12),
                        cursorColor: s.solid,
                        style: type(16, color: s.ink, mono: true),
                        placeholderStyle: type(16, color: s.muted),
                        decoration: BoxDecoration(color: s.control, borderRadius: BorderRadius.circular(40)),
                      ),
                    ),
                    const SizedBox(width: 8),
                    ValueListenableBuilder(
                      valueListenable: input,
                      builder: (context, value, _) => GlyphButton(
                        CupertinoIcons.arrow_up,
                        context.t('发送命令'),
                        g.running &&
                                !sending &&
                                value.text.trim().isNotEmpty &&
                                !widget.host.pending.contains(g.name)
                            ? _send
                            : null,
                        tone: Tone.primary,
                      ),
                    ),
                  ],
                ),
              ],
            ),
          ),
        );
      },
    );
  }
}
