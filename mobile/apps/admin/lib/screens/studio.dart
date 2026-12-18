// Studio: the server-driven pages of the customer app (home, vertical homes, festival and campaign
// pages, shop pages and the slots on native screens). Admins list pages, edit a page's blocks with
// a live phone preview, and move it through the workflow: draft → submit → approve or schedule (by
// another admin when two are required) → live, with rollback to any published version. Templates,
// the festival calendar, zone switches (rain, heat, busy) and the search gaps and block numbers
// that tell what to change live here too.

import 'dart:convert';

import 'package:flutter/material.dart';
import 'package:hl_kit/hl_kit.dart';

import '../session.dart';
import '../ui.dart';
import 'resource.dart';

/// docKinds name the page kinds.
const Map<String, String> docKinds = <String, String>{
  'GLOBAL_HOME': 'Home',
  'VERTICAL_HOME': 'Vertical home',
  'FESTIVAL': 'Festival page',
  'CAMPAIGN': 'Campaign page',
  'MERCHANT_STORE': 'Shop page',
  'MERCHANT_FLAGSHIP': 'Flagship shop page',
  'HYBRID_SLOT': 'Slot on a screen',
  'NAV_TABS': 'Navigation tabs',
};

/// docStatuses name the workflow states.
const Map<String, String> docStatuses = <String, String>{'DRAFT': 'Draft', 'IN_REVIEW': 'In review', 'APPROVED_SCHEDULED': 'Scheduled', 'LIVE': 'Live', 'ARCHIVED': 'Archived'};

/// StudioHub is the Studio place.
class StudioHub extends StatelessWidget {
  /// Creates the hub.
  const StudioHub({super.key, required this.session, required this.search});

  /// session is who is signed in.
  final Session session;

  /// search is the top-bar text.
  final ValueNotifier<String> search;

  @override
  Widget build(BuildContext context) {
    final Session s = session;
    return HubPage(
      tabs: <(String, Widget)>[
        ('Pages', _pages(s)),
        ('Templates', _templates(s)),
        ('Festival calendar', _calendar(s)),
        ('Zone switches', ZoneSwitches(session: s)),
        ('Insights', StudioInsights(session: s)),
      ],
    );
  }

  Widget _pages(Session s) => ResourcePage(
    session: s,
    search: search,
    title: 'Studio pages',
    subtitle: 'Open a page to edit its blocks with a live preview. Changes reach phones only after approval and publish.',
    path: '/v1/admin/studio/docs',
    listKey: 'docs',
    filters: <Filter>[
      Filter('kind', 'Kind', <String, String>{'': 'All', ...docKinds}),
      Filter('status', 'Status', <String, String>{'': 'All', ...docStatuses}),
    ],
    columns: <Col>[
      Col('Name', (Map<String, dynamic> r) => asString(r['name'], asString(r['slug']))),
      Col('Address', (Map<String, dynamic> r) => asString(r['slug'])),
      Col('Kind', (Map<String, dynamic> r) => docKinds[asString(r['doc_kind'])] ?? asString(r['doc_kind'])),
      Col('Blocks', (Map<String, dynamic> r) => (r['blocks'] is List ? (r['blocks'] as List).length : 0)),
      Col('Status', (Map<String, dynamic> r) => StatusText(asString(r['status']).toLowerCase() == 'in_review' ? 'review' : asString(r['status']).toLowerCase())),
      Col('Version', (Map<String, dynamic> r) => 'v${asInt(r['version'])}${r['live_version'] == null ? '' : ' (live v${asInt(r['live_version'])})'}'),
      Col('Updated', (Map<String, dynamic> r) => formatWhen(r['updated_at'])),
    ],
    headerActions: <HeaderAction>[
      if (s.canMarket)
        HeaderAction('New page', (BuildContext c) async {
          final Map<String, dynamic>? v = await askForm(
            c,
            title: 'New Studio page',
            confirm: 'Create',
            fields: <Field>[
              const Field('name', 'Name', example: 'Diwali home page', required: true),
              const Field('slug', 'Address', required: true, hint: 'Like home, v/essentials, p/diwali-2026 or slot:home:tip.'),
              Field('doc_kind', 'Kind', kind: FieldKind.choice, options: docKinds, initial: 'FESTIVAL'),
            ],
          );
          if (v == null || !c.mounted) {
            return false;
          }
          return act(
            c,
            () => s.api.post('/v1/admin/studio/docs', body: <String, dynamic>{...v, 'tenant_scope': 'GLOBAL', 'zone_ids': <int>[], 'theme_spec': <String, dynamic>{}, 'blocks': <dynamic>[]}),
            done: 'Page created as a draft. Open it to add blocks.',
          );
        }, primary: true),
    ],
    onOpen: (BuildContext c, Map<String, dynamic> r) => Navigator.of(c).push<bool>(
      MaterialPageRoute<bool>(
        fullscreenDialog: true,
        builder: (_) => StudioEditor(session: s, id: asString(r['id'])),
      ),
    ),
  );

  Widget _templates(Session s) => ResourcePage(
    session: s,
    search: search,
    title: 'Templates',
    subtitle: 'Ready pages to start from: price-cap stores, flash sales, festival hubs and more. "Use" makes a new draft from one.',
    path: '/v1/admin/studio/templates',
    listKey: 'templates',
    filters: <Filter>[
      Filter('doc_kind', 'Kind', <String, String>{'': 'All', ...docKinds}),
    ],
    columns: <Col>[
      Col('Name', (Map<String, dynamic> r) => asString(r['name'])),
      Col('Kind', (Map<String, dynamic> r) => docKinds[asString(r['doc_kind'])] ?? asString(r['doc_kind'])),
      Col('Added', (Map<String, dynamic> r) => formatWhen(r['created_at'])),
    ],
    actions: <RowAction>[
      if (s.canMarket) ...<RowAction>[
        RowAction('Use', (BuildContext c, Map<String, dynamic> r) async {
          final Map<String, dynamic>? v = await askForm(
            c,
            title: 'New page from ${asString(r['name'])}',
            confirm: 'Create',
            fields: const <Field>[
              Field('name', 'Name', example: 'Diwali home page', required: true),
              Field('slug', 'Address', required: true, hint: 'Like p/under-99 or p/diwali-2026.'),
            ],
          );
          if (v == null || !c.mounted) {
            return false;
          }
          Map<String, dynamic>? doc;
          final bool ok = await act(c, () async {
            doc = asMap((await s.api.post('/v1/admin/studio/templates/${asString(r['id'])}/use', body: <String, dynamic>{...v, 'tenant_scope': 'GLOBAL'}))['doc']);
            return doc;
          }, done: 'Draft made. Edit it, then submit it for approval.');
          if (ok && doc != null && c.mounted) {
            await Navigator.of(c).push<bool>(
              MaterialPageRoute<bool>(
                fullscreenDialog: true,
                builder: (_) => StudioEditor(session: s, id: asString(doc!['id'])),
              ),
            );
          }
          return false;
        }, icon: FluentIcons.copy_24_regular),
        RowAction(
          'Delete',
          (BuildContext c, Map<String, dynamic> r) async {
            if (!await confirmAction(c, title: 'Delete ${asString(r['name'])}?', lines: const <String>['Pages already made from it stay.'], confirmLabel: 'Delete')) {
              return false;
            }
            if (!c.mounted) {
              return false;
            }
            return act(c, () => s.api.delete('/v1/admin/studio/templates/${asString(r['id'])}'), done: 'Template deleted.');
          },
          icon: FluentIcons.delete_24_regular,
          danger: true,
        ),
      ],
    ],
  );

