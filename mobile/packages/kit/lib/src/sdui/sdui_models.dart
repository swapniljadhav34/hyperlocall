// The SDUI contract as the apps read it (contracts/sdui_schema.json). Every reader is tolerant:
// unknown fields are ignored, an unknown block type or card variant is skipped by the renderer,
// and nothing here ever throws on a missing field.

import 'package:flutter/material.dart';

import '../api/api_client.dart';
import '../api/models.dart';

/// SduiAction is what a tap does (contracts: SduiAction).
class SduiAction {
  /// Creates an action.
  const SduiAction({required this.type, this.target = '', this.params = const <String, String>{}, this.serviceKey = ''});

  /// type is open_screen, open_product, open_store, open_category, open_collection, open_tag,
  /// open_search, open_url, add_to_cart, open_service, deeplink or none.
  final String type;

  /// target is the slug, id, words or route the type needs.
  final String target;

  /// params are extra values.
  final Map<String, String> params;

  /// serviceKey ties the action to a vertical.
  final String serviceKey;

  /// fromJson reads an action (null when absent).
  static SduiAction? fromJson(Object? j) {
    final Map<String, dynamic> m = asMap(j);
    if (m.isEmpty || asString(m['type']).isEmpty) {
      return null;
    }
    return SduiAction(
      type: asString(m['type']),
      target: asString(m['target']),
      params: asMap(m['params']).map((String k, dynamic v) => MapEntry<String, String>(k, asString(v))),
      serviceKey: asString(m['service_key']),
    );
  }

  /// fromLink turns a server link (`/categories/3`, `/stores/{id}`, `/brands/2`) into an action.
  static SduiAction? fromLink(String link) {
    final List<String> parts = link.split('/').where((String p) => p.isNotEmpty).toList();
    if (parts.length < 2) {
      return link.isEmpty ? null : SduiAction(type: 'deeplink', target: link);
    }
    return switch (parts.first) {
      'categories' => SduiAction(type: 'open_category', target: parts[1]),
      'stores' => SduiAction(type: 'open_store', target: parts[1]),
      'products' => SduiAction(type: 'open_product', target: parts[1]),
      'brands' => SduiAction(type: 'open_search', target: '', params: <String, String>{'brand': parts[1]}),
      'tags' => SduiAction(type: 'open_tag', target: parts[1]),
      _ => SduiAction(type: 'deeplink', target: link),
    };
  }
}

/// SduiBlock is one of the 14 blocks (contracts: Block).
class SduiBlock {
  /// Creates a block.
  const SduiBlock({required this.id, required this.type, this.cardVariant = '', this.serviceKey = '', this.props = const <String, dynamic>{},
      this.action, this.dataRef});

  /// id is unique within its doc (the key of its hydrated items).
  final String id;

  /// type is the block type.
  final String type;

  /// cardVariant is how its cards are drawn.
  final String cardVariant;

  /// serviceKey ties the block to a vertical.
  final String serviceKey;

  /// props are the block's settings (copy already in the caller's language).
  final Map<String, dynamic> props;

  /// action is the block's own tap.
  final SduiAction? action;

  /// dataRef names its live items (null for static blocks).
  final Map<String, dynamic>? dataRef;

  /// fromJson reads a block.
  factory SduiBlock.fromJson(Map<String, dynamic> j) => SduiBlock(
        id: asString(j['id']),
        type: asString(j['type']),
        cardVariant: asString(j['card_variant']),
        serviceKey: asString(j['service_key']),
        props: asMap(j['props']),
        action: SduiAction.fromJson(j['action']),
        dataRef: j['data_ref'] is Map ? asMap(j['data_ref']) : null,
      );

  /// text is a copy prop ("title", "subtitle"…), with "{cap}" filled from cap_paise.
  String text(String key) {
    final Object? v = props[key];
    String out = v is String ? v : (v is Map ? asString(v['en']) : '');
    final int cap = asInt(props['cap_paise']);
    if (cap > 0 && out.contains('{cap}')) {
      out = out.replaceAll('{cap}', rupeesShort(cap));
    }
    return out;
  }

  /// str is a plain string prop.
  String str(String key, [String fallback = '']) => asString(props[key], fallback);

  /// number is an integer prop.
  int number(String key, [int fallback = 0]) => asInt(props[key], fallback);

