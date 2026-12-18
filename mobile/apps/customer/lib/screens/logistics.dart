// Logistics (mobility.md, scrap.md): send a parcel or move goods — pick-up, up to the server's
// number of stops on the way (each a drop or a pick-up, reordered with up/down), the drop, the
// vehicle as cards with what each can carry (from the server's pricing configuration), helpers for
// heavy vehicles, an honest contents line and the banned-goods confirmation, which is never
// pre-ticked. And scrap pickups, where money flows the other way: dealers with a verified scale,
// material chips (none chosen for you) and a rough weight giving "you may get ₹A–₹B" from the server,
// then the pickup pass: weighed lines with the scale photos, Approve or Ask to re-weigh (same
// weight), and "Did you receive ₹…?" with Yes or No (a dispute) side by side. The server prices
// everything.

import 'dart:async';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:hl_kit/hl_kit.dart';

import '../state.dart';
import '../ui/delivery_time.dart';
import '../ui/common.dart';
import '../ui/photos.dart';

/// vehicleIcon is a vehicle class's icon.
IconData vehicleIcon(String vehicle) => switch (vehicle) {
      'bicycle' => FluentIcons.vehicle_bicycle_24_regular,
      'bike' => FluentIcons.vehicle_motorcycle_24_regular,
      'three_wheeler' => FluentIcons.vehicle_cab_24_regular,
      _ => FluentIcons.vehicle_truck_profile_24_regular,
    };

/// weightChoicesG are the weight bands offered, in grams.
List<(int, String)> get weightChoicesG => <(int, String)>[
      (1000, tr('Up to 1 kg')),
      (5000, tr('Up to 5 kg')),
      (8000, tr('Up to 8 kg')),
      (20000, tr('Up to 20 kg')),
      (100000, tr('Up to 100 kg')),
      (500000, tr('Up to 500 kg')),
      (750000, tr('Up to 750 kg')),
    ];

/// kgWords is a capacity in grams as "Up to 500 kg".
String kgWords(int grams) => tr('Up to {kg} kg', {'kg': grams ~/ 1000});

/// _AddressPicker chooses one saved address.
class _AddressPicker extends StatelessWidget {
  /// Creates the picker.
  const _AddressPicker({required this.label, required this.addresses, required this.selected, required this.onSelected});

  /// label names the stop ("Pick up from"); empty = no heading.
  final String label;

  /// addresses are the saved addresses.
  final List<Map<String, dynamic>> addresses;

  /// selected is the chosen address id.
  final String? selected;

  /// onSelected chooses an address.
  final ValueChanged<String> onSelected;

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    return Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
      if (label.isNotEmpty) ...<Widget>[Text(label, style: t.type.heading), SizedBox(height: t.space.sm)],
      Wrap(spacing: t.space.sm, runSpacing: t.space.sm, children: <Widget>[
        for (final Map<String, dynamic> a in addresses)
          HlChip(
            label: '${placeLabel(asString(a['label'], 'Address'))} · ${asString(a['line2'], asString(a['line1']))}',
            selected: selected == asString(a['id']),
            onTap: () => onSelected(asString(a['id'])),
          ),
        HlChip(label: tr('New address'), icon: FluentIcons.add_24_regular, selected: false, onTap: () => context.push('/location')),
      ]),
    ]);
  }
}

/// _field is a plain rounded text input.
Widget _field(HlThemeData t, TextEditingController c, String hint, {TextInputType? keyboard, List<TextInputFormatter>? format, int max = 120, Key? key}) => Container(
      margin: EdgeInsets.only(top: t.space.sm),
      padding: EdgeInsets.symmetric(horizontal: t.space.lg),
      decoration: BoxDecoration(color: t.colors.surface, borderRadius: BorderRadius.circular(t.radius.md), border: Border.all(color: t.colors.hairline)),
      child: TextField(
        key: key,
        controller: c,
        keyboardType: keyboard,
        inputFormatters: format,
        maxLength: max,
        style: t.type.body,
        decoration: InputDecoration(border: InputBorder.none, hintText: hint, counterText: ''),
      ),
    );

/// _Stop is one stop between the pick-up and the final drop.
class _Stop {
  /// addressId is the saved address (null until chosen).
  String? addressId;

  /// kind is drop (hand over part) or pickup (collect more).
  String kind = 'drop';
}

/// ParcelScreen books a parcel (parcel) or a goods move (transport).
class ParcelScreen extends ConsumerStatefulWidget {
  /// Creates the page for [serviceKey].
  const ParcelScreen({super.key, required this.serviceKey});

  /// serviceKey is parcel or transport.
  final String serviceKey;

  @override
  ConsumerState<ParcelScreen> createState() => _ParcelScreenState();
}

/// _ParcelScreenState holds the form and the quote.
class _ParcelScreenState extends ConsumerState<ParcelScreen> {
  /// _clientOrderId is this booking's own id.
  final String _clientOrderId = newId();

  /// _attemptKey is the Idempotency-Key for the current quote.
  String _attemptKey = newId();

  /// _load is the saved addresses and the service's vehicles, stops and helpers.
  late Future<(List<Map<String, dynamic>>, Map<String, dynamic>)> _load = _fetch();

  /// _pickup and _drop are the chosen address ids.
  String? _pickup;

  /// _drop is the drop address id.
  String? _drop;

  /// _stops are the stops on the way, in order.
  final List<_Stop> _stops = <_Stop>[];

  /// _vehicle is the chosen vehicle (the smallest fitting one to start).
  String? _vehicle;

  /// _weightG is the chosen weight band.
  int _weightG = 1000;

  /// _helpers is how many helpers to load (heavy vehicles only).
  int _helpers = 0;

  /// _contents, _value and _receiver are typed by the sender.
  final TextEditingController _contents = TextEditingController();

  /// _value is the declared value in rupees.
  final TextEditingController _value = TextEditingController();

  /// _receiver is the receiver's name.
  final TextEditingController _receiver = TextEditingController();

  /// _banned is the sender's confirmation that nothing banned is inside (never pre-ticked).
  bool _banned = false;

  /// _method is how the sender pays.
  String? _method;

  /// _tier is the chosen tier.
  String? _tier;

  /// _quote is the server's bill.
  Map<String, dynamic>? _quote;

  /// _busy is true while booking.
  bool _busy = false;

  /// _options are the server's vehicles, stops and helpers (once loaded).
  Map<String, dynamic> _options = <String, dynamic>{};

  @override
  void dispose() {
    _contents.dispose();
    _value.dispose();
    _receiver.dispose();
    super.dispose();
  }

