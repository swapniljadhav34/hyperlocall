import 'dart:async';
import 'dart:js_interop';

import 'package:web/web.dart' as web;

import 'picked.dart';

/// pickFile opens the browser's file chooser for [accept] (like ".json" or "image/png") and reads
/// the chosen file. Returns null when the admin cancels.
Future<PickedFile?> pickFile(List<String> accept) async {
  final Completer<PickedFile?> done = Completer<PickedFile?>();
  final web.HTMLInputElement input = web.HTMLInputElement()
    ..type = 'file'
    ..accept = accept.join(',');
  input.onchange = (web.Event _) {
    final web.File? file = input.files?.item(0);
    if (file == null) {
      done.complete(null);
      return;
    }
    file.arrayBuffer().toDart.then((JSArrayBuffer buf) {
      done.complete(PickedFile(name: file.name, bytes: buf.toDart.asUint8List()));
    }, onError: (Object _) => done.complete(null));
  }.toJS;
  // A cancelled chooser fires "cancel" in current browsers; the input is simply dropped otherwise.
  input.oncancel = (web.Event _) {
    if (!done.isCompleted) {
      done.complete(null);
    }
  }.toJS;
  input.click();
  return done.future;
}
