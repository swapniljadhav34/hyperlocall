// The Edit panel for one piece of a "Build your own" section: four tabs, all inline, no windows.
//   Content: its words, picture, mascot, and "What it shows" (its own items).
//   Style:   size (snaps), spacing (a box with sliders), background (colour, gradient or picture),
//            border, corner, shadow, words colour; for buttons their design and any colour.
//   Link:    "When tapped, open" as tiles with a search list.
//   When:    when the section shows and to whom.
// Every change goes straight to the running app on the phone; Undo takes it back.

import 'package:flutter/material.dart';
import 'package:hl_kit/hl_kit.dart';

import '../session.dart';
import '../ui.dart' show confirmAction, words;
import 'form_inputs.dart';
import 'studio_controls.dart';
import 'studio_pieces.dart';
import 'studio_pickers.dart' show lookupSource;

/// LegoPanel edits the piece at [path] of the custom section [block].
class LegoPanel extends StatefulWidget {
  /// Creates the panel.
  const LegoPanel({
    super.key,
    required this.session,
    required this.block,
    required this.path,
    required this.onChanged,
    required this.onSelect,
    this.enabled = true,
    this.controller,
    this.header,
    this.counts = const <String, int>{},
    this.onAdd,
    this.inCard = false,
  });

  /// session calls the server.
  final Session session;

  /// block is the whole custom section.
  final Map<String, dynamic> block;

  /// path is the chosen piece ("r" is the whole section).
  final String path;

  /// onChanged gets the whole changed block; [select] chooses another piece afterwards.
  final void Function(Map<String, dynamic> next, {String? select}) onChanged;

  /// onSelect chooses another piece of the section.
  final ValueChanged<String> onSelect;

  /// enabled is false when the page can't change.
  final bool enabled;

  /// controller scrolls the panel (a sheet on a phone).
  final ScrollController? controller;

  /// header is the block's own header (name, move, copy, remove).
  final Widget? header;

  /// counts are how many items each piece shows now, by path ('' for the section).
  final Map<String, int> counts;

  /// onAdd adds a new piece inside the chosen piece (or after it when it holds nothing).
  final ValueChanged<LegoPiece>? onAdd;

  /// inCard is true when the chosen piece is a card or sits in one (card parts fit there).
  final bool inCard;

  @override
  State<LegoPanel> createState() => _LegoPanelState();
}

class _LegoPanelState extends State<LegoPanel> {
  String _tab = 'content';

  Session get _s => widget.session;
  bool get _on => widget.enabled;
  Map<String, dynamic> get _root => asMap(asMap(widget.block['props'])['root']);
  Map<String, dynamic> get _n => legoAt(_root, widget.path) ?? const <String, dynamic>{};
  String get _kind => asString(_n['kind']);
  bool get _isTab => widget.path.split('.').last.startsWith('t');

  /// _change copies the block, lets [f] change the piece (and the block), and sends it.
  void _change(void Function(Map<String, dynamic> node, Map<String, dynamic> block, Map<String, dynamic> root) f, {String? select}) {
    if (!_on) {
      return;
    }
    final Map<String, dynamic> b = legoCopy(widget.block);
    final Map<String, dynamic> props = b['props'] is Map<String, dynamic> ? b['props'] as Map<String, dynamic> : <String, dynamic>{};
    b['props'] = props;
    final Map<String, dynamic> root = props['root'] is Map<String, dynamic> ? props['root'] as Map<String, dynamic> : <String, dynamic>{'kind': 'container', 'children': <Object>[]};
    props['root'] = root;
    final Map<String, dynamic>? node = legoAt(root, widget.path);
    if (node == null) {
      return;
    }
    f(node, b, root);
    widget.onChanged(b, select: select);
  }

  /// _set writes one setting ("" and null remove it: the usual look).
  void _set(String k, Object? v) => _change((Map<String, dynamic> n, _, _) {
    if (v == null || v == '') {
      n.remove(k);
    } else {
      n[k] = v;
    }
  });

  void _setMany(Map<String, Object?> kv) => _change((Map<String, dynamic> n, _, _) {
    kv.forEach((String k, Object? v) => v == null || v == '' ? n.remove(k) : n[k] = v);
  });

  /// _noSpace takes away a piece's inside space, outside space and the gap between its pieces.
  static const Map<String, Object?> _noSpace = <String, Object?>{
    'pad': 0,
    'pad_t': null,
    'pad_r': null,
    'pad_b': null,
    'pad_l': null,
    'margin': 0,
    'margin_t': null,
    'margin_r': null,
    'margin_b': null,
    'margin_l': null,
    'gap': 0,
  };

  /// _noSpaceInside takes the space away from this piece and every piece inside it.
  void _noSpaceInside() => _change((Map<String, dynamic> n, _, _) {
    void clear(Map<String, dynamic> m, {bool tab = false}) {
      // A tab is only a name and its pieces, so only its pieces lose their space.
      if (!tab) {
        _noSpace.forEach((String k, Object? v) => v == null ? m.remove(k) : m[k] = v);
      }
      for (final String list in <String>['children', 'tabs']) {
        final Object? kids = m[list];
        if (kids is List) {
          for (final Object? k in kids) {
            if (k is Map<String, dynamic>) {
              clear(k, tab: list == 'tabs');
            }
          }
        }
      }
    }

    clear(n);
  });

  // ---- Header: where it is and what to do with it ----

