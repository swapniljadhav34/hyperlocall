// My routes: a pilot who is going somewhere anyway ("I go from Kothrud to Hinjewadi at 6 pm and can
// carry 3 orders") tells the app, and orders along the way are offered to them first. Routes can be
// cancelled while no order is on them. Places are picked by search, by "where I am now", or with the
// pin on our own map when it is set up.

import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:hl_kit/hl_kit.dart';

import '../location.dart';
import '../router.dart';
import '../state.dart';

/// RoutesScreen lists the pilot's planned routes and plans new ones.
class RoutesScreen extends ConsumerStatefulWidget {
  /// Creates the page.
  const RoutesScreen({super.key});

  @override
  ConsumerState<RoutesScreen> createState() => _RoutesScreenState();
}

/// _RoutesScreenState cancels routes.
class _RoutesScreenState extends ConsumerState<RoutesScreen> {
  /// _working is the route being cancelled.
  String? _working;

  /// _cancel cancels a route with no orders on it.
  Future<void> _cancel(String id) async {
    setState(() => _working = id);
    try {
      await ref.read(apiProvider).post('/v1/pilot/trips/${Uri.encodeComponent(id)}/cancel');
      ref.invalidate(tripsProvider);
      if (mounted) {
        showHlToast(context, tr('Route cancelled.'));
      }
    } on ApiError catch (e) {
      if (mounted) {
        showHlToast(context, e.message, error: true);
      }
    } finally {
      if (mounted) {
        setState(() => _working = null);
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final AsyncValue<List<Map<String, dynamic>>> trips = ref.watch(tripsProvider);
    return HlPage(
      title: tr('My routes'),
      onBack: () => goBack(context, 'routes'),
      body: ListView(padding: EdgeInsets.fromLTRB(t.space.lg, 0, t.space.lg, t.space.xxl), children: <Widget>[
        Text(tr('Going somewhere anyway? Tell us, and orders on your way come to you first.'), style: t.type.body),
        SizedBox(height: t.space.md),
        PrimaryPill(
          key: const ValueKey<String>('plan-route'),
          label: tr('Plan a route'),
          icon: FluentIcons.road_24_regular,
          onPressed: () => showHlSheet<void>(context, builder: (BuildContext c) => const _PlanSheet()),
        ),
        SizedBox(height: t.space.xl),
        ...trips.when(
          loading: () => <Widget>[const SkeletonBox(height: 120)],
          error: (Object e, _) => <Widget>[HlErrorMessage(error: e, onRetry: () => ref.invalidate(tripsProvider))],
          data: (List<Map<String, dynamic>> list) => list.isEmpty
              ? <Widget>[Text(tr('No routes planned.'), style: t.type.caption)]
              : <Widget>[for (final Map<String, dynamic> trip in list) _trip(t, trip)],
        ),
      ]),
    );
  }

  /// _trip is one planned or active route.
  Widget _trip(HlThemeData t, Map<String, dynamic> trip) {
    final String id = asString(trip['trip_id']);
    final int used = asInt(trip['used_orders']);
    final int capacity = asInt(trip['capacity_orders']);
    final bool declared = asString(trip['kind']) == 'declared';
    return Padding(
      padding: EdgeInsets.only(bottom: t.space.sm),
      child: HlCard(
        child: Row(children: <Widget>[
          IconBadge(icon: FluentIcons.arrow_routing_24_regular, colour: t.colors.link, size: 44),
          SizedBox(width: t.space.md),
          Expanded(
            child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
              Text(tr('Leave {from}, arrive by {to}', {'from': whenText(trip['depart_at']), 'to': whenText(trip['arrive_by'])}), style: t.type.label),
              Text(tr('{used} of {capacity} orders on it', {'used': used, 'capacity': capacity}), style: t.type.caption),
            ]),
          ),
          if (declared && used == 0) SecondaryButton(label: tr('Cancel'), compact: true, onPressed: _working == id ? null : () => _cancel(id)),
        ]),
      ),
    );
  }
}

/// _Point is a chosen place.
class _Point {
  /// Creates a point.
  const _Point(this.label, this.at);

  /// label is what the pilot reads.
  final String label;

  /// at is where it is.
  final LatLng at;
}

/// _PlanSheet plans one route: from, to, when, and how many orders fit.
class _PlanSheet extends ConsumerStatefulWidget {
  /// Creates the sheet.
  const _PlanSheet();

  @override
  ConsumerState<_PlanSheet> createState() => _PlanSheetState();
}

/// _PlanSheetState holds the choices.
class _PlanSheetState extends ConsumerState<_PlanSheet> {
  /// _from and _to are the ends of the route.
  _Point? _from, _to;

  /// _depart and _arrive are the times.
  DateTime? _depart, _arrive;

  /// _capacity is how many orders the pilot can carry on the way.
  int _capacity = 1;

