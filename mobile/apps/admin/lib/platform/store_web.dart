// The browser's local storage.

import 'package:web/web.dart' as web;

/// readStored returns the text saved under [key], or null.
String? readStored(String key) => web.window.localStorage.getItem(key);

/// writeStored saves [value] under [key] (quietly skipped when the browser is full).
void writeStored(String key, String value) {
  try {
    web.window.localStorage.setItem(key, value);
  } on Object {
    // Storage full or blocked: builds then last only for this visit.
  }
}

/// openStore has nothing to load in the browser.
Future<void> openStore() async {}

/// removeStored forgets [key].
void removeStored(String key) {
  try {
    web.window.localStorage.removeItem(key);
  } on Object {
    // Blocked storage: nothing was kept.
  }
}
