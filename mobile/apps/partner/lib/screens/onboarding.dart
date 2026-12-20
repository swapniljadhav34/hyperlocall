// Onboarding: a new business chooses what it does (only services the Admin switch shows — an off
// service is not an option), registers, then works through one checklist: the shop and its pin
// (stores only), the shop's own UPI ID (confirmed with a code), PAN and bank account, the licences
// its service needs (photo + number), and Submit. HyperLocall checks everything before the shop goes
// live; the checklist says plainly what is still missing.

import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:geolocator/geolocator.dart';
import 'package:go_router/go_router.dart';
import 'package:hl_kit/hl_kit.dart';

import '../state.dart';
import '../ui.dart';

/// entityTypes are the legal forms the server knows (they decide the 194-O exemption).
const List<String> entityTypes = <String>['individual', 'huf', 'firm', 'llp', 'company', 'other'];

/// entityWords names a legal form.
String entityWords(String e) => switch (e) {
      'individual' => tr('Just me (individual)'),
      'huf' => tr('Family business (HUF)'),
      'firm' => tr('Partnership firm'),
      'llp' => tr('LLP'),
      'company' => tr('Company'),
      _ => tr('Other'),
    };

/// ShopLocator finds where the owner is standing (the shop's pin); tests replace it.
abstract class ShopLocator {
  /// locate returns the latitude and longitude, or null when it cannot.
  Future<(double, double)?> locate();
}

/// GpsShopLocator asks the phone's GPS once.
class GpsShopLocator implements ShopLocator {
  @override
  Future<(double, double)?> locate() async {
    try {
      LocationPermission p = await Geolocator.checkPermission();
      if (p == LocationPermission.denied) {
        p = await Geolocator.requestPermission();
      }
      if (p == LocationPermission.denied || p == LocationPermission.deniedForever) {
        return null;
      }
      final Position pos = await Geolocator.getCurrentPosition(locationSettings: const LocationSettings(accuracy: LocationAccuracy.high));
      return (pos.latitude, pos.longitude);
    } on Exception {
      return null;
    }
  }
}

/// shopLocatorProvider gives the locator (tests override it).
final Provider<ShopLocator> shopLocatorProvider = Provider<ShopLocator>((Ref ref) => GpsShopLocator());

/// JoinScreen registers a new business: what it does, then its names and legal form.
class JoinScreen extends ConsumerStatefulWidget {
  /// Creates the page.
  const JoinScreen({super.key});

  @override
  ConsumerState<JoinScreen> createState() => _JoinScreenState();
}

/// _JoinScreenState holds the choices.
class _JoinScreenState extends ConsumerState<JoinScreen> {
  /// _types is the list of business types the switchboard offers.
  late Future<List<Map<String, dynamic>>> _types = _fetch();

  /// _type is the chosen business type (none until the person picks).
  String? _type;

  /// _entity is the chosen legal form (none until the person picks).
  String? _entity;

  /// _name, _legal and _owner are typed by the person.
  final TextEditingController _name = TextEditingController(), _legal = TextEditingController(), _owner = TextEditingController();

  /// _busy is true while registering.
  bool _busy = false;

  @override
  void dispose() {
    _name.dispose();
    _legal.dispose();
    _owner.dispose();
    super.dispose();
  }

  /// _fetch reads the business types.
  Future<List<Map<String, dynamic>>> _fetch() => ref.read(apiProvider).getList('/v1/partner/business-types', 'business_types');

