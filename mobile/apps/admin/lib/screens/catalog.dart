// Catalog: the master product list (approve a shop's proposal, retire, fix details, tag), products
// with no pictures, categories, tags, search words (what a typed word also means), the app's
// editable texts, the mascot poses and the pictures that failed to load.

import 'package:flutter/material.dart';
import 'package:hl_kit/hl_kit.dart';

import '../session.dart';
import '../tools.dart';
import '../ui.dart';
import 'resource.dart';

/// CatalogHub is the catalog place.
class CatalogHub extends StatelessWidget {
  /// Creates the hub.
  const CatalogHub({super.key, required this.session, required this.search, required this.tools});

  /// session is who is signed in.
  final Session session;

  /// search is the top-bar text.
  final ValueNotifier<String> search;

  /// tools pick files for the mascot.
  final ConsoleTools tools;

  @override
  Widget build(BuildContext context) {
    final Session s = session;
    return HubPage(
      tabs: <(String, Widget)>[
        ('Products', _products(s)),
        (
          'No pictures',
          ResourcePage(
            session: s,
            search: search,
            title: 'Products with no pictures',
            subtitle: 'Approved products customers see without a photo. Add pictures from the shop app or here.',
            path: '/v1/admin/products/missing-images',
            listKey: 'products',
          ),
        ),
        ('Categories', _categories(s)),
        ('Tags', _tags(s)),
        ('Search words', _searchWords(s)),
        ('App texts', _texts(s)),
        ('Mascot', _mascot(s)),
        (
          'Broken pictures',
          ResourcePage(
            session: s,
            search: search,
            title: 'Broken pictures',
            subtitle: 'Files that failed to process or load, and products pointing at a missing picture.',
            path: '/v1/admin/media/broken',
            listKey: 'broken',
            header: (BuildContext c, Map<String, dynamic> a) {
              final int n = asMapList(a['products_with_missing_pictures']).length;
              return Text(n == 0 ? 'No product points at a missing picture.' : '$n products point at a missing picture.', style: c.hl.type.body);
            },
          ),
        ),
      ],
    );
  }

