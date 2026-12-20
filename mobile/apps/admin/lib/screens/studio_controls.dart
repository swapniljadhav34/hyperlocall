// The Studio's inline controls: everything is a picture or a tap, nothing opens a window (only
// uploading a picture and "Delete this?" do). Colours are dots plus a full colour picker, a
// gradient is two colours and a direction, sizes are buttons that snap, spacing is a box with
// sliders, words are typed in English with Hindi and Marathi optional, and "What it shows" /
// "When tapped, open" are tiles with a search list right under them.

import 'dart:async';

import 'package:flutter/foundation.dart' show kIsWeb;
import 'package:flutter/material.dart';
import 'package:hl_kit/hl_kit.dart';

import '../platform/pick.dart' as platform_pick;
import '../session.dart';
import '../tools.dart' show PickedFile;
import '../ui.dart' show errorText, showDone, words;
import 'form_inputs.dart';
import 'studio_pickers.dart' show appScreens, pagesSource, lookupSource;

// ---- Layout pieces ----

/// PanelCard is one white card of the Edit panel with a title.
class PanelCard extends StatelessWidget {
  /// Creates a card.
  const PanelCard({super.key, required this.title, required this.children, this.icon, this.hint = ''});

  /// title heads the card; hint is one line under it.
  final String title, hint;

  /// icon is shown before the title.
  final IconData? icon;

  /// children are the controls.
  final List<Widget> children;

  @override
  Widget build(BuildContext context) {
    final HlThemeData hl = context.hl;
    return Padding(
      padding: EdgeInsets.only(bottom: hl.space.md),
      child: Material(
        color: Colors.white,
        shape: RoundedRectangleBorder(
          borderRadius: BorderRadius.circular(18),
          side: const BorderSide(color: HlBrand.lavenderLine),
        ),
        child: Padding(
          padding: EdgeInsets.all(hl.space.md),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: <Widget>[
              Row(
                children: <Widget>[
                  if (icon != null) ...<Widget>[Icon(icon, size: 18, color: HlBrand.indigo), SizedBox(width: hl.space.sm)],
                  Expanded(child: Text(title, style: hl.type.label)),
                ],
              ),
              if (hint.isNotEmpty)
                Padding(
                  padding: const EdgeInsets.only(top: 2),
                  child: Text(hint, style: hl.type.caption.copyWith(color: hl.colors.muted)),
                ),
              SizedBox(height: hl.space.sm),
              ...children,
            ],
          ),
        ),
      ),
    );
  }
}

/// FieldLabel is a small label over a control.
class FieldLabel extends StatelessWidget {
  /// Creates a label.
  const FieldLabel(this.text, {super.key, this.example = ''});

  /// text is the label; example is a short "e.g." after it.
  final String text, example;

  @override
  Widget build(BuildContext context) {
    final HlThemeData hl = context.hl;
    return Padding(
      padding: const EdgeInsets.only(top: 8, bottom: 4),
      child: Text.rich(
        TextSpan(
          children: <InlineSpan>[
            TextSpan(
              text: text,
              style: hl.type.caption.copyWith(color: hl.colors.ink2, fontWeight: FontWeight.w600),
            ),
            if (example.isNotEmpty)
              TextSpan(
                text: '   e.g. $example',
                style: hl.type.caption.copyWith(color: hl.colors.muted),
              ),
          ],
        ),
      ),
    );
  }
}

/// ChipPick is a row of chips; one is chosen.
class ChipPick<T> extends StatelessWidget {
  /// Creates the chips.
  const ChipPick({super.key, required this.options, required this.value, required this.onChanged, this.enabled = true});

  /// options are (value, label, icon) in order.
  final List<(T, String, IconData?)> options;

  /// value is the chosen one.
  final T value;

  /// onChanged gets the tapped one.
  final ValueChanged<T> onChanged;

  /// enabled is false when the page can't change.
  final bool enabled;

  @override
  Widget build(BuildContext context) {
    return Wrap(
      spacing: 6,
      runSpacing: 6,
      children: <Widget>[
        for (final (T v, String label, IconData? icon) in options)
          ChoiceChip(
            avatar: icon == null ? null : Icon(icon, size: 16, color: v == value ? Colors.white : HlBrand.indigo),
            label: Text(label),
            selected: v == value,
            showCheckmark: false,
            selectedColor: HlBrand.indigo,
            backgroundColor: Colors.white,
            side: BorderSide(color: v == value ? HlBrand.indigo : HlBrand.lavenderLine),
            labelStyle: TextStyle(color: v == value ? Colors.white : HlBrand.indigo, fontWeight: FontWeight.w600, fontSize: 13),
            visualDensity: VisualDensity.compact,
            onSelected: enabled ? (_) => onChanged(v) : null,
          ),
      ],
    );
  }
}

/// SnapSlider is a slider that snaps to good values and says the value in words.
class SnapSlider extends StatelessWidget {
  /// Creates the slider over [stops] (sorted).
  const SnapSlider({super.key, required this.stops, required this.value, required this.onChanged, this.unit = '', this.enabled = true, this.label = ''});

  /// stops are the values it snaps to.
  final List<int> stops;

  /// value is the current value (snapped to the nearest stop for the knob).
  final int value;

  /// onChanged gets the new value while dragging.
  final ValueChanged<int> onChanged;

  /// unit follows the number ("px", "%", " s"); label goes before it.
  final String unit, label;

  /// enabled is false when the page can't change.
  final bool enabled;

