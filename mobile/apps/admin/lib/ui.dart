// Shared console pieces: panels, mode chips, confirm and reason dialogs, error text and small
// formatters. Every colour and size comes from the kit tokens (context.hl), never a literal.

import 'package:flutter/material.dart';
import 'package:hl_kit/hl_kit.dart';


/// errorText turns any failure into one plain sentence (field problems listed after the message).
String errorText(Object e) {
  if (e is ApiError) {
    if (e.code == 'validation_failed' && e.details.isNotEmpty) {
      return e.details.entries.map((MapEntry<String, dynamic> d) => '${d.key.replaceAll('_', ' ')}: ${d.value}').join('\n');
    }
    return e.message;
  }
  return 'Something went wrong. Please try again.';
}

/// showError shows a failure at the bottom of the page.
void showError(BuildContext context, Object e) {
  ScaffoldMessenger.of(context).showSnackBar(SnackBar(content: Text(errorText(e))));
}

/// showDone confirms a finished action at the bottom of the page.
void showDone(BuildContext context, String text) {
  ScaffoldMessenger.of(context).showSnackBar(SnackBar(content: Text(text)));
}

/// Panel is a console card: surface colour, radius 20, hairline border.
class Panel extends StatelessWidget {
  /// Creates a panel around [child].
  const Panel({super.key, required this.child, this.padding});

  /// child is the content.
  final Widget child;

  /// padding overrides the default inner padding.
  final EdgeInsetsGeometry? padding;

  @override
  Widget build(BuildContext context) {
    final HlThemeData hl = context.hl;
    // A Material surface (not a coloured box), so list tiles inside show their ink.
    return Material(
      color: hl.colors.surface,
      clipBehavior: Clip.antiAlias,
      shape: RoundedRectangleBorder(
        borderRadius: BorderRadius.circular(hl.radius.md + 2),
        side: BorderSide(color: hl.colors.hairline),
      ),
      child: Padding(padding: padding ?? EdgeInsets.all(hl.space.lg), child: child),
    );
  }
}

/// PageHeader is a page's title row with optional actions on the right.
class PageHeader extends StatelessWidget {
  /// Creates a header.
  const PageHeader({super.key, required this.title, this.subtitle, this.actions = const <Widget>[]});

  /// title is the page name.
  final String title;

  /// subtitle explains the page in one line.
  final String? subtitle;

  /// actions sit on the right.
  final List<Widget> actions;

  @override
  Widget build(BuildContext context) {
    final HlThemeData hl = context.hl;
    return Padding(
      padding: EdgeInsets.only(bottom: hl.space.lg),
      child: Row(
        crossAxisAlignment: CrossAxisAlignment.end,
        children: <Widget>[
          Expanded(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: <Widget>[
                Text(title, style: hl.type.title),
                if (subtitle != null) ...<Widget>[SizedBox(height: hl.space.xs), Text(subtitle!, style: hl.type.caption)],
              ],
            ),
          ),
          ...actions.map((Widget a) => Padding(padding: EdgeInsets.only(left: hl.space.sm), child: a)),
        ],
      ),
    );
  }
}

/// Pill is a small rounded label in a tinted colour (always with text, never colour alone).
class Pill extends StatelessWidget {
  /// Creates a pill.
  const Pill({super.key, required this.text, required this.colour, this.icon});

  /// text is the label.
  final String text;

  /// colour is the tint and text colour.
  final Color colour;

  /// icon optionally leads the text.
  final IconData? icon;

  @override
  Widget build(BuildContext context) {
    final HlThemeData hl = context.hl;
    return Container(
      padding: EdgeInsets.symmetric(horizontal: hl.space.sm, vertical: hl.space.xs / 2),
      decoration: BoxDecoration(color: hl.colors.tint(colour, 0.14), borderRadius: BorderRadius.circular(hl.radius.pill)),
      child: Row(
        mainAxisSize: MainAxisSize.min,
        children: <Widget>[
          if (icon != null) ...<Widget>[Icon(icon, size: 14, color: colour), SizedBox(width: hl.space.xs)],
          Flexible(child: Text(text, overflow: TextOverflow.ellipsis, style: hl.type.caption.copyWith(color: colour, fontWeight: FontWeight.w700))),
        ],
      ),
    );
  }
}

/// modeColour is the colour of a switchboard state: off grey, testing amber, live green.
Color modeColour(BuildContext context, String status) {
  final HlColors c = context.hl.colors;
  switch (status) {
    case 'live':
      return c.success;
    case 'testing':
      return c.warning;
    default:
      return c.muted;
  }
}

/// modeLabel is the words for a switchboard state.
String modeLabel(String status) {
  switch (status) {
    case 'live':
      return 'Live';
    case 'testing':
      return 'Testing';
    default:
      return 'Off';
  }
}

