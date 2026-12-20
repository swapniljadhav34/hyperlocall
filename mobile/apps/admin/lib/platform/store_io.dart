// Device storage for the Studio phone app (shared preferences), read into memory once at start so
// reads stay instant. Without openStore (tests) it is memory only.

import 'package:shared_preferences/shared_preferences.dart';

final Map<String, String> _memory = <String, String>{};
SharedPreferences? _prefs;

/// openStore loads what this device kept (builds, unsaved work). Call it once before the app runs.
Future<void> openStore() async {
  final SharedPreferences p = await SharedPreferences.getInstance();
  for (final String k in p.getKeys()) {
    if (k.startsWith('studio.')) {
      final String? v = p.getString(k);
      if (v != null) {
        _memory[k] = v;
      }
    }
  }
  _prefs = p;
}

/// readStored returns the text saved under [key], or null.
String? readStored(String key) => _memory[key];

/// writeStored saves [value] under [key].
void writeStored(String key, String value) {
  _memory[key] = value;
  _prefs?.setString(key, value);
}

/// removeStored forgets [key].
void removeStored(String key) {
  _memory.remove(key);
  _prefs?.remove(key);
}
