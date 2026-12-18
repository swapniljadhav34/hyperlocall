// Marketing: platform and brand promotions, coupons, shop offers waiting for review, festival and
// season campaigns (shelves, notifications), ads, brand accounts with their wallets and reports,
// and saved product lists that Studio pages and campaigns draw from.

import 'package:flutter/material.dart';
import 'package:hl_kit/hl_kit.dart';

import '../session.dart';
import '../ui.dart';
import 'resource.dart';

/// promoKinds name the promotion kinds.
const Map<String, String> promoKinds = <String, String>{
  'percent': '% off',
  'flat': '₹ off',
  'price_drop': 'Price drop',
  'bogo': 'Buy X get Y',
  'bundle_price': 'Bundle price',
  'cart_tier': 'Cart value offer',
  'free_gift': 'Free gift',
  'clearance': 'Clearance',
};

/// MarketingHub is the marketing place.
class MarketingHub extends StatelessWidget {
  /// Creates the hub.
  const MarketingHub({super.key, required this.session, required this.search});

  /// session is who is signed in.
  final Session session;

  /// search is the top-bar text.
  final ValueNotifier<String> search;

  @override
  Widget build(BuildContext context) {
    final Session s = session;
    return HubPage(
      tabs: <(String, Widget)>[
        ('Promotions', _promotions(s)),
        ('Coupons', _coupons(s)),
        ('Shop offers', _storeOffers(s)),
        ('Campaigns', _campaigns(s)),
        ('Ads', _ads(s)),
        ('Brands', _brands(s)),
        ('Product lists', _lists(s)),
      ],
    );
  }

  Widget _promotions(Session s) => ResourcePage(
    session: s,
    search: search,
    title: 'Promotions',
    subtitle: 'Discounts the platform, brands and shops fund. Shops propose; approve them here before they show.',
    path: '/v1/admin/promotions',
    listKey: 'promotions',
    filters: const <Filter>[
      Filter('status', 'Status', <String, String>{
        '': 'All',
        'proposed': 'Proposed',
        'approved': 'Approved',
        'paused': 'Paused',
        'draft': 'Draft',
        'rejected': 'Rejected',
        'exhausted': 'Used up',
        'ended': 'Ended',
      }),
      Filter('scope', 'Made by', <String, String>{'': 'Anyone', 'platform': 'Platform', 'store': 'Shop', 'brand': 'Brand'}),
    ],
    columns: <Col>[
      Col('Title', (Map<String, dynamic> r) => asString(r['title_en'])),
      Col('Kind', (Map<String, dynamic> r) => promoKinds[asString(r['kind'])] ?? words(asString(r['kind']))),
      Col('Made by', (Map<String, dynamic> r) => words(asString(r['created_by_scope']))),
      Col('Budget', (Map<String, dynamic> r) => asInt(r['budget_paise']) == 0 ? 'No cap' : '${rupees(asInt(r['spent_paise']))} of ${rupees(asInt(r['budget_paise']))}'),
      Col('Status', (Map<String, dynamic> r) => StatusText(asString(r['status']))),
      Col('Ends', (Map<String, dynamic> r) => formatWhen(r['ends_at'])),
    ],
    headerActions: <HeaderAction>[
      if (s.canMarket)
        HeaderAction('New promotion', (BuildContext c) async {
          final Map<String, dynamic>? v = await askForm(c, title: 'New promotion', confirm: 'Create', fields: _promotionFields());
          if (v == null || !c.mounted) {
            return false;
          }
          return act(c, () => s.api.post('/v1/admin/promotions', body: _promotionBody(v)), done: 'Promotion saved. Approve it to make it live.');
        }, primary: true),
    ],
    actions: <RowAction>[
      if (s.canMarket) ...<RowAction>[
        RowAction(
          'Approve',
          (BuildContext c, Map<String, dynamic> r) => _decide(c, s, '/v1/admin/promotions/${asString(r['id'])}/approve', 'Approved.'),
          icon: FluentIcons.checkmark_24_regular,
          when: (Map<String, dynamic> r) => <String>['proposed', 'draft', 'paused'].contains(asString(r['status'])),
        ),
        RowAction(
          'Pause',
          (BuildContext c, Map<String, dynamic> r) => _decide(c, s, '/v1/admin/promotions/${asString(r['id'])}/pause', 'Paused.'),
          icon: FluentIcons.pause_24_regular,
          when: (Map<String, dynamic> r) => asString(r['status']) == 'approved',
        ),
        RowAction(
          'Reject',
          (BuildContext c, Map<String, dynamic> r) async {
            final String? note = await askReason(c, title: 'Reject this promotion', confirmLabel: 'Reject');
            if (note == null || !c.mounted) {
              return false;
            }
            return act(c, () => s.api.post('/v1/admin/promotions/${asString(r['id'])}/reject', body: <String, dynamic>{'note': note}), done: 'Rejected.');
          },
          icon: FluentIcons.dismiss_24_regular,
          danger: true,
          when: (Map<String, dynamic> r) => asString(r['status']) == 'proposed',
        ),
      ],
    ],
    onOpen: (BuildContext c, Map<String, dynamic> r) => showRecord(c, title: asString(r['title_en']), row: r),
  );

