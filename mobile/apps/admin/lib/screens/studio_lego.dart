// The Studio's legos: every ready-made block design, in drawers, each drawn live with real items
// (a small copy of exactly what customers will see). Drag a lego onto the phone or between the
// page's blocks to add it, or tap "Add". Codes like 1A, 4B name a design: the number is the kind
// of block, the letter its look.

import 'dart:async';

import 'package:flutter/material.dart';
import 'package:hl_kit/hl_kit.dart';

import '../session.dart';
import 'studio_live.dart' show studioPlace, studioSpot;
import 'studio_pieces.dart' show legoMovingCards;

/// LegoDesign is one ready-made block: a kind of block with a chosen look and sample settings.
class LegoDesign {
  /// Creates a design.
  const LegoDesign(this.code, this.name, this.type, this.drawer, {this.props = const <String, dynamic>{}, this.cardVariant, this.ref, this.note = ''});

  /// code is the short name, like "4B".
  final String code;

  /// name says what it looks like.
  final String name;

  /// type is the block type the server knows.
  final String type;

  /// drawer is the group it is listed under.
  final String drawer;

  /// props are its sample settings ("{{media}}" becomes a real photo id).
  final Map<String, dynamic> props;

  /// cardVariant is the card look, for blocks that draw cards.
  final String? cardVariant;

  /// ref is where its items come from (null: the block's usual source).
  final Map<String, dynamic>? ref;

  /// note is one line on when to use it.
  final String note;
}

/// legoDrawers are the drawers in the order they show.
const List<String> legoDrawers = <String>['Build your own', 'Banners', 'Popups', 'Products', 'Categories & brands', 'Deals & prices', 'Shortcuts', 'Shop page'];

Map<String, dynamic> _t(String en) => <String, dynamic>{'en': en, 'hi': '', 'mr': ''};

