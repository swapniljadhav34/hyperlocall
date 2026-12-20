// Friendly form inputs for the console: tap-to-pick lists with search (never a typed id), chips
// for lists (never commas), tables with "Add a row" (never "2=20, 4=30") and a date picker (never
// YYYY-MM-DD). Each input shows an example ("e.g. …") so nobody has to guess what to type.

import 'dart:async';

import 'package:flutter/material.dart';
import 'package:hl_kit/hl_kit.dart';

import '../api.dart';

/// PickOption is one choice in a pick list.
class PickOption {
  /// Creates an option.
  const PickOption(this.id, this.label, [this.sub = '']);

  /// id is what is saved; label what people read; sub a second line (service, status, city ...).
  final String id;
  final String label;
  final String sub;
}

/// PickSource finds choices for a pick field, by the words typed in its search box.
class PickSource {
  /// Creates a source; [intIds] saves the picked ids as whole numbers.
  const PickSource(this.search, {this.intIds = false, this.what = 'item', this.searchExample = ''});

  /// fixed is a source with a known list (searched by its label).
  factory PickSource.fixed(Map<String, String> options, {String what = 'item'}) => PickSource(
    (String q) async => options.entries
        .where((MapEntry<String, String> e) => q.isEmpty || e.value.toLowerCase().contains(q.toLowerCase()))
        .map((MapEntry<String, String> e) => PickOption(e.key, e.value))
        .toList(),
    what: what,
  );

  /// search returns the choices matching [q] ('' = the first ones).
  final Future<List<PickOption>> Function(String q) search;

  /// intIds saves ids as int instead of String.
  final bool intIds;

  /// what names one choice in messages ("city", "category").
  final String what;

  /// searchExample is shown in the search box ("e.g. Indore").
  final String searchExample;
}

/// Picks are the console's pick lists, all from GET /v1/admin/studio/lookup (live from the database).
class Picks {
  /// Creates the lists for [api]; [shop] uses the shop's own lists (its products, the catalogue's
  /// groups).
  Picks(this.api, {this.shop = false});

  /// shop is true in the Studio's shop mode.
  final bool shop;

  /// current is the signed-in console's lists (set when the session starts).
  static Picks? current;

  /// api calls the server.
  final AdminApi api;

  PickSource _lookup(String kind, String what, String example, {bool intIds = false, String vertical = ''}) => PickSource(
    (String q) async {
      final Map<String, dynamic> out = await api.get(
        shop ? '/v1/partner/studio/lookup' : '/v1/admin/studio/lookup',
        query: <String, Object?>{'kind': shop ? (kind == 'any_category' ? 'category' : kind == 'any_brand' ? 'brand' : kind) : kind, 'q': q, 'limit': 50, if (vertical.isNotEmpty) 'vertical': vertical},
      );
      return asMapList(out['items']).map((Map<String, dynamic> i) => PickOption(asString(i['id']), asString(i['label']), asString(i['sub']))).toList();
    },
    intIds: intIds,
    what: what,
    searchExample: example,
  );

  /// category is any category at any depth, shown with its path ("Footwear › Running shoes").
  PickSource get category => _lookup('any_category', 'category', 'e.g. shoes', intIds: true);

  /// brand is any brand.
  PickSource get brand => _lookup('any_brand', 'brand', 'e.g. Amul', intIds: true);

  /// store is any shop, whatever its status.
  PickSource get store => _lookup('any_store', 'shop', 'e.g. Sharma Kirana');

  /// city is any city.
  PickSource get city => _lookup('any_city', 'city', 'e.g. Indore', intIds: true);

  /// zone is an active area of a city.
  PickSource get zone => _lookup('zone', 'area', 'e.g. Vijay Nagar', intIds: true);

  /// service is a service (grocery, food, pharmacy ...).
  PickSource get service => _lookup('vertical', 'service', 'e.g. grocery');

  /// tag is a product tag.
  PickSource get tag => _lookup('tag', 'tag', 'e.g. organic');

  /// product is a live product by name.
  PickSource get product => _lookup('product', 'product', 'e.g. Amul butter');

  /// pilot is a pilot by name or the last digits of the phone.
  PickSource get pilot => _lookup('pilot', 'pilot', 'e.g. Ravi or 4321');
}

/// picks are the console's pick lists (the console makes them when it starts).
Picks get picks => Picks.current ?? (throw StateError('The console has not started.'));

/// showPicker opens a search list and returns the tapped option, or null when closed.
Future<PickOption?> showPicker(BuildContext context, {required String title, required PickSource source}) {
  return showDialog<PickOption>(context: context, builder: (BuildContext c) => _PickerDialog(title: title, source: source));
}

class _PickerDialog extends StatefulWidget {
  const _PickerDialog({required this.title, required this.source});

