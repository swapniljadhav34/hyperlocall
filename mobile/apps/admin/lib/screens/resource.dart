// The console's building blocks for record pages: a list page (filters, a table, row actions, a
// create button), a form dialog that returns typed values (rupees become paise, percents become
// basis points), a details sheet and a page of tabs. Each page in the console is made from these,
// so every list looks and behaves the same.

import 'dart:convert';

import 'package:flutter/material.dart';
import 'package:hl_kit/hl_kit.dart';

import '../session.dart';
import '../ui.dart';
import 'form_inputs.dart';

export 'form_inputs.dart';

/// Col is one table column: [cell] returns text (or a widget) for a row.
class Col {
  /// Creates a column.
  const Col(this.label, this.cell);

  /// label is the header text.
  final String label;

  /// cell reads the value shown for a row: a String, a num or a Widget.
  final Object? Function(Map<String, dynamic> row) cell;
}

/// RowAction is a button on a row. [run] returns true when the list should reload.
class RowAction {
  /// Creates an action.
  const RowAction(this.label, this.run, {this.icon, this.when, this.danger = false});

  /// label is the button text.
  final String label;

  /// run does the work for one row.
  final Future<bool> Function(BuildContext context, Map<String, dynamic> row) run;

  /// icon is shown before the label.
  final IconData? icon;

  /// when hides the action for rows it does not apply to (null = always shown).
  final bool Function(Map<String, dynamic> row)? when;

  /// danger colours the button red.
  final bool danger;
}

/// HeaderAction is a button in the page header. [run] returns true when the list should reload.
class HeaderAction {
  /// Creates a header action.
  const HeaderAction(this.label, this.run, {this.icon, this.primary = false});

  /// label is the button text.
  final String label;

  /// run does the work.
  final Future<bool> Function(BuildContext context) run;

  /// icon is shown before the label.
  final IconData? icon;

  /// primary makes it the filled button.
  final bool primary;
}

/// Filter is a dropdown sent as a query parameter; '' in [options] means "all".
class Filter {
  /// Creates a filter.
  const Filter(this.param, this.label, this.options, {this.initial = ''});

  /// param is the query parameter name.
  final String param;

  /// label is shown before the dropdown.
  final String label;

  /// options map a value to its label.
  final Map<String, String> options;

  /// initial is the first value.
  final String initial;
}

/// ResourcePage lists the records [path] returns under [listKey], with filters, a client-side
/// search (the top-bar box), row actions and an optional row opener.
class ResourcePage extends StatefulWidget {
  /// Creates a list page.
  const ResourcePage({
    super.key,
    required this.session,
    required this.title,
    required this.path,
    required this.listKey,
    this.subtitle,
    this.columns,
    this.filters = const <Filter>[],
    this.actions = const <RowAction>[],
    this.headerActions = const <HeaderAction>[],
    this.onOpen,
    this.search,
    this.emptyText = 'Nothing here right now.',
    this.query = const <String, Object?>{},
    this.header,
  });

  /// session is who is signed in.
  final Session session;

  /// title heads the page.
  final String title;

  /// subtitle explains it.
  final String? subtitle;

  /// path is the list route.
  final String path;

  /// listKey is the answer's list field.
  final String listKey;

  /// columns are the table columns; null shows the first row's plain fields.
  final List<Col>? columns;

  /// filters are the query dropdowns.
  final List<Filter> filters;

  /// actions are the per-row buttons.
  final List<RowAction> actions;

  /// headerActions sit next to the title (create, export).
  final List<HeaderAction> headerActions;

  /// onOpen opens a row; true reloads the list.
  final Future<bool?> Function(BuildContext context, Map<String, dynamic> row)? onOpen;

  /// search is the top-bar text.
  final ValueNotifier<String>? search;

  /// emptyText is shown when the list is empty.
  final String emptyText;

  /// query are fixed query parameters.
  final Map<String, Object?> query;

  /// header is shown above the table (totals, notes) and gets the whole answer.
  final Widget Function(BuildContext context, Map<String, dynamic> answer)? header;

  @override
  State<ResourcePage> createState() => _ResourcePageState();
}

class _ResourcePageState extends State<ResourcePage> {
  /// _values are the chosen filter values.
  late final Map<String, String> _values = <String, String>{for (final Filter f in widget.filters) f.param: f.initial};

  /// _load is the list request in flight.
  late Future<Map<String, dynamic>> _load = _fetch();

  /// _busy marks a row whose action is running.
  String? _busy;

  Future<Map<String, dynamic>> _fetch() => widget.session.api.get(widget.path, query: <String, Object?>{...widget.query, ..._values});

  void _reload() => setState(() {
    _load = _fetch();
  });

  @override
  void initState() {
    super.initState();
    widget.search?.addListener(_onSearch);
  }

  @override
  void dispose() {
    widget.search?.removeListener(_onSearch);
    super.dispose();
  }