/// legoDesigns is every lego.
final List<LegoDesign> legoDesigns = <LegoDesign>[
  for (final (String l, String name, String layout) in <(String, String, String)>[
    ('A', 'Big sliding banner', 'slider'),
    ('B', 'Cover-flow banner', 'cover_flow'),
    ('C', 'Peek banner (next slide shows)', 'peek'),
    ('D', 'Fading banner', 'fade'),
  ])
    LegoDesign('1$l', name, 'hero_carousel', 'Banners',
        props: <String, dynamic>{
          'layout': layout,
          'autoplay_ms': 3500,
          'height': 'medium',
          'slides': <Map<String, dynamic>>[
            <String, dynamic>{'media_id': '{{media}}', 'title': 'Fresh deals today', 'subtitle': 'Delivered in minutes', 'cta': 'Shop now', 'action': <String, dynamic>{'type': 'open_screen', 'target': 'home'}},
            <String, dynamic>{'media_id': '{{media2}}', 'title': 'Weekend savings', 'cta': 'See offers', 'action': <String, dynamic>{'type': 'open_screen', 'target': 'home'}},
          ],
        },
        note: 'Top of a page: photos that slide by themselves.'),
  LegoDesign('2A', 'Photo grid (spotlight)', 'bento_spotlight_grid', 'Banners',
      props: <String, dynamic>{
        'tiles': <Map<String, dynamic>>[
          <String, dynamic>{'media_id': '{{media}}', 'span': '2x1', 'title': 'Daily fresh', 'action': <String, dynamic>{'type': 'open_screen', 'target': 'home'}},
          <String, dynamic>{'media_id': '{{media2}}', 'span': '1x1', 'title': 'Snacks', 'action': <String, dynamic>{'type': 'open_screen', 'target': 'home'}},
          <String, dynamic>{'media_id': '{{media}}', 'span': '1x1', 'title': 'Drinks', 'action': <String, dynamic>{'type': 'open_screen', 'target': 'home'}},
        ],
      },
      note: 'Three to six photos of different sizes.'),
  for (final (String l, String name, String style) in <(String, String, String)>[
    ('A', 'Message banner', 'static'),
    ('B', 'Moving message banner', 'marquee'),
  ])
    LegoDesign('3$l', name, 'inline_contextual_banner', 'Banners',
        props: <String, dynamic>{'title': _t('Flash sale is live'), 'subtitle': _t('Prices drop for a few hours'), 'mascot': 'flash_sale', 'style': style},
        note: 'A short message with the mascot, between other blocks.'),
  for (final (String l, String name, String variant) in <(String, String, String)>[
    ('C', 'Tip card', 'tip'),
    ('D', 'Campaign page header', 'campaign_header'),
  ])
    LegoDesign('3$l', name, 'inline_contextual_banner', 'Banners', props: <String, dynamic>{'title': _t('Big Sale Days'), 'subtitle': _t('Early access for you'), 'mascot': 'festive_sale', 'variant': variant}),
  // Popups are their own sections: what they show is their own pieces, never the sections below.
  LegoDesign('3E', 'Popup over the page', 'inline_contextual_banner', 'Popups',
      props: <String, dynamic>{'title': _t('Big Sale Days'), 'subtitle': _t('Early access for you'), 'mascot': 'festive_sale', 'variant': 'popup', 'frequency': 'daily', 'enter': 'zoom'},
      note: 'Opens over the page: a picture or video, the mascot, a headline and a button.'),
  LegoDesign('3F', 'Popup with your own pieces', 'inline_contextual_banner', 'Popups',
      props: <String, dynamic>{
        'title': _t('Big Sale Days'),
        'mascot': 'festive_sale',
        'variant': 'popup',
        'frequency': 'daily',
        'enter': 'bounce',
        'cta': _t('Shop the sale'),
        'root': <String, dynamic>{
          'kind': 'container',
          'gap': 8,
          'children': <Object>[
            <String, dynamic>{'kind': 'tip', 'text': _t('Early access for you'), 'label': _t('Prices drop for a few hours'), 'mascot': 'waving_hello'},
            <String, dynamic>{'kind': 'product_rail', 'data_ref': <String, dynamic>{'kind': 'dynamic', 'rule': 'bestsellers', 'limit': 6}},
          ],
        },
      },
      note: 'A popup you build: a tip card, a product row, words, pictures, buttons.'),
  LegoDesign('3G', 'Banner with your own pieces', 'inline_contextual_banner', 'Banners',
      props: <String, dynamic>{
        'title': _t('Weekend special'),
        'mascot': 'flash_sale',
        'bg': '#5558F0',
        'bg_end': '#6367FF',
        'title_color': '#FFFFFF',
        'root': <String, dynamic>{
          'kind': 'container',
          'gap': 8,
          'children': <Object>[
            <String, dynamic>{'kind': 'product_rail', 'data_ref': <String, dynamic>{'kind': 'dynamic', 'rule': 'on_promotion', 'limit': 8}},
          ],
        },
      },
      note: 'A banner in the page with your own pieces inside.'),
  for (final (String l, String name, String card) in <(String, String, String)>[
    ('A', 'Product row · small cards', 'zepto_compact'),
    ('B', 'Product row · value packs', 'dmart_value_bulk'),
    ('C', 'Product row · with key details', 'flipkart_spec'),
    ('D', 'Product row · tall fashion cards', 'fashion_portrait'),
  ])
    LegoDesign('4$l', name, 'horizontal_product_rail', 'Products',
        props: <String, dynamic>{'title': _t('Bestsellers near you')}, cardVariant: card, ref: const <String, dynamic>{'kind': 'dynamic', 'rule': 'bestsellers'}, note: 'Swipe sideways through products.'),
  LegoDesign('5A', 'Buy again row', 'buy_again_rail', 'Products',
      props: <String, dynamic>{'title': _t('Buy again')}, cardVariant: 'zepto_compact', ref: const <String, dynamic>{'kind': 'dynamic', 'rule': 'buy_again'}, note: 'What this customer bought before.'),
  for (final (String l, String name, String rule) in <(String, String, String)>[
    ('A', 'Picked for you', 'for_you'),
    ('B', 'Trending now', 'trending'),
  ])
    LegoDesign('6$l', name, 'recommendation_rail', 'Products', props: <String, dynamic>{'title': _t(name)}, cardVariant: 'zepto_compact', ref: <String, dynamic>{'kind': 'dynamic', 'rule': rule}),
  for (final (String l, String name, int cols, String layout) in <(String, String, int, String)>[
    ('A', 'Product grid · 2 across', 2, 'grid'),
    ('B', 'Product grid · 3 across', 3, 'grid'),
    ('C', 'Product grid · staggered', 3, 'staggered'),
  ])
    LegoDesign('7$l', name, 'product_grid_section', 'Products',
        props: <String, dynamic>{'title': _t('New arrivals'), 'columns': cols, 'layout': layout}, cardVariant: 'zepto_compact', ref: const <String, dynamic>{'kind': 'dynamic', 'rule': 'bestsellers'}),
  for (final (String l, String name, String style) in <(String, String, String)>[
    ('A', 'Category tiles', 'tiles'),
    ('B', 'Category scroll', 'scroll'),
    ('C', 'Category cards', 'cards'),
    ('D', 'Category glass tiles', 'glass'),
  ])
    LegoDesign('8$l', name, 'category_icon_matrix', 'Categories & brands', props: <String, dynamic>{'style': style, 'columns': 4}, ref: const <String, dynamic>{'kind': 'categories'}),
  for (final (String l, String name, String style) in <(String, String, String)>[
    ('A', 'Brand row', 'static'),
    ('B', 'Moving brand row', 'marquee'),
  ])
    LegoDesign('9$l', name, 'brand_spotlight_rail', 'Categories & brands', props: <String, dynamic>{'title': _t('Brands you love'), 'style': style}, ref: const <String, dynamic>{'kind': 'brands'}),
  LegoDesign('10A', 'Big savings grid', 'value_savings_grid', 'Deals & prices',
      props: <String, dynamic>{'title': _t('Big savings')}, cardVariant: 'dmart_value_bulk', ref: const <String, dynamic>{'kind': 'dynamic', 'rule': 'bestsellers'}),
  LegoDesign('11A', 'Price buttons (under ₹49, ₹99…)', 'price_point_strip', 'Deals & prices',
      props: <String, dynamic>{
        'points': <Map<String, dynamic>>[
          <String, dynamic>{'max_price_paise': 4900, 'action': <String, dynamic>{'type': 'open_screen', 'target': 'home'}},
          <String, dynamic>{'max_price_paise': 9900, 'action': <String, dynamic>{'type': 'open_screen', 'target': 'home'}},
          <String, dynamic>{'max_price_paise': 19900, 'action': <String, dynamic>{'type': 'open_screen', 'target': 'home'}},
        ],
      }),
  LegoDesign('12A', 'Countdown flash sale', 'countdown_flash_strip', 'Deals & prices',
      props: <String, dynamic>{'title': _t('Flash sale'), 'ends_at': '{{in6h}}'}, cardVariant: 'zepto_compact', ref: const <String, dynamic>{'kind': 'dynamic', 'rule': 'bestsellers'}, note: 'A ticking clock with deals.'),
  LegoDesign('13A', 'Shortcut buttons', 'quick_action_strip', 'Shortcuts',
      props: <String, dynamic>{
        'actions': <Map<String, dynamic>>[
          <String, dynamic>{'label': 'Offers', 'action': <String, dynamic>{'type': 'open_screen', 'target': 'home'}},
          <String, dynamic>{'label': 'Reorder', 'action': <String, dynamic>{'type': 'open_screen', 'target': 'home'}},
          <String, dynamic>{'label': 'Fresh', 'action': <String, dynamic>{'type': 'open_screen', 'target': 'home'}},
          <String, dynamic>{'label': 'Help', 'action': <String, dynamic>{'type': 'open_screen', 'target': 'home'}},
        ],
      }),
  for (final (String l, String name, String size) in <(String, String, String)>[
    ('A', 'Shop header · small', 'compact'),
    ('B', 'Shop header · regular', 'regular'),
    ('C', 'Shop header · tall', 'tall'),
  ])
    LegoDesign('14$l', name, 'merchant_header_card', 'Shop page', props: <String, dynamic>{'size': size}, note: 'For a shop\'s own page.'),
  // Build your own: custom sections made of small legos (words, pictures, buttons, product cards,
  // rails, grids, pagers, lists, tabs, search, chips, boxes). Each one opens in the lego editor.
  LegoDesign('15A', 'Heading + product rail', 'custom_section', 'Build your own',
      props: _box(<Object>[_words('Bestsellers near you', 'title'), _words('Loved by your neighbours', 'small'), <String, dynamic>{'kind': 'product_rail', 'limit': 10}]),
      cardVariant: 'zepto_compact', ref: const <String, dynamic>{'kind': 'dynamic', 'rule': 'bestsellers', 'limit': 10}, note: 'Words on top, real products sliding sideways.'),
  LegoDesign('15B', 'Picture pager', 'custom_section', 'Build your own',
      props: _box(<Object>[
        <String, dynamic>{
          'kind': 'pager',
          'height': 170,
          'children': <Object>[
            <String, dynamic>{'kind': 'picture', 'media_id': '{{media}}', 'height': 170, 'action': <String, dynamic>{'type': 'open_search', 'target': 'offers'}},
            <String, dynamic>{'kind': 'picture', 'media_id': '{{media2}}', 'height': 170, 'action': <String, dynamic>{'type': 'open_search', 'target': 'fresh'}},
          ],
        },
      ]),
      note: 'Your pictures sliding one by one.'),
  LegoDesign('15C', 'Category grid', 'custom_section', 'Build your own',
      props: _box(<Object>[_words('Shop by category', 'title'), <String, dynamic>{'kind': 'grid', 'columns': 4, 'limit': 8}]),
      ref: const <String, dynamic>{'kind': 'categories', 'limit': 8}, note: 'Real categories, 4 in a row.'),
  LegoDesign('15D', 'Tabs of products', 'custom_section', 'Build your own',
      props: _box(<Object>[
        _words('Trending today', 'title'),
        <String, dynamic>{
          'kind': 'tabs',
          'tabs': <Object>[
            <String, dynamic>{'label': _t('Top picks'), 'children': <Object>[<String, dynamic>{'kind': 'product_rail', 'limit': 8}]},
            <String, dynamic>{'label': _t('See all'), 'children': <Object>[<String, dynamic>{'kind': 'grid', 'columns': 3, 'limit': 9}]},
          ],
        },
      ]),
      cardVariant: 'zepto_compact', ref: const <String, dynamic>{'kind': 'dynamic', 'rule': 'trending', 'limit': 12}, note: 'Tap a tab to switch what shows.'),
  LegoDesign('15E', 'Search + chips', 'custom_section', 'Build your own',
      props: _box(<Object>[
        <String, dynamic>{'kind': 'search', 'hint': _t('Search for milk, bread, eggs…')},
        <String, dynamic>{
          'kind': 'chips',
          'chips': <Object>[<String, dynamic>{'label': 'Organic'}, <String, dynamic>{'label': 'Fresh fruit'}, <String, dynamic>{'label': 'Combo packs'}, <String, dynamic>{'label': 'Snacks'}],
        },
      ]),
      note: 'A search box and quick search chips.'),
  LegoDesign('15F', 'Nearby shops list', 'custom_section', 'Build your own',
      props: _box(<Object>[_words('Shops near you', 'title'), <String, dynamic>{'kind': 'list', 'limit': 5}]),
      ref: const <String, dynamic>{'kind': 'stores', 'limit': 5}, note: 'Real shops, nearest first.'),
  LegoDesign('15G', 'Offer card', 'custom_section', 'Build your own',
      props: <String, dynamic>{
        'root': <String, dynamic>{
          'kind': 'container',
          'children': <Object>[
            <String, dynamic>{
              'kind': 'container',
              'pad': 12,
              'gap': 10,
              'corner': 20,
              'bg_color': '#F3EEFF',
              'border_color': '#E4DCFA',
              'children': <Object>[
                <String, dynamic>{'kind': 'picture', 'media_id': '{{media}}', 'height': 140, 'corner': 14},
                _words('Weekend special', 'title'),
                _words('Fresh picks at better prices, only this weekend.', 'body'),
                <String, dynamic>{'kind': 'button', 'label': _t('Shop now'), 'style': 'filled', 'action': <String, dynamic>{'type': 'open_search', 'target': 'offers'}},
              ],
            },
          ],
        },
      },
      note: 'A card with a picture, words and a button.'),
  LegoDesign('15I', 'Folder tabs + chips + product grid', 'custom_section', 'Build your own',
      props: _box(<Object>[_folderShelf()]),
      note: 'Store tabs joined to their panel, picture chips under them, and a grid. Each chip shows its own list; a tapped tab or chip slides into view.'),
  LegoDesign('15J', 'Moving cards over a photo', 'custom_section', 'Build your own',
      props: <String, dynamic>{
        'root': <String, dynamic>{
          'kind': 'container',
          'pad_t': 28,
          'pad_b': 28,
          'bg_media_id': '{{media}}',
          'bg_blur': 12,
          'bg_overlay': 30,
          'children': <Object>[legoMovingCards()],
        },
      },
      note: 'Glass, colour, dark and light cards glide over a soft photo. Change any card like a Box.'),
  LegoDesign('15H', 'Empty section', 'custom_section', 'Build your own',
      props: _box(<Object>[_words('Your words here', 'title')]), note: 'Start from nothing and add legos.'),
];

