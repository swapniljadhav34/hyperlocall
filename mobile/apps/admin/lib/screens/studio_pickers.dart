// Pickers the Studio's editors share, so nobody types JSON or ids: "When tapped, open" (a page, a
// category, a shop, a product, a search…), pictures from the library, colours, and words in three
// languages.

import 'package:flutter/foundation.dart' show kIsWeb;
import 'package:flutter/material.dart';
import 'package:hl_kit/hl_kit.dart';

import '../platform/pick.dart' as platform_pick;
import '../session.dart';
import '../tools.dart' show PickedFile;
import '../ui.dart' show errorText, showDone;
import 'resource.dart';

/// tapKinds are the things a tap can open, in plain words.
const Map<String, String> tapKinds = <String, String>{
  'none': 'Nothing',
  'open_screen': 'Another page of the app',
  'open_category': 'A category',
  'open_store': 'A shop',
  'open_product': 'A product',
  'add_to_cart': 'Put a product in the basket',
  'open_search': 'A search for some words',
  'open_tag': 'Products with a #tag',
  'open_service': 'A service (grocery, pharmacy…)',
  'open_collection': 'A saved list of products',
  'open_url': 'A web page (https link)',
  'deeplink': 'A screen of the app (orders, account…)',
};

/// inkColours are colours for words.
const Map<String, String> inkColours = <String, String>{
  '': 'Normal',
  '#FFFFFF': 'White',
  '#1B1B2F': 'Almost black',
  '#1E1B4B': 'Navy',
  '#5558F0': 'Deep blue',
  '#6367FF': 'Brand blue',
  '#0F9D58': 'Green',
  '#E8453C': 'Red',
  '#F29900': 'Orange',
};

/// bgColours are colours for backgrounds and buttons.
const Map<String, String> bgColours = <String, String>{
  '': 'None',
  '#FFFFFF': 'White',
  '#F3EEFF': 'Light lavender',
  '#E8F4FD': 'Light blue',
  '#E8F7EE': 'Light green',
  '#FFF4E5': 'Light orange',
  '#FDECEC': 'Light red',
  '#FFDBFD': 'Pink blush',
  '#C9BEFF': 'Lilac',
  '#8494FF': 'Periwinkle',
  '#6367FF': 'Brand blue',
  '#5558F0': 'Deep blue',
  '#0F9D58': 'Green',
  '#E8453C': 'Red',
  '#F29900': 'Orange',
  '#1B1B2F': 'Almost black',
};

/// tapSummary says in words what a tap opens.
String tapSummary(Object? action) {
  final Map<String, dynamic> a = asMap(action);
  final String type = asString(a['type'], 'none');
  final String target = asString(a['target']);
  final String kind = tapKinds[type] ?? type;
  return type == 'none' || type.isEmpty ? 'Nothing' : (target.isEmpty ? kind : '$kind · $target');
}

/// lookupSource is a pick list from the Studio lookup (live from the database).
PickSource lookupSource(Session s, String kind, String what, {String example = ''}) => PickSource(
  (String q) async {
    final Map<String, dynamic> out = await s.api.get('${s.studio}/lookup', query: <String, Object?>{'kind': kind, 'q': q, 'limit': 50});
    return asMapList(out['items']).map((Map<String, dynamic> i) => PickOption(asString(i['id']), asString(i['label']), asString(i['sub']))).toList();
  },
  what: what,
  searchExample: example,
);

/// pagesSource lists the Studio pages by name (a tap opens one).
PickSource pagesSource(Session s) => PickSource(
  (String q) async {
    final Map<String, dynamic> out = await s.api.get('${s.studio}/docs', query: <String, Object?>{'q': q, 'limit': 50});
    final Set<String> seen = <String>{};
    return <PickOption>[
      for (final Map<String, dynamic> d in asMapList(out['docs']))
        if (asString(d['tenant_scope'], 'GLOBAL') == 'GLOBAL' && !asString(d['slug']).contains(':city') && !asString(d['slug']).startsWith('slot:') && seen.add(asString(d['slug'])))
          PickOption(asString(d['slug']), asString(d['name'], asString(d['slug'])), asString(d['slug'])),
    ];
  },
  what: 'page',
  searchExample: 'e.g. diwali',
);