  Widget _products(Session s) => ResourcePage(
    session: s,
    search: search,
    title: 'Products',
    subtitle: 'The master list every shop sells from. Shops propose new products; approve or reject them here.',
    path: '/v1/admin/products',
    listKey: 'products',
    filters: const <Filter>[
      Filter('status', 'Status', <String, String>{'': 'All', 'proposed': 'Proposed', 'approved': 'Approved', 'rejected': 'Rejected', 'retired': 'Retired'}),
    ],
    columns: <Col>[
      Col('Name', (Map<String, dynamic> r) => asString(r['name'])),
      Col('Brand', (Map<String, dynamic> r) => asString(r['brand'])),
      Col('Pack', (Map<String, dynamic> r) => asString(r['unit_label'])),
      Col('Pictures', (Map<String, dynamic> r) => (r['image_ids'] is List ? (r['image_ids'] as List).length : 0).toString()),
      Col('Status', (Map<String, dynamic> r) => StatusText(asString(r['status']))),
      Col('Updated', (Map<String, dynamic> r) => formatWhen(r['updated_at'])),
    ],
    headerActions: <HeaderAction>[
      if (s.canCatalog)
        HeaderAction('New product', (BuildContext c) async {
          final Map<String, dynamic>? v = await askForm(
            c,
            title: 'New product (step 1 of 2)',
            note: 'Fill what is printed on the pack. Next you fill the product details (colour, size …) for its category.',
            confirm: 'Next',
            fields: _productFields(s, const <String, dynamic>{}),
          );
          if (v == null || !c.mounted) {
            return false;
          }
          final Map<String, String>? specs = await _askSpecs(c, s, asInt(v['category_id']), const <String, dynamic>{}, step: 'step 2 of 2');
          if (specs == null || !c.mounted) {
            return false;
          }
          return act(c, () => s.api.post('/v1/admin/products', body: _productBody(v, specs: specs)), done: 'Product created.');
        }, primary: true),
    ],
    actions: <RowAction>[
      if (s.canCatalog) ...<RowAction>[
        RowAction(
          'Approve',
          (BuildContext c, Map<String, dynamic> r) {
            return act(
              c,
              () => s.api.patch(
                '/v1/admin/products/${asString(r['id'])}',
                body: <String, dynamic>{'status': 'approved', 'specs': r['specs'] ?? <String, dynamic>{}, 'variant': r['variant'] ?? <String, dynamic>{}, 'image_ids': r['image_ids'] ?? <String>[]},
              ),
              done: 'Approved. Shops can sell it now.',
            );
          },
          icon: FluentIcons.checkmark_24_regular,
          when: (Map<String, dynamic> r) => asString(r['status']) == 'proposed',
        ),
        RowAction(
          'Reject',
          (BuildContext c, Map<String, dynamic> r) async {
            final String? note = await askReason(c, title: 'Reject this product', confirmLabel: 'Reject');
            if (note == null || !c.mounted) {
              return false;
            }
            return act(
              c,
              () => s.api.patch(
                '/v1/admin/products/${asString(r['id'])}',
                body: <String, dynamic>{
                  'status': 'rejected',
                  'status_note': note,
                  'specs': r['specs'] ?? <String, dynamic>{},
                  'variant': r['variant'] ?? <String, dynamic>{},
                  'image_ids': r['image_ids'] ?? <String>[],
                },
              ),
              done: 'Rejected. The shop sees your reason.',
            );
          },
          icon: FluentIcons.dismiss_24_regular,
          danger: true,
          when: (Map<String, dynamic> r) => asString(r['status']) == 'proposed',
        ),
        RowAction('Edit', (BuildContext c, Map<String, dynamic> r) async {
          final Map<String, dynamic>? v = await askForm(
            c,
            title: 'Edit ${asString(r['name'])} (step 1 of 2)',
            note: 'Next you can check the product details (colour, size …). Nothing you do not change is lost.',
            confirm: 'Next',
            fields: _productFields(s, r),
          );
          if (v == null || !c.mounted) {
            return false;
          }
          final Map<String, String>? specs = await _askSpecs(c, s, asInt(v['category_id']), asMap(r['specs']), step: 'step 2 of 2');
          if (specs == null || !c.mounted) {
            return false;
          }
          return act(
            c,
            () => s.api.patch('/v1/admin/products/${asString(r['id'])}', body: _productBody(v, specs: specs, variant: asMap(r['variant']), images: r['image_ids'])),
            done: 'Saved.',
          );
        }, icon: FluentIcons.edit_24_regular),
        RowAction('Details', (BuildContext c, Map<String, dynamic> r) async {
          final Map<String, String>? specs = await _askSpecs(c, s, asInt(r['category_id']), asMap(r['specs']));
          if (specs == null || !c.mounted) {
            return false;
          }
          return act(
            c,
            () => s.api.patch(
              '/v1/admin/products/${asString(r['id'])}',
              body: <String, dynamic>{'specs': specs, 'variant': r['variant'] ?? <String, dynamic>{}, 'image_ids': r['image_ids'] ?? <String>[]},
            ),
            done: 'Details saved.',
          );
        }, icon: FluentIcons.text_bullet_list_square_24_regular),
        RowAction('Tags', (BuildContext c, Map<String, dynamic> r) async {
          final Map<String, dynamic>? v = await askForm(
            c,
            title: 'Tags for ${asString(r['name'])}',
            fields: <Field>[
              Field(
                'tags',
                'Tags',
                kind: FieldKind.pickMany,
                pick: Picks(s.api).tag,
                initial: r['tags'] is List ? r['tags'] : null,
                hint: 'Tap "Add tag" and choose, e.g. Organic or Festive gifts. Tap × to take one off.',
              ),
            ],
          );
          if (v == null || !c.mounted) {
            return false;
          }
          return act(c, () => s.api.put('/v1/admin/products/${asString(r['id'])}/tags', body: v), done: 'Tags saved.');
        }, icon: FluentIcons.tag_24_regular),
        RowAction(
          'Retire',
          (BuildContext c, Map<String, dynamic> r) async {
            if (!await confirmAction(c, title: 'Retire ${asString(r['name'])}?', lines: const <String>['Shops stop selling it and customers no longer find it.'], confirmLabel: 'Retire')) {
              return false;
            }
            if (!c.mounted) {
              return false;
            }
            return act(
              c,
              () => s.api.patch(
                '/v1/admin/products/${asString(r['id'])}',
                body: <String, dynamic>{'status': 'retired', 'specs': r['specs'] ?? <String, dynamic>{}, 'variant': r['variant'] ?? <String, dynamic>{}, 'image_ids': r['image_ids'] ?? <String>[]},
              ),
              done: 'Retired.',
            );
          },
          icon: FluentIcons.archive_24_regular,
          danger: true,
          when: (Map<String, dynamic> r) => asString(r['status']) == 'approved',
        ),
      ],
    ],
    onOpen: (BuildContext c, Map<String, dynamic> r) => showRecord(c, title: asString(r['name']), row: r),
  );