  void _onSearch() => setState(() {});

  @override
  Widget build(BuildContext context) {
    final HlThemeData hl = context.hl;
    return ListView(
      padding: EdgeInsets.all(hl.space.xl),
      children: <Widget>[
        PageHeader(
          title: widget.title,
          subtitle: widget.subtitle,
          actions: <Widget>[
            ...widget.headerActions.map((HeaderAction a) {
              Future<void> go() async {
                if (await a.run(context) && mounted) {
                  _reload();
                }
              }

              return Padding(
                padding: EdgeInsets.only(left: hl.space.sm),
                child: a.primary
                    ? FilledButton.icon(onPressed: go, icon: Icon(a.icon ?? FluentIcons.add_24_regular, size: 18), label: Text(a.label))
                    : OutlinedButton.icon(onPressed: go, icon: Icon(a.icon ?? FluentIcons.arrow_download_24_regular, size: 18), label: Text(a.label)),
              );
            }),
            Padding(
              padding: EdgeInsets.only(left: hl.space.sm),
              child: IconButton(tooltip: 'Reload', onPressed: _reload, icon: const Icon(FluentIcons.arrow_clockwise_24_regular)),
            ),
          ],
        ),
        if (widget.filters.isNotEmpty) ...<Widget>[
          Wrap(
            spacing: hl.space.lg,
            runSpacing: hl.space.sm,
            children: widget.filters
                .map(
                  (Filter f) => Row(
                    mainAxisSize: MainAxisSize.min,
                    children: <Widget>[
                      Text('${f.label}: ', style: hl.type.label),
                      DropdownButton<String>(
                        value: _values[f.param],
                        items: f.options.entries.map((MapEntry<String, String> e) => DropdownMenuItem<String>(value: e.key, child: Text(e.value))).toList(),
                        onChanged: (String? v) {
                          _values[f.param] = v ?? '';
                          _reload();
                        },
                      ),
                    ],
                  ),
                )
                .toList(),
          ),
          SizedBox(height: hl.space.md),
        ],
        FutureBuilder<Map<String, dynamic>>(
          future: _load,
          builder: (BuildContext context, AsyncSnapshot<Map<String, dynamic>> snap) {
            if (snap.hasError) {
              return ErrorPanel(error: snap.error!, onRetry: _reload);
            }
            if (!snap.hasData) {
              return const Padding(
                padding: EdgeInsets.all(48),
                child: Center(child: CircularProgressIndicator()),
              );
            }
            final Map<String, dynamic> answer = snap.data!;
            final String q = (widget.search?.value ?? '').toLowerCase();
            final List<Map<String, dynamic>> rows = asMapList(answer[widget.listKey]).where((Map<String, dynamic> r) => q.isEmpty || jsonEncode(r).toLowerCase().contains(q)).toList();
            return Column(
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: <Widget>[
                if (widget.header != null) ...<Widget>[widget.header!(context, answer), SizedBox(height: hl.space.md)],
                Panel(
                  padding: EdgeInsets.zero,
                  child: rows.isEmpty
                      ? Padding(
                          padding: EdgeInsets.all(hl.space.xl),
                          child: Column(
                            children: <Widget>[
                              const MascotView(pose: MascotPose.noSearchResults, size: 96),
                              SizedBox(height: hl.space.sm),
                              Text(widget.emptyText, style: hl.type.body.copyWith(color: hl.colors.ink2)),
                            ],
                          ),
                        )
                      : _table(context, rows),
                ),
              ],
            );
          },
        ),
      ],
    );
  }

  /// _columns are the given columns, or the first row's plain fields (up to seven).
  List<Col> _columns(List<Map<String, dynamic>> rows) {
    if (widget.columns != null) {
      return widget.columns!;
    }
    final List<String> keys = rows.first.entries
        .where((MapEntry<String, dynamic> e) => e.value is! Map && e.value is! List && e.key != 'id' && !e.key.endsWith('_id'))
        .map((MapEntry<String, dynamic> e) => e.key)
        .take(7)
        .toList();
    return keys.map((String k) => Col(words(k), (Map<String, dynamic> r) => cellText(k, r[k]))).toList();
  }

