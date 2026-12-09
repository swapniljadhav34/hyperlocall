// Cards: the plain card, bento tiles (refs TILES / Cover Nest), policy & trust tiles (STYLING),
// stat cards (CARDS / Pharmacii), document cards with status, the coupon ticket, the seller line and
// the bill card that shows the server's bill exactly as priced.

import 'package:flutter/material.dart';

import '../api/models.dart';
import '../core/money.dart';
import '../motion/flow_lean.dart';
import '../motion/pressable.dart';
import 'buttons.dart';
import '../theme/hl_theme.dart';
import '../i18n/strings.dart';

/// HlCard is a rounded surface card with the theme's soft depth.
class HlCard extends StatelessWidget {
  /// Creates a card.
  const HlCard({super.key, required this.child, this.padding, this.onTap, this.colour, this.radius, this.semanticLabel});

  /// child is the content.
  final Widget child;

  /// padding inside (defaults to 16).
  final EdgeInsets? padding;

  /// onTap makes the card pressable.
  final VoidCallback? onTap;

  /// colour overrides the surface colour.
  final Color? colour;

  /// radius overrides the corner radius.
  final double? radius;

  /// semanticLabel names the card's action.
  final String? semanticLabel;

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final Widget body = Container(
      padding: padding ?? EdgeInsets.all(t.space.lg),
      decoration: BoxDecoration(color: colour ?? t.colors.surface, borderRadius: BorderRadius.circular(radius ?? t.radius.lg), boxShadow: t.softShadow),
      child: child,
    );
    // A tappable card tilts towards the finger; every card leans with the scroll.
    return Lean(
      child: onTap == null ? body : Pressable(onTap: onTap, semanticLabel: semanticLabel, feel: PressFeel.tile, radius: radius ?? t.radius.lg, child: body),
    );
  }
}

/// SectionHeader is a section title with an optional "See all".
class SectionHeader extends StatelessWidget {
  /// Creates a header.
  const SectionHeader({super.key, required this.title, this.action, this.onAction, this.subtitle});

  /// title is the heading.
  final String title;

  /// subtitle is an optional line under it.
  final String? subtitle;

  /// action is the link text ("See all").
  final String? action;

  /// onAction opens it.
  final VoidCallback? onAction;

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    return Padding(
      padding: EdgeInsets.fromLTRB(t.space.lg, t.space.xl, t.space.lg, t.space.md),
      child: Row(
        crossAxisAlignment: CrossAxisAlignment.end,
        children: <Widget>[
          Expanded(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: <Widget>[
                Semantics(header: true, child: Text(title, style: t.type.heading)),
                if (subtitle != null) Text(subtitle!, style: t.type.caption),
              ],
            ),
          ),
          if (action != null)
            Pressable(
              onTap: onAction,
              semanticLabel: '$action $title',
              child: Padding(
                padding: const EdgeInsets.symmetric(vertical: 8),
                child: Text(action!, style: t.type.label.copyWith(color: t.colors.link)),
              ),
            ),
        ],
      ),
    );
  }
}

/// BentoTile is a rounded tile of the bento grid: a tinted field, a title, a line and an icon or
/// picture. Tiles press-sink and spring.
class BentoTile extends StatelessWidget {
  /// Creates a tile.
  const BentoTile({
    super.key,
    required this.title,
    this.subtitle,
    this.icon,
    this.colour,
    this.onTap,
    this.image,
    this.dark = false,
    this.big = false,
    this.trailing,
  });

  /// title is the tile's main words (or a big number).
  final String title;

  /// subtitle is the line under it.
  final String? subtitle;

  /// icon is a 3D-style glyph shown in a soft disc.
  final IconData? icon;

  /// colour tints the tile.
  final Color? colour;

  /// onTap opens it.
  final VoidCallback? onTap;

  /// image is an optional picture filling the tile's corner.
  final Widget? image;

  /// dark draws a charcoal tile (ref Cover Nest "Next payment").
  final bool dark;

  /// big uses the large number style for the title.
  final bool big;

