// Booked services (Grooming, Repairs, Pet Care, Legal & Docs; Community has its own page) —
// booking.md. The flow: at home or at their place, a professional (card with "View profile" and
// "Book now"), their services (extras optional, nothing ticked for you), for Pet Care which pet, an
// optional named professional, a day and a free time, the server's bill, and book (Idempotency-Key +
// client order id + the total shown). The pass shows the start code, a real countdown, extras the
// professional proposes (Approve and Decline weigh the same), the before/after photos, paying at the
// door and the guarantee with a way to claim it.

import 'dart:async';
import 'dart:convert';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:hl_kit/hl_kit.dart';

import '../state.dart';
import '../ui/common.dart';
import '../ui/files.dart';
import '../ui/look.dart';
import '../ui/photos.dart';
import 'printing.dart';

/// docKinds are the papers a Legal & Docs booking may carry (the server's list).
const List<String> docKinds = <String>['affidavit', 'agreement', 'draft', 'property_paper', 'id_proof', 'certificate', 'other'];

/// docKindWords names a paper kind.
String docKindWords(String kind) => switch (kind) {
      'affidavit' => tr('Affidavit'),
      'agreement' => tr('Agreement'),
      'draft' => tr('Draft to check'),
      'property_paper' => tr('Property paper'),
      'id_proof' => tr('ID proof'),
      'certificate' => tr('Certificate'),
      'signed_copy' => tr('Signed copy'),
      _ => tr('Other paper'),
    };

/// pagesWords is a paper's page count ("3 pages").
String pagesWords(int pages) => pages <= 0 ? tr('PDF') : (pages == 1 ? tr('1 page') : tr('{pages} pages', {'pages': pages}));

/// atHome is true when a menu item is done at the customer's home (an item that says neither is a
/// home visit).
bool atHome(Map<String, dynamic> item) => asBool(item['at_home']) || !asBool(item['at_store']);

/// petKinds are the kinds of pet a profile may have (stored in English).
const List<String> petKinds = <String>['dog', 'cat', 'bird', 'other'];

/// petKindWords names a kind of pet.
String petKindWords(String kind) => switch (kind) {
      'dog' => tr('Dog'),
      'cat' => tr('Cat'),
      'bird' => tr('Bird'),
      _ => tr('Other pet'),
    };

/// Pet is a pet profile kept on this phone (never on the server): it goes with a Pet Care booking as
/// a line the professional reads.
class Pet {
  /// Creates a pet.
  const Pet({required this.name, required this.kind, required this.weightKg});

  /// fromJson reads a saved pet.
  factory Pet.fromJson(Map<String, dynamic> j) => Pet(name: asString(j['name']), kind: asString(j['kind'], 'other'), weightKg: asInt(j['weight_kg']));

  /// name is the pet's name.
  final String name;

  /// kind is one of [petKinds].
  final String kind;

  /// weightKg is the rough weight (0 = not known).
  final int weightKg;

  /// toJson writes the pet for the phone's store.
  Map<String, dynamic> toJson() => <String, dynamic>{'name': name, 'kind': kind, 'weight_kg': weightKg};

  /// chipLabel is "Bruno · Dog · 12 kg" in the person's language.
  String get chipLabel => <String>[name, petKindWords(kind), if (weightKg > 0) tr('{kg} kg', {'kg': weightKg})].join(' · ');

  /// note is the English line sent with the booking (data, like an address label).
  String get note => 'Pet: $name ($kind${weightKg > 0 ? ', $weightKg kg' : ''})';
}

/// _petsKey is where the phone keeps pet profiles.
const String _petsKey = 'customer.pets.v1';

/// loadPets reads the pet profiles saved on this phone.
Future<List<Pet>> loadPets(KeyValueCache cache) async {
  try {
    final Object? raw = jsonDecode(await cache.read(_petsKey) ?? '[]');
    return <Pet>[for (final Object? p in raw is List<Object?> ? raw : <Object?>[]) Pet.fromJson(asMap(p))];
  } on FormatException {
    return <Pet>[];
  }
}

/// savePets keeps the pet profiles on this phone.
Future<void> savePets(KeyValueCache cache, List<Pet> pets) => cache.write(_petsKey, jsonEncode(<Map<String, dynamic>>[for (final Pet p in pets) p.toJson()]));

/// BookingFlowScreen books one service.
class BookingFlowScreen extends ConsumerStatefulWidget {
  /// Creates the flow for [serviceKey].
  const BookingFlowScreen({super.key, required this.serviceKey});

  /// serviceKey is the booked service.
  final String serviceKey;

  @override
  ConsumerState<BookingFlowScreen> createState() => _BookingFlowScreenState();
}

/// _BookingFlowScreenState holds every choice.
class _BookingFlowScreenState extends ConsumerState<BookingFlowScreen> {
  /// _clientOrderId is this booking's own id.
  final String _clientOrderId = newId();

  /// _attemptKey is the Idempotency-Key for the current quote.
  String _attemptKey = newId();

  /// _providers is the professionals request.
  Future<List<Map<String, dynamic>>>? _providers;

  /// _provider is the chosen professional (a store).
  Map<String, dynamic>? _provider;

  /// _items are the chosen service item ids.
  final Set<String> _items = <String>{};

  /// _atStore is true when the customer goes to the professional's place.
  bool _atStore = false;

  /// _day is the chosen day.
  DateTime _day = DateUtils.dateOnly(DateTime.now());

  /// _slots are the free start times for the chosen day.
  List<DateTime>? _slots;

  /// _slot is the chosen start time.
  DateTime? _slot;

  /// _method is the chosen payment method.
  String? _method;

  /// _quote is the server's bill.
  Map<String, dynamic>? _quote;

  /// _busy is true while booking.
  bool _busy = false;

  /// _pros are the chosen business's professionals (for the optional "choose a professional").
  List<Map<String, dynamic>> _pros = <Map<String, dynamic>>[];

  /// _preferredPro is the professional asked for (null = anyone free).
  String? _preferredPro;

  /// _docKind is the kind chosen for the next paper.
  String _docKind = 'affidavit';

  /// _docs are the papers uploaded for this booking (Legal & Docs).
  final List<Map<String, dynamic>> _docs = <Map<String, dynamic>>[];

  /// _uploading is true while a paper is being sent.
  bool _uploading = false;

  /// _pets are the pet profiles saved on this phone (Pet Care).
  List<Pet> _pets = <Pet>[];

  /// _pet is the pet this visit is for (Pet Care; none chosen for you).
  Pet? _pet;

  /// _legal is true for Legal & Docs (papers step, hidden from screenshots).
  bool get _legal => widget.serviceKey == 'legal_docs';

