// Photos on a job: private photos the server shows only to the people on it (a professional's
// before and after photos, a scrap dealer's scale photos), read through the API rather than a public
// link; and taking a photo with the camera to attach to a request (scrap, a dispute, a claim).

import 'dart:typed_data';

import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:hl_kit/hl_kit.dart';

import '../state.dart';

/// photoTakerProvider opens the camera; tests replace it with a fake.
final Provider<PhotoTaker> photoTakerProvider = Provider<PhotoTaker>((Ref ref) => CameraPhotoTaker());

/// takeAndUploadPhoto takes a photo and uploads it as a private proof photo. It returns the photo's
/// id, or null when the person cancelled or the upload failed (they are told why).
Future<String?> takeAndUploadPhoto(BuildContext context, WidgetRef ref) async {
  final TakenPhoto? photo = await ref.read(photoTakerProvider).take();
  if (photo == null) {
    return null;
  }
  try {
    final Map<String, dynamic> media = await ref.read(apiProvider).uploadImage(photo.bytes, filename: photo.name, purpose: 'proof');
    final String id = asString(media['id']);
    return id.isEmpty ? null : id;
  } on ApiError catch (e) {
    if (context.mounted) {
      showHlToast(context, e.message, error: true);
    }
    return null;
  }
}

/// ApiPhoto shows one private photo read from [path] (with the sign-in), as a rounded square that
/// opens larger on tap. A photo that cannot be read shows a plain placeholder, never an error.
class ApiPhoto extends ConsumerStatefulWidget {
  /// Creates the photo.
  const ApiPhoto({super.key, required this.path, required this.label, this.size = 88});

  /// path is the API path that sends the photo's bytes.
  final String path;

  /// label is read by screen readers ("Scale photo for Iron").
  final String label;

  /// size is the square's side.
  final double size;

  @override
  ConsumerState<ApiPhoto> createState() => _ApiPhotoState();
}

/// _ApiPhotoState loads the bytes once.
class _ApiPhotoState extends ConsumerState<ApiPhoto> {
  /// _bytes is the request.
  late final Future<List<int>> _bytes = ref.read(apiProvider).getBytes(widget.path);

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    return FutureBuilder<List<int>>(
      future: _bytes,
      builder: (BuildContext c, AsyncSnapshot<List<int>> s) {
        final List<int>? data = s.data;
        final Widget inner = data == null || data.isEmpty
            ? Container(
                color: t.colors.surface,
                alignment: Alignment.center,
                child: s.connectionState == ConnectionState.done
                    ? Icon(FluentIcons.image_off_24_regular, color: t.colors.ink2)
                    : SkeletonBox(height: widget.size, width: widget.size),
              )
            : Image.memory(Uint8List.fromList(data), fit: BoxFit.cover, gaplessPlayback: true);
        return Semantics(
          label: widget.label,
          image: true,
          button: data != null,
          child: GestureDetector(
            onTap: data == null || data.isEmpty
                ? null
                : () => showHlSheet<void>(
                      context,
                      builder: (BuildContext sheet) => Padding(
                        padding: EdgeInsets.all(t.space.lg),
                        child: ClipRRect(
                          borderRadius: BorderRadius.circular(t.radius.md),
                          child: InteractiveViewer(child: Image.memory(Uint8List.fromList(data), fit: BoxFit.contain)),
                        ),
                      ),
                    ),
            child: ClipRRect(
              borderRadius: BorderRadius.circular(t.radius.md),
              child: SizedBox(width: widget.size, height: widget.size, child: inner),
            ),
          ),
        );
      },
    );
  }
}

/// PhotoAttachments lists photos attached to a request with a remove button each, and an "Add a
/// photo" button while fewer than [max] are attached.
class PhotoAttachments extends ConsumerWidget {
  /// Creates the list.
  const PhotoAttachments({super.key, required this.ids, required this.onChanged, this.max = 3, this.busy = false, this.onBusy});

  /// ids are the uploaded photos' ids.
  final List<String> ids;

  /// onChanged receives the new list.
  final ValueChanged<List<String>> onChanged;

  /// max is the most photos allowed.
  final int max;

  /// busy is true while a photo is uploading.
  final bool busy;

  /// onBusy is told when an upload starts and ends.
  final ValueChanged<bool>? onBusy;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final HlThemeData t = context.hl;
    return Wrap(spacing: t.space.sm, runSpacing: t.space.sm, crossAxisAlignment: WrapCrossAlignment.center, children: <Widget>[
      for (int i = 0; i < ids.length; i++)
        HlChip(
          label: tr('Photo {n}', {'n': i + 1}),
          icon: FluentIcons.dismiss_24_regular,
          selected: true,
          onTap: () => onChanged(<String>[...ids]..removeAt(i)),
        ),
      if (ids.length < max)
        SecondaryButton(
          key: const ValueKey<String>('add-photo'),
          label: busy ? tr('Uploading…') : tr('Add a photo'),
          icon: FluentIcons.camera_24_regular,
          compact: true,
          onPressed: busy
              ? null
              : () async {
                  onBusy?.call(true);
                  final String? id = await takeAndUploadPhoto(context, ref);
                  onBusy?.call(false);
                  if (id != null) {
                    onChanged(<String>[...ids, id]);
                  }
                },
        ),
    ]);
  }
}