  Widget _calendar(Session s) => ResourcePage(
    session: s,
    search: search,
    title: 'Festival calendar',
    subtitle: 'Festivals and sale days to plan pages and campaigns around.',
    path: '/v1/admin/studio/calendar',
    listKey: 'days',
    columns: <Col>[
      Col('Name', (Map<String, dynamic> r) => asString(r['name'])),
      Col('From', (Map<String, dynamic> r) => asString(r['date_from'])),
      Col('To', (Map<String, dynamic> r) => asString(r['date_to'])),
      Col('City', (Map<String, dynamic> r) => r['city_id'] == null ? 'All' : asString(r['city_id'])),
      Col('Notes', (Map<String, dynamic> r) => asString(r['notes'])),
    ],
    headerActions: <HeaderAction>[if (s.canMarket) HeaderAction('Add day', (BuildContext c) => _editDay(c, s, const <String, dynamic>{}), primary: true)],
    actions: <RowAction>[
      if (s.canMarket) ...<RowAction>[
        RowAction('Edit', (BuildContext c, Map<String, dynamic> r) => _editDay(c, s, r), icon: FluentIcons.edit_24_regular),
        RowAction(
          'Delete',
          (BuildContext c, Map<String, dynamic> r) => act(c, () => s.api.delete('/v1/admin/studio/calendar/${asString(r['id'])}'), done: 'Deleted.'),
          icon: FluentIcons.delete_24_regular,
          danger: true,
        ),
      ],
    ],
  );

  static Future<bool> _editDay(BuildContext c, Session s, Map<String, dynamic> r) async {
    final Map<String, dynamic>? v = await askForm(
      c,
      title: r.isEmpty ? 'Add a calendar day' : 'Edit ${asString(r['name'])}',
      fields: <Field>[
        Field('name', 'Name', initial: r['name'], required: true, example: 'Diwali'),
        Field('date_from', 'From', kind: FieldKind.day, initial: r['date_from'], required: true),
        Field('date_to', 'To', kind: FieldKind.day, initial: r['date_to'], required: true),
        Field('city_id', 'Only in this city (optional)', kind: FieldKind.pick, pick: picks.city, initial: r['city_id'], hint: 'Leave empty for every city.'),
        Field('notes', 'Notes', initial: r['notes'], example: 'Sweets and lights sell most this week'),
      ],
    );
    if (v == null || !c.mounted) {
      return false;
    }
    final Map<String, dynamic> body = <String, dynamic>{'id': asString(r['id']), ...v, 'notes': asString(v['notes'])};
    return act(
      c,
      () => r.isEmpty ? s.api.post('/v1/admin/studio/calendar', body: body) : s.api.patch('/v1/admin/studio/calendar/${asString(r['id'])}', body: body),
      done: 'Saved.',
    );
  }
}

/// _lookupKinds maps a data ref kind to the Studio lookup list it picks from, and whether it
/// takes several items (else exactly one).
const Map<String, (String, bool)> _lookupKinds = <String, (String, bool)>{
  'product': ('product', true),
  'sku': ('product', true),
  'category': ('category', false),
  'categories': ('category', false),
  'brand': ('brand', false),
  'brands': ('brand', true),
  'tag': ('tag', false),
  'collection': ('list', false),
  'stores': ('store', true),
};

/// _LookupDialog searches one Studio pick list and returns the chosen ids, in the order picked.
class _LookupDialog extends StatefulWidget {
  const _LookupDialog({required this.session, required this.kind, required this.many, required this.vertical, required this.initial});

  final Session session;
  final String kind;
  final bool many;
  final String vertical;
  final List<String> initial;

  @override
  State<_LookupDialog> createState() => _LookupDialogState();
}

class _LookupDialogState extends State<_LookupDialog> {
  final TextEditingController _q = TextEditingController();
  late final List<String> _picked = List<String>.of(widget.initial);
  final Map<String, String> _names = <String, String>{};
  List<Map<String, dynamic>> _items = <Map<String, dynamic>>[];
  Object? _error;
  bool _loading = true;
  int _run = 0;

  @override
  void initState() {
    super.initState();
    _search();
  }

  @override
  void dispose() {
    _q.dispose();
    super.dispose();
  }

  Future<void> _search() async {
    final int run = ++_run;
    setState(() {
      _loading = true;
      _error = null;
    });
    try {
      final String q = Uri(queryParameters: <String, String>{
        'kind': widget.kind,
        if (_q.text.trim().isNotEmpty) 'q': _q.text.trim(),
        if (widget.vertical.isNotEmpty && widget.kind != 'tag' && widget.kind != 'list') 'vertical': widget.vertical,
        'limit': '50',
      }).query;
      final Map<String, dynamic> a = await widget.session.api.get('/v1/admin/studio/lookup?$q');
      if (!mounted || run != _run) {
        return;
      }
      setState(() {
        _items = asMapList(a['items']);
        for (final Map<String, dynamic> it in _items) {
          _names[asString(it['id'])] = asString(it['label']);
        }
        _loading = false;
      });
    } on Object catch (e) {
      if (mounted && run == _run) {
        setState(() {
          _error = e;
          _loading = false;
        });
      }
    }
  }

  void _toggle(String id) {
    setState(() {
      if (!widget.many) {
        _picked
          ..clear()
          ..add(id);
      } else if (_picked.contains(id)) {
        _picked.remove(id);
      } else if (_picked.length < 40) {
        _picked.add(id);
      }
    });
  }

