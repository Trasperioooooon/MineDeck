import 'dart:async';

import 'package:connectivity_plus/connectivity_plus.dart';
import 'package:flutter/cupertino.dart';
import 'package:flutter/services.dart';
import 'package:flutter_localizations/flutter_localizations.dart';

import 'fleet.dart';
import 'home.dart';
import 'settings.dart';
import 'skin.dart';
import 'words.dart';

class MineDeckApp extends StatefulWidget {
  const MineDeckApp({super.key, required this.fleet, this.observeNetwork = true});
  final Fleet fleet;
  final bool observeNetwork;
  @override
  State<MineDeckApp> createState() => _AppState();
}

class _AppState extends State<MineDeckApp> with WidgetsBindingObserver {
  StreamSubscription<List<ConnectivityResult>>? _network;
  Fleet get fleet => widget.fleet;

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addObserver(this);
    unawaited(fleet.initialize());
    if (widget.observeNetwork) {
      _network = Connectivity().onConnectivityChanged.listen(
        (_) => fleet.networkChanged(),
        onError: (_) => fleet.networkChanged(),
      );
    }
  }

  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    if (state == AppLifecycleState.paused || state == AppLifecycleState.hidden) {
      fleet.setForeground(false);
    } else if (state == AppLifecycleState.resumed) {
      fleet.setForeground(true);
    }
  }

  @override
  void dispose() {
    WidgetsBinding.instance.removeObserver(this);
    _network?.cancel();
    fleet.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) => DeckScope(fleet: fleet, child: const _Application());
}

class _Application extends StatelessWidget {
  const _Application();
  @override
  Widget build(BuildContext context) {
    final f = context.fleet;
    final brightness = switch (f.theme) {
      'dark' => Brightness.dark,
      'light' => Brightness.light,
      _ => MediaQuery.platformBrightnessOf(context),
    };
    final s = Skin(f.scheme, brightness);
    return CupertinoApp(
      debugShowCheckedModeBanner: false,
      title: 'MineDeck',
      localizationsDelegates: GlobalCupertinoLocalizations.delegates,
      supportedLocales: languages.keys.map((key) => Locale(key)),
      locale: languages.containsKey(f.language) ? Locale(f.language) : null,
      theme: CupertinoThemeData(
        brightness: brightness,
        primaryColor: s.accent,
        primaryContrastingColor: s.onAccent,
        scaffoldBackgroundColor: s.bg,
        barBackgroundColor: s.bg,
      ),
      builder: (context, child) {
        final media = MediaQuery.of(context);
        final scaler = media.textScaler;
        final size = f.large && scaler.scale(17) < 22 ? TextScaler.linear(22 / 17) : scaler;
        return MediaQuery(
          data: media.copyWith(textScaler: size),
          child: AnnotatedRegion<SystemUiOverlayStyle>(
            value: (s.dark ? SystemUiOverlayStyle.light : SystemUiOverlayStyle.dark).copyWith(
              statusBarColor: CupertinoColors.transparent,
              systemNavigationBarColor: s.bg,
            ),
            child: DefaultTextStyle(
              style: type(17, color: s.ink),
              child: child!,
            ),
          ),
        );
      },
      home: const _Tabs(),
    );
  }
}

/// 保持三个导航栈，切换标签时只停止不可见的日志订阅。
class TabActivity extends InheritedWidget {
  const TabActivity({super.key, required this.active, required this.keyboard, required super.child});
  final bool active;
  final double keyboard;
  static double keyboardHeight(BuildContext context) =>
      context.dependOnInheritedWidgetOfExactType<TabActivity>()?.keyboard ?? 0;
  static bool of(BuildContext context) =>
      context.dependOnInheritedWidgetOfExactType<TabActivity>()?.active ?? true;
  @override
  bool updateShouldNotify(TabActivity oldWidget) =>
      active != oldWidget.active || keyboard != oldWidget.keyboard;
}

class _Tabs extends StatefulWidget {
  const _Tabs();
  @override
  State<_Tabs> createState() => _TabsState();
}

class _TabsState extends State<_Tabs> {
  int current = 0;
  final keys = List.generate(3, (_) => GlobalKey<NavigatorState>());
  final scrolls = List.generate(3, (_) => ScrollController());
  final pages = const [ServerList(), HostList(), Preferences()];
  final built = {0};

  @override
  void dispose() {
    for (final scroll in scrolls) {
      scroll.dispose();
    }
    super.dispose();
  }

