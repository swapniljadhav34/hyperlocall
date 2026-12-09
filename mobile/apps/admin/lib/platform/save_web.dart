import 'dart:js_interop';
import 'dart:typed_data';

import 'package:web/web.dart' as web;

/// saveFile hands [bytes] to the browser as a download named [filename].
Future<bool> saveFile(String filename, List<int> bytes, String mime) async {
  // blob is the file in browser memory; url points at it until revoked.
  final web.Blob blob = web.Blob(<JSUint8Array>[Uint8List.fromList(bytes).toJS].toJS, web.BlobPropertyBag(type: mime));
  final String url = web.URL.createObjectURL(blob);
  final web.HTMLAnchorElement a = web.HTMLAnchorElement()
    ..href = url
    ..download = filename;
  web.document.body?.append(a);
  a.click();
  a.remove();
  web.URL.revokeObjectURL(url);
  return true;
}
