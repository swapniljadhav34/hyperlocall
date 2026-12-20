// The Studio's pieces: everything you can add, with an everyday name, one line on what it does, a
// live mini copy drawn by the app's own code, and a short "See how it works" demo. Most pieces are
// legos (Text, Picture, Button, Box, Product card, Product row…); a few are ready-made blocks
// (Picture tiles, Price buttons, Shortcut buttons). Every lego is an object that goes inside any
// other: a Button inside a Product card, a Product card in a row, a grid, a box or a slide.
//
// This file also holds the lego tree helpers (find, add, remove, move) the Studio uses.

import 'dart:convert';

import 'package:flutter/material.dart';
import 'package:hl_kit/hl_kit.dart';

import '../session.dart';
import 'studio_lego.dart';

Map<String, dynamic> _t(String en) => <String, dynamic>{'en': en, 'hi': '', 'mr': ''};

/// LegoPiece is one thing in the Add panel.
class LegoPiece {
  /// Creates a piece.
  const LegoPiece(this.id, this.name, this.group, this.what, this.icon, {this.node, this.design});

  /// id names it; name is what people call it; group is its drawer; what says what it does.
  final String id, name, group, what;

  /// icon is its small picture.
  final IconData icon;

  /// node builds a fresh lego (null for a ready-made block).
  final Map<String, dynamic> Function()? node;

  /// design is the code of a ready-made block (see legoDesigns).
  final String? design;

  /// part is true for the pieces of a card (they show one item, so they go inside a card).
  bool get part => id.startsWith('item_') || id == 'add_button';
}

/// pieceGroups are the drawers of the Add panel, in order.
const List<String> pieceGroups = <String>['Basics', 'Products', 'Banners', 'Shop by', 'Navigation', 'Card parts'];

/// cardDesigns are the six starting product cards (each made of legos the owner can change).
const List<(String, String, String)> cardDesigns = <(String, String, String)>[
  ('simple', 'Simple', 'Photo, name, price and Add.'),
  ('savings', 'Savings', 'Shows the discount and the old price.'),
  ('big_photo', 'Big photo', 'A tall photo first.'),
  ('fashion', 'Fashion', 'Tall photo, name and price.'),
  ('daily', 'Daily delivery', 'Says "Subscribe" on the button.'),
  ('row', 'Side by side', 'Small photo on the left, words on the right.'),
];

/// cardDesign builds starting card [id] as a Product card lego.
Map<String, dynamic> cardDesign(String id) {
  Map<String, dynamic> l(String kind, [Map<String, dynamic> more = const <String, dynamic>{}]) => <String, dynamic>{'kind': kind, ...more};
  final Map<String, dynamic> priceRow = l('container', <String, dynamic>{
    'dir': 'across',
    'gap': 6,
    'children': <Object>[
      l('item_price', <String, dynamic>{'width': 'fill'}),
      l('add_button'),
    ],
  });
  final List<Object> parts = switch (id) {
    'savings' => <Object>[
      l('item_discount'),
      l('item_photo', <String, dynamic>{'height': 100}),
      l('item_name'),
      l('item_pack'),
      l('container', <String, dynamic>{
        'dir': 'across',
        'gap': 6,
        'children': <Object>[l('item_price'), l('item_mrp')],
      }),
      l('add_button', <String, dynamic>{'width': 'full'}),
    ],
    'big_photo' => <Object>[
      l('item_photo', <String, dynamic>{'height': 150}),
      l('item_name'),
      priceRow,
    ],
    'fashion' => <Object>[
      l('item_photo', <String, dynamic>{'height': 190, 'fit': 'cover'}),
      l('item_name'),
      l('item_price'),
    ],
    'daily' => <Object>[
      l('item_photo', <String, dynamic>{'height': 100}),
      l('item_name'),
      l('item_pack'),
      l('item_price'),
      l('add_button', <String, dynamic>{'label': _t('Subscribe'), 'width': 'full', 'style': 'soft'}),
    ],
    'row' => <Object>[
      l('container', <String, dynamic>{
        'dir': 'across',
        'gap': 10,
        'children': <Object>[
          l('item_photo', <String, dynamic>{'height': 64, 'width': 's'}),
          l('container', <String, dynamic>{
            'width': 'fill',
            'gap': 2,
            'children': <Object>[l('item_name'), l('item_pack'), priceRow],
          }),
        ],
      }),
    ],
    _ => <Object>[
      l('item_photo', <String, dynamic>{'height': 110}),
      l('item_name'),
      l('item_pack'),
      priceRow,
    ],
  };
  return l('product_card', <String, dynamic>{'children': parts, if (id == 'row') 'width': 'full', if (id == 'fashion') 'width': 'l'});
}

Map<String, dynamic> _l(String kind, [Map<String, dynamic> more = const <String, dynamic>{}]) => <String, dynamic>{'kind': kind, ...more};
Map<String, dynamic> _ref(String kind, {String rule = '', int limit = 10}) => <String, dynamic>{'kind': kind, if (rule.isNotEmpty) 'rule': rule, 'limit': limit};
const Map<String, dynamic> _shopNow = <String, dynamic>{'type': 'open_search', 'target': 'offers'};