/// _folderShelf is folder tabs (Trending, ₹9, ₹19 and ₹29 stores), each holding picture chips
/// (All, Big deals, New) that each hold a grid of their own list.
Map<String, dynamic> _folderShelf() {
  Map<String, dynamic> grid(Map<String, dynamic> ref) => <String, dynamic>{'kind': 'grid', 'columns': 3, 'data_ref': <String, dynamic>{'limit': 9, ...ref}};
  Map<String, dynamic> chips(Map<String, dynamic> base) => <String, dynamic>{
    'kind': 'tabs',
    'tab_style': 'chips',
    'border_color': '#6367FF',
    'tabs': <Object>[
      <String, dynamic>{'label': _t('All'), 'mascot': 'intent_27', 'children': <Object>[grid(<String, dynamic>{'kind': 'dynamic', 'rule': 'bestsellers', ...base})]},
      <String, dynamic>{'label': _t('Big deals'), 'mascot': 'intent_14', 'children': <Object>[grid(<String, dynamic>{'kind': 'dynamic', 'rule': 'bestsellers', 'min_discount_bp': 2000, ...base})]},
      <String, dynamic>{'label': _t('New'), 'mascot': 'intent_11', 'children': <Object>[grid(<String, dynamic>{'kind': 'dynamic', 'rule': 'newest', ...base})]},
    ],
  };
  Map<String, dynamic> store(int paise) => <String, dynamic>{
    'price_paise': paise,
    'sublabel': _t('Store'),
    'bg_color': '#FFDBFD',
    'bg_end_color': '#C9BEFF',
    'children': <Object>[chips(<String, dynamic>{'max_price_paise': paise})],
  };
  return <String, dynamic>{
    'kind': 'tabs',
    'tab_style': 'folder',
    'border_color': '#6367FF',
    'tabs': <Object>[
      <String, dynamic>{'label': _t('Trending'), 'mascot': 'intent_05', 'children': <Object>[chips(const <String, dynamic>{})]},
      store(900),
      store(1900),
      store(2900),
    ],
  };
}

