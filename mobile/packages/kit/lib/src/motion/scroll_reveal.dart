// Scroll reveal (design language, ref 25): a card rises 16 px, scales 0.96 → 1 and fades in as it
// enters the screen. Driven only by scroll position (never a timer), so it stops the moment the
// finger stops. Off in reduce motion and on low-tier phones (the card is simply shown).

import 'dart:math' as math;

import 'package:flutter/material.dart';

import '../theme/hl_theme.dart';

/// ScrollReveal reveals its child by scroll position.
class ScrollReveal extends StatefulWidget {
  /// Creates a reveal. [distance] is how far into the screen (in pixels) the reveal finishes.
  const ScrollReveal({super.key, required this.child, this.distance = 140});

  /// child is the card.
  final Widget child;

  /// distance is the travel over which the reveal completes.
  final double distance;

  @override
  State<ScrollReveal> createState() => _ScrollRevealState();
}

/// _ScrollRevealState listens to the scroll position.
class _ScrollRevealState extends State<ScrollReveal> {
  /// _position is the nearest scroll position, if inside a scrollable.
  ScrollPosition? _position;

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    final ScrollPosition? next = Scrollable.maybeOf(context)?.position;
    if (next != _position) {
      _position?.removeListener(_onScroll);
      _position = next;
      _position?.addListener(_onScroll);
    }
    // Measure once after the first layout, so a card that starts on screen shows correctly.
    WidgetsBinding.instance.addPostFrameCallback((_) => _onScroll());
  }

  @override
  void dispose() {
    _position?.removeListener(_onScroll);
    super.dispose();
  }

  /// _onScroll redraws when the card's place on screen changed.
  void _onScroll() {
    if (mounted) {
      setState(() {});
    }
  }

  /// _progress is 0 when the card's top is at the screen's bottom edge, 1 once it is [distance] in.
  double _progress() {
    final RenderObject? box = context.findRenderObject();
    if (box is! RenderBox || !box.hasSize || !box.attached) {
      return 0;
    }
    // top is the card's top in screen coordinates; screen is the screen height.
    final double top = box.localToGlobal(Offset.zero).dy;
    final double screen = MediaQuery.sizeOf(context).height;
    return ((screen - top) / widget.distance).clamp(0.0, 1.0);
  }

  @override
  Widget build(BuildContext context) {
    if (!context.hl.liveMotion || _position == null) {
      return widget.child;
    }
    // p eased so the motion settles softly.
    final double p = Curves.easeOutCubic.transform(_progress());
    return Opacity(
      opacity: math.max(0.0, p),
      child: Transform.translate(
        offset: Offset(0, 16 * (1 - p)),
        child: Transform.scale(scale: 0.96 + 0.04 * p, child: widget.child),
      ),
    );
  }
}
