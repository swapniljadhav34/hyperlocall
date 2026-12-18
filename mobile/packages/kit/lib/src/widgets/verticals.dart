// Vertical shells shared by every app: which of the six shells a service opens in (Retail, Booking,
// Mobility, Scrap, Docs, Directory), and the pieces those shells repeat — the tinted service hero,
// the food veg mark, seller licence rows, the chemical safety notice and the directory business card
// with its equal Call and WhatsApp pills. Screens only choose data; these keep the look the same
// across all 18 services.

import 'package:flutter/material.dart';
import 'package:fluentui_system_icons/fluentui_system_icons.dart';

import '../api/api_client.dart';
import '../api/models.dart';
import '../i18n/strings.dart';
import '../theme/hl_theme.dart';
import 'buttons.dart';
import 'cards.dart';
import 'hl_lottie.dart';

/// Vertical is the shell a service opens in.
enum Vertical {
  /// retail sells products from stores (basket, checkout, tracking).
  retail,

  /// booking books a visit by time slot (grooming, repairs, pet care, community).
  booking,

  /// mobility moves things from A to B (parcel, transport).
  mobility,

  /// scrap is a doorstep pickup where the business pays the customer.
  scrap,

  /// docs is a booking that starts from the customer's documents (legal and docs).
  docs,

  /// directory lists businesses with Call and WhatsApp only (no basket, no payment).
  directory,
}

/// verticalOf picks the shell for [tab]. Directory mode wins over everything: in that mode
/// HyperLocall only passes leads, whatever the service normally sells.
Vertical verticalOf(ServiceTab tab) {
  if (tab.isDirectory) {
    return Vertical.directory;
  }
  if (tab.key == 'scrap') {
    return Vertical.scrap;
  }
  if (tab.key == 'legal_docs') {
    return Vertical.docs;
  }
  return switch (tab.soldAs) {
    'booking' || 'service' => Vertical.booking,
    'logistics' => Vertical.mobility,
    _ => Vertical.retail,
  };
}

/// VerticalHero is the tinted header at the top of a service page: one line on what the service
/// does and its animation. [dark] draws it on the studio canvas.
class VerticalHero extends StatelessWidget {
  /// Creates the hero.
  const VerticalHero({super.key, required this.serviceKey, required this.tagline, required this.colour, this.dark = false, this.testing = false});

  /// serviceKey picks the animation slot (`cust.tab.<key>`).
  final String serviceKey;

  /// tagline is the headline.
  final String tagline;

  /// colour is the service's accent.
  final Color colour;

  /// dark draws it for the studio page.
  final bool dark;

  /// testing shows the small neutral "Testing" chip (only testers ever see a testing service).
  final bool testing;

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final Color ink = dark ? t.colors.ink : t.colors.ink;
    return Container(
      constraints: const BoxConstraints(minHeight: 150),
      decoration: BoxDecoration(color: dark ? t.colors.ink.withValues(alpha: 0.06) : t.colors.tint(colour, 0.18), borderRadius: BorderRadius.circular(t.radius.lg)),
      child: Row(children: <Widget>[
        SizedBox(width: t.space.lg),
        Expanded(
          child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
            if (testing) ...<Widget>[StatusPill(text: tr('Testing'), colour: t.colors.muted), SizedBox(height: t.space.xs)],
            Text(tagline, style: t.type.title.copyWith(color: ink)),
          ]),
        ),
        HlLottie(catalogueKey: 'cust.tab.$serviceKey', size: 130),
      ]),
    );
  }
}

/// dietColour is the colour of a food mark: green for veg, brown-red for non-veg, amber for egg.
Color dietColour(HlThemeData t, String diet) => switch (diet.toLowerCase()) {
      'veg' => t.colors.success,
      'egg' => t.colors.warning,
      _ => t.colors.danger,
    };

/// dietWords names a food mark for screen readers and the details sheet.
String dietWords(String diet) => switch (diet.toLowerCase()) {
      'veg' => tr('Veg'),
      'egg' => tr('Contains egg'),
      _ => tr('Non-veg'),
    };

/// VegMark is the square food mark with a dot (veg), a triangle-like dot (non-veg) or egg. Nothing
/// is drawn when [diet] is empty (the product is not food).
class VegMark extends StatelessWidget {
  /// Creates the mark.
  const VegMark({super.key, required this.diet, this.size = 16});

  /// diet is "Veg", "Non-veg" or "Egg".
  final String diet;

  /// size is the square's side.
  final double size;