  /// _petCare is true for Pet Care (a pet is chosen before the time).
  bool get _petCare => widget.serviceKey == 'pet_care';

  /// _loadPros lists the chosen business's professionals (best effort: the choice is optional).
  Future<void> _loadPros() async {
    final String id = asString(_provider?['store_id']);
    setState(() {
      _pros = <Map<String, dynamic>>[];
      _preferredPro = null;
    });
    try {
      final List<Map<String, dynamic>> list =
          await ref.read(apiProvider).getList('/v1/bookings/providers/${Uri.encodeComponent(id)}/professionals', 'professionals');
      if (mounted && asString(_provider?['store_id']) == id) {
        setState(() => _pros = list);
      }
    } on ApiError {
      // Anyone free does the job.
    }
  }

  /// _addPaper picks a PDF or photo and uploads it sealed; the server counts the pages.
  Future<void> _addPaper() async {
    final List<PickedPrintFile> picked = await ref.read(printFilePickerProvider).pick();
    if (picked.isEmpty || !mounted) {
      return;
    }
    setState(() => _uploading = true);
    try {
      for (final PickedPrintFile f in picked) {
        final Map<String, dynamic> out =
            await ref.read(apiProvider).postForm('/v1/me/booking-documents', fields: <String, String>{'kind': _docKind}, bytes: f.bytes, filename: f.name);
        if (mounted) {
          setState(() => _docs.add(<String, dynamic>{...asMap(out['document']), 'name': f.name}));
        }
      }
    } on ApiError catch (e) {
      if (mounted) {
        showHlToast(context, e.message, error: true);
      }
    } finally {
      if (mounted) {
        setState(() => _uploading = false);
      }
    }
  }

  /// _removePaper erases an uploaded paper that is not on a booking yet.
  Future<void> _removePaper(Map<String, dynamic> d) async {
    try {
      await ref.read(apiProvider).delete('/v1/me/booking-documents/${Uri.encodeComponent(asString(d['id']))}');
      if (mounted) {
        setState(() => _docs.remove(d));
      }
    } on ApiError catch (e) {
      if (mounted) {
        showHlToast(context, e.message, error: true);
      }
    }
  }

  @override
  void initState() {
    super.initState();
    _providers = _loadProviders();
    if (_petCare) {
      loadPets(ref.read(servicesProvider).cache).then((List<Pet> pets) {
        if (mounted) {
          setState(() => _pets = pets);
        }
      });
    }
  }

  /// _loadProviders lists professionals who serve the chosen address.
  Future<List<Map<String, dynamic>>> _loadProviders() async {
    final String? address = ref.read(placeProvider)?.addressId;
    if (address == null) {
      return <Map<String, dynamic>>[];
    }
    return ref.read(apiProvider).getList('/v1/bookings/providers', 'providers', query: <String, Object?>{'service': widget.serviceKey, 'address_id': address});
  }

  /// _inMode is true when a menu item is offered at the chosen place (at home or at theirs).
  bool _inMode(Map<String, dynamic> item) => _atStore ? asBool(item['at_store']) : atHome(item);

  /// _modeMenu is a professional's services offered at the chosen place.
  List<Map<String, dynamic>> _modeMenu(Map<String, dynamic>? p) => asMapList(p?['menu']).where(_inMode).toList();

  /// _menu is the chosen professional's service list at the chosen place.
  List<Map<String, dynamic>> get _menu => _modeMenu(_provider);

  /// _duration is the total minutes of the chosen services.
  int get _duration => _menu.where((Map<String, dynamic> i) => _items.contains(asString(i['id']))).fold(0, (int n, Map<String, dynamic> i) => n + asInt(i['duration_minutes']));

  /// _request is what the server prices.
  Map<String, dynamic> _request() => <String, dynamic>{
        'store_id': asString(_provider?['store_id']),
        'address_id': ref.read(placeProvider)?.addressId,
        'at_store': _atStore,
        'items': <Map<String, dynamic>>[for (final String id in _items) <String, dynamic>{'service_item_id': id, 'qty': 1}],
        'slot_start': _slot?.toUtc().toIso8601String(),
        'payment_method': ?_method,
        'preferred_pro_id': ?_preferredPro,
        if (_docs.isNotEmpty) 'document_ids': <String>[for (final Map<String, dynamic> d in _docs) asString(d['id'])],
        if (_pet != null) 'instructions': _pet!.note,
      };

  /// _choose picks a professional; their services start unticked.
  void _choose(Map<String, dynamic> p) {
    setState(() {
      _provider = p;
      _items.clear();
    });
    _loadSlots();
    _loadPros();
  }

  /// _setPlace switches between at home and at their place; choices that no longer fit are cleared.
  void _setPlace(bool atStore) {
    setState(() {
      _atStore = atStore;
      if (_provider != null && _modeMenu(_provider).isEmpty) {
        _provider = null;
      }
      _items.removeWhere((String id) => !_menu.any((Map<String, dynamic> i) => asString(i['id']) == id));
    });
    _loadSlots();
  }

  /// _loadSlots reads the free times for the chosen day.
  Future<void> _loadSlots() async {
    setState(() {
      _slots = null;
      _slot = null;
      _quote = null;
    });
    if (_provider == null || _items.isEmpty) {
      return;
    }
    final String date = '${_day.year}-${_day.month.toString().padLeft(2, '0')}-${_day.day.toString().padLeft(2, '0')}';
    try {
      final Map<String, dynamic> out = await ref.read(apiProvider).get('/v1/bookings/slots',
          query: <String, Object?>{'store_id': asString(_provider!['store_id']), 'date': date, 'duration_minutes': _duration});
      if (mounted) {
        setState(() => _slots = (out['slots'] as List<dynamic>? ?? <dynamic>[]).map(parseTime).whereType<DateTime>().toList());
      }
    } on ApiError catch (e) {
      if (mounted) {
        setState(() => _slots = <DateTime>[]);
        showHlToast(context, e.message, error: true);
      }
    }
  }

  /// _requote asks for the bill once a time is chosen.
  Future<void> _requote() async {
    if (_slot == null) {
      return;
    }
    try {
      final Map<String, dynamic> out = await ref.read(apiProvider).post('/v1/bookings/quote', body: _request());
      if (mounted) {
        setState(() {
          _quote = out;
          _attemptKey = newId();
        });
      }
    } on ApiError catch (e) {
      if (mounted) {
        showHlToast(context, e.message, error: true);
      }
    }
  }