  /// list is a list-of-objects prop (slides, tiles, points, actions).
  List<Map<String, dynamic>> list(String key) => asMapList(props[key]);
}

/// rupeesShort formats paise as "₹99" (whole rupees) or "₹99.50".
String rupeesShort(int paise) {
  final int r = paise ~/ 100, p = paise % 100;
  return p == 0 ? '₹$r' : '₹$r.${p.toString().padLeft(2, '0')}';
}

/// ScreenTheme is a doc's resolved theme (contracts: ResolvedTheme): both modes' roles, the header
/// gradient and its text colour. The CTA colour inside it is the locked brand violet.
class ScreenTheme {
  /// Creates a theme.
  const ScreenTheme({this.paletteId = 'hyperlocall', this.presetId = '', this.decoration = '', this.light = const <String, Color>{},
      this.dark = const <String, Color>{}, this.gradient = const <Color>[], this.onGradient, this.scrim, this.accents = const <Color>[], this.glow = const <Color>[]});

  /// paletteId names the palette.
  final String paletteId;

  /// presetId names the preset (festival, brand gradient), when one was used.
  final String presetId;

  /// decoration is a festival touch ("diyas", "confetti").
  final String decoration;

  /// light and dark are the role colours.
  final Map<String, Color> light;

  /// dark is the night roles.
  final Map<String, Color> dark;

  /// gradient is the header gradient (top to bottom).
  final List<Color> gradient;

  /// onGradient is the text colour on the gradient.
  final Color? onGradient;

  /// scrim is the wash under header text on a bright gradient.
  final Color? scrim;

  /// accents are extra brand colours.
  final List<Color> accents;

  /// glow is the light drawn over the header's corner, away from its words.
  final List<Color> glow;

  /// brand is the app's own look (used until a screen's theme arrives).
  static const ScreenTheme brand = ScreenTheme(
    light: <String, Color>{
      'primary': Color(0xFF5558F0), 'on_primary': Color(0xFFFFFFFF), 'primary_container': Color(0xFFECEAFF),
      'on_primary_container': Color(0xFF1E1B4B), 'surface': Color(0xFFFCFBFF), 'on_surface': Color(0xFF1E1B4B),
      'surface_container': Color(0xFFF3F1FF), 'on_surface_variant': Color(0xFF4A4770),
    },
    dark: <String, Color>{
      'primary': Color(0xFFCBBEFF), 'on_primary': Color(0xFF180D60), 'primary_container': Color(0xFF4A2F9B),
      'on_primary_container': Color(0xFFE9E1FF), 'surface': Color(0xFF120A33), 'on_surface': Color(0xFFECE6F8),
      'surface_container': Color(0xFF1C1442), 'on_surface_variant': Color(0xFFCBC4E0),
    },
    gradient: <Color>[Color(0xFF4F52E6), Color(0xFF5558F0)],
    onGradient: Color(0xFFFFFFFF),
    glow: <Color>[Color(0xFF8494FF), Color(0xFFC9BEFF), Color(0xFFFFDBFD)],
  );

  /// fromJson reads a resolved theme (falls back to the brand look for anything missing).
  factory ScreenTheme.fromJson(Object? j) {
    final Map<String, dynamic> m = asMap(j);
    if (m.isEmpty) {
      return brand;
    }
    Map<String, Color> roles(Object? r) {
      final Map<String, Color> out = <String, Color>{};
      asMap(r).forEach((String k, dynamic v) {
        final Color? c = parseHex(asString(v));
        if (c != null) {
          out[k] = c;
        }
      });
      return out;
    }

    List<Color> colours(Object? l) => (l is List ? l : const <dynamic>[]).map((dynamic v) => parseHex(asString(v))).whereType<Color>().toList();
    final List<Color> g = colours(m['gradient']);
    return ScreenTheme(
      paletteId: asString(m['palette_id'], 'hyperlocall'),
      presetId: asString(m['preset_id']),
      decoration: asString(m['decoration']),
      light: roles(m['light']),
      dark: roles(m['dark']),
      gradient: g.length >= 2 ? g : brand.gradient,
      onGradient: parseHex(asString(m['on_gradient'])) ?? (g.length >= 2 ? null : brand.onGradient),
      scrim: parseHex(asString(m['gradient_scrim'])),
      accents: colours(m['accents']),
      glow: g.length >= 2 ? colours(m['glow']) : brand.glow,
    );
  }