/// ModeChip shows a service's state as coloured text.
class ModeChip extends StatelessWidget {
  /// Creates a chip for [status].
  const ModeChip({super.key, required this.status});

  /// status is off, testing or live.
  final String status;

  @override
  Widget build(BuildContext context) {
    final IconData icon = status == 'live' ? FluentIcons.checkmark_circle_24_filled : (status == 'testing' ? FluentIcons.beaker_24_regular : FluentIcons.subtract_circle_24_regular);
    return Pill(text: modeLabel(status), colour: modeColour(context, status), icon: icon);
  }
}

/// statusColour colours a review state (approved/verified green, waiting amber, refused red).
Color statusColour(BuildContext context, String status) {
  final HlColors c = context.hl.colors;
  switch (status) {
    case 'approved':
    case 'verified':
    case 'online':
      return c.success;
    case 'submitted':
    case 'pending':
    case 'manual_review':
    case 'applying':
    case 'draft':
      return c.warning;
    case 'rejected':
    case 'suspended':
    case 'failed':
    case 'expired':
      return c.danger;
    default:
      return c.muted;
  }
}

/// words turns a server code like "three_wheeler" into "Three wheeler".
String words(String code) {
  if (code.isEmpty) {
    return code;
  }
  final String s = code.replaceAll('_', ' ').replaceAll('-', ' ');
  return s[0].toUpperCase() + s.substring(1);
}

/// _months are short month names.
const List<String> _months = <String>['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec'];

/// formatWhen writes a server time in local time, like "5 Dec 2026, 14:05".
String formatWhen(Object? value) {
  final DateTime? t = DateTime.tryParse(asString(value))?.toLocal();
  if (t == null) {
    return '—';
  }
  String two(int n) => n.toString().padLeft(2, '0');
  return '${t.day} ${_months[t.month - 1]} ${t.year}, ${two(t.hour)}:${two(t.minute)}';
}

/// monthName writes a month like "Nov 2026".
String monthName(DateTime m) => '${_months[m.month - 1]} ${m.year}';

/// confirmAction asks before a change. [lines] say what will happen; [blockers] are reasons the
/// change cannot be made (then only Cancel is offered). Returns true when confirmed.
Future<bool> confirmAction(BuildContext context,
    {required String title, required List<String> lines, List<String> blockers = const <String>[], required String confirmLabel}) async {
  final bool? ok = await showDialog<bool>(
    context: context,
    builder: (BuildContext context) {
      final HlThemeData hl = context.hl;
      return AlertDialog(
        title: Text(title),
        content: SizedBox(
          width: 480,
          child: Column(
            mainAxisSize: MainAxisSize.min,
            crossAxisAlignment: CrossAxisAlignment.start,
            children: <Widget>[
              ...lines.map((String l) => Padding(
                    padding: EdgeInsets.only(bottom: hl.space.sm),
                    child: Row(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
                      Icon(FluentIcons.chevron_right_24_regular, size: 20, color: hl.colors.ink2),
                      Expanded(child: Text(l, style: hl.type.body)),
                    ]),
                  )),
              if (blockers.isNotEmpty) ...<Widget>[
                SizedBox(height: hl.space.sm),
                Text('Cannot do this yet', style: hl.type.label.copyWith(color: hl.colors.danger)),
                SizedBox(height: hl.space.xs),
                ...blockers.map((String b) => Padding(
                      padding: EdgeInsets.only(bottom: hl.space.xs),
                      child: Row(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
                        Icon(FluentIcons.prohibited_24_regular, size: 18, color: hl.colors.danger),
                        SizedBox(width: hl.space.xs),
                        Expanded(child: Text(b, style: hl.type.body)),
                      ]),
                    )),
              ],
            ],
          ),
        ),
        actions: <Widget>[
          TextButton(onPressed: () => Navigator.of(context).pop(false), child: const Text('Cancel')),
          if (blockers.isEmpty) FilledButton(onPressed: () => Navigator.of(context).pop(true), child: Text(confirmLabel)),
        ],
      );
    },
  );
  return ok ?? false;
}

/// askReason asks for the written reason a refusal or suspension needs (3 to 300 characters; the
/// person affected sees it). Returns null when cancelled.
Future<String?> askReason(BuildContext context, {required String title, required String confirmLabel}) {
  final TextEditingController text = TextEditingController();
  return showDialog<String>(
    context: context,
    builder: (BuildContext context) => StatefulBuilder(
      builder: (BuildContext context, StateSetter setState) {
        final bool ok = text.text.trim().length >= 3 && text.text.trim().length <= 300;
        return AlertDialog(
          title: Text(title),
          content: SizedBox(
            width: 440,
            child: TextField(
              key: const Key('reason'),
              controller: text,
              autofocus: true,
              maxLength: 300,
              maxLines: 3,
              onChanged: (_) => setState(() {}),
              decoration: const InputDecoration(labelText: 'Reason (they will see it)', border: OutlineInputBorder()),
            ),
          ),
          actions: <Widget>[
            TextButton(onPressed: () => Navigator.of(context).pop(), child: const Text('Cancel')),
            FilledButton(onPressed: ok ? () => Navigator.of(context).pop(text.text.trim()) : null, child: Text(confirmLabel)),
          ],
        );
      },
    ),
  );
}