  final String title;
  final PickSource source;

  @override
  State<_PickerDialog> createState() => _PickerDialogState();
}

class _PickerDialogState extends State<_PickerDialog> {
  final TextEditingController _q = TextEditingController();
  List<PickOption>? _items;
  Object? _error;
  Timer? _wait;
  int _asked = 0;

  @override
  void initState() {
    super.initState();
    unawaited(_find(''));
  }

  @override
  void dispose() {
    _wait?.cancel();
    _q.dispose();
    super.dispose();
  }

  Future<void> _find(String q) async {
    final int ask = ++_asked;
    try {
      final List<PickOption> items = await widget.source.search(q.trim());
      if (mounted && ask == _asked) {
        setState(() {
          _items = items;
          _error = null;
        });
      }
    } on Object catch (e) {
      if (mounted && ask == _asked) {
        setState(() => _error = e);
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData hl = context.hl;
    final List<PickOption>? items = _items;
    return AlertDialog(
      title: Text(widget.title),
      content: SizedBox(
        width: 480,
        height: 460,
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: <Widget>[
            TextField(
              controller: _q,
              autofocus: true,
              decoration: InputDecoration(
                prefixIcon: const Icon(FluentIcons.search_24_regular),
                labelText: 'Search',
                hintText: widget.source.searchExample.isEmpty ? 'Type a few letters' : widget.source.searchExample,
                helperText: 'Type a few letters, then tap the right one.',
                border: const OutlineInputBorder(),
              ),
              onChanged: (String v) {
                _wait?.cancel();
                _wait = Timer(const Duration(milliseconds: 250), () => _find(v));
              },
            ),
            SizedBox(height: hl.space.sm),
            Expanded(
              child: _error != null
                  ? Center(child: Text('Could not load the list. Close and try again.', style: hl.type.body.copyWith(color: hl.colors.danger)))
                  : items == null
                  ? const Center(child: CircularProgressIndicator())
                  : items.isEmpty
                  ? Center(child: Text('Nothing found. Try other words.', style: hl.type.body))
                  : ListView.separated(
                      itemCount: items.length,
                      separatorBuilder: (_, _) => const Divider(height: 1),
                      itemBuilder: (BuildContext c, int i) => ListTile(
                        title: Text(items[i].label),
                        subtitle: items[i].sub.isEmpty ? null : Text(items[i].sub),
                        trailing: const Icon(FluentIcons.chevron_right_24_regular, size: 18),
                        onTap: () => Navigator.of(context).pop(items[i]),
                      ),
                    ),
            ),
          ],
        ),
      ),
      actions: <Widget>[TextButton(onPressed: () => Navigator.of(context).pop(), child: const Text('Close'))],
    );
  }
}

/// PickBox is a field that shows the picked choice and opens the search list when tapped.
class PickBox extends StatelessWidget {
  /// Creates the box.
  const PickBox({super.key, required this.label, required this.source, required this.value, required this.onChanged, this.hint, this.required = false});

  final String label;
  final PickSource source;
  final PickOption? value;
  final ValueChanged<PickOption?> onChanged;
  final String? hint;
  final bool required;

  @override
  Widget build(BuildContext context) {
    final HlThemeData hl = context.hl;
    final PickOption? v = value;
    return InkWell(
      borderRadius: BorderRadius.circular(4),
      onTap: () async {
        final PickOption? picked = await showPicker(context, title: 'Choose a ${source.what}', source: source);
        if (picked != null) {
          onChanged(picked);
        }
      },
      child: InputDecorator(
        decoration: InputDecoration(
          labelText: label + (required ? ' *' : ''),
          helperText: hint ?? 'Tap to choose. You can search by name.',
          helperMaxLines: 3,
          border: const OutlineInputBorder(),
          suffixIcon: v != null && !required
              ? IconButton(tooltip: 'Clear', icon: const Icon(FluentIcons.dismiss_24_regular, size: 18), onPressed: () => onChanged(null))
              : const Icon(FluentIcons.chevron_down_24_regular),
        ),
        child: Text(
          v == null ? 'Tap to choose a ${source.what}' : (v.sub.isEmpty ? v.label : '${v.label}  ·  ${v.sub}'),
          style: v == null ? hl.type.body.copyWith(color: hl.colors.muted) : hl.type.body,
        ),
      ),
    );
  }
}

/// ChipsBox holds a list as chips: picked from a source, or typed one at a time (Enter adds).
class ChipsBox extends StatefulWidget {
  /// Creates the box. With [source] the "Add" button opens the search list; without it, a text
  /// box adds what is typed ([numbersOnly] refuses anything but whole numbers).
  const ChipsBox({super.key, required this.label, required this.values, required this.onChanged, this.source, this.hint, this.example, this.numbersOnly = false, this.typed});

