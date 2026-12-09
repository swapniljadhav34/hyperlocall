// Admin console tests (S10): sign-in (first-time authenticator set-up), the switchboard (families,
// blockers disable Live, confirm text, role gates, directory toggle owner-only), the service drawer
// (readiness, testers saved, history), partners (suspend needs a reason), pilots, maintenance, CA
// exports, and the no-literal-colours rule.

import 'dart:convert';
import 'dart:io';

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:hl_admin/api.dart';
import 'package:hl_kit/hl_kit.dart' show LottieSpec, builtInTokensJson, lottieCatalogue;
import 'package:hl_admin/main.dart';
import 'package:hl_admin/session.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';

/// keys are the 17 services with their families, as the server seeds them.
const List<(String, String, String)> keys = <(String, String, String)>[
  ('essentials', 'retail', 'Essentials'),
  ('electronics', 'retail', 'Electronics & Mobiles'),
  ('fashion', 'retail', 'Fashion'),
  ('stationery_toys', 'retail', 'Stationery & Toys'),
  ('home', 'retail', 'Home & More'),
  ('garden_farm', 'retail', 'Garden & Farm'),
  ('grooming', 'home_services', 'Grooming'),
  ('repairs', 'home_services', 'Repairs'),
  ('pet_care', 'home_services', 'Pet Care'),
  ('parcel', 'mobility', 'Parcel'),
  ('transport', 'mobility', 'Transport & Shifting'),
  ('scrap', 'mobility', 'Scrap & Junk'),
  ('printing', 'business', 'Printing'),
  ('legal_docs', 'business', 'Legal & Docs'),
  ('healthcare', 'health', 'Healthcare'),
  ('community', 'health', 'Community'),
  ('food', 'food', 'Food'),
];

/// FakeServer answers the console's requests and records every write.
class FakeServer {
  FakeServer({this.role = 'owner'});

  /// role is the signed-in admin's role.
  final String role;

  /// writes are the non-GET calls as "METHOD path" with their JSON bodies.
  final List<(String, Map<String, dynamic>)> writes = <(String, Map<String, dynamic>)>[];

  /// maintenanceOn is the stored switch.
  bool maintenanceOn = false;

  /// exported is set once an export was downloaded.
  bool exported = false;

  /// themes are the theme packs (mutable); t1 is a draft, t2 is submitted by this admin.
  final List<Map<String, dynamic>> themes = <Map<String, dynamic>>[
    <String, dynamic>{
      'id': 't1', 'name': 'Diwali 2026', 'version': 3, 'scope': 'all', 'festival': 'Diwali', 'is_preset': false, 'status': 'draft',
      'starts_at': null, 'ends_at': null, 'city_ids': <int>[], 'priority': 50, 'submitted_by': '', 'approved_by': '', 'published_at': null,
    },
    <String, dynamic>{
      'id': 't2', 'name': 'Monsoon', 'version': 1, 'scope': 'customer', 'festival': '', 'is_preset': false, 'status': 'submitted',
      'starts_at': null, 'ends_at': null, 'city_ids': <int>[], 'priority': 10, 'submitted_by': 'admin:a1', 'approved_by': '', 'published_at': null,
    },
  ];

  /// themeAssets are each pack's files by slot (media views).
  final Map<String, Map<String, dynamic>> themeAssets = <String, Map<String, dynamic>>{
    't1': <String, dynamic>{
      'splash': <String, dynamic>{'id': 'm-splash', 'kind': 'lottie', 'url': 'https://cdn.test/splash.json'},
    },
    't2': <String, dynamic>{},
  };

  /// submitFails makes the next submit fail the server checks.
  bool submitFails = false;

  /// uploads are the multipart uploads as their form fields.
  final List<Map<String, String>> uploads = <Map<String, String>>[];

  /// spentToday is today's AI spend in paise; budget the daily budget.
  int spentToday = 400;
  int budget = 10000;

  /// analyzed is set once the AI analysis ran.
  bool analyzed = false;

  /// _today is the budget meter as the server reports it.
  Map<String, dynamic> _today() {
    const int worst = 950;
    final bool fits = spentToday + worst <= budget;
    return <String, dynamic>{
      'ai_mode': 'manual_only',
      'model': 'fake-1',
      'daily_budget_paise': budget,
      'spent_today_paise': spentToday,
      'analysis_worst_case_paise': worst,
      'can_analyze': fits,
      'blocked': fits ? '' : 'ai_budget_reached',
    };
  }

  /// _incident is incident 9 with its redacted bundle.
  Map<String, dynamic> _incident() => <String, dynamic>{
        'id': 9,
        'check': 'api_health',
        'summary': 'The API answered 500 three times',
        'evidence': 'GET /healthz → 500',
        'status': 'open',
        'severity': 'critical',
        'failures': 3,
        'opened_at': '2026-12-05T09:00:00Z',
        'last_seen_at': '2026-12-05T09:02:00Z',
        'resolved_at': null,
        'bundle': <String, dynamic>{'log': 'panic: nil map [REDACTED]', 'phone': '[PHONE]'},
        'bundle_key': 'b/9.json',
        'root_cause': analyzed ? 'A nil map in the payment handler.' : '',
        'suggested_diff': analyzed ? '--- a/x.go\n+++ b/x.go' : '',
        'safe_action': analyzed ? 'none' : '',
        'tokens_used': analyzed ? 1500 : 0,
        'analyzed_at': analyzed ? '2026-12-05T09:05:00Z' : null,
        'analyzed_by': analyzed ? 'a1' : '',
      };

