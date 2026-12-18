// Small controls: chips, the size grid, the date strip and time chips, the search bar, the live ETA
// chip, the basket pill and the OTP boxes. Unavailable sizes and taken slots are shown crossed out
// or greyed with a word — never hidden, never a fake "few left".

import 'package:flutter/material.dart';
import 'package:fluentui_system_icons/fluentui_system_icons.dart';
import 'package:flutter/services.dart';

import '../core/money.dart';
import '../motion/pressable.dart';
import '../theme/hl_theme.dart';
import '../i18n/strings.dart';

/// HlChip is a selectable chip (filters, sub-categories, parcel types).
class HlChip extends StatelessWidget {
  /// Creates a chip.
  const HlChip({super.key, required this.label, required this.selected, required this.onTap, this.icon, this.unavailable = false, this.colour});

  /// label is the chip's text.
  final String label;

  /// selected fills the chip.
  final bool selected;

  /// onTap toggles it (null when it cannot be chosen).
  final VoidCallback? onTap;

  /// icon is optional.
  final IconData? icon;

  /// unavailable crosses the label out (a size out of stock) and disables it.
  final bool unavailable;

  /// colour is the selected fill (defaults to ink).
  final Color? colour;

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final Color fill = selected ? (colour ?? t.colors.ink) : t.colors.surface;
    final Color ink = selected ? t.colors.onColour(fill) : (unavailable ? t.colors.muted : t.colors.ink);
    return Pressable(
      onTap: unavailable ? null : onTap,
      semanticLabel: unavailable ? tr('{label}, not available', {'label': label}) : label,
      child: Semantics(
        selected: selected,
        child: AnimatedContainer(
          duration: t.motion.small,
          constraints: const BoxConstraints(minHeight: 40, minWidth: 48),
          padding: EdgeInsets.symmetric(horizontal: t.space.md),
          decoration: BoxDecoration(
            color: unavailable ? t.colors.recess : fill,
            borderRadius: BorderRadius.circular(t.radius.pill),
            border: Border.all(color: selected ? fill : t.colors.hairline, width: 1.2),
          ),
          child: Row(mainAxisSize: MainAxisSize.min, mainAxisAlignment: MainAxisAlignment.center, children: <Widget>[
            if (icon != null) ...<Widget>[Icon(icon, size: 16, color: ink), SizedBox(width: t.space.xs)],
            // Flexible: a long label (a rate card line, Hindi at large text) ends in "…" inside
            // the chip instead of overflowing it.
            Flexible(
              child: Text(label,
                  overflow: TextOverflow.ellipsis,
                  style: t.type.label.copyWith(
                    color: ink,
                    decoration: unavailable ? TextDecoration.lineThrough : null,
                    decorationColor: t.colors.muted,
                  )),
            ),
          ]),
        ),
      ),
    );
  }
}

/// SizeOption is one size in the size grid.
class SizeOption {
  /// Creates an option.
  const SizeOption({required this.label, required this.available, this.id = ''});

  /// label is "UK 8" or "M".
  final String label;

  /// available is false when out of stock (shown crossed out).
  final bool available;

  /// id is the variant's product id.
  final String id;
}

/// SizeGrid shows every size; unavailable ones crossed out, not hidden.
class SizeGrid extends StatelessWidget {
  /// Creates the grid.
  const SizeGrid({super.key, required this.options, required this.selected, required this.onSelected});

  /// options are the sizes.
  final List<SizeOption> options;

  /// selected is the chosen label (or null).
  final String? selected;

  /// onSelected receives the chosen option.
  final ValueChanged<SizeOption> onSelected;

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    return Wrap(
      spacing: t.space.sm,
      runSpacing: t.space.sm,
      children: <Widget>[
        for (final SizeOption o in options)
          HlChip(label: o.label, selected: o.label == selected, unavailable: !o.available, onTap: () => onSelected(o)),
      ],
    );
  }
}

