// HyperLocall Pilot app: start-up. The cached theme shows at once; live data replaces the skeletons
// quietly. The app speaks English, Hindi or Marathi (picked on Me; the whole app rebuilds at once).

import 'package:flutter/material.dart';
import 'package:flutter_localizations/flutter_localizations.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:hl_kit/hl_kit.dart';

import 'l10n/pilot_texts.dart';
import 'router.dart';
import 'state.dart';

/// main starts the services and runs the app. A start-up failure (for example a production build
/// missing its server address) must never hang silently behind the native splash: it is shown.
Future<void> main() async {
  WidgetsFlutterBinding.ensureInitialized();
  try {
    final HlServices services = await HlServices.start(HlApp.pilot);
    runApp(ProviderScope(
      overrides: [servicesProvider.overrideWithValue(services)],
      child: PilotApp(services: services),
    ));
  } catch (e) {
    runApp(StartupFailedApp(error: e));
  }
}

/// PilotApp is the themed router app.
class PilotApp extends StatefulWidget {
  /// Creates the app. [start] lets tests open any page.
  const PilotApp({super.key, required this.services, this.start = '/'});

  /// services are the started services.
  final HlServices services;

  /// start is the first route.
  final String start;

  @override
  State<PilotApp> createState() => _PilotAppState();
}

/// _PilotAppState keeps one router for the app's life.
class _PilotAppState extends State<PilotApp> {
  /// _router is the route table.
  late final GoRouter _router = buildRouter(start: widget.start);

  @override
  void initState() {
    super.initState();
    widget.services.strings.register(pilotTexts);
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
          title: 'HyperLocall Pilot',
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