  /// _register creates the business and opens the checklist.
  Future<void> _register() async {
    setState(() => _busy = true);
    try {
      final Map<String, dynamic> out = await ref.read(apiProvider).post('/v1/partner/register', body: <String, dynamic>{
        'business_type': _type,
        'display_name': _name.text.trim(),
        'legal_name': _legal.text.trim(),
        'owner_name': _owner.text.trim(),
        'entity_type': _entity,
      });
      await adoptTokens(ref, out);
      if (mounted) {
        context.go('/setup');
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

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final String? reason = _type == null
        ? tr('Choose what you do')
        : (_name.text.trim().length < 2 ? tr('Add your business name') : (_entity == null ? tr('Choose the legal form') : null));
    return HlPage(
      title: tr('Join HyperLocall'),
      onBack: () => context.go('/'),
      bottom: PrimaryPill(
        label: tr('Register my business'),
        phase: _busy ? ButtonPhase.loading : ButtonPhase.idle,
        disabledReason: reason,
        onPressed: reason != null || _busy ? null : _register,
      ),
      body: HlLoaded<List<Map<String, dynamic>>>(
        future: _types,
        onRetry: () => setState(() { _types = _fetch(); }),
        builder: (BuildContext c, List<Map<String, dynamic>> types) => ListView(padding: EdgeInsets.fromLTRB(t.space.lg, 0, t.space.lg, t.space.xxl), children: <Widget>[
          Text(tr('What do you do?'), style: t.type.heading),
          SizedBox(height: t.space.sm),
          if (types.isEmpty) Text(tr('No new businesses are being added right now. Please check again soon.'), style: t.type.body),
          GridView.count(
            crossAxisCount: 3,
            shrinkWrap: true,
            physics: const NeverScrollableScrollPhysics(),
            mainAxisSpacing: t.space.sm,
            crossAxisSpacing: t.space.sm,
            childAspectRatio: 0.9 / MediaQuery.textScalerOf(context).scale(1).clamp(1.0, 1.3),
            children: <Widget>[
              for (final Map<String, dynamic> b in types)
                HlCard(
                  key: ValueKey<String>('type-${asString(b['key'])}'),
                  colour: _type == asString(b['key']) ? t.colors.tint(t.colors.accent, 0.16) : t.colors.surface,
                  onTap: () => setState(() => _type = asString(b['key'])),
                  semanticLabel: serviceName(b),
                  child: Column(mainAxisAlignment: MainAxisAlignment.center, children: <Widget>[
                    IconBadge(icon: serviceIcon(asString(b['key'])), colour: t.colors.accent, size: 40),
                    SizedBox(height: t.space.xs),
                    Text(serviceName(b), textAlign: TextAlign.center, maxLines: 2, overflow: TextOverflow.ellipsis, style: t.type.caption),
                  ]),
                ),
            ],
          ),
          SizedBox(height: t.space.lg),
          Text(tr('About your business'), style: t.type.heading),
          TextBox(controller: _name, label: tr('Business name customers see'), example: 'Sharma General Store', max: 80, onChanged: (_) => setState(() {})),
          TextBox(controller: _legal, label: tr('Legal name (as on PAN or GST, optional)'), example: 'Sharma Traders', max: 120),
          TextBox(controller: _owner, label: tr('Owner\'s name (optional)'), example: 'Ramesh Sharma', max: 100),
          SizedBox(height: t.space.lg),
          Text(tr('Legal form'), style: t.type.heading),
          Text(tr('This decides some tax rules on your payouts. Ask your CA if unsure.'), style: t.type.caption),
          SizedBox(height: t.space.sm),
          Wrap(spacing: t.space.sm, runSpacing: t.space.sm, children: <Widget>[
            for (final String e in entityTypes) HlChip(label: entityWords(e), selected: _entity == e, onTap: () => setState(() => _entity = e)),
          ]),
        ]),
      ),
    );
  }
}

/// SetupScreen is the onboarding checklist for a business that is not live yet.
class SetupScreen extends ConsumerStatefulWidget {
  /// Creates the page.
  const SetupScreen({super.key});

  @override
  ConsumerState<SetupScreen> createState() => _SetupScreenState();
}

/// _SetupState is everything the checklist needs, read together.
typedef _SetupState = ({Map<String, dynamic> needs, Map<String, dynamic> kyc, List<Map<String, dynamic>> licences, Map<String, dynamic> store});

/// _SetupScreenState loads the checklist and runs its steps.
class _SetupScreenState extends ConsumerState<SetupScreen> {
  /// _load is the checklist request.
  late Future<_SetupState> _load = _fetch();

  /// _busy is true while submitting.
  bool _busy = false;

  /// _fetch reads the requirements, KYC, licences and (when there is one) the store.
  Future<_SetupState> _fetch() async {
    final HlApi api = ref.read(apiProvider);
    final Map<String, dynamic> me = await ref.read(meProvider.future);
    final List<Object> out = await Future.wait(<Future<Object>>[
      api.get('/v1/partner/requirements'),
      api.get('/v1/partner/kyc'),
      api.getList('/v1/partner/licences', 'licences'),
      if (asString(me['store_id']).isNotEmpty) api.get('/v1/partner/store'),
    ]);
    return (
      needs: out[0] as Map<String, dynamic>,
      kyc: asMap((out[1] as Map<String, dynamic>)['kyc']),
      licences: out[2] as List<Map<String, dynamic>>,
      store: out.length > 3 ? asMap((out[3] as Map<String, dynamic>)['store']) : <String, dynamic>{},
    );
  }

  /// _reload reads everything again.
  void _reload() {
    ref.invalidate(meProvider);
    setState(() { _load = _fetch(); });
  }

  /// _sheet opens a step's form and reloads when it saved.
  Future<void> _sheet(Widget form) async {
    final bool? saved = await showHlSheet<bool>(context, builder: (BuildContext c) => form);
    if (saved == true) {
      _reload();
    }
  }

  /// _submit sends the business for review.
  Future<void> _submit() async {
    setState(() => _busy = true);
    try {
      await ref.read(apiProvider).post('/v1/partner/submit');
      if (mounted) {
        showHlToast(context, tr('Sent for review. We will call you if anything is missing.'));
      }
      _reload();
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

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final Map<String, dynamic> me = ref.watch(meProvider).value ?? <String, dynamic>{};
    final bool professional = asString(me['role']) == 'professional';
    final String status = asString(me['partner_status']);
    final bool sent = <String>{'submitted', 'in_review', 'approved'}.contains(status);
    return Scaffold(
      body: SafeArea(
        child: HlLoaded<_SetupState>(
          future: _load,
          onRetry: _reload,
          builder: (BuildContext c, _SetupState s) {
            final bool hasStore = asString(me['store_id']).isNotEmpty;
            final bool upi = asString(s.store['upi_vpa']).isNotEmpty;
            final bool kyc = asString(s.kyc['pan_hint']).isNotEmpty && asString(s.kyc['account_hint']).isNotEmpty;
            final List<Map<String, dynamic>> reqs = asMapList(s.needs['licences']);
            Map<String, dynamic>? licenceFor(String kind) =>
                s.licences.where((Map<String, dynamic> l) => asString(l['kind']) == kind && asString(l['status']) != 'rejected').firstOrNull;
            final bool licencesDone = reqs.every((Map<String, dynamic> r) => !asBool(r['required']) || licenceFor(asString(r['kind'])) != null);
            final bool ready = (professional || (hasStore && upi)) && kyc && licencesDone;
            return ListView(padding: EdgeInsets.all(t.space.xl), children: <Widget>[
              Row(children: <Widget>[const BrandMark(size: 40), SizedBox(width: t.space.sm), const Wordmark(size: 20)]),
              SizedBox(height: t.space.xl),
              Text(asString(me['business_name'], tr('Your business')), style: t.type.display),
              SizedBox(height: t.space.sm),
              StatusPill(key: const ValueKey<String>('partner-status'), text: partnerStatusWords(status), colour: status == 'rejected' ? t.colors.danger : t.colors.warning),
              SizedBox(height: t.space.md),
              Text(
                sent ? tr('HyperLocall is checking your papers. Your shop goes live once everything is verified.') : tr('Finish these steps, then send them for review.'),
                style: t.type.body,
              ),
              if (!professional) ...<Widget>[
                _Step(
                  key: const ValueKey<String>('step-shop'),
                  done: hasStore,
                  title: tr('Your shop and its pin'),
                  detail: hasStore ? asString(s.store['address']) : tr('Stand inside your shop to place its pin.'),
                  onTap: hasStore ? null : () => _sheet(const _ShopForm()),
                ),
                _Step(
                  key: const ValueKey<String>('step-upi'),
                  done: upi,
                  title: tr('Your shop\'s UPI ID'),
                  detail: upi ? asString(s.store['upi_vpa']) : tr('Customers pay you here directly. We confirm it with a code.'),
                  onTap: hasStore ? () => _sheet(const UpiForm()) : null,
                ),
              ],
              _Step(
                key: const ValueKey<String>('step-kyc'),
                done: kyc,
                title: tr('PAN and bank account'),
                detail: kyc ? '${asString(s.kyc['pan_hint'])} · ${asString(s.kyc['account_hint'])}' : tr('For tax records and payouts. Stored sealed; only hints are shown.'),
                onTap: () => _sheet(const _KycForm()),
              ),
              SizedBox(height: t.space.lg),
              Text(tr('Licences'), style: t.type.heading),
              if (reqs.isEmpty) Text(tr('Your service needs no licence here.'), style: t.type.caption),
              for (final Map<String, dynamic> r in reqs)
                Padding(
                  padding: EdgeInsets.only(top: t.space.sm),
                  child: LicenceRow(requirement: r, licence: licenceFor(asString(r['kind'])), onAdd: () => _sheet(LicenceForm(requirement: r))),
                ),
              SizedBox(height: t.space.xl),
              if (!sent)
                PrimaryPill(
                  key: const ValueKey<String>('submit'),
                  label: tr('Send for review'),
                  phase: _busy ? ButtonPhase.loading : ButtonPhase.idle,
                  disabledReason: ready ? null : tr('Finish the steps above first'),
                  onPressed: ready && !_busy ? _submit : null,
                ),
              if (status == 'approved' && hasStore)
                PrimaryPill(label: tr('Open my shop'), onPressed: () => context.go('/today')),
              SizedBox(height: t.space.md),
              SecondaryButton(label: tr('Check again'), icon: FluentIcons.arrow_clockwise_24_regular, onPressed: _reload),
              SizedBox(height: t.space.sm),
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
            ]);
          },
        ),
      ),
    );
  }
}

/// partnerStatusWords names a business's review status.
String partnerStatusWords(String s) => switch (s) {
      'draft' => tr('Not sent yet'),
      'submitted' || 'in_review' => tr('Being checked'),
      'approved' => tr('Approved'),
      'rejected' => tr('Needs changes'),
      'suspended' => tr('Paused by HyperLocall'),
      _ => tr('Getting started'),
    };

/// _Step is one checklist line: done or not, and the form that does it.
class _Step extends StatelessWidget {
  /// Creates the line.
  const _Step({super.key, required this.done, required this.title, required this.detail, this.onTap});

  /// done is true when the step is finished.
  final bool done;

  /// title names the step.
  final String title;

  /// detail says what it is or what was saved.
  final String detail;

  /// onTap opens the step's form (null when it cannot be done yet).
  final VoidCallback? onTap;

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    return Padding(
      padding: EdgeInsets.only(top: t.space.md),
      child: HlCard(
        onTap: onTap,
        semanticLabel: title,
        child: Row(children: <Widget>[
          Icon(done ? FluentIcons.checkmark_circle_24_filled : FluentIcons.radio_button_24_regular, color: done ? t.colors.success : t.colors.muted),
          SizedBox(width: t.space.md),
          Expanded(
            child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
              Text(title, style: t.type.label),
              Text(detail, maxLines: 2, overflow: TextOverflow.ellipsis, style: t.type.caption),
            ]),
          ),
          if (onTap != null) Icon(FluentIcons.chevron_right_24_regular, color: t.colors.ink2),
        ]),
      ),
    );
  }
}