/// legoStatCard is one square card for Moving cards: a small label, a big line and a small note,
/// in a look: glass (frosted, for a photo behind), colour, dark or light.
Map<String, dynamic> legoStatCard(String label, String value, String note, String look, {String colour = '#4447D9'}) {
  final (String? bg, String ink) = switch (look) {
    'colour' => (colour, '#FFFFFF'),
    'dark' => ('#1E1B4B', '#FFFFFF'),
    'light' => ('#FFFFFF', '#1E1B4B'),
    _ => (null, '#FFFFFF'),
  };
  return _l('container', <String, dynamic>{
    'pad': 12,
    'gap': 2,
    'corner': 26,
    'height': 130,
    'glass': ?(look == 'glass' ? true : null),
    'bg_color': ?bg,
    'text_color': ink,
    'shadow': 'soft',
    'children': <Object>[
      _l('text', <String, dynamic>{'text': _t(label), 'size': 'small'}),
      _l('spacer', <String, dynamic>{'height': 28}),
      _l('text', <String, dynamic>{'text': _t(value), 'size': 'big', 'bold': true}),
      _l('text', <String, dynamic>{'text': _t(note), 'size': 'small'}),
    ],
  });
}

/// legoMovingCards is a row of four moving cards, ready to change.
Map<String, dynamic> legoMovingCards() => _l('track', <String, dynamic>{
  'item_w': 130,
  'height': 130,
  'gap': 10,
  'step_ms': 2600,
  'children': <Object>[
    legoStatCard('THIS WEEK', '15', 'orders delivered', 'glass'),
    legoStatCard('FASTEST', '9 min', 'delivery near you', 'colour'),
    legoStatCard('YOU SAVED', 'Big', 'on fresh picks', 'dark'),
    legoStatCard('SHOPS', '40+', 'open near you', 'light'),
  ],
});

