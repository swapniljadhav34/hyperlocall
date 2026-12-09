// Who is signed in to the console and what they may do. Roles come from the server
// (auth.Role*); the server still checks every action, the console only hides what would be refused.

import 'package:flutter/foundation.dart';

import 'api.dart';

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

  /// adminId is the signed-in admin's id (the theme workflow compares it with who submitted).
  String get adminId => asString(admin['id']);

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
