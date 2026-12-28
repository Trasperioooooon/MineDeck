import 'package:flutter/widgets.dart';

import '../kit/routes.dart';
import '../kit/screen.dart';

Future<void> openPower(BuildContext context) =>
    Navigator.of(context).push(SlideRoute<void>((_) => const PowerPage()));

class PowerPage extends StatelessWidget {
  const PowerPage({super.key});
  @override
  Widget build(BuildContext context) => Screen(children: [StepTitle(context.w.power)]);
}
