// Theme Studio's right pane: the token editor. Colours for Day and Night with the WCAG AA contrast
// result of every text pair (the same pairs and 4.5:1 rule the server and the apps check), service
// tab colours, type, shape, buttons, motion, feel and splash. Edits change the tokens map in place
// and the preview redraws at once; nothing is saved until "Save draft".

import 'package:flutter/material.dart';
import 'package:hl_kit/hl_kit.dart';

import '../ui.dart';

/// paletteNames are the 16 colours of a palette with what each colours.
const List<(String, String)> paletteNames = <(String, String)>[
  ('canvas', 'Page background'),
  ('surface', 'Cards'),
  ('raised', 'Sheets and dock'),
  ('recess', 'Wells and search'),
  ('ink', 'Main text'),
  ('ink2', 'Second text'),
  ('muted', 'Quiet text'),
  ('accent', 'Brand / selected'),
  ('on_accent', 'Text on brand'),
  ('action_start', 'Main button start'),
  ('action_end', 'Main button end'),
  ('success', 'Done states'),
  ('warning', 'Needs attention'),
  ('danger', 'Errors'),
  ('sale', 'Real discounts'),
  ('link', 'Links'),
];

/// tabServices are the 17 services that may have their own tab colour.
const List<(String, String)> tabServices = <(String, String)>[
  ('essentials', 'Essentials'),
  ('electronics', 'Electronics & Mobiles'),
  ('fashion', 'Fashion'),
  ('stationery_toys', 'Stationery & Toys'),
  ('home', 'Home & More'),
  ('garden_farm', 'Garden & Farm'),
  ('grooming', 'Grooming'),
  ('repairs', 'Repairs'),
  ('pet_care', 'Pet Care'),
  ('parcel', 'Parcel'),
  ('transport', 'Transport & Shifting'),
  ('scrap', 'Scrap & Junk'),
  ('printing', 'Printing'),
  ('legal_docs', 'Legal & Docs'),
  ('healthcare', 'Healthcare'),
  ('community', 'Community'),
  ('food', 'Food'),
];

/// hexPattern is a #RRGGBB colour.
final RegExp hexPattern = RegExp(r'^#[0-9A-Fa-f]{6}$');

/// contrastResults lists every readable pair of a palette map with its ratio (null when a colour
/// is not written correctly yet).
List<(String, double)>? contrastResults(Map<String, dynamic> palette) {
  try {
    final HlPalette p = HlPalette.fromJson(palette);
    return p.readablePairs.entries.map((MapEntry<String, List<Color>> e) => (e.key, contrastRatio(e.value[0], e.value[1]))).toList();
  } on FormatException {
    return null;
  }
}

/// TokenEditor edits [tokens] in place and calls [onChanged] after every change.
class TokenEditor extends StatefulWidget {
  /// Creates the editor.
  const TokenEditor({super.key, required this.tokens, required this.enabled, required this.night, required this.onNight, required this.onChanged});

  /// tokens is the pack's token map (changed in place).
  final Map<String, dynamic> tokens;

  /// enabled is false for packs that are not drafts and for roles that may only look.
  final bool enabled;

  /// night shows the Night palette (shared with the preview).
  final bool night;

  /// onNight switches Day/Night.
  final ValueChanged<bool> onNight;

  /// onChanged runs after any edit.
  final VoidCallback onChanged;

  @override
  State<TokenEditor> createState() => _TokenEditorState();
}

class _TokenEditorState extends State<TokenEditor> {
  /// _text holds one text box per colour path ("day.ink", "tabs.food", "splash.background").
  final Map<String, TextEditingController> _text = <String, TextEditingController>{};

  @override
  void dispose() {
    for (final TextEditingController c in _text.values) {
      c.dispose();
    }
    super.dispose();
  }

  /// _group returns the nested map for [name], creating it when missing.
  Map<String, dynamic> _group(String name) {
    final Object? g = widget.tokens[name];
    if (g is Map<String, dynamic>) {
      return g;
    }
    final Map<String, dynamic> made = <String, dynamic>{};
    widget.tokens[name] = made;
    return made;
  }

  /// _set writes one value and redraws.
  void _set(Map<String, dynamic> into, String key, Object? value) {
    setState(() {
      if (value == null) {
        into.remove(key);
      } else {
        into[key] = value;
      }
    });
    widget.onChanged();
  }

  /// _controller is the text box of [path], filled from [value] the first time.
  TextEditingController _controller(String path, String value) => _text.putIfAbsent(path, () => TextEditingController(text: value));