  static List<Field> _promotionFields() => <Field>[
    Field('title_en', 'Title (English)', required: true, hint: 'What customers see, like "Flat ₹50 off on snacks".'),
    Field('kind', 'Kind', kind: FieldKind.choice, options: promoKinds, initial: 'percent'),
    Field('value_bp', 'Percent off (for % off)', kind: FieldKind.percent, who: Pays.discount),
    Field('value_paise', 'Amount off (for ₹ off)', kind: FieldKind.rupees, who: Pays.discount),
    Field('max_discount_paise', 'Largest discount per order', kind: FieldKind.rupees, who: Pays.discount),
    Field('min_cart_paise', 'Smallest cart (cart value offer)', kind: FieldKind.rupees, who: 'Rule: the offer starts at this cart value'),
    Field('buy', 'Buy (buy X get Y)', kind: FieldKind.integer),
    Field('get', 'Get (buy X get Y)', kind: FieldKind.integer),
    Field('bundle_qty', 'Bundle size', kind: FieldKind.integer),
    Field('bundle_paise', 'Bundle price', kind: FieldKind.rupees, who: Pays.customerToShop),
    Field('category_ids', 'Only these categories', kind: FieldKind.pickMany, pick: picks.category, hint: 'Tap "Add category", e.g. Snacks. Empty means every category.'),
    Field('tag_slugs', 'Only products with these tags', kind: FieldKind.pickMany, pick: picks.tag, hint: 'Tap "Add tag", e.g. Organic. Empty means any product.'),
    Field('service_keys', 'Only these services', kind: FieldKind.pickMany, pick: picks.service, hint: 'Tap "Add service", e.g. Grocery. Empty means every service.'),
    Field('city_ids', 'Only these cities', kind: FieldKind.pickMany, pick: picks.city, hint: 'Tap "Add city", e.g. Indore. Empty means every city.'),
    Field(
      'audience',
      'Who gets it',
      kind: FieldKind.choice,
      initial: 'all',
      options: <String, String>{'all': 'Everyone', 'new': 'New customers', 'returning': 'Returning', 'lapsed': 'Not ordered lately', 'member': 'Members'},
    ),
    Field('funder_platform_bp', 'Platform pays', kind: FieldKind.percent, who: 'HyperLocall pays its share → Shop', initial: 10000, hint: 'Platform, shop and brand shares add up to 100%.'),
    Field('funder_store_bp', 'Shop pays', kind: FieldKind.percent, who: 'Shop gives up its share (earns less)', initial: 0),
    Field('funder_brand_bp', 'Brand pays', kind: FieldKind.percent, who: 'Brand pays its share → Shop (through HyperLocall)', initial: 0),
    Field('funder_brand_id', 'Brand id (when a brand pays)', kind: FieldKind.integer),
    Field('budget_paise', 'Budget (0 = no cap)', kind: FieldKind.rupees, who: 'HyperLocall\'s spending limit on this offer', initial: 0),
    Field('per_user_limit', 'Times per customer (0 = no limit)', kind: FieldKind.integer, initial: 1),
    Field('stackable', 'Can combine with other offers', kind: FieldKind.toggle),
    Field('starts_at', 'Starts', kind: FieldKind.when),
    Field('ends_at', 'Ends', kind: FieldKind.when),
  ];

  /// _promotionBody shapes the form into the server's promotion (the rule fields go in "rule").
  static Map<String, dynamic> _promotionBody(Map<String, dynamic> v) {
    int n(String k) => (v[k] as int?) ?? 0;
    return <String, dynamic>{
      'title_en': v['title_en'],
      'title': v['title_en'],
      'kind': v['kind'],
      'rule': <String, dynamic>{
        if (n('buy') > 0) 'buy': n('buy'),
        if (n('get') > 0) 'get': n('get'),
        if (n('bundle_qty') > 0) 'bundle_qty': n('bundle_qty'),
        if (n('bundle_paise') > 0) 'bundle_paise': n('bundle_paise'),
        if (n('min_cart_paise') > 0) 'min_cart_paise': n('min_cart_paise'),
      },
      'value_bp': n('value_bp'),
      'value_paise': n('value_paise'),
      'max_discount_paise': n('max_discount_paise'),
      'store_ids': <String>[],
      'product_ids': <String>[],
      'category_ids': v['category_ids'] ?? <int>[],
      'brand_ids': <int>[],
      'tag_slugs': v['tag_slugs'] ?? <String>[],
      'service_keys': v['service_keys'] ?? <String>[],
      'city_ids': v['city_ids'] ?? <int>[],
      'audience': v['audience'],
      'funder_platform_bp': n('funder_platform_bp'),
      'funder_store_bp': n('funder_store_bp'),
      'funder_brand_bp': n('funder_brand_bp'),
      'funder_brand_id': v['funder_brand_id'],
      'budget_paise': n('budget_paise'),
      'stock_cap_units': 0,
      'per_user_limit': n('per_user_limit'),
      'stackable': v['stackable'] == true,
      'created_by_scope': 'platform',
      'starts_at': v['starts_at'] ?? rfc3339(DateTime.now()),
      'ends_at': v['ends_at'] ?? rfc3339(DateTime.now().add(const Duration(days: 7))),
      'min_price_paise': 0,
      'max_price_paise': 0,
      'saved_list_ids': <String>[],
      'draft': false,
      'status': 'draft',
    };
  }

  static Future<bool> _decide(BuildContext c, Session s, String path, String done) => act(c, () => s.api.post(path, body: <String, dynamic>{'note': ''}), done: done);