  int get _index {
    int best = 0;
    for (int i = 0; i < stops.length; i++) {
      if ((stops[i] - value).abs() < (stops[best] - value).abs()) {
        best = i;
      }
    }
    return best;
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData hl = context.hl;
    return Row(
      children: <Widget>[
        if (label.isNotEmpty)
          SizedBox(
            width: 70,
            child: Text(label, style: hl.type.caption.copyWith(color: hl.colors.ink2)),
          ),
        Expanded(
          child: Slider(
            value: _index.toDouble(),
            max: (stops.length - 1).toDouble(),
            divisions: stops.length > 1 ? stops.length - 1 : null,
            activeColor: HlBrand.indigo,
            inactiveColor: HlBrand.lavenderLine,
            onChanged: enabled ? (double v) => onChanged(stops[v.round()]) : null,
          ),
        ),
        SizedBox(
          width: 52,
          child: Text('$value$unit', textAlign: TextAlign.end, style: hl.type.label),
        ),
      ],
    );
  }
}

/// SwitchRow is an on/off line with words.
class SwitchRow extends StatelessWidget {
  /// Creates the line.
  const SwitchRow({super.key, required this.title, required this.value, required this.onChanged, this.hint = '', this.enabled = true});

  /// title says what it turns on; hint explains.
  final String title, hint;

  /// value is on or off.
  final bool value;

  /// onChanged gets the new value.
  final ValueChanged<bool> onChanged;

  /// enabled is false when the page can't change.
  final bool enabled;

  @override
  Widget build(BuildContext context) {
    final HlThemeData hl = context.hl;
    return SwitchListTile(
      contentPadding: EdgeInsets.zero,
      dense: true,
      activeThumbColor: HlBrand.indigo,
      title: Text(title, style: hl.type.body),
      subtitle: hint.isEmpty ? null : Text(hint, style: hl.type.caption.copyWith(color: hl.colors.muted)),
      value: value,
      onChanged: enabled ? onChanged : null,
    );
  }
}

// ---- Colours ----

/// colourDots are the ready colours, in rainbow order.
const List<(String, String)> colourDots = <(String, String)>[
  ('#FFFFFF', 'White'),
  ('#F3EEFF', 'Lavender'),
  ('#E8F4FD', 'Sky'),
  ('#E8F7EE', 'Mint'),
  ('#FFF4E5', 'Cream'),
  ('#FDECEC', 'Blush'),
  // The brand palette (colorhunt 6367FF-8494FF-C9BEFF-FFDBFD) and its deep blue for words.
  ('#6367FF', 'Brand blue'),
  ('#8494FF', 'Periwinkle'),
  ('#C9BEFF', 'Lilac'),
  ('#FFDBFD', 'Pink blush'),
  ('#5558F0', 'Deep blue'),
  ('#924EBD', 'Mascot purple'),
  ('#E40068', 'Pink'),
  ('#E8453C', 'Red'),
  ('#F29900', 'Orange'),
  ('#FFB800', 'Yellow'),
  ('#0F9D58', 'Green'),
  ('#0B7A3E', 'Deep green'),
  ('#1B1530', 'Almost black'),
];

/// hexOf writes a colour as "#RRGGBB".
String hexOf(Color c) {
  String two(double v) => (v * 255).round().clamp(0, 255).toRadixString(16).padLeft(2, '0');
  return '#${two(c.r)}${two(c.g)}${two(c.b)}'.toUpperCase();
}

/// ColourPick is a colour: ready dots, "none", and a full picker (hue, shade, #code).
class ColourPick extends StatefulWidget {
  /// Creates the picker; [value] is "#RRGGBB" or "" (none / the usual).
  const ColourPick({super.key, required this.value, required this.onChanged, this.noneLabel = 'Usual', this.enabled = true});

  /// value is the chosen colour or "".
  final String value;

  /// onChanged gets the new colour ("" for none).
  final ValueChanged<String> onChanged;

  /// noneLabel names "no colour" ("Usual", "None").
  final String noneLabel;

  /// enabled is false when the page can't change.
  final bool enabled;

  @override
  State<ColourPick> createState() => _ColourPickState();
}

class _ColourPickState extends State<ColourPick> {
  bool _open = false;
  late final TextEditingController _hex = TextEditingController(text: widget.value);

  @override
  void didUpdateWidget(ColourPick old) {
    super.didUpdateWidget(old);
    if (widget.value != _hex.text) {
      _hex.text = widget.value;
    }
  }

  @override
  void dispose() {
    _hex.dispose();
    super.dispose();
  }

  HSLColor get _hsl => HSLColor.fromColor(legoColour(widget.value) ?? HlBrand.indigo);