  @override
  Widget build(BuildContext context) {
    return AlertDialog(
      title: Text('Pick ${widget.many ? '${words(widget.kind)}s' : 'a ${words(widget.kind).toLowerCase()}'}'),
      content: SizedBox(
        width: 520,
        height: 480,
        child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
          TextField(
            key: const Key('lookup-search'),
            controller: _q,
            decoration: const InputDecoration(prefixIcon: Icon(FluentIcons.search_24_regular), labelText: 'Search', border: OutlineInputBorder()),
            onSubmitted: (_) => _search(),
            onChanged: (_) => _search(),
          ),
          const SizedBox(height: 8),
          Text(
            _picked.isEmpty ? 'Nothing picked.' : 'Picked: ${_picked.map((String id) => _names[id] ?? id).join(', ')}',
            maxLines: 2,
            overflow: TextOverflow.ellipsis,
          ),
          const SizedBox(height: 8),
          Expanded(
            child: _loading
                ? const Center(child: CircularProgressIndicator())
                : _error != null
                    ? ErrorPanel(error: _error!, onRetry: _search)
                    : _items.isEmpty
                        ? const Center(child: Text('Nothing matches.'))
                        : ListView.builder(
                            itemCount: _items.length,
                            itemBuilder: (BuildContext c, int i) {
                              final Map<String, dynamic> it = _items[i];
                              final String id = asString(it['id']);
                              final int at = _picked.indexOf(id);
                              final String sub = <String>[
                                if (widget.many && at >= 0) '#${at + 1}',
                                asString(it['sub']),
                                if (it['count'] != null) '${asInt(it['count'])} products',
                              ].where((String x) => x.isNotEmpty).join(' · ');
                              return CheckboxListTile(
                                value: at >= 0,
                                onChanged: (_) => _toggle(id),
                                title: Text(asString(it['label'])),
                                subtitle: sub.isEmpty ? null : Text(sub),
                                controlAffinity: ListTileControlAffinity.leading,
                              );
                            },
                          ),
          ),
        ]),
      ),
      actions: <Widget>[
        TextButton(onPressed: () => Navigator.pop(context), child: const Text('Cancel')),
        if (widget.many) TextButton(onPressed: () => setState(_picked.clear), child: const Text('Clear')),
        FilledButton(key: const Key('lookup-done'), onPressed: () => Navigator.pop(context, _picked), child: const Text('Use these')),
      ],
    );
  }
}

/// StudioEditor edits one page: blocks on the left, a live phone preview on the right, and the
/// workflow buttons on top.
class StudioEditor extends StatefulWidget {
  /// Creates the editor for page [id].
  const StudioEditor({super.key, required this.session, required this.id});

  /// session is who is signed in.
  final Session session;

  /// id is the page.
  final String id;

  @override
  State<StudioEditor> createState() => _StudioEditorState();
}

class _StudioEditorState extends State<StudioEditor> {
  /// _doc is the page as last loaded or saved.
  Map<String, dynamic>? _doc;

  /// _versions are the page's published versions.
  List<Map<String, dynamic>> _versions = <Map<String, dynamic>>[];

  /// _blocks is the working list of blocks (edited here, saved with Save).
  List<Map<String, dynamic>> _blocks = <Map<String, dynamic>>[];

  /// _catalogue is the server's block catalogue.
  Map<String, dynamic> _catalogue = <String, dynamic>{};

  /// _dirty is true when there are unsaved changes.
  bool _dirty = false;

  /// _busy is true while a request runs.
  bool _busy = false;

  /// _error is the load failure.
  Object? _error;

  /// _preview is the last rendered screen; _previewError its failure.
  Map<String, dynamic>? _preview;
  Object? _previewError;

  /// _changed tells the list to reload when the editor closes.
  bool _changed = false;

  Session get _s => widget.session;

  @override
  void initState() {
    super.initState();
    _load();
  }

  Future<void> _load() async {
    setState(() {
      _error = null;
      _busy = true;
    });
    try {
      final Map<String, dynamic> a = await _s.api.get('/v1/admin/studio/docs/${widget.id}');
      if (_catalogue.isEmpty) {
        _catalogue = await _s.api.get('/v1/admin/studio/blocks');
      }
      _take(asMap(a['doc']));
      _versions = asMapList(a['versions']);
    } on Object catch (e) {
      _error = e;
    }
    if (mounted) {
      setState(() => _busy = false);
      _renderPreview();
    }
  }

  void _take(Map<String, dynamic> doc) {
    _doc = doc;
    _blocks = asMapList(doc['blocks']).map((Map<String, dynamic> b) => Map<String, dynamic>.from(jsonDecode(jsonEncode(b)) as Map)).toList();
    _dirty = false;
  }

  Map<String, dynamic> get _body => <String, dynamic>{
    'name': asString(_doc?['name']),
    'zone_ids': _doc?['zone_ids'] ?? <int>[],
    'theme_spec': _doc?['theme_spec'] ?? <String, dynamic>{},
    'blocks': _blocks,
    'tabs': _doc?['tabs'] ?? <dynamic>[],
  };

  Future<void> _renderPreview() async {
    final Map<String, dynamic>? d = _doc;
    if (d == null) {
      return;
    }
    try {
      final Map<String, dynamic> a = await _s.api.post(
        '/v1/admin/studio/preview',
        body: <String, dynamic>{'doc_kind': d['doc_kind'], 'slug': d['slug'], 'tenant_scope': d['tenant_scope'], 'body': _body, 'lat': 18.5204, 'lng': 73.8567, 'lang': 'en'},
      );
      if (mounted) {
        setState(() {
          _preview = asMap(a['screen']);
          _previewError = null;
        });
      }
    } on Object catch (e) {
      if (mounted) {
        setState(() => _previewError = e);
      }
    }
  }

  void _edit(void Function() change) {
    setState(() {
      change();
      _dirty = true;
    });
    _renderPreview();
  }

  Future<bool> _save() async {
    setState(() => _busy = true);
    try {
      final Map<String, dynamic> a = await _s.api.put('/v1/admin/studio/docs/${widget.id}', body: _body);
      _take(asMap(a['doc']));
      _changed = true;
      if (mounted) {
        showDone(context, 'Saved as a draft.');
      }
      return true;
    } on Object catch (e) {
      if (mounted) {
        showError(context, e);
      }
      return false;
    } finally {
      if (mounted) {
        setState(() => _busy = false);
      }
    }
  }