/// appScreens are app screens a deeplink can open.
const Map<String, String> appScreens = <String, String>{
  '/home': 'Home',
  '/orders': 'My orders',
  '/account': 'Account',
  '/cart': 'Basket',
  '/deals': 'Deals',
  '/explore': 'Explore',
  '/again': 'Buy again',
  '/wishlist': 'Wishlist',
  '/coins': 'Coins',
  '/refer': 'Refer a friend',
  '/subscriptions': 'Daily delivery',
  '/support': 'Help',
  '/notifications': 'Notifications',
};

/// askTap asks what a tap of kind [type] opens: a list to pick from, or words for a search or link.
/// It returns the action, or [old] (or null) when closed.
Future<Map<String, dynamic>?> askTap(BuildContext context, Session s, String type, Object? old) async {
  final Map<String, dynamic> o = asMap(old);
  final bool same = asString(o['type']) == type && asString(o['target']).isNotEmpty;
  final Picks? picks = Picks.current;
  Future<Map<String, dynamic>?> picked(PickSource? src, String what) async {
    if (src == null) {
      return null;
    }
    final PickOption? p = await showPicker(context, title: 'Which $what?', source: src);
    return p == null ? (same ? o : null) : <String, dynamic>{'type': type, 'target': p.id};
  }

  switch (type) {
    case 'none':
      return <String, dynamic>{'type': 'none'};
    case 'open_screen':
      return picked(pagesSource(s), 'page');
    case 'open_category':
      return picked(picks?.category, 'category');
    case 'open_store':
      return picked(picks?.store, 'shop');
    case 'open_product' || 'add_to_cart':
      return picked(picks?.product, 'product');
    case 'open_tag':
      return picked(picks?.tag, '#tag');
    case 'open_service':
      return picked(picks?.service, 'service');
    case 'open_collection':
      return picked(lookupSource(s, 'list', 'saved list', example: 'e.g. Winter specials'), 'saved list');
    case 'deeplink':
      return picked(PickSource.fixed(appScreens, what: 'screen'), 'screen');
  }
  final (String label, String example, String note) = switch (type) {
    'open_search' => ('Search for', 'fresh fruit', 'The app opens search with these words.'),
    _ => ('Web link', 'https://hyperlocall.in/offers', 'Only https links.'),
  };
  final Map<String, dynamic>? v = await askForm(
    context,
    title: tapKinds[type] ?? type,
    confirm: 'Apply',
    fields: <Field>[Field('target', label, initial: same ? o['target'] : null, example: example, hint: note, required: true)],
  );
  if (v == null) {
    return same ? o : null;
  }
  return <String, dynamic>{'type': type, 'target': asString(v['target'])};
}

/// askTapFull asks the kind of tap first, then which one. Null when closed.
Future<Map<String, dynamic>?> askTapFull(BuildContext context, Session s, Object? old, {bool allowNone = true}) async {
  final Map<String, dynamic>? v = await askForm(
    context,
    title: 'When tapped, open',
    confirm: 'Next',
    fields: <Field>[
      Field(
        'tap',
        'Open',
        kind: FieldKind.choice,
        initial: tapKinds.containsKey(asString(asMap(old)['type'])) ? asString(asMap(old)['type']) : (allowNone ? 'none' : 'open_screen'),
        options: <String, String>{
          for (final MapEntry<String, String> e in tapKinds.entries)
            if (allowNone || e.key != 'none') e.key: e.value,
        },
        hint: 'Next you choose which one from a list (or type the words for a search or a link).',
      ),
    ],
  );
  if (v == null || !context.mounted) {
    return null;
  }
  return askTap(context, s, asString(v['tap']), old);
}

/// wordFields are three boxes for words in English, Hindi and Marathi.
List<Field> wordFields(String key, String label, Object? value, {required String example, bool required = false}) {
  final Map<String, dynamic> t = value is Map ? value.cast<String, dynamic>() : <String, dynamic>{'en': asString(value)};
  return <Field>[
    Field('${key}_en', '$label (English)', initial: t['en'], example: example, required: required),
    Field('${key}_hi', '$label (Hindi, optional)', initial: t['hi'], example: 'leave empty to show the English'),
    Field('${key}_mr', '$label (Marathi, optional)', initial: t['mr'], example: 'leave empty to show the English'),
  ];
}

