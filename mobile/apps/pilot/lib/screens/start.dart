// Pilot start: the splash decides between sign-in, joining (a pilot not yet approved) and Duty.
// Joining: name, vehicle and home zone; the vehicle number; the documents the vehicle needs (photo
// taken with the camera, number and expiry); the basic training; then sending it all for review.

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:hl_kit/hl_kit.dart';

import '../state.dart';

/// zonesProvider lists the zones a pilot may choose as home ({id, name, city}).
final FutureProvider<List<Map<String, dynamic>>> zonesProvider =
    FutureProvider<List<Map<String, dynamic>>>((Ref ref) => ref.watch(apiProvider).getList('/v1/pilot/zones', 'zones'));

/// trainingRules are the basic training points every pilot confirms before review.
List<String> trainingRules() => <String>[
      tr('Pick up only with the store’s code, and hand over only with the customer’s code.'),
      tr('Never ask for or share phone numbers. Message the customer through the app.'),
      tr('Wear a helmet and follow traffic rules. No order is worth a risk.'),
      tr('Collect exactly the cash the app shows, and hand it to the store or deposit it the same day.'),
      tr('In danger, use SOS: it alerts the HyperLocall team with your location.'),
    ];

/// PilotSplash shows the brand while it works out the first page.
class PilotSplash extends ConsumerStatefulWidget {
  /// Creates the splash.
  const PilotSplash({super.key});

  @override
  ConsumerState<PilotSplash> createState() => _PilotSplashState();
}

/// _PilotSplashState decides where to go.
class _PilotSplashState extends ConsumerState<PilotSplash> {
  /// _next is the first page after the splash.
  String _next = '/duty';

  /// _ready completes when the decision is made.
  late final Future<void> _ready = _decide();

  /// _decide checks sign-in and whether the pilot is approved.
  Future<void> _decide() async {
    if (!ref.read(servicesProvider).signedIn) {
      _next = '/signin';
      return;
    }
    try {
      final Map<String, dynamic> me = await ref.read(meProvider.future);
      _next = asString(pilotOf(me)['onboarding']) == 'approved' ? '/duty' : '/join';
    } on ApiError catch (e) {
      // Offline: open Duty, which offers a retry; signed out: sign in again.
      _next = e.status == 401 ? '/signin' : '/duty';
    }
  }

  @override
  Widget build(BuildContext context) => AnimatedSplash(ready: _ready, onDone: () => context.go(_next));
}

/// PilotSignIn is the shared OTP sign-in for pilots.
class PilotSignIn extends ConsumerWidget {
  /// Creates the page.
  const PilotSignIn({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) => SignInScreen(
        services: ref.read(servicesProvider),
        headline: tr('Ride with\nyour neighbourhood.'),
        onSignedIn: (bool _) {
          ref.invalidate(meProvider);
          context.go('/');
        },
      );
}

/// JoinScreen walks a new pilot through joining and shows where the review stands.
class JoinScreen extends ConsumerStatefulWidget {
  /// Creates the page.
  const JoinScreen({super.key});

  @override
  ConsumerState<JoinScreen> createState() => _JoinScreenState();
}

/// _JoinScreenState holds the form fields.
class _JoinScreenState extends ConsumerState<JoinScreen> {
  /// _name is the pilot's name.
  final TextEditingController _name = TextEditingController();

  /// _plate is the vehicle registration number.
  final TextEditingController _plate = TextEditingController();

  /// _vehicle is the chosen vehicle class (null = as saved).
  String? _vehicle;

  /// _zone is the chosen home zone (null = as saved).
  int? _zone;

  /// _electric is true for an electric vehicle.
  bool _electric = false;

  /// _filled is true once the fields were filled from the saved profile.
  bool _filled = false;

  /// _working is true while a save runs.
  bool _working = false;

  @override
  void dispose() {
    _name.dispose();
    _plate.dispose();
    super.dispose();
  }