  Widget _coupons(Session s) => ResourcePage(
    session: s,
    search: search,
    title: 'Coupons',
    subtitle: 'Codes customers type at checkout.',
    path: '/v1/admin/coupons',
    listKey: 'coupons',
    columns: <Col>[
      Col('Code', (Map<String, dynamic> r) => asString(r['code'])),
      Col('Title', (Map<String, dynamic> r) => asString(r['title'])),
      Col('Kind', (Map<String, dynamic> r) => words(asString(r['kind']))),
      Col(
        'Value',
        (Map<String, dynamic> r) => switch (asString(r['kind'])) {
          'percent' => '${asInt(r['value_bp']) / 100}% (max ${rupees(asInt(r['max_discount_paise']))})',
          'flat' => rupees(asInt(r['value_paise'])),
          _ => 'Free delivery',
        },
      ),
      Col('Min cart', (Map<String, dynamic> r) => rupees(asInt(r['min_cart_paise']))),
      Col('Used', (Map<String, dynamic> r) => '${asInt(r['uses'])}${asInt(r['max_uses']) > 0 ? ' of ${asInt(r['max_uses'])}' : ''}'),
      Col('On', (Map<String, dynamic> r) => StatusText(asBool(r['is_active']) ? 'active' : 'paused')),
      Col('In app', (Map<String, dynamic> r) => asBool(r['is_listed']) ? 'Listed' : 'Code only'),
      Col('Ends', (Map<String, dynamic> r) => formatWhen(r['ends_at'])),
    ],
    headerActions: <HeaderAction>[
      if (s.canMarket)
        HeaderAction('New coupon', (BuildContext c) async {
          final Map<String, dynamic>? v = await askForm(
            c,
            title: 'New coupon',
            confirm: 'Create',
            fields: <Field>[
              Field('code', 'Code', required: true, hint: 'Capital letters and digits, like WELCOME50.'),
              Field('title', 'Title', example: 'Flat ₹50 off on snacks', required: true),
              Field('kind', 'Kind', kind: FieldKind.choice, initial: 'flat', options: <String, String>{'flat': '₹ off', 'percent': '% off', 'free_delivery': 'Free delivery'}),
              Field('value_paise', 'Amount off', kind: FieldKind.rupees, who: Pays.discount),
              Field('value_bp', 'Percent off', kind: FieldKind.percent, who: Pays.discount),
              Field('max_discount_paise', 'Largest discount', kind: FieldKind.rupees, who: Pays.discount),
              Field('min_cart_paise', 'Smallest cart', kind: FieldKind.rupees, who: 'Rule: the coupon works from this cart value'),
              Field('platform_share_bp', 'Platform pays', kind: FieldKind.percent, who: 'HyperLocall pays this share → Shop (the shop pays the rest)', initial: 10000),
              Field('max_uses', 'Total uses (0 = no limit)', kind: FieldKind.integer, initial: 0),
              Field('per_user_limit', 'Uses per customer', kind: FieldKind.integer, initial: 1),
              Field('new_customers_only', 'New customers only', kind: FieldKind.toggle),
              Field('is_listed', 'List in the app (Offers tab)', kind: FieldKind.toggle),
              Field('service_keys', 'Only these services', kind: FieldKind.pickMany, pick: picks.service, hint: 'Tap "Add service", e.g. Grocery. Empty means every service.'),
              Field('city_ids', 'Only these cities', kind: FieldKind.pickMany, pick: picks.city, hint: 'Tap "Add city", e.g. Indore. Empty means every city.'),
              Field('starts_at', 'Starts', kind: FieldKind.when),
              Field('ends_at', 'Ends', kind: FieldKind.when),
            ],
          );
          if (v == null || !c.mounted) {
            return false;
          }
          final Map<String, dynamic> body = <String, dynamic>{
            'id': '',
            ...v,
            'code': asString(v['code']).toUpperCase(),
            'value_bp': v['value_bp'] ?? 0,
            'value_paise': v['value_paise'] ?? 0,
            'max_discount_paise': v['max_discount_paise'] ?? 0,
            'min_cart_paise': v['min_cart_paise'] ?? 0,
            'platform_share_bp': v['platform_share_bp'] ?? 10000,
            'max_uses': v['max_uses'] ?? 0,
            'per_user_limit': v['per_user_limit'] ?? 1,
            'starts_at': v['starts_at'] ?? rfc3339(DateTime.now()),
            'ends_at': v['ends_at'] ?? rfc3339(DateTime.now().add(const Duration(days: 30))),
            'is_active': true,
            'is_listed': v['is_listed'] ?? false,
            'uses': 0,
          };
          return act(c, () => s.api.post('/v1/admin/coupons', body: body), done: 'Coupon created.');
        }, primary: true),
    ],
    actions: <RowAction>[
      if (s.canMarket)
        RowAction(
          'Turn off',
          (BuildContext c, Map<String, dynamic> r) => act(c, () => s.api.patch('/v1/admin/coupons/${asString(r['id'])}', body: <String, dynamic>{'is_active': false}), done: 'Coupon off.'),
          icon: FluentIcons.pause_24_regular,
          when: (Map<String, dynamic> r) => asBool(r['is_active']),
        ),
      if (s.canMarket)
        RowAction(
          'Turn on',
          (BuildContext c, Map<String, dynamic> r) => act(c, () => s.api.patch('/v1/admin/coupons/${asString(r['id'])}', body: <String, dynamic>{'is_active': true}), done: 'Coupon on.'),
          icon: FluentIcons.play_24_regular,
          when: (Map<String, dynamic> r) => !asBool(r['is_active']),
        ),
      // Listed coupons show in the customer app's Offers tab; others work only when typed.
      if (s.canMarket)
        RowAction(
          'List in app',
          (BuildContext c, Map<String, dynamic> r) => act(c, () => s.api.patch('/v1/admin/coupons/${asString(r['id'])}', body: <String, dynamic>{'is_listed': true}), done: 'Coupon listed in the app.'),
          icon: FluentIcons.eye_24_regular,
          when: (Map<String, dynamic> r) => !asBool(r['is_listed']),
        ),
      if (s.canMarket)
        RowAction(
          'Hide from app',
          (BuildContext c, Map<String, dynamic> r) => act(c, () => s.api.patch('/v1/admin/coupons/${asString(r['id'])}', body: <String, dynamic>{'is_listed': false}), done: 'Coupon works by code only.'),
          icon: FluentIcons.eye_off_24_regular,
          when: (Map<String, dynamic> r) => asBool(r['is_listed']),
        ),
    ],
  );