/// ErrorPanel shows a failed load with a Try again button.
class ErrorPanel extends StatelessWidget {
  /// Creates the panel.
  const ErrorPanel({super.key, required this.error, required this.onRetry});

  /// error is what failed.
  final Object error;

  /// onRetry loads again.
  final VoidCallback onRetry;

  @override
  Widget build(BuildContext context) {
    final HlThemeData hl = context.hl;
    return Center(
      child: Panel(
        child: Column(mainAxisSize: MainAxisSize.min, children: <Widget>[
          Icon(FluentIcons.cloud_off_24_regular, color: hl.colors.muted, size: 32),
          SizedBox(height: hl.space.sm),
          Text(errorText(error), style: hl.type.body, textAlign: TextAlign.center),
          SizedBox(height: hl.space.md),
          OutlinedButton(onPressed: onRetry, child: const Text('Try again')),
        ]),
      ),
    );
  }
}

/// serviceIcon is the console icon of a service.
IconData serviceIcon(String key) {
  const Map<String, IconData> icons = <String, IconData>{
    'essentials': FluentIcons.cart_24_regular,
    'electronics': FluentIcons.phone_laptop_24_regular,
    'fashion': FluentIcons.clothes_hanger_24_regular,
    'stationery_toys': FluentIcons.puzzle_piece_24_regular,
    'home': FluentIcons.couch_24_regular,
    'garden_farm': FluentIcons.leaf_two_24_regular,
    'grooming': FluentIcons.cut_24_regular,
    'repairs': FluentIcons.wrench_24_regular,
    'pet_care': FluentIcons.animal_dog_24_regular,
    'parcel': FluentIcons.box_24_regular,
    'transport': FluentIcons.vehicle_truck_profile_24_regular,
    'scrap': FluentIcons.bin_recycle_24_regular,
    'printing': FluentIcons.print_24_regular,
    'legal_docs': FluentIcons.gavel_24_regular,
    'healthcare': FluentIcons.stethoscope_24_regular,
    'community': FluentIcons.people_community_24_regular,
    'food': FluentIcons.food_24_regular,
  };
  return icons[key] ?? FluentIcons.apps_24_regular;
}

/// rupees writes paise as rupees (kit formatter).
String rupees(int paise) => formatRupees(paise);

/// rfc3339 writes a local time with the browser's UTC offset (like 2026-12-05T18:30:00+05:30), the
/// form the server reads.
String rfc3339(DateTime t) {
  String two(int n) => n.abs().toString().padLeft(2, '0');
  final Duration off = t.timeZoneOffset;
  final String sign = off.isNegative ? '-' : '+';
  return '${t.year}-${two(t.month)}-${two(t.day)}T${two(t.hour)}:${two(t.minute)}:00$sign${two(off.inHours)}:${two(off.inMinutes % 60)}';
}

/// pickDateTime asks for a date (within [first]–[last]) and then a time. Null when cancelled.
Future<DateTime?> pickDateTime(BuildContext context, {DateTime? initial, required DateTime first, required DateTime last}) async {
  final DateTime start = initial ?? first;
  final DateTime? day = await showDatePicker(context: context, firstDate: first, lastDate: last, initialDate: start.isBefore(first) ? first : start);
  if (day == null || !context.mounted) {
    return null;
  }
  final TimeOfDay? time = await showTimePicker(context: context, initialTime: TimeOfDay.fromDateTime(start));
  if (time == null) {
    return null;
  }
  return DateTime(day.year, day.month, day.day, time.hour, time.minute);
}

/// MonoText shows code-like text (keys, JSON, diffs) in a recessed, selectable block.
class MonoText extends StatelessWidget {
  /// Creates the block.
  const MonoText(this.text, {super.key, this.maxHeight = 320});

  /// text is shown as is.
  final String text;

  /// maxHeight caps the block; longer text scrolls inside it.
  final double maxHeight;

  @override
  Widget build(BuildContext context) {
    final HlThemeData hl = context.hl;
    return Container(
      constraints: BoxConstraints(maxHeight: maxHeight),
      width: double.infinity,
      decoration: BoxDecoration(color: hl.colors.recess, borderRadius: BorderRadius.circular(hl.radius.sm)),
      child: SingleChildScrollView(
        padding: EdgeInsets.all(hl.space.md),
        child: SelectableText(text, style: hl.type.caption.copyWith(color: hl.colors.ink, fontFamily: 'monospace', height: 1.45)),
      ),
    );
  }
}