  /// _fetch reads the saved addresses and the options at the chosen place.
  Future<(List<Map<String, dynamic>>, Map<String, dynamic>)> _fetch() async {
    final HlApi api = ref.read(apiProvider);
    final String? place = ref.read(placeProvider)?.addressId;
    final List<Map<String, dynamic>> addresses = await api.getList('/v1/me/addresses', 'addresses');
    final Map<String, dynamic> options = place == null
        ? <String, dynamic>{}
        : await api.get('/v1/parcels/options', query: <String, Object?>{'service': widget.serviceKey, 'address_id': place});
    _options = options;
    final List<Map<String, dynamic>> vehicles = asMapList(options['vehicles']);
    if (_vehicle == null && vehicles.isNotEmpty) {
      _vehicle = asString(vehicles.first['vehicle']);
    }
    return (addresses, options);
  }

  /// _chosenVehicle is the chosen vehicle's options.
  Map<String, dynamic> get _chosenVehicle =>
      asMapList(_options['vehicles']).firstWhere((Map<String, dynamic> v) => asString(v['vehicle']) == _vehicle, orElse: () => <String, dynamic>{});

  /// _request is what the server prices.
  Map<String, dynamic> _request() => <String, dynamic>{
        'pickup_address_id': _pickup,
        'drop_address_id': _drop,
        'stops': <Map<String, dynamic>>[for (final _Stop s in _stops) <String, dynamic>{'address_id': s.addressId, 'kind': s.kind}],
        'vehicle': _vehicle,
        'weight_g': _weightG,
        'helpers': _helpers,
        'contents': _contents.text.trim(),
        'declared_value_paise': (int.tryParse(_value.text.trim()) ?? 0) * 100,
        'payer': 'sender',
        'tier': ?_tier,
        'payment_method': ?_method,
        'banned_goods_confirmed': _banned,
        'receiver_name': _receiver.text.trim(),
      };

  /// _ready is true when the server can price the request.
  bool get _ready =>
      _vehicle != null &&
      _pickup != null &&
      _drop != null &&
      _pickup != _drop &&
      _stops.every((_Stop s) => s.addressId != null) &&
      _contents.text.trim().isNotEmpty;

  /// _requote asks for the bill.
  Future<void> _requote() async {
    if (!_ready) {
      setState(() => _quote = null);
      return;
    }
    try {
      final Map<String, dynamic> out = await ref.read(apiProvider).post('/v1/parcels/quote', body: _request());
      if (mounted) {
        setState(() {
          _quote = out;
          _attemptKey = newId();
        });
      }
    } on ApiError catch (e) {
      if (mounted) {
        setState(() => _quote = null);
        showHlToast(context, e.message, error: true);
      }
    }
  }

  /// _book books the parcel.
  Future<void> _book() async {
    setState(() => _busy = true);
    try {
      final Map<String, dynamic> out = await ref.read(apiProvider).post('/v1/parcels',
          idempotencyKey: _attemptKey,
          body: <String, dynamic>{..._request(), 'client_order_id': _clientOrderId, 'expected_total_paise': asInt(asMap(_quote!['bill'])['total_paise'])});
      ref.invalidate(myOrdersProvider);
      if (mounted) {
        final String id = asString(out['order_id']);
        context.go(asString(out['status']) == 'payment_pending' ? '/pay/$id' : '/order/$id');
      }
    } on ApiError catch (e) {
      if (mounted) {
        showHlToast(context, e.message, error: true);
        if (e.code == 'price_changed') {
          await _requote();
        }
      }
    } finally {
      if (mounted) {
        setState(() => _busy = false);
      }
    }
  }

  /// _setVehicle chooses a vehicle; a weight it cannot carry and helpers it cannot take are lowered.
  void _setVehicle(Map<String, dynamic> v) {
    setState(() {
      _vehicle = asString(v['vehicle']);
      final int max = asInt(v['max_weight_g']);
      if (max > 0 && _weightG > max) {
        _weightG = weightChoicesG.where(((int, String) w) => w.$1 <= max).map(((int, String) w) => w.$1).fold(1000, (int a, int b) => b > a ? b : a);
      }
      if (!asBool(v['helpers_allowed'])) {
        _helpers = 0;
      }
    });
    _requote();
  }

