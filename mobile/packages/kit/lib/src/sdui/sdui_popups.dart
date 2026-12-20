// Studio popups and tips. A banner block whose variant is "popup" or "tip" is not drawn in the page:
// a popup opens over the page when it loads (a photo or video, a mascot, a headline, a big button;
// for merchandising and promotions), a tip is a small card with a pointer. Each is its own section:
// what it shows inside is its own pieces ("Build your own" legos in props.root), never the
// sections after it. How often one person sees it is the block's "frequency": once, daily (the
// default) or every_visit.

import 'package:fluentui_system_icons/fluentui_system_icons.dart';
import 'package:flutter/material.dart';
import 'package:go_router/go_router.dart';

import '../api/api_client.dart';
import '../api/models.dart';
import '../i18n/strings.dart';
import '../mascot/mascot_view.dart';
import '../mascot/poses.dart';
import '../motion/pressable.dart';
import '../theme/hl_theme.dart';
import '../widgets/hl_media.dart';
import 'product_card.dart';
import 'sdui_blocks.dart';
import 'sdui_host.dart';
import 'sdui_models.dart';
import 'sdui_repo.dart';
import 'lego_section.dart';
import 'studio_motion.dart';

/// isOverlayBlock says whether [b] opens over the page (popup) or floats as a tip, instead of being
/// drawn in the page.
bool isOverlayBlock(SduiBlock b) => b.type == 'inline_contextual_banner' && (b.str('variant') == 'popup' || b.str('variant') == 'tip');

/// overlayGroups lists the popup or tip blocks of [variant], each in a group of its own. The
/// sections after a popup stay in the page: a popup carries only its own pieces.
List<List<SduiBlock>> overlayGroups(List<SduiBlock> blocks, String variant) => <List<SduiBlock>>[
  for (final SduiBlock b in blocks)
    if (isOverlayBlock(b) && b.str('variant') == variant) <SduiBlock>[b],
];

/// insideLegos draws a banner's, popup's or tip's own pieces (props.root), or null when it has none.
Widget? insideLegos(SduiBlock b, Hydration? data) {
  final Map<String, dynamic> root = asMap(b.props['root']);
  if (root.isEmpty) {
    return null;
  }
  return Lego(node: root, block: b, data: data ?? Hydration.empty, path: 'r');
}

/// mascotMotionOf is the mascot movement for a banner's "motion".
MascotMotion mascotMotionOf(String m) => switch (m) {
  'none' => MascotMotion.still,
  'bounce' || 'pop' => MascotMotion.bounce,
  'spin' || 'pulse' => MascotMotion.wave,
  _ => MascotMotion.float,
};

/// overlayDue says whether the overlay [b] may show now under its frequency, given where it was
/// last seen ([page] keeps one page's popup apart from the same block on another).
Future<bool> overlayDue(SduiRepo repo, SduiBlock b, String page) async {
  final String freq = b.str('frequency').isEmpty ? 'daily' : b.str('frequency');
  if (freq == 'every_visit') {
    return true;
  }
  final String? last = await repo.cache.read(_seenKey(b, page));
  if (last == null) {
    return true;
  }
  if (freq == 'once') {
    return false;
  }
  final DateTime? at = DateTime.tryParse(last);
  final DateTime now = DateTime.now();
  return at == null || at.year != now.year || at.month != now.month || at.day != now.day;
}

/// markOverlaySeen remembers that [b] was shown now.
Future<void> markOverlaySeen(SduiRepo repo, SduiBlock b, String page) => repo.cache.write(_seenKey(b, page), DateTime.now().toIso8601String());

// The key changes when the Studio edits the block (its props), so an edited ad shows again.
String _seenKey(SduiBlock b, String page) => 'sdui.seen.$page.${b.id}.${b.props.toString().hashCode}';

/// appNavigatorContext is the app's own top navigator: the router's, when there is one. A popup
/// opened there covers the whole app. (The plain "root navigator" is the outermost one, which in
/// the Studio is the console's, outside the phone and its router.)
BuildContext appNavigatorContext(BuildContext context) {
  final NavigatorState? nav = GoRouter.maybeOf(context)?.routerDelegate.navigatorKey.currentState;
  return nav?.context ?? Navigator.of(context, rootNavigator: true).context;
}