  /// trailing is an optional widget at the top right.
  final Widget? trailing;

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final Color base = colour ?? t.colors.accent;
    final Color fill = dark ? t.colors.ink : t.colors.tint(base, 0.14);
    final Color ink = dark ? t.colors.canvas : t.colors.ink;
    return Lean(
      child: Pressable(
        onTap: onTap,
        semanticLabel: subtitle == null ? title : '$title, $subtitle',
        feel: PressFeel.tile,
        radius: t.radius.lg,
        child: Container(
          decoration: BoxDecoration(color: fill, borderRadius: BorderRadius.circular(t.radius.lg)),
          clipBehavior: Clip.antiAlias,
          child: Stack(
            children: <Widget>[
              if (image != null) Positioned(right: -6, bottom: -6, width: 110, height: 110, child: image!),
              Padding(
                padding: EdgeInsets.all(t.space.lg),
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: <Widget>[
                    Row(
                      children: <Widget>[
                        if (icon != null) Glyph3D(icon: icon!, colour: base, size: 40),
                        const Spacer(),
                        ?trailing,
                      ],
                    ),
                    const Spacer(),
                    Text(
                      title,
                      maxLines: 2,
                      overflow: TextOverflow.ellipsis,
                      style: (big ? t.type.title : t.type.heading).copyWith(color: ink),
                    ),
                    if (subtitle != null)
                      Text(
                        subtitle!,
                        maxLines: 2,
                        overflow: TextOverflow.ellipsis,
                        style: t.type.caption.copyWith(color: ink.withValues(alpha: 0.72)),
                      ),
                  ],
                ),
              ),
            ],
          ),
        ),
      ),
    );
  }
}

/// Glyph3D is the soft "3D-style" icon (theme icons = 3d): a glossy disc with a highlight and a
/// drop shadow behind the glyph. Drawn in code, so it costs nothing and follows the theme colours.
class Glyph3D extends StatelessWidget {
  /// Creates a glyph.
  const Glyph3D({super.key, required this.icon, required this.colour, this.size = 44});

  /// icon is the symbol.
  final IconData icon;

  /// colour is the disc colour.
  final Color colour;

  /// size is the disc's diameter.
  final double size;

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    if (t.tokens.icons != '3d') {
      return SizedBox(
        width: size,
        height: size,
        child: Icon(icon, color: colour, size: size * 0.6),
      );
    }
    final Color light = Color.lerp(colour, t.colors.surface, 0.45)!;
    return Container(
      width: size,
      height: size,
      decoration: BoxDecoration(
        shape: BoxShape.circle,
        gradient: RadialGradient(center: const Alignment(-0.35, -0.45), radius: 0.95, colors: <Color>[light, colour]),
        boxShadow: <BoxShadow>[BoxShadow(color: colour.withValues(alpha: 0.38), blurRadius: size * 0.35, offset: Offset(0, size * 0.16))],
      ),
      child: Icon(
        icon,
        size: size * 0.52,
        color: t.colors.onColour(colour),
        shadows: <Shadow>[Shadow(color: t.colors.shadow, blurRadius: 4, offset: const Offset(0, 1))],
      ),
    );
  }
}

/// PolicyTile is a clean rounded trust tile (STYLING / Cover Nest): Return window, Cancellation,
/// Booking guarantee, Declared value cover. Plain facts only — never pressure.
class PolicyTile extends StatelessWidget {
  /// Creates a tile.
  const PolicyTile({super.key, required this.icon, required this.title, required this.body, this.colour, this.onTap});

  /// icon is the policy's symbol.
  final IconData icon;

  /// title is like "7-day returns".
  final String title;

  /// body is the plain rule.
  final String body;

  /// colour tints the icon.
  final Color? colour;

  /// onTap opens the full policy.
  final VoidCallback? onTap;

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    return HlCard(
      onTap: onTap,
      semanticLabel: '$title. $body',
      padding: EdgeInsets.all(t.space.md),
      child: Row(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: <Widget>[
          Glyph3D(icon: icon, colour: colour ?? t.colors.success, size: 38),
          SizedBox(width: t.space.md),
          Expanded(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: <Widget>[
                Text(title, style: t.type.label),
                const SizedBox(height: 2),
                Text(body, style: t.type.caption.copyWith(color: t.colors.ink2)),
              ],
            ),
          ),
          if (onTap != null) Icon(Icons.chevron_right_rounded, color: t.colors.muted),
        ],
      ),
    );
  }
}

/// StatCard is a dashboard stat (ref Pharmacii): a label with an icon, a big number, a change line
/// and an optional progress bar.
class StatCard extends StatelessWidget {
  /// Creates a stat card.
  const StatCard({super.key, required this.label, required this.value, this.unit, this.note, this.icon, this.progress, this.onTap, this.highlight = false});

  /// label names the stat.
  final String label;

  /// value is the number as text.
  final String value;

  /// unit follows the number ("orders").
  final String? unit;

  /// note is a quiet line ("+12% from yesterday").
  final String? note;