  Widget _dot(String hex, String name, {bool none = false}) {
    final bool on = widget.value.toUpperCase() == hex.toUpperCase();
    final Color? c = legoColour(hex);
    return Tooltip(
      message: name,
      child: InkWell(
        customBorder: const CircleBorder(),
        onTap: widget.enabled ? () => widget.onChanged(hex) : null,
        child: Container(
          width: 28,
          height: 28,
          decoration: BoxDecoration(
            color: c ?? Colors.white,
            shape: BoxShape.circle,
            border: Border.all(color: on ? HlBrand.indigo : HlBrand.lavenderLine, width: on ? 3 : 1),
          ),
          child: none ? const Icon(FluentIcons.prohibited_24_regular, size: 16, color: HlBrand.lavenderLine) : null,
        ),
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData hl = context.hl;
    final bool custom = widget.value.isNotEmpty && !colourDots.any(((String, String) d) => d.$1.toUpperCase() == widget.value.toUpperCase());
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: <Widget>[
        Wrap(
          spacing: 6,
          runSpacing: 6,
          children: <Widget>[
            _dot('', widget.noneLabel, none: true),
            for (final (String hex, String name) in colourDots) _dot(hex, name),
            Tooltip(
              message: 'Any colour',
              child: InkWell(
                customBorder: const CircleBorder(),
                onTap: widget.enabled ? () => setState(() => _open = !_open) : null,
                child: Container(
                  width: 28,
                  height: 28,
                  decoration: BoxDecoration(
                    shape: BoxShape.circle,
                    gradient: const SweepGradient(colors: <Color>[Colors.red, Colors.yellow, Colors.green, Colors.cyan, Colors.blue, Colors.purple, Colors.red]),
                    border: Border.all(color: custom || _open ? HlBrand.indigo : Colors.white, width: custom || _open ? 3 : 1),
                  ),
                  child: const Icon(FluentIcons.add_24_regular, size: 14, color: Colors.white),
                ),
              ),
            ),
          ],
        ),
        if (_open) ...<Widget>[
          SizedBox(height: hl.space.sm),
          Container(
            height: 14,
            decoration: BoxDecoration(
              borderRadius: BorderRadius.circular(7),
              gradient: LinearGradient(colors: <Color>[for (int h = 0; h <= 360; h += 60) HSLColor.fromAHSL(1, h.toDouble(), 0.8, 0.5).toColor()]),
            ),
          ),
          Slider(
            value: _hsl.hue,
            max: 360,
            activeColor: _hsl.toColor(),
            onChanged: widget.enabled ? (double h) => widget.onChanged(hexOf(_hsl.withHue(h).withSaturation(_hsl.saturation < 0.1 ? 0.8 : _hsl.saturation).toColor())) : null,
          ),
          Row(
            children: <Widget>[
              Text('Light', style: hl.type.caption.copyWith(color: hl.colors.muted)),
              Expanded(
                child: Slider(
                  value: _hsl.lightness.clamp(0.05, 0.97),
                  min: 0.05,
                  max: 0.97,
                  activeColor: _hsl.toColor(),
                  onChanged: widget.enabled ? (double l) => widget.onChanged(hexOf(_hsl.withLightness(l).toColor())) : null,
                ),
              ),
              Text('Dark', style: hl.type.caption.copyWith(color: hl.colors.muted)),
            ],
          ),
          Row(
            children: <Widget>[
              Container(
                width: 36,
                height: 36,
                decoration: BoxDecoration(
                  color: legoColour(widget.value) ?? Colors.white,
                  borderRadius: BorderRadius.circular(10),
                  border: Border.all(color: HlBrand.lavenderLine),
                ),
              ),
              const SizedBox(width: 8),
              Expanded(
                child: TextField(
                  controller: _hex,
                  enabled: widget.enabled,
                  decoration: const InputDecoration(isDense: true, labelText: 'Colour code', hintText: '#5558F0'),
                  onSubmitted: (String v) {
                    final String h = v.trim().startsWith('#') ? v.trim() : '#${v.trim()}';
                    if (legoColour(h) != null) {
                      widget.onChanged(h.toUpperCase());
                    }
                  },
                ),
              ),
            ],
          ),
        ],
      ],
    );
  }
}

/// GradientPick is two colours and a direction, with a preview strip.
class GradientPick extends StatelessWidget {
  /// Creates the picker.
  const GradientPick({super.key, required this.from, required this.to, required this.angle, required this.onChanged, this.enabled = true});

  /// from and to are "#RRGGBB"; angle is down, across or diagonal.
  final String from, to, angle;

  /// onChanged gets (from, to, angle).
  final void Function(String from, String to, String angle) onChanged;

  /// enabled is false when the page can't change.
  final bool enabled;

  @override
  Widget build(BuildContext context) {
    final Color a = legoColour(from) ?? HlBrand.sky, b = legoColour(to) ?? HlBrand.headerEnd;
    final (Alignment, Alignment) dir = switch (angle) {
      'down' => (Alignment.topCenter, Alignment.bottomCenter),
      'across' => (Alignment.centerLeft, Alignment.centerRight),
      _ => (Alignment.topLeft, Alignment.bottomRight),
    };
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: <Widget>[
        Container(
          height: 44,
          decoration: BoxDecoration(
            borderRadius: BorderRadius.circular(12),
            gradient: LinearGradient(colors: <Color>[a, b], begin: dir.$1, end: dir.$2),
          ),
        ),
        const FieldLabel('From'),
        ColourPick(value: from, noneLabel: 'None', enabled: enabled, onChanged: (String v) => onChanged(v, to.isEmpty ? '#5558F0' : to, angle)),
        const FieldLabel('To'),
        ColourPick(value: to, noneLabel: 'None', enabled: enabled, onChanged: (String v) => onChanged(from.isEmpty ? '#6367FF' : from, v, angle)),
        const FieldLabel('Direction'),
        ChipPick<String>(
          enabled: enabled,
          value: angle.isEmpty ? 'diagonal' : angle,
          options: const <(String, String, IconData?)>[
            ('down', 'Top to bottom', FluentIcons.arrow_down_24_regular),
            ('across', 'Left to right', FluentIcons.arrow_right_24_regular),
            ('diagonal', 'Corner to corner', FluentIcons.arrow_down_right_24_regular),
          ],
          onChanged: (String v) => onChanged(from, to, v),
        ),
      ],
    );
  }
}

// ---- Words ----

/// WordsBox is words customers read: English, and Hindi and Marathi when wanted.
class WordsBox extends StatefulWidget {
  /// Creates the box; [value] is a string or {en, hi, mr}.
  const WordsBox({super.key, required this.value, required this.onChanged, this.example = '', this.enabled = true, this.maxLines = 1});

  /// value is the words now.
  final Object? value;

  /// onChanged gets {en, hi, mr}.
  final ValueChanged<Map<String, String>> onChanged;

  /// example is shown inside the empty box.
  final String example;

  /// enabled is false when the page can't change.
  final bool enabled;

  /// maxLines is how tall the box grows.
  final int maxLines;

  @override
  State<WordsBox> createState() => _WordsBoxState();
}

class _WordsBoxState extends State<WordsBox> {
  late final TextEditingController _en = TextEditingController(), _hi = TextEditingController(), _mr = TextEditingController();
  bool _more = false;