  Widget _storeOffers(Session s) => ResourcePage(
    session: s,
    search: search,
    title: 'Shop offers',
    subtitle: 'Offers shops made that need a review before customers see them.',
    path: '/v1/admin/store-offers',
    listKey: 'promotions',
    filters: const <Filter>[
      Filter('status', 'Status', <String, String>{'': 'Waiting', 'approved': 'Approved', 'rejected': 'Rejected'}),
    ],
    actions: <RowAction>[
      if (s.canMarket) ...<RowAction>[
        RowAction(
          'Approve',
          (BuildContext c, Map<String, dynamic> r) =>
              act(c, () => s.api.post('/v1/admin/store-offers/${asString(r['id'])}/decision', body: <String, dynamic>{'decision': 'approve', 'note': ''}), done: 'Approved.'),
          icon: FluentIcons.checkmark_24_regular,
          when: (Map<String, dynamic> r) => asString(r['status']) == 'proposed',
        ),
        RowAction(
          'Reject',
          (BuildContext c, Map<String, dynamic> r) async {
            final String? note = await askReason(c, title: 'Reject this offer', confirmLabel: 'Reject');
            if (note == null || !c.mounted) {
              return false;
            }
            return act(c, () => s.api.post('/v1/admin/store-offers/${asString(r['id'])}/decision', body: <String, dynamic>{'decision': 'reject', 'note': note}), done: 'Rejected.');
          },
          icon: FluentIcons.dismiss_24_regular,
          danger: true,
          when: (Map<String, dynamic> r) => asString(r['status']) == 'proposed',
        ),
      ],
    ],
    onOpen: (BuildContext c, Map<String, dynamic> r) => showRecord(c, title: 'Shop offer', row: r),
  );

  Widget _campaigns(Session s) => ResourcePage(
    session: s,
    search: search,
    title: 'Campaigns',
    subtitle: 'Festival, season and category events. Shops join with their own prices; approve to open them.',
    path: '/v1/admin/campaigns',
    listKey: 'campaigns',
    filters: const <Filter>[
      Filter('status', 'Status', <String, String>{'': 'All', 'draft': 'Draft', 'approved': 'Approved', 'paused': 'Paused', 'ended': 'Ended'}),
    ],
    columns: <Col>[
      Col('Name', (Map<String, dynamic> r) => asString(r['name'])),
      Col('Kind', (Map<String, dynamic> r) => words(asString(r['kind']))),
      Col('Page', (Map<String, dynamic> r) => asString(r['slug'])),
      Col('Status', (Map<String, dynamic> r) => StatusText(asString(r['status']))),
      Col('Starts', (Map<String, dynamic> r) => formatWhen(r['starts_at'])),
      Col('Ends', (Map<String, dynamic> r) => formatWhen(r['ends_at'])),
    ],
    headerActions: <HeaderAction>[
      if (s.canMarket)
        HeaderAction('New campaign', (BuildContext c) async {
          final Map<String, dynamic>? v = await askForm(c, title: 'New campaign', confirm: 'Create', fields: _campaignFields(const <String, dynamic>{}));
          if (v == null || !c.mounted) {
            return false;
          }
          return act(c, () => s.api.post('/v1/admin/campaigns', body: _campaignBody(v)), done: 'Campaign saved as a draft.');
        }, primary: true),
    ],
    actions: <RowAction>[
      if (s.canMarket) ...<RowAction>[
        RowAction(
          'Edit',
          (BuildContext c, Map<String, dynamic> r) async {
            final Map<String, dynamic>? v = await askForm(c, title: 'Edit ${asString(r['name'])}', fields: _campaignFields(r));
            if (v == null || !c.mounted) {
              return false;
            }
            return act(c, () => s.api.patch('/v1/admin/campaigns/${asString(r['id'])}', body: _campaignBody(v)..['shelves'] = r['shelves'] ?? <dynamic>[]), done: 'Saved.');
          },
          icon: FluentIcons.edit_24_regular,
          when: (Map<String, dynamic> r) => asString(r['status']) != 'ended',
        ),
        RowAction(
          'Approve',
          (BuildContext c, Map<String, dynamic> r) => act(c, () => s.api.post('/v1/admin/campaigns/${asString(r['id'])}/approve'), done: 'Campaign open.'),
          icon: FluentIcons.checkmark_24_regular,
          when: (Map<String, dynamic> r) => <String>['draft', 'paused'].contains(asString(r['status'])),
        ),
        RowAction(
          'Pause',
          (BuildContext c, Map<String, dynamic> r) => act(c, () => s.api.post('/v1/admin/campaigns/${asString(r['id'])}/pause'), done: 'Paused.'),
          icon: FluentIcons.pause_24_regular,
          when: (Map<String, dynamic> r) => asString(r['status']) == 'approved',
        ),
        RowAction(
          'Notify',
          (BuildContext c, Map<String, dynamic> r) async {
            final Map<String, dynamic>? v = await askForm(
              c,
              title: 'Tell customers about ${asString(r['name'])}',
              confirm: 'Send',
              fields: <Field>[
                Field('title', 'Title', example: 'Flat ₹50 off on snacks', required: true),
                Field('body', 'Message', example: 'Your Diwali sweets are 20% off today only', kind: FieldKind.multiline, required: true),
              ],
            );
            if (v == null || !c.mounted) {
              return false;
            }
            return act(c, () => s.api.post('/v1/admin/campaigns/${asString(r['id'])}/notify', body: <String, dynamic>{'campaign_id': asString(r['id']), ...v}), done: 'Notification queued.');
          },
          icon: FluentIcons.alert_24_regular,
          when: (Map<String, dynamic> r) => asString(r['status']) == 'approved',
        ),
        RowAction(
          'End',
          (BuildContext c, Map<String, dynamic> r) async {
            if (!await confirmAction(c, title: 'End ${asString(r['name'])}?', lines: const <String>['The page and shelves close and shop prices go back to normal.'], confirmLabel: 'End')) {
              return false;
            }
            if (!c.mounted) {
              return false;
            }
            return act(c, () => s.api.post('/v1/admin/campaigns/${asString(r['id'])}/end'), done: 'Campaign ended.');
          },
          icon: FluentIcons.stop_24_regular,
          danger: true,
          when: (Map<String, dynamic> r) => asString(r['status']) != 'ended',
        ),
      ],
    ],
    onOpen: (BuildContext c, Map<String, dynamic> r) => showRecord(c, title: asString(r['name']), row: r),
  );

