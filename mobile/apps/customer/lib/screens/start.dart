// Launch → onboarding → sign in → location (MILESTONE2_DESIGN 4.1). The location screen explains
// why location is asked before the system asks; "Not now" lets the person search an area instead.

import 'dart:async';
import 'dart:math' as math;

import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:geolocator/geolocator.dart';
import 'package:go_router/go_router.dart';
import 'package:hl_kit/hl_kit.dart';

import '../state.dart';
import 'home.dart' show screenProvider;
import '../ui/common.dart';
import '../ui/sdui_scope.dart';

/// _onboardedKey remembers that onboarding was seen.
const String _onboardedKey = 'hl.customer.onboarded';

/// SplashScreen shows the brand while start-up finishes, then opens the right first screen.
class SplashScreen extends ConsumerStatefulWidget {
  /// Creates the splash.
  const SplashScreen({super.key});

  @override
  ConsumerState<SplashScreen> createState() => _SplashScreenState();
}

/// _SplashScreenState runs start-up.
class _SplashScreenState extends ConsumerState<SplashScreen> {
  /// _ready completes when the stored place and sign-in are read.
  late final Future<void> _ready = _start();

  /// _next is where to go after the splash.
  String _next = '/home';

  /// _kept is the owner's Studio splash kept on the phone (null: the built-in one); _looked is
  /// true once the phone was checked.
  SduiScreen? _kept;
  bool _looked = false;

  @override
  void initState() {
    super.initState();
    keptSplash(ref.read(servicesProvider).cache).then((SduiScreen? s) {
      if (mounted) {
        setState(() {
          _kept = s;
          _looked = true;
        });
      }
    });
  }

  /// _start reads what the first screen depends on.
  Future<void> _start() async {
    final HlServices s = ref.read(servicesProvider);
    await ref.read(placeProvider.notifier).load();
    final bool onboarded = await s.cache.read(_onboardedKey) != null;
    if (!onboarded) {
      _next = '/welcome';
    } else if (!s.signedIn) {
      _next = '/signin';
    } else if (ref.read(placeProvider) == null) {
      _next = '/location';
    }
    // The Studio splash for this place is fetched now and shown at the next launch.
    final Place? place = ref.read(placeProvider);
    if (place != null) {
      unawaited(refreshSplash(ref.read(sduiRepoProvider), s.cache, SduiPlace(place.lat, place.lng)));
    }
  }

  @override
  Widget build(BuildContext context) {
    final SduiScreen? kept = _kept;
    if (!_looked) {
      return const ColoredBox(color: Color(0xFF4F52E6));
    }
    if (kept != null) {
      return SduiScope(theme: kept.theme, child: StudioSplash(screen: kept, ready: _ready, onDone: () => context.go(_next)));
    }
    return MascotSplash(ready: _ready, tagline: tr('Your neighbourhood, delivered'), onDone: () => context.go(_next));
  }
}

/// SplashPreviewScreen shows the Studio splash page and stays on it (the Studio phone opens it to
/// edit the splash; the real start screen moves on after two seconds).
class SplashPreviewScreen extends ConsumerWidget {
  /// Creates the view.
  const SplashPreviewScreen({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final HlThemeData t = context.hl;
    final AsyncValue<SduiScreen> page = ref.watch(screenProvider(splashSlug));
    final SduiScreen? s = page.asData?.value;
    if (s != null && s.blocks.any(blockDrawable)) {
      return SduiScope(theme: s.theme, child: StudioSplash(screen: s, ready: Future<void>.value(), onDone: () {}, still: true));
    }
    return Scaffold(
      backgroundColor: const Color(0xFF4F52E6),
      body: Center(
        child: page.isLoading
            ? const MascotLoading()
            : Padding(
                padding: EdgeInsets.all(t.space.xl),
                child: Column(mainAxisSize: MainAxisSize.min, children: <Widget>[
                  const MascotView(pose: 'intent_01', size: 120),
                  SizedBox(height: t.space.md),
                  Text(tr('No splash page yet'), style: t.type.title.copyWith(color: Colors.white)),
                  SizedBox(height: t.space.xs),
                  Text(tr('The app shows its own mascot splash.'), textAlign: TextAlign.center, style: t.type.body.copyWith(color: Colors.white)),
                ]),
              ),
      ),
    );
  }
}

/// OnboardingScreen is three pages: local shops · fast honest delivery · live tracking. Skip is
/// always visible; the animation follows the swipe (scrub).
class OnboardingScreen extends ConsumerStatefulWidget {
  /// Creates the screen.
  const OnboardingScreen({super.key});

