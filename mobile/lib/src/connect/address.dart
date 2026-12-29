part of 'connect.dart';

class _Address extends StatefulWidget {
  const _Address(this.mode, {this.existing});
  final Access mode;
  final Machine? existing;
  @override
  State<_Address> createState() => _AddressState();
}

class _AddressState extends State<_Address> {
  final address = TextEditingController(),
      port = TextEditingController(text: '22'),
      user = TextEditingController();
  DeckError? error;
  bool badPort = false, badUser = false;
  bool get ssh => widget.mode == Access.ssh;
  bool get lan => widget.mode == Access.lan;

  @override
  void initState() {
    super.initState();
    final old = widget.existing?.profile;
    if (old != null && old.mode == widget.mode) {
      address.text = old.address;
      port.text = old.port.toString();
      user.text = old.user;
    }
  }

  @override
  void dispose() {
    address.dispose();
    port.dispose();
    user.dispose();
    super.dispose();
  }

  void _next() {
    final n = int.tryParse(port.text);
    final login = user.text.trim();
    String? target;
    DeckError? issue;
    try {
      target = parseAddress(widget.mode, address.text);
    } on DeckError catch (e) {
      issue = e;
    }
    setState(() {
      error = issue;
      badPort = ssh && (n == null || n < 1 || n > 65535);
      badUser = ssh && (login.isEmpty || RegExp(r'[\s\x00]').hasMatch(login));
    });
    if (target == null || badPort || badUser) return;
    final old = widget.existing?.profile;
    final sameMode = old?.mode == widget.mode;
    final unchanged = sameMode && old!.address == target && old.port == n;
    final profile = Profile(
      id: old?.id ?? newId(),
      mode: widget.mode,
      address: target,
      name: old?.name ?? '',
      port: n!,
      user: login,
      keyAuth: ssh && old?.keyAuth == true,
      pin: unchanged ? old.pin : '',
      keep: sameMode ? old!.keep : null,
    );
    _push(context, _Auth(profile, existing: widget.existing));
  }

  @override
  Widget build(BuildContext context) {
    final w = context.w;
    final host = Field(
      ssh ? w.sshHost : w.hostAddress,
      address,
      mono: true,
      hint: lan ? w.connectAddressHint : null,
      keyboard: TextInputType.url,
      error: error == null ? null : issueText(w, error!),
      onSubmit: ssh ? null : _next,
    );
    final number = Field(
      w.sshPort,
      port,
      numeric: true,
      max: 5,
      mono: true,
      error: badPort ? w.errorInvalidInput : null,
    );
    return Screen(
      actions: [Pill(w.actionContinue, tone: Tone.solid, big: true, onTap: _next)],
      children: [
        StepTitle(ssh ? w.sshTarget : w.connectAddress, note: lan ? w.scanHint : null),
        if (ssh) ...[
          if (context.roomy) ...[
            host,
            number,
          ] else
            Row(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Expanded(child: host),
                const SizedBox(width: 10),
                SizedBox(width: 102, child: number),
              ],
            ),
          Field(w.sshUser, user, mono: true, onSubmit: _next, error: badUser ? w.errorInvalidInput : null),
        ] else
          host,
        if (widget.existing?.profile.mode == widget.mode)
          Padding(
            padding: const EdgeInsets.only(top: 12),
            child: Pill(
              w.connectMethod,
              tone: Tone.text,
              onTap: () => _push(context, _Methods(existing: widget.existing)),
            ),
          ),
      ],
    );
  }
}