  /// _moveStop moves stop [i] up (-1) or down (+1).
  void _moveStop(int i, int by) {
    final int j = i + by;
    if (j < 0 || j >= _stops.length) {
      return;
    }
    setState(() {
      final _Stop s = _stops.removeAt(i);
      _stops.insert(j, s);
    });
    _requote();
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final bool move = widget.serviceKey == 'transport';
    final Bill? bill = _quote == null ? null : Bill.fromJson(asMap(_quote!['bill']));
    final String? reason = !_ready
        ? tr('Add pick-up, drop and what is inside')
        : (!_banned ? tr('Confirm nothing banned is inside') : (bill == null ? tr('Working out the price…') : (_method == null ? tr('Choose how to pay') : null)));
    return PageFrame(
      title: move ? tr('Move goods') : tr('Send a parcel'),
      routeName: 'parcel',
      serviceKey: widget.serviceKey,
      tagline: move ? tr('Trucks and tempos for anything big') : tr('Picked up from your door, delivered across town'),
      bottom: PrimaryPill(
        label: bill == null ? tr('Book') : tr('Book · {amount}', {'amount': formatRupees(bill.totalPaise)}),
        phase: _busy ? ButtonPhase.loading : ButtonPhase.idle,
        disabledReason: reason,
        onPressed: reason != null || _busy ? null : _book,
      ),
      body: Loaded<(List<Map<String, dynamic>>, Map<String, dynamic>)>(
        future: _load,
        onRetry: () => setState(() { _load = _fetch(); }),
        builder: (BuildContext c, (List<Map<String, dynamic>>, Map<String, dynamic>) data) {
          final List<Map<String, dynamic>> addresses = data.$1;
          final List<Map<String, dynamic>> vehicles = asMapList(data.$2['vehicles']);
          final int maxStops = asInt(data.$2['max_stops']);
          final int maxHelpers = asInt(data.$2['max_helpers']);
          final int maxWeight = asInt(_chosenVehicle['max_weight_g']);
          return ListView(padding: EdgeInsets.fromLTRB(t.space.lg, 0, t.space.lg, t.space.xxl), children: <Widget>[
            SlotView(slotKey: 'slot:services:top_banner', slotContext: <String, dynamic>{'service_key': widget.serviceKey}, padding: EdgeInsets.only(bottom: t.space.md)),
            Center(child: MascotView(pose: move ? MascotPose.truckBooking : MascotPose.courierService, size: 120)),
            _AddressPicker(label: tr('Pick up from'), addresses: addresses, selected: _pickup, onSelected: (String id) {
              setState(() { _pickup = id; });
              _requote();
            }),
            for (int i = 0; i < _stops.length; i++) _stopCard(t, addresses, i),
            if (maxStops > _stops.length)
              Padding(
                padding: EdgeInsets.only(top: t.space.md),
                child: Align(
                  alignment: Alignment.centerLeft,
                  child: SecondaryButton(
                    key: const ValueKey<String>('add-stop'),
                    label: tr('Add a stop ({left} left)', {'left': maxStops - _stops.length}),
                    icon: FluentIcons.location_add_24_regular,
                    compact: true,
                    onPressed: () => setState(() {
                      _stops.add(_Stop());
                      _quote = null;
                    }),
                  ),
                ),
              ),
            SizedBox(height: t.space.lg),
            _AddressPicker(label: tr('Deliver to'), addresses: addresses, selected: _drop, onSelected: (String id) {
              setState(() => _drop = id);
              _requote();
            }),
            if (_pickup != null && _pickup == _drop)
              Text(tr('Pick-up and drop must be different.'), style: t.type.caption.copyWith(color: t.colors.danger)),
            SizedBox(height: t.space.lg),
            Text(tr('Vehicle'), style: t.type.heading),
            SizedBox(height: t.space.sm),
            Row(children: <Widget>[
              for (int i = 0; i < vehicles.length; i++) ...<Widget>[
                if (i > 0) SizedBox(width: t.space.sm),
                Expanded(child: _vehicleCard(t, vehicles[i])),
              ],
            ]),
            SizedBox(height: t.space.lg),
            Text(tr('Weight'), style: t.type.heading),
            SizedBox(height: t.space.sm),
            Wrap(spacing: t.space.sm, runSpacing: t.space.sm, children: <Widget>[
              for (final (int g, String label) in weightChoicesG.where(((int, String) w) => maxWeight == 0 || w.$1 <= maxWeight))
                HlChip(label: label, selected: _weightG == g, onTap: () {
                  setState(() => _weightG = g);
                  _requote();
                }),
            ]),
            if (asBool(_chosenVehicle['helpers_allowed']) && maxHelpers > 0) ...<Widget>[
              SizedBox(height: t.space.lg),
              Text(tr('Helpers to load'), style: t.type.heading),
              Text(tr('Each helper is paid on top. None is added for you.'), style: t.type.caption),
              SizedBox(height: t.space.sm),
              SegmentTabs(
                key: const ValueKey<String>('helpers'),
                labels: <String>[tr('None'), for (int h = 1; h <= maxHelpers; h++) '$h'],
                index: _helpers,
                onChanged: (int i) {
                  setState(() => _helpers = i);
                  _requote();
                },
              ),
            ],
            SizedBox(height: t.space.lg),
            Text(tr('Details'), style: t.type.heading),
            Focus(
              onFocusChange: (bool has) => has ? null : _requote(),
              child: Column(children: <Widget>[
                _field(t, _contents, tr('What is inside? (e.g. documents, a lamp)'), key: const ValueKey<String>('parcel-contents')),
                _field(t, _value, tr('Declared value in ₹ (optional)'), keyboard: TextInputType.number, format: <TextInputFormatter>[FilteringTextInputFormatter.digitsOnly], max: 7),
                _field(t, _receiver, tr('Receiver name (optional)'), max: 60),
              ]),
            ),
            SizedBox(height: t.space.md),
            CheckboxListTile.adaptive(
              key: const ValueKey<String>('banned-goods'),
              contentPadding: EdgeInsets.zero,
              value: _banned,
              onChanged: (bool? v) {
                setState(() => _banned = v ?? false);
                _requote();
              },
              title: Text(tr('Nothing banned is inside'), style: t.type.label),
              subtitle: Text(tr('No weapons, drugs, cash, gold, liquids that can spill, or anything illegal to carry.'), style: t.type.caption),
            ),
            if (_quote != null) ...<Widget>[
              SizedBox(height: t.space.lg),
              Text(tr('When'), style: t.type.heading),
              SizedBox(height: t.space.sm),
              DeliveryTimePicker(
                tiers: asMapList(_quote!['tiers']),
                chosen: _tier,
                priceKey: 'total_paise',
                priceIsTotal: true,
                onChosen: (String k) {
                  setState(() => _tier = k);
                  _requote();
                },
              ),
              SizedBox(height: t.space.lg),
              Text(tr('How to pay'), style: t.type.heading),
              SizedBox(height: t.space.sm),
              Wrap(spacing: t.space.sm, children: <Widget>[
                for (final Object? m in (_quote!['payment_methods'] as List<dynamic>? ?? <dynamic>[]))
                  if (asString(m) != 'razorpay')
                    HlChip(label: paymentWords(asString(m)), icon: paymentIcon(asString(m)), selected: _method == asString(m), onTap: () {
                      setState(() => _method = asString(m));
                      _requote();
                    }),
              ]),
              SizedBox(height: t.space.lg),
              BillCard(bill: bill!),
              SellerLine(seller: asString(_quote!['seller_name'], 'HyperLocall')),
              for (final Object? p in (_quote!['policy'] as List<dynamic>? ?? <dynamic>[]))
                Padding(padding: EdgeInsets.only(top: t.space.sm), child: Text(asString(p), style: t.type.caption)),
            ],
          ]);
        },
      ),
    );
  }

  /// _vehicleCard is one vehicle with what it can carry.
  Widget _vehicleCard(HlThemeData t, Map<String, dynamic> v) {
    final String key = asString(v['vehicle']);
    final bool chosen = _vehicle == key;
    return HlCard(
      key: ValueKey<String>('vehicle-$key'),
      colour: chosen ? t.colors.tint(t.colors.accent, 0.16) : t.colors.surface,
      onTap: () => _setVehicle(v),
      semanticLabel: '${vehicleWords(key)}, ${kgWords(asInt(v['max_weight_g']))}',
      child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
        IconBadge(icon: vehicleIcon(key), colour: chosen ? t.colors.accent : t.colors.ink2, size: 40),
        SizedBox(height: t.space.sm),
        Text(vehicleWords(key), style: t.type.label),
        Text(kgWords(asInt(v['max_weight_g'])), style: t.type.caption),
        if (asBool(v['helpers_allowed'])) Text(tr('Helpers available'), style: t.type.caption),
      ]),
    );
  }

  /// _stopCard is stop [i]: drop off or pick up, its address, and move or remove.
  Widget _stopCard(HlThemeData t, List<Map<String, dynamic>> addresses, int i) {
    final _Stop s = _stops[i];
    return Padding(
      padding: EdgeInsets.only(top: t.space.md),
      child: HlCard(
        key: ValueKey<String>('stop-$i'),
        child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
          Row(children: <Widget>[
            Icon(FluentIcons.more_vertical_24_regular, color: t.colors.ink2),
            Expanded(child: Text(tr('Stop {n}', {'n': i + 1}), style: t.type.heading)),
            HlIconButton(icon: FluentIcons.arrow_up_24_regular, label: tr('Move up'), onPressed: i == 0 ? null : () => _moveStop(i, -1)),
            HlIconButton(icon: FluentIcons.arrow_down_24_regular, label: tr('Move down'), onPressed: i == _stops.length - 1 ? null : () => _moveStop(i, 1)),
            HlIconButton(icon: FluentIcons.delete_24_regular, label: tr('Remove stop'), onPressed: () {
              setState(() => _stops.removeAt(i));
              _requote();
            }),
          ]),
          SizedBox(height: t.space.sm),
          SegmentTabs(
            labels: <String>[tr('Drop off part'), tr('Pick up more')],
            index: s.kind == 'pickup' ? 1 : 0,
            onChanged: (int k) {
              setState(() => s.kind = k == 1 ? 'pickup' : 'drop');
              _requote();
            },
          ),
          SizedBox(height: t.space.sm),
          _AddressPicker(label: '', addresses: addresses, selected: s.addressId, onSelected: (String id) {
            setState(() => s.addressId = id);
            _requote();
          }),
        ]),
      ),
    );
  }
}

