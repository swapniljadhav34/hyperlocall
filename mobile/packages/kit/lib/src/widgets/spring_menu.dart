// Spring menu: a small menu that grows out of the button that opened it.
//
// The panel springs open from the button's corner and its items arrive one after another. A
// highlight pill slides under the finger as it moves over the items (with a light selection
// click), so a person can press, slide to an item and lift to choose it, or simply tap. Tapping
// outside closes it. In reduce motion and on low-tier phones it simply fades in.

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

import '../theme/hl_theme.dart';
import '../i18n/strings.dart';

/// springMenuWidth is the menu's width.
const double springMenuWidth = 236;

/// springMenuItemHeight is the height of one item.
const double springMenuItemHeight = 52;

/// springMenuPadding is the space around the items inside the panel.
const double springMenuPadding = 6;

/// SpringMenuItem is one choice in a spring menu.
class SpringMenuItem<T> {
  /// Creates an item.
  const SpringMenuItem({required this.value, required this.label, this.icon, this.danger = false});

  /// value is returned when the item is chosen.
  final T value;

  /// label is the item's words.
  final String label;

  /// icon is an optional symbol before the words.
  final IconData? icon;

  /// danger draws the item in the danger colour (for example "Cancel order").
  final bool danger;
}

/// menuIndexAt returns which item a finger at [y] is over, measured from the top of the first item,
/// or null when it is above or below the items (pure, so it can be tested).
int? menuIndexAt(double y, int count) {
  if (y < 0) {
    return null;
  }
  final int index = y ~/ springMenuItemHeight;
  return index < count ? index : null;
}

/// showSpringMenu opens a menu next to the widget of [anchorContext] and returns the chosen value,
/// or null when it is closed without a choice.
Future<T?> showSpringMenu<T>(BuildContext anchorContext, {required List<SpringMenuItem<T>> items}) {
  final HlThemeData t = anchorContext.hl;
  final RenderBox? box = anchorContext.findRenderObject() as RenderBox?;
  final Rect anchor = box == null || !box.hasSize ? Rect.zero : box.localToGlobal(Offset.zero) & box.size;
  return showGeneralDialog<T>(
    context: anchorContext,
    barrierDismissible: true,
    barrierLabel: tr('Close menu'),
    barrierColor: t.colors.ink.withValues(alpha: 0.10),
    transitionDuration: t.motion.reduced ? const Duration(milliseconds: 150) : const Duration(milliseconds: 380),
    pageBuilder: (BuildContext c, Animation<double> a, Animation<double> b) => const SizedBox.shrink(),
    // The menu's route sits above the page, so it carries the page's theme with it.
    transitionBuilder: (BuildContext c, Animation<double> open, Animation<double> b, Widget _) =>
        HlTheme(data: t, child: _SpringMenuLayer<T>(anchor: anchor, items: items, open: open)),
  );
}

/// _SpringMenuLayer places the panel next to the anchor, on whichever side has room.
class _SpringMenuLayer<T> extends StatelessWidget {
  /// Creates the layer.
  const _SpringMenuLayer({required this.anchor, required this.items, required this.open});

  /// anchor is the opening button's place on screen.
  final Rect anchor;

  /// items are the choices.
  final List<SpringMenuItem<T>> items;

  /// open runs 0 → 1 as the menu opens (and back as it closes).
  final Animation<double> open;

  @override
  Widget build(BuildContext context) {
    final Size screen = MediaQuery.sizeOf(context);
    final EdgeInsets safe = MediaQuery.paddingOf(context);
    final double height = items.length * springMenuItemHeight + springMenuPadding * 2;
    // The menu opens below the button when it fits, otherwise above it.
    final bool below = anchor.bottom + 8 + height <= screen.height - safe.bottom - 8;
    final double top = below ? anchor.bottom + 8 : (anchor.top - 8 - height).clamp(safe.top + 8, screen.height);
    // It lines up with the button's right edge on the right half of the screen, else its left edge.
    final bool rightSide = anchor.center.dx > screen.width / 2;
    final double left = (rightSide ? anchor.right - springMenuWidth : anchor.left).clamp(8.0, screen.width - springMenuWidth - 8);
    final Alignment growFrom = Alignment(rightSide ? 1 : -1, below ? -1 : 1);
    return Stack(children: <Widget>[
      Positioned(
        left: left,
        top: top,
        width: springMenuWidth,
        child: _SpringMenuPanel<T>(items: items, open: open, growFrom: growFrom),
      ),
    ]);
  }
}

/// _SpringMenuPanel is the menu itself, with the sliding highlight.
class _SpringMenuPanel<T> extends StatefulWidget {
  /// Creates the panel.
  const _SpringMenuPanel({required this.items, required this.open, required this.growFrom});

  /// items are the choices.
  final List<SpringMenuItem<T>> items;