  /// _book places the booking.
  Future<void> _book() async {
    final Map<String, dynamic>? q = _quote;
    if (q == null) {
      return;
    }
    setState(() => _busy = true);
    try {
      final Map<String, dynamic> out = await ref.read(apiProvider).post('/v1/bookings',
          idempotencyKey: _attemptKey,
          body: <String, dynamic>{..._request(), 'client_order_id': _clientOrderId, 'expected_total_paise': asInt(asMap(q['bill'])['total_paise'])});
      ref.invalidate(myOrdersProvider);
      if (mounted) {
        context.go('/booking/${asString(out['order_id'] ?? out['id'])}');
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

  /// _addPet asks for a new pet profile and saves it on this phone.
  Future<void> _addPet() async {
    final Pet? pet = await showHlSheet<Pet>(context, builder: (BuildContext c) => const _PetSheet());
    if (pet == null || !mounted) {
      return;
    }
    final List<Pet> pets = <Pet>[..._pets, pet];
    await savePets(ref.read(servicesProvider).cache, pets);
    if (mounted) {
      setState(() {
        _pets = pets;
        _pet = pet;
      });
      _requote();
    }
  }

  /// _profile shows a professional's page: who they are, their licences and every service.
  void _profile(Map<String, dynamic> p, ServiceTab? tab) {
    showHlSheet<void>(
      context,
      builder: (BuildContext sheet) {
        final HlThemeData t = sheet.hl;
        return ListView(shrinkWrap: true, padding: EdgeInsets.all(t.space.lg), children: <Widget>[
          Row(children: <Widget>[
            IconBadge(icon: serviceIcon(widget.serviceKey), colour: serviceColour(sheet, tab, widget.serviceKey), size: 56),
            SizedBox(width: t.space.md),
            Expanded(
              child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
                Text(asString(p['name']), style: t.type.title),
                SellerLine(seller: asString(p['seller_name'])),
              ]),
            ),
            Icon(FluentIcons.star_24_filled, size: 18, color: t.colors.accent),
            Text(formatRating(asInt(p['rating_x100'])), style: t.type.label),
          ]),
          if (asString(p['licences']).isNotEmpty)
            Padding(
              padding: EdgeInsets.only(top: t.space.sm),
              child: Text(tr('Reg. no. {number}', {'number': asString(p['licences'])}), style: t.type.caption.copyWith(color: t.colors.ink2)),
            ),
          SizedBox(height: t.space.lg),
          Text(tr('Services'), style: t.type.heading),
          for (final Map<String, dynamic> item in asMapList(p['menu']))
            Padding(
              padding: EdgeInsets.only(top: t.space.sm),
              child: Row(children: <Widget>[
                Expanded(
                  child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
                    Text(asString(item['name']), style: t.type.label),
                    Text(_placeWords(item), style: t.type.caption),
                  ]),
                ),
                Text(formatRupees(asInt(item['price_paise'])), style: t.type.label),
              ]),
            ),
          SizedBox(height: t.space.lg),
          PrimaryPill(
            label: tr('Book now'),
            onPressed: () {
              Navigator.of(sheet).pop();
              _choose(p);
            },
          ),
        ]);
      },
    );
  }

  /// _placeWords says where a service is done and how long it takes.
  String _placeWords(Map<String, dynamic> item) {
    final bool home = atHome(item), store = asBool(item['at_store']);
    final String where = home && store ? tr('At home or at their place') : (store ? tr('At their place') : tr('At your home'));
    return '$where · ${tr('{minutes} min', {'minutes': asInt(item['duration_minutes'])})}';
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final ServiceTab? tab = ref.watch(experienceProvider).data?.tab(widget.serviceKey);
    final String title = tab?.title.of(langCode) ?? widget.serviceKey.replaceAll('_', ' ');
    if (ref.watch(placeProvider)?.addressId == null) {
      return PageFrame(
        title: title,
        routeName: 'book',
        serviceKey: widget.serviceKey,
        body: Center(
          child: StateMessage(
            lottieKey: 'cust.loc.pin_drop',
            title: tr('Choose your address first.'),
            action: tr('Choose address'),
            onAction: () async {
              await context.push('/location');
              setState(() { _providers = _loadProviders(); });
            },
          ),
        ),
      );
    }
    final Bill? bill = _quote == null ? null : Bill.fromJson(asMap(_quote!['bill']));
    final List<String> methods = (_quote?['payment_methods'] as List<dynamic>? ?? <dynamic>[]).map((Object? e) => asString(e)).where((String m) => m != 'razorpay').toList();
    final bool needPet = _petCare && _pet == null;
    final DateTime? slot = _slot;
    final Widget page = PageFrame(
      title: tr('Book {title}', {'title': title}),
      routeName: 'book',
      serviceKey: widget.serviceKey,
      tagline: tr('Verified professionals at your door'),
      bottom: PrimaryPill(
        label: bill == null || slot == null
            ? tr('Book')
            : tr('Book for {when} · {amount}', {'when': '${formatDate(slot)}, ${formatTime(slot)}', 'amount': formatRupees(bill.totalPaise)}),
        phase: _busy ? ButtonPhase.loading : ButtonPhase.idle,
        disabledReason: _provider == null
            ? tr('Choose a professional')
            : (_items.isEmpty
                ? tr('Choose a service')
                : (needPet
                    ? tr('Choose which pet')
                    : (_slot == null ? tr('Choose a time') : (bill == null ? tr('Working out the bill…') : (_method == null ? tr('Choose how to pay') : null))))),
        onPressed: _provider == null || _items.isEmpty || needPet || _slot == null || bill == null || _method == null || _busy || _uploading ? null : _book,
      ),
      body: Loaded<List<Map<String, dynamic>>>(
        future: _providers,
        onRetry: () => setState(() { _providers = _loadProviders(); }),
        builder: (BuildContext c, List<Map<String, dynamic>> all) {
          if (all.isEmpty) {
            return Center(child: StateMessage(lottieKey: 'cust.browse.no_stores_nearby', title: tr('No professionals serve this address yet.')));
          }
          final bool offersHome = all.any((Map<String, dynamic> p) => asMapList(p['menu']).any((Map<String, dynamic> i) => atHome(i)));
          final bool offersStore = all.any((Map<String, dynamic> p) => asMapList(p['menu']).any((Map<String, dynamic> i) => asBool(i['at_store'])));
          if (_atStore && !offersStore) {
            _atStore = false;
          } else if (!_atStore && !offersHome && offersStore) {
            _atStore = true;
          }
          final List<Map<String, dynamic>> providers = all.where((Map<String, dynamic> p) => _modeMenu(p).isNotEmpty).toList();
          return ListView(padding: EdgeInsets.fromLTRB(t.space.lg, 0, t.space.lg, t.space.xxl), children: <Widget>[
            Center(child: HlLottie(catalogueKey: 'cust.tab.${widget.serviceKey}', size: 120)),
            if (offersHome && offersStore) ...<Widget>[
              SegmentTabs(
                key: const ValueKey<String>('book-place'),
                labels: <String>[tr('At my home'), tr('At their place')],
                index: _atStore ? 1 : 0,
                onChanged: (int i) => _setPlace(i == 1),
              ),
              SizedBox(height: t.space.lg),
            ],
            Text(tr('Who'), style: t.type.heading),
            SizedBox(height: t.space.sm),
            for (final Map<String, dynamic> p in providers) _providerCard(t, tab, p),
            if (_provider != null) ...<Widget>[
              SizedBox(height: t.space.lg),
              Text(_petCare ? tr('Services and extras') : tr('What'), style: t.type.heading),
              if (_petCare) Text(tr('Extras are optional. Nothing is ticked for you.'), style: t.type.caption),
              for (final Map<String, dynamic> item in _menu)
                CheckboxListTile.adaptive(
                  contentPadding: EdgeInsets.zero,
                  value: _items.contains(asString(item['id'])),
                  onChanged: (bool? v) {
                    setState(() => v == true ? _items.add(asString(item['id'])) : _items.remove(asString(item['id'])));
                    _loadSlots();
                  },
                  title: Text(asString(item['name']), style: t.type.label),
                  subtitle: Text(
                    asInt(item['guarantee_days']) > 0
                        ? tr('{amount} · {minutes} min · {days}-day guarantee',
                            {'amount': formatRupees(asInt(item['price_paise'])), 'minutes': asInt(item['duration_minutes']), 'days': asInt(item['guarantee_days'])})
                        : tr('{amount} · {minutes} min', {'amount': formatRupees(asInt(item['price_paise'])), 'minutes': asInt(item['duration_minutes'])}),
                    style: t.type.caption,
                  ),
                ),
            ],
            if (_provider != null && _pros.length > 1) ...<Widget>[
              SizedBox(height: t.space.lg),
              Text(tr('Choose a professional (optional)'), style: t.type.heading),
              Text(tr('If they are busy, the business sends someone else and tells you who.'), style: t.type.caption),
              SizedBox(height: t.space.sm),
              Wrap(spacing: t.space.sm, runSpacing: t.space.sm, children: <Widget>[
                HlChip(label: tr('Anyone free'), selected: _preferredPro == null, onTap: () => setState(() => _preferredPro = null)),
                for (final Map<String, dynamic> pro in _pros)
                  HlChip(
                    label: asInt(pro['jobs_done']) > 0
                        ? tr('{name} · {jobs} jobs', {'name': asString(pro['first_name']), 'jobs': asInt(pro['jobs_done'])})
                        : asString(pro['first_name']),
                    selected: _preferredPro == asString(pro['professional_id']),
                    onTap: () => setState(() => _preferredPro = asString(pro['professional_id'])),
                  ),
              ]),
            ],
            if (_petCare && _provider != null) ...<Widget>[
              SizedBox(height: t.space.lg),
              Text(tr('Which pet'), style: t.type.heading),
              Text(tr('Saved on this phone only. The professional sees the name, kind and weight.'), style: t.type.caption),
              SizedBox(height: t.space.sm),
              Wrap(spacing: t.space.sm, runSpacing: t.space.sm, children: <Widget>[
                for (final Pet pet in _pets)
                  HlChip(label: pet.chipLabel, icon: FluentIcons.animal_dog_24_regular, selected: identical(_pet, pet), onTap: () {
                    setState(() => _pet = pet);
                    _requote();
                  }),
                HlChip(key: const ValueKey<String>('add-pet'), label: tr('Add a pet'), icon: FluentIcons.add_24_regular, selected: false, onTap: _addPet),
              ]),
            ],
            if (_legal && _provider != null) ...<Widget>[
              SizedBox(height: t.space.lg),
              Text(tr('Your papers'), style: t.type.heading),
              SizedBox(height: t.space.sm),
              Wrap(spacing: t.space.sm, runSpacing: t.space.sm, children: <Widget>[
                for (final String k in docKinds) HlChip(label: docKindWords(k), selected: _docKind == k, onTap: () => setState(() => _docKind = k)),
              ]),
              SizedBox(height: t.space.sm),
              for (final Map<String, dynamic> d in _docs)
                Padding(
                  padding: EdgeInsets.only(bottom: t.space.sm),
                  child: DocumentTile(
                    title: docKindWords(asString(d['kind'])),
                    subtitle: '${asString(d['name'])} · ${pagesWords(asInt(d['pages']))}',
                    actions: <Widget>[SecondaryButton(label: tr('Remove'), compact: true, onPressed: () => _removePaper(d))],
                  ),
                ),
              SecondaryButton(
                key: const ValueKey<String>('add-paper'),
                label: _uploading ? tr('Uploading securely…') : tr('Add a paper (PDF or photo)'),
                icon: FluentIcons.arrow_upload_24_regular,
                onPressed: _uploading ? null : _addPaper,
              ),
              SizedBox(height: t.space.sm),
              EncryptionNote(text: tr('Only you and your chosen professional can open this.')),
            ],
            if (_items.isNotEmpty && !needPet) ...<Widget>[
              SizedBox(height: t.space.lg),
              Text(tr('When'), style: t.type.heading),
              SizedBox(height: t.space.sm),
              DateStrip(
                start: DateUtils.dateOnly(DateTime.now()),
                days: 7,
                selected: _day,
                onSelected: (DateTime d) {
                  setState(() => _day = d);
                  _loadSlots();
                },
              ),
              SizedBox(height: t.space.md),
              if (_slots == null)
                const SkeletonBox(height: 44)
              else if (_slots!.isEmpty)
                Text(tr('No free times this day. Try another day.'), style: t.type.body)
              else
                TimeChips(
                  slots: <TimeSlot>[for (final DateTime s in _slots!) TimeSlot(start: s, end: s.add(Duration(minutes: _duration)), free: true)],
                  selected: _slot,
                  onSelected: (TimeSlot s) {
                    setState(() => _slot = s.start);
                    _requote();
                  },
                ),
            ],
            if (_quote != null) ...<Widget>[
              SizedBox(height: t.space.lg),
              Text(tr('How to pay'), style: t.type.heading),
              SizedBox(height: t.space.sm),
              Wrap(spacing: t.space.sm, runSpacing: t.space.sm, children: <Widget>[
                for (final String m in methods)
                  HlChip(label: paymentWords(m), icon: paymentIcon(m), selected: _method == m, onTap: () {
                    setState(() => _method = m);
                    _requote();
                  }),
              ]),
              SizedBox(height: t.space.md),
              const PayAfterJobNote(),
              SizedBox(height: t.space.lg),
              BillCard(bill: bill!),
              for (final Object? p in (_quote!['policy'] as List<dynamic>? ?? <dynamic>[]))
                Padding(
                  padding: EdgeInsets.only(top: t.space.sm),
                  child: PolicyTile(icon: FluentIcons.shield_checkmark_24_regular, title: tr('Good to know'), body: asString(p)),
                ),
            ],
          ]);
        },
      ),
    );
    // Legal papers stay out of screenshots and the app switcher.
    return _legal ? SecureScreen(child: page) : page;
  }

  /// _providerCard is one professional: who, from what price, and "View profile" / "Book now".
  Widget _providerCard(HlThemeData t, ServiceTab? tab, Map<String, dynamic> p) {
    final List<Map<String, dynamic>> menu = _modeMenu(p);
    final int from = menu.map((Map<String, dynamic> i) => asInt(i['price_paise'])).fold(0, (int a, int b) => a == 0 ? b : (b < a ? b : a));
    final bool chosen = asString(p['store_id']) == asString(_provider?['store_id']);
    final Color colour = serviceColour(context, tab, widget.serviceKey);
    return Padding(
      padding: EdgeInsets.only(bottom: t.space.sm),
      child: HlCard(
        colour: chosen ? t.colors.tint(colour, 0.16) : t.colors.surface,
        onTap: () => _choose(p),
        semanticLabel: asString(p['name']),
        child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
          Row(children: <Widget>[
            IconBadge(icon: serviceIcon(widget.serviceKey), colour: colour, size: 44),
            SizedBox(width: t.space.md),
            Expanded(
              child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
                Text(asString(p['name']), style: t.type.label),
                SellerLine(seller: asString(p['seller_name'])),
                // The advocate's, notary's or vet's verified registration number.
                if (asString(p['licences']).isNotEmpty)
                  Text(tr('Reg. no. {number}', {'number': asString(p['licences'])}), style: t.type.caption.copyWith(color: t.colors.ink2)),
              ]),
            ),
            Icon(FluentIcons.star_24_filled, size: 16, color: t.colors.accent),
            Text(formatRating(asInt(p['rating_x100'])), style: t.type.label),
          ]),
          SizedBox(height: t.space.sm),
          Text(
            menu.length > 1 ? tr('From {amount} · {services} services', {'amount': formatRupees(from), 'services': menu.length}) : tr('{amount} a visit', {'amount': formatRupees(from)}),
            style: t.type.body,
          ),
          SizedBox(height: t.space.sm),
          Row(children: <Widget>[
            Expanded(child: SecondaryButton(label: tr('View profile'), compact: true, onPressed: () => _profile(p, tab))),
            SizedBox(width: t.space.sm),
            Expanded(
              child: SecondaryButton(
                label: chosen ? tr('Chosen') : tr('Book now'),
                icon: chosen ? FluentIcons.checkmark_24_regular : FluentIcons.calendar_checkmark_24_regular,
                compact: true,
                onPressed: chosen ? null : () => _choose(p),
              ),
            ),
          ]),
        ]),
      ),
    );
  }
}