  Map<String, String> get _now {
    final Object? v = widget.value;
    if (v is Map) {
      return <String, String>{'en': asString(v['en']), 'hi': asString(v['hi']), 'mr': asString(v['mr'])};
    }
    return <String, String>{'en': asString(v), 'hi': '', 'mr': ''};
  }

  @override
  void initState() {
    super.initState();
    _sync();
    _more = _now['hi']!.isNotEmpty || _now['mr']!.isNotEmpty;
  }

  @override
  void didUpdateWidget(WordsBox old) {
    super.didUpdateWidget(old);
    _sync();
  }

  void _sync() {
    final Map<String, String> n = _now;
    for (final (TextEditingController c, String k) in <(TextEditingController, String)>[(_en, 'en'), (_hi, 'hi'), (_mr, 'mr')]) {
      if (c.text != n[k]) {
        c.text = n[k]!;
      }
    }
  }

  @override
  void dispose() {
    _en.dispose();
    _hi.dispose();
    _mr.dispose();
    super.dispose();
  }

  void _send() => widget.onChanged(<String, String>{'en': _en.text, 'hi': _hi.text, 'mr': _mr.text});

  @override
  Widget build(BuildContext context) {
    final HlThemeData hl = context.hl;
    InputDecoration deco(String label, String hint) => InputDecoration(
      isDense: true,
      labelText: label,
      hintText: hint,
      border: OutlineInputBorder(borderRadius: BorderRadius.circular(12)),
    );
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: <Widget>[
        TextField(controller: _en, enabled: widget.enabled, maxLines: widget.maxLines, minLines: 1, decoration: deco('English', widget.example), onChanged: (_) => _send()),
        if (_more) ...<Widget>[
          const SizedBox(height: 8),
          TextField(controller: _hi, enabled: widget.enabled, decoration: deco('हिंदी (optional)', 'Empty shows the English'), onChanged: (_) => _send()),
          const SizedBox(height: 8),
          TextField(controller: _mr, enabled: widget.enabled, decoration: deco('मराठी (optional)', 'Empty shows the English'), onChanged: (_) => _send()),
        ] else
          Align(
            alignment: Alignment.centerLeft,
            child: TextButton.icon(
              onPressed: () => setState(() => _more = true),
              icon: const Icon(FluentIcons.translate_24_regular, size: 16),
              label: Text('Add हिंदी and मराठी', style: hl.type.caption.copyWith(color: HlBrand.indigo)),
            ),
          ),
      ],
    );
  }
}

// ---- Pictures and the mascot ----

/// PictureGrid shows the uploaded pictures right in the panel; tap one to use it. In the browser
/// an Upload tile adds a new one.
class PictureGrid extends StatefulWidget {
  /// Creates the grid; [value] is the chosen picture id.
  const PictureGrid({super.key, required this.session, required this.value, required this.onChanged, this.enabled = true, this.allowNone = false});

  /// session calls the server.
  final Session session;

  /// value is the chosen picture id ("" for none).
  final String value;

  /// onChanged gets the tapped picture id.
  final ValueChanged<String> onChanged;

  /// enabled is false when the page can't change; allowNone shows a "No picture" tile.
  final bool enabled, allowNone;

  @override
  State<PictureGrid> createState() => _PictureGridState();
}

/// _pictures keeps the picture list for the session (refreshed after an upload).
Future<List<Map<String, dynamic>>>? _pictures;

class _PictureGridState extends State<PictureGrid> {
  bool _busy = false;

  Future<List<Map<String, dynamic>>> _load({bool again = false}) {
    if (again || _pictures == null) {
      _pictures = widget.session.api.get('/v1/media', query: <String, Object?>{'kind': 'image', 'limit': 100}).then((Map<String, dynamic> out) => asMapList(out['media']));
    }
    return _pictures!;
  }