/// LicenceRow is one licence the service needs, with its status and Add.
class LicenceRow extends StatelessWidget {
  /// Creates the row.
  const LicenceRow({super.key, required this.requirement, required this.licence, required this.onAdd});

  /// requirement is the service's need ({kind, label, required, note}).
  final Map<String, dynamic> requirement;

  /// licence is the latest licence of this kind, or null.
  final Map<String, dynamic>? licence;

  /// onAdd opens the form.
  final VoidCallback onAdd;

  @override
  Widget build(BuildContext context) {
    final Map<String, dynamic>? l = licence;
    final String status = asString(l?['status']);
    final DocStatus doc = switch (status) {
      'verified' => DocStatus.verified,
      'submitted' => DocStatus.review,
      'rejected' => DocStatus.rejected,
      _ => DocStatus.missing,
    };
    final String need = asBool(requirement['required']) ? tr('Required') : tr('Optional');
    return DocumentCard(
      key: ValueKey<String>('licence-${asString(requirement['kind'])}'),
      title: asString(requirement['label']),
      status: doc,
      detail: l == null
          ? '$need${asString(requirement['note']).isEmpty ? '' : ' — ${asString(requirement['note'])}'}'
          : '${asString(l['number'])}${asString(l['status_note']).isEmpty ? '' : ' — ${asString(l['status_note'])}'}',
      onTap: status == 'verified' || status == 'submitted' ? null : onAdd,
    );
  }
}