  @override
  Widget build(BuildContext context) {
    if (diet.isEmpty) {
      return const SizedBox.shrink();
    }
    final HlThemeData t = context.hl;
    final Color c = dietColour(t, diet);
    final bool veg = diet.toLowerCase() == 'veg';
    return Semantics(
      label: dietWords(diet),
      child: Container(
        width: size,
        height: size,
        decoration: BoxDecoration(color: t.colors.surface, border: Border.all(color: c, width: 1.5), borderRadius: BorderRadius.circular(3)),
        alignment: Alignment.center,
        child: veg
            ? Container(width: size * 0.5, height: size * 0.5, decoration: BoxDecoration(color: c, shape: BoxShape.circle))
            : Icon(FluentIcons.triangle_24_regular, size: size * 0.7, color: c),
      ),
    );
  }
}

/// licenceWords names a licence kind in plain words ("seed_dealer" → "Seed dealer licence").
String licenceWords(String kind) => switch (kind) {
      'seed_dealer' => tr('Seed dealer licence'),
      'fertiliser_dealer' => tr('Fertiliser dealer licence'),
      'pesticide_dealer' => tr('Pesticide dealer licence'),
      'fssai' => tr('FSSAI licence'),
      'bis_toys' => tr('BIS licence'),
      'drug_licence' => tr('Drug licence'),
      _ => kind.replaceAll('_', ' ').toUpperCase(),
    };

/// LicenceRows lists sellers' licences as "Seed dealer licence · 1234 — Sai Agro". Licence numbers
/// only; documents are never shown. Nothing is drawn when [licences] is empty.
class LicenceRows extends StatelessWidget {
  /// Creates the rows from the server's {kind, number, seller} list.
  const LicenceRows({super.key, required this.licences, this.dark = false});

  /// licences are the server's licence rows.
  final List<Map<String, dynamic>> licences;

  /// dark draws them on the studio canvas.
  final bool dark;

  @override
  Widget build(BuildContext context) {
    if (licences.isEmpty) {
      return const SizedBox.shrink();
    }
    final HlThemeData t = context.hl;
    final Color ink = dark ? t.colors.ink : t.colors.ink;
    return HlCard(
      key: const ValueKey<String>('licence-rows'),
      padding: EdgeInsets.all(t.space.md),
      child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
        Row(children: <Widget>[
          Icon(FluentIcons.checkmark_starburst_24_filled, size: 18, color: t.colors.success),
          SizedBox(width: t.space.xs),
          Text(tr('Seller licences'), style: t.type.label.copyWith(color: ink)),
        ]),
        for (final Map<String, dynamic> l in licences)
          Padding(
            padding: EdgeInsets.only(top: t.space.xs),
            child: Text(
              '${licenceWords(asString(l['kind']))} · ${asString(l['number'])}${asString(l['seller']).isEmpty ? '' : ' — ${asString(l['seller'])}'}',
              style: t.type.caption.copyWith(color: t.colors.ink2),
            ),
          ),
      ]),
    );
  }
}

/// SafetyNotice is the amber card on fertilisers and pesticides: read the label, keep away from
/// children and food. Facts only — no fear wording.
class SafetyNotice extends StatelessWidget {
  /// Creates the notice.
  const SafetyNotice({super.key});

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    return Container(
      key: const ValueKey<String>('safety-notice'),
      padding: EdgeInsets.all(t.space.md),
      decoration: BoxDecoration(color: t.colors.tint(t.colors.warning, 0.18), borderRadius: BorderRadius.circular(t.radius.md)),
      child: Row(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
        Icon(FluentIcons.shield_checkmark_24_filled, color: t.colors.warning),
        SizedBox(width: t.space.sm),
        Expanded(
          child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
            Text(tr('Use safely'), style: t.type.label),
            Text(tr('Read the label before use. Keep away from children, food and animals. Wear gloves while mixing or spraying.'),
                style: t.type.caption.copyWith(color: t.colors.ink2)),
          ]),
        ),
      ]),
    );
  }
}

/// DirectoryBusiness is one business in a directory_lead_gen service (GET /v1/directory/{key}).
class DirectoryBusiness {
  /// Creates a business.
  const DirectoryBusiness({required this.storeId, required this.name, required this.sellerName, required this.address, required this.phone,
      required this.whatsapp, required this.distanceM, required this.openNow, required this.licences});

  /// storeId is the store (used only to count a lead tap).
  final String storeId;

  /// name is the store's name.
  final String name;

