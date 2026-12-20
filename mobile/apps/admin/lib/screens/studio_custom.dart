// Names for the pieces of a "Build your own" section, as the Studio phone shows them when the mouse
// is over one ("Button · Shop now"). Pieces are added and changed in the Studio's Edit panel
// (studio_panel.dart); there is no separate lego editor any more.

import 'package:hl_kit/hl_kit.dart';

import 'studio_pieces.dart';

/// legoName names the lego at [path] in custom section [b] ("Button · Shop now").
String legoName(String path, SduiBlock b) {
  final Map<String, dynamic>? n = legoAt(asMap(b.props['root']), path);
  return n == null ? 'piece' : legoTitle(n, path);
}