/// _box is a custom section whose legos go one under another.
Map<String, dynamic> _box(List<Object> children) => <String, dynamic>{
  'root': <String, dynamic>{'kind': 'container', 'gap': 8, 'children': children},
};

/// _words is a words lego.
Map<String, dynamic> _words(String en, String size) => <String, dynamic>{'kind': 'text', 'text': _t(en), 'size': size};

/// LegoKit holds what turns a design into a real block: sample photo ids and item ids.
class LegoKit {
  LegoKit._(this.media, this.ids);

  /// media are photo ids taken from the live pages (for banners).
  final List<String> media;

  /// ids are sample item ids by data source kind (categories, brands…).
  final Map<String, List<String>> ids;

  /// load finds sample photos on the live home page and the first few categories and brands.
  static Future<LegoKit> load(Session s, Map<String, (String, bool)> lookupKinds) async {
    final List<String> media = <String>[];
    try {
      final Map<String, dynamic> home = await s.api.get('/v1/screens/home', query: <String, Object?>{'lat': studioSpot.value.lat, 'lng': studioSpot.value.lng});
      void walk(Object? v) {
        if (v is Map) {
          for (final MapEntry<dynamic, dynamic> e in v.entries) {
            if ((e.key == 'media_id' || e.key == 'cover_media_id') && e.value is String && (e.value as String).isNotEmpty && !media.contains(e.value)) {
              media.add(e.value as String);
            } else {
              walk(e.value);
            }
          }
        } else if (v is List) {
          v.forEach(walk);
        }
      }

      walk(home['blocks']);
    } on Object {
      // No live home page yet: banners show without photos until one is picked.
    }
    final Map<String, List<String>> ids = <String, List<String>>{};
    for (final String kind in <String>['categories', 'brands', 'stores']) {
      final (String, bool)? lk = lookupKinds[kind];
      if (lk == null) {
        continue;
      }
      try {
        final Map<String, dynamic> a = await s.api.get('${s.studio}/lookup', query: <String, Object?>{'kind': lk.$1, 'q': '', 'limit': 8});
        ids[kind] = <String>[for (final Map<String, dynamic> it in asMapList(a['items'])) asString(it['id'])];
      } on Object {
        ids[kind] = <String>[];
      }
    }
    return LegoKit._(media, ids);
  }