  final String label;
  final List<PickOption> values;
  final ValueChanged<List<PickOption>> onChanged;
  final PickSource? source;
  final String? hint;
  final String? example;
  final bool numbersOnly;

  /// typed holds text not yet turned into a chip; the form adds it on Save (no Enter needed).
  final TextEditingController? typed;

  @override
  State<ChipsBox> createState() => _ChipsBoxState();
}

class _ChipsBoxState extends State<ChipsBox> {
  late final TextEditingController _typed = widget.typed ?? TextEditingController();
  String? _problem;

  @override
  void dispose() {
    if (widget.typed == null) {
      _typed.dispose();
    }
    super.dispose();
  }

  void _add(PickOption o) {
    if (widget.values.any((PickOption v) => v.id == o.id)) {
      return;
    }
    widget.onChanged(<PickOption>[...widget.values, o]);
  }

  void _addTyped() {
    // A pasted "a, b, c" still works: each part becomes a chip.
    for (final String part in _typed.text.split(',')) {
      final String t = part.trim();
      if (t.isEmpty) {
        continue;
      }
      if (widget.numbersOnly && int.tryParse(t) == null) {
        setState(() => _problem = '"$t" is not a whole number.');
        return;
      }
      _add(PickOption(t, t));
    }
    setState(() => _problem = null);
    _typed.clear();
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData hl = context.hl;
    final PickSource? source = widget.source;
    return InputDecorator(
      decoration: InputDecoration(
        labelText: widget.label,
        helperText: _problem ?? widget.hint ?? (source != null ? 'Tap "Add" to choose. Tap × on a chip to remove it. Empty means all.' : 'Type one, then press Enter or tap Add. Tap × to remove.'),
        helperStyle: _problem == null ? null : TextStyle(color: hl.colors.danger),
        helperMaxLines: 3,
        border: const OutlineInputBorder(),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: <Widget>[
          if (widget.values.isNotEmpty)
            Wrap(
              spacing: hl.space.xs,
              runSpacing: hl.space.xs,
              children: widget.values
                  .map(
                    (PickOption v) => InputChip(
                      label: Text(v.label),
                      onDeleted: () => widget.onChanged(widget.values.where((PickOption x) => x.id != v.id).toList()),
                    ),
                  )
                  .toList(),
            ),
          if (widget.values.isNotEmpty) SizedBox(height: hl.space.xs),
          if (source != null)
            Align(
              alignment: Alignment.centerLeft,
              child: TextButton.icon(
                onPressed: () async {
                  final PickOption? picked = await showPicker(context, title: 'Add a ${source.what}', source: source);
                  if (picked != null) {
                    _add(picked);
                  }
                },
                icon: const Icon(FluentIcons.add_24_regular, size: 18),
                label: Text('Add ${source.what}'),
              ),
            )
          else
            Row(
              children: <Widget>[
                Expanded(
                  child: TextField(
                    controller: _typed,
                    decoration: InputDecoration(isDense: true, hintText: widget.example ?? 'Type here', border: InputBorder.none),
                    keyboardType: widget.numbersOnly ? TextInputType.number : TextInputType.text,
                    onSubmitted: (_) => _addTyped(),
                  ),
                ),
                TextButton.icon(onPressed: _addTyped, icon: const Icon(FluentIcons.add_24_regular, size: 18), label: const Text('Add')),
              ],
            ),
        ],
      ),
    );
  }
}

/// RowUnit says what a table column holds and how it is saved.
enum RowUnit {
  /// rupees is typed in ₹ and saved in paise.
  rupees,

  /// km is typed in km and saved in metres.
  km,

  /// percent is typed in % and saved in basis points.
  percent,

  /// number is saved as typed (decimals allowed).
  number,
}

/// RowCol is one column of a table field.
class RowCol {
  /// Creates a column.
  const RowCol(this.key, this.label, this.unit, {this.example = ''});

  /// key is the saved field name; label the header; example the grey hint in an empty box.
  final String key;
  final String label;
  final RowUnit unit;
  final String example;

  /// toShown turns a saved value into the text in the box.
  String toShown(Object? v) {
    if (v is! num) {
      return '';
    }
    final num shown = switch (unit) {
      RowUnit.rupees || RowUnit.percent => v / 100,
      RowUnit.km => v / 1000,
      RowUnit.number => v,
    };
    return shown.toString().replaceFirst(RegExp(r'\.0$'), '');
  }