/// wordsOf reads [wordFields] back (null when the English is empty).
Map<String, String>? wordsOf(Map<String, dynamic> v, String key) {
  final String en = asString(v['${key}_en']);
  if (en.isEmpty) {
    return null;
  }
  return <String, String>{'en': en, 'hi': asString(v['${key}_hi']), 'mr': asString(v['${key}_mr'])};
}

/// choosePicture shows the uploaded pictures (and, in the browser, an upload button).
Future<String?> choosePicture(BuildContext context, Session s, String current) => showDialog<String>(
  context: context,
  builder: (BuildContext c) => _PictureChooser(session: s, current: current),
);

class _PictureChooser extends StatefulWidget {
  const _PictureChooser({required this.session, required this.current});
  final Session session;
  final String current;

  @override
  State<_PictureChooser> createState() => _PictureChooserState();
}

class _PictureChooserState extends State<_PictureChooser> {
  late Future<List<Map<String, dynamic>>> _list = _load();
  bool _busy = false;

  Future<List<Map<String, dynamic>>> _load() async {
    final Map<String, dynamic> out = await widget.session.api.get('/v1/media', query: <String, Object?>{'kind': 'image', 'limit': 100});
    return asMapList(out['media']);
  }

  Future<void> _upload() async {
    final PickedFile? f = await platform_pick.pickFile(const <String>['.png', '.jpg', '.jpeg', '.webp']);
    if (f == null || !mounted) {
      return;
    }
    setState(() => _busy = true);
    try {
      final Map<String, dynamic> m = asMap((await widget.session.api.upload('/v1/media', fields: <String, String>{'kind': 'image', 'purpose': 'banner'}, filename: f.name, bytes: f.bytes))['media']);
      if (mounted) {
        Navigator.of(context).pop(asString(m['id']));
      }
    } catch (e) {
      if (mounted) {
        setState(() => _busy = false);
        showDone(context, errorText(e));
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData hl = context.hl;
    return AlertDialog(
      title: const Text('Choose a picture'),
      content: SizedBox(
        width: 560,
        height: 460,
        child: FutureBuilder<List<Map<String, dynamic>>>(
          future: _list,
          builder: (BuildContext context, AsyncSnapshot<List<Map<String, dynamic>>> snap) {
            if (snap.hasError) {
              return Center(child: Text(errorText(snap.error!), style: TextStyle(color: hl.colors.danger)));
            }
            if (!snap.hasData || _busy) {
              return const Center(child: CircularProgressIndicator());
            }
            final List<Map<String, dynamic>> items = snap.data!;
            if (items.isEmpty) {
              return Center(
                child: Text(
                  kIsWeb ? 'No pictures yet. Upload one below.' : 'No pictures yet. Upload pictures in the console on a computer first.',
                  textAlign: TextAlign.center,
                  style: hl.type.body.copyWith(color: hl.colors.ink2),
                ),
              );
            }
            return GridView.builder(
              gridDelegate: const SliverGridDelegateWithMaxCrossAxisExtent(maxCrossAxisExtent: 140, mainAxisSpacing: 8, crossAxisSpacing: 8),
              itemCount: items.length,
              itemBuilder: (BuildContext context, int i) {
                final Map<String, dynamic> m = items[i];
                final bool on = asString(m['id']) == widget.current;
                return InkWell(
                  borderRadius: BorderRadius.circular(12),
                  onTap: () => Navigator.of(context).pop(asString(m['id'])),
                  child: Container(
                    decoration: BoxDecoration(borderRadius: BorderRadius.circular(12), border: Border.all(color: on ? HlBrand.indigo : HlBrand.lavenderLine, width: on ? 2.5 : 1)),
                    clipBehavior: Clip.antiAlias,
                    child: HlMedia(MediaView.fromJson(m)),
                  ),
                );
              },
            );
          },
        ),
      ),
      actions: <Widget>[
        if (kIsWeb) TextButton.icon(onPressed: _busy ? null : _upload, icon: const Icon(FluentIcons.arrow_upload_24_regular), label: const Text('Upload a picture')),
        TextButton(onPressed: () => Navigator.of(context).pop(), child: const Text('Cancel')),
        TextButton(onPressed: () => setState(() => _list = _load()), child: const Text('Refresh')),
      ],
    );
  }
}