  @override
  ConsumerState<OnboardingScreen> createState() => _OnboardingScreenState();
}

/// _OnboardingScreenState tracks the page.
class _OnboardingScreenState extends ConsumerState<OnboardingScreen> {
  /// _pages moves between pages.
  final PageController _pages = PageController();

  /// _at is the page position (fractional while swiping).
  double _at = 0;

  /// _content is each page's animation key, headline and line.
  static List<(String, String, String)> get _content => <(String, String, String)>[
    ('cust.onboard.local_shops', tr('Shops you already trust.'), tr('Groceries, phones, clothes and more from stores near you. The seller is always named.')),
    ('cust.onboard.fast_delivery', tr('Fast, and honest about it.'), tr('The time you see is the live estimate for your order — never a made-up promise.')),
    ('cust.onboard.live_tracking', tr('Watch it come to you.'), tr('Live tracking, in-app calls without sharing numbers, and a code at your door.')),
  ];

  @override
  void initState() {
    super.initState();
    _pages.addListener(() => setState(() => _at = _pages.page ?? 0));
  }

  @override
  void dispose() {
    _pages.dispose();
    super.dispose();
  }

  /// _finish remembers onboarding and goes to sign in.
  Future<void> _finish() async {
    await ref.read(servicesProvider).cache.write(_onboardedKey, '1');
    if (mounted) {
      context.go(ref.read(servicesProvider).signedIn ? '/location' : '/signin');
    }
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final int page = _at.round();
    return Scaffold(
      body: SafeArea(
        child: Column(children: <Widget>[
          Padding(
            padding: EdgeInsets.all(t.space.lg),
            child: Row(children: <Widget>[
              const BrandMark(size: 36),
              SizedBox(width: t.space.sm),
              const Wordmark(size: 20),
              const Spacer(),
              SecondaryButton(label: tr('Skip'), compact: true, onPressed: _finish),
            ]),
          ),
          // The language is chosen first, before anything else is read.
          Padding(
            padding: EdgeInsets.symmetric(horizontal: t.space.lg),
            child: LanguagePicker(strings: ref.read(servicesProvider).strings, repo: ref.read(servicesProvider).experience),
          ),
          Expanded(
            child: PageView.builder(
              controller: _pages,
              itemCount: _content.length,
              itemBuilder: (BuildContext c, int i) {
                final (String key, String title, String body) = _content[i];
                // local is how far this page is from the centre (−1 … 1), for the parallax.
                final double local = (_at - i).clamp(-1.0, 1.0);
                return Padding(
                  padding: EdgeInsets.symmetric(horizontal: t.space.xl),
                  child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
                    Expanded(
                      child: Center(
                        child: Transform.translate(
                          offset: Offset(local * -60, 0),
                          child: HlLottie(catalogueKey: key, size: 260, progress: (1 - local.abs()).clamp(0.0, 1.0)),
                        ),
                      ),
                    ),
                    Text(title, style: t.type.display),
                    SizedBox(height: t.space.md),
                    Text(body, style: t.type.body.copyWith(color: t.colors.ink2)),
                    SizedBox(height: t.space.xl),
                  ]),
                );
              },
            ),
          ),
          Padding(
            padding: EdgeInsets.fromLTRB(t.space.xl, 0, t.space.xl, t.space.xl),
            child: Row(children: <Widget>[
              for (int i = 0; i < _content.length; i++)
                AnimatedContainer(
                  duration: t.motion.small,
                  margin: const EdgeInsets.only(right: 6),
                  width: i == page ? 28 : 8,
                  height: 8,
                  decoration: BoxDecoration(color: i == page ? t.colors.ink : t.colors.hairline, borderRadius: BorderRadius.circular(t.radius.pill)),
                ),
              const Spacer(),
              SizedBox(
                width: 236, // room for "Get started" and its Hindi/Marathi lines beside the arrows
                child: PrimaryPill(
                  label: page == _content.length - 1 ? tr('Get started') : tr('Next'),
                  onPressed: () => page == _content.length - 1
                      ? _finish()
                      : _pages.nextPage(duration: t.motion.part, curve: t.motion.standard),
                ),
              ),
            ]),
          ),
        ]),
      ),
    );
  }
}

