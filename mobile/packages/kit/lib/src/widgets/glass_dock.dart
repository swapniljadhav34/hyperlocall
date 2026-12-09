// The floating liquid-glass bottom dock (refs NAVBAR, TILES, CHECKOUT): a frosted pill floating
// above the content; a dark blob slides to the tapped tab and stretches on the way (its leading
// edge moves first, its trailing edge follows). Tabs can appear and leave (the Basket tab slides
// in with a bounce when the basket has items). Real blur only on high-tier phones; others get a
// translucent solid colour with the same blob motion; reduce motion makes the blob jump with a fade.

import 'dart:ui' as ui;

import 'package:flutter/material.dart';

import '../motion/pressable.dart';
import '../theme/hl_theme.dart';

/// DockItem is one tab of the dock.
class DockItem {
  /// Creates a tab.
  const DockItem({required this.id, required this.icon, required this.activeIcon, required this.label, this.badge});

  /// id identifies the tab (stable across rebuilds).
  final String id;

  /// icon is shown when not selected.
  final IconData icon;

  /// activeIcon is shown when selected.
  final IconData activeIcon;

  /// label is the tab's name (also read by screen readers).
  final String label;

  /// badge is an optional count (basket items).
  final int? badge;
}

/// GlassDock draws the dock. Place it at the bottom of a Stack over the page.
class GlassDock extends StatefulWidget {
  /// Creates a dock.
  const GlassDock({super.key, required this.items, required this.selectedId, required this.onSelected});

  /// items are the visible tabs, in order.
  final List<DockItem> items;

  /// selectedId is the current tab.
  final String selectedId;

  /// onSelected receives the tapped tab's id.
  final ValueChanged<String> onSelected;

  @override
  State<GlassDock> createState() => _GlassDockState();
}

/// _GlassDockState animates the blob between tabs.
class _GlassDockState extends State<GlassDock> with SingleTickerProviderStateMixin {
  /// _blob runs one move of the blob.
  late final AnimationController _blob = AnimationController(vsync: this, duration: const Duration(milliseconds: 420));

  /// _from and _to are the blob's start and end positions as fractions of the dock (0–1 centres).
  double _from = 0, _to = 0;

  /// _slot is one tab's width as a fraction of the dock.
  double _slot = 0.2;

  @override
  void initState() {
    super.initState();
    _to = _from = _centre(widget.items, widget.selectedId);
    _slot = 1 / widget.items.length.clamp(1, 10);
    _blob.value = 1;
  }

  /// _centre is the centre of the tab [id] as a fraction of the dock width.
  double _centre(List<DockItem> items, String id) {
    final int index = items.indexWhere((DockItem i) => i.id == id).clamp(0, items.length - 1);
    return (index + 0.5) / items.length;
  }

  @override
  void didUpdateWidget(GlassDock old) {
    super.didUpdateWidget(old);
    final double next = _centre(widget.items, widget.selectedId);
    final double nextSlot = 1 / widget.items.length.clamp(1, 10);
    if (next != _to || nextSlot != _slot) {
      // current is where the blob is drawn right now (so a quick second tap continues smoothly).
      final double current = _lerpCentre();
      _from = current;
      _to = next;
      _slot = nextSlot;
      _blob
        ..duration = context.hl.motion.part * 1.3
        ..forward(from: 0);
    }
  }

  /// _lerpCentre is the blob's centre at the current animation value.
  double _lerpCentre() => _from + (_to - _from) * Curves.easeInOutCubic.transform(_blob.value);

