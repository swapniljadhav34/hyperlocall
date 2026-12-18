// Widget previews for HyperLocall Admin Console screens.

import 'package:flutter/material.dart';
import 'package:hl_kit/hl_kit.dart';

import 'api.dart';
import 'screens/sign_in.dart';
import 'screens/switchboard.dart';
import 'screens/catalog.dart';
import 'screens/orders.dart';
import 'session.dart';
import 'tools.dart';

Session _previewAdminSession({bool signedIn = true}) {
  final AdminApi api = AdminApi(
    base: 'https://preview.local',
    web: true,
    client: PreviewHttpClient(const <String, Object?>{
      '/v1/admin/services': <String, dynamic>{
        'services': <Map<String, dynamic>>[
          <String, dynamic>{
            'key': 'essentials',
            'family': 'retail',
            'name_en': 'Essentials',
            'state': 'live',
            'mode': 'transactional',
            'directory_allowed': false,
          },
          <String, dynamic>{
            'key': 'parcel',
            'family': 'mobility',
            'name_en': 'Parcel',
            'state': 'testing',
            'mode': 'transactional',
            'directory_allowed': false,
          },
        ],
      },
      '/v1/admin/services/readiness': <String, dynamic>{
        'services': <Map<String, dynamic>>[],
        'signoffs': <Map<String, dynamic>>[],
        'cleared_signoffs': <String>[],
      },
      '/v1/admin/orders': <String, dynamic>{
        'orders': <Map<String, dynamic>>[
          <String, dynamic>{
            'id': 'order-1',
            'code': 'HLDEMO01',
            'kind': 'goods',
            'store_name': 'Demo Kirana',
            'status': 'delivered',
            'payment_status': 'paid',
            'total_paise': 59900,
            'created_at': '2026-12-16T21:36:28+05:30',
          },
        ],
      },
    }),
  );
  final Session session = Session(api);
  if (signedIn) {
    session.state = SessionState.signedIn;
    session.admin = <String, dynamic>{'id': 'admin-1', 'email': 'owner@hyperlocall.in', 'name': 'Owner', 'role': 'owner'};
  } else {
    session.state = SessionState.signedOut;
  }
  return session;
}

final ConsoleTools _previewTools = ConsoleTools(
  saveFile: (String filename, List<int> bytes, String mime) async => true,
  pickFile: (List<String> accept) async => null,
  animate: false,
);

/// previewAdminSignIn previews [SignInPage].
@HlWebPreview(name: 'Sign In', group: 'Admin')
Widget previewAdminSignIn() => SignInPage(session: _previewAdminSession(signedIn: false));

/// previewAdminSwitchboard previews [SwitchboardPage].
@HlWebPreview(name: 'Switchboard', group: 'Admin')
Widget previewAdminSwitchboard() => SwitchboardPage(
      session: _previewAdminSession(),
      search: ValueNotifier<String>(''),
    );

/// previewAdminOrders previews [OrdersHub].
@HlWebPreview(name: 'Orders', group: 'Admin')
Widget previewAdminOrders() => OrdersHub(
      session: _previewAdminSession(),
      search: ValueNotifier<String>(''),
    );

/// previewAdminCatalog previews [CatalogHub].
@HlWebPreview(name: 'Catalog', group: 'Admin')
Widget previewAdminCatalog() => CatalogHub(
      session: _previewAdminSession(),
      search: ValueNotifier<String>(''),
      tools: _previewTools,
    );