/// _ShopForm creates the store: name, address, and the pin where the owner stands.
class _ShopForm extends ConsumerStatefulWidget {
  /// Creates the form.
  const _ShopForm();

  @override
  ConsumerState<_ShopForm> createState() => _ShopFormState();
}

/// _ShopFormState holds the shop's details.
class _ShopFormState extends ConsumerState<_ShopForm> {
  /// _name and _address are typed by the owner.
  final TextEditingController _name = TextEditingController(), _address = TextEditingController();

  /// _pin is the located point, and _cityId the city it is in (0 = not served).
  (double, double)? _pin;

  /// _cityId is the HyperLocall city at the pin.
  int _cityId = 0;

  /// _busy is true while locating or saving.
  bool _busy = false;

  @override
  void dispose() {
    _name.dispose();
    _address.dispose();
    super.dispose();
  }

  /// _locate finds the pin and its city.
  Future<void> _locate() async {
    setState(() => _busy = true);
    final (double, double)? pin = await ref.read(shopLocatorProvider).locate();
    int city = 0;
    if (pin != null) {
      try {
        final Map<String, dynamic> out = await ref.read(apiProvider).get('/v1/services/visible', query: <String, Object?>{'lat': pin.$1, 'lng': pin.$2});
        city = asInt(out['city_id']);
      } on ApiError catch (_) {
        city = 0;
      }
    }
    if (mounted) {
      setState(() {
        _busy = false;
        _pin = pin;
        _cityId = city;
      });
      if (pin == null) {
        showHlToast(context, tr('Could not read your location. Turn on location and try again.'), error: true);
      }
    }
  }

