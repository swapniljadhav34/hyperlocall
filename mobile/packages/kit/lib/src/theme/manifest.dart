// Checking a downloaded theme manifest. The server's hash (server/internal/themes manifest()) is
// sha256 of "id|version|<tokens JSON exactly as sent>|" followed by "slot=url;" for each file in a
// fixed slot order. The app recomputes it over the exact bytes it received, so a pack changed or cut
// short on the way is refused and the last good pack (or the built-in one) stays.

import 'dart:convert';

import 'package:crypto/crypto.dart';

import '../api/api_client.dart';

/// assetSlotOrder is the server's slot order for the hash (themes.assetSlots).
const List<String> assetSlotOrder = <String>[
  'splash',
  'loader',
  'close_signout',
  'close_shift',
  'close_day',
  'celebration',
  'background_day',
  'background_night',
];

/// rawJsonValue returns the exact text of the value under [key] inside the object found by
/// following [path] (object keys) from the top of [json]. It reads the text as written, without
/// re-encoding, so the hash covers the same bytes the server hashed. Returns null when not found.
String? rawJsonValue(String json, List<String> path, String key) {
  // wanted is the full key path to the value.
  final List<String> wanted = <String>[...path, key];
  // stack holds the key path of the object we are inside.
  final List<String?> stack = <String?>[];
  // pendingKey is the last key read in the current object (awaiting its value).
  String? pendingKey;
  int i = 0;
  // readString reads a JSON string starting at the quote at [start] and returns its end (exclusive).
  int readString(int start) {
    int j = start + 1;
    while (j < json.length) {
      final String ch = json[j];
      if (ch == r'\') {
        j += 2;
        continue;
      }
      if (ch == '"') {
        return j + 1;
      }
      j++;
    }
    return json.length;
  }

  // skipValue returns where the value starting at [start] ends (exclusive).
  int skipValue(int start) {
    final String ch = json[start];
    if (ch == '"') {
      return readString(start);
    }
    if (ch == '{' || ch == '[') {
      int depth = 0;
      int j = start;
      while (j < json.length) {
        final String c = json[j];
        if (c == '"') {
          j = readString(j);
          continue;
        }
        if (c == '{' || c == '[') {
          depth++;
        } else if (c == '}' || c == ']') {
          depth--;
          if (depth == 0) {
            return j + 1;
          }
        }
        j++;
      }
      return json.length;
    }
    int j = start;
    while (j < json.length && !',}] \n\r\t'.contains(json[j])) {
      j++;
    }
    return j;
  }

  // expectingKey is true when the next string in an object is a key.
  bool expectingKey = false;
  while (i < json.length) {
    final String ch = json[i];
    if (ch == '{') {
      stack.add(pendingKey);
      pendingKey = null;
      expectingKey = true;
      i++;
      continue;
    }
    if (ch == '}') {
      if (stack.isNotEmpty) {
        stack.removeLast();
      }
      expectingKey = false;
      i++;
      continue;
    }
    if (ch == ',') {
      expectingKey = true;
      i++;
      continue;
    }
    if (ch == '"' && expectingKey) {
      final int end = readString(i);
      pendingKey = jsonDecode(json.substring(i, end)) as String;
      expectingKey = false;
      i = end;
      continue;
    }
    if (ch == ':') {
      i++;
      while (i < json.length && ' \n\r\t'.contains(json[i])) {
        i++;
      }
      // here is the key path of the value that starts now.
      final List<String> here = <String>[...stack.skip(1).whereType<String>(), ?pendingKey];
      if (here.length == wanted.length && _same(here, wanted)) {
        return json.substring(i, skipValue(i));
      }
      if (json[i] == '{') {
        continue; // step inside: the '{' branch records pendingKey on the stack
      }
      i = skipValue(i);
      continue;
    }
    i++;
  }
  return null;
}

/// _same compares two key paths.
bool _same(List<String> a, List<String> b) {
  for (int i = 0; i < a.length; i++) {
    if (a[i] != b[i]) {
      return false;
    }
  }
  return true;
}

/// manifestHashOk checks a manifest answer ({"theme":{...}}) against its own hash.
bool manifestHashOk(String body) {
  try {
    final Map<String, dynamic> theme = asMap(asMap(jsonDecode(body))['theme']);
    // tokensRaw is the tokens exactly as the server wrote them.
    final String? tokensRaw = rawJsonValue(body, <String>['theme'], 'tokens');
    if (tokensRaw == null) {
      return false;
    }
    final StringBuffer text = StringBuffer('${asString(theme['id'])}|${asInt(theme['version'])}|$tokensRaw|');
    final Map<String, dynamic> assets = asMap(theme['assets']);
    for (final String slot in assetSlotOrder) {
      final Map<String, dynamic> view = asMap(assets[slot]);
      if (view.isNotEmpty) {
        text.write('$slot=${asString(view['url'])};');
      }
    }
    return sha256.convert(utf8.encode(text.toString())).toString() == asString(theme['hash']);
  } on Object {
    return false;
  }
}