/// PayAfterJobNote is the trust line of a booking: nothing is paid in the app; the professional is
/// paid after the job, by UPI or cash.
class PayAfterJobNote extends StatelessWidget {
  /// Creates the note.
  const PayAfterJobNote({super.key});

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    return Align(
      alignment: Alignment.centerLeft,
      child: StatusPill(key: const ValueKey<String>('pay-after-job'), text: tr('Pay after the job is done (UPI or cash)'), colour: t.colors.success, icon: FluentIcons.handshake_24_regular),
    );
  }
}

/// _PetSheet asks for a pet's name, kind and rough weight.
class _PetSheet extends StatefulWidget {
  /// Creates the sheet.
  const _PetSheet();

  @override
  State<_PetSheet> createState() => _PetSheetState();
}

/// _PetSheetState holds the typed pet.
class _PetSheetState extends State<_PetSheet> {
  /// _name and _weight are typed.
  final TextEditingController _name = TextEditingController();

  /// _weight is the weight in kg.
  final TextEditingController _weight = TextEditingController();

  /// _kind is the chosen kind (none chosen for you).
  String? _kind;

  @override
  void dispose() {
    _name.dispose();
    _weight.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final bool ready = _name.text.trim().isNotEmpty && _kind != null;
    return Padding(
      padding: EdgeInsets.fromLTRB(t.space.lg, t.space.md, t.space.lg, t.space.lg + MediaQuery.viewInsetsOf(context).bottom),
      child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
        Text(tr('Add a pet'), style: t.type.title),
        SizedBox(height: t.space.md),
        TextField(
          key: const ValueKey<String>('pet-name'),
          controller: _name,
          maxLength: 30,
          onChanged: (_) => setState(() {}),
          decoration: InputDecoration(labelText: tr('Pet\'s name'), counterText: ''),
        ),
        SizedBox(height: t.space.md),
        Wrap(spacing: t.space.sm, runSpacing: t.space.sm, children: <Widget>[
          for (final String k in petKinds) HlChip(label: petKindWords(k), selected: _kind == k, onTap: () => setState(() => _kind = k)),
        ]),
        SizedBox(height: t.space.md),
        TextField(
          key: const ValueKey<String>('pet-weight'),
          controller: _weight,
          keyboardType: TextInputType.number,
          inputFormatters: <TextInputFormatter>[FilteringTextInputFormatter.digitsOnly, LengthLimitingTextInputFormatter(3)],
          decoration: InputDecoration(labelText: tr('Weight in kg (optional)')),
        ),
        SizedBox(height: t.space.lg),
        PrimaryPill(
          label: tr('Save pet'),
          disabledReason: ready ? null : tr('Add the name and kind'),
          onPressed: ready
              ? () => Navigator.of(context).pop(Pet(name: _name.text.trim(), kind: _kind!, weightKg: (int.tryParse(_weight.text) ?? 0).clamp(0, 200)))
              : null,
        ),
      ]),
    );
  }
}