  /// _save creates the store.
  Future<void> _save() async {
    setState(() => _busy = true);
    try {
      final Map<String, dynamic> out = await ref.read(apiProvider).post('/v1/partner/stores', body: <String, dynamic>{
        'name': _name.text.trim(),
        'address': _address.text.trim(),
        'lat': _pin!.$1,
        'lng': _pin!.$2,
        'city_id': _cityId,
      });
      await adoptTokens(ref, out);
      if (mounted) {
        Navigator.of(context).pop(true);
      }
    } on ApiError catch (e) {
      if (mounted) {
        setState(() => _busy = false);
        showHlToast(context, e.message, error: true);
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final String? reason = _name.text.trim().length < 2
        ? tr('Add the shop name')
        : (_address.text.trim().length < 5 ? tr('Add the address') : (_pin == null ? tr('Place the pin first') : (_cityId == 0 ? tr('HyperLocall is not in this area yet') : null)));
    return Padding(
      padding: EdgeInsets.fromLTRB(t.space.xl, t.space.lg, t.space.xl, t.space.xl + MediaQuery.viewInsetsOf(context).bottom),
      child: SingleChildScrollView(
        child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
          Text(tr('Your shop'), style: t.type.title),
          TextBox(controller: _name, label: tr('Shop name'), max: 80, example: 'Sharma General Store', onChanged: (_) => setState(() {})),
          TextBox(controller: _address, label: tr('Address (shop no., building, road)'), example: tr('Shop 4, Sai Plaza, MG Road'), max: 300, onChanged: (_) => setState(() {})),
          SizedBox(height: t.space.md),
          SecondaryButton(
            key: const ValueKey<String>('locate'),
            label: _pin == null ? tr('Place the pin where I stand') : tr('Pin placed — place again'),
            icon: FluentIcons.my_location_24_regular,
            onPressed: _busy ? null : _locate,
          ),
          if (_pin != null && _cityId == 0)
            Text(tr('HyperLocall is not in this area yet. We will tell you when it opens.'), style: t.type.caption.copyWith(color: t.colors.danger)),
          SizedBox(height: t.space.lg),
          PrimaryPill(label: tr('Save shop'), phase: _busy ? ButtonPhase.loading : ButtonPhase.idle, disabledReason: reason, onPressed: reason != null || _busy ? null : _save),
        ]),
      ),
    );
  }
}

