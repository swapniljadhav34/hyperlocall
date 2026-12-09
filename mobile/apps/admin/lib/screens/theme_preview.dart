// Theme Studio's centre pane: a phone frame that draws a sample screen of the chosen app with the
// pack being edited (Day or Night), using the kit's own widgets and theme, plus the selected
// animation slot playing as the app would play it (the pack's file, else the built-in art).

import 'package:flutter/material.dart';
import 'package:hl_kit/hl_kit.dart';

/// previewApps are the phone apps a pack can be previewed in.
const List<(String, String)> previewApps = <(String, String)>[('customer', 'Customer'), ('partner', 'Partner'), ('pilot', 'Pilot')];

/// defaultSlot is the animation a sample screen shows before a slot is chosen.
const Map<String, String> defaultSlot = <String, String>{
  'customer': 'cust.order.placed',
  'partner': 'partner.order.accepted',
  'pilot': 'pilot.duty.go_online',
};

/// previewTokens reads tokens for the preview: contrast and range problems are drawn anyway (the
/// checks panel lists them); a colour that is not #RRGGBB cannot be drawn and returns the reason.
(HlTokens?, String?) previewTokens(Map<String, dynamic> tokens) {
  try {
    return (HlTokens.fromJson(tokens, strict: false), null);
  } on FormatException catch (e) {
    return (null, e.message);
  }
}

/// PhonePreview draws one sample screen in a phone frame.
class PhonePreview extends StatelessWidget {
  /// Creates the preview.
  const PhonePreview({
    super.key,
    required this.tokens,
    required this.night,
    required this.app,
    required this.slot,
    required this.overrides,
    required this.animate,
    required this.replay,
  });

  /// tokens are the pack's tokens as edited.
  final Map<String, dynamic> tokens;

  /// night draws the Night palette.
  final bool night;

  /// app is customer, partner or pilot.
  final String app;

  /// slot is the animation key to play (null = the app's sample moment).
  final String? slot;

  /// overrides are the pack's animation files (slot key → file address).
  final Map<String, String> overrides;

  /// animate plays motion; off shows still frames and the built-in art (tests).
  final bool animate;

  /// replay changes to restart the animation.
  final int replay;

  @override
  Widget build(BuildContext context) {
    final HlThemeData console = context.hl;
    final (HlTokens? t, String? problem) = previewTokens(tokens);
    if (t == null) {
      return Center(
        key: const Key('preview-broken'),
        child: Padding(
          padding: EdgeInsets.all(console.space.lg),
          child: Text('The preview needs every colour written like #F4741C.\n$problem', style: console.type.body, textAlign: TextAlign.center),
        ),
      );
    }
    // A low tier ignores the pack's files: with animation off (tests) nothing is fetched.
    final HlThemeData data = HlThemeData(tokens: t, isNight: night, tier: animate ? DeviceTier.high : DeviceTier.low, reduceMotion: false);
    final String key = slot ?? defaultSlot[app]!;
    return Center(
      child: FittedBox(
        child: Container(
          key: const Key('phone-preview'),
          width: 360,
          height: 740,
          padding: const EdgeInsets.all(10),
          decoration: BoxDecoration(
            color: console.colors.ink,
            borderRadius: BorderRadius.circular(44),
            boxShadow: <BoxShadow>[BoxShadow(color: console.colors.shadow, blurRadius: 30, offset: const Offset(0, 14))],
          ),
          child: ClipRRect(
            borderRadius: BorderRadius.circular(36),
            child: TickerMode(
              enabled: animate,
              child: Theme(
                data: data.material(),
                child: HlTheme(
                  data: data,
                  child: LottieOverrides(
                    urls: overrides,
                    child: Material(
                      color: data.colors.canvas,
                      child: _SampleScreen(app: app, slot: key, replay: replay),
                    ),
                  ),
                ),
              ),
            ),
          ),
        ),
      ),
    );
  }
}

/// _SampleScreen is a believable screen of one app, built only from theme tokens and kit widgets.
class _SampleScreen extends StatelessWidget {
  const _SampleScreen({required this.app, required this.slot, required this.replay});

  /// app is customer, partner or pilot.
  final String app;

  /// slot is the animation to play.
  final String slot;

