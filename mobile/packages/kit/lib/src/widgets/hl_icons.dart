// Icons: Fluent UI System Icons (MIT). App chrome uses the font icons from fluentui_system_icons
// (FluentIcons.*), tinted from the palette. Feature tiles, empty states and quick actions use the
// Fluent colour icons vendored in assets/icons/fluent_color/ (see assets/icons/LICENSE.txt).

import 'package:flutter/widgets.dart';
import 'package:flutter_svg/flutter_svg.dart';

/// FluentColorIcon names every vendored colour icon.
abstract final class FluentColor {
  /// all is the list of vendored colour icons.
  static const Set<String> all = <String>{
    'add_circle', 'alert', 'animal_paw_print', 'apps', 'arrow_sync', 'arrow_trending_lines', 'beach', 'book_open', 'bot_sparkle',
    'building_home', 'building_people', 'building_store', 'calendar', 'calendar_checkmark', 'calendar_clock', 'camera', 'chat',
    'chat_bubbles_question', 'checkmark_circle', 'clipboard_task', 'clock', 'clock_alarm', 'coin_multiple', 'data_trending',
    'design_ideas', 'dismiss_circle', 'diversity', 'document', 'document_text', 'error_circle', 'fast_forward_circle', 'flag', 'food',
    'gauge', 'gift', 'gift_card', 'globe', 'guest', 'headphones', 'headset', 'heart', 'home', 'image', 'library', 'lightbulb',
    'location_ripple', 'lock_closed', 'lock_shield', 'mail', 'mic', 'notebook', 'paint_brush', 'people', 'people_team', 'person',
    'phone', 'pin', 'receipt', 'reward', 'ribbon', 'send', 'settings', 'shield', 'shield_checkmark', 'star', 'toolbox', 'trophy',
    'video', 'warning', 'wrench',
  };

  /// forService is the colour icon that stands for a service.
  static String forService(String key) => switch (key) {
        'essentials' || 'grocery' || 'food' || 'bakery' || 'dairy' => 'food',
        'electronics' => 'lightbulb',
        'fashion' => 'diversity',
        'home' || 'home_services' || 'cleaning' => 'building_home',
        'stationery_toys' => 'book_open',
        'parcel' || 'transport' => 'send',
        'printing' => 'document_text',
        'grooming' || 'beauty' => 'paint_brush',
        'repairs' => 'wrench',
        'healthcare' || 'pharmacy' => 'shield_checkmark',
        'garden_farm' => 'beach',
        'scrap' => 'arrow_sync',
        'pet_care' => 'animal_paw_print',
        'gifts' => 'gift',
        _ => 'apps',
      };
}

/// FluentColorIcon draws one vendored colour icon ([name] from [FluentColor.all]).
class FluentColorIcon extends StatelessWidget {
  /// Creates an icon.
  const FluentColorIcon(this.name, {super.key, this.size = 28});

  /// name is the icon's file name without .svg.
  final String name;

  /// size is the square size.
  final double size;

  @override
  Widget build(BuildContext context) {
    final String n = FluentColor.all.contains(name) ? name : 'apps';
    return SvgPicture.asset('packages/hl_kit/assets/icons/fluent_color/$n.svg', width: size, height: size, excludeFromSemantics: true);
  }
}