  Future<void> _upload() async {
    final PickedFile? f = await platform_pick.pickFile(const <String>['.png', '.jpg', '.jpeg', '.webp']);
    if (f == null || !mounted) {
      return;
    }
    setState(() => _busy = true);
    try {
      final Map<String, dynamic> m = asMap((await widget.session.api.upload('/v1/media', fields: <String, String>{'kind': 'image', 'purpose': 'banner'}, filename: f.name, bytes: f.bytes))['media']);
      await _load(again: true);
      widget.onChanged(asString(m['id']));
    } on Object catch (e) {
      if (mounted) {
        showDone(context, errorText(e));
      }
    } finally {
      if (mounted) {
        setState(() => _busy = false);
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData hl = context.hl;
    return FutureBuilder<List<Map<String, dynamic>>>(
      future: _load(),
      builder: (BuildContext context, AsyncSnapshot<List<Map<String, dynamic>>> snap) {
        if (snap.hasError) {
          return Text(errorText(snap.error!), style: hl.type.caption.copyWith(color: hl.colors.danger));
        }
        if (!snap.hasData || _busy) {
          return const SizedBox(height: 80, child: Center(child: CircularProgressIndicator()));
        }
        final List<Map<String, dynamic>> items = snap.data!;
        Widget tile(Widget child, {bool on = false, VoidCallback? tap}) => InkWell(
          borderRadius: BorderRadius.circular(12),
          onTap: widget.enabled ? tap : null,
          child: Container(
            width: 76,
            height: 76,
            clipBehavior: Clip.antiAlias,
            decoration: BoxDecoration(
              color: HlBrand.lavender,
              borderRadius: BorderRadius.circular(12),
              border: Border.all(color: on ? HlBrand.indigo : HlBrand.lavenderLine, width: on ? 3 : 1),
            ),
            child: child,
          ),
        );
        return Wrap(
          spacing: 8,
          runSpacing: 8,
          children: <Widget>[
            if (kIsWeb)
              tile(
                Column(
                  mainAxisAlignment: MainAxisAlignment.center,
                  children: <Widget>[
                    const Icon(FluentIcons.arrow_upload_24_regular, color: HlBrand.indigo),
                    Text('Upload', style: hl.type.caption.copyWith(color: HlBrand.indigo)),
                  ],
                ),
                tap: _upload,
              ),
            if (widget.allowNone)
              tile(
                const Center(child: Icon(FluentIcons.prohibited_24_regular, color: HlBrand.lavenderLine)),
                on: widget.value.isEmpty,
                tap: () => widget.onChanged(''),
              ),
            for (final Map<String, dynamic> m in items) tile(HlMedia(MediaView.fromJson(m)), on: asString(m['id']) == widget.value, tap: () => widget.onChanged(asString(m['id']))),
            if (items.isEmpty)
              Text(kIsWeb ? 'No pictures yet. Upload one.' : 'No pictures yet. Upload pictures in the console in a browser first.', style: hl.type.caption.copyWith(color: hl.colors.muted)),
          ],
        );
      },
    );
  }
}

/// MascotGrid shows the mascot poses; tap one to use it.
class MascotGrid extends StatelessWidget {
  /// Creates the grid.
  const MascotGrid({super.key, required this.value, required this.onChanged, this.enabled = true, this.allowNone = true});

  /// value is the chosen pose key ("" for none).
  final String value;

  /// onChanged gets the tapped pose.
  final ValueChanged<String> onChanged;

  /// enabled is false when the page can't change; allowNone shows "No mascot".
  final bool enabled, allowNone;

  @override
  Widget build(BuildContext context) {
    final HlThemeData hl = context.hl;
    Widget tile(String key, Widget child) => Tooltip(
      message: key.isEmpty ? 'No mascot' : words(key),
      child: InkWell(
        borderRadius: BorderRadius.circular(12),
        onTap: enabled ? () => onChanged(key) : null,
        child: Container(
          width: 64,
          height: 64,
          padding: const EdgeInsets.all(4),
          decoration: BoxDecoration(
            color: Colors.white,
            borderRadius: BorderRadius.circular(12),
            border: Border.all(color: value == key ? HlBrand.indigo : HlBrand.lavenderLine, width: value == key ? 3 : 1),
          ),
          child: child,
        ),
      ),
    );
    Widget group(String title, Iterable<(String, String)> poses) => Padding(
      padding: const EdgeInsets.only(top: 6),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: <Widget>[
          Text(title, style: hl.type.label.copyWith(color: HlBrand.indigo)),
          const SizedBox(height: 4),
          Wrap(
            spacing: 6,
            runSpacing: 6,
            children: <Widget>[
              for (final (String k, String name) in poses)
                Tooltip(
                  message: words(name),
                  child: tile(
                    k,
                    IgnorePointer(
                      child: MascotView(pose: k, size: 54, motion: MascotMotion.still),
                    ),
                  ),
                ),
            ],
          ),
        ],
      ),
    );
    return SizedBox(
      height: 220,
      child: SingleChildScrollView(
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: <Widget>[
            if (allowNone) tile('', Center(child: Text('None', style: hl.type.caption))),
            // The new blue mascot moves on its own (each pose has its motion); the old purple one too.
            group('New mascot (animated)', <(String, String)>[for (final MascotIntent i in MascotIntent.all) (i.key, i.name)]),
            group('Old mascot', <(String, String)>[for (final String k in MascotPose.all) (k, k)]),
          ],
        ),
      ),
    );
  }
}

// ---- Search lists ----

/// InlineSearch is a search box with its results right under it; tap a result to choose it.
class InlineSearch extends StatefulWidget {
  /// Creates the list over [source]; [chosen] are the ids already picked (ticked).
  const InlineSearch({super.key, required this.source, required this.onPick, this.chosen = const <String>{}, this.height = 220});

  /// source finds the choices.
  final PickSource source;

  /// onPick gets the tapped choice.
  final ValueChanged<PickOption> onPick;

  /// chosen are the ids shown ticked.
  final Set<String> chosen;

  /// height is how tall the results are.
  final double height;

  @override
  State<InlineSearch> createState() => _InlineSearchState();
}

class _InlineSearchState extends State<InlineSearch> {
  final TextEditingController _q = TextEditingController();
  List<PickOption> _items = <PickOption>[];
  Object? _error;
  bool _loading = true;
  Timer? _wait;
  int _run = 0;

  @override
  void initState() {
    super.initState();
    _search();
  }

  @override
  void didUpdateWidget(InlineSearch old) {
    super.didUpdateWidget(old);
    if (old.source.what != widget.source.what) {
      _search();
    }
  }

  @override
  void dispose() {
    _wait?.cancel();
    _q.dispose();
    super.dispose();
  }