/// UpiForm sets the shop's own UPI ID: a code is sent to the owner, then the ID is saved with it.
class UpiForm extends ConsumerStatefulWidget {
  /// Creates the form.
  const UpiForm({super.key});

  @override
  ConsumerState<UpiForm> createState() => _UpiFormState();
}

/// _UpiFormState holds the UPI ID, payee name and the code.
class _UpiFormState extends ConsumerState<UpiForm> {
  /// _vpa, _payee and _code are typed by the owner.
  final TextEditingController _vpa = TextEditingController(), _payee = TextEditingController(), _code = TextEditingController();

  /// _sent is true once the code was sent.
  bool _sent = false;

  /// _busy is true while a call runs.
  bool _busy = false;

  @override
  void dispose() {
    _vpa.dispose();
    _payee.dispose();
    _code.dispose();
    super.dispose();
  }

  /// _run runs one call and reports its error.
  Future<bool> _run(Future<void> Function() call) async {
    setState(() => _busy = true);
    try {
      await call();
      return true;
    } on ApiError catch (e) {
      // This number is not connected to Telegram any more: open the bot; the code follows there.
      final String link = telegramLinkOf(e);
      if (link.isNotEmpty) {
        await openExternal(link);
        if (mounted) {
          showHlToast(context, e.message);
        }
        return true;
      }
      if (mounted) {
        showHlToast(context, e.message, error: true);
      }
      return false;
    } finally {
      if (mounted) {
        setState(() => _busy = false);
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final bool vpaOk = RegExp(r'^[a-zA-Z0-9._-]{2,256}@[a-zA-Z]{2,64}$').hasMatch(_vpa.text.trim());
    return Padding(
      padding: EdgeInsets.fromLTRB(t.space.xl, t.space.lg, t.space.xl, t.space.xl + MediaQuery.viewInsetsOf(context).bottom),
      child: SingleChildScrollView(
        child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
          Text(tr('Your shop\'s UPI ID'), style: t.type.title),
          Text(tr('Customers who pay by UPI pay this ID directly. HyperLocall never holds your money.'), style: t.type.caption),
          TextBox(controller: _vpa, label: tr('UPI ID (name@bank)'), example: 'sharmastore@okhdfc', max: 100, onChanged: (_) => setState(() {})),
          TextBox(controller: _payee, label: tr('Name on the UPI account'), example: 'Ramesh Sharma', max: 80),
          if (_sent) TextBox(controller: _code, label: tr('Code we sent you'), example: '123456', keyboard: TextInputType.number, max: 8, onChanged: (_) => setState(() {})),
          SizedBox(height: t.space.lg),
          if (!_sent)
            PrimaryPill(
              label: tr('Send me a code'),
              phase: _busy ? ButtonPhase.loading : ButtonPhase.idle,
              disabledReason: vpaOk ? null : tr('Check the UPI ID'),
              onPressed: !vpaOk || _busy
                  ? null
                  : () async {
                      if (await _run(() => ref.read(apiProvider).post('/v1/partner/store/upi/code'))) {
                        setState(() => _sent = true);
                      }
                    },
            )
          else
            PrimaryPill(
              label: tr('Save UPI ID'),
              phase: _busy ? ButtonPhase.loading : ButtonPhase.idle,
              disabledReason: _code.text.trim().length >= 4 ? null : tr('Enter the code'),
              onPressed: _code.text.trim().length < 4 || _busy
                  ? null
                  : () async {
                      final bool ok = await _run(() => ref.read(apiProvider).put('/v1/partner/store/upi',
                          body: <String, dynamic>{'vpa': _vpa.text.trim(), 'payee_name': _payee.text.trim(), 'code': _code.text.trim()}));
                      if (ok && context.mounted) {
                        ref.invalidate(storeProvider);
                        Navigator.of(context).pop(true);
                      }
                    },
            ),
        ]),
      ),
    );
  }
}

