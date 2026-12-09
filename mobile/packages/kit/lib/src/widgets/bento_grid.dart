// BentoGrid lays tiles out in rows of equal height that grow with their content. A fixed
// width-to-height grid cuts text off when a label wraps or the person uses large text; this grid
// never does, because each row is as tall as its tallest tile.

import 'package:flutter/widgets.dart';

import '../theme/hl_theme.dart';

/// BentoGrid shows [children] [columns] to a row; tiles in one row share the row's height.
class BentoGrid extends StatelessWidget {
  /// Creates a grid.
  const BentoGrid({super.key, required this.children, this.columns = 2, this.minTileHeight = 0});

  /// children are the tiles, in reading order.
  final List<Widget> children;

  /// columns is how many tiles sit side by side.
  final int columns;

  /// minTileHeight keeps short tiles from looking squashed (0 means no minimum).
  final double minTileHeight;

  @override
  Widget build(BuildContext context) {
    final HlThemeData t = context.hl;
    // rows collects one Row per [columns] children; a short last row is padded with empty space.
    final List<Widget> rows = <Widget>[];
    for (int start = 0; start < children.length; start += columns) {
      final List<Widget> cells = <Widget>[];
      for (int i = start; i < start + columns; i++) {
        if (i > start) {
          cells.add(SizedBox(width: t.space.md));
        }
        cells.add(Expanded(
          child: i < children.length ? ConstrainedBox(constraints: BoxConstraints(minHeight: minTileHeight), child: children[i]) : const SizedBox.shrink(),
        ));
      }
      if (rows.isNotEmpty) {
        rows.add(SizedBox(height: t.space.md));
      }
      // IntrinsicHeight makes every tile in the row as tall as the tallest one.
      rows.add(IntrinsicHeight(child: Row(crossAxisAlignment: CrossAxisAlignment.stretch, children: cells)));
    }
    return Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.stretch, children: rows);
  }
}