/// BookingPassScreen is a booking's pass: when, who, the start code, extras and the guarantee.
class BookingPassScreen extends ConsumerStatefulWidget {
  /// Creates the pass.
  const BookingPassScreen({super.key, required this.bookingId});

  /// bookingId is the booking's order id.
  final String bookingId;

  @override
  ConsumerState<BookingPassScreen> createState() => _BookingPassScreenState();
}

/// _BookingPassScreenState loads the booking and listens for changes.
class _BookingPassScreenState extends ConsumerState<BookingPassScreen> {
  /// _load is the request.
  late Future<Map<String, dynamic>> _load = _fetch();

  /// _live re-reads the booking when the professional changes something.
  StreamSubscription<LiveEvent>? _live;

  /// _tick redraws the "starts in" countdown each half minute (real time only).
  Timer? _tick;

  /// _asked are the extras already put in front of the customer in a sheet.
  final Set<int> _asked = <int>{};

  /// _path is the booking's address on the server.
  String get _path => '/v1/bookings/${Uri.encodeComponent(widget.bookingId)}';

  /// _orderPath is the same booking as an order (bookings are orders under the hood, so the
  /// customer order-cancel endpoint already prices and allows this; only the UI was missing).
  String get _orderPath => '/v1/orders/${Uri.encodeComponent(widget.bookingId)}';

