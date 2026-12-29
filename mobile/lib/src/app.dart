import 'dart:async';

import 'package:connectivity_plus/connectivity_plus.dart';
import 'package:flutter/material.dart'
    show ColorScheme, MaterialApp, NoSplash, TextSelectionThemeData, ThemeData;
import 'package:flutter/services.dart';
import 'package:flutter/widgets.dart';

import '../l10n/words.dart';
import 'fleet.dart';
import 'kit/controls.dart';
import 'kit/ico.dart';
import 'kit/screen.dart';
import 'kit/skin.dart';
import 'screens/home.dart';
import 'screens/hosts.dart';
import 'screens/settings.dart';

/// 六种界面语言，用各自的写法。
const languages = {
  'zh': '简体中文',
  'en': 'English',
  'ja': '日本語',
  'ko': '한국어',
  'de': 'Deutsch',
  'fr': 'Français',
};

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
    final s = Skin.named(f.scheme, brightness);
    return MaterialApp(
      debugShowCheckedModeBanner: false,
      title: 'MineDeck',
      localizationsDelegates: Words.localizationsDelegates,
      supportedLocales: Words.supportedLocales,
      locale: languages.containsKey(f.language) ? Locale(f.language) : null,
      theme: ThemeData(
        colorScheme: ColorScheme.fromSeed(
          seedColor: s.accent,
          brightness: brightness,
        ).copyWith(primary: s.accentSolid, onPrimary: s.onAccent, surface: s.overlay, onSurface: s.text),
        scaffoldBackgroundColor: s.bg,
        splashFactory: NoSplash.splashFactory,
        highlightColor: const Color(0x00000000),
        textSelectionTheme: TextSelectionThemeData(
          cursorColor: s.accent,
          selectionHandleColor: s.accentSolid,
          selectionColor: s.accent.withValues(alpha: .3),
        ),
      ),
      builder: (context, child) {
        final media = MediaQuery.of(context);
        final scaler = media.textScaler;
        // 「放大文字」是下限。系统字号已经更大时照系统的来。
        final size = f.large && scaler.scale(16) < 20 ? const TextScaler.linear(1.25) : scaler;
        return MediaQuery(
          data: media.copyWith(textScaler: size),
          child: SkinScope(skin: s, child: child!),
        );
      },
      home: const _Root(),
    );
  }
}

/// 根页面：底部三个入口。其余页面整页推入，盖住底栏，共用一个返回栈。
class _Root extends StatefulWidget {
  const _Root();
  @override
  State<_Root> createState() => _RootState();
}

class _RootState extends State<_Root> {
  int current = 0;
  final built = {0};
  final scrolls = List.generate(3, (_) => ScrollController());

  @override
  void dispose() {
    for (final scroll in scrolls) {
      scroll.dispose();
    }
    super.dispose();
  }

  void select(int index) {
    if (index != current) {
      unawaited(HapticFeedback.selectionClick());
      setState(() {
        current = index;
        built.add(index);
      });
      return;
    }
    // 再点一次当前入口，回到顶部。
    final scroll = scrolls[index];
    if (!scroll.hasClients) return;
    if (context.still) return scroll.jumpTo(0);
    unawaited(scroll.animateTo(0, duration: const Duration(milliseconds: 280), curve: Curves.easeOutCubic));
  }

  @override
  Widget build(BuildContext context) {
    if (context.fleet.loading) return const PageBase(child: Center(child: Pulse(size: 9)));
    Widget page(int i) => switch (i) {
      0 => HomePage(scroll: scrolls[0]),
      1 => HostsPage(scroll: scrolls[1]),
      _ => SettingsPage(scroll: scrolls[2]),
    };
    return PopScope(
      // 安卓的返回先回到第一个入口，再退出应用。
      canPop: current == 0,
      onPopInvokedWithResult: (popped, _) {
        if (!popped) select(0);
      },
      child: PageBase(
        child: Column(
          children: [
            Expanded(
              child: IndexedStack(
                index: current,
                sizing: StackFit.expand,
                children: [
                  for (var i = 0; i < 3; i++)
                    if (built.contains(i))
                      TickerMode(enabled: i == current, child: page(i))
                    else
                      const SizedBox.shrink(),
                ],
              ),
            ),
            _Nav(current, select),
          ],
        ),
      ),
    );
  }
}

class _Nav extends StatelessWidget {
  const _Nav(this.current, this.select);
  final int current;
  final ValueChanged<int> select;

  @override
  Widget build(BuildContext context) {
    final s = context.skin;
    final w = context.w;
    final items = [('server', w.navServers), ('monitor', w.navHosts), ('gear', w.navSettings)];
    return DecoratedBox(
      decoration: BoxDecoration(
        color: s.surface,
        border: Border(top: BorderSide(color: s.border)),
      ),
      child: SafeArea(
        top: false,
        child: Padding(
          padding: const EdgeInsets.symmetric(horizontal: 10),
          child: Row(
            children: [
              for (final (i, (icon, text)) in items.indexed)
                Expanded(
                  child: Semantics(
                    button: true,
                    selected: i == current,
                    child: GestureDetector(
                      behavior: HitTestBehavior.opaque,
                      onTap: () => select(i),
                      child: Container(
                        constraints: const BoxConstraints(minHeight: 64),
                        padding: const EdgeInsets.symmetric(vertical: 6),
                        child: Column(
                          mainAxisSize: MainAxisSize.min,
                          mainAxisAlignment: MainAxisAlignment.center,
                          children: [
                            AnimatedContainer(
                              duration: context.still ? Duration.zero : const Duration(milliseconds: 200),
                              width: 58,
                              height: 30,
                              alignment: Alignment.center,
                              decoration: ShapeDecoration(
                                color: i == current ? s.accentSubtle : s.accentSubtle.withValues(alpha: 0),
                                shape: const StadiumBorder(),
                              ),
                              child: Ico(icon, size: 21, color: i == current ? s.accentText : s.muted),
                            ),
                            const SizedBox(height: 3),
                            Text(
                              text,
                              maxLines: 1,
                              overflow: TextOverflow.ellipsis,
                              textAlign: TextAlign.center,
                              style: face(
                                Scale.tiny,
                                color: i == current ? s.accentText : s.muted,
                                weight: i == current ? bold : medium,
                                height: 1.25,
                              ),
                            ),
                          ],
                        ),
                      ),
                    ),
                  ),
                ),
            ],
          ),
        ),
      ),
    );
  }
}