/// showStudioPopup opens [group] (a popup block and the blocks to draw inside it) over the page.
Future<void> showStudioPopup(BuildContext context, List<SduiBlock> group, {Map<String, Hydration> hydrated = const <String, Hydration>{}}) {
  final SduiHost? host = SduiHost.maybeOf(context);
  return showGeneralDialog<void>(
    context: appNavigatorContext(context),
    useRootNavigator: false,
    barrierDismissible: true,
    barrierLabel: tr('Close'),
    barrierColor: HlBrand.indigo.withValues(alpha: 0.55),
    transitionDuration: const Duration(milliseconds: 320),
    pageBuilder: (BuildContext ctx, _, _) {
      final Widget card = StudioPopupCard(group: group, hydrated: hydrated, onClose: () => Navigator.of(ctx).pop());
      return host == null ? card : host.copyWith(child: card);
    },
    transitionBuilder: (BuildContext ctx, Animation<double> a, _, Widget child) {
      final Animation<double> curved = CurvedAnimation(parent: a, curve: Curves.easeOutBack, reverseCurve: Curves.easeIn);
      return FadeTransition(opacity: a, child: ScaleTransition(scale: Tween<double>(begin: 0.86, end: 1).animate(curved), child: child));
    },
  );
}

/// StudioPopupCard is the popup: a tall rounded card with the photo (or the theme gradient and the
/// mascot) behind a headline, any inside blocks on a white sheet, and a big button at the foot.
class StudioPopupCard extends StatelessWidget {
  /// Creates the card.
  const StudioPopupCard({super.key, required this.group, required this.onClose, this.hydrated = const <String, Hydration>{}});

  /// group is the popup block and the blocks drawn inside it.
  final List<SduiBlock> group;

  /// hydrated is the data for the inside blocks, when already known.
  final Map<String, Hydration> hydrated;

  /// onClose closes the popup.
  final VoidCallback onClose;

  @override
  Widget build(BuildContext context) {
    final SduiBlock b = group.first;
    final ScreenTheme theme = SduiHost.maybeOf(context)?.theme ?? ScreenTheme.brand;
    final MediaView? media = MediaView.fromJson(b.props['media']);
    final Color? bg = parseHex(b.str('bg')), bgEnd = parseHex(b.str('bg_end'));
    final List<Color> g = bg != null ? <Color>[bg, bgEnd ?? bg] : (theme.gradient.length >= 2 ? theme.gradient : HlBrand.header);
    final Color titleColour = parseHex(b.str('title_color')) ?? (media != null ? HlBrand.indigo : Colors.white);
    final Color? ctaBg = parseHex(b.str('cta_bg'));
    final Color ctaText = parseHex(b.str('cta_text_color')) ?? Colors.white;
    final Widget? legos = insideLegos(b, hydrated[b.id]);
    // With pieces inside, the button shows only when the Studio gave it words.
    final String cta = b.text('cta').isNotEmpty ? b.text('cta') : (legos == null ? tr('Shop now') : '');
    final Size screen = MediaQuery.sizeOf(context);
    final double w = (screen.width - 40).clamp(260.0, 400.0);
    final String mascot = b.str('mascot');
    final String title = b.text('title'), sub = b.text('subtitle');
    final bool hero = media != null || title.isNotEmpty || legos == null || mascot.isNotEmpty;
    void go() {
      onClose();
      final SduiAction? a = b.action;
      if (a != null) {
        runStudioAction(context, a);
      }
    }

    final Widget? button = cta.isEmpty ? null : _PopupButton(label: cta, bg: ctaBg, text: ctaText, onTap: go);
    final Widget top = AspectRatio(
      aspectRatio: legos == null ? 0.78 : 1.3,
      child: Stack(fit: StackFit.expand, children: <Widget>[
        if (media != null) StudioMotion(kind: b.str('motion') == 'float' ? 'none' : b.str('motion'), child: HlMedia(media, large: true, fit: BoxFit.cover)),
        if (media == null || mascot.isNotEmpty)
          Align(
            alignment: const Alignment(0, 0.55),
            child: MascotView(pose: mascot.isEmpty ? MascotPose.festiveSale : mascot, size: w * (legos == null ? 0.62 : 0.42), motion: mascotMotionOf(b.str('motion'))),
          ),
        Positioned(
          left: 20,
          right: 20,
          top: 22,
          child: Column(children: <Widget>[
            if (title.isNotEmpty) Text(title, textAlign: TextAlign.center, maxLines: 3, style: TextStyle(color: titleColour, fontSize: 28, fontWeight: FontWeight.w800, height: 1.12, letterSpacing: -0.5)),
            if (sub.isNotEmpty)
              Padding(
                padding: const EdgeInsets.only(top: 6),
                child: Text(sub, textAlign: TextAlign.center, maxLines: 2, style: TextStyle(color: titleColour.withValues(alpha: 0.85), fontSize: 14, fontWeight: FontWeight.w600)),
              ),
          ]),
        ),
        if (legos == null && button != null) Positioned(left: 16, right: 16, bottom: 16, child: button),
      ]),
    );
    return Center(
      child: Material(
        type: MaterialType.transparency,
        child: SizedBox(
          width: w,
          child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.end, children: <Widget>[
            Semantics(
              button: true,
              label: tr('Close'),
              child: Pressable(
                onTap: onClose,
                child: Container(
                  width: 36,
                  height: 36,
                  margin: const EdgeInsets.only(bottom: 10),
                  decoration: BoxDecoration(color: Colors.black.withValues(alpha: 0.45), shape: BoxShape.circle),
                  child: const Icon(FluentIcons.dismiss_20_filled, color: Colors.white, size: 18),
                ),
              ),
            ),
            // The card scrolls when what it holds is taller than the screen.
            ConstrainedBox(
              constraints: BoxConstraints(maxHeight: screen.height * 0.8),
              child: StudioMotion(
                kind: b.str('enter'),
                child: ClipRRect(
                  borderRadius: BorderRadius.circular(28),
                  child: DecoratedBox(
                    decoration: BoxDecoration(gradient: LinearGradient(begin: Alignment.topCenter, end: Alignment.bottomCenter, colors: g)),
                    child: SingleChildScrollView(
                      child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
                        if (hero) top,
                        if (legos != null)
                          ColoredBox(
                            color: hero ? context.hl.colors.surface : Colors.transparent,
                            child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
                              legos,
                              if (button != null) Padding(padding: const EdgeInsets.fromLTRB(16, 4, 16, 16), child: button),
                            ]),
                          ),
                      ]),
                    ),
                  ),
                ),
              ),
            ),
          ]),
        ),
      ),
    );
  }
}

