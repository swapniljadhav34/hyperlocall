// HyperLocall Partner app: start-up. The cached theme shows at once; the store's live data replaces
// the skeletons quietly.

import 'package:flutter/material.dart';
import 'package:flutter_localizations/flutter_localizations.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:hl_kit/hl_kit.dart';

import 'l10n/partner_texts.dart';
import 'router.dart';
import 'state.dart';

/// main starts the services and runs the app. A start-up failure (for example a production build
/// missing its server address) must never hang silently behind the native splash: it is shown.
Future<void> main() async {
  WidgetsFlutterBinding.ensureInitialized();
  try {
    final HlServices services = await HlServices.start(HlApp.partner);
    runApp(ProviderScope(
      overrides: [servicesProvider.overrideWithValue(services)],
      child: PartnerApp(services: services),
    ));
  } catch (e) {
    runApp(StartupFailedApp(error: e));
  }
}

/// PartnerApp is the themed router app.
class PartnerApp extends StatefulWidget {
  /// Creates the app. [start] lets tests open any page.
  const PartnerApp({super.key, required this.services, this.start = '/'});

  /// services are the started services.
  final HlServices services;

  /// start is the first route.
  final String start;

  @override
  State<PartnerApp> createState() => _PartnerAppState();
}

/// _PartnerAppState keeps one router for the app's life.
class _PartnerAppState extends State<PartnerApp> {
  /// _router is the route table.
  late final GoRouter _router = buildRouter(start: widget.start);

  @override
  void initState() {
    super.initState();
    widget.services.strings.register(partnerTexts);
    widget.services.push.onForeground = (String title, String body) {
      final BuildContext? c = rootKey.currentContext;
      if (c != null) {
        showHlToast(c, body.isEmpty ? title : '$title: $body');
      }
    };
  }

  @override
  Widget build(BuildContext context) {
    return LanguageRebuilder(
      strings: widget.services.strings,
      builder: (BuildContext context, HlLang lang) => ThemeHost(
        engine: widget.services.theme,
        tier: widget.services.tier,
        builder: (BuildContext context, HlThemeData day, HlThemeData night, ThemeMode mode) => MaterialApp.router(
          title: 'HyperLocall Partner',
          debugShowCheckedModeBanner: false,
          theme: day.material(),
          darkTheme: night.material(),
          themeMode: mode,
          routerConfig: _router,
          locale: lang.locale,
          supportedLocales: <Locale>[for (final HlLang l in HlLang.values) l.locale],
          localizationsDelegates: GlobalMaterialLocalizations.delegates,
          builder: (BuildContext c, Widget? child) => HlThemeSwitch(day: day, night: night, child: child ?? const SizedBox.shrink()),
        ),
      ),
    );
  }
}