  Widget _crumbs(BuildContext context) {
    final HlThemeData hl = context.hl;
    final List<String> steps = widget.path.split('.');
    return Wrap(
      spacing: 2,
      runSpacing: 4,
      crossAxisAlignment: WrapCrossAlignment.center,
      children: <Widget>[
        for (int i = 0; i < steps.length; i++) ...<Widget>[
          if (i > 0) Icon(FluentIcons.chevron_right_24_regular, size: 14, color: hl.colors.muted),
          Builder(
            builder: (BuildContext c) {
              final String p = steps.sublist(0, i + 1).join('.');
              final Map<String, dynamic>? n = legoAt(_root, p);
              final String name = p == 'r' ? 'Whole section' : (n == null ? '?' : legoTitle(n, p));
              final bool last = i == steps.length - 1;
              final Widget label = Text(
                name.length > 22 ? '${name.substring(0, 21)}…' : name,
                style: hl.type.caption.copyWith(color: last ? hl.colors.ink : HlBrand.indigo, fontWeight: last ? FontWeight.w700 : FontWeight.w600),
              );
              if (last) {
                return Padding(padding: const EdgeInsets.symmetric(horizontal: 4, vertical: 4), child: label);
              }
              // A piece this one sits in: tap it to change that piece instead.
              return Tooltip(
                message: 'Change $name',
                child: Material(
                  color: HlBrand.lavender,
                  shape: const StadiumBorder(side: BorderSide(color: HlBrand.lavenderLine)),
                  child: InkWell(
                    customBorder: const StadiumBorder(),
                    onTap: () => widget.onSelect(p),
                    child: Padding(padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 4), child: label),
                  ),
                ),
              );
            },
          ),
        ],
      ],
    );
  }

  Widget _actions(BuildContext context) {
    final HlThemeData hl = context.hl;
    final String parent = legoParentPath(widget.path);
    final int i = legoIndex(widget.path);
    final Map<String, dynamic>? p = legoAt(_root, parent);
    final int brothers = p == null ? 0 : (_isTab ? (p['tabs'] as List<dynamic>? ?? const <dynamic>[]).length : legoKids(legoCopy(p)).length);
    final bool canMove = widget.path != 'r' && !_isTab;
    final bool hidden = _n['hidden'] == true;
    return Wrap(
      spacing: 2,
      children: <Widget>[
        IconButton(
          tooltip: 'Move up',
          onPressed: !_on || !canMove || i <= 0
              ? null
              : () => _change((_, _, Map<String, dynamic> root) {
                  final Map<String, dynamic>? n = legoRemove(root, widget.path);
                  if (n != null) {
                    legoInsert(root, parent, n, index: i - 1);
                  }
                }, select: '$parent.${i - 1}'),
          icon: const Icon(FluentIcons.arrow_up_24_regular, size: 20),
        ),
        IconButton(
          tooltip: 'Move down',
          onPressed: !_on || !canMove || i >= brothers - 1
              ? null
              : () => _change((_, _, Map<String, dynamic> root) {
                  final Map<String, dynamic>? n = legoRemove(root, widget.path);
                  if (n != null) {
                    legoInsert(root, parent, n, index: i + 1);
                  }
                }, select: '$parent.${i + 1}'),
          icon: const Icon(FluentIcons.arrow_down_24_regular, size: 20),
        ),
        IconButton(
          tooltip: 'Make a copy',
          onPressed: !_on || !canMove || legoCount(_root) >= 80
              ? null
              : () => _change((Map<String, dynamic> n, _, Map<String, dynamic> root) => legoInsert(root, parent, legoCopy(n), index: i + 1), select: '$parent.${i + 1}'),
          icon: const Icon(FluentIcons.copy_24_regular, size: 20),
        ),
        IconButton(
          tooltip: hidden ? 'Show it' : 'Hide it (keep it for later)',
          onPressed: !_on || widget.path == 'r' || _isTab ? null : () => _set('hidden', hidden ? null : true),
          icon: Icon(hidden ? FluentIcons.eye_off_24_regular : FluentIcons.eye_24_regular, size: 20),
        ),
        IconButton(
          tooltip: 'Delete it',
          onPressed: !_on || !canMove
              ? null
              : () async {
                  if (await confirmAction(context, title: 'Delete this?', lines: <String>['${legoTitle(_n, widget.path)} and everything inside it. Undo brings it back.'], confirmLabel: 'Delete')) {
                    _change((_, _, Map<String, dynamic> root) => legoRemove(root, widget.path), select: parent);
                  }
                },
          icon: Icon(FluentIcons.delete_24_regular, size: 20, color: hl.colors.danger),
        ),
      ],
    );
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData hl = context.hl;
    if (legoAt(_root, widget.path) == null) {
      return ListView(padding: EdgeInsets.all(hl.space.md), children: <Widget>[?widget.header, const Text('That piece is gone. Choose another in Layers.')]);
    }
    final bool hasLink = !_isTab && !<String>{'add_button', 'chips', 'tabs', 'input', 'spacer', 'divider', 'item_price', 'item_mrp', 'item_pack', 'item_discount'}.contains(_kind);
    final List<(String, String, IconData)> tabs = <(String, String, IconData)>[
      ('content', 'Content', FluentIcons.text_t_24_regular),
      if (!_isTab) ('style', 'Style', FluentIcons.paint_brush_24_regular),
      if (hasLink) ('link', 'Link', FluentIcons.link_24_regular),
      ('when', 'When', FluentIcons.calendar_clock_24_regular),
    ];
    if (!tabs.any(((String, String, IconData) t) => t.$1 == _tab)) {
      _tab = 'content';
    }
    return ListView(
      controller: widget.controller,
      padding: EdgeInsets.fromLTRB(hl.space.md, hl.space.sm, hl.space.md, hl.space.xxl),
      children: <Widget>[
        ?widget.header,
        _crumbs(context),
        Row(
          children: <Widget>[
            Icon(_isTab ? FluentIcons.tabs_24_regular : legoIcon(_kind), color: HlBrand.indigo),
            SizedBox(width: hl.space.sm),
            Expanded(
              child: Text(widget.path == 'r' ? 'Whole section' : legoTitle(_n, widget.path), maxLines: 1, overflow: TextOverflow.ellipsis, style: hl.type.heading),
            ),
          ],
        ),
        _actions(context),
        if (!_on) Text('This page cannot be changed right now.', style: hl.type.caption.copyWith(color: hl.colors.warning)),
        SizedBox(height: hl.space.sm),
        PanelTabs(tabs: tabs, value: _tab, onChanged: (String v) => setState(() => _tab = v)),
        SizedBox(height: hl.space.md),
        ...switch (_tab) {
          'style' => _style(context),
          'link' => _link(context),
          'when' => _when(context),
          _ => _content(context),
        },
      ],
    );
  }

  // ---- Content ----

  List<Widget> _content(BuildContext context) {
    final HlThemeData hl = context.hl;
    final Map<String, dynamic> n = _n;
    final List<Widget> out = <Widget>[];
    Widget wordsCard(String key, String title, String example, {int lines = 1}) => PanelCard(
      title: title,
      icon: FluentIcons.text_t_24_regular,
      children: <Widget>[WordsBox(value: n[key], example: example, enabled: _on, maxLines: lines, onChanged: (Map<String, String> v) => _set(key, v))],
    );
    if (_isTab) {
      return <Widget>[
        wordsCard('label', 'Tab name (or a big first line)', 'Trending'),
        wordsCard('sublabel', 'Small second line (optional)', 'Store'),
        PanelCard(
          title: 'Price tab (optional)',
          icon: FluentIcons.money_24_regular,
          hint: 'Shows the price as the big first line, like "₹9" over "Store". Leave the tab name empty to use it.',
          children: <Widget>[
            ChipPick<int>(
              enabled: _on,
              value: asInt(n['price_paise']),
              options: <(int, String, IconData?)>[
                (0, 'None', null),
                for (final int p in const <int>[900, 1900, 2900, 4900, 9900, 19900, 49900]) (p, formatRupees(p).replaceAll('.00', ''), null),
              ],
              onChanged: (int v) => _set('price_paise', v == 0 ? null : v),
            ),
          ],
        ),
        PanelCard(
          title: 'Picture, gif or mascot',
          icon: FluentIcons.image_24_regular,
          hint: 'Shown on the tab. A picture wins over the mascot.',
          children: <Widget>[
            PictureGrid(session: _s, value: asString(n['media_id']), allowNone: true, enabled: _on, onChanged: (String id) => _setMany(<String, Object?>{'media_id': id.isEmpty ? null : id, 'media': null})),
            const FieldLabel('Mascot'),
            MascotGrid(value: asString(n['mascot']), enabled: _on, onChanged: (String k) => _set('mascot', k)),
          ],
        ),
        PanelCard(
          title: 'Tab colours',
          icon: FluentIcons.color_24_regular,
          hint: 'Empty: the usual look. Two colours make a gradient.',
          children: <Widget>[
            const FieldLabel('Colour'),
            ColourPick(value: asString(n['bg_color']), noneLabel: 'Usual', enabled: _on, onChanged: (String v) => _set('bg_color', v)),
            const FieldLabel('Gradient: second colour'),
            ColourPick(value: asString(n['bg_end_color']), noneLabel: 'None', enabled: _on, onChanged: (String v) => _set('bg_end_color', v)),
            const FieldLabel('Words colour'),
            ColourPick(value: asString(n['text_color']), noneLabel: 'Usual', enabled: _on, onChanged: (String v) => _set('text_color', v)),
            const FieldLabel('Panel colour under it (folder tabs)'),
            ColourPick(value: asString(n['panel_color']), noneLabel: 'White', enabled: _on, onChanged: (String v) => _set('panel_color', v)),
          ],
        ),
      ];
    }
    switch (_kind) {
      case 'text':
        out.add(wordsCard('text', 'Words', 'Fresh fruit, delivered in 10 minutes', lines: 3));
        out.add(PanelCard(title: 'Size', icon: FluentIcons.text_font_size_24_regular, children: <Widget>[_sizeChips(), _alignChips()]));
      case 'badge':
        out.add(wordsCard('text', 'Badge words', 'New'));
        out.add(PanelCard(title: 'Small icon', children: <Widget>[_iconChips()]));
      case 'button':
        out.add(wordsCard('label', 'Button words', 'Shop now'));
        out.add(PanelCard(title: 'Size and icon', children: <Widget>[_sizeChips(three: true), const FieldLabel('Small icon'), _iconChips()]));
      case 'add_button':
        out.add(wordsCard('label', 'Button words (empty says ADD)', 'Buy'));
        out.add(PanelCard(title: 'Size and icon', children: <Widget>[_sizeChips(three: true), const FieldLabel('Small icon'), _iconChips()]));
      case 'picture':
        out.add(
          PanelCard(
            title: 'Picture',
            icon: FluentIcons.image_24_regular,
            hint: 'Tap one. Words, buttons and badges can go on top: add them while the picture is chosen.',
            children: <Widget>[
              PictureGrid(session: _s, value: asString(n['media_id']), enabled: _on, onChanged: (String id) => _set('media_id', id)),
              const FieldLabel('Fit'),
              ChipPick<String>(
                enabled: _on,
                value: asString(n['fit'], 'cover'),
                options: const <(String, String, IconData?)>[('cover', 'Fill the box', null), ('contain', 'Show all of it', null)],
                onChanged: (String v) => _set('fit', v),
              ),
              if (legoKids(legoCopy(n)).isNotEmpty) ...<Widget>[
                const FieldLabel('Words on it sit'),
                _alignChips(labels: const <String>['At the top', 'In the middle', 'At the bottom']),
              ],
            ],
          ),
        );
      case 'tip':
        out.add(wordsCard('text', 'Tip words', 'Tap a deal to save more', lines: 2));
        out.add(wordsCard('label', 'Second line (optional)', 'Ends tonight'));
        out.add(
          PanelCard(
            title: 'Shape and size',
            icon: FluentIcons.shapes_24_regular,
            children: <Widget>[
              ChipPick<String>(
                enabled: _on,
                value: asString(n['shape'], 'rounded'),
                options: const <(String, String, IconData?)>[
                  ('rounded', 'Rounded', FluentIcons.square_24_regular),
                  ('pill', 'Pill', FluentIcons.pill_24_regular),
                  ('square', 'Square', FluentIcons.square_24_regular),
                  ('circle', 'Circle', FluentIcons.circle_24_regular),
                  ('bubble', 'Speech bubble', FluentIcons.chat_24_regular),
                ],
                onChanged: (String v) => _set('shape', v == 'rounded' ? null : v),
              ),
              const FieldLabel('Words size'),
              _sizeChips(),
            ],
          ),
        );
        out.add(
          PanelCard(
            title: 'Picture or gif',
            icon: FluentIcons.image_24_regular,
            hint: 'Shown beside the words (png, webp or an animated gif).',
            children: <Widget>[
              PictureGrid(session: _s, value: asString(n['media_id']), allowNone: true, enabled: _on, onChanged: (String id) => _setMany(<String, Object?>{'media_id': id.isEmpty ? null : id, 'media': null})),
              const FieldLabel('Picture size'),
              SnapSlider(stops: const <int>[24, 32, 40, 48, 56, 64, 80, 100, 120], value: asInt(n['media_size'], 48), unit: ' px', enabled: _on, onChanged: (int v) => _set('media_size', v)),
            ],
          ),
        );
        out.add(
          PanelCard(
            title: 'Mascot',
            icon: FluentIcons.emoji_24_regular,
            hint: 'Tap the pose again to take the mascot away.',
            children: <Widget>[
              MascotGrid(value: asString(n['mascot']), enabled: _on, onChanged: (String k) => _set('mascot', k)),
              const FieldLabel('Mascot size'),
              SnapSlider(stops: const <int>[24, 32, 40, 44, 52, 64, 80, 100, 120], value: asInt(n['mascot_size'], 44), unit: ' px', enabled: _on, onChanged: (int v) => _set('mascot_size', v)),
              _alignChips(),
            ],
          ),
        );
      case 'mascot':
        out.add(
          PanelCard(
            title: 'Pose',
            icon: FluentIcons.emoji_24_regular,
            children: <Widget>[
              MascotGrid(value: asString(n['mascot']), allowNone: false, enabled: _on, onChanged: (String k) => _set('mascot', k)),
              _alignChips(),
            ],
          ),
        );
      case 'timer':
        out.add(wordsCard('text', 'Words before the clock', 'Sale ends in'));
        out.add(
          PanelCard(
            title: 'Ends',
            icon: FluentIcons.timer_24_regular,
            children: <Widget>[
              WhenPick(
                props: <String, dynamic>{'show_until': n['ends_at']},
                hasItems: false,
                enabled: _on,
                onChanged: (String k, Object? v) {
                  if (k == 'show_until' && v != null) {
                    _set('ends_at', v);
                  }
                },
              ),
            ],
          ),
        );
      case 'search':
        out.add(wordsCard('hint', 'Words in the box', 'Search for milk, bread…'));
        out.add(
          PanelCard(
            title: 'Searches for (optional)',
            children: <Widget>[
              TextField(
                controller: TextEditingController(text: legoText(n['text'])),
                enabled: _on,
                decoration: const InputDecoration(isDense: true, hintText: 'fruit (empty opens the search page)'),
                onSubmitted: (String v) => _set('text', v.trim()),
              ),
            ],
          ),
        );
      case 'input':
        out.add(wordsCard('label', 'Label over the box', 'What do you need?'));
        out.add(wordsCard('hint', 'Words in the box', 'Type here'));
      case 'chips':
        out.add(_chipsCard(context));
      case 'tabs':
        out.add(_tabsCard(context));
      case 'track':
        out.add(_trackCard(context));
      case 'container':
        out.add(
          PanelCard(
            title: 'Pieces inside',
            icon: FluentIcons.square_24_regular,
            hint: 'Add pieces from the left while this box is chosen.',
            children: <Widget>[
              ChipPick<String>(
                enabled: _on,
                value: asString(n['dir'], 'down'),
                options: const <(String, String, IconData?)>[('down', 'One under another', FluentIcons.arrow_down_24_regular), ('across', 'Side by side', FluentIcons.arrow_right_24_regular)],
                onChanged: (String v) => _set('dir', v == 'down' ? null : v),
              ),
              const FieldLabel('Line them up'),
              _alignChips(labels: const <String>['Start', 'Middle', 'End'], stretch: true),
            ],
          ),
        );
      case 'spacer':
        out.add(
          PanelCard(
            title: 'Space',
            children: <Widget>[
              SnapSlider(stops: const <int>[4, 8, 12, 16, 24, 32, 48, 64], value: asInt(n['height'], 12), unit: ' px', enabled: _on, onChanged: (int v) => _set('height', v)),
            ],
          ),
        );
      case 'item_photo':
        out.add(
          PanelCard(
            title: 'Photo',
            children: <Widget>[
              const FieldLabel('Fit'),
              ChipPick<String>(
                enabled: _on,
                value: asString(n['fit'], 'contain'),
                options: const <(String, String, IconData?)>[('contain', 'Show all of it', null), ('cover', 'Fill the box', null)],
                onChanged: (String v) => _set('fit', v),
              ),
            ],
          ),
        );
      case 'item_name' || 'item_pack' || 'item_price' || 'item_mrp':
        out.add(PanelCard(title: 'Words size', children: <Widget>[_sizeChips(), if (_kind == 'item_name') _alignChips()]));
      case 'item_discount' || 'divider':
        out.add(
          PanelCard(
            title: legoNames[_kind] ?? _kind,
            children: <Widget>[Text('Change its colours under Style.', style: hl.type.caption.copyWith(color: hl.colors.ink2))],
          ),
        );
    }
    if (legoListKinds.contains(_kind)) {
      out.add(_itemsCard(context));
    }
    if (_kind == 'grid' || _kind == 'category_tile') {
      out.add(
        PanelCard(
          title: 'How many in a row',
          children: <Widget>[
            ChipPick<int>(
              enabled: _on,
              value: asInt(n['columns'], _kind == 'grid' ? 3 : 4),
              options: const <(int, String, IconData?)>[(2, '2', null), (3, '3', null), (4, '4', null)],
              onChanged: (int v) => _set('columns', v),
            ),
          ],
        ),
      );
    }
    if (_kind == 'pager') {
      out.add(
        PanelCard(
          title: 'Sliding',
          children: <Widget>[SwitchRow(title: 'Slides by itself', value: n['auto'] != false, enabled: _on, onChanged: (bool v) => _set('auto', v ? null : false))],
        ),
      );
    }
    if (<String>{'product_rail', 'grid', 'pager', 'list'}.contains(_kind)) {
      out.add(_cardDesignCard(context));
    }
    if (_kind == 'product_card') {
      out.add(_cardDesignCard(context, self: true));
    }
    if (widget.path == 'r') {
      out.insert(
        0,
        PanelCard(
          title: 'Whole section',
          icon: FluentIcons.puzzle_piece_24_regular,
          hint: 'Choose a piece on the phone or in Layers to change it. Add pieces with "Add inside" below.',
          children: <Widget>[Text('${legoCount(_root)} of $legoMaxPieces pieces · ${legoListCount(_root)} of 6 own lists', style: hl.type.caption.copyWith(color: hl.colors.ink2))],
        ),
      );
    }
    if (out.isEmpty) {
      out.add(
        PanelCard(
          title: legoNames[_kind] ?? words(_kind),
          children: <Widget>[Text('Nothing to type here. Change its look under Style.', style: hl.type.caption)],
        ),
      );
    }
    final Widget? add = _addCard(context);
    if (add != null) {
      out.add(add);
    }
    return out;
  }

  /// _addCard is "Add inside" for a piece that holds pieces, else "Add next to it": only the pieces
  /// that fit here, one tap each.
  Widget? _addCard(BuildContext context) {
    final ValueChanged<LegoPiece>? add = widget.onAdd;
    if (add == null || !_on) {
      return null;
    }
    final bool inside = widget.path == 'r' || _isTab || legoHolders.contains(_kind);
    final List<LegoPiece> fit = <LegoPiece>[
      for (final LegoPiece p in legoPieces)
        if (p.design == null && p.node != null && (!p.part || widget.inCard)) p,
    ];
    final String here = widget.path == 'r' ? 'this section' : legoTitle(_n, widget.path);
    return PanelCard(
      title: inside ? 'Add inside' : 'Add next to it',
      icon: FluentIcons.add_square_24_regular,
      hint: inside ? 'Tap a piece to put it inside $here, or drag it onto the phone right where you want it.' : 'Tap a piece to put it after $here, or drag it onto the phone right where you want it.',
      children: <Widget>[
        Wrap(
          spacing: 6,
          runSpacing: 6,
          children: <Widget>[
            for (final LegoPiece p in fit)
              Draggable<LegoPiece>(
                dragAnchorStrategy: pointerDragAnchorStrategy,
                data: p,
                feedback: Material(
                  color: Colors.transparent,
                  child: Container(
                    padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 8),
                    decoration: BoxDecoration(
                      gradient: const LinearGradient(colors: HlBrand.header),
                      borderRadius: BorderRadius.circular(16),
                    ),
                    child: Row(
                      mainAxisSize: MainAxisSize.min,
                      children: <Widget>[
                        Icon(p.icon, color: Colors.white, size: 18),
                        const SizedBox(width: 6),
                        Text(
                          p.name,
                          style: const TextStyle(color: Colors.white, fontWeight: FontWeight.w700),
                        ),
                      ],
                    ),
                  ),
                ),
                childWhenDragging: Opacity(
                  opacity: 0.4,
                  child: TileChoice(icon: p.icon, label: p.name, on: false, onTap: null),
                ),
                child: Tooltip(
                  message: p.what,
                  child: TileChoice(icon: p.icon, label: p.name, on: false, onTap: () => add(p)),
                ),
              ),
          ],
        ),
      ],
    );
  }

  /// _placeCard is where the piece sits: in line with the others, or on top of the piece it is in
  /// (a badge on a card's corner, the mascot over a banner).
  Widget? _placeCard(BuildContext context) {
    if (widget.path == 'r' || _isTab) {
      return null;
    }
    return PanelCard(
      title: 'Where it sits',
      icon: FluentIcons.layer_24_regular,
      hint: 'On top: it floats over the piece it is in, so a badge or the mascot can sit on any card or picture.',
      children: <Widget>[
        ChipPick<String>(
          enabled: _on,
          value: asString(_n['over']),
          options: const <(String, String, IconData?)>[
            ('', 'In line', FluentIcons.text_align_left_24_regular),
            ('top_left', 'On top · top left', null),
            ('top', 'On top · top', null),
            ('top_right', 'On top · top right', null),
            ('middle', 'On top · middle', null),
            ('bottom_left', 'On top · bottom left', null),
            ('bottom', 'On top · bottom', null),
            ('bottom_right', 'On top · bottom right', null),
          ],
          onChanged: (String v) => _set('over', v.isEmpty ? null : v),
        ),
      ],
    );
  }

  Widget _sizeChips({bool three = false}) => ChipPick<String>(
    enabled: _on,
    value: asString(_n['size'], 'body'),
    options: <(String, String, IconData?)>[('small', 'Small', null), ('body', 'Normal', null), ('title', 'Big', null), if (!three) ('big', 'Huge', null)],
    onChanged: (String v) => _set('size', v == 'body' ? null : v),
  );

  Widget _alignChips({List<String> labels = const <String>['Left', 'Middle', 'Right'], bool stretch = false}) => Padding(
    padding: const EdgeInsets.only(top: 8),
    child: ChipPick<String>(
      enabled: _on,
      value: asString(_n['align'], stretch ? '' : 'start'),
      options: <(String, String, IconData?)>[
        if (stretch) ('', 'Full width', FluentIcons.arrow_autofit_width_24_regular),
        ('start', labels[0], FluentIcons.text_align_left_24_regular),
        ('center', labels[1], FluentIcons.text_align_center_24_regular),
        ('end', labels[2], FluentIcons.text_align_right_24_regular),
      ],
      onChanged: (String v) => _set('align', v),
    ),
  );

  Widget _iconChips() => ChipPick<String>(
    enabled: _on,
    value: asString(_n['icon']),
    options: <(String, String, IconData?)>[('', 'None', null), for (final MapEntry<String, IconData> e in legoIcons.entries) (e.key, words(e.key), e.value)],
    onChanged: (String v) => _set('icon', v),
  );

  Widget _chipsCard(BuildContext context) {
    final List<Map<String, dynamic>> chips = asMapList(_n['chips']);
    return PanelCard(
      title: 'Chips (${chips.length} of 12)',
      icon: FluentIcons.pill_24_regular,
      hint: 'Each chip searches its words.',
      children: <Widget>[
        for (int i = 0; i < chips.length; i++)
          Padding(
            padding: const EdgeInsets.only(bottom: 8),
            child: Row(
              children: <Widget>[
                Expanded(
                  child: WordsBox(
                    value: chips[i]['label'],
                    example: 'Organic',
                    enabled: _on,
                    onChanged: (Map<String, String> v) =>
                        _change((Map<String, dynamic> n, _, _) => (n['chips'] as List<dynamic>)[i] = <String, dynamic>{...asMap((n['chips'] as List<dynamic>)[i]), 'label': v}),
                  ),
                ),
                IconButton(
                  tooltip: 'Remove this chip',
                  onPressed: !_on || chips.length <= 1 ? null : () => _change((Map<String, dynamic> n, _, _) => (n['chips'] as List<dynamic>).removeAt(i)),
                  icon: const Icon(FluentIcons.dismiss_24_regular, size: 18),
                ),
              ],
            ),
          ),
        OutlinedButton.icon(
          onPressed: !_on || chips.length >= 12
              ? null
              : () => _change(
                  (Map<String, dynamic> n, _, _) => (n['chips'] is List ? n['chips'] as List<dynamic> : (n['chips'] = <dynamic>[])).add(<String, dynamic>{
                    'label': <String, String>{'en': 'New chip', 'hi': '', 'mr': ''},
                  }),
                ),
          icon: const Icon(FluentIcons.add_24_regular),
          label: const Text('Add a chip'),
        ),
      ],
    );
  }

  /// _trackCard is how moving cards move: one at a time or a slow glide, how fast, and the card
  /// size. The cards themselves are Boxes: choose one in Layers (or click it) to change it.
  Widget _trackCard(BuildContext context) {
    final Map<String, dynamic> n = _n;
    final int cards = (n['children'] is List) ? (n['children'] as List<dynamic>).length : 0;
    // stacked: one card at a time (wipe in or stacked cards), so the cards fill the width.
    final bool isStack = asString(n['track_motion']) == 'stack';
    final bool stacked = isStack || asString(n['track_motion']) == 'wipe';
    return PanelCard(
      title: 'Moving cards ($cards of 2-12)',
      icon: FluentIcons.arrow_right_24_regular,
      hint: 'Each card is a Box: click it on the phone to change its words, colour, glass or picture. Add inside adds a card. In Edit they stand still; press Use to watch them move.',
      children: <Widget>[
        const FieldLabel('How they move'),
        ChipPick<String>(
          enabled: _on,
          value: asString(n['track_motion'], 'step'),
          options: const <(String, String, IconData?)>[
            ('step', 'One card at a time', FluentIcons.next_24_regular),
            ('glide', 'Slow endless glide', FluentIcons.arrow_right_24_regular),
            ('wipe', 'Wipe in (next slides over)', FluentIcons.slide_transition_24_regular),
            ('stack', 'Stacked cards', FluentIcons.stack_24_regular),
          ],
          onChanged: (String v) => _setMany(<String, Object?>{
            'track_motion': v == 'step' ? null : v,
            if ((v == 'stack' || v == 'wipe') && asInt(n['height'], 0) < 160) 'height': 200,
            'track_dir': null,
          }),
        ),
        if (stacked) ...<Widget>[
          FieldLabel(isStack ? 'The front card flies' : 'The next card comes in'),
          ChipPick<String>(
            enabled: _on,
            value: asString(n['track_dir'], isStack ? 'down' : 'across'),
            options: <(String, String, IconData?)>[
              ('down', isStack ? 'Up (pile below)' : 'From below', FluentIcons.arrow_up_24_regular),
              ('across', isStack ? 'Left (pile on the right)' : 'From the right', FluentIcons.arrow_left_24_regular),
            ],
            onChanged: (String v) => _set('track_dir', v),
          ),
        ],
        const FieldLabel('Seconds per card'),
        SnapSlider(
          stops: const <int>[1500, 2000, 2600, 3500, 5000, 8000],
          value: asInt(n['step_ms'], 2600),
          unit: ' ms',
          enabled: _on,
          onChanged: (int v) => _set('step_ms', v),
        ),
        const FieldLabel('Card size'),
        if (stacked)
          ChipPick<int>(
            enabled: _on,
            value: asInt(n['height'], 200),
            options: const <(int, String, IconData?)>[(140, 'Short', null), (200, 'Medium', null), (260, 'Tall', null), (320, 'Very tall', null)],
            onChanged: (int v) => _set('height', v),
          )
        else
        ChipPick<int>(
          enabled: _on,
          value: asInt(n['item_w'], 130),
          options: const <(int, String, IconData?)>[(100, 'Small', null), (130, 'Medium', null), (170, 'Large', null), (220, 'Wide', null)],
          onChanged: (int v) => _setMany(<String, Object?>{'item_w': v, 'height': v > 170 ? 150 : v}),
        ),
        if (!stacked) const FieldLabel('Space between cards'),
        if (!stacked)
        SnapSlider(stops: const <int>[0, 4, 8, 10, 12, 16, 24], value: asInt(n['gap'], 10), unit: ' px', enabled: _on, onChanged: (int v) => _set('gap', v)),
        Wrap(spacing: 8, runSpacing: 8, children: <Widget>[
          for (final (String look, String name) in const <(String, String)>[('glass', 'Glass card'), ('colour', 'Colour card'), ('dark', 'Dark card'), ('light', 'Light card')])
            OutlinedButton.icon(
              onPressed: !_on || cards >= 12
                  ? null
                  : () => _change((Map<String, dynamic> node, _, _) {
                      (node['children'] as List<dynamic>).add(legoStatCard('LABEL', '00', 'a short note', look));
                    }),
              icon: const Icon(FluentIcons.add_24_regular, size: 16),
              label: Text('Add $name'),
            ),
        ]),
      ],
    );
  }

  Widget _tabsCard(BuildContext context) {
    final List<Map<String, dynamic>> tabs = asMapList(_n['tabs']);
    return PanelCard(
      title: 'Tabs (${tabs.length} of 2-$legoMaxTabs)',
      icon: FluentIcons.tabs_24_regular,
      hint: 'Choose a tab to give it a picture, colours and its own pieces. A tapped tab slides into view.',
      children: <Widget>[
        const FieldLabel('Look'),
        ChipPick<String>(
          enabled: _on,
          value: asString(_n['tab_style'], 'pills'),
          options: const <(String, String, IconData?)>[
            ('pills', 'Pills', FluentIcons.pill_24_regular),
            ('folder', 'Folder tabs', FluentIcons.folder_24_regular),
            ('chips', 'Chips with pictures', FluentIcons.filter_24_regular),
          ],
          onChanged: (String v) => _set('tab_style', v == 'pills' ? null : v),
        ),
        const FieldLabel('Line colour (folder and chips)'),
        ColourPick(value: asString(_n['border_color']), noneLabel: 'Usual', enabled: _on, onChanged: (String v) => _set('border_color', v)),
        for (int i = 0; i < tabs.length; i++)
          ListTile(
            dense: true,
            contentPadding: EdgeInsets.zero,
            leading: const Icon(FluentIcons.tab_24_regular, size: 18, color: HlBrand.indigo),
            title: Text(legoText(tabs[i]['label'])),
            onTap: () => widget.onSelect('${widget.path}.t$i'),
            trailing: IconButton(
              tooltip: 'Remove this tab',
              onPressed: !_on || tabs.length <= 2 ? null : () => _change((Map<String, dynamic> n, _, _) => (n['tabs'] as List<dynamic>).removeAt(i)),
              icon: const Icon(FluentIcons.dismiss_24_regular, size: 18),
            ),
          ),
        OutlinedButton.icon(
          onPressed: !_on || tabs.length >= legoMaxTabs
              ? null
              : () => _change(
                  (Map<String, dynamic> n, _, _) => (n['tabs'] as List<dynamic>).add(<String, dynamic>{
                    'label': <String, String>{'en': 'New tab', 'hi': '', 'mr': ''},
                    'children': <Object>[],
                  }),
                  select: '${widget.path}.t${tabs.length}',
                ),
          icon: const Icon(FluentIcons.add_24_regular),
          label: const Text('Add a tab'),
        ),
      ],
    );
  }

  /// _cardDesignCard picks one of the six starting cards: for a row, grid, slider or list it is the
  /// card repeated for each item; for a card it replaces the card's parts.
  Widget _cardDesignCard(BuildContext context, {bool self = false}) {
    final HlThemeData hl = context.hl;
    return PanelCard(
      title: self ? 'Start from a design' : 'Card for each item',
      icon: FluentIcons.box_24_regular,
      hint: self ? 'Replaces this card\'s parts. Change any part afterwards.' : 'Every item gets this card. Choose the card in Layers to change its parts.',
      children: <Widget>[
        Wrap(
          spacing: 6,
          runSpacing: 6,
          children: <Widget>[
            if (!self) ActionChip(label: const Text('Usual card'), onPressed: !_on ? null : () => _change((Map<String, dynamic> n, _, _) => n.remove('children'))),
            for (final (String id, String name, String what) in cardDesigns)
              Tooltip(
                message: what,
                child: ActionChip(
                  avatar: const Icon(FluentIcons.box_24_regular, size: 16, color: HlBrand.indigo),
                  label: Text(name),
                  onPressed: !_on
                      ? null
                      : () => _change((Map<String, dynamic> n, _, _) {
                          final Map<String, dynamic> card = cardDesign(id);
                          if (self) {
                            n['children'] = card['children'];
                            for (final String k in <String>['width']) {
                              card[k] == null ? n.remove(k) : n[k] = card[k];
                            }
                          } else {
                            n['children'] = <Object>[card];
                          }
                        }, select: self ? null : '${widget.path}.0'),
                ),
              ),
          ],
        ),
        if (!self) Text('Or "My pictures" under What it shows: one picture per slide.', style: hl.type.caption.copyWith(color: hl.colors.muted)),
      ],
    );
  }

  Widget _itemsCard(BuildContext context) {
    final HlThemeData hl = context.hl;
    final int? count = widget.counts[widget.path];
    return PanelCard(
      title: 'What it shows',
      icon: FluentIcons.database_24_regular,
      hint: 'Items load live from the catalogue, near each customer.',
      children: <Widget>[
        if (count != null)
          Padding(
            padding: const EdgeInsets.only(bottom: 8),
            child: Row(
              children: <Widget>[
                Icon(count > 0 ? FluentIcons.checkmark_circle_24_filled : FluentIcons.warning_24_filled, size: 16, color: count > 0 ? HlBrand.saveGreen : hl.colors.warning),
                const SizedBox(width: 6),
                Text(count > 0 ? 'Showing $count items here now' : 'No items here now: pick another list', style: hl.type.caption.copyWith(color: count > 0 ? HlBrand.saveGreen : hl.colors.warning)),
              ],
            ),
          ),
        ItemsPick(
          session: _s,
          kind: _kind,
          value: asMap(_n['data_ref']),
          enabled: _on,
          onChanged: (Map<String, dynamic>? ref) => _set('data_ref', ref),
          onPictures: <String>{'product_rail', 'grid', 'pager'}.contains(_kind)
              ? () => _change((Map<String, dynamic> n, _, _) {
                  n.remove('data_ref');
                  final List<dynamic> kids = legoKids(n);
                  if (!kids.any((Object? k) => k is Map && k['kind'] == 'picture')) {
                    kids
                      ..clear()
                      ..add(<String, dynamic>{'kind': 'picture', 'media_id': '', 'height': asInt(n['height'], 160)});
                  }
                }, select: '${widget.path}.0')
              : null,
        ),
      ],
    );
  }

  // ---- Style ----

  List<Widget> _style(BuildContext context) {
    final Map<String, dynamic> n = _n;
    final bool button = _kind == 'button' || _kind == 'add_button';
    final bool tall = <String>{'picture', 'pager', 'item_photo', 'spacer', 'mascot'}.contains(_kind);
    final bool holder = legoHolders.contains(_kind) && _kind != 'picture';
    final bool textish = <String>{'text', 'badge', 'item_name', 'item_pack', 'item_price', 'item_mrp', 'item_discount', 'search', 'timer', 'chips', 'tabs'}.contains(_kind) || holder || button;
    final Widget? place = _placeCard(context);
    return <Widget>[
      ?place,
      if (button) _buttonDesign(context),
      PanelCard(
        title: 'Size',
        icon: FluentIcons.resize_24_regular,
        hint: 'Tap a size, or on a computer drag the handles of the chosen piece on the phone.',
        children: <Widget>[
          const FieldLabel('Width'),
          ChipPick<String>(
            enabled: _on,
            value: n['w'] != null ? 'own' : asString(n['width'], 'fit'),
            options: <(String, String, IconData?)>[
              ('fit', 'Fit', null),
              ('s', 'Small', null),
              ('m', 'Medium', null),
              ('l', 'Large', null),
              ('full', 'Full', null),
              ('fill', 'Fill the space', null),
              ('own', n['w'] != null ? 'Exact: ${asInt(n['w'])} px' : 'Exact', null),
            ],
            onChanged: (String v) => v == 'own' ? _setMany(<String, Object?>{'w': asInt(n['w'], 160), 'width': null}) : _setMany(<String, Object?>{'width': v == 'fit' ? null : v, 'w': null}),
          ),
          if (n['w'] != null)
            SnapSlider(
              stops: const <int>[40, 60, 80, 100, 120, 140, 160, 180, 200, 240, 280, 320, 360, 400, 480, 600],
              value: asInt(n['w'], 160),
              unit: ' px',
              enabled: _on,
              onChanged: (int v) => _set('w', v),
            ),
          FieldLabel(tall ? 'Height' : 'Height (Fit follows what is inside)'),
          if (!tall)
            ChipPick<bool>(
              enabled: _on,
              value: n['height'] != null,
              options: const <(bool, String, IconData?)>[(false, 'Fit', null), (true, 'Set', null)],
              onChanged: (bool v) => _set('height', v ? 120 : null),
            ),
          if (tall || n['height'] != null)
            SnapSlider(
              stops: const <int>[24, 32, 40, 48, 60, 80, 100, 120, 140, 160, 180, 200, 240, 280, 320, 400, 480],
              value: asInt(n['height'], switch (_kind) {
                'item_photo' => 110,
                'mascot' => 80,
                'spacer' => 12,
                'pager' => 170,
                _ => 160,
              }),
              unit: ' px',
              enabled: _on,
              onChanged: (int v) => _set('height', v),
            ),
        ],
      ),
      if (widget.path != 'r' && !_isTab)
        PanelCard(
          title: 'Movement',
          icon: FluentIcons.sparkle_24_regular,
          hint: 'Makes this piece move. Phones set to reduce motion show it still.',
          children: <Widget>[
            ChipPick<String>(
              enabled: _on,
              value: asString(n['motion'], 'none'),
              options: const <(String, String, IconData?)>[
                ('none', 'Still', null),
                ('float', 'Floats', null),
                ('pulse', 'Pulses', null),
                ('pop', 'Pops in', null),
                ('bounce', 'Bounces in', null),
                ('spin', 'Spins in', null),
              ],
              onChanged: (String v) => _set('motion', v == 'none' ? null : v),
            ),
          ],
        ),
      PanelCard(
        title: 'Spacing',
        icon: FluentIcons.border_outside_24_regular,
        hint: 'No space makes it touch the edges of the screen and the pieces next to it.',
        children: <Widget>[
          Wrap(
            spacing: 8,
            runSpacing: 8,
            children: <Widget>[
              OutlinedButton.icon(onPressed: _on ? () => _setMany(_noSpace) : null, icon: const Icon(FluentIcons.arrow_maximize_24_regular, size: 16), label: const Text('No space')),
              if (widget.path == 'r' || legoKids(legoCopy(n)).isNotEmpty)
                OutlinedButton.icon(
                  onPressed: _on ? _noSpaceInside : null,
                  icon: const Icon(FluentIcons.full_screen_maximize_24_regular, size: 16),
                  label: Text(widget.path == 'r' ? 'No space anywhere in this section' : 'No space for everything inside'),
                ),
            ],
          ),
          SpaceBox(node: n, base: 'pad', title: 'Inside (padding)', enabled: _on, onChanged: _setMany),
          SpaceBox(node: n, base: 'margin', title: 'Outside (margin)', enabled: _on, onChanged: _setMany, auto: 16),
          if (holder || _kind == 'picture') ...<Widget>[
            const FieldLabel('Gap between pieces'),
            SnapSlider(stops: const <int>[0, 2, 4, 6, 8, 10, 12, 16, 20, 24, 32], value: asInt(n['gap'], 8), unit: ' px', enabled: _on, onChanged: (int v) => _set('gap', v)),
          ],
        ],
      ),
      if (!button) _background(context),
      PanelCard(
        title: 'Border and corners',
        icon: FluentIcons.square_24_regular,
        children: <Widget>[
          const FieldLabel('Border colour'),
          ColourPick(value: asString(n['border_color']), noneLabel: 'None', enabled: _on, onChanged: (String v) => _set('border_color', v)),
          if (asString(n['border_color']).isNotEmpty) ...<Widget>[
            const FieldLabel('Border thickness'),
            SnapSlider(stops: const <int>[1, 2, 3, 4, 6], value: asInt(n['border_width'], 1), unit: ' px', enabled: _on, onChanged: (int v) => _set('border_width', v)),
          ],
          if (!button || asString(n['shape'], 'rounded') == 'rounded') ...<Widget>[
            const FieldLabel('Round corners'),
            SnapSlider(
              stops: const <int>[0, 4, 6, 8, 10, 12, 14, 16, 20, 24, 28, 32, 40],
              value: asInt(n['corner'], button ? 14 : 16),
              unit: ' px',
              enabled: _on,
              onChanged: (int v) => _set('corner', v),
            ),
          ],
          const FieldLabel('Shadow'),
          ChipPick<String>(
            enabled: _on,
            value: asString(n['shadow'], 'none'),
            options: const <(String, String, IconData?)>[('none', 'None', null), ('soft', 'Soft', null), ('strong', 'Strong', null)],
            onChanged: (String v) => _set('shadow', v == 'none' ? null : v),
          ),
        ],
      ),
      if (textish)
        PanelCard(
          title: 'Words colour',
          icon: FluentIcons.text_color_24_regular,
          hint: holder ? 'Every piece inside takes this colour unless it has its own.' : '',
          children: <Widget>[
            ColourPick(value: asString(n['text_color']), enabled: _on, onChanged: (String v) => _set('text_color', v)),
            if (<String>{'text', 'item_name', 'item_price'}.contains(_kind))
              SwitchRow(title: 'Bold', value: n['bold'] is bool ? n['bold'] as bool : <String>{'title', 'big'}.contains(asString(n['size'])), enabled: _on, onChanged: (bool v) => _set('bold', v)),
          ],
        ),
    ];
  }

  Widget _background(BuildContext context) {
    final Map<String, dynamic> n = _n;
    final String mode = asString(n['bg_media_id']).isNotEmpty || n['bg_media'] is Map
        ? 'picture'
        : asString(n['bg_end_color']).isNotEmpty
        ? 'gradient'
        : asString(n['bg_color']).isNotEmpty
        ? 'colour'
        : 'none';
    final bool overPicture = _kind == 'picture';
    // A picture background only where a picture makes sense: boxes, cards, rows, grids and lists.
    final bool pictureFits = <String>{'container', 'product_card', 'category_tile', 'shop_card', 'product_rail', 'grid', 'list'}.contains(_kind) || widget.path == 'r';
    return PanelCard(
      title: overPicture ? 'Colour over the picture' : 'Background',
      icon: FluentIcons.paint_bucket_24_regular,
      children: <Widget>[
        ChipPick<String>(
          enabled: _on,
          value: mode,
          options: <(String, String, IconData?)>[
            ('none', 'None', FluentIcons.prohibited_24_regular),
            ('colour', 'Colour', FluentIcons.circle_24_filled),
            ('gradient', 'Gradient', FluentIcons.color_background_24_regular),
            if (!overPicture && (pictureFits || mode == 'picture')) ('picture', 'Picture', FluentIcons.image_24_regular),
          ],
          onChanged: (String v) => _setMany(switch (v) {
            'colour' => <String, Object?>{'bg_color': asString(n['bg_color'], '#F3EEFF'), 'bg_end_color': null, 'bg_media_id': null, 'bg_media': null},
            'gradient' => <String, Object?>{'bg_color': asString(n['bg_color'], '#6367FF'), 'bg_end_color': asString(n['bg_end_color'], '#5558F0'), 'bg_media_id': null, 'bg_media': null},
            'picture' => <String, Object?>{'bg_color': null, 'bg_end_color': null, 'bg_media_id': asString(n['bg_media_id'])},
            _ => <String, Object?>{'bg_color': null, 'bg_end_color': null, 'bg_media_id': null, 'bg_media': null, 'bg_angle': null, 'bg_overlay': overPicture ? n['bg_overlay'] : null},
          }),
        ),
        const SizedBox(height: 8),
        if (mode == 'colour') ColourPick(value: asString(n['bg_color']), noneLabel: 'None', enabled: _on, onChanged: (String v) => _set('bg_color', v)),
        if (mode == 'gradient')
          GradientPick(
            from: asString(n['bg_color']),
            to: asString(n['bg_end_color']),
            angle: asString(n['bg_angle'], 'diagonal'),
            enabled: _on,
            onChanged: (String a, String b, String angle) => _setMany(<String, Object?>{'bg_color': a, 'bg_end_color': b, 'bg_angle': angle == 'diagonal' ? null : angle}),
          ),
        if (mode == 'picture') ...<Widget>[
          PictureGrid(session: _s, value: asString(n['bg_media_id']), enabled: _on, onChanged: (String id) => _setMany(<String, Object?>{'bg_media_id': id, 'bg_media': null})),
          const FieldLabel('Fit'),
          ChipPick<String>(
            enabled: _on,
            value: asString(n['bg_fit'], 'cover'),
            options: const <(String, String, IconData?)>[('cover', 'Fill the box', null), ('contain', 'Show all of it', null)],
            onChanged: (String v) => _set('bg_fit', v == 'cover' ? null : v),
          ),
        ],
        if (mode == 'picture' || overPicture) ...<Widget>[
          const FieldLabel('Darken the picture (so white words read well)'),
          SnapSlider(stops: const <int>[0, 10, 20, 30, 40, 50, 60, 70, 80], value: asInt(n['bg_overlay'], 0), unit: '%', enabled: _on, onChanged: (int v) => _set('bg_overlay', v == 0 ? null : v)),
        ],
        if (mode == 'picture') ...<Widget>[
          const FieldLabel('Blur the picture (soft and dreamy behind cards)'),
          SnapSlider(stops: const <int>[0, 4, 8, 12, 18, 24, 30], value: asInt(n['bg_blur'], 0), unit: ' px', enabled: _on, onChanged: (int v) => _set('bg_blur', v == 0 ? null : v)),
        ],
        if (_kind == 'container') ...<Widget>[
          const FieldLabel('Glass'),
          ChipPick<bool>(
            enabled: _on,
            value: n['glass'] == true,
            options: const <(bool, String, IconData?)>[(false, 'Solid', null), (true, 'Frosted glass', FluentIcons.blur_24_regular)],
            onChanged: (bool v) => _set('glass', v ? true : null),
          ),
        ],
      ],
    );
  }

  /// _buttonDesign is a button's design: filled, outline, soft or words only; its shape; and any
  /// colour or gradient (the purple gradient until changed).
  Widget _buttonDesign(BuildContext context) {
    final HlThemeData hl = context.hl;
    final Map<String, dynamic> n = _n;
    final bool gradient = asString(n['bg_end_color']).isNotEmpty;
    final bool usual = asString(n['bg_color']).isEmpty && !gradient;
    return PanelCard(
      title: 'Button design',
      icon: FluentIcons.cursor_click_24_regular,
      children: <Widget>[
        const FieldLabel('Look'),
        ChipPick<String>(
          enabled: _on,
          value: asString(n['style'], 'filled'),
          options: const <(String, String, IconData?)>[('filled', 'Filled', null), ('outline', 'Outline', null), ('soft', 'Soft', null), ('text', 'Words only', null)],
          onChanged: (String v) => _set('style', v == 'filled' ? null : v),
        ),
        const FieldLabel('Shape'),
        ChipPick<String>(
          enabled: _on,
          value: asString(n['shape'], 'rounded'),
          options: const <(String, String, IconData?)>[('square', 'Square', null), ('rounded', 'Rounded', null), ('pill', 'Pill', null)],
          onChanged: (String v) => _set('shape', v == 'rounded' ? null : v),
        ),
        const FieldLabel('Colour'),
        ChipPick<String>(
          enabled: _on,
          value: usual ? 'usual' : (gradient ? 'gradient' : 'colour'),
          options: const <(String, String, IconData?)>[('usual', 'Purple (usual)', null), ('colour', 'One colour', null), ('gradient', 'Gradient', null)],
          onChanged: (String v) => _setMany(switch (v) {
            'colour' => <String, Object?>{'bg_color': asString(n['bg_color'], '#0F9D58'), 'bg_end_color': null},
            'gradient' => <String, Object?>{'bg_color': asString(n['bg_color'], '#E40068'), 'bg_end_color': asString(n['bg_end_color'], '#F29900')},
            _ => <String, Object?>{'bg_color': null, 'bg_end_color': null},
          }),
        ),
        const SizedBox(height: 8),
        if (!usual && !gradient) ColourPick(value: asString(n['bg_color']), noneLabel: 'Purple', enabled: _on, onChanged: (String v) => _set('bg_color', v)),
        if (gradient)
          GradientPick(
            from: asString(n['bg_color']),
            to: asString(n['bg_end_color']),
            angle: 'across',
            enabled: _on,
            onChanged: (String a, String b, String _) => _setMany(<String, Object?>{'bg_color': a, 'bg_end_color': b}),
          ),
        if (usual) Text('The usual purple gradient. Pick a colour to change it.', style: hl.type.caption.copyWith(color: hl.colors.muted)),
        if (_kind == 'button') ...<Widget>[const FieldLabel('Mascot on the button'), MascotGrid(value: asString(n['mascot']), enabled: _on, onChanged: (String k) => _set('mascot', k))],
      ],
    );
  }

  // ---- Link and When ----

  List<Widget> _link(BuildContext context) => <Widget>[
    PanelCard(
      title: 'When tapped, open',
      icon: FluentIcons.link_24_regular,
      children: <Widget>[
        TapPick(
          session: _s,
          value: _n['action'],
          enabled: _on,
          allowNone: _kind != 'button',
          note: legoCards.contains(_kind) ? 'Left as Nothing, the card opens its own item.' : '',
          onChanged: (Map<String, dynamic>? a) => _set('action', a),
        ),
      ],
    ),
  ];

  List<Widget> _when(BuildContext context) {
    final Map<String, dynamic> props = asMap(widget.block['props']);
    return <Widget>[
      PanelCard(
        title: 'When the section shows',
        icon: FluentIcons.calendar_clock_24_regular,
        hint: 'For the whole section. The Studio phone always shows it so you can change it.',
        children: <Widget>[
          WhenPick(
            props: props,
            enabled: _on,
            onChanged: (String k, Object? v) => _change((_, Map<String, dynamic> b, _) {
              final Map<String, dynamic> p = b['props'] as Map<String, dynamic>;
              v == null ? p.remove(k) : p[k] = v;
            }),
          ),
        ],
      ),
    ];
  }
}