/// weightBands are the rough scrap weights the customer may pick (the server's keys).
List<(String, String)> get weightBands => <(String, String)>[
      ('up_to_10', tr('Up to 10 kg')),
      ('10_25', tr('10–25 kg')),
      ('25_50', tr('25–50 kg')),
      ('50_100', tr('50–100 kg')),
      ('over_100', tr('Over 100 kg')),
    ];

/// rateWords is a rate card line's price, like "₹12/kg" or "₹500 each".
String rateWords(Map<String, dynamic> r) => asString(r['unit']) == 'kg'
    ? tr('{amount}/kg', {'amount': formatRupees(asInt(r['rate_paise']))})
    : tr('{amount} each', {'amount': formatRupees(asInt(r['rate_paise']))});

/// ScrapScreen books a scrap pickup from a dealer; the pickup is then followed on its pass.
class ScrapScreen extends ConsumerStatefulWidget {
  /// Creates the page.
  const ScrapScreen({super.key});

  @override
  ConsumerState<ScrapScreen> createState() => _ScrapScreenState();
}

/// _ScrapScreenState holds the form.
class _ScrapScreenState extends ConsumerState<ScrapScreen> {
  /// _clientOrderId is this pickup's own id.
  final String _clientOrderId = newId();

  /// _dealers is the dealers request.
  Future<List<Map<String, dynamic>>>? _dealers;

  /// _dealer is the chosen dealer.
  Map<String, dynamic>? _dealer;

  /// _materials are the chosen materials (none chosen for you).
  final Set<String> _materials = <String>{};

  /// _band is the chosen rough weight (none chosen for you).
  String? _band;

  /// _photos are optional photos of the scrap.
  List<String> _photos = <String>[];

  /// _uploading is true while a photo uploads.
  bool _uploading = false;

  /// _estimate is the server's "you may get" range for the choices.
  Map<String, dynamic>? _estimate;

  /// _day and _hour are the chosen pickup time.
  DateTime _day = DateUtils.dateOnly(DateTime.now().add(const Duration(days: 1)));

  /// _hour is the chosen start hour.
  int? _hour;

  /// _note is anything else the customer wants to say ("an old fridge on the 2nd floor").
  final TextEditingController _note = TextEditingController();

  /// _vpa is the UPI ID for the payout (only when UPI is chosen).
  final TextEditingController _vpa = TextEditingController();

  /// _payout is cash or upi.
  String _payout = 'cash';

  /// _busy is true while booking.
  bool _busy = false;

  @override
  void initState() {
    super.initState();
    _dealers = _loadDealers();
  }

  @override
  void dispose() {
    _note.dispose();
    _vpa.dispose();
    super.dispose();
  }

  /// _loadDealers lists dealers who pick up from the chosen address.
  Future<List<Map<String, dynamic>>> _loadDealers() async {
    final String? address = ref.read(placeProvider)?.addressId;
    if (address == null) {
      return <Map<String, dynamic>>[];
    }
    return ref.read(apiProvider).getList('/v1/scrap/dealers', 'dealers', query: <String, Object?>{'address_id': address});
  }

  /// _reestimate asks the server for the "you may get" range.
  Future<void> _reestimate() async {
    setState(() => _estimate = null);
    if (_dealer == null || _materials.isEmpty) {
      return;
    }
    try {
      final Map<String, dynamic> out = await ref.read(apiProvider).post('/v1/scrap/estimate', body: <String, dynamic>{
        'store_id': asString(_dealer!['store_id']),
        'address_id': ref.read(placeProvider)?.addressId,
        'materials': _materials.toList(),
        'weight_band': _band ?? '',
      });
      if (mounted) {
        setState(() => _estimate = out);
      }
    } on ApiError {
      // The range is a help only; booking does not depend on it.
    }
  }

  /// _book books the pickup and opens its pass.
  Future<void> _book() async {
    final DateTime start = DateTime(_day.year, _day.month, _day.day, _hour!);
    setState(() => _busy = true);
    try {
      final Map<String, dynamic> out = await ref.read(apiProvider).post('/v1/scrap/pickups', idempotencyKey: _clientOrderId, body: <String, dynamic>{
        'store_id': asString(_dealer!['store_id']),
        'address_id': ref.read(placeProvider)?.addressId,
        'slot_start': start.toUtc().toIso8601String(),
        'materials': _materials.toList(),
        'weight_band': _band ?? '',
        'photo_ids': _photos,
        'estimate': _note.text.trim(),
        'payout_method': _payout,
        if (_payout == 'upi') 'payout_vpa': _vpa.text.trim(),
        'client_order_id': _clientOrderId,
      });
      ref.invalidate(myOrdersProvider);
      if (mounted) {
        context.go('/scrap/pickup/${asString(out['order_id'])}');
      }
    } on ApiError catch (e) {
      if (mounted) {
        showHlToast(context, e.message, error: true);
      }
    } finally {
      if (mounted) {
        setState(() => _busy = false);
      }
    }
  }

