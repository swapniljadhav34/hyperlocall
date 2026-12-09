// Saves a downloaded file: in the browser it starts a normal download; elsewhere it reports that
// nothing was saved (tests pass their own saver).
export 'save_io.dart' if (dart.library.js_interop) 'save_web.dart';