  /// role is a role colour for the mode, falling back to the brand look.
  Color role(String name, {required bool night}) =>
      (night ? dark : light)[name] ?? (night ? brand.dark : brand.light)[name] ?? const Color(0xFF4A2F9B);

  /// headerText is the readable text colour on the header gradient.
  Color get headerText => onGradient ?? Colors.white;

  /// withHeader is this theme with the header gradient [g] (white text), used when the header takes
  /// on the colour of the banner below it.
  ScreenTheme withHeader(List<Color> g) => ScreenTheme(paletteId: paletteId, presetId: presetId, decoration: decoration, light: light, dark: dark,
      gradient: g, onGradient: Colors.white, scrim: scrim, accents: accents, glow: glow);

  /// lerp blends two themes (the tab cross-fade).
  static ScreenTheme lerp(ScreenTheme a, ScreenTheme b, double t) {
    Color mix(Color x, Color y) => Color.lerp(x, y, t)!;
    Map<String, Color> roles(Map<String, Color> x, Map<String, Color> y) =>
        <String, Color>{for (final String k in <String>{...x.keys, ...y.keys}) k: mix(x[k] ?? y[k]!, y[k] ?? x[k]!)};
    final List<Color> ga = a.gradient.length >= 2 ? a.gradient : brand.gradient;
    final List<Color> gb = b.gradient.length >= 2 ? b.gradient : brand.gradient;
    return ScreenTheme(
      paletteId: t < 0.5 ? a.paletteId : b.paletteId,
      presetId: t < 0.5 ? a.presetId : b.presetId,
      decoration: t < 0.5 ? a.decoration : b.decoration,
      light: roles(a.light, b.light),
      dark: roles(a.dark, b.dark),
      gradient: <Color>[mix(ga.first, gb.first), mix(ga.last, gb.last)],
      onGradient: mix(a.headerText, b.headerText),
      scrim: (a.scrim == null && b.scrim == null) ? null : mix(a.scrim ?? Colors.transparent, b.scrim ?? Colors.transparent),
      accents: t < 0.5 ? a.accents : b.accents,
      glow: t < 0.5 ? a.glow : b.glow,
    );
  }
}

/// parseHex reads "#RRGGBB" or "#RRGGBBAA".
Color? parseHex(String s) {
  if (!s.startsWith('#')) {
    return null;
  }
  final String h = s.substring(1);
  if (h.length == 6) {
    final int? v = int.tryParse(h, radix: 16);
    return v == null ? null : Color(0xFF000000 | v);
  }
  if (h.length == 8) {
    final int? v = int.tryParse(h, radix: 16);
    return v == null ? null : Color(((v & 0xFF) << 24) | (v >> 8));
  }
  return null;
}

/// NavTabItem is one entry of the top vertical switcher.
class NavTabItem {
  /// Creates a tab.
  const NavTabItem({required this.serviceKey, required this.label, required this.paletteId, this.icon, this.testing = false, this.action});

  /// serviceKey is the vertical ("all" is home).
  final String serviceKey;

  /// label is the tab's words.
  final String label;

  /// paletteId is the tab's palette.
  final String paletteId;

  /// icon is an uploaded icon, when the admin gave one.
  final MediaView? icon;

  /// testing marks a vertical only testers see.
  final bool testing;

  /// action opens the tab's page.
  final SduiAction? action;

  /// slug is the page the tab shows.
  String get slug => action?.type == 'open_screen' && action!.target.isNotEmpty ? action!.target : (serviceKey == 'all' ? 'home' : 'v/$serviceKey');

  /// fromJson reads a tab.
  factory NavTabItem.fromJson(Map<String, dynamic> j) => NavTabItem(
        serviceKey: asString(j['service_key']),
        label: asString(j['label']),
        paletteId: asString(j['palette_id']),
        icon: MediaView.fromJson(j['icon']),
        testing: j['testing'] == true,
        action: SduiAction.fromJson(j['action']),
      );
}

/// SduiTile is a category tile.
class SduiTile {
  /// Creates a tile.
  const SduiTile({required this.id, required this.title, this.image, this.link = '', this.tag = ''});