/// SpaceBox edits padding or margin: the same on every side, or each side on its own, around a
/// small drawing of the box.
class SpaceBox extends StatefulWidget {
  /// Creates the box for [base] ("pad" or "margin").
  const SpaceBox({super.key, required this.node, required this.base, required this.title, required this.onChanged, this.enabled = true, this.auto = 0});

  /// node is the lego; base names the setting; title heads it.
  final Map<String, dynamic> node;
  final String base, title;

  /// onChanged gets the settings to write (null removes one).
  final ValueChanged<Map<String, Object?>> onChanged;

  /// enabled is false when the page can't change.
  final bool enabled;

  /// auto is the space the piece gets when nothing is set (16 at the sides for the outside space).
  final int auto;

  @override
  State<SpaceBox> createState() => _SpaceBoxState();
}

class _SpaceBoxState extends State<SpaceBox> {
  late bool _sides = <String>['t', 'r', 'b', 'l'].any((String s) => widget.node['${widget.base}_$s'] != null);

  static const List<int> _stops = <int>[0, 2, 4, 6, 8, 10, 12, 16, 20, 24, 32, 40, 48];

  int _v(String s) => asInt(widget.node['${widget.base}_$s'], asInt(widget.node[widget.base], widget.auto));

  bool get _set => widget.node[widget.base] != null || <String>['t', 'r', 'b', 'l'].any((String s) => widget.node['${widget.base}_$s'] != null);