  @override
  Widget build(BuildContext context) {
    final HlThemeData hl = context.hl;
    final String mode = widget.night ? 'night' : 'day';
    final Map<String, dynamic> palette = _group(mode);
    final List<(String, double)>? contrast = contrastResults(palette);
    final Map<String, dynamic> type = _group('type');
    final Map<String, dynamic> shape = _group('shape');
    final Map<String, dynamic> buttons = _group('buttons');
    final Map<String, dynamic> motion = _group('motion');
    final Map<String, dynamic> splash = _group('splash');
    final Map<String, dynamic> tabs = _group('tabs');
    return Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
      _Section(
        title: 'Colours',
        trailing: SegmentedButton<bool>(
          key: const Key('palette-mode'),
          showSelectedIcon: false,
          segments: const <ButtonSegment<bool>>[
            ButtonSegment<bool>(value: false, label: Text('Day'), icon: Icon(Icons.light_mode_outlined)),
            ButtonSegment<bool>(value: true, label: Text('Night'), icon: Icon(Icons.dark_mode_outlined)),
          ],
          selected: <bool>{widget.night},
          onSelectionChanged: (Set<bool> v) => widget.onNight(v.first),
        ),
        children: <Widget>[
          for (final (String name, String label) in paletteNames)
            _ColourField(
              key: Key('colour-$mode-$name'),
              label: label,
              controller: _controller('$mode.$name', asString(palette[name])),
              enabled: widget.enabled,
              onChanged: (String v) => _set(palette, name, v.trim()),
            ),
        ],
      ),
      _Section(
        title: 'Can people read it? (${widget.night ? 'Night' : 'Day'})',
        children: <Widget>[
          if (contrast == null)
            Text('Write every colour like #F4741C to check contrast.', style: hl.type.caption)
          else ...<Widget>[
            Text('Every text pair needs at least ${minContrast.toStringAsFixed(1)}:1 (WCAG AA).', style: hl.type.caption),
            SizedBox(height: hl.space.xs),
            for (final (String pair, double ratio) in contrast)
              Padding(
                key: Key('contrast-$mode-$pair'),
                padding: EdgeInsets.symmetric(vertical: hl.space.xs / 2),
                child: Row(children: <Widget>[
                  Expanded(child: Text(pair, style: hl.type.body)),
                  Text('${ratio.toStringAsFixed(2)}:1', style: hl.type.label),
                  SizedBox(width: hl.space.sm),
                  ratio >= minContrast
                      ? Pill(text: 'Pass', colour: hl.colors.success, icon: Icons.check)
                      : Pill(text: 'Too faint', colour: hl.colors.danger, icon: Icons.close),
                ]),
              ),
          ],
        ],
      ),
      _Section(
        title: 'Service tab colours',
        children: <Widget>[
          Text('Optional. Empty uses the brand colour.', style: hl.type.caption),
          for (final (String key, String name) in tabServices)
            _ColourField(
              key: Key('tab-$key'),
              label: name,
              optional: true,
              controller: _controller('tabs.$key', asString(tabs[key])),
              enabled: widget.enabled,
              onChanged: (String v) => _set(tabs, key, v.trim().isEmpty ? null : v.trim()),
            ),
        ],
      ),
      _Section(title: 'Type and shape', children: <Widget>[
        _choice('Font', type, 'family', const <String>['Montserrat', 'Inter', 'Noto Sans Devanagari']),
        _slider('Text size', type, 'scale', 0.8, 1.4, 12),
        _slider('Corner roundness', shape, 'radius_scale', 0, 3, 30),
        _choice('Surfaces', widget.tokens, 'depth', const <String>['flat', 'soft', 'studio', 'glass']),
        _choice('Icons', widget.tokens, 'icons', const <String>['outline', '3d']),
      ]),
      _Section(title: 'Buttons', children: <Widget>[
        _choice('Style', buttons, 'style', const <String>['solid', 'gradient', 'raised', 'outline']),
        _choice('Shape', buttons, 'shape', const <String>['pill', 'rounded']),
        _choice('Label', buttons, 'label_case', const <String>['sentence', 'upper', 'title']),
        _choice('When pressed', buttons, 'press', const <String>['sink', 'scale', 'none']),
      ]),
      _Section(title: 'Motion and feel', children: <Widget>[
        _slider('Motion speed', motion, 'speed', 0.5, 2, 15),
        _choice('Page change', motion, 'transition', const <String>['fade', 'slide', 'shared_axis', 'scale']),
        _slider('Springiness', motion, 'spring', 0, 1, 10),
        _choice('Loading look', widget.tokens, 'loader', const <String>['shimmer', 'pulse', 'brand']),
        _choice('Vibration', widget.tokens, 'haptics', const <String>['off', 'light', 'medium']),
        _toggle('Sounds', widget.tokens, 'sound'),
        _toggle('Celebration moments', widget.tokens, 'celebration'),
      ]),
      _Section(title: 'Splash', children: <Widget>[
        _ColourField(
          key: const Key('splash-background'),
          label: 'Background',
          controller: _controller('splash.background', asString(splash['background'])),
          enabled: widget.enabled,
          onChanged: (String v) => _set(splash, 'background', v.trim()),
        ),
        _slider('Longest time (seconds)', splash, 'seconds', 0.1, 1.5, 14),
      ]),
    ]);
  }

  /// _choice is a drop-down of allowed values.
  Widget _choice(String label, Map<String, dynamic> into, String key, List<String> options) {
    final String value = asString(into[key]);
    return _Row(
      label: label,
      child: DropdownButton<String>(
        key: Key('token-$key'),
        isExpanded: true,
        value: options.contains(value) ? value : null,
        hint: const Text('Choose'),
        items: options.map((String o) => DropdownMenuItem<String>(value: o, child: Text(words(o)))).toList(),
        onChanged: widget.enabled ? (String? v) => _set(into, key, v) : null,
      ),
    );
  }

  /// _slider is a number in a range.
  Widget _slider(String label, Map<String, dynamic> into, String key, double min, double max, int divisions) {
    final Object? raw = into[key];
    final double value = (raw is num ? raw.toDouble() : min).clamp(min, max);
    return _Row(
      label: '$label  ${value.toStringAsFixed(2)}',
      child: Slider(
        key: Key('token-$key'),
        value: value,
        min: min,
        max: max,
        divisions: divisions,
        onChanged: widget.enabled ? (double v) => _set(into, key, double.parse(v.toStringAsFixed(2))) : null,
      ),
    );
  }

  /// _toggle is an on/off value.
  Widget _toggle(String label, Map<String, dynamic> into, String key) => _Row(
        label: label,
        child: Align(
          alignment: Alignment.centerRight,
          child: Switch(key: Key('token-$key'), value: asBool(into[key]), onChanged: widget.enabled ? (bool v) => _set(into, key, v) : null),
        ),
      );
}

