import 'dart:async';

import 'package:flutter/material.dart' show InputDecoration, TextField;
import 'package:flutter/services.dart';
import 'package:flutter/widgets.dart';

import 'ico.dart';
import 'skin.dart';

/// 所有能点的东西都经过这里：按下时叠一层底色，读屏能读出名称和是否可用。
class Tap extends StatefulWidget {
  const Tap({
    super.key,
    required this.child,
    this.onTap,
    this.label,
    this.shape = const RoundedRectangleBorder(),
    this.selected,
    this.toggled,
  });
  final Widget child;
  final VoidCallback? onTap;
  final String? label;
  final ShapeBorder shape;
  final bool? selected, toggled;

  @override
  State<Tap> createState() => _TapState();
}

class _TapState extends State<Tap> {
  bool down = false, focused = false;
  void _press(bool value) {
    if (down != value) setState(() => down = value);
  }

  @override
  Widget build(BuildContext context) {
    final s = context.skin;
    final enabled = widget.onTap != null;
    return Semantics(
      button: true,
      enabled: enabled,
      selected: widget.selected,
      toggled: widget.toggled,
      label: widget.label,
      excludeSemantics: widget.label != null,
      onTap: widget.label != null ? widget.onTap : null,
      child: FocusableActionDetector(
        enabled: enabled,
        onShowFocusHighlight: (value) => setState(() => focused = value),
        actions: {
          ActivateIntent: CallbackAction<ActivateIntent>(
            onInvoke: (_) {
              widget.onTap?.call();
              return null;
            },
          ),
        },
        child: GestureDetector(
          behavior: HitTestBehavior.opaque,
          onTapDown: enabled ? (_) => _press(true) : null,
          onTapUp: enabled ? (_) => _press(false) : null,
          onTapCancel: enabled ? () => _press(false) : null,
          onTap: widget.onTap,
          child: DecoratedBox(
            position: DecorationPosition.foreground,
            decoration: ShapeDecoration(
              color: down ? s.press : const Color(0x00000000),
              shape: focused && widget.shape is OutlinedBorder
                  ? (widget.shape as OutlinedBorder).copyWith(side: BorderSide(color: s.accent, width: 2))
                  : widget.shape,
            ),
            child: widget.child,
          ),
        ),
      ),
    );
  }
}

enum Tone { plain, soft, solid, danger, kill, text }

/// 胶囊按钮。[big] 是贴在屏幕底部或弹层里的主键，高 54，其余高 40。
class Pill extends StatelessWidget {
  const Pill(
    this.text, {
    super.key,
    this.icon,
    this.onTap,
    this.tone = Tone.plain,
    this.big = false,
    this.busy = false,
  });
  final String text;
  final String? icon;
  final VoidCallback? onTap;
  final Tone tone;
  final bool big, busy;

  @override
  Widget build(BuildContext context) {
    final s = context.skin;
    final off = onTap == null || busy;
    final (bg, fg) = switch (tone) {
      _ when off && tone != Tone.text => (s.control, s.muted),
      Tone.plain => (s.control, s.text),
      Tone.soft => (s.accentSubtle, s.accentText),
      Tone.solid => (s.accentSolid, s.onAccent),
      Tone.danger => (s.dangerSubtle, s.dangerText),
      Tone.kill => (s.dangerSolid, s.onDanger),
      Tone.text => (const Color(0x00000000), s.muted),
    };
    return Tap(
      onTap: off ? null : onTap,
      shape: const StadiumBorder(),
      child: Container(
        constraints: BoxConstraints(minHeight: big ? 54 : 44, minWidth: 44),
        padding: EdgeInsets.symmetric(horizontal: big ? 20 : 16, vertical: big ? 8 : 6),
        decoration: ShapeDecoration(color: bg, shape: const StadiumBorder()),
        child: Row(
          mainAxisSize: big ? MainAxisSize.max : MainAxisSize.min,
          mainAxisAlignment: MainAxisAlignment.center,
          children: [
            if (busy)
              Padding(
                padding: const EdgeInsets.only(right: 9),
                child: Pulse(color: fg),
              )
            else if (icon != null)
              Padding(
                padding: const EdgeInsets.only(right: 7),
                child: Ico(icon!, size: big ? 18 : 16, color: fg),
              ),
            Flexible(
              child: Text(
                text,
                textAlign: TextAlign.center,
                style: face(big ? Scale.body : Scale.sub, color: fg, weight: bold, height: 1.2),
              ),
            ),
          ],
        ),
      ),
    );
  }
}

/// 只有图标的键，点按区 44 见方，必须给读屏名称。
class IconKey extends StatelessWidget {
  const IconKey(
    this.icon,
    this.label,
    this.onTap, {
    super.key,
    this.tint = false,
    this.well = false,
    this.size = 44,
  });
  final String icon, label;
  final VoidCallback? onTap;
  final bool tint, well;
  final double size;

