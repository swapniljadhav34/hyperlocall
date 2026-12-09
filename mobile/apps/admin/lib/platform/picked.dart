/// PickedFile is a file the admin chose: its name and bytes (read in the browser, never uploaded
/// until the admin confirms).
class PickedFile {
  /// Creates a picked file.
  const PickedFile({required this.name, required this.bytes});

  /// name is the file's name on the computer (like "pay_success.json").
  final String name;

  /// bytes are the file's contents.
  final List<int> bytes;
}
