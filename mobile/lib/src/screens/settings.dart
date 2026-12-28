import 'dart:async';

import 'package:flutter/material.dart' show MaterialLocalizations, showLicensePage;
import 'package:flutter/widgets.dart';

import '../app.dart' show languages;
import '../fleet.dart';
import '../kit/controls.dart';
import '../kit/ico.dart';
import '../kit/screen.dart';
import '../kit/sheet.dart';
import '../kit/skin.dart';
import '../kit/surfaces.dart';
import 'home.dart';

class SettingsPage extends StatelessWidget {
  const SettingsPage({super.key, required this.scroll});
  final ScrollController scroll;

  @override
  Widget build(BuildContext context) {
    final f = context.fleet;
    final w = context.w;
    return RootPage(
      scroll: scroll,
      head: RootPage.title(context, w.navSettings),
      children: [
        const StorageNotice(),
        Cap(w.look, first: true),
        Panel(child: Column(children: [_Modes(f), _Swatches(f)])),
        const SizedBox(height: 12),
        Rows([
          Line(
            w.language,
            icon: 'globe',
            value: languages[f.language] ?? w.modeSystem,
            onTap: () => _pickLanguage(context),
          ),
          Line(
            w.textLarge,
            icon: 'textSize',
            end: Switcher(f.large),
            toggled: f.large,
            onTap: () {
              f.large = !f.large;
              unawaited(f.persist());
            },
          ),
        ]),
        const SizedBox(height: 12),
        Rows([Line(w.about, icon: 'info', mute: true, value: 'AGPL-3.0', onTap: () => _about(context))]),
      ],
    );
  }

  Future<void> _pickLanguage(BuildContext context) async {
    final f = context.fleet;
    // 没有登记的取值都按「跟随系统」对待，和 app.dart 选择 locale 的规则一致。
    final current = languages.containsKey(f.language) ? f.language : 'system';
    final pick = await showSheet<String>(context, (sheet) {
      final s = sheet.skin;
      final w = sheet.w;
      Line item(String id, String label) => Line(
        label,
        icon: 'globe',
        mute: id != current,
        end: id == current ? Ico('check', color: s.accentText) : const SizedBox.shrink(),
        onTap: () => Navigator.pop(sheet, id),
      );
      return SheetBody(
        title: w.language,
        children: [
          const SizedBox(height: 12),
          Rows([
            item('system', w.modeSystem),
            for (final entry in languages.entries) item(entry.key, entry.value),
          ]),
        ],
      );
    });
    if (pick == null || !context.mounted) return;
    f.language = pick;
    await f.persist();
  }

  Future<void> _about(BuildContext context) => showSheet<void>(
    context,
    (sheet) => SheetBody(
      title: 'MineDeck',
      keys: [SheetDismiss(sheet.w.actionClose, big: true)],
      children: [
        SheetText(sheet.w.aboutNote),
        const SizedBox(height: 12),
        // 依赖和字体的许可要随应用提供。页面和文字都用框架自带的，已有六种语言。
        Line(
          MaterialLocalizations.of(sheet).viewLicensesButtonLabel,
          icon: 'doc',
          mute: true,
          onTap: () => showLicensePage(context: sheet, applicationName: 'MineDeck'),
        ),
      ],
    ),
  );
}

/// 明暗三选一。预览取当前配色的浅深两套颜色，跟随系统画成左右各一半。
class _Modes extends StatelessWidget {
  const _Modes(this.f);
  final Fleet f;

  @override
  Widget build(BuildContext context) {
    final w = context.w;
    final light = Skin.named(f.scheme, Brightness.light);
    final dark = Skin.named(f.scheme, Brightness.dark);
    final items = [('system', w.modeSystem), ('light', w.modeLight), ('dark', w.modeDark)];
    return Padding(
      padding: const EdgeInsets.all(8),
      child: Row(
        children: [
          for (final (i, item) in items.indexed) ...[
            if (i > 0) const SizedBox(width: 10),
            Expanded(
              child: _Mode(
                item.$1,
                item.$2,
                selected: f.theme == item.$1,
                light: light,
                dark: dark,
                onTap: () {
                  f.theme = item.$1;
                  unawaited(f.persist());
                },
              ),
            ),
          ],
        ],
      ),
    );
  }
}