/// DateStrip is a row of day pills (ref BUTOONS): the chosen day fills with the accent.
class DateStrip extends StatelessWidget {
  /// Creates the strip of [days] starting at [start].
  const DateStrip({super.key, required this.start, required this.days, required this.selected, required this.onSelected, this.dark = false});

  /// start is the first day shown.
  final DateTime start;

  /// days is how many days are shown.
  final int days;

  /// selected is the chosen day.
  final DateTime selected;

  /// onSelected receives the tapped day.
  final ValueChanged<DateTime> onSelected;

  /// dark draws it for the dark frosted drawer (ref APPOINTMENT).
  final bool dark;

  /// _names are short weekday names, Monday first.
  static List<String> get _names => <String>[tr('Mon'), tr('Tue'), tr('Wed'), tr('Thu'), tr('Fri'), tr('Sat'), tr('Sun')];

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    return SizedBox(
      height: 82,
      child: ListView.separated(
        scrollDirection: Axis.horizontal,
        itemCount: days,
        separatorBuilder: (_, _) => SizedBox(width: t.space.sm),
        itemBuilder: (BuildContext context, int i) {
          final DateTime day = DateTime(start.year, start.month, start.day + i);
          final bool on = day.year == selected.year && day.month == selected.month && day.day == selected.day;
          final Color fill = on ? t.colors.accent : (dark ? t.colors.ink.withValues(alpha: 0.08) : t.colors.surface);
          final Color ink = on ? t.colors.onAccent : (dark ? t.colors.ink : t.colors.ink);
          return Pressable(
            onTap: () => onSelected(day),
            semanticLabel: '${_names[day.weekday - 1]} ${day.day}',
            child: AnimatedContainer(
              duration: t.motion.small,
              curve: t.motion.emphasised,
              width: 60,
              decoration: BoxDecoration(
                color: fill,
                borderRadius: BorderRadius.circular(t.radius.pill),
                border: Border.all(color: on ? fill : (dark ? t.colors.ink.withValues(alpha: 0.12) : t.colors.hairline)),
              ),
              child: Column(mainAxisAlignment: MainAxisAlignment.center, children: <Widget>[
                Text('${day.day}', style: t.type.heading.copyWith(color: ink, fontSize: 22)),
                Text(i == 0 ? tr('Today') : _names[day.weekday - 1], style: t.type.caption.copyWith(color: ink.withValues(alpha: 0.8))),
              ]),
            ),
          );
        },
      ),
    );
  }
}

/// TimeSlot is one slot from the server.
class TimeSlot {
  /// Creates a slot.
  const TimeSlot({required this.start, required this.end, required this.free, this.label = ''});

  /// start and end bound the slot.
  final DateTime start;

  /// end of the slot.
  final DateTime end;

  /// free is false when taken (shown with "Taken").
  final bool free;

  /// label overrides the time text.
  final String label;
}

/// TimeChips shows slots as chips; taken slots are greyed with "Taken".
class TimeChips extends StatelessWidget {
  /// Creates the chips.
  const TimeChips({super.key, required this.slots, required this.selected, required this.onSelected, this.dark = false});

  /// slots are the day's slots.
  final List<TimeSlot> slots;

  /// selected is the chosen slot's start.
  final DateTime? selected;

  /// onSelected receives a free slot.
  final ValueChanged<TimeSlot> onSelected;

  /// dark draws it for a dark drawer.
  final bool dark;

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    return Wrap(
      spacing: t.space.sm,
      runSpacing: t.space.sm,
      children: <Widget>[
        for (final TimeSlot s in slots)
          _TimeChip(slot: s, on: selected != null && s.start.isAtSameMomentAs(selected!), dark: dark, onTap: () => onSelected(s), t: t),
      ],
    );
  }
}

/// _TimeChip is one slot chip.
class _TimeChip extends StatelessWidget {
  /// Creates a slot chip.
  const _TimeChip({required this.slot, required this.on, required this.dark, required this.onTap, required this.t});