/// CustomerSignIn is the shared sign-in screen with the customer's next step.
class CustomerSignIn extends ConsumerWidget {
  /// Creates the screen.
  const CustomerSignIn({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    return SignInScreen(
      services: ref.read(servicesProvider),
      onSignedIn: (bool _) {
        ref.invalidate(myOrdersProvider);
        context.go(ref.read(placeProvider) == null ? '/location' : '/home');
      },
    );
  }
}

/// LocationScreen chooses where to deliver: current location, a saved address, or an area search;
/// then the customer drags the map under the pin onto their door (the pin's point is what is saved,
/// and the address words follow it after each stop).
class LocationScreen extends ConsumerStatefulWidget {
  /// Creates the screen.
  const LocationScreen({super.key});

  @override
  ConsumerState<LocationScreen> createState() => _LocationScreenState();
}

/// _LocationScreenState holds the search and the found address.
class _LocationScreenState extends ConsumerState<LocationScreen> {
  /// _query is the area search text.
  final TextEditingController _query = TextEditingController();

  /// _places are search suggestions.
  List<Map<String, dynamic>> _places = <Map<String, dynamic>>[];

  /// _saved are the customer's saved addresses.
  List<Map<String, dynamic>> _saved = <Map<String, dynamic>>[];

  /// _found is the address picked (from GPS or search), waiting for confirmation.
  Map<String, dynamic>? _found;

  /// _busy is true while locating.
  bool _busy = false;

  /// _error is a calm problem line.
  String? _error;

  /// _debounce waits for typing to pause before searching.
  Timer? _debounce;

  /// _session groups autocomplete calls into one billed session at the maps provider.
  final String _session = newId();

  /// _searchOff is true when the server has no address search (our own maps, no Google or Ola key):
  /// the customer then uses the phone's location and moves the pin to the door.
  bool _searchOff = false;

  /// _landmark and _flat are typed by the customer on confirmation.
  final TextEditingController _flat = TextEditingController();

  /// _landmark helps the rider find the door.
  final TextEditingController _landmark = TextEditingController();

  /// _label is Home, Work or Other.
  String _label = 'Home';

  /// _style is the map style (null = no map: the address is confirmed without a pin).
  String? _style;

  /// _styleAsked is true once the style was asked for (needs the theme, so not in initState).
  bool _styleAsked = false;

  /// _picks counts GPS and search picks: a new pick re-centres the map (a drag does not).
  int _picks = 0;

  /// _pinTimer waits for the map to settle before reading the address at the pin.
  Timer? _pinTimer;

  /// _pinNote is a calm line under the map (e.g. when the address could not be read).
  String? _pinNote;

  @override
  void initState() {
    super.initState();
    _loadSaved();
  }

  @override
  void dispose() {
    _query.dispose();
    _flat.dispose();
    _landmark.dispose();
    _debounce?.cancel();
    _pinTimer?.cancel();
    super.dispose();
  }

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    if (!_styleAsked) {
      _styleAsked = true;
      final String theme = Theme.of(context).brightness == Brightness.dark ? 'dark' : 'light';
      ref.read(servicesProvider).mapStyle.style(theme).then((String? style) {
        if (mounted && style != null) {
          setState(() => _style = style);
        }
      });
    }
  }