  /// icon is the stat's symbol.
  final IconData? icon;

  /// progress is 0–1 for a bar, or null.
  final double? progress;

  /// onTap opens the detail.
  final VoidCallback? onTap;

  /// highlight draws it on the accent (the stat that needs attention).
  final bool highlight;

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final Color ink = highlight ? t.colors.onAccent : t.colors.ink;
    return HlCard(
      onTap: onTap,
      colour: highlight ? t.colors.accent : null,
      semanticLabel: '$label $value ${unit ?? ''}',
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        mainAxisSize: MainAxisSize.min,
        children: <Widget>[
          Row(
            children: <Widget>[
              if (icon != null)
                Container(
                  width: 36,
                  height: 36,
                  decoration: BoxDecoration(
                    shape: BoxShape.circle,
                    border: Border.all(color: ink.withValues(alpha: 0.15)),
                  ),
                  child: Icon(icon, size: 18, color: ink),
                ),
              SizedBox(width: t.space.sm),
              Expanded(
                child: Text(label, style: t.type.label.copyWith(color: ink)),
              ),
              if (onTap != null) Icon(Icons.north_east_rounded, size: 18, color: ink),
            ],
          ),
          SizedBox(height: t.space.md),
          Row(
            crossAxisAlignment: CrossAxisAlignment.baseline,
            textBaseline: TextBaseline.alphabetic,
            children: <Widget>[
              // The number shrinks to fit a narrow tile instead of being cut off.
              Flexible(
                child: FittedBox(
                  fit: BoxFit.scaleDown,
                  alignment: Alignment.centerLeft,
                  child: Text(value, maxLines: 1, style: t.type.bigNumber.copyWith(color: ink)),
                ),
              ),
              if (unit != null) ...<Widget>[SizedBox(width: t.space.xs), Text(unit!, style: t.type.body.copyWith(color: ink.withValues(alpha: 0.7)))],
            ],
          ),
          if (note != null) Text(note!, style: t.type.caption.copyWith(color: ink.withValues(alpha: 0.75))),
          if (progress != null) ...<Widget>[
            SizedBox(height: t.space.md),
            ClipRRect(
              borderRadius: BorderRadius.circular(t.radius.pill),
              child: LinearProgressIndicator(
                value: progress!.clamp(0, 1),
                minHeight: 8,
                backgroundColor: ink.withValues(alpha: 0.1),
                color: highlight ? t.colors.onAccent : t.colors.success,
              ),
            ),
          ],
        ],
      ),
    );
  }
}

/// DocStatus is a document's review state.
enum DocStatus {
  /// missing: not uploaded yet.
  missing,

  /// review: uploaded, waiting for review.
  review,

  /// verified: accepted.
  verified,

  /// rejected: needs a new upload.
  rejected,

  /// expiring: valid but expiring soon.
  expiring,
}

/// docStatusFrom maps the server's words to a status.
DocStatus docStatusFrom(String s) => switch (s) {
  'verified' || 'approved' => DocStatus.verified,
  'pending' || 'submitted' || 'review' || 'in_review' => DocStatus.review,
  'rejected' => DocStatus.rejected,
  'expiring' => DocStatus.expiring,
  _ => DocStatus.missing,
};

/// DocumentCard is a document or licence with its status (ref 47).
class DocumentCard extends StatelessWidget {
  /// Creates a card.
  const DocumentCard({super.key, required this.title, required this.status, this.detail, this.onTap});

  /// title is the document's name.
  final String title;

  /// status is its review state.
  final DocStatus status;

  /// detail is a line like "Expires 12 Mar 2027" or the rejection reason.
  final String? detail;

  /// onTap uploads or opens it.
  final VoidCallback? onTap;

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final (String word, Color colour, IconData icon) = switch (status) {
      DocStatus.verified => (tr('Verified'), t.colors.success, Icons.verified_rounded),
      DocStatus.review => (tr('In review'), t.colors.warning, Icons.hourglass_top_rounded),
      DocStatus.rejected => (tr('Upload again'), t.colors.danger, Icons.error_outline_rounded),
      DocStatus.expiring => (tr('Expiring soon'), t.colors.warning, Icons.schedule_rounded),
      DocStatus.missing => (tr('Not uploaded'), t.colors.muted, Icons.upload_file_rounded),
    };
    return HlCard(
      onTap: onTap,
      semanticLabel: '$title, $word',
      child: Row(
        children: <Widget>[
          Glyph3D(icon: Icons.description_rounded, colour: colour, size: 42),
          SizedBox(width: t.space.md),
          Expanded(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: <Widget>[
                Text(title, style: t.type.label),
                if (detail != null) Text(detail!, style: t.type.caption),
              ],
            ),
          ),
          StatusPill(text: word, colour: colour, icon: icon),
        ],
      ),
    );
  }
}