  /// id is the category id.
  final String id;

  /// title is its name.
  final String title;

  /// image is its picture.
  final MediaView? image;

  /// link is where it goes.
  final String link;

  /// tag is a short badge ("Up to 19% OFF").
  final String tag;

  /// fromJson reads a tile.
  factory SduiTile.fromJson(Map<String, dynamic> j) =>
      SduiTile(id: asString(j['id']), title: asString(j['title']), image: MediaView.fromJson(j['image']), link: asString(j['link']), tag: asString(j['tag']));
}

/// SduiBrand is a brand chip.
class SduiBrand {
  /// Creates a brand.
  const SduiBrand({required this.id, required this.name, this.logo, this.link = ''});

  /// id is the brand id.
  final String id;

  /// name is the brand name.
  final String name;

  /// logo is its logo.
  final MediaView? logo;

  /// link opens its products.
  final String link;

  /// fromJson reads a brand.
  factory SduiBrand.fromJson(Map<String, dynamic> j) =>
      SduiBrand(id: asString(j['id']), name: asString(j['name']), logo: MediaView.fromJson(j['logo']), link: asString(j['link']));
}

/// SduiStore is a store card.
class SduiStore {
  /// Creates a store.
  const SduiStore({required this.id, required this.name, this.image, this.ratingX100 = 0, this.ratingCount = 0, this.distanceM = 0,
      this.tagline = '', this.fssaiNumber = '', this.sponsored = false, this.adLabel = ''});

  /// id is the store id.
  final String id;

  /// name is the store name.
  final String name;

  /// image is its cover.
  final MediaView? image;

  /// ratingX100 is the rating × 100.
  final int ratingX100;

  /// ratingCount is how many rated.
  final int ratingCount;

  /// distanceM is how far it is.
  final int distanceM;

  /// tagline is its line.
  final String tagline;

  /// fssaiNumber is its food licence.
  final String fssaiNumber;

  /// sponsored marks a paid boost.
  final bool sponsored;

  /// adLabel is the words on a boost.
  final String adLabel;

  /// fromJson reads a store.
  factory SduiStore.fromJson(Map<String, dynamic> j) => SduiStore(
        id: asString(j['id']),
        name: asString(j['name']),
        image: MediaView.fromJson(j['image']),
        ratingX100: asInt(j['rating_x100']),
        ratingCount: asInt(j['rating_count']),
        distanceM: asInt(j['distance_m']),
        tagline: asString(j['tagline']),
        fssaiNumber: asString(j['fssai_number']),
        sponsored: j['sponsored'] == true,
        adLabel: asString(j['ad_label']),
      );
}

/// SduiService is a bookable service package.
class SduiService {
  /// Creates a service.
  const SduiService({required this.id, required this.name, this.image, this.durationMin = 0, this.pricePaise = 0, this.warranty = '', this.action = ''});

  /// id is the service id.
  final String id;

  /// name is its name.
  final String name;

  /// image is its picture.
  final MediaView? image;

  /// durationMin is how long it takes.
  final int durationMin;

  /// pricePaise is its starting price.
  final int pricePaise;

  /// warranty is its warranty line.
  final String warranty;

  /// action is the in-app route that books it.
  final String action;

  /// fromJson reads a service.
  factory SduiService.fromJson(Map<String, dynamic> j) => SduiService(
        id: asString(j['id']),
        name: asString(j['name']),
        image: MediaView.fromJson(j['image']),
        durationMin: asInt(j['duration_min']),
        pricePaise: asInt(j['price_paise']),
        warranty: asString(j['warranty']),
        action: asString(j['action']),
      );
}

/// Hydration is the live items of one data ref.
class Hydration {
  /// Creates a hydration.
  const Hydration({this.products = const <ProductCard>[], this.categories = const <SduiTile>[], this.stores = const <SduiStore>[],
      this.services = const <SduiService>[], this.brands = const <SduiBrand>[], this.seeAll, this.parts = const <String, Hydration>{}});

  /// products are product cards.
  final List<ProductCard> products;

  /// categories are tiles.
  final List<SduiTile> categories;

  /// stores are store cards.
  final List<SduiStore> stores;

  /// services are bookable packages.
  final List<SduiService> services;

  /// brands are brand chips.
  final List<SduiBrand> brands;