  /// _productFields are what is printed on the pack. The product details (colour, size …) are the
  /// second step ([_askSpecs]); pictures come from the shop app or the No pictures tab.
  static List<Field> _productFields(Session s, Map<String, dynamic> r) => <Field>[
    Field('name', 'Product name', initial: r['name'], required: true, example: 'Amul Taaza Toned Milk', hint: 'The name customers see, as on the pack.'),
    Field('brand', 'Brand', initial: r['brand'], example: 'Amul'),
    Field(
      'category_id',
      'Category',
      kind: FieldKind.pick,
      pick: Picks(s.api).category,
      initial: r['category_id'],
      picked: <String, String>{if (r['category_id'] != null) asString(r['category_id']): asString(r['category_name'], 'Category ${asString(r['category_id'])}')},
      required: true,
      hint: 'Where it sits in the app, e.g. Dairy › Milk. It also decides which details are asked next.',
    ),
    Field('unit_label', 'Pack size', initial: r['unit_label'], example: '500 g, 1 L or 6 pcs', hint: 'As printed on the pack.'),
    Field('net_qty', 'Net quantity on the label', initial: r['net_qty'], example: '500 ml'),
    Field('gtin', 'Barcode number', initial: r['gtin'], example: '8901262010016', hint: 'The 8 to 14 digits under the barcode. Leave empty if there is none.'),
    Field('hsn_sac', 'HSN code (for GST)', initial: r['hsn_sac'], example: '0401', hint: 'Ask your CA if you are not sure.'),
    Field('gst_rate_bp', 'GST rate', kind: FieldKind.percent, who: 'Customer pays → Government (GST, the shop collects it)', initial: r['gst_rate_bp'], example: '5', hint: 'Leave empty to use the category\'s rate.'),
    Field('manufacturer', 'Made or packed by', initial: r['manufacturer'], example: 'Gujarat Co-operative Milk Marketing Federation'),
    Field('country_of_origin', 'Country of origin', initial: r['country_of_origin'] ?? 'India', example: 'India'),
    Field(
      'veg_type',
      'Veg mark',
      kind: FieldKind.choice,
      options: const <String, String>{'na': 'Not food', 'veg': 'Veg (green dot)', 'non_veg': 'Non-veg (red dot)', 'egg': 'Contains egg'},
      initial: r['veg_type'] ?? 'na',
    ),
    Field('description', 'Description', kind: FieldKind.multiline, initial: r['description'], example: 'Fresh toned milk, pasteurised. Keep refrigerated.'),
    Field('sold_loose', 'Sold loose (weighed when packed)', kind: FieldKind.toggle, initial: r['sold_loose'], hint: 'On for fruit, vegetables or grains sold by weight.'),
    Field('requires_rx', 'Needs a prescription', kind: FieldKind.toggle, initial: r['requires_rx'], hint: 'On for medicines a doctor must prescribe.'),
    Field('is_high_value', 'High value', kind: FieldKind.toggle, initial: r['is_high_value'], hint: 'On for costly items: the pilot checks the customer\'s code at the door.'),
  ];

  /// _productBody keeps the details, variant and pictures the product already has unless given.
  static Map<String, dynamic> _productBody(Map<String, dynamic> v, {Map<String, String>? specs, Map<String, dynamic>? variant, Object? images}) => <String, dynamic>{
    ...v..removeWhere((String k, dynamic x) => x == null || (x is String && x.isEmpty)),
    'specs': specs ?? <String, String>{},
    'variant': variant ?? <String, dynamic>{},
    'image_ids': images is List ? images : <String>[],
  };

  /// _specHint is a detail's help text, plus "Digits only." for numbers (null when neither).
  static String? _specHint(Map<String, dynamic> f) {
    final String text = <String>[if (asString(f['help']).isNotEmpty) asString(f['help']), if (f['number'] == true) 'Digits only.'].join(' ');
    return text.isEmpty ? null : text;
  }