  @override
  void initState() {
    super.initState();
    _live = ref.read(servicesProvider).stream.watch('order:${widget.bookingId}').listen((_) => _reload());
    _tick = Timer.periodic(const Duration(seconds: 30), (_) {
      if (mounted) {
        setState(() {});
      }
    });
  }

  @override
  void dispose() {
    _live?.cancel();
    _tick?.cancel();
    super.dispose();
  }

  /// _fetch reads the booking.
  Future<Map<String, dynamic>> _fetch() async => asMap((await ref.read(apiProvider).get(_path))['booking']);

  /// _reload reads it again.
  void _reload() {
    if (mounted) {
      setState(() { _load = _fetch(); });
    }
  }

  /// _decide approves or declines a proposed extra.
  Future<void> _decide(int line, bool approve) async {
    try {
      await ref.read(apiProvider).post('$_path/extras/$line', body: <String, dynamic>{'approve': approve});
      _reload();
    } on ApiError catch (e) {
      if (mounted) {
        showHlToast(context, e.message, error: true);
      }
    }
  }

  /// _askExtra puts a newly proposed extra in front of the customer once, in a sheet.
  void _askExtra(Map<String, dynamic> l) {
    final int line = asInt(l['line_no']);
    if (!_asked.add(line)) {
      return;
    }
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (!mounted) {
        return;
      }
      showHlSheet<void>(
        context,
        builder: (BuildContext sheet) {
          final HlThemeData t = sheet.hl;
          return Padding(
            padding: EdgeInsets.all(t.space.lg),
            child: _ExtraChoice(line: l, onDecide: (bool approve) {
              Navigator.of(sheet).pop();
              _decide(line, approve);
            }),
          );
        },
      );
    });
  }

  /// _cancel shows the server's preview of what cancelling costs (often nothing), then cancels.
  Future<void> _cancel(BuildContext context) async {
    final HlApi api = ref.read(apiProvider);
    Map<String, dynamic> terms;
    try {
      terms = asMap((await api.get('$_orderPath/cancel'))['terms']);
    } on ApiError catch (e) {
      if (context.mounted) {
        showHlToast(context, e.message, error: true);
      }
      return;
    }
    if (!context.mounted) {
      return;
    }
    final String? reason = await showHlSheet<String>(context, builder: (BuildContext c) => _BookingCancelSheet(terms: terms));
    if (reason == null) {
      return;
    }
    try {
      await api.post('$_orderPath/cancel', body: <String, dynamic>{'reason': reason});
      if (context.mounted) {
        showHlToast(context, tr('Booking cancelled.'));
      }
      _reload();
    } on ApiError catch (e) {
      if (context.mounted) {
        showHlToast(context, e.message, error: true);
      }
    }
  }

  /// _claimWords is the customer's wording for a claim's status.
  static String _claimWords(String s) => switch (s) {
        'open' => tr('Sent to the business'),
        'revisit' => tr('Revisit booked'),
        'rejected' => tr('Turned down'),
        'escalated' => tr('With our support team'),
        'resolved' || 'closed' => tr('Resolved'),
        _ => s,
      };

  /// _escalate takes a claim the business turned down (or did not fix) to support.
  Future<void> _escalate(String claimId) async {
    try {
      await ref.read(apiProvider).post('/v1/claims/${Uri.encodeComponent(claimId)}/escalate');
      if (mounted) {
        showHlToast(context, tr('Our support team has it now. We will reply in the app.'));
        _reload();
      }
    } catch (e) {
      if (mounted) {
        showHlToast(context, errorText(e), error: true);
      }
    }
  }

  /// _claim opens the guarantee claim form.
  Future<void> _claim() async {
    final bool? sent = await showHlSheet<bool>(context, builder: (BuildContext c) => _ClaimSheet(path: '$_path/claims'));
    if (sent == true && mounted) {
      showHlToast(context, tr('Claim sent. The business must reply, and you can ask us to step in.'));
    }
  }

  /// _startsIn is "Starts in 2h 32m" while the start is ahead (real time, never invented).
  String? _startsIn(DateTime? start, String status) {
    if (start == null || (status != 'placed' && status != 'accepted')) {
      return null;
    }
    final Duration left = start.difference(DateTime.now());
    if (left.isNegative) {
      return null;
    }
    if (left.inHours >= 24) {
      return tr('Starts in {days} days', {'days': left.inDays});
    }
    return left.inHours > 0 ? tr('Starts in {h}h {m}m', {'h': left.inHours, 'm': left.inMinutes % 60}) : tr('Starts in {m} min', {'m': left.inMinutes});
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    return PageFrame(
      title: tr('Your booking'),
      routeName: 'booking',
      body: Loaded<Map<String, dynamic>>(
        future: _load,
        onRetry: _reload,
        builder: (BuildContext c, Map<String, dynamic> b) {
          final String status = asString(b['status']);
          final DateTime? start = parseTime(b['slot_start']);
          final DateTime? end = parseTime(b['slot_end']);
          final DateTime? guarantee = parseTime(b['guarantee_until']);
          final List<Map<String, dynamic>> lines = asMapList(b['lines']);
          final List<Map<String, dynamic>> docs = asMapList(b['documents']);
          final List<String> before = (b['before_photo_ids'] as List<dynamic>? ?? <dynamic>[]).map((Object? e) => asString(e)).toList();
          final List<String> after = (b['after_photo_ids'] as List<dynamic>? ?? <dynamic>[]).map((Object? e) => asString(e)).toList();
          final bool done = <String>{'delivered', 'rated', 'settled'}.contains(status);
          final String? startsIn = _startsIn(start, status);
          for (final Map<String, dynamic> l in lines) {
            if (asString(l['status']) == 'proposed') {
              _askExtra(l);
            }
          }
          return ListView(padding: EdgeInsets.fromLTRB(t.space.lg, 0, t.space.lg, t.space.xxl), children: <Widget>[
            Hero(
              tag: 'deck-${widget.bookingId}',
              child: HlCard(
                colour: t.colors.surface,
                child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
                  Row(children: <Widget>[
                    const HlLottie(catalogueKey: 'cust.book.confirmed', size: 64),
                    SizedBox(width: t.space.md),
                    Expanded(
                      child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
                        Text(statusWords(status), style: t.type.title.copyWith(color: t.colors.ink)),
                        Text(asString(b['store_name']), style: t.type.caption.copyWith(color: t.colors.ink.withValues(alpha: 0.7))),
                      ]),
                    ),
                    if (start != null)
                      // The big date numeral of the pass.
                      Column(children: <Widget>[
                        Text('${start.day}', style: t.type.display.copyWith(color: t.colors.ink)),
                        Text(formatDate(start).split(' ').first, style: t.type.caption.copyWith(color: t.colors.ink.withValues(alpha: 0.7))),
                      ]),
                  ]),
                  SizedBox(height: t.space.md),
                  if (start != null)
                    Text('${formatDate(start)} · ${formatTime(start)}${end == null ? '' : '–${formatTime(end)}'}', style: t.type.heading.copyWith(color: t.colors.ink)),
                  if (startsIn != null)
                    Text(startsIn, key: const ValueKey<String>('starts-in'), style: t.type.label.copyWith(color: t.colors.ink)),
                  if (asString(b['professional_first_name']).isNotEmpty)
                    Text(tr('With {b}', {'b': asString(b['professional_first_name'])}), style: t.type.body.copyWith(color: t.colors.ink)),
                  if (asString(b['start_code']).isNotEmpty) ...<Widget>[
                    SizedBox(height: t.space.md),
                    Text(tr('Start code — share when the professional arrives'), style: t.type.caption.copyWith(color: t.colors.ink.withValues(alpha: 0.7))),
                    SizedBox(height: t.space.xs),
                    RevealStrip(code: asString(b['start_code']), ink: t.colors.ink),
                  ],
                ]),
              ),
            ),
            if (!done && status != 'cancelled') ...<Widget>[
              SizedBox(height: t.space.md),
              const PayAfterJobNote(),
              SizedBox(height: t.space.md),
              // Always a plain button on the page, never only inside a menu, so cancelling a
              // booking is never hidden or harder to find than placing one.
              SecondaryButton(label: tr('Cancel booking'), icon: FluentIcons.dismiss_24_regular, danger: true, onPressed: () => _cancel(context)),
            ],
            SizedBox(height: t.space.lg),
            Text(tr('Services'), style: t.type.heading),
            for (final Map<String, dynamic> l in lines)
              Padding(
                padding: EdgeInsets.only(top: t.space.sm),
                child: asString(l['status']) == 'proposed'
                    ? HlCard(
                        colour: t.colors.tint(t.colors.accent, 0.1),
                        child: _ExtraChoice(line: l, onDecide: (bool approve) => _decide(asInt(l['line_no']), approve)),
                      )
                    : Row(children: <Widget>[
                        Expanded(child: Text('${asInt(l['qty'])} × ${asString(l['name'])}${asBool(l['is_extra']) ? ' (${tr('extra')})' : ''}', style: t.type.body)),
                        Text(formatRupees(asInt(l['unit_paise']) * asInt(l['qty'])), style: t.type.label),
                      ]),
              ),
            Divider(height: t.space.xl, color: t.colors.hairline),
            Row(children: <Widget>[
              Expanded(child: Text(tr('Total'), style: t.type.heading)),
              Text(formatRupees(asInt(b['total_paise'])), style: t.type.price),
            ]),
            if (before.isNotEmpty || after.isNotEmpty) ...<Widget>[
              SizedBox(height: t.space.lg),
              Text(tr('Before and after'), style: t.type.heading),
              SizedBox(height: t.space.sm),
              Wrap(spacing: t.space.sm, runSpacing: t.space.sm, children: <Widget>[
                for (final String id in before)
                  _labelled(t, tr('Before'), ApiPhoto(path: '$_path/photo?photo_id=${Uri.encodeComponent(id)}', label: tr('Before'))),
                for (final String id in after)
                  _labelled(t, tr('After'), ApiPhoto(path: '$_path/photo?photo_id=${Uri.encodeComponent(id)}', label: tr('After'))),
              ]),
            ],
            if (guarantee != null) ...<Widget>[
              SizedBox(height: t.space.md),
              PolicyTile(icon: FluentIcons.checkmark_starburst_24_filled, title: tr('Guarantee'), body: tr('Covered until {b}.', {'b': formatDate(guarantee)})),
              if (done && guarantee.isAfter(DateTime.now()))
                Align(
                  alignment: Alignment.centerLeft,
                  child: TextButton.icon(
                    key: const ValueKey<String>('raise-claim'),
                    onPressed: _claim,
                    icon: Icon(FluentIcons.flag_24_regular, color: t.colors.link),
                    label: Text(tr('Raise a guarantee claim'), style: t.type.label.copyWith(color: t.colors.link)),
                  ),
                ),
            ],
            // The guarantee claims raised on this booking, with the business's answer and a way to
            // take a rejected (or unfixed) one to support.
            for (final Map<String, dynamic> cl in asMapList(b['claims']))
              Padding(
                padding: EdgeInsets.only(top: t.space.sm),
                child: HlCard(
                  child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
                    Row(children: <Widget>[
                      Expanded(child: Text(tr('Guarantee claim'), style: t.type.label)),
                      StatusPill(text: _claimWords(asString(cl['status'])), colour: asString(cl['status']) == 'rejected' ? t.colors.danger : t.colors.ink2),
                    ]),
                    if (asString(cl['note']).isNotEmpty) Text(asString(cl['note']), style: t.type.caption),
                    if (asString(cl['response_note']).isNotEmpty) Text(tr('Business: {note}', {'note': asString(cl['response_note'])}), style: t.type.caption),
                    if (const <String>{'open', 'revisit', 'rejected'}.contains(asString(cl['status'])))
                      Align(
                        alignment: Alignment.centerLeft,
                        child: TextButton.icon(
                          onPressed: () => _escalate(asString(cl['id'])),
                          icon: const Icon(FluentIcons.arrow_up_24_regular),
                          label: Text(tr('Take it to HyperLocall support')),
                        ),
                      ),
                  ]),
                ),
              ),
            if (docs.isNotEmpty) ...<Widget>[
              SizedBox(height: t.space.lg),
              Text(tr('Papers ({count})', {'count': docs.length}), style: t.type.heading),
              SizedBox(height: t.space.sm),
              for (final Map<String, dynamic> d in docs)
                Padding(
                  padding: EdgeInsets.only(bottom: t.space.sm),
                  child: DocumentTile(
                    title: asString(d['added_by']) == 'professional' ? docKindWords('signed_copy') : docKindWords(asString(d['kind'])),
                    subtitle: '${whenText(d['added_at'])} · ${pagesWords(asInt(d['pages']))}',
                    icon: asString(d['added_by']) == 'professional' ? FluentIcons.checkmark_starburst_24_filled : FluentIcons.document_24_regular,
                    actions: <Widget>[
                      SecondaryButton(
                        label: tr('Save to Files'),
                        compact: true,
                        onPressed: () => downloadToFiles(context, ref,
                            path: '/v1/me/booking-documents/${Uri.encodeComponent(asString(d['id']))}/file',
                            name: 'hyperlocall-${asString(d['kind'])}.${asString(d['content_type']) == 'application/pdf' ? 'pdf' : 'jpg'}',
                            mimeType: asString(d['content_type'])),
                      ),
                    ],
                  ),
                ),
              EncryptionNote(text: tr('Only you and your chosen professional can open this.')),
            ],
            SizedBox(height: t.space.lg),
            SecondaryButton(label: tr('Manage booking'), icon: FluentIcons.options_24_regular, onPressed: () => context.push('/order/${widget.bookingId}')),
            SlotView(slotKey: 'slot:booking:bottom_card', slotContext: <String, dynamic>{'order_id': widget.bookingId}, padding: EdgeInsets.only(top: t.space.lg)),
          ]);
        },
      ),
    );
  }

  /// _labelled puts a caption under a photo.
  Widget _labelled(HlThemeData t, String label, Widget photo) =>
      Column(mainAxisSize: MainAxisSize.min, children: <Widget>[photo, SizedBox(height: t.space.xs), Text(label, style: t.type.caption)]);
}

