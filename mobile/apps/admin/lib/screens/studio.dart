// Studio: the server-driven pages of the customer app (home, vertical homes, festival and campaign
// pages, shop pages and the slots on native screens). Admins list pages, edit a page's blocks with
// a live phone preview, and move it through the workflow: draft → submit → approve or schedule (by
// another admin when two are required) → live, with rollback to any published version. Templates,
// the festival calendar, zone switches (rain, heat, busy) and the search gaps and block numbers
// that tell what to change live here too.

import 'dart:async';
import 'dart:convert';

import 'package:flutter/material.dart';
import 'package:hl_kit/hl_kit.dart';

import '../platform/store.dart';
import '../session.dart';
import '../ui.dart';
import 'resource.dart';
import 'studio_block_form.dart';
import 'studio_builds.dart';
import 'studio_home.dart';
import 'studio_lego.dart';
import 'studio_live.dart';
import 'studio_panel.dart';
import 'studio_pieces.dart';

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
        // The running app for your city first; the list of every page is the next tab.
        ('Live app', StudioHome(session: s)),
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
      if (s.canMarket) HeaderAction('Splash screen', (BuildContext c) => openSplashPage(c, s)),
      if (s.canMarket) HeaderAction('Product photos', (BuildContext c) => openProductPhotos(c, s)),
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

/// StudioEditor edits one page: blocks on the left, a live phone preview on the right, and the
/// workflow buttons on top.
class StudioEditor extends StatefulWidget {
  /// Creates the editor for page [id].
  const StudioEditor({super.key, required this.session, required this.id, this.onPages});

  /// onPages, when given, shows a Pages button that switches to another page (the Studio app).
  final VoidCallback? onPages;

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

  /// _kit turns legos into blocks (sample photos and items); null while it loads.
  LegoKit? _kit;

  /// _phoneWidth is the live phone's width.
  double _phoneWidth = 390;

  /// _phoneZoom is the phone's size on the screen (null: fit it all in).
  double? _phoneZoom = 1;

  /// _phoneRun restarts the running app when it changes.
  int _phoneRun = 0;

  /// _compare is the build shown next to the editor's design (null: not comparing).
  StudioBuild? _compare;

  /// _twoAdmins is true when a second admin must approve pages (the platform setting).
  bool _twoAdmins = true;

  /// _picking is true when clicking the phone opens a block's settings (false: use the app).
  bool _picking = true;

  /// _screen is the app screen the phone shows ('' : this page).
  String _screen = '';

  /// _focusId is the block the phone scrolls to; _selectedId the block chosen on the phone.
  String? _focusId, _selectedId;

  /// _lego is the chosen piece inside the chosen "Build your own" section ('' for none).
  String _lego = '';

  /// _undo and _redo hold earlier and undone states of the page (Undo / Redo).
  final List<String> _undo = <String>[], _redo = <String>[];
  DateTime _lastSnap = DateTime(2000);
  Timer? _previewSoon;

  /// _sampleIds are real ids for the product, shop and category screens.
  final Map<String, String> _sampleIds = <String, String>{};

  Session get _s => widget.session;

  /// _id is the page being edited (it changes when you open a city's copy).
  late String _id = widget.id;

  /// _cities are the cities with areas, each with this page's copy (if any).
  List<Map<String, dynamic>> _cities = <Map<String, dynamic>>[];

  /// _redraw ticks on every change, so the slide-up sheets (drawn outside this page) redraw too.
  final ValueNotifier<int> _redraw = ValueNotifier<int>(0);

  @override
  void setState(VoidCallback fn) {
    super.setState(fn);
    _redraw.value++;
  }

  @override
  void initState() {
    super.initState();
    studioSpot.addListener(_spotMoved);
    _load();
  }

  @override
  void dispose() {
    studioSpot.removeListener(_spotMoved);
    _previewSoon?.cancel();
    _redraw.dispose();
    super.dispose();
  }

  void _spotMoved() {
    if (mounted) {
      setState(() => _phoneRun++);
      _renderPreview();
    }
  }

  // ---- City copies and the copy kept on this device ----

  String get _workKey => 'studio.work.$_id';

  /// _keepWork keeps the unsaved page on this device, so closing the app loses nothing.
  void _keepWork() {
    final Map<String, dynamic>? d = _doc;
    if (d == null || !_dirty) {
      return;
    }
    writeStored(_workKey, jsonEncode(<String, dynamic>{'updated_at': d['updated_at'], 'at': DateTime.now().toIso8601String(), 'body': _body}));
  }

  void _dropWork() => removeStored(_workKey);