  Object? _fill(Object? v) {
    if (v is String) {
      if (v == '{{media}}') {
        return media.isEmpty ? '' : media.first;
      }
      if (v == '{{media2}}') {
        return media.isEmpty ? '' : media[media.length > 1 ? 1 : 0];
      }
      if (v == '{{in6h}}') {
        return DateTime.now().add(const Duration(hours: 6)).toUtc().toIso8601String();
      }
      return v;
    }
    if (v is Map) {
      return <String, dynamic>{for (final MapEntry<dynamic, dynamic> e in v.entries) e.key.toString(): _fill(e.value)};
    }
    if (v is List) {
      return v.map(_fill).toList();
    }
    return v;
  }

  /// block makes a real block from [d] with the given [id].
  Map<String, dynamic> block(LegoDesign d, String id, {Map<String, dynamic>? info}) {
    final Map<String, dynamic> props = Map<String, dynamic>.from(_fill(d.props)! as Map);
    Map<String, dynamic>? ref = d.ref == null ? null : Map<String, dynamic>.from(d.ref!);
    if (ref == null && info != null && d.type != 'custom_section') {
      final List<String> kinds = (info['data_ref_kinds'] as List<dynamic>? ?? <dynamic>[]).map(asString).toList();
      if (kinds.isNotEmpty) {
        ref = <String, dynamic>{'kind': kinds.first};
      }
    }
    if (ref != null && d.type != 'custom_section' && ref['kind'] != 'dynamic' && ref['ids'] == null && (ids[asString(ref['kind'])] ?? <String>[]).isNotEmpty) {
      ref['ids'] = ids[asString(ref['kind'])];
    }
    final bool needsAction = info != null && asBool(info['action_required']);
    return <String, dynamic>{
      'id': id,
      'type': d.type,
      'props': props,
      'card_variant': ?d.cardVariant,
      'data_ref': ?ref,
      if (needsAction) 'action': <String, dynamic>{'type': 'none'},
    };
  }
}