/// legoPieces is everything the Add panel lists.
final List<LegoPiece> legoPieces = <LegoPiece>[
  LegoPiece('text', 'Text', 'Basics', 'A heading or a short line.', FluentIcons.text_t_24_regular, node: () => _l('text', <String, dynamic>{'text': _t('Your words here'), 'size': 'title'})),
  LegoPiece(
    'picture',
    'Picture',
    'Basics',
    'One of your photos. Words can go on top.',
    FluentIcons.image_24_regular,
    node: () => _l('picture', <String, dynamic>{'media_id': '{{media}}', 'height': 160, 'corner': 16}),
  ),
  LegoPiece(
    'button',
    'Button',
    'Basics',
    'Opens something when tapped. Any colour.',
    FluentIcons.cursor_click_24_regular,
    node: () => _l('button', <String, dynamic>{'label': _t('Shop now'), 'shape': 'pill', 'action': _shopNow}),
  ),
  LegoPiece(
    'container',
    'Box',
    'Basics',
    'Holds other pieces, under or beside each other.',
    FluentIcons.square_24_regular,
    node: () => _l('container', <String, dynamic>{
      'gap': 8,
      'corner': 16,
      'bg_color': '#F3EEFF',
      'children': <Object>[
        _l('text', <String, dynamic>{'text': _t('Inside a box'), 'size': 'title'}),
      ],
    }),
  ),
  LegoPiece('spacer', 'Space', 'Basics', 'Empty room between pieces.', FluentIcons.arrow_autofit_height_24_regular, node: () => _l('spacer', <String, dynamic>{'height': 16})),
  LegoPiece('divider', 'Line', 'Basics', 'A thin line to split parts.', FluentIcons.line_horizontal_1_24_regular, node: () => _l('divider')),
  LegoPiece('badge', 'Badge', 'Basics', 'A small label like "New" or "Hot".', FluentIcons.tag_24_regular, node: () => _l('badge', <String, dynamic>{'text': _t('New'), 'icon': 'star'})),
  LegoPiece(
    'track',
    'Moving cards',
    'Banners',
    'Square cards that glide sideways one by one: glass, colour, dark or light, each with its own words and picture.',
    FluentIcons.arrow_right_24_regular,
    node: () => legoMovingCards(),
  ),
  LegoPiece(
    'tip',
    'Tip card',
    'Basics',
    'A small card with words and the mascot. Put it anywhere, on top of anything.',
    FluentIcons.lightbulb_24_regular,
    node: () => _l('tip', <String, dynamic>{'text': _t('Tap a deal to save more'), 'mascot': MascotPose.all.first}),
  ),
  LegoPiece('mascot', 'Mascot', 'Basics', 'Our mascot, in any pose.', FluentIcons.emoji_24_regular, node: () => _l('mascot', <String, dynamic>{'mascot': MascotPose.all.first, 'height': 80})),
  LegoPiece(
    'product_card',
    'Product card',
    'Products',
    'One product. Change any part of it.',
    FluentIcons.box_24_regular,
    node: () => <String, dynamic>{...cardDesign('simple'), 'data_ref': _ref('dynamic', rule: 'bestsellers', limit: 1)},
  ),
  LegoPiece(
    'product_rail',
    'Product row',
    'Products',
    'Products sliding sideways, one card each.',
    FluentIcons.arrow_right_24_regular,
    node: () => _l('product_rail', <String, dynamic>{
      'data_ref': _ref('dynamic', rule: 'bestsellers'),
      'children': <Object>[cardDesign('simple')],
    }),
  ),
  LegoPiece(
    'grid',
    'Product grid',
    'Products',
    'Products in rows of 2, 3 or 4.',
    FluentIcons.grid_24_regular,
    node: () => _l('grid', <String, dynamic>{
      'columns': 2,
      'data_ref': _ref('dynamic', rule: 'newest', limit: 6),
      'children': <Object>[cardDesign('simple')],
    }),
  ),
  LegoPiece(
    'banner',
    'Banner',
    'Banners',
    'A photo with words and a button on it.',
    FluentIcons.image_alt_text_24_regular,
    node: () => _l('picture', <String, dynamic>{
      'media_id': '{{media}}',
      'height': 180,
      'corner': 18,
      'bg_overlay': 30,
      'children': <Object>[
        _l('text', <String, dynamic>{'text': _t('Weekend special'), 'size': 'title', 'text_color': '#FFFFFF'}),
        _l('button', <String, dynamic>{'label': _t('Shop now'), 'shape': 'pill', 'size': 'small', 'action': _shopNow}),
      ],
    }),
  ),
  LegoPiece(
    'pager',
    'Sliding banner',
    'Banners',
    'Photos that slide by themselves.',
    FluentIcons.slide_multiple_24_regular,
    node: () => _l('pager', <String, dynamic>{
      'height': 170,
      'children': <Object>[
        _l('picture', <String, dynamic>{'media_id': '{{media}}', 'height': 170, 'action': _shopNow}),
        _l('picture', <String, dynamic>{
          'media_id': '{{media2}}',
          'height': 170,
          'action': const <String, dynamic>{'type': 'open_search', 'target': 'fresh'},
        }),
      ],
    }),
  ),
  const LegoPiece('tiles', 'Picture tiles', 'Banners', 'Three to six photos of different sizes.', FluentIcons.grid_dots_24_regular, design: '2A'),
  LegoPiece(
    'timer',
    'Sale timer',
    'Banners',
    'A clock counting down to the end of a sale.',
    FluentIcons.timer_24_regular,
    node: () => _l('timer', <String, dynamic>{'text': _t('Sale ends in'), 'ends_at': DateTime.now().add(const Duration(hours: 6)).toUtc().toIso8601String()}),
  ),
  LegoPiece(
    'category_tile',
    'Category tiles',
    'Shop by',
    'Your categories as tiles.',
    FluentIcons.apps_24_regular,
    node: () => _l('category_tile', <String, dynamic>{'columns': 4, 'data_ref': _ref('categories', limit: 8)}),
  ),
  LegoPiece(
    'shop_card',
    'Shop cards',
    'Shop by',
    'Nearby shops, sliding sideways.',
    FluentIcons.building_shop_24_regular,
    node: () => _l('shop_card', <String, dynamic>{'data_ref': _ref('stores', limit: 6)}),
  ),
  LegoPiece('brand_logo', 'Brand logos', 'Shop by', 'Round brand logos in a row.', FluentIcons.star_24_regular, node: () => _l('brand_logo', <String, dynamic>{'data_ref': _ref('brands', limit: 8)})),
  LegoPiece(
    'list',
    'Shop list',
    'Shop by',
    'Shops one under another, with a photo.',
    FluentIcons.text_bullet_list_ltr_24_regular,
    node: () => _l('list', <String, dynamic>{'data_ref': _ref('stores', limit: 5)}),
  ),
  const LegoPiece('prices', 'Price buttons', 'Shop by', 'Buttons like Under ₹49, Under ₹99.', FluentIcons.money_24_regular, design: '11A'),
  LegoPiece(
    'tabs',
    'Tabs',
    'Navigation',
    'Buttons on top; each shows its own pieces.',
    FluentIcons.tabs_24_regular,
    node: () => _l('tabs', <String, dynamic>{
      'tabs': <Object>[
        <String, dynamic>{
          'label': _t('Favourites'),
          'children': <Object>[
            _l('product_rail', <String, dynamic>{
              'data_ref': _ref('dynamic', rule: 'bestsellers', limit: 8),
              'children': <Object>[cardDesign('simple')],
            }),
          ],
        },
        <String, dynamic>{
          'label': _t('New'),
          'children': <Object>[
            _l('product_rail', <String, dynamic>{
              'data_ref': _ref('dynamic', rule: 'newest', limit: 8),
              'children': <Object>[cardDesign('simple')],
            }),
          ],
        },
      ],
    }),
  ),
  LegoPiece(
    'chips',
    'Chips',
    'Navigation',
    'Small round buttons that search.',
    FluentIcons.pill_24_regular,
    node: () => _l('chips', <String, dynamic>{
      'chips': <Object>[
        <String, dynamic>{'label': _t('Organic')},
        <String, dynamic>{'label': _t('Fresh fruit')},
        <String, dynamic>{'label': _t('Combo packs')},
      ],
    }),
  ),
  LegoPiece('search', 'Search box', 'Navigation', 'A box that opens search.', FluentIcons.search_24_regular, node: () => _l('search', <String, dynamic>{'hint': _t('Search for milk, bread, eggs…')})),
  const LegoPiece('shortcuts', 'Shortcut buttons', 'Navigation', 'Round buttons to Offers, Reorder, Help…', FluentIcons.flash_24_regular, design: '13A'),
  LegoPiece('item_photo', 'Item photo', 'Card parts', 'The photo of the card\'s item.', FluentIcons.image_24_regular, node: () => _l('item_photo', <String, dynamic>{'height': 110})),
  LegoPiece('item_name', 'Item name', 'Card parts', 'The name of the item.', FluentIcons.text_t_24_regular, node: () => _l('item_name')),
  LegoPiece('item_pack', 'Pack size', 'Card parts', 'Like 1 kg or 500 ml.', FluentIcons.scales_24_regular, node: () => _l('item_pack')),
  LegoPiece('item_price', 'Price', 'Card parts', 'The price today.', FluentIcons.money_24_regular, node: () => _l('item_price')),
  LegoPiece('item_mrp', 'Crossed-out MRP', 'Card parts', 'The old price, crossed out.', FluentIcons.text_strikethrough_24_regular, node: () => _l('item_mrp')),
  LegoPiece('item_discount', 'Discount badge', 'Card parts', 'Like 18% OFF.', FluentIcons.receipt_24_regular, node: () => _l('item_discount')),
  LegoPiece('add_button', 'Add button', 'Card parts', 'Adds the item to the basket. Any colour.', FluentIcons.cart_24_regular, node: () => _l('add_button')),
];

