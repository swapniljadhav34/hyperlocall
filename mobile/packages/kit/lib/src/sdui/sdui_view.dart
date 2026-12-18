// Studio pages and slots on screen. A page is the screen's blocks as slivers (built lazily, so a
// block's list is fetched only when it scrolls near); a slot is a native page's fixed place that
// shows its Studio blocks, or nothing.

import 'package:flutter/material.dart';

import '../api/api_client.dart';
import 'sdui_blocks.dart';
import 'sdui_host.dart';
import 'sdui_models.dart';
import 'sdui_popups.dart';

/// sduiSlivers turns a screen's blocks into slivers. [skipHeader] leaves out a campaign header
/// block (the page draws it under the app bar itself); [skip] leaves out one block by id (a hero
/// the page draws inside its header).
List<Widget> sduiSlivers(SduiScreen screen, {bool skipHeader = false, String skip = ''}) {
  final List<SduiBlock> blocks = <SduiBlock>[
    for (final SduiBlock b in screen.blocks)
      if (blockDrawable(b) && !isOverlayBlock(b) && !(skipHeader && isCampaignHeader(b)) && (skip.isEmpty || b.id != skip)) b,
  ];
  return <Widget>[
    SliverList.builder(
      itemCount: blocks.length,
      itemBuilder: (BuildContext context, int i) => SduiBlockView(key: ValueKey<String>('blk-${blocks[i].id}'), block: blocks[i], initial: screen.hydrated[blocks[i].id]),
    ),
  ];
}

/// headerHeroOf is the page's first block when it is a carousel the Studio set to blend with the
/// header ("blend_header": true): the header then takes its slide colours and the photo melts into
/// it. Null when the page starts with anything else.
SduiBlock? headerHeroOf(SduiScreen s) {
  for (final SduiBlock b in s.blocks) {
    if (!blockDrawable(b) || isOverlayBlock(b)) {
      continue;
    }
    return b.type == 'hero_carousel' && b.props['blend_header'] == true && b.list('slides').isNotEmpty ? b : null;
  }
  return null;
}

/// isCampaignHeader says whether [b] is a campaign or festival page header.
bool isCampaignHeader(SduiBlock b) => b.type == 'inline_contextual_banner' && b.str('variant') == 'campaign_header';

/// campaignHeaderOf is the page's header block, or null.
SduiBlock? campaignHeaderOf(SduiScreen s) {
  for (final SduiBlock b in s.blocks) {
    if (isCampaignHeader(b)) {
      return b;
    }
  }
  return null;
}

/// SlotView shows a native page's Studio slot [slotKey] with [slotContext]; empty = nothing.
class SlotView extends StatefulWidget {
  /// Creates a slot.
  const SlotView({super.key, required this.slotKey, this.slotContext = const <String, dynamic>{}, this.padding = EdgeInsets.zero, this.fallback, this.loading});

  /// slotKey is a slot:* key (contracts: $defs/SlotKey).
  final String slotKey;

  /// slotContext is what the slot is about (sku_id, cart_sku_ids, category_id, order_id…).
  final Map<String, dynamic> slotContext;

  /// padding wraps the slot when it shows.
  final EdgeInsets padding;

  /// fallback shows when the slot answers empty (paused, cleared or failed); null = nothing.
  final Widget? fallback;

  /// loading shows while the slot is asked; null = nothing.
  final Widget? loading;

  @override
  State<SlotView> createState() => _SlotViewState();
}

class _SlotViewState extends State<SlotView> {
  Future<SlotAnswer>? _future;
  String _asked = '';

  void _ask() {
    final SduiHost host = SduiHost.of(context);
    final String key = '${widget.slotKey}|${host.place.key}|${widget.slotContext}';
    if (key == _asked) {
      return;
    }
    _asked = key;
    _future = host.repo.slot(widget.slotKey, host.place, widget.slotContext).catchError((Object _) => SlotAnswer(slotKey: widget.slotKey));
  }

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    _ask();
  }

  @override
  void didUpdateWidget(SlotView old) {
    super.didUpdateWidget(old);
    _ask();
  }

  @override
  Widget build(BuildContext context) {
    return FutureBuilder<SlotAnswer>(
      future: _future,
      builder: (BuildContext context, AsyncSnapshot<SlotAnswer> snap) {
        if (snap.connectionState != ConnectionState.done && widget.loading != null) {
          return widget.loading!;
        }
        final SlotAnswer? a = snap.data;
        // Popups and tips (and what is drawn inside them) are shown by their own hosts, not inline.
        final List<SduiBlock> blocks = a == null || a.blocks.any(isOverlayBlock) ? const <SduiBlock>[] : a.blocks.where(blockDrawable).toList();
        if (blocks.isEmpty) {
          // A paused, empty or failed slot collapses, or gives way to the page's own content.
          return snap.connectionState == ConnectionState.done ? (widget.fallback ?? const SizedBox.shrink()) : const SizedBox.shrink();
        }
        final SduiHost host = SduiHost.of(context);
        return host.copyWith(
          theme: a!.theme ?? host.theme,
          child: AnimatedSize(
            duration: const Duration(milliseconds: 250),
            child: Padding(
              padding: widget.padding,
              child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: <Widget>[
                for (final SduiBlock b in blocks) SduiBlockView(key: ValueKey<String>('slot-${b.id}'), block: b, initial: a.hydrated[b.id]),
              ]),
            ),
          ),
        );
      },
    );
  }
}

/// slotData reads a value the slot answer carries for the native page (goal bar numbers).
int slotInt(SlotAnswer a, String key) => asInt(a.data[key]);