/// LegoLibrary is the left panel: search, drawers, and a live mini copy of every lego.
class LegoLibrary extends StatefulWidget {
  /// Creates the library for a page of [docKind] / [slug] / [scope].
  const LegoLibrary({
    super.key,
    required this.session,
    required this.kit,
    required this.catalogue,
    required this.docKind,
    required this.slug,
    required this.scope,
    required this.onAdd,
    this.enabled = true,
    this.onlyType,
    this.exceptType,
    this.addLabel = 'Add',
    this.embedded = false,
    this.title = 'Legos',
    this.help = 'Drag a lego onto the phone or between your blocks. Or tap Add.',
  });

  /// onlyType shows only legos of this block type; exceptType hides that type.
  final String? onlyType, exceptType;

  /// addLabel is the button on each lego ("Add", "Use this look").
  final String addLabel;

  /// embedded lays the library out as a plain column inside another scrolling list.
  final bool embedded;

  /// title and help head the list.
  final String title, help;

  /// session is who is signed in.
  final Session session;

  /// kit turns designs into blocks (null while it loads).
  final LegoKit? kit;

  /// catalogue is the server's block list (for each type's rules).
  final Map<String, dynamic> catalogue;

  /// docKind, slug and scope are the page the legos are previewed for.
  final String docKind, slug, scope;

  /// onAdd puts a lego at the end of the page.
  final ValueChanged<LegoDesign> onAdd;

  /// enabled is false when the page cannot be edited.
  final bool enabled;

  @override
  State<LegoLibrary> createState() => _LegoLibraryState();
}

class _LegoLibraryState extends State<LegoLibrary> {
  final TextEditingController _q = TextEditingController();
  final Set<String> _open = <String>{legoDrawers.first, 'Products'};

  @override
  void dispose() {
    _q.dispose();
    super.dispose();
  }

  bool _known(LegoDesign d) => asMapList(widget.catalogue['blocks']).any((Map<String, dynamic> b) => asString(b['type']) == d.type);

