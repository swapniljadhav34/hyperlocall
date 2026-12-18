// Service pill tabs ("Chameleon" tabs, refs TABS / TILES / Food & Grocery): a row of pills where a
// sliding indicator takes the selected service's own colour, and the expandable action pill
// (NAVBAR.mp4) for quick contextual actions.

import 'package:flutter/material.dart';
import 'package:fluentui_system_icons/fluentui_system_icons.dart';

import '../motion/pressable.dart';
import '../theme/hl_theme.dart';
import '../i18n/strings.dart';

/// PillTab is one tab: a key, a label, an icon and its colour.
class PillTab {
  /// Creates a tab.
  const PillTab({required this.key, required this.label, required this.icon, required this.colour, this.badge});

  /// key identifies the tab (a service key, or "all").
  final String key;

  /// label is the tab's name.
  final String label;

  /// icon is the tab's symbol.
  final IconData icon;

  /// colour tints the indicator when selected.
  final Color colour;

  /// badge is a short tag like "Testing".
  final String? badge;
}

/// PillTabs is a horizontally scrolling row of pills; the selected pill fills with its colour and
/// the change animates the fill (colour morph) and scrolls the pill into view.
class PillTabs extends StatefulWidget {
  /// Creates the row.
  const PillTabs({super.key, required this.tabs, required this.selected, required this.onSelected});

  /// tabs are the pills, in order.
  final List<PillTab> tabs;

  /// selected is the current key.
  final String selected;

  /// onSelected receives the tapped key.
  final ValueChanged<String> onSelected;

  @override
  State<PillTabs> createState() => _PillTabsState();
}

/// _PillTabsState keeps each pill's key so the selected one can be scrolled into view.
class _PillTabsState extends State<PillTabs> {
  /// _keys finds each pill on screen.
  final Map<String, GlobalKey> _keys = <String, GlobalKey>{};

  @override
  void didUpdateWidget(PillTabs old) {
    super.didUpdateWidget(old);
    if (old.selected != widget.selected) {
      WidgetsBinding.instance.addPostFrameCallback((_) {
        final BuildContext? c = _keys[widget.selected]?.currentContext;
        if (c != null && c.mounted) {
          Scrollable.ensureVisible(c, alignment: 0.4, duration: context.hl.motion.part, curve: context.hl.motion.standard);
        }
      });
    }
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    return SizedBox(
      height: 52,
      child: ListView.separated(
        scrollDirection: Axis.horizontal,
        padding: EdgeInsets.symmetric(horizontal: t.space.lg),
        itemCount: widget.tabs.length,
        separatorBuilder: (_, _) => SizedBox(width: t.space.sm),
        itemBuilder: (BuildContext context, int i) {
          final PillTab tab = widget.tabs[i];
          final bool on = tab.key == widget.selected;
          final Color fill = on ? tab.colour : t.colors.surface;
          final Color ink = on ? t.colors.onColour(tab.colour) : t.colors.ink;
          return Center(
            key: _keys.putIfAbsent(tab.key, GlobalKey.new),
            child: Pressable(
              onTap: () => widget.onSelected(tab.key),
              semanticLabel: tab.label,
              child: Semantics(
                selected: on,
                child: AnimatedContainer(
                  duration: t.motion.part,
                  curve: t.motion.emphasised,
                  height: 44,
                  padding: EdgeInsets.only(left: 6, right: t.space.lg),
                  decoration: BoxDecoration(
                    color: fill,
                    borderRadius: BorderRadius.circular(t.radius.pill),
                    boxShadow: on
                        ? <BoxShadow>[BoxShadow(color: tab.colour.withValues(alpha: 0.35), blurRadius: 14, offset: const Offset(0, 6))]
                        : <BoxShadow>[BoxShadow(color: t.colors.shadow, blurRadius: 8, offset: const Offset(0, 2))],
                  ),
                  child: Row(mainAxisSize: MainAxisSize.min, children: <Widget>[
                    AnimatedContainer(
                      duration: t.motion.part,
                      width: 32,
                      height: 32,
                      decoration: BoxDecoration(
                        color: on ? t.colors.surface.withValues(alpha: 0.22) : t.colors.tint(tab.colour, 0.16),
                        shape: BoxShape.circle,
                      ),
                      child: AnimatedRotation(
                        turns: on ? 0 : -0.05,
                        duration: t.motion.part,
                        child: Icon(tab.icon, size: 18, color: on ? ink : tab.colour),
                      ),
                    ),
                    SizedBox(width: t.space.sm),
                    Text(tab.label, style: t.type.label.copyWith(color: ink)),
                    if (tab.badge != null) ...<Widget>[
                      SizedBox(width: t.space.xs),
                      Container(
                        padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 2),
                        decoration: BoxDecoration(
                          color: on ? t.colors.surface.withValues(alpha: 0.25) : t.colors.recess,
                          borderRadius: BorderRadius.circular(t.radius.pill),
                        ),
                        child: Text(tab.badge!, style: t.type.caption.copyWith(color: ink, fontSize: 9.5, fontWeight: FontWeight.w800)),
                      ),
                    ],
                  ]),
                ),
              ),
            ),
          );
        },
      ),
    );
  }
}