class _PopupButton extends StatelessWidget {
  const _PopupButton({required this.label, required this.bg, required this.text, required this.onTap});
  final String label;
  final Color? bg;
  final Color text;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) => Semantics(
        button: true,
        label: label,
        child: Pressable(
          onTap: onTap,
          child: Container(
            height: 56,
            alignment: Alignment.center,
            decoration: BoxDecoration(
              color: bg,
              gradient: bg == null ? const LinearGradient(colors: <Color>[ctaStart, ctaEnd]) : null,
              borderRadius: BorderRadius.circular(18),
              boxShadow: <BoxShadow>[BoxShadow(color: Colors.black.withValues(alpha: 0.18), blurRadius: 14, offset: const Offset(0, 6))],
            ),
            child: Text(label, style: TextStyle(color: text, fontSize: 17, fontWeight: FontWeight.w800)),
          ),
        ),
      );
}

/// StudioTip is a small card with a pointer: a mascot, a headline and a line, a close button, and
/// any blocks after the tip (products, special offers) inside it. Tapping the headline runs the
/// tip's action.
class StudioTip extends StatelessWidget {
  /// Creates the tip.
  const StudioTip({super.key, required this.group, required this.onClose, this.hydrated = const <String, Hydration>{}, this.pointerRight = 44, this.pointerDown = true});

  /// group is the tip block and the blocks drawn inside it.
  final List<SduiBlock> group;

  /// hydrated is the data for the inside blocks, when already known.
  final Map<String, Hydration> hydrated;

  /// onClose hides the tip.
  final VoidCallback onClose;

  /// pointerRight is how far from the right edge the pointer sits.
  final double pointerRight;

  /// pointerDown draws the pointer under the card (else above it).
  final bool pointerDown;