  @override
  Widget build(BuildContext context) {
    final HlThemeData hl = context.hl;
    final String q = _q.text.trim().toLowerCase();
    final List<LegoDesign> shown = legoDesigns
        .where((LegoDesign d) =>
            _known(d) &&
            (widget.onlyType == null || d.type == widget.onlyType) &&
            (widget.exceptType == null || d.type != widget.exceptType) &&
            (q.isEmpty || d.name.toLowerCase().contains(q) || d.code.toLowerCase() == q || d.drawer.toLowerCase().contains(q)))
        .toList();
    final bool all = widget.onlyType != null;
    final List<Widget> children = <Widget>[
        Row(children: <Widget>[
          Icon(FluentIcons.puzzle_piece_24_regular, color: hl.colors.accent),
          SizedBox(width: hl.space.sm),
          Expanded(child: Text(widget.title, style: hl.type.heading)),
        ]),
        Text(widget.help, style: hl.type.caption.copyWith(color: hl.colors.muted)),
        SizedBox(height: hl.space.sm),
        TextField(
          controller: _q,
          onChanged: (_) => setState(() {}),
          decoration: const InputDecoration(isDense: true, prefixIcon: Icon(FluentIcons.search_24_regular, size: 18), hintText: 'Find a lego, e.g. banner or 4B'),
        ),
        if (widget.kit == null)
          Padding(padding: EdgeInsets.all(hl.space.lg), child: const Center(child: CircularProgressIndicator()))
        else
          for (final String drawer in legoDrawers)
            if (shown.any((LegoDesign d) => d.drawer == drawer)) ...<Widget>[
              SizedBox(height: hl.space.sm),
              InkWell(
                borderRadius: BorderRadius.circular(hl.radius.md),
                onTap: () => setState(() => _open.contains(drawer) || q.isNotEmpty || all ? _open.remove(drawer) : _open.add(drawer)),
                child: Padding(
                  padding: EdgeInsets.symmetric(vertical: hl.space.sm),
                  child: Row(children: <Widget>[
                    Icon(_open.contains(drawer) || q.isNotEmpty || all ? FluentIcons.chevron_down_24_regular : FluentIcons.chevron_right_24_regular, size: 18, color: hl.colors.ink2),
                    SizedBox(width: hl.space.xs),
                    Expanded(child: Text(drawer, style: hl.type.label)),
                    Text('${shown.where((LegoDesign d) => d.drawer == drawer).length}', style: hl.type.caption.copyWith(color: hl.colors.muted)),
                  ]),
                ),
              ),
              if (_open.contains(drawer) || q.isNotEmpty || all)
                for (final LegoDesign d in shown.where((LegoDesign d) => d.drawer == drawer))
                  Padding(
                    padding: EdgeInsets.only(bottom: hl.space.sm),
                    child: _LegoTile(
                      key: ValueKey<String>('lego-${d.code}'),
                      session: widget.session,
                      kit: widget.kit!,
                      design: d,
                      info: asMapList(widget.catalogue['blocks']).firstWhere((Map<String, dynamic> b) => asString(b['type']) == d.type),
                      docKind: widget.docKind,
                      slug: widget.slug,
                      scope: widget.scope,
                      enabled: widget.enabled,
                      draggable: !widget.embedded,
                      addLabel: widget.addLabel,
                      onAdd: () => widget.onAdd(d),
                    ),
                  ),
            ],
    ];
    if (widget.embedded) {
      return Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: children);
    }
    return ListView(padding: EdgeInsets.all(hl.space.md), children: children);
  }
}

/// _previews keeps each lego's rendered sample for the session (they do not change while editing).
final Map<String, Future<Map<String, dynamic>>> _previews = <String, Future<Map<String, dynamic>>>{};

/// _LegoTile is one lego: its code and name, a live mini copy, and Add. It can be dragged.
class _LegoTile extends StatelessWidget {
  const _LegoTile({super.key, required this.session, required this.kit, required this.design, required this.info, required this.docKind, required this.slug, required this.scope, required this.enabled, required this.onAdd, this.addLabel = 'Add', this.draggable = true});

  final String addLabel;

  /// draggable is false on a phone, where dragging would fight with scrolling.
  final bool draggable;

  final Session session;
  final LegoKit kit;
  final LegoDesign design;
  final Map<String, dynamic> info;
  final String docKind, slug, scope;
  final bool enabled;
  final VoidCallback onAdd;

  Future<Map<String, dynamic>> _render() => _previews.putIfAbsent('${studioSpot.value.cityId}|$docKind|$scope|${design.code}', () async {
        final Map<String, dynamic> a = await session.api.post(
          '${session.studio}/preview',
          body: <String, dynamic>{
            'doc_kind': docKind,
            'slug': slug,
            'tenant_scope': scope,
            'body': <String, dynamic>{
              'name': 'Lego ${design.code}',
              'zone_ids': <int>[],
              'theme_spec': <String, dynamic>{},
              'blocks': <Map<String, dynamic>>[kit.block(design, 'lego', info: info)],
              'tabs': <dynamic>[],
            },
            'lat': studioSpot.value.lat,
            'lng': studioSpot.value.lng,
            'lang': 'en',
          },
        );
        return asMap(a['screen']);
      });