/// StatusPill is a small coloured status word.
class StatusPill extends StatelessWidget {
  /// Creates a pill.
  const StatusPill({super.key, required this.text, required this.colour, this.icon});

  /// text is the status word.
  final String text;

  /// colour tints it.
  final Color colour;

  /// icon is optional.
  final IconData? icon;

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 5),
      decoration: BoxDecoration(color: t.colors.tint(colour, 0.14), borderRadius: BorderRadius.circular(t.radius.pill)),
      child: Row(
        mainAxisSize: MainAxisSize.min,
        children: <Widget>[
          if (icon != null) ...<Widget>[Icon(icon, size: 13, color: colour), const SizedBox(width: 4)],
          // Flexible: a long status at large text sizes ends in "…" instead of overflowing.
          Flexible(
            child: Text(
              text,
              maxLines: 1,
              overflow: TextOverflow.ellipsis,
              style: t.type.caption.copyWith(color: colour, fontWeight: FontWeight.w800),
            ),
          ),
        ],
      ),
    );
  }
}

/// SellerLine names the seller (always shown on product, basket, order and invoice).
class SellerLine extends StatelessWidget {
  /// Creates the line.
  const SellerLine({super.key, required this.seller, this.store, this.onDark = false});

  /// seller is the legal seller.
  final String seller;

  /// store is the store's name, when different.
  final String? store;

  /// onDark draws it on a studio stage.
  final bool onDark;

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final Color c = onDark ? t.colors.onStudio.withValues(alpha: 0.75) : t.colors.muted;
    final String text = store != null && store!.isNotEmpty && store != seller ? tr('Sold by {seller} · {store}', {'seller': seller, 'store': store}) : tr('Sold by {seller}', {'seller': seller});
    return Row(
      mainAxisSize: MainAxisSize.min,
      children: <Widget>[
        Icon(Icons.storefront_rounded, size: 13, color: c),
        const SizedBox(width: 4),
        Flexible(
          child: Text(
            text,
            maxLines: 1,
            overflow: TextOverflow.ellipsis,
            style: t.type.caption.copyWith(color: c),
          ),
        ),
      ],
    );
  }
}

/// CouponTicket is a coupon with a perforated edge.
class CouponTicket extends StatelessWidget {
  /// Creates a ticket.
  const CouponTicket({super.key, required this.code, required this.line, required this.applied, required this.onTap});

  /// code is the coupon code.
  final String code;

  /// line explains it.
  final String line;

  /// applied is true when it is on the bill.
  final bool applied;

  /// onTap applies or removes it.
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    return CustomPaint(
      foregroundPainter: _PerforationPainter(colour: t.colors.canvas),
      child: HlCard(
        padding: EdgeInsets.symmetric(horizontal: t.space.xl, vertical: t.space.md),
        child: Row(
          children: <Widget>[
            Icon(Icons.local_offer_rounded, color: t.colors.sale),
            SizedBox(width: t.space.md),
            Expanded(
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: <Widget>[
                  Text(code, style: t.type.label),
                  Text(line, style: t.type.caption),
                ],
              ),
            ),
            SecondaryButton(label: applied ? tr('Remove') : tr('Apply'), compact: true, onPressed: onTap),
          ],
        ),
      ),
    );
  }
}

/// _PerforationPainter cuts half-circles into the ticket's sides.
class _PerforationPainter extends CustomPainter {
  /// Creates the painter.
  _PerforationPainter({required this.colour});

  /// colour is the page colour that "cuts" the edge.
  final Color colour;

  @override
  void paint(Canvas canvas, Size size) {
    // paint fills the notches with the page colour.
    final Paint paint = Paint()..color = colour;
    // radius is each notch's size.
    const double radius = 9;
    canvas.drawCircle(Offset(0, size.height / 2), radius, paint);
    canvas.drawCircle(Offset(size.width, size.height / 2), radius, paint);
  }

  @override
  bool shouldRepaint(_PerforationPainter old) => old.colour != colour;
}

/// BillCard shows the server's bill exactly: items, fees (with "₹25 → FREE" when waived), GST, coins,
/// earlier dues, rounding and the total. Nothing here is computed on the phone.
class BillCard extends StatelessWidget {
  /// Creates the card.
  const BillCard({super.key, required this.bill});

