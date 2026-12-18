// HlMedia draws any server media (MediaView) in a box. A picture comes at the right size (the
// 320 px copy for small boxes, 1080 px for wide ones); a Lottie animation and a video play muted on
// a loop. So every picture the Studio sets (banners, tiles, tabs, store photos) can be a still, a
// small animation or a video. On low-end phones and with reduced motion the animation's or video's
// still fallback shows instead. A soft lavender box shows while loading, never a broken-image icon.

import 'package:flutter/material.dart';
import 'package:lottie/lottie.dart';
import 'package:video_player/video_player.dart';

import '../api/models.dart';
import '../motion/device_tier.dart';
import '../theme/hl_theme.dart';

/// HlMedia shows [media] filling its box.
class HlMedia extends StatelessWidget {
  /// Creates a picture.
  const HlMedia(this.media, {super.key, this.fit = BoxFit.cover, this.width, this.height, this.large = false, this.radius = 0, this.background});

  /// media is the server picture (null draws the placeholder).
  final MediaView? media;

  /// fit is how it fills the box.
  final BoxFit fit;

  /// width and height fix the box (null fills the parent).
  final double? width;

  /// height is the box height.
  final double? height;

  /// large picks the 1080 px copy.
  final bool large;

  /// radius rounds the corners.
  final double radius;

  /// background is the placeholder colour (default: the palette's recess).
  final Color? background;

  /// urlFor picks the copy for a box.
  static String urlFor(MediaView m, {bool large = false}) => (large ? m.sizes['1080'] : m.sizes['320']) ?? m.sizes['1080'] ?? m.url;

  @override
  Widget build(BuildContext context) {
    final Color bg = background ?? context.hl.colors.recess;
    MediaView? m = media;
    final bool moving = m != null && (m.kind == 'lottie' || m.kind == 'video');
    final bool canMove = context.hl.liveMotion && context.hl.tier != DeviceTier.low;
    if (moving && !canMove) {
      m = m.fallback;
    }
    if (m != null && m.kind == 'lottie' && m.url.isNotEmpty) {
      final Widget anim = Lottie.network(m.url, fit: fit, width: width, height: height, repeat: true,
          errorBuilder: (_, _, _) => m!.fallback == null ? ColoredBox(color: bg) : HlMedia(m.fallback, fit: fit, large: large, background: background));
      return _round(SizedBox(width: width, height: height, child: anim));
    }
    if (m != null && m.kind == 'video' && m.url.isNotEmpty) {
      return _round(SizedBox(width: width, height: height, child: _LoopVideo(media: m, fit: fit, background: bg)));
    }
    Widget child = m == null || m.url.isEmpty || m.kind == 'model'
        ? ColoredBox(color: bg)
        : Image.network(
            urlFor(m, large: large),
            fit: fit,
            width: width,
            height: height,
            gaplessPlayback: true,
            excludeFromSemantics: true,
            frameBuilder: (BuildContext context, Widget child, int? frame, bool sync) => sync
                ? child
                : AnimatedOpacity(opacity: frame == null ? 0 : 1, duration: const Duration(milliseconds: 220), child: child),
            errorBuilder: (_, _, _) => ColoredBox(color: bg),
          );
    child = SizedBox(width: width, height: height, child: DecoratedBox(decoration: BoxDecoration(color: bg), child: child));
    return _round(child);
  }

  Widget _round(Widget child) => radius > 0 ? ClipRRect(borderRadius: BorderRadius.circular(radius), child: child) : child;

  /// provider is the image provider for a media view (the add-to-cart flight), or null.
  static ImageProvider? provider(MediaView? m) => m == null || m.url.isEmpty ? null : NetworkImage(urlFor(m));
}

/// _LoopVideo plays a video muted on a loop, its still fallback (or the background) showing until
/// the first frame is ready.
class _LoopVideo extends StatefulWidget {
  const _LoopVideo({required this.media, required this.fit, required this.background});
  final MediaView media;
  final BoxFit fit;
  final Color background;

  @override
  State<_LoopVideo> createState() => _LoopVideoState();
}

class _LoopVideoState extends State<_LoopVideo> {
  late final VideoPlayerController _v = VideoPlayerController.networkUrl(Uri.parse(widget.media.url), videoPlayerOptions: VideoPlayerOptions(mixWithOthers: true));
  bool _ready = false;
  bool _failed = false;

  @override
  void initState() {
    super.initState();
    _v.initialize().then((_) async {
      await _v.setVolume(0);
      await _v.setLooping(true);
      await _v.play();
      if (mounted) {
        setState(() => _ready = true);
      }
    }).catchError((Object _) {
      if (mounted) {
        setState(() => _failed = true);
      }
    });
  }

  @override
  void dispose() {
    _v.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final Widget still = widget.media.fallback == null ? ColoredBox(color: widget.background) : HlMedia(widget.media.fallback, fit: widget.fit, large: true, background: widget.background);
    if (!_ready || _failed) {
      return still;
    }
    final Size s = _v.value.size;
    return ClipRect(
      child: FittedBox(
        fit: widget.fit,
        child: SizedBox(width: s.width <= 0 ? 16 : s.width, height: s.height <= 0 ? 9 : s.height, child: VideoPlayer(_v)),
      ),
    );
  }
}