  static List<Field> _campaignFields(Map<String, dynamic> r) => <Field>[
    Field('name', 'Name', example: 'Diwali 2026', initial: r['name'], required: true),
    Field('slug', 'Page address', initial: r['slug'], required: true, hint: 'Lowercase with hyphens, like diwali-2026.'),
    Field(
      'kind',
      'Kind',
      kind: FieldKind.choice,
      initial: r['kind'] ?? 'festival',
      options: const <String, String>{'festival': 'Festival', 'season': 'Season', 'category': 'Category', 'brand': 'Brand', 'store': 'Shop', 'clearance': 'Clearance'},
    ),
    Field('tag_slug', 'Tag for campaign products', kind: FieldKind.pick, pick: picks.tag, initial: r['tag_slug'], hint: 'Products with this tag join the campaign, e.g. Diwali sweets.'),
    Field('greeting_en', 'Greeting (English)', example: 'Happy Diwali!', initial: r['greeting_en']),
    Field('greeting_hi', 'Greeting (Hindi)', example: 'दीपावली की शुभकामनाएँ!', initial: r['greeting_hi']),
    Field('greeting_mr', 'Greeting (Marathi)', example: 'दिवाळीच्या शुभेच्छा!', initial: r['greeting_mr']),
    Field('city_ids', 'Only these cities', kind: FieldKind.pickMany, pick: picks.city, initial: r['city_ids'], hint: 'Tap "Add city", e.g. Indore. Empty means every city.'),
    Field('service_keys', 'Only these services', kind: FieldKind.pickMany, pick: picks.service, initial: r['service_keys'], hint: 'Tap "Add service", e.g. Grocery. Empty means every service.'),
    Field('budget_paise', 'Budget', kind: FieldKind.rupees, who: 'HyperLocall\'s spending limit on this campaign', initial: r['budget_paise'] ?? 0),
    Field('starts_at', 'Starts', kind: FieldKind.when, initial: r['starts_at']),
    Field('ends_at', 'Ends', kind: FieldKind.when, initial: r['ends_at']),
  ];

  static Map<String, dynamic> _campaignBody(Map<String, dynamic> v) => <String, dynamic>{
    ...v,
    'tag_slug': asString(v['tag_slug']).isEmpty ? null : v['tag_slug'],
    'city_ids': v['city_ids'] ?? <int>[],
    'service_keys': v['service_keys'] ?? <String>[],
    'budget_paise': v['budget_paise'] ?? 0,
    'starts_at': v['starts_at'] ?? rfc3339(DateTime.now()),
    'ends_at': v['ends_at'] ?? rfc3339(DateTime.now().add(const Duration(days: 7))),
  };