  Widget _table(BuildContext context, List<Map<String, dynamic>> rows) {
    final HlThemeData hl = context.hl;
    final List<Col> cols = _columns(rows);
    final bool hasActions = widget.actions.isNotEmpty;
    return SingleChildScrollView(
      scrollDirection: Axis.horizontal,
      child: DataTable(
        showCheckboxColumn: false,
        headingTextStyle: hl.type.label.copyWith(color: hl.colors.ink2),
        columns: <DataColumn>[
          ...cols.map((Col c) => DataColumn(label: Text(c.label))),
          if (hasActions) const DataColumn(label: Text('')),
        ],
        rows: rows.map((Map<String, dynamic> r) {
          final String id = asString(r['id'], jsonEncode(r).hashCode.toString());
          return DataRow(
            onSelectChanged: widget.onOpen == null
                ? null
                : (_) async {
                    final bool? again = await widget.onOpen!(context, r);
                    if (again == true && mounted) {
                      _reload();
                    }
                  },
            cells: <DataCell>[
              ...cols.map((Col c) {
                final Object? v = c.cell(r);
                return DataCell(
                  v is Widget
                      ? v
                      : ConstrainedBox(
                          constraints: const BoxConstraints(maxWidth: 280),
                          child: Text(v == null ? '—' : v.toString(), overflow: TextOverflow.ellipsis, maxLines: 2),
                        ),
                );
              }),
              if (hasActions)
                DataCell(
                  _busy == id
                      ? const SizedBox(width: 20, height: 20, child: CircularProgressIndicator(strokeWidth: 2))
                      : Row(
                          mainAxisSize: MainAxisSize.min,
                          children: widget.actions
                              .where((RowAction a) => a.when == null || a.when!(r))
                              .map(
                                (RowAction a) => Padding(
                                  padding: EdgeInsets.only(right: hl.space.xs),
                                  child: TextButton.icon(
                                    style: a.danger ? TextButton.styleFrom(foregroundColor: hl.colors.danger) : null,
                                    onPressed: () async {
                                      setState(() => _busy = id);
                                      bool again = false;
                                      try {
                                        again = await a.run(context, r);
                                      } finally {
                                        if (mounted) {
                                          setState(() => _busy = null);
                                        }
                                      }
                                      if (again && mounted) {
                                        _reload();
                                      }
                                    },
                                    icon: Icon(a.icon ?? FluentIcons.chevron_right_24_regular, size: 18),
                                    label: Text(a.label),
                                  ),
                                ),
                              )
                              .toList(),
                        ),
                ),
            ],
          );
        }).toList(),
      ),
    );
  }
}

/// cellText formats a value by its field name: *_paise as rupees, *_bp as percent, *_at as a time,
/// status words as a coloured pill.
Object? cellText(String key, Object? v) {
  if (v == null) {
    return null;
  }
  if (key.endsWith('_paise') && v is num) {
    return rupees(v.toInt());
  }
  if (key.endsWith('_bp') && v is num) {
    return '${(v / 100).toStringAsFixed(v % 100 == 0 ? 0 : 2)}%';
  }
  if ((key.endsWith('_at') || key == 'at' || key.endsWith('_from') || key.endsWith('_to')) && v is String && v.contains('T')) {
    return formatWhen(v);
  }
  if (key == 'status' && v is String) {
    return StatusText(v);
  }
  if (v is bool) {
    return v ? 'Yes' : 'No';
  }
  return v.toString();
}

/// StatusText is a status word in its review colour.
class StatusText extends StatelessWidget {
  /// Creates the pill for [status].
  const StatusText(this.status, {super.key});

  /// status is the server word.
  final String status;

  @override
  Widget build(BuildContext context) {
    final HlColors c = context.hl.colors;
    final Color colour = switch (status) {
      'live' || 'active' || 'approved' || 'published' || 'paid' || 'resolved' || 'confirmed' || 'delivered' || 'done' || 'sent' => c.success,
      'draft' || 'pending' || 'submitted' || 'open' || 'proposed' || 'review' || 'queued' || 'waiting_customer' || 'scheduled' || 'disputed' => c.warning,
      'rejected' || 'failed' || 'cancelled' || 'ended' || 'dead' || 'archived' || 'expired' => c.danger,
      _ => c.muted,
    };
    return Pill(text: words(status), colour: colour);
  }
}

/// FieldKind is how a form field is typed and what it returns.
enum FieldKind {
  /// text returns a trimmed String.
  text,

  /// multiline returns a String from a tall box.
  multiline,

  /// integer returns an int.
  integer,

  /// rupees takes rupees and returns paise (int).
  rupees,

  /// percent takes a percent and returns basis points (int).
  percent,

  /// toggle returns a bool.
  toggle,

  /// choice returns one of the options' keys (a dropdown).
  choice,

  /// when returns an RFC 3339 time (picked with the date and time pickers).
  when,

  /// day returns a YYYY-MM-DD date (picked on a calendar).
  day,

  /// words returns a list of strings, typed one at a time as chips.
  words,

  /// numbers returns a list of whole numbers, typed one at a time as chips.
  numbers,

  /// json returns the decoded JSON value (only for advanced settings).
  json,

  /// pick returns one id chosen from [Field.pick] (tap, search, tap). Never a typed id.
  pick,

  /// pickMany returns a list of ids chosen from [Field.pick] as chips. Empty means all.
  pickMany,

  /// rows returns a list of maps, one per table row, typed in [Field.columns].
  rows,
}

