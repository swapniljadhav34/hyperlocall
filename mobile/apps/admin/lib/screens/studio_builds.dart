// Studio builds: earlier designs of a page you can load back into the editor or compare side by
// side with what you are making now. Every Save, Publish and "Keep this build" keeps a copy in this
// browser (the newest 40 per page); the version customers see now is always listed too. Loading a
// build only changes the editor: nothing goes live until you save and publish it.

import 'dart:convert';

import 'package:flutter/material.dart';
import 'package:hl_kit/hl_kit.dart';

import '../platform/store.dart';
import '../session.dart';
import '../ui.dart';
import 'resource.dart';
import 'studio_live.dart' show studioSpot;
import 'studio_lego.dart';

/// StudioBuild is one saved design of a page.
class StudioBuild {
  /// Creates a build.
  const StudioBuild({required this.name, required this.at, required this.body});

  /// name says what it was ("Saved", "Published", or the name you gave it).
  final String name;

  /// at is when it was kept.
  final DateTime at;

  /// body is the page as the editor holds it: name, blocks, tabs, theme and zones.
  final Map<String, dynamic> body;

  Map<String, dynamic> toJson() => <String, dynamic>{'name': name, 'at': at.toIso8601String(), 'body': body};

  static StudioBuild? fromJson(Object? j) {
    final Map<String, dynamic> m = asMap(j);
    final DateTime? at = DateTime.tryParse(asString(m['at']));
    if (at == null || m['body'] is! Map) {
      return null;
    }
    return StudioBuild(name: asString(m['name'], 'Build'), at: at, body: asMap(m['body']));
  }

  /// blockCount is how many blocks it has.
  int get blockCount => asMapList(body['blocks']).length;
}

String _key(String docId) => 'studio.builds.$docId';

/// loadBuilds returns the saved builds of page [docId], newest first.
List<StudioBuild> loadBuilds(String docId) {
  final String? raw = readStored(_key(docId));
  if (raw == null || raw.isEmpty) {
    return <StudioBuild>[];
  }
  try {
    return <StudioBuild>[for (final Object? j in jsonDecode(raw) as List<dynamic>) ?StudioBuild.fromJson(j)];
  } on Object {
    return <StudioBuild>[];
  }
}

/// keepBuild saves a copy of [body] for page [docId] (skipped when it equals the newest copy).
void keepBuild(String docId, String name, Map<String, dynamic> body) {
  final List<StudioBuild> all = loadBuilds(docId);
  final String now = jsonEncode(body['blocks']) + jsonEncode(body['theme_spec']) + jsonEncode(body['tabs']);
  if (all.isNotEmpty && jsonEncode(all.first.body['blocks']) + jsonEncode(all.first.body['theme_spec']) + jsonEncode(all.first.body['tabs']) == now && name == all.first.name) {
    return;
  }
  all.insert(0, StudioBuild(name: name, at: DateTime.now(), body: jsonDecode(jsonEncode(body)) as Map<String, dynamic>));
  writeStored(_key(docId), jsonEncode(<Map<String, dynamic>>[for (final StudioBuild b in all.take(40)) b.toJson()]));
}

/// liveBuild fetches the version customers see now as a build (null when the page is not live).
Future<StudioBuild?> liveBuild(Session s, {required String slug, required String scope}) async {
  try {
    final String path = scope.isEmpty || scope == 'GLOBAL' ? '/v1/screens/$slug' : '/v1/stores/${Uri.encodeComponent(scope)}/screens/$slug';
    final Map<String, dynamic> a = await s.api.get(path, query: <String, Object?>{'lat': studioSpot.value.lat, 'lng': studioSpot.value.lng});
    final List<Map<String, dynamic>> blocks = <Map<String, dynamic>>[
      for (final Map<String, dynamic> b in asMapList(a['blocks']))
        <String, dynamic>{
          for (final String k in <String>['id', 'type', 'props', 'card_variant', 'data_ref', 'action', 'min_app_version', 'service_key'])
            if (b[k] != null) k: b[k],
        },
    ];
    return StudioBuild(
      name: 'Live now (v${asInt(asMap(a['doc'])['version'])})',
      at: DateTime.now(),
      body: <String, dynamic>{'blocks': blocks, 'tabs': a['tabs'] ?? <dynamic>[]},
    );
  } on Object {
    return null;
  }
}