/// bookingCancelReasons are the plain reasons offered when cancelling a booking.
const List<String> bookingCancelReasons = <String>['Booked by mistake', 'Need a different time', 'Found someone else', 'Other'];

/// _BookingCancelSheet shows the server's cancel terms for a booking before confirming — the
/// booking equivalent of orders.dart's order cancel sheet.
class _BookingCancelSheet extends StatefulWidget {
  /// Creates the sheet.
  const _BookingCancelSheet({required this.terms});

  /// terms are the server's cancel preview.
  final Map<String, dynamic> terms;

  @override
  State<_BookingCancelSheet> createState() => _BookingCancelSheetState();
}

/// _BookingCancelSheetState holds the chosen reason.
class _BookingCancelSheetState extends State<_BookingCancelSheet> {
  /// _reason is the chosen reason.
  String _reason = bookingCancelReasons.first;

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final Map<String, dynamic> terms = widget.terms;
    final bool allowed = terms['allowed'] != false;
    final int charge = asInt(terms['charge_paise']);
    return ListView(shrinkWrap: true, padding: EdgeInsets.all(t.space.xl), children: <Widget>[
      Text(tr('Cancel this booking?'), style: t.type.title),
      SizedBox(height: t.space.sm),
      if (asString(terms['message']).isNotEmpty) Text(asString(terms['message']), style: t.type.body),
      SizedBox(height: t.space.sm),
      Text(charge == 0 ? tr('No charge to cancel now.') : tr('Cancelling now costs {amount}.', {'amount': formatRupees(charge)}), style: t.type.label),
      if (asInt(terms['refund_paise']) > 0) Text(tr('{amount} comes back to you.', {'amount': formatRupees(asInt(terms['refund_paise']))}), style: t.type.caption),
      if (asInt(terms['dues_paise']) > 0) Text(tr('{amount} is added to your next bill.', {'amount': formatRupees(asInt(terms['dues_paise']))}), style: t.type.caption),
      if (allowed) ...<Widget>[
        SizedBox(height: t.space.lg),
        Wrap(spacing: t.space.sm, runSpacing: t.space.sm, children: <Widget>[
          for (final String r in bookingCancelReasons) HlChip(label: tr(r), selected: _reason == r, onTap: () => setState(() => _reason = r)),
        ]),
        SizedBox(height: t.space.xl),
        PrimaryPill(label: tr('Cancel booking'), icon: FluentIcons.dismiss_24_regular, onPressed: () => Navigator.of(context).pop(_reason)),
      ],
      SizedBox(height: t.space.sm),
      SecondaryButton(label: tr('Keep my booking'), onPressed: () => Navigator.of(context).pop()),
    ]);
  }
}