  /// _working is true while saving.
  bool _working = false;

  /// _pick opens the place picker for one end.
  Future<void> _pick(bool start) async {
    final _Point? p = await showHlSheet<_Point>(context, builder: (BuildContext c) => _PlacePicker(title: start ? tr('Start from') : tr('Go to')));
    if (p != null && mounted) {
      setState(() => start ? _from = p : _to = p);
    }
  }

  /// _pickTime asks for a day and a time (within the next 7 days).
  Future<DateTime?> _pickTime(DateTime? after) async {
    final DateTime now = DateTime.now();
    final DateTime first = after ?? now;
    // The calendar opens on the earliest allowed day, so OK without tapping a day still works.
    final DateTime? day = await showDatePicker(
        context: context, initialDate: first, firstDate: DateTime(first.year, first.month, first.day), lastDate: now.add(const Duration(days: 7)));
    if (day == null || !mounted) {
      return null;
    }
    final TimeOfDay? time = await showTimePicker(context: context, initialTime: TimeOfDay.fromDateTime(first.add(const Duration(minutes: 30))));
    if (time == null) {
      return null;
    }
    return DateTime(day.year, day.month, day.day, time.hour, time.minute);
  }

  /// _save sends the route.
  Future<void> _save() async {
    final _Point? from = _from, to = _to;
    final DateTime? depart = _depart, arrive = _arrive;
    if (from == null || to == null || depart == null || arrive == null) {
      showHlToast(context, tr('Choose both places and both times first.'), error: true);
      return;
    }
    setState(() => _working = true);
    try {
      await ref.read(apiProvider).post('/v1/pilot/trips', body: <String, dynamic>{
        'from': <String, double>{'lat': from.at.latitude, 'lng': from.at.longitude},
        'to': <String, double>{'lat': to.at.latitude, 'lng': to.at.longitude},
        'depart_at': depart.toUtc().toIso8601String(),
        'arrive_by': arrive.toUtc().toIso8601String(),
        'capacity_orders': _capacity,
      });
      ref.invalidate(tripsProvider);
      if (mounted) {
        showHlToast(context, tr('Route saved. Orders on your way come to you first.'));
        Navigator.of(context).pop();
      }
    } on ApiError catch (e) {
      if (mounted) {
        showHlToast(context, e.message, error: true);
      }
    } finally {
      if (mounted) {
        setState(() => _working = false);
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    String when(DateTime? d) => d == null ? '' : '${formatDate(d)}, ${formatTime(d)}';
    return Padding(
      padding: EdgeInsets.fromLTRB(t.space.xl, t.space.xl, t.space.xl, t.space.xl + MediaQuery.viewInsetsOf(context).bottom),
      child: SingleChildScrollView(
        child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
          Text(tr('Plan a route'), style: t.type.title),
          SizedBox(height: t.space.md),
          SecondaryButton(key: const ValueKey<String>('route-from'), label: _from == null ? tr('Start from') : tr('From: {place}', {'place': _from!.label}), icon: FluentIcons.record_24_regular, onPressed: () => _pick(true)),
          SizedBox(height: t.space.sm),
          SecondaryButton(key: const ValueKey<String>('route-to'), label: _to == null ? tr('Go to') : tr('To: {place}', {'place': _to!.label}), icon: FluentIcons.location_24_filled, onPressed: () => _pick(false)),
          SizedBox(height: t.space.sm),
          SecondaryButton(
            label: _depart == null ? tr('Leave at') : tr('Leave at {time}', {'time': when(_depart)}),
            icon: FluentIcons.clock_24_regular,
            onPressed: () async {
              final DateTime? d = await _pickTime(null);
              if (d != null && mounted) {
                setState(() => _depart = d);
              }
            },
          ),
          SizedBox(height: t.space.sm),
          SecondaryButton(
            label: _arrive == null ? tr('Arrive by') : tr('Arrive by {time}', {'time': when(_arrive)}),
            icon: FluentIcons.flag_24_regular,
            onPressed: () async {
              final DateTime? d = await _pickTime(_depart);
              if (d != null && mounted) {
                setState(() => _arrive = d);
              }
            },
          ),
          SizedBox(height: t.space.md),
          Row(children: <Widget>[
            Expanded(child: Text(tr('Orders you can carry'), style: t.type.label)),
            HlIconButton(icon: FluentIcons.subtract_24_regular, label: tr('One order less'), filled: false, onPressed: _capacity <= 1 ? null : () => setState(() => _capacity--)),
            Padding(padding: EdgeInsets.symmetric(horizontal: t.space.sm), child: Text('$_capacity', style: t.type.title)),
            HlIconButton(icon: FluentIcons.add_24_regular, label: tr('One order more'), filled: false, onPressed: _capacity >= 10 ? null : () => setState(() => _capacity++)),
          ]),
          SizedBox(height: t.space.lg),
          PrimaryPill(label: tr('Save route'), icon: FluentIcons.checkmark_24_regular, phase: _working ? ButtonPhase.loading : ButtonPhase.idle, onPressed: _working ? null : _save),
        ]),
      ),
    );
  }
}