  /// open is the opening animation.
  final Animation<double> open;

  /// growFrom is the corner the panel grows out of.
  final Alignment growFrom;

  @override
  State<_SpringMenuPanel<T>> createState() => _SpringMenuPanelState<T>();
}

/// _SpringMenuPanelState follows the finger over the items.
class _SpringMenuPanelState<T> extends State<_SpringMenuPanel<T>> {
  /// _over is the item under the finger, or null.
  int? _over;

  /// _chosen is true once a choice is made (stops a second pop).
  bool _chosen = false;

  /// _hover moves the highlight to the item under the finger.
  void _hover(Offset local) {
    final int? next = menuIndexAt(local.dy, widget.items.length);
    if (next != _over) {
      if (next != null && context.hl.tokens.haptics != 'off') {
        HapticFeedback.selectionClick();
      }
      setState(() => _over = next);
    }
  }

  /// _choose closes the menu with item [index].
  void _choose(int index) {
    if (_chosen) {
      return;
    }
    _chosen = true;
    Navigator.of(context).pop<T>(widget.items[index].value);
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final bool reduced = t.motion.reduced;
    // grow is the panel's opening: a springy scale from the button's corner (a fade when reduced).
    final Animation<double> grow = CurvedAnimation(parent: widget.open, curve: reduced ? Curves.easeOut : Curves.easeOutBack, reverseCurve: Curves.easeIn);
    final Widget panel = Material(
      type: MaterialType.transparency,
      child: Container(
        padding: const EdgeInsets.all(springMenuPadding),
        decoration: BoxDecoration(color: t.colors.surface, borderRadius: BorderRadius.circular(t.radius.lg), boxShadow: t.softShadow),
        child: Listener(
          onPointerDown: (PointerDownEvent e) => _hover(e.localPosition),
          onPointerMove: (PointerMoveEvent e) => _hover(e.localPosition),
          onPointerUp: (PointerUpEvent e) {
            final int? index = menuIndexAt(e.localPosition.dy, widget.items.length);
            if (index != null) {
              _choose(index);
            } else {
              setState(() => _over = null);
            }
          },
          child: Stack(children: <Widget>[
            // The highlight pill slides to the item under the finger.
            AnimatedPositioned(
              duration: const Duration(milliseconds: 140),
              curve: Curves.easeOutCubic,
              left: 0,
              right: 0,
              top: (_over ?? 0) * springMenuItemHeight,
              height: springMenuItemHeight,
              child: AnimatedOpacity(
                duration: const Duration(milliseconds: 120),
                opacity: _over == null ? 0 : 1,
                child: DecoratedBox(
                  decoration: BoxDecoration(color: t.colors.tint(t.colors.accent, 0.14), borderRadius: BorderRadius.circular(t.radius.md)),
                ),
              ),
            ),
            Column(mainAxisSize: MainAxisSize.min, children: <Widget>[
              for (int i = 0; i < widget.items.length; i++) _item(t, i, reduced),
            ]),
          ]),
        ),
      ),
    );
    return FadeTransition(
      opacity: CurvedAnimation(parent: widget.open, curve: const Interval(0, 0.6)),
      child: reduced ? panel : ScaleTransition(scale: Tween<double>(begin: 0.7, end: 1).animate(grow), alignment: widget.growFrom, child: panel),
    );
  }

  /// _item draws one choice; items arrive one after another as the menu opens.
  Widget _item(HlThemeData t, int i, bool reduced) {
    final SpringMenuItem<T> item = widget.items[i];
    final Color ink = item.danger ? t.colors.danger : t.colors.ink;
    final Widget row = Semantics(
      button: true,
      label: item.label,
      onTap: () => _choose(i),
      child: SizedBox(
        height: springMenuItemHeight,
        child: Padding(
          padding: EdgeInsets.symmetric(horizontal: t.space.md),
          child: Row(children: <Widget>[
            if (item.icon != null) ...<Widget>[Icon(item.icon, size: 20, color: ink), SizedBox(width: t.space.md)],
            Expanded(child: Text(item.label, maxLines: 1, overflow: TextOverflow.ellipsis, style: t.type.label.copyWith(color: ink))),
          ]),
        ),
      ),
    );
    if (reduced) {
      return row;
    }
    // Each item starts a little later than the one above it.
    final double start = (0.15 + i * 0.07).clamp(0.0, 0.6);
    final Animation<double> arrive = CurvedAnimation(parent: widget.open, curve: Interval(start, (start + 0.45).clamp(0.0, 1.0), curve: Curves.easeOutCubic));
    return FadeTransition(
      opacity: arrive,
      child: SlideTransition(position: Tween<Offset>(begin: const Offset(0, 0.25), end: Offset.zero).animate(arrive), child: row),
    );
  }
}