  /// _askSpecs asks for a product's details, one labelled box per detail of its category (a
  /// dropdown where the category has fixed choices). Returns null when cancelled. A category with
  /// no details returns the current ones unchanged without asking.
  static Future<Map<String, String>?> _askSpecs(BuildContext c, Session s, int categoryId, Map<String, dynamic> current, {String step = ''}) async {
    Map<String, dynamic> tpl;
    try {
      tpl = await s.api.get('/v1/admin/catalog/spec-fields', query: <String, Object?>{'category_id': categoryId});
    } on Object catch (e) {
      if (c.mounted) {
        showError(c, e);
      }
      return null;
    }
    final List<Map<String, dynamic>> fields = asMapList(tpl['fields']);
    final Map<String, String> keep = current.map((String k, dynamic v) => MapEntry<String, String>(k, asString(v)));
    if (fields.isEmpty || !c.mounted) {
      return keep;
    }
    final Map<String, dynamic>? v = await askForm(
      c,
      title: step.isEmpty ? 'Product details' : 'Product details ($step)',
      note: 'These show on the product page under "Details". Category type: ${asString(tpl['template_name'])}.',
      confirm: 'Save',
      fields: <Field>[
        for (final Map<String, dynamic> f in fields)
          if (f['options'] is List && (f['options'] as List).isNotEmpty)
            Field(
              asString(f['key']),
              asString(f['label']),
              kind: FieldKind.choice,
              required: f['required'] == true,
              options: <String, String>{
                if (f['required'] != true) '': '— Not set —',
                for (final Object? o in f['options'] as List) asString(o): asString(o),
                // A value typed before the list existed stays choosable.
                if (keep[asString(f['key'])] != null && keep[asString(f['key'])]!.isNotEmpty) keep[asString(f['key'])]!: keep[asString(f['key'])]!,
              },
              initial: keep[asString(f['key'])] ?? (f['required'] == true ? asString((f['options'] as List).first) : ''),
              hint: asString(f['help']).isEmpty ? null : asString(f['help']),
            )
          else
            Field(
              asString(f['key']),
              asString(f['label']),
              kind: f['long'] == true ? FieldKind.multiline : FieldKind.text,
              required: f['required'] == true,
              initial: keep[asString(f['key'])],
              example: asString(f['example']).isEmpty ? '' : asString(f['example']),
              hint: _specHint(f),
            ),
      ],
    );
    if (v == null) {
      return null;
    }
    final Map<String, String> out = <String, String>{};
    v.forEach((String k, dynamic x) {
      final String t = asString(x).trim();
      if (t.isNotEmpty) {
        out[k] = t;
      }
    });
    return out;
  }

  Widget _categories(Session s) => ResourcePage(
    session: s,
    search: search,
    title: 'Categories',
    subtitle: 'Each service\'s aisles. Turning one off hides it everywhere.',
    path: '/v1/admin/services',
    listKey: 'categories',
    columns: <Col>[
      Col('Service', (Map<String, dynamic> r) => words(asString(r['service_key']))),
      Col('Name', (Map<String, dynamic> r) => asString(r['name_en'])),
      Col('Hindi', (Map<String, dynamic> r) => asString(r['name_hi'])),
      Col('Key', (Map<String, dynamic> r) => asString(r['key'])),
      Col('Parent', (Map<String, dynamic> r) => r['parent_id'] == null ? '—' : asString(r['parent_id'])),
      Col('Order', (Map<String, dynamic> r) => asInt(r['sort_order'])),
      Col('Picture', (Map<String, dynamic> r) => r['image_id'] == null ? '—' : 'Set'),
      Col('On', (Map<String, dynamic> r) => asBool(r['is_active']) ? 'Yes' : 'No'),
    ],
    headerActions: <HeaderAction>[
      if (s.canSwitch)
        HeaderAction('New category', (BuildContext c) async {
          final Map<String, dynamic>? v = await askForm(c, title: 'New category', confirm: 'Create', fields: _categoryFields(s, const <String, dynamic>{}));
          if (v == null || !c.mounted) {
            return false;
          }
          return act(c, () => s.api.post('/v1/admin/categories', body: v), done: 'Category created.');
        }, primary: true),
    ],
    actions: <RowAction>[
      if (s.canSwitch) ...<RowAction>[
        RowAction('Edit', (BuildContext c, Map<String, dynamic> r) async {
          final Map<String, dynamic>? v = await askForm(c, title: 'Edit ${asString(r['name_en'])}', fields: _categoryFields(s, r));
          if (v == null || !c.mounted) {
            return false;
          }
          return act(c, () => s.api.patch('/v1/admin/categories/${asInt(r['id'])}', body: v), done: 'Saved.');
        }, icon: FluentIcons.edit_24_regular),
        RowAction('Rules', (BuildContext c, Map<String, dynamic> r) async {
          final Map<String, dynamic> cfg = asMap(r['config']);
          final Map<String, dynamic>? v = await askForm(
            c,
            title: 'Rules for ${asString(r['name_en'])}',
            note: 'How this aisle sells: returns, payment, commission, delivery distance and sorting.',
            fields: _ruleFields(cfg),
          );
          if (v == null || !c.mounted) {
            return false;
          }
          final Map<String, dynamic> body = <String, dynamic>{
            ...cfg,
            ...v,
            'return_window_hours': ((v['return_window_days'] as int?) ?? 0) * 24,
            'max_radius_m': (((v['max_radius_km'] as num?) ?? 10) * 1000).round(),
            'commission_bp': v['commission_bp'] ?? 0,
            'perishable_minutes': v['perishable_minutes'] ?? 0,
          }
            ..remove('return_window_days')
            ..remove('max_radius_km');
          return act(c, () => s.api.put('/v1/admin/categories/${asInt(r['id'])}/config', body: body), done: 'Rules saved.');
        }, icon: FluentIcons.settings_24_regular),
        // The picture on the app's category tiles and the aisle rail (a square image, ideally a
        // framed tile like the bundled ones).
        RowAction('Picture', (BuildContext c, Map<String, dynamic> r) async {
          final PickedFile? file = await tools.pickFile(const <String>['.png', '.jpg', '.jpeg', '.webp']);
          if (file == null || !c.mounted) {
            return false;
          }
          return act(c, () async {
            final Map<String, dynamic> media =
                asMap((await s.api.upload('/v1/media', fields: <String, String>{'kind': 'image', 'purpose': 'category'}, filename: file.name, bytes: file.bytes))['media']);
            return s.api.patch('/v1/admin/categories/${asInt(r['id'])}', body: <String, dynamic>{'image_id': asString(media['id'])});
          }, done: 'Picture set. Apps show it on their next refresh.');
        }, icon: FluentIcons.image_24_regular),
        RowAction(
          'Remove picture',
          (BuildContext c, Map<String, dynamic> r) =>
              act(c, () => s.api.patch('/v1/admin/categories/${asInt(r['id'])}', body: const <String, dynamic>{'image_id': ''}), done: 'Picture removed.'),
          icon: FluentIcons.image_off_24_regular,
          when: (Map<String, dynamic> r) => r['image_id'] != null,
        ),
      ],
    ],
  );