/// Field is one form input.
class Field {
  /// Creates a field.
  const Field(
    this.key,
    this.label, {
    this.kind = FieldKind.text,
    this.initial,
    this.options = const <String, String>{},
    this.hint,
    this.required = false,
    this.example,
    this.pick,
    this.picked = const <String, String>{},
    this.columns = const <RowCol>[],
    this.pairs = false,
    this.who,
  });

  /// key is the answer's field name.
  final String key;

  /// label is shown on the input.
  final String label;

  /// kind types the value.
  final FieldKind kind;

  /// initial is the starting value in the returned type (paise for rupees, bp for percent, ids
  /// for pick fields, a list of maps for rows).
  final Object? initial;

  /// options are the choices for [FieldKind.choice] (also searchable for pick fields).
  final Map<String, String> options;

  /// hint is a short note under the input: what the field is for.
  final String? hint;

  /// required refuses an empty value.
  final bool required;

  /// example is shown in the empty box as "e.g. …" (a sensible one is used when not given).
  final String? example;

  /// pick finds the choices for pick fields (and turns word/number lists into pick lists).
  final PickSource? pick;

  /// picked are the names of the starting ids of a pick field (id → name), so they read well.
  final Map<String, String> picked;

  /// columns are the table columns of a rows field.
  final List<RowCol> columns;

  /// pairs saves each row of a rows field as a list of its column values ([[a, b], ...]).
  final bool pairs;

  /// who says, for a money box, who pays whom and for what, e.g. "Customer pays → Shop · for the
  /// goods". It shows as a coloured line above the box.
  final String? who;
}

/// Who pays whom, as used on money boxes. Keep these words the same everywhere.
abstract final class Pays {
  /// customerToShop is the goods money: the customer pays the shop straight.
  static const String customerToShop = 'Customer pays → Shop';

  /// customerToPilot is a ride charge that goes to the pilot.
  static const String customerToPilot = 'Customer pays → Pilot';

  /// customerToUs is a charge on the bill that belongs to HyperLocall.
  static const String customerToUs = 'Customer pays → HyperLocall';

  /// shopToUs is what a shop owes HyperLocall (taken from its dues or tokens).
  static const String shopToUs = 'Shop pays → HyperLocall';

  /// pilotToUs is what a pilot pays HyperLocall (from prepaid tokens).
  static const String pilotToUs = 'Pilot pays → HyperLocall';

  /// usToPilot is pay HyperLocall sends a pilot.
  static const String usToPilot = 'HyperLocall pays → Pilot';

  /// usToShop is money HyperLocall gives a shop (its share of a discount, a refund).
  static const String usToShop = 'HyperLocall pays → Shop';

  /// brandToUs is what a brand or shop pays HyperLocall for ads.
  static const String brandToUs = 'Advertiser pays → HyperLocall';

  /// discount is money off the customer's bill (who funds it is said in the box's note).
  static const String discount = 'Customer pays less (discount)';
}

/// _example is the grey "e.g." text shown in an empty box.
String? _example(Field f) {
  if (f.example != null) {
    return f.example!.isEmpty ? null : 'e.g. ${f.example}';
  }
  return switch (f.kind) {
    FieldKind.rupees => 'e.g. 49 (in rupees)',
    FieldKind.percent => 'e.g. 12.5',
    FieldKind.integer => 'e.g. 10',
    FieldKind.multiline => 'Write in plain words',
    _ => null,
  };
}

/// askForm shows [fields] in a dialog and returns the typed values, or null when cancelled.
Future<Map<String, dynamic>?> askForm(BuildContext context, {required String title, required List<Field> fields, String confirm = 'Save', String? note}) {
  return showDialog<Map<String, dynamic>>(
    context: context,
    builder: (BuildContext context) => _FormDialog(title: title, fields: fields, confirm: confirm, note: note),
  );
}

class _FormDialog extends StatefulWidget {
  const _FormDialog({required this.title, required this.fields, required this.confirm, this.note});

  final String title;
  final List<Field> fields;
  final String confirm;
  final String? note;

  @override
  State<_FormDialog> createState() => _FormDialogState();
}

class _FormDialogState extends State<_FormDialog> {
  /// _text holds the text inputs.
  final Map<String, TextEditingController> _text = <String, TextEditingController>{};

  /// _other holds toggles, choices, picked items, chips, days and picked times.
  final Map<String, Object?> _other = <String, Object?>{};

  /// _rows holds the boxes of table fields.
  final Map<String, List<Map<String, TextEditingController>>> _rows = <String, List<Map<String, TextEditingController>>>{};

  /// _problem is the first field that does not read.
  String? _problem;

  /// _option turns a starting id into a pick option with its name when known.
  PickOption _option(Field f, Object? id) {
    final String key = asString(id);
    return PickOption(key, f.picked[key] ?? f.options[key] ?? key);
  }

