// Partner start: the splash decides between sign-in, Join (someone with no business yet), the
// onboarding checklist (a business without a live store, or not yet approved) and Today.

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter/widgets.dart';
import 'package:go_router/go_router.dart';
import 'package:hl_kit/hl_kit.dart';

import '../state.dart';
import '../ui.dart';

/// PartnerSplash shows the brand while it works out the first page.
class PartnerSplash extends ConsumerStatefulWidget {
  /// Creates the splash.
  const PartnerSplash({super.key});

  @override
  ConsumerState<PartnerSplash> createState() => _PartnerSplashState();
}

/// _PartnerSplashState decides where to go.
class _PartnerSplashState extends ConsumerState<PartnerSplash> {
  /// _next is the first page after the splash.
  String _next = '/today';

  /// _ready completes when the decision is made.
  late final Future<void> _ready = _decide();

  /// _decide checks sign-in, the business and whether the store is live.
  Future<void> _decide() async {
    if (!ref.read(servicesProvider).signedIn) {
      _next = '/signin';
      return;
    }
    try {
      Map<String, dynamic> me = await ref.read(meProvider.future);
      final List<Map<String, dynamic>> places = asMapList(me['places']);
      final List<Map<String, dynamic>> drafts = asMapList(me['drafts']);
      if (asString(me['partner_id']).isEmpty) {
        if (places.isEmpty && drafts.isEmpty) {
          _next = '/join';
          return;
        }
        // Signed in with no business in the token yet: open the first place they have.
        final Map<String, dynamic> first = places.isNotEmpty ? places.first : drafts.first;
        final Map<String, dynamic> out = await ref.read(apiProvider).post('/v1/partner/switch', body: <String, dynamic>{
          if (asString(first['store_id']).isNotEmpty) 'store_id': asString(first['store_id']) else 'partner_id': asString(first['partner_id']),
        });
        await adoptTokens(ref, out);
        me = await ref.read(meProvider.future);
      }
      final bool live = asString(me['store_id']).isNotEmpty && !<String>{'draft', 'rejected'}.contains(asString(me['partner_status']));
      final bool professional = asString(me['role']) == 'professional';
      _next = live || (professional && asString(me['partner_status']) == 'approved') ? '/today' : '/setup';
    } on ApiError catch (e) {
      // Offline: open Today with whatever is cached; signed out: sign in again.
      _next = e.status == 401 ? '/signin' : '/today';
    }
  }

  @override
  Widget build(BuildContext context) => AnimatedSplash(ready: _ready, onDone: () => context.go(_next));
}

/// PartnerSignIn is the shared OTP sign-in for store owners and staff.
class PartnerSignIn extends ConsumerWidget {
  /// Creates the page.
  const PartnerSignIn({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) => SignInScreen(
        services: ref.read(servicesProvider),
        headline: tr('Your shop.\nRun it from here.'),
        onSignedIn: (bool _) {
          refreshAll(ref);
          context.go('/');
        },
      );
}
