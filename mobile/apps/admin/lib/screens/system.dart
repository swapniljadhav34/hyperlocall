// Overview and system: today's numbers at a glance, background jobs (retry a failed one), the
// audit log of every admin and system change, app updates over the air, the planning numbers
// (route solver, demand forecast, ML exports) and how promotions, campaigns, ads and tags sold.

import 'package:flutter/material.dart';
import 'package:hl_kit/hl_kit.dart';

import '../session.dart';
import '../tools.dart';
import '../ui.dart';
import 'resource.dart';

/// OverviewPage shows the last 30 days and what needs attention.
class OverviewPage extends StatefulWidget {
  /// Creates the page.
  const OverviewPage({super.key, required this.session});

  /// session is who is signed in.
  final Session session;

  @override
  State<OverviewPage> createState() => _OverviewPageState();
}

class _OverviewPageState extends State<OverviewPage> {
  late Future<List<Map<String, dynamic>>> _load = _fetch();

  Future<List<Map<String, dynamic>>> _fetch() async {
    Future<Map<String, dynamic>> safe(String path) => widget.session.api.get(path).catchError((Object _) => <String, dynamic>{});
    return Future.wait(<Future<Map<String, dynamic>>>[
      widget.session.api.get('/v1/admin/stats/overview'),
      safe('/v1/admin/live/pilots'),
      safe('/v1/admin/jobs/counts'),
      safe('/v1/admin/support/tickets?status=open'),
      safe('/v1/admin/sos'),
      safe('/v1/admin/returns'),
    ]);
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData hl = context.hl;
    return FutureBuilder<List<Map<String, dynamic>>>(
      future: _load,
      builder: (BuildContext context, AsyncSnapshot<List<Map<String, dynamic>>> snap) {
        if (snap.hasError) {
          return Padding(
            padding: EdgeInsets.all(hl.space.xl),
            child: ErrorPanel(
              error: snap.error!,
              onRetry: () => setState(() {
                _load = _fetch();
              }),
            ),
          );
        }
        if (!snap.hasData) {
          return const Center(child: MascotLoading());
        }
        final List<Map<String, dynamic>> days = asMapList(snap.data![0]['days']);
        int sum(String k) => days.fold(0, (int a, Map<String, dynamic> d) => a + asInt(d[k]));
        final Map<String, dynamic> today = days.isEmpty ? <String, dynamic>{} : days.last;
        final Map<String, dynamic> jobs = asMap(snap.data![2]['counts']);
        final int sos = asMapList(snap.data![4]['alerts']).length;
        final int tickets = asMapList(snap.data![3]['tickets']).length;
        final int disputes = asMapList(snap.data![5]['returns']).length;
        final int maxOrders = days.fold(1, (int a, Map<String, dynamic> d) => asInt(d['orders']) > a ? asInt(d['orders']) : a);
        return ListView(
          padding: EdgeInsets.all(hl.space.xl),
          children: <Widget>[
            PageHeader(
              title: 'Overview',
              subtitle: 'The last 30 days and what needs someone now.',
              actions: <Widget>[
                IconButton(
                  tooltip: 'Reload',
                  onPressed: () => setState(() {
                    _load = _fetch();
                  }),
                  icon: const Icon(FluentIcons.arrow_clockwise_24_regular),
                ),
              ],
            ),
            if (sos > 0 || disputes > 0 || asInt(jobs['dead']) > 0)
              Padding(
                padding: EdgeInsets.only(bottom: hl.space.md),
                child: Panel(
                  child: Row(
                    children: <Widget>[
                      const MascotView(pose: MascotPose.customerSupport, size: 64),
                      SizedBox(width: hl.space.md),
                      Expanded(
                        child: Text(
                          <String>[
                            if (sos > 0) '$sos SOS alert${sos == 1 ? '' : 's'} open',
                            if (disputes > 0) '$disputes disputed return${disputes == 1 ? '' : 's'}',
                            if (asInt(jobs['dead']) > 0) '${asInt(jobs['dead'])} background job${asInt(jobs['dead']) == 1 ? '' : 's'} failed',
                          ].join(' · '),
                          style: hl.type.label.copyWith(color: hl.colors.danger),
                        ),
                      ),
                    ],
                  ),
                ),
              ),
            Wrap(
              spacing: 12,
              runSpacing: 12,
              children: <Widget>[
                Stat('Orders today', asInt(today['orders']).toString(), icon: FluentIcons.receipt_24_regular),
                Stat('Order value today', rupees(asInt(today['gmv_paise'])), icon: FluentIcons.cart_24_regular),
                Stat('Orders, 30 days', sum('orders').toString(), icon: FluentIcons.data_bar_vertical_24_regular),
                Stat('Order value, 30 days', rupees(sum('gmv_paise')), icon: FluentIcons.money_24_regular),
                Stat('New customers, 30 days', sum('new_customers').toString(), icon: FluentIcons.people_add_24_regular),
                Stat('Pilots on duty', asMapList(snap.data![1]['pilots']).length.toString(), icon: FluentIcons.vehicle_motorcycle_24_regular),
                Stat('Shops active today', asInt(today['active_shops']).toString(), icon: FluentIcons.building_shop_24_regular),
                Stat('Avg delivery today', '${asInt(today['avg_delivery_minutes'])} min', icon: FluentIcons.timer_24_regular),
                Stat('Open tickets', tickets.toString(), icon: FluentIcons.chat_help_24_regular),
                Stat('Searches with no result', sum('zero_result_searches').toString(), icon: FluentIcons.search_info_24_regular),
              ],
            ),
            SizedBox(height: hl.space.xl),
            Text('Orders per day', style: hl.type.heading),
            SizedBox(height: hl.space.md),
            Panel(
              child: SizedBox(
                height: 160,
                child: Row(
                  crossAxisAlignment: CrossAxisAlignment.end,
                  children: <Widget>[
                    for (final Map<String, dynamic> d in days)
                      Expanded(
                        child: Tooltip(
                          message: '${asString(d['day'])}: ${asInt(d['orders'])} orders',
                          child: Container(
                            margin: const EdgeInsets.symmetric(horizontal: 2),
                            height: 4 + 150 * asInt(d['orders']) / maxOrders,
                            decoration: BoxDecoration(
                              color: hl.colors.accent,
                              borderRadius: const BorderRadius.vertical(top: Radius.circular(4)),
                            ),
                          ),
                        ),
                      ),
                  ],
                ),
              ),
            ),
          ],
        );
      },
    );
  }
}