  /// seeAll opens the full list, when there is one.
  final SduiAction? seeAll;

  /// parts are the items of a custom section's legos that load their own list, keyed by lego path
  /// ("r.0", "r.2.t1.0").
  final Map<String, Hydration> parts;

  /// isEmpty is true when nothing came back.
  bool get isEmpty => products.isEmpty && categories.isEmpty && stores.isEmpty && services.isEmpty && brands.isEmpty;

  /// empty is no items.
  static const Hydration empty = Hydration();

  /// fromJson reads a hydration.
  factory Hydration.fromJson(Object? j) {
    final Map<String, dynamic> m = asMap(j);
    return Hydration(
      products: asMapList(m['products']).map(ProductCard.fromJson).where((ProductCard c) => c.productId.isNotEmpty).toList(),
      categories: asMapList(m['categories']).map(SduiTile.fromJson).toList(),
      stores: asMapList(m['stores']).map(SduiStore.fromJson).toList(),
      services: asMapList(m['services']).map(SduiService.fromJson).toList(),
      brands: asMapList(m['brands']).map(SduiBrand.fromJson).toList(),
      seeAll: SduiAction.fromJson(m['see_all']),
      parts: <String, Hydration>{for (final MapEntry<String, dynamic> e in asMap(m['parts']).entries) e.key: Hydration.fromJson(e.value)},
    );
  }
}

/// SduiScreen is GET /v1/screens/{slug}.
class SduiScreen {
  /// Creates a screen.
  const SduiScreen({required this.slug, this.docKind = '', this.version = 0, this.theme = ScreenTheme.brand, this.tabs = const <NavTabItem>[],
      this.blocks = const <SduiBlock>[], this.hydrated = const <String, Hydration>{}});

  /// slug is the page's address.
  final String slug;

  /// docKind is the page kind.
  final String docKind;

  /// version is the published version.
  final int version;

  /// theme is the page's look.
  final ScreenTheme theme;

  /// tabs is the top switcher (app_top_tabs only).
  final List<NavTabItem> tabs;

  /// blocks are the page's blocks, in order.
  final List<SduiBlock> blocks;

  /// hydrated are the first blocks' items, by block id.
  final Map<String, Hydration> hydrated;

  /// fromJson reads a screen.
  factory SduiScreen.fromJson(Map<String, dynamic> j) {
    final Map<String, dynamic> doc = asMap(j['doc']);
    return SduiScreen(
      slug: asString(doc['slug']),
      docKind: asString(doc['doc_kind']),
      version: asInt(doc['version']),
      theme: ScreenTheme.fromJson(j['theme']),
      tabs: asMapList(j['tabs']).map(NavTabItem.fromJson).toList(),
      blocks: asMapList(j['blocks']).map(SduiBlock.fromJson).where((SduiBlock b) => b.id.isNotEmpty).toList(),
      hydrated: asMap(j['hydrated']).map((String k, dynamic v) => MapEntry<String, Hydration>(k, Hydration.fromJson(v))),
    );
  }
}

/// SlotAnswer is POST /v1/slots/resolve.
class SlotAnswer {
  /// Creates an answer.
  const SlotAnswer({required this.slotKey, this.theme, this.blocks = const <SduiBlock>[], this.hydrated = const <String, Hydration>{},
      this.data = const <String, dynamic>{}});

  /// slotKey is the slot.
  final String slotKey;

  /// theme is the slot doc's theme.
  final ScreenTheme? theme;

  /// blocks are the slot's blocks (empty = hide the slot).
  final List<SduiBlock> blocks;

  /// hydrated are the blocks' items.
  final Map<String, Hydration> hydrated;

  /// data are the slot's live figures (goal, offers, terms, order).
  final Map<String, dynamic> data;

  /// fromJson reads an answer.
  factory SlotAnswer.fromJson(Map<String, dynamic> j) => SlotAnswer(
        slotKey: asString(j['slot_key']),
        theme: j['theme'] == null ? null : ScreenTheme.fromJson(j['theme']),
        blocks: asMapList(j['blocks']).map(SduiBlock.fromJson).toList(),
        hydrated: asMap(j['hydrated']).map((String k, dynamic v) => MapEntry<String, Hydration>(k, Hydration.fromJson(v))),
        data: asMap(j['data']),
      );
}