  @override
  void dispose() {
    _blob.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final double radius = t.radius.pill;
    // panel is the dock body without blur.
    final Widget panel = Container(
      height: t.space.dockHeight,
      decoration: BoxDecoration(
        color: t.glassBlur ? t.colors.glass : t.colors.glassSolid,
        borderRadius: BorderRadius.circular(radius),
        border: Border.all(color: t.colors.surface.withValues(alpha: t.isNight ? 0.08 : 0.7), width: 1),
        boxShadow: <BoxShadow>[BoxShadow(color: t.colors.shadow.withValues(alpha: t.isNight ? 0.6 : 0.16), blurRadius: 30, offset: const Offset(0, 12))],
      ),
      child: LayoutBuilder(builder: (BuildContext context, BoxConstraints c) {
        final double width = c.maxWidth;
        return Stack(children: <Widget>[
          // The blob: leading edge leads, trailing edge follows, so it stretches mid-move.
          AnimatedBuilder(
            animation: _blob,
            builder: (BuildContext context, _) {
              final double v = _blob.value;
              final bool right = _to >= _from;
              // lead and trail are the two edges' progress; reduce motion moves both at once.
              final double lead = t.motion.reduced ? 1 : Curves.easeOutCubic.transform((v / 0.75).clamp(0.0, 1.0));
              final double trail = t.motion.reduced ? 1 : Curves.easeInOutCubic.transform(((v - 0.2) / 0.8).clamp(0.0, 1.0));
              final double half = _slot / 2 * 0.86;
              final double fromL = _from - half, fromR = _from + half, toL = _to - half, toR = _to + half;
              final double left = right ? fromL + (toL - fromL) * trail : fromL + (toL - fromL) * lead;
              final double rightEdge = right ? fromR + (toR - fromR) * lead : fromR + (toR - fromR) * trail;
              return Positioned(
                left: left * width,
                width: (rightEdge - left) * width,
                top: 8,
                bottom: 8,
                child: Opacity(
                  opacity: t.motion.reduced ? v.clamp(0.4, 1.0) : 1,
                  child: DecoratedBox(
                    decoration: BoxDecoration(
                      color: t.colors.ink,
                      borderRadius: BorderRadius.circular(radius),
                    ),
                  ),
                ),
              );
            },
          ),
          Row(
            children: <Widget>[
              for (final DockItem item in widget.items)
                Expanded(
                  child: _DockButton(
                    key: ValueKey<String>(item.id),
                    item: item,
                    selected: item.id == widget.selectedId,
                    onTap: () => widget.onSelected(item.id),
                  ),
                ),
            ],
          ),
        ]);
      }),
    );
    return Padding(
      padding: EdgeInsets.fromLTRB(t.space.lg, 0, t.space.lg, t.space.md + MediaQuery.paddingOf(context).bottom),
      child: ClipRRect(
        borderRadius: BorderRadius.circular(radius),
        child: t.glassBlur ? BackdropFilter(filter: ui.ImageFilter.blur(sigmaX: 22, sigmaY: 22), child: panel) : panel,
      ),
    );
  }
}

/// _DockButton is one tab: icon (white on the blob when selected) and a small label.
class _DockButton extends StatelessWidget {
  /// Creates a tab button.
  const _DockButton({super.key, required this.item, required this.selected, required this.onTap});

  /// item is the tab.
  final DockItem item;

  /// selected is true for the current tab.
  final bool selected;

  /// onTap selects it.
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final Color colour = selected ? t.colors.canvas : t.colors.ink2;
    // The tab pops in with a bounce the first time it appears (the Basket tab).
    return TweenAnimationBuilder<double>(
      tween: Tween<double>(begin: 0.4, end: 1),
      duration: t.motion.part,
      curve: t.motion.reduced ? Curves.easeOut : Curves.elasticOut,
      builder: (BuildContext context, double scale, Widget? child) => Transform.scale(scale: scale, child: child),
      child: Pressable(
        onTap: onTap,
        semanticLabel: item.label,
        child: Semantics(
          selected: selected,
          child: SizedBox(
            height: t.space.dockHeight,
            child: Column(
              mainAxisAlignment: MainAxisAlignment.center,
              children: <Widget>[
                Stack(clipBehavior: Clip.none, children: <Widget>[
                  AnimatedSwitcher(
                    duration: t.motion.small,
                    child: Icon(selected ? item.activeIcon : item.icon, key: ValueKey<bool>(selected), color: colour, size: 23),
                  ),
                  if (item.badge != null && item.badge! > 0)
                    Positioned(
                      right: -9,
                      top: -6,
                      child: TweenAnimationBuilder<double>(
                        key: ValueKey<int>(item.badge!),
                        tween: Tween<double>(begin: 1.5, end: 1),
                        duration: t.motion.small,
                        curve: t.motion.emphasised,
                        builder: (BuildContext context, double s, Widget? child) => Transform.scale(scale: s, child: child),
                        child: Container(
                          padding: const EdgeInsets.symmetric(horizontal: 5, vertical: 1),
                          decoration: BoxDecoration(color: t.colors.accent, borderRadius: BorderRadius.circular(t.radius.pill)),
                          child: Text('${item.badge}', style: t.type.caption.copyWith(color: t.colors.onAccent, fontWeight: FontWeight.w800, fontSize: 10)),
                        ),
                      ),
                    ),
                ]),
                const SizedBox(height: 3),
                Text(item.label,
                    maxLines: 1,
                    overflow: TextOverflow.fade,
                    style: t.type.caption.copyWith(color: colour, fontSize: 10.5, fontWeight: selected ? FontWeight.w800 : FontWeight.w600)),
              ],
            ),
          ),
        ),
      ),
    );
  }
}