/// showBuilds lists the builds of a page and returns what to do: ('load', build) or ('compare', build).
Future<(String, StudioBuild)?> showBuilds(BuildContext context, Session s, {required String docId, required String slug, required String scope, required Map<String, dynamic> current}) {
  return showDialog<(String, StudioBuild)>(
    context: context,
    builder: (BuildContext c) => _BuildsDialog(session: s, docId: docId, slug: slug, scope: scope, current: current),
  );
}

class _BuildsDialog extends StatefulWidget {
  const _BuildsDialog({required this.session, required this.docId, required this.slug, required this.scope, required this.current});

  final Session session;
  final String docId, slug, scope;
  final Map<String, dynamic> current;

  @override
  State<_BuildsDialog> createState() => _BuildsDialogState();
}

class _BuildsDialogState extends State<_BuildsDialog> {
  late List<StudioBuild> _builds = loadBuilds(widget.docId);
  StudioBuild? _live;
  bool _loadingLive = true;

  @override
  void initState() {
    super.initState();
    liveBuild(widget.session, slug: widget.slug, scope: widget.scope).then((StudioBuild? b) {
      if (mounted) {
        setState(() {
          _live = b;
          _loadingLive = false;
        });
      }
    });
  }

  Future<void> _keepNow() async {
    final Map<String, dynamic>? v = await askForm(
      context,
      title: 'Keep this build',
      confirm: 'Keep',
      note: 'Saves a copy of what is in the editor now, so you can load it again later.',
      fields: const <Field>[Field('name', 'Name', example: 'Diwali version with big banner', required: true)],
    );
    if (v == null) {
      return;
    }
    keepBuild(widget.docId, asString(v['name']), widget.current);
    setState(() => _builds = loadBuilds(widget.docId));
  }

  Widget _row(BuildContext context, StudioBuild b, {bool live = false}) {
    final HlThemeData hl = context.hl;
    return Panel(
      padding: EdgeInsets.symmetric(horizontal: hl.space.md, vertical: hl.space.sm),
      child: Row(children: <Widget>[
        Icon(live ? FluentIcons.live_24_regular : FluentIcons.history_24_regular, color: hl.colors.accent),
        SizedBox(width: hl.space.md),
        Expanded(
          child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
            Text(b.name, style: hl.type.label),
            Text('${b.blockCount} blocks${live ? '' : ' · ${formatWhen(b.at.toIso8601String())}'}', style: hl.type.caption.copyWith(color: hl.colors.ink2)),
          ]),
        ),
        OutlinedButton.icon(onPressed: () => Navigator.of(context).pop(('compare', b)), icon: const Icon(FluentIcons.split_vertical_24_regular, size: 18), label: const Text('Compare')),
        SizedBox(width: hl.space.sm),
        FilledButton.icon(onPressed: () => Navigator.of(context).pop(('load', b)), icon: const Icon(FluentIcons.arrow_download_24_regular, size: 18), label: const Text('Load')),
      ]),
    );
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData hl = context.hl;
    return AlertDialog(
      title: const Text('Builds of this page'),
      content: SizedBox(
        width: 640,
        child: ListView(shrinkWrap: true, children: <Widget>[
          Text('Load puts a build in the editor (nothing goes live until you save and publish). Compare shows it next to what you have now.',
              style: hl.type.caption.copyWith(color: hl.colors.ink2)),
          SizedBox(height: hl.space.md),
          if (_loadingLive) const LinearProgressIndicator(minHeight: 2) else if (_live != null) _row(context, _live!, live: true),
          SizedBox(height: hl.space.sm),
          if (_builds.isEmpty)
            Padding(
              padding: EdgeInsets.symmetric(vertical: hl.space.md),
              child: Text('No saved builds yet. Every Save and Publish keeps one here, or use "Keep this build".', style: hl.type.body.copyWith(color: hl.colors.ink2)),
            ),
          for (final StudioBuild b in _builds) Padding(padding: EdgeInsets.only(bottom: hl.space.sm), child: _row(context, b)),
        ]),
      ),
      actions: <Widget>[
        TextButton.icon(onPressed: _keepNow, icon: const Icon(FluentIcons.bookmark_add_24_regular, size: 18), label: const Text('Keep this build')),
        TextButton(onPressed: () => Navigator.of(context).pop(), child: const Text('Close')),
      ],
    );
  }
}