  Future<void> _search() async {
    final int run = ++_run;
    setState(() => _loading = true);
    try {
      final List<PickOption> got = await widget.source.search(_q.text.trim());
      if (mounted && run == _run) {
        setState(() {
          _items = got;
          _error = null;
          _loading = false;
        });
      }
    } on Object catch (e) {
      if (mounted && run == _run) {
        setState(() {
          _error = e;
          _loading = false;
        });
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData hl = context.hl;
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: <Widget>[
        TextField(
          controller: _q,
          decoration: InputDecoration(
            isDense: true,
            prefixIcon: const Icon(FluentIcons.search_24_regular, size: 18),
            hintText: widget.source.searchExample.isEmpty ? 'Search ${widget.source.what}' : 'Search ${widget.source.what}, ${widget.source.searchExample}',
            border: OutlineInputBorder(borderRadius: BorderRadius.circular(12)),
          ),
          onChanged: (_) {
            _wait?.cancel();
            _wait = Timer(const Duration(milliseconds: 250), _search);
          },
        ),
        const SizedBox(height: 6),
        Container(
          height: widget.height,
          decoration: BoxDecoration(
            borderRadius: BorderRadius.circular(12),
            border: Border.all(color: HlBrand.lavenderLine),
          ),
          child: _loading
              ? const Center(child: CircularProgressIndicator())
              : _error != null
              ? Center(
                  child: Text(errorText(_error!), style: hl.type.caption.copyWith(color: hl.colors.danger)),
                )
              : _items.isEmpty
              ? Center(
                  child: Text('Nothing matches.', style: hl.type.caption.copyWith(color: hl.colors.muted)),
                )
              : ListView.builder(
                  itemCount: _items.length,
                  itemBuilder: (BuildContext context, int i) {
                    final PickOption o = _items[i];
                    final bool on = widget.chosen.contains(o.id);
                    return ListTile(
                      dense: true,
                      leading: Icon(on ? FluentIcons.checkmark_circle_24_filled : FluentIcons.circle_24_regular, size: 20, color: on ? HlBrand.indigo : HlBrand.lavenderLine),
                      title: Text(o.label, maxLines: 1, overflow: TextOverflow.ellipsis),
                      subtitle: o.sub.isEmpty ? null : Text(o.sub, maxLines: 1, overflow: TextOverflow.ellipsis),
                      onTap: () => widget.onPick(o),
                    );
                  },
                ),
        ),
      ],
    );
  }
}

/// TileChoice is one big tile with an icon and words.
class TileChoice extends StatelessWidget {
  /// Creates the tile.
  const TileChoice({super.key, required this.icon, required this.label, required this.on, required this.onTap});

  /// icon and label show what it is.
  final IconData icon;
  final String label;

  /// on is true when chosen.
  final bool on;

  /// onTap chooses it (null: disabled).
  final VoidCallback? onTap;

  @override
  Widget build(BuildContext context) {
    final HlThemeData hl = context.hl;
    return InkWell(
      borderRadius: BorderRadius.circular(14),
      onTap: onTap,
      child: Container(
        width: 104,
        padding: const EdgeInsets.symmetric(vertical: 10, horizontal: 6),
        decoration: BoxDecoration(
          gradient: on ? const LinearGradient(colors: HlBrand.header) : null,
          color: on ? null : Colors.white,
          borderRadius: BorderRadius.circular(14),
          border: Border.all(color: on ? Colors.transparent : HlBrand.lavenderLine),
        ),
        child: Column(
          children: <Widget>[
            Icon(icon, size: 22, color: on ? Colors.white : HlBrand.indigo),
            const SizedBox(height: 4),
            Text(
              label,
              textAlign: TextAlign.center,
              maxLines: 2,
              style: hl.type.caption.copyWith(color: on ? Colors.white : hl.colors.ink, fontWeight: FontWeight.w600),
            ),
          ],
        ),
      ),
    );
  }
}

// ---- When tapped, open ----

/// tapTiles are the things a tap can open, as tiles (only places the app already knows).
const List<(String, String, IconData)> tapTiles = <(String, String, IconData)>[
  ('none', 'Nothing', FluentIcons.prohibited_24_regular),
  ('open_category', 'A category', FluentIcons.apps_24_regular),
  ('open_product', 'A product', FluentIcons.box_24_regular),
  ('open_store', 'A shop', FluentIcons.building_shop_24_regular),
  ('open_tag', 'A #tag', FluentIcons.number_symbol_24_regular),
  ('open_collection', 'A saved list', FluentIcons.text_bullet_list_ltr_24_regular),
  ('open_search', 'Search words', FluentIcons.search_24_regular),
  ('open_screen', 'Another page', FluentIcons.document_24_regular),
  ('open_service', 'A service', FluentIcons.grid_24_regular),
  ('deeplink', 'An app screen', FluentIcons.phone_24_regular),
  ('open_url', 'A web link', FluentIcons.globe_24_regular),
  ('add_to_cart', 'Add to basket', FluentIcons.cart_24_regular),
];

/// TapPick is "When tapped, open": tiles, then the list or words for the chosen one, inline.
class TapPick extends StatefulWidget {
  /// Creates the picker; [value] is the tap ({type, target}) or null.
  const TapPick({super.key, required this.session, required this.value, required this.onChanged, this.enabled = true, this.allowNone = true, this.note = ''});

  /// session calls the server.
  final Session session;

  /// value is the tap now.
  final Object? value;

  /// onChanged gets the new tap (null: no tap).
  final ValueChanged<Map<String, dynamic>?> onChanged;

  /// enabled is false when the page can't change; allowNone shows "Nothing".
  final bool enabled, allowNone;

  /// note is a line over the tiles (e.g. "Left as Nothing, the card opens its item").
  final String note;

  @override
  State<TapPick> createState() => _TapPickState();
}

class _TapPickState extends State<TapPick> {
  late String _type = _typeNow;
  late final TextEditingController _words = TextEditingController(text: asString(asMap(widget.value)['target']));

  String get _typeNow => asString(asMap(widget.value)['type'], widget.allowNone ? 'none' : 'open_search');

  @override
  void didUpdateWidget(TapPick old) {
    super.didUpdateWidget(old);
    if (asString(asMap(old.value)['type']) != asString(asMap(widget.value)['type'])) {
      _type = _typeNow;
    }
  }

  @override
  void dispose() {
    _words.dispose();
    super.dispose();
  }

