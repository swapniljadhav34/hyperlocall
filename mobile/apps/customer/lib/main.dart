// HyperLocall customer app: start-up. The cached theme and start call show at once; live data
// replaces them quietly (CLAUDE.md section 6).

import 'package:flutter/material.dart';
import 'package:flutter_localizations/flutter_localizations.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:hl_kit/hl_kit.dart';

import 'l10n/customer_texts.dart';
import 'router.dart';
import 'state.dart';
import 'ui/sdui_scope.dart';

/// main starts the services and runs the app. A start-up failure (for example a production build
/// missing its server address) must never hang silently behind the native splash: it is shown.
Future<void> main() async {
  WidgetsFlutterBinding.ensureInitialized();
  try {
    final HlServices services = await HlServices.start(HlApp.customer);
    // Telemetry: this install's own random id (the same one referral and waitlist use).
    String? device = await services.cache.read('install.id');
    if (device == null || device.isEmpty) {
      device = newId();
      await services.cache.write('install.id', device);
    }
    Telemetry.instance
      ..start(api: services.api, device: device, build: services.config.appVersion)
      ..catchCrashes();
    runApp(
      ProviderScope(
        overrides: [servicesProvider.overrideWithValue(services)],
        child: CustomerApp(services: services),
      ),
    );
  } catch (e) {
    runApp(StartupFailedApp(error: e));
  }
}

/// CustomerApp is the themed router app.
class CustomerApp extends StatefulWidget {
  /// Creates the app. [start] lets tests open any route.
  const CustomerApp({super.key, required this.services, this.start = '/'});

  /// services are the started services.
  final HlServices services;

  /// start is the first route.
  final String start;

  @override
  State<CustomerApp> createState() => _CustomerAppState();
}

/// _CustomerAppState keeps one router for the app's life.
class _CustomerAppState extends State<CustomerApp> {
  /// _router is the route table.
  late final GoRouter _router = buildRouter(start: widget.start);

  @override
  void initState() {
    super.initState();
    widget.services.strings.register(customerTexts);
  }

  @override
  Widget build(BuildContext context) {
    return LanguageRebuilder(
      strings: widget.services.strings,
      builder: (BuildContext context, HlLang lang) => ThemeHost(
        engine: widget.services.theme,
        tier: widget.services.tier,
        builder: (BuildContext context, HlThemeData day, HlThemeData night, ThemeMode mode) => MaterialApp.router(
          title: 'HyperLocall',
          debugShowCheckedModeBanner: false,
          theme: day.material(),
          darkTheme: night.material(),
          // Light only, like quick-commerce apps: the brand stages (tracking, sign-in) carry their own dark colours.
          themeMode: ThemeMode.light,
          routerConfig: _router,
          locale: lang.locale,
          supportedLocales: <Locale>[for (final HlLang l in HlLang.values) l.locale],
          localizationsDelegates: GlobalMaterialLocalizations.delegates,
          builder: (BuildContext c, Widget? child) => HlThemeSwitch(
            day: day,
            night: night,
            child: AddToCartFxHost(child: SduiScope(child: _CallRinger(services: widget.services, child: child ?? const SizedBox.shrink()))),
          ),
        ),
      ),
    );
  }
}

/// _CallRinger rings in-app calls from the rider or the store (channel `user:<id>`) over any
/// page. After a cold start only the refresh token is kept, so it renews access once to learn who
/// is signed in.
class _CallRinger extends StatefulWidget {
  /// Creates the ringer.
  const _CallRinger({required this.services, required this.child});

  /// services give the API, the live stream and the sign-in.
  final HlServices services;

  /// child is the app.
  final Widget child;

  @override
  State<_CallRinger> createState() => _CallRingerState();
}

/// _CallRingerState learns the signed-in id once.
class _CallRingerState extends State<_CallRinger> {
  @override
  void initState() {
    super.initState();
    final HlServices s = widget.services;
    s.push.onForeground = (String title, String body) {
      final BuildContext? c = rootKey.currentContext;
      if (c != null) {
        showHlToast(c, body.isEmpty ? title : '$title: $body');
      }
    };
    s.push.onTap = (Map<String, String> data) => rootKey.currentState?.context.go('/notifications');
    if (s.signedIn && asString(s.tokens.principal['id']).isEmpty) {
      s.ensureAccess().then((_) {
        if (mounted) {
          setState(() {});
        }
      }, onError: (Object _) {});
    }
  }

  @override
  Widget build(BuildContext context) => ListenableBuilder(
    listenable: widget.services,
    builder: (BuildContext context, Widget? child) {
      final String id = asString(widget.services.tokens.principal['id']);
      return IncomingCallListener(
        api: widget.services.api,
        watch: widget.services.stream.watch,
        channel: widget.services.signedIn && id.isNotEmpty ? 'user:$id' : null,
        me: 'customer',
        navigatorKey: rootKey,
        child: child!,
      );
    },
    child: widget.child,
  );
}