  /// _pinMoved keeps the pin's point at once and reads the address there after the map settles.
  /// Small moves (under 10 m, like the first settle) do not spend an address lookup.
  void _pinMoved(LatLng at) {
    final Map<String, dynamic>? f = _found;
    if (f == null || f['lat'] is! num || f['lng'] is! num) {
      return;
    }
    final double dLat = (at.latitude - (f['lat'] as num).toDouble()) * 111320;
    final double dLng = (at.longitude - (f['lng'] as num).toDouble()) * 111320 * math.cos(at.latitude * math.pi / 180);
    if (dLat * dLat + dLng * dLng < 100) {
      return;
    }
    setState(() {
      _found = <String, dynamic>{...f, 'lat': at.latitude, 'lng': at.longitude};
      _pinNote = null;
    });
    _pinTimer?.cancel();
    _pinTimer = Timer(const Duration(milliseconds: 400), () async {
      try {
        final Map<String, dynamic> out = await ref.read(apiProvider).get('/v1/geo/reverse', query: <String, Object?>{'lat': at.latitude, 'lng': at.longitude});
        if (!mounted || _found == null) {
          return;
        }
        // The words come from the lookup; the point stays exactly where the pin is.
        setState(() => _found = <String, dynamic>{...asMap(out['address']), 'lat': at.latitude, 'lng': at.longitude});
      } on ApiError {
        if (mounted) {
          setState(() => _pinNote = tr('Pin moved. We could not read the address here: please type your flat and landmark below.'));
        }
      }
    });
  }

  /// _loadSaved lists saved addresses.
  Future<void> _loadSaved() async {
    try {
      await ref.read(servicesProvider).ensureAccess();
      final List<Map<String, dynamic>> list = await ref.read(apiProvider).getList('/v1/me/addresses', 'addresses');
      if (mounted) {
        setState(() => _saved = list);
      }
    } on ApiError {
      // not signed in or offline: the other ways still work
    }
  }

  /// _useCurrent asks for permission (explained on screen first) and finds the address.
  Future<void> _useCurrent() async {
    setState(() {
      _busy = true;
      _error = null;
    });
    try {
      LocationPermission p = await Geolocator.checkPermission();
      if (p == LocationPermission.denied) {
        p = await Geolocator.requestPermission();
      }
      if (p == LocationPermission.denied || p == LocationPermission.deniedForever) {
        setState(() => _error = _searchOff
            ? tr('Location is off for HyperLocall. Allow it in your phone settings, then tap Use my current location.')
            : tr('Location is off for HyperLocall. Search your area instead, or allow it in Settings.'));
        return;
      }
      final Position pos = await Geolocator.getCurrentPosition(locationSettings: const LocationSettings(accuracy: LocationAccuracy.high));
      final Map<String, dynamic> out =
          await ref.read(apiProvider).get('/v1/geo/reverse', query: <String, Object?>{'lat': pos.latitude, 'lng': pos.longitude});
      setState(() {
        _found = asMap(out['address']);
        _picks++;
      });
    } on ApiError catch (e) {
      setState(() => _error = e.message);
    } on Object {
      setState(() => _error = _searchOff
          ? tr('Could not read your location. Step outside or near a window and try again.')
          : tr('Could not read your location. Search your area instead.'));
    } finally {
      if (mounted) {
        setState(() => _busy = false);
      }
    }
  }

  /// _search asks for area suggestions after typing pauses.
  void _search(String q) {
    _debounce?.cancel();
    _debounce = Timer(const Duration(milliseconds: 300), () async {
      if (q.trim().length < 3) {
        setState(() => _places = <Map<String, dynamic>>[]);
        return;
      }
      try {
        // Places near the chosen place come first (none chosen yet: the server searches without a point).
        final Place? near = ref.read(placeProvider);
        final Map<String, dynamic> out = await ref.read(apiProvider).get('/v1/geo/search',
            query: <String, Object?>{'q': q.trim(), 'session': _session, 'lat': near?.lat, 'lng': near?.lng});
        if (mounted) {
          setState(() {
            _places = asMapList(out['places']);
            _searchOff = out['search_available'] == false;
          });
        }
      } on ApiError catch (e) {
        setState(() => _error = e.message);
      }
    });
  }

