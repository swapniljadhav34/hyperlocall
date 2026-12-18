// Places: cities, delivery zones (their map outline), pilots' shift slots, feature flags and the
// areas people asked us to open next. Prices and commission have their own page (pricing.dart).

import 'package:flutter/material.dart';
import 'package:hl_kit/hl_kit.dart';

import '../session.dart';
import '../ui.dart';
import 'resource.dart';

/// PlacesHub is the places and pricing place.
class PlacesHub extends StatelessWidget {
  /// Creates the hub.
  const PlacesHub({super.key, required this.session, required this.search});

  /// session is who is signed in.
  final Session session;

  /// search is the top-bar text.
  final ValueNotifier<String> search;

  @override
  Widget build(BuildContext context) {
    final Session s = session;
    return HubPage(
      tabs: <(String, Widget)>[
        ('Cities', _cities(s)),
        ('Zones', _zones(s)),
        ('Shift slots', _slots(s)),
        if (s.isOwner) ('Feature flags', _flags(s)),
        (
          'Waitlist',
          ResourcePage(
            session: s,
            search: search,
            title: 'Waitlist',
            subtitle: 'Areas where people asked to be told when we open. The biggest are the next places to open.',
            path: '/v1/admin/waitlist',
            listKey: 'areas',
          ),
        ),
      ],
    );
  }

  Widget _cities(Session s) => ResourcePage(
    session: s,
    search: search,
    title: 'Cities',
    subtitle: 'Cities we serve. A city off hides every zone in it.',
    path: '/v1/admin/cities',
    listKey: 'cities',
    columns: <Col>[
      Col('Name', (Map<String, dynamic> r) => asString(r['name'])),
      Col('State code', (Map<String, dynamic> r) => asString(r['state_code'])),
      Col('On', (Map<String, dynamic> r) => StatusText(asBool(r['is_active']) ? 'active' : 'paused')),
      Col('Added', (Map<String, dynamic> r) => formatWhen(r['created_at'])),
    ],
    headerActions: <HeaderAction>[if (s.canPlaces) HeaderAction('Add city', (BuildContext c) => _editCity(c, s, const <String, dynamic>{}), primary: true)],
    actions: <RowAction>[if (s.canPlaces) RowAction('Edit', (BuildContext c, Map<String, dynamic> r) => _editCity(c, s, r), icon: FluentIcons.edit_24_regular)],
  );

  static Future<bool> _editCity(BuildContext c, Session s, Map<String, dynamic> r) async {
    final Map<String, dynamic>? v = await askForm(
      c,
      title: r.isEmpty ? 'Add a city' : 'Edit ${asString(r['name'])}',
      fields: <Field>[
        Field('name', 'Name', example: 'Morning shift', initial: r['name'], required: true),
        Field('state_code', 'GST state code', initial: r['state_code'], required: true, hint: 'Two digits, like 27 for Maharashtra or 23 for Madhya Pradesh.'),
        Field('is_active', 'On', kind: FieldKind.toggle, initial: r['is_active'] ?? false),
      ],
    );
    if (v == null || !c.mounted) {
      return false;
    }
    return act(
      c,
      () => r.isEmpty ? s.api.post('/v1/admin/cities', body: v) : s.api.patch('/v1/admin/cities/${asInt(r['id'])}', body: v),
      done: 'Saved.',
    );
  }

  Widget _zones(Session s) => ResourcePage(
    session: s,
    search: search,
    title: 'Zones',
    subtitle: 'Delivery areas inside a city. The outline is a list of [latitude, longitude] points.',
    path: '/v1/admin/zones',
    listKey: 'zones',
    columns: <Col>[
      Col('Name', (Map<String, dynamic> r) => asString(r['name'])),
      Col('City id', (Map<String, dynamic> r) => asInt(r['city_id'])),
      Col('Points', (Map<String, dynamic> r) => (r['area'] is List ? (r['area'] as List).length : 0)),
      Col('On', (Map<String, dynamic> r) => StatusText(asBool(r['is_active']) ? 'active' : 'paused')),
    ],
    headerActions: <HeaderAction>[if (s.canPlaces) HeaderAction('Add zone', (BuildContext c) => _editZone(c, s, const <String, dynamic>{}), primary: true)],
    actions: <RowAction>[if (s.canPlaces) RowAction('Edit', (BuildContext c, Map<String, dynamic> r) => _editZone(c, s, r), icon: FluentIcons.edit_24_regular)],
  );

