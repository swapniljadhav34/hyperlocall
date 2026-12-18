// Shared customer pieces: each service's symbol (Fluent icons) and colour, and a picture loaded by
// media id. Product cards are the kit's Studio cards (ProductTile in hl_kit).

import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:hl_kit/hl_kit.dart';

import '../state.dart';

/// serviceIcon is the symbol for a service key.
IconData serviceIcon(String key) => switch (key) {
  'all' => FluentIcons.apps_24_regular,
  'essentials' => FluentIcons.food_24_regular,
  'electronics' => FluentIcons.phone_laptop_24_regular,
  'fashion' => FluentIcons.shopping_bag_24_regular,
  'home' => FluentIcons.couch_24_regular,
  'stationery_toys' => FluentIcons.book_24_regular,
  'parcel' => FluentIcons.box_24_regular,
  'printing' => FluentIcons.print_24_regular,
  'garden_farm' => FluentIcons.leaf_two_24_regular,
  'grooming' => FluentIcons.cut_24_regular,
  'repairs' => FluentIcons.wrench_24_regular,
  'transport' => FluentIcons.vehicle_truck_profile_24_regular,
  'pet_care' => FluentIcons.animal_dog_24_regular,
  'scrap' => FluentIcons.arrow_sync_24_regular,
  'legal_docs' => FluentIcons.gavel_24_regular,
  'healthcare' => FluentIcons.pill_24_regular,
  'community' => FluentIcons.people_community_24_regular,
  'food' => FluentIcons.food_24_regular,
  _ => FluentIcons.building_shop_24_regular,
};

/// serviceColour is the service's colour from the theme, then the admin's tab colour.
Color serviceColour(BuildContext context, ServiceTab? tab, [String? key]) => context.hl.colors.tab(tab?.key ?? key ?? '', tab?.accentColor ?? '');

/// MediaById shows the picture of a media id (looked up once and cached). When the server already
/// described the picture inline ([media], as on product cards), no lookup is made.
class MediaById extends ConsumerWidget {
  /// Creates the picture.
  const MediaById({super.key, required this.id, this.media, this.width, this.height, this.fit = BoxFit.cover, this.icon = FluentIcons.image_24_regular});

  /// id is the media id (null shows the calm fallback).
  final String? id;

  /// media is the picture as the server described it inline, if it did.
  final MediaView? media;

  /// width of the box.
  final double? width;

  /// height of the box.
  final double? height;

  /// fit of the picture.
  final BoxFit fit;

  /// icon is the fallback symbol.
  final IconData icon;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    if (media != null) {
      return HlImage(media: media, width: width, height: height, fit: fit, fallbackIcon: icon);
    }
    if (id == null || id!.isEmpty) {
      return HlImage(width: width, height: height, fallbackIcon: icon);
    }
    return FutureBuilder<MediaView?>(
      future: ref.read(mediaCacheProvider).view(id!),
      builder: (BuildContext c, AsyncSnapshot<MediaView?> s) => HlImage(media: s.data, width: width, height: height, fit: fit, fallbackIcon: icon),
    );
  }
}