/// _KycForm saves PAN, GSTIN and the bank account (sealed on the server; only hints come back).
class _KycForm extends ConsumerStatefulWidget {
  /// Creates the form.
  const _KycForm();

  @override
  ConsumerState<_KycForm> createState() => _KycFormState();
}

/// _KycFormState holds the typed details.
class _KycFormState extends ConsumerState<_KycForm> {
  /// The typed details.
  final TextEditingController _pan = TextEditingController(),
      _gstin = TextEditingController(),
      _account = TextEditingController(),
      _ifsc = TextEditingController(),
      _holder = TextEditingController();

  /// _busy is true while saving.
  bool _busy = false;

  @override
  void dispose() {
    for (final TextEditingController c in <TextEditingController>[_pan, _gstin, _account, _ifsc, _holder]) {
      c.dispose();
    }
    super.dispose();
  }

  /// _save sends the details.
  Future<void> _save() async {
    setState(() => _busy = true);
    try {
      await ref.read(apiProvider).put('/v1/partner/kyc', body: <String, dynamic>{
        'pan': _pan.text.trim().toUpperCase(),
        'gstin': _gstin.text.trim().toUpperCase(),
        'account_number': _account.text.trim(),
        'ifsc': _ifsc.text.trim().toUpperCase(),
        'account_holder': _holder.text.trim(),
      });
      if (mounted) {
        Navigator.of(context).pop(true);
      }
    } on ApiError catch (e) {
      if (mounted) {
        setState(() => _busy = false);
        showHlToast(context, e.message, error: true);
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final bool ok = RegExp(r'^[A-Za-z]{5}[0-9]{4}[A-Za-z]$').hasMatch(_pan.text.trim()) &&
        RegExp(r'^[0-9]{9,18}$').hasMatch(_account.text.trim()) &&
        RegExp(r'^[A-Za-z]{4}0[A-Za-z0-9]{6}$').hasMatch(_ifsc.text.trim());
    return Padding(
      padding: EdgeInsets.fromLTRB(t.space.xl, t.space.lg, t.space.xl, t.space.xl + MediaQuery.viewInsetsOf(context).bottom),
      child: SingleChildScrollView(
        child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
          Text(tr('PAN and bank account'), style: t.type.title),
          EncryptionNote(text: tr('Sealed on our servers. Only the last digits are ever shown again.')),
          TextBox(controller: _pan, label: tr('PAN'), example: 'ABCDE1234F', note: tr('10 letters and numbers, printed on your PAN card.'), max: 10, onChanged: (_) => setState(() {})),
          TextBox(controller: _gstin, label: tr('GSTIN (if registered)'), example: '27ABCDE1234F1Z5', note: tr('15 letters and numbers. Leave empty if you have no GST number.'), max: 15),
          TextBox(controller: _account, label: tr('Bank account number'), example: '50100123456789', keyboard: TextInputType.number, max: 18, obscure: true, onChanged: (_) => setState(() {})),
          TextBox(controller: _ifsc, label: tr('IFSC'), example: 'HDFC0001234', note: tr('11 letters and numbers, printed on your cheque book.'), max: 11, onChanged: (_) => setState(() {})),
          TextBox(controller: _holder, label: tr('Account holder\'s name'), example: 'Ramesh Sharma', max: 100),
          SizedBox(height: t.space.lg),
          PrimaryPill(
            label: tr('Save'),
            phase: _busy ? ButtonPhase.loading : ButtonPhase.idle,
            disabledReason: ok ? null : tr('Check the PAN, account number and IFSC'),
            onPressed: !ok || _busy ? null : _save,
          ),
        ]),
      ),
    );
  }
}

