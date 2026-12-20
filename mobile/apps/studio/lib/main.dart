// HyperLocall Studio for phones: the HyperLocall team signs in with their admin account, a shop
// with its phone number. The real customer app opens full screen; tap anything to change it, add
// pieces from Add, and save and publish (a shop sends its page for approval) from the top bar. It reuses the admin console's
// Studio (screens/studio.dart), so the console and this app always edit pages the same way.

import 'package:flutter/material.dart';
import 'package:hl_admin/api.dart';
import 'package:hl_admin/platform/store.dart' show openStore;
import 'package:hl_admin/screens/shop_studio.dart';
import 'package:hl_admin/screens/sign_in.dart';
import 'package:hl_admin/screens/studio.dart';
import 'package:hl_admin/screens/studio_home.dart';
import 'package:hl_admin/session.dart';
import 'package:hl_admin/ui.dart' show errorText, formatWhen;
import 'package:hl_kit/hl_kit.dart';

Future<void> main() async {
  WidgetsFlutterBinding.ensureInitialized();
  // Builds and unsaved work kept on this phone come back after the app is closed.
  await openStore();
  final Session session = Session(AdminApi.fromEnvironment());
  runApp(StudioApp(session: session));
  session.start();
}

/// StudioApp is the app: sign-in first, then the pages.
class StudioApp extends StatelessWidget {
  /// Creates the app.
  const StudioApp({super.key, required this.session});

  /// session is who is signed in.
  final Session session;

  @override
  Widget build(BuildContext context) {
    final HlThemeData theme = HlThemeData(tokens: builtInTokens, isNight: false, tier: DeviceTier.high, reduceMotion: false);
    return MaterialApp(
      title: 'HyperLocall Studio',
      debugShowCheckedModeBanner: false,
      theme: theme.material(),
      builder: (BuildContext context, Widget? child) => HlTheme(data: theme, child: child ?? const SizedBox.shrink()),
      home: ListenableBuilder(
        listenable: session,
        builder: (BuildContext context, Widget? _) => switch (session.state) {
          SessionState.starting => const Scaffold(body: Center(child: CircularProgressIndicator())),
          SessionState.signedOut => StudioWelcome(session: session, team: SignInPage(session: session)),
          SessionState.signedIn => session.isShop ? ShopStudio(session: session) : StudioLaunch(session: session),
        },
      ),
    );
  }
}

/// StudioLaunch opens the live app on the home page straight after sign-in, ready to edit; the
/// Pages button switches to any other page.
class StudioLaunch extends StatefulWidget {
  /// Creates the launcher.
  const StudioLaunch({super.key, required this.session});

  /// session is who is signed in.
  final Session session;

  @override
  State<StudioLaunch> createState() => _StudioLaunchState();
}

class _StudioLaunchState extends State<StudioLaunch> {
  /// _picked is a page chosen from the list (null: Home for the Studio's city).
  String? _picked;

  Future<void> _pages() async {
    final String? id = await Navigator.of(context).push<String>(MaterialPageRoute<String>(builder: (_) => StudioPagesScreen(session: widget.session, picking: true)));
    if (id != null && id.isNotEmpty && mounted) {
      setState(() => _picked = id);
    }
  }

  @override
  Widget build(BuildContext context) => Scaffold(body: StudioHome(session: widget.session, onPages: _pages, openId: _picked));
}

/// StudioPagesScreen lists the Studio pages; tapping one opens it in the running app.
class StudioPagesScreen extends StatefulWidget {
  /// Creates the list.
  const StudioPagesScreen({super.key, required this.session, this.picking = false});

  /// session is who is signed in.
  final Session session;

  /// picking returns the chosen page's id instead of opening it.
  final bool picking;

  @override
  State<StudioPagesScreen> createState() => _StudioPagesScreenState();
}

class _StudioPagesScreenState extends State<StudioPagesScreen> {
  final TextEditingController _q = TextEditingController();
  late Future<List<Map<String, dynamic>>> _pages = _load();
  String _kind = '';

  Future<List<Map<String, dynamic>>> _load() async => asMapList((await widget.session.api.get('/v1/admin/studio/docs', query: <String, Object?>{'limit': 200}))['docs']);

  @override
  void dispose() {
    _q.dispose();
    super.dispose();
  }