  @override
  Widget build(BuildContext context) {
    final HlThemeData hl = context.hl;
    final String b = widget.base;
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: <Widget>[
        Row(
          children: <Widget>[
            Expanded(child: FieldLabel(widget.title)),
            if (_set)
              TextButton(
                onPressed: !widget.enabled
                    ? null
                    : () {
                        setState(() => _sides = false);
                        widget.onChanged(<String, Object?>{b: null, '${b}_t': null, '${b}_r': null, '${b}_b': null, '${b}_l': null});
                      },
                child: const Text('Auto'),
              ),
            Text('Each side', style: hl.type.caption.copyWith(color: hl.colors.ink2)),
            Switch(
              value: _sides,
              activeThumbColor: HlBrand.indigo,
              onChanged: !widget.enabled
                  ? null
                  : (bool v) {
                      setState(() => _sides = v);
                      if (!v) {
                        widget.onChanged(<String, Object?>{'${b}_t': null, '${b}_r': null, '${b}_b': null, '${b}_l': null});
                      }
                    },
            ),
          ],
        ),
        if (!_sides)
          SnapSlider(
            stops: _stops,
            value: asInt(widget.node[b], widget.auto),
            unit: _set ? ' px' : ' px (auto)',
            enabled: widget.enabled,
            onChanged: (int v) => widget.onChanged(<String, Object?>{b: v}),
          )
        else ...<Widget>[
          Center(
            child: Container(
              width: 150,
              height: 86,
              margin: const EdgeInsets.only(bottom: 4),
              decoration: BoxDecoration(
                color: HlBrand.lavender,
                borderRadius: BorderRadius.circular(10),
                border: Border.all(color: HlBrand.lavenderLine),
              ),
              child: Stack(
                children: <Widget>[
                  Positioned(
                    top: 4,
                    left: 0,
                    right: 0,
                    child: Text('${_v('t')}', textAlign: TextAlign.center, style: hl.type.caption),
                  ),
                  Positioned(
                    bottom: 4,
                    left: 0,
                    right: 0,
                    child: Text('${_v('b')}', textAlign: TextAlign.center, style: hl.type.caption),
                  ),
                  Positioned(left: 8, top: 34, child: Text('${_v('l')}', style: hl.type.caption)),
                  Positioned(right: 8, top: 34, child: Text('${_v('r')}', style: hl.type.caption)),
                  Center(
                    child: Container(
                      width: 70,
                      height: 36,
                      decoration: BoxDecoration(
                        color: Colors.white,
                        borderRadius: BorderRadius.circular(6),
                        border: Border.all(color: HlBrand.indigo),
                      ),
                    ),
                  ),
                ],
              ),
            ),
          ),
          for (final (String s, String name) in <(String, String)>[('t', 'Top'), ('r', 'Right'), ('b', 'Bottom'), ('l', 'Left')])
            SnapSlider(stops: _stops, label: name, value: _v(s), unit: ' px', enabled: widget.enabled, onChanged: (int v) => widget.onChanged(<String, Object?>{'${b}_$s': v})),
        ],
      ],
    );
  }
}