  static List<Field> _categoryFields(Session s, Map<String, dynamic> r) => <Field>[
    Field(
      'service_key',
      'Service',
      kind: FieldKind.pick,
      pick: Picks(s.api).service,
      initial: r['service_key'],
      picked: <String, String>{if (r['service_key'] != null) asString(r['service_key']): words(asString(r['service_key']))},
      required: true,
      hint: 'Which part of the app it belongs to, e.g. Grocery or Pharmacy.',
    ),
    Field('key', 'Short code', initial: r['key'], required: true, example: 'dairy_bread', hint: 'Small letters and _ only. Used in links; do not change it later.'),
    Field('name_en', 'Name in English', initial: r['name_en'], required: true, example: 'Dairy & Bread'),
    Field('name_hi', 'Name in Hindi', initial: r['name_hi'], example: 'डेयरी और ब्रेड'),
    Field('name_mr', 'Name in Marathi', initial: r['name_mr'], example: 'डेअरी आणि ब्रेड'),
    Field(
      'parent_id',
      'Inside which category (optional)',
      kind: FieldKind.pick,
      pick: Picks(s.api).category,
      initial: r['parent_id'],
      hint: 'Leave empty for a main category. Pick one to make this a sub-category, e.g. Dairy › Milk.',
    ),
    Field('sort_order', 'Position in the list', kind: FieldKind.integer, initial: r['sort_order'], example: '1 shows first, 2 next …'),
    Field('is_active', 'Show in the app', kind: FieldKind.toggle, initial: r['is_active'] ?? true),
  ];