  Future<void> _open(Map<String, dynamic> p) async {
    if (widget.picking) {
      Navigator.of(context).pop(asString(p['id']));
      return;
    }
    final bool? changed = await Navigator.of(context).push<bool>(MaterialPageRoute<bool>(builder: (_) => StudioEditor(session: widget.session, id: asString(p['id']))));
    if (changed == true && mounted) {
      setState(() => _pages = _load());
    }
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData hl = context.hl;
    return Scaffold(
      backgroundColor: hl.colors.canvas,
      body: Column(children: <Widget>[
        Container(
          decoration: const BoxDecoration(gradient: LinearGradient(colors: <Color>[Color(0xFF4F52E6), Color(0xFF5558F0)])),
          padding: EdgeInsets.fromLTRB(hl.space.lg, MediaQuery.paddingOf(context).top + hl.space.md, hl.space.sm, hl.space.lg),
          child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
            Row(children: <Widget>[
              const Icon(FluentIcons.puzzle_piece_24_filled, color: Colors.white),
              SizedBox(width: hl.space.sm),
              Expanded(child: Text('Studio', style: hl.type.title.copyWith(color: Colors.white))),
              if (!widget.picking)
                IconButton(
                  tooltip: 'Splash screen',
                  onPressed: () async {
                    if (await openSplashPage(context, widget.session) && mounted) {
                      setState(() => _pages = _load());
                    }
                  },
                  icon: const Icon(FluentIcons.phone_24_regular, color: Colors.white),
                ),
              if (!widget.picking)
                IconButton(
                  tooltip: 'Product photos',
                  onPressed: () async {
                    if (await openProductPhotos(context, widget.session) && mounted) {
                      setState(() => _pages = _load());
                    }
                  },
                  icon: const Icon(FluentIcons.image_multiple_24_regular, color: Colors.white),
                ),
              IconButton(tooltip: 'Sign out', onPressed: widget.session.signOut, icon: const Icon(FluentIcons.sign_out_24_regular, color: Colors.white)),
            ]),
            Text('Pick a page. It opens in the real app; tap any section to change it.', style: hl.type.caption.copyWith(color: Colors.white.withValues(alpha: 0.9))),
            SizedBox(height: hl.space.md),
            TextField(
              controller: _q,
              onChanged: (_) => setState(() {}),
              decoration: InputDecoration(
                filled: true,
                fillColor: Colors.white,
                isDense: true,
                prefixIcon: const Icon(FluentIcons.search_24_regular, size: 20),
                hintText: 'Find a page, e.g. home or diwali',
                border: OutlineInputBorder(borderRadius: BorderRadius.circular(hl.radius.lg), borderSide: BorderSide.none),
              ),
            ),
          ]),
        ),
        SizedBox(
          height: 52,
          child: ListView(scrollDirection: Axis.horizontal, padding: EdgeInsets.symmetric(horizontal: hl.space.md, vertical: hl.space.sm), children: <Widget>[
            for (final MapEntry<String, String> k in <String, String>{'': 'All', ...docKinds}.entries)
              Padding(
                padding: EdgeInsets.only(right: hl.space.sm),
                child: ChoiceChip(label: Text(k.value), selected: _kind == k.key, onSelected: (_) => setState(() => _kind = k.key)),
              ),
          ]),
        ),
        Expanded(
          child: RefreshIndicator(
            onRefresh: () async {
              setState(() => _pages = _load());
              await _pages;
            },
            child: FutureBuilder<List<Map<String, dynamic>>>(
              future: _pages,
              builder: (BuildContext c, AsyncSnapshot<List<Map<String, dynamic>>> s) {
                if (s.hasError) {
                  return ListView(padding: EdgeInsets.all(hl.space.xl), children: <Widget>[
                    Text(errorText(s.error!), style: hl.type.body.copyWith(color: hl.colors.danger)),
                    SizedBox(height: hl.space.md),
                    FilledButton(onPressed: () => setState(() => _pages = _load()), child: const Text('Try again')),
                  ]);
                }
                if (!s.hasData) {
                  return const Center(child: CircularProgressIndicator());
                }
                final String q = _q.text.trim().toLowerCase();
                final List<Map<String, dynamic>> shown = s.data!
                    .where((Map<String, dynamic> p) =>
                        asString(p['status']) != 'ARCHIVED' &&
                        (_kind.isEmpty || asString(p['doc_kind']) == _kind) &&
                        (q.isEmpty || asString(p['name']).toLowerCase().contains(q) || asString(p['slug']).toLowerCase().contains(q)))
                    .toList();
                if (shown.isEmpty) {
                  return ListView(padding: EdgeInsets.all(hl.space.xl), children: <Widget>[Text('No pages match.', style: hl.type.body.copyWith(color: hl.colors.ink2))]);
                }
                return ListView.separated(
                  padding: EdgeInsets.fromLTRB(hl.space.md, 0, hl.space.md, hl.space.xxl),
                  itemCount: shown.length,
                  separatorBuilder: (_, _) => SizedBox(height: hl.space.sm),
                  itemBuilder: (BuildContext c, int i) {
                    final Map<String, dynamic> p = shown[i];
                    final int blocks = p['blocks'] is List ? (p['blocks'] as List<dynamic>).length : 0;
                    return Material(
                      color: hl.colors.surface,
                      shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(hl.radius.lg), side: BorderSide(color: hl.colors.hairline)),
                      child: InkWell(
                        borderRadius: BorderRadius.circular(hl.radius.lg),
                        onTap: () => _open(p),
                        child: Padding(
                          padding: EdgeInsets.all(hl.space.md),
                          child: Row(children: <Widget>[
                            Icon(asString(p['doc_kind']) == 'GLOBAL_HOME' ? FluentIcons.home_24_regular : FluentIcons.document_24_regular, color: hl.colors.accent),
                            SizedBox(width: hl.space.md),
                            Expanded(
                              child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
                                Text(asString(p['name'], asString(p['slug'])), style: hl.type.label),
                                Text(
                                  '${docKinds[asString(p['doc_kind'])] ?? asString(p['doc_kind'])} · $blocks blocks · ${docStatuses[asString(p['status'])] ?? asString(p['status'])} · ${formatWhen(p['updated_at'])}',
                                  style: hl.type.caption.copyWith(color: hl.colors.ink2),
                                ),
                              ]),
                            ),
                            Icon(FluentIcons.chevron_right_24_regular, color: hl.colors.muted),
                          ]),
                        ),
                      ),
                    );
                  },
                );
              },
            ),
          ),
        ),
      ]),
    );
  }
}