  static Future<bool> _editZone(BuildContext c, Session s, Map<String, dynamic> r) async {
    final Map<String, dynamic>? v = await askForm(
      c,
      title: r.isEmpty ? 'Add a zone' : 'Edit ${asString(r['name'])}',
      fields: <Field>[
        Field(
          'city_id',
          'City',
          kind: FieldKind.pick,
          pick: picks.city,
          initial: r['city_id'],
          picked: <String, String>{if (r['city_id'] != null) asString(r['city_id']): asString(r['city_name'], 'City ${asString(r['city_id'])}')},
          required: true,
          hint: 'Tap to choose, e.g. Indore.',
        ),
        Field('name', 'Area name', initial: r['name'], required: true, example: 'Vijay Nagar'),
        Field(
          'area',
          'Corners of the area on the map',
          kind: FieldKind.rows,
          pairs: true,
          initial: r['area'] ?? <List<double>>[],
          required: true,
          columns: const <RowCol>[RowCol('lat', 'Latitude', RowUnit.number, example: '22.7196'), RowCol('lng', 'Longitude', RowUnit.number, example: '75.8577')],
          hint: 'Add at least 3 corners, going round the area. In Google Maps, long-press a corner and copy the two numbers shown.',
        ),
        Field('is_active', 'Open for orders', kind: FieldKind.toggle, initial: r['is_active'] ?? true),
      ],
    );
    if (v == null || !c.mounted) {
      return false;
    }
    return act(
      c,
      () => r.isEmpty ? s.api.post('/v1/admin/zones', body: v) : s.api.patch('/v1/admin/zones/${asInt(r['id'])}', body: v),
      done: 'Saved.',
    );
  }

  Widget _slots(Session s) => ResourcePage(
    session: s,
    search: search,
    title: 'Shift slots',
    subtitle: 'Time slots pilots book in a zone, with how many pilots each needs. Add the coming week\'s slots here.',
    path: '/v1/admin/zones',
    listKey: 'zones',
    columns: <Col>[Col('Zone', (Map<String, dynamic> r) => asString(r['name'])), Col('City id', (Map<String, dynamic> r) => asInt(r['city_id']))],
    actions: <RowAction>[
      if (s.canPlaces)
        RowAction('Add slot', (BuildContext c, Map<String, dynamic> r) async {
          final Map<String, dynamic>? v = await askForm(
            c,
            title: 'Add a shift slot in ${asString(r['name'])}',
            confirm: 'Add',
            fields: const <Field>[
              Field('starts_at', 'Starts', kind: FieldKind.when, required: true),
              Field('ends_at', 'Ends', kind: FieldKind.when, required: true),
              Field('capacity', 'Pilots needed', kind: FieldKind.integer, initial: 5, required: true),
            ],
          );
          if (v == null || !c.mounted) {
            return false;
          }
          return act(c, () => s.api.post('/v1/admin/shift-slots', body: <String, dynamic>{'zone_id': asInt(r['id']), ...v}), done: 'Slot added. Pilots can book it now.');
        }, icon: FluentIcons.calendar_add_24_regular),
    ],
  );

  Widget _flags(Session s) => ResourcePage(
    session: s,
    search: search,
    title: 'Feature flags',
    subtitle: 'Switches for features that are built but not open to everyone yet.',
    path: '/v1/admin/flags',
    listKey: 'flags',
    columns: <Col>[
      Col('Flag', (Map<String, dynamic> r) => words(asString(r['key']))),
      Col('What it does', (Map<String, dynamic> r) => asString(r['description'])),
      Col('On', (Map<String, dynamic> r) => StatusText(asBool(r['enabled']) ? 'live' : 'paused')),
      Col('Changed', (Map<String, dynamic> r) => formatWhen(r['updated_at'])),
    ],
    actions: <RowAction>[
      RowAction('Turn on', (BuildContext c, Map<String, dynamic> r) => _flag(c, s, r, true), icon: FluentIcons.play_24_regular, when: (Map<String, dynamic> r) => !asBool(r['enabled'])),
      RowAction(
        'Turn off',
        (BuildContext c, Map<String, dynamic> r) => _flag(c, s, r, false),
        icon: FluentIcons.pause_24_regular,
        danger: true,
        when: (Map<String, dynamic> r) => asBool(r['enabled']),
      ),
    ],
  );

  static Future<bool> _flag(BuildContext c, Session s, Map<String, dynamic> r, bool on) async {
    if (!await confirmAction(c, title: '${on ? 'Turn on' : 'Turn off'} ${words(asString(r['key']))}?', lines: <String>[asString(r['description'])], confirmLabel: on ? 'Turn on' : 'Turn off')) {
      return false;
    }
    if (!c.mounted) {
      return false;
    }
    return act(c, () => s.api.put('/v1/admin/flags/${asString(r['key'])}', body: <String, dynamic>{'enabled': on}), done: on ? 'On.' : 'Off.');
  }
}