  @override
  Widget build(BuildContext context) {
    final s = context.skin;
    final shape = Corner.shape(size > 44 ? 17 : 15);
    return Tap(
      label: label,
      onTap: onTap,
      shape: shape,
      child: Container(
        width: size,
        height: size,
        alignment: Alignment.center,
        decoration: ShapeDecoration(
          color: tint
              ? (onTap == null ? s.well : s.accentSubtle)
              : well
              ? s.well
              : null,
          shape: shape,
        ),
        child: Ico(
          icon,
          size: 22,
          color: onTap == null
              ? s.faint
              : tint
              ? s.accentText
              : s.text,
        ),
      ),
    );
  }
}

/// 方形像素灯。[blink] 用于启动中、停止中，两帧交替。
class Lamp extends StatelessWidget {
  const Lamp(this.color, {super.key, this.halo, this.blink = false, this.size = 8});
  final Color color;
  final Color? halo;
  final bool blink;
  final double size;

  @override
  Widget build(BuildContext context) {
    final lamp = Container(
      width: size,
      height: size,
      decoration: BoxDecoration(
        color: color,
        boxShadow: [if (halo != null) BoxShadow(color: halo!, spreadRadius: 3)],
      ),
    );
    return blink ? _Frames(2, (_, i) => Opacity(opacity: i == 0 ? 1 : .3, child: lamp)) : lamp;
  }
}

/// 等待中的标记：三个小方块依次点亮。
class Pulse extends StatelessWidget {
  const Pulse({super.key, this.color, this.size = 6});
  final Color? color;
  final double size;

  @override
  Widget build(BuildContext context) {
    final c = color ?? context.skin.accent;
    return _Frames(
      3,
      (_, i) => Row(
        mainAxisSize: MainAxisSize.min,
        children: [
          for (var n = 0; n < 3; n++)
            Container(
              width: size,
              height: size,
              margin: EdgeInsets.only(left: n == 0 ? 0 : size / 2),
              color: c.withValues(alpha: c.a * (n == i ? 1 : .3)),
            ),
        ],
      ),
    );
  }
}

/// 逐帧切换，不做补间。减少动态效果时停在第一帧，页面被盖住或应用在后台时不计时。
class _Frames extends StatefulWidget {
  const _Frames(this.count, this.builder);
  final int count;
  final Widget Function(BuildContext, int) builder;
  @override
  State<_Frames> createState() => _FramesState();
}

class _FramesState extends State<_Frames> {
  Timer? timer;
  int frame = 0;

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    final run = !context.still && context.live;
    if (run && timer == null) {
      timer = Timer.periodic(const Duration(milliseconds: 420), (_) {
        setState(() => frame = (frame + 1) % widget.count);
      });
    } else if (!run) {
      timer?.cancel();
      timer = null;
      frame = 0;
    }
  }

  @override
  void dispose() {
    timer?.cancel();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) => widget.builder(context, frame);
}

/// 分段的像素进度条。[value] 为空表示不知道进度，方块来回走。
class PixelBar extends StatelessWidget {
  const PixelBar(this.value, {super.key});
  final double? value;
  static const cells = 24;

  Widget _row(BuildContext context, bool Function(int) lit) {
    final s = context.skin;
    return Row(
      children: [
        for (var i = 0; i < cells; i++)
          Expanded(
            child: Container(
              height: 10,
              margin: EdgeInsets.only(left: i == 0 ? 0 : 3),
              color: lit(i) ? s.accent : s.bar,
            ),
          ),
      ],
    );
  }

  @override
  Widget build(BuildContext context) => Semantics(
    value: value == null ? null : '${(value! * 100).round()}%',
    child: value == null
        ? _Frames(8, (context, f) => _row(context, (i) => i ~/ 3 == f))
        : _row(context, (i) => i < (value! * cells).round()),
  );
}

class Switcher extends StatelessWidget {
  const Switcher(this.on, {super.key});
  final bool on;
  @override
  Widget build(BuildContext context) {
    final s = context.skin;
    return AnimatedContainer(
      duration: context.still ? Duration.zero : const Duration(milliseconds: 200),
      width: 50,
      height: 30,
      padding: const EdgeInsets.all(4),
      alignment: on ? Alignment.centerRight : Alignment.centerLeft,
      decoration: ShapeDecoration(color: on ? s.accentSolid : s.track, shape: const StadiumBorder()),
      child: Container(
        width: 22,
        height: 22,
        decoration: BoxDecoration(
          shape: BoxShape.circle,
          color: on && s.dark ? s.onAccent : const Color(0xffffffff),
        ),
      ),
    );
  }
}