/// ItemsPick is "What it shows" for a lego: tiles for the lists, a search list under the one
/// chosen, and how many.
class ItemsPick extends StatefulWidget {
  /// Creates the picker for a lego of [kind].
  const ItemsPick({super.key, required this.session, required this.kind, required this.value, required this.onChanged, this.enabled = true, this.onPictures});

  /// session calls the server; kind is the lego.
  final Session session;
  final String kind;

  /// value is the lego's own list now (empty: the section's list).
  final Map<String, dynamic> value;

  /// onChanged gets the new list (null: use the section's list).
  final ValueChanged<Map<String, dynamic>?> onChanged;

  /// enabled is false when the page can't change.
  final bool enabled;

  /// onPictures switches to "My pictures" (rows, grids and sliders only).
  final VoidCallback? onPictures;

  @override
  State<ItemsPick> createState() => _ItemsPickState();
}

class _ItemsPickState extends State<ItemsPick> {
  late String _open = _choiceOf(widget.value);

  static String _choiceOf(Map<String, dynamic> r) {
    final String kind = asString(r['kind']);
    if (kind == 'dynamic') {
      return asString(r['rule']) == 'low_price' || r['max_price_paise'] != null ? 'under' : 'smart';
    }
    final bool picked = (r['ids'] as List<dynamic>? ?? const <dynamic>[]).isNotEmpty;
    return switch (kind) {
      'categories' => picked ? 'categories_under' : 'categories',
      'stores' => picked ? 'stores_picked' : 'stores',
      'brands' => picked ? 'brands_picked' : 'brands',
      '' => 'section',
      _ => kind,
    };
  }