  PickSource? _source(String type) {
    final Picks? p = Picks.current;
    return switch (type) {
      'open_category' => p?.category,
      'open_product' || 'add_to_cart' => p?.product,
      'open_store' => p?.store,
      'open_tag' => p?.tag,
      'open_service' => p?.service,
      'open_collection' => lookupSource(widget.session, 'list', 'saved list', example: 'Winter specials'),
      'open_screen' => pagesSource(widget.session),
      'deeplink' => PickSource.fixed(appScreens, what: 'screen'),
      _ => null,
    };
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData hl = context.hl;
    final Map<String, dynamic> now = asMap(widget.value);
    final String target = asString(now['target']);
    final PickSource? src = _source(_type);
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: <Widget>[
        if (widget.note.isNotEmpty)
          Padding(
            padding: const EdgeInsets.only(bottom: 8),
            child: Text(widget.note, style: hl.type.caption.copyWith(color: hl.colors.ink2)),
          ),
        Wrap(
          spacing: 6,
          runSpacing: 6,
          children: <Widget>[
            for (final (String type, String label, IconData icon) in tapTiles)
              if (widget.allowNone || type != 'none')
                TileChoice(
                  icon: icon,
                  label: label,
                  on: _type == type,
                  onTap: !widget.enabled
                      ? null
                      : () {
                          setState(() => _type = type);
                          if (type == 'none') {
                            widget.onChanged(widget.allowNone ? null : <String, dynamic>{'type': 'none'});
                          }
                        },
                ),
          ],
        ),
        if (_type != 'none') ...<Widget>[
          SizedBox(height: hl.space.sm),
          if (asString(now['type']) == _type && target.isNotEmpty)
            Container(
              padding: const EdgeInsets.all(10),
              decoration: BoxDecoration(color: HlBrand.lavender, borderRadius: BorderRadius.circular(12)),
              child: Row(
                children: <Widget>[
                  const Icon(FluentIcons.checkmark_circle_24_filled, color: HlBrand.indigo, size: 18),
                  const SizedBox(width: 8),
                  Expanded(
                    child: Text('Opens: ${_names[target] ?? target}', style: hl.type.body.copyWith(fontWeight: FontWeight.w600)),
                  ),
                ],
              ),
            ),
          const SizedBox(height: 8),
          if (src != null)
            InlineSearch(
              key: ValueKey<String>('tap-$_type'),
              source: src,
              chosen: <String>{if (asString(now['type']) == _type) target},
              onPick: (PickOption o) {
                _names[o.id] = o.label;
                widget.onChanged(<String, dynamic>{'type': _type, 'target': o.id});
              },
            )
          else
            Row(
              children: <Widget>[
                Expanded(
                  child: TextField(
                    controller: _words,
                    enabled: widget.enabled,
                    decoration: InputDecoration(
                      isDense: true,
                      labelText: _type == 'open_url' ? 'Web link (https)' : 'Search for',
                      hintText: _type == 'open_url' ? 'https://hyperlocall.in/offers' : 'fresh fruit',
                      border: OutlineInputBorder(borderRadius: BorderRadius.circular(12)),
                    ),
                    onSubmitted: (String v) => widget.onChanged(<String, dynamic>{'type': _type, 'target': v.trim()}),
                  ),
                ),
                const SizedBox(width: 8),
                FilledButton(onPressed: widget.enabled ? () => widget.onChanged(<String, dynamic>{'type': _type, 'target': _words.text.trim()}) : null, child: const Text('Use')),
              ],
            ),
        ],
      ],
    );
  }
}

/// _names remembers the names of picked things for the "Opens:" line.
final Map<String, String> _names = <String, String>{};

/// rememberName keeps the name of a picked id for the summaries.
void rememberName(String id, String name) => _names[id] = name;

/// nameOf is the remembered name of an id (the id itself when unknown).
String nameOf(String id) => _names[id] ?? id;

// ---- When it shows ----

/// WhenPick is when a block shows and to whom: from/until, time of day, who, and hide when empty.
/// It reads and writes the block's props show_from, show_until, show_hours, show_to, hide_empty.
class WhenPick extends StatefulWidget {
  /// Creates the picker over [props].
  const WhenPick({super.key, required this.props, required this.onChanged, this.enabled = true, this.hasItems = true});

  /// props are the block's props.
  final Map<String, dynamic> props;

  /// onChanged gets (key, value); a null value removes the setting.
  final void Function(String key, Object? value) onChanged;

  /// enabled is false when the page can't change; hasItems shows "Hide when empty".
  final bool enabled, hasItems;

  @override
  State<WhenPick> createState() => _WhenPickState();
}

class _WhenPickState extends State<WhenPick> {
  String _calendar = '';

  DateTime? _at(String k) => DateTime.tryParse(asString(widget.props[k]))?.toLocal();

  static String say(DateTime? t) {
    if (t == null) {
      return 'Not set';
    }
    String two(int n) => n.toString().padLeft(2, '0');
    const List<String> m = <String>['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec'];
    return '${t.day} ${m[t.month - 1]} ${t.year}, ${two(t.hour)}:${two(t.minute)}';
  }

  void _set(String k, DateTime? t) => widget.onChanged(k, t?.toUtc().toIso8601String());

