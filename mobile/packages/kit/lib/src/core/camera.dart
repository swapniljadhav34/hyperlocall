// Taking a proof photo with the phone camera (before/after a job, a weighed scale, a return). The
// photo is made smaller on the phone (1600 px, quality 80) so uploads are quick on mobile data. Only
// the camera is offered for proof — not the gallery — so the photo is taken now, at the job.

import 'package:image_picker/image_picker.dart';

/// TakenPhoto is a photo ready to upload.
class TakenPhoto {
  /// Creates a photo.
  const TakenPhoto({required this.bytes, required this.name});

  /// bytes are the JPEG bytes.
  final List<int> bytes;

  /// name is the file name the phone gave it.
  final String name;
}

/// PhotoTaker opens the camera; tests replace it with a fake.
abstract class PhotoTaker {
  /// take returns a photo, or null when the person cancels.
  Future<TakenPhoto?> take();
}

/// CameraPhotoTaker uses the phone camera.
class CameraPhotoTaker implements PhotoTaker {
  /// Creates the taker.
  CameraPhotoTaker();

  /// _picker is the platform camera plugin.
  final ImagePicker _picker = ImagePicker();

  @override
  Future<TakenPhoto?> take() async {
    final XFile? file = await _picker.pickImage(source: ImageSource.camera, maxWidth: 1600, maxHeight: 1600, imageQuality: 80);
    if (file == null) {
      return null;
    }
    return TakenPhoto(bytes: await file.readAsBytes(), name: file.name);
  }
}