/// CompareView shows two designs of the page side by side, each scrolling like the app.
class CompareView extends StatefulWidget {
  /// Creates the view: [left] is what is in the editor, [right] the chosen build.
  const CompareView({super.key, required this.session, required this.docKind, required this.slug, required this.scope, required this.left, required this.right, required this.rightName, required this.onClose, required this.onLoadRight});

  final Session session;
  final String docKind, slug, scope;
  final Map<String, dynamic> left, right;
  final String rightName;
  final VoidCallback onClose, onLoadRight;

  @override
  State<CompareView> createState() => _CompareViewState();
}

class _CompareViewState extends State<CompareView> {
  late Future<Map<String, dynamic>> _a = _render(widget.left), _b = _render(widget.right);

  @override
  void didUpdateWidget(CompareView old) {
    super.didUpdateWidget(old);
    if (!identical(old.left, widget.left)) {
      _a = _render(widget.left);
    }
    if (!identical(old.right, widget.right)) {
      _b = _render(widget.right);
    }
  }

  Future<Map<String, dynamic>> _render(Map<String, dynamic> body) async {
    final Map<String, dynamic> a = await widget.session.api.post(
      '/v1/admin/studio/preview',
      body: <String, dynamic>{
        'doc_kind': widget.docKind,
        'slug': widget.slug,
        'tenant_scope': widget.scope,
        'body': <String, dynamic>{'name': 'Compare', 'zone_ids': <int>[], 'theme_spec': <String, dynamic>{}, 'tabs': <dynamic>[], ...body},
        'lat': studioSpot.value.lat,
        'lng': studioSpot.value.lng,
        'lang': 'en',
      },
    );
    return asMap(a['screen']);
  }

  Widget _phone(BuildContext context, String title, Future<Map<String, dynamic>> f) {
    final HlThemeData hl = context.hl;
    return Expanded(
      child: Column(children: <Widget>[
        Text(title, style: hl.type.label),
        SizedBox(height: hl.space.sm),
        Expanded(
          child: FittedBox(
            child: Container(
              width: 406,
              height: 860,
              padding: const EdgeInsets.all(8),
              decoration: BoxDecoration(color: const Color(0xFF1A1A2E), borderRadius: BorderRadius.circular(44)),
              child: ClipRRect(
                borderRadius: BorderRadius.circular(36),
                child: FutureBuilder<Map<String, dynamic>>(
                  future: f,
                  builder: (BuildContext c, AsyncSnapshot<Map<String, dynamic>> s) {
                    if (s.hasError) {
                      return ColoredBox(color: hl.colors.surface, child: Padding(padding: EdgeInsets.all(hl.space.lg), child: Text(errorText(s.error!), style: hl.type.body.copyWith(color: hl.colors.danger))));
                    }
                    if (!s.hasData) {
                      return ColoredBox(color: hl.colors.surface, child: const Center(child: CircularProgressIndicator()));
                    }
                    return ColoredBox(color: hl.colors.canvas, child: SingleChildScrollView(child: LegoRender(session: widget.session, screen: s.data!)));
                  },
                ),
              ),
            ),
          ),
        ),
      ]),
    );
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData hl = context.hl;
    return Padding(
      padding: EdgeInsets.all(hl.space.lg),
      child: Column(children: <Widget>[
        // On a phone the buttons go under the heading so nothing is cut off.
        Wrap(spacing: hl.space.sm, runSpacing: hl.space.sm, crossAxisAlignment: WrapCrossAlignment.center, children: <Widget>[
          Icon(FluentIcons.split_vertical_24_regular, color: hl.colors.accent),
          Text('Compare designs', style: hl.type.heading),
          OutlinedButton.icon(onPressed: widget.onLoadRight, icon: const Icon(FluentIcons.arrow_download_24_regular, size: 18), label: Text('Load "${widget.rightName}"')),
          FilledButton.icon(onPressed: widget.onClose, icon: const Icon(FluentIcons.dismiss_24_regular, size: 18), label: const Text('Close compare')),
        ]),
        SizedBox(height: hl.space.md),
        Expanded(child: Row(children: <Widget>[_phone(context, 'Now in the editor', _a), SizedBox(width: hl.space.lg), _phone(context, widget.rightName, _b)])),
      ]),
    );
  }
}