class _Mode extends StatelessWidget {
  const _Mode(
    this.id,
    this.label, {
    required this.selected,
    required this.light,
    required this.dark,
    required this.onTap,
  });
  final String id, label;
  final bool selected;
  final Skin light, dark;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    final s = context.skin;
    // system 左浅右深，light 全浅，dark 全深；下方小卡片同样分色。
    final leftLight = id != 'dark', rightLight = id == 'light';
    final shape = Corner.shape(Corner.cover);
    return Tap(
      onTap: onTap,
      selected: selected,
      shape: shape,
      child: Column(
        children: [
          Container(
            height: 66,
            foregroundDecoration: ShapeDecoration(
              shape: Corner.shape(
                Corner.cover,
                side: BorderSide(color: selected ? s.accent : s.border, width: selected ? 2.5 : 1),
              ),
            ),
            child: ClipPath(
              clipper: ShapeBorderClipper(shape: shape),
              child: Column(
                children: [
                  Expanded(
                    child: Row(
                      children: [
                        Expanded(child: ColoredBox(color: leftLight ? light.bg : dark.bg)),
                        Expanded(child: ColoredBox(color: rightLight ? light.bg : dark.bg)),
                      ],
                    ),
                  ),
                  Padding(
                    padding: const EdgeInsets.symmetric(horizontal: 14),
                    child: ClipRRect(
                      borderRadius: BorderRadius.vertical(top: Corner.radius(Corner.tile).topLeft),
                      child: SizedBox(
                        height: 40,
                        child: Row(
                          children: [
                            Expanded(child: ColoredBox(color: leftLight ? light.surface : dark.surface)),
                            Expanded(child: ColoredBox(color: rightLight ? light.surface : dark.surface2)),
                          ],
                        ),
                      ),
                    ),
                  ),
                ],
              ),
            ),
          ),
          const SizedBox(height: 8),
          Text(
            label,
            maxLines: 1,
            overflow: TextOverflow.ellipsis,
            textAlign: TextAlign.center,
            style: face(Scale.small, color: selected ? s.accentText : s.text, weight: medium),
          ),
        ],
      ),
    );
  }
}

/// 七套配色横向滑动。色块的底色和主色取该配色在当前明暗下的取值。
class _Swatches extends StatelessWidget {
  const _Swatches(this.f);
  final Fleet f;

  static const schemes = ['craft', 'fluent', 'github', 'graphite', 'nord', 'catppuccin', 'solarized'];

  @override
  Widget build(BuildContext context) {
    final s = context.skin;
    final w = context.w;
    final brightness = s.dark ? Brightness.dark : Brightness.light;
    String name(String id) => switch (id) {
      'craft' => w.schemeCraft,
      'graphite' => w.schemeGraphite,
      'fluent' => 'Fluent',
      'github' => 'GitHub',
      'nord' => 'Nord',
      'catppuccin' => 'Catppuccin',
      _ => 'Solarized',
    };
    return SingleChildScrollView(
      scrollDirection: Axis.horizontal,
      padding: const EdgeInsets.fromLTRB(8, 4, 8, 10),
      child: Row(
        children: [
          for (final (i, id) in schemes.indexed) ...[
            if (i > 0) const SizedBox(width: 10),
            _Swatch(
              name(id),
              Skin.named(id, brightness),
              selected: f.scheme == id,
              onTap: () {
                f.scheme = id;
                unawaited(f.persist());
              },
            ),
          ],
        ],
      ),
    );
  }
}

class _Swatch extends StatelessWidget {
  const _Swatch(this.label, this.skin, {required this.selected, required this.onTap});
  final String label;
  final Skin skin;
  final bool selected;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    final s = context.skin;
    return SizedBox(
      width: 84,
      child: Tap(
        onTap: onTap,
        selected: selected,
        shape: Corner.shape(Corner.cover),
        child: Column(
          children: [
            Container(
              height: 56,
              decoration: ShapeDecoration(
                color: skin.bg,
                shape: Corner.shape(
                  Corner.cover,
                  side: BorderSide(color: selected ? s.accent : skin.border, width: selected ? 2.5 : 1),
                ),
              ),
              child: Center(
                child: Container(
                  width: 34,
                  height: 14,
                  decoration: ShapeDecoration(color: skin.accentSolid, shape: const StadiumBorder()),
                ),
              ),
            ),
            const SizedBox(height: 7),
            Text(
              label,
              maxLines: 1,
              overflow: TextOverflow.ellipsis,
              textAlign: TextAlign.center,
              style: face(
                Scale.tiny,
                color: selected ? s.accentText : s.muted,
                weight: selected ? bold : regular,
              ),
            ),
          ],
        ),
      ),
    );
  }
}