/// pieceById finds a piece.
LegoPiece? pieceById(String id) {
  for (final LegoPiece p in legoPieces) {
    if (p.id == id) {
      return p;
    }
  }
  return null;
}

/// legoNames are the everyday names of the legos (for Layers and the Edit panel).
const Map<String, String> legoNames = <String, String>{
  'container': 'Box',
  'text': 'Text',
  'picture': 'Picture',
  'button': 'Button',
  'product_card': 'Product card',
  'product_rail': 'Product row',
  'grid': 'Grid',
  'pager': 'Sliding banner',
  'list': 'List',
  'tabs': 'Tabs',
  'search': 'Search box',
  'input': 'Type box',
  'chips': 'Chips',
  'spacer': 'Space',
  'mascot': 'Mascot',
  'badge': 'Badge',
  'divider': 'Line',
  'timer': 'Sale timer',
  'category_tile': 'Category tiles',
  'shop_card': 'Shop cards',
  'brand_logo': 'Brand logos',
  'item_photo': 'Item photo',
  'item_name': 'Item name',
  'item_pack': 'Pack size',
  'item_price': 'Price',
  'item_mrp': 'Crossed-out MRP',
  'item_discount': 'Discount badge',
  'add_button': 'Add button',
  'tip': 'Tip card',
  'track': 'Moving cards',
};

/// holdsLegos is true for a block made of pieces: a "Build your own" section, or a banner, popup
/// or tip card with pieces inside it (props.root).
bool holdsLegos(Map<String, dynamic> b) => asString(b['type']) == 'custom_section' || (asString(b['type']) == 'inline_contextual_banner' && asMap(b['props'])['root'] is Map);

/// legoSized are the pieces whose height a drag in the Studio may set (the rest follow their
/// content's height).
const Set<String> legoSized = <String>{'container', 'picture', 'pager', 'item_photo', 'spacer', 'mascot', 'tip', 'track'};

/// legoIcon is a lego's small picture.
IconData legoIcon(String kind) {
  for (final LegoPiece p in legoPieces) {
    if (p.id == kind) {
      return p.icon;
    }
  }
  return switch (kind) {
    'input' => FluentIcons.textbox_24_regular,
    _ => FluentIcons.puzzle_piece_24_regular,
  };
}

/// legoHolders are the legos that hold other pieces.
const Set<String> legoHolders = <String>{'container', 'track', 'product_card', 'category_tile', 'shop_card', 'brand_logo', 'product_rail', 'grid', 'pager', 'list', 'picture'};

/// legoCards are the legos that draw one item (inside them go the card parts).
const Set<String> legoCards = <String>{'product_card', 'category_tile', 'shop_card', 'brand_logo'};

/// legoListKinds are the legos that may load their own items.
const Set<String> legoListKinds = <String>{'product_card', 'product_rail', 'grid', 'pager', 'list', 'category_tile', 'shop_card', 'brand_logo'};

// ---- The lego tree ----

/// legoCopy is a deep copy of a lego (or any JSON).
Map<String, dynamic> legoCopy(Map<String, dynamic> n) => (jsonDecode(jsonEncode(n)) as Map<dynamic, dynamic>).cast<String, dynamic>();

/// legoAt finds the lego at [path] ("r", "r.0", "r.2.t1.0") in [root]; a "tN" step is a tab.
Map<String, dynamic>? legoAt(Map<String, dynamic> root, String path) {
  final List<String> steps = path.split('.');
  if (steps.isEmpty || steps.first != 'r') {
    return null;
  }
  Map<String, dynamic> cur = root;
  for (final String s in steps.skip(1)) {
    final bool tab = s.startsWith('t');
    final Object? raw = cur[tab ? 'tabs' : 'children'];
    final List<dynamic> list = raw is List ? raw : const <dynamic>[];
    final int i = int.tryParse(tab ? s.substring(1) : s) ?? -1;
    if (i < 0 || i >= list.length || list[i] is! Map) {
      return null;
    }
    cur = list[i] is Map<String, dynamic> ? list[i] as Map<String, dynamic> : (list[i] as Map).cast<String, dynamic>();
  }
  return cur;
}

/// legoParentPath is the path of the piece holding [path] ('' for the root).
String legoParentPath(String path) {
  final int i = path.lastIndexOf('.');
  return i < 0 ? '' : path.substring(0, i);
}

/// legoIndex is [path]'s place among its brothers (-1 for the root; tabs give their number).
int legoIndex(String path) {
  final String last = path.split('.').last;
  return last == 'r' ? -1 : int.tryParse(last.startsWith('t') ? last.substring(1) : last) ?? -1;
}