  /// sellerName is the legal business behind it (always shown).
  final String sellerName;

  /// address is the shop's address.
  final String address;

  /// phone is the shop's public number (the shop chose to list it).
  final String phone;

  /// whatsapp is true when the shop takes WhatsApp messages on that number.
  final bool whatsapp;

  /// distanceM is how far it is.
  final int distanceM;

  /// openNow is true during its working hours.
  final bool openNow;

  /// licences are its verified licence numbers ("FSSAI 1234…").
  final String licences;

  /// fromJson reads a business.
  factory DirectoryBusiness.fromJson(Map<String, dynamic> j) => DirectoryBusiness(
        storeId: asString(j['store_id']),
        name: asString(j['store_name']),
        sellerName: asString(j['seller_name']),
        address: asString(j['address']),
        phone: asString(j['phone']),
        whatsapp: asBool(j['whatsapp']),
        distanceM: asInt(j['distance_m']),
        openNow: asBool(j['open_now']),
        licences: asString(j['licences']),
      );

  /// telLink is the dialler link.
  String get telLink => 'tel:+91$phone';

  /// whatsappLink opens a chat with a neutral first line (no personal details of the customer).
  String whatsappLink(String message) => 'https://wa.me/91$phone?text=${Uri.encodeComponent(message)}';
}

/// DirectoryCard shows one business with two equal pills, Call and WhatsApp (WhatsApp only when the
/// shop takes it), and the plain line that the customer pays the shop directly.
class DirectoryCard extends StatelessWidget {
  /// Creates the card.
  const DirectoryCard({super.key, required this.business, required this.onCall, required this.onWhatsApp, this.onDirections});

  /// business is the shop.
  final DirectoryBusiness business;

  /// onCall opens the dialler (after counting the lead).
  final VoidCallback onCall;

  /// onWhatsApp opens WhatsApp (after counting the lead).
  final VoidCallback onWhatsApp;

  /// onDirections opens the maps app.
  final VoidCallback? onDirections;

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final DirectoryBusiness b = business;
    final String km = b.distanceM < 1000 ? '${b.distanceM} m' : '${(b.distanceM / 1000).toStringAsFixed(1)} km';
    return HlCard(
      semanticLabel: b.name,
      child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
        Row(children: <Widget>[
          Expanded(child: Text(b.name, style: t.type.heading, maxLines: 2, overflow: TextOverflow.ellipsis)),
          StatusPill(text: b.openNow ? tr('Open now') : tr('Closed now'), colour: b.openNow ? t.colors.success : t.colors.muted),
        ]),
        SizedBox(height: t.space.xs),
        // The legal business is always named (E-Commerce Rules 2020).
        Text(tr('Run by {seller}', {'seller': b.sellerName}), style: t.type.caption.copyWith(color: t.colors.ink2)),
        Text('$km · ${b.address}', maxLines: 2, overflow: TextOverflow.ellipsis, style: t.type.caption.copyWith(color: t.colors.ink2)),
        if (b.licences.isNotEmpty) Text(b.licences, style: t.type.caption.copyWith(color: t.colors.ink2)),
        SizedBox(height: t.space.md),
        Row(children: <Widget>[
          Expanded(child: SecondaryButton(label: tr('Call'), icon: FluentIcons.call_24_filled, onPressed: onCall)),
          if (b.whatsapp) ...<Widget>[
            SizedBox(width: t.space.sm),
            Expanded(child: SecondaryButton(label: tr('WhatsApp'), icon: FluentIcons.chat_24_filled, onPressed: onWhatsApp)),
          ],
        ]),
        if (onDirections != null)
          Align(
            alignment: Alignment.centerLeft,
            child: TextButton.icon(
              onPressed: onDirections,
              icon: Icon(FluentIcons.directions_24_filled, color: t.colors.link),
              label: Text(tr('Directions'), style: t.type.label.copyWith(color: t.colors.link)),
            ),
          ),
      ]),
    );
  }
}

/// DirectoryNote is the honest line under a directory: HyperLocall takes no payment here.
class DirectoryNote extends StatelessWidget {
  /// Creates the note.
  const DirectoryNote({super.key});

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    return Row(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
      Icon(FluentIcons.info_24_regular, size: 18, color: t.colors.muted),
      SizedBox(width: t.space.xs),
      Expanded(
        child: Text(tr('You order and pay the store directly. HyperLocall does not take payment for this store.'),
            style: t.type.caption.copyWith(color: t.colors.ink2)),
      ),
    ]);
  }
}