  List<(String, String, IconData)> get _tiles {
    final bool products = <String>{'product_card', 'product_rail', 'grid', 'pager', 'list'}.contains(widget.kind);
    final bool mixed = <String>{'grid', 'list', 'pager'}.contains(widget.kind);
    return <(String, String, IconData)>[
      ('section', 'The section\'s list', FluentIcons.arrow_reply_24_regular),
      if (products) ...<(String, String, IconData)>[
        ('smart', 'A smart list', FluentIcons.sparkle_24_regular),
        ('under', 'Under ₹…', FluentIcons.money_24_regular),
        ('category', 'A category', FluentIcons.apps_24_regular),
        ('product', 'Products I pick', FluentIcons.checkbox_checked_24_regular),
        ('brand', 'A brand', FluentIcons.star_24_regular),
        ('tag', 'A #tag', FluentIcons.number_symbol_24_regular),
        ('collection', 'A saved list', FluentIcons.text_bullet_list_ltr_24_regular),
      ],
      if (widget.kind == 'category_tile' || mixed) ...<(String, String, IconData)>[
        ('categories', 'Main categories', FluentIcons.apps_24_regular),
        ('categories_under', 'Inside one category', FluentIcons.folder_24_regular),
      ],
      if (widget.kind == 'shop_card' || mixed) ...<(String, String, IconData)>[
        ('stores', 'Nearest shops', FluentIcons.building_shop_24_regular),
        ('stores_picked', 'Shops I pick', FluentIcons.checkbox_checked_24_regular),
      ],
      if (widget.kind == 'brand_logo' || mixed) ...<(String, String, IconData)>[
        ('brands', 'Brands here', FluentIcons.star_24_regular),
        ('brands_picked', 'Brands I pick', FluentIcons.checkbox_checked_24_regular),
      ],
      if (widget.onPictures != null) ('pictures', 'My pictures', FluentIcons.image_multiple_24_regular),
    ];
  }