  /// _restoreWork puts back unsaved work kept on this device for this page version.
  void _restoreWork() {
    final String? raw = readStored(_workKey);
    final Map<String, dynamic>? d = _doc;
    if (raw == null || d == null) {
      return;
    }
    final Map<String, dynamic> w = asMap(jsonDecode(raw));
    final Map<String, dynamic> body = asMap(w['body']);
    if (asString(w['updated_at']) != asString(d['updated_at']) || jsonEncode(body) == jsonEncode(_body)) {
      _dropWork(); // saved since, or nothing new
      return;
    }
    _doc = <String, dynamic>{...d, 'name': body['name'], 'zone_ids': body['zone_ids'], 'theme_spec': body['theme_spec'], 'tabs': body['tabs']};
    _blocks = asMapList(body['blocks']).map((Map<String, dynamic> b) => Map<String, dynamic>.from(jsonDecode(jsonEncode(b)) as Map)).toList();
    _dirty = true;
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (!mounted) {
        return;
      }
      ScaffoldMessenger.of(context).showSnackBar(
        SnackBar(
          content: Text('Your unsaved changes from ${formatWhen(w['at'])} are back (kept on this device).'),
          duration: const Duration(seconds: 12),
          action: SnackBarAction(
            label: 'Throw away',
            onPressed: () {
              _dropWork();
              _load();
            },
          ),
        ),
      );
    });
  }

  /// _openDoc switches the editor to page [id] (a city's copy, or the main page).
  Future<void> _openDoc(String id) async {
    if (id == _id) {
      return;
    }
    _keepWork();
    setState(() {
      _id = id;
      _doc = null;
      _blocks = <Map<String, dynamic>>[];
      _compare = null;
      _selectedId = null;
      _focusId = null;
      _dirty = false;
    });
    await _load();
  }

  (String, int) get _slugParts {
    final String slug = asString(_doc?['slug']);
    final RegExpMatch? m = RegExp(r'^(.+):city([0-9]+)$').firstMatch(slug);
    return m == null ? (slug, 0) : (m.group(1)!, int.parse(m.group(2)!));
  }

  Future<List<Map<String, dynamic>>> _loadCities() async {
    final Map<String, dynamic>? d = _doc;
    if (d == null) {
      return _cities;
    }
    final Map<String, dynamic> a = await _s.api.get('/v1/admin/studio/cities', query: <String, Object?>{'slug': asString(d['slug']), 'scope': asString(d['tenant_scope'])});
    _cities = asMapList(a['cities']);
    // The first time, the phone goes to the page's city (a copy) or the first city.
    final int copyCity = _slugParts.$2;
    if (studioSpot.value.cityId == 0 || (copyCity > 0 && studioSpot.value.cityId != copyCity)) {
      final Map<String, dynamic>? c = copyCity > 0 ? _cities.where((Map<String, dynamic> x) => asInt(x['id']) == copyCity).firstOrNull : pickStudioCity(_cities);
      if (c != null) {
        studioSpot.value = spotOf(c);
      }
    }
    return _cities;
  }

  /// _chooseCity picks the city the Studio shows, and opens its copy of this page (or makes one).
  Future<void> _chooseCity() async {
    final Map<String, dynamic>? d = _doc;
    if (d == null) {
      return;
    }
    List<Map<String, dynamic>> cities;
    try {
      cities = await _loadCities();
    } on Object catch (e) {
      if (mounted) {
        showError(context, e);
      }
      return;
    }
    if (!mounted) {
      return;
    }
    final (String base, int onCity) = _slugParts;
    final HlThemeData hl = context.hl;
    final Map<String, dynamic>? pick = await showModalBottomSheet<Map<String, dynamic>>(
      context: context,
      showDragHandle: true,
      isScrollControlled: true,
      backgroundColor: hl.colors.canvas,
      builder: (BuildContext c) => SafeArea(
        child: ListView(
          shrinkWrap: true,
          padding: EdgeInsets.fromLTRB(hl.space.lg, 0, hl.space.lg, hl.space.lg),
          children: <Widget>[
            Text('Choose a city', style: hl.type.heading),
            Padding(
              padding: EdgeInsets.only(top: 2, bottom: hl.space.md),
              child: Text(
                'The phone shows the app in that city: its shops, items and prices. A city can have its own copy of "$base"; customers there see it once it is published. Every other city sees the main page. No app update is needed.',
                style: hl.type.caption.copyWith(color: hl.colors.ink2),
              ),
            ),
            for (final Map<String, dynamic> city in cities)
              Padding(
                padding: const EdgeInsets.only(bottom: 8),
                child: Material(
                  color: asInt(city['id']) == studioSpot.value.cityId ? HlBrand.lavender : Colors.white,
                  shape: RoundedRectangleBorder(
                    borderRadius: BorderRadius.circular(16),
                    side: const BorderSide(color: HlBrand.lavenderLine),
                  ),
                  child: ListTile(
                    shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(16)),
                    leading: const Icon(FluentIcons.location_24_regular, color: HlBrand.indigo),
                    title: Text(asString(city['name']), style: hl.type.label),
                    subtitle: Text(
                      asString(city['copy_id']).isEmpty ? 'Uses the main page' : 'Has its own copy · ${words(asString(city['copy_status']).toLowerCase())}',
                      style: hl.type.caption.copyWith(color: hl.colors.ink2),
                    ),
                    onTap: () => Navigator.of(c).pop(city),
                  ),
                ),
              ),
          ],
        ),
      ),
    );
    if (pick == null || !mounted) {
      return;
    }
    final int cityId = asInt(pick['id']);
    final String name = asString(pick['name']);
    studioSpot.value = spotOf(pick);
    rememberStudioCity(cityId);
    final String copyId = asString(pick['copy_id']);
    if (copyId.isNotEmpty) {
      await _openDoc(copyId);
      return;
    }
    // No copy yet: look at the main page there, or make the city's own copy from what is open.
    final String? choice = await showDialog<String>(
      context: context,
      builder: (BuildContext c) => AlertDialog(
        title: Text('$name uses the main page'),
        content: Text('Make a copy of "$base" just for $name? You edit the copy here; customers in $name see it once you publish it. Every other city keeps the main page.'),
        actions: <Widget>[
          TextButton(onPressed: () => Navigator.of(c).pop('look'), child: Text(onCity > 0 ? 'Open the main page' : 'Just look')),
          FilledButton(onPressed: () => Navigator.of(c).pop('copy'), child: Text('Make a $name copy')),
        ],
      ),
    );
    if (!mounted || choice == null) {
      return;
    }
    if (choice == 'look') {
      if (onCity > 0) {
        await _openMain(base);
      }
      return;
    }
    setState(() => _busy = true);
    try {
      final Map<String, dynamic> a = await _s.api.post(
        '/v1/admin/studio/docs',
        body: <String, dynamic>{
          ..._body,
          'name': '${asString(d['name']).replaceAll(RegExp(r' · [^·]+ copy$'), '')} · $name copy',
          'slug': '$base:city$cityId',
          'doc_kind': d['doc_kind'],
          'tenant_scope': d['tenant_scope'],
        },
      );
      if (mounted) {
        showDone(context, 'Made the $name copy. Edit it, then publish it for $name.');
      }
      await _openDoc(asString(asMap(a['doc'])['id']));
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

  /// _openMain opens the main page of a city copy.
  Future<void> _openMain(String base) async {
    final Map<String, dynamic>? d = _doc;
    try {
      final Map<String, dynamic> a = await _s.api.get('/v1/admin/studio/docs', query: <String, Object?>{'q': base, 'limit': 50});
      final Map<String, dynamic>? main = asMapList(a['docs']).where((Map<String, dynamic> x) => asString(x['slug']) == base && asString(x['tenant_scope']) == asString(d?['tenant_scope'])).firstOrNull;
      if (main == null) {
        if (mounted) {
          showDone(context, 'The main page "$base" was not found.');
        }
        return;
      }
      await _openDoc(asString(main['id']));
    } on Object catch (e) {
      if (mounted) {
        showError(context, e);
      }
    }
  }

  /// _cityStrip says which city the phone shows and which copy is open, with a Change button.
  Widget _cityStrip(BuildContext context) {
    if (_s.isShop) {
      return const SizedBox.shrink();
    }
    final HlThemeData hl = context.hl;
    final (String base, int onCity) = _slugParts;
    final StudioSpot spot = studioSpot.value;
    final String what = onCity > 0 ? 'Editing the ${spot.cityId == onCity ? spot.name : 'city'} copy · only customers there see it' : 'Editing the main page · every city without its own copy sees it';
    return Material(
      color: onCity > 0 ? const Color(0xFFFFF4E5) : HlBrand.lavender,
      child: InkWell(
        onTap: _busy ? null : _chooseCity,
        child: Padding(
          padding: EdgeInsets.symmetric(horizontal: hl.space.md, vertical: 8),
          child: Row(
            children: <Widget>[
              const Icon(FluentIcons.location_24_filled, size: 18, color: HlBrand.indigo),
              SizedBox(width: hl.space.sm),
              Expanded(
                child: Text.rich(
                  TextSpan(
                    children: <InlineSpan>[
                      TextSpan(text: spot.cityId == 0 ? 'Choose a city' : spot.name, style: hl.type.label),
                      TextSpan(
                        text: '  $what',
                        style: hl.type.caption.copyWith(color: hl.colors.ink2),
                      ),
                    ],
                  ),
                  maxLines: 2,
                  overflow: TextOverflow.ellipsis,
                ),
              ),
              Text(onCity > 0 ? 'Change' : 'City copy', style: hl.type.label.copyWith(color: HlBrand.indigo)),
              if (base.isEmpty) const SizedBox.shrink(),
            ],
          ),
        ),
      ),
    );
  }

  Future<void> _load() async {
    setState(() {
      _error = null;
      _busy = true;
    });
    try {
      final Map<String, dynamic> a = await _s.api.get('${_s.studio}/docs/$_id');
      if (_catalogue.isEmpty) {
        _catalogue = await _s.api.get('${_s.studio}/blocks');
      }
      _take(asMap(a['doc']));
      _restoreWork();
      _versions = asMapList(a['versions']);
    } on Object catch (e) {
      _error = e;
    }
    if (mounted) {
      setState(() => _busy = false);
      _renderPreview();
    }
    _loadExtras();
    if (_s.isShop) {
      return; // a shop's page has no city copies
    }
    _loadCities().then((_) {
      if (mounted) {
        setState(() {});
      }
    }, onError: (Object _) {});
  }

  /// _loadExtras loads the lego samples and whether a second admin must approve (once).
  Future<void> _loadExtras() async {
    if (_kit == null) {
      final LegoKit k = await LegoKit.load(_s, _lookupKinds);
      if (mounted) {
        setState(() => _kit = k);
      }
    }
    for (final (String key, String kind) in <(String, String)>[('product', 'product'), ('store', 'any_store'), ('category', _s.isShop ? 'category' : 'any_category')]) {
      if (_sampleIds.containsKey(key) || (_s.isShop && key == 'store')) {
        continue;
      }
      try {
        final List<Map<String, dynamic>> items = asMapList((await _s.api.get('${_s.studio}/lookup', query: <String, Object?>{'kind': kind, 'q': '', 'limit': 1}))['items']);
        if (items.isNotEmpty) {
          _sampleIds[key] = asString(items.first['id']);
        }
      } on Object {
        // That screen then opens without an id and shows its own message.
      }
    }
    if (_s.isShop) {
      _sampleIds['store'] = _s.shopId;
      return;
    }
    try {
      final List<Map<String, dynamic>> all = asMapList((await _s.api.get('/v1/admin/platform-settings'))['settings']);
      final Map<String, dynamic> two = all.firstWhere((Map<String, dynamic> x) => asString(x['key']) == 'studio.require_two_admins', orElse: () => <String, dynamic>{});
      final String v = asString(two['value'], asString(two['default'], 'true'));
      if (mounted) {
        setState(() => _twoAdmins = v != 'false');
      }
    } on Object {
      // Not allowed to read settings: keep the safe answer (a second admin approves).
    }
  }

  /// _workAlone turns off the second-admin rule so one person can publish (owner only).
  Future<void> _workAlone() async {
    if (!await confirmAction(
      context,
      title: 'Publish pages yourself?',
      lines: const <String>['A second admin will no longer be needed to approve Studio pages.', 'You can turn it back on in Settings (Studio) at any time.'],
      confirmLabel: 'Yes, I approve my own pages',
    )) {
      return;
    }
    try {
      await _s.api.put(
        '/v1/admin/platform-settings',
        body: <String, dynamic>{
          'values': <String, String>{'studio.require_two_admins': 'false'},
        },
      );
      if (mounted) {
        setState(() => _twoAdmins = false);
        showDone(context, 'Done. You can now publish your own pages.');
      }
    } on Object catch (e) {
      if (mounted) {
        showError(context, e);
      }
    }
  }

  /// _publishNow sends the page for approval and approves it straight away (one-person Studio).
  Future<void> _publishNow() async {
    if (_dirty && !await _save()) {
      return;
    }
    setState(() => _busy = true);
    try {
      if (asString(_doc?['status']) == 'DRAFT') {
        await _s.api.post('/v1/admin/studio/docs/$_id/submit', body: <String, dynamic>{});
      }
      await _s.api.post('/v1/admin/studio/docs/$_id/publish', body: <String, dynamic>{});
      keepBuild(_id, 'Published', _body);
      _changed = true;
      if (mounted) {
        showDone(context, 'Live. Phones get it on their next refresh.');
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

  /// _addLego puts a lego on the page at [at] (the end when null).
  void _addLego(LegoDesign d, {int? at}) {
    final LegoKit? k = _kit;
    if (k == null) {
      return;
    }
    if (_blocks.length >= 60) {
      showDone(context, 'A page has at most 60 blocks.');
      return;
    }
    final Map<String, dynamic> info = asMapList(_catalogue['blocks']).firstWhere((Map<String, dynamic> t) => asString(t['type']) == d.type, orElse: () => <String, dynamic>{});
    final Map<String, dynamic> block = fillBlock(k.block(d, _newId(d.type), info: info), _catalogue);
    final int where = (at ?? _blocks.length).clamp(0, _blocks.length);
    _edit(() {
      _blocks.insert(where, block);
      _focusId = asString(block['id']);
      _selectedId = _focusId;
      _screen = '';
    });
    showDone(context, 'Added ${d.code} · ${d.name}. Its settings are open to change.');
    if (_narrow) {
      _settingsSheet(where);
    }
  }

  /// _picked chooses what was clicked on the phone: a block, or a piece of a "Build your own"
  /// section. Its settings show in the Edit panel (on a phone, in a sheet over the app).
  Future<void> _picked(String id, String type, String lego) async {
    if (id.isEmpty) {
      showDone(context, 'That part is built into the app. Click a page block (banner, row, grid…) to change it.');
      return;
    }
    final int i = _blocks.indexWhere((Map<String, dynamic> b) => asString(b['id']) == id);
    if (i < 0) {
      await _openOwner(id, type, lego);
      return;
    }
    setState(() {
      _selectedId = id;
      // A section's piece, or the whole section; a banner's or popup's piece, else its own settings.
      _lego = asString(_blocks[i]['type']) == 'custom_section' ? (lego.isEmpty ? 'r' : lego) : (holdsLegos(_blocks[i]) ? lego : '');
    });
    if (_narrow) {
      await _settingsSheet(i);
    }
  }

  /// _openOwner opens the page that holds block [id] (the home popup and tip, for example,
  /// are pages of their own) and selects that block there. Unsaved work here is kept.
  Future<void> _openOwner(String id, String type, String lego) async {
    List<Map<String, dynamic>> docs = <Map<String, dynamic>>[];
    try {
      docs = asMapList((await _s.api.get('${_s.studio}/docs', query: <String, Object?>{'block': id, 'scope': asString(_doc?['tenant_scope'])}))['docs']);
    } on Object catch (e) {
      if (mounted) {
        showError(context, e);
      }
      return;
    }
    docs.removeWhere((Map<String, dynamic> d) => asString(d['id']) == _id);
    if (docs.isEmpty) {
      if (mounted) {
        showDone(context, 'That ${_typeName(type)} is not on any page you can open.');
      }
      return;
    }
    // Pages made for the screen on the phone come first (the Categories tip before the Home tip).
    final String where = _screen.contains('categor') || _screen.contains('plp') ? 'plp' : 'home';
    int rank(Map<String, dynamic> d) {
      final String slug = asString(d['slug']);
      return slug.startsWith('slot:$where:') ? 0 : (slug.startsWith('slot:') ? 1 : 2);
    }
    docs.sort((Map<String, dynamic> a, Map<String, dynamic> b) => rank(a).compareTo(rank(b)));
    final Map<String, dynamic> d = docs.first;
    await _openDoc(asString(d['id']));
    if (!mounted) {
      return;
    }
    final int i = _blocks.indexWhere((Map<String, dynamic> b) => asString(b['id']) == id);
    if (i < 0) {
      return;
    }
    setState(() {
      _selectedId = id;
      _lego = holdsLegos(_blocks[i]) ? lego : '';
    });
    showDone(context, 'Opened "${asString(d['name']).isEmpty ? asString(d['slug']) : asString(d['name'])}", the page this ${_typeName(type)} lives on. Your other page is kept.');
    if (_narrow) {
      await _settingsSheet(i);
    }
  }

  /// _screenRoute is the route of the chosen screen with real ids filled in.
  String get _screenRoute =>
      _screen.replaceAll('{product}', _sampleIds['product'] ?? 'none').replaceAll('{store}', _sampleIds['store'] ?? 'none').replaceAll('{category}', _sampleIds['category'] ?? '0');

  /// _openBuilds lists earlier builds to load or compare.
  Future<void> _openBuilds() async {
    final Map<String, dynamic>? d = _doc;
    if (d == null) {
      return;
    }
    final (String, StudioBuild)? got = await showBuilds(context, _s, docId: _id, slug: asString(d['slug']), scope: asString(d['tenant_scope']), current: _body);
    if (got == null || !mounted) {
      return;
    }
    if (got.$1 == 'compare') {
      setState(() => _compare = got.$2);
    } else {
      await _loadBuild(got.$2);
    }
  }

  /// _loadBuild puts a build's blocks (and look, when it has one) in the editor, unsaved.
  Future<void> _loadBuild(StudioBuild b) async {
    if (_dirty && !await confirmAction(context, title: 'Replace what is in the editor?', lines: const <String>['Your unsaved changes will be replaced by this build.'], confirmLabel: 'Load build')) {
      return;
    }
    _edit(() {
      _blocks = asMapList(b.body['blocks']).map((Map<String, dynamic> x) => Map<String, dynamic>.from(jsonDecode(jsonEncode(x)) as Map)).toList();
      if (b.body['theme_spec'] is Map) {
        _doc = <String, dynamic>{...?_doc, 'theme_spec': b.body['theme_spec']};
      }
      if (b.body['tabs'] is List && (b.body['tabs'] as List<dynamic>).isNotEmpty) {
        _doc = <String, dynamic>{...?_doc, 'tabs': b.body['tabs']};
      }
      _compare = null;
    });
    if (mounted) {
      showDone(context, 'Loaded "${b.name}". Save to keep it as the draft.');
    }
  }

  void _take(Map<String, dynamic> doc) {
    _doc = doc;
    // A product page slot (like Product photos) opens the phone on a real product page.
    if (_screen.isEmpty && asString(doc['slug']).startsWith('slot:pdp:')) {
      _screen = '/product/{product}';
    }
    _blocks = asMapList(doc['blocks']).map((Map<String, dynamic> b) => Map<String, dynamic>.from(jsonDecode(jsonEncode(b)) as Map)).toList();
    _dirty = false;
    _undo.clear();
    _redo.clear();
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
    _keepWork();
    try {
      final Map<String, dynamic> a = await _s.api.post(
        '${_s.studio}/preview',
        body: <String, dynamic>{'doc_kind': d['doc_kind'], 'slug': d['slug'], 'tenant_scope': d['tenant_scope'], 'body': _body, 'lat': studioSpot.value.lat, 'lng': studioSpot.value.lng, 'lang': 'en'},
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

  /// _snap is the page as it is now (blocks, look, tabs and what is chosen), for Undo.
  String _snap() => jsonEncode(<String, dynamic>{'blocks': _blocks, 'theme_spec': _doc?['theme_spec'], 'tabs': _doc?['tabs'], 'sel': _selectedId, 'lego': _lego, 'dirty': _dirty});

  void _restore(String snap) {
    final Map<String, dynamic> m = (jsonDecode(snap) as Map<dynamic, dynamic>).cast<String, dynamic>();
    _blocks = asMapList(m['blocks']).map((Map<String, dynamic> b) => Map<String, dynamic>.from(b)).toList();
    _doc = <String, dynamic>{...?_doc, 'theme_spec': m['theme_spec'], 'tabs': m['tabs']};
    _selectedId = m['sel'] as String?;
    _lego = asString(m['lego']);
    _dirty = m['dirty'] == true;
  }

  /// _edit changes the page: it keeps the state before for Undo (quick typing counts as one
  /// change), and redraws the phone a moment later.
  void _edit(void Function() change) {
    final DateTime now = DateTime.now();
    if (now.difference(_lastSnap) > const Duration(milliseconds: 700) || _undo.isEmpty) {
      _undo.add(_snap());
      if (_undo.length > 50) {
        _undo.removeAt(0);
      }
    }
    _lastSnap = now;
    _redo.clear();
    setState(() {
      change();
      _dirty = true;
    });
    _previewSoon?.cancel();
    _previewSoon = Timer(const Duration(milliseconds: 300), _renderPreview);
  }

  void _undoStep() {
    if (_undo.isEmpty) {
      return;
    }
    _redo.add(_snap());
    setState(() => _restore(_undo.removeLast()));
    _lastSnap = DateTime(2000);
    _renderPreview();
  }

  void _redoStep() {
    if (_redo.isEmpty) {
      return;
    }
    _undo.add(_snap());
    setState(() => _restore(_redo.removeLast()));
    _lastSnap = DateTime(2000);
    _renderPreview();
  }

  List<Widget> _undoButtons() => <Widget>[
    IconButton(tooltip: 'Undo', onPressed: _undo.isEmpty || _busy ? null : _undoStep, icon: const Icon(FluentIcons.arrow_undo_24_regular)),
    IconButton(tooltip: 'Redo', onPressed: _redo.isEmpty || _busy ? null : _redoStep, icon: const Icon(FluentIcons.arrow_redo_24_regular)),
  ];

  Future<bool> _save() async {
    setState(() => _busy = true);
    try {
      final Map<String, dynamic> a = await _s.api.put('${_s.studio}/docs/$_id', body: _body);
      keepBuild(_id, 'Saved', _body);
      _dropWork();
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
      final Map<String, dynamic> a = await _s.api.post('${_s.studio}/docs/$_id/$action', body: body ?? <String, dynamic>{});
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

  /// _narrow is true on a phone-sized screen (the Studio app): the app fills the screen and
  /// tapping a section opens its options in a sheet.
  bool get _narrow => MediaQuery.sizeOf(context).width < 760;

  @override
  Widget build(BuildContext context) {
    final HlThemeData hl = context.hl;
    final Map<String, dynamic>? d = _doc;
    if (_narrow && d != null && _error == null) {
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
        child: _phoneScaffold(context, d),
      );
    }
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
            if (d != null && _editable(d)) ..._undoButtons(),
            if (d != null)
              Padding(
                padding: EdgeInsets.only(right: hl.space.md),
                child: Center(child: StatusText(asString(d['status']).toLowerCase())),
              ),
            if (d != null && !_s.isShop)
              Padding(
                padding: const EdgeInsets.only(left: 8),
                child: OutlinedButton.icon(onPressed: _busy ? null : _openBuilds, icon: const Icon(FluentIcons.history_24_regular, size: 18), label: const Text('Builds')),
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
            : LayoutBuilder(
                builder: (BuildContext context, BoxConstraints box) {
                  // Like Puck: what to add and the page outline on the left, the big running app in
                  // the middle, the chosen block's settings on the right. Narrower: Add and
                  // Outline open as sheets.
                  final bool wide = box.maxWidth >= 1240;
                  return Row(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: <Widget>[
                      if (wide) ...<Widget>[SizedBox(width: 320, child: _leftPanel(context, d)), VerticalDivider(width: 1, color: hl.colors.hairline)],
                      Expanded(
                        child: _compare != null
                            ? CompareView(
                                session: _s,
                                docKind: asString(d['doc_kind']),
                                slug: asString(d['slug']),
                                scope: asString(d['tenant_scope']),
                                left: _body,
                                right: _compare!.body,
                                rightName: _compare!.name,
                                onClose: () => setState(() => _compare = null),
                                onLoadRight: () => _loadBuild(_compare!),
                              )
                            : _phone(context, d, wide: wide),
                      ),
                      VerticalDivider(width: 1, color: hl.colors.hairline),
                      SizedBox(width: wide ? 400 : 360, child: _rightPanel(context, d)),
                    ],
                  );
                },
              ),
      ),
    );
  }

  /// _phoneScaffold is the editor on a phone: the running app full screen, a bar for edit or use,
  /// screens and Add lego, and the page actions in the top bar.
  Widget _phoneScaffold(BuildContext context, Map<String, dynamic> d) {
    final HlThemeData hl = context.hl;
    final bool editable = _editable(d);
    return Scaffold(
      appBar: AppBar(
        titleSpacing: widget.onPages == null ? 0 : null,
        leading: widget.onPages == null ? null : IconButton(tooltip: 'Pages', onPressed: widget.onPages, icon: const Icon(FluentIcons.document_bullet_list_24_regular)),
        title: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: <Widget>[
            Text(asString(d['name'], asString(d['slug'])), maxLines: 1, overflow: TextOverflow.ellipsis, style: hl.type.label),
            Text('${docStatuses[asString(d['status'])] ?? asString(d['status'])}${_dirty ? ' · not saved' : ''}', style: hl.type.caption.copyWith(color: _dirty ? hl.colors.warning : hl.colors.ink2)),
          ],
        ),
        actions: <Widget>[
          if (editable) ..._undoButtons(),
          if (!_s.isShop) IconButton(tooltip: 'Builds', onPressed: _busy ? null : _openBuilds, icon: const Icon(FluentIcons.history_24_regular)),
          if (editable) IconButton(tooltip: 'Save', onPressed: _busy || !_dirty ? null : _save, icon: const Icon(FluentIcons.save_24_regular)),
          _phoneMenu(d),
        ],
        bottom: _busy ? const PreferredSize(preferredSize: Size.fromHeight(2), child: LinearProgressIndicator(minHeight: 2)) : null,
      ),
      body: Column(
        children: <Widget>[
          _cityStrip(context),
          if (_previewError != null)
            Container(
              width: double.infinity,
              color: hl.colors.danger.withValues(alpha: 0.08),
              padding: EdgeInsets.all(hl.space.sm),
              child: Text('Last change has a problem: ${errorText(_previewError!)}', style: hl.type.caption.copyWith(color: hl.colors.danger)),
            ),
          if (_compare != null)
            Expanded(
              child: CompareView(
                session: _s,
                docKind: asString(d['doc_kind']),
                slug: asString(d['slug']),
                scope: asString(d['tenant_scope']),
                left: _body,
                right: _compare!.body,
                rightName: _compare!.name,
                onClose: () => setState(() => _compare = null),
                onLoadRight: () => _loadBuild(_compare!),
              ),
            )
          else
            Expanded(
              child: StudioLivePhone(
                key: ValueKey<String>('phone-$_id-$_phoneRun-${studioSpot.value.cityId}'),
                apiBase: _s.api.base,
                slug: asString(d['slug']),
                scope: asString(d['tenant_scope']),
                draft: _preview,
                route: _screen.isEmpty ? null : _screenRoute,
                picking: _picking,
                onPick: _picked,
                focusId: _focusId,
                selectedId: _selectedId,
                frameless: true,
              ),
            ),
        ],
      ),
      bottomNavigationBar: SafeArea(
        child: Container(
          decoration: BoxDecoration(
            color: hl.colors.surface,
            border: Border(top: BorderSide(color: hl.colors.hairline)),
          ),
          padding: EdgeInsets.symmetric(horizontal: hl.space.sm, vertical: hl.space.xs),
          child: Row(
            children: <Widget>[
              SegmentedButton<bool>(
                showSelectedIcon: false,
                style: const ButtonStyle(visualDensity: VisualDensity.compact),
                segments: const <ButtonSegment<bool>>[
                  ButtonSegment<bool>(value: true, icon: Icon(FluentIcons.edit_24_regular, size: 16), label: Text('Edit')),
                  ButtonSegment<bool>(value: false, icon: Icon(FluentIcons.phone_24_regular, size: 16), label: Text('Use')),
                ],
                selected: <bool>{_picking},
                onSelectionChanged: (Set<bool> v) => setState(() => _picking = v.first),
              ),
              const Spacer(),
              PopupMenuButton<String>(
                tooltip: 'Open a screen',
                icon: const Icon(FluentIcons.apps_list_24_regular),
                initialValue: _screen,
                onSelected: (String v) => setState(() => _screen = v),
                itemBuilder: (_) => <PopupMenuEntry<String>>[for (final (String name, String route) in studioScreens) PopupMenuItem<String>(value: route, child: Text(name))],
              ),
              IconButton(tooltip: 'Start the app again', onPressed: () => setState(() => _phoneRun++), icon: const Icon(FluentIcons.arrow_clockwise_24_regular)),
              IconButton(tooltip: 'Layers: everything on this page', onPressed: _outlineSheet, icon: const Icon(FluentIcons.layer_24_regular)),
              if (editable) FilledButton.icon(onPressed: _newSectionSheet, icon: const Icon(FluentIcons.add_24_regular, size: 18), label: const Text('Section')),
            ],
          ),
        ),
      ),
    );
  }

  /// _phoneMenu holds the page's actions on a phone.
  Widget _phoneMenu(Map<String, dynamic> d) {
    final String st = asString(d['status']);
    final bool mine = asString(d['submitted_by']) == 'admin:${_s.adminId}' || asString(d['submitted_by']) == _s.adminId;
    final bool can = _s.canMarket;
    final bool shop = _s.isShop;
    final List<(String, String)> items = shop
        ? <(String, String)>[if (st != 'IN_REVIEW') ('submit', 'Send for approval'), ('leave', 'Sign out')]
        : <(String, String)>[
            if (can && st == 'DRAFT' && !_twoAdmins) ('publish', 'Publish now'),
            if (can && st == 'DRAFT' && _twoAdmins) ('submit', 'Submit for approval'),
            if (can && st == 'DRAFT' && _twoAdmins && _s.isOwner) ('alone', 'I work alone (publish myself)'),
            if (can && st == 'IN_REVIEW' && (!mine || !_twoAdmins)) ('publish', 'Approve and publish'),
            if (can && st == 'IN_REVIEW') ('reject', 'Send back to draft'),
            if (can && _versions.isNotEmpty) ('rollback', 'Roll back'),
            if (can) ('look', 'Page colours'),
            if (can) ('shuffle', 'Try another palette'),
            if (can) ('template', 'Save as template'),
          ];
    return PopupMenuButton<String>(
      tooltip: 'Page actions',
      icon: const Icon(FluentIcons.more_vertical_24_regular),
      onSelected: (String v) async {
        switch (v) {
          case 'publish':
            await _publishNow();
          case 'submit':
            await _step('submit', done: 'Sent for approval. Another admin approves it.');
          case 'alone':
            await _workAlone();
          case 'reject':
            final String? note = await askReason(context, title: 'Send back with a reason', confirmLabel: 'Send back');
            if (note != null) {
              await _step('reject', body: <String, dynamic>{'note': note}, done: 'Sent back to draft.');
            }
          case 'rollback':
            await _rollback();
          case 'look':
            await _editLook();
          case 'shuffle':
            await _shuffleLook();
          case 'template':
            await _saveTemplate(d);
          case 'leave':
            await _s.leaveShop();
        }
      },
      itemBuilder: (_) => <PopupMenuEntry<String>>[for (final (String k, String label) in items) PopupMenuItem<String>(value: k, child: Text(label))],
    );
  }

  /// _newSectionSheet adds a section to the page: an empty "Build your own" to fill with pieces,
  /// or a ready-made section to change.
  Future<void> _newSectionSheet() async {
    final Map<String, dynamic>? d = _doc;
    if (d == null) {
      return;
    }
    final HlThemeData hl = context.hl;
    await _sheet(<Widget>[
      Text('New section', style: hl.type.heading),
      Text('It goes after the chosen section, or at the end.', style: hl.type.caption.copyWith(color: hl.colors.ink2)),
      SizedBox(height: hl.space.sm),
      Material(
        color: HlBrand.lavender,
        shape: RoundedRectangleBorder(
          borderRadius: BorderRadius.circular(16),
          side: const BorderSide(color: HlBrand.lavenderLine),
        ),
        child: ListTile(
          leading: const Icon(FluentIcons.puzzle_piece_24_regular, color: HlBrand.indigo),
          title: const Text('Build your own'),
          subtitle: const Text('Starts nearly empty. Add words, pictures, cards and rows from its Edit panel.'),
          trailing: const Icon(FluentIcons.add_circle_24_regular, color: HlBrand.indigo),
          onTap: () {
            Navigator.of(context).pop();
            _newEmptySection();
          },
        ),
      ),
      SizedBox(height: hl.space.lg),
      LegoLibrary(
        session: _s,
        kit: _kit,
        catalogue: _catalogue,
        docKind: asString(d['doc_kind']),
        slug: asString(d['slug']),
        scope: asString(d['tenant_scope']),
        embedded: true,
        title: 'Ready-made sections',
        help: 'A whole section with a look already chosen. Change anything after.',
        onAdd: (LegoDesign x) {
          Navigator.of(context).pop();
          final int sel = _selectedIndex;
          _addLego(x, at: sel >= 0 ? sel + 1 : null);
        },
      ),
    ]);
  }

  /// _newEmptySection adds a "Build your own" section with one line of words, and chooses it.
  void _newEmptySection() {
    if (_blocks.length >= 60) {
      showDone(context, 'A page has at most 60 sections.');
      return;
    }
    final int sel = _selectedIndex;
    final int at = (sel >= 0 ? sel + 1 : _blocks.length).clamp(0, _blocks.length);
    final String id = _newId('custom_section');
    final Map<String, dynamic> block = fillBlock(<String, dynamic>{
      'id': id,
      'type': 'custom_section',
      'props': <String, dynamic>{
        'root': <String, dynamic>{
          'kind': 'container',
          'gap': 8,
          'children': <Object>[
            <String, dynamic>{
              'kind': 'text',
              'size': 'title',
              'text': <String, dynamic>{'en': 'Your new section', 'hi': '', 'mr': ''},
            },
          ],
        },
      },
    }, _catalogue);
    _edit(() => _blocks.insert(at, block));
    setState(() {
      _selectedId = id;
      _lego = 'r';
      _focusId = id;
    });
  }

  /// _sheet shows a tall scrolling sheet with [children].
  Future<void> _sheet(List<Widget> children) => showModalBottomSheet<void>(
    context: context,
    isScrollControlled: true,
    showDragHandle: true,
    useSafeArea: true,
    builder: (BuildContext c) => DraggableScrollableSheet(
      expand: false,
      initialChildSize: 0.7,
      maxChildSize: 0.95,
      minChildSize: 0.3,
      builder: (BuildContext c, ScrollController ctrl) => ListView(controller: ctrl, padding: EdgeInsets.fromLTRB(c.hl.space.lg, 0, c.hl.space.lg, c.hl.space.xxl), children: children),
    ),
  );

  /// _chosenSection is the chosen block when it is a "Build your own" section.
  Map<String, dynamic>? get _chosenSection {
    final int i = _selectedIndex;
    return i >= 0 && holdsLegos(_blocks[i]) && (_lego.isNotEmpty || asString(_blocks[i]['type']) == 'custom_section') ? _blocks[i] : null;
  }

  /// _inCard is true when the chosen piece is a card or sits inside one (card parts fit there).
  bool get _inCard {
    final Map<String, dynamic>? b = _chosenSection;
    return b != null && _inCardAt(b, _lego);
  }

  /// _inCardAt is true when the piece at [path] of block [b] is a card or sits inside one.
  bool _inCardAt(Map<String, dynamic> b, String path) {
    if (path.isEmpty) {
      return false;
    }
    final Map<String, dynamic> root = asMap(asMap(b['props'])['root']);
    String p = path;
    while (p.isNotEmpty) {
      final String k = asString(legoAt(root, p)?['kind']);
      if (legoCards.contains(k) || <String>{'product_rail', 'grid', 'pager', 'list'}.contains(k)) {
        return true;
      }
      p = legoParentPath(p);
    }
    return false;
  }

  /// _addPiece adds piece [p]: a ready-made block, or a lego into the chosen section (inside the
  /// chosen piece when it holds pieces, else after it), or a new section holding it.
  void _addPiece(LegoPiece p, {int? at}) {
    if (p.design != null) {
      final LegoDesign? d = legoByCode(p.design!);
      if (d != null) {
        final int sel = _selectedIndex;
        _addLego(d, at: at ?? (sel >= 0 ? sel + 1 : null));
      }
      return;
    }
    final Map<String, dynamic> node = (legoFill(p.node!(), _kit?.media ?? const <String>[]) as Map<dynamic, dynamic>).cast<String, dynamic>();
    final Map<String, dynamic>? b = at == null ? _chosenSection : null;
    if (b != null) {
      _addInto(b, _lego.isEmpty ? 'r' : _lego, node, p);
      return;
    }
    if (p.part) {
      showDone(context, '${p.name} shows one item, so it goes inside a Product card. Choose a card first.');
      return;
    }
    if (_blocks.length >= 60) {
      showDone(context, 'A page has at most 60 blocks.');
      return;
    }
    final int sel = _selectedIndex;
    final int where = (at ?? (sel >= 0 ? sel + 1 : _blocks.length)).clamp(0, _blocks.length);
    final Map<String, dynamic> block = fillBlock(<String, dynamic>{
      'id': _newId('custom_section'),
      'type': 'custom_section',
      'props': <String, dynamic>{
        'root': <String, dynamic>{
          'kind': 'container',
          'gap': 8,
          'children': <Object>[node],
        },
      },
    }, _catalogue);
    _edit(() {
      _blocks.insert(where, block);
      _selectedId = asString(block['id']);
      _focusId = _selectedId;
      _lego = 'r.0';
      _screen = '';
    });
    showDone(context, 'Added ${p.name}. Change it on the right.');
    if (_narrow) {
      _settingsSheet(where);
    }
  }

  /// _addInto puts [node] into section [b] at the piece [path] (inside it when it holds pieces,
  /// else after it), within the limits (150 pieces, 10 levels, 6 own lists).
  void _addInto(Map<String, dynamic> b, String path, Map<String, dynamic> node, LegoPiece p) {
    final Map<String, dynamic> root = asMap(asMap(b['props'])['root']);
    final Map<String, dynamic>? at = legoAt(root, path);
    if (at == null) {
      return;
    }
    final bool tab = path.split('.').last.startsWith('t');
    final bool inside = path == 'r' || tab || legoHolders.contains(asString(at['kind']));
    final String parent = inside ? path : legoParentPath(path);
    if (legoCount(root) + legoCount(node) > legoMaxPieces) {
      showDone(context, 'A section holds at most $legoMaxPieces pieces. Start a new section for more.');
      return;
    }
    if (legoDepth(parent) + legoHeight(node) > legoMaxDepth) {
      showDone(context, 'That would put pieces more than $legoMaxDepth levels inside each other. Put it in an outer box instead.');
      return;
    }
    if (legoListCount(root) + legoListCount(node) > legoMaxLists) {
      showDone(context, 'A section loads at most $legoMaxLists lists of its own. Use the section\'s list, or start a new section.');
      return;
    }
    if (p.part && !_inCardAt(b, path)) {
      showDone(context, '${p.name} shows one item, so it goes inside a Product card. Choose a card first.');
      return;
    }
    final String id = asString(b['id']);
    String? made;
    _edit(() {
      final int i = _blocks.indexWhere((Map<String, dynamic> x) => asString(x['id']) == id);
      if (i < 0) {
        return;
      }
      final Map<String, dynamic> next = legoCopy(_blocks[i]);
      final Map<String, dynamic> r = asMap(asMap(next['props'])['root']);
      made = legoInsert(r, parent, node, index: inside ? null : legoIndex(path) + 1);
      _blocks[i] = next;
      _selectedId = id;
      _focusId = id;
      if (made != null) {
        _lego = made!;
      }
    });
    showDone(context, 'Added ${p.name}. Change it on the right.');
  }

  /// _workflow are the buttons the page's status allows.
  /// _saveButton is the one Save: purple while there are changes, "Saved" when there are none.
  Widget _saveButton() => Padding(
    padding: const EdgeInsets.only(left: 8),
    child: _dirty
        ? FilledButton.icon(
            style: FilledButton.styleFrom(backgroundColor: const Color(0xFF5558F0)),
            onPressed: _busy ? null : _save,
            icon: const Icon(FluentIcons.save_24_regular, size: 18),
            label: const Text('Save'),
          )
        : OutlinedButton.icon(onPressed: null, icon: const Icon(FluentIcons.checkmark_24_regular, size: 18), label: const Text('Saved')),
  );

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
    if (_s.isShop) {
      return <Widget>[
        if (_editable(d)) _saveButton(),
        if (st != 'IN_REVIEW') b('Send for approval', FluentIcons.send_24_regular, () => _step('submit', done: 'Sent. HyperLocall checks your page and puts it live.'), filled: true),
        if (st == 'IN_REVIEW')
          Padding(
            padding: const EdgeInsets.only(left: 8),
            child: Center(child: Text('Waiting for HyperLocall to check it', style: context.hl.type.caption)),
          ),
      ];
    }
    return <Widget>[
      if (st != 'IN_REVIEW') _saveButton(),
      if (st == 'DRAFT' && !_twoAdmins) b('Publish now', FluentIcons.rocket_24_regular, _publishNow, filled: true),
      if (st == 'DRAFT' && _twoAdmins) ...<Widget>[
        if (_s.isOwner) b('I work alone', FluentIcons.person_24_regular, _workAlone),
        b('Submit for approval', FluentIcons.send_24_regular, () => _step('submit', done: 'Sent for approval. Another admin approves it.'), filled: true),
      ],
      if (st == 'IN_REVIEW') ...<Widget>[
        b('Reject', FluentIcons.dismiss_24_regular, () async {
          final String? note = await askReason(context, title: 'Send back with a reason', confirmLabel: 'Reject');
          if (note != null) {
            await _step('reject', body: <String, dynamic>{'note': note}, done: 'Sent back to draft.');
          }
        }),
        b('Schedule', FluentIcons.calendar_clock_24_regular, mine && _twoAdmins ? null : _schedule),
        b('Approve and publish', FluentIcons.rocket_24_regular, mine && _twoAdmins ? null : _publishNow, filled: true),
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
        Field(
          'mode',
          'Light or dark',
          kind: FieldKind.choice,
          options: const <String, String>{'system': 'Follow the phone', 'light': 'Light', 'dark': 'Dark'},
          initial: asString(t['mode']).isEmpty ? 'system' : asString(t['mode']),
        ),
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
      final Map<String, dynamic> a = await _s.api.post('${_s.studio}/docs/$_id/preview-link');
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
    await act(context, () => _s.api.post('/v1/admin/studio/templates', body: <String, dynamic>{'name': v['name'], 'doc_id': _id, 'preview_url': ''}), done: 'Template saved.');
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

  bool _editable(Map<String, dynamic> d) => _s.canMarket && asString(d['status']) != 'ARCHIVED' && asString(d['status']) != 'IN_REVIEW';

  // ---- Left panel: Layers ----

  Widget _leftPanel(BuildContext context, Map<String, dynamic> d) => _outlinePanel(context, d);

  /// _countOf is how many items a hydration shows (null when there is none).
  static int? _countOf(Object? h) {
    if (h is! Map) {
      return null;
    }
    int n = 0;
    for (final String k in <String>['products', 'categories', 'stores', 'brands', 'tiles', 'providers', 'items']) {
      final Object? l = h[k];
      if (l is List) {
        n += l.length;
      }
    }
    return n;
  }

  /// _hydrated is what the phone's last draw loaded for block [id] ('' path: the block itself).
  Map<String, int> _countsFor(String id) {
    final Map<String, dynamic> h = asMap(asMap(_preview?['hydrated'])[id]);
    final Map<String, int> out = <String, int>{};
    final int? self = _countOf(h);
    if (self != null && h.isNotEmpty) {
      out[''] = self;
    }
    for (final MapEntry<dynamic, dynamic> e in asMap(asMap(h)['parts']).entries) {
      final int? c = _countOf(e.value);
      if (c != null) {
        out[e.key.toString()] = c;
      }
    }
    return out;
  }

  /// _changeSection changes section [id] with [f] on a copy of its root and chooses [select].
  void _changeSection(String id, void Function(Map<String, dynamic> root) f, {String? select}) {
    _edit(() {
      final int i = _blocks.indexWhere((Map<String, dynamic> x) => asString(x['id']) == id);
      if (i < 0) {
        return;
      }
      final Map<String, dynamic> next = legoCopy(_blocks[i]);
      final Map<String, dynamic> props = next['props'] is Map<String, dynamic> ? next['props'] as Map<String, dynamic> : <String, dynamic>{};
      next['props'] = props;
      final Map<String, dynamic> root = props['root'] is Map<String, dynamic> ? props['root'] as Map<String, dynamic> : <String, dynamic>{};
      props['root'] = root;
      f(root);
      _blocks[i] = next;
      _selectedId = id;
      if (select != null) {
        _lego = select;
      }
    });
  }

  /// _layerRow is one piece of a section in Layers: tap to choose, drag onto another piece to move
  /// it there, the eye to hide it.
  Widget _layerRow(BuildContext context, String blockId, String path, int depth, Map<String, dynamic> n, bool editable, VoidCallback? onChosen) {
    final HlThemeData hl = context.hl;
    final bool chosen = _selectedId == blockId && _lego == path;
    final bool hidden = n['hidden'] == true;
    final bool tab = path.split('.').last.startsWith('t');
    final int? count = n['data_ref'] is Map ? _countsFor(blockId)[path] : null;
    final Widget row = Container(
      margin: const EdgeInsets.symmetric(vertical: 1),
      padding: EdgeInsets.fromLTRB(18.0 + depth * 14, 2, 2, 2),
      decoration: BoxDecoration(color: chosen ? HlBrand.lavender : Colors.transparent, borderRadius: BorderRadius.circular(8)),
      child: Row(
        children: <Widget>[
          Icon(tab ? FluentIcons.tab_24_regular : legoIcon(asString(n['kind'])), size: 15, color: hidden ? hl.colors.muted : HlBrand.indigo),
          const SizedBox(width: 6),
          Expanded(
            child: Text(
              path == 'r' ? 'Whole section' : legoTitle(n, path),
              maxLines: 1,
              overflow: TextOverflow.ellipsis,
              style: hl.type.caption.copyWith(color: hidden ? hl.colors.muted : hl.colors.ink, fontWeight: chosen ? FontWeight.w700 : FontWeight.w500),
            ),
          ),
          if (count != null)
            Container(
              padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 1),
              decoration: BoxDecoration(color: (count > 0 ? HlBrand.saveGreen : hl.colors.warning).withValues(alpha: 0.12), borderRadius: BorderRadius.circular(8)),
              child: Text('$count items', style: hl.type.caption.copyWith(fontSize: 10, color: count > 0 ? HlBrand.saveGreen : hl.colors.warning)),
            ),
          if (editable && path != 'r' && !tab)
            IconButton(
              tooltip: hidden ? 'Show it' : 'Hide it',
              visualDensity: VisualDensity.compact,
              onPressed: () => _changeSection(blockId, (Map<String, dynamic> root) {
                final Map<String, dynamic>? x = legoAt(root, path);
                if (x != null) {
                  hidden ? x.remove('hidden') : x['hidden'] = true;
                }
              }),
              icon: Icon(hidden ? FluentIcons.eye_off_24_regular : FluentIcons.eye_24_regular, size: 16, color: hl.colors.muted),
            ),
        ],
      ),
    );
    final Widget tappable = InkWell(
      borderRadius: BorderRadius.circular(8),
      onTap: () {
        setState(() {
          _selectedId = blockId;
          _focusId = blockId;
          _lego = path;
          _screen = '';
        });
        onChosen?.call();
      },
      child: row,
    );
    if (!editable) {
      return tappable;
    }
    final bool holds = path == 'r' || tab || legoHolders.contains(asString(n['kind']));
    return DragTarget<(String, String)>(
      onWillAcceptWithDetails: (DragTargetDetails<(String, String)> d) => d.data.$1 == blockId && d.data.$2 != path && !path.startsWith('${d.data.$2}.'),
      onAcceptWithDetails: (DragTargetDetails<(String, String)> d) {
        final int bi = _blocks.indexWhere((Map<String, dynamic> x) => asString(x['id']) == blockId);
        final Map<String, dynamic>? piece = bi < 0 ? null : legoAt(asMap(asMap(_blocks[bi]['props'])['root']), d.data.$2);
        if (piece != null && legoDepth(holds ? path : legoParentPath(path)) + legoHeight(piece) > legoMaxDepth) {
          showDone(context, 'That would put pieces more than $legoMaxDepth levels inside each other. Drop it on an outer box instead.');
          return;
        }
        String? moved;
        _changeSection(blockId, (Map<String, dynamic> root) => moved = legoMove(root, d.data.$2, path, holds ? 'inside' : 'after'));
        if (moved != null) {
          setState(() => _lego = moved!);
        }
      },
      builder: (BuildContext c, List<(String, String)?> over, List<dynamic> _) => Container(
        decoration: over.isEmpty
            ? null
            : BoxDecoration(
                border: Border.all(color: HlBrand.indigo, width: 1.5),
                borderRadius: BorderRadius.circular(8),
              ),
        child: path == 'r' || tab
            ? tappable
            : Draggable<(String, String)>(
                data: (blockId, path),
                dragAnchorStrategy: pointerDragAnchorStrategy,
                feedback: Material(
                  color: Colors.transparent,
                  child: Container(
                    padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 6),
                    decoration: BoxDecoration(
                      color: Colors.white,
                      borderRadius: BorderRadius.circular(10),
                      border: Border.all(color: HlBrand.indigo),
                    ),
                    child: Text(legoTitle(n, path), style: hl.type.caption),
                  ),
                ),
                childWhenDragging: Opacity(opacity: 0.4, child: row),
                child: tappable,
              ),
      ),
    );
  }

  /// _outlinePanel is the page as a tree: every block in order (drag to move), and inside a custom
  /// section its legos. Tapping one chooses it.
  Widget _outlinePanel(BuildContext context, Map<String, dynamic> d, {ScrollController? controller, VoidCallback? onChosen}) {
    final HlThemeData hl = context.hl;
    final bool editable = _editable(d);
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: <Widget>[
        Padding(
          padding: EdgeInsets.fromLTRB(hl.space.md, hl.space.sm, hl.space.sm, 0),
          child: Row(
            children: <Widget>[
              Expanded(child: Text('Layers · ${_blocks.length} of 60 sections', style: hl.type.label)),
              if (editable)
                FilledButton.icon(
                  style: FilledButton.styleFrom(visualDensity: VisualDensity.compact),
                  onPressed: () {
                    onChosen?.call();
                    _newSectionSheet();
                  },
                  icon: const Icon(FluentIcons.add_24_regular, size: 16),
                  label: const Text('New section'),
                ),
            ],
          ),
        ),
        Padding(
          padding: EdgeInsets.symmetric(horizontal: hl.space.md),
          child: Text(
            editable ? 'Tap a section or a piece to change it; add pieces inside it from its Edit panel. Drag to move.' : 'This page cannot be changed right now.',
            style: hl.type.caption.copyWith(color: hl.colors.muted),
          ),
        ),
        Expanded(
          child: _blocks.isEmpty
              ? Center(
                  child: Text('Nothing here yet. Tap New section.', style: hl.type.body.copyWith(color: hl.colors.ink2)),
                )
              : ReorderableListView.builder(
                  scrollController: controller,
                  buildDefaultDragHandles: false,
                  padding: EdgeInsets.all(hl.space.sm),
                  itemCount: _blocks.length,
                  onReorderItem: (int from, int to) => _edit(() => _blocks.insert(to, _blocks.removeAt(from))),
                  itemBuilder: (BuildContext c, int i) {
                    final Map<String, dynamic> b = _blocks[i];
                    final String id = asString(b['id']);
                    final bool chosen = id == _selectedId;
                    final List<(String, int, Map<String, dynamic>)> legos = holdsLegos(b) ? legoTreeRows(asMap(asMap(b['props'])['root'])) : const <(String, int, Map<String, dynamic>)>[];
                    final int? count = b['data_ref'] is Map ? _countsFor(id)[''] : null;
                    return Container(
                      key: ValueKey<String>('outline-$id'),
                      margin: const EdgeInsets.only(bottom: 4),
                      decoration: BoxDecoration(
                        color: chosen ? HlBrand.lavender : Colors.white,
                        borderRadius: BorderRadius.circular(12),
                        border: Border.all(color: chosen ? HlBrand.indigo : HlBrand.lavenderLine, width: chosen ? 1.5 : 1),
                      ),
                      child: Column(
                        crossAxisAlignment: CrossAxisAlignment.stretch,
                        children: <Widget>[
                          InkWell(
                            borderRadius: BorderRadius.circular(12),
                            onTap: () {
                              setState(() {
                                _selectedId = id;
                                _focusId = id;
                                _lego = legos.isEmpty ? '' : 'r';
                                _screen = '';
                              });
                              onChosen?.call();
                            },
                            child: Padding(
                              padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 6),
                              child: Row(
                                children: <Widget>[
                                  if (editable)
                                    ReorderableDragStartListener(
                                      index: i,
                                      child: MouseRegion(
                                        cursor: SystemMouseCursors.grab,
                                        child: Icon(FluentIcons.re_order_dots_vertical_24_regular, size: 18, color: hl.colors.muted),
                                      ),
                                    ),
                                  const SizedBox(width: 4),
                                  Icon(_blockIcon(asString(b['type'])), size: 18, color: HlBrand.indigo),
                                  const SizedBox(width: 8),
                                  Expanded(
                                    child: Column(
                                      crossAxisAlignment: CrossAxisAlignment.start,
                                      children: <Widget>[
                                        Text(_blockTitle(b), maxLines: 1, overflow: TextOverflow.ellipsis, style: hl.type.label),
                                        Text(
                                          '${asString(b['type']) == 'inline_contextual_banner' ? _overlayName(b) : _typeName(asString(b['type']))}${_dataWords(b)}',
                                          maxLines: 1,
                                          overflow: TextOverflow.ellipsis,
                                          style: hl.type.caption.copyWith(color: hl.colors.ink2),
                                        ),
                                      ],
                                    ),
                                  ),
                                  if (count != null)
                                    Container(
                                      padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 1),
                                      decoration: BoxDecoration(color: (count > 0 ? HlBrand.saveGreen : hl.colors.warning).withValues(alpha: 0.12), borderRadius: BorderRadius.circular(8)),
                                      child: Text('$count items', style: hl.type.caption.copyWith(fontSize: 10, color: count > 0 ? HlBrand.saveGreen : hl.colors.warning)),
                                    ),
                                ],
                              ),
                            ),
                          ),
                          for (final (String path, int depth, Map<String, dynamic> n) in legos.skip(1)) _layerRow(c, id, path, depth - 1, n, editable, onChosen),
                          if (legos.isNotEmpty) const SizedBox(height: 4),
                        ],
                      ),
                    );
                  },
                ),
        ),
      ],
    );
  }

  /// _outlineSheet shows the outline over the app (phone and narrow screens).
  Future<void> _outlineSheet() async {
    final Map<String, dynamic>? d = _doc;
    if (d == null) {
      return;
    }
    await showModalBottomSheet<void>(
      context: context,
      isScrollControlled: true,
      showDragHandle: true,
      useSafeArea: true,
      builder: (BuildContext c) => DraggableScrollableSheet(
        expand: false,
        initialChildSize: 0.6,
        maxChildSize: 0.95,
        minChildSize: 0.3,
        builder: (BuildContext c, ScrollController ctrl) => ValueListenableBuilder<int>(
          valueListenable: _redraw,
          builder: (BuildContext c, int _, Widget? _) => _outlinePanel(c, d, controller: ctrl, onChosen: () => Navigator.of(c).pop()),
        ),
      ),
    );
  }

  // ---- Right panel: the chosen block's settings ----

  int get _selectedIndex => _blocks.indexWhere((Map<String, dynamic> b) => asString(b['id']) == _selectedId);

  /// _putBlock replaces the block that had id [oldId] with [next] (its settings changed).
  void _putBlock(String oldId, Map<String, dynamic> next) {
    final int at = _blocks.indexWhere((Map<String, dynamic> b) => asString(b['id']) == oldId);
    if (at < 0) {
      return;
    }
    _edit(() {
      _blocks[at] = next;
      if (_selectedId == oldId) {
        _selectedId = asString(next['id']);
      }
    });
  }

  /// _blockHeader names block [i] and holds its actions: change look, move, copy, remove.
  Widget _blockHeader(BuildContext context, int i, bool editable, {VoidCallback? onDone}) {
    final HlThemeData hl = context.hl;
    final Map<String, dynamic> b = _blocks[i];
    final String type = asString(b['type']);
    void go(VoidCallback f) {
      onDone?.call();
      f();
    }

    return Padding(
      padding: EdgeInsets.only(bottom: hl.space.sm),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: <Widget>[
          Row(
            children: <Widget>[
              Icon(_blockIcon(type), color: HlBrand.indigo),
              SizedBox(width: hl.space.sm),
              Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: <Widget>[
                    Text(_blockTitle(b), maxLines: 1, overflow: TextOverflow.ellipsis, style: hl.type.heading),
                    Text('${_typeName(type)} · block ${i + 1} of ${_blocks.length}', style: hl.type.caption.copyWith(color: hl.colors.ink2)),
                  ],
                ),
              ),
              IconButton(
                tooltip: 'Close',
                onPressed: () => go(
                  () => setState(() {
                    _selectedId = null;
                    _lego = '';
                  }),
                ),
                icon: const Icon(FluentIcons.dismiss_24_regular, size: 18),
              ),
            ],
          ),
          if (editable)
            Wrap(
              spacing: 2,
              children: <Widget>[
                IconButton(tooltip: 'Move up', onPressed: i == 0 ? null : () => _edit(() => _blocks.insert(i - 1, _blocks.removeAt(i))), icon: const Icon(FluentIcons.arrow_up_24_regular, size: 20)),
                IconButton(
                  tooltip: 'Move down',
                  onPressed: i == _blocks.length - 1 ? null : () => _edit(() => _blocks.insert(i + 1, _blocks.removeAt(i))),
                  icon: const Icon(FluentIcons.arrow_down_24_regular, size: 20),
                ),
                IconButton(
                  tooltip: 'Copy',
                  onPressed: _blocks.length >= 60
                      ? null
                      : () => _edit(() {
                          final Map<String, dynamic> copy = Map<String, dynamic>.from(jsonDecode(jsonEncode(b)) as Map);
                          copy['id'] = _newId(type);
                          _blocks.insert(i + 1, copy);
                        }),
                  icon: const Icon(FluentIcons.copy_24_regular, size: 20),
                ),
                IconButton(
                  tooltip: 'Remove',
                  onPressed: () => go(() {
                    _edit(() {
                      _blocks.removeAt(i);
                      _selectedId = null;
                      _lego = '';
                    });
                    showDone(context, 'Removed ${_blockTitle(b)}. Undo brings it back.');
                  }),
                  icon: Icon(FluentIcons.delete_24_regular, size: 20, color: hl.colors.danger),
                ),
              ],
            ),
        ],
      ),
    );
  }

  /// _blockSettings is block [i]'s settings: the settings panel, or for a custom section its
  /// legos with the lego editor.
  Widget _blockSettings(BuildContext context, Map<String, dynamic> d, int i, {ScrollController? controller, VoidCallback? onDone}) {
    final bool editable = _editable(d);
    final Map<String, dynamic> b = _blocks[i];
    final String id = asString(b['id']);
    final Widget header = _blockHeader(context, i, editable, onDone: onDone);
    final bool section = asString(b['type']) == 'custom_section';
    if (section || (holdsLegos(b) && _lego.isNotEmpty)) {
      return LegoPanel(
        key: ValueKey<String>('lego-$id'),
        session: _s,
        block: b,
        path: _lego.isEmpty ? 'r' : _lego,
        enabled: editable,
        controller: controller,
        header: section
            ? header
            : Column(
                crossAxisAlignment: CrossAxisAlignment.stretch,
                children: <Widget>[
                  header,
                  Align(
                    alignment: Alignment.centerLeft,
                    child: TextButton.icon(
                      onPressed: () => setState(() => _lego = ''),
                      icon: const Icon(FluentIcons.arrow_left_24_regular, size: 18),
                      label: Text('Back to the ${_overlayName(b).toLowerCase()}\'s own settings'),
                    ),
                  ),
                ],
              ),
        counts: _countsFor(id),
        onAdd: editable ? _addPiece : null,
        inCard: _inCard,
        onSelect: (String p) => setState(() => _lego = p),
        onChanged: (Map<String, dynamic> next, {String? select}) {
          _putBlock(id, next);
          if (select != null) {
            setState(() => _lego = select);
          }
        },
      );
    }
    final bool banner = asString(b['type']) == 'inline_contextual_banner' && asString(asMap(b['props'])['variant']) != 'campaign_header';
    return BlockSettingsPanel(
      key: ValueKey<String>('settings-$id'),
      session: _s,
      block: b,
      catalogue: _catalogue,
      enabled: editable,
      onInside: banner ? () => _openInside(id) : null,
      insideCount: banner && asMap(b['props'])['root'] is Map ? legoCount(asMap(asMap(b['props'])['root'])) - 1 : 0,
      controller: controller,
      header: header,
      count: _countsFor(id)[''],
      takenIds: <String>{
        for (final Map<String, dynamic> x in _blocks)
          if (asString(x['id']) != id) asString(x['id']),
      },
      onChanged: (Map<String, dynamic> next) => _putBlock(id, next),
    );
  }

  /// _rightPanel shows the chosen block's settings, or the page when none is chosen.
  Widget _rightPanel(BuildContext context, Map<String, dynamic> d) {
    final HlThemeData hl = context.hl;
    final int i = _selectedIndex;
    if (i >= 0) {
      return Material(color: hl.colors.canvas, child: _blockSettings(context, d, i));
    }
    final bool can = _s.canMarket;
    return Material(
      color: hl.colors.canvas,
      child: ListView(
        padding: EdgeInsets.all(hl.space.lg),
        children: <Widget>[
          Text('Page', style: hl.type.heading),
          SizedBox(height: hl.space.xs),
          Text('${asString(d['name'], asString(d['slug']))} · ${docKinds[asString(d['doc_kind'])] ?? ''}', style: hl.type.body),
          Text(
            '${docStatuses[asString(d['status'])] ?? asString(d['status'])}${_dirty ? ' · not saved' : ''} · ${_blocks.length} blocks',
            style: hl.type.caption.copyWith(color: _dirty ? hl.colors.warning : hl.colors.ink2),
          ),
          if (asString(d['note']).isNotEmpty) ...<Widget>[SizedBox(height: hl.space.sm), Text('Reviewer note: ${asString(d['note'])}', style: hl.type.body.copyWith(color: hl.colors.warning))],
          SizedBox(height: hl.space.lg),
          Container(
            padding: EdgeInsets.all(hl.space.md),
            decoration: BoxDecoration(
              color: Colors.white,
              borderRadius: BorderRadius.circular(18),
              border: Border.all(color: HlBrand.lavenderLine),
            ),
            child: Row(
              children: <Widget>[
                const Icon(FluentIcons.cursor_click_24_regular, color: HlBrand.indigo),
                SizedBox(width: hl.space.sm),
                Expanded(child: Text('Click anything on the phone, or choose it in Layers, to change it here.', style: hl.type.body)),
              ],
            ),
          ),
          if (can && _editable(d)) ...<Widget>[
            SizedBox(height: hl.space.md),
            OutlinedButton.icon(onPressed: _editLook, icon: const Icon(FluentIcons.color_24_regular, size: 18), label: const Text('Page colours')),
            SizedBox(height: hl.space.sm),
            OutlinedButton.icon(onPressed: _shuffleLook, icon: const Icon(FluentIcons.arrow_shuffle_24_regular, size: 18), label: const Text('Try another palette')),
          ],
        ],
      ),
    );
  }

  /// _settingsSheet shows block [i]'s settings over the running app (phone): drag it down to see
  /// more of the app; every change shows in the app at once.
  Future<void> _settingsSheet(int i) async {
    final Map<String, dynamic>? d = _doc;
    if (d == null || i < 0 || i >= _blocks.length) {
      return;
    }
    setState(() => _selectedId = asString(_blocks[i]['id']));
    await showModalBottomSheet<void>(
      context: context,
      isScrollControlled: true,
      showDragHandle: true,
      useSafeArea: true,
      barrierColor: Colors.black12,
      builder: (BuildContext c) => DraggableScrollableSheet(
        expand: false,
        initialChildSize: 0.5,
        maxChildSize: 0.95,
        minChildSize: 0.2,
        snap: true,
        snapSizes: const <double>[0.2, 0.5, 0.95],
        builder: (BuildContext c, ScrollController ctrl) => ValueListenableBuilder<int>(
          valueListenable: _redraw,
          builder: (BuildContext c, int _, Widget? _) {
            final int at = _selectedIndex;
            if (at < 0) {
              return const SizedBox.shrink();
            }
            return _blockSettings(c, d, at, controller: ctrl, onDone: () => Navigator.of(c).pop());
          },
        ),
      ),
    );
  }

  /// _dropOnPhone adds or moves what was dropped on the phone. [blockId] is the block it was
  /// dropped on ('' for none: the end of the page), [after] whether it goes below that block, and
  /// [lego] the piece under the mouse inside a block made of pieces ('' for none).
  ///  * a ready-made block goes above or below the block;
  ///  * a piece goes inside the piece under the mouse when that holds pieces, else just after it;
  ///    dropped on a plain block it starts a new section there;
  ///  * a piece dragged by its move handle (or from Layers) moves to the piece under the mouse.
  void _dropOnPhone(Object data, String blockId, bool after, String lego) {
    final int i = _blocks.indexWhere((Map<String, dynamic> b) => asString(b['id']) == blockId);
    if (data is LegoDesign) {
      _addLego(data, at: i < 0 ? null : i + (after ? 1 : 0));
      return;
    }
    if (data is (String, String) && data.$2.isEmpty) {
      _moveBlock(data.$1, blockId, after);
      return;
    }
    if (data is (String, String)) {
      _movePiece(data.$1, data.$2, blockId, lego);
      return;
    }
    if (data is! LegoPiece) {
      return;
    }
    if (data.node != null && i >= 0 && holdsLegos(_blocks[i])) {
      final Map<String, dynamic> node = (legoFill(data.node!(), _kit?.media ?? const <String>[]) as Map<dynamic, dynamic>).cast<String, dynamic>();
      _addInto(_blocks[i], lego.isEmpty ? 'r' : lego, node, data);
      return;
    }
    _addPiece(data, at: i < 0 ? _blocks.length : i + (after ? 1 : 0));
  }

  /// _movePiece moves the piece at [from] of block [fromBlock] to the piece [to] of block
  /// [toBlock]: inside it when it holds pieces, else just after it. Across blocks the piece leaves
  /// one and joins the other.
  void _movePiece(String fromBlock, String from, String toBlock, String to) {
    if (from == 'r' || toBlock.isEmpty) {
      return;
    }
    final String target = to.isEmpty ? 'r' : to;
    if (fromBlock == toBlock && (target == from || target.startsWith('$from.'))) {
      return; // onto itself or into itself
    }
    final int fi = _blocks.indexWhere((Map<String, dynamic> x) => asString(x['id']) == fromBlock);
    final int ti = _blocks.indexWhere((Map<String, dynamic> x) => asString(x['id']) == toBlock);
    if (fi < 0 || ti < 0 || !holdsLegos(_blocks[ti])) {
      showDone(context, 'Drop it on a "Build your own" section or on the pieces inside a banner.');
      return;
    }
    final Map<String, dynamic> toRoot = asMap(asMap(_blocks[ti]['props'])['root']);
    final Map<String, dynamic>? at = legoAt(toRoot, target);
    final Map<String, dynamic>? piece = legoAt(asMap(asMap(_blocks[fi]['props'])['root']), from);
    if (at == null || piece == null) {
      return;
    }
    final bool tab = target.split('.').last.startsWith('t');
    final bool holds = target == 'r' || tab || legoHolders.contains(asString(at['kind']));
    if (legoDepth(holds ? target : legoParentPath(target)) + legoHeight(piece) > legoMaxDepth) {
      showDone(context, 'That would put pieces more than $legoMaxDepth levels inside each other. Drop it on an outer box instead.');
      return;
    }
    if (fromBlock == toBlock) {
      String? moved;
      _changeSection(toBlock, (Map<String, dynamic> root) => moved = legoMove(root, from, target, holds ? 'inside' : 'after'));
      if (moved != null) {
        setState(() => _lego = moved!);
      }
      return;
    }
    if (legoCount(toRoot) + legoCount(piece) > legoMaxPieces) {
      showDone(context, 'A section holds at most $legoMaxPieces pieces.');
      return;
    }
    final Map<String, dynamic> copy = legoCopy(piece);
    _changeSection(fromBlock, (Map<String, dynamic> root) => legoRemove(root, from));
    String? made;
    _changeSection(toBlock, (Map<String, dynamic> root) => made = legoInsert(root, holds ? target : legoParentPath(target), copy, index: holds ? null : legoIndex(target) + 1));
    setState(() {
      _selectedId = toBlock;
      _lego = made ?? '';
    });
  }

  /// _moveBlock moves block [id] just above or below block [toId] ('' for the end of the page).
  void _moveBlock(String id, String toId, bool after) {
    if (id == toId) {
      return;
    }
    final int from = _blocks.indexWhere((Map<String, dynamic> b) => asString(b['id']) == id);
    if (from < 0) {
      return;
    }
    _edit(() {
      final Map<String, dynamic> b = _blocks.removeAt(from);
      final int to = _blocks.indexWhere((Map<String, dynamic> x) => asString(x['id']) == toId);
      _blocks.insert(to < 0 ? _blocks.length : (to + (after ? 1 : 0)).clamp(0, _blocks.length), b);
      _selectedId = id;
      _lego = '';
    });
  }

  /// _resizeBlock snaps block [id] to a bigger or smaller size after its handles were dragged to
  /// [heightTimes] and [widthTimes] its old size. It moves along the block's own size choices
  /// (Short / Medium / Tall, card or tile size), and sideways along the number in a row.
  void _resizeBlock(String id, double heightTimes, double widthTimes) {
    final int i = _blocks.indexWhere((Map<String, dynamic> b) => asString(b['id']) == id);
    if (i < 0) {
      return;
    }
    final Map<String, dynamic> b = _blocks[i];
    final List<Map<String, dynamic>> fields = asMapList(asMap(_catalogue['fields'])[asString(b['type'])]);
    Map<String, dynamic>? field(String key) => fields.where((Map<String, dynamic> f) => asString(f['key']) == key && asString(f['kind']) == 'choice').firstOrNull;
    int steps(double times) => times >= 1.6 ? 2 : (times >= 1.12 ? 1 : (times <= 0.6 ? -2 : (times <= 0.88 ? -1 : 0)));
    final Map<String, dynamic> props = asMap(b['props']);
    final List<String> said = <String>[];
    final Map<String, Object> changes = <String, Object>{};
    // Taller or shorter (and the corner knob's overall size).
    final int up = steps(heightTimes != 1 ? heightTimes : widthTimes);
    final Map<String, dynamic>? size = <String>['height', 'tile_size', 'card_size', 'size'].map(field).whereType<Map<String, dynamic>>().firstOrNull;
    if (up != 0 && size != null) {
      final List<Map<String, dynamic>> o = asMapList(size['options']);
      final String key = asString(size['key']);
      final int at = o.indexWhere((Map<String, dynamic> x) => asString(x['value']) == asString(props[key], asString(size['default'])));
      final int next = ((at < 0 ? 0 : at) + up).clamp(0, o.length - 1);
      if (next != at) {
        changes[key] = asString(o[next]['value']);
        said.add('${asString(size['label'])}: ${asString(o[next]['label'])}');
      }
    }
    // Narrower cards mean more in a row; wider ones, fewer.
    final Map<String, dynamic>? cols = field('columns');
    final int wide = widthTimes == 1 ? 0 : steps(widthTimes);
    if (wide != 0 && cols != null) {
      final List<int> o = <int>[for (final Map<String, dynamic> x in asMapList(cols['options'])) asInt(x['value'])];
      final int cur = asInt(props['columns'], asInt(cols['default'], o.first));
      final int at = o.indexOf(cur);
      final int next = ((at < 0 ? 0 : at) - wide).clamp(0, o.length - 1);
      if (o[next] != cur) {
        changes['columns'] = o[next];
        said.add('${asString(cols['label'])}: ${o[next]}');
      }
    }
    if (changes.isEmpty) {
      final bool any = size != null || cols != null;
      showDone(
        context,
        !any
            ? 'This block has no sizes. Use Style → Box around it for space and corners.'
            : (up == 0 && wide == 0)
            ? 'Drag the knob further to change its size.'
            : 'It is already at its ${up > 0 || wide > 0 ? 'biggest' : 'smallest'} size.',
      );
      return;
    }
    _edit(() {
      final Map<String, dynamic> nb = Map<String, dynamic>.from(b);
      nb['props'] = <String, dynamic>{...props, ...changes};
      _blocks[i] = nb;
    });
    showDone(context, said.join(' · '));
  }

  /// _resizePiece sets the size dragged on the phone for the piece [path] of block [blockId]:
  /// its width always, its height for pieces that have one. Sizes snap to 4 points.
  void _resizePiece(String blockId, String path, double width, double? height) {
    int snap(double v, int lo, int hi) => ((v / 4).round() * 4).clamp(lo, hi);
    _changeSection(blockId, (Map<String, dynamic> root) {
      final Map<String, dynamic>? n = legoAt(root, path);
      if (n == null) {
        return;
      }
      n['w'] = snap(width, 16, 600);
      n.remove('width');
      if (height != null && legoSized.contains(asString(n['kind']))) {
        n['height'] = snap(height, 4, 600);
      }
    }, select: path);
  }

  /// _openInside starts or opens the pieces inside banner [id] (its "Build your own" inside).
  void _openInside(String id) {
    final int i = _blocks.indexWhere((Map<String, dynamic> x) => asString(x['id']) == id);
    if (i < 0) {
      return;
    }
    if (asMap(asMap(_blocks[i]['props'])['root']) case final Map<String, dynamic> r when r.isNotEmpty) {
      setState(() {
        _selectedId = id;
        _lego = 'r';
      });
      return;
    }
    _changeSection(id, (Map<String, dynamic> root) {
      root
        ..['kind'] = 'container'
        ..['gap'] = 8
        ..['children'] = <Object>[
          <String, dynamic>{
            'kind': 'text',
            'text': <String, dynamic>{'en': 'Your words here', 'hi': '', 'mr': ''},
            'size': 'title',
          },
        ];
    }, select: 'r');
    showDone(context, 'Pieces can now go inside. Add them from the panel or drag them onto the phone.');
  }

  /// _overlayName is a banner block's everyday name by its kind: Popup, Tip card or Banner.
  String _overlayName(Map<String, dynamic> b) => switch (asString(asMap(b['props'])['variant'])) {
    'popup' => 'Popup',
    'tip' => 'Tip card',
    'campaign_header' => 'Campaign header',
    _ => 'Banner',
  };

  /// _typeName is a block kind's everyday name ("Sliding banner").
  String _typeName(String type) {
    for (final Map<String, dynamic> o in asMapList(asMap(_catalogue['field_labels'])['blocks'])) {
      if (asString(o['value']) == type) {
        return asString(o['label']);
      }
    }
    return words(type);
  }

  String _blockTitle(Map<String, dynamic> b) {
    final Object? t = asMap(b['props'])['title'];
    final String title = t is Map ? asString(t['en']) : asString(t);
    return title.isEmpty ? (asString(b['type']) == 'inline_contextual_banner' ? _overlayName(b) : _typeName(asString(b['type']))) : title;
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
    'custom_section' => FluentIcons.puzzle_piece_24_regular,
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

  /// A row of small switches inside one rounded tray.
  Widget _pillGroup(List<Widget> kids) => Container(
    padding: const EdgeInsets.all(2),
    decoration: BoxDecoration(
      color: Colors.white,
      borderRadius: BorderRadius.circular(18),
      border: Border.all(color: HlBrand.lavenderLine),
    ),
    child: Row(mainAxisSize: MainAxisSize.min, children: kids),
  );

  /// One small switch: an icon, a short word, or both.
  Widget _pill(BuildContext context, IconData? icon, String? label, bool on, VoidCallback? tap, String tip) {
    final Color ink = on ? Colors.white : HlBrand.indigo;
    return Tooltip(
      message: tip,
      child: Material(
        color: Colors.transparent,
        child: InkWell(
          borderRadius: BorderRadius.circular(16),
          onTap: tap,
          child: Ink(
            height: 28,
            padding: EdgeInsets.symmetric(horizontal: label == null ? 8 : 10),
            decoration: BoxDecoration(
              gradient: on ? const LinearGradient(colors: HlBrand.header) : null,
              borderRadius: BorderRadius.circular(16),
            ),
            child: Row(
              mainAxisSize: MainAxisSize.min,
              children: <Widget>[
                if (icon != null) Icon(icon, size: 15, color: ink),
                if (icon != null && label != null) const SizedBox(width: 4),
                if (label != null)
                  Text(
                    label,
                    style: context.hl.type.caption.copyWith(color: ink, fontWeight: FontWeight.w700),
                  ),
              ],
            ),
          ),
        ),
      ),
    );
  }

  /// The city being edited, as one small chip; tap it to choose another city or make a city copy.
  Widget _cityPill(BuildContext context) {
    final HlThemeData hl = context.hl;
    final (String _, int onCity) = _slugParts;
    final StudioSpot spot = studioSpot.value;
    final String city = spot.cityId == 0 ? 'Choose a city' : spot.name;
    return Tooltip(
      message: onCity > 0 ? 'Editing the $city copy: only customers there see it. Tap to change.' : 'Editing the main page: every city without its own copy sees it. Tap for a city copy.',
      child: Material(
        color: onCity > 0 ? const Color(0xFFFFF4E5) : HlBrand.lavender,
        borderRadius: BorderRadius.circular(16),
        child: InkWell(
          borderRadius: BorderRadius.circular(16),
          onTap: _busy ? null : _chooseCity,
          child: Padding(
            padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 6),
            child: Row(
              mainAxisSize: MainAxisSize.min,
              children: <Widget>[
                const Icon(FluentIcons.location_24_filled, size: 15, color: HlBrand.indigo),
                const SizedBox(width: 4),
                Flexible(
                  child: Text(
                    '$city · ${onCity > 0 ? 'city copy' : 'main page'}',
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                    style: hl.type.caption.copyWith(color: HlBrand.indigo, fontWeight: FontWeight.w700),
                  ),
                ),
                const Icon(FluentIcons.chevron_down_24_regular, size: 14, color: HlBrand.indigo),
              ],
            ),
          ),
        ),
      ),
    );
  }

  /// Which app screen the phone shows, as one small chip.
  Widget _screenPill(BuildContext context) {
    final HlThemeData hl = context.hl;
    return Container(
      height: 30,
      padding: const EdgeInsets.only(left: 10, right: 6),
      decoration: BoxDecoration(
        color: Colors.white,
        borderRadius: BorderRadius.circular(16),
        border: Border.all(color: HlBrand.lavenderLine),
      ),
      child: Row(
        children: <Widget>[
          const Icon(FluentIcons.phone_screen_time_24_regular, size: 15, color: HlBrand.indigo),
          const SizedBox(width: 4),
          Expanded(
            child: DropdownButtonHideUnderline(
              child: DropdownButton<String>(
                isExpanded: true,
                isDense: true,
                value: _screen,
                style: hl.type.caption.copyWith(color: HlBrand.indigo, fontWeight: FontWeight.w700),
                icon: const Icon(FluentIcons.chevron_down_24_regular, size: 14, color: HlBrand.indigo),
                items: <DropdownMenuItem<String>>[
                  for (final (String name, String route) in studioScreens)
                    DropdownMenuItem<String>(
                      value: route,
                      child: Text(name, overflow: TextOverflow.ellipsis),
                    ),
                ],
                onChanged: (String? v) => setState(() => _screen = v ?? ''),
              ),
            ),
          ),
        ],
      ),
    );
  }

  Widget _phone(BuildContext context, Map<String, dynamic> d, {bool wide = true}) {
    final HlThemeData hl = context.hl;
    final bool editable = _editable(d);
    return Padding(
      padding: EdgeInsets.fromLTRB(hl.space.sm, hl.space.sm, hl.space.sm, 4),
      child: Column(
        children: <Widget>[
          // Small switches only, so the phone below gets almost all the room.
          Row(
            children: <Widget>[
              if (!_s.isShop) Flexible(child: _cityPill(context)),
              if (!_s.isShop) const SizedBox(width: 6),
              Flexible(child: _screenPill(context)),
            ],
          ),
          const SizedBox(height: 6),
          SingleChildScrollView(
            scrollDirection: Axis.horizontal,
            child: Row(
              mainAxisSize: MainAxisSize.min,
              children: <Widget>[
                _pillGroup(<Widget>[
                  _pill(context, FluentIcons.cursor_click_24_regular, 'Edit', _picking, () => setState(() => _picking = true), 'Click a part of the phone to change it'),
                  _pill(context, FluentIcons.phone_24_regular, 'Use', !_picking, () => setState(() => _picking = false), 'Tap, scroll and add to cart like a customer'),
                ]),
                const SizedBox(width: 8),
                _pillGroup(<Widget>[
                  for (final double w in studioPhoneWidths)
                    _pill(
                      context,
                      null,
                      w == studioPhoneWidths.first ? 'S' : (w == studioPhoneWidths.last ? 'L' : 'M'),
                      _phoneWidth == w,
                      () => setState(() => _phoneWidth = w),
                      'Phone width ${w.toInt()}',
                    ),
                ]),
                const SizedBox(width: 8),
                _pillGroup(<Widget>[
                  for (final (double? z, String name, String tip) in <(double?, String, String)>[
                    (null, 'Fit', 'Show the whole phone'),
                    (1.0, 'Big', 'Real size: scroll the page to see the bottom of the phone'),
                    (1.25, 'Bigger', 'Larger than real: scroll the page to see the rest'),
                  ])
                    _pill(context, z == null ? FluentIcons.zoom_fit_24_regular : FluentIcons.zoom_in_24_regular, name, _phoneZoom == z, () => setState(() => _phoneZoom = z), tip),
                ]),
                const SizedBox(width: 8),
                _pillGroup(<Widget>[_pill(context, FluentIcons.arrow_clockwise_24_regular, null, false, () => setState(() => _phoneRun++), 'Start the app again')]),
                if (!wide) ...<Widget>[
                  const SizedBox(width: 8),
                  _pillGroup(<Widget>[
                    if (editable) _pill(context, FluentIcons.add_square_24_regular, 'New section', false, _newSectionSheet, 'Add a section to the page'),
                    _pill(context, FluentIcons.layer_24_regular, 'Layers', false, _outlineSheet, 'Everything on this page'),
                  ]),
                ],
              ],
            ),
          ),
          if (_previewError != null)
            Padding(
              padding: EdgeInsets.only(top: hl.space.sm),
              child: Text('The last change has a problem, so the phone shows the one before it: ${errorText(_previewError!)}', style: hl.type.caption.copyWith(color: hl.colors.danger)),
            ),
          const SizedBox(height: 4),
          Expanded(
            child: StudioLivePhone(
              key: ValueKey<String>('phone-$_id-$_phoneRun-${studioSpot.value.cityId}'),
              apiBase: _s.api.base,
              slug: asString(d['slug']),
              scope: asString(d['tenant_scope']),
              draft: _preview,
              width: _phoneWidth,
              route: _screen.isEmpty ? null : _screenRoute,
              picking: _picking,
              onPick: _picked,
              focusId: _focusId,
              selectedId: _selectedId,
              onDrop: editable ? _dropOnPhone : null,
              onResize: editable ? _resizePiece : null,
              onResizeBlock: editable ? _resizeBlock : null,
              selectedLego: _lego,
              zoom: _phoneZoom,
            ),
          ),
        ],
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

/// productPhotosSlot is the slot that sets how a product page's photos move.
const String productPhotosSlot = 'slot:pdp:gallery';

/// openProductPhotos opens the Product photos setting (how every product page's photos move:
/// slide, wipe in, stacked cards or fade; sideways or up and down; seconds; slow zoom), making it
/// first when there is none. It starts as a draft; product pages change only after Publish.
Future<bool> openProductPhotos(BuildContext c, Session s) async {
  try {
    final Map<String, dynamic> found = await s.api.get('/v1/admin/studio/docs', query: <String, String>{'q': productPhotosSlot, 'scope': 'GLOBAL'});
    String id = '';
    for (final Object? d in (found['docs'] as List<dynamic>?) ?? <dynamic>[]) {
      if (asString(asMap(d)['slug']) == productPhotosSlot) {
        id = asString(asMap(d)['id']);
      }
    }
    if (id.isEmpty) {
      final Map<String, dynamic> made = await s.api.post('/v1/admin/studio/docs', body: <String, dynamic>{
        'name': 'Product photos',
        'slug': productPhotosSlot,
        'doc_kind': 'HYBRID_SLOT',
        'tenant_scope': 'GLOBAL',
        'zone_ids': <int>[],
        'theme_spec': <String, dynamic>{},
        'blocks': <Object>[
          <String, dynamic>{
            'id': 'pdp-gallery',
            'type': 'hero_carousel',
            'props': <String, dynamic>{'layout': 'wipe', 'direction': 'across', 'autoplay_ms': 3000, 'zoom': true},
          },
        ],
      });
      id = asString(asMap(made['doc'])['id'], asString(made['id']));
    }
    if (!c.mounted || id.isEmpty) {
      return false;
    }
    await Navigator.of(c).push<bool>(MaterialPageRoute<bool>(fullscreenDialog: true, builder: (_) => StudioEditor(session: s, id: id)));
    return true;
  } on ApiError catch (e) {
    if (c.mounted) {
      showHlToast(c, e.message);
    }
    return false;
  }
}

/// openSplashPage opens the app's splash screen page ("splash"), making it first when there is none:
/// a full-screen banner (pick a video or picture for it) or your own pieces.
Future<bool> openSplashPage(BuildContext c, Session s) async {
  try {
    final Map<String, dynamic> found = await s.api.get('/v1/admin/studio/docs', query: <String, String>{'q': splashSlug, 'scope': 'GLOBAL'});
    final List<dynamic> docs = (found['docs'] as List<dynamic>?) ?? <dynamic>[];
    String id = '';
    for (final Object? d in docs) {
      if (asString(asMap(d)['slug']) == splashSlug) {
        id = asString(asMap(d)['id']);
      }
    }
    if (id.isEmpty) {
      if (!c.mounted) {
        return false;
      }
      final Map<String, dynamic>? v = await askForm(
        c,
        title: 'Make the splash screen',
        confirm: 'Make it',
        fields: <Field>[
          const Field('start', 'Start with', kind: FieldKind.choice, initial: 'banner', options: <String, String>{
            'banner': 'Full-screen video or picture',
            'own': 'Build your own (mascot and words)',
          }, hint: 'The app shows it at its next launch after you publish. Until then it shows the mascot splash.'),
        ],
      );
      if (v == null) {
        return false;
      }
      Map<String, dynamic> words(String en) => <String, dynamic>{'en': en, 'hi': '', 'mr': ''};
      final Map<String, dynamic> block = asString(v['start']) == 'own'
          ? <String, dynamic>{
              'id': 'splash-own',
              'type': 'custom_section',
              'props': <String, dynamic>{
                'root': <String, dynamic>{
                  'kind': 'container',
                  'gap': 12,
                  'align': 'center',
                  'children': <Object>[
                    <String, dynamic>{'kind': 'mascot', 'mascot': 'intent_01', 'size': 'big'},
                    <String, dynamic>{'kind': 'text', 'text': words('HyperLocall'), 'size': 'big', 'text_color': '#FFFFFF', 'align': 'center'},
                    <String, dynamic>{'kind': 'text', 'text': words('Your neighbourhood, delivered'), 'size': 'body', 'text_color': '#FFFFFF', 'align': 'center'},
                  ],
                },
              },
            }
          : <String, dynamic>{
              'id': 'splash-hero',
              'type': 'hero_carousel',
              'props': <String, dynamic>{
                'layout': 'fade',
                'autoplay_ms': 3000,
                'slides': <Object>[
                  <String, dynamic>{
                    'title': words('Your neighbourhood, delivered'),
                    'mascot': 'intent_01',
                    'text_side': 'center',
                    'bg': '#4F52E6',
                    'bg_end_color': '#8494FF',
                    'action': <String, dynamic>{'type': 'none'},
                  },
                ],
              },
            };
      final Map<String, dynamic> made = await s.api.post('/v1/admin/studio/docs', body: <String, dynamic>{
        'name': 'Splash screen',
        'slug': splashSlug,
        'doc_kind': 'CAMPAIGN',
        'tenant_scope': 'GLOBAL',
        'zone_ids': <int>[],
        'theme_spec': <String, dynamic>{},
        'blocks': <Object>[block],
      });
      id = asString(asMap(made['doc'])['id'], asString(made['id']));
    }
    if (!c.mounted || id.isEmpty) {
      return false;
    }
    await Navigator.of(c).push<bool>(MaterialPageRoute<bool>(fullscreenDialog: true, builder: (_) => StudioEditor(session: s, id: id)));
    return true;
  } on ApiError catch (e) {
    if (c.mounted) {
      showHlToast(c, e.message);
    }
    return false;
  }
}