  Widget _moment(String k, String label, List<(String, DateTime?)> quick) {
    final HlThemeData hl = context.hl;
    final DateTime? now = _at(k);
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: <Widget>[
        FieldLabel(label),
        Text(say(now), style: hl.type.body.copyWith(fontWeight: FontWeight.w600)),
        const SizedBox(height: 6),
        Wrap(
          spacing: 6,
          runSpacing: 6,
          children: <Widget>[
            for (final (String name, DateTime? t) in quick) ActionChip(label: Text(name), visualDensity: VisualDensity.compact, onPressed: widget.enabled ? () => _set(k, t) : null),
            ActionChip(
              avatar: const Icon(FluentIcons.calendar_24_regular, size: 16),
              label: const Text('Pick a day'),
              visualDensity: VisualDensity.compact,
              onPressed: widget.enabled ? () => setState(() => _calendar = _calendar == k ? '' : k) : null,
            ),
          ],
        ),
        if (_calendar == k) ...<Widget>[
          CalendarDatePicker(
            initialDate: now ?? DateTime.now(),
            firstDate: DateTime.now().subtract(const Duration(days: 1)),
            lastDate: DateTime.now().add(const Duration(days: 730)),
            onDateChanged: (DateTime d) => _set(k, DateTime(d.year, d.month, d.day, now?.hour ?? 9, now?.minute ?? 0)),
          ),
          FieldLabel('Time on that day'),
          SnapSlider(
            stops: <int>[for (int h = 0; h < 24; h++) h],
            value: now?.hour ?? 9,
            unit: ':00',
            enabled: widget.enabled,
            onChanged: (int h) {
              final DateTime base = now ?? DateTime.now();
              _set(k, DateTime(base.year, base.month, base.day, h));
            },
          ),
        ],
      ],
    );
  }

  @override
  Widget build(BuildContext context) {
    final DateTime n = DateTime.now();
    final DateTime today = DateTime(n.year, n.month, n.day);
    final List<dynamic> hours = widget.props['show_hours'] is List ? widget.props['show_hours'] as List<dynamic> : const <dynamic>[];
    final String span = hours.length == 2 ? '${asInt(hours[0])}-${asInt(hours[1])}' : '';
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: <Widget>[
        _moment('show_from', 'Starts showing', <(String, DateTime?)>[
          ('Now (no start)', null),
          ('Tomorrow 9 AM', today.add(const Duration(days: 1, hours: 9))),
          ('Next Monday', today.add(Duration(days: 8 - n.weekday, hours: 9))),
        ]),
        _moment('show_until', 'Stops showing', <(String, DateTime?)>[
          ('Never', null),
          ('Tonight 11:59 PM', today.add(const Duration(hours: 23, minutes: 59))),
          ('In 3 days', today.add(const Duration(days: 3, hours: 23, minutes: 59))),
          ('In a week', today.add(const Duration(days: 7, hours: 23, minutes: 59))),
        ]),
        const FieldLabel('Time of day'),
        ChipPick<String>(
          enabled: widget.enabled,
          value: span,
          options: const <(String, String, IconData?)>[
            ('', 'All day', FluentIcons.clock_24_regular),
            ('6-11', 'Morning', FluentIcons.weather_sunny_24_regular),
            ('11-16', 'Afternoon', FluentIcons.weather_sunny_low_24_regular),
            ('16-22', 'Evening', FluentIcons.weather_partly_cloudy_day_24_regular),
            ('22-6', 'Night', FluentIcons.weather_moon_24_regular),
          ],
          onChanged: (String v) {
            if (v.isEmpty) {
              widget.onChanged('show_hours', null);
            } else {
              final List<String> p = v.split('-');
              widget.onChanged('show_hours', <int>[int.parse(p[0]), int.parse(p[1])]);
            }
          },
        ),
        const FieldLabel('Who sees it'),
        ChipPick<String>(
          enabled: widget.enabled,
          value: asString(widget.props['show_to'], 'everyone').isEmpty ? 'everyone' : asString(widget.props['show_to'], 'everyone'),
          options: const <(String, String, IconData?)>[
            ('everyone', 'Everyone', FluentIcons.people_24_regular),
            ('new', 'New buyers', FluentIcons.person_add_24_regular),
            ('returning', 'Returning buyers', FluentIcons.person_heart_24_regular),
          ],
          onChanged: (String v) => widget.onChanged('show_to', v == 'everyone' ? null : v),
        ),
        if (widget.hasItems)
          SwitchRow(
            title: 'Hide when it has no items',
            hint: 'No empty rows on the page.',
            value: widget.props['hide_empty'] == true,
            enabled: widget.enabled,
            onChanged: (bool v) => widget.onChanged('hide_empty', v ? true : null),
          ),
      ],
    );
  }
}

/// PanelTabs is the Content · Style · Link · When switch: icon above a short word, so the words
/// never break in half on a narrow panel.
class PanelTabs extends StatelessWidget {
  /// Creates the switch.
  const PanelTabs({super.key, required this.tabs, required this.value, required this.onChanged});

  /// tabs are (key, word, icon).
  final List<(String, String, IconData)> tabs;

  /// value is the open tab's key.
  final String value;

  /// onChanged gets the tapped tab's key.
  final ValueChanged<String> onChanged;

  @override
  Widget build(BuildContext context) {
    final HlThemeData hl = context.hl;
    return Container(
      padding: const EdgeInsets.all(3),
      decoration: BoxDecoration(color: Colors.white, borderRadius: BorderRadius.circular(16), border: Border.all(color: HlBrand.lavenderLine)),
      child: Row(children: <Widget>[
        for (final (String k, String label, IconData icon) in tabs)
          Expanded(
            child: Material(
              color: Colors.transparent,
              child: InkWell(
                borderRadius: BorderRadius.circular(13),
                onTap: () => onChanged(k),
                child: Ink(
                  padding: const EdgeInsets.symmetric(vertical: 6),
                  decoration: BoxDecoration(gradient: k == value ? const LinearGradient(colors: HlBrand.header) : null, borderRadius: BorderRadius.circular(13)),
                  child: Column(mainAxisSize: MainAxisSize.min, children: <Widget>[
                    Icon(icon, size: 18, color: k == value ? Colors.white : HlBrand.indigo),
                    const SizedBox(height: 2),
                    FittedBox(
                      fit: BoxFit.scaleDown,
                      child: Text(label, maxLines: 1, style: hl.type.caption.copyWith(color: k == value ? Colors.white : HlBrand.indigo, fontWeight: FontWeight.w700)),
                    ),
                  ]),
                ),
              ),
            ),
          ),
      ]),
    );
  }
}