/// 一行文字加开关，整行可点。
class SwitchLine extends StatelessWidget {
  const SwitchLine(this.text, this.on, this.onChanged, {super.key});
  final String text;
  final bool on;
  final ValueChanged<bool>? onChanged;
  @override
  Widget build(BuildContext context) => Tap(
    onTap: onChanged == null ? null : () => onChanged!(!on),
    toggled: on,
    label: text,
    shape: Corner.shape(Corner.tile),
    child: Padding(
      padding: const EdgeInsets.symmetric(horizontal: 4, vertical: 10),
      child: Row(
        children: [
          Expanded(
            child: Text(text, style: face(Scale.body, color: context.skin.text)),
          ),
          const SizedBox(width: 12),
          Switcher(on),
        ],
      ),
    ),
  );
}

/// 带标签的输入框，高 56。
class Field extends StatelessWidget {
  const Field(
    this.label,
    this.controller, {
    super.key,
    this.hint,
    this.secret = false,
    this.enabled = true,
    this.mono = false,
    this.autofocus = false,
    this.numeric = false,
    this.max,
    this.keyboard,
    this.action,
    this.onSubmit,
    this.error,
  });
  final String label;
  final TextEditingController controller;
  final String? hint, error;
  final bool secret, enabled, mono, autofocus, numeric;
  final int? max;
  final TextInputType? keyboard;
  final TextInputAction? action;
  final VoidCallback? onSubmit;

  @override
  Widget build(BuildContext context) {
    final s = context.skin;
    return Padding(
      padding: const EdgeInsets.only(top: 18),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          // 输入框自己带着这个名称，读屏不重复读。
          ExcludeSemantics(
            child: Padding(
              padding: const EdgeInsets.fromLTRB(4, 0, 4, 7),
              child: Text(label, style: face(Scale.small, color: s.muted)),
            ),
          ),
          Focus(
            canRequestFocus: false,
            skipTraversal: true,
            child: Builder(
              builder: (context) => Container(
                constraints: const BoxConstraints(minHeight: 56),
                alignment: Alignment.centerLeft,
                padding: const EdgeInsets.symmetric(horizontal: 17),
                decoration: ShapeDecoration(
                  color: s.field,
                  shape: Corner.shape(
                    18,
                    side: Focus.of(context).hasFocus
                        ? BorderSide(color: error == null ? s.accent : s.danger, width: 2)
                        : BorderSide(color: error == null ? s.borderStrong : s.danger),
                  ),
                ),
                child: PlainInput(
                  controller,
                  label: label,
                  hint: hint,
                  secret: secret,
                  enabled: enabled,
                  mono: mono,
                  autofocus: autofocus,
                  keyboard: numeric ? TextInputType.number : keyboard,
                  formatters: [
                    if (numeric) FilteringTextInputFormatter.digitsOnly,
                    if (max != null) LengthLimitingTextInputFormatter(max),
                  ],
                  action: action ?? (onSubmit == null ? TextInputAction.next : TextInputAction.done),
                  onSubmit: onSubmit,
                ),
              ),
            ),
          ),
          if (error != null)
            Padding(
              padding: const EdgeInsets.fromLTRB(4, 7, 4, 0),
              child: Semantics(
                container: true,
                liveRegion: true,
                child: Text(error!, style: face(Scale.small, color: s.dangerText)),
              ),
            ),
        ],
      ),
    );
  }
}

/// 没有外框的输入，选择手柄和工具条随系统。地址、口令和命令一律不联想、不让输入法学习。
class PlainInput extends StatelessWidget {
  const PlainInput(
    this.controller, {
    super.key,
    required this.label,
    this.hint,
    this.secret = false,
    this.enabled = true,
    this.mono = false,
    this.autofocus = false,
    this.keyboard,
    this.formatters,
    this.action,
    this.onSubmit,
    this.keepFocus = false,
    this.focus,
  });
  final TextEditingController controller;
  final FocusNode? focus;
  final String label;
  final String? hint;
  final bool secret, enabled, mono, autofocus, keepFocus;
  final TextInputType? keyboard;
  final List<TextInputFormatter>? formatters;
  final TextInputAction? action;
  final VoidCallback? onSubmit;

  @override
  Widget build(BuildContext context) {
    final s = context.skin;
    return Semantics(
      container: true,
      label: label,
      child: TextField(
        controller: controller,
        focusNode: focus,
        enabled: enabled,
        autofocus: autofocus,
        obscureText: secret,
        autocorrect: false,
        enableSuggestions: false,
        enableIMEPersonalizedLearning: false,
        textCapitalization: TextCapitalization.none,
        keyboardType: keyboard,
        keyboardAppearance: s.dark ? Brightness.dark : Brightness.light,
        inputFormatters: formatters,
        textInputAction: action,
        // 控制台连续发命令时键盘不收起。
        onEditingComplete: keepFocus ? () {} : null,
        onSubmitted: onSubmit == null ? null : (_) => onSubmit!(),
        cursorColor: s.accent,
        style: face(17, color: enabled ? s.text : s.muted, mono: mono, height: 1.3),
        decoration: InputDecoration.collapsed(
          hintText: hint,
          hintStyle: face(17, color: s.muted.withValues(alpha: .8), height: 1.3),
        ),
      ),
    );
  }
}
