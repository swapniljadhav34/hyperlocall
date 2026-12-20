// Who is signed in to the console and what they may do. Roles come from the server
// (auth.Role*); the server still checks every action, the console only hides what would be refused.

import 'package:flutter/foundation.dart';
import 'package:hl_kit/hl_kit.dart' show openExternal;

import 'api.dart';
import 'screens/form_inputs.dart';

/// SessionState is where the console is in signing in.
enum SessionState {
  /// starting: trying the refresh cookie after a page load.
  starting,

  /// signedOut: show the sign-in page.
  signedOut,

  /// signedIn: show the console.
  signedIn,
}

/// Session holds the signed-in admin.
class Session extends ChangeNotifier {
  /// Creates a session over [api].
  Session(this.api) {
    Picks.current = Picks(api);
    api.onSignedOut = () {
      admin = <String, dynamic>{};
      state = SessionState.signedOut;
      notifyListeners();
    };
  }

  /// api is the server client.
  final AdminApi api;

  /// state is the sign-in state.
  SessionState state = SessionState.starting;

  /// admin is the server's view of the signed-in admin (id, email, name, role).
  Map<String, dynamic> admin = <String, dynamic>{};

  /// production is true on the live server (the top bar shows PROD, else STAGING).
  bool production = false;

  /// role is the admin's role: owner, ops, finance, support, catalog, marketing or viewer.
  String get role => asString(admin['role']);

  /// isOwner is true for the owner (who may do everything).
  bool get isOwner => role == 'owner';

  /// canSwitch may change the switchboard and maintenance mode (owner and ops).
  bool get canSwitch => isOwner || role == 'ops';

  /// canReview may approve, suspend and check documents (owner and ops).
  bool get canReview => isOwner || role == 'ops';

  /// canFinance may download CA exports and give fee coupons (owner and finance).
  bool get canFinance => isOwner || role == 'finance';

  /// canEditLook may change theme packs and their animations (owner and marketing, perms "look.edit").
  bool get canEditLook => isOwner || role == 'marketing';

  /// canWatchOps may open Sentinel's incidents and AI spend (owner and ops); acting on an incident
  /// and running the AI analysis stay owner-only.
  bool get canWatchOps => isOwner || role == 'ops';

  /// canSupport may cancel orders, decide returns, claims and refunds, and answer tickets (perms
  /// "support.act": owner, ops and support).
  bool get canSupport => isOwner || role == 'ops' || role == 'support';

  /// canDispatch may assign a pilot by hand and answer SOS alerts (perms "dispatch.act").
  bool get canDispatch => isOwner || role == 'ops' || role == 'support';

  /// canCatalog may edit master products, tags, search words and texts (perms "catalog.edit").
  bool get canCatalog => isOwner || role == 'ops' || role == 'catalog';

  /// canMarket may run promotions, coupons, campaigns and Studio pages (perms "promo.edit",
  /// "look.edit" and "studio.publish": owner and marketing).
  bool get canMarket => isShop || isOwner || role == 'marketing';

  /// canPlaces may change cities, zones and shift slots (perms "places.edit": owner and ops).
  bool get canPlaces => isOwner || role == 'ops';

  /// adminId is the signed-in admin's id (the theme workflow compares it with who submitted).
  String get adminId => asString(admin['id']);

  // ---- Shop mode: a shop designs its own page in the Studio ----

  /// shop is the signed-in shop (store_id, store_name, role); empty for the HyperLocall team.
  Map<String, dynamic> shop = <String, dynamic>{};

  /// places are the stores a shop sign-in may work in (to choose one).
  List<Map<String, dynamic>> places = <Map<String, dynamic>>[];

  /// isShop is true when a shop (not the HyperLocall team) is signed in.
  bool get isShop => api.app == 'partner';

  /// studio is the Studio's server address for whoever is signed in: the team's, or the shop's
  /// (which only reaches the shop's own pages and products).
  String get studio => isShop ? '/v1/partner/studio' : '/v1/admin/studio';

  /// shopId is the shop's store id (its pages' scope).
  String get shopId => asString(shop['store_id']);

  /// sendShopCode sends a sign-in code to a shop's phone number. The code comes from the HyperLocall
  /// Telegram bot; the bot link is opened in a new tab (the first time the shop taps "Share my
  /// number" there, then the code arrives in that chat).
  Future<void> sendShopCode(String phone) async {
    api.app = 'partner';
    final Map<String, dynamic> out = await api.post('/v1/auth/otp/send',
        body: <String, dynamic>{'phone': phone, 'app': 'partner', 'platform': api.web ? 'web' : defaultTargetPlatform.name}, signedIn: false);
    final String link = asString(out['telegram_link']);
    if (link.isNotEmpty && asString(out['channel']) == 'telegram') {
      await openExternal(link);
    }
  }

  /// signInShop checks the code and signs the shop in.
  Future<void> signInShop(String phone, String code) async {
    api.app = 'partner';
    final Map<String, dynamic> out = await api.post(
      '/v1/auth/otp/verify',
      body: <String, dynamic>{'phone': phone, 'app': 'partner', 'code': code, 'platform': api.web ? 'web' : defaultTargetPlatform.name},
      signedIn: false,
    );
    api.usePair(asMap(out['tokens']));
    Picks.current = Picks(api, shop: true);
    await _loadShop();
  }

  /// useStore works in store [storeId] (a shop with several stores picks one).
  Future<void> useStore(String storeId) async {
    final Map<String, dynamic> out = await api.post('/v1/partner/switch', body: <String, dynamic>{'store_id': storeId});
    api.usePair(asMap(out['tokens']));
    await _loadShop();
  }

  Future<void> _loadShop() async {
    final Map<String, dynamic> me = await api.get('/v1/partner/me');
    places = asMapList(me['places']).where((Map<String, dynamic> p) => asString(p['store_id']).isNotEmpty).toList();
    final String storeId = asString(asMap(me['current'])['store_id']);
    shop = places.firstWhere((Map<String, dynamic> p) => asString(p['store_id']) == storeId, orElse: () => <String, dynamic>{if (storeId.isNotEmpty) 'store_id': storeId});
    state = SessionState.signedIn;
    notifyListeners();
  }

  /// leaveShop signs the shop out and goes back to the team's sign-in.
  Future<void> leaveShop() async {
    await signOut();
    api.app = 'admin';
    shop = <String, dynamic>{};
    places = <Map<String, dynamic>>[];
    Picks.current = Picks(api);
  }

  /// start restores the session from the refresh cookie after a page load.
  Future<void> start() async {
    if (await api.refresh()) {
      await _loadMe();
      return;
    }
    state = SessionState.signedOut;
    notifyListeners();
  }

  /// signedInWith takes the token pair from a finished sign-in.
  Future<void> signedInWith(Map<String, dynamic> tokens) async {
    api.usePair(tokens);
    await _loadMe();
  }

  /// _loadMe reads the admin and the environment.
  Future<void> _loadMe() async {
    try {
      admin = asMap((await api.get('/v1/admin/me'))['admin']);
      production = asBool((await api.get('/v1/admin/platform-settings'))['production']);
      state = SessionState.signedIn;
    } on ApiError {
      api.forget();
      state = SessionState.signedOut;
    }
    notifyListeners();
  }

  /// signOut ends the session.
  Future<void> signOut() async {
    await api.signOut();
    admin = <String, dynamic>{};
    state = SessionState.signedOut;
    notifyListeners();
  }
}