/// SystemHub is the system place.
class SystemHub extends StatelessWidget {
  /// Creates the hub.
  const SystemHub({super.key, required this.session, required this.search, required this.tools});

  /// session is who is signed in.
  final Session session;

  /// search is the top-bar text.
  final ValueNotifier<String> search;

  /// tools pick the update bundle.
  final ConsoleTools tools;

  @override
  Widget build(BuildContext context) {
    final Session s = session;
    return HubPage(
      tabs: <(String, Widget)>[
        ('Jobs', _jobs(s)),
        if (s.isOwner)
          (
            'Audit log',
            ResourcePage(
              session: s,
              search: search,
              title: 'Audit log',
              subtitle: 'Every change an admin, shop, pilot or the system made, newest first.',
              path: '/v1/admin/audit',
              listKey: 'records',
              query: const <String, Object?>{'limit': 200},
              filters: const <Filter>[
                Filter('entity', 'Record', <String, String>{
                  '': 'Any',
                  'order': 'Orders',
                  'store': 'Shops',
                  'partner': 'Partners',
                  'pilot': 'Pilots',
                  'payout': 'Payouts',
                  'studio_doc': 'Studio pages',
                  'promotion': 'Promotions',
                  'admin_user': 'Admins',
                  'pricing_version': 'Pricing',
                }),
              ],
              columns: <Col>[
                Col('When', (Map<String, dynamic> r) => formatWhen(r['created_at'])),
                Col('Who', (Map<String, dynamic> r) => '${words(asString(r['actor_type']))} ${asString(r['actor_id']).length > 8 ? asString(r['actor_id']).substring(0, 8) : asString(r['actor_id'])}'),
                Col('Did', (Map<String, dynamic> r) => words(asString(r['action']))),
                Col('To', (Map<String, dynamic> r) => '${words(asString(r['entity']))} ${asString(r['entity_id']).length > 8 ? asString(r['entity_id']).substring(0, 8) : asString(r['entity_id'])}'),
                Col('From', (Map<String, dynamic> r) => asString(r['ip'])),
              ],
              onOpen: (BuildContext c, Map<String, dynamic> r) => showRecord(c, title: words(asString(r['action'])), row: r),
            ),
          ),
        if (s.isOwner) ('App updates', _updates(s)),
        (
          'Planning',
          HubPage(
            tabs: <(String, Widget)>[
              (
                'Route solver',
                ResourcePage(
                  session: s,
                  search: search,
                  title: 'Route solver runs',
                  subtitle: 'How the batching of orders into pilot trips went each day.',
                  path: '/v1/admin/solver/runs',
                  listKey: 'runs',
                ),
              ),
              (
                'Forecast',
                ResourcePage(
                  session: s,
                  search: search,
                  title: 'Demand forecast',
                  subtitle: 'How close each shop\'s forecast came to what sold.',
                  path: '/v1/admin/forecast/accuracy',
                  listKey: 'stores',
                ),
              ),
              (
                'ML exports',
                ResourcePage(
                  session: s,
                  search: search,
                  title: 'ML exports',
                  subtitle: 'Daily anonymised data files for the forecasting model.',
                  path: '/v1/admin/ml-exports',
                  listKey: 'runs',
                  header: (BuildContext c, Map<String, dynamic> a) => Text(asBool(a['enabled']) ? 'Daily exports are on.' : 'Daily exports are off on this server.', style: c.hl.type.body),
                  headerActions: <HeaderAction>[
                    HeaderAction('Run a day', (BuildContext c) async {
                      final DateTime y = DateTime.now().subtract(const Duration(days: 1));
                      final Map<String, dynamic>? v = await askForm(
                        c,
                        title: 'Export one day',
                        confirm: 'Run',
                        fields: <Field>[Field('day', 'Day', kind: FieldKind.day, initial: '${y.year}-${y.month.toString().padLeft(2, '0')}-${y.day.toString().padLeft(2, '0')}', required: true)],
                      );
                      if (v == null || !c.mounted) {
                        return false;
                      }
                      return act(c, () => s.api.post('/v1/admin/ml-exports/run', body: v), done: 'Export started.');
                    }, icon: FluentIcons.play_24_regular),
                  ],
                ),
              ),
            ],
          ),
        ),
        ('Merch report', _MerchReport(session: s)),
      ],
    );
  }