  Widget _card(BuildContext context, {bool dragging = false}) {
    final HlThemeData hl = context.hl;
    return Container(
      constraints: const BoxConstraints(maxWidth: 420),
      decoration: BoxDecoration(
        color: hl.colors.surface,
        borderRadius: BorderRadius.circular(hl.radius.lg),
        border: Border.all(color: dragging ? hl.colors.accent : hl.colors.hairline, width: dragging ? 2 : 1),
        boxShadow: dragging ? <BoxShadow>[BoxShadow(color: hl.colors.accent.withValues(alpha: 0.25), blurRadius: 18)] : null,
      ),
      clipBehavior: Clip.antiAlias,
      child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, mainAxisSize: MainAxisSize.min, children: <Widget>[
        SizedBox(height: 132, child: IgnorePointer(child: _mini(context))),
        Container(
          padding: EdgeInsets.symmetric(horizontal: hl.space.sm, vertical: hl.space.xs),
          decoration: BoxDecoration(border: Border(top: BorderSide(color: hl.colors.hairline))),
          child: Row(children: <Widget>[
            Container(
              padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 2),
              decoration: BoxDecoration(gradient: const LinearGradient(colors: <Color>[Color(0xFF6367FF), Color(0xFF5558F0)]), borderRadius: BorderRadius.circular(6)),
              child: Text(design.code, style: hl.type.caption.copyWith(color: Colors.white, fontWeight: FontWeight.w700)),
            ),
            SizedBox(width: hl.space.sm),
            Expanded(child: Text(design.name, maxLines: 2, overflow: TextOverflow.ellipsis, style: hl.type.caption.copyWith(color: hl.colors.ink, fontWeight: FontWeight.w600))),
            if (!dragging && enabled)
              TextButton.icon(onPressed: onAdd, icon: const Icon(FluentIcons.add_24_regular, size: 16), label: Text(addLabel), style: TextButton.styleFrom(visualDensity: VisualDensity.compact)),
          ]),
        ),
      ]),
    );
  }

  Widget _mini(BuildContext context) => FutureBuilder<Map<String, dynamic>>(
        future: _render(),
        builder: (BuildContext c, AsyncSnapshot<Map<String, dynamic>> snap) {
          final HlThemeData hl = c.hl;
          if (snap.hasError) {
            return Container(
              color: hl.colors.recess,
              padding: EdgeInsets.all(hl.space.md),
              child: Column(mainAxisAlignment: MainAxisAlignment.center, children: <Widget>[
                Icon(FluentIcons.puzzle_piece_24_regular, color: hl.colors.accent, size: 32),
                SizedBox(height: hl.space.xs),
                Text(design.note.isEmpty ? 'Shows once its items are picked.' : design.note, textAlign: TextAlign.center, style: hl.type.caption.copyWith(color: hl.colors.ink2)),
              ]),
            );
          }
          if (!snap.hasData) {
            return Container(color: hl.colors.recess);
          }
          return ClipRect(
            child: FittedBox(
              fit: BoxFit.fitWidth,
              alignment: Alignment.topCenter,
              child: SizedBox(width: 390, child: LegoRender(session: session, screen: snap.data!)),
            ),
          );
        },
      );

  @override
  Widget build(BuildContext context) {
    final Widget card = _card(context);
    if (!enabled || !draggable) {
      return card;
    }
    return Draggable<LegoDesign>(
      data: design,
      dragAnchorStrategy: pointerDragAnchorStrategy,
      feedback: Material(color: Colors.transparent, child: Opacity(opacity: 0.92, child: SizedBox(width: 268, child: _card(context, dragging: true)))),
      childWhenDragging: Opacity(opacity: 0.4, child: card),
      child: MouseRegion(cursor: SystemMouseCursors.grab, child: card),
    );
  }
}

/// LegoRender draws a rendered screen's blocks with the customer app's own block widgets.
class LegoRender extends StatelessWidget {
  /// Creates the drawing of [screen].
  const LegoRender({super.key, required this.session, required this.screen});

  /// session gives the server address for photos.
  final Session session;

  /// screen is the server's rendered page.
  final Map<String, dynamic> screen;

  @override
  Widget build(BuildContext context) {
    final SduiScreen page = SduiScreen.fromJson(screen);
    final HlApi api = HlApi(config: HlConfig(app: HlApp.customer, apiBase: session.api.base, appVersion: '9.9.9'), tokens: TokenStore(app: 'studio-lego', box: MemorySecretBox()));
    return MediaQuery(
      data: MediaQuery.of(context).copyWith(size: const Size(390, 780)),
      child: SduiHost(
        repo: SduiRepo(api: api, cache: MemoryCache(), appVersion: '9.9.9'),
        place: studioPlace,
        tenantScope: asString(asMap(screen['doc'])['tenant_scope']),
        theme: page.theme,
        hooks: SduiHooks(onAction: (_, _) {}, qtyOf: (_) => 0, setQty: (_, _, _) {}),
        child: ColoredBox(
          color: context.hl.colors.canvas,
          child: Column(mainAxisSize: MainAxisSize.min, children: <Widget>[for (final SduiBlock b in page.blocks) SduiBlockView(block: b, initial: page.hydrated[b.id])]),
        ),
      ),
    );
  }
}

/// forgetLegoPreviews drops the saved mini copies (after a sign-in change or a refresh).
void forgetLegoPreviews() => _previews.clear();

/// legoById finds a design by code.
LegoDesign? legoByCode(String code) {
  for (final LegoDesign d in legoDesigns) {
    if (d.code == code) {
      return d;
    }
  }
  return null;
}

/// unusedAsync silences "unawaited" for fire-and-forget calls in this file.
void unusedAsync(Future<void> f) => unawaited(f);