  /// slot is the slot.
  final TimeSlot slot;

  /// on is true when chosen.
  final bool on;

  /// dark draws it for a dark drawer.
  final bool dark;

  /// onTap chooses it.
  final VoidCallback onTap;

  /// t is the theme.
  final HlThemeData t;

  @override
  Widget build(BuildContext context) {
    final String text = slot.label.isNotEmpty ? slot.label : formatTime(slot.start);
    final Color fill = on ? t.colors.accent : (dark ? t.colors.ink.withValues(alpha: 0.06) : t.colors.surface);
    final Color ink = on ? t.colors.onAccent : (dark ? t.colors.ink : t.colors.ink);
    return Pressable(
      onTap: slot.free ? onTap : null,
      semanticLabel: slot.free ? text : tr('{text}, taken', {'text': text}),
      child: AnimatedContainer(
        duration: t.motion.small,
        width: 98,
        height: 48,
        alignment: Alignment.center,
        decoration: BoxDecoration(
          color: fill,
          borderRadius: BorderRadius.circular(t.radius.pill),
          border: Border.all(color: on ? fill : (dark ? t.colors.ink.withValues(alpha: 0.15) : t.colors.hairline)),
        ),
        child: Opacity(
          opacity: slot.free ? 1 : 0.45,
          child: Column(mainAxisAlignment: MainAxisAlignment.center, children: <Widget>[
            Text(text, style: t.type.label.copyWith(color: ink, decoration: slot.free ? null : TextDecoration.lineThrough)),
            if (!slot.free) Text(tr('Taken'), style: t.type.caption.copyWith(color: ink, fontSize: 10)),
          ]),
        ),
      ),
    );
  }
}

/// formatTime writes a time like "5:30 pm".
String formatTime(DateTime t) {
  final DateTime l = t.toLocal();
  final int h = l.hour % 12 == 0 ? 12 : l.hour % 12;
  return '$h:${l.minute.toString().padLeft(2, '0')} ${l.hour < 12 ? 'am' : 'pm'}';
}

/// formatDate writes a date like "14 Dec".
String formatDate(DateTime t) {
  final List<String> months = <String>[tr('Jan'), tr('Feb'), tr('Mar'), tr('Apr'), tr('May'), tr('Jun'), tr('Jul'), tr('Aug'), tr('Sep'), tr('Oct'), tr('Nov'), tr('Dec')];
  final DateTime l = t.toLocal();
  return '${l.day} ${months[l.month - 1]}';
}

/// HlSearchBar is the rounded search field (live suggestions are drawn by the screen below it).
class HlSearchBar extends StatelessWidget {
  /// Creates a search bar. When [onTap] is set the bar is a button that opens the search screen.
  const HlSearchBar({super.key, this.hint = 'Search products and stores', this.controller, this.onChanged, this.onTap, this.autofocus = false, this.trailing});

  /// hint is the placeholder text.
  final String hint;

  /// controller holds the typed text.
  final TextEditingController? controller;

  /// onChanged receives typed text.
  final ValueChanged<String>? onChanged;

  /// onTap makes the bar open the search screen instead of typing here.
  final VoidCallback? onTap;

  /// autofocus opens the keyboard at once.
  final bool autofocus;

  /// trailing is an optional button at the end (filters).
  final Widget? trailing;

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final Widget field = Container(
      height: 52,
      padding: EdgeInsets.only(left: t.space.lg, right: t.space.xs),
      decoration: BoxDecoration(color: t.colors.surface, borderRadius: BorderRadius.circular(t.radius.pill), boxShadow: t.softShadow),
      child: Row(children: <Widget>[
        Icon(FluentIcons.search_24_regular, color: t.colors.muted),
        SizedBox(width: t.space.sm),
        Expanded(
          child: onTap != null
              ? Text(tr(hint), style: t.type.body.copyWith(color: t.colors.muted))
              : TextField(
                  controller: controller,
                  onChanged: onChanged,
                  autofocus: autofocus,
                  textInputAction: TextInputAction.search,
                  style: t.type.body,
                  decoration: InputDecoration(border: InputBorder.none, hintText: tr(hint), hintStyle: t.type.body.copyWith(color: t.colors.muted)),
                ),
        ),
        ?trailing,
      ]),
    );
    return onTap == null ? field : Pressable(onTap: onTap, semanticLabel: tr(hint), child: field);
  }
}

