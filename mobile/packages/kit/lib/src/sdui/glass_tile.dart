// GlassTile is the frosted category tile of the Categories tab: a soft lavender-to-white square
// with a white rim and a faint violet glow, and the name under it. Studio shelves use it as the "glass" style of category_icon_matrix; native screens use it
// for services (with the service's mascot pose when there is no picture).

import 'package:flutter/material.dart';

import '../api/models.dart';
import '../motion/pressable.dart';
import '../theme/hl_theme.dart';
import '../widgets/hl_media.dart';
import 'product_card.dart';
import 'sdui_models.dart';

/// GlassTile is one square category tile with its name inside.
class GlassTile extends StatelessWidget {
  /// Creates a tile from a Studio category tile.
  GlassTile({super.key, required SduiTile tile, required this.onTap, this.badge = ''})
      : title = tile.title,
        image = tile.image,
        art = null;

  /// Creates a tile from any name and picture, or a widget drawn in place of the picture.
  const GlassTile.custom({super.key, required this.title, this.image, this.art, required this.onTap, this.badge = ''});

  /// title is the name under the picture.
  final String title;

  /// image is the server picture (null shows art, else the first letter).
  final MediaView? image;

  /// art is drawn when there is no picture (a mascot pose for a service).
  final Widget? art;

  /// badge is a small corner label ("Testing", "New").
  final String badge;

  /// onTap opens the category.
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    final HlColors c = context.hl.colors;
    // A picture made for the app is already a framed glass tile, so it is drawn as it is; anything
    // else (a mascot pose, a letter) gets the same frame drawn around it.
    final Widget square = image != null
        ? ClipRRect(borderRadius: BorderRadius.circular(18), child: HlMedia(image, fit: BoxFit.cover, background: Colors.white))
        : Container(
            decoration: BoxDecoration(
              gradient: c.isNight
                  ? null
                  : const LinearGradient(begin: Alignment.topLeft, end: Alignment.bottomRight, colors: <Color>[Color(0xFFF7F4FF), Color(0xFFEDE7FF), Color(0xFFF6F1FF)]),
              color: c.isNight ? c.raised : null,
              borderRadius: BorderRadius.circular(18),
              border: Border.all(color: c.isNight ? c.raised : Colors.white, width: 1.6),
              boxShadow: c.isNight ? null : <BoxShadow>[BoxShadow(color: HlBrand.headerEnd.withValues(alpha: 0.13), blurRadius: 10, offset: const Offset(0, 4))],
            ),
            padding: const EdgeInsets.all(8),
            child: art ??
                Center(
                  child: Text(title.isEmpty ? '?' : title.characters.first.toUpperCase(),
                      style: TextStyle(color: HlBrand.violet.withValues(alpha: 0.55), fontSize: 30, fontWeight: FontWeight.w900)),
                ),
          );
    return Semantics(
      button: true,
      label: title,
      child: Pressable(
        onTap: onTap,
        child: Column(mainAxisSize: MainAxisSize.min, children: <Widget>[
          AspectRatio(
            aspectRatio: 1,
            child: Stack(fit: StackFit.expand, children: <Widget>[
              square,
              if (badge.isNotEmpty)
                Positioned(
                  top: 5,
                  right: 5,
                  child: Container(
                    padding: const EdgeInsets.symmetric(horizontal: 5, vertical: 1.5),
                    decoration: BoxDecoration(color: HlBrand.headerEnd, borderRadius: BorderRadius.circular(6)),
                    child: Text(badge, style: const TextStyle(color: Colors.white, fontSize: 8.5, fontWeight: FontWeight.w800)),
                  ),
                ),
            ]),
          ),
          const SizedBox(height: 5),
          Text(title, maxLines: 2, overflow: TextOverflow.ellipsis, textAlign: TextAlign.center,
              style: TextStyle(color: c.ink, fontSize: 11.5, fontWeight: FontWeight.w700, height: 1.15)),
        ]),
      ),
    );
  }
}