/// legoMaxDepth and legoMaxPieces are the server's limits for one section.
const int legoMaxDepth = 10, legoMaxPieces = 150;

/// legoMaxLists is how many pieces of one section may load their own items (as the server allows),
/// and legoMaxTabs how many tabs one tabs piece may have.
const int legoMaxLists = 24, legoMaxTabs = 8;

/// legoHeight is how many levels [node] uses itself (1 for a piece with nothing inside; a tab adds
/// nothing).
int legoHeight(Map<String, dynamic> node) {
  int most = 0;
  for (final Object? k in (node['children'] as List<dynamic>? ?? const <dynamic>[])) {
    if (k is Map<String, dynamic>) {
      final int h = legoHeight(k);
      most = h > most ? h : most;
    }
  }
  for (final Object? t in (node['tabs'] as List<dynamic>? ?? const <dynamic>[])) {
    if (t is Map<String, dynamic>) {
      final int h = legoHeight(t) - 1;
      most = h > most ? h : most;
    }
  }
  return 1 + most;
}

/// legoDepth is how deep [path] is (the root is 1; a tab adds nothing).
int legoDepth(String path) => path.split('.').where((String s) => !s.startsWith('t')).length;

/// legoKids is the list of pieces inside [n] (made when missing).
List<dynamic> legoKids(Map<String, dynamic> n) {
  final Object? raw = n['children'];
  if (raw is List<dynamic>) {
    return raw;
  }
  final List<dynamic> made = <dynamic>[];
  n['children'] = made;
  return made;
}

/// legoCount counts the legos in [root]; legoListCount those with their own items.
int legoCount(Map<String, dynamic> root) => _walk(root).length;

/// legoListCount counts the legos that load their own items.
int legoListCount(Map<String, dynamic> root) => _walk(root).where((Map<String, dynamic> n) => n['data_ref'] is Map).length;

List<Map<String, dynamic>> _walk(Map<String, dynamic> n) {
  final List<Map<String, dynamic>> out = <Map<String, dynamic>>[n];
  for (final Object? k in (n['children'] is List ? n['children'] as List<dynamic> : const <dynamic>[])) {
    if (k is Map) {
      out.addAll(_walk(k.cast<String, dynamic>()));
    }
  }
  for (final Object? t in (n['tabs'] is List ? n['tabs'] as List<dynamic> : const <dynamic>[])) {
    if (t is Map) {
      for (final Object? k in (t['children'] is List ? t['children'] as List<dynamic> : const <dynamic>[])) {
        if (k is Map) {
          out.addAll(_walk(k.cast<String, dynamic>()));
        }
      }
    }
  }
  return out;
}

/// legoTreeRows lists every piece of [root] in order: (path, depth, node). Tabs show as rows too.
List<(String, int, Map<String, dynamic>)> legoTreeRows(Map<String, dynamic> root) {
  final List<(String, int, Map<String, dynamic>)> out = <(String, int, Map<String, dynamic>)>[];
  void walk(Map<String, dynamic> n, String path, int depth) {
    out.add((path, depth, n));
    final List<dynamic> kids = n['children'] is List ? n['children'] as List<dynamic> : const <dynamic>[];
    for (int i = 0; i < kids.length; i++) {
      if (kids[i] is Map) {
        walk((kids[i] as Map).cast<String, dynamic>(), '$path.$i', depth + 1);
      }
    }
    final List<dynamic> tabs = n['tabs'] is List ? n['tabs'] as List<dynamic> : const <dynamic>[];
    for (int i = 0; i < tabs.length; i++) {
      if (tabs[i] is Map) {
        walk((tabs[i] as Map).cast<String, dynamic>(), '$path.t$i', depth + 1);
      }
    }
  }

  if (root.isNotEmpty) {
    walk(root, 'r', 0);
  }
  return out;
}

/// legoTitle names a piece in plain words ("Button · Shop now", "Tab · Fruit").
String legoTitle(Map<String, dynamic> n, String path) {
  if (path.split('.').last.startsWith('t')) {
    final int paise = asInt(n['price_paise']);
    final String words = legoText(n['label']);
    return 'Tab · ${words.isEmpty && paise > 0 ? formatRupees(paise).replaceAll('.00', '') : words}';
  }
  final String kind = asString(n['kind']);
  final String name = legoNames[kind] ?? kind;
  final String said = legoText(n['text']).isNotEmpty
      ? legoText(n['text'])
      : legoText(n['label']).isNotEmpty
      ? legoText(n['label'])
      : legoText(n['hint']);
  return said.isEmpty ? name : '$name · $said';
}

/// legoRemove takes the piece at [path] out of [root] and returns it (null for the root).
Map<String, dynamic>? legoRemove(Map<String, dynamic> root, String path) {
  final Map<String, dynamic>? parent = legoAt(root, legoParentPath(path));
  final String last = path.split('.').last;
  if (parent == null || last == 'r' || last.startsWith('t')) {
    return null;
  }
  final List<dynamic> kids = legoKids(parent);
  final int i = int.tryParse(last) ?? -1;
  if (i < 0 || i >= kids.length) {
    return null;
  }
  final Object? gone = kids.removeAt(i);
  return gone is Map ? gone.cast<String, dynamic>() : null;
}

