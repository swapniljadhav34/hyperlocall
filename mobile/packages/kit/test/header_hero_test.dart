// The Studio's "blend with the header" choice: only a page whose first drawn block is a carousel
// with blend_header set (and slides) is drawn inside the header.

import 'package:flutter_test/flutter_test.dart';
import 'package:hl_kit/hl_kit.dart';

SduiBlock _hero(String id, {bool blend = true, bool slides = true}) => SduiBlock(
      id: id,
      type: 'hero_carousel',
      props: <String, dynamic>{
        if (blend) 'blend_header': true,
        'slides': slides ? <Map<String, dynamic>>[<String, dynamic>{'media_id': 'm1', 'bg': '#4A2F9B'}] : <Map<String, dynamic>>[],
      },
    );

const SduiBlock _grid = SduiBlock(id: 'cats', type: 'category_icon_matrix', props: <String, dynamic>{'style': 'glass'}, dataRef: <String, dynamic>{'kind': 'categories'});

void main() {
  test('a first carousel set to blend is the header hero', () {
    final SduiBlock hero = _hero('h');
    expect(headerHeroOf(SduiScreen(slug: 'home', blocks: <SduiBlock>[hero, _grid]))?.id, 'h');
  });

  test('a popup before it does not count as the first block', () {
    const SduiBlock popup = SduiBlock(id: 'p', type: 'inline_contextual_banner', props: <String, dynamic>{'variant': 'popup', 'title': 'Hi'});
    expect(headerHeroOf(SduiScreen(slug: 'home', blocks: <SduiBlock>[popup, _hero('h')]))?.id, 'h');
  });

  test('no header hero when the carousel is not first, not set to blend, or empty', () {
    expect(headerHeroOf(SduiScreen(slug: 'home', blocks: <SduiBlock>[_grid, _hero('h')])), isNull);
    expect(headerHeroOf(SduiScreen(slug: 'home', blocks: <SduiBlock>[_hero('h', blend: false), _grid])), isNull);
    expect(headerHeroOf(SduiScreen(slug: 'home', blocks: <SduiBlock>[_hero('h', slides: false), _grid])), isNull);
    expect(headerHeroOf(const SduiScreen(slug: 'home')), isNull);
  });
}
