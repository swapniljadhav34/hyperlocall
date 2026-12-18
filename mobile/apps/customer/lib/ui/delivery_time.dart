// The delivery-time picker on checkout and parcel booking: a row of time-first tiles, one per
// option the server offers (instant with its live estimate, within 1 or 4 hours, same day, or a
// slot). Labels, windows and prices come from the server's quote; the app only lays them out.

import 'package:flutter/material.dart';
import 'package:hl_kit/hl_kit.dart';

import 'common.dart';

/// DeliveryTimePicker shows the server's delivery options as tiles and reports the one tapped.
class DeliveryTimePicker extends StatelessWidget {
  /// Creates the picker. [chosen] null marks the first option (the server's default).
  const DeliveryTimePicker({super.key, required this.tiers, required this.chosen, required this.onChosen, this.priceKey = 'delivery_fee_paise', this.priceIsTotal = false});

  /// tiers are the quote's options ({tier, label, subtitle, eta_minutes, window_start, window_end, price}).
  final List<Map<String, dynamic>> tiers;

  /// chosen is the chosen option's key.
  final String? chosen;

  /// onChosen runs with the tapped option's key.
  final ValueChanged<String> onChosen;

  /// priceKey is the field holding the option's price in paise.
  final String priceKey;

  /// priceIsTotal is true when the price is the whole booking (parcels), not a delivery fee.
  final bool priceIsTotal;

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    if (tiers.isEmpty) {
      return const SizedBox.shrink();
    }
    final String active = chosen ?? asString(tiers.first['tier']);
    return SizedBox(
      height: 132,
      child: ListView.separated(
        scrollDirection: Axis.horizontal,
        clipBehavior: Clip.none,
        itemCount: tiers.length,
        separatorBuilder: (_, _) => SizedBox(width: t.space.sm),
        itemBuilder: (BuildContext c, int i) {
          final Map<String, dynamic> tier = tiers[i];
          final String key = asString(tier['tier']);
          return _Tile(tier: tier, selected: key == active, price: asInt(tier[priceKey]), priceIsTotal: priceIsTotal, onTap: () => onChosen(key));
        },
      ),
    );
  }
}

/// deliveryHeadline is the big time line of an option: the live estimate, the promise, or the window.
String deliveryHeadline(Map<String, dynamic> tier) {
  final String key = asString(tier['tier']);
  final int eta = tier['eta_minutes'] is num ? asInt(tier['eta_minutes']) : 0;
  if (eta > 0) {
    return tr('{eta} min', {'eta': eta});
  }
  final DateTime? start = parseTime(tier['window_start']);
  final DateTime? end = parseTime(tier['window_end']);
  switch (key) {
    case 'h1':
      return tr('In 1 hour');
    case 'h4':
      return tr('In 4 hours');
  }
  if (start != null && end != null) {
    final DateTime now = DateTime.now();
    final bool today = start.year == now.year && start.month == now.month && start.day == now.day;
    final DateTime tomorrow = now.add(const Duration(days: 1));
    final bool isTomorrow = start.year == tomorrow.year && start.month == tomorrow.month && start.day == tomorrow.day;
    final String day = today ? tr('Today') : (isTomorrow ? tr('Tomorrow') : formatDate(start));
    return key == 'same_day' ? tr('By {time}', {'time': formatTime(end)}) : '$day ${formatTime(start)}';
  }
  return asString(tier['label']);
}

/// deliveryIcon is an option's icon.
IconData deliveryIcon(String tier) => switch (tier) {
      'instant' => FluentIcons.flash_24_filled,
      'h1' => FluentIcons.timer_24_regular,
      'h4' => FluentIcons.clock_24_regular,
      'same_day' => FluentIcons.weather_sunny_24_regular,
      'scheduled' => FluentIcons.calendar_clock_24_regular,
      _ => FluentIcons.vehicle_truck_profile_24_regular,
    };

/// _Tile is one option.
class _Tile extends StatelessWidget {
  const _Tile({required this.tier, required this.selected, required this.price, required this.priceIsTotal, required this.onTap});

  final Map<String, dynamic> tier;
  final bool selected;
  final int price;
  final bool priceIsTotal;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final String key = asString(tier['tier']);
    final String headline = deliveryHeadline(tier);
    final String label = asString(tier['label']);
    final String sub = asString(tier['subtitle']);
    final String priceText = priceIsTotal ? formatRupees(price) : (price == 0 ? tr('Free') : '+${formatRupees(price)}');
    final Color ink = selected ? t.colors.accent : t.colors.ink;
    return Pressable(
      onTap: onTap,
      radius: 16,
      semanticLabel: '$label, $headline, $priceText${selected ? ', ${tr('chosen')}' : ''}',
      child: AnimatedContainer(
        key: ValueKey<String>('tier-$key'),
        duration: const Duration(milliseconds: 180),
        width: 148,
        padding: EdgeInsets.all(t.space.md),
        decoration: BoxDecoration(
          color: selected ? t.colors.tint(t.colors.accent, 0.1) : t.colors.surface,
          borderRadius: BorderRadius.circular(16),
          border: Border.all(color: selected ? t.colors.accent : t.colors.recess, width: selected ? 2 : 1),
        ),
        child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
          Row(children: <Widget>[
            Container(
              width: 28,
              height: 28,
              decoration: BoxDecoration(color: selected ? t.colors.accent : t.colors.tint(t.colors.accent, 0.12), shape: BoxShape.circle),
              child: Icon(deliveryIcon(key), size: 16, color: selected ? t.colors.onAccent : t.colors.accent),
            ),
            const Spacer(),
            Icon(selected ? FluentIcons.checkmark_circle_24_filled : FluentIcons.circle_24_regular, size: 20, color: selected ? t.colors.accent : t.colors.muted),
          ]),
          const Spacer(),
          Text(headline, maxLines: 1, overflow: TextOverflow.ellipsis, style: t.type.heading.copyWith(color: ink)),
          Text(sub.isNotEmpty && sub != headline ? sub : label, maxLines: 1, overflow: TextOverflow.ellipsis, style: t.type.caption),
          SizedBox(height: t.space.xs),
          Text(
            priceText,
            style: t.type.label.copyWith(color: !priceIsTotal && price == 0 ? HlBrand.saveGreen : t.colors.ink2),
          ),
        ]),
      ),
    );
  }
}
