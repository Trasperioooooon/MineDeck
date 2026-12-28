import 'dart:async';
import 'dart:convert';

import 'package:flutter/cupertino.dart';
import 'package:flutter/services.dart';
import 'package:mobile_scanner/mobile_scanner.dart';

import 'bridge.dart';
import 'fleet.dart';
import 'local_setup.dart';
import 'models.dart';
import 'skin.dart';
import 'widgets.dart';
import 'words.dart';

Future<void> addHost(BuildContext context) async {
  final method = await choices(context, context.t('添加开服机'), {
    if (context.fleet.canCreate) 'local': context.t('用这台手机开服'),
    'lan': context.t('局域网'),
    'cloud': context.t('云服务器'),
  });
  if (method == null || !context.mounted) return;
  if (method == 'local') return showLocalSetup(context);
  await showConnection(context, method == 'lan' ? Access.lan : Access.https);
}

Future<void> showConnection(BuildContext context, Access mode, {Machine? existing, bool edit = false}) async {
  await Navigator.of(context).push(
    CupertinoPageRoute<void>(
      builder: (page) => ColoredBox(
        color: page.skin.bg,
        child: _Connection(mode: mode, existing: existing, edit: edit),
      ),
    ),
  );
}

class _Connection extends StatefulWidget {
  const _Connection({required this.mode, this.existing, this.edit = false});
  final Access mode;
  final Machine? existing;
  final bool edit;
  @override
  State<_Connection> createState() => _ConnectionState();
}

class _ConnectionState extends State<_Connection> {
  final name = TextEditingController(),
      address = TextEditingController(),
      password = TextEditingController(),
      user = TextEditingController(),
      port = TextEditingController(text: '22'),
      passphrase = TextEditingController(),
      localURL = TextEditingController();
  late Access mode;
  late Fleet fleet;
  Machine? draft;
  Uint8List? keyData;
  bool keyAuth = false, needUrl = false, busy = false;
  DeckError? error;
  Timer? tick;
  DateTime? retryAt;
  bool get fixed => widget.existing != null && !widget.edit;
  bool get ssh => mode == Access.ssh;
  bool get lan => mode == Access.lan;
  int get cooldown {
    final ms = retryAt?.difference(DateTime.now()).inMilliseconds ?? 0;
    return ms <= 0 ? 0 : (ms + 999) ~/ 1000;
  }