  /// services are the switchboard rows (mutable).
  late final List<Map<String, dynamic>> services = keys
      .map(((String, String, String) k) => <String, dynamic>{
            'key': k.$1,
            'group_key': k.$2,
            'name_en': k.$3,
            'status': <String>['essentials', 'parcel', 'printing'].contains(k.$1) ? 'live' : 'off',
            'mode': 'transactional',
            'directory_allowed': !<String>['parcel', 'transport'].contains(k.$1),
            'city_ids': <int>[],
            'test_phones': <String>[],
            'test_store_ids': <String>[],
            'test_pilot_ids': <String>[],
            'test_zone_ids': <int>[],
            'accent_color': '',
          })
      .toList();

  Map<String, dynamic> _readiness(String key) {
    final bool scrap = key == 'scrap';
    return <String, dynamic>{
      'key': key,
      'businesses_ready': key == 'essentials' ? 2 : 0,
      'businesses_total': key == 'essentials' ? 3 : 0,
      'pilots_ready': 4,
      'needs_pilots': key == 'essentials',
      'vehicles': key == 'parcel' ? <String>['bicycle', 'bike'] : <String>[],
      'checks': <Map<String, dynamic>>[
        if (scrap)
          <String, dynamic>{
            'key': 'signoff:scrap_ewaste',
            'label': 'E-waste rules for scrap pickups (Lawyer)',
            'ok': false,
            'blocks_live': true,
            'blocks_testing': false,
            'who': 'Lawyer',
            'detail': 'Waiting for the Lawyer sign-off.',
          },
        <String, dynamic>{
          'key': 'businesses',
          'label': 'At least one approved business ready',
          'ok': key == 'essentials',
          'blocks_live': false,
          'blocks_testing': false,
          if (key != 'essentials') 'detail': 'Customers will not see this service until a business is approved.',
        },
      ],
      'can_live': !scrap,
      'can_test': true,
    };
  }

