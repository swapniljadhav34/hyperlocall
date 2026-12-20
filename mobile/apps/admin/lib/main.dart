// HyperLocall admin console (Flutter Web): Master Service Switchboard and operations (S10), Theme
// Studio with every animation slot and the Sentinel AI Centre (S11).

import 'package:flutter/material.dart';
import 'package:flutter_web_plugins/url_strategy.dart';
import 'package:hl_kit/hl_kit.dart';

import 'api.dart';
import 'platform/pick.dart' as platform_pick;
import 'platform/save.dart' as platform_save;
import 'screens/sign_in.dart';
import 'session.dart';
import 'shell.dart';
import 'tools.dart';

export 'tools.dart' show ConsoleTools, FilePicker, FileSaver, PickedFile;

/// main starts the console and tries to restore the session from the refresh cookie.
void main() {
  // The console never uses the browser's address bar. The Studio's live phone runs the customer
  // app inside the console, and two apps writing one address bar make the phone's pages repeat
  // and crash ("GlobalKey was used multiple times").
  setUrlStrategy(null);
  final Session session = Session(AdminApi.fromEnvironment());
  runApp(AdminApp(session: session, saveFile: platform_save.saveFile, pickFile: platform_pick.pickFile));
  session.start();
}

/// AdminApp is the console's root.
class AdminApp extends StatelessWidget {
  /// Creates the console for [session].
  const AdminApp({super.key, required this.session, required this.saveFile, this.pickFile = platform_pick.pickFile, this.animate = true});

  /// session is who is signed in.
  final Session session;

  /// saveFile saves CSV exports.
  final FileSaver saveFile;

  /// pickFile chooses files to upload (theme animations and their fallback images).
  final FilePicker pickFile;

  /// animate plays previews (tests turn it off so they can settle).
  final bool animate;

  @override
  Widget build(BuildContext context) {
    // theme is the built-in token pack in Day mode (the console has no theme switch of its own).
    final HlThemeData theme = HlThemeData(tokens: builtInTokens, isNight: false, tier: DeviceTier.high, reduceMotion: false);
    final ConsoleTools tools = ConsoleTools(saveFile: saveFile, pickFile: pickFile, animate: animate);
    return MaterialApp(
      title: 'HyperLocall Console',
      debugShowCheckedModeBanner: false,
      theme: theme.material(),
      builder: (BuildContext context, Widget? child) => HlTheme(data: theme, child: child ?? const SizedBox.shrink()),
      home: ListenableBuilder(
        listenable: session,
        builder: (BuildContext context, Widget? _) {
          switch (session.state) {
            case SessionState.starting:
              return const Scaffold(body: Center(child: CircularProgressIndicator()));
            case SessionState.signedOut:
              return SignInPage(session: session);
            case SessionState.signedIn:
              return AdminShell(session: session, tools: tools);
          }
        },
      ),
    );
  }
}