/// _Section is one titled block of the editor.
class _Section extends StatelessWidget {
  const _Section({required this.title, required this.children, this.trailing});

  /// title names the block.
  final String title;

  /// children are its fields.
  final List<Widget> children;

  /// trailing sits right of the title.
  final Widget? trailing;

  @override
  Widget build(BuildContext context) {
    final HlThemeData hl = context.hl;
    return Padding(
      padding: EdgeInsets.only(bottom: hl.space.md),
      child: Panel(
        child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
          Row(children: <Widget>[
            Expanded(child: Text(title, style: hl.type.label)),
            ?trailing,
          ]),
          SizedBox(height: hl.space.sm),
          ...children,
        ]),
      ),
    );
  }
}

/// _Row is a label with its control.
class _Row extends StatelessWidget {
  const _Row({required this.label, required this.child});

  /// label names the value.
  final String label;

  /// child edits it.
  final Widget child;

  @override
  Widget build(BuildContext context) {
    final HlThemeData hl = context.hl;
    return Row(children: <Widget>[
      Expanded(flex: 5, child: Text(label, style: hl.type.body)),
      Expanded(flex: 6, child: child),
    ]);
  }
}

/// _ColourField is a swatch with its #RRGGBB text.
class _ColourField extends StatelessWidget {
  const _ColourField({super.key, required this.label, required this.controller, required this.enabled, required this.onChanged, this.optional = false});

  /// label says what the colour is for.
  final String label;

  /// controller holds the text.
  final TextEditingController controller;

  /// enabled allows typing.
  final bool enabled;

  /// onChanged gets every edit.
  final ValueChanged<String> onChanged;

  /// optional allows an empty value.
  final bool optional;

  @override
  Widget build(BuildContext context) {
    final HlThemeData hl = context.hl;
    return ListenableBuilder(
      listenable: controller,
      builder: (BuildContext context, _) {
        final String text = controller.text.trim();
        final bool ok = hexPattern.hasMatch(text);
        final bool error = !ok && !(optional && text.isEmpty);
        return Padding(
          padding: EdgeInsets.symmetric(vertical: hl.space.xs / 2),
          child: Row(children: <Widget>[
            Container(
              width: 24,
              height: 24,
              decoration: BoxDecoration(
                color: ok ? parseHexColour(text) : hl.colors.recess,
                shape: BoxShape.circle,
                border: Border.all(color: hl.colors.hairline),
              ),
            ),
            SizedBox(width: hl.space.sm),
            Expanded(flex: 5, child: Text(label, style: hl.type.body)),
            Expanded(
              flex: 4,
              child: TextField(
                controller: controller,
                enabled: enabled,
                maxLength: 7,
                onChanged: onChanged,
                style: hl.type.body,
                decoration: InputDecoration(
                  isDense: true,
                  counterText: '',
                  hintText: optional ? 'none' : '#RRGGBB',
                  errorText: error ? 'Like #F4741C' : null,
                  border: const OutlineInputBorder(),
                ),
              ),
            ),
          ]),
        );
      },
    );
  }
}