  /// _ruleFields are a category's selling rules as plain boxes and dropdowns. Customer options stay
  /// as they are (set with the service).
  static List<Field> _ruleFields(Map<String, dynamic> c) => <Field>[
    Field(
      'sales_mode',
      'How shops sell here',
      kind: FieldKind.choice,
      initial: c['sales_mode'] ?? 'shop_wise',
      options: const <String, String>{
        'shop_wise': 'Shop by shop (customer picks a shop)',
        'pooled': 'Pooled (we pick the best shop)',
        'choose_seller': 'Customer chooses a seller per item',
        'mixed': 'Mixed',
      },
    ),
    Field(
      'layout',
      'Page look',
      kind: FieldKind.choice,
      initial: c['layout'] ?? 'aisle',
      options: const <String, String>{'aisle': 'Aisle (grid)', 'pedestal': 'Pedestal (big pictures)', 'rows': 'Rows (list)', 'frosted': 'Frosted cards'},
    ),
    Field(
      'spec_template',
      'Product details asked for',
      kind: FieldKind.choice,
      initial: c['spec_template'] ?? '',
      options: const <String, String>{
        '': 'None (groceries, fresh food)',
        'electronics_full': 'Electronics and mobiles (full specs)',
        'electronics_basic': 'Electronics accessories and appliances',
        'fashion': 'Clothes and footwear',
        'toys': 'Toys',
        'general': 'General goods (stationery, home)',
        'packaged_food': 'Packaged food and drinks',
        'food': 'Cooked food and sweets',
      },
      hint: 'Decides the detail boxes (colour, size …) on every product in this category.',
    ),
    Field('commission_bp', 'Commission', kind: FieldKind.percent, who: Pays.shopToUs, initial: c['commission_bp'], example: '8', hint: 'Used when a shop has no commission of its own.'),
    Field('return_window_days', 'Days a customer can return', kind: FieldKind.integer, initial: asInt(c['return_window_hours'], 168) ~/ 24, example: '7', hint: '0 means no returns.'),
    Field(
      'return_condition',
      'Returns accepted when',
      kind: FieldKind.choice,
      initial: c['return_condition'] ?? 'unopened',
      options: const <String, String>{
        'unopened': 'Unopened',
        'size_or_defect': 'Wrong size or a defect',
        'defects_only': 'Only a defect',
        'reported_at_delivery': 'Reported at the door',
        'none': 'Never',
      },
    ),
    Field('max_radius_km', 'Farthest delivery', kind: FieldKind.integer, initial: asInt(c['max_radius_m'], 10000) ~/ 1000, example: '10 (km)', hint: 'In km from the shop.'),
    Field(
      'who_can_fulfil',
      'Vehicles that may carry it',
      kind: FieldKind.pickMany,
      initial: c['who_can_fulfil'],
      options: const <String, String>{'bicycle': 'Bicycle', 'bike': 'Bike', 'three_wheeler': 'Three-wheeler', 'mini_truck': 'Mini truck'},
      hint: 'Tap "Add" and choose, e.g. Bike. Big items need a three-wheeler or mini truck.',
    ),
    Field(
      'goods_class',
      'Kind of goods',
      kind: FieldKind.choice,
      initial: c['goods_class'] ?? 'general',
      options: const <String, String>{'general': 'General', 'food': 'Food', 'chemical': 'Chemicals (never with food or medicine)', 'medicine': 'Medicine'},
    ),
    Field('perishable_minutes', 'Spoils after (minutes on the road)', kind: FieldKind.integer, initial: c['perishable_minutes'], example: '45 for ice cream, 0 if it keeps'),
    Field(
      'sorts',
      'Sort options shown',
      kind: FieldKind.pickMany,
      initial: c['sorts'],
      options: const <String, String>{
        'relevance': 'Relevance',
        'popular': 'Popular',
        'newest': 'Newest',
        'on_promotion': 'On offer',
        'discount': 'Biggest discount',
        'price_low': 'Price: low to high',
        'price_high': 'Price: high to low',
        'fastest': 'Fastest delivery',
        'rating': 'Top rated',
      },
      hint: 'Empty shows every sort.',
    ),
    Field('allow_split', 'Allow splitting one order across shops', kind: FieldKind.toggle, initial: c['allow_split']),
    Field('cod_enabled', 'Cash on delivery allowed', kind: FieldKind.toggle, initial: c['cod_enabled'] ?? true),
    Field('razorpay_enabled', 'Card and EMI (Razorpay) allowed', kind: FieldKind.toggle, initial: c['razorpay_enabled']),
    Field('prescription_required', 'Needs a prescription', kind: FieldKind.toggle, initial: c['prescription_required']),
    Field('otp_to_start', 'Customer code needed to start the job', kind: FieldKind.toggle, initial: c['otp_to_start'], hint: 'For home services: the worker asks the customer for the code.'),
  ];

  Widget _tags(Session s) => ResourcePage(
    session: s,
    search: search,
    title: 'Tags',
    subtitle: 'Labels that group products across categories: themes, campaigns, brands, diets and occasions.',
    path: '/v1/admin/tags',
    listKey: 'tags',
    columns: <Col>[
      Col('Slug', (Map<String, dynamic> r) => asString(asMap(r['tag'])['slug'])),
      Col('Label', (Map<String, dynamic> r) => asString(asMap(r['tag'])['label_en'])),
      Col('Kind', (Map<String, dynamic> r) => words(asString(asMap(r['tag'])['kind']))),
      Col('Products', (Map<String, dynamic> r) => asInt(r['products'])),
      Col('On', (Map<String, dynamic> r) => asMap(r['tag'])['is_active'] != false ? 'Yes' : 'No'),
    ],
    headerActions: <HeaderAction>[
      if (s.canCatalog)
        HeaderAction('New tag', (BuildContext c) async {
          final Map<String, dynamic>? v = await askForm(c, title: 'New tag', confirm: 'Create', fields: _tagFields(const <String, dynamic>{}));
          if (v == null || !c.mounted) {
            return false;
          }
          return act(c, () => s.api.post('/v1/admin/tags', body: v), done: 'Tag created.');
        }, primary: true),
    ],
    actions: <RowAction>[
      if (s.canCatalog)
        RowAction('Edit', (BuildContext c, Map<String, dynamic> r) async {
          final Map<String, dynamic> t = asMap(r['tag']);
          final Map<String, dynamic>? v = await askForm(c, title: 'Edit ${asString(t['label_en'])}', fields: _tagFields(t));
          if (v == null || !c.mounted) {
            return false;
          }
          return act(c, () => s.api.patch('/v1/admin/tags/${asString(t['slug'])}', body: v), done: 'Saved.');
        }, icon: FluentIcons.edit_24_regular),
    ],
  );