  /// _pickPlace reads a suggestion's full address.
  Future<void> _pickPlace(Map<String, dynamic> place) async {
    try {
      final Map<String, dynamic> out = await ref
          .read(apiProvider)
          .get('/v1/geo/place/${Uri.encodeComponent(asString(place['id']))}', query: <String, Object?>{'session': _session});
      setState(() {
        _found = asMap(out['address']);
        _places = <Map<String, dynamic>>[];
        _picks++;
      });
    } on ApiError catch (e) {
      setState(() => _error = e.message);
    }
  }

  /// _confirm saves the address and makes it the delivery place.
  Future<void> _confirm() async {
    final Map<String, dynamic> a = _found!;
    setState(() => _busy = true);
    try {
      final Map<String, dynamic> out = await ref.read(apiProvider).post('/v1/me/addresses', body: <String, dynamic>{
        'label': _label,
        'line1': _flat.text.trim().isEmpty ? asString(a['line']) : _flat.text.trim(),
        'line2': asString(a['locality']).isEmpty ? asString(a['line']) : asString(a['locality']),
        'landmark': _landmark.text.trim(),
        'city': asString(a['city']),
        'state_code': asString(a['state_code']),
        'pincode': asString(a['pincode']),
        'lat': a['lat'],
        'lng': a['lng'],
      });
      await ref.read(placeProvider.notifier).choose(Place.fromAddress(asMap(out['address'])));
      if (mounted) {
        context.go('/home');
      }
    } on ApiError catch (e) {
      setState(() => _error = e.message);
    } finally {
      if (mounted) {
        setState(() => _busy = false);
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    return Scaffold(
      body: SafeArea(
        child: ListView(padding: EdgeInsets.all(t.space.xl), children: <Widget>[
          Row(children: <Widget>[
            if (context.canPop()) HlIconButton(icon: FluentIcons.arrow_left_24_regular, label: tr('Back'), onPressed: () => context.pop()),
            const Spacer(),
          ]),
          const Center(child: MascotView(pose: MascotPose.selectAddress, size: 150, motion: MascotMotion.popIn)),
          Text(tr('Where should we deliver?'), style: t.type.title),
          SizedBox(height: t.space.xs),
          Text(tr('We use your location only to show the shops that deliver to you and to bring your order. It is never shared with stores.'),
              style: t.type.body.copyWith(color: t.colors.ink2)),
          SizedBox(height: t.space.xl),
          if (_found == null) ...<Widget>[
            PrimaryPill(label: tr('Use my current location'), icon: FluentIcons.my_location_24_regular, onPressed: _useCurrent, phase: _busy ? ButtonPhase.loading : ButtonPhase.idle),
            SizedBox(height: t.space.lg),
            HlSearchBar(hint: tr('Search your area or society'), controller: _query, onChanged: _search),
            if (_searchOff)
              Padding(
                padding: EdgeInsets.only(top: t.space.sm),
                child: Text(tr('Area search is not available yet. Tap Use my current location, then move the pin to your door and type your house and street.'),
                    style: t.type.caption),
              ),
            for (final Map<String, dynamic> p in _places)
              ListTile(
                contentPadding: EdgeInsets.zero,
                leading: Icon(FluentIcons.location_24_regular, color: t.colors.ink2),
                title: Text(asString(p['primary']), style: t.type.label),
                subtitle: Text(asString(p['secondary']), style: t.type.caption),
                onTap: () => _pickPlace(p),
              ),
            if (_saved.isNotEmpty) ...<Widget>[
              SizedBox(height: t.space.xl),
              Text(tr('Saved addresses'), style: t.type.heading),
              SizedBox(height: t.space.sm),
              for (final Map<String, dynamic> a in _saved)
                Padding(
                  padding: EdgeInsets.only(bottom: t.space.sm),
                  child: HlCard(
                    onTap: () async {
                      await ref.read(placeProvider.notifier).choose(Place.fromAddress(a));
                      if (context.mounted) {
                        context.go('/home');
                      }
                    },
                    semanticLabel: tr('Deliver to {label}', {'label': placeLabel(asString(a['label']))}),
                    child: Row(children: <Widget>[
                      IconBadge(icon: asString(a['label']) == 'Work' ? FluentIcons.briefcase_24_regular : FluentIcons.home_24_filled, colour: t.colors.accent, size: 40),
                      SizedBox(width: t.space.md),
                      Expanded(
                        child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
                          Text(placeLabel(asString(a['label'], 'Address')), style: t.type.label),
                          Text('${asString(a['line1'])}, ${asString(a['line2'])}', maxLines: 1, overflow: TextOverflow.ellipsis, style: t.type.caption),
                        ]),
                      ),
                    ]),
                  ),
                ),
            ],
          ] else
            _confirmCard(t),
          if (_error != null)
            Padding(
              padding: EdgeInsets.only(top: t.space.md),
              child: Text(_error!, style: t.type.caption.copyWith(color: t.colors.danger)),
            ),
        ]),
      ),
    );
  }

