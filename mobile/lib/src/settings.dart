import 'package:flutter/cupertino.dart';

import 'home.dart';
import 'skin.dart';
import 'widgets.dart';
import 'words.dart';

class Preferences extends StatelessWidget {
  const Preferences({super.key});
  @override
  Widget build(BuildContext context) {
    final f = context.fleet;
    final t = context.t;
    final modes = {'system': t('跟随系统'), 'light': t('浅色'), 'dark': t('深色')};
    final locales = {'system': t('跟随系统'), ...languages};
    final schemes = {
      'craft': t('方块'),
      'fluent': 'Fluent',
      'github': 'GitHub',
      'graphite': t('石墨'),
      'nord': 'Nord',
      'catppuccin': 'Catppuccin',
      'solarized': 'Solarized',
    };
    Widget selection(
      String title,
      IconData icon,
      Map<String, String> items,
      String value,
      ValueChanged<String> apply,
    ) => Option(
      title,
      glyph: icon,
      note: items[value],
      onTap: () async {
        final pick = await choices(context, title, items, selected: value);
        if (pick == null || !context.mounted) return;
        apply(pick);
        await f.persist();
      },
    );
    Widget toggle(String title, IconData icon, bool value, ValueChanged<bool> apply) => Option(
      title,
      glyph: icon,
      trailing: Semantics(
        label: title,
        child: CupertinoSwitch(
          activeTrackColor: context.skin.solid,
          value: value,
          onChanged: (v) {
            apply(v);
            f.persist();
          },
        ),
      ),
    );
    return Column(
      children: [
        Header(t('设置'), large: true),
        if (f.storageFailed) const StorageWarning(),
        Expanded(
          child: ScrollBody([
            GroupLabel(t('外观'), icon: CupertinoIcons.color_filter),
            Group([
              selection(t('明暗'), CupertinoIcons.moon, modes, f.theme, (v) => f.theme = v),
              selection(
                t('配色方案'),
                CupertinoIcons.slider_horizontal_3,
                schemes,
                f.scheme,
                (v) => f.scheme = v,
              ),
              selection(t('语言'), CupertinoIcons.globe, locales, f.language, (v) => f.language = v),
            ]),
            gap,
            GroupLabel(t('辅助功能'), icon: CupertinoIcons.textformat_size),
            Group([
              toggle(t('放大文字'), CupertinoIcons.textformat_size, f.large, (v) => f.large = v),
              toggle(t('降低透明度'), CupertinoIcons.eye, f.opaque, (v) => f.opaque = v),
            ]),
            gap,
            Group([
              Option(
                'MineDeck',
                glyph: CupertinoIcons.info_circle,
                note: 'AGPL-3.0',
                onTap: () => showCupertinoDialog<void>(
                  context: context,
                  builder: (dialog) => CupertinoAlertDialog(
                    title: const Text('MineDeck'),
                    content: Text(t('与 Mojang Studios 和 Microsoft 无关。')),
                    actions: [
                      CupertinoDialogAction(onPressed: () => Navigator.pop(dialog), child: Text(t('关闭'))),
                    ],
                  ),
                ),
              ),
            ]),
          ]),
        ),
      ],
    );
  }
}
