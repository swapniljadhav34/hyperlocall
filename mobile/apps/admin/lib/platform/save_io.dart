/// saveFile cannot save outside the browser; it returns false.
Future<bool> saveFile(String filename, List<int> bytes, String mime) async => false;