  int get _limit => asInt(widget.value['limit'], 10);

  /// smartLists are the lists the shop works out by itself, near each customer.
  static const List<(String, String)> smartLists = <(String, String)>[
    ('bestsellers', 'Everyone\'s favourites'),
    ('newest', 'New arrivals'),
    ('ending_soon', 'Ending soon'),
    ('for_you', 'Picked for you'),
    ('trending', 'Trending now'),
    ('on_promotion', 'On offer'),
    ('top_discount', 'Biggest discounts'),
    ('buy_again', 'Buy again'),
    ('back_in_stock', 'Back in stock'),
    ('clearance', 'Clearance'),
  ];

  void _send(Map<String, dynamic> r) => widget.onChanged(<String, dynamic>{...r, 'limit': asInt(r['limit'], _limit)});

  void _tap(String choice) {
    setState(() => _open = choice);
    if (choice == 'section') {
      widget.onChanged(null);
    } else if (choice == 'pictures') {
      widget.onPictures?.call();
    } else if (choice == 'smart') {
      final String now = asString(widget.value['rule']);
      _send(<String, dynamic>{'kind': 'dynamic', 'rule': asString(widget.value['kind']) == 'dynamic' && now.isNotEmpty && now != 'low_price' ? now : 'bestsellers'});
    } else if (choice == 'under') {
      _send(<String, dynamic>{'kind': 'dynamic', 'rule': 'low_price', 'max_price_paise': asInt(widget.value['max_price_paise'], 9900)});
    } else if (choice == 'categories' || choice == 'stores' || choice == 'brands') {
      _send(<String, dynamic>{'kind': choice});
    }
  }