  /// bill is the server's quote.
  final Bill bill;

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    // row draws one line of the bill.
    Widget row(String label, String value, {Color? colour, bool bold = false, String? strike}) => Padding(
      padding: const EdgeInsets.symmetric(vertical: 5),
      child: Row(
        children: <Widget>[
          Expanded(
            child: Text(label, style: (bold ? t.type.label : t.type.body).copyWith(color: bold ? t.colors.ink : t.colors.ink2)),
          ),
          if (strike != null) ...<Widget>[Text(strike, style: t.type.caption.copyWith(decoration: TextDecoration.lineThrough)), SizedBox(width: t.space.xs)],
          Text(value, style: (bold ? t.type.price : t.type.label).copyWith(color: colour ?? t.colors.ink)),
        ],
      ),
    );
    return HlCard(
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: <Widget>[
          Text(tr('Bill details'), style: t.type.heading),
          SizedBox(height: t.space.sm),
          row(tr('Items'), formatRupees(bill.itemTotalPaise), strike: bill.mrpTotalPaise > bill.itemTotalPaise ? formatRupees(bill.mrpTotalPaise) : null),
          if (bill.discountPaise > 0)
            row(bill.couponCode.isEmpty ? tr('Coupon') : tr('Coupon ({code})', {'code': bill.couponCode}), formatRupees(-bill.discountPaise), colour: t.colors.success),
          for (final FeeLine f in bill.fees)
            row(
              f.paidTo == 'pilot' ? tr('{label} (pay the delivery partner)', {'label': f.label}) : f.label,
              f.amountPaise == 0 && f.originalPaise > 0 ? 'FREE' : formatRupees(f.amountPaise),
              colour: f.amountPaise == 0 && f.originalPaise > 0 ? t.colors.success : null,
              strike: f.originalPaise > f.amountPaise ? formatRupees(f.originalPaise) : null,
            ),
          if (bill.taxPaise > 0) row('GST', formatRupees(bill.taxPaise)),
          if (bill.tipPaise > 0) row(tr('Tip for your delivery partner'), formatRupees(bill.tipPaise)),
          if (bill.coinsPaise > 0) row(tr('HL Coins'), formatRupees(-bill.coinsPaise), colour: t.colors.success),
          if (bill.previousDuesPaise > 0) row(tr('Earlier cancellation charge'), formatRupees(bill.previousDuesPaise), colour: t.colors.warning),
          if (bill.roundingPaise != 0) row(tr('Rounding'), formatRupees(bill.roundingPaise)),
          Divider(color: t.colors.hairline, height: t.space.lg),
          row(tr('To pay'), formatRupees(bill.totalPaise), bold: true),
          if (bill.pilotAtDoorPaise > 0 && bill.storeTotalPaise > 0) ...<Widget>[
            SizedBox(height: t.space.xs),
            Text(
              tr('{amount} to the store · {amount2} to the delivery partner at your door', {'amount': formatRupees(bill.storeTotalPaise), 'amount2': formatRupees(bill.pilotAtDoorPaise)}),
              style: t.type.caption,
            ),
          ],
          for (final Map<String, dynamic> tax in bill.taxes.where((Map<String, dynamic> x) => x['included'] == true).take(1))
            Padding(
              padding: EdgeInsets.only(top: t.space.xs),
              child: Text(tr('Item prices include GST ({tax}).', {'tax': tax['label'] ?? 'GST'}), style: t.type.caption),
            ),
        ],
      ),
    );
  }
}

/// SavingsBanner is the "You saved ₹…" strip (only when the server says there are savings).
class SavingsBanner extends StatelessWidget {
  /// Creates the banner.
  const SavingsBanner({super.key, required this.savingsPaise});

  /// savingsPaise is the server's savings figure.
  final int savingsPaise;

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    if (savingsPaise <= 0) {
      return const SizedBox.shrink();
    }
    return Container(
      padding: EdgeInsets.symmetric(horizontal: t.space.lg, vertical: t.space.md),
      decoration: BoxDecoration(color: t.colors.tint(t.colors.success, 0.14), borderRadius: BorderRadius.circular(t.radius.md)),
      child: Row(
        children: <Widget>[
          Icon(Icons.savings_rounded, color: t.colors.success),
          SizedBox(width: t.space.sm),
          Expanded(
            child: Text(tr('You saved {amount} on this order', {'amount': formatRupees(savingsPaise)}), style: t.type.label.copyWith(color: t.colors.success)),
          ),
        ],
      ),
    );
  }
}