  static List<Field> _tagFields(Map<String, dynamic> t) => <Field>[
    Field('slug', 'Short code', initial: t['slug'], required: true, example: 'festive_gifts', hint: '2 to 30 small letters, digits or _. Used in links.'),
    Field('label_en', 'Name in English', initial: t['label_en'], required: true, example: 'Festive gifts'),
    Field('label_hi', 'Name in Hindi', initial: t['label_hi'], example: 'त्योहार के तोहफ़े'),
    Field('label_mr', 'Name in Marathi', initial: t['label_mr'], example: 'सणाच्या भेटी'),
    Field(
      'kind',
      'Kind',
      kind: FieldKind.choice,
      initial: t['kind'] ?? 'theme',
      options: const <String, String>{'theme': 'Theme', 'campaign': 'Campaign', 'brand': 'Brand', 'diet': 'Diet', 'occasion': 'Occasion'},
    ),
    Field('service_key', 'Only for one service (optional)', initial: t['service_key'], example: 'grocery', hint: 'Leave empty to use it everywhere.'),
    Field('is_active', 'On', kind: FieldKind.toggle, initial: t['is_active'] ?? true),
  ];

  Widget _searchWords(Session s) => ResourcePage(
    session: s,
    search: search,
    title: 'Search words',
    subtitle: 'What a typed word also means, so "aale" finds ginger and "doodh" finds milk.',
    path: '/v1/admin/search-words',
    listKey: 'words',
    filters: const <Filter>[
      Filter('lang', 'Language', <String, String>{'': 'All', 'en': 'English', 'hi': 'Hindi', 'mr': 'Marathi'}),
    ],
    columns: <Col>[
      Col('Word', (Map<String, dynamic> r) => asString(r['word'])),
      Col('Means', (Map<String, dynamic> r) => (r['means'] is List ? (r['means'] as List).join(', ') : '')),
      Col('Language', (Map<String, dynamic> r) => asString(r['lang'])),
    ],
    headerActions: <HeaderAction>[if (s.canCatalog) HeaderAction('Add word', (BuildContext c) => _editWord(c, s, const <String, dynamic>{}), primary: true)],
    actions: <RowAction>[
      if (s.canCatalog) ...<RowAction>[
        RowAction('Edit', (BuildContext c, Map<String, dynamic> r) => _editWord(c, s, r), icon: FluentIcons.edit_24_regular),
        RowAction(
          'Remove',
          (BuildContext c, Map<String, dynamic> r) async {
            if (!await confirmAction(c, title: 'Remove "${asString(r['word'])}"?', lines: const <String>['Search stops treating it as another word.'], confirmLabel: 'Remove')) {
              return false;
            }
            if (!c.mounted) {
              return false;
            }
            return act(c, () => s.api.delete('/v1/admin/search-words/${Uri.encodeComponent(asString(r['word']))}'), done: 'Removed.');
          },
          icon: FluentIcons.delete_24_regular,
          danger: true,
        ),
      ],
    ],
  );

  static Future<bool> _editWord(BuildContext c, Session s, Map<String, dynamic> r) async {
    final Map<String, dynamic>? v = await askForm(
      c,
      title: r.isEmpty ? 'Add a search word' : 'Edit "${asString(r['word'])}"',
      fields: <Field>[
        Field('word', 'Word people type', initial: r['word'], required: true, example: 'doodh'),
        Field('means', 'It also means', kind: FieldKind.words, initial: r['means'], required: true, example: 'milk', hint: 'Type one word, press Enter, then the next. e.g. milk, then dairy.'),
        Field('lang', 'Language', kind: FieldKind.choice, initial: r['lang'] ?? 'hi', options: const <String, String>{'en': 'English', 'hi': 'Hindi', 'mr': 'Marathi'}),
      ],
    );
    if (v == null || !c.mounted) {
      return false;
    }
    final String word = asString(v.remove('word')).toLowerCase();
    return act(c, () => s.api.put('/v1/admin/search-words/${Uri.encodeComponent(word)}', body: v), done: 'Saved.');
  }