  Widget _ads(Session s) => ResourcePage(
    session: s,
    search: search,
    title: 'Ads',
    subtitle: 'Sponsored products, search keywords, shop boosts and hero ads. Approve the campaign and its creatives to run it.',
    path: '/v1/admin/ads/campaigns',
    listKey: 'campaigns',
    filters: const <Filter>[
      Filter('status', 'Status', <String, String>{'': 'All', 'proposed': 'Proposed', 'approved': 'Running', 'paused': 'Paused', 'rejected': 'Rejected', 'exhausted': 'Budget used', 'ended': 'Ended'}),
    ],
    columns: <Col>[
      Col('Name', (Map<String, dynamic> r) => asString(r['name'])),
      Col('Advertiser', (Map<String, dynamic> r) => words(asString(r['advertiser_kind']))),
      Col('Product', (Map<String, dynamic> r) => words(asString(r['product']))),
      Col('Billing', (Map<String, dynamic> r) => asString(r['billing']).toUpperCase()),
      Col('Spent', (Map<String, dynamic> r) => '${rupees(asInt(r['spent_paise']))} of ${rupees(asInt(r['budget_paise']))}'),
      Col('Status', (Map<String, dynamic> r) => StatusText(asString(r['status']))),
    ],
    headerActions: <HeaderAction>[
      if (s.canMarket)
        HeaderAction('New ad', (BuildContext c) async {
          final Map<String, dynamic>? v = await askForm(
            c,
            title: 'New ad campaign',
            confirm: 'Create',
            note: 'For a brand or a shop. It starts as a draft; approve it to run.',
            fields: <Field>[
              Field('name', 'Name', example: 'Diwali 2026', required: true),
              Field('advertiser_kind', 'Advertiser', kind: FieldKind.choice, initial: 'brand', options: <String, String>{'brand': 'Brand', 'store': 'Shop'}),
              Field('brand_id', 'Brand (for a brand ad)', kind: FieldKind.pick, pick: picks.brand, hint: 'Tap to choose, e.g. Amul.'),
              Field('store_id', 'Shop (for a shop ad)', kind: FieldKind.pick, pick: picks.store, hint: 'Tap to choose, e.g. Sharma Kirana.'),
              Field(
                'product',
                'Ad type',
                kind: FieldKind.choice,
                initial: 'sponsored_product',
                options: <String, String>{
                  'sponsored_product': 'Sponsored product',
                  'sponsored_hero': 'Hero banner',
                  'keyword': 'Search keyword',
                  'store_boost': 'Shop boost',
                  'basket_suggestion': 'Cart suggestion',
                },
              ),
              Field('billing', 'Billing', kind: FieldKind.choice, initial: 'cpc', options: <String, String>{'cpc': 'Per click', 'cpm': 'Per 1000 views', 'daily': 'Per day'}),
              Field('bid_paise', 'Bid', kind: FieldKind.rupees, who: Pays.brandToUs, required: true),
              Field('budget_paise', 'Total budget', kind: FieldKind.rupees, who: Pays.brandToUs, required: true),
              Field('daily_cap_paise', 'Daily cap', kind: FieldKind.rupees, who: Pays.brandToUs),
              Field('keywords', 'Search words that show the ad', kind: FieldKind.words, example: 'milk', hint: 'Type one word, press Enter, then the next.'),
              Field('category_ids', 'Show in these categories', kind: FieldKind.pickMany, pick: picks.category, hint: 'Tap "Add category". Empty means everywhere.'),
              Field('city_ids', 'Show in these cities', kind: FieldKind.pickMany, pick: picks.city, hint: 'Tap "Add city". Empty means every city.'),
              Field('starts_at', 'Starts', kind: FieldKind.when),
              Field('ends_at', 'Ends', kind: FieldKind.when),
            ],
          );
          if (v == null || !c.mounted) {
            return false;
          }
          final Map<String, dynamic> body = <String, dynamic>{
            'id': '',
            ...v,
            'store_id': asString(v['store_id']).isEmpty ? null : v['store_id'],
            'daily_cap_paise': v['daily_cap_paise'] ?? 0,
            'spent_paise': 0,
            'city_ids': v['city_ids'] ?? <int>[],
            'service_keys': <String>[],
            'category_ids': v['category_ids'] ?? <int>[],
            'tag_slugs': <String>[],
            'keywords': v['keywords'] ?? <String>[],
            'starts_at': v['starts_at'] ?? rfc3339(DateTime.now()),
            'ends_at': v['ends_at'] ?? rfc3339(DateTime.now().add(const Duration(days: 14))),
            'status': 'draft',
            'status_note': '',
            'draft': true,
          };
          return act(c, () => s.api.post('/v1/admin/ads/campaigns', body: body), done: 'Ad saved. Add a creative, then approve it.');
        }, primary: true),
    ],
    actions: <RowAction>[
      if (s.canMarket) ...<RowAction>[
        RowAction(
          'Add creative',
          (BuildContext c, Map<String, dynamic> r) async {
            final Map<String, dynamic>? v = await askForm(
              c,
              title: 'Add a creative',
              confirm: 'Add',
              fields: <Field>[
                Field('kind', 'Kind', kind: FieldKind.choice, initial: 'product', options: <String, String>{'product': 'Product card', 'store': 'Shop card'}),
                Field('product_id', 'Product (for a product card)', kind: FieldKind.pick, pick: picks.product, hint: 'Tap and search, e.g. Amul butter.'),
              ],
            );
            if (v == null || !c.mounted) {
              return false;
            }
            return act(
              c,
              () => s.api.post(
                '/v1/admin/ads/campaigns/${asString(r['id'])}/creatives',
                body: <String, dynamic>{'kind': v['kind'], 'product_id': asString(v['product_id']).isEmpty ? null : v['product_id']},
              ),
              done: 'Creative added.',
            );
          },
          icon: FluentIcons.image_add_24_regular,
          when: (Map<String, dynamic> r) => <String>['draft', 'proposed', 'paused'].contains(asString(r['status'])),
        ),
        RowAction(
          'Approve',
          (BuildContext c, Map<String, dynamic> r) => _decide(c, s, '/v1/admin/ads/campaigns/${asString(r['id'])}/approve', 'Ad approved.'),
          icon: FluentIcons.checkmark_24_regular,
          when: (Map<String, dynamic> r) => <String>['draft', 'proposed', 'paused'].contains(asString(r['status'])),
        ),
        RowAction(
          'Pause',
          (BuildContext c, Map<String, dynamic> r) => _decide(c, s, '/v1/admin/ads/campaigns/${asString(r['id'])}/pause', 'Paused.'),
          icon: FluentIcons.pause_24_regular,
          when: (Map<String, dynamic> r) => asString(r['status']) == 'approved',
        ),
        RowAction(
          'Reject',
          (BuildContext c, Map<String, dynamic> r) async {
            final String? note = await askReason(c, title: 'Reject this ad', confirmLabel: 'Reject');
            if (note == null || !c.mounted) {
              return false;
            }
            return act(c, () => s.api.post('/v1/admin/ads/campaigns/${asString(r['id'])}/reject', body: <String, dynamic>{'note': note}), done: 'Rejected.');
          },
          icon: FluentIcons.dismiss_24_regular,
          danger: true,
          when: (Map<String, dynamic> r) => asString(r['status']) == 'proposed',
        ),
        RowAction(
          'End',
          (BuildContext c, Map<String, dynamic> r) => _decide(c, s, '/v1/admin/ads/campaigns/${asString(r['id'])}/end', 'Ad ended.'),
          icon: FluentIcons.stop_24_regular,
          danger: true,
          when: (Map<String, dynamic> r) => <String>['approved', 'paused'].contains(asString(r['status'])),
        ),
      ],
    ],
    onOpen: (BuildContext c, Map<String, dynamic> r) => showRecord(
      c,
      title: asString(r['name']),
      row: r,
      actions: (BuildContext c2) => <Widget>[
        for (final Map<String, dynamic> cr in asMapList(r['creatives']))
          if (asString(cr['status']) != 'approved' && s.canMarket)
            OutlinedButton(
              onPressed: () async {
                if (await act(c2, () => s.api.post('/v1/admin/ads/creatives/${asString(cr['id'])}/approve', body: <String, dynamic>{'note': ''}), done: 'Creative approved.') && c2.mounted) {
                  Navigator.of(c2).pop(true);
                }
              },
              child: Text('Approve creative ${asString(cr['kind'])}'),
            ),
      ],
    ),
  );