/// LicenceForm adds one licence: a photo of the paper, its number and its expiry date.
class LicenceForm extends ConsumerStatefulWidget {
  /// Creates the form.
  const LicenceForm({super.key, required this.requirement});

  /// requirement is the licence kind being added.
  final Map<String, dynamic> requirement;

  @override
  ConsumerState<LicenceForm> createState() => _LicenceFormState();
}

/// _LicenceFormState holds the licence.
class _LicenceFormState extends ConsumerState<LicenceForm> {
  /// _number is the licence number.
  final TextEditingController _number = TextEditingController();

  /// _expires is the expiry date (optional).
  DateTime? _expires;

  /// _documentId is the uploaded photo of the paper.
  String? _documentId;

  /// _busy is true while uploading or saving.
  bool _busy = false;

  @override
  void dispose() {
    _number.dispose();
    super.dispose();
  }

  /// _photo takes the paper's photo and stores it in the sealed vault.
  Future<void> _photo() async {
    final TakenPhoto? photo = await ref.read(servicesProvider).camera.take();
    if (photo == null) {
      return;
    }
    setState(() => _busy = true);
    try {
      final Map<String, dynamic> out = await ref.read(apiProvider).postForm('/v1/partner/documents',
          fields: <String, String>{'kind': asString(widget.requirement['kind'])}, bytes: photo.bytes, filename: photo.name);
      setState(() => _documentId = asString(asMap(out['document'])['id']));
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

  /// _save adds the licence.
  Future<void> _save() async {
    setState(() => _busy = true);
    try {
      final DateTime? e = _expires;
      await ref.read(apiProvider).post('/v1/partner/licences', body: <String, dynamic>{
        'kind': asString(widget.requirement['kind']),
        'number': _number.text.trim(),
        'document_id': _documentId,
        if (e != null) 'expires_on': '${e.year}-${e.month.toString().padLeft(2, '0')}-${e.day.toString().padLeft(2, '0')}',
      });
      if (mounted) {
        Navigator.of(context).pop(true);
      }
    } on ApiError catch (e) {
      if (mounted) {
        setState(() => _busy = false);
        showHlToast(context, e.message, error: true);
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final String? reason = _documentId == null ? tr('Add a photo of the licence') : (_number.text.trim().length < 3 ? tr('Add the licence number') : null);
    return Padding(
      padding: EdgeInsets.fromLTRB(t.space.xl, t.space.lg, t.space.xl, t.space.xl + MediaQuery.viewInsetsOf(context).bottom),
      child: SingleChildScrollView(
        child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
          Text(asString(widget.requirement['label']), style: t.type.title),
          SizedBox(height: t.space.md),
          SecondaryButton(
            key: const ValueKey<String>('licence-photo'),
            label: _documentId == null ? tr('Take a photo of the licence') : tr('Photo added — take again'),
            icon: FluentIcons.camera_24_regular,
            onPressed: _busy ? null : _photo,
          ),
          TextBox(controller: _number, label: tr('Licence number'), example: '11521999000123', max: 60, onChanged: (_) => setState(() {})),
          SizedBox(height: t.space.sm),
          SecondaryButton(
            label: _expires == null ? tr('Expiry date (if any)') : tr('Expires {date}', {'date': formatDate(_expires!)}),
            icon: FluentIcons.calendar_24_regular,
            onPressed: () async {
              final DateTime now = DateTime.now();
              final DateTime? d = await showDatePicker(context: context, firstDate: now, lastDate: DateTime(now.year + 30), initialDate: now.add(const Duration(days: 365)));
              if (d != null) {
                setState(() => _expires = d);
              }
            },
          ),
          SizedBox(height: t.space.lg),
          PrimaryPill(label: tr('Save licence'), phase: _busy ? ButtonPhase.loading : ButtonPhase.idle, disabledReason: reason, onPressed: reason != null || _busy ? null : _save),
        ]),
      ),
    );
  }
}