/// legoInsert puts [node] into the piece at [parentPath] at [index] (the end when null) and
/// returns its path.
String? legoInsert(Map<String, dynamic> root, String parentPath, Map<String, dynamic> node, {int? index}) {
  final Map<String, dynamic>? parent = legoAt(root, parentPath);
  if (parent == null) {
    return null;
  }
  final List<dynamic> kids = legoKids(parent);
  final int at = (index ?? kids.length).clamp(0, kids.length);
  kids.insert(at, node);
  return '$parentPath.$at';
}

/// legoPathOf finds where [node] sits in [root] (it is marked for a moment, since a map read
/// through a cast view is not the same object).
String? legoPathOf(Map<String, dynamic> root, Map<String, dynamic> node) {
  node['__find'] = true;
  String? at;
  for (final (String path, int _, Map<String, dynamic> n) in legoTreeRows(root)) {
    if (n['__find'] == true) {
      at = path;
      break;
    }
  }
  node.remove('__find');
  return at;
}

/// legoMove moves the piece at [from] before, into or after the piece at [to] ("before", "inside",
/// "after") and returns its new path (null when it can't: into itself, or the root).
String? legoMove(Map<String, dynamic> root, String from, String to, String where) {
  if (from == 'r' || to == from || to.startsWith('$from.')) {
    return null;
  }
  final Map<String, dynamic>? moving = legoAt(root, from);
  final Map<String, dynamic>? target = legoAt(root, to);
  if (moving == null || target == null) {
    return null;
  }
  if (where != 'inside' && (to == 'r' || to.split('.').last.startsWith('t'))) {
    return null;
  }
  legoRemove(root, from);
  final String? at = legoPathOf(root, target);
  if (at == null) {
    return null;
  }
  if (where == 'inside') {
    return legoInsert(root, at, moving);
  }
  final int i = legoIndex(at);
  return legoInsert(root, legoParentPath(at), moving, index: where == 'after' ? i + 1 : i);
}

/// legoFill swaps sample markers ({{media}}) for real picture ids.
Object? legoFill(Object? v, List<String> media) {
  if (v is String) {
    if (v == '{{media}}') {
      return media.isEmpty ? '' : media.first;
    }
    if (v == '{{media2}}') {
      return media.isEmpty ? '' : media[media.length > 1 ? 1 : 0];
    }
    return v;
  }
  if (v is Map) {
    return <String, dynamic>{for (final MapEntry<dynamic, dynamic> e in v.entries) e.key.toString(): legoFill(e.value, media)};
  }
  if (v is List) {
    return v.map((Object? x) => legoFill(x, media)).toList();
  }
  return v;
}

// ---- Mini copies and demos ----

/// sampleItems are made-up items the mini copies show (no server call).
final Hydration sampleItems = Hydration(
  products: <ProductCard>[
    for (final (String id, String name, int price, int mrp) in <(String, String, int, int)>[('s1', 'Fresh apples', 9900, 12000), ('s2', 'Milk 1 L', 6400, 6400), ('s3', 'Brown bread', 4500, 5000)])
      ProductCard.fromJson(<String, dynamic>{
        'product_id': id,
        'name': name,
        'unit_label': '1 pack',
        'best_offer': <String, dynamic>{'offer_id': 'o$id', 'price_paise': price, 'mrp_paise': mrp, 'in_stock': true, 'max_per_order': 5},
      }),
  ],
  categories: const <SduiTile>[
    SduiTile(id: '1', title: 'Fruits', link: ''),
    SduiTile(id: '2', title: 'Dairy', link: ''),
    SduiTile(id: '3', title: 'Bakery', link: ''),
    SduiTile(id: '4', title: 'Snacks', link: ''),
  ],
  stores: <SduiStore>[
    SduiStore.fromJson(<String, dynamic>{'id': 'st1', 'name': 'Sharma Kirana', 'tagline': '10 min'}),
  ],
  brands: <SduiBrand>[
    SduiBrand.fromJson(<String, dynamic>{'id': '1', 'name': 'Amul'}),
    SduiBrand.fromJson(<String, dynamic>{'id': '2', 'name': 'Tata'}),
  ],
);

/// stripRefs drops every own list from a copy of [n], so a mini copy shows the sample items.
Map<String, dynamic> stripRefs(Map<String, dynamic> n) {
  final Map<String, dynamic> c = legoCopy(n)..remove('data_ref');
  for (final String k in <String>['children', 'tabs']) {
    if (c[k] is List) {
      c[k] = <Object?>[for (final Object? x in c[k] as List<dynamic>) x is Map ? stripRefs(x.cast<String, dynamic>()) : x];
    }
  }
  return c;
}

/// LegoMini draws a lego small, with the app's own code and the sample items. [item] puts a card
/// part inside a sample card so it shows.
class LegoMini extends StatelessWidget {
  /// Creates the mini copy.
  const LegoMini({super.key, required this.session, required this.node, this.height = 96});

  /// session gives the server address for photos.
  final Session session;

  /// node is the lego to draw.
  final Map<String, dynamic> node;

  /// height is how tall the copy is.
  final double height;

