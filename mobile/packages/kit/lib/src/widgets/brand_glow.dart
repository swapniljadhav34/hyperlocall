// The header glow: the owner's light palette (#8494FF, #C9BEFF, #FFDBFD) drawn as a soft light over
// the top-right corner of a header, behind its words. The words stay on the deep blue gradient,
// where white reads at 5.2:1 or more; the glow carries the 3-layer palette look of the reference.

import 'package:flutter/material.dart';

import '../sdui/product_card.dart' show HlBrand;

/// BrandGlow paints [glow] behind [child], fading from the top-right corner.
class BrandGlow extends StatelessWidget {
  /// Creates the glow.
  const BrandGlow({super.key, required this.child, this.glow = HlBrand.glow});

  /// child is the header's content (drawn over the glow).
  final Widget child;

  /// glow is the light's colours, strongest first ([] draws nothing).
  final List<Color> glow;

  @override
  Widget build(BuildContext context) => glow.isEmpty ? child : CustomPaint(painter: _GlowPainter(glow), child: child);
}

class _GlowPainter extends CustomPainter {
  _GlowPainter(this.glow);
  final List<Color> glow;

  @override
  void paint(Canvas canvas, Size size) {
    if (size.isEmpty) {
      return;
    }
    final Rect r = Offset.zero & size;
    final List<Color> c = <Color>[
      for (int i = 0; i < glow.length; i++) glow[i].withValues(alpha: 0.95 - i * 0.22),
      glow.last.withValues(alpha: 0),
    ];
    final List<double> stops = <double>[for (int i = 0; i < c.length; i++) i / (c.length - 1) * 0.95];
    canvas.drawRect(
      r,
      Paint()
        ..shader = RadialGradient(
          center: const Alignment(1.05, -0.9),
          radius: 0.75 * (size.width / size.height.clamp(1, double.infinity)).clamp(1.0, 2.6),
          colors: c,
          stops: stops,
        ).createShader(r),
    );
  }

  @override
  bool shouldRepaint(_GlowPainter old) => old.glow != glow;
}