  @override
  Widget build(BuildContext context) {
    final SduiBlock b = group.first;
    final HlColors c = context.hl.colors;
    final Widget pointer = Padding(
      padding: EdgeInsets.only(right: pointerRight),
      child: CustomPaint(size: const Size(20, 10), painter: _Pointer(c.surface, down: pointerDown)),
    );
    final Widget card = Material(
      color: c.surface,
      borderRadius: BorderRadius.circular(20),
      clipBehavior: Clip.antiAlias,
      elevation: 0,
      child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
        Pressable(
          onTap: () {
            onClose();
            runStudioAction(context, b.action);
          },
          child: Container(
            padding: const EdgeInsets.fromLTRB(14, 10, 4, 10),
            decoration: const BoxDecoration(gradient: LinearGradient(colors: <Color>[HlBrand.lavender, Colors.white], begin: Alignment.topCenter, end: Alignment.bottomCenter)),
            child: Row(children: <Widget>[
              Expanded(
                child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: <Widget>[
                  Text(b.text('title'), maxLines: 2, style: TextStyle(color: parseHex(b.str('title_color')) ?? c.ink, fontSize: 17, fontWeight: FontWeight.w900, height: 1.15)),
                  if (b.text('subtitle').isNotEmpty)
                    Padding(padding: const EdgeInsets.only(top: 2), child: Text(b.text('subtitle'), maxLines: 2, style: TextStyle(color: c.muted, fontSize: 12.5))),
                ]),
              ),
              if (b.str('mascot').isNotEmpty) MascotView(pose: b.str('mascot'), size: 52, motion: MascotMotion.float),
              IconButton(tooltip: tr('Close'), onPressed: onClose, icon: Icon(FluentIcons.dismiss_circle_24_filled, color: c.muted)),
            ]),
          ),
        ),
        ?insideLegos(b, hydrated[b.id]),
      ]),
    );
    return DecoratedBox(
      decoration: BoxDecoration(borderRadius: BorderRadius.circular(20), boxShadow: <BoxShadow>[BoxShadow(color: HlBrand.indigo.withValues(alpha: 0.22), blurRadius: 24, offset: const Offset(0, 8))]),
      child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.end, children: <Widget>[
        if (!pointerDown) pointer,
        card,
        if (pointerDown) pointer,
      ]),
    );
  }
}

class _Pointer extends CustomPainter {
  _Pointer(this.colour, {required this.down});
  final Color colour;
  final bool down;

  @override
  void paint(Canvas canvas, Size size) {
    final Path p = down
        ? (Path()
          ..moveTo(0, 0)
          ..lineTo(size.width, 0)
          ..lineTo(size.width / 2, size.height)
          ..close())
        : (Path()
          ..moveTo(0, size.height)
          ..lineTo(size.width, size.height)
          ..lineTo(size.width / 2, 0)
          ..close());
    canvas.drawPath(p, Paint()..color = colour);
  }

  @override
  bool shouldRepaint(_Pointer old) => old.colour != colour || old.down != down;
}

/// StudioQuiet stops pages under it from opening their popups by themselves. The Studio phone
/// puts it around the app while editing, so an ad does not keep covering the page; the owner opens
/// a popup by choosing it.
class StudioQuiet extends InheritedWidget {
  /// Creates the switch.
  const StudioQuiet({super.key, required this.quiet, required super.child});

  /// quiet is true while popups must not open by themselves.
  final bool quiet;

  /// of is true under a quiet Studio phone.
  static bool of(BuildContext context) => context.dependOnInheritedWidgetOfExactType<StudioQuiet>()?.quiet ?? false;

  @override
  bool updateShouldNotify(StudioQuiet old) => old.quiet != quiet;
}

/// PagePopups opens a page's due popup once the page has loaded: the first popup group in the page
/// itself, else the one in [slotKey] (the home ad). It draws nothing in the page.
class PagePopups extends StatefulWidget {
  /// Creates the trigger.
  const PagePopups({super.key, required this.page, this.screen, this.slotKey});

  /// page names where the popup shows (its frequency is counted per page).
  final String page;

  /// screen is the loaded page (null while loading).
  final SduiScreen? screen;

  /// slotKey is a slot whose popup shows when the page has none of its own.
  final String? slotKey;

  @override
  State<PagePopups> createState() => _PagePopupsState();
}

