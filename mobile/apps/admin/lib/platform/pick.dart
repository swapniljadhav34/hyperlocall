// Picks a file from the computer: in the browser a normal file chooser; elsewhere nothing is picked
// (tests pass their own picker).
export 'pick_io.dart' if (dart.library.js_interop) 'pick_web.dart';