  /// _rateCard shows a dealer's full rate card.
  void _rateCard(Map<String, dynamic> d) {
    showHlSheet<void>(
      context,
      builder: (BuildContext sheet) {
        final HlThemeData t = sheet.hl;
        return ListView(shrinkWrap: true, padding: EdgeInsets.all(t.space.lg), children: <Widget>[
          Text(tr('{name}\'s rates', {'name': asString(d['name'])}), style: t.type.title),
          SizedBox(height: t.space.md),
          for (final Map<String, dynamic> r in asMapList(d['rates']))
            Padding(
              padding: EdgeInsets.only(bottom: t.space.sm),
              child: Row(children: <Widget>[
                Expanded(child: Text(asString(r['name']), style: t.type.body)),
                Text(rateWords(r), style: t.type.label),
              ]),
            ),
          Text(tr('You get these rates even if the dealer changes them after you book.'), style: t.type.caption),
        ]);
      },
    );
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final bool vpaOk = _payout == 'cash' || RegExp(r'^[a-zA-Z0-9._-]{2,256}@[a-zA-Z]{2,64}$').hasMatch(_vpa.text.trim());
    final String? reason = _dealer == null
        ? tr('Choose a dealer')
        : (_materials.isEmpty
            ? tr('Choose what you have')
            : (_hour == null ? tr('Choose a time') : (!vpaOk ? tr('Check the UPI ID') : (_uploading ? tr('Uploading…') : null))));
    final String ewaste = HlStrings.current.textByKey('scrap.ewaste_notice', '');
    final bool hasEwaste = _materials.any((String m) => m.contains('e_waste') || m.contains('ewaste') || m.contains('electronic'));
    return PageFrame(
      title: tr('Sell scrap'),
      routeName: 'scrap',
      serviceKey: 'scrap',
      tagline: tr('Weighed at your door, paid on the spot'),
      bottom: PrimaryPill(label: tr('Book pickup'), phase: _busy ? ButtonPhase.loading : ButtonPhase.idle, disabledReason: reason, onPressed: reason != null || _busy ? null : _book),
      body: Loaded<List<Map<String, dynamic>>>(
        future: _dealers,
        onRetry: () => setState(() { _dealers = _loadDealers(); }),
        builder: (BuildContext c, List<Map<String, dynamic>> dealers) {
          if (dealers.isEmpty) {
            return Center(child: StateMessage(lottieKey: 'cust.browse.no_stores_nearby', title: tr('No scrap dealer picks up here yet.')));
          }
          final List<Map<String, dynamic>> rates = asMapList(_dealer?['rates']);
          return ListView(padding: EdgeInsets.fromLTRB(t.space.lg, 0, t.space.lg, t.space.xxl), children: <Widget>[
            SlotView(slotKey: 'slot:services:top_banner', slotContext: const <String, dynamic>{'service_key': 'scrap'}, padding: EdgeInsets.only(bottom: t.space.md)),
            const Center(child: HlLottie(catalogueKey: 'cust.tab.scrap', size: 120)),
            Text(tr('Dealers and their rates'), style: t.type.heading),
            for (final Map<String, dynamic> d in dealers) _dealerCard(t, d),
            if (_dealer != null) ...<Widget>[
              SizedBox(height: t.space.lg),
              Text(tr('What you have'), style: t.type.heading),
              SizedBox(height: t.space.sm),
              Wrap(spacing: t.space.sm, runSpacing: t.space.sm, children: <Widget>[
                for (final Map<String, dynamic> r in rates)
                  HlChip(
                    label: '${asString(r['name'])} · ${rateWords(r)}',
                    selected: _materials.contains(asString(r['material'])),
                    onTap: () {
                      setState(() {
                        final String m = asString(r['material']);
                        _materials.contains(m) ? _materials.remove(m) : _materials.add(m);
                      });
                      _reestimate();
                    },
                  ),
              ]),
              if (hasEwaste && ewaste.isNotEmpty)
                Padding(
                  padding: EdgeInsets.only(top: t.space.sm),
                  // The e-waste wording comes only from the admin's text (Lawyer), never from the app.
                  child: HlCard(key: const ValueKey<String>('ewaste-notice'), colour: t.colors.tint(t.colors.warning, 0.14), child: Text(ewaste, style: t.type.caption)),
                ),
              SizedBox(height: t.space.lg),
              Text(tr('Rough weight'), style: t.type.heading),
              SizedBox(height: t.space.sm),
              Wrap(spacing: t.space.sm, runSpacing: t.space.sm, children: <Widget>[
                for (final (String key, String label) in weightBands)
                  HlChip(label: label, selected: _band == key, onTap: () {
                    setState(() => _band = _band == key ? null : key);
                    _reestimate();
                  }),
              ]),
              if (asInt(_estimate?['max_paise']) > 0) ...<Widget>[
                SizedBox(height: t.space.md),
                HlCard(
                  key: const ValueKey<String>('scrap-estimate'),
                  colour: t.colors.tint(t.colors.success, 0.12),
                  child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
                    Text(tr('You may get {low}–{high}', {'low': formatRupees(asInt(_estimate!['min_paise'])), 'high': formatRupees(asInt(_estimate!['max_paise']))}),
                        style: t.type.heading),
                    Text(tr('An estimate, not a promise. The scale at your door decides.'), style: t.type.caption),
                  ]),
                ),
              ],
              SizedBox(height: t.space.lg),
              Text(tr('Photos (optional)'), style: t.type.heading),
              SizedBox(height: t.space.sm),
              PhotoAttachments(ids: _photos, busy: _uploading, onBusy: (bool b) => setState(() => _uploading = b), onChanged: (List<String> ids) => setState(() => _photos = ids)),
              _field(t, _note, tr('Anything else? (e.g. an old fridge on the 2nd floor)'), max: 300),
            ],
            SizedBox(height: t.space.lg),
            Text(tr('When'), style: t.type.heading),
            SizedBox(height: t.space.sm),
            DateStrip(start: DateUtils.dateOnly(DateTime.now()), days: 7, selected: _day, onSelected: (DateTime d) => setState(() {
                  _day = d;
                  _hour = null;
                })),
            SizedBox(height: t.space.sm),
            Wrap(spacing: t.space.sm, runSpacing: t.space.sm, children: <Widget>[
              for (int h = 9; h <= 18; h += 3)
                if (DateTime(_day.year, _day.month, _day.day, h).isAfter(DateTime.now().add(const Duration(hours: 1))))
                  HlChip(label: '${formatTime(DateTime(2000, 1, 1, h))}–${formatTime(DateTime(2000, 1, 1, h + 3))}', selected: _hour == h, onTap: () => setState(() => _hour = h)),
            ]),
            SizedBox(height: t.space.lg),
            Text(tr('How the dealer pays you'), style: t.type.heading),
            SizedBox(height: t.space.sm),
            SegmentTabs(labels: <String>[tr('Cash'), 'UPI'], index: _payout == 'cash' ? 0 : 1, onChanged: (int i) => setState(() => _payout = i == 0 ? 'cash' : 'upi')),
            if (_payout == 'upi') _field(t, _vpa, tr('Your UPI ID (name@bank)'), max: 100),
            SizedBox(height: t.space.sm),
            Text(tr('The dealer weighs at your door. You approve the bill before anything is final.'), style: t.type.caption),
          ]);
        },
      ),
    );
  }

  /// _dealerCard is one dealer: the verified scale, the top rates, and the full rate card.
  Widget _dealerCard(HlThemeData t, Map<String, dynamic> d) {
    final List<Map<String, dynamic>> rates = asMapList(d['rates']);
    final bool chosen = asString(d['store_id']) == asString(_dealer?['store_id']);
    final String until = asString(d['scale_verified_until']);
    return Padding(
      padding: EdgeInsets.only(top: t.space.sm),
      child: HlCard(
        colour: chosen ? t.colors.tint(t.colors.success, 0.14) : t.colors.surface,
        onTap: () {
          setState(() {
            _dealer = d;
            _materials.clear();
            _estimate = null;
          });
        },
        semanticLabel: asString(d['name']),
        child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
          Row(children: <Widget>[
            Expanded(child: Text(asString(d['name']), style: t.type.label)),
            if (asInt(d['rating_x100']) > 0) ...<Widget>[
              Icon(FluentIcons.star_24_filled, size: 16, color: t.colors.accent),
              Text(formatRating(asInt(d['rating_x100'])), style: t.type.label),
            ],
          ]),
          SellerLine(seller: asString(d['seller_name'])),
          if (asBool(d['scale_verified'])) ...<Widget>[
            SizedBox(height: t.space.xs),
            StatusPill(text: tr('Weighing scale verified (Legal Metrology)'), colour: t.colors.success, icon: FluentIcons.scales_24_regular),
            if (until.isNotEmpty && parseTime(until) != null)
              Text(tr('Certificate valid till {date}', {'date': formatDate(parseTime(until)!)}), style: t.type.caption),
          ],
          if (asBool(d['ewaste_authorised'])) ...<Widget>[
            SizedBox(height: t.space.xs),
            StatusPill(text: tr('Authorised e-waste recycler'), colour: t.colors.success, icon: FluentIcons.bin_recycle_24_regular),
          ],
          SizedBox(height: t.space.xs),
          Wrap(spacing: t.space.md, children: <Widget>[
            for (final Map<String, dynamic> r in rates.take(3)) Text('${asString(r['name'])} ${rateWords(r)}', style: t.type.caption),
          ]),
          if (rates.length > 3)
            TextButton(
              onPressed: () => _rateCard(d),
              child: Text(tr('All {count} rates', {'count': rates.length}), style: t.type.label.copyWith(color: t.colors.link)),
            ),
        ]),
      ),
    );
  }
}

