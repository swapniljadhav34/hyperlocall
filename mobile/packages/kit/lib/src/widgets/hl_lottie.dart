// HlLottie shows an app moment ("cust.basket.empty", "pilot.offer.incoming") as the HyperLocall
// mascot: the exact pose for the moment (poseForMoment) with code motion. The name is kept from the
// old animation catalogue so screens did not have to change; there are no bundled Lottie files or
// drawn placeholders any more. Reduce motion and low-tier phones show the still pose. The pose is
// decorative unless a semanticLabel is given (status text is always shown next to it).

import 'package:flutter/widgets.dart';

import '../mascot/mascot_view.dart';
import '../mascot/poses.dart';

/// HlLottie shows the mascot pose for one app moment.
class HlLottie extends StatelessWidget {
  /// Creates the view. [progress] holds the pose still (it was used by drag-driven moments).
  const HlLottie({super.key, required this.catalogueKey, this.size = 120, this.progress, this.semanticLabel});

  /// catalogueKey names the moment (see poseForMoment).
  final String catalogueKey;

  /// size is the square size.
  final double size;

  /// progress, when set, shows the still pose.
  final double? progress;

  /// semanticLabel, when set, is read aloud (otherwise the pose is decorative).
  final String? semanticLabel;

  @override
  Widget build(BuildContext context) {
    final bool waits = catalogueKey.contains('waiting') ||
        catalogueKey.contains('processing') ||
        catalogueKey.contains('loading') ||
        catalogueKey.contains('searching') ||
        catalogueKey == 'loader';
    return MascotView(
      pose: poseForMoment(catalogueKey),
      size: size,
      motion: progress == null ? MascotMotion.float : MascotMotion.still,
      semanticLabel: semanticLabel,
      loop: waits,
    );
  }
}
