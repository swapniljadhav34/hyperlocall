// Shop mode of the Studio: a shop owner (or a manager allowed to design) signs in with their phone
// number and a code, and the Studio opens straight on their own shop page in the real app. They see
// only their own products, have no pages, cities or approvals, and send the page for approval;
// HyperLocall checks it and puts it live.

import 'package:flutter/material.dart';
import 'package:flutter/services.dart' show FilteringTextInputFormatter, TextInputFormatter;
import 'package:hl_kit/hl_kit.dart';

import '../session.dart';
import '../ui.dart' show errorText;
import 'studio.dart';

/// StudioWelcome asks who is signing in: the HyperLocall team, or a shop.
class StudioWelcome extends StatefulWidget {
  /// Creates the page; [team] is the team's sign-in.
  const StudioWelcome({super.key, required this.session, required this.team});

  /// session receives the finished sign-in.
  final Session session;

  /// team is the HyperLocall team's sign-in page.
  final Widget team;

  @override
  State<StudioWelcome> createState() => _StudioWelcomeState();
}

class _StudioWelcomeState extends State<StudioWelcome> {
  String _who = '';

  Widget _choice(BuildContext context, String key, IconData icon, String title, String line) {
    final HlThemeData hl = context.hl;
    return Material(
      color: Colors.white,
      shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(20), side: const BorderSide(color: HlBrand.lavenderLine)),
      child: InkWell(
        key: ValueKey<String>('who-$key'),
        borderRadius: BorderRadius.circular(20),
        onTap: () => setState(() => _who = key),
        child: Padding(
          padding: EdgeInsets.all(hl.space.lg),
          child: Row(children: <Widget>[
            Container(
              width: 48,
              height: 48,
              decoration: BoxDecoration(gradient: const LinearGradient(colors: HlBrand.header), borderRadius: BorderRadius.circular(14)),
              child: Icon(icon, color: Colors.white),
            ),
            SizedBox(width: hl.space.md),
            Expanded(
              child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
                Text(title, style: hl.type.heading),
                Text(line, style: hl.type.caption.copyWith(color: hl.colors.ink2)),
              ]),
            ),
            Icon(FluentIcons.chevron_right_24_regular, color: hl.colors.muted),
          ]),
        ),
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData hl = context.hl;
    if (_who == 'team') {
      return PopScope(canPop: false, onPopInvokedWithResult: (bool did, Object? _) => setState(() => _who = ''), child: widget.team);
    }
    if (_who == 'shop') {
      return ShopSignIn(session: widget.session, onBack: () => setState(() => _who = ''));
    }
    return Scaffold(
      backgroundColor: hl.colors.canvas,
      body: Column(children: <Widget>[
        Container(
          width: double.infinity,
          decoration: const BoxDecoration(gradient: LinearGradient(colors: HlBrand.header)),
          padding: EdgeInsets.fromLTRB(hl.space.lg, MediaQuery.paddingOf(context).top + hl.space.xl, hl.space.lg, hl.space.xl),
          child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
            const Icon(FluentIcons.puzzle_piece_24_filled, color: Colors.white, size: 32),
            SizedBox(height: hl.space.sm),
            Text('HyperLocall Studio', style: hl.type.title.copyWith(color: Colors.white)),
            Text('Design pages in the real app. Tap anything to change it.', style: hl.type.body.copyWith(color: Colors.white.withValues(alpha: 0.9))),
          ]),
        ),
        Expanded(
          child: ListView(padding: EdgeInsets.all(hl.space.lg), children: <Widget>[
            Text('Who is signing in?', style: hl.type.label),
            SizedBox(height: hl.space.sm),
            _choice(context, 'shop', FluentIcons.building_shop_24_regular, 'My shop', 'Design your own shop page. Sign in with your phone number.'),
            SizedBox(height: hl.space.md),
            _choice(context, 'team', FluentIcons.people_team_24_regular, 'HyperLocall team', 'Every page of the app. Sign in with your team email.'),
          ]),
        ),
      ]),
    );
  }
}