  Widget _brands(Session s) => ResourcePage(
    session: s,
    search: search,
    title: 'Brand accounts',
    subtitle: 'Brands that fund offers or buy ads. Their wallet pays for both.',
    path: '/v1/admin/brand-accounts',
    listKey: 'accounts',
    headerActions: <HeaderAction>[
      if (s.canMarket)
        HeaderAction('New brand account', (BuildContext c) async {
          final Map<String, dynamic>? v = await askForm(c, title: 'New brand account', confirm: 'Create', fields: _brandFields(const <String, dynamic>{}));
          if (v == null || !c.mounted) {
            return false;
          }
          return act(c, () => s.api.post('/v1/admin/brand-accounts', body: v), done: 'Brand account created.');
        }, primary: true),
    ],
    actions: <RowAction>[
      if (s.canMarket)
        RowAction('Edit', (BuildContext c, Map<String, dynamic> r) async {
          final Map<String, dynamic>? v = await askForm(c, title: 'Edit ${asString(r['legal_name'])}', fields: _brandFields(r));
          if (v == null || !c.mounted) {
            return false;
          }
          return act(c, () => s.api.patch('/v1/admin/brand-accounts/${asString(r['id'])}', body: v), done: 'Saved.');
        }, icon: FluentIcons.edit_24_regular),
      RowAction('Wallet', (BuildContext c, Map<String, dynamic> r) async {
        final int brand = asInt(r['brand_id']);
        try {
          final Map<String, dynamic> w = await s.api.get('/v1/admin/brands/$brand/wallet');
          final Map<String, dynamic> rep = await s.api.get('/v1/admin/brands/$brand/report');
          if (!c.mounted) {
            return false;
          }
          final bool? again = await showRecord(
            c,
            title: 'Wallet and report',
            row: <String, dynamic>{...w, 'report': rep},
            actions: (BuildContext c2) => <Widget>[
              if (s.canFinance || s.canMarket)
                FilledButton(
                  onPressed: () async {
                    final Map<String, dynamic>? v = await askForm(
                      c2,
                      title: 'Add money to the wallet',
                      confirm: 'Add',
                      note: 'Only after the brand\'s payment has arrived.',
                      fields: const <Field>[Field('amount_paise', 'Amount', kind: FieldKind.rupees, who: Pays.brandToUs, required: true)],
                    );
                    if (v == null || !c2.mounted) {
                      return;
                    }
                    if (await act(c2, () => s.api.post('/v1/admin/brands/$brand/wallet/topup', body: v), done: 'Wallet topped up.') && c2.mounted) {
                      Navigator.of(c2).pop(true);
                    }
                  },
                  child: const Text('Top up'),
                ),
            ],
          );
          return again == true;
        } on Object catch (e) {
          if (c.mounted) {
            showError(c, e);
          }
          return false;
        }
      }, icon: FluentIcons.wallet_24_regular),
    ],
  );

  static List<Field> _brandFields(Map<String, dynamic> r) => <Field>[
    Field('brand_id', 'Brand', kind: FieldKind.pick, pick: picks.brand, initial: r['brand_id'], picked: <String, String>{if (r['brand_id'] != null) asString(r['brand_id']): asString(r['brand_name'], 'Brand ${asString(r['brand_id'])}')}, required: true, hint: 'Tap to choose, e.g. Amul.'),
    Field('legal_name', 'Legal name', example: 'Gujarat Co-operative Milk Marketing Federation Ltd', initial: r['legal_name'], required: true),
    Field('gstin', 'GSTIN', example: '24AAAAG1234A1Z5', initial: r['gstin']),
    Field('verified', 'Documents checked', kind: FieldKind.toggle, initial: r['verified']),
    Field('status', 'Status', kind: FieldKind.choice, initial: r['status'] ?? 'active', options: const <String, String>{'active': 'Active', 'paused': 'Paused', 'closed': 'Closed'}),
  ];

