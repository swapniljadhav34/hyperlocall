// The start call no longer lists the services (the Studio draws the tabs); the customer app still
// needs them for the service pages, the Categories tab and the prescription check, so the
// experience repo fills them from /v1/services/visible and keeps the last list if that call fails.

import 'dart:convert';

import 'package:flutter_test/flutter_test.dart';
import 'package:hl_kit/hl_kit.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';

http.Response _json(Object body, {int status = 200, Map<String, String> headers = const <String, String>{}}) =>
    http.Response(jsonEncode(body), status, headers: <String, String>{'content-type': 'application/json; charset=utf-8', ...headers});

const Map<String, dynamic> _start = <String, dynamic>{
  'app': 'customer',
  'served': true,
  'city_id': 1,
  'screens': <String, String>{'home': 'home', 'tabs': 'app_top_tabs'},
};

Map<String, dynamic> _services(List<String> keys) => <String, dynamic>{
      'served': true,
      'services': <Map<String, dynamic>>[
        for (final String k in keys)
          <String, dynamic>{
            'key': k,
            'name_en': 'Name $k',
            'name_hi': 'नाम $k',
            'name_mr': '',
            'sold_as': k == 'healthcare' ? 'product' : 'booking',
            'mode': 'transactional',
            'categories': <Map<String, dynamic>>[
              <String, dynamic>{
                'id': 7,
                'service_key': k,
                'key': 'medicines',
                'name_en': 'Medicines',
                'config': <String, dynamic>{'prescription_required': k == 'healthcare'},
              },
            ],
          },
      ],
    };

void main() {
  test('services fill the tabs, a 304 refreshes them and a failure keeps the last list', () async {
    int round = 0;
    final List<String> asked = <String>[];
    final HlApi api = HlApi(
      config: HlConfig(app: HlApp.customer, apiBase: 'https://test.local', appVersion: '1.0.0'),
      tokens: TokenStore(app: 'customer', box: MemorySecretBox()),
      httpClient: MockClient((http.Request r) async {
        asked.add(r.url.path);
        if (r.url.path == '/v1/experience') {
          return r.headers['If-None-Match'] == 'v1' ? http.Response('', 304) : _json(_start, headers: <String, String>{'etag': 'v1'});
        }
        if (r.url.path == '/v1/services/visible') {
          expect(r.url.queryParameters['lat'], '22.66050');
          return switch (round) {
            0 => _json(_services(<String>['healthcare', 'grooming'])),
            1 => _json(_services(<String>['healthcare', 'grooming', 'parcel'])),
            _ => _json(<String, dynamic>{'error': <String, String>{'code': 'down'}}, status: 503),
          };
        }
        return _json(<String, dynamic>{}, status: 404);
      }),
    );
    final ExperienceRepo repo = ExperienceRepo(api: api, cache: MemoryCache());

    final Experience first = await repo.fetch(22.6605, 75.79547);
    expect(first.tabs.map((ServiceTab t) => t.key), <String>['healthcare', 'grooming']);
    expect(first.tab('grooming')?.title.of('hi'), 'नाम grooming');
    expect(first.tab('grooming')?.title.of('mr'), 'Name grooming', reason: 'an empty translation falls back to English');
    expect(first.tab('healthcare')!.categories.single.prescriptionRequired, isTrue);

    round = 1;
    final Experience second = await repo.fetch(22.6605, 75.79547);
    expect(second.tabs.map((ServiceTab t) => t.key), contains('parcel'), reason: 'a 304 start call still refreshes the services');

    round = 2;
    final Experience third = await repo.fetch(22.6605, 75.79547);
    expect(third.tabs.map((ServiceTab t) => t.key), <String>['healthcare', 'grooming', 'parcel'], reason: 'a failed services call keeps the last list');
    expect((await repo.cached(22.6605, 75.79547))!.tabs, hasLength(3));
    expect(asked.where((String p) => p == '/v1/services/visible'), hasLength(3));
  });

  test('a start call that still lists tabs is used as is', () {
    final Experience e = Experience.fromJson(<String, dynamic>{
      'served': true,
      'tabs': <Map<String, dynamic>>[
        <String, dynamic>{'key': 'essentials', 'title': <String, String>{'en': 'Essentials'}},
      ],
    });
    expect(e.tab('essentials')?.title.of('en'), 'Essentials');
  });
}
