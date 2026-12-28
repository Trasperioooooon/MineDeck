import 'package:flutter/widgets.dart';

import '../fleet.dart';
import '../kit/routes.dart';
import '../kit/screen.dart';

Future<void> openPlayers(BuildContext context, Machine m, String name) =>
    Navigator.of(context).push(SlideRoute<void>((_) => PlayersPage(m, name)));

class PlayersPage extends StatelessWidget {
  const PlayersPage(this.host, this.name, {super.key});
  final Machine host;
  final String name;
  @override
  Widget build(BuildContext context) => Screen(title: context.w.players, children: const []);
}