  /// _step runs one workflow step and takes the answer.
  Future<void> _step(String action, {Map<String, dynamic>? body, required String done}) async {
    if (_dirty && !await _save()) {
      return;
    }
    setState(() => _busy = true);
    try {
      final Map<String, dynamic> a = await _s.api.post('/v1/admin/studio/docs/${widget.id}/$action', body: body ?? <String, dynamic>{});
      _take(asMap(a['doc']));
      _changed = true;
      if (mounted) {
        showDone(context, done);
      }
      await _load();
    } on Object catch (e) {
      if (mounted) {
        showError(context, e);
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
    final Map<String, dynamic>? d = _doc;
    return PopScope(
      canPop: false,
      onPopInvokedWithResult: (bool didPop, Object? _) async {
        if (didPop) {
          return;
        }
        if (_dirty && !await confirmAction(context, title: 'Leave without saving?', lines: const <String>['Your changes to the blocks will be lost.'], confirmLabel: 'Leave')) {
          return;
        }
        if (context.mounted) {
          Navigator.of(context).pop(_changed);
        }
      },
      child: Scaffold(
        appBar: AppBar(
          title: Text(d == null ? 'Studio page' : '${asString(d['name'], asString(d['slug']))} · ${docKinds[asString(d['doc_kind'])] ?? ''}'),
          actions: <Widget>[
            if (d != null)
              Padding(
                padding: EdgeInsets.only(right: hl.space.md),
                child: Center(child: StatusText(asString(d['status']).toLowerCase())),
              ),
            if (d != null) ..._workflow(d),
            SizedBox(width: hl.space.md),
          ],
          bottom: _busy ? const PreferredSize(preferredSize: Size.fromHeight(2), child: LinearProgressIndicator(minHeight: 2)) : null,
        ),
        body: _error != null
            ? Padding(
                padding: EdgeInsets.all(hl.space.xl),
                child: ErrorPanel(error: _error!, onRetry: _load),
              )
            : d == null
            ? const Center(child: CircularProgressIndicator())
            : Row(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: <Widget>[
                  Expanded(flex: 5, child: _blockList(context, d)),
                  VerticalDivider(width: 1, color: hl.colors.hairline),
                  SizedBox(width: 420, child: _phone(context)),
                ],
              ),
      ),
    );
  }

  /// _workflow are the buttons the page's status allows.
  List<Widget> _workflow(Map<String, dynamic> d) {
    final String st = asString(d['status']);
    final bool can = _s.canMarket;
    final bool mine = asString(d['submitted_by']) == 'admin:${_s.adminId}' || asString(d['submitted_by']) == _s.adminId;
    Widget b(String label, IconData icon, VoidCallback? go, {bool filled = false}) => Padding(
      padding: const EdgeInsets.only(left: 8),
      child: filled
          ? FilledButton.icon(onPressed: _busy ? null : go, icon: Icon(icon, size: 18), label: Text(label))
          : OutlinedButton.icon(onPressed: _busy ? null : go, icon: Icon(icon, size: 18), label: Text(label)),
    );
    if (!can) {
      return <Widget>[];
    }
    return <Widget>[
      if (st == 'DRAFT' || st == 'LIVE' || st == 'APPROVED_SCHEDULED') b('Save', FluentIcons.save_24_regular, _dirty ? _save : null),
      if (st == 'DRAFT') b('Submit for approval', FluentIcons.send_24_regular, () => _step('submit', done: 'Sent for approval. Another admin approves it.'), filled: true),
      if (st == 'IN_REVIEW') ...<Widget>[
        b('Reject', FluentIcons.dismiss_24_regular, () async {
          final String? note = await askReason(context, title: 'Send back with a reason', confirmLabel: 'Reject');
          if (note != null) {
            await _step('reject', body: <String, dynamic>{'note': note}, done: 'Sent back to draft.');
          }
        }),
        b('Schedule', FluentIcons.calendar_clock_24_regular, mine ? null : _schedule),
        b('Approve and publish', FluentIcons.rocket_24_regular, mine ? null : () => _step('publish', done: 'Live. Phones get it on their next refresh.'), filled: true),
      ],
      if (_versions.isNotEmpty) b('Roll back', FluentIcons.history_24_regular, _rollback),
      PopupMenuButton<String>(
        tooltip: 'More',
        onSelected: (String v) async {
          if (v == 'link') {
            await _previewLink();
          } else if (v == 'archive') {
            if (await confirmAction(context, title: 'Archive this page?', lines: const <String>['It stops being served. Archived pages cannot be edited again.'], confirmLabel: 'Archive')) {
              await _step('archive', done: 'Archived.');
            }
          } else if (v == 'look') {
            await _editLook();
          } else if (v == 'shuffle') {
            await _shuffleLook();
          } else if (v == 'template') {
            await _saveTemplate(d);
          } else if (v == 'stats') {
            await _stats(d);
          }
        },
        itemBuilder: (_) => const <PopupMenuEntry<String>>[
          PopupMenuItem<String>(value: 'look', child: Text('Page colours')),
          PopupMenuItem<String>(value: 'shuffle', child: Text('Try another palette')),
          PopupMenuItem<String>(value: 'link', child: Text('Phone preview link')),
          PopupMenuItem<String>(value: 'stats', child: Text('Block numbers (14 days)')),
          PopupMenuItem<String>(value: 'template', child: Text('Save as template')),
          PopupMenuItem<String>(value: 'archive', child: Text('Archive page')),
        ],
      ),
    ];
  }

  Map<String, dynamic> get _theme => Map<String, dynamic>.from(asMap(_doc?['theme_spec']));

  /// _setTheme puts a new look on the page (saved with the blocks).
  void _setTheme(Map<String, dynamic> t) {
    t.removeWhere((String k, dynamic v) => v == null || (v is String && v.isEmpty));
    _edit(() => _doc = <String, dynamic>{...?_doc, 'theme_spec': t});
  }

  /// _editLook picks a festival preset or a palette, light or dark, and a festival touch. The
  /// buy button colour stays locked whatever is picked.
  Future<void> _editLook() async {
    final Map<String, dynamic> a;
    try {
      a = await _s.api.get('/v1/admin/studio/palettes');
    } on Object catch (e) {
      if (mounted) {
        showError(context, e);
      }
      return;
    }
    if (!mounted) {
      return;
    }
    final Map<String, dynamic> t = _theme;
    final Map<String, String> presets = <String, String>{'': 'None', for (final Map<String, dynamic> p in asMapList(a['presets'])) asString(p['id']): asString(p['name'])};
    final Map<String, String> palettes = <String, String>{'': 'From the preset', for (final Map<String, dynamic> p in asMapList(a['palettes'])) asString(p['id']): asString(p['name'])};
    final Map<String, dynamic>? v = await askForm(
      context,
      title: 'Page colours',
      note: 'A preset names a palette and a festival touch. Picking a palette here wins over the preset. The buy button colour never changes.',
      fields: <Field>[
        Field('preset_id', 'Preset', kind: FieldKind.choice, options: presets, initial: asString(t['preset_id'])),
        Field('palette_id', 'Palette', kind: FieldKind.choice, options: palettes, initial: asString(t['palette_id'])),
        Field('mode', 'Light or dark', kind: FieldKind.choice, options: const <String, String>{'system': 'Follow the phone', 'light': 'Light', 'dark': 'Dark'}, initial: asString(t['mode']).isEmpty ? 'system' : asString(t['mode'])),
        Field('decoration', 'Festival touch (diyas, rangoli…)', example: 'diyas', initial: asString(t['decoration'])),
      ],
    );
    if (v != null) {
      _setTheme(<String, dynamic>{...t, ...v});
    }
  }

  /// _shuffleLook asks the server for a different palette for this page.
  Future<void> _shuffleLook() async {
    final Map<String, dynamic> t = _theme;
    try {
      final Map<String, dynamic> a = await _s.api.get('/v1/admin/studio/palettes/shuffle?current=${Uri.encodeQueryComponent(asString(t['palette_id']))}');
      final Map<String, dynamic> p = asMap(a['palette']);
      if (asString(p['id']).isNotEmpty && mounted) {
        _setTheme(<String, dynamic>{...t, 'palette_id': asString(p['id'])});
        showDone(context, 'Palette: ${asString(p['name'])}. Save to keep it.');
      }
    } on Object catch (e) {
      if (mounted) {
        showError(context, e);
      }
    }
  }

  Future<void> _schedule() async {
    final Map<String, dynamic>? v = await askForm(
      context,
      title: 'Schedule this page',
      confirm: 'Approve and schedule',
      fields: const <Field>[
        Field('publish_at', 'Goes live', kind: FieldKind.when, required: true),
        Field('expire_at', 'Stops (optional)', kind: FieldKind.when),
      ],
    );
    if (v != null) {
      v.removeWhere((String k, dynamic x) => x == null);
      await _step('schedule', body: v, done: 'Approved. It goes live at the time you picked.');
    }
  }

  Future<void> _rollback() async {
    final Map<String, dynamic>? v = await askForm(
      context,
      title: 'Roll back to a published version',
      confirm: 'Roll back',
      fields: <Field>[
        Field(
          'version',
          'Version',
          kind: FieldKind.choice,
          options: <String, String>{for (final Map<String, dynamic> x in _versions) asInt(x['version']).toString(): 'v${asInt(x['version'])} · ${formatWhen(x['published_at'] ?? x['created_at'])}'},
        ),
      ],
    );
    if (v != null) {
      await _step('rollback', body: <String, dynamic>{'version': int.tryParse(asString(v['version'])) ?? 0}, done: 'Rolled back. That version is served again.');
    }
  }

  Future<void> _previewLink() async {
    try {
      final Map<String, dynamic> a = await _s.api.post('/v1/admin/studio/docs/${widget.id}/preview-link');
      if (mounted) {
        await showRecord(
          context,
          title: 'Phone preview link',
          row: a,
          top: const Padding(
            padding: EdgeInsets.only(bottom: 12),
            child: Text('Open the path in the customer app with the header set to the token to see this draft on a real phone. It expires soon.'),
          ),
        );
      }
    } on Object catch (e) {
      if (mounted) {
        showError(context, e);
      }
    }
  }

  Future<void> _saveTemplate(Map<String, dynamic> d) async {
    final Map<String, dynamic>? v = await askForm(
      context,
      title: 'Save as template',
      confirm: 'Save',
      fields: <Field>[Field('name', 'Template name', example: 'Diwali home page', initial: asString(d['name']), required: true)],
    );
    if (v == null || !mounted) {
      return;
    }
    await act(context, () => _s.api.post('/v1/admin/studio/templates', body: <String, dynamic>{'name': v['name'], 'doc_id': widget.id, 'preview_url': ''}), done: 'Template saved.');
  }

  Future<void> _stats(Map<String, dynamic> d) async {
    try {
      final Map<String, dynamic> a = await _s.api.get('/v1/admin/studio/stats', query: <String, Object?>{'slug': d['slug'], 'scope': d['tenant_scope'], 'days': 14});
      if (!mounted) {
        return;
      }
      await showRecord(context, title: 'Block numbers, last 14 days', row: <String, dynamic>{for (final Map<String, dynamic> b in asMapList(a['blocks'])) asString(b['block_id']): b['total']});
    } on Object catch (e) {
      if (mounted) {
        showError(context, e);
      }
    }
  }

  Widget _blockList(BuildContext context, Map<String, dynamic> d) {
    final HlThemeData hl = context.hl;
    final bool editable = _s.canMarket && asString(d['status']) != 'ARCHIVED' && asString(d['status']) != 'IN_REVIEW';
    return ListView(
      padding: EdgeInsets.all(hl.space.xl),
      children: <Widget>[
        Row(
          children: <Widget>[
            Expanded(child: Text('Blocks (${_blocks.length} of 60)', style: hl.type.heading)),
            if (editable) FilledButton.icon(onPressed: _addBlock, icon: const Icon(FluentIcons.add_24_regular, size: 18), label: const Text('Add block')),
          ],
        ),
        if (asString(d['note']).isNotEmpty) ...<Widget>[
          SizedBox(height: hl.space.sm),
          Panel(
            child: Text('Reviewer note: ${asString(d['note'])}', style: hl.type.body.copyWith(color: hl.colors.warning)),
          ),
        ],
        if (asString(d['status']) == 'IN_REVIEW') ...<Widget>[
          SizedBox(height: hl.space.sm),
          Text('In review: approve or reject it to edit again.', style: hl.type.body.copyWith(color: hl.colors.ink2)),
        ],
        SizedBox(height: hl.space.md),
        if (_blocks.isEmpty) Text('No blocks yet. Add a hero, a rail or a grid to start.', style: hl.type.body.copyWith(color: hl.colors.ink2)),
        for (int i = 0; i < _blocks.length; i++)
          Padding(
            padding: EdgeInsets.only(bottom: hl.space.sm),
            child: Panel(
              padding: EdgeInsets.symmetric(horizontal: hl.space.md, vertical: hl.space.sm),
              child: Row(
                children: <Widget>[
                  Icon(_blockIcon(asString(_blocks[i]['type'])), color: hl.colors.accent),
                  SizedBox(width: hl.space.md),
                  Expanded(
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: <Widget>[
                        Text(_blockTitle(_blocks[i]), style: hl.type.label),
                        Text('${words(asString(_blocks[i]['type']))} · ${asString(_blocks[i]['id'])}${_dataWords(_blocks[i])}', style: hl.type.caption.copyWith(color: hl.colors.ink2)),
                      ],
                    ),
                  ),
                  if (editable) ...<Widget>[
                    IconButton(tooltip: 'Move up', onPressed: i == 0 ? null : () => _edit(() => _blocks.insert(i - 1, _blocks.removeAt(i))), icon: const Icon(FluentIcons.arrow_up_24_regular)),
                    IconButton(
                      tooltip: 'Move down',
                      onPressed: i == _blocks.length - 1 ? null : () => _edit(() => _blocks.insert(i + 1, _blocks.removeAt(i))),
                      icon: const Icon(FluentIcons.arrow_down_24_regular),
                    ),
                    IconButton(tooltip: 'Edit', onPressed: () => _editBlock(i), icon: const Icon(FluentIcons.edit_24_regular)),
                    if (_lookupKinds.containsKey(asString(asMap(_blocks[i]['data_ref'])['kind'])))
                      IconButton(tooltip: 'Pick items', onPressed: () => _pickItems(i), icon: const Icon(FluentIcons.checkbox_checked_24_regular)),
                    IconButton(
                      tooltip: 'Copy',
                      onPressed: _blocks.length >= 60
                          ? null
                          : () => _edit(() {
                              final Map<String, dynamic> copy = Map<String, dynamic>.from(jsonDecode(jsonEncode(_blocks[i])) as Map);
                              copy['id'] = _newId(asString(copy['type']));
                              _blocks.insert(i + 1, copy);
                            }),
                      icon: const Icon(FluentIcons.copy_24_regular),
                    ),
                    IconButton(
                      tooltip: 'Remove',
                      onPressed: () => _edit(() => _blocks.removeAt(i)),
                      icon: Icon(FluentIcons.delete_24_regular, color: hl.colors.danger),
                    ),
                  ],
                ],
              ),
            ),
          ),
      ],
    );
  }

  String _blockTitle(Map<String, dynamic> b) {
    final Object? t = asMap(b['props'])['title'];
    final String title = t is Map ? asString(t['en']) : asString(t);
    return title.isEmpty ? words(asString(b['type'])) : title;
  }

  String _dataWords(Map<String, dynamic> b) {
    final Map<String, dynamic> ref = asMap(b['data_ref']);
    if (ref.isEmpty) {
      return '';
    }
    final String rule = asString(ref['rule']);
    return ' · ${words(asString(ref['kind']))}${rule.isNotEmpty ? ': ${words(rule)}' : ''}';
  }

  IconData _blockIcon(String type) => switch (type) {
    'hero_carousel' => FluentIcons.image_multiple_24_regular,
    'bento_spotlight_grid' => FluentIcons.grid_24_regular,
    'category_icon_matrix' => FluentIcons.apps_24_regular,
    'horizontal_product_rail' || 'buy_again_rail' || 'recommendation_rail' => FluentIcons.arrow_right_24_regular,
    'countdown_flash_strip' => FluentIcons.timer_24_regular,
    'price_point_strip' => FluentIcons.money_24_regular,
    'value_savings_grid' || 'product_grid_section' => FluentIcons.table_24_regular,
    'brand_spotlight_rail' => FluentIcons.star_24_regular,
    'inline_contextual_banner' => FluentIcons.megaphone_24_regular,
    'quick_action_strip' => FluentIcons.flash_24_regular,
    'merchant_header_card' => FluentIcons.building_shop_24_regular,
    _ => FluentIcons.square_24_regular,
  };

  String _newId(String type) {
    final Set<String> taken = _blocks.map((Map<String, dynamic> b) => asString(b['id'])).toSet();
    final String base = type.split('_').first;
    int n = 1;
    while (taken.contains('$base$n')) {
      n++;
    }
    return '$base$n';
  }

  Future<void> _addBlock() async {
    if (_blocks.length >= 60) {
      showDone(context, 'A page has at most 60 blocks.');
      return;
    }
    final List<Map<String, dynamic>> types = asMapList(_catalogue['blocks']);
    final String? type = await showDialog<String>(
      context: context,
      builder: (BuildContext c) => SimpleDialog(
        title: const Text('Add a block'),
        children: types
            .map(
              (Map<String, dynamic> t) => SimpleDialogOption(
                onPressed: () => Navigator.of(c).pop(asString(t['type'])),
                child: ListTile(leading: Icon(_blockIcon(asString(t['type']))), title: Text(words(asString(t['type'])))),
              ),
            )
            .toList(),
      ),
    );
    if (type == null) {
      return;
    }
    final Map<String, dynamic> info = types.firstWhere((Map<String, dynamic> t) => asString(t['type']) == type, orElse: () => <String, dynamic>{});
    final List<String> variants = (info['card_variants'] as List<dynamic>? ?? <dynamic>[]).map((Object? v) => asString(v)).toList();
    final List<String> refs = (info['data_ref_kinds'] as List<dynamic>? ?? <dynamic>[]).map((Object? v) => asString(v)).toList();
    final Map<String, dynamic> block = <String, dynamic>{
      'id': _newId(type),
      'type': type,
      'props': <String, dynamic>{
        if (asBool(info['title_required'])) 'title': <String, String>{'en': words(type), 'hi': '', 'mr': ''},
      },
      if (variants.isNotEmpty) 'card_variant': variants.first,
      if (refs.isNotEmpty) 'data_ref': <String, dynamic>{'kind': refs.contains('dynamic') ? 'dynamic' : refs.first, if (refs.contains('dynamic')) 'rule': 'bestsellers'},
      if (asBool(info['action_required'])) 'action': <String, dynamic>{'type': 'none'},
    };
    _edit(() => _blocks.add(block));
    await _editBlock(_blocks.length - 1);
  }

  /// _pickItems chooses the block's items by name from the live catalogue (the Studio lookup),
  /// instead of typing ids.
  Future<void> _pickItems(int i) async {
    final Map<String, dynamic> ref = asMap(_blocks[i]['data_ref']);
    final (String lookup, bool many) = _lookupKinds[asString(ref['kind'])]!;
    final List<String>? ids = await showDialog<List<String>>(
      context: context,
      builder: (BuildContext c) => _LookupDialog(
        session: _s,
        kind: lookup,
        many: many,
        vertical: asString(ref['vertical']),
        initial: <String>[for (final Object? e in (ref['ids'] as List<dynamic>? ?? const <dynamic>[])) e.toString()],
      ),
    );
    if (ids == null || !mounted) {
      return;
    }
    _edit(() {
      final Map<String, dynamic> next = <String, dynamic>{...ref};
      if (ids.isEmpty) {
        next.remove('ids');
      } else {
        next['ids'] = ids;
      }
      _blocks[i] = <String, dynamic>{..._blocks[i], 'data_ref': next};
    });
  }

  /// _editBlock edits the common settings with fields and the rest as JSON.
  Future<void> _editBlock(int i) async {
    final Map<String, dynamic> b = _blocks[i];
    final Map<String, dynamic> info = asMapList(_catalogue['blocks']).firstWhere((Map<String, dynamic> t) => asString(t['type']) == asString(b['type']), orElse: () => <String, dynamic>{});
    final Map<String, dynamic> props = Map<String, dynamic>.from(asMap(b['props']));
    final Object? title = props.remove('title');
    final Object? subtitle = props.remove('subtitle');
    final Map<String, dynamic> t = title is Map ? Map<String, dynamic>.from(title) : <String, dynamic>{'en': asString(title)};
    final Map<String, dynamic> st = subtitle is Map ? Map<String, dynamic>.from(subtitle) : <String, dynamic>{'en': asString(subtitle)};
    final List<String> variants = (info['card_variants'] as List<dynamic>? ?? <dynamic>[]).map((Object? v) => asString(v)).toList();
    final List<String> refs = (info['data_ref_kinds'] as List<dynamic>? ?? <dynamic>[]).map((Object? v) => asString(v)).toList();
    final List<String> rules = (_catalogue['dynamic_rules'] as List<dynamic>? ?? <dynamic>[]).map((Object? v) => asString(v)).toList();
    final List<String> actions = (_catalogue['action_types'] as List<dynamic>? ?? <dynamic>[]).map((Object? v) => asString(v)).toList();
    final Map<String, dynamic> ref = asMap(b['data_ref']);
    final Map<String, dynamic> action = asMap(b['action']);
    final String propNotes = asMapList(info['props'])
        .where((Map<String, dynamic> p) => asString(p['name']) != 'title' && asString(p['name']) != 'subtitle')
        .map((Map<String, dynamic> p) => '${asString(p['name'])}${asBool(p['required']) ? ' (needed)' : ''}: ${asString(p['note'], asString(p['kind']))}')
        .join('\n');
    final Map<String, dynamic>? v = await askForm(
      context,
      title: 'Edit ${words(asString(b['type']))}',
      confirm: 'Apply',
      fields: <Field>[
        Field('id', 'Block id', initial: b['id'], required: true, hint: 'Unique on the page; numbers and reports use it.'),
        Field('title_en', 'Title (English)', example: 'Festive deals', initial: t['en']),
        Field('title_hi', 'Title (Hindi)', example: 'त्योहार के ऑफ़र', initial: t['hi']),
        Field('title_mr', 'Title (Marathi)', example: 'सणाचे ऑफर', initial: t['mr']),
        Field('subtitle_en', 'Subtitle (English)', example: 'Up to 40% off sweets', initial: st['en']),
        if (variants.isNotEmpty)
          Field('card_variant', 'Card design', kind: FieldKind.choice, initial: b['card_variant'] ?? variants.first, options: <String, String>{for (final String x in variants) x: words(x)}),
        if (refs.isNotEmpty) ...<Field>[
          Field('ref_kind', 'Products from', kind: FieldKind.choice, initial: ref['kind'] ?? refs.first, options: <String, String>{for (final String x in refs) x: words(x)}),
          Field(
            'ref_rule',
            'Rule (when "Dynamic")',
            kind: FieldKind.choice,
            initial: ref['rule'] ?? (rules.isEmpty ? '' : rules.first),
            options: <String, String>{for (final String x in rules) x: words(x)},
          ),
          Field(
            'ref_ids',
            'Which ones (not for Dynamic)',
            kind: FieldKind.words,
            initial: ref['ids'],
            example: 'organic',
            hint: 'Easier: use "Pick items" on the block. Here, type one id or code and press Enter for each.',
          ),
          Field(
            'ref_filters',
            'Filters (JSON, optional)',
            kind: FieldKind.json,
            initial: <String, dynamic>{
              for (final String k in <String>['min_price_paise', 'max_price_paise', 'min_discount_bp', 'on_promotion', 'tag', 'brand_ids', 'vertical', 'sort', 'limit'])
                if (ref[k] != null) k: ref[k],
            },
            hint: 'Like {"max_price_paise": 9900, "min_discount_bp": 2000, "limit": 12}. Also: on_promotion, tag, brand_ids, vertical, sort.',
          ),
        ],
        if (actions.isNotEmpty) ...<Field>[
          Field('action_type', 'Tap opens', kind: FieldKind.choice, initial: action['type'] ?? 'none', options: <String, String>{for (final String x in actions) x: words(x)}),
          Field('action_target', 'Tap target (slug, id, key or URL)', example: 'grocery or https://…', initial: action['target']),
        ],
        Field('props', 'Other settings (JSON)', kind: FieldKind.json, initial: props, hint: propNotes.isEmpty ? null : propNotes),
      ],
    );
    if (v == null || !mounted) {
      return;
    }
    final String id = asString(v['id']);
    if (_blocks.asMap().entries.any((MapEntry<int, Map<String, dynamic>> e) => e.key != i && asString(e.value['id']) == id)) {
      if (mounted) {
        showDone(context, 'Another block already has the id "$id".');
      }
      return;
    }
    final Map<String, dynamic> next = <String, dynamic>{'id': id, 'type': b['type']};
    final Map<String, dynamic> nextProps = v['props'] is Map ? Map<String, dynamic>.from(v['props'] as Map) : <String, dynamic>{};
    if (asString(v['title_en']).isNotEmpty) {
      nextProps['title'] = <String, String>{'en': asString(v['title_en']), 'hi': asString(v['title_hi']), 'mr': asString(v['title_mr'])};
    }
    if (asString(v['subtitle_en']).isNotEmpty) {
      nextProps['subtitle'] = <String, String>{'en': asString(v['subtitle_en']), 'hi': asString(st['hi']), 'mr': asString(st['mr'])};
    }
    next['props'] = nextProps;
    for (final String k in <String>['min_app_version', 'service_key']) {
      if (b[k] != null) {
        next[k] = b[k];
      }
    }
    if (v['card_variant'] != null) {
      next['card_variant'] = v['card_variant'];
    }
    if (v['ref_kind'] != null) {
      final String kind = asString(v['ref_kind']);
      final Map<String, dynamic> nextRef = <String, dynamic>{'kind': kind, ...asMap(v['ref_filters'])};
      if (kind == 'dynamic') {
        nextRef['rule'] = v['ref_rule'];
      } else if ((v['ref_ids'] as List<dynamic>? ?? <dynamic>[]).isNotEmpty) {
        nextRef['ids'] = v['ref_ids'];
      }
      next['data_ref'] = nextRef;
    }
    if (v['action_type'] != null && asString(v['action_type']) != 'none') {
      next['action'] = <String, dynamic>{
        // Extra fields (service key, params) stay while the tap kind is unchanged.
        if (asString(action['type']) == asString(v['action_type'])) ...action,
        'type': v['action_type'],
        'target': asString(v['action_target']),
      };
    } else if (asBool(info['action_required'])) {
      next['action'] = <String, dynamic>{'type': 'none'};
    }
    _edit(() => _blocks[i] = next);
  }

  Widget _phone(BuildContext context) {
    final HlThemeData hl = context.hl;
    final Map<String, dynamic>? screen = _preview;
    return Padding(
      padding: EdgeInsets.all(hl.space.lg),
      child: Column(
        children: <Widget>[
          Row(
            children: <Widget>[
              Expanded(child: Text('Phone preview', style: hl.type.label)),
              IconButton(tooltip: 'Refresh preview', onPressed: _renderPreview, icon: const Icon(FluentIcons.arrow_clockwise_24_regular)),
            ],
          ),
          Expanded(
            child: Container(
              decoration: BoxDecoration(
                borderRadius: BorderRadius.circular(32),
                border: Border.all(color: hl.colors.ink, width: 6),
              ),
              clipBehavior: Clip.antiAlias,
              child: _previewError != null
                  ? Padding(
                      padding: EdgeInsets.all(hl.space.lg),
                      child: Text(errorText(_previewError!), style: hl.type.body.copyWith(color: hl.colors.danger)),
                    )
                  : screen == null
                  ? const Center(child: CircularProgressIndicator())
                  : _StudioPhone(session: _s, screen: screen),
            ),
          ),
        ],
      ),
    );
  }
}

/// _StudioPhone draws a rendered screen with the same blocks the customer app uses.
class _StudioPhone extends StatelessWidget {
  const _StudioPhone({required this.session, required this.screen});