  /// _save runs one call and refreshes the profile.
  Future<void> _save(Future<void> Function() call, String done) async {
    setState(() => _working = true);
    try {
      await call();
      ref.invalidate(meProvider);
      if (mounted) {
        showHlToast(context, done);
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
    final AsyncValue<Map<String, dynamic>> me = ref.watch(meProvider);
    return Scaffold(
      body: me.when(
        loading: () => const Center(child: CircularProgressIndicator()),
        error: (Object e, _) => Center(child: HlErrorMessage(error: e, onRetry: () => ref.invalidate(meProvider))),
        data: (Map<String, dynamic> m) {
          final Map<String, dynamic> p = pilotOf(m);
          if (!_filled) {
            _filled = true;
            _name.text = asString(p['name']);
          }
          final String state = asString(p['onboarding'], 'applying');
          final bool editable = state == 'applying' || state == 'rejected';
          return RefreshIndicator(
            onRefresh: () => ref.refresh(meProvider.future),
            child: ListView(padding: EdgeInsets.fromLTRB(t.space.lg, MediaQuery.paddingOf(context).top + t.space.lg, t.space.lg, t.space.xxl), children: <Widget>[
              Row(children: <Widget>[
                Expanded(child: Text(tr('Join as a pilot'), style: t.type.display)),
                const BrandMark(size: 40),
              ]),
              SizedBox(height: t.space.md),
              _statusCard(t, state, asString(p['onboarding_note'])),
              if (editable) ...<Widget>[
                SizedBox(height: t.space.xl),
                ..._aboutYou(t, m, p),
                ..._vehicleNumber(t, m, p),
                SizedBox(height: t.space.xl),
                Text(tr('Documents'), style: t.type.heading),
                Text(tr('Take a clear photo of each one. They are stored encrypted and seen only by the review team.'), style: t.type.caption),
                for (final Map<String, dynamic> d in asMapList(m['documents'])) PilotDocumentTile(doc: d),
                SizedBox(height: t.space.xl),
                _training(t, p),
                SizedBox(height: t.space.xl),
                PrimaryPill(
                  label: tr('Send for review'),
                  icon: FluentIcons.send_24_regular,
                  phase: _working ? ButtonPhase.loading : ButtonPhase.idle,
                  onPressed: _working ? null : () => _save(() => ref.read(apiProvider).post('/v1/pilot/submit'), tr('Sent. We will tell you when it is checked.')),
                ),
              ],
              if (state == 'approved') ...<Widget>[
                SizedBox(height: t.space.lg),
                PrimaryPill(label: tr('Start riding'), icon: FluentIcons.vehicle_motorcycle_24_regular, onPressed: () => context.go('/duty')),
              ],
              SizedBox(height: t.space.lg),
              SecondaryButton(
                label: tr('Sign out'),
                icon: FluentIcons.sign_out_24_regular,
                onPressed: () async {
                  await ref.read(servicesProvider).signOut();
                  if (context.mounted) {
                    context.go('/signin');
                  }
                },
              ),
            ]),
          );
        },
      ),
    );
  }

  /// _statusCard says where the application stands.
  Widget _statusCard(HlThemeData t, String state, String note) {
    final (String lottie, String title, String body) = switch (state) {
      'submitted' => ('pilot.docs.review', tr('We are checking your documents'), tr('This usually takes a day or two. We will tell you as soon as it is done.')),
      'approved' => ('pilot.docs.approved', tr('You are approved'), tr('Go online from Duty whenever you want to ride.')),
      'rejected' => ('all.error', tr('Something needs fixing'), note.isEmpty ? tr('Please check the notes below and send again.') : note),
      'suspended' => ('all.error', tr('Your account is paused'), tr('Please contact pilot support.')),
      _ => ('pilot.docs.review', tr('Four short steps'), tr('Tell us about you, add your vehicle and documents, read the basics, then send it for review.')),
    };
    return HlCard(
      colour: t.colors.surface,
      child: Row(children: <Widget>[
        HlLottie(catalogueKey: lottie, size: 72, semanticLabel: title),
        SizedBox(width: t.space.md),
        Expanded(
          child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
            Text(title, style: t.type.heading.copyWith(color: t.colors.ink)),
            Text(body, style: t.type.caption.copyWith(color: t.colors.ink.withValues(alpha: 0.75))),
          ]),
        ),
      ]),
    );
  }

  /// _aboutYou is the name, vehicle class and home zone.
  List<Widget> _aboutYou(HlThemeData t, Map<String, dynamic> m, Map<String, dynamic> p) {
    final List<String> classes = (m['vehicle_classes'] as List<dynamic>? ?? <dynamic>[]).map((Object? v) => asString(v)).toList();
    final String vehicle = _vehicle ?? asString(p['vehicle_class']);
    final int? zone = _zone ?? (p['home_zone_id'] == null ? null : asInt(p['home_zone_id']));
    final List<Map<String, dynamic>> zones = ref.watch(zonesProvider).value ?? <Map<String, dynamic>>[];
    return <Widget>[
      Text(tr('About you'), style: t.type.heading),
      SizedBox(height: t.space.sm),
      HlField(controller: _name, hint: tr('Your full name'), maxLength: 100, example: 'Ravi Kumar'),
      SizedBox(height: t.space.sm),
      Text(tr('Your vehicle'), style: t.type.label),
      SizedBox(height: t.space.xs),
      Wrap(spacing: t.space.sm, runSpacing: t.space.sm, children: <Widget>[
        for (final String c in classes) HlChip(label: vehicleWords(c), icon: vehicleIcon(c), selected: vehicle == c, onTap: () => setState(() => _vehicle = c)),
      ]),
      SizedBox(height: t.space.md),
      Text(tr('Home zone'), style: t.type.label),
      SizedBox(height: t.space.xs),
      if (zones.isEmpty)
        Text(tr('No zones are open yet.'), style: t.type.caption)
      else
        Wrap(spacing: t.space.sm, runSpacing: t.space.sm, children: <Widget>[
          for (final Map<String, dynamic> z in zones)
            HlChip(label: '${asString(z['name'])}, ${asString(z['city'])}', selected: zone == asInt(z['id']), onTap: () => setState(() => _zone = asInt(z['id']))),
        ]),
      SizedBox(height: t.space.md),
      SecondaryButton(
        label: tr('Save'),
        icon: FluentIcons.checkmark_24_regular,
        onPressed: _working
            ? null
            : () => _save(
                  () => ref.read(apiProvider).patch('/v1/pilot/me', body: <String, dynamic>{
                    'name': _name.text.trim(),
                    if (vehicle.isNotEmpty) 'vehicle_class': vehicle,
                    'home_zone_id': ?zone,
                  }),
                  tr('Saved.'),
                ),
      ),
    ];
  }