  Widget _texts(Session s) => ResourcePage(
    session: s,
    search: search,
    title: 'App texts',
    subtitle: 'Words the apps load from the server, in English, Hindi and Marathi. Changes show on the next app start.',
    path: '/v1/admin/texts',
    listKey: 'texts',
    columns: <Col>[
      Col('Key', (Map<String, dynamic> r) => asString(r['key'])),
      Col('English', (Map<String, dynamic> r) => asString(r['en'])),
      Col('Hindi', (Map<String, dynamic> r) => asString(r['hi'])),
      Col('Marathi', (Map<String, dynamic> r) => asString(r['mr'])),
      Col('Updated', (Map<String, dynamic> r) => formatWhen(r['updated_at'])),
    ],
    headerActions: <HeaderAction>[if (s.canMarket) HeaderAction('Add text', (BuildContext c) => _editText(c, s, const <String, dynamic>{}), primary: true)],
    actions: <RowAction>[if (s.canMarket) RowAction('Edit', (BuildContext c, Map<String, dynamic> r) => _editText(c, s, r), icon: FluentIcons.edit_24_regular)],
  );

  static Future<bool> _editText(BuildContext c, Session s, Map<String, dynamic> r) async {
    final Map<String, dynamic>? v = await askForm(
      c,
      title: r.isEmpty ? 'Add a text' : 'Edit ${asString(r['key'])}',
      fields: <Field>[
        if (r.isEmpty) const Field('key', 'Key', required: true, hint: 'Like checkout.no_hidden_charges.'),
        Field('en', 'English', example: 'Add to cart', kind: FieldKind.multiline, initial: r['en'], required: true),
        Field('hi', 'Hindi', example: 'कार्ट में डालें', kind: FieldKind.multiline, initial: r['hi'], required: true),
        Field('mr', 'Marathi', example: 'कार्टमध्ये टाका', kind: FieldKind.multiline, initial: r['mr'], required: true),
      ],
    );
    if (v == null || !c.mounted) {
      return false;
    }
    final String key = r.isEmpty ? asString(v.remove('key')) : asString(r['key']);
    return act(c, () => s.api.put('/v1/admin/texts/${Uri.encodeComponent(key)}', body: v), done: 'Saved.');
  }

  Widget _mascot(Session s) => ResourcePage(
    session: s,
    search: search,
    title: 'Mascot poses',
    subtitle: 'Replace a pose with your own picture or animated WebP; the apps load it after their next start. Reset goes back to the pose built into the app.',
    path: '/v1/admin/mascot',
    listKey: 'poses',
    columns: <Col>[
      Col(
        'Pose',
        (Map<String, dynamic> r) => Row(
          mainAxisSize: MainAxisSize.min,
          children: <Widget>[
            MascotView(pose: asString(r['key']), size: 40),
            const SizedBox(width: 8),
            Text(words(asString(r['key']))),
          ],
        ),
      ),
      Col('Picture', (Map<String, dynamic> r) => r['media_id'] == null ? 'Built in' : 'Replaced'),
      Col('Recolour', (Map<String, dynamic> r) => asBool(r['recolor']) ? 'Yes' : 'No'),
      Col('Updated by', (Map<String, dynamic> r) => asString(r['updated_by'], '—')),
    ],
    actions: <RowAction>[
      if (s.canMarket) ...<RowAction>[
        RowAction('Replace', (BuildContext c, Map<String, dynamic> r) async {
          final PickedFile? file = await tools.pickFile(const <String>['.png', '.webp', '.gif']);
          if (file == null || !c.mounted) {
            return false;
          }
          return act(c, () async {
            final Map<String, dynamic> media = asMap((await s.api.upload('/v1/media', fields: <String, String>{'kind': 'image', 'purpose': 'theme'}, filename: file.name, bytes: file.bytes))['media']);
            return s.api.put('/v1/admin/mascot/${asString(r['key'])}', body: <String, dynamic>{'media_id': asString(media['id']), 'recolor': asBool(r['recolor'])});
          }, done: 'Pose replaced. Apps show it after their next start.');
        }, icon: FluentIcons.image_24_regular),
        RowAction(
          'Reset',
          (BuildContext c, Map<String, dynamic> r) {
            return act(c, () => s.api.delete('/v1/admin/mascot/${asString(r['key'])}'), done: 'Back to the built-in pose.');
          },
          icon: FluentIcons.arrow_undo_24_regular,
          when: (Map<String, dynamic> r) => r['media_id'] != null,
        ),
      ],
    ],
  );
}
