import 'package:flutter/widgets.dart';

import '../fleet.dart';
import '../kit/routes.dart';
import '../kit/screen.dart';
import '../parts.dart';

Future<void> openHost(BuildContext context, Machine m) =>
    Navigator.of(context).push(SlideRoute<void>((_) => HostPage(m)));

class HostsPage extends StatelessWidget {
  const HostsPage({super.key, required this.scroll});
  final ScrollController scroll;
  @override
  Widget build(BuildContext context) =>
      RootPage(scroll: scroll, head: RootPage.title(context, context.w.navHosts), children: const []);
}

class HostPage extends StatelessWidget {
  const HostPage(this.host, {super.key});
  final Machine host;
  @override
  Widget build(BuildContext context) => Screen(title: hostName(context, host), children: const []);
}
