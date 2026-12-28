part of 'connect.dart';

class _Auth extends StatefulWidget {
  const _Auth(this.target, {this.existing, this.from});
  final Profile target;
  final Machine? existing;
  final Route<dynamic>? from;

  @override
  State<_Auth> createState() => _AuthState();
}

class _AuthState extends State<_Auth> {
  final password = TextEditingController(),
      name = TextEditingController(),
      passphrase = TextEditingController(),
      localURL = TextEditingController();
  late Fleet fleet;
  late bool keyAuth, keep, needURL;
  late String pin;
  Uint8List? keyData;
  Machine? draft;
  DeckError? error;
  bool busy = false, picking = false, left = false;
  Profile get target => widget.target;
  bool get active => mounted && !left && _current(context);

  @override
  void initState() {
    super.initState();
    name.text = target.name;
    pin = target.pin;
    keep = target.keep;
    keyAuth = target.keyAuth;
    needURL =
        target.ssh &&
        widget.existing?.error?.code == 'needURL' &&
        target.authority == widget.existing?.profile.authority;
  }

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    fleet = context.fleet;
  }

  void _clearKey() {
    keyData?.fillRange(0, keyData!.length, 0);
    keyData = null;
  }

  void _clearSecrets() {
    password.clear();
    passphrase.clear();
    localURL.clear();
    _clearKey();
  }

  void _leave() {
    if (left) return;
    left = true;
    if (draft case final m?) fleet.cancelAttempt(m);
    _clearSecrets();
  }

  @override
  void dispose() {
    _leave();
    for (final c in [password, name, passphrase, localURL]) {
      c.dispose();
    }
    super.dispose();
  }

  void _switch(bool key) {
    if (busy || picking || keyAuth == key) return;
    setState(() {
      _clearSecrets();
      keyAuth = key;
      error = null;
    });
  }

  Future<void> _pickKey() async {
    if (busy || picking) return;
    setState(() => picking = true);
    try {
      final data = await const MethodChannel('cn.minedeck.mobile/key').invokeMethod<Uint8List>('pick');
      if (data == null) return;
      if (active) {
        _clearKey();
        passphrase.clear();
      }
      if (!active || data.isEmpty || data.length > 64 * 1024) {
        data.fillRange(0, data.length, 0);
        if (active) error = const DeckError('badKey');
        return;
      }
      keyData = data;
      error = null;
    } catch (_) {
      if (active) error = const DeckError('badKey');
    } finally {
      if (mounted) setState(() => picking = false);
    }
  }

  Json _credentials() {
    if (keyAuth && keyData == null) throw const DeckError('badKey');
    if (!keyAuth && password.text.isEmpty) throw const DeckError('enterPassword');
    if (needURL && localURL.text.trim().isEmpty) throw const DeckError('needURL');
    return {
      if (keyAuth) ...{
        'key': base64Encode(keyData!),
        'passphrase': passphrase.text,
      } else
        'password': password.text,
      if (needURL) 'localURL': localURL.text.trim(),
    };
  }

  /// 返回登录结果是否已经写进存储。
  Future<bool> _link() async {
    final profile = Profile(
      id: target.id,
      mode: target.mode,
      address: target.address,
      user: target.user,
      port: target.port,
      name: name.text.trim().isEmpty ? target.host : name.text.trim(),
      keyAuth: keyAuth,
      pin: pin,
      keep: keep,
    );
    final m = draft = Machine(profile);
    final stored = await fleet.connect(m, _credentials(), replacing: widget.existing, waitForRefresh: false);
    draft = null;
    return stored;
  }

  Future<bool> _trust(DeckError e) async {
    final next = e.fingerprint;
    if (next == null || next.isEmpty) throw e;
    final changed = e.code == 'pinChanged';
    if (changed) _clearSecrets();
    final accepted = await _verify(context, next, previous: changed ? pin : null);
    if (!active || !accepted) {
      if (active) _clearSecrets();
      return false;
    }
    // 仅暂存于表单，核对后认证成功才交给开服机列表。
    pin = next;
    return !changed;
  }

  Future<void> _submit() async {
    if (!active || busy || picking || fleet.retryIn(target) > 0) return;
    FocusScope.of(context).unfocus();
    setState(() {
      busy = true;
      error = null;
    });
    try {
      bool stored;
      try {
        stored = await _link();
      } on DeckError catch (e) {
        if (!active) return;
        final first = pin.isEmpty && (e.code == 'trustCert' || e.code == 'trustHost');
        if (!first && e.code != 'pinChanged') rethrow;
        if (!await _trust(e) || !active) return;
        stored = await _link();
      }
      if (!mounted || !active) return;
      final from = widget.from;
      final nav = Navigator.of(context)..popUntil((r) => r.isFirst || identical(r, from));
      // 已经连上，但刚才的选择没有写进存储，下次打开时的登录状态会不一样，当场说明。
      if (!stored) await showIssue(nav.context, const DeckError('storage'));
    } on DeckError catch (e) {
      if (!active) return;
      if (e.code == 'needURL' && target.ssh) needURL = true;
      error = e;
    } catch (_) {
      if (active) error = const DeckError('failed');
    } finally {
      if (mounted && !left) setState(() => busy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final w = context.w;
    final wait = fleet.retryIn(target);
    final locked = busy || picking;
    final issue = error;
    return PopScope<void>(
      // 路由退出动画期间仍然 mounted，返回时立即撤销请求。
      onPopInvokedWithResult: (popped, _) {
        if (popped) _leave();
      },
      child: Screen(
        actions: [
          Pill(
            wait > 0 ? w.connectWait(n: wait) : w.connect,
            big: true,
            tone: Tone.solid,
            busy: busy,
            onTap: wait > 0 || locked ? null : _submit,
          ),
        ],
        children: [
          StepTitle(target.ssh ? w.sshAuth : w.connectPassword, note: target.authority, mono: true),
          if (target.ssh) ...[
            _AuthOptions(keyAuth, locked ? null : _switch),
            if (keyAuth) ...[
              const SizedBox(height: 14),
              Rows([
                Line(
                  w.sshPickKey,
                  icon: 'key',
                  value: keyData == null ? null : w.sshKeyChosen,
                  onTap: locked ? null : _pickKey,
                ),
              ]),
              Field(
                w.sshPassphrase,
                passphrase,
                hint: w.optional,
                secret: true,
                enabled: !locked,
                onSubmit: _submit,
              ),
            ],
          ],
          if (!keyAuth)
            Field(
              target.ssh ? w.sshPassword : w.connectPasswordLabel,
              password,
              secret: true,
              enabled: !locked,
              onSubmit: _submit,
            ),
          if (needURL)
            Field(
              w.sshLocalUrl,
              localURL,
              hint: w.sshLocalUrlHint,
              secret: true,
              enabled: !locked,
              onSubmit: _submit,
            ),
          Field(w.connectName, name, hint: w.optional, max: 50, enabled: !locked, onSubmit: _submit),
          if (target.plain) ...[const SizedBox(height: 16), Notice(w.connectPlain)],
          const SizedBox(height: 8),
          SwitchLine(w.connectRemember, keep, locked ? null : (value) => setState(() => keep = value)),
          if (target.ssh) Footnote(w.sshLinuxOnly),
          if (issue != null) ...[const SizedBox(height: 12), Notice(issueText(w, issue), danger: true)],
        ],
      ),
    );
  }
}