/// ScrapPickupScreen is a booked scrap pickup's pass: the dealer and slot, the start code, the steps,
/// the weighed bill to approve or have weighed again, and confirming the money arrived (or not).
class ScrapPickupScreen extends ConsumerStatefulWidget {
  /// Creates the pass.
  const ScrapPickupScreen({super.key, required this.pickupId});

  /// pickupId is the pickup's order id.
  final String pickupId;

  @override
  ConsumerState<ScrapPickupScreen> createState() => _ScrapPickupScreenState();
}

/// _ScrapPickupScreenState loads the pickup and follows it live.
class _ScrapPickupScreenState extends ConsumerState<ScrapPickupScreen> {
  /// _load is the request.
  late Future<Map<String, dynamic>> _load = _fetch();

  /// _live re-reads the pickup when the dealer weighs or pays.
  StreamSubscription<LiveEvent>? _live;

  /// _shownWeighing is the weighing already put in front of the customer in a sheet.
  String _shownWeighing = '';

  /// _path is the pickup on the server.
  String get _path => '/v1/scrap/pickups/${Uri.encodeComponent(widget.pickupId)}';

  @override
  void initState() {
    super.initState();
    _live = ref.read(servicesProvider).stream.watch('order:${widget.pickupId}').listen((_) => _reload());
  }

  @override
  void dispose() {
    _live?.cancel();
    super.dispose();
  }

  /// _fetch reads the pickup.
  Future<Map<String, dynamic>> _fetch() async => asMap((await ref.read(apiProvider).get(_path))['pickup']);

  /// _reload reads it again.
  void _reload() {
    if (mounted) {
      setState(() { _load = _fetch(); });
    }
  }

  /// _act approves, asks to re-weigh, turns the sale down, or confirms the money arrived.
  Future<void> _act(String action, Map<String, dynamic> body) async {
    try {
      await ref.read(apiProvider).post('$_path/$action', body: body);
      _reload();
    } on ApiError catch (e) {
      if (mounted) {
        showHlToast(context, e.message, error: true);
      }
    }
  }

  /// _doNotSell turns the weighed price down after a plain question (free of charge).
  Future<void> _doNotSell() async {
    final bool? yes = await showDialog<bool>(
      context: context,
      builder: (BuildContext c) => AlertDialog(
        title: Text(tr('Not sell this time?')),
        content: Text(tr('The pickup is cancelled, free of charge. The dealer keeps nothing.')),
        actions: <Widget>[
          TextButton(onPressed: () => Navigator.of(c).pop(false), child: Text(tr('Go back'))),
          TextButton(onPressed: () => Navigator.of(c).pop(true), child: Text(tr('Do not sell'))),
        ],
      ),
    );
    if (yes == true) {
      await _act('approve', <String, dynamic>{'approve': false});
    }
  }

  /// _dispute asks what went wrong and raises the dispute.
  Future<void> _dispute() async {
    final bool? sent = await showHlSheet<bool>(context, builder: (BuildContext c) => _DisputeSheet(path: '$_path/dispute'));
    if (sent == true) {
      _reload();
    }
  }