  @override
  void initState() {
    super.initState();
    for (final Field f in widget.fields) {
      switch (f.kind) {
        case FieldKind.toggle:
          _other[f.key] = f.initial == true;
        case FieldKind.choice:
          _other[f.key] = f.initial ?? (f.options.isEmpty ? '' : f.options.keys.first);
        case FieldKind.when:
          _other[f.key] = DateTime.tryParse(asString(f.initial));
        case FieldKind.day:
          _other[f.key] = asString(f.initial);
        case FieldKind.pick:
          _other[f.key] = f.initial == null || asString(f.initial).isEmpty ? null : _option(f, f.initial);
        case FieldKind.pickMany:
        case FieldKind.words:
        case FieldKind.numbers:
          final Object? v = f.initial;
          final List<Object?> list = v is List ? v : (v is String && v.isNotEmpty ? v.split(',') : const <Object?>[]);
          _other[f.key] = list.map((Object? x) => _option(f, asString(x).trim())).where((PickOption o) => o.id.isNotEmpty).toList();
          _text[f.key] = TextEditingController();
        case FieldKind.rows:
          final Object? v = f.initial;
          _rows[f.key] = <Map<String, TextEditingController>>[
            if (v is List)
              for (final Object? row in v)
                <String, TextEditingController>{
                  for (int i = 0; i < f.columns.length; i++)
                    f.columns[i].key: TextEditingController(
                      text: f.columns[i].toShown(f.pairs ? (row is List && row.length > i ? row[i] : null) : (row is Map ? row[f.columns[i].key] : null)),
                    ),
                },
          ];
        default:
          _text[f.key] = TextEditingController(text: _start(f));
      }
    }
  }

  String _start(Field f) {
    final Object? v = f.initial;
    if (v == null) {
      return '';
    }
    return switch (f.kind) {
      FieldKind.rupees => v is num ? (v / 100).toStringAsFixed(v % 100 == 0 ? 0 : 2) : '',
      FieldKind.percent => v is num ? (v / 100).toStringAsFixed(v % 100 == 0 ? 0 : 2) : '',
      FieldKind.json => const JsonEncoder.withIndent('  ').convert(v),
      _ => v.toString(),
    };
  }

  @override
  void dispose() {
    for (final TextEditingController c in _text.values) {
      c.dispose();
    }
    for (final List<Map<String, TextEditingController>> rows in _rows.values) {
      for (final Map<String, TextEditingController> row in rows) {
        for (final TextEditingController c in row.values) {
          c.dispose();
        }
      }
    }
    super.dispose();
  }