  /// toSaved turns typed text into the saved value (null when it is not a number).
  num? toSaved(String text) {
    final double? d = double.tryParse(text.trim().replaceAll('₹', '').replaceAll('%', '').replaceAll('km', '').trim());
    if (d == null) {
      return null;
    }
    return switch (unit) {
      RowUnit.rupees || RowUnit.percent => (d * 100).round(),
      RowUnit.km => (d * 1000).round(),
      RowUnit.number => d,
    };
  }
}

/// RowsBox edits a small table: one row per band, "Add a row" and a bin on each row.
class RowsBox extends StatefulWidget {
  /// Creates the table with [controllers] (one map of column key → box per row).
  const RowsBox({super.key, required this.label, required this.columns, required this.controllers, this.hint, this.addLabel = 'Add a row'});

  final String label;
  final List<RowCol> columns;
  final List<Map<String, TextEditingController>> controllers;
  final String? hint;
  final String addLabel;

  @override
  State<RowsBox> createState() => _RowsBoxState();
}

class _RowsBoxState extends State<RowsBox> {
  @override
  Widget build(BuildContext context) {
    final HlThemeData hl = context.hl;
    String unit(RowUnit u) => switch (u) {
      RowUnit.rupees => '₹ ',
      _ => '',
    };
    String suffix(RowUnit u) => switch (u) {
      RowUnit.km => 'km',
      RowUnit.percent => '%',
      _ => '',
    };
    return InputDecorator(
      decoration: InputDecoration(labelText: widget.label, helperText: widget.hint, helperMaxLines: 4, border: const OutlineInputBorder()),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: <Widget>[
          if (widget.controllers.isEmpty) Text('No rows yet. Empty means the default is used.', style: hl.type.caption),
          for (int i = 0; i < widget.controllers.length; i++)
            Padding(
              padding: EdgeInsets.only(bottom: hl.space.xs),
              child: Row(
                children: <Widget>[
                  for (final RowCol c in widget.columns) ...<Widget>[
                    Expanded(
                      child: TextField(
                        controller: widget.controllers[i][c.key],
                        keyboardType: const TextInputType.numberWithOptions(decimal: true, signed: true),
                        decoration: InputDecoration(
                          isDense: true,
                          labelText: c.label,
                          hintText: c.example.isEmpty ? null : 'e.g. ${c.example}',
                          prefixText: unit(c.unit).isEmpty ? null : unit(c.unit),
                          suffixText: suffix(c.unit).isEmpty ? null : suffix(c.unit),
                          border: const OutlineInputBorder(),
                        ),
                      ),
                    ),
                    SizedBox(width: hl.space.xs),
                  ],
                  IconButton(
                    tooltip: 'Remove this row',
                    icon: const Icon(FluentIcons.delete_24_regular),
                    onPressed: () => setState(() => widget.controllers.removeAt(i)),
                  ),
                ],
              ),
            ),
          Align(
            alignment: Alignment.centerLeft,
            child: TextButton.icon(
              onPressed: () => setState(
                () => widget.controllers.add(<String, TextEditingController>{for (final RowCol c in widget.columns) c.key: TextEditingController()}),
              ),
              icon: const Icon(FluentIcons.add_24_regular, size: 18),
              label: Text(widget.addLabel),
            ),
          ),
        ],
      ),
    );
  }
}

/// DayBox picks a calendar day and shows it in words; the value is YYYY-MM-DD.
class DayBox extends StatelessWidget {
  /// Creates the box.
  const DayBox({super.key, required this.label, required this.value, required this.onChanged, this.hint, this.required = false});

  final String label;
  final String value;
  final ValueChanged<String> onChanged;
  final String? hint;
  final bool required;

  @override
  Widget build(BuildContext context) {
    final HlThemeData hl = context.hl;
    final DateTime? d = DateTime.tryParse(value);
    String two(int n) => n.toString().padLeft(2, '0');
    const List<String> months = <String>['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec'];
    return InkWell(
      onTap: () async {
        final DateTime now = DateTime.now();
        final DateTime? picked = await showDatePicker(context: context, initialDate: d ?? now, firstDate: DateTime(now.year - 5), lastDate: DateTime(now.year + 10));
        if (picked != null) {
          onChanged('${picked.year}-${two(picked.month)}-${two(picked.day)}');
        }
      },
      child: InputDecorator(
        decoration: InputDecoration(
          labelText: label + (required ? ' *' : ''),
          helperText: hint ?? 'Tap to pick a day on the calendar.',
          border: const OutlineInputBorder(),
          suffixIcon: d != null && !required
              ? IconButton(tooltip: 'Clear', icon: const Icon(FluentIcons.dismiss_24_regular, size: 18), onPressed: () => onChanged(''))
              : const Icon(FluentIcons.calendar_24_regular),
        ),
        child: Text(
          d == null ? 'Tap to pick a day' : '${d.day} ${months[d.month - 1]} ${d.year}',
          style: d == null ? hl.type.body.copyWith(color: hl.colors.muted) : hl.type.body,
        ),
      ),
    );
  }
}