  Widget _jobs(Session s) => ResourcePage(
    session: s,
    search: search,
    title: 'Background jobs',
    subtitle: 'Work the server does after a request: notifications, invoices, payouts, compiles. Failed ones can be retried after the cause is fixed.',
    path: '/v1/admin/jobs/failed',
    listKey: 'jobs',
    header: (BuildContext c, Map<String, dynamic> _) => FutureBuilder<Map<String, dynamic>>(
      future: s.api.get('/v1/admin/jobs/counts'),
      builder: (BuildContext c, AsyncSnapshot<Map<String, dynamic>> snap) {
        final Map<String, dynamic> n = asMap(snap.data?['counts']);
        return Wrap(
          spacing: 12,
          runSpacing: 12,
          children: <Widget>[
            for (final String k in <String>['queued', 'running', 'done', 'dead']) Stat(words(k), asInt(n[k]).toString()),
          ],
        );
      },
    ),
    columns: <Col>[
      Col('Kind', (Map<String, dynamic> r) => words(asString(r['kind']))),
      Col('Tries', (Map<String, dynamic> r) => asInt(r['attempts'])),
      Col('Last error', (Map<String, dynamic> r) => asString(r['last_error'])),
      Col('Made', (Map<String, dynamic> r) => formatWhen(r['created_at'])),
    ],
    actions: <RowAction>[
      if (s.canSwitch)
        RowAction(
          'Retry',
          (BuildContext c, Map<String, dynamic> r) => act(c, () => s.api.post('/v1/admin/jobs/${asInt(r['id'])}/retry'), done: 'Queued again.'),
          icon: FluentIcons.arrow_repeat_all_24_regular,
        ),
    ],
    onOpen: (BuildContext c, Map<String, dynamic> r) => showRecord(c, title: words(asString(r['kind'])), row: r),
  );