  /// _read returns the typed answer, or null with [_problem] set.
  Map<String, dynamic>? _read() {
    final Map<String, dynamic> out = <String, dynamic>{};
    for (final Field f in widget.fields) {
      final String raw = _text[f.key]?.text.trim() ?? '';
      Object? v;
      switch (f.kind) {
        case FieldKind.toggle:
        case FieldKind.choice:
          v = _other[f.key];
        case FieldKind.when:
          final DateTime? t = _other[f.key] as DateTime?;
          v = t == null ? null : rfc3339(t);
        case FieldKind.day:
          v = asString(_other[f.key]);
        case FieldKind.integer:
          v = raw.isEmpty ? null : int.tryParse(raw);
          if (raw.isNotEmpty && v == null) {
            _problem = '${f.label}: write a whole number, like 10.';
            return null;
          }
        case FieldKind.rupees:
        case FieldKind.percent:
          final double? d = raw.isEmpty ? null : double.tryParse(raw.replaceAll('₹', '').replaceAll('%', '').trim());
          if (raw.isNotEmpty && d == null) {
            _problem = '${f.label}: write a number, like ${f.kind == FieldKind.rupees ? '49' : '12.5'}.';
            return null;
          }
          v = d == null ? null : (d * 100).round();
        case FieldKind.pick:
          final PickOption? o = _other[f.key] as PickOption?;
          v = o == null ? null : (f.pick?.intIds == true ? int.tryParse(o.id) : o.id);
        case FieldKind.pickMany:
        case FieldKind.words:
        case FieldKind.numbers:
          final List<PickOption> list = <PickOption>[...(_other[f.key] as List<PickOption>?) ?? const <PickOption>[]];
          // Text still in the box counts too, so nobody has to remember Enter.
          for (final String part in raw.split(',')) {
            final String t = part.trim();
            if (t.isEmpty || list.any((PickOption o) => o.id == t)) {
              continue;
            }
            if (f.kind == FieldKind.numbers && int.tryParse(t) == null) {
              _problem = '${f.label}: "$t" is not a whole number.';
              return null;
            }
            list.add(PickOption(t, t));
          }
          final bool ints = f.kind == FieldKind.numbers || f.pick?.intIds == true;
          v = ints ? list.map((PickOption o) => int.tryParse(o.id)).whereType<int>().toList() : list.map((PickOption o) => o.id).toList();
        case FieldKind.rows:
          final List<Object> rows = <Object>[];
          for (final Map<String, TextEditingController> row in _rows[f.key] ?? const <Map<String, TextEditingController>>[]) {
            if (row.values.every((TextEditingController c) => c.text.trim().isEmpty)) {
              continue; // an empty row is ignored
            }
            final Map<String, num> values = <String, num>{};
            for (final RowCol c in f.columns) {
              final num? n = c.toSaved(row[c.key]!.text);
              if (n == null) {
                _problem = '${f.label}: fill "${c.label}" with a number in every row${c.example.isEmpty ? '' : ', like ${c.example}'}.';
                return null;
              }
              values[c.key] = n;
            }
            rows.add(f.pairs ? f.columns.map((RowCol c) => values[c.key]!).toList() : values);
          }
          v = rows;
        case FieldKind.json:
          try {
            v = raw.isEmpty ? null : jsonDecode(raw);
          } on FormatException catch (e) {
            _problem = '${f.label}: ${e.message}.';
            return null;
          }
        case FieldKind.text:
        case FieldKind.multiline:
          v = raw;
      }
      final bool empty = v == null || (v is String && v.isEmpty) || (v is List && v.isEmpty);
      if (f.required && empty) {
        _problem = '${f.label} is needed.';
        return null;
      }
      out[f.key] = v;
    }
    return out;
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData hl = context.hl;
    return AlertDialog(
      title: Text(widget.title),
      content: SizedBox(
        width: 560,
        child: SingleChildScrollView(
          child: Column(
            mainAxisSize: MainAxisSize.min,
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: <Widget>[
              if (widget.note != null)
                Container(
                  margin: EdgeInsets.only(bottom: hl.space.md),
                  padding: EdgeInsets.all(hl.space.md),
                  decoration: BoxDecoration(color: hl.colors.tint(hl.colors.accent, 0.08), borderRadius: BorderRadius.circular(hl.radius.md)),
                  child: Row(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: <Widget>[
                      Icon(FluentIcons.info_24_regular, color: hl.colors.accent, size: 20),
                      SizedBox(width: hl.space.sm),
                      Expanded(child: Text(widget.note!, style: hl.type.body.copyWith(color: hl.colors.ink2))),
                    ],
                  ),
                ),
              if (widget.fields.any((Field f) => f.required))
                Padding(
                  padding: EdgeInsets.only(bottom: hl.space.sm),
                  child: Text('Boxes marked * must be filled.', style: hl.type.caption),
                ),
              ...widget.fields.map(
                (Field f) => Padding(
                  padding: EdgeInsets.only(bottom: hl.space.md),
                  child: _input(context, f),
                ),
              ),
              if (_problem != null)
                Container(
                  padding: EdgeInsets.all(hl.space.sm),
                  decoration: BoxDecoration(color: hl.colors.tint(hl.colors.danger, 0.1), borderRadius: BorderRadius.circular(hl.radius.sm)),
                  child: Text(_problem!, style: hl.type.body.copyWith(color: hl.colors.danger)),
                ),
            ],
          ),
        ),
      ),
      actions: <Widget>[
        TextButton(onPressed: () => Navigator.of(context).pop(), child: const Text('Cancel')),
        FilledButton(
          key: const Key('form-confirm'),
          onPressed: () {
            final Map<String, dynamic>? out = _read();
            if (out == null) {
              setState(() {});
              return;
            }
            Navigator.of(context).pop(out);
          },
          child: Text(widget.confirm),
        ),
      ],
    );
  }