  /// handle answers one request.
  Future<http.Response> handle(http.Request req) async {
    final String path = req.url.path;
    final String route = '${req.method} $path';
    Map<String, dynamic> body = <String, dynamic>{};
    final bool multipart = (req.headers['content-type'] ?? '').startsWith('multipart/');
    if (req.method != 'GET' && !multipart && req.body.isNotEmpty) {
      body = jsonDecode(req.body) as Map<String, dynamic>;
    }
    if (req.method != 'GET') {
      writes.add((route, body));
    }
    http.Response json(Object v, [int status = 200]) =>
        http.Response(jsonEncode(v), status, headers: <String, String>{'content-type': 'application/json; charset=utf-8'});
    if (multipart && route == 'POST /v1/media') {
      // fields reads the form values out of the multipart body (text only in these tests).
      final Map<String, String> fields = <String, String>{};
      for (final RegExpMatch m in RegExp(r'name="(\w+)"\r\n\r\n([^\r]*)\r\n').allMatches(req.body)) {
        fields[m.group(1)!] = m.group(2)!;
      }
      uploads.add(fields);
      final String id = 'm${uploads.length}';
      return json(<String, dynamic>{
        'media': <String, dynamic>{'id': id, 'kind': fields['kind'], 'url': 'https://cdn.test/$id'},
      }, 201);
    }
    final List<String> parts = path.split('/');
    if (path.startsWith('/v1/admin/themes/') && parts.length >= 5) {
      final Map<String, dynamic> pack = themes.firstWhere((Map<String, dynamic> t) => t['id'] == parts[4]);
      if (req.method == 'GET' && parts.length == 6 && parts[5] == 'preview') {
        return json(<String, dynamic>{
          'theme': <String, dynamic>{'id': pack['id'], 'name': pack['name'], 'version': pack['version'], 'tokens': builtInTokensJson, 'assets': themeAssets[pack['id']], 'hash': 'h'},
          'problems': <String>[],
        });
      }
      if (req.method == 'PUT') {
        pack['version'] = (pack['version'] as int) + 1;
        pack['name'] = body['name'];
        themeAssets[pack['id'] as String] = (body['assets'] as Map<String, dynamic>)
            .map((String k, dynamic v) => MapEntry<String, dynamic>(k, <String, dynamic>{'id': v, 'kind': 'lottie', 'url': 'https://cdn.test/$v'}));
        return http.Response('', 204);
      }
      if (req.method == 'POST' && parts.length == 6) {
        if (parts[5] == 'submit' && submitFails) {
          return json(<String, dynamic>{
            'error': <String, dynamic>{
              'code': 'theme_checks_failed',
              'message': 'The pack cannot be published until these are fixed.',
              'details': <String, dynamic>{'problems': <String>['day: ink on canvas is hard to read (contrast 1.20:1, needs 4.5:1)']},
            },
          }, 422);
        }
        pack['status'] = switch (parts[5]) { 'submit' => 'submitted', 'publish' => 'published', 'retire' || 'rollback' => 'retired', _ => pack['status'] };
        if (parts[5] == 'approve') {
          pack['approved_by'] = 'admin:a2';
        }
        return http.Response('', 204);
      }
    }
    if (path.startsWith('/v1/admin/incidents/9')) {
      if (req.method == 'GET') {
        return json(_incident());
      }
      if (path.endsWith('/analyze-ai')) {
        analyzed = true;
        spentToday += 600;
      }
      return json(<String, dynamic>{});
    }
    switch (route) {
      case 'GET /v1/admin/themes':
        return json(<String, dynamic>{
          'themes': themes,
          'animation_slots': lottieCatalogue.entries
              .map((MapEntry<String, LottieSpec> e) =>
                  <String, dynamic>{'key': e.key, 'play': e.value.play.name, 'priority': e.value.priority, 'apps': e.value.apps})
              .toList(),
        });
      case 'POST /v1/admin/themes':
        themes.add(<String, dynamic>{
          'id': 't3', 'name': body['name'], 'version': 1, 'scope': 'all', 'festival': '', 'is_preset': false, 'status': 'draft',
          'starts_at': null, 'ends_at': null, 'city_ids': <int>[], 'priority': 0, 'submitted_by': '', 'approved_by': '', 'published_at': null,
        });
        themeAssets['t3'] = <String, dynamic>{};
        return json(<String, dynamic>{'id': 't3'}, 201);
      case 'GET /v1/admin/ai/status':
        return json(<String, dynamic>{
          'alive': true, 'seen_at': '2026-12-05T09:10:00Z', 'state': 'idle', 'detail': '', 'host': 'api-1',
          'mode': 'paused', 'provider': 'local', 'model': 'fake-1', 'tokens_today': 1500, 'spent_this_month_paise': 1200, 'open_incidents': 1,
        });
      case 'GET /v1/admin/ai/spend':
        return json(<String, dynamic>{'spent_this_month_paise': 1200, 'daily_budget_paise': budget, 'today': _today(), 'days': <dynamic>[]});
      case 'GET /v1/admin/ai/incidents':
        final Map<String, dynamic> i = _incident();
        return json(<String, dynamic>{
          'incidents': <Map<String, dynamic>>[
            <String, dynamic>{...i, 'analyzed': analyzed}..remove('bundle'),
            <String, dynamic>{
              'id': 8, 'check': 'disk_space', 'summary': 'Disk was 92% full', 'evidence': '', 'status': 'resolved', 'severity': 'warning',
              'failures': 2, 'opened_at': '2026-12-04T09:00:00Z', 'last_seen_at': '2026-12-04T09:01:00Z', 'resolved_at': '2026-12-04T10:00:00Z', 'analyzed': false,
            },
          ],
        });
      case 'GET /v1/admin/flags':
        return json(<String, dynamic>{
          'flags': <Map<String, dynamic>>[
            <String, dynamic>{'key': 'maintenance_mode', 'enabled': false, 'description': ''},
            <String, dynamic>{'key': 'new_checkout', 'enabled': true, 'description': 'The new checkout page'},
          ],
        });
      case 'POST /v1/admin/auth/login':
        return json(<String, dynamic>{'setup_required': true, 'setup_token': 'setup-pass'});
      case 'POST /v1/admin/auth/totp/setup':
        return json(<String, dynamic>{'secret': 'ABCDEF234567', 'otpauth_url': 'otpauth://totp/HyperLocall:owner?secret=ABCDEF234567'});
      case 'POST /v1/admin/auth/totp/enable':
        return json(<String, dynamic>{
          'totp_enabled': true,
          'recovery_codes': <String>['aaaa-1111', 'bbbb-2222'],
          'tokens': <String, dynamic>{'access_token': 'access-1', 'expires_in': 900},
        });
      case 'POST /v1/auth/refresh':
        return json(<String, dynamic>{'error': <String, dynamic>{'code': 'unauthorized', 'message': 'Sign in.'}}, 401);
      case 'GET /v1/admin/me':
        return json(<String, dynamic>{'admin': <String, dynamic>{'id': 'a1', 'email': '$role@hl.test', 'name': 'Asha', 'role': role}});
      case 'GET /v1/admin/platform-settings':
        return json(<String, dynamic>{'production': false});
      case 'GET /v1/admin/services':
        return json(<String, dynamic>{'services': services, 'categories': <dynamic>[]});
      case 'GET /v1/admin/services/readiness':
        return json(<String, dynamic>{
          'services': services.map((Map<String, dynamic> s) => _readiness(s['key'] as String)).toList(),
          'signoffs': <Map<String, dynamic>>[
            <String, dynamic>{'key': 'scrap_ewaste', 'who': 'Lawyer', 'text': 'E-waste rules for scrap pickups', 'services': <String>['scrap']},
          ],
          'cleared_signoffs': <String>[],
        });
      case 'GET /v1/admin/zones':
        return json(<String, dynamic>{
          'zones': <Map<String, dynamic>>[
            <String, dynamic>{
              'id': 7,
              'city_id': 1,
              'name': 'Kothrud',
              'is_active': true,
              'area': <List<double>>[<double>[18.50, 73.80], <double>[18.51, 73.82], <double>[18.49, 73.83]],
            },
          ],
        });
      case 'GET /v1/admin/services/scrap/audit':
        return json(<String, dynamic>{
          'changes': <Map<String, dynamic>>[
            <String, dynamic>{
              'id': 3,
              'action': 'update',
              'by': 'Asha (owner@hl.test)',
              'before': <String, dynamic>{'status': 'off'},
              'after': <String, dynamic>{'status': 'testing'},
              'created_at': '2026-12-05T10:00:00Z',
            },
          ],
        });
      case 'GET /v1/admin/partners':
        return json(<String, dynamic>{
          'partners': <Map<String, dynamic>>[
            <String, dynamic>{
              'id': 'p1',
              'display_name': 'Fresh Mart',
              'business_type': 'essentials',
              'status': 'approved',
              'kyc_status': 'verified',
              'licences_waiting': 1,
              'licences_expiring': 0,
              'stores': 1,
              'tokens_paise': 150000,
              'held_paise': 2500,
              'dues_paise': 0,
            },
          ],
        });
      case 'GET /v1/admin/partners/p1':
        return json(<String, dynamic>{
          'partner': <String, dynamic>{'id': 'p1', 'display_name': 'Fresh Mart', 'business_type': 'essentials', 'status': 'approved', 'legal_name': 'Fresh Mart LLP'},
          'kyc': <String, dynamic>{'penny_drop_status': 'verified', 'pan_hint': 'XXXXX1234X'},
          'stores': <Map<String, dynamic>>[
            <String, dynamic>{'id': '11111111-1111-1111-1111-111111111111', 'name': 'Fresh Mart Kothrud', 'status': 'approved', 'can_sell': true},
          ],
          'licences': <Map<String, dynamic>>[
            <String, dynamic>{'id': 'l1', 'kind': 'fssai', 'number': 'FS-123', 'status': 'submitted', 'status_note': ''},
          ],
        });
      case 'GET /v1/admin/pilots':
        return json(<String, dynamic>{
          'pilots': <Map<String, dynamic>>[
            <String, dynamic>{
              'user_id': 'u1',
              'name': 'Ravi Kumar',
              'vehicle_class': 'bike',
              'tier': 'standard',
              'onboarding': 'submitted',
              'status': 'offline',
              'docs_waiting': 2,
              'tokens_paise': 5000,
              'held_paise': 0,
              'delivered_trips': 12,
            },
          ],
        });
      case 'GET /v1/admin/maintenance':
      case 'PUT /v1/admin/maintenance':
        if (req.method == 'PUT') {
          maintenanceOn = body['enabled'] == true;
        }
        return json(<String, dynamic>{
          'maintenance': <String, dynamic>{
            'enabled': maintenanceOn,
            'message': body['message'] ?? '',
            'until': '',
            'default_message': 'We are fixing something.',
          },
        });
      case 'GET /v1/admin/exports':
        return json(<String, dynamic>{
          'exports': <Map<String, dynamic>>[
            <String, dynamic>{
              'name': 'gstr1',
              'last': exported ? <String, dynamic>{'by': 'Asha', 'from': '2026-11-01', 'to': '2026-11-30', 'at': '2026-12-05T10:00:00Z'} : null,
            },
            <String, dynamic>{'name': 'tds-194o', 'last': null},
            <String, dynamic>{'name': 'trial-balance', 'last': null},
          ],
        });
      case 'GET /v1/admin/exports/gstr1':
        exported = true;
        return http.Response('number,date\n', 200, headers: <String, String>{'content-type': 'text/csv'});
    }
    if (req.method == 'PATCH' && path.startsWith('/v1/admin/services/')) {
      final Map<String, dynamic> s = services.firstWhere((Map<String, dynamic> x) => x['key'] == path.split('/').last);
      s.addAll(body);
      return json(<String, dynamic>{'service': s});
    }
    if (req.method == 'POST' || req.method == 'PUT') {
      return json(<String, dynamic>{});
    }
    return json(<String, dynamic>{'error': <String, dynamic>{'code': 'not_found', 'message': 'No such page.'}}, 404);
  }
}

