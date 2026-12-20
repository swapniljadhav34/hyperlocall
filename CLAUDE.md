# HyperLocall: rules for Claude

## UI: new design only, in every app, on every edit

The owner has said this many times: **no old screens, old buttons or old widgets anywhere**.
This applies to the customer, partner, pilot and admin apps and the shared kit (`mobile/`).

- Use only the new design: the owner's palette #6367FF → #8494FF → #C9BEFF with #FFDBFD pink
  (colorhunt). Headers are the deep blue #4F52E6 → #5558F0 under their words, with the palette as
  a glow over the top-right corner (`GlowHeader`, `BrandGlow`). White raised cards with lavender
  borders (`HlBrand.raised`), raised buttons, glass tiles, old (purple) and new (blue, animated
  `intent_*`) mascot poses, Fluent icons (`FluentIcons.*`).
- Never add or keep the old look: the dark "studio" surfaces (`t.colors.studio`, `onStudio`,
  `PageFrame`/`HlPage` with `dark: true`, dark `HlCard`), `GlassCard`, `Glyph3D`, Lottie placeholders,
  or Material `Icons.*`.
- When an edit touches a screen that still has old pieces, replace them in the same edit.
- Before finishing any UI change, search the touched and new files for `Icons.`, `onStudio`,
  `colors.studio`, `GlassCard`, `Glyph3D` and `dark: true`, and fix every hit.
- The checkout and pay buttons use the locked gradient #4447D9 → #5558F0 (the palette blue, one
  step deeper so white words read at 5.2:1 or more) with a #8494FF glow under them. Studio lego
  buttons (including a card's Add button) start with it and may be recoloured in the Studio.
- White words must read at 4.5:1 or more (the server checks headers and the pay colour), so never
  put white words on #6367FF, #8494FF or #C9BEFF.
- Layouts may follow the reference apps, but never copy their logos, art, photos, text or unique
  features. The owner's own art in `muscket/` may be used.

## Working style

- Do not keep apologising. Fix the problem, say plainly what was wrong and what changed.
- Never claim something is done or works without checking it; say what was not checked.