  Widget _input(BuildContext context, Field f) {
    final Widget box = _box(context, f);
    final String? who = f.who;
    if (who == null) {
      return box;
    }
    final HlThemeData hl = context.hl;
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: <Widget>[
        Padding(
          padding: EdgeInsets.only(bottom: hl.space.xs),
          child: Row(
            children: <Widget>[
              Icon(FluentIcons.arrow_swap_24_regular, size: 16, color: hl.colors.accent),
              SizedBox(width: hl.space.xs),
              Flexible(child: Text(who, style: hl.type.caption.copyWith(color: hl.colors.accent, fontWeight: FontWeight.w700))),
            ],
          ),
        ),
        box,
      ],
    );
  }

  Widget _box(BuildContext context, Field f) {
    final String label = f.label + (f.required ? ' *' : '');
    switch (f.kind) {
      case FieldKind.toggle:
        return SwitchListTile(
          contentPadding: EdgeInsets.zero,
          title: Text(f.label),
          subtitle: f.hint == null ? null : Text(f.hint!),
          value: _other[f.key] == true,
          onChanged: (bool v) => setState(() => _other[f.key] = v),
        );
      case FieldKind.choice:
        return DropdownButtonFormField<String>(
          initialValue: f.options.containsKey(_other[f.key]) ? _other[f.key] as String : null,
          isExpanded: true,
          decoration: InputDecoration(labelText: label, helperText: f.hint ?? 'Tap to choose one.', helperMaxLines: 3, border: const OutlineInputBorder()),
          items: f.options.entries.map((MapEntry<String, String> e) => DropdownMenuItem<String>(value: e.key, child: Text(e.value))).toList(),
          onChanged: (String? v) => setState(() => _other[f.key] = v ?? ''),
        );
      case FieldKind.when:
        final DateTime? t = _other[f.key] as DateTime?;
        return OutlinedButton.icon(
          onPressed: () async {
            final DateTime now = DateTime.now();
            final DateTime? picked = await pickDateTime(context, initial: t ?? now, first: now.subtract(const Duration(days: 365)), last: now.add(const Duration(days: 730)));
            if (picked != null) {
              setState(() => _other[f.key] = picked);
            }
          },
          icon: const Icon(FluentIcons.calendar_24_regular, size: 18),
          label: Align(alignment: Alignment.centerLeft, child: Text('${f.label}: ${t == null ? 'tap to pick a day and time' : formatWhen(t.toIso8601String())}')),
        );
      case FieldKind.day:
        return DayBox(label: f.label, value: asString(_other[f.key]), hint: f.hint, required: f.required, onChanged: (String v) => setState(() => _other[f.key] = v));
      case FieldKind.pick:
        final PickSource source = f.pick ?? PickSource.fixed(f.options);
        return PickBox(
          label: f.label,
          source: source,
          value: _other[f.key] as PickOption?,
          hint: f.hint,
          required: f.required,
          onChanged: (PickOption? v) => setState(() => _other[f.key] = v),
        );
      case FieldKind.pickMany:
      case FieldKind.words:
      case FieldKind.numbers:
        final PickSource? source = f.pick ?? (f.kind == FieldKind.pickMany ? PickSource.fixed(f.options) : null);
        return ChipsBox(
          label: label,
          source: source,
          values: (_other[f.key] as List<PickOption>?) ?? const <PickOption>[],
          hint: f.hint,
          example: f.example == null ? null : 'e.g. ${f.example}',
          numbersOnly: f.kind == FieldKind.numbers,
          typed: _text[f.key],
          onChanged: (List<PickOption> v) => setState(() => _other[f.key] = v),
        );
      case FieldKind.rows:
        return RowsBox(label: label, columns: f.columns, controllers: _rows[f.key]!, hint: f.hint);
      default:
        final bool tall = f.kind == FieldKind.multiline || f.kind == FieldKind.json;
        final String suffix = switch (f.kind) {
          FieldKind.rupees => '₹',
          FieldKind.percent => '%',
          _ => '',
        };
        return TextField(
          controller: _text[f.key],
          minLines: tall ? 3 : 1,
          maxLines: tall ? 12 : 1,
          style: f.kind == FieldKind.json ? const TextStyle(fontFamily: 'monospace', fontSize: 13) : null,
          keyboardType: switch (f.kind) {
            FieldKind.integer || FieldKind.rupees || FieldKind.percent => const TextInputType.numberWithOptions(decimal: true),
            _ => tall ? TextInputType.multiline : TextInputType.text,
          },
          decoration: InputDecoration(
            labelText: label,
            hintText: _example(f),
            helperText: f.hint,
            helperMaxLines: 3,
            prefixText: suffix == '₹' ? '₹ ' : null,
            suffixText: suffix == '%' ? '%' : null,
            border: const OutlineInputBorder(),
          ),
        );
    }
  }
}

/// act runs [work], shows [done] or the error, and returns whether it worked.
Future<bool> act(BuildContext context, Future<Object?> Function() work, {required String done}) async {
  try {
    await work();
    if (context.mounted) {
      showDone(context, done);
    }
    return true;
  } on Object catch (e) {
    if (context.mounted) {
      showError(context, e);
    }
    return false;
  }
}

/// askNote asks for a short note (3+ characters) and returns it, or null when cancelled.
Future<String?> askNote(BuildContext context, {required String title, String label = 'Note', String confirm = 'Save'}) async {
  final Map<String, dynamic>? v = await askForm(
    context,
    title: title,
    confirm: confirm,
    fields: <Field>[Field('note', label, kind: FieldKind.multiline, required: true)],
  );
  final String note = asString(v?['note']);
  if (v == null) {
    return null;
  }
  if (note.length < 3) {
    if (context.mounted) {
      showDone(context, 'Write at least 3 characters.');
    }
    return null;
  }
  return note;
}