/// ShopSignIn signs a shop in with its phone number and a code.
class ShopSignIn extends StatefulWidget {
  /// Creates the page.
  const ShopSignIn({super.key, required this.session, this.onBack});

  /// session receives the sign-in.
  final Session session;

  /// onBack goes back to "Who is signing in?".
  final VoidCallback? onBack;

  @override
  State<ShopSignIn> createState() => _ShopSignInState();
}

class _ShopSignInState extends State<ShopSignIn> {
  final TextEditingController _phone = TextEditingController();
  final TextEditingController _code = TextEditingController();
  bool _sent = false, _busy = false;
  String? _error;

  @override
  void dispose() {
    _phone.dispose();
    _code.dispose();
    super.dispose();
  }

  String get _number {
    final String digits = _phone.text.replaceAll(RegExp(r'[^0-9]'), '');
    return digits.length == 10 ? '+91$digits' : '+$digits';
  }

  Future<void> _go(Future<void> Function() f) async {
    setState(() {
      _busy = true;
      _error = null;
    });
    try {
      await f();
    } on Object catch (e) {
      if (mounted) {
        setState(() => _error = errorText(e));
      }
    } finally {
      if (mounted) {
        setState(() => _busy = false);
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData hl = context.hl;
    return Scaffold(
      backgroundColor: hl.colors.canvas,
      appBar: AppBar(
        leading: widget.onBack == null ? null : IconButton(tooltip: 'Back', onPressed: widget.onBack, icon: const Icon(FluentIcons.arrow_left_24_regular)),
        title: const Text('My shop'),
      ),
      body: ListView(padding: EdgeInsets.all(hl.space.lg), children: <Widget>[
        Text(_sent ? 'Type the code we sent to $_number.' : 'Your shop\'s phone number, the one you use in the partner app.', style: hl.type.body),
        SizedBox(height: hl.space.md),
        TextField(
          key: const ValueKey<String>('shop-phone'),
          controller: _phone,
          enabled: !_sent && !_busy,
          keyboardType: TextInputType.phone,
          inputFormatters: <TextInputFormatter>[FilteringTextInputFormatter.allow(RegExp(r'[0-9+ ]'))],
          decoration: InputDecoration(labelText: 'Phone number', hintText: 'e.g. 98765 43210', prefixIcon: const Icon(FluentIcons.phone_24_regular), border: OutlineInputBorder(borderRadius: BorderRadius.circular(14))),
        ),
        if (_sent) ...<Widget>[
          SizedBox(height: hl.space.md),
          TextField(
            key: const ValueKey<String>('shop-code'),
            controller: _code,
            enabled: !_busy,
            keyboardType: TextInputType.number,
            inputFormatters: <TextInputFormatter>[FilteringTextInputFormatter.digitsOnly],
            decoration: InputDecoration(labelText: 'Code', hintText: 'e.g. 123456', prefixIcon: const Icon(FluentIcons.password_24_regular), border: OutlineInputBorder(borderRadius: BorderRadius.circular(14))),
          ),
        ],
        SizedBox(height: hl.space.lg),
        FilledButton(
          onPressed: _busy
              ? null
              : () => _go(() async {
                  if (!_sent) {
                    await widget.session.sendShopCode(_number);
                    if (mounted) {
                      setState(() => _sent = true);
                    }
                  } else {
                    await widget.session.signInShop(_number, _code.text.trim());
                  }
                }),
          child: Text(_sent ? 'Sign in' : 'Send code'),
        ),
        if (_sent)
          TextButton(
            onPressed: _busy
                ? null
                : () => setState(() {
                    _sent = false;
                    _code.clear();
                  }),
            child: const Text('Use another number'),
          ),
        if (_error != null) Padding(padding: EdgeInsets.only(top: hl.space.md), child: Text(_error!, style: hl.type.body.copyWith(color: hl.colors.danger))),
      ]),
    );
  }
}

/// ShopStudio opens the signed-in shop's own page in the Studio (making it the first time), after
/// the shop picks a store when it has several.
class ShopStudio extends StatefulWidget {
  /// Creates the launcher.
  const ShopStudio({super.key, required this.session});

  /// session is the signed-in shop.
  final Session session;

  @override
  State<ShopStudio> createState() => _ShopStudioState();
}

class _ShopStudioState extends State<ShopStudio> {
  late Future<String> _page = _find();

  Session get _s => widget.session;

  /// _find returns the shop page's id, making the page with the usual sections the first time.
  Future<String> _find() async {
    if (_s.shopId.isEmpty) {
      return '';
    }
    final List<Map<String, dynamic>> docs = asMapList((await _s.api.get('${_s.studio}/docs', query: <String, Object?>{'limit': 50}))['docs']);
    final Map<String, dynamic>? page = docs.where((Map<String, dynamic> d) => asString(d['doc_kind']) == 'MERCHANT_STORE' && asString(d['slug']) == 'home').firstOrNull;
    if (page != null) {
      return asString(page['id']);
    }
    Map<String, dynamic> rail(String id, String rule, String title) => <String, dynamic>{
      'id': id,
      'type': 'horizontal_product_rail',
      'props': <String, dynamic>{'title': <String, String>{'en': title, 'hi': '', 'mr': ''}},
      'data_ref': <String, dynamic>{'kind': 'dynamic', 'rule': rule, 'limit': 12},
    };
    final Map<String, dynamic> out = await _s.api.post('${_s.studio}/docs', body: <String, dynamic>{
      'slug': 'home',
      'doc_kind': 'MERCHANT_STORE',
      'tenant_scope': _s.shopId,
      'name': 'Store page',
      'zone_ids': <int>[],
      'theme_spec': <String, dynamic>{},
      'blocks': <Map<String, dynamic>>[
        <String, dynamic>{'id': 'header', 'type': 'merchant_header_card', 'props': <String, dynamic>{}},
        rail('horizontal1', 'bestsellers', 'Our best sellers'),
        rail('horizontal2', 'newest', 'New in store'),
      ],
    });
    return asString(asMap(out['doc'])['id']);
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData hl = context.hl;
    return FutureBuilder<String>(
      future: _page,
      builder: (BuildContext context, AsyncSnapshot<String> s) {
        if (s.hasError || (s.hasData && s.data!.isEmpty)) {
          final bool choose = _s.places.length > 1 || (_s.places.length == 1 && _s.shopId.isEmpty);
          return Scaffold(
            backgroundColor: hl.colors.canvas,
            appBar: AppBar(title: const Text('My shop'), actions: <Widget>[IconButton(tooltip: 'Sign out', onPressed: _s.leaveShop, icon: const Icon(FluentIcons.sign_out_24_regular))]),
            body: ListView(padding: EdgeInsets.all(hl.space.lg), children: <Widget>[
              if (s.hasError) Text(errorText(s.error!), style: hl.type.body.copyWith(color: hl.colors.danger)),
              if (!s.hasError && _s.places.isEmpty) Text('This number has no shop yet. Add your shop in the partner app first.', style: hl.type.body),
              if (choose) ...<Widget>[
                Text('Which shop\'s page?', style: hl.type.label),
                for (final Map<String, dynamic> p in _s.places)
                  ListTile(
                    leading: const Icon(FluentIcons.building_shop_24_regular, color: HlBrand.indigo),
                    title: Text(asString(p['store_name'], asString(p['business_name']))),
                    subtitle: Text(asString(p['role'])),
                    onTap: () async {
                      await _s.useStore(asString(p['store_id']));
                      if (mounted) {
                        setState(() => _page = _find());
                      }
                    },
                  ),
              ],
              if (s.hasError) FilledButton(onPressed: () => setState(() => _page = _find()), child: const Text('Try again')),
            ]),
          );
        }
        if (!s.hasData) {
          return const Scaffold(body: Center(child: CircularProgressIndicator()));
        }
        return StudioEditor(key: ValueKey<String>('shop-${s.data}'), session: _s, id: s.data!);
      },
    );
  }
}