  /// _vehicleNumber asks for the registration number (a bicycle needs none).
  List<Widget> _vehicleNumber(HlThemeData t, Map<String, dynamic> m, Map<String, dynamic> p) {
    final String vehicle = asString(p['vehicle_class']);
    if (vehicle.isEmpty || vehicle == 'bicycle') {
      return <Widget>[];
    }
    if (asBool(m['vehicle_on_file'])) {
      return <Widget>[
        SizedBox(height: t.space.lg),
        DocumentCard(title: tr('Vehicle number'), status: DocStatus.verified, detail: tr('On file for your {vehicle}', {'vehicle': vehicleWords(vehicle).toLowerCase()})),
      ];
    }
    return <Widget>[
      SizedBox(height: t.space.xl),
      Text(tr('Vehicle number'), style: t.type.heading),
      SizedBox(height: t.space.sm),
      HlField(
        controller: _plate,
        hint: tr('Like MH 12 AB 1234'),
        formatters: <TextInputFormatter>[FilteringTextInputFormatter.allow(RegExp(r'[A-Za-z0-9 ]'))],
        maxLength: 16,
      ),
      SizedBox(height: t.space.sm),
      HlChip(label: tr('Electric'), icon: FluentIcons.flash_24_regular, selected: _electric, onTap: () => setState(() => _electric = !_electric)),
      SizedBox(height: t.space.sm),
      SecondaryButton(
        label: tr('Save vehicle'),
        icon: FluentIcons.checkmark_24_regular,
        onPressed: _working
            ? null
            : () => _save(
                  () => ref.read(apiProvider).post('/v1/pilot/vehicles', body: <String, dynamic>{
                    'class': vehicle,
                    'registration_number': _plate.text.trim().toUpperCase(),
                    'is_electric': _electric,
                  }),
                  tr('Vehicle saved.'),
                ),
      ),
    ];
  }

  /// _training is the basic training card.
  Widget _training(HlThemeData t, Map<String, dynamic> p) {
    if (p['training_done_at'] != null) {
      return DocumentCard(title: tr('Basic training'), status: DocStatus.verified, detail: tr('Done'));
    }
    return HlCard(
      child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
        Text(tr('Basic training'), style: t.type.heading),
        SizedBox(height: t.space.sm),
        for (final String rule in trainingRules())
          Padding(
            padding: EdgeInsets.only(bottom: t.space.sm),
            child: Row(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
              Icon(FluentIcons.checkmark_circle_24_regular, size: 20, color: t.colors.success),
              SizedBox(width: t.space.sm),
              Expanded(child: Text(rule, style: t.type.body)),
            ]),
          ),
        SizedBox(height: t.space.sm),
        PrimaryPill(
          label: tr('I have read and understood'),
          icon: FluentIcons.hat_graduation_24_regular,
          phase: _working ? ButtonPhase.loading : ButtonPhase.idle,
          onPressed: _working ? null : () => _save(() => ref.read(apiProvider).post('/v1/pilot/training/complete', body: <String, dynamic>{'module': 'basic'}), tr('Training done.')),
        ),
      ]),
    );
  }
}

/// PilotDocumentTile is one required document with its check state; a missing, refused or expired
/// one opens the upload sheet. Used while joining and on the Me page.
class PilotDocumentTile extends StatelessWidget {
  /// PilotDocumentTile shows [doc] from /v1/pilot/me's documents.
  const PilotDocumentTile({super.key, required this.doc});