  /// _askWeighing puts a new weighing in front of the customer once, in a sheet.
  void _askWeighing(Map<String, dynamic> p) {
    final String at = asString(p['weighed_at']);
    if (at.isEmpty || at == _shownWeighing) {
      return;
    }
    _shownWeighing = at;
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (!mounted) {
        return;
      }
      showHlSheet<void>(
        context,
        builder: (BuildContext sheet) {
          final HlThemeData t = sheet.hl;
          return SingleChildScrollView(
            padding: EdgeInsets.all(t.space.lg),
            child: _weighing(t, p, done: () => Navigator.of(sheet).pop()),
          );
        },
      );
    });
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    return PageFrame(
      title: tr('Scrap pickup'),
      routeName: 'scrap_pickup',
      body: Loaded<Map<String, dynamic>>(
        future: _load,
        onRetry: _reload,
        builder: (BuildContext c, Map<String, dynamic> p) {
          final String status = asString(p['status']);
          final bool weighed = parseTime(p['weighed_at']) != null;
          final bool approved = parseTime(p['approved_at']) != null;
          final bool paid = parseTime(p['paid_at']) != null;
          final bool received = parseTime(p['received_at']) != null;
          final bool disputed = parseTime(p['disputed_at']) != null;
          final bool reweigh = parseTime(p['reweigh_asked_at']) != null;
          final bool live = status == 'started';
          final DateTime? slot = parseTime(p['slot_start']);
          final Map<String, String> names = <String, String>{
            for (final Map<String, dynamic> r in asMapList(p['rates'])) asString(r['material']): asString(r['name']),
          };
          final List<String> materials = (p['materials'] as List<dynamic>? ?? <dynamic>[]).map((Object? e) => names[asString(e)] ?? asString(e)).toList();
          if (live && weighed && !approved) {
            _askWeighing(p);
          }
          return RefreshIndicator(
            onRefresh: () async => _reload(),
            child: ListView(padding: EdgeInsets.fromLTRB(t.space.lg, 0, t.space.lg, t.space.xxl), children: <Widget>[
              HlCard(
                colour: t.colors.surface,
                child: Row(children: <Widget>[
                  if (slot != null) ...<Widget>[
                    Column(children: <Widget>[
                      Text('${slot.day}', style: t.type.display.copyWith(color: t.colors.ink)),
                      Text(formatDate(slot).split(' ').first, style: t.type.caption.copyWith(color: t.colors.ink.withValues(alpha: 0.7))),
                    ]),
                    SizedBox(width: t.space.lg),
                  ],
                  Expanded(
                    child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
                      Text(statusWords(status), style: t.type.title.copyWith(color: t.colors.ink)),
                      Text(asString(p['store_name']), style: t.type.body.copyWith(color: t.colors.ink)),
                      if (slot != null) Text(formatTime(slot), style: t.type.caption.copyWith(color: t.colors.ink.withValues(alpha: 0.7))),
                      Text(tr('Pickup #{p}', {'p': asString(p['code'])}), style: t.type.caption.copyWith(color: t.colors.ink.withValues(alpha: 0.7))),
                    ]),
                  ),
                  HlLottie(catalogueKey: paid ? 'cust.scrap.paid' : 'cust.scrap.weighing', size: 72),
                ]),
              ),
              if (asString(p['start_code']).isNotEmpty) ...<Widget>[
                SizedBox(height: t.space.lg),
                Text(tr('Start code — share when the dealer arrives'), style: t.type.label),
                SizedBox(height: t.space.xs),
                RevealStrip(code: asString(p['start_code']), ink: t.colors.ink),
              ],
              SizedBox(height: t.space.lg),
              StepLine(steps: <StepItem>[
                StepItem(title: tr('Booked'), state: StepPhase.done),
                StepItem(title: tr('On the way'), state: live ? StepPhase.done : (status == 'accepted' ? StepPhase.current : StepPhase.future)),
                StepItem(title: tr('Weighing'), state: approved ? StepPhase.done : (live ? StepPhase.current : StepPhase.future)),
                StepItem(title: tr('Dealer paid'), state: paid ? StepPhase.done : (approved ? StepPhase.current : StepPhase.future)),
                StepItem(title: tr('You received it'), state: received ? StepPhase.done : (paid ? StepPhase.current : StepPhase.future)),
              ]),
              if (materials.isNotEmpty || asInt(p['estimate_max_paise']) > 0) ...<Widget>[
                SizedBox(height: t.space.md),
                Text(tr('You said: {what}', {'what': materials.join(', ')}), style: t.type.caption),
                if (asInt(p['estimate_max_paise']) > 0)
                  Text(tr('Estimate when booking: {low}–{high}', {'low': formatRupees(asInt(p['estimate_min_paise'])), 'high': formatRupees(asInt(p['estimate_max_paise']))}),
                      style: t.type.caption),
              ],
              if (live && reweigh && !weighed) ...<Widget>[
                SizedBox(height: t.space.lg),
                HlCard(
                  key: const ValueKey<String>('reweigh-asked'),
                  colour: t.colors.tint(t.colors.warning, 0.12),
                  child: Text(tr('You asked the dealer to weigh again. The new weights and scale photos will show here.'), style: t.type.label),
                ),
              ],
              if (weighed) ...<Widget>[
                SizedBox(height: t.space.lg),
                _weighing(t, p, actions: live && !approved),
              ],
              if (live && paid && !received && !disputed) ...<Widget>[
                SizedBox(height: t.space.lg),
                HlCard(
                  key: const ValueKey<String>('money-received'),
                  colour: t.colors.tint(t.colors.accent, 0.1),
                  child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
                    Text(tr('Did you receive {amount}?', {'amount': formatRupees(asInt(p['value_paise']))}), style: t.type.heading),
                    Text(asString(p['payout_method']) == 'upi' ? tr('The dealer says they paid to {to}.', {'to': asString(p['payout_to'])}) : tr('The dealer says they paid you in cash.'),
                        style: t.type.caption),
                    SizedBox(height: t.space.md),
                    Row(children: <Widget>[
                      Expanded(child: SecondaryButton(label: tr('No, raise dispute'), icon: FluentIcons.flag_24_regular, compact: true, onPressed: _dispute)),
                      SizedBox(width: t.space.sm),
                      Expanded(
                        child: SecondaryButton(
                          label: tr('Yes, received'),
                          icon: FluentIcons.checkmark_24_regular,
                          compact: true,
                          onPressed: () => _act('received', <String, dynamic>{}),
                        ),
                      ),
                    ]),
                  ]),
                ),
              ],
              if (disputed && !received) ...<Widget>[
                SizedBox(height: t.space.lg),
                HlCard(
                  key: const ValueKey<String>('scrap-disputed'),
                  colour: t.colors.tint(t.colors.warning, 0.12),
                  child: Text(tr('You said the money did not arrive. Our support team is checking with the dealer and will call you.'), style: t.type.label),
                ),
              ],
              if (received) ...<Widget>[
                SizedBox(height: t.space.lg),
                HlCard(
                  colour: t.colors.tint(t.colors.success, 0.12),
                  child: Text(tr('Done. You received {amount}. Thank you for recycling.', {'amount': formatRupees(asInt(p['value_paise']))}), style: t.type.label),
                ),
              ],
            ]),
          );
        },
      ),
    );
  }

  /// _weighing is the weighed bill: each material as kg × rate = amount with its scale photo, and
  /// "You get". With [actions], Ask to re-weigh and Approve (same size and style) and a plain
  /// "Do not sell" link. [done] closes a sheet first.
  Widget _weighing(HlThemeData t, Map<String, dynamic> p, {bool actions = true, VoidCallback? done}) {
    void then(VoidCallback f) {
      done?.call();
      f();
    }

    return HlCard(
      key: const ValueKey<String>('scrap-weighing'),
      child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
        Text(tr('Weighed at your door'), style: t.type.heading),
        SizedBox(height: t.space.sm),
        for (final Map<String, dynamic> l in asMapList(p['lines']))
          Padding(
            padding: EdgeInsets.only(bottom: t.space.sm),
            child: Row(children: <Widget>[
              if (asString(l['scale_photo_id']).isNotEmpty) ...<Widget>[
                ApiPhoto(
                  path: '$_path/photos/${Uri.encodeComponent(asString(l['scale_photo_id']))}',
                  label: tr('Scale photo for {name}', {'name': asString(l['name'])}),
                  size: 56,
                ),
                SizedBox(width: t.space.sm),
              ],
              Expanded(
                child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
                  Text(asString(l['name']), style: t.type.label),
                  Text(
                    asString(l['unit']) == 'kg'
                        ? tr('{kg} kg × {rate}', {'kg': (asInt(l['quantity']) / 1000).toStringAsFixed(1), 'rate': rateWords(l)})
                        : tr('{count} × {rate}', {'count': asInt(l['quantity']), 'rate': rateWords(l)}),
                    style: t.type.caption,
                  ),
                ]),
              ),
              Text(formatRupees(asInt(l['amount_paise'])), style: t.type.label),
            ]),
          ),
        Divider(color: t.colors.hairline),
        Row(children: <Widget>[
          Expanded(child: Text(tr('You get'), style: t.type.heading)),
          Text(formatRupees(asInt(p['value_paise'])), style: t.type.price),
        ]),
        if (actions) ...<Widget>[
          SizedBox(height: t.space.md),
          Row(children: <Widget>[
            Expanded(
              child: SecondaryButton(
                label: tr('Ask to re-weigh'),
                icon: FluentIcons.scales_24_regular,
                compact: true,
                onPressed: () => then(() => _act('approve', <String, dynamic>{'approve': false, 'reweigh': true})),
              ),
            ),
            SizedBox(width: t.space.sm),
            Expanded(
              child: SecondaryButton(
                label: tr('Approve'),
                icon: FluentIcons.checkmark_24_regular,
                compact: true,
                onPressed: () => then(() => _act('approve', <String, dynamic>{'approve': true})),
              ),
            ),
          ]),
          Align(
            alignment: Alignment.centerLeft,
            child: TextButton(onPressed: () => then(_doNotSell), child: Text(tr('Do not sell'), style: t.type.label.copyWith(color: t.colors.link))),
          ),
        ],
      ]),
    );
  }
}

