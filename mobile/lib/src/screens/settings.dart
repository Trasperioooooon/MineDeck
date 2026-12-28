import 'package:flutter/widgets.dart';

import '../kit/screen.dart';

class SettingsPage extends StatelessWidget {
  const SettingsPage({super.key, required this.scroll});
  final ScrollController scroll;
  @override
  Widget build(BuildContext context) =>
      RootPage(scroll: scroll, head: RootPage.title(context, context.w.navSettings), children: const []);
}