/// showRecord opens a sheet with every field of [row] (nested values as JSON) and [actions] below.
Future<bool?> showRecord(BuildContext context, {required String title, required Map<String, dynamic> row, List<Widget> Function(BuildContext context)? actions, Widget? top}) {
  return showDialog<bool>(
    context: context,
    builder: (BuildContext context) {
      final HlThemeData hl = context.hl;
      return Dialog(
        insetPadding: EdgeInsets.all(hl.space.xl),
        child: ConstrainedBox(
          constraints: const BoxConstraints(maxWidth: 760, maxHeight: 760),
          child: Padding(
            padding: EdgeInsets.all(hl.space.xl),
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: <Widget>[
                Row(
                  children: <Widget>[
                    Expanded(child: Text(title, style: hl.type.heading)),
                    IconButton(onPressed: () => Navigator.of(context).pop(), icon: const Icon(FluentIcons.dismiss_24_regular)),
                  ],
                ),
                SizedBox(height: hl.space.md),
                Expanded(
                  child: ListView(
                    children: <Widget>[
                      ?top,
                      ...row.entries.map((MapEntry<String, dynamic> e) {
                        final Object? v = e.value;
                        final Widget value = readableValue(context, e.key, v);
                        return Padding(
                          padding: EdgeInsets.only(bottom: hl.space.sm),
                          child: Row(
                            crossAxisAlignment: CrossAxisAlignment.start,
                            children: <Widget>[
                              SizedBox(
                                width: 180,
                                child: Text(words(e.key), style: hl.type.label.copyWith(color: hl.colors.ink2)),
                              ),
                              Expanded(
                                child: Align(alignment: Alignment.centerLeft, child: value),
                              ),
                            ],
                          ),
                        );
                      }),
                    ],
                  ),
                ),
                if (actions != null) ...<Widget>[SizedBox(height: hl.space.md), Wrap(alignment: WrapAlignment.end, spacing: hl.space.sm, runSpacing: hl.space.sm, children: actions(context))],
              ],
            ),
          ),
        ),
      );
    },
  );
}

/// _plain reports whether a value is a single word, number or yes/no.
bool _plain(Object? v) => v == null || v is String || v is num || v is bool;

/// readableValue shows a record value in plain words: a list of words joined with dots, a map of
/// words as label rows (like a product's details), and only deeper data as JSON.
Widget readableValue(BuildContext context, String key, Object? v) {
  final HlThemeData hl = context.hl;
  if (v is List && v.every(_plain)) {
    return SelectableText(v.isEmpty ? '—' : v.map((Object? x) => asString(x)).join('  ·  '));
  }
  if (v is Map && v.values.every(_plain)) {
    if (v.isEmpty) {
      return const Text('—');
    }
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: v.entries
          .map(
            (MapEntry<dynamic, dynamic> e) => Padding(
              padding: EdgeInsets.only(bottom: hl.space.xs / 2),
              child: Text.rich(
                TextSpan(
                  children: <InlineSpan>[
                    TextSpan(text: '${words(asString(e.key))}: ', style: hl.type.label),
                    TextSpan(text: asString(e.value, '—'), style: hl.type.body),
                  ],
                ),
              ),
            ),
          )
          .toList(),
    );
  }
  if (v is Map || v is List) {
    return MonoText(const JsonEncoder.withIndent('  ').convert(v), maxHeight: 220);
  }
  final Object? cell = cellText(key, v);
  return cell is Widget ? cell : SelectableText(asString(cell, '—'));
}

/// HubPage shows several pages under tabs.
class HubPage extends StatelessWidget {
  /// Creates the hub; [tabs] pair a label with a page.
  const HubPage({super.key, required this.tabs});

  /// tabs are the label and page of each tab.
  final List<(String, Widget)> tabs;

  @override
  Widget build(BuildContext context) {
    final HlThemeData hl = context.hl;
    return DefaultTabController(
      length: tabs.length,
      child: Column(
        children: <Widget>[
          Material(
            color: hl.colors.surface,
            child: TabBar(
              isScrollable: true,
              tabAlignment: TabAlignment.start,
              labelStyle: hl.type.label,
              tabs: tabs.map(((String, Widget) t) => Tab(text: t.$1)).toList(),
            ),
          ),
          Expanded(child: TabBarView(children: tabs.map(((String, Widget) t) => t.$2).toList())),
        ],
      ),
    );
  }
}

/// Stat is a number tile on a dashboard.
class Stat extends StatelessWidget {
  /// Creates a tile.
  const Stat(this.label, this.value, {super.key, this.icon});

  /// label names the number.
  final String label;

  /// value is the number, already formatted.
  final String value;

  /// icon decorates the tile.
  final IconData? icon;

  @override
  Widget build(BuildContext context) {
    final HlThemeData hl = context.hl;
    return SizedBox(
      width: 200,
      child: Panel(
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: <Widget>[
            Row(
              children: <Widget>[
                if (icon != null) ...<Widget>[Icon(icon, size: 18, color: hl.colors.accent), SizedBox(width: hl.space.xs)],
                Expanded(
                  child: Text(label, style: hl.type.label.copyWith(color: hl.colors.ink2)),
                ),
              ],
            ),
            SizedBox(height: hl.space.xs),
            Text(value, style: hl.type.heading),
          ],
        ),
      ),
    );
  }
}

/// pretty writes a JSON value for reading.
String pretty(Object? v) => const JsonEncoder.withIndent('  ').convert(v);
