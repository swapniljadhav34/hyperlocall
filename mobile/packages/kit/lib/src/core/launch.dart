// Opening other apps: the UPI app chosen by the person (from the upi:// link — the phone's own
// chooser shows the installed UPI apps with their own icons; none are bundled), maps, the dialler
// for emergency numbers, and the browser for policies.

import 'package:url_launcher/url_launcher.dart';

/// openExternal opens [link] in the app that handles it. Returns false when nothing can open it.
Future<bool> openExternal(String link) async {
  // uri is the parsed link; anything unparseable is refused.
  final Uri? uri = Uri.tryParse(link);
  if (uri == null || !<String>{'upi', 'https', 'tel', 'geo', 'mailto'}.contains(uri.scheme)) {
    return false;
  }
  try {
    return await launchUrl(uri, mode: LaunchMode.externalApplication);
  } on Object {
    return false;
  }
}
