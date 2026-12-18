// StartupFailedApp: shown in place of the real app when HlServices.start throws, so a start-up
// failure (for example a production build missing its server address, caught by HlConfig.checkSafe)
// is visible and diagnosable instead of leaving the native splash hanging forever with no error
// anywhere on screen.

import 'package:flutter/material.dart';
import 'package:fluentui_system_icons/fluentui_system_icons.dart';
import 'package:flutter/widget_previews.dart';

/// StartupFailedApp is the plain fallback screen run instead of the real app.
class StartupFailedApp extends StatelessWidget {
  /// Creates the fallback. [error] is shown as-is; this screen never reaches a server or a log.
  const StartupFailedApp({super.key, required this.error});

  /// error is what HlServices.start threw.
  final Object error;

  @override
  Widget build(BuildContext context) => MaterialApp(
        debugShowCheckedModeBanner: false,
        home: Scaffold(
          backgroundColor: Colors.white,
          body: SafeArea(
            child: Padding(
              padding: const EdgeInsets.all(24),
              child: Center(
                child: Column(
                  mainAxisSize: MainAxisSize.min,
                  children: <Widget>[
                    const Icon(FluentIcons.error_circle_24_regular, size: 48, color: Colors.black54),
                    const SizedBox(height: 16),
                    const Text('HyperLocall could not start.', style: TextStyle(fontSize: 18, fontWeight: FontWeight.w700)),
                    const SizedBox(height: 8),
                    Text('$error', textAlign: TextAlign.center, style: const TextStyle(color: Colors.black54)),
                  ],
                ),
              ),
            ),
          ),
        ),
      );
}

/// previewStartupFailedApp renders [StartupFailedApp] at phone size in the Widget Previewer.
@Preview(name: 'Startup Failed', group: 'Kit', size: Size(390, 844))
Widget previewStartupFailedApp() => const StartupFailedApp(
      error: 'StateError: Release builds must use an https API address.',
    );