  /// _confirmCard asks for the flat and landmark before saving.
  Widget _confirmCard(HlThemeData t) {
    final Map<String, dynamic> a = _found!;
    // field draws one labelled input.
    Widget field(TextEditingController c, String hint) => Container(
          margin: EdgeInsets.only(top: t.space.sm),
          padding: EdgeInsets.symmetric(horizontal: t.space.lg),
          decoration: BoxDecoration(color: t.colors.surface, borderRadius: BorderRadius.circular(t.radius.md), border: Border.all(color: t.colors.hairline)),
          child: TextField(controller: c, style: t.type.body, decoration: InputDecoration(border: InputBorder.none, hintText: hint)),
        );
    final bool pin = _style != null && a['lat'] is num && a['lng'] is num;
    return Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
      if (pin) ...<Widget>[
        ClipRRect(
          borderRadius: BorderRadius.circular(t.radius.lg),
          child: SizedBox(
            height: 240,
            child: HlMap(
              key: ValueKey<int>(_picks),
              styleJson: _style!,
              center: LatLng((a['lat'] as num).toDouble(), (a['lng'] as num).toDouble()),
              zoom: 17,
              onPinMoved: _pinMoved,
              semanticLabel: tr('Map. Move the map to put the pin on your door.'),
            ),
          ),
        ),
        SizedBox(height: t.space.xs),
        Text(_pinNote ?? tr('Move the map to put the pin exactly on your door.'), style: t.type.caption.copyWith(color: t.colors.ink2)),
        SizedBox(height: t.space.md),
      ],
      HlCard(
        child: Row(children: <Widget>[
          const HlLottie(catalogueKey: 'cust.loc.pin_drop', size: 56),
          SizedBox(width: t.space.md),
          Expanded(
            child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
              Text(asString(a['locality'], asString(a['city'])), style: t.type.label),
              Text(asString(a['line']), style: t.type.caption),
            ]),
          ),
          SecondaryButton(label: tr('Change'), compact: true, onPressed: () => setState(() => _found = null)),
        ]),
      ),
      SizedBox(height: t.space.lg),
      field(_flat, tr('Flat / house no., building')),
      field(_landmark, tr('Landmark (helps the rider)')),
      SizedBox(height: t.space.md),
      Wrap(spacing: t.space.sm, children: <Widget>[
        for (final String l in <String>['Home', 'Work', 'Other']) HlChip(label: placeLabel(l), selected: _label == l, onTap: () => setState(() => _label = l)),
      ]),
      SizedBox(height: t.space.xl),
      PrimaryPill(label: tr('Confirm address'), onPressed: _confirm, phase: _busy ? ButtonPhase.loading : ButtonPhase.idle),
    ]);
  }
}