/// _ExtraChoice is a proposed extra with Decline and Approve side by side, the same size and style:
/// nothing is added unless the customer approves.
class _ExtraChoice extends StatelessWidget {
  /// Creates the choice.
  const _ExtraChoice({required this.line, required this.onDecide});

  /// line is the proposed booking line.
  final Map<String, dynamic> line;

  /// onDecide receives true for Approve.
  final ValueChanged<bool> onDecide;

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    return Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
      Text(tr('Extra suggested: {l}', {'l': asString(line['name'])}), style: t.type.label),
      Text(tr('{l} × {amount}. Nothing is added unless you approve.', {'l': asInt(line['qty']), 'amount': formatRupees(asInt(line['unit_paise']))}), style: t.type.caption),
      SizedBox(height: t.space.sm),
      Row(children: <Widget>[
        Expanded(child: SecondaryButton(label: tr('Decline'), icon: FluentIcons.dismiss_24_regular, compact: true, onPressed: () => onDecide(false))),
        SizedBox(width: t.space.sm),
        Expanded(child: SecondaryButton(label: tr('Approve'), icon: FluentIcons.checkmark_24_regular, compact: true, onPressed: () => onDecide(true))),
      ]),
    ]);
  }
}

/// _ClaimSheet asks what went wrong (and optional photos) and sends a guarantee claim.
class _ClaimSheet extends ConsumerStatefulWidget {
  /// Creates the sheet for the claims [path].
  const _ClaimSheet({required this.path});

  /// path is the booking's claims endpoint.
  final String path;

  @override
  ConsumerState<_ClaimSheet> createState() => _ClaimSheetState();
}

/// _ClaimSheetState holds the note and photos.
class _ClaimSheetState extends ConsumerState<_ClaimSheet> {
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

  /// _send sends the claim.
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
        Text(tr('Raise a guarantee claim'), style: t.type.title),
        SizedBox(height: t.space.md),
        TextField(
          key: const ValueKey<String>('claim-note'),
          controller: _note,
          maxLength: 1000,
          maxLines: 3,
          onChanged: (_) => setState(() {}),
          decoration: InputDecoration(labelText: tr('What went wrong?')),
        ),
        PhotoAttachments(ids: _photos, busy: _uploading, onBusy: (bool b) => setState(() => _uploading = b), onChanged: (List<String> ids) => setState(() => _photos = ids)),
        SizedBox(height: t.space.lg),
        PrimaryPill(
          label: tr('Send claim'),
          phase: _busy ? ButtonPhase.loading : ButtonPhase.idle,
          disabledReason: ready ? null : tr('Say what went wrong'),
          onPressed: ready && !_busy ? _send : null,
        ),
      ]),
    );
  }
}
