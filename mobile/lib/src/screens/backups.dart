import 'package:flutter/widgets.dart';

import '../fleet.dart';
import '../kit/routes.dart';
import '../kit/screen.dart';

Future<void> openBackups(BuildContext context, Machine m, String name) =>
    Navigator.of(context).push(SlideRoute<void>((_) => BackupsPage(m, name)));

class BackupsPage extends StatelessWidget {
  const BackupsPage(this.host, this.name, {super.key});
  final Machine host;
  final String name;
  @override
  Widget build(BuildContext context) => Screen(title: context.w.backups, children: const []);
}