/// EtaChip shows the live server ETA ("⚡ 12 min"); it pulses while loading. It never shows a made-up
/// number: with no ETA it shows nothing but the pulse.
class EtaChip extends StatefulWidget {
  /// Creates the chip. [minutes] null means still loading.
  const EtaChip({super.key, required this.minutes, this.onDark = false});

  /// minutes is the server's ETA, or null while loading.
  final int? minutes;

  /// onDark draws it on a dark header.
  final bool onDark;

  @override
  State<EtaChip> createState() => _EtaChipState();
}

/// _EtaChipState runs the loading pulse.
class _EtaChipState extends State<EtaChip> with SingleTickerProviderStateMixin {
  /// _pulse breathes while loading.
  late final AnimationController _pulse = AnimationController(vsync: this, duration: const Duration(milliseconds: 900));

  @override
  void initState() {
    super.initState();
    _sync();
  }

  @override
  void didUpdateWidget(EtaChip old) {
    super.didUpdateWidget(old);
    _sync();
  }

  /// _sync runs the pulse only while there is no ETA.
  void _sync() {
    if (widget.minutes == null) {
      _pulse.repeat(reverse: true);
    } else {
      _pulse.stop();
      _pulse.value = 1;
    }
  }

  @override
  void dispose() {
    _pulse.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    return FadeTransition(
      opacity: Tween<double>(begin: 0.45, end: 1).animate(_pulse),
      child: Container(
        height: 30,
        padding: EdgeInsets.symmetric(horizontal: t.space.sm + 2),
        decoration: BoxDecoration(color: t.colors.accent, borderRadius: BorderRadius.circular(t.radius.pill)),
        child: Row(mainAxisSize: MainAxisSize.min, children: <Widget>[
          Icon(FluentIcons.flash_24_filled, size: 16, color: t.colors.onAccent),
          Text(widget.minutes == null ? '…' : '${widget.minutes} min', style: t.type.label.copyWith(color: t.colors.onAccent, fontSize: 12.5)),
        ]),
      ),
    );
  }
}

/// BasketPill floats above lists: "3 items · ₹540 →". It squashes briefly when an item lands.
class BasketPill extends StatelessWidget {
  /// Creates the pill.
  const BasketPill({super.key, required this.items, required this.subtotalPaise, required this.onTap, this.storeName = ''});

  /// items is how many items are in the basket.
  final int items;

  /// subtotalPaise is the items' total at listed prices (the bill is always from the server).
  final int subtotalPaise;

  /// onTap opens the basket.
  final VoidCallback onTap;