  Widget _updates(Session s) => ResourcePage(
    session: s,
    search: search,
    title: 'App updates',
    subtitle: 'Over-the-air bundles for the phone apps. Start with a small rollout and raise it when crash reports stay quiet.',
    path: '/v1/admin/updates',
    listKey: 'updates',
    filters: const <Filter>[
      Filter('app', 'App', <String, String>{'': 'All', 'customer': 'Customer', 'partner': 'Partner', 'pilot': 'Pilot'}),
    ],
    headerActions: <HeaderAction>[
      HeaderAction(
        'Upload bundle',
        (BuildContext c) async {
          final Map<String, dynamic>? v = await askForm(
            c,
            title: 'Upload an update',
            confirm: 'Choose file',
            fields: const <Field>[
              Field('app', 'App', kind: FieldKind.choice, initial: 'customer', options: <String, String>{'customer': 'Customer', 'partner': 'Partner', 'pilot': 'Pilot'}),
              Field('platform', 'Platform', kind: FieldKind.choice, initial: 'android', options: <String, String>{'android': 'Android', 'ios': 'iOS'}),
              Field('channel', 'Channel', example: 'stable', initial: 'production', required: true),
              Field('runtime_version', 'Runtime version', required: true, hint: 'The app build this bundle runs on.'),
              Field('message', 'What changed', example: 'Faster checkout and bug fixes', required: true),
              Field('rollout_pct', 'Rollout %', kind: FieldKind.integer, initial: 5),
            ],
          );
          if (v == null || !c.mounted) {
            return false;
          }
          final PickedFile? file = await tools.pickFile(const <String>['.zip']);
          if (file == null || !c.mounted) {
            return false;
          }
          return act(
            c,
            () => s.api.upload(
              '/v1/admin/updates',
              fields: <String, String>{for (final MapEntry<String, dynamic> e in v.entries) e.key: asString(e.value, e.value?.toString() ?? '')},
              filename: file.name,
              bytes: file.bytes,
              field: 'dist',
            ),
            done: 'Update published to ${asInt(v['rollout_pct'])}% of phones.',
          );
        },
        icon: FluentIcons.arrow_upload_24_regular,
        primary: true,
      ),
    ],
    actions: <RowAction>[
      RowAction(
        'Rollout',
        (BuildContext c, Map<String, dynamic> r) async {
          final Map<String, dynamic>? v = await askForm(
            c,
            title: 'Change the rollout',
            fields: <Field>[Field('rollout_pct', 'Rollout %', kind: FieldKind.integer, initial: r['rollout_pct'], required: true)],
          );
          if (v == null || !c.mounted) {
            return false;
          }
          return act(c, () => s.api.patch('/v1/admin/updates/${asString(r['id'])}', body: v), done: 'Rollout changed.');
        },
        icon: FluentIcons.people_24_regular,
        when: (Map<String, dynamic> r) => asString(r['status']) == 'live',
      ),
      RowAction(
        'Pause',
        (BuildContext c, Map<String, dynamic> r) => act(c, () => s.api.patch('/v1/admin/updates/${asString(r['id'])}', body: <String, dynamic>{'status': 'paused'}), done: 'Paused.'),
        icon: FluentIcons.pause_24_regular,
        when: (Map<String, dynamic> r) => asString(r['status']) == 'live',
      ),
      RowAction(
        'Roll back',
        (BuildContext c, Map<String, dynamic> r) => act(c, () => s.api.patch('/v1/admin/updates/${asString(r['id'])}', body: <String, dynamic>{'status': 'rolled_back'}), done: 'Rolled back.'),
        icon: FluentIcons.arrow_undo_24_regular,
        danger: true,
        when: (Map<String, dynamic> r) => asString(r['status']) != 'rolled_back',
      ),
    ],
  );
}

/// _MerchReport shows how each hero, section, promotion, campaign, ad or tag sold in a period.
class _MerchReport extends StatelessWidget {
  const _MerchReport({required this.session});

  final Session session;

  @override
  Widget build(BuildContext context) {
    final Session s = session;
    return ResourcePage(
      session: s,
      title: 'Merchandising report',
      subtitle: 'Views, clicks, adds, orders, revenue and cost for each promotion, campaign, ad and tag. Studio block numbers are on each Studio page.',
      path: '/v1/admin/merch/report',
      listKey: 'rows',
      filters: const <Filter>[
        Filter('kind', 'Placement', <String, String>{'promotion': 'Promotions', 'campaign': 'Campaigns', 'ad': 'Ads', 'tag': 'Tags'}, initial: 'promotion'),
      ],
      columns: <Col>[
        Col('Name', (Map<String, dynamic> r) => asString(r['name'], asString(r['id']))),
        Col('Views', (Map<String, dynamic> r) => asInt(r['views'])),
        Col('Clicks', (Map<String, dynamic> r) => asInt(r['clicks'])),
        Col('Adds', (Map<String, dynamic> r) => asInt(r['adds'])),
        Col('Orders', (Map<String, dynamic> r) => asInt(r['orders'])),
        Col('Revenue', (Map<String, dynamic> r) => rupees(asInt(r['revenue_paise']))),
        Col('Click rate', (Map<String, dynamic> r) => cellText('ctr_bp', r['ctr_bp'])),
      ],
      emptyText: 'No numbers for this placement in the period.',
    );
  }
}