/// _PlacePicker chooses a place: where the pilot is now, a search result, or the pin on the map.
class _PlacePicker extends ConsumerStatefulWidget {
  /// Creates the picker.
  const _PlacePicker({required this.title});

  /// title says which end is being chosen.
  final String title;

  @override
  ConsumerState<_PlacePicker> createState() => _PlacePickerState();
}

/// _PlacePickerState holds the search and the map pin.
class _PlacePickerState extends ConsumerState<_PlacePicker> {
  /// _query is the search text.
  final TextEditingController _query = TextEditingController();

  /// _results are the search answers ({id, primary, secondary}).
  List<Map<String, dynamic>> _results = <Map<String, dynamic>>[];

  /// _style is the map style (null = no map).
  String? _style;

  /// _here is where the pilot is (the map opens there).
  LatLng? _here;

  /// _pin is the point under the map's pin.
  LatLng? _pin;

  /// _session groups one search for the maps company's billing.
  final String _session = newId();

  @override
  void initState() {
    super.initState();
    ref.read(locationSourceProvider).current().then((LocationFix? f) {
      if (mounted && f != null) {
        setState(() => _here = LatLng(f.lat, f.lng));
      }
    });
    ref.read(servicesProvider).mapStyle.style('light').then((String? s) {
      if (mounted && s != null) {
        setState(() => _style = s);
      }
    });
  }

  @override
  void dispose() {
    _query.dispose();
    super.dispose();
  }

  /// _search asks for places matching the text.
  Future<void> _search(String q) async {
    if (q.trim().length < 3) {
      return;
    }
    try {
      final List<Map<String, dynamic>> found = await ref.read(apiProvider).getList('/v1/geo/search', 'places', query: <String, Object?>{
        'q': q.trim(),
        'session': _session,
        if (_here != null) 'lat': _here!.latitude,
        if (_here != null) 'lng': _here!.longitude,
      });
      if (mounted) {
        setState(() => _results = found);
      }
    } on ApiError catch (e) {
      if (mounted) {
        showHlToast(context, e.message, error: true);
      }
    }
  }

  /// _choose reads a search result's point and returns it.
  Future<void> _choose(Map<String, dynamic> place) async {
    try {
      final Map<String, dynamic> out =
          await ref.read(apiProvider).get('/v1/geo/place/${Uri.encodeComponent(asString(place['id']))}', query: <String, Object?>{'session': _session});
      final LatLng? at = latLngOf(out['address']);
      if (at != null && mounted) {
        Navigator.of(context).pop(_Point(asString(place['primary']), at));
      }
    } on ApiError catch (e) {
      if (mounted) {
        showHlToast(context, e.message, error: true);
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    return Padding(
      padding: EdgeInsets.fromLTRB(t.space.xl, t.space.xl, t.space.xl, t.space.xl + MediaQuery.viewInsetsOf(context).bottom),
      child: SingleChildScrollView(
        child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
          Text(widget.title, style: t.type.title),
          SizedBox(height: t.space.md),
          if (_here != null)
            SecondaryButton(
              key: const ValueKey<String>('here'),
              label: tr('Where I am now'),
              icon: FluentIcons.my_location_24_regular,
              onPressed: () => Navigator.of(context).pop(_Point(tr('Where I am now'), _here!)),
            ),
          SizedBox(height: t.space.sm),
          HlField(controller: _query, hint: tr('Search a place'), onSubmitted: _search),
          for (final Map<String, dynamic> p in _results)
            ListTile(
              contentPadding: EdgeInsets.zero,
              leading: Icon(FluentIcons.location_24_regular, color: t.colors.ink2),
              title: Text(asString(p['primary']), style: t.type.label),
              subtitle: Text(asString(p['secondary']), style: t.type.caption),
              onTap: () => _choose(p),
            ),
          if (_style != null && _here != null) ...<Widget>[
            SizedBox(height: t.space.md),
            Text(tr('Or move the map under the pin'), style: t.type.caption),
            SizedBox(height: t.space.xs),
            ClipRRect(
              borderRadius: BorderRadius.circular(t.radius.lg),
              child: SizedBox(
                height: 240,
                child: HlMap(styleJson: _style!, center: _here!, onPinMoved: (LatLng p) => _pin = p, semanticLabel: tr('Map to choose a place')),
              ),
            ),
            SizedBox(height: t.space.sm),
            PrimaryPill(label: tr('Use this spot'), icon: FluentIcons.checkmark_24_regular, onPressed: () => Navigator.of(context).pop(_Point(tr('Pin on the map'), _pin ?? _here!))),
          ],
        ]),
      ),
    );
  }
}
