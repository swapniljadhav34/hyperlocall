// Saving server files to the phone's Files: tax invoices (PDF) and the DPDP data download (ZIP).
// The phone's own "Save as" dialog is used, so the person picks where the file goes and no storage
// permission is needed.

import 'dart:typed_data';

import 'package:file_picker/file_picker.dart';
import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:hl_kit/hl_kit.dart';

import '../state.dart';

/// FileSaver writes bytes to a file the person chooses; tests replace it with a fake.
abstract class FileSaver {
  /// save asks where to save [bytes] as [name] and returns true when it was saved (false if the
  /// person cancelled).
  Future<bool> save({required String name, required String mimeType, required List<int> bytes});
}

/// DeviceFileSaver uses the phone's own "Save as" dialog.
class DeviceFileSaver implements FileSaver {
  /// Creates the saver.
  const DeviceFileSaver();

  @override
  Future<bool> save({required String name, required String mimeType, required List<int> bytes}) async {
    final Uri? saved = await FilePicker.saveFile(fileName: name, bytes: Uint8List.fromList(bytes), mimeType: mimeType);
    return saved != null;
  }
}

/// fileSaverProvider gives the saver (tests override it).
final Provider<FileSaver> fileSaverProvider = Provider<FileSaver>((Ref ref) => const DeviceFileSaver());

/// downloadToFiles fetches [path] from the server and saves it as [name], telling the person how it
/// went. Returns true when the file was saved.
Future<bool> downloadToFiles(BuildContext context, WidgetRef ref, {required String path, required String name, required String mimeType}) async {
  try {
    final List<int> bytes = await ref.read(apiProvider).getBytes(path);
    final bool saved = await ref.read(fileSaverProvider).save(name: name, mimeType: mimeType, bytes: bytes);
    if (context.mounted && saved) {
      showHlToast(context, tr('Saved {name} to your files.', {'name': name}));
    }
    return saved;
  } on ApiError catch (e) {
    if (context.mounted) {
      showHlToast(context, e.message, error: true);
    }
  } on Exception {
    if (context.mounted) {
      showHlToast(context, tr('The file could not be saved. Please try again.'), error: true);
    }
  }
  return false;
}

/// safeFileName keeps letters, digits, dashes and dots (invoice numbers may carry slashes).
String safeFileName(String raw) => raw.replaceAll(RegExp(r'[^A-Za-z0-9._-]+'), '-');
