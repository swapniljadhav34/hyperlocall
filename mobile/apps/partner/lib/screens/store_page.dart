// Store page: what customers see when they open the shop. It is designed in the HyperLocall Studio
// app (sign in as "My shop" with this phone number): the real app opens on the shop's page, the
// shop taps anything to change it, adds pieces, and sends the page for approval. This screen shows
// where the page stands and how to open it in the Studio.

import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:hl_kit/hl_kit.dart';

import '../router.dart';
import '../state.dart';

/// storePageSlug is the store page's address inside the store's own pages.
const String storePageSlug = 'home';

/// docStatusWords names a page's state.
String docStatusWords(String s) => switch (s) {
      'DRAFT' => tr('Draft: not live yet'),
      'IN_REVIEW' => tr('Waiting for HyperLocall'),
      'APPROVED_SCHEDULED' => tr('Approved'),
      'LIVE' => tr('Live'),
      'ARCHIVED' => tr('Archived'),
      _ => s,
    };

/// StorePageScreen shows the store page's state and how to design it in the Studio.
class StorePageScreen extends ConsumerStatefulWidget {
  /// Creates the page.
  const StorePageScreen({super.key});

  @override
  ConsumerState<StorePageScreen> createState() => _StorePageScreenState();
}

class _StorePageScreenState extends ConsumerState<StorePageScreen> {
  late Future<Map<String, dynamic>?> _load = _fetch();

  /// _fetch finds the store page (null when it has none yet).
  Future<Map<String, dynamic>?> _fetch() async {
    final List<Map<String, dynamic>> docs = await ref.read(apiProvider).getList('/v1/partner/studio/docs', 'docs', query: <String, Object?>{'kind': 'MERCHANT_STORE'});
    return docs.where((Map<String, dynamic> d) => asString(d['slug']) == storePageSlug).firstOrNull;
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    return HlPage(
      title: tr('Store page'),
      subtitle: tr('What customers see when they open your shop'),
      mascot: MascotPose.storeOpen,
      onBack: () => goBack(context, 'store_page'),
      body: HlLoaded<Map<String, dynamic>?>(
        future: _load,
        onRetry: () => setState(() => _load = _fetch()),
        builder: (BuildContext c, Map<String, dynamic>? doc) {
          final String status = asString(doc?['status']);
          final List<(IconData, String)> steps = <(IconData, String)>[
            (FluentIcons.phone_24_regular, tr('Open the HyperLocall Studio app.')),
            (FluentIcons.building_shop_24_regular, tr('Tap "My shop" and sign in with this phone number.')),
            (FluentIcons.cursor_click_24_regular, tr('Your page opens in the real app. Tap anything to change it, or tap Add for new pieces.')),
            (FluentIcons.send_24_regular, tr('Tap "Send for approval". HyperLocall checks it and puts it live.')),
          ];
          return ListView(padding: EdgeInsets.all(t.space.lg), children: <Widget>[
            HlCard(
              key: const ValueKey<String>('design-my-page'),
              child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
                Row(children: <Widget>[
                  const IconBadge(icon: FluentIcons.paint_brush_24_regular, colour: HlBrand.headerEnd, size: 44),
                  SizedBox(width: t.space.md),
                  Expanded(
                    child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
                      Text(tr('Design my page'), style: t.type.heading),
                      Text(doc == null ? tr('Not made yet. The Studio makes it the first time you open it.') : docStatusWords(status), style: t.type.caption),
                    ]),
                  ),
                ]),
                if (asString(doc?['note']).isNotEmpty) ...<Widget>[
                  SizedBox(height: t.space.sm),
                  Text(tr('HyperLocall says: {note}', <String, Object>{'note': asString(doc?['note'])}), style: t.type.body.copyWith(color: t.colors.warning)),
                ],
                SizedBox(height: t.space.md),
                for (int i = 0; i < steps.length; i++)
                  Padding(
                    padding: EdgeInsets.only(bottom: t.space.sm),
                    child: Row(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
                      Icon(steps[i].$1, size: 20, color: HlBrand.headerEnd),
                      SizedBox(width: t.space.sm),
                      Expanded(child: Text('${i + 1}. ${steps[i].$2}', style: t.type.body)),
                    ]),
                  ),
              ]),
            ),
            SizedBox(height: t.space.md),
            Text(tr('Only the owner, or a manager allowed to design, can change the page.'), style: t.type.caption),
          ]);
        },
      ),
    );
  }
}
