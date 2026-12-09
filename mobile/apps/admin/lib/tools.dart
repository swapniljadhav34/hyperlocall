// What the console's pages get from the browser: saving a download, choosing a file to upload, and
// whether previews animate. Tests pass recorders and turn animation off (a looping preview would
// never let a widget test settle).

import 'platform/picked.dart';

export 'platform/picked.dart';

/// FileSaver hands a downloaded file to the browser (tests pass a recorder).
typedef FileSaver = Future<bool> Function(String filename, List<int> bytes, String mime);

/// FilePicker asks the admin for one file of the [accept] types; null when cancelled.
typedef FilePicker = Future<PickedFile?> Function(List<String> accept);

/// ConsoleTools bundles the browser helpers every page may use.
class ConsoleTools {
  /// Creates the tools.
  const ConsoleTools({required this.saveFile, required this.pickFile, this.animate = true});

  /// saveFile saves CSV exports.
  final FileSaver saveFile;

  /// pickFile chooses animation and fallback files for theme slots.
  final FilePicker pickFile;

  /// animate plays previews and the Sentinel heartbeat (false shows their still frame).
  final bool animate;
}
