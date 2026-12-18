// Widget previews for HyperLocall Pilot app screens.

import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:hl_kit/hl_kit.dart';

import 'l10n/pilot_texts.dart';
import 'location.dart';
import 'screens/duty.dart';
import 'screens/me.dart';
import 'screens/money.dart';
import 'screens/start.dart';
import 'state.dart';

class _PreviewLocationSource implements LocationSource {
  const _PreviewLocationSource();

  @override
  Future<LocationFix?> current() async => const LocationFix(lat: 18.5074, lng: 73.8077);

  @override
  Future<LocationAccess> ensureAccess() async => LocationAccess.granted;

  @override
  Future<void> openSettings() async {}

  @override
  Stream<LocationFix> watch() => const Stream<LocationFix>.empty();
}

const Map<String, dynamic> _sampleMe = <String, dynamic>{
  'pilot': <String, dynamic>{
    'id': 'pilot-1',
    'name': 'Rohan Deshmukh',
    'vehicle_class': 'bike',
    'status': 'online',
    'onboarding': 'approved',
    'tier': 'pro',
    'rating': 4.9,
    'trips_count': 412,
    'payout_vpa_hint': 'rohan***@okaxis',
  },
  'job_types': <Map<String, dynamic>>[
    <String, dynamic>{'key': 'essentials', 'name_en': 'Essentials'},
    <String, dynamic>{'key': 'parcel', 'name_en': 'Parcel'},
  ],
};

Widget _pilotWrap(Widget child, {bool signedIn = true}) {
  final HlServices services = previewServices(HlApp.pilot, signedIn: signedIn, role: 'pilot');
  services.strings.register(pilotTexts);
  return ProviderScope(
    overrides: [
      servicesProvider.overrideWithValue(services),
      locationSourceProvider.overrideWithValue(const _PreviewLocationSource()),
      meProvider.overrideWith((Ref ref) async => _sampleMe),
      jobsProvider.overrideWith((Ref ref) async => const <String, dynamic>{'jobs': <Map<String, dynamic>>[], 'stops': <Map<String, dynamic>>[]}),
      offersProvider.overrideWith((Ref ref) async => const <Map<String, dynamic>>[]),
      myReturnsProvider.overrideWith((Ref ref) async => const <Map<String, dynamic>>[]),
      nearReturnsProvider.overrideWith((Ref ref) async => const <Map<String, dynamic>>[]),
      cashProvider.overrideWith((Ref ref) async => const <String, dynamic>{
            'held_paise': 64000,
            'limit_paise': 300000,
            'limit_reached': false,
            'to_deposit': <Map<String, dynamic>>[],
            'deposits': <Map<String, dynamic>>[],
          }),
      creditsProvider.overrideWith((Ref ref) async => const <String, dynamic>{
            'credit_paise': 50000,
            'held_paise': 0,
            'free_paise': 50000,
            'fee_per_job_paise': 1500,
            'low': false,
            'topup_min_paise': 10000,
            'topup_max_paise': 200000,
            'topups': <Map<String, dynamic>>[],
          }),
      tripsProvider.overrideWith((Ref ref) async => const <Map<String, dynamic>>[]),
      duesProvider.overrideWith((Ref ref) async => const <Map<String, dynamic>>[]),
      statementsProvider.overrideWith((Ref ref) async => const <Map<String, dynamic>>[]),
    ],
    child: child,
  );
}

/// previewPilotSignIn previews [PilotSignIn].
@HlPhonePreview(name: 'Sign In', group: 'Pilot')
Widget previewPilotSignIn() => _pilotWrap(const PilotSignIn(), signedIn: false);

/// previewPilotDuty previews [DutyScreen].
@HlPhonePreview(name: 'Duty', group: 'Pilot')
Widget previewPilotDuty() => _pilotWrap(const DutyScreen());

/// previewPilotMoney previews [MoneyScreen].
@HlPhonePreview(name: 'Money', group: 'Pilot')
Widget previewPilotMoney() => _pilotWrap(const MoneyScreen());

/// previewPilotMe previews [MeScreen].
@HlPhonePreview(name: 'Me', group: 'Pilot')
Widget previewPilotMe() => _pilotWrap(const MeScreen());