  @override
  void initState() {
    super.initState();
    mode = widget.mode;
    final p = widget.existing?.profile;
    if (p != null) {
      name.text = p.name;
      address.text = p.address;
      port.text = p.port.toString();
      user.text = p.user;
      keyAuth = p.keyAuth;
      retryAt = widget.existing?.retryAt;
      if (cooldown > 0) _countdown();
    }
  }

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    fleet = context.fleet;
  }

  @override
  void dispose() {
    if (draft != null) fleet.cancelAttempt(draft!);
    tick?.cancel();
    _clearKey();
    for (final c in [name, address, password, user, port, passphrase, localURL]) {
      c.dispose();
    }
    super.dispose();
  }

  void _countdown() {
    tick?.cancel();
    tick = Timer.periodic(const Duration(seconds: 1), (timer) {
      if (!mounted || cooldown == 0) timer.cancel();
      if (mounted) setState(() {});
    });
  }

  void _clearKey() {
    keyData?.fillRange(0, keyData!.length, 0);
    keyData = null;
  }

  void _select(Access next) {
    if (mode == next || busy) return;
    setState(() {
      mode = next;
      address.clear();
      password.clear();
      passphrase.clear();
      localURL.clear();
      needUrl = false;
      error = null;
      _clearKey();
    });
  }

  Future<void> _pickKey() async {
    try {
      final data = await const MethodChannel('cn.minedeck.mobile/key').invokeMethod<Uint8List>('pick');
      if (data == null) return;
      if (!mounted) {
        data.fillRange(0, data.length, 0);
        return;
      }
      setState(() {
        _clearKey();
        keyData = data;
        error = null;
      });
    } catch (_) {
      if (mounted) setState(() => error = const DeckError('badKey'));
    }
  }

  Future<void> _scan() async {
    final raw = await Navigator.of(
      context,
      rootNavigator: true,
    ).push<String>(CupertinoPageRoute(fullscreenDialog: true, builder: (_) => const _Scan()));
    if (!mounted || raw == null) return;
    try {
      final origin = parseAddress(Access.lan, raw, scanned: true);
      setState(() {
        address.text = origin;
        password.clear();
        error = null;
      });
    } on DeckError catch (e) {
      setState(() => error = e);
    }
  }

  Profile _profile() {
    final target = parseAddress(mode, address.text);
    final previous = widget.existing?.profile;
    final n = ssh ? int.tryParse(port.text) : 22;
    if (n == null || n < 1 || n > 65535 || ssh && user.text.trim().isEmpty) {
      throw const DeckError('badAddress');
    }
    if (ssh && keyAuth && keyData == null) throw const DeckError('badKey');
    if (!(ssh && keyAuth) && password.text.isEmpty) throw const DeckError('enterPassword');
    if (needUrl && localURL.text.trim().isEmpty) throw const DeckError('needURL');
    final unchanged = previous?.address == target && previous?.port == n && previous?.mode == mode;
    return Profile(
      id: previous?.id ?? newId(),
      name: name.text.trim().isEmpty ? (ssh ? target : Uri.parse(target).host) : name.text.trim(),
      address: target,
      mode: mode,
      user: ssh ? user.text.trim() : '',
      port: n,
      pin: unchanged ? previous!.pin : '',
      keyAuth: ssh && keyAuth,
    );
  }

  Future<void> _submit() async {
    if (busy || cooldown > 0) return;
    FocusScope.of(context).unfocus();
    setState(() {
      busy = true;
      error = null;
    });
    try {
      final profile = _profile();
      if (profile.plain &&
          !await confirm(
            context,
            context.t('连接未加密'),
            '${profile.address}\n${context.t("密码和会话将通过明文 HTTP 传输。仅在可信局域网内继续。")}',
            context.t('仅本次连接'),
          )) {
        return;
      }
      if (!mounted) return;
      final m = Machine(profile);
      draft = m;
      final credentials = <String, dynamic>{
        if (profile.plain) 'cleartext': true,
        if (profile.keyAuth) ...{
          'key': base64Encode(keyData!),
          'passphrase': passphrase.text,
        } else
          'password': password.text,
        if (ssh && needUrl) 'localURL': localURL.text.trim(),
      };
      Future<void> link([String? pin]) => fleet.connect(m, credentials, pin: pin, replacing: widget.existing);
      try {
        await link();
      } on DeckError catch (e) {
        if (e.code != 'trustHost' && e.code != 'trustCert') rethrow;
        final fingerprint = e.fingerprint;
        if (!mounted || fingerprint == null || profile.pin.isNotEmpty) return;
        final accepted = await confirm(
          context,
          context.t(ssh ? '核对主机密钥' : '核对证书指纹'),
          '${profile.authority}\n\n${ssh ? fingerprint : "SHA-256\n$fingerprint"}\n\n${context.t("请与开服机上的指纹核对。")}',
          context.t('指纹一致'),
        );
        if (!mounted || !accepted) return;
        await link(fingerprint);
      }
      if (!mounted) return;
      Navigator.of(context).pop();
    } on DeckError catch (e) {
      if (!mounted) return;
      error = e;
      if (e.code == 'needURL') needUrl = true;
      if (e.retryAfter != null) {
        retryAt = DateTime.now().add(Duration(seconds: e.retryAfter!));
        widget.existing?.retryAt = retryAt;
        _countdown();
      }
    } catch (_) {
      error = const DeckError('failed');
    } finally {
      if (mounted) setState(() => busy = false);
    }
  }

  Widget _input(
    String title,
    TextEditingController controller, {
    String? hint,
    bool secret = false,
    bool locked = false,
    TextInputType? keyboard,
    bool numeric = false,
    int? max,
  }) {
    final s = context.skin;
    return Semantics(
      container: true,
      child: Padding(
        padding: const EdgeInsets.symmetric(vertical: 4),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            Text(title, style: type(13, color: s.muted)),
            CupertinoTextField(
              controller: controller,
              readOnly: locked || busy,
              autocorrect: false,
              enableSuggestions: false,
              obscureText: secret,
              enableIMEPersonalizedLearning: !secret,
              placeholder: hint,
              placeholderStyle: type(16, color: s.muted),
              maxLength: max,
              keyboardType: numeric ? TextInputType.number : keyboard,
              textInputAction: secret ? TextInputAction.done : TextInputAction.next,
              onSubmitted: secret ? (_) => _submit() : null,
              inputFormatters: numeric ? [FilteringTextInputFormatter.digitsOnly] : null,
              padding: const EdgeInsets.symmetric(vertical: 11),
              decoration: null,
              style: type(17, color: s.ink),
              cursorColor: s.solid,
              clearButtonMode: secret || locked || busy
                  ? OverlayVisibilityMode.never
                  : OverlayVisibilityMode.editing,
            ),
          ],
        ),
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    final t = context.t;
    final p = widget.existing?.profile;
    return Column(
      children: [
        Header(p != null ? t(widget.edit ? '编辑连接' : '重新连接') : t(lan ? '局域网' : '云服务器')),
        Expanded(
          child: ScrollBody([
            if (lan && !fixed) ...[
              Hint(t('电脑端「设置 → 手机远程管理」')),
              gap,
              Pill(
                t('扫描二维码'),
                tone: Tone.subtle,
                glyph: CupertinoIcons.qrcode_viewfinder,
                wide: true,
                onTap: busy ? null : _scan,
              ),
              gap,
            ],
            if (!lan && !fixed) ...[
              Segments(
                ['HTTPS', t('SSH 通道')],
                ssh ? 1 : 0,
                (i) => _select(i == 0 ? Access.https : Access.ssh),
              ),
              gap,
            ],
            Group([
              _input(t('开服机名称'), name, hint: t('可选'), locked: fixed, max: 50),
              _input(
                t(ssh ? 'SSH 主机' : '管理地址'),
                address,
                locked: fixed,
                keyboard: TextInputType.url,
                hint: ssh
                    ? t('主机名或 IP')
                    : lan
                    ? t('局域网 IP 或网址')
                    : 'https://',
              ),
              if (ssh) ...[
                _input(t('端口'), port, locked: fixed, numeric: true, max: 5),
                _input(t('SSH 用户'), user, locked: fixed),
              ],
            ]),
            gap,
            if (ssh) ...[
              Segments([t('密码'), t('SSH 密钥')], keyAuth ? 1 : 0, (i) {
                if (busy || keyAuth == (i == 1)) return;
                setState(() {
                  keyAuth = i == 1;
                  password.clear();
                  passphrase.clear();
                  error = null;
                  _clearKey();
                });
              }),
              gap,
            ],
            Group([
              if (ssh && keyAuth) ...[
                Option(
                  t(keyData == null ? '选择私钥' : '重新选择私钥'),
                  glyph: CupertinoIcons.lock_shield,
                  note: keyData == null ? null : t('已选择'),
                  onTap: busy ? null : _pickKey,
                ),
                _input(t('私钥口令'), passphrase, hint: t('可选'), secret: true),
              ] else
                _input(t(ssh ? 'SSH 密码' : '访问密码'), password, secret: true),
              if (needUrl && ssh) _input(t('本机管理地址'), localURL, hint: t('粘贴 minedeck url 输出'), secret: true),
            ]),
            const SizedBox(height: 8),
            if (ssh) Hint(t('仅连接已安装 MineDeck 的 Linux 主机。')),
            if (error != null) ...[const SizedBox(height: 8), Hint(context.issue(error!), error: true)],
            gap,
            Pill(
              cooldown > 0 ? t('请等待 {n} 秒', {'n': '$cooldown'}) : t('连接'),
              glyph: CupertinoIcons.link,
              wide: true,
              busy: busy,
              tone: Tone.primary,
              onTap: cooldown > 0 ? null : _submit,
            ),
          ]),
        ),
      ],
    );
  }
}