  final Session session;
  final Map<String, dynamic> screen;

  @override
  Widget build(BuildContext context) {
    final SduiScreen page = SduiScreen.fromJson(screen);
    final HlApi api = HlApi(
      config: HlConfig(app: HlApp.customer, apiBase: session.api.base, appVersion: '9.9.9'),
      tokens: TokenStore(app: 'studio-preview', box: MemorySecretBox()),
    );
    return MediaQuery(
      data: MediaQuery.of(context).copyWith(size: const Size(390, 780)),
      child: SduiHost(
        repo: SduiRepo(api: api, cache: MemoryCache(), appVersion: '9.9.9'),
        place: const SduiPlace(18.5204, 73.8567),
        tenantScope: asString(asMap(screen['doc'])['tenant_scope']),
        theme: page.theme,
        hooks: SduiHooks(onAction: (_, _) {}, qtyOf: (_) => 0, setQty: (_, _, _) {}),
        child: ColoredBox(
          color: context.hl.colors.canvas,
          child: page.blocks.isEmpty
              ? const Center(child: Text('Nothing to show yet.'))
              : ListView(
                  padding: const EdgeInsets.only(bottom: 24),
                  children: <Widget>[for (final SduiBlock b in page.blocks) SduiBlockView(block: b, initial: page.hydrated[b.id])],
                ),
        ),
      ),
    );
  }
}

/// ZoneSwitches turns the rain, heat and busy modes on or off per zone; pages swap blocks for them.
class ZoneSwitches extends StatefulWidget {
  /// Creates the page.
  const ZoneSwitches({super.key, required this.session});