  /// storeName names the store whose basket this is.
  final String storeName;

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    return TweenAnimationBuilder<double>(
      key: ValueKey<int>(items),
      tween: Tween<double>(begin: 0.92, end: 1),
      duration: t.motion.part,
      curve: t.motion.emphasised,
      builder: (BuildContext context, double s, Widget? child) => Transform.scale(scaleX: 2 - s, scaleY: s, child: child),
      child: Pressable(
        onTap: onTap,
        semanticLabel: tr('Basket, {items} items', {'items': items}),
        child: Container(
          constraints: const BoxConstraints(minHeight: 56),
          padding: EdgeInsets.fromLTRB(t.space.lg, 6, 6, 6),
          decoration: BoxDecoration(color: t.colors.ink, borderRadius: BorderRadius.circular(t.radius.pill), boxShadow: t.softShadow),
          child: Row(children: <Widget>[
            Icon(FluentIcons.shopping_bag_24_filled, color: t.colors.canvas, size: 20),
            SizedBox(width: t.space.sm),
            Expanded(
              child: Column(mainAxisAlignment: MainAxisAlignment.center, crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
                Text(items == 1 ? tr('1 item · {amount}', {'amount': formatRupees(subtotalPaise)}) : tr('{items} items · {amount}', {'items': items, 'amount': formatRupees(subtotalPaise)}),
                    maxLines: 1, overflow: TextOverflow.ellipsis, style: t.type.label.copyWith(color: t.colors.canvas)),
                if (storeName.isNotEmpty)
                  Text('from $storeName', maxLines: 1, overflow: TextOverflow.ellipsis, style: t.type.caption.copyWith(color: t.colors.canvas.withValues(alpha: 0.7))),
              ]),
            ),
            Container(
              height: 44,
              padding: EdgeInsets.symmetric(horizontal: t.space.lg),
              decoration: BoxDecoration(color: t.colors.accent, borderRadius: BorderRadius.circular(t.radius.pill)),
              child: Row(children: <Widget>[
                Text(tr('View'), style: t.type.label.copyWith(color: t.colors.onAccent)),
                Icon(FluentIcons.chevron_right_24_regular, color: t.colors.onAccent),
              ]),
            ),
          ]),
        ),
      ),
    );
  }
}

/// OtpBoxes is a row of code boxes over one hidden field (SMS autofill works through the system's
/// one-time-code hint; the app never reads the person's messages).
class OtpBoxes extends StatefulWidget {
  /// Creates the boxes.
  const OtpBoxes({super.key, required this.length, required this.onCompleted, this.onChanged, this.error = false});

  /// length is how many digits.
  final int length;

  /// onCompleted receives the full code.
  final ValueChanged<String> onCompleted;

  /// onChanged receives the code as typed.
  final ValueChanged<String>? onChanged;

  /// error colours the boxes after a wrong code.
  final bool error;

  @override
  State<OtpBoxes> createState() => _OtpBoxesState();
}

/// _OtpBoxesState holds the hidden field.
class _OtpBoxesState extends State<OtpBoxes> {
  /// _text is the typed code.
  final TextEditingController _text = TextEditingController();

  /// _focus keeps the keyboard on the field.
  final FocusNode _focus = FocusNode();

  @override
  void dispose() {
    _text.dispose();
    _focus.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    return GestureDetector(
      onTap: _focus.requestFocus,
      child: Stack(children: <Widget>[
        Opacity(
          opacity: 0,
          child: TextField(
            controller: _text,
            focusNode: _focus,
            autofocus: true,
            keyboardType: TextInputType.number,
            autofillHints: const <String>[AutofillHints.oneTimeCode],
            maxLength: widget.length,
            inputFormatters: <TextInputFormatter>[FilteringTextInputFormatter.digitsOnly],
            onChanged: (String v) {
              setState(() {});
              widget.onChanged?.call(v);
              if (v.length == widget.length) {
                widget.onCompleted(v);
              }
            },
          ),
        ),
        Row(
          mainAxisAlignment: MainAxisAlignment.spaceBetween,
          children: <Widget>[
            for (int i = 0; i < widget.length; i++)
              AnimatedContainer(
                duration: t.motion.small,
                width: 48,
                height: 58,
                alignment: Alignment.center,
                decoration: BoxDecoration(
                  color: t.colors.surface,
                  borderRadius: BorderRadius.circular(t.radius.md),
                  border: Border.all(
                    width: i == _text.text.length ? 2 : 1.2,
                    color: widget.error ? t.colors.danger : (i == _text.text.length ? t.colors.ink : t.colors.hairline),
                  ),
                ),
                child: Text(i < _text.text.length ? _text.text[i] : '', style: t.type.title),
              ),
          ],
        ),
      ]),
    );
  }
}