  @override
  Widget build(BuildContext context) {
    Map<String, dynamic> n = stripRefs(node);
    final String kind = asString(n['kind']);
    if (kind.startsWith('item_') || kind == 'add_button') {
      n = <String, dynamic>{
        'kind': 'product_card',
        'width': 'full',
        'children': <Object>[n],
      };
    }
    final SduiBlock block = SduiBlock.fromJson(<String, dynamic>{
      'id': 'mini',
      'type': 'custom_section',
      'props': <String, dynamic>{'root': n},
    });
    final HlApi api = HlApi(
      config: HlConfig(app: HlApp.customer, apiBase: session.api.base, appVersion: '9.9.9'),
      tokens: TokenStore(app: 'studio-mini', box: MemorySecretBox()),
    );
    return SizedBox(
      height: height,
      child: ClipRect(
        child: IgnorePointer(
          child: FittedBox(
            fit: BoxFit.contain,
            alignment: Alignment.topCenter,
            child: SizedBox(
              width: 360,
              child: MediaQuery(
                data: MediaQuery.of(context).copyWith(size: const Size(360, 640)),
                child: SduiHost(
                  repo: SduiRepo(api: api, cache: MemoryCache(), appVersion: '9.9.9'),
                  place: const SduiPlace(18.52, 73.85),
                  hooks: SduiHooks(onAction: (_, _) {}, qtyOf: (_) => 0, setQty: (_, _, _) {}),
                  child: ColoredBox(
                    color: context.hl.colors.canvas,
                    child: LegoSection(block: block, data: sampleItems),
                  ),
                ),
              ),
            ),
          ),
        ),
      ),
    );
  }
}

/// PieceDemo is a short looping demo of a piece: it slides onto a small phone page and gets a tap.
class PieceDemo extends StatefulWidget {
  /// Creates the demo of [child] (the piece's mini copy).
  const PieceDemo({super.key, required this.child, required this.what});

  /// child is the piece drawn small; what is the line under the demo.
  final Widget child;
  final String what;

  @override
  State<PieceDemo> createState() => _PieceDemoState();
}

class _PieceDemoState extends State<PieceDemo> with SingleTickerProviderStateMixin {
  late final AnimationController _run = AnimationController(vsync: this, duration: const Duration(milliseconds: 3200))..repeat();

  @override
  void dispose() {
    _run.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData hl = context.hl;
    return Column(
      children: <Widget>[
        SizedBox(
          height: 170,
          child: AnimatedBuilder(
            animation: _run,
            builder: (BuildContext context, Widget? _) {
              final double t = _run.value;
              final double slide = Curves.easeOutBack.transform((t / 0.35).clamp(0, 1));
              final double tap = ((t - 0.55) / 0.25).clamp(0, 1);
              return Center(
                child: Container(
                  width: 120,
                  height: 160,
                  padding: const EdgeInsets.all(6),
                  decoration: BoxDecoration(
                    color: Colors.white,
                    borderRadius: BorderRadius.circular(18),
                    border: Border.all(color: HlBrand.indigo, width: 2),
                  ),
                  child: Stack(
                    clipBehavior: Clip.none,
                    children: <Widget>[
                      Column(
                        children: <Widget>[
                          Container(
                            height: 16,
                            decoration: BoxDecoration(
                              gradient: const LinearGradient(colors: HlBrand.header),
                              borderRadius: BorderRadius.circular(6),
                            ),
                          ),
                          const SizedBox(height: 4),
                          for (int i = 0; i < 2; i++)
                            Container(
                              height: 10,
                              margin: const EdgeInsets.only(bottom: 4),
                              decoration: BoxDecoration(color: HlBrand.lavender, borderRadius: BorderRadius.circular(4)),
                            ),
                        ],
                      ),
                      Positioned(
                        left: (1 - slide) * -140,
                        right: (1 - slide) * 140,
                        top: 52,
                        child: Opacity(
                          opacity: slide.clamp(0, 1),
                          child: Container(
                            decoration: BoxDecoration(
                              border: Border.all(color: tap > 0 && tap < 1 ? HlBrand.indigo : Colors.transparent, width: 2),
                              borderRadius: BorderRadius.circular(8),
                            ),
                            child: SizedBox(height: 60, child: widget.child),
                          ),
                        ),
                      ),
                      if (tap > 0 && tap < 1)
                        Positioned(
                          left: 50,
                          top: 72,
                          child: Container(
                            width: 18 + tap * 14,
                            height: 18 + tap * 14,
                            decoration: BoxDecoration(
                              shape: BoxShape.circle,
                              color: HlBrand.indigo.withValues(alpha: 0.35 * (1 - tap)),
                            ),
                          ),
                        ),
                    ],
                  ),
                ),
              );
            },
          ),
        ),
        Text(
          widget.what,
          textAlign: TextAlign.center,
          style: hl.type.caption.copyWith(color: hl.colors.ink2),
        ),
        Text(
          'Drag it onto the phone, or tap Add. Then tap it to change it.',
          textAlign: TextAlign.center,
          style: hl.type.caption.copyWith(color: hl.colors.muted),
        ),
      ],
    );
  }
}

/// PieceLibrary is the left "Add" panel: search, drawers of piece cards (mini copy, name, what it
/// does, Add, ▶ See how it works), and the ready-made blocks under them.
class PieceLibrary extends StatefulWidget {
  /// Creates the panel.
  const PieceLibrary({super.key, required this.session, required this.onAdd, this.enabled = true, this.inCard = false, this.where = '', this.more, this.embedded = false});

  /// session gives the server address.
  final Session session;

  /// onAdd adds a piece.
  final ValueChanged<LegoPiece> onAdd;

  /// enabled is false when the page can't change; inCard shows the card parts first.
  final bool enabled, inCard;

  /// where says where a new piece goes ("Goes inside: Product card").
  final String where;