  /// replay restarts the animation when it changes.
  final int replay;

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    final Widget moment = HlCard(
      child: Column(children: <Widget>[
        HlLottie(key: ValueKey<String>('$slot#$replay'), catalogueKey: slot, size: 150),
        SizedBox(height: t.space.sm),
        Text(slot, style: t.type.caption, textAlign: TextAlign.center),
      ]),
    );
    final List<Widget> body = switch (app) {
      'partner' => _partner(t),
      'pilot' => _pilot(t),
      _ => _customer(t),
    };
    return ListView(
      padding: EdgeInsets.fromLTRB(t.space.lg, t.space.xl, t.space.lg, t.space.lg),
      physics: const ClampingScrollPhysics(),
      children: <Widget>[...body.take(2), SizedBox(height: t.space.md), moment, SizedBox(height: t.space.md), ...body.skip(2)],
    );
  }

  /// _customer is the home screen: address, search, service pills, a product and the main action.
  List<Widget> _customer(HlThemeData t) => <Widget>[
        Row(children: <Widget>[
          Expanded(
            child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
              Text('Home', style: t.type.heading),
              Text('Kothrud, Pune', style: t.type.caption),
            ]),
          ),
          StatusPill(text: '18 min', colour: t.colors.success, icon: Icons.bolt_rounded),
        ]),
        Padding(
          padding: EdgeInsets.only(top: t.space.md),
          child: Container(
            padding: EdgeInsets.symmetric(horizontal: t.space.md, vertical: t.space.sm + 2),
            decoration: BoxDecoration(color: t.colors.recess, borderRadius: BorderRadius.circular(t.radius.pill)),
            child: Row(children: <Widget>[
              Icon(Icons.search, color: t.colors.muted, size: 20),
              SizedBox(width: t.space.sm),
              Expanded(
                child: Text('Search milk, chargers, kurtas', maxLines: 1, overflow: TextOverflow.ellipsis, style: t.type.body.copyWith(color: t.colors.muted)),
              ),
            ]),
          ),
        ),
        Wrap(spacing: t.space.xs, runSpacing: t.space.xs, children: <Widget>[
          for (final (String key, String name) in <(String, String)>[('essentials', 'Essentials'), ('electronics', 'Electronics'), ('fashion', 'Fashion'), ('parcel', 'Parcel')])
            _TabPill(label: name, colour: t.colors.tab(key), active: key == 'essentials'),
        ]),
        SizedBox(height: t.space.md),
        HlCard(
          child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
            Text('Toned milk 500 ml', style: t.type.label),
            SizedBox(height: t.space.xs),
            Row(children: <Widget>[
              Text(formatRupees(2800), style: t.type.price),
              SizedBox(width: t.space.sm),
              Text('Only 3 left', style: t.type.caption.copyWith(color: t.colors.warning, fontWeight: FontWeight.w700)),
            ]),
            SizedBox(height: t.space.xs),
            const SellerLine(seller: 'Fresh Mart', store: 'Kothrud'),
            SizedBox(height: t.space.xs),
            Text('Return window: 2 days', style: t.type.caption.copyWith(color: t.colors.link)),
          ]),
        ),
        SizedBox(height: t.space.md),
        PrimaryPill(label: 'View basket', onPressed: () {}),
      ];

  /// _partner is the shop's Today page: a new order and a stock warning.
  List<Widget> _partner(HlThemeData t) => <Widget>[
        Text('Today', style: t.type.title),
        Text('Fresh Mart · Kothrud', style: t.type.caption),
        HlCard(
          child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
            Row(children: <Widget>[
              Expanded(child: Text('New order · 4 items', style: t.type.label)),
              StatusPill(text: 'Paid by UPI', colour: t.colors.success),
            ]),
            SizedBox(height: t.space.xs),
            Text('Pack by 6:20 pm', style: t.type.caption),
            SizedBox(height: t.space.md),
            Row(children: <Widget>[
              Expanded(child: SecondaryButton(label: 'Turn down', onPressed: () {}, compact: true)),
              SizedBox(width: t.space.sm),
              Expanded(child: SecondaryButton(label: 'Accept', onPressed: () {}, compact: true)),
            ]),
          ]),
        ),
        SizedBox(height: t.space.md),
        HlCard(
          child: Row(children: <Widget>[
            Icon(Icons.inventory_2_outlined, color: t.colors.danger),
            SizedBox(width: t.space.sm),
            Expanded(child: Text('Bread is running low (2 left)', style: t.type.body.copyWith(color: t.colors.danger))),
          ]),
        ),
      ];

  /// _pilot is the Duty page: online state, tokens and an offer.
  List<Widget> _pilot(HlThemeData t) => <Widget>[
        Text('On duty', style: t.type.title),
        Text('Bike · 42 tokens', style: t.type.caption),
        HlCard(
          child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
            Text('Delivery offer · 2.4 km', style: t.type.label),
            SizedBox(height: t.space.xs),
            Text('Uses 3 tokens · Parcel', style: t.type.caption),
            SizedBox(height: t.space.md),
            PrimaryPill(label: 'Take this job', onPressed: () {}),
          ]),
        ),
        SizedBox(height: t.space.md),
        HlCard(
          child: Row(children: <Widget>[
            Icon(Icons.payments_outlined, color: t.colors.warning),
            SizedBox(width: t.space.sm),
            Expanded(child: Text('Cash in hand near your limit', style: t.type.body.copyWith(color: t.colors.warning))),
          ]),
        ),
      ];
}

/// _TabPill is a service pill: filled with the tab colour when active, outlined otherwise.
class _TabPill extends StatelessWidget {
  const _TabPill({required this.label, required this.colour, required this.active});

  /// label is the service name.
  final String label;

  /// colour is the service's tab colour.
  final Color colour;

  /// active fills the pill.
  final bool active;

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    return Container(
      padding: EdgeInsets.symmetric(horizontal: t.space.md, vertical: t.space.xs + 2),
      decoration: BoxDecoration(
        color: active ? colour : t.colors.surface,
        borderRadius: BorderRadius.circular(t.radius.pill),
        border: Border.all(color: active ? colour : t.colors.hairline),
      ),
      child: Text(label, style: t.type.caption.copyWith(color: active ? t.colors.onColour(colour) : t.colors.ink, fontWeight: FontWeight.w700)),
    );
  }
}