  void select(int index) {
    FocusManager.instance.primaryFocus?.unfocus();
    if (index == current) {
      keys[index].currentState?.popUntil((route) => route.isFirst);
      final scroll = scrolls[index];
      if (scroll.hasClients) {
        if (context.reduceMotion) {
          scroll.jumpTo(0);
        } else {
          unawaited(
            scroll.animateTo(0, duration: const Duration(milliseconds: 280), curve: Curves.easeOutCubic),
          );
        }
      }
      return;
    }
    unawaited(HapticFeedback.selectionClick());
    setState(() {
      current = index;
      built.add(index);
    });
  }

  @override
  Widget build(BuildContext context) {
    final f = context.fleet;
    final s = context.skin;
    if (f.loading) return const CupertinoPageScaffold(child: Center(child: CupertinoActivityIndicator()));
    return CupertinoPageScaffold(
      child: SafeArea(
        child: Center(
          child: ConstrainedBox(
            constraints: const BoxConstraints(maxWidth: 720),
            child: Stack(
              fit: StackFit.expand,
              children: [
                IndexedStack(
                  index: current,
                  children: [
                    for (final i in [0, 1, 2])
                      if (built.contains(i))
                        NavigatorPopHandler<void>(
                          enabled: current == i,
                          onPopWithResult: (_) => keys[i].currentState?.maybePop(),
                          child: TabActivity(
                            active: current == i,
                            keyboard: MediaQuery.viewInsetsOf(context).bottom,
                            child: TickerMode(
                              enabled: current == i,
                              child: CupertinoTabView(
                                navigatorKey: keys[i],
                                builder: (page) => ColoredBox(
                                  color: page.skin.bg,
                                  child: PrimaryScrollController(controller: scrolls[i], child: pages[i]),
                                ),
                              ),
                            ),
                          ),
                        )
                      else
                        const SizedBox.shrink(),
                  ],
                ),
                if (MediaQuery.viewInsetsOf(context).bottom == 0) ...[
                  Positioned(
                    left: 0,
                    bottom: 0,
                    right: 0,
                    height: context.bottomBar + 10,
                    child: IgnorePointer(
                      child: DecoratedBox(
                        decoration: BoxDecoration(
                          gradient: LinearGradient(
                            begin: Alignment.topCenter,
                            end: Alignment.bottomCenter,
                            colors: [s.bg.withValues(alpha: 0), s.bg.withValues(alpha: .65), s.bg],
                          ),
                        ),
                      ),
                    ),
                  ),
                  Positioned(
                    left: context.side,
                    right: context.side,
                    bottom: 6,
                    child: Center(
                      child: ConstrainedBox(
                        constraints: const BoxConstraints(maxWidth: 440),
                        child: _Dock(current, select),
                      ),
                    ),
                  ),
                ],
              ],
            ),
          ),
        ),
      ),
    );
  }
}

class _Dock extends StatelessWidget {
  const _Dock(this.index, this.select);
  final int index;
  final ValueChanged<int> select;
  @override
  Widget build(BuildContext context) {
    final s = context.skin;
    final items = [
      (CupertinoIcons.square_stack_3d_up, context.t('服务器')),
      (CupertinoIcons.desktopcomputer, context.t('开服机')),
      (CupertinoIcons.settings, context.t('设置')),
    ];
    return Glass(
      child: Padding(
        padding: const EdgeInsets.all(5),
        child: SizedBox(
          height: context.big ? 64 : 54,
          child: Stack(
            fit: StackFit.expand,
            children: [
              AnimatedAlign(
                alignment: Alignment(index - 1.0, 0),
                duration: context.reduceMotion ? Duration.zero : const Duration(milliseconds: 290),
                curve: Curves.easeOutCubic,
                child: FractionallySizedBox(
                  widthFactor: 1 / 3,
                  heightFactor: 1,
                  child: DecoratedBox(
                    decoration: BoxDecoration(borderRadius: BorderRadius.circular(100), color: s.selection),
                  ),
                ),
              ),
              Row(
                children: [
                  for (final (i, (glyph, text)) in items.indexed)
                    Expanded(
                      child: Semantics(
                        selected: i == index,
                        child: CupertinoButton(
                          padding: EdgeInsets.zero,
                          onPressed: () => select(i),
                          child: Column(
                            mainAxisAlignment: MainAxisAlignment.center,
                            children: [
                              Icon(glyph, size: 23, color: i == index ? s.accent : s.ink),
                              const SizedBox(height: 2),
                              Flexible(
                                child: Text(
                                  text,
                                  style: type(
                                    12,
                                    weight: FontWeight.w600,
                                    color: i == index ? s.accent : s.ink,
                                  ),
                                  textAlign: TextAlign.center,
                                  overflow: TextOverflow.ellipsis,
                                ),
                              ),
                            ],
                          ),
                        ),
                      ),
                    ),
                ],
              ),
            ],
          ),
        ),
      ),
    );
  }
}