class _PagePopupsState extends State<PagePopups> {
  String _done = '';

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    _maybe();
  }

  @override
  void didUpdateWidget(PagePopups old) {
    super.didUpdateWidget(old);
    _maybe();
  }

  Future<void> _maybe() async {
    final SduiScreen? s = widget.screen;
    if (s == null || StudioQuiet.of(context)) {
      return;
    }
    final String key = '${widget.page}@${s.version}';
    if (_done == key) {
      return;
    }
    _done = key;
    final SduiHost? host = SduiHost.maybeOf(context);
    if (host == null) {
      return;
    }
    List<List<SduiBlock>> groups = overlayGroups(s.blocks, 'popup');
    Map<String, Hydration> hydrated = s.hydrated;
    if (groups.isEmpty && widget.slotKey != null) {
      try {
        final SlotAnswer a = await host.repo.slot(widget.slotKey!, host.place, const <String, dynamic>{});
        groups = overlayGroups(a.blocks, 'popup');
        hydrated = a.hydrated;
      } on Object {
        return;
      }
    }
    for (final List<SduiBlock> g in groups) {
      if (await overlayDue(host.repo, g.first, widget.page)) {
        if (!mounted) {
          return;
        }
        await markOverlaySeen(host.repo, g.first, widget.page);
        // Let the page settle first, so the popup does not cover the first frame.
        await Future<void>.delayed(const Duration(milliseconds: 900));
        if (!mounted || !(ModalRoute.of(context)?.isCurrent ?? true)) {
          return;
        }
        await showStudioPopup(context, g, hydrated: hydrated);
        return;
      }
    }
  }

  @override
  Widget build(BuildContext context) => const SizedBox.shrink();
}

/// SlotTip shows the Studio tip of [slotKey] (once due under its frequency) as a [StudioTip], with
/// the pointer [pointerFromLeft] pixels from the card's left edge; it draws nothing otherwise.
class SlotTip extends StatefulWidget {
  /// Creates the tip.
  const SlotTip({super.key, required this.slotKey, required this.page, this.slotContext = const <String, dynamic>{}, this.pointerFromLeft = 24, this.pointerDown = false});

  /// slotKey is the slot (slot:plp:tip…).
  final String slotKey;

  /// page names where it shows (its frequency is counted per page).
  final String page;

  /// slotContext is what the page is about (category_id…).
  final Map<String, dynamic> slotContext;

  /// pointerFromLeft places the pointer.
  final double pointerFromLeft;

  /// pointerDown draws the pointer under the card.
  final bool pointerDown;

  @override
  State<SlotTip> createState() => _SlotTipState();
}

class _SlotTipState extends State<SlotTip> {
  List<SduiBlock>? _group;
  Map<String, Hydration> _hydrated = const <String, Hydration>{};
  bool _asked = false;

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    if (!_asked) {
      _asked = true;
      _load();
    }
  }

  Future<void> _load() async {
    final SduiHost? host = SduiHost.maybeOf(context);
    if (host == null) {
      return;
    }
    try {
      final SlotAnswer a = await host.repo.slot(widget.slotKey, host.place, widget.slotContext);
      final List<SduiBlock>? g = overlayGroups(a.blocks, 'tip').firstOrNull;
      if (g == null || !await overlayDue(host.repo, g.first, widget.page)) {
        return;
      }
      await markOverlaySeen(host.repo, g.first, widget.page);
      if (mounted) {
        setState(() {
          _group = g;
          _hydrated = a.hydrated;
        });
      }
    } on Object {
      return;
    }
  }

  @override
  Widget build(BuildContext context) {
    final List<SduiBlock>? g = _group;
    if (g == null) {
      return const SizedBox.shrink();
    }
    return LayoutBuilder(
      builder: (BuildContext context, BoxConstraints box) => TweenAnimationBuilder<double>(
        tween: Tween<double>(begin: 0, end: 1),
        duration: const Duration(milliseconds: 380),
        curve: Curves.easeOutBack,
        builder: (BuildContext context, double t, Widget? child) => Opacity(opacity: t.clamp(0.0, 1.0), child: Transform.scale(scale: 0.85 + 0.15 * t, alignment: Alignment.topLeft, child: child)),
        child: StudioTip(
          group: g,
          hydrated: _hydrated,
          pointerDown: widget.pointerDown,
          pointerRight: (box.maxWidth - widget.pointerFromLeft - 20).clamp(0.0, box.maxWidth),
          onClose: () => setState(() => _group = null),
        ),
      ),
    );
  }
}