/// _DisputeSheet asks what went wrong with the payment (and optional photos) and sends it.
class _DisputeSheet extends ConsumerStatefulWidget {
  /// Creates the sheet for the dispute [path].
  const _DisputeSheet({required this.path});

  /// path is the pickup's dispute endpoint.
  final String path;

  @override
  ConsumerState<_DisputeSheet> createState() => _DisputeSheetState();
}

/// _DisputeSheetState holds the note and photos.
class _DisputeSheetState extends ConsumerState<_DisputeSheet> {
  /// _note is what went wrong.
  final TextEditingController _note = TextEditingController();

  /// _photos are the attached photos.
  List<String> _photos = <String>[];

  /// _uploading is true while a photo uploads.
  bool _uploading = false;

  /// _busy is true while sending.
  bool _busy = false;

  @override
  void dispose() {
    _note.dispose();
    super.dispose();
  }

  /// _send raises the dispute.
  Future<void> _send() async {
    setState(() => _busy = true);
    try {
      await ref.read(apiProvider).post(widget.path, body: <String, dynamic>{'note': _note.text.trim(), 'photo_ids': _photos});
      if (mounted) {
        Navigator.of(context).pop(true);
      }
    } on ApiError catch (e) {
      if (mounted) {
        showHlToast(context, e.message, error: true);
        setState(() => _busy = false);
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final bool ready = _note.text.trim().length >= 3 && !_uploading;
    return Padding(
      padding: EdgeInsets.fromLTRB(t.space.lg, t.space.md, t.space.lg, t.space.lg + MediaQuery.viewInsetsOf(context).bottom),
      child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
        Text(tr('The money did not arrive'), style: t.type.title),
        Text(tr('Our support team checks with the dealer. Nothing is marked as received meanwhile.'), style: t.type.caption),
        SizedBox(height: t.space.md),
        TextField(
          key: const ValueKey<String>('dispute-note'),
          controller: _note,
          maxLength: 500,
          maxLines: 3,
          onChanged: (_) => setState(() {}),
          decoration: InputDecoration(labelText: tr('What went wrong?')),
        ),
        PhotoAttachments(ids: _photos, busy: _uploading, onBusy: (bool b) => setState(() => _uploading = b), onChanged: (List<String> ids) => setState(() => _photos = ids)),
        SizedBox(height: t.space.lg),
        PrimaryPill(
          label: tr('Raise dispute'),
          phase: _busy ? ButtonPhase.loading : ButtonPhase.idle,
          disabledReason: ready ? null : tr('Say what went wrong'),
          onPressed: ready && !_busy ? _send : null,
        ),
      ]),
    );
  }
}

/// ParcelCodes is the sender's codes on a live parcel or move (GET /v1/parcels/{id}): the pick-up
/// code for the rider, one code per stop for the person there, the receiver's code to share, and the
/// return code when the parcel is coming back. Codes the server no longer sends are not shown.
class ParcelCodes extends ConsumerStatefulWidget {
  /// Creates the card for [orderId].
  const ParcelCodes({super.key, required this.orderId});

  /// orderId is the parcel's order.
  final String orderId;

  @override
  ConsumerState<ParcelCodes> createState() => _ParcelCodesState();
}

/// _ParcelCodesState loads the parcel once (the order page reloads itself on changes).
class _ParcelCodesState extends ConsumerState<ParcelCodes> {
  /// _load is the request.
  late final Future<Map<String, dynamic>> _load =
      ref.read(apiProvider).get('/v1/parcels/${Uri.encodeComponent(widget.orderId)}').then((Map<String, dynamic> out) => asMap(out['parcel']));

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    return FutureBuilder<Map<String, dynamic>>(
      future: _load,
      builder: (BuildContext c, AsyncSnapshot<Map<String, dynamic>> s) {
        final Map<String, dynamic>? p = s.data;
        if (p == null) {
          return const SizedBox.shrink();
        }
        final List<Widget> rows = <Widget>[
          if (asString(p['pickup_code']).isNotEmpty) _code(t, tr('Pick-up code — give it to the rider'), asString(p['pickup_code'])),
          for (final Map<String, dynamic> st in asMapList(p['stops']))
            if (asString(st['code']).isNotEmpty)
              _code(
                t,
                asString(st['kind']) == 'pickup'
                    ? tr('Stop {n}: pick-up code for {place}', {'n': asInt(st['seq']), 'place': asString(st['line1'])})
                    : tr('Stop {n}: drop code for {place}', {'n': asInt(st['seq']), 'place': asString(st['line1'])}),
                asString(st['code']),
              ),
          if (asString(p['delivery_code']).isNotEmpty) _code(t, tr('Receiver\'s code — share it with them'), asString(p['delivery_code'])),
          if (asString(p['rto_code']).isNotEmpty) _code(t, tr('Return code — give it when the parcel comes back'), asString(p['rto_code'])),
        ];
        if (rows.isEmpty) {
          return const SizedBox.shrink();
        }
        return Padding(
          key: const ValueKey<String>('parcel-codes'),
          padding: EdgeInsets.only(top: t.space.lg),
          child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: rows),
        );
      },
    );
  }

  /// _code is one labelled code, hidden until tapped.
  Widget _code(HlThemeData t, String label, String code) => Padding(
        padding: EdgeInsets.only(bottom: t.space.md),
        child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
          Text(label, style: t.type.label),
          SizedBox(height: t.space.xs),
          RevealStrip(code: code, ink: t.colors.ink),
        ]),
      );
}