  PickSource? get _source {
    final Picks? p = Picks.current;
    return switch (_open) {
      'category' || 'categories_under' => p?.category,
      'product' => p?.product,
      'brand' || 'brands_picked' => p?.brand,
      'tag' => p?.tag,
      'collection' => lookupSource(widget.session, 'list', 'saved list', example: 'Winter specials'),
      'stores_picked' => p?.store,
      _ => null,
    };
  }

  bool get _many => _open == 'product' || _open == 'stores_picked' || _open == 'brands_picked';

  String get _refKind => switch (_open) {
    'categories_under' => 'categories',
    'stores_picked' => 'stores',
    'brands_picked' => 'brands',
    _ => _open,
  };

  @override
  Widget build(BuildContext context) {
    final HlThemeData hl = context.hl;
    final List<String> ids = <String>[for (final Object? x in (widget.value['ids'] as List<dynamic>? ?? const <dynamic>[])) '$x'];
    final PickSource? src = _source;
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: <Widget>[
        Wrap(
          spacing: 6,
          runSpacing: 6,
          children: <Widget>[for (final (String k, String label, IconData icon) in _tiles) TileChoice(icon: icon, label: label, on: _open == k, onTap: widget.enabled ? () => _tap(k) : null)],
        ),
        if (_open == 'smart') ...<Widget>[
          const FieldLabel('Which list'),
          ChipPick<String>(
            enabled: widget.enabled,
            value: asString(widget.value['rule'], 'bestsellers'),
            options: <(String, String, IconData?)>[for (final (String k, String name) in smartLists) (k, name, null)],
            onChanged: (String v) => _send(<String, dynamic>{'kind': 'dynamic', 'rule': v}),
          ),
        ],
        if (_open == 'under') ...<Widget>[
          const FieldLabel('Items up to'),
          SnapSlider(
            stops: const <int>[49, 99, 149, 199, 299, 499, 999],
            value: asInt(widget.value['max_price_paise'], 9900) ~/ 100,
            unit: '',
            label: '₹',
            enabled: widget.enabled,
            onChanged: (int v) => _send(<String, dynamic>{'kind': 'dynamic', 'rule': 'low_price', 'max_price_paise': v * 100}),
          ),
        ],
        if (src != null) ...<Widget>[
          SizedBox(height: hl.space.sm),
          if (ids.isNotEmpty && asString(widget.value['kind']) == _refKind)
            Wrap(
              spacing: 6,
              runSpacing: 6,
              children: <Widget>[
                for (final String id in ids)
                  InputChip(
                    label: Text(nameOf(id)),
                    onDeleted: !widget.enabled
                        ? null
                        : () => _send(
                            <String, dynamic>{...widget.value, 'ids': ids.where((String x) => x != id).toList()}..removeWhere((String k, Object? v) => k == 'ids' && (v as List<dynamic>).isEmpty),
                          ),
                  ),
              ],
            ),
          const SizedBox(height: 6),
          InlineSearch(
            key: ValueKey<String>('items-$_open'),
            source: src,
            chosen: asString(widget.value['kind']) == _refKind ? ids.toSet() : const <String>{},
            onPick: (PickOption o) {
              rememberName(o.id, o.label);
              final List<String> now = asString(widget.value['kind']) == _refKind ? ids : <String>[];
              final List<String> next = _many ? (now.contains(o.id) ? (List<String>.of(now)..remove(o.id)) : <String>[...now, o.id]) : <String>[o.id];
              _send(<String, dynamic>{'kind': _refKind, if (next.isNotEmpty) 'ids': next});
            },
          ),
        ],
        if (asString(widget.value['kind']).isNotEmpty) ...<Widget>[
          const FieldLabel('How many at most'),
          SnapSlider(
            stops: const <int>[1, 2, 3, 4, 5, 6, 8, 10, 12, 16, 20, 24, 30, 40],
            value: _limit,
            enabled: widget.enabled,
            onChanged: (int v) => widget.onChanged(<String, dynamic>{...widget.value, 'limit': v}),
          ),
        ],
      ],
    );
  }
}