/// SegmentTabs is a compact segmented switch ("At home" / "At salon", "Upcoming" / "Done"),
/// with a sliding thumb.
class SegmentTabs extends StatelessWidget {
  /// Creates the switch.
  const SegmentTabs({super.key, required this.labels, required this.index, required this.onChanged});

  /// labels are the choices.
  final List<String> labels;

  /// index is the chosen one.
  final int index;

  /// onChanged receives the tapped index.
  final ValueChanged<int> onChanged;

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    return Container(
      height: 48,
      padding: const EdgeInsets.all(4),
      decoration: BoxDecoration(color: t.colors.recess, borderRadius: BorderRadius.circular(t.radius.pill)),
      child: LayoutBuilder(builder: (BuildContext context, BoxConstraints c) {
        final double w = c.maxWidth / labels.length;
        return Stack(children: <Widget>[
          AnimatedPositioned(
            duration: t.motion.part,
            curve: t.motion.emphasised,
            left: w * index,
            width: w,
            top: 0,
            bottom: 0,
            child: DecoratedBox(
              decoration: BoxDecoration(color: t.colors.surface, borderRadius: BorderRadius.circular(t.radius.pill), boxShadow: t.softShadow),
            ),
          ),
          Row(children: <Widget>[
            for (int i = 0; i < labels.length; i++)
              Expanded(
                child: Pressable(
                  onTap: () => onChanged(i),
                  semanticLabel: labels[i],
                  child: Center(
                    child: Text(labels[i], style: t.type.label.copyWith(color: i == index ? t.colors.ink : t.colors.muted)),
                  ),
                ),
              ),
          ]),
        ]);
      }),
    );
  }
}

/// PillAction is one action in the expandable action pill.
class PillAction {
  /// Creates an action.
  const PillAction({required this.icon, required this.label, required this.onTap});

  /// icon is the symbol.
  final IconData icon;

  /// label names it (shown and read aloud).
  final String label;

  /// onTap runs it.
  final VoidCallback onTap;
}

/// ActionPill is a round floating button that expands sideways into a pill of actions (Share,
/// Filter, Track, Support) and folds back.
class ActionPill extends StatefulWidget {
  /// Creates the pill.
  const ActionPill({super.key, required this.actions, this.icon = FluentIcons.flash_24_filled, this.label = 'Quick actions'});

  /// actions are shown when open.
  final List<PillAction> actions;

  /// icon is the closed button's symbol.
  final IconData icon;

  /// label names the button for screen readers.
  final String label;

  @override
  State<ActionPill> createState() => _ActionPillState();
}

/// _ActionPillState opens and closes the pill.
class _ActionPillState extends State<ActionPill> {
  /// _open is true when the actions show.
  bool _open = false;

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    return AnimatedContainer(
      duration: t.motion.part,
      curve: t.motion.emphasised,
      height: 56,
      padding: const EdgeInsets.all(4),
      decoration: BoxDecoration(color: t.colors.ink, borderRadius: BorderRadius.circular(t.radius.pill), boxShadow: t.softShadow),
      child: Row(mainAxisSize: MainAxisSize.min, children: <Widget>[
        AnimatedSize(
          duration: t.motion.part,
          curve: t.motion.emphasised,
          child: _open
              ? Row(mainAxisSize: MainAxisSize.min, children: <Widget>[
                  for (final PillAction a in widget.actions)
                    Pressable(
                      onTap: () {
                        setState(() => _open = false);
                        a.onTap();
                      },
                      semanticLabel: a.label,
                      child: Tooltip(
                        message: a.label,
                        child: SizedBox(width: 48, height: 48, child: Icon(a.icon, color: t.colors.canvas, size: 21)),
                      ),
                    ),
                ])
              : const SizedBox.shrink(),
        ),
        Pressable(
          onTap: () => setState(() => _open = !_open),
          semanticLabel: _open ? tr('Close quick actions') : tr(widget.label),
          child: Container(
            width: 48,
            height: 48,
            decoration: BoxDecoration(color: t.colors.accent, shape: BoxShape.circle),
            child: AnimatedRotation(
              turns: _open ? 0.125 : 0,
              duration: t.motion.part,
              child: Icon(_open ? FluentIcons.add_24_regular : widget.icon, color: t.colors.onAccent),
            ),
          ),
        ),
      ]),
    );
  }
}