class _Scan extends StatefulWidget {
  const _Scan();
  @override
  State<_Scan> createState() => _ScanState();
}

class _ScanState extends State<_Scan> {
  bool finished = false;

  @override
  Widget build(BuildContext context) => CupertinoPageScaffold(
    backgroundColor: CupertinoColors.black,
    child: SafeArea(
      child: Column(
        children: [
          Row(
            children: [
              CupertinoButton(
                onPressed: () => Navigator.pop(context),
                child: Text(context.t('取消'), style: type(17, color: CupertinoColors.white)),
              ),
              Expanded(
                child: Text(
                  context.t('扫描二维码'),
                  style: type(17, color: CupertinoColors.white),
                  textAlign: TextAlign.center,
                ),
              ),
              const SizedBox(width: 68),
            ],
          ),
          Expanded(
            child: MobileScanner(
              // 由插件持有控制器，进入后台自动停用相机，回到前台再恢复。
              tapToFocus: true,
              onDetect: (capture) {
                final raw = capture.barcodes
                    .where((b) => b.format == BarcodeFormat.qrCode)
                    .firstOrNull
                    ?.rawValue;
                if (raw == null || finished || !mounted) return;
                finished = true;
                Navigator.pop(context, raw);
              },
              errorBuilder: (context, _) => Center(
                child: Padding(
                  padding: const EdgeInsets.all(18),
                  child: Column(
                    mainAxisSize: MainAxisSize.min,
                    children: [
                      Text(context.t('相机不可用'), style: type(17, color: CupertinoColors.white)),
                      gap,
                      Pill(context.t('手动输入'), onTap: () => Navigator.pop(context)),
                    ],
                  ),
                ),
              ),
            ),
          ),
        ],
      ),
    ),
  );
}