  /// more is the ready-made blocks list shown at the end.
  final Widget? more;

  /// embedded lays it out as a column inside another scrolling list.
  final bool embedded;

  @override
  State<PieceLibrary> createState() => _PieceLibraryState();
}

class _PieceLibraryState extends State<PieceLibrary> {
  final TextEditingController _q = TextEditingController();
  String _demo = '';

  @override
  void dispose() {
    _q.dispose();
    super.dispose();
  }

  Widget _card(BuildContext context, LegoPiece p) {
    final HlThemeData hl = context.hl;
    final LegoDesign? d = p.design == null ? null : legoByCode(p.design!);
    final Widget mini = p.node != null
        ? LegoMini(session: widget.session, node: p.node!(), height: 84)
        : SizedBox(
            height: 84,
            child: Center(child: Icon(p.icon, size: 40, color: HlBrand.indigo)),
          );
    final Widget card = Container(
      decoration: BoxDecoration(
        color: Colors.white,
        borderRadius: BorderRadius.circular(16),
        border: Border.all(color: HlBrand.lavenderLine),
      ),
      clipBehavior: Clip.antiAlias,
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: <Widget>[
          if (_demo == p.id) PieceDemo(what: p.what, child: mini) else mini,
          Padding(
            padding: const EdgeInsets.fromLTRB(10, 6, 4, 6),
            child: Row(
              children: <Widget>[
                Icon(p.icon, size: 18, color: HlBrand.indigo),
                const SizedBox(width: 6),
                Expanded(
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: <Widget>[
                      Text(p.name, style: hl.type.label),
                      Text(
                        p.what,
                        maxLines: 2,
                        overflow: TextOverflow.ellipsis,
                        style: hl.type.caption.copyWith(color: hl.colors.ink2),
                      ),
                      if (d != null) Text('Ready-made block', style: hl.type.caption.copyWith(color: hl.colors.muted)),
                    ],
                  ),
                ),
                IconButton(
                  tooltip: _demo == p.id ? 'Stop the demo' : 'See how it works',
                  onPressed: () => setState(() => _demo = _demo == p.id ? '' : p.id),
                  icon: Icon(_demo == p.id ? FluentIcons.stop_24_regular : FluentIcons.play_circle_24_regular, size: 20, color: HlBrand.indigo),
                ),
                if (widget.enabled)
                  FilledButton(
                    style: FilledButton.styleFrom(visualDensity: VisualDensity.compact, padding: const EdgeInsets.symmetric(horizontal: 12)),
                    onPressed: () => widget.onAdd(p),
                    child: const Text('Add'),
                  ),
              ],
            ),
          ),
        ],
      ),
    );
    if (!widget.enabled || widget.embedded) {
      return card;
    }
    return Draggable<LegoPiece>(
      data: p,
      dragAnchorStrategy: pointerDragAnchorStrategy,
      feedback: Material(
        color: Colors.transparent,
        child: Opacity(opacity: 0.92, child: SizedBox(width: 260, child: card)),
      ),
      childWhenDragging: Opacity(opacity: 0.4, child: card),
      child: MouseRegion(cursor: SystemMouseCursors.grab, child: card),
    );
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData hl = context.hl;
    final String q = _q.text.trim().toLowerCase();
    final List<String> groups = widget.inCard ? <String>['Card parts', ...pieceGroups.where((String g) => g != 'Card parts')] : pieceGroups;
    final List<Widget> children = <Widget>[
      Text('Add a piece', style: hl.type.heading),
      Text(widget.where.isEmpty ? 'Drag a piece onto the phone, or tap Add.' : widget.where, style: hl.type.caption.copyWith(color: hl.colors.ink2)),
      SizedBox(height: hl.space.sm),
      TextField(
        controller: _q,
        onChanged: (_) => setState(() {}),
        decoration: InputDecoration(
          isDense: true,
          prefixIcon: const Icon(FluentIcons.search_24_regular, size: 18),
          hintText: 'Find a piece, e.g. button or banner',
          border: OutlineInputBorder(borderRadius: BorderRadius.circular(12)),
        ),
      ),
      for (final String g in groups) ...<Widget>[
        if (legoPieces.any((LegoPiece p) => p.group == g && (q.isEmpty || p.name.toLowerCase().contains(q) || p.what.toLowerCase().contains(q)))) ...<Widget>[
          Padding(
            padding: EdgeInsets.only(top: hl.space.md, bottom: hl.space.xs),
            child: Text(g, style: hl.type.label.copyWith(color: HlBrand.indigo)),
          ),
          if (g == 'Card parts')
            Padding(
              padding: const EdgeInsets.only(bottom: 6),
              child: Text('These go inside a Product card.', style: hl.type.caption.copyWith(color: hl.colors.muted)),
            ),
          for (final LegoPiece p in legoPieces.where((LegoPiece p) => p.group == g && (q.isEmpty || p.name.toLowerCase().contains(q) || p.what.toLowerCase().contains(q))))
            Padding(
              padding: EdgeInsets.only(bottom: hl.space.sm),
              child: _card(context, p),
            ),
        ],
      ],
      if (widget.more != null && q.isEmpty) ...<Widget>[SizedBox(height: hl.space.lg), widget.more!],
    ];
    if (widget.embedded) {
      return Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: children);
    }
    return ListView(padding: EdgeInsets.all(hl.space.md), children: children);
  }
}