/// saved records the files the console saved.
final List<String> saved = <String>[];

/// picks are the files the fake chooser hands out, in order (empty = cancelled).
final List<PickedFile> picks = <PickedFile>[];

/// boot starts the console against [server]; signed in unless [signIn] is false.
Future<Session> boot(WidgetTester tester, FakeServer server, {bool signIn = true}) async {
  tester.view.physicalSize = const Size(1800, 2600);
  tester.view.devicePixelRatio = 1;
  addTearDown(tester.view.reset);
  final AdminApi api = AdminApi(base: 'https://api.test', client: MockClient(server.handle), web: false);
  final Session session = Session(api);
  await tester.pumpWidget(AdminApp(
    session: session,
    saveFile: (String name, List<int> bytes, String mime) async {
      saved.add(name);
      return true;
    },
    pickFile: (List<String> accept) async => picks.isEmpty ? null : picks.removeAt(0),
    animate: false,
  ));
  if (signIn) {
    await session.signedInWith(<String, dynamic>{'access_token': 'access-0'});
  } else {
    await session.start();
  }
  await tester.pumpAndSettle();
  return session;
}

/// openPage taps a rail destination.
Future<void> openPage(WidgetTester tester, String label) async {
  await tester.tap(find.descendant(of: find.byType(NavigationRail), matching: find.text(label)));
  await tester.pumpAndSettle();
}

/// tapSegment taps one segment of a service card's Off/Testing/Live control.
Future<void> tapSegment(WidgetTester tester, String key, String label) async {
  await tester.ensureVisible(find.byKey(Key('switch-$key')));
  await tester.tap(find.descendant(of: find.byKey(Key('switch-$key')), matching: find.text(label)));
  await tester.pumpAndSettle();
}