  /// doc is {kind, label, status, expires_on, note}.
  final Map<String, dynamic> doc;

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = HlTheme.of(context);
    final Map<String, dynamic> d = doc;
    final String status = asString(d['status']);
    final bool canUpload = status == 'missing' || status == 'rejected' || status == 'expired';
    final String detail = switch (status) {
      'missing' => tr('Not added yet'),
      'submitted' => tr('Waiting for review'),
      'verified' => d['expires_on'] == null ? tr('Checked') : tr('Checked · valid until {date}', {'date': asString(d['expires_on'])}),
      'expired' => tr('Expired: add the new one'),
      'rejected' => asString(d['note'], tr('Not accepted: add it again')),
      _ => status,
    };
    return Padding(
      padding: EdgeInsets.only(top: t.space.sm),
      child: DocumentCard(
        title: asString(d['label']),
        status: docStatusFrom(status),
        detail: detail,
        onTap: canUpload ? () => showHlSheet<void>(context, builder: (BuildContext c) => _DocumentSheet(doc: d)) : null,
      ),
    );
  }
}

/// _DocumentSheet adds one document: its number, its expiry when needed, and a camera photo.
class _DocumentSheet extends ConsumerStatefulWidget {
  /// Creates the sheet.
  const _DocumentSheet({required this.doc});

  /// doc is the required document ({kind, label, needs_expiry, ...}).
  final Map<String, dynamic> doc;

  @override
  ConsumerState<_DocumentSheet> createState() => _DocumentSheetState();
}

/// _DocumentSheetState holds the fields.
class _DocumentSheetState extends ConsumerState<_DocumentSheet> {
  /// _number is the document number (only its last four characters are kept as a hint).
  final TextEditingController _number = TextEditingController();

  /// _expires is the chosen expiry date.
  DateTime? _expires;

  /// _working is true while the photo uploads.
  bool _working = false;

  @override
  void dispose() {
    _number.dispose();
    super.dispose();
  }

  /// _pickExpiry opens a calendar of future dates.
  Future<void> _pickExpiry() async {
    final DateTime today = DateTime.now();
    final DateTime? d = await showDatePicker(
      context: context,
      firstDate: today.add(const Duration(days: 1)),
      lastDate: DateTime(today.year + 30),
      initialDate: _expires ?? today.add(const Duration(days: 365)),
    );
    if (d != null) {
      setState(() => _expires = d);
    }
  }

  /// _upload takes the photo and sends the document.
  Future<void> _upload() async {
    final bool needsExpiry = asBool(widget.doc['needs_expiry']);
    if (needsExpiry && _expires == null) {
      showHlToast(context, tr('Choose the expiry date first.'), error: true);
      return;
    }
    final HlServices s = ref.read(servicesProvider);
    final TakenPhoto? photo = await s.camera.take();
    if (photo == null) {
      return;
    }
    setState(() => _working = true);
    try {
      final DateTime? e = _expires;
      await s.api.postForm('/v1/pilot/documents', bytes: photo.bytes, filename: photo.name, fields: <String, String>{
        'kind': asString(widget.doc['kind']),
        'number': _number.text.trim(),
        if (e != null) 'expires_on': '${e.year.toString().padLeft(4, '0')}-${e.month.toString().padLeft(2, '0')}-${e.day.toString().padLeft(2, '0')}',
      });
      ref.invalidate(meProvider);
      if (mounted) {
        showHlToast(context, tr('Added. It will be checked soon.'));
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
    final bool needsExpiry = asBool(widget.doc['needs_expiry']);
    final bool hasNumber = asString(widget.doc['kind']) != 'photo';
    return Padding(
      padding: EdgeInsets.fromLTRB(t.space.xl, t.space.xl, t.space.xl, t.space.xl + MediaQuery.viewInsetsOf(context).bottom),
      child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
        Text(asString(widget.doc['label']), style: t.type.title),
        SizedBox(height: t.space.md),
        if (hasNumber) ...<Widget>[
          HlField(controller: _number, hint: tr('Document number'), formatters: <TextInputFormatter>[FilteringTextInputFormatter.allow(RegExp(r'[A-Za-z0-9 -]'))], maxLength: 32, example: 'MH1220190012345', note: tr('Type it exactly as printed on the card.')),
          SizedBox(height: t.space.sm),
        ],
        if (needsExpiry) ...<Widget>[
          SecondaryButton(
            label: _expires == null ? tr('Choose expiry date') : tr('Valid until {date}', {'date': '${formatDate(_expires!)} ${_expires!.year}'}),
            icon: FluentIcons.calendar_24_regular,
            onPressed: _pickExpiry,
          ),
          SizedBox(height: t.space.sm),
        ],
        SizedBox(height: t.space.sm),
        PrimaryPill(label: tr('Take photo and add'), icon: FluentIcons.camera_24_regular, phase: _working ? ButtonPhase.loading : ButtonPhase.idle, onPressed: _working ? null : _upload),
      ]),
    );
  }
}