  /// session is who is signed in.
  final Session session;

  @override
  State<ZoneSwitches> createState() => _ZoneSwitchesState();
}

class _ZoneSwitchesState extends State<ZoneSwitches> {
  late Future<Map<String, dynamic>> _load = widget.session.api.get('/v1/admin/studio/zone-switches');

  void _reload() => setState(() {
    _load = widget.session.api.get('/v1/admin/studio/zone-switches');
  });

  @override
  Widget build(BuildContext context) {
    final HlThemeData hl = context.hl;
    return FutureBuilder<Map<String, dynamic>>(
      future: _load,
      builder: (BuildContext context, AsyncSnapshot<Map<String, dynamic>> snap) {
        if (snap.hasError) {
          return Padding(
            padding: EdgeInsets.all(hl.space.xl),
            child: ErrorPanel(error: snap.error!, onRetry: _reload),
          );
        }
        if (!snap.hasData) {
          return const Center(child: CircularProgressIndicator());
        }
        final Map<String, dynamic> names = asMap(snap.data!['names']);
        return ListView(
          padding: EdgeInsets.all(hl.space.xl),
          children: <Widget>[
            const PageHeader(title: 'Zone switches', subtitle: 'Turn a mode on where it applies; pages show their rain, heat or busy blocks there until you turn it off.'),
            for (final Map<String, dynamic> z in asMapList(snap.data!['zones']))
              Padding(
                padding: EdgeInsets.only(bottom: hl.space.md),
                child: Panel(
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: <Widget>[
                      Text('${asString(z['zone'])} · ${asString(z['city'])}', style: hl.type.label),
                      for (final MapEntry<String, dynamic> n in names.entries)
                        SwitchListTile(
                          contentPadding: EdgeInsets.zero,
                          title: Text(words(n.key)),
                          subtitle: Text(asString(n.value)),
                          value: asBool(asMap(z['switches'])[n.key]),
                          onChanged: widget.session.canMarket || widget.session.canPlaces
                              ? (bool on) async {
                                  if (await act(
                                    context,
                                    () => widget.session.api.put('/v1/admin/studio/zone-switches/${asInt(z['zone_id'])}/${n.key}', body: <String, dynamic>{'enabled': on}),
                                    done: on ? '${words(n.key)} on in ${asString(z['zone'])}.' : '${words(n.key)} off.',
                                  )) {
                                    _reload();
                                  }
                                }
                              : null,
                        ),
                    ],
                  ),
                ),
              ),
          ],
        );
      },
    );
  }
}

/// StudioInsights shows what customers searched for and did not find, to plan pages and stock.
class StudioInsights extends StatelessWidget {
  /// Creates the page.
  const StudioInsights({super.key, required this.session});

  /// session is who is signed in.
  final Session session;

  @override
  Widget build(BuildContext context) => ResourcePage(
    session: session,
    title: 'Search gaps',
    subtitle: 'Words customers searched in the last 7 days that found little or nothing. Add products, search words or a page for them.',
    path: '/v1/admin/studio/search-gaps',
    listKey: 'gaps',
    query: const <String, Object?>{'days': 7},
    emptyText: 'No search gaps this week.',
  );
}
