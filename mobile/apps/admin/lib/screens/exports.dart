// CA exports: pick a month, download GSTR-1, 194-O TDS or the trial balance as CSV, and see when
// each was last taken and by whom. Cells that could run as spreadsheet formulas are disarmed by the
// server.

import 'package:flutter/material.dart';
import 'package:hl_kit/hl_kit.dart';

import '../tools.dart' show FileSaver;
import '../session.dart';
import '../ui.dart';

/// exportKinds are the finance exports with their names and what they hold.
const List<(String, String, String)> exportKinds = <(String, String, String)>[
  ('gstr1', 'GSTR-1', 'Every invoice and credit note issued in the month.'),
  ('tds-194o', 'Section 194-O TDS', 'TDS lines per seller, with the reason when none was due.'),
  ('trial-balance', 'Trial balance', 'Debit and credit totals of every ledger account.'),
];

/// ExportsPage downloads the CA exports.
class ExportsPage extends StatefulWidget {
  /// Creates the page.
  const ExportsPage({super.key, required this.session, required this.saveFile});

  /// session is who is signed in.
  final Session session;

  /// saveFile hands the CSV to the browser.
  final FileSaver saveFile;

  @override
  State<ExportsPage> createState() => _ExportsPageState();
}

class _ExportsPageState extends State<ExportsPage> {
  /// _months are the last 24 months, newest first; _month is the chosen one (last month at first).
  late final List<DateTime> _months;
  late DateTime _month;

  /// _last is each export's last download (by name).
  Map<String, Map<String, dynamic>> _last = <String, Map<String, dynamic>>{};

  /// _busy is the export being downloaded.
  String? _busy;

  @override
  void initState() {
    super.initState();
    final DateTime now = DateTime.now();
    _months = List<DateTime>.generate(24, (int i) => DateTime(now.year, now.month - i));
    _month = _months[1];
    _loadHistory();
  }

  Future<void> _loadHistory() async {
    try {
      final List<Map<String, dynamic>> list = asMapList((await widget.session.api.get('/v1/admin/exports'))['exports']);
      if (mounted) {
        setState(() => _last = <String, Map<String, dynamic>>{for (final Map<String, dynamic> e in list) asString(e['name']): asMap(e['last'])});
      }
    } on Object catch (e) {
      if (mounted) {
        showError(context, e);
      }
    }
  }

  /// _date writes a day as YYYY-MM-DD.
  String _date(DateTime d) => '${d.year}-${d.month.toString().padLeft(2, '0')}-${d.day.toString().padLeft(2, '0')}';

  /// _download fetches one export for the chosen month and saves it.
  Future<void> _download(String name) async {
    final String from = _date(_month);
    final String to = _date(DateTime(_month.year, _month.month + 1, 0));
    setState(() => _busy = name);
    try {
      final List<int> bytes = await widget.session.api.getBytes('/v1/admin/exports/$name', query: <String, Object?>{'from': from, 'to': to});
      final bool saved = await widget.saveFile('$name-${from.substring(0, 7)}.csv', bytes, 'text/csv');
      await _loadHistory();
      if (mounted) {
        showDone(context, saved ? 'Downloaded.' : 'Downloads work in the browser only.');
      }
    } on Object catch (e) {
      if (mounted) {
        showError(context, e);
      }
    } finally {
      if (mounted) {
        setState(() => _busy = null);
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData hl = context.hl;
    return ListView(
      padding: EdgeInsets.all(hl.space.xl),
      children: <Widget>[
        PageHeader(
          title: 'CA exports',
          subtitle: 'CSV files for your CA. Amounts are in paise (₹1 = 100). (CA)',
          actions: <Widget>[
            DropdownButton<DateTime>(
              key: const Key('export-month'),
              value: _month,
              onChanged: (DateTime? m) => setState(() => _month = m ?? _month),
              items: _months.map((DateTime m) => DropdownMenuItem<DateTime>(value: m, child: Text(monthName(m)))).toList(),
            ),
          ],
        ),
        ...exportKinds.map(((String, String, String) k) {
          final Map<String, dynamic> last = _last[k.$1] ?? <String, dynamic>{};
          return Padding(
            padding: EdgeInsets.only(bottom: hl.space.lg),
            child: Panel(
              child: Row(
                children: <Widget>[
                  Icon(FluentIcons.table_24_regular, color: hl.colors.ink2),
                  SizedBox(width: hl.space.md),
                  Expanded(
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: <Widget>[
                        Text(k.$2, style: hl.type.label),
                        Text(k.$3, style: hl.type.caption),
                        SizedBox(height: hl.space.xs),
                        Text(
                          last.isEmpty ? 'Not downloaded yet.' : 'Last downloaded ${formatWhen(last['at'])} by ${asString(last['by'])} (${asString(last['from'])} to ${asString(last['to'])})',
                          key: Key('export-last-${k.$1}'),
                          style: hl.type.caption,
                        ),
                      ],
                    ),
                  ),
                  FilledButton.icon(
                    key: Key('export-${k.$1}'),
                    onPressed: _busy == null ? () => _download(k.$1) : null,
                    icon: const Icon(FluentIcons.arrow_download_24_regular),
                    label: Text(_busy == k.$1 ? 'Downloading…' : 'Download CSV'),
                  ),
                ],
              ),
            ),
          );
        }),
      ],
    );
  }
}