  Widget _lists(Session s) => ResourcePage(
    session: s,
    search: search,
    title: 'Product lists',
    subtitle: 'Saved rules that pick products, like "under ₹99, in stock, 20% off or more". Studio rails and campaigns use them.',
    path: '/v1/admin/lists',
    listKey: 'lists',
    headerActions: <HeaderAction>[
      if (s.canMarket)
        HeaderAction('New list', (BuildContext c) async {
          final Map<String, dynamic>? v = await askForm(c, title: 'New product list', confirm: 'Create', fields: _listFields(const <String, dynamic>{}));
          if (v == null || !c.mounted) {
            return false;
          }
          return act(c, () => s.api.post('/v1/admin/lists', body: _listBody(v)), done: 'List saved.');
        }, primary: true),
    ],
    actions: <RowAction>[
      RowAction('Preview', (BuildContext c, Map<String, dynamic> r) async {
        try {
          final Map<String, dynamic> p = await s.api.post('/v1/admin/lists/preview', body: <String, dynamic>{'name': r['name'], 'mode': r['mode'], 'spec': r['spec'], 'sql': r['sql']});
          if (c.mounted) {
            await showRecord(c, title: 'What ${asString(r['name'])} picks now', row: p);
          }
        } on Object catch (e) {
          if (c.mounted) {
            showError(c, e);
          }
        }
        return false;
      }, icon: FluentIcons.eye_24_regular),
      if (s.canMarket) ...<RowAction>[
        RowAction('Edit', (BuildContext c, Map<String, dynamic> r) async {
          final Map<String, dynamic>? v = await askForm(c, title: 'Edit ${asString(r['name'])}', fields: _listFields(r));
          if (v == null || !c.mounted) {
            return false;
          }
          return act(c, () => s.api.patch('/v1/admin/lists/${asString(r['id'])}', body: _listBody(v)), done: 'Saved.');
        }, icon: FluentIcons.edit_24_regular),
        RowAction(
          'Refresh now',
          (BuildContext c, Map<String, dynamic> r) => act(c, () => s.api.post('/v1/admin/lists/${asString(r['id'])}/run'), done: 'List refreshed.'),
          icon: FluentIcons.arrow_sync_24_regular,
        ),
        RowAction(
          'Delete',
          (BuildContext c, Map<String, dynamic> r) async {
            if (!await confirmAction(
              c,
              title: 'Delete ${asString(r['name'])}?',
              lines: const <String>['Rails and campaigns using it show nothing until you pick another list.'],
              confirmLabel: 'Delete',
            )) {
              return false;
            }
            if (!c.mounted) {
              return false;
            }
            return act(c, () => s.api.delete('/v1/admin/lists/${asString(r['id'])}'), done: 'Deleted.');
          },
          icon: FluentIcons.delete_24_regular,
          danger: true,
        ),
      ],
    ],
  );

  static List<Field> _listFields(Map<String, dynamic> r) {
    final Map<String, dynamic> spec = asMap(r['spec']);
    return <Field>[
      Field('name', 'Name', example: 'Diwali 2026', initial: r['name'], required: true),
      Field('price_to_paise', 'Price up to', kind: FieldKind.rupees, initial: spec['price_to_paise']),
      Field('discount_from_bp', 'Discount at least', kind: FieldKind.percent, initial: spec['discount_from_bp']),
      Field('new_days', 'Added in the last N days', kind: FieldKind.integer, initial: spec['new_days']),
      Field('name_contains', 'Name contains', example: 'chocolate', initial: spec['name_contains']),
      Field('in_stock', 'In stock only', kind: FieldKind.toggle, initial: spec['in_stock'] ?? true),
      Field(
        'sort',
        'Order',
        kind: FieldKind.choice,
        initial: spec['sort'] ?? 'popular',
        options: const <String, String>{'popular': 'Most bought', 'discount': 'Biggest discount', 'price_low': 'Price: low to high', 'newest': 'Newest'},
      ),
      Field('refresh_minutes', 'Refresh every (minutes)', kind: FieldKind.integer, initial: r['refresh_minutes'] ?? 60),
      Field('status', 'Status', kind: FieldKind.choice, initial: r['status'] ?? 'active', options: const <String, String>{'active': 'Active', 'paused': 'Paused'}),
    ];
  }

  static Map<String, dynamic> _listBody(Map<String, dynamic> v) => <String, dynamic>{
    'name': v['name'],
    'mode': 'visual',
    'spec': <String, dynamic>{
      if (v['price_to_paise'] != null) 'price_to_paise': v['price_to_paise'],
      if (v['discount_from_bp'] != null) 'discount_from_bp': v['discount_from_bp'],
      if (v['new_days'] != null) 'new_days': v['new_days'],
      if (asString(v['name_contains']).isNotEmpty) 'name_contains': v['name_contains'],
      'in_stock': v['in_stock'] == true,
      'sort': v['sort'],
    },
    'refresh_minutes': v['refresh_minutes'] ?? 60,
    'status': v['status'],
  };
}