void main() {
  testWidgets('first sign-in sets up the authenticator, shows recovery codes, then opens the console', (WidgetTester tester) async {
    final FakeServer server = FakeServer();
    await boot(tester, server, signIn: false);
    expect(find.text('HyperLocall Console'), findsOneWidget);
    await tester.enterText(find.byKey(const Key('email')), 'owner@hl.test');
    await tester.enterText(find.byKey(const Key('password')), 'Correct-Horse-42!');
    await tester.tap(find.byKey(const Key('sign-in')));
    await tester.pumpAndSettle();
    expect(find.text('ABCDEF234567'), findsOneWidget);
    await tester.enterText(find.byKey(const Key('setup-code')), '123456');
    await tester.tap(find.byKey(const Key('enable')));
    await tester.pumpAndSettle();
    expect(find.textContaining('aaaa-1111'), findsOneWidget);
    await tester.tap(find.byKey(const Key('codes-saved')));
    await tester.pumpAndSettle();
    expect(find.text('Master Service Switchboard'), findsOneWidget);
    expect(find.text('STAGING'), findsOneWidget);
    // The set-up pass went only to the set-up calls; the login carried no code.
    final (String, Map<String, dynamic>) login = server.writes.firstWhere(((String, Map<String, dynamic>) w) => w.$1 == 'POST /v1/admin/auth/login');
    expect(login.$2.containsKey('totp'), isFalse);
  });

  testWidgets('switchboard groups all 17 services by family with mode chips', (WidgetTester tester) async {
    await boot(tester, FakeServer());
    for (final String family in <String>['Retail', 'Home services', 'Mobility', 'Business', 'Health', 'Food']) {
      expect(find.text(family), findsWidgets);
    }
    for (final (String key, String _, String _) in keys) {
      await tester.ensureVisible(find.byKey(Key('service-$key')));
      expect(find.byKey(Key('service-$key')), findsOneWidget);
    }
    expect(find.descendant(of: find.byKey(const Key('mode-essentials')), matching: find.text('Live')), findsOneWidget);
    expect(find.descendant(of: find.byKey(const Key('mode-food')), matching: find.text('Off')), findsOneWidget);
    // Parcel can never be a directory: no toggle.
    expect(find.byKey(const Key('directory-parcel')), findsNothing);
    expect(find.byKey(const Key('directory-food')), findsOneWidget);
  });

  testWidgets('a blocker disables Live with its reason and sends nothing', (WidgetTester tester) async {
    final FakeServer server = FakeServer();
    await boot(tester, server);
    await tapSegment(tester, 'scrap', 'Live');
    expect(find.text('Cannot do this yet'), findsOneWidget);
    expect(find.textContaining('E-waste rules for scrap pickups (Lawyer)'), findsWidgets);
    expect(find.text('Switch to Live'), findsNothing);
    await tester.tap(find.text('Cancel'));
    await tester.pumpAndSettle();
    expect(server.writes.where(((String, Map<String, dynamic>) w) => w.$1.startsWith('PATCH')), isEmpty);
  });

  testWidgets('testing shows what changes, then saves only the state', (WidgetTester tester) async {
    final FakeServer server = FakeServer();
    await boot(tester, server);
    await tapSegment(tester, 'food', 'Testing');
    expect(find.textContaining('Hidden from everyone except testers'), findsOneWidget);
    expect(find.textContaining('Note — At least one approved business ready'), findsOneWidget);
    await tester.tap(find.text('Switch to Testing'));
    await tester.pumpAndSettle();
    expect(server.writes.last.$1, 'PATCH /v1/admin/services/food');
    expect(server.writes.last.$2, <String, dynamic>{'status': 'testing'});
    expect(find.descendant(of: find.byKey(const Key('mode-food')), matching: find.text('Testing')), findsOneWidget);
  });

  testWidgets('switching off says it hides everything but finishes placed orders', (WidgetTester tester) async {
    final FakeServer server = FakeServer();
    await boot(tester, server);
    await tapSegment(tester, 'essentials', 'Off');
    expect(find.textContaining('Hidden from everyone at once'), findsOneWidget);
    expect(find.textContaining('already placed are still finished'), findsOneWidget);
    await tester.tap(find.text('Switch to Off'));
    await tester.pumpAndSettle();
    expect(server.writes.last.$2, <String, dynamic>{'status': 'off'});
  });

  testWidgets('a viewer cannot switch, change mode or tick sign-offs, and does not see CA exports', (WidgetTester tester) async {
    final FakeServer server = FakeServer(role: 'viewer');
    await boot(tester, server);
    await tapSegment(tester, 'food', 'Live');
    expect(find.byType(AlertDialog), findsNothing);
    final Switch toggle = tester.widget<Switch>(find.byKey(const Key('directory-food')));
    expect(toggle.onChanged, isNull);
    expect(find.descendant(of: find.byType(NavigationRail), matching: find.text('CA exports')), findsNothing);
    expect(server.writes, isEmpty);
  });

  testWidgets('ops may switch but only the owner changes the mode', (WidgetTester tester) async {
    await boot(tester, FakeServer(role: 'ops'));
    expect(tester.widget<Switch>(find.byKey(const Key('directory-food'))).onChanged, isNull);
    await tapSegment(tester, 'food', 'Testing');
    expect(find.text('Switch to Testing'), findsOneWidget);
  });

  testWidgets('owner switches a service to directory after confirming', (WidgetTester tester) async {
    final FakeServer server = FakeServer();
    await boot(tester, server);
    await tester.ensureVisible(find.byKey(const Key('directory-food')));
    await tester.tap(find.byKey(const Key('directory-food')));
    await tester.pumpAndSettle();
    expect(find.textContaining('Nothing is ordered or paid through HyperLocall'), findsOneWidget);
    await tester.tap(find.text('Switch to directory'));
    await tester.pumpAndSettle();
    expect(server.writes.last.$2, <String, dynamic>{'mode': 'directory_lead_gen'});
  });

  testWidgets('detail drawer shows readiness and history and saves testers', (WidgetTester tester) async {
    final FakeServer server = FakeServer();
    await boot(tester, server);
    await tester.ensureVisible(find.byKey(const Key('details-scrap')));
    await tester.tap(find.byKey(const Key('details-scrap')));
    await tester.pumpAndSettle();
    expect(find.text('Readiness'), findsOneWidget);
    expect(find.text('Blocks Live'), findsOneWidget);
    expect(find.text('Kothrud'), findsOneWidget);
    expect(find.textContaining('State: off → testing'), findsOneWidget);
    // A bad phone is refused; a good one becomes a chip.
    final Finder phoneBox = find.descendant(of: find.byKey(const Key('testers-phones')), matching: find.byType(TextField));
    await tester.enterText(phoneBox, '12345');
    await tester.testTextInput.receiveAction(TextInputAction.done);
    await tester.pumpAndSettle();
    expect(find.text('Enter a 10-digit mobile number'), findsOneWidget);
    await tester.enterText(phoneBox, '9876543210');
    await tester.testTextInput.receiveAction(TextInputAction.done);
    await tester.pumpAndSettle();
    await tester.ensureVisible(find.byKey(const Key('zone-7')));
    await tester.tap(find.byKey(const Key('zone-7')));
    await tester.pumpAndSettle();
    await tester.ensureVisible(find.byKey(const Key('save-testers')));
    await tester.tap(find.byKey(const Key('save-testers')));
    await tester.pumpAndSettle();
    final (String, Map<String, dynamic>) save = server.writes.lastWhere(((String, Map<String, dynamic>) w) => w.$1 == 'PATCH /v1/admin/services/scrap');
    expect(save.$2['test_phones'], <String>['9876543210']);
    expect(save.$2['test_zone_ids'], <int>[7]);
    expect(save.$2.containsKey('status'), isFalse);
  });

  testWidgets('the owner ticks an outside sign-off through the settings', (WidgetTester tester) async {
    final FakeServer server = FakeServer();
    await boot(tester, server);
    await tester.tap(find.byKey(const Key('signoffs')));
    await tester.pumpAndSettle();
    await tester.tap(find.byKey(const Key('signoff-scrap_ewaste')));
    await tester.pumpAndSettle();
    expect(server.writes.last.$1, 'PUT /v1/admin/platform-settings');
    expect(server.writes.last.$2, <String, dynamic>{
      'values': <String, dynamic>{'compliance.cleared_signoffs': 'scrap_ewaste'},
    });
  });

  testWidgets('partners table shows tokens; suspending needs a written reason', (WidgetTester tester) async {
    final FakeServer server = FakeServer();
    await boot(tester, server);
    await openPage(tester, 'Partners');
    expect(find.text('Fresh Mart'), findsOneWidget);
    expect(find.text('1 to check'), findsOneWidget);
    expect(find.textContaining('₹1,500'), findsOneWidget);
    await tester.tap(find.text('Fresh Mart'));
    await tester.pumpAndSettle();
    expect(find.text('Fresh Mart Kothrud'), findsOneWidget);
    await tester.tap(find.byKey(const Key('partner-suspend')));
    await tester.pumpAndSettle();
    final FilledButton suspend = tester.widget<FilledButton>(find.widgetWithText(FilledButton, 'Suspend'));
    expect(suspend.onPressed, isNull, reason: 'no reason yet');
    await tester.enterText(find.byKey(const Key('reason')), 'Selling expired goods');
    await tester.pumpAndSettle();
    await tester.tap(find.widgetWithText(FilledButton, 'Suspend'));
    await tester.pumpAndSettle();
    expect(server.writes.last.$1, 'POST /v1/admin/partners/p1/decision');
    expect(server.writes.last.$2, <String, dynamic>{'decision': 'suspend', 'reason': 'Selling expired goods'});
  });

  testWidgets('pilots table lists documents to check and tokens', (WidgetTester tester) async {
    await boot(tester, FakeServer());
    await openPage(tester, 'Pilots');
    expect(find.text('Ravi Kumar'), findsOneWidget);
    expect(find.text('Bike'), findsOneWidget);
    expect(find.text('2'), findsOneWidget);
  });

  testWidgets('maintenance turns on with the message after confirming', (WidgetTester tester) async {
    final FakeServer server = FakeServer();
    await boot(tester, server);
    await openPage(tester, 'Maintenance');
    await tester.enterText(find.byKey(const Key('maintenance-message')), 'Back by six.');
    await tester.tap(find.byKey(const Key('maintenance-switch')));
    await tester.pumpAndSettle();
    expect(find.textContaining('Customers see: “Back by six.”'), findsOneWidget);
    await tester.tap(find.text('Turn on'));
    await tester.pumpAndSettle();
    expect(server.writes.last.$1, 'PUT /v1/admin/maintenance');
    expect(server.writes.last.$2, <String, dynamic>{'enabled': true, 'message': 'Back by six.', 'until': ''});
    expect(find.text('On — new orders paused'), findsOneWidget);
  });

  testWidgets('CA export downloads the month and shows when it was last taken', (WidgetTester tester) async {
    saved.clear();
    await boot(tester, FakeServer(role: 'finance'));
    await openPage(tester, 'CA exports');
    expect(find.byKey(const Key('export-last-gstr1')), findsOneWidget);
    expect(find.text('Not downloaded yet.'), findsNWidgets(3));
    await tester.tap(find.byKey(const Key('export-gstr1')));
    await tester.pumpAndSettle();
    expect(saved.single, matches(RegExp(r'^gstr1-\d{4}-\d{2}\.csv$')));
    expect(find.textContaining('Last downloaded'), findsOneWidget);
  });

  testWidgets('theme studio lists packs and shows every slot, the phone and contrast per pair', (WidgetTester tester) async {
    await boot(tester, FakeServer());
    await openPage(tester, 'Theme Studio');
    expect(find.text('Diwali 2026 · Diwali'), findsOneWidget);
    expect(find.textContaining('${lottieCatalogue.length} animation slots'), findsOneWidget);
    await tester.tap(find.byKey(const Key('open-theme-t1')));
    await tester.pumpAndSettle();
    expect(find.byKey(const Key('phone-preview')), findsOneWidget);
    expect(find.text('1 of ${lottieCatalogue.length} use this pack’s own file'), findsOneWidget);
    expect(find.text('Brand moments'), findsOneWidget);
    expect(find.text('Customer · Payment'), findsOneWidget);
    // Every pair of the built-in Day palette passes.
    expect(find.descendant(of: find.byKey(const Key('contrast-day-ink on canvas')), matching: find.text('Pass')), findsOneWidget);
    expect(find.text('Too faint'), findsNothing);
    // A faint ink fails at once, before saving.
    await tester.enterText(find.descendant(of: find.byKey(const Key('colour-day-ink')), matching: find.byType(TextField)), '#EEEEEE');
    await tester.pumpAndSettle();
    expect(find.descendant(of: find.byKey(const Key('contrast-day-ink on canvas')), matching: find.text('Too faint')), findsOneWidget);
    expect(find.text('Unsaved'), findsOneWidget);
    // Night shows the Night palette in the editor and the phone.
    await tester.tap(find.byKey(const Key('preview-night')));
    await tester.pumpAndSettle();
    expect(find.byKey(const Key('colour-night-ink')), findsOneWidget);
  });

  testWidgets('uploading a slot animation sends the still picture first, then saving keeps it', (WidgetTester tester) async {
    final FakeServer server = FakeServer();
    await boot(tester, server);
    await openPage(tester, 'Theme Studio');
    await tester.tap(find.byKey(const Key('open-theme-t1')));
    await tester.pumpAndSettle();
    await tester.enterText(find.byKey(const Key('top-search')), 'cust.pay.success');
    await tester.pumpAndSettle();
    await tester.tap(find.byKey(const Key('slot-cust.pay.success')));
    await tester.pumpAndSettle();
    expect(find.text('Customer'), findsWidgets);
    // A file that is not an animation is refused before anything is sent.
    picks.add(PickedFile(name: 'notes.json', bytes: utf8.encode('{"hello": 1}')));
    await tester.tap(find.byKey(const Key('slot-upload')));
    await tester.pumpAndSettle();
    expect(find.textContaining('not a Lottie animation'), findsOneWidget);
    expect(server.uploads, isEmpty);
    picks
      ..add(PickedFile(name: 'pay.json', bytes: utf8.encode('{"v":"5.7","layers":[]}')))
      ..add(PickedFile(name: 'pay.png', bytes: utf8.encode('PNGDATA')));
    await tester.tap(find.byKey(const Key('slot-upload')));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Choose picture'));
    await tester.pumpAndSettle();
    expect(server.uploads, <Map<String, String>>[
      <String, String>{'kind': 'image', 'purpose': 'theme'},
      <String, String>{'kind': 'lottie', 'purpose': 'theme', 'fallback_id': 'm1'},
    ]);
    expect(find.descendant(of: find.byKey(const Key('slot-detail')), matching: find.textContaining('this pack’s file')), findsOneWidget);
    await tester.tap(find.byKey(const Key('theme-save')));
    await tester.pumpAndSettle();
    final (String, Map<String, dynamic>) put = server.writes.lastWhere(((String, Map<String, dynamic>) w) => w.$1 == 'PUT /v1/admin/themes/t1');
    expect(put.$2['assets'], <String, dynamic>{'splash': 'm-splash', 'cust.pay.success': 'm2'});
    expect(put.$2['city_ids'], <int>[]);
    expect(find.text('Unsaved'), findsNothing);
  });

  testWidgets('a failed submit lists the server checks; the submitter cannot approve and publish waits', (WidgetTester tester) async {
    final FakeServer server = FakeServer()..submitFails = true;
    await boot(tester, server);
    await openPage(tester, 'Theme Studio');
    await tester.tap(find.byKey(const Key('open-theme-t1')));
    await tester.pumpAndSettle();
    await tester.tap(find.byKey(const Key('theme-submit')));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Submit'));
    await tester.pumpAndSettle();
    expect(find.textContaining('ink on canvas is hard to read'), findsOneWidget);
    expect(find.text('Fix before publishing (1)'), findsOneWidget);
    // The pack this admin submitted: no Approve, and Publish waits for a second admin (every city).
    await tester.tap(find.byKey(const Key('theme-back')));
    await tester.pumpAndSettle();
    await tester.tap(find.byKey(const Key('open-theme-t2')));
    await tester.pumpAndSettle();
    expect(find.byKey(const Key('theme-approve')), findsNothing);
    expect(tester.widget<FilledButton>(find.byKey(const Key('theme-publish'))).onPressed, isNull);
    expect(find.textContaining('Only a draft can be changed'), findsOneWidget);
  });

  testWidgets('a new pack starts from the built-in look and opens as a draft', (WidgetTester tester) async {
    final FakeServer server = FakeServer();
    await boot(tester, server);
    await openPage(tester, 'Theme Studio');
    await tester.tap(find.byKey(const Key('new-theme')));
    await tester.pumpAndSettle();
    await tester.enterText(find.byKey(const Key('new-theme-name')), 'Holi 2027');
    await tester.pumpAndSettle();
    await tester.tap(find.byKey(const Key('new-theme-create')));
    await tester.pumpAndSettle();
    final (String, Map<String, dynamic>) post = server.writes.lastWhere(((String, Map<String, dynamic>) w) => w.$1 == 'POST /v1/admin/themes');
    expect(post.$2['name'], 'Holi 2027');
    expect(post.$2['tokens'], isA<Map<String, dynamic>>());
    expect(post.$2.containsKey('copy_of'), isFalse);
    expect(find.byKey(const Key('theme-save')), findsOneWidget);
  });

  testWidgets('a viewer can look at themes but not change them, and has no Sentinel', (WidgetTester tester) async {
    await boot(tester, FakeServer(role: 'viewer'));
    expect(find.descendant(of: find.byType(NavigationRail), matching: find.text('Sentinel')), findsNothing);
    await openPage(tester, 'Theme Studio');
    expect(find.byKey(const Key('new-theme')), findsNothing);
    await tester.tap(find.byKey(const Key('open-theme-t1')));
    await tester.pumpAndSettle();
    expect(find.byKey(const Key('theme-save')), findsNothing);
    expect(find.text('Your role can look at themes but not change them.'), findsOneWidget);
    final TextField ink = tester.widget<TextField>(find.descendant(of: find.byKey(const Key('colour-day-ink')), matching: find.byType(TextField)));
    expect(ink.enabled, isFalse);
  });

  testWidgets('sentinel shows the heartbeat, the ₹ meter and the redacted bundle; the owner runs one analysis', (WidgetTester tester) async {
    final FakeServer server = FakeServer();
    await boot(tester, server);
    await openPage(tester, 'Sentinel');
    expect(find.text('Watching'), findsOneWidget);
    expect(find.text('₹4 of ₹100'), findsOneWidget);
    expect(find.textContaining('One analysis costs at most ₹9.50'), findsOneWidget);
    // Open only by default; All shows the resolved one too.
    expect(find.byKey(const Key('incident-8')), findsNothing);
    await tester.tap(find.text('All'));
    await tester.pumpAndSettle();
    expect(find.byKey(const Key('incident-8')), findsOneWidget);
    await tester.tap(find.byKey(const Key('incident-9')));
    await tester.pumpAndSettle();
    expect(find.textContaining('panic: nil map [REDACTED]'), findsOneWidget);
    await tester.tap(find.byKey(const Key('run-ai')));
    await tester.pumpAndSettle();
    expect(find.textContaining('Costs at most ₹9.50 of today’s ₹96 left.'), findsOneWidget);
    await tester.tap(find.text('Run analysis'));
    await tester.pumpAndSettle();
    expect(server.writes.where(((String, Map<String, dynamic>) w) => w.$1 == 'POST /v1/admin/incidents/9/analyze-ai'), hasLength(1));
    expect(find.text('A nil map in the payment handler.'), findsOneWidget);
    expect(find.text('₹10 of ₹100'), findsOneWidget);
    // Marking resolved asks first.
    await tester.ensureVisible(find.byKey(const Key('incident-resolve')));
    await tester.tap(find.byKey(const Key('incident-resolve')));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Mark resolved').last);
    await tester.pumpAndSettle();
    expect(server.writes.last.$1, 'POST /v1/admin/incidents/9/mark-incident-resolved');
  });

  testWidgets('at the budget cap the analysis button is disabled with the reason', (WidgetTester tester) async {
    final FakeServer server = FakeServer()..spentToday = 9500;
    await boot(tester, server);
    await openPage(tester, 'Sentinel');
    expect(find.byKey(const Key('budget-blocked')), findsOneWidget);
    await tester.tap(find.byKey(const Key('incident-9')));
    await tester.pumpAndSettle();
    expect(tester.widget<FilledButton>(find.byKey(const Key('run-ai'))).onPressed, isNull);
    expect(tester.widget<Text>(find.byKey(const Key('run-ai-note'))).data, contains('cannot cover one more analysis'));
  });

  testWidgets('operations staff watch Sentinel but cannot run the analysis or act', (WidgetTester tester) async {
    await boot(tester, FakeServer(role: 'ops'));
    await openPage(tester, 'Sentinel');
    expect(find.byKey(const Key('ai-settings')), findsNothing);
    await tester.tap(find.byKey(const Key('incident-9')));
    await tester.pumpAndSettle();
    expect(find.byKey(const Key('run-ai')), findsNothing);
    expect(find.byKey(const Key('incident-resolve')), findsNothing);
    expect(find.text('Only the owner can run the analysis or act on an incident.'), findsOneWidget);
  });

  test('the animation catalogue has no rental or cab-ride slots', () {
    expect(lottieCatalogue.keys.where((String k) => k.contains('.rent.') || k.contains('.ride.')), isEmpty);
  });

  for (final double width in <double>[1280, 1024]) {
    testWidgets('every page lays out without overflow at ${width.toInt()} wide', (WidgetTester tester) async {
      await boot(tester, FakeServer());
      tester.view.physicalSize = Size(width, 800);
      await tester.pumpAndSettle();
      expect(tester.takeException(), isNull);
      for (final String page in <String>['Partners', 'Pilots', 'Maintenance', 'CA exports', 'Switchboard']) {
        await openPage(tester, page);
        expect(tester.takeException(), isNull, reason: page);
      }
      await tester.tap(find.byKey(const Key('details-essentials')));
      await tester.pumpAndSettle();
      expect(tester.takeException(), isNull, reason: 'drawer');
      await tester.tapAt(const Offset(10, 10));
      await tester.pumpAndSettle();
      await openPage(tester, 'Theme Studio');
      await tester.tap(find.byKey(const Key('open-theme-t1')));
      await tester.pumpAndSettle();
      expect(tester.takeException(), isNull, reason: 'theme studio');
      for (final String app in <String>['Partner', 'Pilot']) {
        await tester.tap(find.descendant(of: find.byKey(const Key('preview-app')), matching: find.text(app)));
        await tester.pumpAndSettle();
        expect(tester.takeException(), isNull, reason: 'preview $app');
      }
      await openPage(tester, 'Sentinel');
      await tester.tap(find.byKey(const Key('incident-9')));
      await tester.pumpAndSettle();
      expect(tester.takeException(), isNull, reason: 'sentinel');
    });
  }

  test('console screens never type a colour', () {
    final Iterable<File> files = Directory('lib').listSync(recursive: true).whereType<File>().where((File f) => f.path.endsWith('.dart'));
    for (final File f in files) {
      final String src = f.readAsStringSync();
      expect(RegExp(r'Color\(0x|Colors\.').hasMatch(src), isFalse, reason: '${f.path} holds a literal colour');
    }
  });
}
